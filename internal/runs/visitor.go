package runs

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/server"
)

// What a visitor with a public link gets at most of a connection, if its own limits are not
// lower. A question that needs more time can have a schedule: then its stored result is shown.
const (
	visitorRows    = 10_000
	visitorBytes   = 5_000_000
	visitorTimeout = 30 * time.Second
)

const (
	// recentTime is how long the answer for one visitor is good for the next ones with the
	// same link, and recentBytes how much of all answers is kept in memory.
	recentTime  = time.Minute
	recentBytes = 16 << 20
)

// Visit is what a visitor asks for.
type Visit struct {
	DashboardID, CardID string
	// Version is that of the dashboard on their screen.
	Version int
	Filters dashboards.FilterValues
}

// RunForVisitor answers with the rows of a card. The user of the request must be one of
// server.WithVisitor: it runs with the access that the maker of the link has now, which is
// watched until the last row, together with the link. What it answers when something goes
// wrong says nothing about the query, the database or the people behind it.
func (s *Service) RunForVisitor(w http.ResponseWriter, r *http.Request, visit Visit) {
	r = r.WithContext(query.InBackground(r.Context()))
	j, _, err := s.saved(r, func(tx pgx.Tx) (string, valuesFor, error) {
		card, err := dashboards.CardToRun(r.Context(), tx, server.CurrentUser(r.Context()), visit.DashboardID, visit.CardID, &visit.Version)
		return card.QuestionID, func(declared []parameters.Parameter) (parameters.Values, error) {
			return card.ValuesForVisitor(visit.Filters, declared)
		}, err
	})
	j.visitor, j.acceptStored = true, true
	if err != nil {
		s.refuse(w, r, j, err)
		return
	}
	b := newBatches(w)
	defer b.end()
	out := func() output {
		return &forVisitor{ndjson: ndjson{w: w, r: r, batches: b, job: j}, stored: j.stored != nil}
	}
	if !s.deliverStored(w, r, &j, out) {
		s.run(w, r, j, b, out())
	}
}

// limitForVisitor makes the limits of a connection those of a visitor.
func limitForVisitor(c *query.Connection) {
	c.RowLimit, c.ByteLimit = min(c.RowLimit, visitorRows), min(c.ByteLimit, visitorBytes)
	c.StatementTimeout = min(c.StatementTimeout, visitorTimeout)
}

// refuse answers a request that has no output yet.
func (s *Service) refuse(w http.ResponseWriter, r *http.Request, j job, err error) {
	if !j.visitor {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	known, visible := new(server.APIError), new(dashboards.FilterError)
	switch {
	case errors.As(err, visible):
		known = visible.APIError
	case errors.As(err, &known):
		s.logger.LogAttrs(r.Context(), slog.LevelInfo, "a card of a public link was refused", append(server.RequestAttrs(r.Context()),
			slog.String("share_link_id", server.CurrentUser(r.Context()).Link.ID), slog.String("code", known.Code))...)
		known = toVisitor(known.Code)
	case r.Context().Err() != nil:
		return // Nobody is left to read it.
	default:
		s.logger.LogAttrs(r.Context(), slog.LevelError, "a card of a public link failed", append(server.RequestAttrs(r.Context()),
			slog.Any("error", err))...)
		known = errCardFailed
	}
	server.WriteError(w, r, known.Status, known.Code, known.Message)
}

var (
	errCardFailed = server.Invalid("card_failed", "This card cannot be shown now.")
	errCardSlow   = server.Invalid("card_slow", "This card took too long.")
	errChanged    = &server.APIError{Status: http.StatusConflict, Code: "dashboard_changed", Message: "This was changed just now. Load it again."}
	// ErrBusy asks a visitor to come again.
	ErrBusy = &server.APIError{Status: http.StatusTooManyRequests, Code: "busy", Message: "Many people are looking at this now. Try again in a moment."}
)

// toVisitor returns what a visitor may know of an error, by its code. All that is not listed
// looks the same.
func toVisitor(code string) *server.APIError {
	switch code {
	case access.ErrLinkGone.Code, access.ErrNotFound.Code, access.ErrForbidden.Code, server.ErrSignInRequired.Code:
		return access.ErrLinkGone
	case "version_conflict":
		return errChanged
	case "too_many_queries", "shutting_down":
		return ErrBusy
	case "query_timed_out":
		return errCardSlow
	}
	return errCardFailed
}

// forVisitor writes the lines for a visitor. They have no identifiers, no times of the database
// and only the errors above.
type forVisitor struct {
	ndjson
	stored      bool
	rows, bytes int64
}

func (o *forVisitor) begin(string) {
	if o.begun {
		return
	}
	o.begun = true
	h := o.w.Header()
	h.Set("Content-Type", "application/x-ndjson")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	o.w.WriteHeader(http.StatusOK)
	if o.stored {
		_ = o.line(struct {
			At time.Time `json:"stored_at"`
		}{o.job.stored.At})
	}
}

func (o *forVisitor) tell(now state) {
	line := "{\"state\":\"waiting\"}\n"
	if now == running {
		line = "{\"state\":\"running\"}\n"
	}
	o.batches.repeat([]byte(line))
}

// firstOwnType is where the identifiers of types begin that PostgreSQL does not bring itself.
const firstOwnType = 16384

func (o *forVisitor) Columns(ctx context.Context, columns []query.Column) error {
	o.executionID = "" // So that it is left out.
	columns = slices.Clone(columns)
	for i := range columns {
		if columns[i].TypeOID >= firstOwnType {
			columns[i].Type = "text" // The name can have that of a schema. The page shows them all as texts.
		}
	}
	return o.ndjson.Columns(ctx, columns)
}

// errEnough ends a stored result that has more than a visitor gets.
var errEnough = errors.New("a visitor gets no more rows")

func (o *forVisitor) Row(ctx context.Context, values [][]byte) error {
	for _, value := range values {
		o.bytes += int64(len(value))
	}
	if o.rows == visitorRows || o.stored && o.bytes > visitorBytes {
		return errEnough
	}
	o.rows++
	return o.ndjson.Row(ctx, values)
}

func (o *forVisitor) end(summary query.Summary, failed *failure) {
	o.batches.end()
	type problem struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	last := struct {
		RowCount  int64    `json:"row_count"`
		Truncated bool     `json:"truncated"`
		Error     *problem `json:"error,omitempty"`
	}{o.rows, summary.Truncation != query.Complete, nil}
	if failed != nil {
		known := toVisitor(failed.Code)
		if !o.begun {
			server.WriteError(o.w, o.r, known.Status, known.Code, known.Message)
			return
		}
		last.Error = &problem{known.Code, known.Message}
	}
	_ = o.line(last)
	o.batches.finish()
}

// recent has the last answers for visitors, by flightKey. That names the link, the version of
// the question, the values and all settings of the connection. Whoever gets one was checked
// just before, as for a run. So a page that many people open asks the database once a minute.
type recent struct {
	mu      sync.Mutex
	answers map[string]*recentAnswer
	bytes   int
}

type recentAnswer struct {
	result  result
	summary query.Summary
	expiry  *time.Timer
}

func (r *recent) find(key string) *recentAnswer {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.answers[key]
}

// add keeps an answer for a while. If there is no room, others make some, whichever they are.
func (r *recent) add(key string, a *recentAnswer) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.remove(key, r.answers[key])
	for other, answer := range r.answers {
		if r.bytes+a.size() <= recentBytes {
			break
		}
		r.remove(other, answer)
	}
	r.answers[key] = a
	r.bytes += a.size()
	a.expiry = time.AfterFunc(recentTime, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.remove(key, a)
	})
}

// remove needs the mutex. It does nothing if another answer is there by now.
func (r *recent) remove(key string, a *recentAnswer) {
	if a != nil && r.answers[key] == a {
		delete(r.answers, key)
		r.bytes -= a.size()
		a.expiry.Stop() // Until it fires, it would keep the answer in memory.
	}
}

func (a *recentAnswer) size() int {
	size := 1000 + a.result.bytes // The key, the columns and the rest.
	for _, column := range a.result.columns {
		size += len(column.Name) + len(column.Type) + valueOverhead
	}
	return size
}
