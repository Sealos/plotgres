package jobs

import (
	"testing"
	"time"
)

func TestAnotherAttemptInACall(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 30, 12, 0, 5, 0, time.UTC)
	for name, test := range map[string]struct {
		gap, next time.Duration // since the call before, and until the next regular time
		want      bool
	}{
		"hourly calls, every two hours": {time.Hour, 2*time.Hour - 5*time.Second, true},
		"hourly calls, every hour":      {time.Hour, time.Hour - 5*time.Second, false},
		"daily calls, every day":        {24 * time.Hour, 24*time.Hour - 5*time.Second, false},
		"a daily call that came early":  {23 * time.Hour, 24 * time.Hour, false},
		"daily calls, every week":       {24 * time.Hour, 7 * 24 * time.Hour, true},
		"calls every few minutes":       {5 * time.Minute, time.Hour, true},
	} {
		run := &Run{Attempt: 1, limits: defaults, call: &Call{Gap: test.gap}}
		if _, again := run.nextAttempt(now.Add(test.next), now, &Failure{}); again != test.want {
			t.Errorf("%s: %t", name, again)
		}
	}
}
