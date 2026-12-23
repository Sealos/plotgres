package runs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/results"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// areDefaults reports whether these values are the ones that a schedule uses.
func areDefaults(declared []parameters.Parameter, values parameters.Values) bool {
	defaults, err := parameters.Resolve(declared, nil)
	if err != nil {
		return false
	}
	given, err := parameters.Resolve(declared, values)
	return err == nil && maps.EqualFunc(defaults, given, func(a, b *string) bool {
		return a == b || a != nil && b != nil && *a == *b
	})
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
// access of the user was checked when the job was prepared. It returns false if the query
// has to run. to is called after j has the result.
func (s *Service) deliverStored(w http.ResponseWriter, r *http.Request, j *job, to func() output) bool {
	if !j.acceptStored || j.source == nil {
		return false
	}
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	stored, err := s.results.Find(ctx, *j.source)
	// An export can have more rows than what was stored for the screen.
	if err == nil && (stored == nil || j.export && stored.Summary.Truncation != query.Complete) {
		return false
	}
	if err == nil && j.export {
		err = store.InTx(ctx, s.db, func(tx pgx.Tx) error { return recordExport(ctx, tx, *j) })
	}
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return true
	}
	if !stored.MaySeeProblem(user, j.showSQL) {
		stored.Problem = ""
	}
	j.stored = stored
	out := to()
	out.begin("")
	err = stored.Read(ctx, out)
	var failed *failure
	switch {
	case err == nil:
	case errors.Is(err, results.ErrReplaced):
		failed = simple("stored_result_replaced", "This result was replaced while it was read. Load it again.")
	case ctx.Err() != nil:
		failed = simple("query_canceled", "Reading the result was cancelled.")
	default:
		s.logger.LogAttrs(ctx, slog.LevelError, "a stored result could not be delivered", append(server.RequestAttrs(ctx), slog.Any("error", err))...)
		failed = &failure{status: http.StatusInternalServerError, Code: "internal_error", RequestID: server.RequestID(ctx),
			Message: "Something went wrong. The server log has the details."}
	}
	out.end(stored.Summary, failed)
	return true
}

// recorded also stores what is delivered, if the question has a schedule. So the answer that
// one person waited for is there for everyone else. discard must be called at the end.
func (s *Service) recorded(ctx context.Context, j job, out output) (_ output, discard func()) {
	if j.source == nil {
		return out, func() {}
	}
	recorder, err := s.results.Record(ctx, *j.source)
	if err != nil {
		s.logger.LogAttrs(ctx, slog.LevelWarn, "a result is not stored", append(server.RequestAttrs(ctx), slog.Any("error", err))...)
		return out, func() {}
	}
	return recording{out, recorder}, recorder.Discard
}

// recording gives a result to a person and to a recorder. The person gets it also if it
// cannot be stored, so errors of the recorder are left to its end.
type recording struct {
	output
	recorder *results.Recorder
}

func (o recording) Columns(ctx context.Context, columns []query.Column) error {
	_ = o.recorder.Columns(ctx, columns)
	return o.output.Columns(ctx, columns)
}

func (o recording) Row(ctx context.Context, values [][]byte) error {
	_ = o.recorder.Row(ctx, values)
	return o.output.Row(ctx, values)
}

func (o recording) end(summary query.Summary, failed *failure) {
	if failed == nil {
		o.recorder.Save(summary)
	}
	o.output.end(summary, failed)
}

// forJob is the output of a job, which gets its outcome from perform.
type forJob struct{ query.Consumer }

func (forJob) begin(string)                {}
func (forJob) end(query.Summary, *failure) {}

// RunForJob implements results.Runner.
func (s *Service) RunForJob(ctx context.Context, user server.User, questionID string,
	record func(*results.Source) (query.Consumer, error)) (query.Summary, error) {
	r := (&http.Request{}).WithContext(server.WithUser(ctx, user))
	j, _, err := s.saved(r, nil, func(pgx.Tx) (string, error) { return questionID, nil })
	if err != nil {
		return query.Summary{}, refusedJob(err)
	}
	j.scheduled = true
	consumer, err := record(j.source)
	if err != nil {
		return query.Summary{}, err
	}
	p, err := s.perform(r, j, forJob{consumer}, func() {})
	if err != nil {
		return query.Summary{}, refusedJob(err)
	}
	if p.err == nil {
		return p.summary, nil
	}
	if ctx.Err() != nil {
		return p.summary, context.Cause(ctx)
	}
	// The error is stored, and others than the owner see it. So it says only what someone may
	// know who can use the connection and nothing else.
	j.showSQL = false
	anyone := server.WithUser(ctx, server.User{ID: user.ID, Role: server.RoleViewer})
	return p.summary, failedJob(s.explain(r.WithContext(anyone), j, p.statement, p.id, p.err), p.err)
}

// refusedJob explains why a job did not start.
func refusedJob(err error) error {
	known := new(server.APIError)
	if !errors.As(err, &known) || errors.Is(err, access.ErrNotFound) {
		return err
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
	return &results.RunError{Message: message, Passing: isPassing(known.Status, known.Code, "")}
}

func failedJob(f *failure, err error) error {
	message := f.Message
	switch {
	case f.Code == "sql_error":
		message = fmt.Sprintf("The query failed with the error %s. Open the question and run it to see why.", f.SQLState)
	case f.Code == "query_canceled":
		message = "Someone cancelled the query."
	case f.status >= http.StatusInternalServerError:
		return err // Only the log says more.
	}
	return &results.RunError{Message: message, Passing: isPassing(f.status, f.Code, f.SQLState)}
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
	return status == http.StatusTooManyRequests || status >= http.StatusInternalServerError || strings.HasPrefix(code, "data_server_")
}
