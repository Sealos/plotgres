// Package questions owns saved queries, with their parameters and how their
// result is drawn.
package questions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// MaxSQLLength is in characters.
const MaxSQLLength = 100_000

// Kind says how a question was written.
type Kind string

// The values are the ones stored in the metadata database.
const (
	KindSQL     Kind = "sql"
	KindBuilder Kind = "builder"
)

// Editing returns the level that is needed to change a question of this kind,
// and to see its SQL or its definition.
func (k Kind) Editing() access.Level {
	if k == KindBuilder {
		return access.Explore
	}
	// Unknown kinds need the highest level.
	return access.SQL
}

// Named is something with a name, as the API refers to it.
type Named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Question is a saved query as the API shows it.
type Question struct {
	ID          string       `json:"id"`
	Connection  Named        `json:"connection"`
	Access      access.Level `json:"access"` // of the user on the connection
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Kind        Kind         `json:"kind"`
	// SQL is that of a question of KindSQL. It is nil if the user may not see it.
	SQL *string `json:"sql,omitempty"`
	// Definition is that of a question of KindBuilder. It is nil if the user may not see it.
	Definition    *builder.Definition    `json:"definition,omitempty"`
	Parameters    []parameters.Parameter `json:"parameters"`
	Visualization Visualization          `json:"visualization"`
	Version       int                    `json:"version"`
	CreatedBy     Named                  `json:"created_by"`
	// FolderID is library.Personal if only the owner and administrators may know about the question.
	FolderID  string    `json:"folder_id"`
	Owner     Named     `json:"owner"`
	Tags      []string  `json:"tags"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// Scheduled is whether the results are stored, see the package results.
	Scheduled bool `json:"scheduled"`
}

// UsedParameters leaves out the parameters that nothing uses, such as those in a part of the
// SQL that is commented out. The question must come from Open.
func (q Question) UsedParameters() ([]parameters.Parameter, error) {
	if q.Kind != KindBuilder {
		template, err := parameters.Parse(*q.SQL)
		return template.Used(q.Parameters), err
	}
	used := []parameters.Parameter{}
	for _, p := range q.Parameters {
		if slices.ContainsFunc(q.Definition.Filters, func(f builder.Filter) bool { return f.Parameter == p.Name }) {
			used = append(used, p)
		}
	}
	return used, nil
}

// For adds the user's level, and removes what it does not allow to see.
func (q Question) For(level access.Level) Question {
	q.Access = level
	if !level.Allows(q.Kind.Editing()) {
		q.SQL, q.Definition = nil, nil
	}
	return q
}

// Service manages questions in the metadata database.
type Service struct {
	db       *pgxpool.Pool
	logger   *slog.Logger
	recheck  access.Recheck
	compiler *Compiler
	results  Results
}

// Results is told when what is stored for a question is not its answer any more, in the
// transaction of the change. It is the Service of the package results.
type Results interface {
	// QuestionChanged is called after a question began to ask something else.
	QuestionChanged(ctx context.Context, tx pgx.Tx, questionID string) error
	// QuestionDeleted is called before a question is deleted.
	QuestionDeleted(ctx context.Context, tx pgx.Tx, questionID string) error
}

// New returns a Service.
func New(db *pgxpool.Pool, logger *slog.Logger, recheck access.Recheck, catalogs Catalogs, results Results) *Service {
	return &Service{db, logger, recheck, newCompiler(catalogs), results}
}

// Compiler returns what turns built questions into SQL.
func (s *Service) Compiler() *Compiler { return s.compiler }

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return append(s.builderRoutes(), []server.Route{
		{Method: http.MethodGet, Path: "/api/questions", Access: server.SignedIn, Handler: http.HandlerFunc(s.list)},
		{Method: http.MethodPost, Path: "/api/questions", Access: server.Editor, Handler: http.HandlerFunc(s.create)},
		{Method: http.MethodGet, Path: "/api/questions/{id}", Access: server.SignedIn, Handler: http.HandlerFunc(s.get)},
		{Method: http.MethodPut, Path: "/api/questions/{id}", Access: server.Editor, Handler: http.HandlerFunc(s.update)},
		{Method: http.MethodDelete, Path: "/api/questions/{id}", Access: server.Editor, Handler: http.HandlerFunc(s.delete)},
	}...)
}

// MaySee reports whether a user with this level on its connection may know about the question. Everyone who
// got it from Find has to ask.
func (q Question) MaySee(user server.User, level access.Level) bool {
	return level.Allows(access.View) && library.MaySee(user, q.FolderID, q.Owner.ID)
}

// Find returns the questions with these identifiers, without their SQL and definitions,
// because those of many questions are long. The caller asks Question.MaySee and applies
// Question.For. For db, see Open.
func Find(ctx context.Context, db access.DB, ids ...string) (map[string]Question, error) {
	return find(ctx, db, false, ids...)
}

func find(ctx context.Context, db access.DB, withSQL bool, ids ...string) (map[string]Question, error) {
	found := make(map[string]Question, len(ids))
	rows, _ := db.Query(ctx, `
		SELECT q.id, c.id, c.name, q.name, q.description, q.kind, CASE WHEN $2 THEN q.sql END, q.version, u.id, u.name, `+library.FolderOf("q")+`, o.id, o.name, `+library.TagsOf(library.Question, "q.id")+`, q.created_at, q.updated_at,
			EXISTS (SELECT FROM plotgres.question_schedules s WHERE s.question_id = q.id), `+visualizationColumns+`
		FROM plotgres.questions q
		JOIN plotgres.connections c ON c.id = q.connection_id
		JOIN plotgres.users u ON u.id = q.created_by
		JOIN plotgres.users o ON o.id = `+library.OwnerOf("q")+`
		JOIN plotgres.visualizations v ON v.question_id = q.id
		WHERE q.id = ANY ($1)`, ids, withSQL)
	var q Question
	_, err := pgx.ForEachRow(rows, append([]any{&q.ID, &q.Connection.ID, &q.Connection.Name, &q.Name, &q.Description, &q.Kind, &q.SQL,
		&q.Version, &q.CreatedBy.ID, &q.CreatedBy.Name, &q.FolderID, &q.Owner.ID, &q.Owner.Name, &q.Tags, &q.CreatedAt, &q.UpdatedAt, &q.Scheduled}, q.Visualization.fields()...), func() error {
		q.Parameters, q.Visualization.Series = []parameters.Parameter{}, []Series{}
		found[q.ID] = q
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find questions: %w", err)
	}

	var (
		id string
		p  parameters.Parameter
	)
	rows, _ = db.Query(ctx, `
		SELECT question_id, name, label, type, default_value, required
		FROM plotgres.question_parameters WHERE question_id = ANY ($1) ORDER BY question_id, position`, ids)
	_, err = pgx.ForEachRow(rows, []any{&id, &p.Name, &p.Label, &p.Type, &p.DefaultValue, &p.Required}, func() error {
		// Created since the first statement if it is not there.
		if q, ok := found[id]; ok {
			q.Parameters = append(q.Parameters, p)
			found[id] = q
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find parameters: %w", err)
	}
	return found, findSeries(ctx, db, ids, found)
}

// Open returns a question that the user may see and run, and their level on its
// connection. db must be a snapshot or a transaction that locked the question,
// so that the parts belong together.
func Open(ctx context.Context, db access.DB, user server.User, id string) (Question, access.Level, error) {
	return findWith(ctx, db, user, id, func(Question) access.Level { return access.View })
}

// findWith returns a question if the user has the level that needed names.
func findWith(ctx context.Context, db access.DB, user server.User, id string, needed func(Question) access.Level) (Question, access.Level, error) {
	found, err := find(ctx, db, true, id)
	if err != nil {
		return Question{}, access.None, err
	}
	q, ok := found[id]
	if !ok {
		return Question{}, access.None, access.ErrNotFound
	}
	if q.Kind == KindBuilder {
		if q.Definition, err = findDefinition(ctx, db, id); err != nil {
			return Question{}, access.None, err
		}
	}
	level, err := access.On(ctx, db, user, q.Connection.ID)
	if err != nil {
		return Question{}, access.None, err
	}
	if !q.MaySee(user, level) {
		return Question{}, access.None, access.ErrNotFound
	}
	return q, level, level.Check(needed(q))
}

// listed is a question in the list. It leaves out what only its own page needs.
type listed struct {
	ID                string       `json:"id"`
	Connection        Named        `json:"connection"`
	Access            access.Level `json:"access"`
	Name              string       `json:"name"`
	Description       string       `json:"description"`
	Kind              Kind         `json:"kind"`
	VisualizationType ChartType    `json:"visualization_type"`
	CreatedBy         Named        `json:"created_by"`
	FolderID          string       `json:"folder_id"`
	Owner             Named        `json:"owner"`
	Tags              []string     `json:"tags"`
	UpdatedAt         time.Time    `json:"updated_at"`
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	questions, err := func() ([]listed, error) {
		levels, err := access.All(ctx, s.db, server.CurrentUser(ctx))
		if err != nil {
			return nil, err
		}
		rows, _ := s.db.Query(ctx, `
			SELECT q.id, c.id, c.name, q.name, q.description, q.kind, v.type, u.id, u.name, `+library.FolderOf("q")+`, o.id, o.name, `+library.TagsOf(library.Question, "q.id")+`, q.updated_at
			FROM plotgres.questions q
			JOIN plotgres.connections c ON c.id = q.connection_id
			JOIN plotgres.users u ON u.id = q.created_by
			JOIN plotgres.users o ON o.id = `+library.OwnerOf("q")+`
			JOIN plotgres.visualizations v ON v.question_id = q.id
			WHERE q.connection_id = ANY ($1) AND `+library.Listed("q", "$2")+`
			ORDER BY lower(q.name), q.id`, levels.Allowing(access.View), server.CurrentUser(ctx).ID)
		questions, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (q listed, err error) {
			err = row.Scan(&q.ID, &q.Connection.ID, &q.Connection.Name, &q.Name, &q.Description, &q.Kind, &q.VisualizationType,
				&q.CreatedBy.ID, &q.CreatedBy.Name, &q.FolderID, &q.Owner.ID, &q.Owner.Name, &q.Tags, &q.UpdatedAt)
			q.Access = levels.Of(q.Connection.ID)
			return q, err
		})
		if err != nil {
			return nil, fmt.Errorf("list questions: %w", err)
		}
		return questions, nil
	}()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Questions []listed `json:"questions"`
	}{questions})
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) {
	id, err := access.PathID(r, "id")
	var (
		q     Question
		level access.Level
	)
	if err == nil {
		err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) {
			q, level, err = Open(r.Context(), tx, server.CurrentUser(r.Context()), id)
			return err
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, q.For(level))
}

// input is a question as an editor sends it.
type input struct {
	ConnectionID  string                 `json:"connection_id"`
	Name          string                 `json:"name"`
	Description   string                 `json:"description"`
	Kind          Kind                   `json:"kind"`
	SQL           *string                `json:"sql"`
	Definition    *builder.Definition    `json:"definition"`
	Parameters    []parameters.Parameter `json:"parameters"`
	Visualization Visualization          `json:"visualization"`
	// FolderID is where a new question goes, or empty for the folder at the top. It is ignored for others,
	// which are moved with the library.
	FolderID string `json:"folder_id"`
	// Tags stay as they are if they are left out.
	Tags *[]string `json:"tags"`
	// Version is the one that was edited. It is ignored for a new question.
	Version int `json:"version"`
}

var errVersionConflict = &server.APIError{Status: http.StatusConflict, Code: "version_conflict",
	Message: "Someone else changed this question in the meantime. Load it again to see the changes."}

func (in *input) validate() error {
	in.Name = strings.TrimSpace(in.Name)
	if err := errors.Join(
		server.CheckLine("name", in.Name, 1, 200),
		server.CheckText("description", in.Description, 0, 2000),
	); err != nil {
		return err
	}
	if in.Tags != nil {
		tags, err := library.CleanTags(*in.Tags)
		if err != nil {
			return err
		}
		in.Tags = &tags
	}
	if err := in.validateQuery(); err != nil {
		return err
	}
	return in.Visualization.validate()
}

func (in *input) validateQuery() error {
	switch in.Kind {
	case KindSQL:
		if in.Definition != nil {
			return server.Invalid("invalid_kind", "A question of the kind sql has no definition.")
		}
		sql := ""
		if in.SQL != nil {
			sql = *in.SQL
		}
		template, err := ParseSQL(sql)
		if err != nil {
			return err
		}
		return template.Check(in.Parameters)
	case KindBuilder:
		if in.SQL != nil {
			return server.Invalid("invalid_kind", "The SQL of a question of the kind builder is made from its definition.")
		}
		return CheckDefinition(in.Definition, in.Parameters)
	}
	return server.Invalid("invalid_kind", "The kind of a question must be sql or builder.")
}

// compileInput makes sure that a built question works when it is saved. If only its name or
// its chart changes, the database is not asked: it may have changed, or be away. The access
// of the user comes first, because problems tell what the database has.
func (s *Service) compileInput(r *http.Request, in input) error {
	if in.Kind != KindBuilder {
		return nil
	}
	return s.recheck.Read(r, s.db, in.ConnectionID, in.Kind.Editing(), func(r *http.Request, _ access.Level) error {
		return s.compileBuilt(r, in)
	})
}

func (s *Service) compileBuilt(r *http.Request, in input) error {
	if asksTheSame, err := s.asksTheSame(r, in); err != nil || asksTheSame {
		return err
	}
	query, err := s.compiler.Compile(r, in.ConnectionID, *in.Definition, in.Parameters)
	if problems := new(Problems); errors.As(err, problems) {
		return problems.APIError(in.Kind.Editing())
	}
	if err != nil {
		return err
	}
	// Dashboards run it with its defaults, so these have to fit the columns too.
	defaults := map[string]string{}
	for _, p := range in.Parameters {
		if p.DefaultValue != nil {
			defaults[p.Name] = *p.DefaultValue
		}
	}
	_, err = bind(query, defaults)
	return err
}

// asksTheSame reports whether a built question is saved with what it already asks.
func (s *Service) asksTheSame(r *http.Request, in input) (bool, error) {
	if r.Method != http.MethodPut {
		return false, nil // It is a new one.
	}
	id, err := access.PathID(r, "id")
	if err != nil {
		return false, err
	}
	var q Question
	err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) {
		q, _, err = Open(r.Context(), tx, server.CurrentUser(r.Context()), id)
		return err
	})
	if err != nil {
		return false, err
	}
	return sameQuery(q, in)
}

// sameQuery reports whether a change leaves alone what a question asks, and with which
// defaults. Its labels do not matter.
func sameQuery(q Question, in input) (bool, error) {
	// As JSON, in which it does not matter whether an empty list is nil.
	saved, err := json.Marshal([]any{q.Connection.ID, q.SQL, q.Definition, withoutLabels(q.Parameters)})
	if err != nil {
		return false, err
	}
	next, err := json.Marshal([]any{in.ConnectionID, in.SQL, in.Definition, withoutLabels(in.Parameters)})
	return bytes.Equal(saved, next), err
}

func withoutLabels(declared []parameters.Parameter) []parameters.Parameter {
	unlabelled := append([]parameters.Parameter{}, declared...)
	for i := range unlabelled {
		unlabelled[i].Label = ""
	}
	return unlabelled
}

// ParseSQL validates SQL that a person wrote.
func ParseSQL(sql string) (parameters.Template, error) {
	if strings.TrimSpace(sql) == "" {
		return parameters.Template{}, server.Invalid("invalid_sql", "Write a query first.")
	}
	if err := server.CheckText("sql", sql, 1, MaxSQLLength); err != nil {
		return parameters.Template{}, err
	}
	return parameters.Parse(sql)
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	s.save(w, r, http.StatusCreated, "question created", func(ctx context.Context, tx pgx.Tx, in input) (id string, err error) {
		folderID, err := library.Place(ctx, tx, in.FolderID)
		if err != nil {
			return "", err
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO plotgres.questions (connection_id, name, description, kind, sql, folder_id, created_by, owner_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $7) RETURNING id`,
			in.ConnectionID, in.Name, in.Description, in.Kind, in.SQL, folderID, server.CurrentUser(ctx).ID).Scan(&id)
		return id, err
	})
}

func (s *Service) update(w http.ResponseWriter, r *http.Request) {
	s.save(w, r, http.StatusOK, "question updated", func(ctx context.Context, tx pgx.Tx, in input) (string, error) {
		q, err := lockForEditing(ctx, tx, r)
		if err != nil {
			return "", err
		}
		if q.Version != in.Version {
			return "", errVersionConflict
		}
		if q.Kind != in.Kind {
			return "", server.Invalid("invalid_kind", "The kind of a question cannot change. Save a new question instead.")
		}
		same, err := sameQuery(q, in)
		if err != nil {
			return "", err
		}
		_, err = tx.Exec(ctx, `
			UPDATE plotgres.questions
			SET connection_id = $2, name = $3, description = $4, sql = $5, version = version + 1, updated_at = now(),
				query_version = query_version + CASE WHEN $6 THEN 0 ELSE 1 END
			WHERE id = $1`, q.ID, in.ConnectionID, in.Name, in.Description, in.SQL, same)
		if err == nil && !same {
			err = s.results.QuestionChanged(ctx, tx, q.ID)
		}
		return q.ID, err
	})
}

// lockForEditing returns the question of the path if the user may change it. It
// makes other changes wait until the transaction ends.
func lockForEditing(ctx context.Context, tx pgx.Tx, r *http.Request) (Question, error) {
	id, err := access.PathID(r, "id")
	if err != nil {
		return Question{}, err
	}
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.questions WHERE id = $1 FOR UPDATE", id); err != nil {
		return Question{}, fmt.Errorf("lock question: %w", err)
	}
	q, _, err := findWith(ctx, tx, server.CurrentUser(ctx), id, func(q Question) access.Level { return q.Kind.Editing() })
	return q, err
}

// save writes a question. write stores its own row, after the user's level on the
// connection it is or becomes part of was checked.
func (s *Service) save(w http.ResponseWriter, r *http.Request, status int, event string,
	write func(ctx context.Context, tx pgx.Tx, in input) (id string, err error)) {
	var in input
	if !server.ReadJSON(w, r, &in) {
		return
	}
	level := access.None
	saved, err := func() (saved Question, err error) {
		if err := in.validate(); err != nil {
			return saved, err
		}
		if in.ConnectionID, err = access.ParseID(in.ConnectionID); err != nil {
			return saved, err
		}
		if err := s.compileInput(r, in); err != nil {
			return saved, err
		}
		err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
			ctx, err := s.recheck(tx, r)
			if err != nil {
				return err
			}
			user := server.CurrentUser(ctx)
			// The lock keeps the connection from being deleted until the end.
			if _, err := tx.Exec(ctx, "SELECT FROM plotgres.connections WHERE id = $1 FOR KEY SHARE", in.ConnectionID); err != nil {
				return err
			}
			if err := access.Require(ctx, tx, user, in.ConnectionID, in.Kind.Editing()); err != nil {
				return err
			}
			id, err := write(ctx, tx, in)
			if err != nil {
				return err
			}
			if err := writeParts(ctx, tx, id, in); err != nil {
				return err
			}
			if in.Tags != nil {
				if err := library.WriteTags(ctx, tx, library.Question, id, *in.Tags); err != nil {
					return err
				}
			}
			saved, level, err = Open(ctx, tx, user, id)
			return err
		})
		return saved, err
	}()
	if err != nil {
		s.fail(w, r, fmt.Errorf("save question: %w", err))
		return
	}
	s.info(r, event, saved.ID)
	server.WriteJSON(w, status, saved.For(level))
}

// writeParts replaces the definition, the parameters and the visualization.
func writeParts(ctx context.Context, tx pgx.Tx, id string, in input) error {
	batch := &pgx.Batch{}
	queueRemoval(batch, id)
	batch.Queue("DELETE FROM plotgres.question_parameters WHERE question_id = $1", id)
	for i, p := range in.Parameters {
		batch.Queue(`INSERT INTO plotgres.question_parameters (question_id, position, name, label, type, default_value, required)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, id, i+1, p.Name, p.Label, p.Type, p.DefaultValue, p.Required)
	}
	if in.Definition != nil {
		queueDefinition(batch, id, *in.Definition)
	}
	in.Visualization.queue(batch, id)
	return tx.SendBatch(ctx, batch).Close()
}

func (s *Service) delete(w http.ResponseWriter, r *http.Request) {
	var id string
	err := store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx, err := s.recheck(tx, r)
		if err != nil {
			return err
		}
		q, err := lockForEditing(ctx, tx, r)
		if err != nil {
			return err
		}
		id = q.ID
		if err := s.results.QuestionDeleted(ctx, tx, id); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "DELETE FROM plotgres.questions WHERE id = $1", id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			Action: audit.QuestionDeleted, Actor: audit.CurrentUser(ctx), Target: audit.Question(id, q.Name),
			Connection: &audit.Named{ID: q.Connection.ID, Name: q.Connection.Name},
		})
	})
	if err != nil {
		s.fail(w, r, fmt.Errorf("delete question: %w", err))
		return
	}
	s.info(r, "question deleted", id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) fail(w http.ResponseWriter, r *http.Request, err error) {
	server.WriteFailure(w, r, s.logger, err)
}

func (s *Service) info(r *http.Request, event, id string) {
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, event, append(server.RequestAttrs(r.Context()),
		slog.String("actor_id", server.CurrentUser(r.Context()).ID), slog.String("question_id", id))...)
}
