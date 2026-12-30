package runs

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/server"
)

// Ask is what a program runs: a question, a card of a dashboard or SQL. The identifiers are
// canonical, see access.ParseID.
type Ask struct {
	QuestionID string
	Values     parameters.Values
	// Stored accepts the stored result of a scheduled question or card.
	Stored bool

	DashboardID, CardID string
	Filters             dashboards.FilterValues

	// ConnectionID is there for what is not saved: SQL, or a definition of the builder if there is one.
	ConnectionID string
	SQL          string
	Definition   *builder.Definition
	Parameters   []parameters.Parameter
}

func (s *Service) jobFor(r *http.Request, a Ask) (j job, err error) {
	switch {
	case a.SQL != "" && a.Definition != nil:
		return j, server.Invalid("invalid_kind", "Send either sql or a definition.")
	case a.ConnectionID != "" && a.Definition != nil:
		return s.defined(r, a.ConnectionID, a.Definition, a.Parameters, a.Values, "", "")
	case a.ConnectionID != "":
		return s.written(r, a.ConnectionID, a.SQL, a.Parameters, a.Values, "")
	case a.CardID != "":
		j, _, err = s.saved(r, s.cardWith(r, Card{DashboardID: a.DashboardID, ID: a.CardID, Filters: a.Filters}, nil), true)
		j.dashboardID = a.DashboardID
	default:
		j, _, err = s.saved(r, questionWith(a.QuestionID, a.Values), true)
	}
	j.acceptStored = a.Stored
	return j, err
}

// errNobodyToName is for a service token on a connection that tells the database who asks.
var errNobodyToName = server.Invalid("person_required", "This connection tells the database who runs a query, and a service token is nobody. Use a personal token.")

// AnswerJSON runs what a program asks for, and answers with one JSON document. An error before the
// first row has an HTTP status. After it, the connection is cut, so that nobody takes a part of a
// result for all of it.
func (s *Service) AnswerJSON(w http.ResponseWriter, r *http.Request, a Ask) {
	s.answerProgram(w, r, a, func(w http.ResponseWriter, r *http.Request, j job) {
		j.exact = true
		b := newBatches(w).within(r.Context())
		defer b.end()
		if s.deliverStored(w, r, &j, func() output { return &document{w: w, r: r, batches: b, job: j} }) {
			return
		}
		s.run(w, r, j, b, &document{w: w, r: r, batches: b, job: j})
	})
}

// AnswerCSV is AnswerJSON for a file, as an export.
func (s *Service) AnswerCSV(w http.ResponseWriter, r *http.Request, a Ask) {
	s.answerProgram(w, r, a, s.exportCSV)
}

func (s *Service) answerProgram(w http.ResponseWriter, r *http.Request, a Ask, deliver func(http.ResponseWriter, *http.Request, job)) {
	j, err := s.jobFor(r, a)
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	deliver(w, r, j)
}

// document writes a result as one JSON object.
type document struct {
	w           http.ResponseWriter
	r           *http.Request
	batches     *batches
	job         job
	executionID string
	started     bool
	hasRow      bool
}

func (o *document) begin(executionID string) {
	o.executionID = executionID
	if executionID != "" {
		o.w.Header().Set(executionHeader, executionID)
	}
}

func (o *document) tell(state) {} // Its status is not known yet.

func (o *document) Columns(ctx context.Context, columns []query.Column) error {
	o.batches.watch(ctx)
	return o.start(columns)
}

func (o *document) start(columns []query.Column) error {
	o.started = true
	h := o.w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	head := struct {
		ExecutionID     *string    `json:"execution_id"`
		QuestionVersion *int       `json:"question_version"`
		StoredAt        *time.Time `json:"stored_at"`
		// Periods are the days that the words mean, by the name of the parameter.
		Periods map[string]parameters.Bounds `json:"periods,omitempty"`
		Columns []columnBody                 `json:"columns"`
	}{Periods: o.job.periods, Columns: make([]columnBody, len(columns))}
	if o.executionID != "" {
		head.ExecutionID = &o.executionID
	}
	if o.job.questionID != nil {
		head.QuestionVersion = &o.job.version
	}
	if o.job.stored != nil {
		head.StoredAt = &o.job.stored.At
	}
	for i, column := range columns {
		head.Columns[i] = columnBody{Name: column.Name, Type: column.Type}
	}
	encoded, err := json.Marshal(head)
	if err != nil {
		return err
	}
	return o.batches.add(false, func(b []byte, _ spill) []byte {
		return append(append(b, encoded[:len(encoded)-1]...), `,"rows":[`...)
	})
}

func (o *document) Row(_ context.Context, values [][]byte) error {
	separator := byte('\n')
	if o.hasRow {
		separator = ','
	}
	o.hasRow = true
	return o.batches.add(true, func(b []byte, spill spill) []byte {
		if b = append(b, separator); separator == ',' {
			b = append(b, '\n')
		}
		return appendRow(b, values, spill)
	})
}

func (o *document) end(summary query.Summary, failed *failure) {
	o.batches.end()
	if failed != nil {
		if !o.started {
			writeFailure(o.w, o.r, failed)
			return
		}
		o.batches.finish()
		panic(http.ErrAbortHandler)
	}
	if !o.started && o.start(nil) != nil { // A statement without columns.
		return
	}
	tail, _ := json.Marshal(struct { // It never fails.
		RowCount         int64             `json:"row_count"`
		Truncated        bool              `json:"truncated"`
		TruncationReason *query.Truncation `json:"truncation_reason"`
		DurationMS       float64           `json:"duration_ms"`
	}{summary.Rows, summary.Truncation != query.Complete, reasonOf(summary), milliseconds(summary.Duration)})
	_ = o.batches.add(false, func(b []byte, _ spill) []byte {
		return append(append(append(b, "\n],"...), tail[1:]...), '\n')
	})
	o.batches.finish()
}

func reasonOf(summary query.Summary) *query.Truncation {
	if summary.Truncation == query.Complete {
		return nil
	}
	return &summary.Truncation
}

// writeFailure is server.WriteError with what is known about an error of the database.
func writeFailure(w http.ResponseWriter, r *http.Request, failed *failure) {
	f := *failed
	f.RequestID = server.RequestID(r.Context())
	server.WriteJSON(w, f.status, struct {
		Error failure `json:"error"`
	}{f})
}

// Collected is the beginning of a result, in memory.
type Collected struct {
	// Header has the name and the type of each column, and Names and Types have them apart.
	Header, Names []string
	Types         []string
	Rows          [][]*string
	// CutRows is whether there are more rows, and CutValues whether some value is only its beginning.
	CutRows, CutValues bool
	// Periods are the days that the periods among the values mean, by the name of the parameter.
	Periods map[string]parameters.Bounds

	limits CollectLimits
	bytes  int
	failed *failure
}

// CollectLimits are how much of a result is kept.
type CollectLimits struct {
	Rows  int
	Bytes int // of all values together
	Value int // the bytes of one value
}

// CollectError says why a query that Collect ran failed, in words for the person who asked.
type CollectError struct {
	Code, Message string
}

func (e *CollectError) Error() string { return e.Message }

// Collect runs what a program asks for, and returns the beginning of the result. The query ends once
// there is enough.
func (s *Service) Collect(r *http.Request, a Ask, limits CollectLimits) (*Collected, error) {
	deadline := time.Now().Add(s.CollectTimeout)
	limited, stop := context.WithDeadline(r.Context(), deadline)
	defer stop()
	// To build a question can wait for a place too, for the schema.
	j, err := s.jobFor(r.WithContext(limited), a)
	if limited.Err() != nil && r.Context().Err() == nil {
		return nil, s.collectTimedOut().forProgram()
	}
	if err != nil {
		return nil, err
	}
	j.collected, j.deadline, j.enough = true, deadline, query.Enough(limits)
	j.source = nil // It is only a part, so it must not replace what is stored for everybody.
	c := &Collected{limits: limits, Rows: [][]*string{}, Periods: j.periods}
	s.run(nil, r, j, &batches{}, c)
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	if c.failed != nil {
		return nil, c.failed.forProgram()
	}
	return c, nil
}

func (s *Service) collectTimedOut() *failure {
	return simple("query_timed_out", fmt.Sprintf("The query was stopped after %g seconds, which is the limit here, whatever the connection allows. "+
		"The time in which it waited for other queries counts too.", s.CollectTimeout.Seconds()))
}

func (f *failure) forProgram() error {
	message := f.Message
	if f.SQLState != "" {
		message += " (SQLSTATE " + f.SQLState + ")"
	}
	for _, more := range []string{f.Detail, f.Hint} {
		if more != "" {
			message += "\n" + more
		}
	}
	if f.Position > 0 {
		message += fmt.Sprintf("\nAt character %d of the SQL.", f.Position)
	}
	return &CollectError{Code: f.Code, Message: message}
}

func (c *Collected) begin(string) {}
func (c *Collected) tell(state)   {}
func (c *Collected) end(summary query.Summary, failed *failure) {
	c.failed = failed
	c.CutRows = c.CutRows || summary.Truncation != query.Complete
}

// Columns implements query.Consumer.
func (c *Collected) Columns(_ context.Context, columns []query.Column) error {
	c.Header, c.Names, c.Types, c.Rows, c.bytes = make([]string, len(columns)), make([]string, len(columns)), make([]string, len(columns)), [][]*string{}, 0
	for i, column := range columns {
		c.Names[i], c.Types[i] = column.Name, column.Type
		c.Header[i] = column.Name + " (" + column.Type + ")"
	}
	return nil
}

// Row implements query.Consumer.
func (c *Collected) Row(_ context.Context, values [][]byte) error {
	if len(c.Rows) == c.limits.Rows {
		c.CutRows = true
		return errEnough
	}
	row, size := make([]*string, len(values)), 0
	cut := false
	for i, value := range values {
		if value == nil {
			size += len("null")
			continue
		}
		// The first row is always there, so its values share the space.
		most := c.limits.Value
		if len(c.Rows) == 0 {
			most = min(most, max(0, c.limits.Bytes-size))
		}
		text := strings.ToValidUTF8(string(value[:min(len(value), most)]), "") // It can end within a character.
		if len(value) > most {
			text, cut = text+"…", true
		}
		row[i] = &text
		size += len(text)
	}
	if c.bytes+size > c.limits.Bytes && len(c.Rows) > 0 {
		c.CutRows = true
		return errEnough
	}
	c.bytes += size
	c.Rows, c.CutValues = append(c.Rows, row), c.CutValues || cut
	return nil
}

// RunningOf returns what a token runs now, the newest first. What still waits for its place is not
// there.
func (s *Service) RunningOf(ctx context.Context, token server.Token) ([]Running, error) {
	rows, _ := s.db.Query(ctx, `
		SELECT id::text, connection_id::text, question_id::text, started_at FROM plotgres.executions
		WHERE token_id = $1 AND status = 'running' AND last_seen_at > now() - $2::interval
		ORDER BY started_at DESC, id LIMIT 1000`, token.ID, lease)
	running, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Running])
	if err != nil {
		return nil, fmt.Errorf("list what a token runs: %w", err)
	}
	return running, nil
}

// Running is a query that has not ended.
type Running struct {
	ID           string    `json:"id"`
	ConnectionID *string   `json:"connection_id"`
	QuestionID   *string   `json:"question_id"`
	StartedAt    time.Time `json:"started_at"`
}

// CancelOf cancels a query that a token runs. Any other one does not exist for it, also not those of
// its own person.
func (s *Service) CancelOf(r *http.Request, id string) error {
	now, err := s.recheck.Again(r, s.db)
	if err != nil {
		return err
	}
	ctx, token, own := now.Context(), server.CurrentToken(now.Context()), false
	err = s.db.QueryRow(ctx, "SELECT EXISTS (SELECT FROM plotgres.executions WHERE id = $1 AND token_id = $2 AND status = 'running')", id, token.ID).Scan(&own)
	if err != nil {
		return fmt.Errorf("find what a token runs: %w", err)
	}
	if !own {
		return errNotRunning
	}
	if s.queries.Cancel(id) {
		return nil
	}
	found, err := s.history.requestCancel(ctx, id, nil)
	if err == nil && !found {
		err = errNotRunning
	}
	return err
}
