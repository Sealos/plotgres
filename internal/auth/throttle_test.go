package auth

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"
)

func wait(l *limiter, key string) time.Duration {
	_, d := l.take(key)
	return d
}

func TestDelaysGrowUpToALimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter(3, time.Second, 10*time.Second)
		for i, want := range []time.Duration{0, 0, 0, 1, 2, 4, 8, 10, 10} {
			if got := wait(l, "a"); got != want*time.Second {
				t.Errorf("attempt %d waits %v, want %v", i+1, got, want*time.Second)
			}
		}
		for range 100 {
			l.take("a")
		}
		if got := wait(l, "a"); got != 10*time.Second {
			t.Errorf("after many attempts: %v", got)
		}
		if got := wait(l, "b"); got != 0 {
			t.Errorf("another key waits %v", got)
		}
		time.Sleep(10 * time.Second)
		if got := wait(l, "a"); got != 10*time.Second {
			t.Errorf("right after waiting: %v", got)
		}
		time.Sleep(14 * time.Second)
		if got := wait(l, "a"); got != 6*time.Second {
			t.Errorf("4 seconds after waiting: %v", got)
		}
		time.Sleep(6*time.Second + l.forget + 1)
		if got := wait(l, "a"); got != 0 {
			t.Errorf("after a long pause: %v", got)
		}
	})
}

func TestRefusedAttemptsDoNotExtendTheDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter(1, time.Second, time.Minute)
		if _, _, ok := l.takeNow("a"); !ok {
			t.Fatal("the first attempt was refused")
		}
		for range 10 {
			if _, wait, ok := l.takeNow("a"); ok || wait != time.Second {
				t.Fatalf("takeNow = %v, %t", wait, ok)
			}
		}
		time.Sleep(time.Second)
		if _, _, ok := l.takeNow("a"); !ok {
			t.Error("refused after the delay")
		}
	})
}

func TestRefundTakesBackOneAttempt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter(2, time.Second, time.Minute)
		for range 10 {
			attempt, _, ok := l.takeNow("a")
			if !ok {
				t.Fatal("successful attempts were throttled")
			}
			attempt.refund()
		}
		for range 3 {
			_, _, _ = l.takeNow("a")
			time.Sleep(2 * time.Second)
		}
		// Three failures, whose delay has ended.
		for range 10 {
			attempt, _, ok := l.takeNow("a")
			if !ok {
				t.Fatal("a successful attempt started a new delay")
			}
			attempt.refund()
		}
		_, _, _ = l.takeNow("a")
		if _, retryAfter, ok := l.takeNow("a"); ok || retryAfter != 4*time.Second {
			t.Errorf("successes reset the failures: %v, %t", retryAfter, ok)
		}
	})
}

func TestLimiterMemoryIsBounded(t *testing.T) {
	l := newLimiter(1, time.Hour, time.Hour)
	l.capacity = 100
	for i := range 1000 {
		l.take("active")
		l.take(fmt.Sprint(i))
	}
	if len(l.entries) != 100 || l.recent.Len() != 100 {
		t.Errorf("%d entries, %d in the list", len(l.entries), l.recent.Len())
	}
	if wait(l, "active") == 0 {
		t.Error("an active key was forgotten")
	}
}

func TestAddressKey(t *testing.T) {
	for address, want := range map[string]string{
		"192.0.2.1":            "192.0.2.1",
		"2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64",
		"2001:db8:1:2:ffff::1": "2001:db8:1:2::/64",
		"fe80::1%eth0":         "fe80::/64",
		"":                     "",
	} {
		if got := addressKey(address); got != want {
			t.Errorf("addressKey(%q) = %q, want %q", address, got, want)
		}
	}
}
