// Package publicapi is the versioned API for programs, below /api/v1. It has only what is meant to stay,
// unlike the other routes, which belong to the web app of the same release. Every request needs a token,
// see the package tokens. What it may do is decided where it is decided for people.
package publicapi

import (
	"context"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/alerts"
	"github.com/Sealos/plotgres/internal/catalog"
	"github.com/Sealos/plotgres/internal/connections"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/results"
	"github.com/Sealos/plotgres/internal/runs"
	"github.com/Sealos/plotgres/internal/server"
)

// Prefix is where all addresses of this version begin.
const Prefix = "/api/v1"

// Service answers programs.
type Service struct {
	logger *slog.Logger
	// public is where people open Plotgres, for the addresses of pages.
	public      address.Public
	connections *connections.Service
	questions   *questions.Service
	dashboards  *dashboards.Service
	library     *library.Service
	catalog     *catalog.Service
	runs        *runs.Service
	results     *results.Service
	alerts      *alerts.Service
	description func() []byte
}

// New returns a Service.
func New(logger *slog.Logger, public address.Public, connections *connections.Service, questions *questions.Service, dashboards *dashboards.Service,
	library *library.Service, catalog *catalog.Service, runs *runs.Service, results *results.Service, alerts *alerts.Service) *Service {
	s := &Service{logger: logger, public: public, connections: connections, questions: questions, dashboards: dashboards, library: library, catalog: catalog, runs: runs, results: results, alerts: alerts}
	s.description = sync.OnceValue(s.describe)
	return s
}

// endpoint is a route together with its description. Both are made from the same place, so neither can
// have what the other does not.
type endpoint struct {
	server.Route
	summary, details string
	// also are scopes that are needed in addition to one of Route.Scopes.
	also  []server.Scope
	query []queryParameter
	// body and answer are values of the types that are read and written. answer is nil for 204.
	body, answer any
	status       int
	// csv is whether the answer can also be a file.
	csv bool
}

type queryParameter struct {
	name, kind, doc string
}

var (
	anyScope   = server.Scopes
	reading    = []server.Scope{server.ScopeReadLibrary}
	writing    = []server.Scope{server.ScopeWriteLibrary}
	scheduling = []server.Scope{server.ScopeSchedule}
	paging     = []queryParameter{{"q", "string", "Only those that have all of these words, or words that begin like them, in their name, description, tags, connection or the names of people."}, {"limit", "integer", "How many to return, from 1 to 200. The default is 100."}, {"after", "string", "The next_after of the previous page."}}
	csvDetails = " With the header Accept: text/csv, the answer is a CSV file, with the limits of an export."
)

const cutDetails = " An error before the first row has an HTTP status. If the query fails after that, the connection is cut, so that a part is never taken for all of it."

const goesOutDetails = " What also leaves Plotgres by itself, through a public link, inside another site, or through a report or an alert that belongs to someone else or tells others, cannot be changed with a token, except for its tags: that is 409 with goes_out."

func (s *Service) endpoints() []endpoint {
	route := func(method, path string, least server.Access, scopes []server.Scope, handler http.HandlerFunc) server.Route {
		return server.Route{Method: method, Path: Prefix + path, Access: least, Scopes: scopes, Handler: handler}
	}
	inspecting := func(r server.Route) server.Route {
		r.InspectsToken = true
		return r
	}
	return []endpoint{
		{Route: route(http.MethodGet, "/connections", server.SignedIn, anyScope, s.listConnections),
			summary: "List the connections that the token may use", answer: connectionList{}},
		{Route: route(http.MethodGet, "/connections/{id}/schema", server.Editor, []server.Scope{server.ScopeReadSchema}, s.schema),
			summary: "Read the tables and columns of a connection", details: "Needs the access explore. It has what the database user of the connection can read.", answer: schema{}},
		{Route: route(http.MethodPost, "/connections/{id}/run", server.Editor, []server.Scope{server.ScopeRunSQL}, s.runSQL),
			summary: "Run SQL, or a definition without SQL, that is not saved", details: "Needs the access sql, or explore for a definition." + csvDetails + cutDetails, body: sqlRun{}, answer: result{}, csv: true},

		{Route: route(http.MethodGet, "/questions", server.SignedIn, reading, s.listQuestions),
			summary: "List questions", details: "They are ordered by their identifiers.", query: paging, answer: questionList{}},
		{Route: route(http.MethodPost, "/questions", server.Editor, writing, with(s, http.StatusCreated, s.CreateQuestion)), also: []server.Scope{server.ScopeRunSQL},
			summary: "Create a question, in SQL or with a definition", details: "Needs a personal token with the scope sql:run too, and the access sql, or explore for a definition. Without folder_id, the answer is folder_required.", body: newQuestion{}, answer: question{}, status: http.StatusCreated},
		{Route: route(http.MethodGet, "/questions/{id}", server.SignedIn, reading, on(s, http.StatusOK, read(s.Question))),
			summary: "Read a question", answer: question{}},
		{Route: route(http.MethodPatch, "/questions/{id}", server.Editor, writing, on(s, http.StatusOK, s.ChangeQuestion)),
			summary: "Change a question", details: "What is left out stays. Needs the access sql, or explore for the kind builder." + goesOutDetails, body: questionChange{}, answer: question{}},
		{Route: route(http.MethodPost, "/questions/{id}/run", server.SignedIn, reading, s.runQuestion),
			summary: "Run a question", details: strings.TrimSpace(csvDetails + cutDetails), body: questionRun{}, answer: result{}, csv: true},
		{Route: route(http.MethodGet, "/questions/{id}/schedule", server.SignedIn, reading, on(s, http.StatusOK, read(s.QuestionSchedule))),
			summary: "Read when a question runs by itself", answer: scheduleState{}},
		{Route: route(http.MethodPut, "/questions/{id}/schedule", server.Editor, scheduling, on(s, http.StatusOK, s.ScheduleQuestion)),
			summary: "Run a question by itself, and store its result", details: "Needs a personal token, and the access sql, or explore for the kind builder. It goes on when the token has ended. A schedule that belongs to someone else is not changed.", body: schedule{}, answer: scheduleState{}},
		{Route: route(http.MethodGet, "/questions/{id}/alerts", server.Editor, scheduling, on(s, http.StatusOK, read(s.listAlerts))),
			summary: "List your alerts on a question", answer: alertList{}},
		{Route: route(http.MethodPost, "/questions/{id}/alerts", server.Editor, scheduling, on(s, http.StatusCreated, s.CreateAlert)),
			summary: "Create an alert for yourself", details: "Needs a personal token. It goes on when the token has ended.", body: newAlert{}, answer: alert{}, status: http.StatusCreated},

		{Route: route(http.MethodGet, "/dashboards", server.SignedIn, reading, s.listDashboards),
			summary: "List dashboards", details: "They are ordered by their identifiers.", query: paging, answer: dashboardList{}},
		{Route: route(http.MethodPost, "/dashboards", server.Editor, writing, with(s, http.StatusCreated, s.CreateDashboard)),
			summary: "Create a dashboard", details: "Needs a personal token. Without folder_id, the answer is folder_required.", body: newDashboard{}, answer: dashboard{}, status: http.StatusCreated},
		{Route: route(http.MethodGet, "/dashboards/{id}", server.SignedIn, reading, on(s, http.StatusOK, read(s.Dashboard))),
			summary: "Read a dashboard", answer: dashboard{}},
		{Route: route(http.MethodPatch, "/dashboards/{id}", server.Editor, writing, on(s, http.StatusOK, s.ChangeDashboard)),
			summary: "Change a dashboard, with its cards and filters", details: "What is left out stays." + goesOutDetails, body: dashboardChange{}, answer: dashboard{}},
		{Route: route(http.MethodPost, "/dashboards/{id}/cards/{card_id}/run", server.SignedIn, reading, s.runCard),
			summary: "Run the question of a card, with values for the filters of the dashboard", details: strings.TrimSpace(csvDetails + cutDetails), body: cardRun{}, answer: result{}, csv: true},

		{Route: route(http.MethodGet, "/folders", server.SignedIn, reading, with(s, http.StatusOK, s.listFolders)),
			summary: "List the folders", answer: folderList{}},
		{Route: route(http.MethodPost, "/folders", server.Editor, writing, with(s, http.StatusCreated, s.CreateFolder)),
			summary: "Create a folder", body: newFolder{}, answer: folder{}, status: http.StatusCreated},
		{Route: route(http.MethodPost, "/library/move", server.Editor, writing, s.move),
			summary: "Move questions and dashboards into a folder", details: "All of them move, or none. What others depend on does not move into the personal folder: that is 409 with others_depend.", body: moving{}, status: http.StatusNoContent},

		{Route: inspecting(route(http.MethodGet, "/executions", server.SignedIn, anyScope, s.listExecutions)),
			summary: "List the queries that this token runs now", details: "A query that still waits for its place is not there.", answer: executionList{}},
		{Route: inspecting(route(http.MethodPost, "/executions/{id}/cancel", server.SignedIn, anyScope, s.cancel)),
			summary: "Cancel a query that this token runs", details: "To close the connection of a request cancels its query too.", status: http.StatusNoContent},

		{Route: route(http.MethodGet, "/openapi.json", server.SignedIn, anyScope, s.openAPI),
			summary: "Read this description", answer: map[string]any{}},
	}
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	var routes []server.Route
	for _, e := range s.endpoints() {
		e.OnlyReads = e.csv // Those that run a query.
		routes = append(routes, e.Route)
	}
	return routes
}

func (s *Service) fail(w http.ResponseWriter, r *http.Request, err error) {
	if refused := new(server.APIError); errors.As(err, &refused) && refused.Code == server.ErrScope().Code {
		// Only what asks the database something needs a scope in addition to that of its route.
		server.ChallengeScope(w, server.ScopeWriteLibrary, server.ScopeRunSQL)
	}
	server.WriteFailure(w, r, s.logger, err)
}

func (s *Service) answer(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, status, body)
}

func (s *Service) listConnections(w http.ResponseWriter, r *http.Request) {
	found, err := s.connections.List(r.Context(), server.CurrentUser(r.Context()))
	body := connectionList{Connections: []connection{}}
	for _, c := range found {
		body.Connections = append(body.Connections, connection{c.ID, c.Name, c.Access})
	}
	s.answer(w, r, http.StatusOK, body, err)
}

func (s *Service) schema(w http.ResponseWriter, r *http.Request) {
	id, err := access.PathID(r, "id")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	found, err := s.catalog.Get(r, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, schemaOf(found))
}

const (
	usualPage = 100
	maxPage   = 200
)

// page returns the part of the items that a request asks for, in the order of their identifiers. That
// order stays the same when something gets another name between two pages.
func page[T any](r *http.Request, items []T, idOf func(T) string) (part []T, next *string, err error) {
	limit := usualPage
	if given := r.URL.Query().Get("limit"); given != "" {
		if limit, err = strconv.Atoi(given); err != nil || limit < 1 || limit > maxPage {
			return nil, nil, server.Invalid("invalid_limit", "The limit must be a whole number from 1 to 200.")
		}
	}
	slices.SortFunc(items, func(a, b T) int { return strings.Compare(idOf(a), idOf(b)) })
	if given := r.URL.Query().Get("after"); given != "" {
		after, err := access.ParseID(given)
		if err != nil {
			return nil, nil, server.Invalid("invalid_after", "Use the next_after of the previous page.")
		}
		items = slices.DeleteFunc(items, func(item T) bool { return idOf(item) <= after })
	}
	if len(items) > limit {
		last := idOf(items[limit-1])
		return items[:limit], &last, nil
	}
	return items, nil, nil
}

// keepFound removes the items that do not have the words of the parameter q.
func keepFound[T any](s *Service, r *http.Request, kind library.Kind, items []T, idOf func(T) string) ([]T, error) {
	text := r.URL.Query().Get("q")
	if text == "" {
		return items, nil
	}
	found, err := s.library.Find(r.Context(), server.CurrentUser(r.Context()), text, library.Everything)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, f := range found {
		known[f.ID] = known[f.ID] || f.Kind == kind
	}
	return slices.DeleteFunc(items, func(item T) bool { return !known[idOf(item)] }), nil
}

func (s *Service) listQuestions(w http.ResponseWriter, r *http.Request) {
	idOf := func(q questions.Listed) string { return q.ID }
	found, err := s.questions.List(r.Context(), server.CurrentUser(r.Context()))
	if err == nil {
		found, err = keepFound(s, r, library.Question, found, idOf)
	}
	body := questionList{Questions: []questionItem{}}
	if err == nil {
		found, body.NextAfter, err = page(r, found, idOf)
	}
	for _, q := range found {
		body.Questions = append(body.Questions, questionItem{q.ID, q.Name, q.Description, q.Kind, named(q.Connection), q.Tags, q.UpdatedAt})
	}
	s.answer(w, r, http.StatusOK, body, err)
}

func (s *Service) listDashboards(w http.ResponseWriter, r *http.Request) {
	idOf := func(d dashboards.Summary) string { return d.ID }
	found, err := s.dashboards.List(r.Context(), server.CurrentUser(r.Context()))
	if err == nil {
		found, err = keepFound(s, r, library.Dashboard, found, idOf)
	}
	body := dashboardList{Dashboards: []dashboardItem{}}
	if err == nil {
		found, body.NextAfter, err = page(r, found, idOf)
	}
	for _, d := range found {
		body.Dashboards = append(body.Dashboards, dashboardItemOf(d))
	}
	s.answer(w, r, http.StatusOK, body, err)
}

// run answers with what a program asks for, in the form that it accepts.
func (s *Service) run(w http.ResponseWriter, r *http.Request, ask runs.Ask) {
	if wantsCSV(r) {
		s.runs.AnswerCSV(w, r, ask)
		return
	}
	s.runs.AnswerJSON(w, r, ask)
}

// wantsCSV reports whether a request names the type. Everything else gets JSON.
func wantsCSV(r *http.Request) bool {
	for _, accepted := range strings.Split(strings.Join(r.Header.Values("Accept"), ","), ",") {
		if mediaType, _, err := mime.ParseMediaType(accepted); err == nil && mediaType == "text/csv" {
			return true
		}
	}
	return false
}

func (s *Service) runSQL(w http.ResponseWriter, r *http.Request) {
	var in sqlRun
	if !server.ReadJSON(w, r, &in) {
		return
	}
	id, err := access.PathID(r, "id")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.run(w, r, AskFor(id, in))
}

func (s *Service) runQuestion(w http.ResponseWriter, r *http.Request) {
	var in questionRun
	if !server.ReadJSON(w, r, &in) {
		return
	}
	id, err := access.PathID(r, "id")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.run(w, r, runs.Ask{QuestionID: id, Values: in.Values, Stored: in.Stored})
}

func (s *Service) runCard(w http.ResponseWriter, r *http.Request) {
	var in cardRun
	if !server.ReadJSON(w, r, &in) {
		return
	}
	id, err := access.PathID(r, "id")
	cardID := ""
	if err == nil {
		cardID, err = access.PathID(r, "card_id")
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.run(w, r, runs.Ask{DashboardID: id, CardID: cardID, Filters: in.Filters, Stored: in.Stored})
}

func (s *Service) listExecutions(w http.ResponseWriter, r *http.Request) {
	found, err := s.runs.RunningOf(r.Context(), *server.CurrentToken(r.Context()))
	s.answer(w, r, http.StatusOK, executionList{append([]runs.Running{}, found...)}, err)
}

func (s *Service) cancel(w http.ResponseWriter, r *http.Request) {
	id, err := access.PathID(r, "id")
	if err == nil {
		err = s.runs.CancelOf(r, id)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.logger.LogAttrs(context.WithoutCancel(r.Context()), slog.LevelInfo, "query cancelled", append(server.RequestAttrs(r.Context()),
		slog.String("execution_id", id))...)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) openAPI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(s.description())
}
