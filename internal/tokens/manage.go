package tokens

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	pageSize = 50
	// maxPersonal and maxService are how many tokens that did not expire one person, or the instance,
	// can have.
	maxPersonal = 50
	maxService  = 200
	// maxWaiting is how many agreements of one person can wait for their application. They do not count for maxPersonal.
	maxWaiting = 10
)

type named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func namedOrNil(id, name *string) *named {
	if id == nil {
		return nil
	}
	return &named{*id, *name}
}

// grant is the access level of a service token on a connection.
type grant struct {
	Connection named        `json:"connection"`
	Access     access.Level `json:"access"`
}

// tokenBody is a token without its secret, which nobody can see again.
type tokenBody struct {
	ID     string         `json:"id"`
	Name   string         `json:"name"`
	Scopes []server.Scope `json:"scopes"`
	// User is the person whose access it has. It is nil for a service token, which has Role and Grants.
	User   *named       `json:"user"`
	Role   *server.Role `json:"role"`
	Grants []grant      `json:"grants"`
	// Application is the host of the application that got it when its person signed in, or nil.
	Application *string    `json:"application"`
	CreatedBy   *named     `json:"created_by"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   time.Time  `json:"expires_at"`
	LastUsedAt  *time.Time `json:"last_used_at"`
	Expired     bool       `json:"expired"`
	// PausesAt is when it stops until its person signs in again. It is nil if that does not happen, or is not known here,
	// see addPauses.
	PausesAt *time.Time `json:"pauses_at"`
	Paused   bool       `json:"paused"`
	// Stopped is whether it is of an application whose host is not allowed any more.
	Stopped bool `json:"stopped"`
	// HasGroups is whether its person has something from groups of a provider. A sign-in with a password would end that, so
	// they should sign in there.
	HasGroups bool `json:"has_groups"`
}

// addPauses completes tokens for who reads the list.
func (s *Service) addPauses(ctx context.Context, db access.DB, tokens []tokenBody) error {
	people := []string{}
	for _, t := range tokens {
		if t.User != nil {
			people = append(people, t.User.ID)
		}
	}
	now, err := s.current(ctx, db)
	if err != nil {
		return err
	}
	for i, t := range tokens {
		tokens[i].Stopped = t.Application != nil && !slices.Contains(now.ApplicationHosts, *t.Application)
	}
	pauses, err := s.pausesOf(ctx, db, people...)
	if err != nil {
		return err
	}
	for i, t := range tokens {
		if t.User != nil {
			next := pauses[t.User.ID]
			tokens[i].PausesAt, tokens[i].Paused, tokens[i].HasGroups = next.at, next.paused, next.hasGroups
		}
	}
	return nil
}

// pause is when the tokens of a person stop until they sign in again, see tokenBody.
type pause struct {
	at        *time.Time
	paused    bool
	hasGroups bool
}

// pausesOf returns the pauses of people by their identifiers.
func (s *Service) pausesOf(ctx context.Context, db access.DB, people ...string) (map[string]pause, error) {
	fixed := s.token()
	rows, _ := db.Query(ctx, `
		SELECT id, at, coalesce(at <= now(), false), has_groups FROM (SELECT u.id::text, `+access.HasGroups+` AS has_groups, `+access.TokenPausesAt(access.TokenTerms{SignInDays: "$2::integer", OnlyProviders: "$3::boolean"})+` AS at
			FROM plotgres.users u, plotgres.instance_settings i WHERE u.id = ANY ($1)) u`, people, fixed.SignInDays, fixed.PasswordsOff)
	var (
		id    string
		next  pause
		known = map[string]pause{}
	)
	_, err := pgx.ForEachRow(rows, []any{&id, &next.at, &next.paused, &next.hasGroups}, func() error {
		known[id] = next
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find when tokens pause: %w", err)
	}
	return known, nil
}

// find returns the tokens for which a condition is true, whose alias is t, the newest first. Its first
// argument is $2. Without a limit, it is all of them.
func find(ctx context.Context, db access.DB, condition string, limit *int, args ...any) ([]tokenBody, error) {
	rows, _ := db.Query(ctx, `
		SELECT t.id::text, t.name, ARRAY(SELECT scope FROM plotgres.api_token_scopes s WHERE s.token_id = t.id ORDER BY scope),
			u.id::text, u.name, t.role, t.application_host, m.id::text, m.name, t.created_at, t.expires_at, t.last_used_at, t.expires_at <= now(), g.ids, g.names, g.levels
		FROM plotgres.api_tokens t
		LEFT JOIN plotgres.users u ON u.id = t.user_id
		LEFT JOIN plotgres.users m ON m.id = t.created_by
		CROSS JOIN LATERAL (
			SELECT array_agg(c.id::text ORDER BY lower(c.name), c.id) AS ids, array_agg(c.name ORDER BY lower(c.name), c.id) AS names,
				array_agg(a.access ORDER BY lower(c.name), c.id) AS levels
			FROM plotgres.api_token_grants a JOIN plotgres.connections c ON c.id = a.connection_id WHERE a.token_id = t.id) g
		WHERE `+condition+`
		ORDER BY t.created_at DESC, t.id DESC LIMIT $1`, append([]any{limit}, args...)...)
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (t tokenBody, err error) {
		var (
			userID, user, makerID, maker *string
			ids, names                   []string
			levels                       []access.Level
		)
		err = row.Scan(&t.ID, &t.Name, &t.Scopes, &userID, &user, &t.Role, &t.Application, &makerID, &maker, &t.CreatedAt, &t.ExpiresAt, &t.LastUsedAt, &t.Expired, &ids, &names, &levels)
		t.User, t.CreatedBy, t.Grants = namedOrNil(userID, user), namedOrNil(makerID, maker), []grant{}
		for i := range ids {
			t.Grants = append(t.Grants, grant{named{ids[i], names[i]}, levels[i]})
		}
		return t, err
	})
	if err != nil {
		return nil, fmt.Errorf("list tokens: %w", err)
	}
	return found, nil
}

// fetched leaves out what an application did not fetch yet. If it never does, nothing came of it.
const fetched = "NOT EXISTS (SELECT FROM plotgres.api_token_applications a WHERE a.token_id = t.id AND a.code_used_at IS NULL)"

func (s *Service) listOwn(r *http.Request) (any, error) {
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	now, err := s.current(ctx, s.db)
	if err != nil {
		return nil, err
	}
	password, err := s.passwordOf(ctx, s.db, user.ID)
	if err != nil {
		return nil, err
	}
	found, err := find(ctx, s.db, "t.user_id = $2 AND "+fetched, nil, user.ID)
	if err == nil {
		err = s.addPauses(ctx, s.db, found)
	}
	hosts := []string{}
	if now.signsIn() {
		hosts = now.ApplicationHosts
	}
	return struct {
		Enabled bool `json:"enabled"`
		MCP     bool `json:"mcp"`
		// ApplicationHosts are the hosts whose applications can connect by signing in now.
		ApplicationHosts []string `json:"application_hosts"`
		MaxDays          int      `json:"max_days"`
		// NeedsPassword is whether a new token needs the password of the user.
		NeedsPassword bool        `json:"needs_password"`
		Tokens        []tokenBody `json:"tokens"`
	}{now.Enabled, now.Enabled && now.MCP, hosts, now.MaxDays, password != nil, found}, err
}

// passwordOf returns the hash of the password that a new token needs. It is nil for people who have
// none, or while nobody uses one.
func (s *Service) passwordOf(ctx context.Context, db access.DB, userID string) (hash *string, err error) {
	if !s.passwords {
		return nil, nil
	}
	rows, _ := db.Query(ctx, "SELECT password_hash FROM plotgres.users WHERE id = $1", userID)
	if hash, err = pgx.CollectExactlyOneRow(rows, pgx.RowTo[*string]); err != nil {
		return nil, fmt.Errorf("find whether a user has a password: %w", err)
	}
	return hash, nil
}

var errPasswordChanged = &server.APIError{Status: http.StatusConflict, Code: "password_changed", Message: "Your password has changed meanwhile. Try again."}

// listAll answers with a page of the tokens of everybody.
func (s *Service) listAll(r *http.Request) (any, error) {
	condition, args := fetched, []any{}
	if value, last, found := server.ParseCursor(r); found {
		at, timeErr := time.Parse(time.RFC3339Nano, value)
		id, idErr := access.ParseID(last)
		if timeErr != nil || idErr != nil {
			return nil, server.ErrInvalidCursor
		}
		condition, args = fetched+" AND (t.created_at, t.id) < ($2, $3)", []any{at, id}
	}
	most := pageSize + 1
	found, err := find(r.Context(), s.db, condition, &most, args...)
	if err == nil {
		err = s.addPauses(r.Context(), s.db, found)
	}
	if err != nil {
		return nil, err
	}
	var next *string // nil on the last page
	if len(found) > pageSize {
		found = found[:pageSize]
		last := found[pageSize-1]
		cursor := server.Cursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID)
		next = &cursor
	}
	return struct {
		Tokens     []tokenBody `json:"tokens"`
		NextBefore *string     `json:"next_before"`
	}{found, next}, nil
}

// input is what every new token has.
type input struct {
	Name          string         `json:"name"`
	Scopes        []server.Scope `json:"scopes"`
	ExpiresInDays int            `json:"expires_in_days"`
	// Password is that of the user, if they have one. So nobody can turn a session that they stole into
	// something that lasts.
	Password string `json:"password"`
}

func (in *input) validate(role server.Role) error {
	in.Name = strings.TrimSpace(in.Name)
	if err := server.CheckLine("name", in.Name, 1, 100); err != nil {
		return err
	}
	if len(in.Scopes) == 0 || slices.ContainsFunc(in.Scopes, func(s server.Scope) bool { return !s.Valid() }) {
		return server.Invalid("invalid_scopes", "Choose at least one of these scopes: "+server.JoinScopes(server.Scopes, ", ")+".")
	}
	slices.Sort(in.Scopes)
	in.Scopes = slices.Compact(in.Scopes)
	if role == server.RoleViewer && !slices.Equal(in.Scopes, []server.Scope{server.ScopeReadLibrary}) {
		return server.Invalid("invalid_scopes", "A viewer can only open and run questions and dashboards, so no other scope is possible.")
	}
	return nil
}

var errOff = &server.APIError{Status: http.StatusForbidden, Code: "api_tokens_off", Message: "An administrator has not allowed access tokens."}

// created is the only answer that ever has the secret.
type created struct {
	Token  tokenBody `json:"token"`
	Secret string    `json:"secret"`
}

// createOwn makes a token with the access of the person who asks.
func (s *Service) createOwn(w http.ResponseWriter, r *http.Request) {
	var in struct{ input }
	if !server.ReadJSON(w, r, &in) {
		return
	}
	if err := in.validate(server.CurrentUser(r.Context()).Role); err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	s.create(w, r, in.input, personalPrefix, func(ctx context.Context, tx pgx.Tx, new newRow) error {
		return s.insertPersonal(ctx, tx, in.input, new, nil)
	})
}

// insertPersonal stores a token of the person who asks. application is the host of the one that gets it, if there is one.
func (s *Service) insertPersonal(ctx context.Context, tx pgx.Tx, in input, new newRow, application *string) error {
	user := server.CurrentUser(ctx)
	if err := in.validate(user.Role); err != nil { // It can be another one by now.
		return err
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO plotgres.api_tokens (id, token_hash, application_host, user_id, name, created_by, expires_at)
		VALUES ($1, $2, $3, $4, $5, $4, now() + make_interval(days => $6))`, new.id, new.hash, application, user.ID, in.Name, in.ExpiresInDays)
	if err != nil {
		return err
	}
	// The new one counts here in any case: agree says only after this that an application has to fetch it.
	return s.checkCount(ctx, tx, "t.user_id = $1 AND "+fetched, maxPersonal, user.ID)
}

// createService makes a token that belongs to nobody.
func (s *Service) createService(w http.ResponseWriter, r *http.Request) {
	var in struct {
		input
		Role   server.Role `json:"role"`
		Grants []struct {
			ConnectionID string       `json:"connection_id"`
			Access       access.Level `json:"access"`
		} `json:"grants"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	connections, levels := []string{}, []string{}
	err := func() error {
		if in.Role != server.RoleEditor && in.Role != server.RoleViewer {
			return server.Invalid("invalid_role", "The role must be editor or viewer. No token administers Plotgres.")
		}
		if err := in.validate(in.Role); err != nil {
			return err
		}
		for _, g := range in.Grants {
			id, err := access.ParseID(g.ConnectionID)
			if err != nil || slices.Contains(connections, id) {
				return errInvalidGrants
			}
			if !g.Access.Valid() || g.Access == access.None || in.Role == server.RoleViewer && g.Access != access.View {
				return server.Invalid("invalid_access", "The access must be view, explore or sql, and only view for the role viewer.")
			}
			connections, levels = append(connections, id), append(levels, string(g.Access))
		}
		return nil
	}()
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	s.create(w, r, in.input, servicePrefix, func(ctx context.Context, tx pgx.Tx, new newRow) error {
		if err := access.RequireAdministrator(ctx, tx, server.CurrentUser(ctx)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO plotgres.api_tokens (id, token_hash, role, name, created_by, expires_at)
			VALUES ($1, $2, $3, $4, $5, now() + make_interval(days => $6))`, new.id, new.hash, in.Role, in.Name, server.CurrentUser(ctx).ID, in.ExpiresInDays)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO plotgres.api_token_grants (token_id, connection_id, access)
			SELECT $1, c.id, g.access FROM unnest($2::uuid[], $3::text[]) AS g (connection_id, access) JOIN plotgres.connections c ON c.id = g.connection_id`,
			new.id, connections, levels)
		if err != nil {
			return err
		}
		if int(tag.RowsAffected()) != len(connections) {
			return errInvalidGrants
		}
		return s.checkCount(ctx, tx, "t.user_id IS NULL", maxService)
	})
}

var errInvalidGrants = server.Invalid("invalid_grants", "Name each connection once, and only connections that exist.")

// newRow is what a token has before anything is stored.
type newRow struct {
	id   string
	hash []byte
}

// checkCount refuses a token that is one too many of those for which a condition is true, whose alias is t. The caller holds the lock of create.
func (s *Service) checkCount(ctx context.Context, tx pgx.Tx, condition string, most int, args ...any) error {
	var count int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM plotgres.api_tokens t WHERE t.expires_at > now() AND "+condition, args...).Scan(&count); err != nil {
		return err
	}
	if count > most {
		return &server.APIError{Status: http.StatusConflict, Code: "too_many_tokens", Message: fmt.Sprintf("There can be at most %d tokens here. Revoke some first.", most)}
	}
	return nil
}

// create stores a token and answers with its secret. insert writes the row, apart from the scopes.
func (s *Service) create(w http.ResponseWriter, r *http.Request, in input, prefix string, insert func(context.Context, pgx.Tx, newRow) error) {
	secret := newToken(prefix)
	if token, ok := s.add(w, r, in, hashToken(secret), insert); ok {
		server.WriteJSON(w, http.StatusCreated, created{token, secret})
	}
}

// add stores a token, once the person proved who they are. If that fails, it answers the request.
func (s *Service) add(w http.ResponseWriter, r *http.Request, in input, hash []byte, insert func(context.Context, pgx.Tx, newRow) error) (token tokenBody, ok bool) {
	userID := server.CurrentUser(r.Context()).ID
	known, err := s.current(r.Context(), s.db)
	var password *string
	if err == nil && !known.Enabled {
		err = errOff
	}
	if err == nil {
		password, err = s.passwordOf(r.Context(), s.db, userID)
	}
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return token, false
	}
	if password != nil && !s.confirm(w, r, in.Password) {
		return token, false
	}
	err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx, err := s.recheck(tx, r)
		if err != nil {
			return err
		}
		// Someone who changes their password wants to end what others could make with the old one. Recheck has
		// locked the user, so that comes before or after this.
		if present, err := s.passwordOf(ctx, tx, userID); err != nil {
			return err
		} else if (present == nil) != (password == nil) || present != nil && *present != *password {
			return errPasswordChanged
		}
		// So that nobody gets more than the limit with several requests at once.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('plotgres tokens', 0))"); err != nil {
			return err
		}
		now, err := s.current(ctx, tx)
		if err != nil {
			return err
		}
		if !now.Enabled {
			return errOff
		}
		if in.ExpiresInDays < 1 || in.ExpiresInDays > now.MaxDays {
			return server.Invalid("invalid_expires_in_days", fmt.Sprintf("A token must expire after 1 to %d days.", now.MaxDays))
		}
		if err := deleteAbandoned(ctx, tx); err != nil {
			return err
		}
		row := newRow{hash: hash}
		if err := tx.QueryRow(ctx, "SELECT gen_random_uuid()::text").Scan(&row.id); err != nil {
			return err
		}
		if err := insert(ctx, tx, row); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO plotgres.api_token_scopes (token_id, scope) SELECT $1, unnest($2::text[])", row.id, in.Scopes); err != nil {
			return err
		}
		found, err := find(ctx, tx, "t.id = $2", nil, row.id)
		if err == nil {
			err = s.addPauses(ctx, tx, found)
		}
		if err != nil {
			return err
		}
		token = found[0]
		return record(ctx, tx, audit.TokenCreated, audit.CurrentUser(ctx), token)
	})
	if err != nil {
		server.WriteFailure(w, r, s.logger, fmt.Errorf("create a token: %w", err))
		return token, false
	}
	s.info(r, "token created", slog.String("token_id", token.ID))
	return token, true
}

// record says what a token could do, because that is gone with it.
func record(ctx context.Context, tx pgx.Tx, action audit.Action, actor *audit.Named, t tokenBody) error {
	change := func(field, value string) audit.Change {
		if action == audit.TokenRevoked {
			return audit.Change{Field: field, Old: &value}
		}
		return audit.Change{Field: field, New: &value}
	}
	changes := []audit.Change{change("scopes", server.JoinScopes(t.Scopes, ", ")), change("expires_at", t.ExpiresAt.UTC().Format(time.RFC3339))}
	if t.User != nil {
		changes = append(changes, change("owner", t.User.Name))
	} else {
		changes = append(changes, change("role", string(*t.Role)))
	}
	if t.Application != nil {
		changes = append(changes, change("application", *t.Application))
	}
	for _, g := range t.Grants {
		changes = append(changes, change("access", g.Connection.Name+": "+string(g.Access)))
	}
	return audit.Record(ctx, tx, audit.Event{Action: action, Actor: actor, Target: audit.Token(t.ID, t.Name), Changes: changes})
}

var errNotFound = &server.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such token. It may have been revoked already."}

func (s *Service) revokeOwn(r *http.Request) (any, error) {
	return nil, s.revoke(r, func(user server.User) (string, []any) { return "t.user_id = $2", []any{user.ID} })
}

func (s *Service) revokeAny(r *http.Request) (any, error) {
	return nil, s.revoke(r, func(server.User) (string, []any) { return "true", nil })
}

// revoke deletes a token. What it runs ends within about a second, see access.Ended.
func (s *Service) revoke(r *http.Request, whose func(server.User) (condition string, args []any)) error {
	id, err := access.PathID(r, "id")
	if err != nil {
		return errNotFound
	}
	err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx, err := s.recheck(tx, r)
		if err != nil {
			return err
		}
		condition, args := whose(server.CurrentUser(ctx))
		args = append([]any{id}, args...)
		var locked string
		err = tx.QueryRow(ctx, "SELECT t.id::text FROM plotgres.api_tokens t WHERE t.id = $1 AND "+condition+" FOR UPDATE", args...).Scan(&locked)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		found, err := find(ctx, tx, "t.id = $2", nil, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM plotgres.api_tokens WHERE id = $1", id); err != nil {
			return err
		}
		return record(ctx, tx, audit.TokenRevoked, audit.CurrentUser(ctx), found[0])
	})
	if err != nil {
		return fmt.Errorf("revoke a token: %w", err)
	}
	s.info(r, "token revoked", slog.String("token_id", id))
	return nil
}

// RevokeAllOf deletes the tokens of a person, because someone else could have made one. The transaction
// has locked the person, so none is made at the same time. It can be on a public route, or no request at
// all: then nobody is named as the one who did it.
func RevokeAllOf(ctx context.Context, tx pgx.Tx, userID string) error {
	found, err := find(ctx, tx, "t.user_id = $2", nil, userID)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM plotgres.api_tokens WHERE user_id = $1", userID); err != nil {
		return fmt.Errorf("revoke the tokens of a user: %w", err)
	}
	for _, t := range found {
		if t.Expired {
			continue // It did not end by this.
		}
		if err := record(ctx, tx, audit.TokenRevoked, audit.KnownUser(ctx), t); err != nil {
			return err
		}
	}
	return nil
}
