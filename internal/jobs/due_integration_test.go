//go:build integration

package jobs

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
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
	// The pauses of other failures would not fit before its next regular time.
	id := w.schedule(Schedule{Frequency: Interval, IntervalMinutes: 5})
	w.pass(id, "6 minutes")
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

func TestWhatWasFoundInTimeIsSaved(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.exec("CREATE TABLE found (n int)")
	tries := 0
	s := w.instance(func(ctx context.Context, run *Run) error {
		_, err := run.SaveLast(ctx, nil, func(ctx context.Context, tx pgx.Tx) error {
			if tries++; tries == 1 {
				<-ctx.Done() // As if somebody held a lock.
				return ctx.Err()
			}
			_, err := tx.Exec(ctx, "INSERT INTO found VALUES (1)")
			return err
		})
		return err
	})
	id := w.schedule(hourly)
	w.pass(id, "61 minutes")
	run, _, err := s.claimDue(t.Context(), &Call{At: w.now()})
	if err != nil || run == nil {
		t.Fatalf("nothing to claim: %v", err)
	}
	working, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	s.execute(working, t.Context(), run)
	if got := get[int](w, "SELECT count(*) FROM found"); got != 1 || w.runs(id) != "succeeded 0" {
		t.Errorf("saved %d times, and the runs are %s", got, w.runs(id))
	}
}

func TestAJobThatDidNotBeginLosesNoAttempt(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.instance(func(context.Context, *Run) error {
		t.Error("the job began")
		return nil
	})
	id := w.schedule(hourly)
	w.pass(id, "61 minutes")
	run, _, err := s.claimDue(t.Context(), &Call{At: w.now()})
	if err != nil || run == nil {
		t.Fatalf("nothing to claim: %v", err)
	}
	over, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	if status := s.execute(over, t.Context(), run); status != "interrupted" || w.runs(id) != "waiting 0" {
		t.Errorf("it is %s, and the runs are %s", status, w.runs(id))
	}
}

func TestAJobThatEndsBeforeItsWorkLosesNoAttempt(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		err  error
		want string
	}{{ErrNotBegun, "waiting 0"}, {errors.New("broken"), "waiting 1"}} {
		w := newWorld(t)
		s := w.instance(func(ctx context.Context, _ *Run) error {
			<-ctx.Done()
			return errors.Join(test.err, ctx.Err())
		})
		id := w.schedule(hourly)
		w.pass(id, "61 minutes")
		run, _, err := s.claimDue(t.Context(), &Call{At: w.now()})
		if err != nil || run == nil {
			t.Fatalf("nothing to claim: %v", err)
		}
		// The time begins with the job. Otherwise it could be over before that on a slow computer, and that is another case.
		working, cancel := context.WithTimeout(t.Context(), time.Second)
		s.execute(working, t.Context(), run)
		cancel()
		if got := w.runs(id); got != test.want {
			t.Errorf("after %v, the runs are %s", test.err, got)
		}
	}
}
