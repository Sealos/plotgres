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

func TestAddressesAreRefusedDuringADelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter(1, time.Second, time.Minute)
		fail := func() {
			t.Helper()
			finish, _, refusal := l.start("a", 10)
			if refusal != nil {
				t.Fatal("refused without a delay")
			}
			finish(true)
		}
		fail()
		for range 10 {
			if _, wait, refusal := l.start("a", 10); refusal != errTooManyAttempts || wait != time.Second {
				t.Fatalf("start = %v, %v", wait, refusal)
			}
		}
		time.Sleep(time.Second) // Refused attempts did not extend it.
		fail()
		if _, wait, _ := l.start("a", 10); wait != 2*time.Second {
			t.Errorf("the second delay is %v", wait)
		}

		// After the delay, successes start no new one and do not end the penalty.
		time.Sleep(2 * time.Second)
		for range 10 {
			finish, _, refusal := l.start("a", 10)
			if refusal != nil {
				t.Fatal("a successful attempt started a new delay")
			}
			finish(false)
		}
		fail()
		if _, wait, _ := l.start("a", 10); wait != 4*time.Second {
			t.Errorf("the third delay is %v", wait)
		}
	})
}

func TestParallelAttemptsFromOneAddress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter(2, time.Second, time.Minute)
		var finishes []func(bool)
		for range 5 {
			finish, _, refusal := l.start("a", 5)
			if refusal != nil {
				t.Fatal("attempts in progress counted as failures")
			}
			finishes = append(finishes, finish)
		}
		if _, _, refusal := l.start("a", 5); refusal != errTooManyParallel {
			t.Error("more attempts than allowed run in parallel")
		}
		for _, finish := range finishes {
			finish(true)
		}
		time.Sleep(time.Minute)
		if _, _, refusal := l.start("a", 5); refusal != nil {
			t.Fatal("refused after the delay")
		}
		if _, _, refusal := l.start("a", 5); refusal != errTooManyParallel {
			t.Error("a burst followed the delay")
		}
	})
}

func TestRefundTakesBackOneAttempt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter(2, time.Second, time.Minute)
		for range 3 {
			l.take("a")
		}
		time.Sleep(10 * time.Second)
		for range 10 {
			attempt, wait := l.take("a")
			if wait != 0 {
				t.Fatalf("a refunded attempt started a new delay of %v", wait)
			}
			attempt.refund()
		}
		l.take("a")
		if got := wait(l, "a"); got != 4*time.Second {
			t.Errorf("refunds changed the earlier failures: wait = %v", got)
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
