package runs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	// maxSharedBytes is the largest result that requests share. Whoever waits for a larger
	// one runs the query again, alone.
	maxSharedBytes = 512 << 10
	// valueOverhead is about what a value takes in memory besides its bytes.
	valueOverhead = 32
	// replayTime is how long a client can take for a result that is kept for it.
	replayTime = 30 * time.Second
)

// flights has the executions that can be joined, by what they ask. If a person asks the
// same again before the first row arrived, the query runs once and both requests get its
// rows. Later it runs again, because the rows that were already sent are not kept.
//
// Other people join only a query that has its place and runs. While it waits, it does so for the
// limits of whoever asked first, and nobody else should.
type flights struct {
	mu      sync.Mutex
	byKey   map[string]*flight
	running map[string]*flight // by flightKeys.team
}

func newFlights() *flights {
	return &flights{byKey: map[string]*flight{}, running: map[string]*flight{}}
}

// flightKeys say who can join. An empty one is for nobody.
type flightKeys struct {
	own  string // the same person
	team string // everybody who may ask this
}

// flight is one execution. The request that came first runs it to the end, even if its own
// client has left and only others still wait.
//
// A result for more than one request is kept until it is complete, and then each of them
// sends it by itself. So no client can slow down the query or another client. If the result
// becomes too large for that, the others are told to run alone, and the rest goes straight
// to the first client, as it does if nobody else waits. It is a query.Consumer.
type flight struct {
	flights *flights
	id      string     // of the execution
	keys    flightKeys // empty if nobody can join, or not any more
	own     string     // the first of the keys, which stays
	// ctx ends when nobody waits any more.
	ctx    context.Context
	cancel context.CancelFunc
	// The first request.
	out     output
	batches *batches

	// Guarded by flights.mu.
	first  bool          // whether the first request still waits
	others int           // how many others do
	now    state         // empty until it is known
	paused bool          // whether it gave its place back, see pause
	news   chan struct{} // closed when now changes

	// answer is where a result for visitors is kept, also if nobody else waits. So a client that
	// is slow or does not read holds no place. It is nil for everybody else.
	answer *answer

	// Only for the goroutine that runs the query, until settled is closed.
	keeping bool
	kept    result // unless there is an answer
	placed  bool   // whether it had a place, and so is in the history

	// settled is closed once the others can go on. The rest is how it ended, which they
	// can read then.
	settled   chan struct{}
	tooLarge  bool // they must run alone, and nothing else here is for them
	statement parameters.Statement
	summary   query.Summary
	err       error
}

// result is what a query returned.
type result struct {
	described bool // whether it came as far as having columns
	columns   []query.Column
	rows      [][][]byte
	bytes     int
}

// keysOf returns what a job has in common with others. Other people get its rows only if these cannot depend on who asks: the
// connection tells the database nobody's name. Whoever joins was checked before, and is watched, as if they had run it. A visitor has
// limits and answers of their own, a schedule has nobody who waits, and the history has to say what each token ran, and what
// somebody saw as another person.
func keysOf(user server.User, c query.Connection, j job) flightKeys {
	keys := flightKeys{own: flightKey(user.Principal(), user.Email, c, j)}
	switch {
	case keys.own == "":
	case user.Token != nil:
		keys.own += " " + user.Token.ID
	case !c.ExposeUserIdentity && user.Link == nil && user.Look == nil && !user.Scheduled && !j.visitor && !j.scheduled:
		keys.team = flightKey("", "", c, j)
	}
	return keys
}

// flightKey is the same only for the same version of a question for the same person, with
// the same values, settings of the connection and right to see errors. It has the dashboard,
// because each has a limit of its own, and nobody should wait for that of another one.
func flightKey(principal, identity string, c query.Connection, j job) string {
	if j.questionID == nil || j.export || j.collected {
		// Whoever writes SQL can want it to run twice at once, and the others have other limits.
		return ""
	}
	hash := sha256.New()
	_, _ = fmt.Fprintf(hash, "%q %q %q %q %q %d %q %t %t", principal, identity, c.Fingerprint(), j.dashboardID, *j.questionID, j.version, j.kind, j.showSQL, j.exact)
	for _, statement := range j.statements {
		_, _ = fmt.Fprintf(hash, " %q", statement.SQL)
		for _, value := range statement.Values {
			if value == nil {
				_, _ = fmt.Fprint(hash, " NULL")
			} else {
				_, _ = fmt.Fprintf(hash, " %q", *value)
			}
		}
	}
	return string(hash.Sum(nil))
}

// join returns a flight with one of these keys, or a new one, which the caller must run. Nobody
// can join one without keys.
func (all *flights) join(ctx context.Context, keys flightKeys, out output, b *batches) (f *flight, first bool) {
	return all.joinWith(ctx, keys, out, b, newID(), nil)
}

// joinWith is join for visitors. start makes the answer of a new flight. Whoever joins uses it
// too, and has to leave it at the end. A new flight gets the identifier id.
func (all *flights) joinWith(ctx context.Context, keys flightKeys, out output, b *batches, id string, start func() *answer) (f *flight, first bool) {
	all.mu.Lock()
	defer all.mu.Unlock()
	f = all.byKey[keys.own]
	if f == nil {
		f = all.running[keys.team]
	}
	if f != nil {
		f.others++
		if f.answer != nil {
			f.answer.use()
		}
		return f, false
	}
	f = &flight{flights: all, id: id, keys: keys, own: keys.own, out: out, batches: b, first: true, news: make(chan struct{}), settled: make(chan struct{})}
	f.ctx, f.cancel = context.WithCancel(context.WithoutCancel(ctx))
	if start != nil {
		f.answer = start()
	}
	if keys.own != "" {
		all.byKey[keys.own] = f
	}
	return f, true
}

// land makes sure that nobody else joins.
func (f *flight) land() {
	f.flights.mu.Lock()
	defer f.flights.mu.Unlock()
	f.landLocked()
}

func (f *flight) landLocked() {
	if f.keys.own != "" {
		delete(f.flights.byKey, f.keys.own)
	}
	f.closeToOthersLocked()
	f.keys = flightKeys{}
}

// closeToOthersLocked lets only the same person join.
func (f *flight) closeToOthersLocked() {
	if f.keys.team != "" && f.flights.running[f.keys.team] == f {
		delete(f.flights.running, f.keys.team)
	}
}

// failedForOne reports whether the flight ended for a reason that is only about the person who asked first: they stopped it, or have
// too many queries. So is every error that is written for them already, which a server.APIError always is: that of an administrator can
// name the address and the role of the database. Whoever else waited, and has another key of their own, then asks again. Everything else
// is the same for everybody, also that an administrator stopped it, and explain writes it for each of them.
func (f *flight) failedForOne(own string) bool {
	return f.own != own && (errors.Is(f.err, query.ErrCanceledOwn) || errors.As(f.err, new(*query.BusyError)) || errors.As(f.err, new(*server.APIError)))
}

// leave is for a request that does not wait any more. The last one ends the execution.
func (f *flight) leave(first bool) {
	f.flights.mu.Lock()
	defer f.flights.mu.Unlock()
	if first {
		f.first = false
	} else {
		f.others--
	}
	f.stopIfAloneLocked()
}

func (f *flight) stopIfAloneLocked() {
	if !f.first && f.others <= 0 {
		f.landLocked()
		f.cancel()
	}
}

// tell says to every client what the execution is doing. Each of the others does the
// writing by itself, in wait.
func (f *flight) tell(now state) {
	f.flights.mu.Lock()
	f.now, f.paused = now, false
	if now != running {
		f.closeToOthersLocked()
	} else if f.keys.team != "" && f.flights.running[f.keys.team] == nil {
		f.flights.running[f.keys.team] = f
	}
	close(f.news)
	f.news = make(chan struct{})
	f.flights.mu.Unlock()
	f.out.begin(f.id)
	f.out.tell(now)
}

// pause is for a query that gives its place back for a while, to read the schema or to find its tables. It then waits as whoever asked
// first, so other people leave it, and nobody else joins until it runs again.
func (f *flight) pause() {
	f.flights.mu.Lock()
	defer f.flights.mu.Unlock()
	f.paused = true
	f.closeToOthersLocked()
	close(f.news)
	f.news = make(chan struct{})
}

// wait tells one of the others what happens until the flight is settled. It returns false if
// they left before: the client is gone, or another person's query has to wait for a place again, see flights. own is their key,
// and id what they can cancel: the execution, or for other people one of their own.
func (f *flight) wait(ctx context.Context, out output, own, id string) bool {
	out.begin(id)
	settled := false
	for told := state(""); ; {
		f.flights.mu.Lock()
		now, news, paused := f.now, f.news, f.paused
		f.flights.mu.Unlock()
		if settled {
			if now != told {
				out.tell(now)
			}
			return true
		}
		if f.own != own && (now != running || paused) {
			f.leave(false)
			return false
		}
		if now != told {
			told = now
			out.tell(now)
		}
		select {
		case <-news:
		case <-f.settled:
			settled = true // The last news can have come at the same time.
		case <-ctx.Done():
			f.leave(false)
			return false
		}
	}
}

// Columns implements query.Consumer.
func (f *flight) Columns(ctx context.Context, columns []query.Column) error {
	if f.answer != nil {
		// All of it is kept, so others can still join, until the end.
		f.keeping = true
		return f.answer.Columns(ctx, columns)
	}
	f.flights.mu.Lock()
	f.landLocked()
	f.keeping = f.others > 0
	f.flights.mu.Unlock()
	if !f.keeping {
		return f.out.Columns(ctx, columns)
	}
	f.kept.described, f.kept.columns = true, append([]query.Column(nil), columns...)
	return nil
}

// Row implements query.Consumer.
func (f *flight) Row(ctx context.Context, values [][]byte) error {
	if f.answer != nil {
		return f.answer.Row(ctx, values)
	}
	if !f.keeping {
		return f.out.Row(ctx, values)
	}
	if size := sizeOf(values); f.kept.bytes+size <= maxSharedBytes {
		f.kept.add(values, size)
		return nil
	}

	f.flights.mu.Lock()
	f.others = 0
	f.stopIfAloneLocked()
	f.flights.mu.Unlock()
	f.keeping, f.tooLarge = false, true
	close(f.settled)
	kept := f.kept
	f.kept = result{}
	if f.ctx.Err() != nil {
		return f.ctx.Err() // The first one has left, or may not see it any more.
	}
	if err := kept.sendTo(ctx, f.out); err != nil {
		return err
	}
	return f.out.Row(ctx, values)
}

// ended tells the first client that no row follows, see batches.watch. Otherwise what is
// kept is still to be sent, with a limit of its own.
func (f *flight) ended() {
	f.land()
	if !f.keeping {
		f.batches.ended.Store(true)
	}
}

// finish lets everyone go on with how it ended.
func (f *flight) finish() {
	f.land()
	f.cancel()
	if !f.tooLarge {
		close(f.settled)
	}
}

// deliver sends what is kept, if there is something, to one of the clients.
func (f *flight) deliver(r *http.Request, out output) {
	if !f.keeping {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), replayTime)
	defer cancel()
	kept := &f.kept
	if f.answer != nil {
		kept = &f.answer.result
	}
	// An error means that the client is gone, and then the last line fails too.
	_ = kept.sendTo(ctx, out)
}

// sizeOf is about what a row takes in memory.
func sizeOf(values [][]byte) int {
	size := valueOverhead
	for _, value := range values {
		size += valueOverhead + len(value)
	}
	return size
}

// add keeps a copy of a row, because the values are only there during the call.
func (r *result) add(values [][]byte, size int) {
	row := make([][]byte, len(values))
	for i, value := range values {
		row[i] = bytes.Clone(value) // nil stays nil.
	}
	r.rows, r.bytes = append(r.rows, row), r.bytes+size
}

func (r *result) sendTo(ctx context.Context, out output) error {
	if !r.described {
		return nil
	}
	if err := out.Columns(ctx, r.columns); err != nil {
		return err
	}
	for _, row := range r.rows {
		if err := out.Row(ctx, row); err != nil {
			return err
		}
	}
	return nil
}
