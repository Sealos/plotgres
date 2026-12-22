package runs

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"sync"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/query"
)

// flights has the executions that can be joined, by what they ask. If a person asks the
// same again before the first row arrived, the query runs once and both requests get its
// rows. Later it runs again, because the rows that were already sent are not kept.
type flights struct {
	mu    sync.Mutex
	byKey map[string]*flight
}

// flight is one execution and the requests that read it. The first request runs it to the
// end, even if its own client has left and only others still read. It is a query.Consumer.
type flight struct {
	flights *flights
	key     string // empty if nobody can join, or not any more
	// ctx ends when the last reader left.
	ctx    context.Context
	cancel context.CancelFunc

	// Guarded by flights.mu. Nobody is added once the key is empty.
	id      string
	readers []*reader

	// How it ended. Read only after done is closed.
	done      chan struct{}
	refused   error // why it never began
	statement parameters.Statement
	summary   query.Summary
	err       error
}

// reader is a request that waits for a result.
type reader struct {
	out     output
	batches *batches
	left    chan struct{} // closed once the request does not wait any more
	gone    bool          // the same, guarded by flights.mu

	writing sync.Mutex
	closed  bool // nothing may be written any more
}

// flightKey is the same only for the same query of the same person, with the same values,
// settings of the connection and right to see errors.
func flightKey(principal, identity string, c query.Connection, j job) string {
	if j.questionID == nil || j.export {
		// Whoever writes SQL can want it to run twice at once, and a file has other limits.
		return ""
	}
	hash := sha256.New()
	password := c.Target.Password.Reveal()
	c.Target.Password = config.Secret{}
	_, _ = fmt.Fprintf(hash, "%q %q %#v %q %q %t", principal, identity, c, password, j.kind, j.showSQL)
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

// join returns the flight with this key, or a new one, which the caller must run.
func (all *flights) join(ctx context.Context, key string, out output, b *batches) (f *flight, me *reader, first bool) {
	me = &reader{out: out, batches: b, left: make(chan struct{})}
	all.mu.Lock()
	f, found := all.byKey[key]
	if !found {
		defer all.mu.Unlock()
		f = &flight{flights: all, key: key, readers: []*reader{me}, done: make(chan struct{})}
		f.ctx, f.cancel = context.WithCancel(context.WithoutCancel(ctx))
		if key != "" {
			all.byKey[key] = f
		}
		return f, me, true
	}
	id := f.id
	// Held, so that no row comes before begin.
	me.writing.Lock()
	defer me.writing.Unlock()
	f.readers = append(f.readers, me)
	all.mu.Unlock()
	if id != "" {
		me.out.begin(id)
	}
	return f, me, false
}

// land makes sure that nobody else joins.
func (f *flight) land() {
	f.flights.mu.Lock()
	defer f.flights.mu.Unlock()
	f.landLocked()
}

func (f *flight) landLocked() {
	if f.key != "" {
		delete(f.flights.byKey, f.key)
		f.key = ""
	}
}

// leave ends the execution if nobody else reads it.
func (f *flight) leave(r *reader) {
	f.flights.mu.Lock()
	defer f.flights.mu.Unlock()
	if r.gone {
		return
	}
	r.gone = true
	close(r.left)
	if !slices.ContainsFunc(f.readers, func(other *reader) bool { return !other.gone }) {
		f.landLocked()
		f.cancel()
	}
}

// begin tells every reader the identifier. Those who join later learn it then.
func (f *flight) begin(id string) {
	f.flights.mu.Lock()
	f.id = id
	readers := slices.Clone(f.readers)
	f.flights.mu.Unlock()
	for _, r := range readers {
		_, _ = r.write(func(out output) error { out.begin(id); return nil })
	}
}

// Columns implements query.Consumer.
func (f *flight) Columns(ctx context.Context, columns []query.Column) error {
	f.land()
	return f.each(func(out output) error { return out.Columns(ctx, columns) })
}

// Row implements query.Consumer. The slowest reader sets the pace, until it leaves or a
// write to it takes too long.
func (f *flight) Row(ctx context.Context, values [][]byte) error {
	return f.each(func(out output) error { return out.Row(ctx, values) })
}

// each writes to every reader. It fails only if there is none left. It must be called after land.
func (f *flight) each(write func(output) error) error {
	failure, delivered := context.Canceled, false
	for _, r := range f.readers {
		switch written, err := r.write(write); {
		case err != nil:
			failure = err
			f.leave(r)
		case written:
			delivered = true
		}
	}
	if delivered {
		return nil
	}
	return failure
}

// ended tells the readers that no row follows, see batches.watch.
func (f *flight) ended() {
	f.land()
	for _, r := range f.readers {
		r.batches.ended.Store(true)
	}
}

// finish lets the readers go on with how it ended.
func (f *flight) finish() {
	f.land()
	f.cancel()
	close(f.done)
}

func (r *reader) write(write func(output) error) (written bool, err error) {
	r.writing.Lock()
	defer r.writing.Unlock()
	if r.closed {
		return false, nil
	}
	if err := write(r.out); err != nil {
		r.closed = true
		return false, err
	}
	return true, nil
}

// close returns once nothing is written any more, so that the request can end.
func (r *reader) close() {
	r.writing.Lock()
	defer r.writing.Unlock()
	r.closed = true
}
