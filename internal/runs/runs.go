// Package runs executes queries for people: SQL they write, saved questions and
// the cards of dashboards. It streams the results, exports them and keeps the
// history.
package runs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/calendar"
	"github.com/Sealos/plotgres/internal/catalog"
	"github.com/Sealos/plotgres/internal/connections"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/guard"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/results"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// ExportLimits bound an export to a file, instead of the limits of its connection.
type ExportLimits struct {
	Rows, Bytes int64
}

// Service runs queries.
type Service struct {
	db          *pgxpool.Pool
	logger      *slog.Logger
	connections *connections.Service
	queries     *query.Manager
	recheck     access.Recheck
	compiler    *questions.Compiler
	calendars   *calendar.Source
	history     *history
	results     *results.Service
	tables      TableFinder
	flights     *flights
	answers     *answers
	lists       *listCache
	firstView   *firstView
	export      ExportLimits
	// CollectTimeout is how long Collect can take, also while a query waits for its place. Clients of the MCP
	// server give up at about that time, and nothing tells them that it goes on. It is a minute, and tests change
	// it before the first request.
	CollectTimeout time.Duration
}

// tablesTime is how long a run that is over waits for the tables of its result.
const tablesTime = 15 * time.Second

// TableFinder finds out what a query reads. It is the Service of the package catalog.
type TableFinder interface {
	ReadsNow(ctx context.Context, principal string, connection query.Connection, q catalog.Query) catalog.Reads
}

// New returns a Service that must be closed before queries and db. historyRows is the same as for
// Retention.
func New(db *pgxpool.Pool, logger *slog.Logger, connections *connections.Service, queries *query.Manager,
	recheck access.Recheck, compiler *questions.Compiler, calendars *calendar.Source, results *results.Service, tables TableFinder, export ExportLimits, historyRows int) *Service {
	return &Service{db, logger, connections, queries, recheck, compiler, calendars, newHistory(db, logger, historyRows), results, tables, newFlights(), newAnswers(), newListCache(), &firstView{asked: map[view]time.Time{}}, export, time.Minute}
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodPost, Path: "/api/connections/{id}/run", Access: server.Editor, OnlyReads: true, Handler: s.handler(s.adHoc, s.stream)},
		{Method: http.MethodPost, Path: "/api/connections/{id}/export", Access: server.Editor, OnlyReads: true, Handler: s.handler(s.adHoc, s.exportFile)},
		{Method: http.MethodPost, Path: "/api/connections/{id}/builder/run", Access: server.Editor, OnlyReads: true, Handler: s.handler(s.adHocBuilder(behindRows), s.stream)},
		{Method: http.MethodPost, Path: "/api/connections/{id}/builder/export", Access: server.Editor, OnlyReads: true, Handler: s.handler(s.adHocBuilder(0), s.exportFile)},
		{Method: http.MethodPost, Path: "/api/connections/{id}/preview", Access: server.Editor, OnlyReads: true, Handler: s.handler(s.preview, s.stream)},
		{Method: http.MethodPost, Path: "/api/questions/{id}/run", Access: server.SignedIn, OnlyReads: true, WhileLooking: true, Handler: s.handler(s.question, s.stream)},
		{Method: http.MethodPost, Path: "/api/questions/{id}/export", Access: server.SignedIn, OnlyReads: true, Handler: s.handler(s.question, s.exportFile)},
		{Method: http.MethodPost, Path: "/api/dashboards/{id}/cards/{card_id}/run", Access: server.SignedIn, OnlyReads: true, WhileLooking: true, Handler: s.handler(s.card, s.streamCard)},

		{Method: http.MethodPost, Path: "/api/questions/{id}/parameters/{name}/choices", Access: server.SignedIn, OnlyReads: true, WhileLooking: true, Handler: http.HandlerFunc(s.listOfQuestion)},
		{Method: http.MethodPost, Path: "/api/dashboards/{id}/filters/{filter_id}/choices", Access: server.SignedIn, OnlyReads: true, WhileLooking: true, Handler: http.HandlerFunc(s.listOfDashboard)},
		{Method: http.MethodPost, Path: "/api/choices", Access: server.Editor, OnlyReads: true, Handler: http.HandlerFunc(s.listOfDraft)},

		{Method: http.MethodGet, Path: "/api/executions", Access: server.SignedIn, Handler: http.HandlerFunc(s.listOwn)},
		{Method: http.MethodGet, Path: "/api/executions/all", Access: server.Administrator, Handler: http.HandlerFunc(s.listAll)},
		{Method: http.MethodPost, Path: "/api/executions/{id}/cancel", Access: server.SignedIn, Handler: http.HandlerFunc(s.cancel)},
	}
}

// Watch keeps the history true while the server runs, until ctx ends.
func (s *Service) Watch(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Go(guard.Of(ctx).Wrap(func() { s.history.watch(ctx) }))
	wg.Go(guard.Of(ctx).Wrap(func() { s.history.watchCancellations(ctx, s.queries.Cancel) }))
	wg.Wait()
}

// Close cancels every query and waits until the history has their outcomes.
func (s *Service) Close() {
	s.history.refuseNew()
	s.queries.Close()
	s.history.wait()
}

// job is a query that the user may run, and what it needs.
type job struct {
	connectionID string
	questionID   *string
	version      int // of the question
	// recordedAs is the saved question that somebody ran from its editor, if it asks exactly this. Only
	// the history needs it: the text that was sent is what runs.
	recordedAs  *string
	dashboardID string
	name        string // of the exported file
	kind        questions.Kind
	sql         string
	// showSQL is whether the user may see the SQL, and so errors that quote it. When the
	// execution starts, it becomes what is true then.
	showSQL bool
	// showDatabase is the same for how to repair something in the database.
	showDatabase bool
	// statements are the forms of the query that PostgreSQL gets, see
	// parameters.Template.Bind. There is at least one.
	statements []parameters.Statement
	// periods are the days that the periods among the values mean, by the name of the parameter.
	periods map[string]parameters.Bounds
	// rebuild makes the statement of a built question again, with what the role of the
	// connection can read now. It is nil for SQL that a person wrote. The error can be
	// questions.Problems, which not everybody may read.
	rebuild func(context.Context) (questions.Built, error)
	// forList is whether it reads the values that people can choose from. The history has it apart.
	forList bool
	// refreshed is whether a dashboard asked by itself. The history has those apart too.
	refreshed bool
	// export is whether the result becomes a file, and excel whether that is one of Excel.
	export, excel bool
	// exact is whether places are as PostgreSQL writes them, for files and programs. Everybody else gets GeoJSON.
	exact bool
	// scheduled is whether nobody waits for it, see RunForJob.
	scheduled bool
	// visitor is whether it is for someone with a public link, see RunForVisitor.
	visitor bool
	// headings are those of a built question.
	headings []builder.Heading
	// order is what the question says of its rows.
	order questions.Order
	// timeZone is that of the connection, in which a month begins and ends. It is there for a saved question, and
	// for a stream.
	timeZone string
	// collected is whether the result goes into memory for a program, see Collect.
	collected bool
	// enough is how much Collect keeps.
	enough query.Enough
	// deadline is when it ends then, whether it runs or waits. It is zero for everything else.
	deadline time.Time
	// visualization is how the question is drawn.
	visualization questions.Visualization
	// began is query.Request.Began.
	began func(now time.Time)
	// delivered is called once a stream has sent a result with at least one row to its end, unless it is nil.
	delivered func()
	// source is what a stored result of this job would be about. It is nil if none is stored,
	// for example because the values are not the default ones.
	source *results.Source
	// acceptStored is whether a stored result does instead of a new one, and stored is the one
	// that is delivered.
	acceptStored bool
	stored       *results.Stored
	// recorder stores the result, if a schedule asked for it.
	recorder *results.Recorder
	// needed is what the user needs, if it is not what need says otherwise.
	needed *access.Need
}

// need is what the user needs until they have the last row, whether the query runs or its
// result is stored.
func (j job) need() access.Need {
	if j.needed != nil {
		return *j.needed
	}
	if j.questionID != nil {
		return access.Need{ConnectionID: j.connectionID, Level: access.View, QuestionID: *j.questionID}
	}
	return access.Need{ConnectionID: j.connectionID, Level: j.kind.Editing()}
}

// setLevel says what the user may know now.
func (j *job) setLevel(level access.Level) {
	j.showSQL, j.showDatabase = level.Allows(j.kind.Editing()), level.Allows(access.SQL)
}

// handler joins what to run with how to deliver it. prepare checks the access of
// the user. It returns false if it has answered the request.
func (s *Service) handler(prepare func(http.ResponseWriter, *http.Request) (job, bool, error),
	deliver func(http.ResponseWriter, *http.Request, job)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		j, ok, err := prepare(w, r)
		if err != nil {
			server.WriteFailure(w, r, s.logger, err)
		} else if ok {
			deliver(w, r, j)
		}
	})
}

// adHoc runs SQL that the user just wrote.
func (s *Service) adHoc(w http.ResponseWriter, r *http.Request) (j job, ok bool, err error) {
	var in struct {
		SQL        string                 `json:"sql"`
		Parameters []parameters.Parameter `json:"parameters"`
		Values     parameters.Values      `json:"values"`
		QuestionID string                 `json:"question_id"`
		fileInput
	}
	if !server.ReadJSON(w, r, &in) {
		return job{}, false, nil
	}
	id, err := access.PathID(r, "id")
	if err != nil {
		return job{}, false, err
	}
	j, err = s.written(r, id, in.SQL, in.Parameters, in.Values, in.QuestionID)
	if err == nil {
		err = in.apply(&j)
	}
	if err != nil {
		return job{}, false, err
	}
	err = s.recordAs(r, &j, in.QuestionID, func(q questions.Question) bool {
		// The saved SQL can begin with an EXPLAIN of its own.
		return q.SQL != nil && (*q.SQL == in.SQL || *q.SQL == withoutExplain(in.SQL))
	})
	return j, err == nil, err
}

// written runs SQL that is not saved, if the user may run any on this connection. changes is the saved question that it is a
// change of, or empty.
func (s *Service) written(r *http.Request, connectionID, sql string, declared []parameters.Parameter, values parameters.Values, changes string) (j job, err error) {
	if err := access.Require(r.Context(), s.db, server.CurrentUser(r.Context()), connectionID, questions.KindSQL.Editing()); err != nil {
		return job{}, err
	}
	j = job{connectionID: connectionID, name: "result", kind: questions.KindSQL, sql: sql, showSQL: true, showDatabase: true}
	template, err := questions.ParseSQL(sql)
	if err != nil {
		return job{}, err
	}
	if err := template.Check(declared); err != nil {
		return job{}, err
	}
	if template, err = s.compiler.FindLists(r, connectionID, template, changes); err != nil {
		return job{}, err
	}
	now, err := s.calendar(r.Context(), &j, declared, values, false)
	if err != nil {
		return job{}, err
	}
	err = j.bind(template, declared, values, now)
	return j, err
}

var explainPrefix = regexp.MustCompile(`^EXPLAIN \([A-Z, ]+\) `)

// withoutExplain is what the web app asks the plan of, see web/src/questions/explain.ts.
func withoutExplain(sql string) string { return explainPrefix.ReplaceAllString(sql, "") }

// recordAs names the saved question in the history and in the name of a file, if the user may see it and it asks the
// same as the job. Otherwise the query is one that belongs to no question, and nothing says why.
func (s *Service) recordAs(r *http.Request, j *job, id string, same func(questions.Question) bool) error {
	id, err := access.ParseID(id)
	if err != nil {
		return nil //nolint:nilerr // Most queries are about no question.
	}
	err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) error {
		q, _, err := questions.Open(r.Context(), tx, server.CurrentUser(r.Context()), id)
		if err == nil && q.Connection.ID == j.connectionID && same(q) {
			j.recordedAs, j.name = &id, q.Name
		}
		return err
	})
	if errors.Is(err, access.ErrNotFound) {
		return nil
	}
	return err
}

// behindRows is how many of the rows behind a part of a chart somebody sees. A file has all of them.
const behindRows = 1000

// adHocBuilder runs a definition that is not saved, lists the rows behind a part of its result, at most as many as the limit, or
// compares a part with another period.
// Whoever may explore a connection could ask for the same rows with another definition.
func (s *Service) adHocBuilder(limit int) func(http.ResponseWriter, *http.Request) (job, bool, error) {
	return func(w http.ResponseWriter, r *http.Request) (job, bool, error) {
		var in struct {
			Definition *builder.Definition    `json:"definition"`
			Parameters []parameters.Parameter `json:"parameters"`
			Values     parameters.Values      `json:"values"`
			QuestionID string                 `json:"question_id"`
			// StartsFrom is the saved question from whose answer somebody goes on.
			StartsFrom string `json:"starts_from"`
			// Behind is the part, or nil for the result itself.
			Behind *builder.Part `json:"behind"`
			// Compare asks for the change of a part in place of both.
			Compare *builder.Comparison `json:"compare"`
			fileInput
		}
		if !server.ReadJSON(w, r, &in) {
			return job{}, false, nil
		}
		id, err := access.PathID(r, "id")
		if err != nil {
			return job{}, false, err
		}
		if in.Behind != nil && in.Compare != nil {
			return job{}, false, server.Invalid("invalid_definition", "Ask for the rows or for the change, and not for both.")
		}
		if in.Definition != nil {
			in.Definition.Comparison = in.Compare
		}
		if in.Behind != nil && in.Definition != nil {
			in.Definition.Behind = &builder.Behind{Part: *in.Behind, Limit: limit}
		}
		j, err := s.defined(r, id, in.Definition, in.Parameters, in.Values, in.QuestionID, in.StartsFrom)
		if err == nil {
			err = in.apply(&j)
		}
		if err != nil {
			return job{}, false, err
		}
		if in.Behind != nil || in.Compare != nil { // It is not what a saved question asks.
			return j, true, nil
		}
		err = s.recordAs(r, &j, in.QuestionID, func(q questions.Question) bool {
			return q.Definition != nil && sameDefinition(*q.Definition, *in.Definition)
		})
		return j, err == nil, err
	}
}

// defined is written for a definition. startsFrom is the saved question from whose answer somebody goes on, or empty.
func (s *Service) defined(r *http.Request, connectionID string, d *builder.Definition, declared []parameters.Parameter, values parameters.Values, changes, startsFrom string) (job, error) {
	j := job{connectionID: connectionID, name: "result", kind: questions.KindBuilder, showSQL: true}
	err := s.recheck.Read(r, s.db, j.need(), func(r *http.Request, level access.Level) error {
		j.setLevel(level)
		if err := questions.CheckDefinition(d, declared); err != nil {
			return err
		}
		if err := s.compiler.Nest(r, connectionID, d, changes, startsFrom); err != nil {
			return err
		}
		now, err := s.calendar(r.Context(), &j, declared, values, len(d.UsesPeriods()) > 0)
		if err != nil {
			return err
		}
		switch j.headings, j.order = builder.Headings(*d), questions.OrderOfDefinition(*d); {
		case d.Comparison != nil:
			j.headings, j.order = nil, questions.Order{}
		case d.Behind != nil:
			j.headings, j.order = nil, questions.OrderOfRowsBehind(*d) // The columns are those of the tables.
		}
		return s.build(r, &j, func(r *http.Request, renew bool) (questions.Built, error) {
			return s.compiler.Build(r, connectionID, *d, declared, values, now, renew)
		})
	})
	if err != nil {
		return job{}, err
	}
	if d.Source.QuestionID != "" { // Its rows end when they may not see that one any more.
		j.needed = &access.Need{ConnectionID: connectionID, Level: j.kind.Editing(), QuestionID: d.Source.QuestionID}
	}
	return j, nil
}

// calendar says what the periods among the values of a job mean, and notes it in the job. It is
// empty if there are none, and the job has no others.
func (s *Service) calendar(ctx context.Context, j *job, declared []parameters.Parameter, values parameters.Values, hasOthers bool) (parameters.Calendar, error) {
	if !hasOthers && !parameters.HasPeriods(declared) {
		return parameters.Calendar{}, nil
	}
	resolved, err := parameters.Resolve(declared, values)
	if err != nil {
		return parameters.Calendar{}, err
	}
	now, err := s.calendars.Of(ctx, s.db, j.connectionID)
	if err == nil {
		j.periods = parameters.PeriodsIn(declared, resolved, now)
	}
	return now, err
}

// sameDefinition compares them as the API has them, where what is empty is left out.
func sameDefinition(a, b builder.Definition) bool {
	first, err := json.Marshal(a)
	second, otherErr := json.Marshal(b)
	return err == nil && otherErr == nil && bytes.Equal(first, second)
}

// preview runs a query for the first rows of a table, so that nobody has to write one.
func (s *Service) preview(w http.ResponseWriter, r *http.Request) (job, bool, error) {
	var in struct {
		Schema string `json:"schema"`
		Table  string `json:"table"`
	}
	if !server.ReadJSON(w, r, &in) {
		return job{}, false, nil
	}
	id, err := access.PathID(r, "id")
	if err != nil {
		return job{}, false, err
	}
	j := job{connectionID: id, name: "result", kind: questions.KindBuilder, showSQL: true, order: questions.Order{Limit: questions.PreviewRows}}
	err = s.recheck.Read(r, s.db, j.need(), func(r *http.Request, level access.Level) error {
		j.setLevel(level)
		return s.build(r, &j, func(r *http.Request, renew bool) (questions.Built, error) {
			return s.compiler.Preview(r, id, in.Schema, in.Table, renew)
		})
	})
	return j, err == nil, err
}

// build gives a job the SQL that Plotgres writes. With renew, it is made from what the role of the
// connection can read now, and not from memory.
func (s *Service) build(r *http.Request, j *job, build func(r *http.Request, renew bool) (questions.Built, error)) error {
	built, err := build(r, false)
	if problems := new(questions.Problems); errors.As(err, problems) {
		return j.apiError(*problems)
	}
	if err != nil {
		return err
	}
	j.sql, j.statements = built.SQL, []parameters.Statement{built.Statement}
	j.rebuild = func(ctx context.Context) (questions.Built, error) { return build(r.WithContext(ctx), true) }
	return nil
}

// titled adds the headings of a built question to the columns of its result, whose names are
// unique there, and what is known of its order. It needs all columns.
func (j job) titled(columns []query.Column) []query.Column {
	columns = slices.Clone(columns)
	j.order.Mark(columns)
	for i := range columns {
		if at := slices.IndexFunc(j.headings, func(h builder.Heading) bool { return h.Name == columns[i].Name }); at >= 0 {
			columns[i].Title, columns[i].Period = j.headings[at].Title, string(j.headings[at].Period)
		}
	}
	return columns
}

// apiError explains the problems of a definition as far as the user may know them.
func (j job) apiError(problems questions.Problems) *server.APIError {
	if j.showSQL {
		return problems.APIError(j.kind.Editing())
	}
	return problems.APIError(access.View)
}

type valuesInput struct {
	Values parameters.Values `json:"values"`
	// Stored accepts the stored result of a scheduled question.
	Stored bool `json:"stored"`
	fileInput
}

func (s *Service) question(w http.ResponseWriter, r *http.Request) (job, bool, error) {
	var in valuesInput
	if !server.ReadJSON(w, r, &in) {
		return job{}, false, nil
	}
	id, err := access.PathID(r, "id")
	if err != nil {
		return job{}, false, err
	}
	j, ok, err := s.saved(r, questionWith(id, in.Values), true)
	j.acceptStored = in.Stored
	if ok && err == nil {
		err = in.apply(&j)
	}
	return j, ok && err == nil, err
}

// questionWith finds a question for these values.
func questionWith(id string, values parameters.Values) func(pgx.Tx) (string, valuesFor, error) {
	return func(pgx.Tx) (string, valuesFor, error) {
		return id, func(_, _ []parameters.Parameter) (given, error) { return given{chosen: values}, nil }, nil
	}
}

// card runs the question of a card. Only the filters of the dashboard can give it values.
func (s *Service) card(w http.ResponseWriter, r *http.Request) (job, bool, error) {
	var in struct {
		Filters dashboards.FilterValues `json:"filters"`
		// Version is that of the dashboard which the client shows.
		Version *int `json:"version"`
		// Stored accepts the stored result of a scheduled question.
		Stored bool `json:"stored"`
		// Refresh is whether the dashboard refreshes by itself, and nobody asked for it just now.
		Refresh bool `json:"refresh"`
	}
	if !server.ReadJSON(w, r, &in) {
		return job{}, false, nil
	}
	dashboardID, err := access.PathID(r, "id")
	if err != nil {
		return job{}, false, err
	}
	cardID, err := access.PathID(r, "card_id")
	if err != nil {
		return job{}, false, err
	}
	j, ok, err := s.saved(r, s.cardWith(r, Card{DashboardID: dashboardID, ID: cardID, Filters: in.Filters}, in.Version), true)
	j.dashboardID, j.acceptStored, j.refreshed = dashboardID, in.Stored, in.Refresh
	return j, ok, err
}

// cardWith finds the question of a card for these values of its filters.
func (s *Service) cardWith(r *http.Request, card Card, version *int) func(pgx.Tx) (string, valuesFor, error) {
	return func(tx pgx.Tx) (string, valuesFor, error) { return s.cardToRun(r, tx, card, version) }
}

// given are the values for a question.
type given struct {
	chosen parameters.Values
	// written are the defaults that somebody wrote for a dashboard. As those of the question, they need not be in a
	// list.
	written parameters.Values
	// needed are parameters whose value has to be in the query, because it decides whose rows somebody sees.
	needed []string
}

// valuesFor gives the parameters that a question uses, out of all that it has, their values. It is called only after the
// access to the question was checked.
type valuesFor func(used, all []parameters.Parameter) (given, error)

// cardToRun finds the question of a card, and gives it the values of the filters once their lists
// allow them.
func (s *Service) cardToRun(r *http.Request, tx pgx.Tx, card Card, version *int) (string, valuesFor, error) {
	user := server.CurrentUser(r.Context())
	found, err := dashboards.CardToRun(r.Context(), tx, user, card.DashboardID, card.ID, version)
	if err != nil {
		return "", nil, err
	}
	if user.Link != nil && user.Link.Signed != nil {
		return found.QuestionID, func(used, _ []parameters.Parameter) (given, error) {
			// No list is asked: whether a value is in one would tell something about the rows of others.
			values, needed, err := found.SignedParameters(user.Link.Signed, card.Filters, used)
			return given{chosen: values, needed: needed}, err
		}, nil
	}
	filters := found.Listed()
	return found.QuestionID, func(used, all []parameters.Parameter) (given, error) {
		if user.Link != nil { // Before anything is looked up in a list, so that the time says nothing either.
			if err := found.CheckFixed(*user.Link, card.Filters, used, all); err != nil {
				return given{}, err
			}
		}
		values, err := found.ValuesForVisitor(card.Filters, used)
		if err != nil {
			return given{}, err
		}
		if err := s.checkListed(r, listOwner{}, filters, given{chosen: card.Filters.Given()}); err != nil {
			return given{}, dashboards.AboutFilters(err)
		}
		return given{chosen: values, written: found.Defaults()}, nil
	}, nil
}

// saved runs the question that find names. With checked, a value has to be in the list of its
// parameter, where that is the only choice.
func (s *Service) saved(r *http.Request, find func(pgx.Tx) (string, valuesFor, error), checked bool) (job, bool, error) {
	var (
		q       questions.Question
		level   access.Level
		source  *results.Source
		resolve valuesFor
	)
	err := store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) error {
		id, values, err := find(tx)
		resolve = values
		if err != nil {
			return err
		}
		batch := &pgx.Batch{}
		sourceOf := s.results.QueueSource(batch, id)
		opened := questions.QueueOpen(batch, server.CurrentUser(r.Context()), id)
		if err := store.SendLast(r.Context(), tx, batch); err != nil {
			return fmt.Errorf("find the question to run: %w", err)
		}
		if q, level, err = opened(); err != nil {
			return err
		}
		source, err = sourceOf()
		return err
	})
	if err != nil {
		return job{}, false, err
	}
	j := job{
		connectionID: q.Connection.ID, questionID: &q.ID, version: q.Version, name: q.Name, kind: q.Kind, visualization: q.Visualization,
		timeZone: q.TimeZone,
	}
	j.setLevel(level)
	used, err := q.UsedParameters()
	if err != nil {
		return job{}, false, err
	}
	from, err := resolve(used, q.Parameters)
	if err != nil {
		return job{}, false, err
	}
	values := from.chosen
	if err := checkNeeded(q, from); err != nil {
		return job{}, false, err
	}
	if visitor := server.CurrentUser(r.Context()).Link; checked && (visitor == nil || visitor.Signed == nil) {
		if err := s.checkListed(r, listOwner{connectionID: q.Connection.ID, questionID: q.ID}, q.Parameters, from); err != nil {
			return job{}, false, err
		}
	}
	now, err := s.calendar(r.Context(), &j, q.Parameters, values, len(q.Periods()) > 0)
	if err != nil {
		return job{}, false, err
	}
	if source != nil && areDefaults(q.Parameters, values) {
		j.source = source.AskedOn(now, q.Periods())
	}
	if q.Kind == questions.KindBuilder {
		// Otherwise it would seem to be missing itself, because it may not run without what it reads.
		if problems := builder.CheckSources(*q.Definition); problems != nil {
			return job{}, false, j.apiError(questions.Problems{Errors: problems})
		}
		err := s.recheck.Read(r, s.db, j.need(), func(r *http.Request, level access.Level) error {
			j.setLevel(level)
			j.headings, j.order = builder.Headings(*q.Definition), questions.OrderOfDefinition(*q.Definition)
			if server.CurrentUser(r.Context()).Link != nil && checked { // A list only finds its columns with them.
				j.headings = builder.HeadingsForVisitors(*q.Definition)
			}
			return s.build(r, &j, func(r *http.Request, renew bool) (questions.Built, error) {
				return s.compiler.Build(r, q.Connection.ID, *q.Definition, q.Parameters, values, now, renew)
			})
		})
		return j, err == nil, err
	}
	j.sql = *q.SQL
	template, err := parameters.Parse(j.sql)
	if err != nil {
		return job{}, false, err
	}
	if template, err = s.compiler.LoadLists(r.Context(), q, level, template); err != nil {
		return job{}, false, err
	}
	err = j.bind(template, q.Parameters, values, now)
	return j, err == nil, err
}

// errNotNeeded is for a query without a condition that it has to have.
var errNotNeeded = server.Invalid("filter_not_applied", "A value that has to narrow this query does not reach it.")

// checkNeeded refuses a query that lost a place of a needed parameter, for example with an optional part.
func checkNeeded(q questions.Question, from given) error {
	has := func(name string) bool {
		if value, isGiven := from.chosen[name]; isGiven {
			return len(value) > 0
		}
		i := slices.IndexFunc(q.Parameters, func(p parameters.Parameter) bool { return p.Name == name })
		return i >= 0 && len(q.Parameters[i].Default()) > 0
	}
	for _, name := range from.needed {
		reaches, err := q.AlwaysUses(name, has)
		if err != nil {
			return err
		}
		if !reaches || !has(name) {
			return errNotNeeded
		}
	}
	return nil
}

// bind gives a job the SQL that a person wrote, with these values.
func (j *job) bind(template parameters.Template, declared []parameters.Parameter, values parameters.Values, now parameters.Calendar) (err error) {
	if j.statements, err = template.Bind(declared, values, now); err == nil {
		// What runs, because a limit or an order can be in an optional part.
		j.order = questions.OrderOfSQL(j.statements[0].SQL)
	}
	return err
}

// state is what a client is told while there are no rows.
type state string

const (
	waitingForOwn    state = "waiting_for_own" // for other queries of the same person
	waitingForOthers state = "waiting_for_others"
	running          state = "running"
)

// output delivers one result.
type output interface {
	query.Consumer
	// begin is called before the first tell. It is called again if the request gets another
	// execution.
	begin(executionID string)
	// tell says what the execution is doing.
	tell(now state)
	// end is called exactly once, after everything else. It can be the only call. failed is
	// nil if the execution succeeded.
	end(summary query.Summary, failed *failure)
}

// timeZoneOf is empty for a connection that is gone. The run then says so.
func (s *Service) timeZoneOf(ctx context.Context, connectionID string) (name string, err error) {
	err = s.db.QueryRow(ctx, "SELECT time_zone FROM plotgres.connections WHERE id = $1", connectionID).Scan(&name)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("find the time zone of a connection: %w", err)
	}
	return name, nil
}

func (s *Service) stream(w http.ResponseWriter, r *http.Request, j job) {
	if j.timeZone == "" {
		var err error
		if j.timeZone, err = s.timeZoneOf(r.Context(), j.connectionID); err != nil {
			server.WriteFailure(w, r, s.logger, err)
			return
		}
	}
	b := newBatches(w).within(r.Context())
	defer b.end() // Also after a panic, nothing may be sent once this returns.
	if s.deliverStored(w, r, &j, func() output { return &ndjson{w: w, r: r, batches: b, job: j} }) {
		return
	}
	s.run(w, r, j, b, &ndjson{w: w, r: r, batches: b, job: j})
}

func (s *Service) exportCSV(w http.ResponseWriter, r *http.Request, j job) {
	b := newBatches(w).within(r.Context())
	defer b.end()
	j.export, j.exact = true, true
	if s.deliverStored(w, r, &j, func() output { return &csv{w: w, r: r, name: j.name, batches: b} }) {
		return
	}
	s.run(w, r, j, b, &csv{w: w, r: r, name: j.name, batches: b})
}

func (s *Service) exportFile(w http.ResponseWriter, r *http.Request, j job) {
	if j.excel {
		s.exportExcel(w, r, j)
		return
	}
	s.exportCSV(w, r, j)
}

func (s *Service) run(w http.ResponseWriter, asked *http.Request, j job, b *batches, out output) {
	refuseEarly := func(err error) {
		if j.collected { // There is nobody to answer yet.
			out.end(query.Summary{}, s.explain(asked, j, parameters.Statement{}, "", err))
			return
		}
		s.refuse(w, asked, j, err)
	}
	// From here on, what the person may see is what they may see now. Their access is
	// watched until the end, also while the query waits for its place. The connection comes in the same round trip,
	// and nothing looks at it before the access is known.
	var load func(context.Context) (query.Connection, error)
	r, level, err := s.recheck.Now(asked, s.db, j.need(), func(batch *pgx.Batch) { load = s.connections.QueueLoad(batch, j.connectionID) })
	if err != nil {
		refuseEarly(err)
		return
	}
	connection, err := load(asked.Context())
	if err == nil && connection.ExposeUserIdentity && server.CurrentUser(asked.Context()).IsService() {
		err = errNobodyToName
	}
	if err != nil {
		refuseEarly(err)
		return
	}
	if j.collected {
		connection.StatementTimeout = min(connection.StatementTimeout, s.CollectTimeout)
	}
	if j.visitor {
		limitForVisitor(&connection)
	}
	if j.export {
		connection.RowLimit, connection.ByteLimit = s.export.Rows, s.export.Bytes
	}
	j.setLevel(level)
	user := server.CurrentUser(r.Context())
	ctx, end := context.WithCancelCause(r.Context())
	defer end(nil)
	r = r.WithContext(ctx)
	defer s.history.watchReader(access.UseBy(user, j.need()), end)()
	refuse := func(id string, err error) { out.end(query.Summary{}, s.explain(r, j, parameters.Statement{}, id, err)) }

	principal := user.Principal()
	keys := keysOf(user, connection, j)
	var start func() *answer // nil unless the result has to be in memory
	if j.visitor {
		start = func() *answer { return s.answers.start(principal) }
		if known := s.answers.find(keys.own); known != nil {
			defer known.leave()
			out.begin("")
			_ = known.sendTo(ctx, out) // An error means that the client is gone, or may not see it any more.
			if ctx.Err() != nil {
				err = s.recheck.WhyEnded(asked, s.db, j.need())
			}
			out.end(known.summary, s.explain(r, j, parameters.Statement{}, "", err))
			return
		}
	}
	f, first := s.flights.joinWith(ctx, keys, out, b, newID(), start)
	if f.answer != nil {
		defer f.answer.leave() // After it was delivered.
	}
	asks := time.Now()
	// Whoever joins another person's query has an execution of their own, which they can cancel. It runs nothing. If they have to run the
	// query themselves after all, that has the same identifier, because it is the one that the client knows.
	waits, joinedID := ctx, ""
	var joined *query.Execution
	again := func(keys flightKeys) {
		id := joinedID
		if id == "" {
			id = newID()
		}
		f, first = s.flights.joinWith(ctx, keys, out, b, id, nil)
	}
	for !first {
		id := f.id
		if f.own != keys.own {
			if joinedID == "" {
				joinedID = newID()
				if waits, joined, err = s.queries.Begin(ctx, joinedID, principal); err != nil {
					f.leave(false)
					refuse(joinedID, err)
					return
				}
				defer joined.Close()
			}
			id = joinedID
		}
		s.logger.LogAttrs(ctx, slog.LevelDebug, "waiting for the same query", append(server.RequestAttrs(ctx), slog.String("connection_id", j.connectionID))...)
		leave, err := s.queries.Join(principal)
		if err != nil {
			f.leave(false)
			refuse(id, err)
			return
		}
		settled := f.wait(waits, out, keys.own, id)
		leave()
		switch {
		case settled && f.tooLarge:
			again(flightKeys{})
			continue
		case waits.Err() == nil && (!settled || f.failedForOne(keys.own)): // As if they had come just now.
			again(keys)
			continue
		}
		break
	}
	var stopped error
	if joined != nil { // From here on nobody can cancel it, and whoever did so before was told that it worked.
		stopped = joined.End(waits, nil)
	}
	canceled := stopped != nil && ctx.Err() == nil // By them, and they are still there.
	if canceled && first {                         // It never runs, and another tab of theirs can wait for it already.
		f.err = stopped
		f.finish()
	}
	if canceled && first || !first && f.own != keys.own { // The entry of the one who ran it has another name.
		o := outcome{status: statusCanceled}
		if stopped == nil { // Otherwise the query may still run.
			o = outcomeOf(f.summary, f.err)
		}
		o.duration = time.Since(asks)
		if err := s.history.joined(ctx, joinedID, user, j, o); err != nil && ctx.Err() == nil {
			refuse(joinedID, err) // Nobody sees rows without an entry.
			return
		}
	}
	if canceled {
		refuse(joinedID, stopped)
		return
	}
	if first {
		defer context.AfterFunc(ctx, func() { f.leave(true) })()
		s.execute(f, user, j, connection)
		if f.answer != nil && f.keeping && f.err == nil {
			f.answer.summary = f.summary
			s.answers.keep(keys.own, f.answer)
		}
	}
	if ctx.Err() != nil && (!first || !f.placed) {
		if asked.Context().Err() == nil { // The access ended, and the client is still there.
			refuse(f.id, s.recheck.WhyEnded(asked, s.db, j.need()))
		}
		return
	}
	summary, err := f.summary, f.err
	if ctx.Err() != nil && f.keeping {
		// The others get the rows, and this one does not.
		summary, err = query.Summary{}, query.ErrCanceled
	} else {
		f.deliver(r, out)
	}
	if err != nil {
		r, j, err = s.recheckError(asked, r, j, err)
	}
	out.end(summary, s.explain(r, j, f.statement, f.id, err))
}

// recheckError decides again what the person may know about an error, because the query can
// have waited and run for long.
func (s *Service) recheckError(asked, r *http.Request, j job, err error) (*http.Request, job, error) {
	now, level, checkErr := s.recheck.Now(asked, s.db, j.need())
	if checkErr != nil {
		level = access.None
	}
	j.setLevel(level)
	switch {
	case checkErr == nil:
		return now, j, err
	case j.visitor && checkErr != nil:
		return r, j, checkErr // The page then knows that it is not about this card.
	case errors.As(checkErr, new(*server.APIError)):
		return r, j, query.ErrCanceled
	}
	return r, j, err
}

// execute runs a job once for everyone who waits for f.
func (s *Service) execute(f *flight, user server.User, j job, connection query.Connection) {
	defer f.finish()
	id := f.id
	// Unless they are replaced below, these are what a panic leaves behind.
	result := outcome{status: statusCanceled}
	f.err = query.ErrCanceled
	defer func() { s.history.finish(f.ctx, id, result) }()

	limited := f.ctx
	if !j.deadline.IsZero() {
		var stop context.CancelFunc
		limited, stop = context.WithDeadline(limited, j.deadline)
		defer stop()
	}
	ctx, execution, err := s.queries.Begin(limited, id, user.Principal())
	if err != nil {
		f.err = err
		return
	}
	defer execution.Close()
	// Nobody joins one that was cancelled, which can take a moment to end.
	defer context.AfterFunc(ctx, f.land)()

	// The history has only what got a place, so that running means running.
	admitted := func() error {
		if !f.placed {
			if err := s.history.start(ctx, id, user, j); err != nil {
				return err
			}
			f.placed = true
		}
		f.tell(running)
		return nil
	}
	rebuild := func() (questions.Built, error) {
		f.pause()
		execution.Leave() // Reading the schema needs a place too.
		return j.rebuild(ctx)
	}
	request := query.Request{
		Connection: connection,
		Dashboard:  j.dashboardID,
		Background: j.scheduled,
		Visitor:    j.visitor,
		// The email, because it is what policies and tables in a company's own
		// database can know.
		UserIdentity: identityOf(user),
		Waiting: func(own bool) {
			if own {
				f.tell(waitingForOwn)
			} else {
				f.tell(waitingForOthers)
			}
		},
		Admitted:      admitted,
		Began:         j.began,
		ConvertPlaces: !j.exact,
		Enough:        j.enough,
	}
	to, recorder := s.recorded(ctx, j, f)
	if recorder != nil {
		defer recorder.Discard()
	}
	// A public link shows the result for as long as it is stored, so the tables belong to it.
	findTables := func(ctx context.Context, statements ...parameters.Statement) {
		for _, r := range []*results.Recorder{recorder, j.recorder} {
			if r != nil {
				r.Reads(s.tables.ReadsNow(ctx, user.Principal(), connection, queryOf(statements)))
			}
		}
	}
	findTablesInstead := func(statement parameters.Statement) {
		for _, r := range []*results.Recorder{recorder, j.recorder} {
			if r != nil {
				r.ForgetReads()
			}
		}
		f.pause()
		execution.Leave() // As for the schema.
		findTables(ctx, statement)
	}
	findTables(ctx, j.statements...)
	statement, summary, err := tryStatements(ctx, execution, request, j.statements, to)
	if j.rebuild != nil && isOutdated(err) && s.compiler.MayRebuild(j.connectionID, j.sql) {
		// The schema in memory was older than the change that PostgreSQL noticed.
		if next, buildErr := rebuild(); buildErr != nil {
			err = buildErr
			if ctx.Err() == nil && !questions.IsPassing(buildErr) {
				s.compiler.NotRebuilt(j.connectionID, j.sql)
			}
		} else {
			findTablesInstead(next.Statement)
			statement, summary, err = tryStatements(ctx, execution, request, []parameters.Statement{next.Statement}, to)
			if isOutdated(err) {
				s.compiler.NotRebuilt(j.connectionID, next.SQL)
			}
		}
	} else if j.rebuild != nil && isFailedCast(err) && s.compiler.MayRebuild(j.connectionID, failedCast) {
		// Usually only the value is wrong, and not the schema. So this happens once for all
		// questions of the connection, and the error stays if it does not help.
		next, buildErr := rebuild()
		helped := buildErr == nil && next.SQL != j.sql
		// If some rows were delivered, only the next run can use the new schema.
		if helped && summary.Rows == 0 {
			findTablesInstead(next.Statement)
			statement, summary, err = tryStatements(ctx, execution, request, []parameters.Statement{next.Statement}, to)
			helped = !isFailedCast(err)
		}
		if !helped && ctx.Err() == nil && !questions.IsPassing(buildErr) {
			s.compiler.NotRebuilt(j.connectionID, failedCast)
		}
	}
	if errors.Is(err, errEnough) { // For visitors and Collect only.
		summary.Truncation, err = query.TruncatedBytes, nil
	}
	if ctx.Err() != nil && errors.Is(err, context.Canceled) {
		err = nil // End says how it was cancelled.
	}
	err = execution.End(ctx, err)
	if !f.placed && ctx.Err() == nil && !errors.As(err, new(*query.BusyError)) && !errors.As(err, new(*server.APIError)) {
		// It was refused without waiting, such as COPY, which people look for in the history.
		if startErr := admitted(); startErr != nil {
			err = startErr
		}
	}
	f.ended()
	result = outcomeOf(summary, err)
	// Recorded first, so that whoever sees the end also finds it in the history. It does
	// nothing for what never had a place.
	s.history.finish(f.ctx, id, result)
	if err == nil {
		// The result is stored also if whoever asked for it is gone now.
		detached, stop := context.WithTimeout(context.WithoutCancel(ctx), tablesTime)
		findTables(detached, statement)
		stop()
	}
	if recorder != nil && err == nil {
		recorder.Save(summary) // Also before anyone sees the end.
	}
	f.statement, f.summary, f.err = statement, j.order.Complete(summary), err
}

// queryOf is what the package catalog knows the forms of one query as.
func queryOf(statements []parameters.Statement) catalog.Query {
	way := parameters.Way{}
	for _, statement := range statements {
		way.SQL = append(way.SQL, statement.SQL)
	}
	return catalog.Query{Ways: parameters.Ways{All: []parameters.Way{way}}, Every: true}
}

// identityOf is who the database hears of. A visitor is nobody, and then query refuses a
// connection that has to name someone.
func identityOf(user server.User) string {
	if user.Link != nil {
		return ""
	}
	return user.Email
}

// tryStatements runs the first statement that PostgreSQL accepts, and returns it
// with its outcome. If it accepts none, the outcome is that of the first one,
// which is closest to what the user wrote.
func tryStatements(ctx context.Context, execution *query.Execution, request query.Request, statements []parameters.Statement,
	out query.Consumer) (statement parameters.Statement, summary query.Summary, err error) {
	for i, next := range statements {
		request.SQL, request.Parameters = next.SQL, next.Values
		to, complete := readGaps(next, out)
		nextSummary, nextErr := execution.Run(ctx, request, to)
		complete(&nextSummary)
		if i > 0 && refused(nextErr) != nil {
			break
		}
		statement, summary, err = next, nextSummary, nextErr
		if !needsSharedParameters(err) {
			break
		}
	}
	return statement, summary, err
}

// refused returns the error if PostgreSQL did not even start the query.
func refused(err error) *query.SQLError {
	if sql := new(query.SQLError); errors.As(err, &sql) && sql.BeforeStart {
		return sql
	}
	return nil
}

// needsSharedParameters reports whether PostgreSQL refused a query because it
// could not tell that two expressions are equal. A function can raise the same
// errors while the query runs, when part of the result may have been delivered.
func needsSharedParameters(err error) bool {
	sql := refused(err)
	return sql != nil &&
		(sql.SQLState == "42803" || // grouping_error
			sql.SQLState == "42P10") // invalid_column_reference, for DISTINCT and ORDER BY
}

// isOutdated reports whether PostgreSQL refused a built query because of a table or a
// column that is not there, or not as it was.
func isOutdated(err error) bool {
	sql := refused(err)
	// syntax_error_or_access_rule_violation has undefined and mismatched objects, and
	// insufficient_privilege. The other is invalid_schema_name.
	return sql != nil && (strings.HasPrefix(sql.SQLState, "42") || sql.SQLState == "3F000")
}

// failedCast stands for every statement in which a cast failed, see questions.Compiler.
const failedCast = "failed cast"

// isFailedCast reports whether a value was no date while the query ran. A filter casts a
// column of dates, which can have become a text. PostgreSQL accepts such a cast until it
// reads another text. It also happens to a value inside of JSON.
func isFailedCast(err error) bool {
	sql := new(query.SQLError)
	// invalid_datetime_format and datetime_field_overflow.
	return errors.As(err, &sql) && !sql.BeforeStart && (sql.SQLState == "22007" || sql.SQLState == "22008")
}

// cancel stops an execution. If another instance runs it, that one is asked to.
func (s *Service) cancel(w http.ResponseWriter, r *http.Request) {
	id, err := access.PathID(r, "id")
	if err == nil {
		var now *http.Request
		if now, err = s.recheck.Again(r, s.db); err == nil {
			r = now // The role decides whose queries it can be.
		}
	}
	user := server.CurrentUser(r.Context())
	if err == nil {
		var (
			found bool
			owner *string // nil for everyone
		)
		if user.Role == server.RoleAdministrator {
			found = s.queries.Cancel(id)
		} else {
			owner = &user.ID
			found = s.queries.CancelOwn(user.Principal(), id)
		}
		if !found {
			found, err = s.history.requestCancel(r.Context(), id, owner)
		}
		if err == nil && !found {
			err = errNotRunning
		}
	}
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, "query cancelled", append(server.RequestAttrs(r.Context()),
		slog.String("actor_id", user.ID), slog.String("execution_id", id))...)
	w.WriteHeader(http.StatusNoContent)
}

var errNotRunning = &server.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such query running."}

// failure is an error as the client gets it.
type failure struct {
	status int
	// RequestID is there if the log says more.
	RequestID string `json:"request_id,omitempty"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	SQLState  string `json:"sqlstate,omitempty"`
	Detail    string `json:"detail,omitempty"`
	Hint      string `json:"hint,omitempty"`
	// Position counts characters of the SQL as the user wrote it, from 1.
	Position int `json:"position,omitempty"`
}

// explain describes the error of an execution, and logs what the client is not
// told.
func (s *Service) explain(r *http.Request, j job, statement parameters.Statement, id string, err error) *failure {
	if err == nil {
		return nil
	}
	log := func(level slog.Level, message string, cause error, f *failure) *failure {
		f.RequestID = server.RequestID(r.Context())
		s.logger.LogAttrs(r.Context(), level, message, append(server.RequestAttrs(r.Context()),
			slog.String("execution_id", id), slog.String("connection_id", j.connectionID), slog.Any("error", cause))...)
		return f
	}
	var sql *query.SQLError
	var known *server.APIError
	if problems := new(questions.Problems); errors.As(err, problems) { // The definition does not fit any more.
		err = j.apiError(*problems)
	}
	switch {
	case errors.As(err, &known):
		return &failure{status: known.Status, Code: known.Code, Message: known.Message}
	case errors.As(err, &sql) && sql.Foreign != "":
		return explainForeign(server.CurrentUser(r.Context()), j, sql)
	case errors.Is(err, query.ErrTimedOut) && !j.deadline.IsZero() && !time.Now().Before(j.deadline):
		return s.collectTimedOut()
	case errors.Is(err, query.ErrTimedOut):
		return simple("query_timed_out", "The query took longer than this connection allows.")
	case errors.As(err, &sql):
		return explainSQL(j, statement, sql)
	case errors.Is(err, query.ErrCanceled), errors.As(err, new(*query.ConsumerError)):
		return simple("query_canceled", "The query was cancelled.")
	case errors.Is(err, query.ErrCopy):
		return simple("copy_not_supported", "COPY is not supported, so it was not sent to the database. Use a SELECT statement.")
	}
	if errors.As(err, new(*query.RefusedError)) && server.CurrentUser(r.Context()).Role != server.RoleAdministrator {
		refused := connections.Refused()
		return log(slog.LevelWarn, "connection refused", err, simple(refused.Code, refused.Message))
	}
	if known := connections.FailureFor(server.CurrentUser(r.Context()), err); known != nil {
		f := &failure{status: known.Status, Code: known.Code, Message: known.Message}
		if cause := errors.Unwrap(err); cause != nil {
			return log(slog.LevelWarn, "data server failed", cause, f)
		}
		return f
	}
	return log(slog.LevelError, "execution failed", err,
		&failure{status: http.StatusInternalServerError, Code: "internal_error", Message: "Something went wrong. An administrator can find the details in the server log."})
}

func simple(code, message string) *failure {
	return &failure{status: http.StatusUnprocessableEntity, Code: code, Message: message}
}

// foreignCode is the beginning of the codes for failures of another database, which the
// query reads through foreign tables.
const foreignCode = "foreign_server_"

// explainForeign says what is wrong with another database. Its address and its user are
// details of a connection, so only administrators get them.
func explainForeign(user server.User, j job, sql *query.SQLError) *failure {
	f := simple(foreignCode+string(sql.Foreign), sql.Foreign.Message())
	f.SQLState = sql.SQLState
	if user.Role == server.RoleAdministrator && j.showSQL {
		f.Detail = strings.TrimSpace(sql.Message + "\n" + sql.Detail)
		f.Hint = "Check the other databases on the page of the connection."
		return f
	}
	if sql.Foreign == query.ForeignCanceled {
		return f // There is nothing to check.
	}
	f.Message += " An administrator can check it on the page of the connection."
	switch sql.SQLState {
	// A table, a column or a privilege. Other texts can name a server or a user.
	case "42P01", "42703", "42501":
		if j.showSQL {
			f.Detail = sql.Message
		}
	}
	return f
}

// notFilled is the code of a query that reads a materialized view that was never refreshed.
const notFilled = "view_not_filled"

func explainSQL(j job, statement parameters.Statement, sql *query.SQLError) *failure {
	if sql.NotFilled {
		// It is no mistake of the question. Only who writes SQL can do something about it.
		if !j.showDatabase {
			return simple(notFilled, "Nothing is wrong with the question. Its data has not been loaded yet.")
		}
		f := simple(notFilled, "This reads a materialized view that has no data yet. Someone who may change the database has to fill it with REFRESH MATERIALIZED VIEW.")
		f.Detail = sql.Message // It has the name.
		return f
	}
	f := simple("sql_error", sql.Message)
	f.SQLState = sql.SQLState
	if !j.showSQL {
		// PostgreSQL quotes the query in its messages.
		f.Message = "The query failed. Someone who can edit it can run it to see why."
		if strings.HasPrefix(sql.SQLState, "22") { // data_exception
			f.Message = "The query failed because of a value. Check the parameters."
		}
		return f
	}
	switch sql.SQLState {
	case "42P18", "42P08": // The type of a parameter is unknown or ambiguous.
		f.Message = statement.Message(sql.Message)
	}
	f.Detail, f.Hint = sql.Detail, sql.Hint
	if sql.InPlaces && f.Hint == "" {
		f.Hint = "Plotgres asks PostGIS for the longitude and latitude of each place, and that failed after the first rows were sent. Look for places outside the area of their reference system, or return the column with ST_AsEWKT."
	}
	if j.kind == questions.KindSQL { // Nobody wrote the SQL of the others.
		f.Position = statement.Position(sql.Position)
	}
	return f
}
