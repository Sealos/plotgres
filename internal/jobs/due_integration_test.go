//go:build integration

package jobs

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// most counts how many run at the same time.
type most struct{ now, top atomic.Int64 }

// run lasts until as many as wanted run at the same time, however long a busy machine needs to start them, and then a moment
// for one too many.
func (m *most) run(want int64) {
	now := m.now.Add(1)
	for top := m.top.Load(); now > top && !m.top.CompareAndSwap(top, now); top = m.top.Load() {
	}
	for end := time.Now().Add(10 * time.Second); m.top.Load() < want && time.Now().Before(end); time.Sleep(time.Millisecond) {
	}
	time.Sleep(50 * time.Millisecond)
	m.now.Add(-1)
}

func (w *world) now() time.Time { return get[time.Time](w, "SELECT now()") }

func (w *world) callTwice(s *Service) (total Ended) {
	w.t.Helper()
	var (
		wg sync.WaitGroup
		mu sync.Mutex
	)
	for range 2 {
		wg.Go(func() {
			ended, err := s.WorkDue(w.t.Context(), w.t.Context(), Call{At: w.now()})
			if err != nil {
				w.t.Error(err)
			}
			mu.Lock()
			defer mu.Unlock()
			total.Succeeded += ended.Succeeded
			total.Failed += ended.Failed
		})
	}
	wg.Wait()
	return total
}

func TestTwoCallsShareTheLimitsOfTheInstance(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		limit func(*Service)
		want  int64
	}{
		"workers":              {func(*Service) {}, 4},
		"a kind with half":     {func(s *Service) { s.KeepToHalf("chore") }, 2},
		"a kind with only one": {func(s *Service) { s.KeepToOne("chore") }, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			var jobs most
			s := w.instance(func(context.Context, *Run) error {
				jobs.run(test.want)
				return nil
			})
			test.limit(s)
			const schedules = 12
			for range schedules {
				w.pass(w.schedule(hourly), "2 hours")
			}
			if got := w.callTwice(s); got.Succeeded != schedules {
				t.Errorf("%+v", got)
			}
			if got := jobs.top.Load(); got != test.want {
				t.Errorf("%d jobs at the same time, want %d", got, test.want)
			}
		})
	}
}

func TestACallRunsAScheduleOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	var id string
	s := w.instance(func(context.Context, *Run) error {
		// Its next regular time comes while it runs.
		w.exec("UPDATE plotgres.schedules SET next_run_at = clock_timestamp() + interval '10 milliseconds' WHERE id = $1", id)
		time.Sleep(50 * time.Millisecond)
		return nil
	})
	id = w.schedule(hourly)
	w.pass(id, "2 hours")
	limited, cancel := context.WithTimeout(t.Context(), 5*time.Second) // Otherwise a mistake here never ends.
	defer cancel()
	ended, err := s.WorkDue(limited, t.Context(), Call{At: w.now()})
	if err != nil || ended.Succeeded != 1 {
		t.Errorf("%+v, %v", ended, err)
	}
	if got := w.runs(id); got != "succeeded 0" {
		t.Errorf("the runs are %s", got)
	}
	if left, err := s.CountDue(t.Context()); err != nil || left != 1 {
		t.Errorf("%d wait for the next call, %v", left, err)
	}
}

func TestAJobThatIsTooLongForACallIsGivenUp(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.instance(func(ctx context.Context, _ *Run) error {
		<-ctx.Done()
		return context.Cause(ctx)
	})
	id := w.schedule(hourly)
	w.pass(id, "61 minutes")
	for range 20 { // More than it needs, because a slow machine can find no time to begin in one.
		working, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
		if _, err := s.WorkDue(working, working, Call{At: w.now()}); err != nil {
			t.Error(err)
		}
		cancel()
	}
	if got := w.runs(id); got != "failed 5" {
		t.Errorf("the runs are %s", got)
	}
}
