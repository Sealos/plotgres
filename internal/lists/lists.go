package lists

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
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	// maxOwned is how many lists one person can have, so that nobody fills the database.
	maxOwned = 200
	// shownRows is how many rows of a list its page has.
	shownRows = 100
)

// Questions is told in the transaction of a change that questions can have other rows now. It is the Service of the package
// questions, which is built on this one.
type Questions interface {
	// privateTo is the owner of a private list, which matters only for their private questions, or empty.
	ListChanged(ctx context.Context, tx pgx.Tx, connectionID, name, privateTo string) error
}

// Service manages the lists. Whoever may explore a connection may make lists there, and use those of the team and their own. Who
// may change them is in List.judge. Private ones are only for their owner, and nobody else learns that they exist.
type Service struct {
	*Store
	logger    *slog.Logger
	recheck   access.Recheck
	questions Questions
}

// New returns a Service.
func New(logger *slog.Logger, recheck access.Recheck, store *Store, questions Questions) *Service {
	return &Service{store, logger, recheck, questions}
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/lists", Access: server.Editor, Handler: s.handler(s.list)},
		{Method: http.MethodPost, Path: "/api/lists", Access: server.Editor, Handler: s.handler(s.create)},
		{Method: http.MethodPost, Path: "/api/lists/read", Access: server.Editor, Handler: http.HandlerFunc(s.read)},
		{Method: http.MethodGet, Path: "/api/lists/{id}", Access: server.Editor, Handler: s.handler(s.get)},
		{Method: http.MethodPut, Path: "/api/lists/{id}", Access: server.Editor, Handler: s.handler(s.replace)},
		{Method: http.MethodDelete, Path: "/api/lists/{id}", Access: server.Editor, Handler: s.handler(s.delete)},
		{Method: http.MethodPost, Path: "/api/lists/{id}/share", Access: server.Editor, Handler: s.handler(s.share)},
		{Method: http.MethodGet, Path: "/api/lists/{id}/usage", Access: server.Editor, Handler: s.handler(s.usage)},
	}
}

// errAnswered is for a request that has its answer already.
var errAnswered = errors.New("answered")

func (s *Service) handler(answer func(http.ResponseWriter, *http.Request) (any, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := answer(w, r)
		switch {
		case errors.Is(err, errAnswered):
		case err != nil:
			server.WriteFailure(w, r, s.logger, err)
		case body == nil:
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.PathValue("id") == "":
			server.WriteJSON(w, http.StatusCreated, body)
		default:
			server.WriteJSON(w, http.StatusOK, body)
		}
	})
}

type named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// List is a list as the API shows it.
type List struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Connection named     `json:"connection"`
	Private    bool      `json:"private"`
	Owner      named     `json:"owner"`
	Columns    []Column  `json:"columns"`
	RowCount   int       `json:"row_count"`
	Version    int       `json:"version"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	UpdatedBy  named     `json:"updated_by"`
	// MayChange is whether the user may replace, share and delete it.
	MayChange bool `json:"may_change"`
}

// judge notes what the user may do. Questions in SQL, public links and other sites rely on a list of the team, so exploring the
// connection is not enough to change what they show: it takes the owner, an administrator, or somebody who could change the SQL.
func (l List) judge(user server.User, level access.Level) List {
	l.MayChange = l.Owner.ID == user.ID || !l.Private && (user.Role == server.RoleAdministrator || level.Allows(access.SQL))
	return l
}

var errNotYours = &server.APIError{Status: http.StatusForbidden, Code: "forbidden",
	Message: "Only the owner of this list, administrators and people with the access SQL to its connection can change it. You can make a list of your own."}

// find returns the lists of these connections that a user may know about, or only one of them.
func find(ctx context.Context, db access.DB, user server.User, connections []string, only *string) ([]List, error) {
	rows, _ := db.Query(ctx, `
		SELECT l.id::text, l.name, o.id::text, o.name, l.is_private, u.id::text, u.name, e.id::text, e.name, l.row_count, l.version, l.created_at, l.updated_at,
			ARRAY(SELECT c.name FROM plotgres.list_columns c WHERE c.list_id = l.id ORDER BY c.position),
			ARRAY(SELECT c.type FROM plotgres.list_columns c WHERE c.list_id = l.id ORDER BY c.position)
		FROM plotgres.lists l
		JOIN plotgres.connections o ON o.id = l.connection_id
		JOIN plotgres.users u ON u.id = l.owner_id
		JOIN plotgres.users e ON e.id = l.updated_by
		WHERE l.connection_id = ANY ($1) AND (NOT l.is_private OR l.owner_id::text = $2) AND ($3::uuid IS NULL OR l.id = $3)
		ORDER BY l.name, lower(o.name), l.is_private, l.id`, connections, ownerOf(user), only)
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (l List, err error) {
		var names, types []string
		err = row.Scan(&l.ID, &l.Name, &l.Connection.ID, &l.Connection.Name, &l.Private, &l.Owner.ID, &l.Owner.Name, &l.UpdatedBy.ID, &l.UpdatedBy.Name,
			&l.RowCount, &l.Version, &l.CreatedAt, &l.UpdatedAt, &names, &types)
		for i := range names {
			l.Columns = append(l.Columns, Column{Name: names[i], Type: parameters.Type(types[i])})
		}
		return l, err
	})
	if err != nil {
		return nil, fmt.Errorf("find lists: %w", err)
	}
	return found, nil
}

// one returns a list that the user may use, access.ErrNotFound or access.ErrForbidden.
func one(ctx context.Context, db access.DB, user server.User, id string) (List, error) {
	levels, err := access.All(ctx, db, user)
	if err != nil {
		return List{}, err
	}
	found, err := find(ctx, db, user, levels.Allowing(access.View), &id)
	if err != nil {
		return List{}, err
	}
	if len(found) == 0 {
		return List{}, access.ErrNotFound
	}
	level := levels.Of(found[0].Connection.ID)
	return found[0].judge(user, level), level.Check(access.Explore)
}

func (s *Service) list(_ http.ResponseWriter, r *http.Request) (any, error) {
	user := server.CurrentUser(r.Context())
	levels, err := access.All(r.Context(), s.db, user)
	if err != nil {
		return nil, err
	}
	found, err := find(r.Context(), s.db, user, levels.Allowing(access.Explore), nil)
	for i, l := range found {
		found[i] = l.judge(user, levels.Of(l.Connection.ID))
	}
	return struct {
		Lists []List `json:"lists"`
	}{append([]List{}, found...)}, err
}

func (s *Service) get(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := access.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	var (
		found List
		keyID string
		data  []byte
	)
	err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) {
		if found, err = one(r.Context(), tx, server.CurrentUser(r.Context()), id); err != nil {
			return err
		}
		return tx.QueryRow(r.Context(), "SELECT key_id, data FROM plotgres.lists WHERE id = $1", id).Scan(&keyID, &data)
	})
	if err != nil {
		return nil, err
	}
	answer := struct {
		List
		// Rows are the first ones. They are null if the server does not have the key for them.
		Rows [][]*string `json:"rows"`
	}{List: found}
	cells, err := s.open(found.ID, found.Connection.ID, found.Version, keyID, data)
	if errors.Is(err, errUnreadable) || errors.Is(err, errNoKey) {
		return answer, nil
	}
	if err != nil {
		return nil, err
	}
	answer.Rows = make([][]*string, min(found.RowCount, shownRows))
	for n := range answer.Rows {
		for _, column := range cells {
			answer.Rows[n] = append(answer.Rows[n], column[n])
		}
	}
	return answer, nil
}

// read answers with what pasted text means. It stores nothing.
func (s *Service) read(w http.ResponseWriter, r *http.Request) {
	var in Pasted
	if !server.ReadJSON(w, r, &in) {
		return
	}
	reading, err := Read(in)
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, reading)
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		ConnectionID string `json:"connection_id"`
		Name         string `json:"name"`
		Private      bool   `json:"private"`
		Pasted
	}
	if !server.ReadJSON(w, r, &in) {
		return nil, errAnswered
	}
	if !validName.MatchString(in.Name) {
		return nil, server.Invalid("invalid_name", "The name of a list has 1 to 50 small letters without accents, digits and underscores, and does not start with a digit, because SQL uses it.")
	}
	connectionID, err := access.ParseID(in.ConnectionID)
	if err != nil {
		return nil, err
	}
	reading, err := readAll(in.Pasted)
	if err != nil {
		return nil, err
	}
	var saved List
	err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx, err := s.recheck(tx, r)
		if err != nil {
			return err
		}
		user := server.CurrentUser(ctx)
		if err := access.Require(ctx, tx, user, connectionID, access.Explore); err != nil {
			return err
		}
		if err := checkFree(ctx, tx, user, connectionID, in.Name); err != nil {
			return err
		}
		if !in.Private {
			if err := claim(ctx, tx, user, connectionID, in.Name); err != nil {
				return err
			}
		}
		var id string
		if err := tx.QueryRow(ctx, "SELECT gen_random_uuid()::text").Scan(&id); err != nil {
			return err
		}
		keyID, data, err := s.seal(id, connectionID, 1, reading.cells)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO plotgres.lists (id, connection_id, name, is_private, owner_id, updated_by, row_count, key_id, data)
			VALUES ($1, $2, $3, $4, $5, $5, $6, $7, $8)`, id, connectionID, in.Name, in.Private, user.ID, reading.RowCount, keyID, data); err != nil {
			return fmt.Errorf("store a list: %w", err)
		}
		saved, err = s.finish(ctx, tx, id, reading, audit.ListCreated)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.info(r, "list created", saved.ID)
	return saved, nil
}

// readAll reads a text that is complete and has no problems.
func readAll(in Pasted) (*Reading, error) {
	reading, err := Read(in)
	if err != nil {
		return nil, err
	}
	return reading, reading.Err()
}

// checkFree refuses a name that the user knows of, and too many lists. Two people who save at once wait for each other.
func checkFree(ctx context.Context, tx pgx.Tx, user server.User, connectionID, name string) error {
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('plotgres lists of ' || $1, 0))", connectionID); err != nil {
		return fmt.Errorf("lock the lists of a connection: %w", err)
	}
	var (
		isTaken bool
		owned   int
	)
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT FROM plotgres.lists WHERE connection_id = $1 AND name = $2 AND (NOT is_private OR owner_id = $3)),
			(SELECT count(*) FROM plotgres.lists WHERE owner_id = $3)`, connectionID, name, user.ID).Scan(&isTaken, &owned)
	switch {
	case err != nil:
		return fmt.Errorf("look for a list with the same name: %w", err)
	case isTaken:
		return &server.APIError{Status: http.StatusConflict, Code: "name_taken", Message: fmt.Sprintf("There is a list called %s on this connection already. Replace that one, or choose another name.", name)}
	case owned >= maxOwned:
		return server.Invalid("too_many_lists", fmt.Sprintf("You have %d lists, which is the most that one person can have. Delete some first.", owned))
	}
	return nil
}

// claim makes a name one of the team. Whoever could not have replaced a list of the team cannot bring one back that is deleted,
// because questions can still have its name, and would change with it. Everybody here could see that list, so the answer is no
// secret. Whether a question has the name is none of it: it could be a question that the user must not know of.
func claim(ctx context.Context, tx pgx.Tx, user server.User, connectionID, name string) error {
	level, err := access.On(ctx, tx, user, connectionID)
	if err != nil {
		return err
	}
	if level.Allows(access.SQL) {
		if _, err := tx.Exec(ctx, "DELETE FROM plotgres.former_lists WHERE connection_id = $1 AND name = $2", connectionID, name); err != nil {
			return fmt.Errorf("take the name of an earlier list: %w", err)
		}
		return nil
	}
	var wasTeams bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM plotgres.former_lists WHERE connection_id = $1 AND name = $2)", connectionID, name).Scan(&wasTeams); err != nil {
		return fmt.Errorf("look for an earlier list with the same name: %w", err)
	}
	if wasTeams {
		return &server.APIError{Status: http.StatusConflict, Code: "name_used",
			Message: fmt.Sprintf("The team had a list called %s on this connection before. Only people with the access SQL can make a list of the team with this name again. Choose another name, or ask one of them.", name)}
	}
	return nil
}

// finish writes the columns of a list, and does what belongs to each change of its rows.
func (s *Service) finish(ctx context.Context, tx pgx.Tx, id string, reading *Reading, action audit.Action) (List, error) {
	batch := &pgx.Batch{}
	batch.Queue("DELETE FROM plotgres.list_columns WHERE list_id = $1", id)
	for i, c := range reading.Columns {
		batch.Queue("INSERT INTO plotgres.list_columns (list_id, position, name, type, is_unique) VALUES ($1, $2, $3, $4, $5)",
			id, i+1, c.Name, c.Type, isUnique(c.Type, reading.cells[i]))
	}
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return List{}, fmt.Errorf("store the columns of a list: %w", err)
	}
	saved, err := one(ctx, tx, server.CurrentUser(ctx), id)
	if err == nil {
		err = s.changed(ctx, tx, saved, action)
	}
	return saved, err
}

// isUnique reports whether no two rows have the same value, as PostgreSQL compares them.
func isUnique(t parameters.Type, cells []*string) bool {
	seen := make(map[string]bool, len(cells))
	for _, cell := range cells {
		if cell == nil {
			continue // It is equal to nothing.
		}
		value := *cell
		if t == parameters.Number && strings.Contains(value, ".") { // 1.50 and 1.5 are equal.
			value = strings.TrimSuffix(strings.TrimRight(value, "0"), ".")
		}
		if isNumber(t) && value == "-0" {
			value = "0"
		}
		if seen[value] {
			return false
		}
		seen[value] = true
	}
	return true
}

// changed records an event, and tells the questions. The name of a private list is only for its owner.
func (s *Service) changed(ctx context.Context, tx pgx.Tx, l List, action audit.Action) error {
	name := l.Name
	if l.Private {
		name = "(private)"
	}
	err := audit.Record(ctx, tx, audit.Event{Action: action, Actor: audit.CurrentUser(ctx), Target: audit.List(l.ID, name),
		Connection: &audit.Named{ID: l.Connection.ID, Name: l.Connection.Name}})
	if err != nil {
		return err
	}
	privateTo := ""
	if l.Private {
		privateTo = l.Owner.ID
	}
	return s.questions.ListChanged(ctx, tx, l.Connection.ID, l.Name, privateTo)
}

// change runs f for a list that the user may change now.
func (s *Service) change(r *http.Request, event string, f func(ctx context.Context, tx pgx.Tx, l List) error) error {
	id, err := access.PathID(r, "id")
	if err != nil {
		return err
	}
	err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx, err := s.recheck(tx, r)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT FROM plotgres.lists WHERE id = $1 FOR UPDATE", id); err != nil {
			return fmt.Errorf("lock a list: %w", err)
		}
		found, err := one(ctx, tx, server.CurrentUser(ctx), id)
		if err != nil {
			return err
		}
		if !found.MayChange {
			return errNotYours
		}
		return f(ctx, tx, found)
	})
	if err == nil {
		s.info(r, event, id)
	}
	return err
}

// replace puts other rows into a list. Its name, its connection and its owner stay.
func (s *Service) replace(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		// Version is the one that was on the screen.
		Version int `json:"version"`
		Pasted
	}
	if !server.ReadJSON(w, r, &in) {
		return nil, errAnswered
	}
	reading, err := readAll(in.Pasted)
	if err != nil {
		return nil, err
	}
	var saved List
	err = s.change(r, "list replaced", func(ctx context.Context, tx pgx.Tx, l List) error {
		if l.Version != in.Version {
			return &server.APIError{Status: http.StatusConflict, Code: "version_conflict", Message: "Someone else replaced this list in the meantime. Load it again to see the changes."}
		}
		keyID, data, err := s.seal(l.ID, l.Connection.ID, l.Version+1, reading.cells)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE plotgres.lists SET version = version + 1, row_count = $2, key_id = $3, data = $4, updated_at = now(), updated_by = $5 WHERE id = $1`,
			l.ID, reading.RowCount, keyID, data, server.CurrentUser(ctx).ID); err != nil {
			return fmt.Errorf("replace a list: %w", err)
		}
		saved, err = s.finish(ctx, tx, l.ID, reading, audit.ListReplaced)
		return err
	})
	return saved, err
}

func (s *Service) delete(_ http.ResponseWriter, r *http.Request) (any, error) {
	return nil, s.change(r, "list deleted", func(ctx context.Context, tx pgx.Tx, l List) error {
		if _, err := tx.Exec(ctx, "DELETE FROM plotgres.lists WHERE id = $1", l.ID); err != nil {
			return fmt.Errorf("delete a list: %w", err)
		}
		if !l.Private {
			if _, err := tx.Exec(ctx, "INSERT INTO plotgres.former_lists (connection_id, name) VALUES ($1, $2) ON CONFLICT DO NOTHING", l.Connection.ID, l.Name); err != nil {
				return fmt.Errorf("remember the name of a list: %w", err)
			}
		}
		return s.changed(ctx, tx, l, audit.ListDeleted)
	})
}

// share gives a private list to the team. There is no way back, because questions of others can use it from then on.
func (s *Service) share(_ http.ResponseWriter, r *http.Request) (any, error) {
	var saved List
	err := s.change(r, "list shared", func(ctx context.Context, tx pgx.Tx, l List) (err error) {
		if !l.Private {
			saved = l
			return nil
		}
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('plotgres lists of ' || $1, 0))", l.Connection.ID); err != nil {
			return fmt.Errorf("lock the lists of a connection: %w", err)
		}
		var isTaken bool
		err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM plotgres.lists WHERE connection_id = $1 AND name = $2 AND NOT is_private)", l.Connection.ID, l.Name).Scan(&isTaken)
		if err != nil {
			return fmt.Errorf("look for a list with the same name: %w", err)
		}
		if isTaken {
			return &server.APIError{Status: http.StatusConflict, Code: "name_taken", Message: fmt.Sprintf("The team has a list called %s on this connection already.", l.Name)}
		}
		if err := claim(ctx, tx, server.CurrentUser(ctx), l.Connection.ID, l.Name); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE plotgres.lists SET is_private = false WHERE id = $1", l.ID); err != nil {
			return fmt.Errorf("share a list: %w", err)
		}
		if saved, err = one(ctx, tx, server.CurrentUser(ctx), l.ID); err != nil {
			return err
		}
		return s.changed(ctx, tx, saved, audit.ListShared)
	})
	return saved, err
}

// outsideUse is a dashboard that people outside see, and that shows something of a list.
type outsideUse struct {
	named
	PublicLink bool `json:"public_link"`
	Embedded   bool `json:"embedded"`
}

// usingQuestion is a question that stops without a list.
type usingQuestion struct {
	named
	// GivesEvents is whether charts show its rows as events, as far as the user knows.
	GivesEvents bool `json:"gives_events"`
}

// usage answers with the questions that read a list, also through others, of those that the user may know about. That others
// have some is not told, as everywhere. It also has the dashboards that show them to people outside, which are all of the team.
func (s *Service) usage(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := access.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	answer := struct {
		Questions  []usingQuestion `json:"questions"`
		Dashboards []outsideUse    `json:"dashboards"`
	}{[]usingQuestion{}, []outsideUse{}}
	err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx, user := r.Context(), server.CurrentUser(r.Context())
		l, err := one(ctx, tx, user, id)
		if err != nil {
			return err
		}
		// A question of the team never reads a private list, even if it has the same name. Those that the user may not know of are
		// left out at once, so that no dashboard is named because of them: whoever makes a list could try names with that.
		rows, _ := tx.Query(ctx, `
			SELECT q.id::text FROM plotgres.question_lists u JOIN plotgres.questions q ON q.id = u.question_id
			WHERE q.connection_id = $1 AND u.name = $2 AND `+library.Listed("q", "$4")+` AND (NOT $3 OR q.folder_id IS NULL)`,
			l.Connection.ID, l.Name, l.Private, user.ID)
		using, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return fmt.Errorf("find the questions that read a list: %w", err)
		}
		readers, err := library.ReadersOf(ctx, tx, using...)
		if err != nil {
			return err
		}
		// All are on this connection, which the user may explore.
		rows, _ = tx.Query(ctx, `
			SELECT q.id::text, q.name, EXISTS (SELECT FROM plotgres.event_questions e WHERE e.question_id = q.id AND (e.folder_id IS NOT NULL OR e.owner_id = $2))
			FROM plotgres.questions q WHERE q.id = ANY ($1::uuid[]) AND `+library.Listed("q", "$2")+" ORDER BY lower(q.name), q.id", slices.Concat(using, readers), user.ID)
		found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (q usingQuestion, err error) {
			return q, row.Scan(&q.ID, &q.Name, &q.GivesEvents)
		})
		if err != nil {
			return fmt.Errorf("find the questions that read a list: %w", err)
		}
		answer.Questions = append(answer.Questions, found...)
		known := make([]string, len(found))
		for i, q := range found {
			known[i] = q.ID
		}
		rows, _ = tx.Query(ctx, `
			SELECT * FROM (
				SELECT d.id::text, d.name, EXISTS (SELECT FROM plotgres.share_links l WHERE l.dashboard_id = d.id) AS linked, EXISTS (SELECT FROM plotgres.embeds e WHERE e.dashboard_id = d.id) AS embedded
				FROM plotgres.dashboards d
				WHERE d.folder_id IS NOT NULL AND d.archived_at IS NULL AND (
					EXISTS (SELECT FROM plotgres.cards c WHERE c.dashboard_id = d.id AND c.question_id = ANY ($1::uuid[]))
					OR EXISTS (SELECT FROM plotgres.choice_lists cl JOIN plotgres.dashboard_filters f ON f.id = cl.filter_id WHERE f.dashboard_id = d.id AND cl.list_question_id = ANY ($1::uuid[])))
			) AS shown WHERE linked OR embedded ORDER BY lower(name), id`, known)
		outside, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (o outsideUse, err error) {
			err = row.Scan(&o.ID, &o.Name, &o.PublicLink, &o.Embedded)
			return o, err
		})
		if err != nil {
			return fmt.Errorf("find who outside sees a list: %w", err)
		}
		answer.Dashboards = append(answer.Dashboards, outside...)
		return nil
	})
	return answer, err
}

func (s *Service) info(r *http.Request, event, id string) {
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, event, append(server.RequestAttrs(r.Context()),
		slog.String("actor_id", server.CurrentUser(r.Context()).ID), slog.String("list_id", id))...)
}
