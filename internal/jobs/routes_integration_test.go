//go:build integration

package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

type object = map[string]any

// client sends requests as an administrator.
type client struct {
	w       *world
	handler http.Handler
}

func (w *world) client(s *Service) client {
	w.t.Helper()
	admin := server.User{ID: w.user("Admin", server.RoleAdministrator), Name: "Admin", Role: server.RoleAdministrator}
	srv, err := server.New(server.Options{Logger: slog.New(slog.DiscardHandler), Routes: s.Routes(),
		Authenticate: func(*http.Request) (server.User, error) { return admin, nil }})
	if err != nil {
		w.t.Fatal(err)
	}
	return client{w, srv.Handler()}
}

func (c client) send(method, path, body string, want int) object {
	c.w.t.Helper()
	r := httptest.NewRequestWithContext(c.w.t.Context(), method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	answer := httptest.NewRecorder()
	c.handler.ServeHTTP(answer, r)
	if answer.Code != want {
		c.w.t.Fatalf("%s %s = %d, want %d: %s", method, path, answer.Code, want, answer.Body)
	}
	var decoded object
	if answer.Body.Len() > 0 {
		if err := json.Unmarshal(answer.Body.Bytes(), &decoded); err != nil {
			c.w.t.Fatal(err)
		}
	}
	return decoded
}

func (c client) sendError(method, path, body string, status int, code string) {
	c.w.t.Helper()
	if got := c.send(method, path, body, status)["error"].(object)["code"]; got != code {
		c.w.t.Errorf("%s %s = %v, want %s", method, path, got, code)
	}
}

func TestAdministratorsSeeSchedulesAndRuns(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.instance(nil)
	c := w.client(s)
	if got := c.send("GET", "/api/schedules", "", 200)["schedules"].([]any); len(got) != 0 {
		t.Errorf("schedules = %v", got)
	}
	weekly := w.schedule(Schedule{Frequency: Weekly, Weekdays: []int{1, 3}, Time: "08:00", TimeZone: "Europe/Rome"})
	failing := w.schedule(hourly)
	w.pass(failing, "1 hour")
	s.finish(t.Context(), w.claim(s), &Failure{Message: "The question was deleted.", Final: true}, false)
	// One of a newer version, whose kind is unknown here.
	w.exec(`INSERT INTO plotgres.schedules (kind, owner_id, frequency, interval_minutes, next_run_at, due_at)
		VALUES ('novelty', $1, 'interval', 5, now() + interval '1 year', now() + interval '1 year')`, w.owner)

	all := c.send("GET", "/api/schedules", "", 200)["schedules"].([]any)
	if len(all) != 3 {
		t.Fatalf("schedules = %v", all)
	}
	first := all[0].(object)
	last := first["last_run"].(object)
	if first["id"] != failing || first["kind"] != "chore" || first["title"] != "Clean up" || first["owner"].(object)["name"] != "Owner" ||
		first["owner"].(object)["active"] != true || last["status"] != "failed" || last["error"] != "The question was deleted." || last["ended_at"] == nil {
		t.Errorf("schedule = %v", first)
	}
	second := all[1].(object)
	when, _ := json.Marshal(second["schedule"])
	if second["id"] != weekly || second["last_run"] != nil ||
		string(when) != `{"frequency":"weekly","time":"08:00","time_zone":"Europe/Rome","weekdays":[1,3]}` {
		t.Errorf("schedule = %v", second)
	}
	if third := all[2].(object); third["title"] != "" || third["kind"] != "novelty" {
		t.Errorf("schedule = %v", third)
	}

	// 120 more runs, many at the same time.
	w.exec(`INSERT INTO plotgres.schedule_runs (schedule_id, owner_id, scheduled_for, status, started_at, ended_at)
		SELECT $1, $2, now(), 'succeeded', now() - i / 40 * interval '1 hour', now() FROM generate_series(1, 120) i`, weekly, w.owner)
	count := func(filter string) int {
		seen := map[string]bool{}
		for before := ""; ; {
			page := c.send("GET", "/api/schedule-runs?"+filter+before, "", 200)
			for _, run := range page["runs"].([]any) {
				if title := run.(object)["title"]; title != "Clean up" {
					t.Errorf("run = %v", run)
				}
				seen[run.(object)["id"].(string)] = true
			}
			if page["next_before"] == nil {
				return len(seen)
			}
			before = "&before=" + page["next_before"].(string)
		}
	}
	for filter, want := range map[string]int{"": 121, "schedule_id=" + weekly: 120, "status=failed": 1, "status=failed&schedule_id=" + weekly: 0} {
		if got := count(filter); got != want {
			t.Errorf("%q gives %d runs, want %d", filter, got, want)
		}
	}
	c.sendError("GET", "/api/schedule-runs?status=king", "", 422, "invalid_status")
	c.sendError("GET", "/api/schedule-runs?before=x", "", 422, "invalid_before")
	c.sendError("GET", "/api/schedule-runs?schedule_id=x", "", 404, "not_found")
}

func TestReassign(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.instance(nil)
	c := w.client(s)
	id := w.schedule(hourly)
	path := "/api/schedules/" + id + "/owner"
	heir, gone := w.user("Heir", server.RoleEditor), w.user("Gone", server.RoleEditor)
	w.exec("UPDATE plotgres.users SET active = false WHERE id = ANY ($1)", []string{gone, w.owner})
	w.pass(id, "1 hour")
	w.nothingDue(s)
	if owner := c.send("GET", "/api/schedules", "", 200)["schedules"].([]any)[0].(object)["owner"].(object); owner["active"] != false {
		t.Errorf("owner = %v", owner)
	}

	for _, owner := range []string{"", "x", gone, w.owner, "00000000-0000-4000-8000-000000000000"} {
		c.sendError("PUT", path, `{"owner_id": "`+owner+`"}`, 422, "invalid_owner")
	}
	for _, missing := range []string{"x", "00000000-0000-4000-8000-000000000000"} {
		c.sendError("PUT", "/api/schedules/"+missing+"/owner", `{"owner_id": "`+heir+`"}`, 404, "not_found")
	}
	for range 2 { // The second one changes nothing.
		c.send("PUT", path, `{"owner_id": "`+heir+`"}`, 204)
	}
	if run := w.claim(s); run.Owner.ID != heir {
		t.Errorf("owner = %+v", run.Owner)
	}
	if got := get[string](w, `SELECT string_agg(concat_ws(' ', e.action, e.actor_name, e.target_kind, e.target_name, c.field, c.old_value, c.new_value), ', ')
		FROM plotgres.audit_events e JOIN plotgres.audit_event_changes c ON c.event_id = e.id`); got != "schedule_reassigned Admin schedule Clean up owner Owner Heir" {
		t.Errorf("audit log = %s", got)
	}

	s.checkSession = func(pgx.Tx, *http.Request) error { return server.ErrSignInRequired }
	c.sendError("PUT", path, `{"owner_id": "`+w.user("Third", server.RoleEditor)+`"}`, 401, "sign_in_required")
	w.exec("UPDATE plotgres.users SET role = 'editor'")
	c.sendError("PUT", path, `{"owner_id": "`+heir+`"}`, 403, "forbidden")
}

func TestPause(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.instance(nil)
	c := w.client(s)
	id := w.schedule(hourly)
	paused := func() any { return c.send("GET", "/api/schedules", "", 200)["schedules"].([]any)[0].(object)["paused"] }
	w.exec("UPDATE plotgres.schedules SET losses = 2")
	for range 2 { // The second one changes nothing.
		c.send("POST", "/api/schedules/"+id+"/pause", "{}", 204)
	}
	if pause, ok := paused().(object); !ok || pause["reason"] != adminReason {
		t.Fatalf("paused = %v", paused())
	}
	w.pass(id, "1 hour")
	w.nothingDue(s)
	// Whoever may change the schedule cannot start it.
	err := store.InTx(t.Context(), w.db, func(tx pgx.Tx) error { return Change(t.Context(), tx, id, hourly) })
	if err != nil || paused() == nil {
		t.Errorf("after a change: %v, %v", paused(), err)
	}
	w.pass(id, "1 hour")
	c.send("POST", "/api/schedules/"+id+"/resume", "{}", 204)
	w.claim(s)
	if got := get[string](w, "SELECT string_agg(action, ', ' ORDER BY occurred_at) FROM plotgres.audit_events"); got != "schedule_paused, schedule_resumed" {
		t.Errorf("audit log = %s", got)
	}
	c.sendError("POST", "/api/schedules/00000000-0000-4000-8000-000000000000/pause", "{}", 404, "not_found")
}

// An owner can start again what they paused or what crashed, and not what an administrator
// paused.
func TestOwnersPauseTheirSchedules(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.instance(nil)
	c := w.client(s)
	id := w.schedule(hourly)
	do := func(f func(context.Context, pgx.Tx, string) (bool, error)) (changed bool, err error) {
		t.Helper()
		err = store.InTx(t.Context(), w.db, func(tx pgx.Tx) error {
			changed, err = f(t.Context(), tx, id)
			return err
		})
		return changed, err
	}
	reason := func(want string) {
		t.Helper()
		state, err := Find(t.Context(), w.db, id)
		got := ""
		if state.Paused != nil {
			got = state.Paused.Reason
		}
		if err != nil || got != want {
			t.Errorf("paused because %q, %v, want %q", got, err, want)
		}
	}
	for _, want := range []bool{true, false} {
		if changed, err := do(PauseOwn); changed != want || err != nil {
			t.Errorf("pause: %t, %v", changed, err)
		}
	}
	reason(ownerReason)
	w.pass(id, "1 hour")
	w.nothingDue(s)
	for _, want := range []bool{true, false} {
		if changed, err := do(ResumeOwn); changed != want || err != nil {
			t.Errorf("resume: %t, %v", changed, err)
		}
	}
	reason("")
	w.claim(s)
	w.exec("UPDATE plotgres.schedules SET paused_at = now(), losses = 5")
	reason(crashReason)
	if changed, err := do(ResumeOwn); !changed || err != nil {
		t.Errorf("resume after crashes: %t, %v", changed, err)
	}

	// An administrator takes the pause over, and ends it.
	_, _ = do(PauseOwn)
	c.send("POST", "/api/schedules/"+id+"/pause", "", 204)
	reason(adminReason)
	if changed, err := do(ResumeOwn); changed || !errors.Is(err, ErrPausedByAdministrator) {
		t.Errorf("resume: %t, %v", changed, err)
	}
	c.send("POST", "/api/schedules/"+id+"/resume", "", 204)
	reason("")
	_, _ = do(PauseOwn)
	c.send("POST", "/api/schedules/"+id+"/resume", "", 204)
	reason("")
}

// A job that records failures records only the last one of a run.
func TestAJobKnowsWhetherItRunsAgain(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.instance(nil)
	id := w.schedule(hourly)
	w.pass(id, "1 hour")
	for attempt := 1; attempt <= 5; attempt++ {
		run := w.claim(s)
		var again bool
		if err := run.Save(t.Context(), func(tx pgx.Tx) (err error) {
			again, err = run.willRetry(t.Context(), tx, errors.New("broken"))
			return err
		}); err != nil {
			t.Fatal(err)
		}
		s.finish(t.Context(), run, errors.New("broken"), false)
		if waits := strings.HasPrefix(w.runs(id), "waiting"); again != waits || again != (attempt < 5) {
			t.Errorf("attempt %d: %t, and the run is %s", attempt, again, w.runs(id))
		}
		w.exec("UPDATE plotgres.schedules SET due_at = now()")
	}
}
