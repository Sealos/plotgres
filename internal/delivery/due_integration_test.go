//go:build integration

package delivery

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/store"
)

// slow is a channel that takes a while, and stops when it is told to.
type slow struct {
	channel
	begun  chan struct{}
	length time.Duration
}

func (s *slow) Send(ctx context.Context, to string, m Message) error {
	s.begun <- struct{}{}
	select {
	case <-time.After(s.length):
		return s.channel.Send(ctx, to, m)
	case <-ctx.Done():
		return ctx.Err()
	}
}

// with is an instance with this channel.
func (b *box) with(c Channel) *Outbox {
	o := New(b.pool, b.logger, c)
	o.pause = 0
	o.composers = b.composers
	return o
}

func TestAMessageThatBeganIsNotCutOff(t *testing.T) {
	t.Parallel()
	b := newBox(t)
	b.add(time.Hour)
	c := &slow{begun: make(chan struct{}, 9), length: 300 * time.Millisecond}
	begin, stop := context.WithCancel(t.Context())
	go func() {
		<-c.begun
		stop() // The time for new ones is over.
	}()
	if sent := b.with(c).SendDue(begin, t.Context(), nil, 10*time.Second, time.Second); sent != 1 || c.count() != 1 {
		t.Errorf("%d messages, state %s", sent, b.state())
	}

	b.exec("DELETE FROM plotgres.deliveries")
	b.add(time.Hour)
	stuck := &slow{begun: make(chan struct{}, 9), length: time.Minute}
	done := make(chan struct{})
	close(done)
	start := time.Now()
	if sent := b.with(stuck).SendDue(t.Context(), t.Context(), done, 200*time.Millisecond, time.Second); sent != 0 {
		t.Error("it was sent")
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("one message took %s", took)
	}
}

func TestSomebodyWhoIsCountedSendsWhatIsGivenBack(t *testing.T) {
	t.Parallel()
	b := newBox(t)
	b.add(time.Hour)
	c := &slow{begun: make(chan struct{}, 9), length: 500 * time.Millisecond}
	o := b.with(c)
	alive, end := context.WithCancel(t.Context())
	defer end()
	go o.RunForPeople(alive)

	// A call for due work has the message when the person asks, so whoever sends for people finds nothing.
	calling, stop := context.WithCancel(t.Context())
	called := make(chan int)
	go func() { called <- o.SendDue(calling, calling, nil, time.Minute, time.Second) }()
	<-c.begun
	o.Wake(Email)
	time.Sleep(100 * time.Millisecond)
	stop()
	if sent := <-called; sent != 0 {
		t.Errorf("the call sent %d", sent)
	}
	o.Afterwards.Wait(t.Context(), time.Minute)
	if got := c.count(); got != 1 {
		t.Errorf("%d messages when nothing went on any more: %s", got, b.state())
	}
}

// after calls f once, when the first claim has ended.
type after struct {
	once sync.Once
	f    func()
}

func (a *after) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, a, strings.Contains(data.SQL, "WITH due"))
}

func (a *after) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	if isClaim, _ := ctx.Value(a).(bool); isClaim {
		a.once.Do(a.f)
	}
}

func TestACallSendsWhatItsLastJobMade(t *testing.T) {
	t.Parallel()
	b := newBox(t)
	jobsDone := make(chan struct{})
	settings := b.pool.Config()
	settings.ConnConfig.Tracer = &after{f: func() {
		// The first look found nothing. Nobody calls Wake, as if somebody else had heard it.
		b.add(time.Hour)
		close(jobsDone)
	}}
	pool, err := pgxpool.NewWithConfig(t.Context(), settings)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	o := New(pool, b.logger, b.channel)
	o.pause, o.composers = 0, b.composers
	if sent := o.SendDue(t.Context(), t.Context(), jobsDone, 10*time.Second, time.Second); sent != 1 {
		t.Errorf("%d messages, state %s", sent, b.state())
	}
}

// failing is a channel for others than email, which takes a while and then refuses for good.
type failing struct{ slow }

func (*failing) Name() string { return Slack }
func (f *failing) Send(context.Context, string, Message) error {
	time.Sleep(f.length)
	return &Error{Reason: "No.", Permanent: true}
}

func TestACallTellsAboutAMessageThatFailedInIt(t *testing.T) {
	t.Parallel()
	b := newBox(t)
	o := New(b.pool, b.logger, b.channel, &failing{slow{length: 300 * time.Millisecond}})
	o.pause, o.composers = 0, b.composers
	o.Compose(Alert, func(context.Context, pgx.Tx, Request) (Message, error) { return Message{Title: "Stock"}, nil })
	err := store.InTx(t.Context(), b.pool, func(tx pgx.Tx) error {
		return o.Add(t.Context(), tx, Request{To: Destination{Slack, "#alerts"}, Kind: Alert, UserID: b.user, SubjectID: b.user, Within: time.Hour})
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	close(done) // Email has nothing to do, long before Slack fails.
	if sent := o.SendDue(t.Context(), t.Context(), done, 10*time.Second, time.Second); sent != 1 || b.channel.count() != 1 {
		t.Errorf("%d messages, and %d emails about the failure", sent, b.channel.count())
	}
}

func TestACallDoesNotWaitToRecordForLong(t *testing.T) {
	t.Parallel()
	b := newBox(t)
	b.add(time.Hour)
	tx, err := b.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	b.channel.send = func(ctx context.Context) error { // Somebody locks the message while it is sent.
		_, err := tx.Exec(ctx, "SELECT FROM plotgres.deliveries FOR UPDATE")
		return err
	}
	begin, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	start := time.Now()
	b.SendDue(begin, t.Context(), nil, 2*time.Second, 300*time.Millisecond)
	if took := time.Since(start); took > 8*time.Second { // A step has 15 seconds.
		t.Errorf("it took %s", took)
	}
}

func TestTheBackgroundHasAllOfItsTimeToSend(t *testing.T) {
	t.Parallel()
	b := newBox(t)
	b.add(time.Hour)
	b.Compose(Invitation, func(context.Context, pgx.Tx, Request) (Message, error) {
		time.Sleep(2 * time.Second)
		return Message{Title: "Hello"}, nil
	})
	var left time.Duration
	b.channel.send = func(ctx context.Context) error {
		end, _ := ctx.Deadline()
		left = time.Until(end)
		return nil
	}
	if b.attempt(); left <= sendTimeout-2*time.Second {
		t.Errorf("only %s are left", left)
	}
}

func TestAllWhoSendShareThePause(t *testing.T) {
	t.Parallel()
	b := newBox(t)
	for range 6 {
		b.add(time.Hour)
	}
	b.pause = 100 * time.Millisecond
	var (
		mu    sync.Mutex
		times []time.Time
	)
	b.channel.send = func(context.Context) error {
		mu.Lock()
		defer mu.Unlock()
		times = append(times, time.Now())
		return nil
	}
	alive, end := context.WithCancel(t.Context())
	defer end()
	go b.RunForPeople(alive)
	b.Wake(Email)
	done := make(chan struct{})
	close(done)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() { b.SendDue(t.Context(), t.Context(), done, 10*time.Second, time.Second) })
	}
	wg.Wait()
	b.Afterwards.Wait(t.Context(), time.Minute)
	mu.Lock()
	defer mu.Unlock()
	if len(times) != 6 {
		t.Fatalf("%d messages", len(times))
	}
	for i := range times[1:] {
		if pause := times[i+1].Sub(times[i]); pause < b.pause {
			t.Errorf("%s between two messages", pause)
		}
	}
}
