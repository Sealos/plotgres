package runs

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type largestWrite struct {
	http.ResponseWriter
	bytes int
}

func (w *largestWrite) Write(p []byte) (int, error) {
	w.bytes = max(w.bytes, len(p))
	return w.ResponseWriter.Write(p)
}

func (w *largestWrite) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// A long value is sent in pieces, because its encoding can be much longer.
func TestLongValuesAreSentInPieces(t *testing.T) {
	for name, value := range map[string]string{
		"control characters": strings.Repeat("\x01", 1<<20),
		"quotes":             strings.Repeat(`"`, 1<<20),
		"two bytes":          strings.Repeat("é", 1<<19),
		"after one byte":     "x" + strings.Repeat("🐘", 1<<18),
		"formula":            "=" + strings.Repeat(`a"`, 1<<19),
	} {
		recorder := httptest.NewRecorder()
		w := &largestWrite{ResponseWriter: recorder}
		b := newBatches(w)
		if err := (&ndjson{w: w, batches: b}).Row(t.Context(), [][]byte{[]byte(value), nil, {}}); err != nil {
			t.Fatal(err)
		}
		b.finish()
		var row []*string
		if err := json.Unmarshal(recorder.Body.Bytes(), &row); err != nil || len(row) != 3 || *row[0] != value || row[1] != nil || *row[2] != "" {
			t.Errorf("%s: JSON is different, %v", name, err)
		}

		recorder.Body.Reset()
		b = newBatches(w)
		if err := (&csv{w: w, batches: b, exact: make([]bool, 2)}).Row(t.Context(), [][]byte{[]byte(value), nil}); err != nil {
			t.Fatal(err)
		}
		b.finish()
		want := strings.ReplaceAll(value, `"`, `""`)
		if strings.HasPrefix(value, "=") {
			want = "'" + want
		}
		if want != value {
			want = `"` + want + `"`
		}
		if recorder.Body.String() != want+",\r\n" {
			t.Errorf("%s: CSV is different", name)
		}
		if w.bytes > batchSize+6*pieceSize+10 {
			t.Errorf("%s: %d bytes at once", name, w.bytes)
		}
	}
}

func TestFields(t *testing.T) {
	keep := func(b []byte) []byte { return b }
	for value, want := range map[string]string{
		"plain": "plain", "": `""`, " x": `" x"`, "a,b": `"a,b"`, "=1": `"'=1"`, "-1": "-1",
		// Quoted, but not changed.
		"a;=cmd|x": `"a;=cmd|x"`, "a\t- b": "\"a\t- b\"", ";-)": `";-)"`, "1;-2": `"1;-2"`,
	} {
		if got := string(appendField(nil, []byte(value), false, keep)); got != want {
			t.Errorf("%q becomes %s, want %s", value, got, want)
		}
	}
	if got := appendField(nil, nil, false, keep); len(got) != 0 {
		t.Errorf("NULL becomes %q", got)
	}
}
