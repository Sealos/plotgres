package runs

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"net/http"

	"github.com/Sealos/plotgres/internal/query"
)

const executionHeader = "Plotgres-Execution-Id"

// ndjson streams a result to the web app, one JSON value in each line. The format
// is described in docs/api.md.
type ndjson struct {
	w           http.ResponseWriter
	batches     *batches
	executionID string
}

type columnBody struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// begin sends the status before the outcome is known, so that the client knows
// the identifier while a slow query has no rows yet.
func (o *ndjson) begin(executionID string) {
	o.executionID = executionID
	h := o.w.Header()
	h.Set("Content-Type", "application/x-ndjson")
	h.Set("Cache-Control", "no-store")
	// Reverse proxies such as nginx would otherwise collect the rows.
	h.Set("X-Accel-Buffering", "no")
	h.Set(executionHeader, executionID)
	o.w.WriteHeader(http.StatusOK)
	_ = o.batches.controller.Flush()
}

func (o *ndjson) Columns(ctx context.Context, columns []query.Column) error {
	o.batches.watch(ctx)
	described := make([]columnBody, len(columns))
	for i, column := range columns {
		described[i] = columnBody{column.Name, column.Type}
	}
	return o.line(struct {
		ExecutionID string       `json:"execution_id"`
		Columns     []columnBody `json:"columns"`
	}{o.executionID, described})
}

func (o *ndjson) line(value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return o.batches.add(false, func(b []byte) []byte { return append(append(b, encoded...), '\n') })
}

func (o *ndjson) Row(_ context.Context, values [][]byte) error {
	return o.batches.add(true, func(b []byte) []byte {
		b = append(b, '[')
		for i, value := range values {
			if i > 0 {
				b = append(b, ',')
			}
			if value == nil {
				b = append(b, "null"...)
				continue
			}
			// The error is about invalid UTF-8, which only a SQL_ASCII database
			// sends. JSON cannot contain it, so it is replaced.
			b, _ = jsontext.AppendQuote(b, value)
		}
		return append(b, ']', '\n')
	})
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
