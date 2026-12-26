package runs

import (
	"context"
	"fmt"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/server"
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
		all := newFlights()
		direct, other := &recorder{}, &recorder{}
		f, first := all.join(t.Context(), flightKeys{own: "key"}, direct, newBatches(httptest.NewRecorder()))
		if _, again := all.join(t.Context(), flightKeys{own: "key"}, other, nil); !first || again {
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
		if !f.wait(t.Context(), other, "key", f.id) || f.tooLarge != test.tooLarge {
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
	all := newFlights()
	f, _ := all.join(t.Context(), flightKeys{own: "key"}, &recorder{}, newBatches(httptest.NewRecorder()))
	all.join(t.Context(), flightKeys{own: "key"}, nil, nil)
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
		all := newFlights()
		f, _ := all.join(t.Context(), flightKeys{own: "key"}, &recorder{}, newBatches(httptest.NewRecorder()))
		all.join(t.Context(), flightKeys{own: "key"}, nil, nil)
		f.tell(waitingForOwn)
		joined := &listener{onWaiting: func() {
			f.tell(running)
			f.finish()
		}}
		if !f.wait(t.Context(), joined, "key", f.id) || !slices.Equal(joined.states, []state{waitingForOwn, running}) {
			t.Fatalf("it hears %v", joined.states)
		}
	}
}

// The rows of a connection that names nobody are the same for everybody who may see them. Whatever else tells people apart
// keeps them apart here.
func TestWhoCanJoinAQuery(t *testing.T) {
	question := "q"
	j := job{questionID: &question}
	ada, grace := server.User{ID: "a", Email: "a@example.com"}, server.User{ID: "g", Email: "g@example.com"}
	plain := query.Connection{}
	if a, g := keysOf(ada, plain, j), keysOf(grace, plain, j); a.own == g.own || a.team == "" || a.team != g.team {
		t.Errorf("two people have the keys %q and %q", a, g)
	}
	seesSQL := j
	seesSQL.showSQL = true
	if keysOf(ada, plain, j).team == keysOf(grace, plain, seesSQL).team {
		t.Error("somebody would get an error with SQL that they may not see")
	}
	visitors, scheduled := j, j
	visitors.visitor, scheduled.scheduled = true, true
	with := func(change func(*server.User)) server.User {
		user := ada
		change(&user)
		return user
	}
	for name, keys := range map[string]flightKeys{
		"row-level security": keysOf(ada, query.Connection{ExposeUserIdentity: true}, j),
		"a visitor":          keysOf(with(func(u *server.User) { u.Link = &server.Link{ID: "l"} }), plain, visitors),
		"a schedule":         keysOf(with(func(u *server.User) { u.Scheduled = true }), plain, scheduled),
		"a token":            keysOf(with(func(u *server.User) { u.Token = &server.Token{ID: "t"} }), plain, j),
		"another person":     keysOf(with(func(u *server.User) { u.Look = &server.Look{ID: "k"} }), plain, j),
	} {
		if keys.team != "" {
			t.Errorf("others can join the query of %s", name)
		}
	}
	if keysOf(ada, plain, job{}).own != "" {
		t.Error("SQL that somebody writes would be shared")
	}
}

func TestOthersJoinOnlyWhatRuns(t *testing.T) {
	all := newFlights()
	ada, grace := flightKeys{"a", "team"}, flightKeys{"g", "team"}
	join := func(keys flightKeys) (*flight, bool) {
		return all.join(t.Context(), keys, &recorder{}, newBatches(httptest.NewRecorder()))
	}
	first, _ := join(ada)
	first.tell(waitingForOwn)
	own, isNew := join(grace)
	if !isNew {
		t.Fatal("somebody waits for the limits of another person")
	}
	own.land()
	first.tell(running)
	if joined, isNew := join(grace); isNew || joined != first {
		t.Fatal("the same query runs twice")
	}
	first.tell(waitingForOthers) // It needs another place, after the schema was read again.
	if other, isNew := join(grace); !isNew {
		t.Error("somebody waits for another person again")
	} else {
		other.land()
	}
	first.tell(running)
	if err := first.Columns(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if _, isNew := join(grace); !isNew {
		t.Error("somebody joined after the first row")
	}
}

func TestWhatEndsAQueryOnlyForOnePerson(t *testing.T) {
	for _, test := range []struct {
		err   error
		again bool
	}{
		{nil, false}, {query.ErrCanceledOwn, true}, {&query.BusyError{}, true},
		// Written for whoever asked first, such as an administrator who may know the address of the database, or a limit of theirs.
		{&server.APIError{Status: 502, Message: "db.example.com refuses plotgres_reader"}, true}, {fmt.Errorf("read the schema: %w", &server.APIError{Status: 429}), true}, {access.ErrNotFound, true},
		{query.ErrCanceled, false}, // An administrator stops it for everybody.
		{query.ErrTimedOut, false}, {&query.SQLError{}, false}, {&query.RefusedError{}, false}, {query.ErrCopy, false}, {query.ErrClosed, false},
	} {
		f := &flight{own: "a", err: test.err}
		if f.failedForOne("a") || f.failedForOne("g") != test.again {
			t.Errorf("after %v, the others ask again: %t", test.err, f.failedForOne("g"))
		}
	}
}

func TestOthersLeaveAQueryThatWaitsAgain(t *testing.T) {
	all := newFlights()
	f, _ := all.join(t.Context(), flightKeys{"a", "team"}, &recorder{}, newBatches(httptest.NewRecorder()))
	f.tell(running)
	all.join(t.Context(), flightKeys{"g", "team"}, nil, nil)
	all.join(t.Context(), flightKeys{"a", "team"}, nil, nil)
	f.tell(waitingForOwn)
	if f.wait(t.Context(), &recorder{}, "g", "theirs") {
		t.Error("somebody waits for the limits of another person")
	}
	if f.others != 1 {
		t.Errorf("%d others wait", f.others)
	}
	f.finish()
	if !f.wait(t.Context(), &recorder{}, "a", f.id) {
		t.Error("the same person does not get the answer")
	}
}

// A query that reads the schema again has given its place back, and waits for one as whoever asked first.
func TestOthersLeaveAQueryThatIsPaused(t *testing.T) {
	all := newFlights()
	join := func(own string) (*flight, bool) {
		return all.join(t.Context(), flightKeys{own, "team"}, &recorder{}, newBatches(httptest.NewRecorder()))
	}
	f, _ := join("a")
	f.tell(running)
	if joined, isNew := join("g"); isNew || joined != f {
		t.Fatal("the same query runs twice")
	}
	left := make(chan bool)
	go func() { left <- !f.wait(t.Context(), &recorder{}, "g", "theirs") }()
	f.pause()
	if !<-left {
		t.Error("somebody waits for the place of another person")
	}
	if other, isNew := join("h"); !isNew {
		t.Error("somebody joined a query without a place")
	} else {
		other.land()
	}
	f.tell(running)
	if _, isNew := join("i"); isNew {
		t.Error("nobody can join after it runs again")
	}
}
