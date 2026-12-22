//go:build integration

package jobs

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// statuses are those of the runs of a schedule, oldest first.
func (w *world) statuses(id string) string {
	w.t.Helper()
	return get[string](w, "SELECT coalesce(string_agg(status, ' ' ORDER BY scheduled_for, started_at), '') FROM plotgres.schedule_runs WHERE schedule_id = $1", id)
}

// dueNow lets the lease of a run end, or the wait for its next attempt.
func (w *world) dueNow() {
	w.t.Helper()
	w.exec("UPDATE plotgres.schedules SET due_at = now()")
}

// Only what failed or was lost counts as an attempt. Restarts and changes of the owner
// say nothing about the job.
func TestGivingBackIsNotAFailure(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.instance(nil)
	id := w.schedule(hourly)
	w.pass(id, "1 hour")
	for range 6 {
		s.finish(t.Context(), w.claim(s), errors.New("stopped"), true)
	}
	for _, role := range []server.Role{server.RoleViewer, server.RoleEditor} {
		run := w.claim(s)
		w.exec("UPDATE plotgres.users SET role = $1", role)
		s.finish(t.Context(), run, errors.New("stopped"), false)
	}
	for attempt := 1; attempt <= 4; attempt++ {
		run := w.claim(s)
		if run.Attempt != attempt {
			t.Errorf("attempt %d, want %d", run.Attempt, attempt)
		}
		s.finish(t.Context(), run, errors.New("failed"), false)
		if got := w.statuses(id); got != "waiting" {
			t.Fatalf("after %d failures: %s", attempt, got)
		}
		w.dueNow()
	}
	s.finish(t.Context(), w.claim(s), errors.New("failed"), false)
	if got := w.statuses(id); got != "failed" {
		t.Errorf("after 5 failures: %s", got)
	}
}

// When a regular time has come, it replaces the run that is still open.
func TestRegularTimeReplacesTheOpenRun(t *testing.T) {
	t.Parallel()
	const days = 24 * time.Hour
	lose := func(w *world, _ *Service, _ *Run) { w.dueNow() }
	fail := func(w *world, s *Service, run *Run) {
		s.finish(w.t.Context(), run, &Failure{Message: "Asleep."}, false)
		w.dueNow()
	}
	giveBack := func(w *world, s *Service, run *Run) { s.finish(w.t.Context(), run, errors.New("stopped"), true) }
	for name, test := range map[string]struct {
		attempts int // before the last one, which ends as end says
		end      func(*world, *Service, *Run)
		away     string // how long nobody was there
		want     string
	}{
		"given back":              {0, giveBack, "3 days 1 hour", "replaced running"},
		"waiting after a failure": {1, fail, "3 days 1 hour", "replaced running"},
		"lost":                    {0, lose, "3 days 1 hour", "replaced running"},
		"lost in the fifth attempt, just before the next time":  {4, lose, "24 hours", "failed running"},
		"given back in the fifth attempt, just before the next": {4, giveBack, "24 hours", "replaced running"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			s := w.instance(nil)
			id := w.schedule(Schedule{Frequency: Interval, IntervalMinutes: 24 * 60})
			w.pass(id, "24 hours")
			old := w.claim(s)
			for range test.attempts {
				fail(w, s, old)
				old = w.claim(s)
			}
			test.end(w, s, old)
			// The run moves too, as time does for everything.
			w.pass(id, test.away)
			w.exec("UPDATE plotgres.schedule_runs SET scheduled_for = scheduled_for - $1::text::interval, started_at = started_at - $1::text::interval", test.away)

			run := w.claim(s)
			if run.ID == old.ID || run.Attempt != 1 {
				t.Errorf("claimed %+v", run)
			}
			// The latest time that has come, not the first that was missed.
			now := get[time.Time](w, "SELECT now()")
			if late := now.Sub(run.ScheduledFor); late < 0 || late >= days {
				t.Errorf("the new run is for %s, at %s", run.ScheduledFor, now)
			}
			if got := w.statuses(id); got != test.want {
				t.Errorf("runs = %s, want %s", got, test.want)
			}
			if !get[bool](w, "SELECT next_run_at > now() AND next_run_at <= now() + interval '1 day' FROM plotgres.schedules") {
				t.Error("the next time is not the next regular one")
			}
			// It has all its chances.
			for attempt := 1; attempt < 5; attempt++ {
				fail(w, s, run)
				if run = w.claim(s); run.Attempt != attempt+1 {
					t.Errorf("attempt %d after %d", run.Attempt, attempt)
				}
			}
			s.finish(t.Context(), run, nil, false)
			w.nothingDue(s)
		})
	}
}

func TestChangedScheduleReplacesTheWaitingRun(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.instance(nil)
	id := w.schedule(hourly)
	w.pass(id, "1 hour")
	s.finish(t.Context(), w.claim(s), errors.New("failed"), false)
	w.exec("UPDATE plotgres.schedules SET due_at = now() + interval '8 minutes'")
	err := store.InTx(t.Context(), w.db, func(tx pgx.Tx) error {
		return Change(t.Context(), tx, id, Schedule{Frequency: Interval, IntervalMinutes: 5})
	})
	if err != nil {
		t.Fatal(err)
	}
	w.pass(id, "5 minutes")
	planned := get[time.Time](w, "SELECT next_run_at FROM plotgres.schedules")
	if run := w.claim(s); run.Attempt != 1 || !run.ScheduledFor.Equal(planned) {
		t.Errorf("claimed %+v, want the time %s", run, planned)
	}
	if got := w.statuses(id); got != "replaced running" {
		t.Errorf("runs = %s", got)
	}
}
