//go:build integration

package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

// during does something while the query of the next check runs. The query must read counter.
func (a *api) during(id string, act func()) object {
	a.t.Helper()
	blocking, err := connect(a.t, a.data.Config().ConnString()).Begin(a.t.Context())
	if err == nil {
		_, err = blocking.Exec(a.t.Context(), "LOCK TABLE counter")
	}
	if err != nil {
		a.t.Fatal(err)
	}
	acted := false
	checks := func() int {
		return scan[int](a.t, a.metadata, "SELECT count(*) FROM plotgres.alert_checks WHERE alert_id = $1", id)
	}
	before := checks()
	a.runDue(func() bool {
		if !acted && scan[int](a.t, a.data, "SELECT count(*) FROM pg_stat_activity WHERE usename = $1 AND wait_event_type = 'Lock'", a.reader) == 1 {
			acted = true
			act()
			if err := blocking.Rollback(a.t.Context()); err != nil {
				a.t.Fatal(err)
			}
		}
		return acted && checks() == before+1
	})
	last, _ := a.admin.alertOf(id)["last_check"].(object)
	return last
}

// recipients returns the recipients for whom there is a message, whatever became of it.
func (a *api) recipients() string {
	a.t.Helper()
	return scan[string](a.t, a.metadata, "SELECT coalesce(string_agg(split_part(recipient, '@', 1), ' ' ORDER BY created_at, recipient), '') FROM plotgres.deliveries WHERE kind = 'alert'")
}

// A value follows the rules of the connection that it came from, also after the question moved.
func TestValuesKeepTheRulesOfTheirConnection(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{Answers: map[string]string{"MAIL": "451 later"}}).Start(t)
	a := newAPI(t, withMail(mail))
	a.post()
	const sql = "SELECT 20 AS n"
	old, present := a.connection(), a.connection("name", "Other")
	question := a.question(old, sql)
	owner := a.person("Owner", server.RoleViewer)
	a.grant(old, owner, access.View)
	a.grant(present, owner, access.View)
	id := owner.alert(question, alertWhen(above10, "include", object{"value": true}, "destinations", to("bo@example.com")))
	a.check(id)
	a.await("a failed attempt", func() bool {
		return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.deliveries WHERE attempts = 1 AND NOT sending") == 1
	})
	move := func(connection string, version int) {
		t.Helper()
		a.admin.send("PUT", "/api/questions/"+question, questionOn(connection, sql, "version", version)).want(http.StatusOK)
	}
	move(present, 1)
	shown := func(want string) {
		t.Helper()
		if got := owner.checks(id); !slices.Equal(got, []string{want}) {
			t.Errorf("the history is %q, want %q", got, want)
		}
		if last := owner.alertOf(id)["last_check"].(object); (last["value"] != nil) != strings.Contains(want, "20") {
			t.Errorf("the last check is %v, want %q", last, want)
		}
	}
	shown("triggered 20 told")

	a.grant(old, owner, access.None)
	shown("triggered told")
	a.exec("UPDATE plotgres.deliveries SET next_attempt_at = now()")
	a.modules.outbox.Wake(delivery.Email)
	a.await("the end of the message", func() bool {
		return scan[string](t, a.metadata, "SELECT status FROM plotgres.deliveries") == "cancelled"
	})

	a.grant(old, owner, access.View)
	shown("triggered 20 told")
	values := func(want int) {
		t.Helper()
		if got := scan[int](t, a.metadata, "SELECT count(value) FROM plotgres.alert_checks"); got != want {
			t.Errorf("%d values are stored, want %d", got, want)
		}
	}
	a.exec("UPDATE plotgres.connections SET forbid_stored_results = true WHERE id = $1", old)
	shown("triggered told")
	a.exec("UPDATE plotgres.connections SET forbid_stored_results = false WHERE id = $1", old)
	values(1)
	a.admin.send("PUT", "/api/connections/"+old, with(a.settings, "forbid_stored_results", true)).want(http.StatusOK)
	values(0)

	// So do values of a question that moves to where nothing may be stored.
	a.check(id)
	values(1)
	move(a.connection("name", "Third", "forbid_stored_results", true), 2)
	values(0)
	// The history of a connection goes with it.
	a.admin.send("DELETE", "/api/connections/"+old, nil).want(http.StatusNoContent)
	if got := len(owner.checks(id)); got != 1 {
		t.Errorf("%d checks are left, want that of the other connection", got)
	}
}

// The frequency decides whether a day can have 23 hours.
func TestPauseOfADay(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	question := a.question(a.connection(), "SELECT 20 AS n")
	pausing := alertWhen(above10, "repeat", object{"kind": "after_pause", "pause_minutes": 1440}, "destinations", to("bo@example.com"))
	everyHour, everyDay := a.admin.alert(question, pausing), a.admin.alert(question, with(pausing, "schedule", daily))
	a.check(everyHour)
	a.exec("UPDATE plotgres.alert_destinations SET told_for = told_for - interval '23 hours'")
	a.check(everyHour)
	if got, want := a.admin.checks(everyHour), []string{"triggered 20 told", "triggered 20"}; !slices.Equal(got, want) {
		t.Errorf("every hour: %q, want %q", got, want)
	}
	if got, want := a.admin.checks(everyDay), []string{"triggered 20 told", "triggered 20 told"}; !slices.Equal(got, want) {
		t.Errorf("every day: %q, want %q", got, want)
	}
}

// Only an error of the database is a question that fails. For everything else nobody knows.
func TestWhatIsAQuestionThatFails(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection("statement_timeout_seconds", 1)
	needs := object{"name": "p", "label": "", "type": "text", "required": true, "default_value": "x"}
	for sql, want := range map[string]string{
		"SELECT 1/0":                "triggered",
		"SELECT pg_sleep(30)":       "triggered",
		"COPY (SELECT 1) TO STDOUT": "failed",
		"SELECT {{p}}":              "failed",
	} {
		var changes []any
		if strings.Contains(sql, "{{") {
			changes = []any{"parameters", []object{needs}}
		}
		question := a.question(connection, sql, changes...)
		id := a.admin.alert(question, alertWhen(object{"kind": "failure"}))
		if changes != nil {
			a.admin.send("PUT", "/api/questions/"+question,
				questionOn(connection, sql, "version", 1, "parameters", []object{with(needs, "default_value", nil)})).want(http.StatusOK)
		}
		if last := a.check(id); last["state"] != want || last["problem"] == nil {
			t.Errorf("%s: the check is %v, want %s", sql, last, want)
		}
		a.exec("DELETE FROM plotgres.schedules")
	}
}

// Rows that depend on who asks are not told, also if that began while the query ran.
func TestIdentityIsTurnedOnDuringACheck(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	sql, _ := a.counter()
	id := a.admin.alert(a.question(a.connection(), sql), alertWhen(object{"kind": "rows"}))
	last := a.during(id, func() { a.exec("UPDATE plotgres.connections SET expose_user_identity = true") })
	if last["state"] != "failed" || last["value"] != nil || !strings.Contains(last["problem"].(string), "who runs a query") {
		t.Errorf("the check is %v", last)
	}
}

// A message that is being written waits for whoever changes the alert, and then sees the change.
func TestMessageSeesAChangeForWhichItWaited(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	question := a.question(a.connection(), "SELECT 1 AS n")
	a.admin.alert(question, alertWhen(object{"kind": "rows"}, "destinations", to("bo@example.com")))
	id := scan[string](t, a.metadata, "SELECT schedule_id::text FROM plotgres.alerts")
	a.check(id)
	a.post()
	a.await("the first message", func() bool { return len(mail.Messages()) == 1 })
	for name, change := range map[string][2]string{
		"paused by an administrator": {"SELECT FROM plotgres.schedules FOR UPDATE", "UPDATE plotgres.schedules SET paused_at = now()"},
		"another recipient":          {"SELECT FROM plotgres.alerts FOR UPDATE", "DELETE FROM plotgres.alert_destinations"},
		"deactivated":                {"SELECT FROM plotgres.users FOR UPDATE", "UPDATE plotgres.users SET active = false"},
	} {
		tx, err := connectLike(t, a.metadata).Begin(t.Context())
		if err == nil {
			_, err = tx.Exec(t.Context(), change[0])
		}
		if err != nil {
			t.Fatal(err)
		}
		a.exec("UPDATE plotgres.deliveries SET status = 'waiting', finished_at = NULL, next_attempt_at = now()")
		a.modules.outbox.Wake(delivery.Email)
		a.await(name+": a message that waits", func() bool {
			return scan[int](t, a.metadata, "SELECT count(*) FROM pg_locks WHERE NOT granted AND database = (SELECT oid FROM pg_database WHERE datname = current_database()) OR NOT granted AND locktype = 'transactionid'") > 0
		})
		if _, err = tx.Exec(t.Context(), change[1]); err == nil {
			err = tx.Commit(t.Context())
		}
		if err != nil {
			t.Fatal(err)
		}
		a.await(name+": the end", func() bool { return scan[string](t, a.metadata, "SELECT status FROM plotgres.deliveries") != "waiting" })
		if got := scan[string](t, a.metadata, "SELECT status FROM plotgres.deliveries"); got != "cancelled" {
			t.Errorf("%s: the message is %s", name, got)
		}
		a.exec("UPDATE plotgres.schedules SET paused_at = NULL")
		a.exec("UPDATE plotgres.users SET active = true")
		a.exec("INSERT INTO plotgres.alert_destinations (alert_id, position, channel, recipient) VALUES ($1, 1, 'email', 'bo@example.com') ON CONFLICT DO NOTHING", id)
	}
}

// A message that failed for good told nothing, so there is another one, but only once a day.
func TestFailedMessagesAreToldAgain(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{Answers: map[string]string{"RCPT": "550 no such mailbox"}}).Start(t)
	a := newAPI(t, withMail(mail))
	a.post()
	question := a.question(a.connection(), "SELECT 20 AS n")
	failed := func(count int) {
		t.Helper()
		a.await("a message that failed", func() bool {
			return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.deliveries WHERE status = 'failed'") == count
		})
	}
	for _, repeat := range []string{"once", "every_check"} {
		id := a.admin.alert(question, alertWhen(above10, "repeat", object{"kind": repeat}, "destinations", to("bo@example.com")))
		a.check(id)
		failed(1)
		a.check(id)
		a.exec("UPDATE plotgres.alert_checks SET scheduled_for = scheduled_for - interval '1 day'")
		a.exec("UPDATE plotgres.alert_destinations SET told_for = told_for - interval '1 day'")
		a.check(id)
		failed(2)
		if got, want := a.admin.checks(id), []string{"triggered 20 told", "triggered 20", "triggered 20 told"}; !slices.Equal(got, want) {
			t.Errorf("%s: the history is %q, want %q", repeat, got, want)
		}
		a.exec("DELETE FROM plotgres.schedules")
		a.exec("DELETE FROM plotgres.deliveries")
	}
}

func TestNewRecipientsHearOfAnAlarm(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withMail((&testsmtp.Server{}).Start(t)))
	question := a.question(a.connection(), "SELECT 20 AS n")
	id := a.admin.alert(question, alertWhen(above10, "destinations", to("ada@example.com")))
	a.check(id)
	a.admin.send("PUT", "/api/alerts/"+id, alertWhen(above10, "destinations", to("bo@example.com", "ada@example.com"))).want(http.StatusOK)
	a.check(id)
	a.check(id)
	if got := a.recipients(); got != "ada bo" {
		t.Errorf("messages went to %q", got)
	}
	if got, want := a.admin.checks(id), []string{"triggered 20 told", "triggered 20 told", "triggered 20"}; !slices.Equal(got, want) {
		t.Errorf("the history is %q, want %q", got, want)
	}
}

// Who cancels the query of a check says nothing about the question.
func TestCancelledCheck(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withMail((&testsmtp.Server{}).Start(t)))
	sql, _ := a.counter()
	question := a.question(a.connection(), sql)
	id := a.admin.alert(question, alertWhen(above10, "repeat", object{"kind": "every_check"}, "destinations", to("bo@example.com")))
	a.check(id)
	since := a.admin.alertOf(id)["state_since"]
	inPlotgres := func() {
		running := scan[string](t, a.metadata, "SELECT id::text FROM plotgres.executions WHERE status = 'running'")
		a.admin.send("POST", "/api/executions/"+running+"/cancel", nil).want(http.StatusNoContent)
	}
	inPostgreSQL := func() {
		a.execData("SELECT pg_cancel_backend(pid) FROM pg_stat_activity WHERE usename = '" + a.reader + "' AND wait_event_type = 'Lock'")
	}
	for how, cancel := range map[string]func(){"in Plotgres": inPlotgres, "in PostgreSQL": inPostgreSQL} {
		last := a.during(id, func() {
			cancel()
			a.await("the end of the query", func() bool {
				return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions WHERE status = 'running'") == 0
			})
		})
		if last["state"] != "cancelled" || last["problem"] != "Someone cancelled the query." || last["notified"] != false {
			t.Errorf("%s: the check is %v", how, last)
		}
	}
	if got := a.admin.alertOf(id); got["state"] != "normal" || got["state_since"] != since {
		t.Errorf("the alert is %v since %v", got["state"], got["state_since"])
	}
	if got := a.recipients(); got != "" {
		t.Errorf("messages went to %q", got)
	}
}

// One person cannot fill the queue. What is dropped is told later, and the owner sees it.
func TestMessagesOfAPersonADay(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withMail((&testsmtp.Server{}).Start(t)))
	connection := a.connection()
	question := a.question(connection, "SELECT 20 AS n")
	owner, other := a.person("Owner", server.RoleViewer), a.person("Other", server.RoleViewer)
	a.grant(connection, owner, access.View)
	a.grant(connection, other, access.View)
	sent := func(count int, status string) {
		t.Helper()
		a.exec(`INSERT INTO plotgres.deliveries (channel, kind, user_id, subject_id, recipient, status, expires_at, finished_at)
			SELECT 'email', 'alert', $1, gen_random_uuid(), 'x@example.com', $2, now(), now() FROM generate_series(1, $3)`, owner.id, status, count)
	}
	sent(199, "sent")
	sent(50, "cancelled")
	id := owner.alert(question, alertWhen(above10, "destinations", to("ada@example.com", "bo@example.com", "cy@example.com")))
	theirs := other.alert(question, alertWhen(above10, "destinations", to("dee@example.com")))
	if last := a.check(id); last["notified"] != true || last["dropped"] != 2.0 {
		t.Errorf("the check is %v", last)
	}
	if last := a.check(id); last["notified"] != false || last["dropped"] != 2.0 {
		t.Errorf("the next check is %v", last)
	}
	if last := other.alertOf(theirs)["last_check"].(object); last["dropped"] != 0.0 {
		t.Errorf("the check of another person is %v", last)
	}
	if got := owner.send("GET", "/api/alerts/"+id+"/checks", nil).decode()["checks"].([]any)[0].(object); got["dropped"] != 2.0 {
		t.Errorf("the history has %v", got)
	}
	a.exec("UPDATE plotgres.deliveries SET created_at = created_at - interval '1 day' WHERE recipient = 'x@example.com'")
	if last := a.check(id); last["notified"] != true || last["dropped"] != 0.0 {
		t.Errorf("a day later the check is %v", last)
	}

	// Checks at the same time do not both take what is left.
	a.exec("DELETE FROM plotgres.schedules")
	a.exec("DELETE FROM plotgres.deliveries")
	sent(197, "sent")
	for range 4 {
		owner.alert(question, alertWhen(above10, "destinations", to("ada@example.com", "bo@example.com")))
	}
	a.runDue(func() bool { return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.alert_checks") == 4 })
	if got := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.deliveries"); got != 200 {
		t.Errorf("there are %d messages", got)
	}
	if got := scan[int](t, a.metadata, "SELECT sum(dropped)::int FROM plotgres.alert_checks"); got != 5 {
		t.Errorf("%d messages were dropped", got)
	}
}

// What a message calls the end of a failure depends on what its recipient heard before.
func TestAnswersAgainForEachRecipient(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	sql, _ := a.counter()
	id := a.admin.alert(a.question(a.connection(), sql), alertWhen(above10, "destinations", to("ada@example.com", "bo@example.com")))
	for _, n := range []string{"11", "1", "NULL", "1"} {
		a.stock(n)
		a.check(id)
		if n == "11" || n == "NULL" {
			a.exec("UPDATE plotgres.deliveries SET status = 'sent', finished_at = now() WHERE status = 'waiting'")
			continue
		}
		// Only Ada heard that all was normal after the alarm.
		if scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.alert_checks") == 2 {
			a.exec("UPDATE plotgres.deliveries SET status = 'sent', finished_at = now() WHERE status = 'waiting' AND recipient LIKE 'ada%'")
			a.exec("UPDATE plotgres.deliveries SET status = 'cancelled', finished_at = now() WHERE status = 'waiting'")
		}
	}
	a.post()
	a.awaitMail(mail, "ada Alert has answers again: Stock", "bo Back to normal: Stock")
}
