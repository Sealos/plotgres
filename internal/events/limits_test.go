package events

import (
	"strconv"
	"testing"
	"time"
)

func TestLimits(t *testing.T) {
	t.Parallel()
	now := time.Now()
	l := newLimits(bucket{burst: 3, rate: 0.5})
	l.now = func() time.Time { return now }
	for i, want := range []int{0, 0, 0, 2, 2} {
		if got := l.take("a"); got != want {
			t.Errorf("request %d waits %d seconds, want %d", i, got, want)
		}
	}
	if l.take("b") != 0 {
		t.Error("somebody else waits too")
	}
	now = now.Add(2 * time.Second)
	if l.take("a") != 0 || l.take("a") == 0 {
		t.Error("after two seconds, there is not one more")
	}

	// Coming from more places than it can remember helps nobody.
	for i := range 2 * maxKnown {
		l.take(strconv.Itoa(i))
	}
	if len(l.known) > maxKnown+1 {
		t.Errorf("it remembers %d", len(l.known))
	}
	if l.take("another") == 0 {
		t.Error("those that it cannot remember have no limit")
	}
	now = now.Add(time.Minute)
	if l.take("another") != 0 || len(l.known) > 1 {
		t.Errorf("a minute later, it remembers %d", len(l.known))
	}
}
