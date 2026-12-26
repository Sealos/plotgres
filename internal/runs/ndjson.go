package runs

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"net/http"
	"unicode/utf8"

	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/server"
)

const executionHeader = "Plotgres-Execution-Id"

// statesHeader is how a client says that it knows the lines about the state. The web app of
// 0.1.0 takes them for the end of the result, and a page that is open during an update would
// show no rows.
const statesHeader = "Plotgres-Result-States"

// ndjson streams a result to the web app, one JSON value in each line. The format
// is described in docs/api.md.
type ndjson struct {
	w           http.ResponseWriter
	r           *http.Request
	batches     *batches
	job         job
	begun       bool
	hasRow      bool
	executionID string // empty for a stored result
}

type columnBody struct {
	Name string `json:"name"`
	Type string `json:"type"`
	// Title is what people read in place of the name, and Period what its dates were cut to.
	Title  string `json:"title,omitempty"`
	Period string `json:"period,omitempty"`
	// NewestFirst is whether the question sorts by it before anything else, downwards.
	NewestFirst bool `json:"newest_first,omitempty"`
}

// begin sends the status before the outcome is known, so that the client and every proxy see
// that something happens. What a saved question is at that moment follows at once, because it
// can be newer than what the client knows.
func (o *ndjson) begin(executionID string) {
	o.executionID = executionID
	if o.begun {
		return
	}
	o.begun = true
	h := o.w.Header()
	h.Set("Content-Type", "application/x-ndjson")
	h.Set("Cache-Control", "no-store")
	// Reverse proxies such as nginx would otherwise collect the lines.
	h.Set("X-Accel-Buffering", "no")
	if executionID != "" { // A stored result has none.
		h.Set(executionHeader, executionID)
	}
	o.w.WriteHeader(http.StatusOK)
	if o.job.questionID != nil {
		_ = o.line(struct {
			ConnectionID string      `json:"connection_id"`
			Version      int         `json:"question_version"`
			Stored       *storedBody `json:"stored,omitempty"`
			// Periods are the days that the words mean, by the name of the parameter.
			Periods map[string]parameters.Bounds `json:"periods,omitempty"`
		}{o.job.connectionID, o.job.version, describeStored(o.job), o.job.periods}) // If this fails, so does the next one.
	}
}

func (o *ndjson) tell(now state) {
	if o.r.Header.Get(statesHeader) == "" {
		o.batches.start() // It at least learns that the server has begun.
		return
	}
	line, _ := json.Marshal(struct {
		ExecutionID string `json:"execution_id"`
		State       state  `json:"state"`
	}{o.executionID, now}) // It never fails.
	o.batches.repeat(append(line, '\n'))
}

func (o *ndjson) Columns(ctx context.Context, columns []query.Column) error {
	o.batches.watch(ctx)
	described := make([]columnBody, len(columns))
	for i, column := range o.job.titled(columns) {
		described[i] = columnBody{column.Name, column.Type, column.Title, column.Period, column.NewestFirst}
	}
	return o.line(struct {
		ExecutionID string       `json:"execution_id,omitempty"`
		Columns     []columnBody `json:"columns"`
		TimeZone    string       `json:"time_zone,omitempty"`
	}{o.executionID, described, o.job.timeZone})
}

func (o *ndjson) line(value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return o.batches.add(false, func(b []byte, _ spill) []byte { return append(append(b, encoded...), '\n') })
}

func (o *ndjson) Row(_ context.Context, values [][]byte) error {
	o.hasRow = true
	return o.batches.add(true, func(b []byte, spill spill) []byte { return append(appendRow(b, values, spill), '\n') })
}

// appendRow writes a row as a JSON array.
func appendRow(b []byte, values [][]byte, spill spill) []byte {
	b = append(b, '[')
	for i, value := range values {
		if i > 0 {
			b = append(b, ',')
		}
		if value == nil {
			b = append(b, "null"...)
			continue
		}
		b = appendString(b, value, spill)
	}
	return append(b, ']')
}

// appendString writes a JSON string in pieces, because a control character takes
// six bytes and a value can have megabytes of them.
func appendString(b, value []byte, spill spill) []byte {
	b = append(b, '"')
	for len(value) > 0 {
		end := min(len(value), pieceSize)
		for back := 1; back < utf8.UTFMax && end < len(value) && !utf8.RuneStart(value[end]); back++ {
			end--
		}
		// The quotes of the piece are removed again. The error is about invalid
		// UTF-8, which only a SQL_ASCII database sends. JSON cannot contain it, so
		// it is replaced.
		start := len(b)
		b, _ = jsontext.AppendQuote(b, value[:end])
		b = append(b[:start], b[start+1:len(b)-1]...)
		value = value[end:]
		b = spill(b)
	}
	return append(b, '"')
}

func (o *ndjson) end(summary query.Summary, failed *failure) {
	o.batches.end()
	if !o.begun { // Nothing was sent, so the status can say it. It cannot have succeeded.
		server.WriteError(o.w, o.r, failed.status, failed.Code, failed.Message)
		return
	}
	if failed != nil && !o.job.showSQL && failed.SQLState != "" {
		// The code says nothing to people who cannot look at the SQL. The history has it for administrators.
		plain := *failed
		plain.SQLState = ""
		failed = &plain
	}
	last := struct {
		RowCount         int64            `json:"row_count"`
		DurationMS       float64          `json:"duration_ms"`
		Truncated        bool             `json:"truncated"`
		TruncationReason query.Truncation `json:"truncation_reason,omitempty"`
		HasGaps          bool             `json:"has_gaps,omitempty"`
		Limited          bool             `json:"limited,omitempty"`
		SingleRow        bool             `json:"single_row,omitempty"`
		Unsorted         bool             `json:"unsorted,omitempty"`
		Error            *failure         `json:"error,omitempty"`
	}{summary.Rows, milliseconds(summary.Duration), summary.Truncation != query.Complete, summary.Truncation, summary.HasGaps, summary.Limited, summary.SingleRow, summary.Unsorted, failed}
	// An error means that the client is gone.
	_ = o.line(last)
	o.batches.finish()
	if failed == nil && o.hasRow && o.job.delivered != nil && o.batches.complete() {
		o.job.delivered()
	}
}
