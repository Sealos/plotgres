package runs

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/results"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/timeline"
)

// areDefaults reports whether these values are the ones that a schedule uses.
func areDefaults(declared []parameters.Parameter, values parameters.Values) bool {
	defaults, err := parameters.Resolve(declared, nil)
	if err != nil {
		return false
	}
	given, err := parameters.Resolve(declared, values)
	return err == nil && maps.EqualFunc(defaults, given, func(a, b parameters.Value) bool { return slices.Equal(a, b) && (a == nil) == (b == nil) })
}

// storedBody tells the client that a result was stored, and from when it is.
type storedBody struct {
	At  time.Time `json:"at"`
	Old bool      `json:"old"`
	// Problem is why it is old, for those who may know.
	Problem string `json:"problem,omitempty"`
}

func describeStored(j job) *storedBody {
	if j.stored == nil {
		return nil
	}
	return &storedBody{j.stored.At, j.stored.Old, j.stored.Problem}
}

// deliverStored answers with the stored result, if that is accepted and there is one. The
// access of the user is checked as for a run: again now, because the body of the request can
// have arrived late, and until they have the last row. It returns false if the query has to
// run. to is called after j has the result.
func (s *Service) deliverStored(w http.ResponseWriter, asked *http.Request, j *job, to func() output) bool {
	if !j.acceptStored || j.source == nil {
		return false
	}
	var out output // nil until there is something to deliver
	err := s.recheck.Read(asked, s.db, j.need(), func(r *http.Request, level access.Level) error {
		ctx := r.Context()
		j.setLevel(level)
		stored, err := s.results.Find(ctx, *j.source)
		// An export can have more rows than what was stored for the screen, or fewer.
		if err != nil || stored == nil || j.export && (stored.Summary.Truncation != query.Complete || stored.Summary.Rows > s.export.Rows) {
			return err
		}
		if j.exact {
			// It was stored for the screen, where places are GeoJSON.
			if converted, err := hasPlaces(ctx, stored); err != nil || converted {
				return err
			}
		}
		if j.export {
			if err := store.InTx(ctx, s.db, func(tx pgx.Tx) error { return recordExport(ctx, tx, *j) }); err != nil {
				return err
			}
		}
		if !stored.MaySeeProblem(server.CurrentUser(ctx), j.showSQL) {
			stored.Problem = ""
		}
		j.stored = stored
		out = to()
		out.begin("")
		return stored.Read(ctx, out)
	})
	switch {
	case out != nil:
		out.end(j.order.Complete(j.stored.Summary), s.explainStored(asked, err))
	case err != nil:
		s.refuse(w, asked, *j, err)
	default:
		return false
	}
	return true
}

// hasPlaces reports whether a stored result has columns of PostGIS.
func hasPlaces(ctx context.Context, stored *results.Stored) (bool, error) {
	var found placesFound
	err := stored.Read(ctx, &found)
	if errors.Is(err, errColumnsKnown) {
		err = nil
	}
	return bool(found), err
}

// placesFound is a query.Consumer that reads nothing but the columns.
type placesFound bool

var errColumnsKnown = errors.New("the columns are known")

func (f *placesFound) Columns(_ context.Context, columns []query.Column) error {
	*f = placesFound(slices.ContainsFunc(columns, query.Column.IsPlace))
	return errColumnsKnown
}

func (*placesFound) Row(context.Context, [][]byte) error { return nil }

// explainStored describes why a stored result ends early.
func (s *Service) explainStored(asked *http.Request, err error) *failure {
	ctx, known := asked.Context(), new(server.APIError)
	switch {
	case err == nil:
		return nil
	case errors.As(err, &known): // The access ended.
		return &failure{status: known.Status, Code: known.Code, Message: known.Message}
	case errors.Is(err, results.ErrReplaced):
		return simple("stored_result_replaced", "This result was replaced while it was read. Load it again.")
	case ctx.Err() != nil:
		return simple("query_canceled", "Reading the result was cancelled.")
	}
	s.logger.LogAttrs(ctx, slog.LevelError, "a stored result could not be delivered", append(server.RequestAttrs(ctx), slog.Any("error", err))...)
	return &failure{status: http.StatusInternalServerError, Code: "internal_error", RequestID: server.RequestID(ctx),
		Message: "Something went wrong. An administrator can find the details in the server log."}
}

// recorded also stores the rows that a query returns, if the question has a schedule. So the
// answer that one person waited for is there for everyone else. It is between the query and
// the flight, because a client that leaves must not cut what is stored. The recorder is nil
// if nothing is stored, and must be discarded otherwise.
func (s *Service) recorded(ctx context.Context, j job, to query.Consumer) (query.Consumer, *results.Recorder) {
	// A job has a recorder of its own, and a visitor gets fewer rows than others.
	if j.source == nil || j.export || j.scheduled || j.visitor {
		return to, nil
	}
	recorder, err := s.results.Record(ctx, *j.source)
	if err != nil {
		s.logger.LogAttrs(ctx, slog.LevelWarn, "a result is not stored", append(server.RequestAttrs(ctx), slog.Any("error", err))...)
		return to, nil
	}
	return recording{to, recorder, j.exact}, recorder
}

// recording gives a result to people and to a recorder. They get it also if it cannot be
// stored, so errors of the recorder are left to its end.
type recording struct {
	query.Consumer
	recorder *results.Recorder
	// exact is job.exact. What is stored is for the screen, so a result with places is not.
	exact bool
}

func (o recording) Columns(ctx context.Context, columns []query.Column) error {
	if o.exact && slices.ContainsFunc(columns, query.Column.IsPlace) {
		o.recorder.Refuse()
	}
	_ = o.recorder.Columns(ctx, columns)
	return o.Consumer.Columns(ctx, columns)
}

func (o recording) Row(ctx context.Context, values [][]byte) error {
	_ = o.recorder.Row(ctx, values)
	return o.Consumer.Row(ctx, values)
}

// forJob is the output of a job, which gets its outcome from execute.
type forJob struct {
	query.Consumer
	job job
}

func (o forJob) Columns(ctx context.Context, columns []query.Column) error {
	return o.Consumer.Columns(ctx, o.job.titled(columns))
}

func (forJob) begin(string)                {}
func (forJob) tell(state)                  {}
func (forJob) end(query.Summary, *failure) {}

// RunForJob implements results.Runner. The owner has no session, and otherwise what holds for
// a person who runs the question holds for them: their access is checked now, and watched
// until the query ends.
func (s *Service) RunForJob(ctx context.Context, owner server.User, questionID string,
	record func(*results.Source) (query.Consumer, error)) (query.Summary, error) {
	summary, err := s.runWhole(AsOwner(ctx, owner), wholeQuestion(questionID), true, func(j job) (query.Consumer, error) { return record(j.source) })
	return summary, refusedJob(err)
}

// AsOwner returns the request of a job, which has the access of the owner of its schedule.
func AsOwner(ctx context.Context, owner server.User) *http.Request {
	return (&http.Request{}).WithContext(query.InBackground(server.WithOwner(ctx, owner)))
}

// wholeQuestion finds a question for its default values.
func wholeQuestion(id string) func(pgx.Tx) (string, valuesFor, error) {
	return func(pgx.Tx) (string, valuesFor, error) {
		return id, func(_, _ []parameters.Parameter) (given, error) { return given{}, nil }, nil
	}
}

// Card is a card of a dashboard with the values of its filters.
type Card struct {
	DashboardID, ID string
	// Version is that of the dashboard from which the rest is.
	Version int
	Filters dashboards.FilterValues
}

// RunCard runs the question of a card, and gives the rows to something else than a browser.
// scheduled is whether nobody waits for them: r is then from AsOwner. begin gets the
// connection before the query runs. The errors are those of RunForJob, and
// dashboards.ErrVersionConflict.
func (s *Service) RunCard(r *http.Request, card Card, scheduled bool, begin func(connectionID string) (query.Consumer, error)) (query.Summary, error) {
	summary, err := s.runWhole(r, func(tx pgx.Tx) (string, valuesFor, error) {
		return s.cardToRun(r, tx, card, &card.Version)
	}, scheduled, func(j job) (query.Consumer, error) { return begin(j.connectionID) })
	if errors.Is(err, dashboards.ErrVersionConflict) {
		return summary, err
	}
	return summary, refusedJob(err)
}

// RunForPerson runs a saved question with its default values for the person who sent the
// request, and gives the rows to something else than their browser. A *results.RunError says
// why the query failed, and an APIError why it did not start.
func (s *Service) RunForPerson(r *http.Request, questionID string, to query.Consumer) (query.Summary, error) {
	return s.runWhole(r, wholeQuestion(questionID), false, func(job) (query.Consumer, error) { return to, nil })
}

// runWhole runs a question for whoever sent the request, until its last row. The errors of the
// query itself are those of failedJob.
func (s *Service) runWhole(asked *http.Request, find func(pgx.Tx) (string, valuesFor, error), scheduled bool,
	begin func(job) (query.Consumer, error)) (query.Summary, error) {
	j, _, err := s.saved(asked, find, true)
	if err != nil {
		return query.Summary{}, err
	}
	j.scheduled = scheduled
	consumer, err := begin(j)
	if err != nil {
		return query.Summary{}, err
	}
	j.source = nil // What is stored of the result is up to begin.
	return s.runJob(asked, j, consumer)
}

// runJob runs a job for whoever sent the request, until its last row.
func (s *Service) runJob(asked *http.Request, j job, consumer query.Consumer) (query.Summary, error) {
	ctx := asked.Context()
	connection, err := s.connections.Load(ctx, j.connectionID)
	if err != nil {
		return query.Summary{}, err
	}
	if j.visitor {
		limitForVisitor(&connection)
	}
	r, _, err := s.recheck.Now(asked, s.db, j.need())
	if err != nil {
		return query.Summary{}, err
	}
	if aware, ok := consumer.(timeline.Aware); ok {
		j.began = func(now time.Time) { aware.About(timeline.Run{Now: timeline.At(now), Visualization: j.visualization}) }
	}
	j.recorder, _ = consumer.(*results.Recorder)
	user := server.CurrentUser(r.Context())
	watched, end := context.WithCancelCause(r.Context())
	defer end(nil)
	defer s.history.watchReader(access.UseBy(user, j.need()), end)()

	// Without a key, so that no person waits for it.
	f, _ := s.flights.join(watched, flightKeys{}, forJob{consumer, j}, &batches{})
	defer context.AfterFunc(watched, func() { f.leave(true) })()
	s.execute(f, user, j, connection)
	switch {
	case f.err == nil:
		return f.summary, nil
	case ctx.Err() != nil:
		return f.summary, context.Cause(ctx)
	case watched.Err() != nil:
		return f.summary, s.recheck.WhyEnded(asked, s.db, j.need())
	case errors.As(f.err, new(*server.APIError)):
		// Making the statement again failed, in words for this person only.
		return f.summary, f.err
	}
	// The error is stored, and others than the owner see it. So it says only what someone may
	// know who can use the connection and nothing else.
	j.showSQL, j.showDatabase = false, false
	anyone := server.WithOwner(ctx, server.User{ID: user.ID, Role: server.RoleViewer})
	return f.summary, failedJob(s.explain(r.WithContext(anyone), j, f.statement, f.id, f.err), f.err)
}

// refusedJob explains why a job did not start, or could not go on.
func refusedJob(err error) error {
	known := new(server.APIError)
	switch {
	case !errors.As(err, &known), errors.Is(err, access.ErrNotFound):
		return err
	case errors.Is(err, server.ErrSignInRequired): // The owner is not active any more.
		return access.ErrNotFound
	case errors.Is(err, access.ErrForbidden): // See access.Recheck.WhyEnded.
		return &results.RunError{Message: "The access of the owner changed while the query ran.", Passing: true}
	}
	message := known.Message
	switch {
	case known.Code == "invalid_definition": // The message can name tables.
		message = questions.Problems{}.APIError(access.View).Message
	case known.Code == "parameter_required":
		message = "A required parameter has no default value."
	case strings.HasPrefix(known.Code, "data_server_"), strings.HasPrefix(known.Code, "refused_"): // Or the server.
		message = "The database could not be read. An administrator can test the connection to see why."
	}
	return &results.RunError{Message: message, Passing: isPassing(known.Status, known.Code, ""), Database: isUnreachable(known.Code)}
}

func failedJob(f *failure, err error) error {
	message := f.Message
	switch {
	case f.Code == "query_canceled", isCanceledByPerson(err):
		return &results.RunError{Message: "Someone cancelled the query.", Canceled: true}
	case f.Code == "sql_error":
		message = "The query failed. Someone who can edit the question can run it to see why."
	case f.status >= http.StatusInternalServerError:
		return err // Only the log says more.
	}
	foreign, isForeign := strings.CutPrefix(f.Code, foreignCode)
	passing := isPassing(f.status, f.Code, f.SQLState)
	if failure := query.ForeignFailure(foreign); isForeign {
		// Such as a lock there. The code of a wrong password is that of any lost connection.
		passing = failure.IsPassing() || failure == query.ForeignFailed && isPassing(f.status, "sql_error", f.SQLState)
	}
	return &results.RunError{Message: message, Passing: passing, TimedOut: f.Code == "query_timed_out",
		Database: isForeign || f.Code == "sql_error" || f.Code == notFilled || f.Code == "query_timed_out" || isUnreachable(f.Code)}
}

// isCanceledByPerson reports whether someone at the database ended a query. A time limit of the
// database user has the same code, and must not pass for that: a question that always reaches it
// would fail without a word. Only the message tells them apart, so in another language than
// English this is false, and the query is tried again.
func isCanceledByPerson(err error) bool {
	sql := new(query.SQLError)
	return errors.As(err, &sql) && !errors.Is(err, query.ErrTimedOut) && query.IsCanceledByPerson(sql.SQLState, sql.Message)
}

// isUnreachable reports whether a query could not run because of the data server or the way to
// it. The other codes that begin like this are rules of Plotgres, such as a host that is not
// allowed.
func isUnreachable(code string) bool {
	category, found := strings.CutPrefix(code, "data_server_")
	return found && slices.Contains([]pgdial.Category{
		pgdial.NameResolution, pgdial.Unreachable, pgdial.TimedOut, pgdial.TLS, pgdial.Authentication, pgdial.NoDatabase,
		pgdial.ClientCertificateRefused, pgdial.ClientCertificateExpired, pgdial.ClientCertificateEarly,
		pgdial.SSHUnreachable, pgdial.SSHHostKey, pgdial.SSHAuthentication, pgdial.SSHForwarding, pgdial.SSHTarget,
		pgdial.TooMany, pgdial.Unavailable, pgdial.Lost, pgdial.Rejected,
	}, pgdial.Category(category))
}

// isPassing reports whether it is worth trying the same query again soon. A query that
// takes too long is not, because the database would have to work for it again and again.
func isPassing(status int, code, sqlState string) bool {
	if code == "sql_error" && len(sqlState) == 5 {
		switch sqlState[:2] {
		// Lost connections, conflicts, missing resources, locks, a stop and a failing disk.
		case "08", "40", "53", "55", "57", "58":
			return true
		}
		return false
	}
	return code == notFilled || status == http.StatusTooManyRequests || status >= http.StatusInternalServerError || strings.HasPrefix(code, "data_server_")
}
