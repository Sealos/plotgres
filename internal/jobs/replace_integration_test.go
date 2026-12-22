//go:build integration

package jobs

import (
	"context"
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

// The job is perhaps what stops Plotgres. Each regular time starts a new run, so the
// schedule has to remember.
func TestScheduleThatIsLostEachTimeIsPaused(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.instance(nil)
	c := w.client(s)
	id := w.schedule(Schedule{Frequency: Interval, IntervalMinutes: 1})
	lose := func(times int) {
		t.Helper()
		for range times {
			w.claim(s)
			w.pass(id, "2 minutes") // Longer than the lease, so the next time has come.
		}
	}
	paused := func() any { return c.send("GET", "/api/schedules", "", 200)["schedules"].([]any)[0].(object)["paused"] }
	w.pass(id, "1 minute")
	lose(4)
	// A requested stop says nothing, neither good nor bad.
	s.finish(t.Context(), w.claim(s), errors.New("stopped"), true)
	if got := get[int](w, "SELECT losses FROM plotgres.schedules"); got != 4 || paused() != nil {
		t.Errorf("%d losses, paused = %v", got, paused())
	}
	lose(1)
	w.nothingDue(s)
	if pause, ok := paused().(object); !ok || pause["reason"] != pauseReason || pause["at"] == nil {
		t.Errorf("paused = %v", paused())
	}
	if got := get[string](w, "SELECT string_agg(DISTINCT status, ' ' ORDER BY status) FROM plotgres.schedule_runs"); got != "failed replaced" {
		t.Errorf("runs = %s", got)
	}
	w.pass(id, "1 day")
	w.nothingDue(s)

	heir := w.user("Heir", server.RoleEditor)
	for name, start := range map[string]func(){
		"resume": func() {
			for range 2 { // The second one changes nothing.
				c.send("POST", "/api/schedules/"+id+"/resume", "null", 204)
			}
		},
		"reassign": func() { c.send("PUT", "/api/schedules/"+id+"/owner", `{"owner_id": "`+heir+`"}`, 204) },
		"change": func() {
			err := store.InTx(t.Context(), w.db, func(tx pgx.Tx) error {
				return Change(t.Context(), tx, id, Schedule{Frequency: Interval, IntervalMinutes: 1})
			})
			if err != nil {
				t.Fatal(err)
			}
			w.pass(id, "1 minute")
		},
	} {
		w.exec("UPDATE plotgres.schedules SET losses = 5, paused_at = now()")
		w.nothingDue(s)
		start()
		if paused() != nil {
			t.Errorf("%s: paused = %v", name, paused())
		}
		// It has all its chances again.
		lose(4)
		if w.claim(s); paused() != nil {
			t.Errorf("%s: paused after 4 losses", name)
		}
		w.pass(id, "2 minutes")
		w.nothingDue(s)
		if paused() == nil {
			t.Errorf("%s: not paused after 5 losses", name)
		}
	}
	c.sendError("POST", "/api/schedules/00000000-0000-4000-8000-000000000000/resume", "null", 404, "not_found")
	if got := get[string](w, "SELECT string_agg(action || ' ' || target_name, ', ' ORDER BY action) FROM plotgres.audit_events"); got != "schedule_reassigned Clean up, schedule_resumed Clean up" {
		t.Errorf("audit log = %s", got)
	}
}

func TestAttemptThatEndsResetsTheLosses(t *testing.T) {
	t.Parallel()
	for name, failure := range map[string]error{"success": nil, "failure": errors.New("failed")} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			s := w.instance(nil)
			id := w.schedule(Schedule{Frequency: Interval, IntervalMinutes: 1})
			w.pass(id, "1 minute")
			for range 4 {
				w.claim(s)
				w.pass(id, "2 minutes")
			}
			s.finish(t.Context(), w.claim(s), failure, false)
			if got := get[int](w, "SELECT losses FROM plotgres.schedules"); got != 0 {
				t.Errorf("%d losses", got)
			}
			w.pass(id, "2 minutes")
			w.claim(s)
			w.pass(id, "2 minutes")
			w.claim(s) // Lost once, not five times.
			if got := get[int](w, "SELECT losses FROM plotgres.schedules"); got != 1 {
				t.Errorf("%d losses after another one", got)
			}
		})
	}
}

// A deactivation waits until something that was allowed is saved.
func TestDeactivationWaitsForSave(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.instance(nil)
	w.pass(w.schedule(hourly), "1 hour")
	done := make(chan error, 1)
	err := w.claim(s).Save(t.Context(), func(pgx.Tx) error {
		go func() {
			_, err := w.db.Exec(context.Background(), "UPDATE plotgres.users SET active = false WHERE id = $1", w.owner)
			done <- err
		}()
		w.await("the wait", func() bool {
			return len(done) > 0 || get[bool](w, "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')")
		})
		if len(done) > 0 {
			t.Error("the owner was deactivated before the end")
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
}
