//go:build integration

package jobs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

func TestJobRunsWhenItIsDue(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	ran := make(chan *Run, 10)
	s := w.instance(func(_ context.Context, run *Run) error {
		ran <- run
		return nil
	})
	id := w.schedule(hourly)
	w.nothingDue(s)
	w.pass(id, "59 minutes 59.8 seconds")
	planned := get[time.Time](w, "SELECT next_run_at FROM plotgres.schedules")
	w.work(s)
	run := <-ran
	if run.ScheduleID != id || run.Attempt != 1 || !run.ScheduledFor.Equal(planned) ||
		run.Owner != (server.User{ID: w.owner, Email: "owner@example.com", Name: "Owner", Role: server.RoleEditor}) {
		t.Errorf("run = %+v", run)
	}
	w.await("the end", func() bool { return w.runs(id) == "succeeded 0" })
	if !get[bool](w, "SELECT next_run_at = $1::timestamptz + interval '1 hour' AND due_at = next_run_at FROM plotgres.schedules", planned) {
		t.Error("the next run is not an hour after this one")
	}
	if len(ran) != 0 {
		t.Error("it ran again")
	}
}

func TestInstancesNeverShareARun(t *testing.T) {
	t.Parallel()
	const schedules, instances, rounds = 40, 4, 5
	w := newWorld(t)
	var (
		mu      sync.Mutex
		running = map[string]bool{}
		runs    = map[string]int{} // attempts
	)
	for range instances {
		s := w.instance(func(_ context.Context, run *Run) error {
			mu.Lock()
			if running[run.ScheduleID] {
				t.Errorf("schedule %s runs twice at once", run.ScheduleID)
			}
			running[run.ScheduleID] = true
			runs[run.ID]++
			mu.Unlock()
			time.Sleep(time.Millisecond)
			mu.Lock()
			running[run.ScheduleID] = false
			mu.Unlock()
			return nil
		})
		s.limits.poll = 10 * time.Millisecond
		w.work(s)
	}
	for range schedules {
		w.schedule(hourly)
	}
	for round := 1; round <= rounds; round++ {
		w.exec("UPDATE plotgres.schedules SET due_at = due_at - interval '1 hour', next_run_at = next_run_at - interval '1 hour'")
		w.await("a round", func() bool {
			return get[int](w, "SELECT count(*) FROM plotgres.schedule_runs WHERE status = 'succeeded'") == round*schedules
		})
	}
	mu.Lock()
	defer mu.Unlock()
	for run, times := range runs {
		if times != 1 {
			t.Errorf("%s ran %d times", run, times)
		}
	}
	if len(runs) != schedules*rounds {
		t.Errorf("%d runs", len(runs))
	}
}

func TestInstanceThatStopsInTheMiddle(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	dead, other := w.instance(nil), w.instance(nil)
	id := w.schedule(hourly)
	w.pass(id, "1 hour")
	first := w.claim(dead)
	w.nothingDue(other) // It could still be alive.
	if !get[bool](w, "SELECT due_at BETWEEN now() + interval '1 minute' AND now() + interval '2 minutes' FROM plotgres.schedules") {
		t.Error("the run has no lease")
	}
	w.exec("UPDATE plotgres.schedules SET due_at = now()")
	second := w.claim(other)
	if second.ID != first.ID || second.Attempt != 2 || !second.ScheduledFor.Equal(first.ScheduledFor) {
		t.Errorf("claimed %+v after %+v", second, first)
	}
	// It was only slow, and cannot spoil anything now.
	if err := first.Save(t.Context(), func(pgx.Tx) error {
		t.Error("it could save")
		return nil
	}); !errors.Is(err, errLost) {
		t.Errorf("save: %v", err)
	}
	dead.finish(t.Context(), first, errors.New("too late"), false)
	if got := w.runs(id); got != "running 1" {
		t.Errorf("runs = %s", got)
	}
	if err := second.Save(t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), "UPDATE chores SET title = 'Saved'")
		return err
	}); err != nil || get[string](w, "SELECT title FROM chores") != "Saved" {
		t.Errorf("save: %v", err)
	}
	other.finish(t.Context(), second, nil, false)
	if got := w.runs(id); got != "succeeded 1" {
		t.Errorf("runs = %s", got)
	}
	w.nothingDue(other)

	// A job that ends every instance does not go on for ever.
	w.pass(id, "1 hour")
	for attempt := 1; attempt <= 5; attempt++ {
		if run := w.claim(dead); run.Attempt != attempt {
			t.Errorf("attempt %d, want %d", run.Attempt, attempt)
		}
		w.exec("UPDATE plotgres.schedules SET due_at = now()")
	}
	w.nothingDue(other)
	if got := w.runs(id); got != "succeeded 1, failed 5" {
		t.Errorf("runs = %s", got)
	}
}

func TestStoppingGivesRunsBack(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	started := make(chan struct{}, 1)
	first := w.instance(func(ctx context.Context, _ *Run) error {
		started <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	})
	id := w.schedule(hourly)
	w.pass(id, "1 hour")
	stop := w.work(first)
	<-started
	stop()
	if got := w.runs(id); got != "waiting 0" {
		t.Errorf("runs = %s", got)
	}
	w.work(w.instance(nil))
	w.await("the end at the other instance", func() bool { return w.runs(id) == "succeeded 0" })
}

func TestRetries(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.instance(nil)
	id := w.schedule(hourly)
	next := func() string {
		return get[string](w, "SELECT round(extract(epoch FROM due_at - now()) / 60)::text FROM plotgres.schedules")
	}
	w.pass(id, "1 hour")
	for i, minutes := range []string{"1", "2", "4", "8"} {
		run := w.claim(s)
		s.finish(t.Context(), run, &Failure{Message: "The database is asleep.", Err: errors.New("secret detail")}, false)
		if got := next(); got != minutes || w.runs(id) != fmt.Sprint("waiting ", i+1) {
			t.Errorf("attempt %d: again in %s minutes, %s", i+1, got, w.runs(id))
		}
		w.nothingDue(s)
		w.exec("UPDATE plotgres.schedules SET due_at = now()")
	}
	s.finish(t.Context(), w.claim(s), errors.New("password=hunter2"), false)
	if got := next(); got != "60" || w.runs(id) != "failed 5" {
		t.Errorf("after the last attempt: %s minutes, %s", got, w.runs(id))
	}
	if got := get[string](w, "SELECT error FROM plotgres.schedule_runs"); got != "Something went wrong. An administrator can find the details in the server log." {
		t.Errorf("people see %q", got)
	}
	if !strings.Contains(w.logs.String(), "secret detail") {
		t.Error("the log does not have the cause")
	}

	// What cannot work is not tried again.
	w.pass(id, "1 hour")
	s.finish(t.Context(), w.claim(s), fmt.Errorf("wrapped: %w", &Failure{Message: strings.Repeat("é", 2000), Final: true}), false)
	if got := next(); got != "60" || w.runs(id) != "failed 5, failed 1" {
		t.Errorf("after a final failure: %s minutes, %s", got, w.runs(id))
	}
	if got := get[int](w, "SELECT max(char_length(error)) FROM plotgres.schedule_runs"); got != 1000 {
		t.Errorf("the message has %d characters", got)
	}

	// The next regular run comes before the next attempt would.
	w.pass(id, "1 hour")
	run := w.claim(s)
	w.exec("UPDATE plotgres.schedules SET next_run_at = now() + interval '50 seconds'")
	s.finish(t.Context(), run, errors.New("failed"), false)
	if got := next(); got != "1" || !strings.HasSuffix(w.runs(id), "failed 1") {
		t.Errorf("before a regular run: %s minutes, %s", got, w.runs(id))
	}
}

func TestMissedRunsDoNotPileUp(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.instance(nil)
	id := w.schedule(Schedule{Frequency: Interval, IntervalMinutes: 5})
	once := func(what string) {
		t.Helper()
		s.finish(t.Context(), w.claim(s), nil, false)
		w.nothingDue(s)
		if !get[bool](w, "SELECT due_at > now() AND due_at <= now() + interval '5 minutes' FROM plotgres.schedules") {
			t.Errorf("%s: the next run is not the next regular one", what)
		}
	}
	w.pass(id, "10 days 2 minutes")
	once("after downtime")
	// It stopped in the middle, and nobody was there for days.
	w.pass(id, "5 minutes")
	w.claim(s)
	w.pass(id, "10 days")
	once("with a run in progress")
	if got := w.runs(id); got != "succeeded 0, replaced 1, succeeded 0" {
		t.Errorf("runs = %s", got)
	}
}

func TestOwner(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.instance(nil)
	id := w.schedule(hourly)
	activate := func(active bool) { w.exec("UPDATE plotgres.users SET active = $2 WHERE id = $1", w.owner, active) }

	activate(false)
	w.pass(id, "1 hour")
	w.nothingDue(s)
	if _, wait, _ := s.claim(t.Context()); wait != s.limits.poll {
		t.Errorf("a schedule that stands still is looked at after %s", wait)
	}
	activate(true)
	w.exec("UPDATE plotgres.users SET role = 'viewer', email = 'new@example.com' WHERE id = $1", w.owner)
	run := w.claim(s)
	if run.Owner.Role != server.RoleViewer || run.Owner.Email != "new@example.com" {
		t.Errorf("owner = %+v", run.Owner)
	}

	// In the middle of a run.
	activate(false)
	if err := run.Save(t.Context(), func(pgx.Tx) error { return nil }); !errors.Is(err, errOwner) {
		t.Errorf("save: %v", err)
	}
	s.finish(t.Context(), run, errors.New("stopped"), true)
	w.nothingDue(s)
	if got := w.runs(id); got != "canceled 0" {
		t.Errorf("runs = %s", got)
	}

	// While it waits for another attempt.
	activate(true)
	w.pass(id, "1 hour")
	s.finish(t.Context(), w.claim(s), errors.New("failed"), false)
	activate(false)
	w.exec("UPDATE plotgres.schedules SET due_at = now()")
	w.nothingDue(s)
	if got := w.runs(id); got != "canceled 0, canceled 1" {
		t.Errorf("runs = %s", got)
	}

	// Another owner goes on with it.
	w.pass(id, "1 hour")
	heir := w.user("Heir", server.RoleEditor)
	w.exec("UPDATE plotgres.schedules SET owner_id = $1", heir)
	run = w.claim(s)
	if run.Owner.ID != heir || get[string](w, "SELECT owner_id::text FROM plotgres.schedule_runs WHERE status = 'running'") != heir {
		t.Errorf("owner = %+v", run.Owner)
	}
}

// A job is told to stop when it lost its right to go on.
func TestRunningJobIsStopped(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		change func(w *world, s *Service, id string)
		want   string
	}{
		"deactivated": {func(w *world, _ *Service, _ string) { w.exec("UPDATE plotgres.users SET active = false") }, "canceled 0"},
		// It starts again with the new role, until that changes too.
		"demoted": {func(w *world, _ *Service, _ string) {
			w.exec("UPDATE plotgres.users SET role = 'viewer'")
			w.await("another attempt", func() bool { return get[int](w, "SELECT claims FROM plotgres.schedule_runs") == 2 })
			w.exec("UPDATE plotgres.users SET active = false")
		}, "canceled 0"},
		"deleted": {func(w *world, _ *Service, id string) {
			if err := store.InTx(w.t.Context(), w.db, func(tx pgx.Tx) error { return Delete(w.t.Context(), tx, id) }); err != nil {
				w.t.Error(err)
			}
		}, ""},
		// The other instance has it now.
		"taken over": {func(w *world, _ *Service, _ string) {
			w.exec("UPDATE plotgres.schedule_runs SET claims = 2")
		}, "running 0"},
		// Before another instance could take it.
		"without the database": {func(_ *world, s *Service, _ string) { s.db.Close() }, "running 0"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			started, stopped := make(chan struct{}, 10), make(chan time.Time, 10)
			s := w.instance(func(ctx context.Context, _ *Run) error {
				started <- struct{}{}
				<-ctx.Done()
				stopped <- time.Now()
				return ctx.Err()
			})
			s.limits.renew, s.limits.lease, s.limits.poll = 50*time.Millisecond, 3*time.Second, 50*time.Millisecond
			id := w.schedule(hourly)
			w.pass(id, "1 hour")
			w.work(s)
			<-started
			time.Sleep(200 * time.Millisecond) // It is renewed meanwhile.
			changed := time.Now()
			test.change(w, s, id)
			select {
			case at := <-stopped:
				if took := at.Sub(changed); took > s.limits.lease {
					t.Errorf("it took %s", took)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("it goes on")
			}
			w.await("the outcome", func() bool { return w.runs(id) == test.want })
			if len(started) != 0 && name != "demoted" {
				t.Error("it started again")
			}
		})
	}
}

func TestLongJobKeepsItsRun(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	var runs atomic.Int32
	for range 2 {
		s := w.instance(func(ctx context.Context, _ *Run) error {
			runs.Add(1)
			select {
			case <-time.After(6 * time.Second):
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		// The job takes longer than its lease.
		s.limits.renew, s.limits.lease, s.limits.poll = 250*time.Millisecond, 4*time.Second, 50*time.Millisecond
		w.work(s)
	}
	id := w.schedule(hourly)
	w.pass(id, "1 hour")
	w.await("the end", func() bool { return w.runs(id) == "succeeded 0" })
	if runs.Load() != 1 {
		t.Errorf("it ran %d times", runs.Load())
	}
}

func TestOneBadScheduleDoesNotStopTheOthers(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	bad := w.schedule(Schedule{Frequency: Daily, Time: "08:00", TimeZone: "UTC"})
	panics := w.schedule(hourly)
	unknown := w.schedule(hourly)
	good := w.schedule(hourly)
	// The zone was removed from PostgreSQL, and the kind is one of a newer version.
	w.exec("UPDATE plotgres.schedules SET time_zone = 'Europe/Atlantis' WHERE id = $1", bad)
	w.exec("UPDATE plotgres.schedules SET kind = 'novelty' WHERE id = $1", unknown)
	for i, id := range []string{bad, unknown, panics, good} {
		w.exec("UPDATE plotgres.schedules SET due_at = now() - $2 * interval '1 minute', next_run_at = now() - interval '10 minutes' WHERE id = $1", id, 9-i)
	}
	s := w.instance(func(_ context.Context, run *Run) error {
		if run.ScheduleID == panics {
			panic("oh no")
		}
		return nil
	})
	w.work(s)
	w.await("the good one", func() bool { return w.runs(good) == "succeeded 0" })
	w.await("the others", func() bool { return w.runs(bad) == "succeeded 0" && w.runs(panics) == "waiting 1" })
	if w.runs(unknown) != "" {
		t.Error("an unknown kind ran")
	}
	if !get[bool](w, "SELECT due_at > now() + interval '23 hours' FROM plotgres.schedules WHERE id = $1", bad) {
		t.Error("the one with the unknown time zone is due again")
	}
}

func TestNothingToDoCostsNearlyNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.schedule(Schedule{Frequency: Daily, Time: "08:00", TimeZone: "UTC"})
	w.exec("UPDATE plotgres.schedules SET due_at = now() + interval '1 day'")
	s := w.instance(nil)
	w.work(s)
	time.Sleep(2 * time.Second)
	// One look a minute: the transaction, what is due and what is next.
	if n := w.statements.Load(); n > 4 {
		t.Errorf("%d statements", n)
	}

	w.statements.Store(0)
	none := w.instance(nil)
	none.kinds, none.names = nil, nil
	done := make(chan struct{})
	go func() {
		defer close(done)
		none.Work(t.Context())
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("it waits for jobs of no kind")
	}
	if n := w.statements.Load(); n != 0 {
		t.Errorf("without a kind of job: %d statements", n)
	}
}

func TestWorkersAreLimited(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	var now, most atomic.Int32
	s := w.instance(func(context.Context, *Run) error {
		if n := now.Add(1); n > most.Load() {
			most.Store(n)
		}
		time.Sleep(20 * time.Millisecond)
		now.Add(-1)
		return nil
	})
	for range 20 {
		w.pass(w.schedule(hourly), "1 hour")
	}
	w.work(s)
	w.await("all of them", func() bool {
		return get[int](w, "SELECT count(*) FROM plotgres.schedule_runs WHERE status = 'succeeded'") == 20
	})
	if got := int(most.Load()); got > s.limits.workers {
		t.Errorf("%d at the same time", got)
	}
}

// errand is another kind of job, which leaves workers to the chores.
type errand struct{ chore }

func (errand) Name() string { return "errand" }

func TestSomeJobsKeepToHalfOfTheWorkers(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	release := make(chan struct{})
	s := w.instance(nil) // Chores end at once.
	other := errand{chore{func(ctx context.Context, _ *Run) error {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil
	}}}
	s.kinds["errand"], s.names = other, append(s.names, "errand")
	s.KeepToHalf("errand")
	for range 5 {
		id := w.schedule(hourly)
		w.exec("UPDATE plotgres.schedules SET kind = 'errand' WHERE id = $1", id)
		w.pass(id, "2 hours")
	}
	for range 3 {
		w.pass(w.schedule(hourly), "1 hour") // They are due for a shorter time.
	}
	count := func(kind, status string) int {
		return get[int](w, "SELECT count(*) FROM plotgres.schedule_runs r JOIN plotgres.schedules s ON s.id = r.schedule_id WHERE s.kind = $1 AND r.status = $2", kind, status)
	}
	w.work(s)
	w.await("the chores", func() bool { return count("chore", "succeeded") == 3 })
	if got := count("errand", "running"); got != s.limits.workers/2 {
		t.Errorf("%d errands at the same time", got)
	}
	// The end of one makes place for the next, without waiting for the next look.
	close(release)
	w.await("the errands", func() bool { return count("errand", "succeeded") == 5 })
}

// A job that keeps its own run from being renewed must not go on for ever.
func TestJobThatCannotBeRenewedFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.instance(func(ctx context.Context, run *Run) error {
		return run.Save(ctx, func(pgx.Tx) error {
			<-ctx.Done()
			return ctx.Err()
		})
	})
	s.limits.renew, s.limits.lease, s.limits.attempts, s.limits.delay = 50*time.Millisecond, 500*time.Millisecond, 2, 10*time.Millisecond
	s.limits.poll = 20 * time.Millisecond
	id := w.schedule(hourly)
	w.pass(id, "1 hour")
	w.work(s)
	w.await("the end", func() bool { return w.runs(id) == "failed 2" })
}

func TestFailuresOfSlowJobsHavePauses(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.instance(nil)
	id := w.schedule(Schedule{Frequency: Interval, IntervalMinutes: 1})
	w.pass(id, "1 minute")
	run := w.claim(s)
	w.exec("UPDATE plotgres.schedules SET next_run_at = now() - interval '10 seconds'")
	s.finish(t.Context(), run, errors.New("too slow"), false)
	w.nothingDue(s)
	if !get[bool](w, "SELECT due_at > now() + interval '50 seconds' FROM plotgres.schedules") {
		t.Error("it starts again at once")
	}
}

func TestChangeWithAnOpenRun(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.instance(nil)
	id := w.schedule(hourly)
	change := func(minutes int) {
		t.Helper()
		err := store.InTx(t.Context(), w.db, func(tx pgx.Tx) error {
			return Change(t.Context(), tx, id, Schedule{Frequency: Interval, IntervalMinutes: minutes})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	w.pass(id, "1 hour")
	run := w.claim(s)
	change(1)
	if !get[bool](w, "SELECT due_at > next_run_at FROM plotgres.schedules") {
		t.Error("the run lost its lease")
	}
	change(60)
	s.finish(t.Context(), run, errors.New("failed"), false)
	w.exec("UPDATE plotgres.schedules SET due_at = now() + interval '8 minutes'")
	change(120)
	if !get[bool](w, "SELECT due_at < now() + interval '9 minutes' FROM plotgres.schedules") {
		t.Error("the next attempt is gone")
	}
	change(1)
	if !get[bool](w, "SELECT due_at = next_run_at FROM plotgres.schedules") {
		t.Error("the next regular time does not replace the attempt")
	}
}

// Everything after the signal fits into the time that a container has.
func TestStoppingHasOneLimit(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	started, release := make(chan struct{}, 1), make(chan struct{})
	defer close(release)
	s := w.instance(func(context.Context, *Run) error {
		started <- struct{}{}
		<-release // It does not listen.
		return nil
	})
	if s.limits.stop > 6*time.Second {
		t.Errorf("jobs have %s to stop", s.limits.stop)
	}
	s.limits.stop = 500 * time.Millisecond
	w.pass(w.schedule(hourly), "1 hour")
	stop := w.work(s)
	<-started
	began := time.Now()
	stop()
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("it took %s", took)
	}
}

// The server stops while a claim waits in the database, and is committed after that.
func TestClaimDuringTheStopIsGivenBack(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	var ran atomic.Bool
	s := w.instance(func(context.Context, *Run) error {
		ran.Store(true)
		return nil
	})
	id := w.schedule(hourly)
	w.pass(id, "1 hour")
	w.exec(`CREATE FUNCTION slow() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN PERFORM pg_sleep(1); RETURN NEW; END'`)
	w.exec("CREATE TRIGGER slow BEFORE INSERT ON plotgres.schedule_runs FOR EACH ROW EXECUTE FUNCTION slow()")
	s.limits.stop = 20 * time.Second // The computer can be slow.
	stop := w.work(s)
	w.await("the claim", func() bool {
		return get[bool](w, "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event = 'PgSleep')")
	})
	stop()
	if got := w.runs(id); got != "waiting 0" || ran.Load() {
		t.Errorf("runs = %s, ran = %t", got, ran.Load())
	}
	if !get[bool](w, "SELECT due_at <= now() FROM plotgres.schedules") {
		t.Error("nobody can take it yet")
	}
}
