//go:build integration

package jobs

import (
	"errors"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/server"
)

// Many jobs of one person do not hold up those of the others, also if they were due before.
func TestOwnersTakeTurns(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.instance(nil)
	s.KeepToOne("chore")
	names, ids := map[string]string{}, map[string]string{}
	add := func(name, owner, late string) {
		w.owner = owner
		ids[name] = w.schedule(Schedule{Frequency: Interval, IntervalMinutes: 24 * 60})
		names[ids[name]] = name
		w.pass(ids[name], "24 hours "+late)
	}
	ada, bo, cy := w.owner, w.user("Bo", server.RoleEditor), w.user("Cy", server.RoleEditor)
	add("Ada 1", ada, "50 minutes")
	add("Ada 2", ada, "40 minutes")
	add("Ada 3", ada, "30 minutes")
	add("Bo 1", bo, "20 minutes")
	add("Bo 2", bo, "10 minutes")
	add("Cy 1", cy, "1 minute")
	var order []string
	take := func(failure error) {
		run := w.claim(s)
		order = append(order, names[run.ScheduleID])
		s.finish(t.Context(), run, failure, false)
	}
	take(errors.New("failed"))
	// Another attempt is a turn too, although it has been due for the longest time.
	w.exec("UPDATE plotgres.schedules SET due_at = now() - interval '2 hours' WHERE id = $1", ids["Ada 1"])
	for range 6 {
		take(nil)
	}
	if got, want := strings.Join(order, ", "), "Ada 1, Bo 1, Cy 1, Ada 1, Bo 2, Ada 2, Ada 3"; got != want {
		t.Errorf("the order is %s, want %s", got, want)
	}
	w.nothingDue(s)
}

// A kind with a history of its own hears of everything that did not happen.
func TestNothingVanishesFromTheHistoryOfAKind(t *testing.T) {
	t.Parallel()
	const (
		busy   = "The next time came before it could start. Plotgres was busy or had stopped, or the owner was deactivated."
		paused = "It was paused at that time, or had another owner, or what it is about was in the archive."
	)
	daily := Schedule{Frequency: Daily, Time: "12:00", TimeZone: "UTC"}
	for name, test := range map[string]struct {
		schedule Schedule
		happen   func(w *world, s *Service, id string)
		want     string
	}{
		"on time":     {hourly, func(w *world, _ *Service, id string) { w.pass(id, "1 hour") }, ""},
		"late by one": {hourly, func(w *world, _ *Service, id string) { w.pass(id, "2 hours 1 minute") }, "missed never began: " + busy},
		"late by three": {hourly, func(w *world, _ *Service, id string) { w.pass(id, "4 hours 1 minute") },
			"missed never began: 3 times in a row were missed. " + busy},
		"late by three days": {daily, func(w *world, _ *Service, _ string) {
			w.exec("UPDATE plotgres.schedules SET next_run_at = next_run_at - interval '4 days', due_at = now()")
		}, "missed never began: 3 times in a row were missed. " + busy},
		"late by months": {daily, func(w *world, _ *Service, _ string) {
			w.exec("UPDATE plotgres.schedules SET next_run_at = next_run_at - interval '200 days', due_at = now(), updated_at = now() - interval '1 year'")
		}, "missed never began: At least 62 times in a row were missed. " + busy},
		"paused": {hourly, func(w *world, _ *Service, id string) {
			w.pass(id, "2 hours 1 minute")
			w.exec("UPDATE plotgres.schedules SET updated_at = now()")
		}, "missed never began: " + paused},
		"replaced after a failure": {hourly, func(w *world, s *Service, id string) {
			w.pass(id, "1 hour")
			s.finish(w.t.Context(), w.claim(s), &Failure{Message: "Asleep."}, false)
			w.pass(id, "1 hour")
		}, "missed began: Asleep. The next regular time came first."},
		"failed for good": {hourly, func(w *world, s *Service, id string) {
			w.pass(id, "1 hour")
			s.finish(w.t.Context(), w.claim(s), &Failure{Message: "Broken.", Final: true}, false)
			w.pass(id, "1 hour")
		}, "began: Broken."},
		"lost": {hourly, func(w *world, s *Service, id string) {
			w.pass(id, "1 hour")
			w.claim(s)
			w.pass(id, "1 hour")
		}, "missed began: Plotgres lost track of this run, because it stopped or could not reach its own database. The next regular time came first."},
		"lost for the last time": {hourly, func(w *world, s *Service, id string) {
			w.pass(id, "1 hour")
			w.claim(s)
			w.exec("UPDATE plotgres.schedule_runs SET failures = 4")
			w.pass(id, "1 hour")
		}, "began: Plotgres lost track of this run, because it stopped or could not reach its own database. It is not tried again."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.exec("CREATE TABLE diary (run_id text, scheduled_for timestamptz, reason text, missed boolean)")
			s := w.instance(nil)
			s.kinds["chore"] = diary{}
			id := w.schedule(test.schedule)
			w.exec("UPDATE plotgres.schedules SET updated_at = now() - interval '1 month'")
			test.happen(w, s, id)
			w.claim(s)
			got := get[string](w, `SELECT coalesce(string_agg(CASE WHEN missed THEN 'missed ' ELSE '' END || CASE run_id WHEN '' THEN 'never began' ELSE 'began' END || ': ' || reason, '; '), '') FROM diary`)
			// One less before noon.
			got = strings.Replace(got, "At least 61 ", "At least 62 ", 1)
			if got != test.want {
				t.Errorf("the history is %q, want %q", got, test.want)
			}
		})
	}
}
