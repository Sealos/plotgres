package runs

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/results"
	"github.com/Sealos/plotgres/internal/server"
)

// What a visitor with a public link gets at most of a connection, if its own limits are not
// lower. A question that needs more time can have a schedule: then its stored result is shown.
const (
	visitorRows    = 10_000
	visitorBytes   = 5_000_000
	visitorTimeout = 30 * time.Second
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
		return s.cardToRun(r, tx, Card{DashboardID: visit.DashboardID, ID: visit.CardID, Filters: visit.Filters}, &visit.Version)
	}, true)
	j.visitor, j.acceptStored = true, true
	if err != nil {
		s.refuse(w, r, j, err)
		return
	}
	b := newBatches(w)
	defer b.end()
	out := &forVisitor{ndjson: ndjson{w: w, r: r, batches: b}, described: j, visualization: j.visualization.Drawn()}
	if !s.storedForVisitor(w, r, j, out) {
		s.run(w, r, j, b, out)
	}
	if out.unfit {
		s.logger.LogAttrs(r.Context(), slog.LevelInfo, "a card of a public link does not fit its result", append(server.RequestAttrs(r.Context()),
			slog.String("share_link_id", server.CurrentUser(r.Context()).Link.ID), slog.String("question_id", *j.questionID))...)
	}
}

// storedForVisitor is deliverStored for a visitor. The whole result is in memory before the first
// row is sent, and all visitors who ask for it at the same time share it.
func (s *Service) storedForVisitor(w http.ResponseWriter, asked *http.Request, j job, out *forVisitor) bool {
	if j.source == nil {
		return false
	}
	var found *answer // nil until there is something to deliver
	defer func() {
		if found != nil {
			found.leave()
		}
	}()
	err := s.recheck.Read(asked, s.db, j.need(), func(r *http.Request, _ access.Level) error {
		ctx := r.Context()
		stored, err := s.results.Find(ctx, *j.source)
		if err != nil || stored == nil {
			return err
		}
		if found, err = s.loadStored(ctx, server.CurrentUser(ctx).Link.ID, stored); err != nil {
			return err
		}
		out.storedAt = &stored.At
		out.begin("")
		return found.sendTo(ctx, out)
	})
	switch {
	case found != nil:
		if !errors.As(err, new(*server.APIError)) {
			err = nil // The client is gone, or was too slow, and gets nothing more anyway.
		}
		out.end(j.order.Complete(found.summary), s.explainStored(asked, err))
	case errors.Is(err, results.ErrReplaced): // The next attempt finds the new one.
		s.refuse(w, asked, j, ErrBusy)
	case err != nil:
		s.refuse(w, asked, j, err)
	default:
		return false
	}
	return true
}

// loadStored reads a stored result into memory, unless it is there. The caller has to leave the
// answer.
func (s *Service) loadStored(ctx context.Context, linkID string, stored *results.Stored) (*answer, error) {
	key := "stored " + linkID + " " + stored.ID() // No key of a flight looks like this.
	return s.answers.load(ctx, key, linkID, func(a *answer) error {
		a.summary = stored.Summary
		err := stored.Read(ctx, a)
		if errors.Is(err, errEnough) {
			a.summary.Truncation, err = query.TruncatedRows, nil
		}
		return err
	})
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
	errListFailed = server.Invalid("choices_failed", "This list cannot be shown now.")
	errCardEmpty  = server.Invalid("card_empty", "There is no data yet.")
	errCardSlow   = server.Invalid("card_slow", "This card took too long.")
	errChanged    = &server.APIError{Status: http.StatusConflict, Code: "dashboard_changed", Message: "This was changed just now. Load it again."}
	// ErrBusy asks a visitor to come again.
	ErrBusy = &server.APIError{Status: http.StatusTooManyRequests, Code: "busy", Message: "Many people are looking at this now. Try again in a moment."}
)

// toVisitor returns what a visitor may know of an error, by its code. All that is not listed
// looks the same.
func toVisitor(code string) *server.APIError {
	switch code {
	case access.ErrLinkGone.Code, access.ErrNotFound.Code, access.ErrForbidden.Code, server.ErrSignInRequired.Code, server.ErrTokenRequired.Code:
		return access.ErrLinkGone
	case "version_conflict":
		return errChanged
	case "too_many_queries", "shutting_down", listBusy, ErrBusy.Code:
		return ErrBusy
	case errListFailed.Code:
		return errListFailed
	case "query_timed_out":
		return errCardSlow
	case notFilled:
		return errCardEmpty
	}
	return errCardFailed
}

// forVisitor writes the lines for a visitor. They have no identifiers, no times of the database,
// only the errors above and, of a chart, only the columns and rows that it draws. The result that it gets
// is always complete and in memory, so its delivery has a limit in total.
type forVisitor struct {
	ndjson
	storedAt      *time.Time // of a stored result
	visualization questions.Visualization
	// described knows the headings and the order of the whole result.
	described job
	// drawn are the positions of the columns that are sent, or nil for all of them.
	drawn []int
	cut   [][]byte // the values of one row at drawn, used again for the next one
	// unfit is whether the result does not have what the chart needs. Then nothing of it is sent.
	unfit bool
	rows  int64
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
	if o.storedAt != nil {
		_ = o.line(struct {
			At time.Time `json:"stored_at"`
		}{*o.storedAt})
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

// errUnfit ends a result that a chart cannot draw.
var errUnfit = errors.New("the chart does not fit the result")

func (o *forVisitor) Columns(ctx context.Context, columns []query.Column) error {
	server.FinishBy(o.w, time.Now().Add(replayTime))
	o.executionID = "" // So that it is left out.
	columns = o.described.titled(columns)
	for i := range columns {
		if columns[i].TypeOID >= firstOwnType && !columns[i].IsPlace() {
			columns[i].Type = "text" // The name can have that of a schema. The page shows them all as texts.
		}
	}
	if o.visualization.Type != questions.Table {
		drawn, fits := drawnColumns(o.visualization, columns)
		if !fits {
			o.unfit = true
			return errUnfit
		}
		o.drawn = drawn
		sent := make([]query.Column, len(drawn))
		for i, position := range drawn {
			sent[i] = columns[position]
		}
		columns = sent
	}
	return o.ndjson.Columns(ctx, columns)
}

func (o *forVisitor) Row(ctx context.Context, values [][]byte) error {
	if most := o.visualization.DrawnRows(); most > 0 && o.rows == int64(most) {
		return nil // Nobody is told that there are more.
	}
	o.rows++
	if o.drawn != nil {
		o.cut = o.cut[:0]
		for _, position := range o.drawn {
			o.cut = append(o.cut, values[position])
		}
		values = o.cut
	}
	return o.ndjson.Row(ctx, values)
}

// numericTypes are those that a chart can draw, as in web/src/results/resultSet.ts.
var numericTypes = []string{"smallint", "integer", "bigint", "numeric", "real", "double precision"}

// drawnColumns returns the positions of the columns that a chart draws, in the order of the
// result. It returns false if one is missing, if several have its name or if it has no numbers
// where they are needed: then the page could not draw the chart either. v is only what is drawn.
func drawnColumns(v questions.Visualization, columns []query.Column) (positions []int, fits bool) {
	add := func(name string, numbers bool) bool {
		has := func(c query.Column) bool { return c.Name == name }
		position := slices.IndexFunc(columns, has)
		if position < 0 || slices.ContainsFunc(columns[position+1:], has) || numbers && !slices.Contains(numericTypes, columns[position].Type) {
			return false
		}
		if !slices.Contains(positions, position) {
			positions = append(positions, position)
		}
		return true
	}
	if v.Type == questions.Map {
		if v.XColumn == nil && (v.LatitudeColumn == nil || v.LongitudeColumn == nil) {
			return nil, false
		}
		// Latitude and longitude are checked where they are drawn. Everything else can have any type.
		for _, column := range []*string{v.XColumn, v.LatitudeColumn, v.LongitudeColumn, v.SizeColumn, v.GroupColumn} {
			if column != nil && !add(*column, column == v.LatitudeColumn || column == v.LongitudeColumn || column == v.SizeColumn) {
				return nil, false
			}
		}
		for _, series := range v.Series {
			if !add(series.Column, false) {
				return nil, false
			}
		}
		slices.Sort(positions)
		return positions, true
	}
	if len(v.Series) == 0 || v.XColumn == nil && v.Type != questions.KPI ||
		v.XColumn != nil && !add(*v.XColumn, false) || v.GroupColumn != nil && !add(*v.GroupColumn, false) || v.CompareColumn != nil && !add(*v.CompareColumn, true) {
		return nil, false
	}
	for _, series := range v.Series {
		if !add(series.Column, true) {
			return nil, false
		}
	}
	slices.Sort(positions)
	return positions, true
}

func (o *forVisitor) end(summary query.Summary, failed *failure) {
	o.batches.end()
	if o.unfit && failed == nil {
		summary, failed = query.Summary{}, simple(errCardFailed.Code, errCardFailed.Message)
	}
	type problem struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	last := struct {
		RowCount  int64    `json:"row_count"`
		Truncated bool     `json:"truncated"`
		HasGaps   bool     `json:"has_gaps,omitempty"`
		Limited   bool     `json:"limited,omitempty"`
		Error     *problem `json:"error,omitempty"`
	}{o.rows, summary.Truncation != query.Complete && (o.rows == 0 || o.visualization.DrawnRows() == 0), summary.HasGaps, summary.Limited && o.visualization.DrawnRows() == 0, nil}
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
