//go:build integration

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testdb"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

const cronSecret = "made-up-secret-of-cron"

func byRoute(limit time.Duration) func(*config.Config) {
	return func(c *config.Config) {
		c.DueWork = config.DueWork{Mode: config.DueByRoute, Secret: config.NewSecret([]byte(cronSecret)), Time: limit}
	}
}

func (a *api) cron() *person { return &person{a: a, token: cronSecret} }

func (a *api) makeDue() {
	a.t.Helper()
	a.exec("UPDATE plotgres.schedules SET next_run_at = now() - interval '1 second', due_at = now() - interval '1 second'")
}

// ownWork is what an instance does by itself, until the test ends.
func (a *api) ownWork() {
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.modules.background(ctx, ctx)
	}()
	a.t.Cleanup(func() {
		stop()
		<-done
	})
}

func (a *api) runsOf(status string) int {
	a.t.Helper()
	return scan[int](a.t, a.metadata, "SELECT count(*) FROM plotgres.schedule_runs WHERE status = $1", status)
}

func TestTheRouteDoesWhatIsDue(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail), byRoute(30*time.Second))
	a.ownWork()
	connection := a.connection()
	a.admin.schedule(a.question(connection, "SELECT 1 AS n"), object{"frequency": "interval", "interval_minutes": 5})
	a.admin.alert(a.question(connection, "SELECT 2 AS n"), with(returnsRows, "destinations", to("ada@example.com", "bob@example.com")))
	// Nobody called for a day.
	a.exec("UPDATE plotgres.schedules SET next_run_at = now() - interval '1 day', due_at = now() - interval '1 day'")
	a.exec("INSERT INTO plotgres.sessions (token_hash, user_id, created_at, last_seen_at, expires_at) SELECT sha256('old'), id, now() - interval '50 days', now() - interval '50 days', now() - interval '40 days' FROM plotgres.users LIMIT 1")

	state := a.admin.send("GET", "/api/schedules", nil).want(http.StatusOK).decode()["due_work"].(object)
	if state["mode"] != "route" || state["called_at"] != nil || state["waiting_since"] == nil {
		t.Errorf("before the first call, administrators see %v", state)
	}
	if got := a.admin.send("GET", "/api/account", nil).want(http.StatusOK).decode()["due_work"]; got != "route" {
		t.Errorf("the account says %v", got)
	}

	done := a.cron().send("GET", "/api/due-work", nil).want(http.StatusOK)
	if got := strings.TrimSpace(done.body); got != `{"succeeded":2,"failed":0,"interrupted":0,"messages_sent":2,"still_due":0}` {
		t.Errorf("the answer is %s", got)
	}
	if done.header.Get("Cache-Control") != "no-store" {
		t.Error("the answer can be kept")
	}
	if got := a.runsOf("succeeded"); got != 2 {
		t.Errorf("%d runs for a day without a call", got)
	}
	if got := titles(mail); len(got) != 2 {
		t.Errorf("the messages are %q", got)
	}
	if got := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.sessions WHERE token_hash = sha256('old')"); got != 0 {
		t.Error("an ended session is still there")
	}
	state = a.admin.send("GET", "/api/schedules", nil).want(http.StatusOK).decode()["due_work"].(object)
	if state["called_at"] == nil || state["waiting_since"] != nil {
		t.Errorf("after the call, administrators see %v", state)
	}
	// The next one has nothing to do, also as POST.
	if got := a.cron().send("POST", "/api/due-work", object{}).want(http.StatusOK).decode(); got["succeeded"] != 0.0 || got["messages_sent"] != 0.0 {
		t.Errorf("the second call did %v", got)
	}
	if strings.Contains(a.logs.String(), cronSecret) {
		t.Error("the secret is in the log")
	}
}

func TestTheRouteNeedsItsSecret(t *testing.T) {
	t.Parallel()
	a := newAPI(t, byRoute(30*time.Second))
	head, err := http.NewRequestWithContext(t.Context(), http.MethodHead, a.url+"/api/due-work", nil)
	if err != nil {
		t.Fatal(err)
	}
	head.Header.Set("Authorization", "Bearer "+cronSecret)
	answered, err := ownClient.Do(head) // It would go with GET, and nobody expects that it does something.
	if err != nil {
		t.Fatal(err)
	}
	if _ = answered.Body.Close(); answered.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("HEAD answers %d", answered.StatusCode)
	}
	a.admin.send("GET", "/api/due-work", nil).wantError(http.StatusUnauthorized, "wrong_secret")
	nobody := &person{a: a}
	nobody.send("GET", "/api/due-work?secret="+cronSecret, nil).wantError(http.StatusUnauthorized, "wrong_secret")
	guessing := &person{a: a, token: cronSecret + "x"}
	refused := guessing.send("GET", "/api/due-work", nil)
	for range 30 {
		refused = guessing.send("GET", "/api/due-work", nil)
	}
	refused.wantError(http.StatusTooManyRequests, "too_many_attempts")
	// Whoever guesses keeps nobody out who knows it.
	a.cron().send("GET", "/api/due-work", nil).want(http.StatusOK)
	if got := scan[bool](t, a.metadata, "SELECT due_work_called_at IS NOT NULL FROM plotgres.instance_settings"); !got {
		t.Error("the call is not recorded")
	}

	without := newAPI(t)
	without.cron().send("GET", "/api/due-work", nil).wantError(http.StatusNotFound, "not_found")
	if without.admin.send("GET", "/api/schedules", nil).want(http.StatusOK).decode()["due_work"] != nil {
		t.Error("an installation with a background says something about the route")
	}
}

func TestTwoCallsAtOnceDoNothingTwice(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail), byRoute(40*time.Second), func(c *config.Config) { c.SchedulesPerUser, c.AlertsPerUser = 50, 50 })
	b := a.another()
	connection := a.connection()
	const alerts = 12
	for range alerts {
		a.admin.alert(a.question(connection, "SELECT 2 AS n, pg_sleep(0.1)::text"), with(returnsRows, "destinations", to("ada@example.com")))
	}
	a.makeDue()
	var wg sync.WaitGroup
	for _, instance := range []*api{a, a, b} {
		wg.Go(func() {
			if got := instance.cron().send("GET", "/api/due-work", nil); got.status != http.StatusOK {
				t.Errorf("%d %s", got.status, got.body)
			}
		})
	}
	wg.Go(func() { a.runJobs(func() bool { return a.runsOf("succeeded") == alerts }) }) // And an installation with a background.
	wg.Wait()
	a.cron().send("GET", "/api/due-work", nil).want(http.StatusOK)
	if got := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.schedule_runs"); got != alerts {
		t.Errorf("%d runs", got)
	}
	if got := len(mail.Messages()); got != alerts {
		t.Errorf("%d messages", got)
	}
}

func TestACallEndsInTime(t *testing.T) {
	t.Parallel()
	a := newAPI(t, byRoute(15*time.Second)) // Five seconds of work, and the rest to end.
	connection := a.connection()
	slow := a.question(connection, "SELECT pg_sleep(30)::text AS n")
	a.admin.schedule(slow, object{"frequency": "interval", "interval_minutes": 60})
	a.makeDue()
	start := time.Now()
	got := a.cron().send("GET", "/api/due-work", nil).want(http.StatusOK).decode()
	if took := time.Since(start); took > 15*time.Second {
		t.Errorf("it took %s", took)
	}
	if got["interrupted"] != 1.0 || got["still_due"] != 1.0 {
		t.Errorf("the answer is %v", got)
	}
	if a.runsOf("running") != 0 || a.runsOf("waiting") != 1 {
		t.Error("the run was not given back")
	}
	a.awaitActive(0)
	// The next call goes on with the same run. It counts as an attempt, or it would go on like this for ever.
	a.admin.send("PATCH", "/api/questions/"+slow, object{"sql": "SELECT 1 AS n"})
	if failures := scan[int](t, a.metadata, "SELECT max(failures) FROM plotgres.schedule_runs"); failures != 1 {
		t.Errorf("%d failures", failures)
	}
}

// calledBefore says how long ago the last call was.
func (a *api) calledBefore(interval string) {
	a.t.Helper()
	a.exec("UPDATE plotgres.instance_settings SET due_work_called_at = now() - $1::text::interval", interval)
}

// Between two calls nothing is tried again, so with rare calls the last attempt would never come.
func TestACallTellsWhatCouldNotBeChecked(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		before string // how long before the first call another one was, or empty
		silent int    // calls that tell nothing yet
	}{
		"as rare as the schedule": {"1 hour", 0},
		"once a day":              {"1 day", 0},
		"the first ever":          {"", 1},
		"irregular":               {"5 minutes", 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			mail := (&testsmtp.Server{}).Start(t)
			a := newAPI(t, withMail(mail), byRoute(30*time.Second))
			connection := a.connection()
			question := a.question(connection, "SELECT 1 AS n")
			number := a.admin.alert(question, alertWhen(above10, "destinations", to("ada@example.com")))
			fails := a.admin.alert(question, alertWhen(object{"kind": "failure"}, "destinations", to("bob@example.com")))
			report := a.admin.report(a.dashboard(cardFor(question))["id"], weekly("schedule", object{"frequency": "interval", "interval_minutes": 60}))
			a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "port", 1)).want(http.StatusOK)
			if test.before != "" {
				a.calledBefore(test.before)
			}
			for call := range test.silent + 1 {
				if got := len(mail.Messages()); got != 0 {
					t.Errorf("%d messages before call %d", got, call+1)
				}
				a.makeDue() // Its next regular time comes before each call.
				a.cron().send("GET", "/api/due-work", nil).want(http.StatusOK)
			}
			if got := len(mail.Messages()); got != 3 {
				t.Errorf("%d messages: %q", got, titles(mail))
			}
			if got := a.admin.alertOf(number)["state"]; got != "failed" {
				t.Errorf("the alert is %v", got)
			}
			if got := a.admin.alertOf(fails)["state"]; got != "triggered" {
				t.Errorf("the alert about failures is %v", got)
			}
			if runs := a.admin.reportRuns(report); len(runs) == 0 || runs[0]["problem"] != nil || runs[0]["missing"] != 1.0 {
				t.Errorf("the reports are %v", runs)
			}
		})
	}
}

func TestACallThatComesOftenTriesAgainFirst(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail), byRoute(30*time.Second))
	connection := a.connection()
	alert := a.admin.alert(a.question(connection, "SELECT 1 AS n"), alertWhen(above10, "destinations", to("ada@example.com")))
	a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "port", 1)).want(http.StatusOK)
	a.makeDue()
	a.calledBefore("5 minutes")
	a.cron().send("GET", "/api/due-work", nil).want(http.StatusOK)
	if a.runsOf("waiting") != 1 {
		t.Error("the run does not wait for another attempt")
	}
	a.admin.send("PUT", "/api/connections/"+connection, a.settings).want(http.StatusOK)
	a.exec("UPDATE plotgres.schedules SET due_at = now()")
	a.cron().send("GET", "/api/due-work", nil).want(http.StatusOK)
	if got := a.admin.alertOf(alert)["state"]; got != "normal" || len(mail.Messages()) != 0 {
		t.Errorf("the alert is %v, with %d messages", got, len(mail.Messages()))
	}
}

func TestACallTellsWhatTookTooLong(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail), byRoute(15*time.Second))
	question := a.question(a.connection(), "SELECT 1 AS n, pg_sleep(30)::text")
	alert := a.admin.alert(question, alertWhen(above10, "destinations", to("ada@example.com")))
	report := a.admin.report(a.dashboard(cardFor(question))["id"], weekly("schedule", object{"frequency": "interval", "interval_minutes": 60}))
	a.makeDue()
	a.calledBefore("1 day")
	a.cron().send("GET", "/api/due-work", nil).want(http.StatusOK)
	last, _ := a.admin.alertOf(alert)["last_check"].(object)
	if problem, _ := last["problem"].(string); last["state"] != "failed" || !strings.Contains(problem, "PLOTGRES_CRON_SECONDS") || len(mail.Messages()) != 1 {
		t.Errorf("the check is %v, with %d messages", last, len(mail.Messages()))
	}
	if runs := a.admin.reportRuns(report); len(runs) != 1 || !strings.Contains(fmt.Sprint(runs[0]["problem"]), "PLOTGRES_CRON_SECONDS") {
		t.Errorf("the runs of the report are %v", runs)
	}
}

// Somebody changes an alert and a report while a call saves what it found, until its time for jobs is over.
func TestACallSavesWhatItFoundInTime(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail), byRoute(15*time.Second))
	question := a.question(a.connection(), "SELECT 1 AS n")
	alert := a.admin.alert(question, with(returnsRows, "destinations", to("ada@example.com", "bob@example.com")))
	report := a.admin.report(a.dashboard(cardFor(question))["id"], weekly("destinations", to("cleo@example.com", "dan@example.com")))
	a.makeDue()
	tx, err := testdb.Connect(t, a.metadataURL, a.config.DatabaseSchema).Begin(t.Context()) // Not the connection that looks who waits.
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	for _, table := range []string{"alerts", "reports"} {
		if _, err := tx.Exec(t.Context(), "SELECT FROM plotgres."+table+" FOR UPDATE"); err != nil {
			t.Fatal(err)
		}
	}
	answered := make(chan answer, 1)
	go func() { answered <- a.cron().send("GET", "/api/due-work", nil) }()
	// waiting returns the transactions that wait for the lock.
	waiting := func() string {
		return scan[string](t, a.metadata, `SELECT coalesce(string_agg(pid || ' ' || xact_start, ', ' ORDER BY pid), '') FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND query ~ '(alerts|reports) WHERE schedule_id = .* FOR UPDATE'`)
	}
	var first string
	a.await("the call to wait for both locks", func() bool {
		first = waiting()
		return strings.Contains(first, ", ")
	})
	var got *answer
	a.await("the call to try again", func() bool {
		select {
		case done := <-answered: // It gave up.
			got = &done
			return true
		default:
		}
		now := strings.Split(waiting(), ", ")
		return len(now) == 2 && !strings.Contains(first, now[0]) && !strings.Contains(first, now[1])
	})
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got == nil {
		done := <-answered
		got = &done
	}
	if done := got.want(http.StatusOK).decode(); done["succeeded"] != 2.0 || done["messages_sent"] != 4.0 {
		t.Errorf("the answer is %v", done)
	}
	if got := a.admin.checks(alert); len(got) != 1 || got[0] != "triggered 1 told" {
		t.Errorf("the checks are %q", got)
	}
	if runs := a.admin.reportRuns(report); len(runs) != 1 || runs[0]["problem"] != nil {
		t.Errorf("the reports are %v", runs)
	}
	for _, address := range []string{"ada", "bob", "cleo", "dan"} {
		if got := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.deliveries WHERE status = 'sent' AND recipient = $1", address+"@example.com"); got != 1 {
			t.Errorf("%d messages to %s", got, address)
		}
	}
	if got := len(mail.Messages()); got != 4 {
		t.Errorf("%d messages", got)
	}
}

func TestACallDoesNotWaitForItsNote(t *testing.T) {
	t.Parallel()
	a := newAPI(t, byRoute(20*time.Second))
	a.admin.schedule(a.question(a.connection(), "SELECT 1 AS n"), object{"frequency": "interval", "interval_minutes": 60})
	a.makeDue()
	tx, err := a.metadata.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(t.Context(), "SELECT FROM plotgres.instance_settings FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	limited, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	response := a.cron().start(limited, "GET", "/api/due-work", nil)
	var done dueWorkDone
	if err := json.NewDecoder(response.Body).Decode(&done); err != nil || done.Succeeded != 1 {
		t.Errorf("%+v, %v", done, err)
	}
}

func TestACallRunsWhatWasDueWhenItCame(t *testing.T) {
	t.Parallel()
	a := newAPI(t, byRoute(20*time.Second))
	a.admin.schedule(a.question(a.connection(), "SELECT 1 AS n"), object{"frequency": "interval", "interval_minutes": 60})
	// The schedule becomes due while the call is noted.
	a.exec(`CREATE FUNCTION plotgres.become_due() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
		UPDATE plotgres.schedules SET next_run_at = clock_timestamp(), due_at = clock_timestamp(); RETURN NEW; END $$`)
	a.exec("CREATE TRIGGER due BEFORE UPDATE ON plotgres.instance_settings FOR EACH ROW EXECUTE FUNCTION plotgres.become_due()")
	if got := a.cron().send("GET", "/api/due-work", nil).want(http.StatusOK).decode(); got["succeeded"] != 0.0 || got["still_due"] != 1.0 {
		t.Errorf("the answer is %v", got)
	}
}

func TestAHostIsToldWhenAnAbandonedCallHasEnded(t *testing.T) {
	t.Parallel()
	a := newAPI(t, byRoute(60*time.Second))
	a.admin.schedule(a.question(a.connection(), "SELECT pg_sleep(50)::text AS n"), object{"frequency": "interval", "interval_minutes": 60})
	a.makeDue()
	calling, hangUp := context.WithCancel(t.Context())
	r, err := http.NewRequestWithContext(calling, http.MethodGet, a.url+"/api/due-work", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+cronSecret)
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		if response, err := ownClient.Do(r); err == nil {
			_ = response.Body.Close()
		}
	}()
	a.awaitActive(1)
	hangUp()
	<-gone
	a.modules.settle(t.Context())
	if a.runsOf("running") != 0 || a.runsOf("waiting") != 1 {
		t.Error("the host may stop the process, but the run is not given back")
	}
}

func TestACallHasRoomForItsLastMessage(t *testing.T) {
	t.Parallel()
	for _, limit := range []time.Duration{15 * time.Second, 50 * time.Second, 5 * time.Minute, time.Hour} {
		times := timesOf(limit)
		if times.beginJobs <= 0 || times.beginJobs >= times.endJobs || times.message < 3*time.Second {
			t.Errorf("%s: %+v", limit, times)
		}
		if end := times.beginMessages + times.message; end > limit-timeToRecord {
			t.Errorf("%s: a message can end after %s", limit, end)
		}
		// What a job makes at its very end still begins.
		if times.beginMessages <= times.endJobs {
			t.Errorf("%s: messages of the last job wait for the next call", limit)
		}
	}
}

func TestACallGivesBackWhatRunsWhenTheServerStops(t *testing.T) {
	t.Parallel()
	a := newAPI(t, byRoute(60*time.Second))
	a.admin.schedule(a.question(a.connection(), "SELECT pg_sleep(50)::text AS n"), object{"frequency": "interval", "interval_minutes": 60})
	a.makeDue()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		a.modules.background(ctx, ctx)
	}()
	answered := make(chan answer, 1)
	go func() { answered <- a.cron().send("GET", "/api/due-work", nil) }()
	a.awaitActive(1)
	stop()
	select {
	case got := <-answered:
		if got.status != http.StatusOK || got.decode()["interrupted"] != 1.0 {
			t.Errorf("the answer is %d %s", got.status, got.body)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the call goes on")
	}
	<-ended
	if losses := scan[int](t, a.metadata, "SELECT max(losses) FROM plotgres.schedules"); losses != 0 || a.runsOf("waiting") != 1 {
		t.Errorf("%d losses, and %d runs that go on", losses, a.runsOf("waiting"))
	}
}

func TestMessagesForPeopleDoNotWaitForACall(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	for name, mode := range map[string]config.DueWork{
		"route": {Mode: config.DueByRoute, Secret: config.NewSecret([]byte(cronSecret)), Time: 30 * time.Second},
		"off":   {Mode: config.DueNever},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAPI(t, withMail(mail), func(c *config.Config) { c.DueWork = mode })
			a.ownWork()
			before := len(mail.Messages())
			nobody := &person{a: a}
			nobody.send("POST", "/api/password-reset", object{"email": a.admin.email}).want(http.StatusNoContent)
			// What a host is told that would stop the process after the answer.
			waiting, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			a.modules.settle(waiting)
			if got := len(mail.Messages()) - before; got != 1 {
				t.Fatalf("%d messages when the work was over", got)
			}
			nobody.send("POST", "/api/password-reset", object{"email": "nobody@example.com"}).want(http.StatusNoContent)
			a.modules.settle(waiting)
			a.admin.send("POST", "/api/users", object{"name": "Bob", "email": "bob." + name + "@example.com", "role": "viewer", "invite": true})
			a.modules.settle(waiting)
			if waiting.Err() != nil {
				t.Error("it never ended")
			}
		})
	}
}

func TestNothingCanBeScheduledWhereNothingRuns(t *testing.T) {
	t.Parallel()
	a := newAPI(t, func(c *config.Config) { c.DueWork.Mode = config.DueInBackground })
	connection := a.connection()
	question := a.question(connection, "SELECT 1 AS n")
	a.admin.schedule(question, daily)
	alert := a.admin.alert(question, returnsRows)
	a.admin.send("POST", "/api/alerts/"+alert+"/pause", nil).want(http.StatusNoContent)

	off := *a
	off.config.DueWork.Mode = config.DueNever
	off.serve()
	admin := a.admin.at(&off)
	const code = "due_work_off"
	admin.send("PUT", "/api/questions/"+question+"/schedule", with(daily, "time", "08:00")).wantError(http.StatusUnprocessableEntity, code)
	admin.send("PUT", "/api/questions/"+off.question(connection, "SELECT 2 AS n")+"/schedule", daily).wantError(http.StatusUnprocessableEntity, code)
	admin.send("POST", "/api/questions/"+question+"/alerts", with(returnsRows, "name", "Another")).wantError(http.StatusUnprocessableEntity, code)
	admin.send("PUT", "/api/alerts/"+alert, with(returnsRows, "name", "Only another name")).wantError(http.StatusUnprocessableEntity, code)
	admin.send("POST", "/api/alerts/"+alert+"/resume", nil).wantError(http.StatusUnprocessableEntity, code)
	schedule := scan[string](t, a.metadata, "SELECT id::text FROM plotgres.schedules WHERE paused_at IS NOT NULL")
	admin.send("POST", "/api/schedules/"+schedule+"/resume", nil).wantError(http.StatusUnprocessableEntity, code)
	admin.send("PUT", "/api/schedules/"+schedule+"/owner", object{"owner_id": a.person("Bob", server.RoleEditor).id}).wantError(http.StatusUnprocessableEntity, code)
	schedules := admin.send("GET", "/api/schedules", nil).want(http.StatusOK).decode()
	if state := schedules["due_work"].(object); state["mode"] != "off" {
		t.Errorf("administrators see %v", state)
	}
	// What is there can go away.
	admin.send("DELETE", "/api/questions/"+question+"/schedule", nil).want(http.StatusNoContent)
	off.cron().send("GET", "/api/due-work", nil).wantError(http.StatusNotFound, "not_found")
}

// Where nothing runs by itself, the rights of database users are checked by a call, or at a start.
func TestRightsAreCheckedWhereNothingRunsByItself(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*config.Config){
		"route": byRoute(30 * time.Second),
		"off":   func(c *config.Config) { c.DueWork.Mode = config.DueNever },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newAPI(t, change)
			a.execData("GRANT CREATE ON SCHEMA public TO " + a.reader)
			connection := a.connection()
			a.wantExcess(connection, "before", "unknown")
			a.ownWork()
			if name == "route" {
				a.cron().send("POST", "/api/due-work", object{}).want(http.StatusOK)
				a.wantExcess(connection, "after a call", "creates_objects")
			} else {
				a.await("the check at the start", func() bool { return a.excess(connection) == "creates_objects" })
			}
		})
	}
}
