// Package access decides what a user may do with a connection. Every handler
// that touches a connection, or something on one, asks this package. It reads
// the current grants each time, so a change applies to the next request, and to
// what still runs.
package access

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/guard"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// Level is what a user may do with a connection. Each one includes those before.
type Level string

// The values are the ones stored in the metadata database.
const (
	None    Level = "none"
	View    Level = "view"
	Explore Level = "explore"
	SQL     Level = "sql"
)

var order = []Level{None, View, Explore, SQL}

// Valid reports whether l is one of the levels.
func (l Level) Valid() bool { return slices.Contains(order, l) }

// Allows reports whether someone with level l may do what needs the other level.
func (l Level) Allows(needed Level) bool {
	return needed.Valid() && slices.Index(order, l) >= slices.Index(order, needed)
}

var (
	// ErrNotFound answers alike for what is missing and for what the user may not
	// know about.
	ErrNotFound = &server.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "This does not exist, or you do not have access to it."}
	// ErrForbidden is for users who can see a resource, but not do this with it.
	ErrForbidden = &server.APIError{Status: http.StatusForbidden, Code: "forbidden", Message: "Your access to this connection does not allow this."}
)

// Effective applies the rules of the domain model: administrators can do
// everything, a grant overrides the default, groups can only add to that, and the role is
// the upper limit.
func Effective(role server.Role, byDefault Level, grant *Level, groups ...Level) Level {
	level := byDefault
	if grant != nil {
		level = *grant
	}
	for _, group := range groups {
		if group.Allows(level) {
			level = group
		}
	}
	switch role {
	case server.RoleAdministrator:
		return SQL
	case server.RoleEditor:
		return level
	case server.RoleViewer:
		if level.Allows(View) {
			return View
		}
	}
	return None
}

// GroupAccess is a relation with what people get from groups: user_id, connection_id, access, and either mapping_id, for
// a group at a sign-in provider, or group_id, for one that was made in Plotgres. It is the only place that says who
// has something from a group. What decides about access uses it, and so does what explains it to
// administrators. Someone with two accounts at a provider can be there twice.
const GroupAccess = `(SELECT i.user_id, a.connection_id, a.access, a.mapping_id, NULL::uuid AS group_id
		FROM plotgres.user_identities i JOIN plotgres.identity_groups m ON m.identity_id = i.id JOIN plotgres.group_mapping_access a ON a.mapping_id = m.mapping_id
	UNION ALL SELECT m.user_id, a.connection_id, a.access, NULL::uuid, a.group_id
		FROM plotgres.people_group_members m JOIN plotgres.people_group_access a ON a.group_id = m.group_id)`

// throughGroups are the levels that a user gets on the connection c from groups. What administrators
// gave to them alone is apart, in connection_grants.
func throughGroups(user string) string {
	return "ARRAY (SELECT through.access FROM " + GroupAccess + " through WHERE through.user_id = " + user + " AND through.connection_id = c.id)"
}

// closedToVisitors is whether nothing of the connection c may be shown through a public link: an
// administrator forbids it, or its rows depend on who asks, and a visitor is nobody.
const closedToVisitors = "(c.expose_user_identity OR c.forbid_public_links)"

// forVisitor is what a visitor may do with the level of the person who made their link.
func (l Level) forVisitor(closed bool) Level {
	if closed || !l.Allows(View) {
		return None
	}
	return View
}

// Shared is SQL for whether everybody may know of a question or a dashboard, also people without an account: it is in a folder
// of the team, and not in the archive. The argument is the alias of its table. The rest of the rule is library.MaySee.
func Shared(alias string) string {
	return "(" + alias + ".folder_id IS NOT NULL AND " + alias + ".archived_at IS NULL)"
}

// ValidLink is the condition for a row l of plotgres.share_links, with the row u of
// plotgres.users who made it, that works now. alwaysOn is an expression, see server.Link.
// Whoever uses a link needs this, as ValidSession for a session. While its dashboard is private or in the
// archive, a link does not work, whoever made it. It works again afterwards.
func ValidLink(alwaysOn string) string {
	return "((l.expires_at IS NULL OR l.expires_at > now()) AND l.created_by = u.id AND u.active AND u.role IN ('administrator', 'editor')" +
		" AND EXISTS (SELECT FROM plotgres.dashboards shared WHERE shared.id = l.dashboard_id AND " + Shared("shared") + ")" +
		" AND (" + alwaysOn + " OR (SELECT public_links_enabled FROM plotgres.instance_settings)))"
}

// ValidEmbed is ValidLink for a row e of plotgres.embeds, with the row u of the person who saved it. A signed filter that was
// deleted stops it: without that value, everybody would see everything.
func ValidEmbed(alwaysOn string) string {
	return "(e.created_by = u.id AND u.active AND u.role IN ('administrator', 'editor')" +
		" AND EXISTS (SELECT FROM plotgres.dashboards shared WHERE shared.id = e.dashboard_id AND " + Shared("shared") + ")" +
		" AND EXISTS (SELECT FROM plotgres.embed_filters f WHERE f.embed_id = e.id AND f.is_signed)" +
		" AND NOT EXISTS (SELECT FROM plotgres.embed_filters f WHERE f.embed_id = e.id AND f.is_signed AND f.filter_id IS NULL)" +
		" AND (" + alwaysOn + " OR (SELECT embedding_enabled FROM plotgres.instance_settings)))"
}

// validVisit is the condition that what a visitor came with works now. key is null for a public link, and otherwise the
// key that signed the token for an embed. id and alwaysOn are expressions too, and u is the row of its maker.
func validVisit(id, key, alwaysOn string) string {
	return "CASE WHEN " + key + " IS NULL THEN EXISTS (SELECT FROM plotgres.share_links l WHERE l.id = " + id + " AND " + ValidLink(alwaysOn) + ")" +
		" ELSE EXISTS (SELECT FROM plotgres.embeds e WHERE e.id = " + id + " AND " + ValidEmbed(alwaysOn) + ")" +
		" AND EXISTS (SELECT FROM plotgres.embed_keys k WHERE k.id = " + key + ") END"
}

// keyID is nil for a public link.
func keyID(link server.Link) *string {
	if link.Signed == nil {
		return nil
	}
	return &link.Signed.KeyID
}

// ErrLinkGone answers alike for every link that does not work, whatever the reason, and for
// one that never existed.
var ErrLinkGone = &server.APIError{Status: http.StatusNotFound, Code: "link_not_found",
	Message: "This link does not work. It can be incomplete, too old or revoked. Ask the person who gave it to you."}

// QueueLink asks in a batch whether the link, or the embed, works now, and for this user. The function that it returns is
// for after the batch, and returns ErrLinkGone if not. An earlier statement has locked the user.
func QueueLink(batch *pgx.Batch, userID string, link server.Link) (check func() error) {
	valid := false
	batch.Queue(`
		SELECT coalesce((SELECT `+validVisit("$1::uuid", "$4::uuid", "$3::boolean")+` FROM plotgres.users u WHERE u.id = $2), false)`,
		link.ID, userID, link.AlwaysOn, keyID(link)).
		QueryRow(func(row pgx.Row) error { return row.Scan(&valid) })
	return func() error {
		if !valid {
			return ErrLinkGone
		}
		return nil
	}
}

// DB is a pool or a transaction.
type DB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	SendBatch(ctx context.Context, batch *pgx.Batch) pgx.BatchResults
}

// Levels are those of one user by connection.
type Levels map[string]Level

// Of returns None for a connection that does not exist.
func (l Levels) Of(connectionID string) Level {
	if level, ok := l[connectionID]; ok {
		return level
	}
	return None
}

// Allowing returns the connections where the user has at least this level.
func (l Levels) Allowing(needed Level) []string {
	ids := []string{}
	for id, level := range l {
		if level.Allows(needed) {
			ids = append(ids, id)
		}
	}
	return ids
}

// All returns the levels of a user on every connection.
func All(ctx context.Context, db DB, user server.User) (Levels, error) {
	return levels(ctx, db, user, nil)
}

// On returns the level of a user on one connection.
func On(ctx context.Context, db DB, user server.User, connectionID string) (Level, error) {
	found, err := levels(ctx, db, user, &connectionID)
	return found.Of(connectionID), err
}

func levels(ctx context.Context, db DB, user server.User, only *string) (Levels, error) {
	batch := &pgx.Batch{}
	found := queueLevels(batch, user, "$2::uuid IS NULL OR c.id = $2", only)
	if err := db.SendBatch(ctx, batch).Close(); err != nil {
		return nil, fmt.Errorf("read access levels: %w", err)
	}
	return found, nil
}

// WithSources is an expression for an array with questions and with those that they read, also through others. ids is the
// parameter with the array of the first ones, see store.Array.
func WithSources(ids string) string {
	return `ARRAY (
		WITH RECURSIVE needed (id) AS (
			SELECT unnest(` + store.Array(ids, "uuid") + `)
			UNION
			SELECT b.source_question_id FROM needed JOIN plotgres.builder_sources b ON b.question_id = needed.id WHERE b.source_question_id IS NOT NULL)
		SELECT id FROM needed)`
}

// QueueOfQuestion reads in a batch the level of a user on the connection of a question, and on those of the questions
// that it reads. The levels are there once the batch was read, and only the ones of these connections.
func QueueOfQuestion(batch *pgx.Batch, user server.User, questionID string) Levels {
	return queueLevels(batch, user, "c.id IN (SELECT connection_id FROM plotgres.questions WHERE id = ANY ("+WithSources("$2")+"))", []string{questionID})
}

// queueLevels fills the levels that it returns when the batch is read. condition is about the connection c and $2.
func queueLevels(batch *pgx.Batch, user server.User, condition string, arg any) Levels {
	found := Levels{}
	queueLevelRows(batch, user, condition, arg, func(row levelRow) { found[row.id] = row.of(user) })
	return found
}

// levelRow is what decides about the level of somebody on one connection.
type levelRow struct {
	id      string
	usual   Level
	grant   *Level
	through []Level
	closed  bool        // to visitors
	present server.Role // of the row of the user
}

// of is the level of the user with this row. A visitor has no role of their own. What they see depends on that of the maker of the
// link. The same goes for an administrator who uses a token, and has a lower role there.
func (row levelRow) of(user server.User) Level {
	switch {
	case user.Link != nil:
		return Effective(row.present, row.usual, row.grant, row.through...).forVisitor(row.closed)
	case user.Token != nil && !user.IsService():
		return Effective(row.present, row.usual, row.grant, row.through...)
	default:
		return Effective(user.Role, row.usual, row.grant, row.through...)
	}
}

// queueLevelRows calls read for each connection when the batch is read. Of the user, the statement needs only who that is.
func queueLevelRows(batch *pgx.Batch, user server.User, condition string, arg any, read func(levelRow)) {
	byDefault, grants := "c.default_access", "plotgres.connection_grants g ON g.connection_id = c.id AND g.user_id = $1"
	groups := throughGroups("$1")
	if user.IsService() { // What everybody may do by default is not meant for it, and it is in no group.
		byDefault, grants = "'none'", "plotgres.api_token_grants g ON g.connection_id = c.id AND g.token_id = $1"
		groups = "'{}'::text[]"
	}
	batch.Queue(`
		SELECT c.id, `+byDefault+`, g.access, `+groups+`, `+closedToVisitors+`, coalesce((SELECT role FROM plotgres.users WHERE id = $1), '')
		FROM plotgres.connections c
		LEFT JOIN `+grants+`
		WHERE `+condition, user.AccessID(), arg).Query(func(rows pgx.Rows) error {
		for rows.Next() {
			var row levelRow
			if err := rows.Scan(&row.id, &row.usual, &row.grant, &row.through, &row.closed, &row.present); err != nil {
				return err
			}
			read(row)
		}
		return rows.Err()
	})
}

// Person is somebody with an account.
type Person struct{ ID, Name string }

// WithoutView returns the active people who may not see the data of each of these connections, by
// their names. Administrators always may.
func WithoutView(ctx context.Context, db DB, connectionIDs []string) (map[string][]Person, error) {
	rows, _ := db.Query(ctx, `
		SELECT c.id::text, u.id::text, u.name, u.role, c.default_access, g.access, `+throughGroups("u.id")+`
		FROM plotgres.connections c
		JOIN plotgres.users u ON u.active AND u.role <> 'administrator'
		LEFT JOIN plotgres.connection_grants g ON g.connection_id = c.id AND g.user_id = u.id
		WHERE c.id = ANY ($1::uuid[]) AND coalesce(g.access, c.default_access) = 'none'
		ORDER BY lower(u.name), u.id`, connectionIDs)
	var (
		id        string
		p         Person
		role      server.Role
		byDefault Level
		grant     *Level
		groups    []Level
		found     = map[string][]Person{}
	)
	_, err := pgx.ForEachRow(rows, []any{&id, &p.ID, &p.Name, &role, &byDefault, &grant, &groups}, func() error {
		if !Effective(role, byDefault, grant, groups...).Allows(View) {
			found[id] = append(found[id], p)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find who has no access: %w", err)
	}
	return found, nil
}

// RequireAdministrator checks, in the transaction of a change, that the user still
// is an active administrator. How they signed in does not matter: whoever takes that away
// ends their session, which the caller checks. The lock makes a change of that wait. A visitor
// is never one, also not with a link of an administrator, and neither is a token, but see RequireAdministratorFor.
func RequireAdministrator(ctx context.Context, tx pgx.Tx, user server.User) error {
	if user.Link != nil || user.Token != nil || user.Look != nil {
		return server.ErrRoleTooLow
	}
	tag, err := tx.Exec(ctx, `
		SELECT FROM plotgres.users
		WHERE id = $1 AND role = 'administrator' AND active
		FOR SHARE`, user.ID)
	if err != nil {
		return fmt.Errorf("check administrator: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return server.ErrRoleTooLow
	}
	return nil
}

// RequireAdministratorFor is RequireAdministrator for what a token with this scope may do, too. It is the only exception
// to the rule that nobody administers Plotgres with a token, and only the files with connections, groups and users use it.
func RequireAdministratorFor(ctx context.Context, tx pgx.Tx, user server.User, scope server.Scope) error {
	if user.Token == nil || user.Token.Application != "" || user.IsService() {
		return RequireAdministrator(ctx, tx, user)
	}
	if !user.Token.Has(scope) {
		return server.ErrScope(scope)
	}
	user.Token = nil
	return RequireAdministrator(ctx, tx, user)
}

// ValidSession is the condition for a row s of plotgres.sessions that is valid now. A
// session ends after 7 days without use, and at the time that it got when it started. It
// can stay in the table for a while after that, so whoever looks for one needs this.
const ValidSession = "(s.expires_at > now() AND s.last_seen_at > now() - interval '7 days')"

// Recheck checks, in the transaction of a change, that the user may still send this
// request: its body can arrive long after the session was checked, and a transaction
// can wait. It locks the user, so whoever takes the access away comes before or after the
// change. The context is that of the request, with the user as they are now. The owner of a
// schedule, see server.WithOwner, has no session, and everything else is the same for them. For
// a visitor, see server.WithVisitor, the public link is checked in its place, and for a request with
// a token that token.
//
// What also queues is asked in the same round trip, after the user was locked, and each statement has the state of the moment in
// which it runs. It must only read, and counts only if there is no error. The transaction ends with it.
type Recheck func(tx pgx.Tx, r *http.Request, also ...func(*pgx.Batch)) (context.Context, error)

// AsAdministrator runs a change in a transaction, unless the person lost the role or the session after the request was
// accepted. The context is that of Recheck.
func (c Recheck) AsAdministrator(r *http.Request, db *pgxpool.Pool, change func(ctx context.Context, tx pgx.Tx) error) error {
	return store.InTx(r.Context(), db, func(tx pgx.Tx) error {
		ctx, err := c(tx, r)
		if err != nil {
			return err
		}
		if err := RequireAdministrator(ctx, tx, server.CurrentUser(ctx)); err != nil {
			return err
		}
		return change(ctx, tx)
	})
}

// CheckSession refuses a request whose session ended after it was accepted, in the transaction of its change, which has
// locked the user.
type CheckSession func(tx pgx.Tx, r *http.Request) error

// AsAdministrator is Recheck.AsAdministrator for what needs only the session. Whoever lost the role as well hears of that first.
func (c CheckSession) AsAdministrator(r *http.Request, db *pgxpool.Pool, change func(tx pgx.Tx) error) error {
	return store.InTx(r.Context(), db, func(tx pgx.Tx) error {
		if err := RequireAdministrator(r.Context(), tx, server.CurrentUser(r.Context())); err != nil {
			return err
		}
		if err := c(tx, r); err != nil {
			return err
		}
		return change(tx)
	})
}

// reviewInterval is how long it can take until Recheck.Read notices that the access ended.
const reviewInterval = time.Second

var errEnded = errors.New("the access ended")

// Need is what a person needs for something that takes longer than a moment.
type Need struct {
	ConnectionID string
	Level        Level
	// QuestionID is there if it is about a saved question. That can become private to someone else, or go to the
	// archive, and so can the questions that it reads.
	QuestionID string
}

// Again is for a request that changes nothing in the metadata, but does something else for
// which it was only checked when it arrived. It returns the request with the user as they are now.
func (c Recheck) Again(r *http.Request, db *pgxpool.Pool) (now *http.Request, err error) {
	err = store.InTx(r.Context(), db, func(tx pgx.Tx) error {
		ctx, err := c(tx, r)
		if err == nil {
			now = r.WithContext(ctx)
		}
		return err
	})
	return now, err
}

// Now checks whether a person has what is needed at this moment. It returns the request with
// the user as they are now, and their level on the connection. All of it is one round trip. The caller can also read in it what this is about, with functions that queue it. It is read before the access: whoever changes both at once, such as the
// host of a connection and who may use it, is then never met with the new one and the old access. It counts only if the
// check returns no error.
func (c Recheck) Now(r *http.Request, db *pgxpool.Pool, need Need, also ...func(*pgx.Batch)) (now *http.Request, level Level, err error) {
	err = store.InTx(r.Context(), db, func(tx pgx.Tx) error {
		// Who asks stays the same, and only their role can be another one now. So the statements need no answer to the first one.
		asked := server.CurrentUser(r.Context())
		var found []levelRow
		ended := func() []string { return nil }
		ctx, err := c(tx, r, append(slices.Clone(also), func(batch *pgx.Batch) {
			queueLevelRows(batch, asked, "c.id = $2", need.ConnectionID, func(row levelRow) { found = append(found, row) })
			if need.QuestionID != "" {
				ended = queueEnded(batch, map[string]Use{"": UseBy(asked, need)})
			}
		})...)
		if err != nil {
			return err
		}
		now, level = r.WithContext(ctx), None
		for _, row := range found {
			level = row.of(server.CurrentUser(ctx))
		}
		if err := level.Check(need.Level); err != nil {
			return err
		}
		if len(ended()) > 0 { // Only the question is left as the reason.
			return ErrNotFound
		}
		return nil
	})
	return now, level, err
}

// WhyEnded is what to answer to a request whose access ended while it was in progress.
func (c Recheck) WhyEnded(r *http.Request, db *pgxpool.Pool, need Need) error {
	if _, _, err := c.Now(r, db, need); err != nil {
		return err
	}
	return ErrForbidden // They have it again, but what was in progress is gone.
}

// Read runs read for a person who has what is needed. If they lose it, or their session, it cancels the context of the request that read gets, and
// returns why. The user in that request, and the level, are those of now, because the
// body can have arrived long after the session was checked.
func (c Recheck) Read(r *http.Request, db *pgxpool.Pool, need Need, read func(*http.Request, Level) error) error {
	now, level, err := c.Now(r, db, need)
	if err != nil {
		return err
	}
	use := UseBy(server.CurrentUser(now.Context()), need)
	ctx, cancel := context.WithCancelCause(now.Context())
	defer cancel(nil)
	go guard.Of(ctx).Wrap(func() {
		ticker := time.NewTicker(reviewInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
			case <-ctx.Done():
				return
			}
			// While it cannot be known, reading goes on until its own time limit.
			if ended, err := Ended(ctx, db, map[string]Use{"": use}); err == nil && len(ended) > 0 {
				cancel(errEnded)
				return
			}
		}
	})()
	err = read(r.WithContext(ctx), level)
	if !errors.Is(context.Cause(ctx), errEnded) {
		return err
	}
	return c.WhyEnded(r, db, need)
}

// Use is something on a connection that takes longer than the request to start it.
type Use struct {
	SessionID string
	// OwnerID is there instead of a session if a schedule of this user started it, or a
	// visitor with a link of theirs.
	OwnerID string
	Link    *server.Link
	// Token is there instead of all of these if it came with a token.
	Token *server.Token
	// LookID is there, besides the session, if an administrator looks as somebody. Their access is the one that counts.
	LookID string
	Need
}

// UseBy is a use by someone as server.CurrentUser returns them. Whatever is watched is made here.
func UseBy(user server.User, need Need) Use {
	use := Use{SessionID: user.SessionID, Token: user.Token, Need: need}
	if user.Scheduled {
		use.SessionID, use.OwnerID, use.Link = "", user.ID, user.Link
	}
	if user.Look != nil {
		use.LookID = user.Look.ID
	}
	return use
}

// Ended returns the keys of the uses that would be refused now: the session, the public link or the token ended if there
// was one, the connection is gone, the user is not active any more, their level is too low, or the question is
// private to someone else, in the archive or deleted. For a visitor, every private question is. For a token, those of
// others are, also if it is that of an administrator.
func Ended(ctx context.Context, db DB, uses map[string]Use) ([]string, error) {
	batch := &pgx.Batch{}
	ended := queueEnded(batch, uses)
	if err := db.SendBatch(ctx, batch).Close(); err != nil {
		return nil, fmt.Errorf("find ended access: %w", err)
	}
	return ended(), nil
}

// useArrays are the parameters of queueEnded.
var useArrays = func() string {
	arrays := []string{"text", "uuid", "uuid", "uuid", "uuid", "boolean", "uuid", "uuid", "boolean", "integer", "boolean", "boolean", "uuid", "uuid"}
	for i, elements := range arrays {
		arrays[i] = store.Array("$"+strconv.Itoa(i+1), elements)
	}
	return strings.Join(arrays, ", ")
}()

// hiddenFromUse is the condition for a question that the user u of a row `use` of queueEnded may not see. The argument is the alias
// of its table. Most questions read no others, so queueEnded looks at the question itself first, and for the others only if there
// are some: that takes a tenth of the time.
func hiddenFromUse(alias string) string {
	return strings.ReplaceAll(`(n.archived_at IS NOT NULL
					OR n.folder_id IS NULL AND (use.link_id IS NOT NULL OR use.look_id IS NOT NULL OR use.token_id IS NOT NULL AND n.owner_id IS DISTINCT FROM u.id
						OR coalesce(n.owner_id <> u.id AND u.role <> 'administrator', false)))`, "n.", alias+".")
}

// queueEnded is Ended in a batch. The function that it returns is for after the batch.
func queueEnded(batch *pgx.Batch, uses map[string]Use) func() []string {
	var (
		keys, connections []string
		sessions, owners  []*string
		links, embedKeys  []*string
		looks             []*string
		alwaysOn          []bool
		questions         []*string
		tokens            []*string
		needsMCP          []bool
		signInDays        []*int
		passwordsOff      []bool
		applicationsOn    []bool
	)
	for key, use := range uses {
		keys, connections = append(keys, key), append(connections, use.ConnectionID)
		sessions, owners = append(sessions, orNil(use.SessionID)), append(owners, orNil(use.OwnerID))
		questions = append(questions, orNil(use.QuestionID))
		looks = append(looks, orNil(use.LookID))
		link, token := server.Link{}, server.Token{}
		if use.Link != nil {
			link = *use.Link
		}
		if use.Token != nil {
			token = *use.Token
		}
		links, alwaysOn = append(links, orNil(link.ID)), append(alwaysOn, link.AlwaysOn || token.AlwaysOn)
		embedKeys = append(embedKeys, keyID(link))
		tokens, needsMCP = append(tokens, orNil(token.ID)), append(needsMCP, token.NeedsMCP)
		signInDays, passwordsOff = append(signInDays, token.SignInDays), append(passwordsOff, token.PasswordsOff)
		applicationsOn = append(applicationsOn, token.ApplicationAlwaysOn)
	}
	var ended []string
	batch.Queue(`
		SELECT use.key, coalesce(u.role, t.role, ''), CASE WHEN t.role IS NULL OR c.id IS NULL THEN c.default_access ELSE 'none' END, coalesce(g.access, tg.access),
			`+throughGroups("u.id")+`, coalesce(`+closedToVisitors+`, true),
			use.link_id IS NULL OR `+validVisit("use.link_id", "use.embed_key_id", "use.always_on")+`,
			use.question_id IS NOT NULL AND (q.id IS NULL OR `+hiddenFromUse("q")+` OR EXISTS (
				SELECT FROM plotgres.builder_sources b WHERE b.question_id = q.id AND b.source_question_id IS NOT NULL) AND EXISTS (
				WITH RECURSIVE needed (id) AS (
					SELECT q.id
					UNION
					SELECT b.source_question_id FROM needed JOIN plotgres.builder_sources b ON b.question_id = needed.id WHERE b.source_question_id IS NOT NULL)
				SELECT FROM needed JOIN plotgres.questions n ON n.id = needed.id WHERE `+hiddenFromUse("n")+`))
		FROM unnest(`+useArrays+`)
			AS use (key, session_id, owner_id, connection_id, link_id, always_on, question_id, token_id, needs_mcp, sign_in_days, passwords_off, applications_on, embed_key_id, look_id)
		LEFT JOIN plotgres.api_tokens t ON t.id = use.token_id AND `+TokenState(TokenTerms{"use.always_on", "use.needs_mcp", "use.sign_in_days", "use.passwords_off", "use.applications_on"})+` = '`+string(tokenWorks)+`'
		LEFT JOIN plotgres.sessions s ON s.id = use.session_id AND `+ValidSession+`
		LEFT JOIN plotgres.users u ON u.id = CASE WHEN use.look_id IS NOT NULL THEN (SELECT l.user_id FROM plotgres.looks l WHERE l.id = use.look_id AND l.session_id = s.id AND `+ValidLook+`)
			WHEN use.token_id IS NOT NULL THEN t.user_id WHEN use.session_id IS NULL THEN use.owner_id ELSE s.user_id END AND u.active
		LEFT JOIN plotgres.connections c ON c.id = use.connection_id
		LEFT JOIN plotgres.connection_grants g ON g.connection_id = c.id AND g.user_id = u.id
		LEFT JOIN plotgres.api_token_grants tg ON tg.connection_id = c.id AND tg.token_id = t.id AND t.role IS NOT NULL
		LEFT JOIN plotgres.questions q ON q.id = use.question_id`, keys, sessions, owners, connections, links, alwaysOn, questions, tokens, needsMCP, signInDays, passwordsOff, applicationsOn, embedKeys, looks).Query(func(rows pgx.Rows) error {
		var (
			key       string
			role      server.Role
			byDefault *Level // nil if the connection is gone
			grant     *Level
			groups    []Level
			closed    bool // to visitors
			works     bool // the link, if there is one
			hidden    bool // the question
		)
		_, err := pgx.ForEachRow(rows, []any{&key, &role, &byDefault, &grant, &groups, &closed, &works, &hidden}, func() error {
			level := None
			if byDefault != nil && works && !hidden {
				level = Effective(role, *byDefault, grant, groups...)
			}
			if uses[key].Link != nil {
				level = level.forVisitor(closed)
			}
			if !level.Allows(uses[key].Level) {
				ended = append(ended, key)
			}
			return nil
		})
		return err
	})
	return func() []string { return ended }
}

func orNil(id string) *string {
	if id == "" {
		return nil
	}
	return &id
}

// Require returns ErrNotFound if the user may not know about the connection, and
// ErrForbidden if their level on it is lower than needed.
func Require(ctx context.Context, db DB, user server.User, connectionID string, needed Level) error {
	level, err := On(ctx, db, user, connectionID)
	if err != nil {
		return err
	}
	return level.Check(needed)
}

// Check is Require for a level that is already known.
func (l Level) Check(needed Level) error {
	switch {
	case !l.Allows(View):
		return ErrNotFound
	case !l.Allows(needed):
		return ErrForbidden
	}
	return nil
}

// ParseID returns the canonical form of an identifier, or ErrNotFound if it
// cannot be one, because then there is nothing with it.
func ParseID(id string) (string, error) {
	var parsed pgtype.UUID
	// Scan does not look at the separators.
	if err := parsed.Scan(id); err != nil || !strings.EqualFold(parsed.String(), id) {
		return "", ErrNotFound
	}
	return parsed.String(), nil
}

// PathID is ParseID for a part of the request's path.
func PathID(r *http.Request, name string) (string, error) { return ParseID(r.PathValue(name)) }
