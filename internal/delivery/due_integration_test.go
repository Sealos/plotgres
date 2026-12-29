//go:build integration

package delivery

import (
	"context"
	"testing"
	"time"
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
	if sent := b.with(c).SendDue(begin, t.Context(), nil, 10*time.Second); sent != 1 || c.count() != 1 {
		t.Errorf("%d messages, state %s", sent, b.state())
	}

	b.exec("DELETE FROM plotgres.deliveries")
	b.add(time.Hour)
	stuck := &slow{begun: make(chan struct{}, 9), length: time.Minute}
	done := make(chan struct{})
	close(done)
	start := time.Now()
	if sent := b.with(stuck).SendDue(t.Context(), t.Context(), done, 200*time.Millisecond); sent != 0 {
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
	go func() { called <- o.SendDue(calling, calling, nil, time.Minute) }()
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
