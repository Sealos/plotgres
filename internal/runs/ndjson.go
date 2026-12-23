package runs

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"net/http"
	"unicode/utf8"

	"github.com/Sealos/plotgres/internal/query"
)

const executionHeader = "Plotgres-Execution-Id"

// ndjson streams a result to the web app, one JSON value in each line. The format
// is described in docs/api.md.
type ndjson struct {
	w           http.ResponseWriter
	batches     *batches
	job         job
	executionID string
}

type columnBody struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// begin sends the status before the outcome is known, so that the client knows
// the identifier while a slow query has no rows yet. What a saved question was at that
// moment follows at once, because it can be newer than what the client knows.
func (o *ndjson) begin(executionID string) {
	o.executionID = executionID
	h := o.w.Header()
	h.Set("Content-Type", "application/x-ndjson")
	h.Set("Cache-Control", "no-store")
	// Reverse proxies such as nginx would otherwise collect the rows.
	h.Set("X-Accel-Buffering", "no")
	if executionID != "" { // A stored result has none.
		h.Set(executionHeader, executionID)
	}
	o.w.WriteHeader(http.StatusOK)
	if o.job.questionID != nil {
		// Not through the batches, which send the first row at once only if it is the first.
		source, _ := json.Marshal(struct {
			ConnectionID string      `json:"connection_id"`
			Version      int         `json:"question_version"`
			Stored       *storedBody `json:"stored,omitempty"`
		}{o.job.connectionID, o.job.version, describeStored(o.job)}) // It never fails.
		_, _ = o.w.Write(append(source, '\n')) // If this does, so does the next one.
	}
	_ = o.batches.controller.Flush()
}

func (o *ndjson) Columns(ctx context.Context, columns []query.Column) error {
	o.batches.watch(ctx)
	described := make([]columnBody, len(columns))
	for i, column := range columns {
		described[i] = columnBody{column.Name, column.Type}
	}
	return o.line(struct {
		ExecutionID string       `json:"execution_id,omitempty"`
		Columns     []columnBody `json:"columns"`
	}{o.executionID, described})
}

func (o *ndjson) line(value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return o.batches.add(false, func(b []byte, _ spill) []byte { return append(append(b, encoded...), '\n') })
}

func (o *ndjson) Row(_ context.Context, values [][]byte) error {
	return o.batches.add(true, func(b []byte, spill spill) []byte {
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
		return append(b, ']', '\n')
	})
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
	last := struct {
		RowCount         int64            `json:"row_count"`
		DurationMS       float64          `json:"duration_ms"`
		Truncated        bool             `json:"truncated"`
		TruncationReason query.Truncation `json:"truncation_reason,omitempty"`
		Error            *failure         `json:"error,omitempty"`
	}{summary.Rows, milliseconds(summary.Duration), summary.Truncation != query.Complete, summary.Truncation, failed}
	// An error means that the client is gone.
	_ = o.line(last)
	o.batches.finish()
}
