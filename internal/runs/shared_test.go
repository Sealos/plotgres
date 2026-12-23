package runs

import (
	"context"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/query"
)

// recorder keeps what one client gets.
type recorder struct {
	columns int
	rows    []string
}

func (*recorder) begin(string)                {}
func (*recorder) tell(state)                  {}
func (*recorder) end(query.Summary, *failure) {}

func (o *recorder) Columns(context.Context, []query.Column) error { o.columns++; return nil }

func (o *recorder) Row(_ context.Context, values [][]byte) error {
	o.rows = append(o.rows, string(values[0]))
	return nil
}

func TestSharedResults(t *testing.T) {
	for name, test := range map[string]struct {
		rows, size int
		tooLarge   bool
	}{"small": {10, 10, false}, "large": {100, maxSharedBytes / 50, true}, "one large row": {1, maxSharedBytes, true}} {
		all := &flights{byKey: map[string]*flight{}}
		direct, other := &recorder{}, &recorder{}
		f, first := all.join(t.Context(), "key", direct, newBatches(httptest.NewRecorder()))
		if _, again := all.join(t.Context(), "key", other, nil); !first || again {
			t.Fatal("the second request did not join the first")
		}
		if err := f.Columns(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
		// PostgreSQL's buffer is used again for the next row.
		buffer := make([]byte, test.size)
		for i := range test.rows {
			copy(buffer, strconv.Itoa(1000+i))
			if err := f.Row(t.Context(), [][]byte{buffer}); err != nil {
				t.Fatal(err)
			}
			if f.kept.bytes > maxSharedBytes {
				t.Fatalf("%s: %d bytes are kept", name, f.kept.bytes)
			}
			if !f.tooLarge && len(direct.rows) > 0 {
				t.Fatalf("%s: the query waits for a client", name)
			}
		}
		f.ended()
		f.finish()
		if !f.wait(t.Context(), other) || f.tooLarge != test.tooLarge {
			t.Fatalf("%s: too large is %t", name, f.tooLarge)
		}
		f.deliver(httptest.NewRequest("POST", "/", nil), direct)
		if !test.tooLarge {
			f.deliver(httptest.NewRequest("POST", "/", nil), other)
			if strings.Join(other.rows, "") != strings.Join(direct.rows, "") || other.columns != 1 {
				t.Errorf("%s: the second request got something else", name)
			}
		}
		if len(direct.rows) != test.rows || direct.columns != 1 {
			t.Fatalf("%s: %d rows", name, len(direct.rows))
		}
		for i, row := range direct.rows {
			if !strings.HasPrefix(row, strconv.Itoa(1000+i)) {
				t.Errorf("%s: row %d is %.10q", name, i, row)
			}
		}
	}
}

// A result that only gone clients would have shared is not worth running.
func TestSharedQueryStopsWithItsLastClient(t *testing.T) {
	all := &flights{byKey: map[string]*flight{}}
	f, _ := all.join(t.Context(), "key", &recorder{}, newBatches(httptest.NewRecorder()))
	all.join(t.Context(), "key", nil, nil)
	f.leave(true)
	if err := f.Columns(t.Context(), nil); err != nil || f.ctx.Err() != nil {
		t.Fatal("the query stopped although somebody waits for it")
	}
	_ = f.Row(t.Context(), [][]byte{make([]byte, maxSharedBytes)})
	if f.ctx.Err() == nil {
		t.Error("the query goes on for nobody")
	}
}

func TestDashboardsDoNotShareQueries(t *testing.T) {
	question := "q"
	key := func(dashboard string) string {
		return flightKey("user", "a@example.com", query.Connection{}, job{questionID: &question, dashboardID: dashboard})
	}
	if key("a") == key("b") || key("a") == key("") {
		t.Error("a card would wait for the limit of another dashboard")
	}
}

// listener does something when it hears that its query waits.
type listener struct {
	recorder
	states    []state
	onWaiting func()
}

func (l *listener) tell(now state) {
	l.states = append(l.states, now)
	if now == waitingForOwn {
		l.onWaiting()
	}
}

func TestTheLastNewsArriveWithTheEnd(t *testing.T) {
	for range 20 { // Which of the two is seen first is random.
		all := &flights{byKey: map[string]*flight{}}
		f, _ := all.join(t.Context(), "key", &recorder{}, newBatches(httptest.NewRecorder()))
		all.join(t.Context(), "key", nil, nil)
		f.tell(waitingForOwn)
		joined := &listener{onWaiting: func() {
			f.tell(running)
			f.finish()
		}}
		if !f.wait(t.Context(), joined) || !slices.Equal(joined.states, []state{waitingForOwn, running}) {
			t.Fatalf("it hears %v", joined.states)
		}
	}
}
