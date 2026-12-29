//go:build integration

package main

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testslack"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

func alertWhen(condition object, changes ...any) object {
	return with(object{"name": "Stock", "condition": condition, "schedule": object{"frequency": "interval", "interval_minutes": 60},
		"repeat": object{"kind": "once"}, "include": object{"question": false, "condition": false, "value": false}, "destinations": []object{}}, changes...)
}

var (
	returnsRows = alertWhen(object{"kind": "rows"})
	above10     = object{"kind": "above", "column": "n", "upper": "10"}
)

func to(addresses ...string) []object {
	destinations := []object{}
	for _, address := range addresses {
		destinations = append(destinations, object{"channel": "email", "recipient": address})
	}
	return destinations
}

func (p *person) alert(question string, alert object) string {
	p.a.t.Helper()
	return p.send("POST", "/api/questions/"+question+"/alerts", alert).want(http.StatusCreated).id()
}

func (p *person) alertOf(id string) object {
	p.a.t.Helper()
	return p.send("GET", "/api/alerts/"+id, nil).want(http.StatusOK).decode()
}

// checks describes the history of an alert, oldest first: the state, the value, and what
// happened to the messages.
func (p *person) checks(id string) []string {
	p.a.t.Helper()
	var all []string
	for _, item := range p.send("GET", "/api/alerts/"+id+"/checks", nil).want(http.StatusOK).decode()["checks"].([]any) {
		check := item.(object)
		text := fmt.Sprint(check["state"])
		if check["value"] != nil {
			text += " " + check["value"].(string)
		}
		if check["notified"] == true {
			text += " told"
		}
		all = append(all, text)
	}
	slices.Reverse(all)
	return all
}

// check lets the next time of every schedule come, and waits until all of them ran. It returns
// what the last check of the alert found.
func (a *api) check(id string) object {
	a.t.Helper()
	a.runDue(func() bool {
		return scan[int](a.t, a.metadata, "SELECT count(*) FROM plotgres.schedules WHERE due_at < now() + interval '3 minutes'") == 0
	})
	last, _ := a.admin.alertOf(id)["last_check"].(object)
	return last
}

// runDue starts the jobs of this instance anew, which finds what is due at once, and stops them
// when a condition is true.
func (a *api) runDue(until func() bool) {
	a.t.Helper()
	a.exec("UPDATE plotgres.schedules SET next_run_at = now() - interval '1 second', due_at = now() - interval '1 second'")
	a.runJobs(until)
}

func (a *api) runJobs(until func() bool) {
	a.t.Helper()
	a.whileJobsRun(func() { a.await("the end of the jobs", until) })
}

// whileJobsRun runs what is due until f returns.
func (a *api) whileJobsRun(f func()) {
	a.t.Helper()
	ctx, stop := context.WithCancel(a.t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.modules.jobs.Work(ctx)
	}()
	defer func() {
		stop()
		<-done
	}()
	f()
}

// post sends messages until the test ends.
func (a *api) post() {
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.modules.outbox.Run(ctx)
	}()
	a.t.Cleanup(func() {
		stop()
		<-done
	})
}

// hourPasses moves what is known about an alert into the past.
func (a *api) hourPasses() {
	a.t.Helper()
	a.exec("UPDATE plotgres.alerts SET muted_until = muted_until - interval '1 hour'")
	a.exec("UPDATE plotgres.alert_destinations SET told_for = told_for - interval '1 hour'")
}

func (a *api) stock(n string) { a.execData("UPDATE counter SET n = " + n) }

func titles(mail *testsmtp.Server) (all []string) {
	for _, message := range mail.Messages() {
		_, title, _ := strings.Cut(strings.ReplaceAll(message.Content, "\r", ""), "\nSubject: ")
		title, _, _ = strings.Cut(title, "\n")
		all = append(all, strings.TrimSuffix(strings.TrimPrefix(message.To, "TO:<"), "@example.com>")+" "+title)
	}
	slices.Sort(all)
	return all
}

func (a *api) awaitMail(mail *testsmtp.Server, want ...string) {
	a.t.Helper()
	want = slices.Sorted(slices.Values(want))
	a.await(fmt.Sprintf("%d messages", len(want)), func() bool {
		return len(mail.Messages()) >= len(want) && scan[int](a.t, a.metadata, "SELECT count(*) FROM plotgres.deliveries WHERE status = 'waiting'") == 0
	})
	if got := titles(mail); !slices.Equal(got, want) {
		a.t.Errorf("messages = %q, want %q", got, want)
	}
}

func TestAlertIsToldOnceAndWhenItIsNormalAgain(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	a.post()
	sql, _ := a.counter()
	connection := a.connection()
	question := a.question(connection, sql)
	owner := a.person("Owner", server.RoleViewer)
	a.grant(connection, owner, access.View)
	id := owner.alert(question, alertWhen(above10, "destinations", to("bo@example.com", " Ada@Example.com ", "bo@example.com"),
		"include", object{"question": false, "condition": false, "value": true}))
	a.exec("DELETE FROM plotgres.sessions WHERE user_id = $1", owner.id) // It needs no session.

	if got := a.admin.alertOf(id); got["state"] != nil || got["last_check"] != nil || len(got["destinations"].([]any)) != 2 {
		t.Errorf("a new alert is %v", got)
	}
	a.check(id)
	a.stock("10.5")
	a.execData("ALTER TABLE counter ALTER n TYPE numeric; UPDATE counter SET n = 10.5")
	if last := a.check(id); last["state"] != "triggered" || last["value"] != "10.5" || last["notified"] != true {
		t.Errorf("the check is %v", last)
	}
	a.awaitMail(mail, "ada Alert: Stock", "bo Alert: Stock")
	content := readable(t, mail.Messages()[0])
	if !strings.Contains(content, "n: 10.5") || !strings.Contains(content, home.To("/questions/")+question) ||
		!strings.Contains(content, "This alert belongs to Owner") || strings.Contains(content, "above") || strings.Contains(content, "Question: ") {
		t.Errorf("the message is %s", content)
	}
	a.check(id)
	a.stock("1")
	a.check(id)
	sent := []string{"ada Alert: Stock", "bo Alert: Stock", "ada Back to normal: Stock", "bo Back to normal: Stock"}
	a.awaitMail(mail, sent...)
	a.stock("NULL")
	if last := a.check(id); last["state"] != "failed" || !strings.Contains(last["problem"].(string), "NULL") {
		t.Errorf("the check of NULL is %v", last)
	}
	sent = append(sent, "ada Alert could not be checked: Stock", "bo Alert could not be checked: Stock")
	a.awaitMail(mail, sent...)
	a.stock("2")
	a.check(id)
	a.awaitMail(mail, append(sent, "ada Alert is working again: Stock", "bo Alert is working again: Stock")...)
	want := []string{"normal 1", "triggered 10.5 told", "triggered 10.5", "normal 1 told", "failed told", "normal 2 told"}
	if got := a.admin.checks(id); !slices.Equal(got, want) {
		t.Errorf("the history is %q, want %q", got, want)
	}
	last := a.admin.send("GET", "/api/alerts/"+id+"/checks", nil).decode()["checks"].([]any)[0].(object)["messages"].([]any)
	if len(last) != 2 || last[0].(object)["recipient"] != "ada@example.com" || last[0].(object)["status"] != "sent" {
		t.Errorf("messages = %v", last)
	}
	// The values are encrypted, and the queries are those of a schedule.
	// In the bytes: as a text, one that cannot be printed has a number, which can look like a part of it.
	if scan[bool](t, a.metadata, "SELECT coalesce(bool_or(position('10.5'::bytea IN value) > 0), false) FROM plotgres.alert_checks") {
		t.Error("a value is stored as it is")
	}
	if got := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions WHERE scheduled AND user_id = $1", owner.id); got != len(want) {
		t.Errorf("%d queries of the owner", got)
	}
	// Those of an alert are not in what a person was sent.
	if about, _ := a.admin.deliveries("?user_id=" + owner.id); len(about) != 0 {
		t.Errorf("deliveries = %v", about)
	}
	if all, _ := a.admin.deliveries(""); len(all) != 8 || all[0]["kind"] != "alert" {
		t.Errorf("deliveries = %v", all)
	}
}

func TestAlertIsRepeated(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	sql, _ := a.counter()
	a.stock("11")
	question := a.question(a.connection(), sql)
	always := a.admin.alert(question, alertWhen(above10, "repeat", object{"kind": "every_check"}, "destinations", to("bo@example.com")))
	pausing := a.admin.alert(question, alertWhen(above10, "repeat", object{"kind": "after_pause", "pause_minutes": 120}, "destinations", to("bo@example.com")))
	for range 4 {
		a.hourPasses()
		a.check(always)
	}
	if got := a.admin.checks(always); !slices.Equal(got, slices.Repeat([]string{"triggered 11 told"}, 4)) {
		t.Errorf("at every check: %q", got)
	}
	if got := a.admin.checks(pausing); !slices.Equal(got, []string{"triggered 11 told", "triggered 11", "triggered 11 told", "triggered 11"}) {
		t.Errorf("after a pause: %q", got)
	}
}

// Muting keeps the checks going, and pausing does not.
func TestMuteAndPause(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	sql, _ := a.counter()
	a.stock("11")
	connection := a.connection()
	question := a.question(connection, sql)
	owner, heir := a.person("Owner", server.RoleEditor), a.person("Heir", server.RoleViewer)
	a.grant(connection, owner, access.View)
	a.grant(connection, heir, access.View)
	id := owner.alert(question, alertWhen(above10, "destinations", to("bo@example.com")))
	path := "/api/alerts/" + id
	mute := func(until any) answer { return owner.send("POST", path+"/mute", object{"until": until}) }
	mute(time.Now().Add(-time.Minute)).wantError(http.StatusUnprocessableEntity, "invalid_until")
	mute(time.Now().Add(400*24*time.Hour)).wantError(http.StatusUnprocessableEntity, "invalid_until")
	mute(time.Now().Add(30 * time.Minute)).want(http.StatusNoContent)
	if owner.alertOf(id)["muted_until"] == nil {
		t.Error("it is not muted")
	}
	a.check(id)
	a.hourPasses()
	a.check(id)
	if got, want := owner.checks(id), []string{"triggered 11", "triggered 11 told"}; !slices.Equal(got, want) {
		t.Errorf("the history is %q, want %q", got, want)
	}
	if owner.alertOf(id)["muted_until"] != nil {
		t.Error("it is still muted")
	}
	mute(time.Now().Add(time.Hour)).want(http.StatusNoContent)
	mute(nil).want(http.StatusNoContent)

	stands := func(reason any) {
		t.Helper()
		by := map[any]any{"The owner paused it.": "owner", "An administrator paused it.": "administrator"}
		paused, _ := owner.alertOf(id)["paused"].(object)
		if paused["reason"] != reason || paused["by"] != by[reason] {
			t.Errorf("paused = %v, want %v", paused, reason)
		}
	}
	owner.send("POST", path+"/pause", nil).want(http.StatusNoContent)
	stands("The owner paused it.")
	a.runDue(func() bool {
		time.Sleep(300 * time.Millisecond)
		return true
	})
	if got := len(owner.checks(id)); got != 2 {
		t.Errorf("%d checks of a paused alert", got)
	}
	// Saving does not start it again, and neither can the owner if an administrator paused it.
	owner.send("PUT", path, alertWhen(above10)).want(http.StatusOK)
	stands("The owner paused it.")
	owner.send("POST", path+"/resume", nil).want(http.StatusNoContent)
	stands(nil)
	owner.send("POST", path+"/pause", nil).want(http.StatusNoContent)
	a.admin.send("POST", "/api/schedules/"+id+"/pause", nil).want(http.StatusNoContent)
	stands("An administrator paused it.")
	owner.send("POST", path+"/resume", nil).wantError(http.StatusConflict, "paused_by_administrator")
	owner.send("POST", path+"/pause", nil).want(http.StatusNoContent)
	stands("An administrator paused it.")

	a.admin.send("PUT", "/api/schedules/"+id+"/owner", object{"owner_id": heir.id}).want(http.StatusNoContent)
	owner.send("GET", path, nil).wantError(http.StatusNotFound, "not_found")
	if got := heir.alertOf(id); got["paused"] != nil || got["owner"].(object)["name"] != "Heir" {
		t.Errorf("the alert of the new owner is %v", got)
	}
	a.admin.send("DELETE", path, nil).want(http.StatusNoContent)
	var events []string
	for _, event := range a.admin.events("?kind=alert") {
		events = append(events, event["actor"].(object)["name"].(string)+" "+event["action"].(string))
	}
	slices.Reverse(events)
	want := []string{"Owner alert_created", "Owner alert_muted", "Owner alert_muted", "Owner alert_unmuted", "Owner alert_paused", "Owner alert_changed",
		"Owner alert_resumed", "Owner alert_paused", "Admin alert_deleted"}
	if !slices.Equal(events, want) {
		t.Errorf("events = %q, want %q", events, want)
	}
}

func TestAlertsBelongToTheirOwner(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	question := a.question(connection, "SELECT 1 AS n")
	owner, other := a.person("Owner", server.RoleViewer), a.person("Other", server.RoleEditor)
	a.grant(connection, owner, access.View)
	a.grant(connection, other, access.SQL)
	id := owner.alert(question, returnsRows)
	path := "/api/alerts/" + id
	requests := []struct {
		method, path string
		body         any
		admin        int
	}{
		{"GET", path, nil, 200}, {"GET", path + "/checks", nil, 200}, {"PUT", path, returnsRows, 403}, {"POST", path + "/mute", object{"until": nil}, 403},
		{"POST", path + "/pause", nil, 403}, {"POST", path + "/resume", nil, 403}, {"DELETE", path, nil, 204},
	}
	for _, r := range requests {
		other.send(r.method, r.path, r.body).wantError(http.StatusNotFound, "not_found")
		if r.method != "DELETE" {
			a.admin.send(r.method, r.path, r.body).want(r.admin)
		}
	}
	count := func(who *person, path string) int {
		return len(who.send("GET", path, nil).want(http.StatusOK).decode()["alerts"].([]any))
	}
	for name, got := range map[string][2]int{
		"own": {count(owner, "/api/alerts"), 1}, "of others": {count(other, "/api/alerts"), 0}, "of an administrator": {count(a.admin, "/api/alerts"), 0},
		"all": {count(a.admin, "/api/alerts/all"), 1}, "on the question": {count(owner, "/api/questions/"+question+"/alerts"), 1},
		"on it for others": {count(other, "/api/questions/"+question+"/alerts"), 0}, "on it for administrators": {count(a.admin, "/api/questions/"+question+"/alerts"), 1},
	} {
		if got[0] != got[1] {
			t.Errorf("%s: %d alerts, want %d", name, got[0], got[1])
		}
	}
	a.check(id)
	// Without the access, the owner still has the alert, but not what it is about.
	a.grant(connection, owner, access.None)
	got := owner.alertOf(id)
	if last := got["last_check"].(object); got["question"] != nil || last["value"] != nil || last["state"] != "triggered" {
		t.Errorf("without access: %v", got)
	}
	if got := owner.checks(id); !slices.Equal(got, []string{"triggered"}) {
		t.Errorf("without access the history is %q", got)
	}
	owner.send("PUT", path, returnsRows).wantError(http.StatusNotFound, "not_found")
	a.admin.send("DELETE", path, nil).want(http.StatusNoContent)
	if left := scan[int](t, a.metadata, "SELECT (SELECT count(*) FROM plotgres.schedules) + (SELECT count(*) FROM plotgres.alert_checks)"); left != 0 {
		t.Errorf("%d rows are left", left)
	}
}

// Nothing is told for an owner who may not see it any more, also not what waits already.
func TestAlertEndsWithTheAccess(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{Answers: map[string]string{"MAIL": "451 later"}}).Start(t)
	a := newAPI(t, withMail(mail))
	a.post()
	connection := a.connection()
	question := a.question(connection, "SELECT 1 AS n")
	owner := a.person("Owner", server.RoleEditor)
	a.grant(connection, owner, access.View)
	id := owner.alert(question, alertWhen(object{"kind": "rows"}, "repeat", object{"kind": "every_check"}, "destinations", to("bo@example.com")))
	a.check(id)
	waiting := func(status string) int {
		return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.deliveries WHERE status = $1 AND NOT sending AND attempts > 0", status)
	}
	a.await("a failed attempt", func() bool { return waiting("waiting") == 1 })
	// A new password cancels only what is about the account.
	a.admin.send("POST", "/api/users/"+owner.id+"/password-link", object{"has_password": true}).want(http.StatusCreated)
	if waiting("waiting") != 1 {
		t.Error("a new password cancelled the message of an alert")
	}
	a.grant(connection, owner, access.None)
	if last := a.check(id); last["state"] != "failed" || last["notified"] != false || last["problem"] != "The owner of the alert has no access to the question any more." {
		t.Errorf("the check is %v", last)
	}
	a.exec("UPDATE plotgres.deliveries SET next_attempt_at = now()")
	a.modules.outbox.Wake(delivery.Email)
	a.await("the end of the message", func() bool { return waiting("cancelled") == 1 })

	a.exec("UPDATE plotgres.users SET active = false WHERE id = $1", owner.id)
	ran := a.executions()
	a.runDue(func() bool {
		time.Sleep(300 * time.Millisecond)
		return true
	})
	if a.executions() != ran {
		t.Error("it is checked for someone who was deactivated")
	}
}

// A message that waits says nothing any more if a later one follows, or if nobody wants it.
func TestWaitingMessagesOfAlerts(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{Answers: map[string]string{"MAIL": "451 later"}}).Start(t)
	a := newAPI(t, withMail(mail))
	a.post()
	question := a.question(a.connection(), "SELECT 1 AS n")
	for name, change := range map[string]func(id string, alert object){
		"later": func(id string, _ object) { a.check(id) },
		"muted": func(id string, _ object) {
			a.admin.send("POST", "/api/alerts/"+id+"/mute", object{"until": time.Now().Add(time.Hour)}).want(204)
		},
		"paused": func(id string, _ object) { a.admin.send("POST", "/api/alerts/"+id+"/pause", nil).want(204) },
		"removed": func(id string, alert object) {
			a.admin.send("PUT", "/api/alerts/"+id, with(alert, "destinations", to("ada@example.com"))).want(200)
		},
		"condition": func(id string, alert object) {
			a.admin.send("PUT", "/api/alerts/"+id, with(alert, "condition", object{"kind": "no_rows"})).want(200)
		},
		"deleted": func(id string, _ object) { a.admin.send("DELETE", "/api/alerts/"+id, nil).want(204) },
		"nothing": func(string, object) {},
	} {
		alert := alertWhen(object{"kind": "rows"}, "repeat", object{"kind": "every_check"}, "destinations", to("bo@example.com"))
		id := a.admin.alert(question, alert)
		a.check(id)
		first := scan[string](t, a.metadata, "SELECT id::text FROM plotgres.deliveries ORDER BY created_at DESC LIMIT 1")
		status := func() string {
			return scan[string](t, a.metadata, "SELECT status || ' ' || sending || ' ' || (attempts > 0) FROM plotgres.deliveries WHERE id = $1", first)
		}
		a.await("a failed attempt", func() bool { return status() == "waiting false true" })
		change(id, alert)
		a.exec("UPDATE plotgres.deliveries SET next_attempt_at = now(), attempts = 0, error = NULL WHERE id = $1", first)
		a.modules.outbox.Wake(delivery.Email)
		want := "cancelled false true"
		if name == "nothing" {
			want = "waiting false true"
		}
		a.await(name+": the next attempt", func() bool { return status() == want })
		a.exec("DELETE FROM plotgres.schedules")
	}
}

// Who was never told is told when the mute or the pause ends, and does not hear that all is
// normal again without it.
func TestMessagesThatWereCancelledAreToldLater(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{Answers: map[string]string{"MAIL": "451 later"}}).Start(t)
	a := newAPI(t, withMail(mail))
	a.post()
	sql, _ := a.counter()
	question := a.question(a.connection(), sql)
	for how, end := range map[string][2]func(path, id string){
		"mute": {
			func(path, _ string) {
				a.admin.send("POST", path+"/mute", object{"until": time.Now().Add(time.Hour)}).want(204)
			},
			func(path, _ string) { a.admin.send("POST", path+"/mute", object{"until": nil}).want(204) },
		},
		"pause": {
			func(_, id string) { a.admin.send("POST", "/api/schedules/"+id+"/pause", nil).want(204) },
			func(_, id string) { a.admin.send("POST", "/api/schedules/"+id+"/resume", nil).want(204) },
		},
	} {
		for n, want := range map[string]string{"11": "triggered 11 told", "1": "normal 1"} {
			a.stock("11")
			id := a.admin.alert(question, alertWhen(above10, "destinations", to("bo@example.com")))
			a.check(id)
			cancelled := func() bool {
				return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.deliveries WHERE status = 'cancelled'") == 1
			}
			a.await("a failed attempt", func() bool {
				return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.deliveries WHERE attempts > 0 AND NOT sending") == 1
			})
			end[0]("/api/alerts/"+id, id)
			a.exec("UPDATE plotgres.deliveries SET next_attempt_at = now()")
			a.modules.outbox.Wake(delivery.Email)
			a.await("the end of the message", cancelled)
			end[1]("/api/alerts/"+id, id)
			a.stock(n)
			a.check(id)
			if got := a.admin.checks(id); !slices.Equal(got, []string{"triggered 11 told", want}) {
				t.Errorf("%s, then %s: %q", how, n, got)
			}
			a.exec("DELETE FROM plotgres.schedules")
			a.exec("DELETE FROM plotgres.deliveries")
		}
	}
}

func TestAlertWhenAQuestionFails(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData(`CREATE FUNCTION fail(code text) RETURNS int LANGUAGE plpgsql AS $$ BEGIN
		IF code <> '' THEN RAISE EXCEPTION 'secret' USING ERRCODE = code; END IF; RETURN 1; END $$;
		CREATE TABLE outcome AS SELECT 'P0001' AS code; GRANT SELECT ON outcome TO ` + a.reader)
	question := a.question(a.connection(), "SELECT fail(code) AS n FROM outcome")
	fails, number := a.admin.alert(question, alertWhen(object{"kind": "failure"})), a.admin.alert(question, alertWhen(above10))
	recorded := func() int { return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.alert_checks") }
	a.check(fails)
	for id, state := range map[string]string{fails: "triggered", number: "failed"} {
		if last := a.admin.alertOf(id)["last_check"].(object); last["state"] != state || !strings.HasPrefix(last["problem"].(string), "The query failed.") || strings.Contains(last["problem"].(string), "P0001") || strings.Contains(last["problem"].(string), "secret") {
			t.Errorf("the check is %v, want %s", last, state)
		}
	}
	a.execData("UPDATE outcome SET code = ''")
	if last := a.check(fails); last["state"] != "normal" || last["problem"] != nil {
		t.Errorf("the check is %v", last)
	}

	// What can pass is tried again first, and counts only when no attempt is left.
	a.admin.send("DELETE", "/api/alerts/"+number, nil).want(http.StatusNoContent)
	before := recorded()
	a.execData("UPDATE outcome SET code = '40001'")
	open := func() string {
		return scan[string](t, a.metadata, "SELECT coalesce(max(status || ' ' || failures), '') FROM plotgres.schedule_runs WHERE ended_at IS NULL")
	}
	a.runDue(func() bool { return open() == "waiting 1" })
	if recorded() != before || a.admin.alertOf(fails)["state"] != "normal" {
		t.Error("the first attempt counts already")
	}
	a.exec("UPDATE plotgres.schedule_runs SET failures = 4 WHERE ended_at IS NULL")
	a.exec("UPDATE plotgres.schedules SET due_at = now()")
	a.runJobs(func() bool { return open() == "" })
	if recorded() != before+1 || a.admin.alertOf(fails)["state"] != "triggered" {
		t.Error("the last attempt does not count")
	}
}

// One regular time is one check and one message, whoever runs it and how often.
func TestAlertsWithSeveralInstances(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	question := a.question(a.connection(), "SELECT 1 AS n")
	id := a.admin.alert(question, alertWhen(object{"kind": "rows"}, "repeat", object{"kind": "every_check"}, "destinations", to("bo@example.com")))
	b, c := a.another(), a.another()
	a.exec("UPDATE plotgres.schedules SET next_run_at = now() - interval '1 second', due_at = now() - interval '1 second'")
	b.work()
	c.work()
	a.awaitMail(mail, "bo Alert: Stock")
	// The check was recorded, and then its instance disappeared before the outcome of the run was.
	a.await("the outcome", func() bool {
		return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.schedule_runs WHERE status = 'succeeded'") == 1
	})
	a.exec("UPDATE plotgres.schedule_runs SET status = 'running', ended_at = NULL")
	a.exec("UPDATE plotgres.schedules SET due_at = now()")
	a.runJobs(func() bool {
		return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.schedule_runs WHERE status = 'succeeded' AND claims = 2") == 1
	})
	if got := a.admin.checks(id); !slices.Equal(got, []string{"triggered 1 told"}) {
		t.Errorf("the history is %q", got)
	}
	a.awaitMail(mail, "bo Alert: Stock")
}

func TestTryACondition(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.work() // Which ends queries whose access ended.
	connection := a.connection()
	question := a.question(connection, "SELECT 5 AS n, 'five' AS word")
	a.admin.schedule(question, daily) // What is tried does not become its stored result.
	broken := a.question(connection, "SELECT 1/0 AS n")
	viewer := a.person("Viewer", server.RoleViewer)
	a.grant(connection, viewer, access.View)
	try := func(question string, condition object) answer {
		return viewer.send("POST", "/api/questions/"+question+"/alerts/test", object{"condition": condition})
	}
	for _, test := range []struct {
		question     string
		condition    object
		state, value any
	}{
		{question, above10, "normal", "5"},
		{question, object{"kind": "below", "column": "n", "lower": "5.01"}, "triggered", "5"},
		{question, object{"kind": "outside", "column": "n", "lower": "6", "upper": "7"}, "triggered", "5"},
		{question, object{"kind": "above", "column": "word", "upper": "1"}, "failed", nil},
		{question, object{"kind": "rows"}, "triggered", "1"},
		{question, object{"kind": "failure"}, "normal", nil},
		{broken, object{"kind": "failure"}, "triggered", nil},
		{broken, object{"kind": "no_rows"}, "failed", nil},
	} {
		got := try(test.question, test.condition).want(http.StatusOK).decode()
		if columns := got["columns"].([]any); len(columns) != map[string]int{question: 2, broken: 0}[test.question] || len(columns) > 0 && columns[0] != "n" {
			t.Errorf("%v: the columns are %v", test.condition, columns)
		}
		if got["state"] != test.state || got["value"] != test.value || (got["problem"] != nil) != (test.state == "failed" || test.question == broken) {
			t.Errorf("%v gives %v", test.condition, got)
		}
	}
	try(question, object{"kind": "above", "column": "n"}).wantError(http.StatusUnprocessableEntity, "invalid_bound")
	if got := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions WHERE user_id = $1 AND NOT scheduled", viewer.id); got != 8 {
		t.Errorf("%d queries are in the history", got)
	}
	if got := scan[int](t, a.metadata, "SELECT (SELECT count(*) FROM plotgres.alert_checks) + (SELECT count(*) FROM plotgres.alerts) + (SELECT count(*) FROM plotgres.question_results)"); got != 0 {
		t.Errorf("%d rows were stored", got)
	}

	// It ends with the access, as every query.
	slow := a.question(connection, endless)
	done := make(chan answer, 1)
	go func() { done <- try(slow, object{"kind": "rows"}) }()
	a.awaitActive(1)
	a.grant(connection, viewer, access.None)
	(<-done).wantError(http.StatusNotFound, "not_found")
	a.awaitActive(0)
}

func TestAlertsThatAreRefused(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail), func(c *config.Config) { c.AlertsPerUser = 2 })
	question := a.question(a.connection(), "SELECT 1 AS n")
	path := "/api/questions/" + question + "/alerts"
	for code, change := range map[string][]any{
		"invalid_name":             {"name", " "},
		"invalid_condition":        {"condition", object{"kind": "x"}},
		"invalid_interval_minutes": {"schedule", object{"frequency": "interval", "interval_minutes": 4}},
		"invalid_time":             {"schedule", object{"frequency": "daily", "time": "25:00", "time_zone": "UTC"}},
		"invalid_repeat":           {"repeat", object{"kind": "once", "pause_minutes": 5}},
		"invalid_pause_minutes":    {"repeat", object{"kind": "after_pause"}},
		"invalid_recipient":        {"destinations", to("Bo <bo@example.com>")},
		"recipient_not_allowed":    {"destinations", to("bo@elsewhere.example")},
		"invalid_channel":          {"destinations", []object{{"channel": "pigeon", "recipient": "bo"}}},
		"too_many_destinations":    {"destinations", to("1@example.com", "2@example.com", "3@example.com", "4@example.com", "5@example.com", "6@example.com", "7@example.com", "8@example.com", "9@example.com", "10@example.com", "11@example.com")},
	} {
		a.admin.send("POST", path, with(returnsRows, change...)).wantError(http.StatusUnprocessableEntity, code)
	}
	first := a.admin.alert(question, returnsRows)
	a.admin.alert(question, returnsRows)
	a.admin.send("POST", path, returnsRows).wantError(http.StatusConflict, "too_many_alerts")
	a.admin.send("PUT", "/api/alerts/"+first, with(returnsRows, "name", "Other")).want(http.StatusOK)

	identity := a.question(a.connection("expose_user_identity", true), "SELECT 1 AS n")
	needs := a.question(a.connection(), "SELECT {{p}}", "parameters", []object{{"name": "p", "label": "", "type": "text", "required": true}})
	owner := a.person("Owner", server.RoleAdministrator)
	for code, question := range map[string]string{"alert_identity": identity, "alert_needs_defaults": needs} {
		path := "/api/questions/" + question + "/alerts"
		owner.send("POST", path, returnsRows).wantError(http.StatusUnprocessableEntity, code)
		owner.send("POST", path+"/test", object{"condition": object{"kind": "rows"}}).wantError(http.StatusUnprocessableEntity, code)
		if got := owner.send("GET", path, nil).want(http.StatusOK).decode(); got["refusal"] == nil {
			t.Errorf("%s: no refusal", code)
		}
	}
}

// What an administrator forbids to store is neither stored nor sent, and what is there goes.
func TestAlertsWithoutStoredValues(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	question := a.question(connection, "SELECT 20 AS n")
	id := a.admin.alert(question, alertWhen(above10, "include", object{"question": true, "condition": true, "value": true}))
	a.check(id)
	a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "forbid_stored_results", true)).want(http.StatusOK)
	a.check(id)
	if got := a.admin.checks(id); !slices.Equal(got, []string{"triggered", "triggered"}) {
		t.Errorf("the history is %q", got)
	}
	if got := scan[int](t, a.metadata, "SELECT count(value) FROM plotgres.alert_checks"); got != 0 {
		t.Errorf("%d values are stored", got)
	}
	a.admin.send("POST", "/api/questions/"+question+"/alerts", alertWhen(above10, "include", object{"value": true})).
		wantError(http.StatusUnprocessableEntity, "alert_value_forbidden")

	// If the connection changes later, the alert says so and does not compare other rows.
	a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "expose_user_identity", true)).want(http.StatusOK)
	if last := a.check(id); last["state"] != "failed" || !strings.Contains(last["problem"].(string), "who runs a query") {
		t.Errorf("the check is %v", last)
	}
	a.admin.destroy("question", question)
	if left := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.schedules"); left != 0 {
		t.Errorf("%d schedules are left", left)
	}
}

// A new condition begins anew, and another name or time does not.
func TestChangeAnAlert(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	question := a.question(a.connection(), "SELECT 20 AS n")
	id := a.admin.alert(question, alertWhen(above10))
	a.check(id)
	next := a.admin.alertOf(id)["next_run_at"]
	changed := a.admin.send("PUT", "/api/alerts/"+id, alertWhen(object{"kind": "above", "column": "n", "upper": "10.00"}, "name", "Other")).want(http.StatusOK).decode()
	if changed["state"] != "triggered" || changed["name"] != "Other" || changed["next_run_at"] != next {
		t.Errorf("another name: %v", changed)
	}
	changed = a.admin.send("PUT", "/api/alerts/"+id, alertWhen(object{"kind": "above", "column": "n", "upper": "30"}, "schedule", daily)).want(http.StatusOK).decode()
	if changed["state"] != nil || changed["last_check"] != nil || changed["next_run_at"] == next || changed["schedule"].(object)["time"] != "07:00" {
		t.Errorf("another condition: %v", changed)
	}
	var fields []string
	for _, change := range a.admin.events("?kind=alert")[0]["changes"].([]any) {
		fields = append(fields, change.(object)["field"].(string))
	}
	if !slices.Equal(fields, []string{"name", "condition", "schedule"}) {
		t.Errorf("the event has %q", fields)
	}
	// Saving the same again is no event.
	events := len(a.admin.events("?kind=alert"))
	a.admin.send("PUT", "/api/alerts/"+id, alertWhen(object{"kind": "above", "column": "n", "upper": "30.0"}, "schedule", daily)).want(http.StatusOK)
	if got := len(a.admin.events("?kind=alert")); got != events {
		t.Errorf("%d new events without a change", got-events)
	}
	if last := a.check(id); last["state"] != "normal" {
		t.Errorf("the check is %v", last)
	}
	for range 60 {
		a.exec(`INSERT INTO plotgres.alert_checks (id, alert_id, connection_id, scheduled_for, checked_at, state, notified)
			SELECT gen_random_uuid(), $1, (SELECT id FROM plotgres.connections), now(), now() - interval '1 day', 'normal', false`, id)
	}
	page := a.admin.send("GET", "/api/alerts/"+id+"/checks", nil).want(http.StatusOK).decode()
	rest := a.admin.send("GET", "/api/alerts/"+id+"/checks?before="+page["next_before"].(string), nil).want(http.StatusOK).decode()
	if len(page["checks"].([]any)) != 50 || len(rest["checks"].([]any)) != 12 || rest["next_before"] != nil {
		t.Errorf("the pages have %d and %d checks", len(page["checks"].([]any)), len(rest["checks"].([]any)))
	}
}

// The oldest month comes first, as the builder sorts it. Alerts that exist go on reading it.
func TestAlertReadsTheLatestRow(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	a.post()
	a.createItems()
	connection := a.connection()
	question := a.admin.send("POST", "/api/questions", builtOn(connection, object{"source": items, "columns": []object{
		column("items", "made_at", "time_bucket", "month"), {"aggregate": "count"}}, "sorts": []object{{"column": 0}}})).want(http.StatusCreated).id()
	condition := object{"kind": "below", "column": "count", "lower": "3"} // Five in January, with those below, and two in May.
	include := object{"question": false, "condition": true, "value": true}
	id := a.admin.alert(question, alertWhen(condition, "include", include, "destinations", to("bo@example.com")))
	a.execData("INSERT INTO items SELECT 100 + n, 1, 'new', 1, '2026-01-20', '{}' FROM generate_series(1, 4) n")

	last := a.check(id)
	before := a.admin.alertOf(id)
	if last["state"] != "normal" || last["value"] != "5" || last["date"] != "Jan 2026" || before["oldest_by"] != "made_at_month" ||
		before["titles"].(object)["count"] != "Number of rows" || before["condition"].(object)["latest_by"] != nil {
		t.Errorf("the first row: %v in %v", last, before)
	}
	latest := with(condition, "latest_by", "made_at_month")
	found := a.admin.send("POST", "/api/questions/"+question+"/alerts/test", object{"condition": latest}).want(http.StatusOK).decode()
	if found["state"] != "triggered" || found["value"] != "2" || found["date"] != "May 2026" || found["oldest_by"] != "made_at_month" {
		t.Errorf("a try: %v", found)
	}
	if field := found["fields"].([]any)[0].(object); field["title"] != "Month of made at" || field["period"] != "month" || field["type"] != "timestamp with time zone" {
		t.Errorf("the first field is %v", field)
	}
	changed := a.admin.send("PUT", "/api/alerts/"+id, alertWhen(latest, "include", include, "destinations", to("bo@example.com"))).want(http.StatusOK).decode()
	if changed["state"] != nil || changed["oldest_by"] != nil {
		t.Errorf("after the change: %v", changed)
	}
	if last := a.check(id); last["state"] != "triggered" || last["value"] != "2" || last["date"] != "May 2026" {
		t.Errorf("the latest row: %v", last)
	}
	a.awaitMail(mail, "bo Alert: Stock")
	if content := strings.ReplaceAll(mail.Messages()[0].Content, "=\r\n", ""); !strings.Contains(content, "Number of rows: 2 on May 2026") ||
		!strings.Contains(content, "Number of rows is below 3 in the latest row by Month of made at") {
		t.Errorf("the message is %s", content)
	}
	if scan[bool](t, a.metadata, "SELECT coalesce(bool_or(position('2026'::bytea IN row_date) > 0), false) FROM plotgres.alert_checks") {
		t.Error("a date is stored as it is")
	}
	a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "forbid_stored_results", true)).want(http.StatusOK)
	if got := scan[int](t, a.metadata, "SELECT count(value) + count(row_date) FROM plotgres.alert_checks"); got != 0 {
		t.Errorf("%d values and dates are left", got)
	}
	a.admin.send("POST", "/api/questions/"+question+"/alerts", alertWhen(object{"kind": "rows", "latest_by": "made_at_month"})).
		wantError(http.StatusUnprocessableEntity, "invalid_condition")
}

func TestAlertsGoToSlack(t *testing.T) {
	t.Parallel()
	fake := new(testslack.Server).Start(t)
	a := newAPI(t, withPublicAddress)
	a.useSlack(fake)
	a.post()
	question := a.question(a.connection(), "SELECT 20 AS n")
	toSlack := func(channel string) object {
		return alertWhen(above10, "include", object{"value": true}, "destinations", []object{{"channel": "slack", "recipient": channel}})
	}
	path := "/api/questions/" + question + "/alerts"
	a.admin.send("POST", path, toSlack("#sales")).wantError(http.StatusUnprocessableEntity, "channel_not_allowed")
	a.admin.send("PUT", "/api/slack", viaToken()).want(http.StatusOK)
	a.admin.send("POST", path, toSlack("#other")).wantError(http.StatusUnprocessableEntity, "channel_not_allowed")
	id := a.admin.alert(question, toSlack("#sales"))
	a.check(id)
	a.await("a message", func() bool { return len(fake.Requests()) == 1 })
	if got := fake.Requests()[0]; got.Message["channel"] != "#sales" || !strings.Contains(got.Body, "Alert: Stock") || !strings.Contains(got.Body, "20") {
		t.Errorf("the message is %s", got.Body)
	}
}
