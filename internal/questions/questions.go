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
	"github.com/Sealos/plotgres/internal/calendar"
	"github.com/Sealos/plotgres/internal/choices"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/lists"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/versions"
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

// NamedOrNil is for what a LEFT JOIN found.
func NamedOrNil(id, name *string) *Named {
	if id == nil {
		return nil
	}
	return &Named{*id, *name}
}

// Question is a saved query as the API shows it.
type Question struct {
	ID          string       `json:"id"`
	Connection  Named        `json:"connection"`
	Access      access.Level `json:"access"` // of the user on the connection
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Kind        Kind         `json:"kind"`
	// Lists are those that its SQL reads and this user may use, see the package lists. The ones of a built question are in its
	// definition.
	Lists []lists.Known `json:"-"`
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
	// TimeZone is that of its connection.
	TimeZone string `json:"-"`
	// Archived is whether it is in the archive, where it counts as deleted for everybody.
	Archived bool `json:"-"`
	// UpdatedBy is who changed it last, or nil if nobody knows.
	UpdatedBy *Named `json:"updated_by"`
	// UpdatedWithToken is whether a program did it, with an access token.
	UpdatedWithToken bool `json:"updated_with_token"`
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

// FindUsedParameters returns the UsedParameters of these questions, by their identifiers, for whoever did not open them. The
// caller has checked the access to them. A question whose SQL cannot be read uses none: it does not run either.
func FindUsedParameters(ctx context.Context, db access.DB, ids ...string) (map[string][]parameters.Parameter, error) {
	used := make(map[string][]parameters.Parameter, len(ids))
	if len(ids) == 0 {
		return used, nil
	}
	found, err := find(ctx, db, true, ids...)
	if err != nil {
		return nil, err
	}
	built := map[string]*builder.Definition{}
	var id, name string
	rows, _ := db.Query(ctx, "SELECT question_id::text, parameter_name FROM plotgres.builder_filters WHERE question_id = ANY ($1::uuid[]) AND parameter_name IS NOT NULL", ids)
	if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error {
		if built[id] == nil {
			built[id] = &builder.Definition{}
		}
		built[id].Filters = append(built[id].Filters, builder.Filter{Parameter: name})
		return nil
	}); err != nil {
		return nil, fmt.Errorf("find the parameters of built questions: %w", err)
	}
	for id, q := range found {
		if q.Definition = built[id]; q.Kind == KindBuilder && q.Definition == nil {
			continue
		}
		if parameters, err := q.UsedParameters(); err == nil {
			used[id] = parameters
		}
	}
	return used, nil
}

// AlwaysUses reports whether each place that uses a parameter is in what the question runs, and there is one. A filter of a
// built question that is joined with or does not count: the others let rows through without it. has says which parameters
// have a value, see parameters.Template.Drops. What the SQL does with the parameter is up to whoever wrote it.
// The question must come from Open.
func (q Question) AlwaysUses(name string, has func(name string) bool) (bool, error) {
	used, err := q.UsedParameters()
	if err != nil || !slices.ContainsFunc(used, func(p parameters.Parameter) bool { return p.Name == name }) {
		return false, err
	}
	if q.Kind == KindBuilder {
		return q.Definition.AlwaysFilters(name), nil
	}
	template, err := parameters.Parse(*q.SQL)
	return !template.Drops(name, has), err
}

// Periods returns those that the question asks for with its default values, also in the filters of a
// built one. Its answer is about other days when they mean others. The question must come from Open.
func (q Question) Periods() []string {
	var all []string
	if q.Definition != nil {
		all = q.Definition.UsesPeriods()
	}
	for _, p := range q.Parameters {
		if value := p.Default(); p.Type == parameters.Period && value != nil {
			all = append(all, value[0])
		}
	}
	return all
}

// For adds the user's level, and removes what it does not allow to see.
func (q Question) For(level access.Level) Question {
	q.Access = level
	if !level.Allows(q.Kind.Editing()) {
		q.SQL, q.Definition = nil, nil
		q.Visualization.Columns = withoutBrokenLinks(q.Visualization.Columns)
	}
	if !level.Allows(access.Explore) { // The names of tables are not for everybody.
		q.Parameters = slices.Clone(q.Parameters)
		for i, p := range q.Parameters {
			q.Parameters[i].Choices = p.Choices.ForUse()
		}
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
	// calendars say with which day weeks begin, for the SQL that people see.
	calendars *calendar.Source
	versions  versions.Keeper
}

// Results is told when what is stored for a question is not its answer any more, in the
// transaction of the change. It is the Service of the package results.
type Results interface {
	// QuestionChanged is called after a question began to ask something else.
	QuestionChanged(ctx context.Context, tx pgx.Tx, questionID string) error
	// WatchQuestion returns what says how a change that is made then is seen on dashboards.
	WatchQuestion(ctx context.Context, tx pgx.Tx, user server.User, questionID string) (versions.Watch, error)
}

// New returns a Service.
func New(db *pgxpool.Pool, logger *slog.Logger, recheck access.Recheck, catalogs Catalogs, stored *lists.Store, results Results, calendars *calendar.Source, keeper versions.Keeper) *Service {
	return &Service{db, logger, recheck, newCompiler(db, catalogs, stored), results, calendars, keeper}
}

// Compiler returns what turns built questions into SQL.
func (s *Service) Compiler() *Compiler { return s.compiler }

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return append(s.builderRoutes(), []server.Route{
		{Method: http.MethodGet, Path: "/api/questions", Access: server.SignedIn, WhileLooking: true, Handler: http.HandlerFunc(s.list)},
		{Method: http.MethodPost, Path: "/api/questions", Access: server.Editor, Handler: http.HandlerFunc(s.create)},
		{Method: http.MethodGet, Path: "/api/questions/{id}", Access: server.SignedIn, WhileLooking: true, Handler: http.HandlerFunc(s.get)},
		{Method: http.MethodPut, Path: "/api/questions/{id}", Access: server.Editor, Handler: http.HandlerFunc(s.update)},
		{Method: http.MethodGet, Path: "/api/questions/{id}/versions", Access: server.Editor, Handler: http.HandlerFunc(s.listVersions)},
		{Method: http.MethodPost, Path: "/api/questions/{id}/versions/{version}/restore", Access: server.Editor, Handler: http.HandlerFunc(s.restoreVersion)},
	}...)
}

// MaySee reports whether a user with this level on its connection may know about the question. Everyone who
// got it from Find has to ask.
func (q Question) MaySee(user server.User, level access.Level) bool {
	return !q.Archived && level.Allows(access.View) && library.MaySee(user, q.FolderID, q.Owner.ID)
}

// Find returns the questions with these identifiers, without their SQL and definitions,
// because those of many questions are long. The caller asks Question.MaySee and applies
// Question.For. For db, see Open.
func Find(ctx context.Context, db access.DB, ids ...string) (map[string]Question, error) {
	return find(ctx, db, false, ids...)
}

// mayRelax is whether a question q has a required parameter that could be only in optional parts, see parameters.Template.Relax.
const mayRelax = `strpos(q.sql, '[[') > 0 AND EXISTS (SELECT FROM plotgres.question_parameters p WHERE p.question_id = q.id AND p.required)`

func find(ctx context.Context, db access.DB, withSQL bool, ids ...string) (map[string]Question, error) {
	batch := &pgx.Batch{}
	found := queueFind(batch, onlyThese, withSQL, ids...)
	if err := db.SendBatch(ctx, batch).Close(); err != nil {
		return nil, fmt.Errorf("find questions: %w", err)
	}
	return found, nil
}

// reach is SQL for which questions a statement reads. The identifiers in $1 are those that somebody asks for.
type reach string

var onlyThese = reach(store.Array("$1", "uuid"))

// withSources adds the questions that they read, also through others.
var withSources = reach(access.WithSources("$1"))

// queueFind is find in a batch. The questions are in the result once the batch was read. The sources that which adds have
// only what decides about them: not their SQL, and nothing of how they are drawn but the type.
func queueFind(batch *pgx.Batch, which reach, withSQL bool, ids ...string) map[string]Question {
	found, parts := make(map[string]Question, len(ids)), map[string][]func(*Question){}
	// The question itself comes last, because it says who may see it, see access.Recheck.Now. Its parts wait for it.
	add := func(id string, part func(*Question)) { parts[id] = append(parts[id], part) }
	lists := map[choices.Key]*parameters.Choices{}
	if withSQL { // Those of many questions are long too.
		lists = choices.QueueOfQuestions(batch, ids...)
	}
	batch.Queue(`
		SELECT question_id, name, label, type, default_value, required, multiple, default_values
		FROM plotgres.question_parameters WHERE question_id = ANY (`+string(which)+`) ORDER BY question_id, position`, ids).Query(func(rows pgx.Rows) error {
		var (
			id string
			p  parameters.Parameter
		)
		_, err := pgx.ForEachRow(rows, []any{&id, &p.Name, &p.Label, &p.Type, &p.DefaultValue, &p.Required, &p.Multiple, &p.DefaultValues}, func() error {
			p.Choices = lists[choices.Key{QuestionID: id, Parameter: p.Name}]
			own := p
			add(id, func(q *Question) { q.Parameters = append(q.Parameters, own) })
			return nil
		})
		return err
	})
	batch.Queue(`
		SELECT question_id, column_name, label, color, as_line, right_axis
		FROM plotgres.visualization_series WHERE question_id = ANY (`+string(onlyThese)+`) ORDER BY question_id, position`, ids).Query(func(rows pgx.Rows) error {
		var (
			id     string
			series Series
		)
		_, err := pgx.ForEachRow(rows, []any{&id, &series.Column, &series.Label, &series.Color, &series.AsLine, &series.RightAxis}, func() error {
			own := series
			add(id, func(q *Question) { q.Visualization.Series = append(q.Visualization.Series, own) })
			return nil
		})
		return err
	})
	queueFindGoals(batch, ids, add)
	queueFindRanges(batch, ids, add)
	queueFindColumns(batch, ids, add)
	batch.Queue(`
		SELECT q.id, c.id, c.name, c.time_zone, q.name, q.description, q.kind, CASE WHEN $2 AND q.id = ANY ($1::uuid[]) THEN q.sql END, CASE WHEN `+mayRelax+` THEN q.sql END, q.version, u.id, u.name, `+library.FolderOf("q")+`, o.id, o.name, `+library.TagsOf(library.Question, "q.id")+`, q.created_at, q.updated_at,
			EXISTS (SELECT FROM plotgres.question_schedules s WHERE s.question_id = q.id), q.archived_at IS NOT NULL, e.id, e.name, q.updated_with_token, `+visualizationColumns+`
		FROM plotgres.questions q
		JOIN plotgres.connections c ON c.id = q.connection_id
		JOIN plotgres.users u ON u.id = q.created_by
		JOIN plotgres.users o ON o.id = `+library.OwnerOf("q")+`
		LEFT JOIN plotgres.users e ON e.id = `+library.EditorOf("q")+`
		JOIN plotgres.visualizations v ON v.question_id = q.id
		WHERE q.id = ANY (`+string(which)+`)`, ids, withSQL).Query(func(rows pgx.Rows) error {
		var (
			q                    Question
			editorID, editorName *string
			optional             *string
		)
		_, err := pgx.ForEachRow(rows, append([]any{&q.ID, &q.Connection.ID, &q.Connection.Name, &q.TimeZone, &q.Name, &q.Description, &q.Kind, &q.SQL, &optional,
			&q.Version, &q.CreatedBy.ID, &q.CreatedBy.Name, &q.FolderID, &q.Owner.ID, &q.Owner.Name, &q.Tags, &q.CreatedAt, &q.UpdatedAt, &q.Scheduled, &q.Archived, &editorID, &editorName, &q.UpdatedWithToken}, q.Visualization.fields()...), func() error {
			q.Parameters = []parameters.Parameter{}
			q.Visualization.Series, q.Visualization.Goals, q.Visualization.Ranges, q.Visualization.Columns = []Series{}, []Goal{}, []Range{}, []Column{}
			q.UpdatedBy = NamedOrNil(editorID, editorName)
			for _, add := range parts[q.ID] {
				add(&q)
			}
			if optional != nil {
				if template, err := parameters.Parse(*optional); err == nil { // Otherwise running it says what is wrong.
					template.Relax(q.Parameters)
				}
			}
			found[q.ID] = q
			return nil
		})
		return err
	})
	return found
}

// Open returns a question that the user may see and run, and their level on its
// connection. db must be a snapshot or a transaction that locked the question,
// so that the parts belong together.
func Open(ctx context.Context, db access.DB, user server.User, id string) (Question, access.Level, error) {
	return findWith(ctx, db, user, id, viewing)
}

// QueueOpen is Open in a batch. The function that it returns is for after the batch. Nothing of what was read may be
// used if it returns an error: the question and what the user may do with it are read together.
func QueueOpen(batch *pgx.Batch, user server.User, id string) func() (Question, access.Level, error) {
	return queueWith(batch, user, id, viewing)
}

func viewing(Question) access.Level { return access.View }

// findWith returns a question if the user has the level that needed names.
func findWith(ctx context.Context, db access.DB, user server.User, id string, needed func(Question) access.Level) (Question, access.Level, error) {
	batch := &pgx.Batch{}
	found := queueWith(batch, user, id, needed)
	if err := db.SendBatch(ctx, batch).Close(); err != nil {
		return Question{}, access.None, fmt.Errorf("find a question: %w", err)
	}
	return found()
}

func queueWith(batch *pgx.Batch, user server.User, id string, needed func(Question) access.Level) func() (Question, access.Level, error) {
	read := queueFamily(batch, user, true, id)
	return func() (Question, access.Level, error) {
		q, level, err := read.visible(id)
		if err != nil {
			return Question{}, access.None, err
		}
		q.Lists = read.lists[id]
		if q.Kind == KindBuilder {
			if q.Definition, err = read.definitions.of(id); err != nil {
				return Question{}, access.None, err
			}
			q.Definition.Lists = q.Lists
			if err := read.nest(q.Connection.ID, q.Definition, id); err != nil {
				return Question{}, access.None, err
			}
		}
		return q, level, level.Check(needed(q))
	}
}

// Listed is a question in the list. It leaves out what only its own page needs.
type Listed struct {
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
	UpdatedBy         *Named       `json:"updated_by"`
	UpdatedWithToken  bool         `json:"updated_with_token"`
	// Favourite is whether the user who asks marked it.
	Favourite bool `json:"favourite"`
}

// List returns all questions that belong into the lists of a user.
func (s *Service) List(ctx context.Context, user server.User) ([]Listed, error) {
	levels, err := access.All(ctx, s.db, user)
	if err != nil {
		return nil, err
	}
	return list(ctx, s.db, user, levels, nil, nil)
}

// ListOnly returns those of them that have one of the identifiers. levels are those of the user in db.
func ListOnly(ctx context.Context, db access.DB, user server.User, levels access.Levels, ids []string) ([]Listed, error) {
	return list(ctx, db, user, levels, ids, nil)
}

// list returns at most this many questions in the order of their names. only and most can be nil.
func list(ctx context.Context, db access.DB, user server.User, levels access.Levels, only []string, most *int) ([]Listed, error) {
	rows, _ := db.Query(ctx, `
		SELECT q.id, c.id, c.name, q.name, q.description, q.kind, v.type, u.id, u.name, `+library.FolderOf("q")+`, o.id, o.name, `+library.TagsOf(library.Question, "q.id")+`, q.updated_at, e.id, e.name, q.updated_with_token, `+library.FavouriteOf(library.Question, "q.id", "$2")+`
		FROM plotgres.questions q
		JOIN plotgres.connections c ON c.id = q.connection_id
		JOIN plotgres.users u ON u.id = q.created_by
		JOIN plotgres.users o ON o.id = `+library.OwnerOf("q")+`
		LEFT JOIN plotgres.users e ON e.id = `+library.EditorOf("q")+`
		JOIN plotgres.visualizations v ON v.question_id = q.id
		WHERE q.connection_id = ANY ($1) AND `+library.Listed("q", "$2")+` AND ($3::uuid[] IS NULL OR q.id = ANY ($3))
		ORDER BY lower(q.name), q.id LIMIT $4`, levels.Allowing(access.View), user.ID, only, most)
	questions, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (q Listed, err error) {
		var editorID, editorName *string
		err = row.Scan(&q.ID, &q.Connection.ID, &q.Connection.Name, &q.Name, &q.Description, &q.Kind, &q.VisualizationType,
			&q.CreatedBy.ID, &q.CreatedBy.Name, &q.FolderID, &q.Owner.ID, &q.Owner.Name, &q.Tags, &q.UpdatedAt, &editorID, &editorName, &q.UpdatedWithToken, &q.Favourite)
		q.UpdatedBy = NamedOrNil(editorID, editorName)
		q.Access = levels.Of(q.Connection.ID)
		return q, err
	})
	if err != nil {
		return nil, fmt.Errorf("list questions: %w", err)
	}
	return questions, nil
}

// list answers with the first questions, and whether there are more. Those are in the pages of /api/library/items.
func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	levels, err := access.All(ctx, s.db, user)
	var (
		questions []Listed
		rest      library.Rest
	)
	if err == nil {
		most := library.FirstPage + 1
		questions, err = list(ctx, s.db, user, levels, nil, &most)
	}
	if err == nil {
		questions, rest, err = library.CutFirstPage(ctx, s.db, user, levels, library.Question, questions)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteUnlessKnown(w, r, struct {
		Questions []Listed `json:"questions"`
		library.Rest
	}{questions, rest})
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

// input is a question as an editor sends it. An earlier version is one too, see contentOf.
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
	FolderID string `json:"folder_id,omitempty"`
	// Tags stay as they are if they are left out.
	Tags *[]string `json:"tags"`
	// KnownTags are those from which the editor began, see library.WriteTags.
	KnownTags []string `json:"known_tags,omitempty"`
	// Version is the one that was edited. It is ignored for a new question.
	Version int `json:"version,omitempty"`
	// restores is the earlier version that this is, or nil.
	restores *int
	// after is called at the end, still in the transaction, or nil. With an error, nothing stays.
	after func(ctx context.Context, tx pgx.Tx) error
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
	if err := in.Visualization.validate(); err != nil {
		return err
	}
	if in.Definition != nil && in.Definition.Cohort != nil && !in.Visualization.FitsCohorts() {
		return invalidVisualization("Cohorts can be drawn as cohort, or as line, area, bar or scatter with periods_later as the axis and cohort as the groups, and as a pivot of both. " +
			"Percents of different cohorts cannot be added up, so nothing can be stacked and there are no totals.")
	}
	return nil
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
func (s *Service) compileInput(r *http.Request, id string, in input) error {
	if in.Kind != KindBuilder {
		return nil
	}
	return s.recheck.Read(r, s.db, access.Need{ConnectionID: in.ConnectionID, Level: in.Kind.Editing()}, func(r *http.Request, _ access.Level) error {
		return s.compileBuilt(r, id, in)
	})
}

func (s *Service) compileBuilt(r *http.Request, id string, in input) error {
	if asksTheSame, err := s.asksTheSame(r, id, in); err != nil || asksTheSame {
		return err
	}
	if err := s.compiler.Nest(r, in.ConnectionID, in.Definition, id, ""); err != nil {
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
	defaults := map[string][]string{}
	for _, p := range in.Parameters {
		if value := p.Default(); value != nil {
			defaults[p.Name] = value
		}
	}
	_, err = bind(query, defaults, parameters.Calendar{Today: time.Now()})
	return err
}

// asksTheSame reports whether a built question is saved with what it already asks.
func (s *Service) asksTheSame(r *http.Request, id string, in input) (bool, error) {
	if id == "" {
		return false, nil // It is a new one.
	}
	var q Question
	err := store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) {
		q, _, err = Open(r.Context(), tx, server.CurrentUser(r.Context()), id)
		return err
	})
	if err != nil {
		return false, err
	}
	return sameQuery(q, in)
}

// sameQuery reports whether a change leaves alone what a question asks, and with which
// defaults. Its labels and lists of values do not matter.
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
		unlabelled[i].Label, unlabelled[i].Choices = "", nil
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
	s.save(w, r, http.StatusCreated, "question created", insert)
}

func insert(ctx context.Context, tx pgx.Tx, in input) (id string, err error) {
	folderID, err := library.Place(ctx, tx, in.FolderID)
	if err != nil {
		return "", err
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO plotgres.questions (connection_id, name, description, kind, sql, folder_id, created_by, owner_id, updated_with_token)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $7, $8) RETURNING id`,
		in.ConnectionID, in.Name, in.Description, in.Kind, in.SQL, folderID, server.CurrentUser(ctx).ID, server.CurrentToken(ctx) != nil).Scan(&id)
	return id, err
}

func (s *Service) update(w http.ResponseWriter, r *http.Request) {
	s.save(w, r, http.StatusOK, "question updated", func(ctx context.Context, tx pgx.Tx, in input) (string, error) {
		id, err := access.PathID(r, "id")
		if err != nil {
			return "", err
		}
		return s.replace(ctx, tx, id, in)
	})
}

// replace changes the row of a question. A service token leaves no name as that of the last editor.
func (s *Service) replace(ctx context.Context, tx pgx.Tx, id string, in input) (string, error) {
	q, err := lockForEditing(ctx, tx, id)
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
	if user := server.CurrentUser(ctx); !same && user.IsService() {
		// It could not run the question there either. Others would, in their own name.
		var named bool
		if err := tx.QueryRow(ctx, "SELECT expose_user_identity FROM plotgres.connections WHERE id = $1", in.ConnectionID).Scan(&named); err != nil {
			return "", err
		}
		if named {
			return "", errNobodyToName
		}
	}
	if err := s.versions.Keep(ctx, tx, library.Question, q.ID, contentOf(q).withoutNames()); err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `
			UPDATE plotgres.questions
			SET connection_id = $2, name = $3, description = $4, sql = $5, version = version + 1, updated_at = now(), updated_by = $7, updated_with_token = $8, restored_from = $9,
				query_version = query_version + CASE WHEN $6 THEN 0 ELSE 1 END
			WHERE id = $1`, q.ID, in.ConnectionID, in.Name, in.Description, in.SQL, same, server.CurrentUser(ctx).PersonID(), server.CurrentToken(ctx) != nil, in.restores)
	if err == nil && !same {
		err = errors.Join(s.results.QuestionChanged(ctx, tx, q.ID), s.settleReaders(ctx, tx, q.ID))
	}
	return q.ID, err
}

// Copy saves a question once more, in the personal folder of someone else. Its author stays, and so does who changed
// it last. The caller has locked it and checked the access.
func Copy(ctx context.Context, tx pgx.Tx, id, ownerID string) (string, error) {
	found, err := find(ctx, tx, true, id)
	if err != nil {
		return "", err
	}
	q, ok := found[id]
	if !ok {
		return "", access.ErrNotFound
	}
	if q.Kind == KindBuilder {
		if q.Definition, err = findDefinition(ctx, tx, id); err != nil {
			return "", err
		}
	}
	var copied string
	err = tx.QueryRow(ctx, `
		INSERT INTO plotgres.questions (connection_id, name, description, kind, sql, folder_id, created_by, updated_by, updated_with_token, owner_id)
		SELECT connection_id, name, description, kind, sql, NULL, created_by, `+library.EditorOf("q")+`, updated_with_token, $2 FROM plotgres.questions q WHERE id = $1 RETURNING id::text`,
		id, ownerID).Scan(&copied)
	if err == nil {
		err = writeParts(ctx, tx, copied, input{SQL: q.SQL, Definition: q.Definition, Parameters: q.Parameters, Visualization: q.Visualization})
	}
	if err == nil {
		err = library.WriteTags(ctx, tx, library.Question, copied, true, q.Tags, nil)
	}
	if err != nil {
		return "", fmt.Errorf("copy a question: %w", err)
	}
	return copied, nil
}

// Duplicate saves a question once more for the current user, in a folder or, with nil, in their personal one. The copy has a
// name that tells it apart, and neither a schedule nor alerts. It leaves out lists of values from questions that the user
// cannot see, and returns how many. The caller has locked the question, and checked that the user may change it.
// It still reads what the original reads, so Copies.Connect has to come after it.
func Duplicate(ctx context.Context, tx pgx.Tx, id string, folderID *string) (copied string, lists int, err error) {
	user := server.CurrentUser(ctx)
	q, _, err := findWith(ctx, tx, user, id, func(q Question) access.Level { return q.Kind.Editing() })
	if err != nil {
		return "", 0, err
	}
	for i, p := range q.Parameters {
		if p.Choices == nil || p.Choices.From != parameters.FromQuestion || p.Choices.QuestionID == "" {
			continue
		}
		if _, _, err := Open(ctx, tx, user, p.Choices.QuestionID); errors.Is(err, access.ErrNotFound) {
			q.Parameters[i].Choices = nil
			lists++
		} else if err != nil {
			return "", 0, err
		}
	}
	// A name that is as long as allowed has no room for more.
	name := []rune(q.Name)
	in := input{ConnectionID: q.Connection.ID, Name: string(name[:min(len(name), 190)]) + " (copy)", Description: q.Description, Kind: q.Kind, SQL: q.SQL,
		Definition: q.Definition, Parameters: q.Parameters, Visualization: q.Visualization, FolderID: library.Personal}
	if folderID != nil {
		in.FolderID = *folderID
	}
	copied, err = insert(ctx, tx, in)
	if err == nil {
		err = writeParts(ctx, tx, copied, in)
	}
	if err == nil {
		err = library.WriteTags(ctx, tx, library.Question, copied, true, q.Tags, nil)
	}
	if err != nil {
		return "", 0, fmt.Errorf("duplicate a question: %w", err)
	}
	return copied, lists, nil
}

// lockForEditing returns a question if the user may change it. It
// makes other changes wait until the transaction ends.
func lockForEditing(ctx context.Context, tx pgx.Tx, id string) (Question, error) {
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
	id := ""
	if status != http.StatusCreated {
		var err error
		if id, err = access.PathID(r, "id"); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	saved, err := s.store(r, id, in, event, write)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, status, saved)
}

// store is save for an input that was read. id is empty for a new question.
func (s *Service) store(r *http.Request, id string, in input, event string,
	write func(ctx context.Context, tx pgx.Tx, in input) (id string, err error)) (Question, error) {
	level := access.None
	saved, err := func() (saved Question, err error) {
		if err := in.validate(); err != nil {
			return saved, err
		}
		if in.ConnectionID, err = access.ParseID(in.ConnectionID); err != nil {
			return saved, err
		}
		if err := s.compileInput(r, id, in); err != nil {
			return saved, err
		}
		err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
			ctx, err := s.recheck(tx, r)
			if err != nil {
				return err
			}
			saved, level, err = put(ctx, tx, id, in, write)
			return err
		})
		return saved, err
	}()
	if err != nil {
		return Question{}, fmt.Errorf("save question: %w", err)
	}
	s.info(r, event, saved.ID)
	return saved.For(level), nil
}

// put writes a valid question in a transaction, after the user was checked. id is empty for a new one.
func put(ctx context.Context, tx pgx.Tx, id string, in input,
	write func(ctx context.Context, tx pgx.Tx, in input) (id string, err error)) (Question, access.Level, error) {
	user := server.CurrentUser(ctx)
	// The lock keeps the connection from being deleted until the end.
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.connections WHERE id = $1 FOR KEY SHARE", in.ConnectionID); err != nil {
		return Question{}, access.None, err
	}
	if err := access.Require(ctx, tx, user, in.ConnectionID, in.Kind.Editing()); err != nil {
		return Question{}, access.None, err
	}
	if err := checkLists(ctx, tx, id, in.Parameters); err != nil {
		return Question{}, access.None, err
	}
	readsAnother, err := checkNested(ctx, tx, id, in)
	if err != nil {
		return Question{}, access.None, err
	}
	newLists, err := newListsOf(ctx, tx, id, in)
	if err != nil {
		return Question{}, access.None, err
	}
	savedID, err := write(ctx, tx, in)
	if err != nil {
		return Question{}, access.None, err
	}
	if err := checkLinks(ctx, tx, savedID, in.Visualization.Columns); err != nil {
		return Question{}, access.None, err
	}
	if err := writeParts(ctx, tx, savedID, in); err != nil {
		return Question{}, access.None, err
	}
	if in.Tags != nil {
		if err := library.WriteTags(ctx, tx, library.Question, savedID, id == "", *in.Tags, in.KnownTags); err != nil {
			return Question{}, access.None, err
		}
	}
	if readsAnother || len(newLists) > 0 {
		if err := library.CheckPrivate(ctx, tx, user, savedID); err != nil {
			return Question{}, access.None, err
		}
	}
	if err := recordPublicChange(ctx, tx, savedID, in.Name); err != nil {
		return Question{}, access.None, err
	}
	q, level, err := Open(ctx, tx, user, savedID)
	if err == nil {
		err = checkFound(q, newLists)
	}
	if err == nil && in.after != nil {
		err = in.after(ctx, tx)
	}
	return q, level, err
}

// checkLists makes sure that whoever gives a parameter the result of another question as its list may
// see that question. What the question had before stays, because somebody else could have chosen it. id is
// empty for a new question.
func checkLists(ctx context.Context, tx pgx.Tx, id string, declared []parameters.Parameter) error {
	before := map[choices.Key]*parameters.Choices{}
	if id != "" {
		var err error
		if before, err = choices.OfQuestions(ctx, tx, id); err != nil {
			return err
		}
	}
	for i := range declared {
		p := &declared[i]
		if p.Choices == nil {
			continue
		}
		old := before[choices.Key{QuestionID: id, Parameter: p.Name}]
		if p.Choices.Hidden {
			p.Choices = old
			continue
		}
		p.Choices.Clean()
		p.Choices.ConnectionID = "" // It is that of the question.
		if p.Choices.From != parameters.FromQuestion || p.Choices.QuestionID == "" || old != nil && old.QuestionID == p.Choices.QuestionID {
			continue
		}
		listID, err := access.ParseID(p.Choices.QuestionID)
		if err != nil {
			return err
		}
		if _, _, err := Open(ctx, tx, server.CurrentUser(ctx), listID); err != nil {
			return ListError(err)
		}
		p.Choices.QuestionID = listID
	}
	return nil
}

// ListError explains why somebody cannot use the question of a list.
func ListError(err error) error {
	if errors.Is(err, access.ErrNotFound) {
		return server.Invalid("invalid_choices", "The question that gives the list does not exist, or you cannot see it.")
	}
	return err
}

// recordPublicChange records the change of a question for each dashboard with a public link or an embed that
// shows it, or gives the list of a filter there, also through another question that reads it, because people without an account
// see what it returns from now on. because says what else changed, such as a list.
func recordPublicChange(ctx context.Context, tx pgx.Tx, id, name string, because ...audit.Change) error {
	readers, err := library.ReadersOf(ctx, tx, id)
	if err != nil {
		return err
	}
	for _, way := range []struct {
		action audit.Action
		exists string
	}{
		{audit.PublicDashboardChanged, "EXISTS (SELECT FROM plotgres.share_links l WHERE l.dashboard_id = d.id)"},
		{audit.EmbeddedDashboardChanged, "EXISTS (SELECT FROM plotgres.embeds e WHERE e.dashboard_id = d.id)"},
	} {
		type dashboard struct{ ID, Name string }
		rows, _ := tx.Query(ctx, `
			SELECT d.id::text, d.name FROM plotgres.dashboards d
			WHERE (EXISTS (SELECT FROM plotgres.cards c WHERE c.dashboard_id = d.id AND c.question_id = ANY ($1))
					OR EXISTS (SELECT FROM plotgres.choice_lists cl JOIN plotgres.dashboard_filters f ON f.id = cl.filter_id WHERE f.dashboard_id = d.id AND cl.list_question_id = ANY ($1)))
				AND `+way.exists+` AND `+access.Shared("d")+`
			ORDER BY d.id`, append(slices.Clone(readers), id))
		found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[dashboard])
		if err != nil {
			return fmt.Errorf("find the public dashboards of a question: %w", err)
		}
		for _, d := range found {
			err := audit.Record(ctx, tx, audit.Event{
				Action: way.action, Actor: audit.CurrentUser(ctx), Target: audit.Dashboard(d.ID, d.Name),
				Changes: append([]audit.Change{{Field: "question", New: &name}}, because...),
			})
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// writeParts replaces the definition, the parameters and the visualization.
func writeParts(ctx context.Context, tx pgx.Tx, id string, in input) error {
	batch := &pgx.Batch{}
	queueRemoval(batch, id)
	batch.Queue("DELETE FROM plotgres.question_parameters WHERE question_id = $1", id)
	for i, p := range in.Parameters {
		if len(p.DefaultValues) == 0 {
			p.DefaultValues = nil // An empty list is no default.
		}
		batch.Queue(`INSERT INTO plotgres.question_parameters (question_id, position, name, label, type, default_value, required, multiple, default_values)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, id, i+1, p.Name, p.Label, p.Type, p.DefaultValue, p.Required, p.Multiple, p.DefaultValues)
		choices.Queue(batch, choices.Key{QuestionID: id, Parameter: p.Name}, p.Choices)
	}
	if in.Definition != nil {
		queueDefinition(batch, id, *in.Definition)
	}
	batch.Queue("DELETE FROM plotgres.question_lists WHERE question_id = $1", id)
	if names := in.listNames(); len(names) > 0 {
		batch.Queue("INSERT INTO plotgres.question_lists (question_id, name) SELECT $1, unnest($2::text[])", id, names)
	}
	in.Visualization.queue(batch, id)
	return tx.SendBatch(ctx, batch).Close()
}

func (s *Service) fail(w http.ResponseWriter, r *http.Request, err error) {
	server.WriteFailure(w, r, s.logger, err)
}

func (s *Service) info(r *http.Request, event, id string) {
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, event, append(server.RequestAttrs(r.Context()),
		slog.String("actor_id", server.CurrentUser(r.Context()).ID), slog.String("question_id", id))...)
}
