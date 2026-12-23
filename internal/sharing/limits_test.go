package sharing

import (
	"fmt"
	"testing"
	"time"
)

func newTestLimits() (*limits, func(time.Duration)) {
	l, now := newLimits(), time.Now()
	l.now = func() time.Time { return now }
	return l, func(d time.Duration) { now = now.Add(d) }
}

func TestOneAddressCannotUseUpTheOthers(t *testing.T) {
	l, pass := newTestLimits()
	allowed := 0
	for range 2 * addressBurst {
		if leave, wait := l.enter("192.0.2.1"); leave != nil {
			allowed++
			leave()
		} else if wait <= 0 {
			t.Fatal("it does not say when to come again")
		}
	}
	if allowed != addressBurst {
		t.Errorf("%d requests at once", allowed)
	}
	if leave, _ := l.enter("192.0.2.2"); leave == nil {
		t.Error("another address has to wait")
	}
	pass(time.Second)
	for i := range int(addressRate) + 1 {
		if leave, _ := l.enter("192.0.2.1"); (leave != nil) != (i < int(addressRate)) {
			t.Errorf("request %d a second later: %t", i, leave != nil)
		}
	}
}

func TestRequestsAtTheSameTime(t *testing.T) {
	l, _ := newTestLimits()
	var leaves []func()
	for i := range 5 * 40 {
		// Addresses of one network of IPv6 count as one.
		if leave, _ := l.enter(fmt.Sprintf("2001:db8:0:%x::%x", i/40, i)); leave != nil {
			leaves = append(leaves, leave)
		}
	}
	if want := 5 * addressParallel; len(leaves) != want {
		t.Errorf("%d requests at once, want %d", len(leaves), want)
	}
	for _, leave := range leaves {
		leave()
	}
	if l.running != 0 || len(l.parallel) != 0 {
		t.Errorf("%d requests are left, from %v", l.running, l.parallel)
	}
	for i := range allParallel + 1 {
		if leave, _ := l.enter(fmt.Sprintf("10.0.%d.%d", i/200, i%200)); (leave != nil) != (i < allParallel) {
			t.Errorf("request %d of different addresses: %t", i, leave != nil)
		}
	}
}

func TestLimitOfALink(t *testing.T) {
	l, _ := newTestLimits()
	for i := range linkBurst + 1 {
		leave, wait := l.use("a")
		if (wait > 0) != (i == linkBurst) {
			t.Fatalf("request %d has to wait for %f seconds", i, wait)
		}
		if leave != nil {
			leave()
		}
	}
	for i := range linkParallel + 1 {
		if leave, _ := l.use("b"); (leave != nil) != (i < linkParallel) {
			t.Errorf("request %d at the same time: %t", i, leave != nil)
		}
	}
	if leave, _ := l.use("c"); leave == nil {
		t.Error("another link has to wait")
	}
}

func TestLimitsNeedLittleMemory(t *testing.T) {
	l, _ := newTestLimits()
	for i := range 3 * maxBuckets {
		if leave, _ := l.enter(fmt.Sprintf("10.%d.%d.%d", i>>16, i>>8&255, i&255)); leave != nil {
			leave()
		}
	}
	if got := len(l.addresses.byKey); got > maxBuckets {
		t.Errorf("%d addresses are remembered", got)
	}
}
