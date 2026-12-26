package runs

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/query"
)

// closedWriter is a client that is gone after some writes.
type closedWriter struct {
	*httptest.ResponseRecorder
	left int
}

func (w *closedWriter) Write(b []byte) (int, error) {
	if w.left--; w.left < 0 {
		return 0, errors.New("the client is gone")
	}
	return w.ResponseRecorder.Write(b)
}

func TestWhatCountsAsDelivered(t *testing.T) {
	for _, test := range []struct {
		name    string
		rows    int
		writes  int
		summary query.Summary
		failed  *failure
		want    bool
	}{
		{name: "rows", rows: 2, writes: 10, want: true},
		{name: "a cut result with rows", rows: 1, writes: 10, summary: query.Summary{Truncation: query.TruncatedBytes}, want: true},
		{name: "no rows", writes: 10},
		{name: "the first row was too large", writes: 10, summary: query.Summary{Truncation: query.TruncatedBytes}},
		{name: "an error after a row", rows: 1, writes: 10, failed: &failure{Code: "sql_error"}},
		{name: "the client left before the end", rows: 1, writes: 1},
	} {
		w := &closedWriter{httptest.NewRecorder(), test.writes}
		b, got := newBatches(w), false
		o := &ndjson{w: w, r: httptest.NewRequest(http.MethodPost, "/", nil), batches: b, job: job{delivered: func() { got = true }}}
		o.begin("")
		for range test.rows {
			_ = o.Row(t.Context(), [][]byte{[]byte("1")})
		}
		o.end(test.summary, test.failed)
		if got != test.want {
			t.Errorf("%s: delivered = %v", test.name, got)
		}
	}
}

func TestANoHoldsForAMinute(t *testing.T) {
	f, now := &firstView{asked: map[view]time.Time{}}, time.Now()
	owner := view{"owner", "a"}
	if !f.mayAsk(owner, now) || f.mayAsk(owner, now.Add(askAgain-1)) {
		t.Error("the same person asks twice within a minute")
	}
	if !f.mayAsk(view{"teammate", "a"}, now) || !f.mayAsk(view{"owner", "b"}, now) {
		t.Error("somebody waits for the answer to another question")
	}
	if !f.mayAsk(owner, now.Add(askAgain)) || len(f.asked) != 1 {
		t.Errorf("after a minute, %d are kept", len(f.asked))
	}
	f.forget(owner)
	if !f.mayAsk(owner, now.Add(askAgain)) {
		t.Error("a failure counts as a no")
	}
}
