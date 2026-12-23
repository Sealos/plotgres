//go:build integration

package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
)

var daily = object{"frequency": "daily", "time": "07:00", "time_zone": "Europe/Rome"}

func (p *person) schedule(question string, schedule object) object {
	p.a.t.Helper()
	return p.send("PUT", "/api/questions/"+question+"/schedule", schedule).want(http.StatusOK).decode()
}

// see runs a question as the web app does when somebody opens it.
func (p *person) see(question string) result {
	p.a.t.Helper()
	return p.runAt("/api/questions/"+question+"/run", object{"stored": true})
}

// counter creates a table and SQL that returns how often it was read. Queries only read, so
// the test changes it.
func (a *api) counter() (sql string, next func()) {
	a.t.Helper()
	a.execData("CREATE TABLE counter AS SELECT 1 AS n; GRANT SELECT ON counter TO " + a.reader)
	return "SELECT n FROM counter", func() { a.execData("UPDATE counter SET n = n + 1") }
}

func (a *api) executions() int {
	a.t.Helper()
	return scan[int](a.t, a.metadata, "SELECT count(*) FROM plotgres.executions")
}

func (a *api) storedResults() int {
	a.t.Helper()
	return scan[int](a.t, a.metadata, "SELECT count(*) FROM plotgres.question_results")
}

// due lets the next time of every schedule come, which is after every result so far. A new
// instance sees it at once, and is returned.
func (a *api) due() *api {
	a.t.Helper()
	a.exec("UPDATE plotgres.question_results SET started_at = started_at - interval '1 hour'")
	a.exec("UPDATE plotgres.schedules SET next_run_at = now() - interval '1 second', due_at = now() - interval '1 second'")
	b := a.another()
	b.work()
	return b
}

func (a *api) awaitRun(question, status string) object {
	a.t.Helper()
	var last object
	a.await("a run that "+status, func() bool {
		last, _ = a.admin.send("GET", "/api/questions/"+question+"/schedule", nil).want(http.StatusOK).decode()["last_run"].(object)
		return last["status"] == status
	})
	return last
}

func TestStoredResultIsShownToEveryone(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	sql, next := a.counter()
	connection := a.connection()
	question := a.question(connection, sql+" WHERE n > {{least}}", "parameters",
		[]object{{"name": "least", "label": "Least", "type": "integer", "default_value": "0", "required": true}})
	viewer := a.person("Viewer", server.RoleViewer)
	a.grant(connection, viewer, access.View)

	if r := viewer.see(question); r.source["stored"] != nil || rowsOf(r) != "1" {
		t.Fatalf("without a schedule: %v %v", r.source, r.rows)
	}
	if got := a.storedResults(); got != 0 {
		t.Fatalf("%d results of a question without a schedule", got)
	}
	if got := viewer.send("GET", "/api/questions/"+question, nil).decode()["scheduled"]; got != false {
		t.Errorf("scheduled = %v", got)
	}
	a.admin.schedule(question, daily)
	if got := viewer.send("GET", "/api/questions/"+question, nil).decode()["scheduled"]; got != true {
		t.Errorf("scheduled = %v", got)
	}

	// The first one runs it and stores the answer for the others.
	first := viewer.see(question)
	if first.source["stored"] != nil || rowsOf(first) != "1" || first.id == "" {
		t.Fatalf("the first answer: %v %v", first.source, first.rows)
	}
	next()
	ran := a.executions()
	seen := a.admin.see(question)
	stored, _ := seen.source["stored"].(object)
	if stored == nil || stored["old"] != false || rowsOf(seen) != "1" || seen.id != "" || seen.states != nil || fmt.Sprint(seen.columns) != fmt.Sprint(first.columns) ||
		seen.last["row_count"] != 1.0 || seen.last["duration_ms"] != first.last["duration_ms"] {
		t.Fatalf("the stored answer: %v %v %v", seen.source, seen.rows, seen.last)
	}
	if at, err := time.Parse(time.RFC3339Nano, stored["at"].(string)); err != nil || time.Since(at) > time.Minute || time.Since(at) < 0 {
		t.Errorf("at = %v, %v", stored["at"], err)
	}
	card := a.dashboard(cardFor(question))
	cardPath := "/api/dashboards/" + card["id"].(string) + "/cards/" + cardsOf(card)[0]["id"].(string) + "/run"
	if r := viewer.runAt(cardPath, object{"stored": true}); r.source["stored"] == nil || rowsOf(r) != "1" {
		t.Errorf("the card: %v %v", r.source, r.rows)
	}
	if got := a.executions(); got != ran {
		t.Errorf("%d queries ran for stored results", got-ran)
	}

	path := "/api/questions/" + question
	// Other values run. The default ones written out are the same as none.
	if r := viewer.runAt(path+"/run", object{"stored": true, "values": object{"least": "1"}}); r.source["stored"] != nil || rowsOf(r) != "2" {
		t.Errorf("other values: %v %v", r.source, r.rows)
	}
	if r := viewer.runAt(path+"/run", object{"stored": true, "values": object{"least": "0"}}); r.source["stored"] == nil || rowsOf(r) != "1" {
		t.Errorf("the default value: %v %v", r.source, r.rows)
	}

	// An export has what is on the screen, and is recorded.
	export := viewer.send("POST", path+"/export", object{"stored": true}).want(http.StatusOK)
	if export.body != "n\r\n1\r\n" || !strings.Contains(export.header.Get("Content-Disposition"), "Question.csv") {
		t.Errorf("the export: %q %v", export.body, export.header)
	}
	if export := viewer.send("POST", path+"/export", object{}).want(http.StatusOK); export.body != "n\r\n2\r\n" {
		t.Errorf("a new export: %q", export.body)
	}
	if got := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.audit_events WHERE action = 'result_exported'"); got != 2 {
		t.Errorf("%d exports were recorded", got)
	}

	// Running it now replaces the answer for everyone.
	if r := viewer.runAt(cardPath, object{}); r.source["stored"] != nil || rowsOf(r) != "2" {
		t.Errorf("run now: %v %v", r.source, r.rows)
	}
	if r := a.admin.see(question); r.source["stored"] == nil || rowsOf(r) != "2" {
		t.Errorf("after run now: %v %v", r.source, r.rows)
	}
	if got := a.storedResults(); got != 1 {
		t.Errorf("%d stored results", got)
	}

	// The access is checked each time.
	a.grant(connection, viewer, access.None)
	viewer.send("POST", path+"/run", object{"stored": true}).wantError(http.StatusNotFound, "not_found")
	viewer.send("POST", path+"/export", object{"stored": true}).wantError(http.StatusNotFound, "not_found")
	viewer.send("POST", cardPath, object{"stored": true}).wantError(http.StatusNotFound, "not_found")
	viewer.send("GET", path+"/schedule", nil).wantError(http.StatusNotFound, "not_found")

	// Without the schedule, nothing is stored.
	a.admin.send("DELETE", path+"/schedule", nil).want(http.StatusNoContent)
	if got := a.storedResults() + scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.schedules"); got != 0 {
		t.Errorf("%d results and schedules are left", got)
	}
}

// An export has a limit of its own, also if more rows are stored for the screen.
func TestExportOfAStoredResultHasItsLimit(t *testing.T) {
	t.Parallel()
	a := newAPI(t, func(c *config.Config) { c.ExportRows = 5 })
	question := a.question(a.connection(), "SELECT n FROM generate_series(1, 20) n")
	a.admin.schedule(question, daily)
	path := "/api/questions/" + question
	if a.admin.see(question); len(a.admin.see(question).rows) != 20 {
		t.Fatal("the result was not stored")
	}
	live, stored := a.admin.send("POST", path+"/export", object{}), a.admin.send("POST", path+"/export", object{"stored": true})
	if stored.body != live.body || !strings.Contains(stored.body, "after 5 rows") {
		t.Errorf("the stored export has %q, a new one %q", stored.body, live.body)
	}
}

// A filter gives a card other values than those that are stored, unless they are the same.
func TestStoredResultsWithFilters(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	sql, next := a.counter()
	question := a.question(a.connection(), sql+" WHERE n > {{least}}", "parameters", []object{parameter("least", "integer", "default_value", "0")})
	a.admin.schedule(question, daily)
	a.admin.see(question)
	next()
	dashboard := a.admin.send("POST", "/api/dashboards", object{"name": "D", "filters": []object{filter("least", "integer")},
		"cards": []object{with(cardFor(question), "mappings", feeds("least", "least"))}}).want(http.StatusCreated).decode()
	path := runPath(dashboard, cardsOf(dashboard)[0])
	for value, isStored := range map[string]bool{"": true, "0": true, "1": false} {
		want := "2"
		if isStored {
			want = "1"
		}
		if r := a.admin.runAt(path, object{"stored": true, "filters": object{"least": value}}); (r.source["stored"] != nil) != isStored || rowsOf(r) != want {
			t.Errorf("with the filter %q: %v %v", value, r.source, r.rows)
		}
	}
}

// When requests share a query, its result is stored whole, also if the client that started
// it does not read it to the end.
func TestSharedRunIsStoredWhole(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	question := a.question(a.connection(), "SELECT n FROM generate_series(1, 900) n, (SELECT pg_advisory_xact_lock_shared(4713) OFFSET 0) l")
	a.admin.schedule(question, daily)
	path := "/api/questions/" + question + "/run"
	a.execData("SELECT pg_advisory_lock(4713)")
	ctx, leave := context.WithCancel(t.Context())
	a.admin.start(ctx, "POST", path, object{})
	other := a.admin.waiting(t.Context(), path, object{})
	a.awaitActive(1)
	leave()
	a.execData("SELECT pg_advisory_unlock(4713)")
	if r := parse(t, other()); r.failure() != nil || len(r.rows) != 900 {
		t.Fatalf("the other request has %d rows and %v", len(r.rows), r.last)
	}
	if r := a.admin.see(question); r.source["stored"] == nil || len(r.rows) != 900 {
		t.Errorf("%d rows were stored: %v", len(r.rows), r.source)
	}
	if got := a.executions(); got != 1 {
		t.Errorf("%d queries ran", got)
	}
}

func TestResultIsStoredEncrypted(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	question := a.question(a.connection(), "SELECT 'zebra' AS giraffe FROM generate_series(1, 3)")
	a.admin.schedule(question, daily)
	a.admin.see(question)
	content := scan[[]byte](t, a.metadata, "SELECT string_agg(data, '') FROM plotgres.question_result_chunks")
	if len(content) == 0 || bytes.Contains(content, []byte("zebra")) || bytes.Contains(content, []byte("giraffe")) {
		t.Errorf("stored: %q", content)
	}

	// With a previous key it can be read, and without it runs again.
	previous := a.config.EncryptionKey
	a.config.EncryptionKey = config.NewSecret(bytes.Repeat([]byte{1}, 32))
	a.config.PreviousEncryptionKeys = []config.Secret{previous}
	b := a.another()
	if r := b.admin.at(b).see(question); r.source["stored"] == nil || rowsOf(r) != "zebra\nzebra\nzebra" {
		t.Errorf("with the previous key: %v %v", r.source, r.rows)
	}
	b.exec("UPDATE plotgres.question_results SET key_id = 'gone'")
	if r := b.admin.at(b).see(question); r.source["stored"] != nil || len(r.rows) != 3 {
		t.Errorf("without the key: %v %v", r.source, r.last)
	}
	if r := b.admin.at(b).see(question); r.source["stored"] == nil {
		t.Error("the unreadable result was not replaced")
	}
	// One that was moved to another version is refused and not shown.
	b.exec("UPDATE plotgres.question_results SET query_version = 2; UPDATE plotgres.questions SET query_version = 2")
	if r := b.admin.at(b).see(question); r.failure()["code"] != "internal_error" || len(r.rows) != 0 {
		t.Errorf("a result of another version: %v %v", r.rows, r.last)
	}
}

func TestScheduleRunsAtOneInstance(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	b := a.another()
	sql, next := a.counter()
	connection := a.connection()
	owner, viewer := a.person("Owner", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	a.grant(connection, owner, access.SQL)
	a.grant(connection, viewer, access.View)
	question := a.question(connection, sql)
	owner.schedule(question, daily)
	next()
	a.work()
	b.work()
	a.due()
	a.awaitRun(question, "succeeded")
	if r := viewer.at(b).see(question); r.source["stored"] == nil || rowsOf(r) != "2" {
		t.Errorf("the stored answer: %v %v", r.source, r.rows)
	}
	if got := a.executions(); got != 1 {
		t.Errorf("%d queries", got)
	}
	// The history has it for administrators. The owner did not run it.
	if entry := a.lastExecution(); entry["scheduled"] != true || entry["user"].(object)["id"] != owner.id || entry["question"].(object)["id"] != question {
		t.Errorf("history = %v", entry)
	}
	if got := owner.history("/api/executions"); len(got) != 0 {
		t.Errorf("history of the owner = %v", got)
	}
	schedule := viewer.send("GET", "/api/questions/"+question+"/schedule", nil).decode()
	if schedule["schedule"].(object)["time"] != "07:00" || schedule["owner"].(object)["name"] != "Owner" || schedule["next_run_at"] == nil ||
		schedule["result"].(object)["old"] != false || schedule["result"].(object)["row_count"] != 1.0 || schedule["refusal"] != nil {
		t.Errorf("schedule = %v", schedule)
	}
	all := a.admin.send("GET", "/api/schedules", nil).decode()["schedules"].([]any)
	if len(all) != 1 || all[0].(object)["title"] != "Question" || all[0].(object)["kind"] != "question_result" ||
		all[0].(object)["subject"].(object)["id"] != question {
		t.Errorf("schedules = %v", all)
	}
}

func TestFailedRunKeepsTheEarlierResult(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	sql, _ := a.counter()
	connection := a.connection()
	owner, viewer := a.person("Owner", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	a.grant(connection, owner, access.SQL)
	a.grant(connection, viewer, access.View)
	question := a.question(connection, sql)
	owner.schedule(question, daily)
	owner.see(question)
	a.execData("DROP TABLE counter")
	a.due()

	last := a.awaitRun(question, "failed")
	const problem = "The query failed with the error 42P01. Open the question and run it to see why."
	if last["error"] != problem || last["failures"] != 1.0 {
		t.Errorf("run = %v", last)
	}
	for _, test := range []struct {
		who  *person
		want any
	}{{owner, problem}, {a.admin, problem}, {viewer, nil}} {
		stored := test.who.see(question).source["stored"].(object)
		if stored["old"] != true || stored["problem"] != test.want {
			t.Errorf("stored = %v, want the problem %v", stored, test.want)
		}
		if got := test.who.send("GET", "/api/questions/"+question+"/schedule", nil).decode()["last_run"].(object)["error"]; got != test.want {
			t.Errorf("last run: %v, want %v", got, test.want)
		}
	}

	// The next attempt has only begun, so the result is still old.
	a.exec(`INSERT INTO plotgres.schedule_runs (schedule_id, owner_id, scheduled_for, status, claims, failures, started_at)
		SELECT schedule_id, owner_id, now(), 'running', 1, 0, now() FROM plotgres.schedule_runs`)
	if stored := owner.see(question).source["stored"].(object); stored["old"] != true || stored["problem"] != problem {
		t.Errorf("during the next run: %v", stored)
	}
	a.exec("DELETE FROM plotgres.schedule_runs WHERE ended_at IS NULL")

	// Someone who runs it sees the failure, and the earlier result stays for the others.
	if r := viewer.runAt("/api/questions/"+question+"/run", object{}); r.failure()["sqlstate"] != "42P01" {
		t.Errorf("run now: %v", r.last)
	}
	if r := viewer.see(question); r.source["stored"] == nil || rowsOf(r) != "1" {
		t.Errorf("afterwards: %v %v", r.source, r.rows)
	}
	a.execData("CREATE TABLE counter AS SELECT 7 AS n; GRANT SELECT ON counter TO " + a.reader)
	a.due()
	a.awaitRun(question, "succeeded")
	if r := viewer.see(question); r.source["stored"].(object)["old"] != false || rowsOf(r) != "7" {
		t.Errorf("after the next run: %v %v", r.source, r.rows)
	}
}

func TestResultsAreDeletedWithWhatTheyAreAbout(t *testing.T) {
	t.Parallel()
	a := newAPI(t, func(c *config.Config) { c.SchedulesPerUser = 50 })
	parameter := object{"name": "p", "label": "P", "type": "integer", "default_value": "1", "required": true}
	for name, test := range map[string]struct {
		change func(connection, question string)
		stays  bool
	}{
		"a new name, chart and label": {func(connection, question string) {
			a.admin.send("PUT", "/api/questions/"+question, questionOn(connection, "SELECT {{p}}::int AS n", "version", 1, "name", "Other",
				"parameters", []object{with(parameter, "label", "Other")}, "visualization", object{"type": "bar", "x_column": "n", "series": []object{{"column": "n", "label": ""}}})).want(http.StatusOK)
		}, true},
		"other SQL": {func(connection, question string) {
			a.admin.send("PUT", "/api/questions/"+question, questionOn(connection, "SELECT {{p}}::int AS m", "version", 1, "parameters", []object{parameter})).want(http.StatusOK)
		}, false},
		"another default": {func(connection, question string) {
			a.admin.send("PUT", "/api/questions/"+question, questionOn(connection, "SELECT {{p}}::int AS n", "version", 1,
				"parameters", []object{with(parameter, "default_value", "2")})).want(http.StatusOK)
		}, false},
		"another connection": {func(_, question string) {
			a.admin.send("PUT", "/api/questions/"+question, questionOn(a.connection(), "SELECT {{p}}::int AS n", "version", 1, "parameters", []object{parameter})).want(http.StatusOK)
		}, false},
		"the question is deleted": {func(_, question string) {
			a.admin.send("DELETE", "/api/questions/"+question, nil).want(http.StatusNoContent)
		}, false},
		"another limit and name of the connection": {func(connection, _ string) {
			a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "row_limit", 5, "name", "Other")).want(http.StatusOK)
		}, true},
		"another host": {func(connection, _ string) {
			a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "host", "localhost")).want(http.StatusOK)
		}, false},
		"another database": {func(connection, _ string) {
			a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "database", "other")).want(http.StatusOK)
		}, false},
		"another time zone": {func(connection, _ string) {
			a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "time_zone", "Asia/Tokyo")).want(http.StatusOK)
		}, false},
		"the database learns who runs it": {func(connection, _ string) {
			a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "expose_user_identity", true)).want(http.StatusOK)
		}, false},
		"results are forbidden": {func(connection, _ string) {
			a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "forbid_stored_results", true)).want(http.StatusOK)
		}, false},
	} {
		connection := a.connection()
		question := a.question(connection, "SELECT {{p}}::int AS n", "parameters", []object{parameter})
		a.admin.schedule(question, daily)
		a.admin.see(question)
		if got := a.storedResults(); got != 1 {
			t.Fatalf("%s: %d results before", name, got)
		}
		test.change(connection, question)
		if got := a.storedResults(); (got == 1) != test.stays {
			t.Errorf("%s: %d results", name, got)
		}
		if test.stays {
			if r := a.admin.see(question); r.source["stored"] == nil {
				t.Errorf("%s: the result is not shown", name)
			}
			a.admin.send("DELETE", "/api/questions/"+question, nil).want(http.StatusNoContent)
		}
		if name == "the question is deleted" {
			if got := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.schedules s WHERE NOT EXISTS (SELECT FROM plotgres.question_schedules q WHERE q.schedule_id = s.id)"); got != 0 {
				t.Errorf("%d schedules without a question", got)
			}
		}
	}
}

func TestChangeWhileTheQueryRuns(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	for name, change := range map[string]func(connection, question string){
		"question": func(connection, question string) {
			a.admin.send("PUT", "/api/questions/"+question, questionOn(connection, "SELECT 2", "version", 1)).want(http.StatusOK)
		},
		"connection": func(connection, _ string) {
			a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "time_zone", "Asia/Tokyo")).want(http.StatusOK)
		},
		"schedule": func(_, question string) {
			a.admin.send("DELETE", "/api/questions/"+question+"/schedule", nil).want(http.StatusNoContent)
		},
	} {
		connection := a.connection()
		question := a.question(connection, "SELECT 1 FROM pg_sleep(1.5)")
		a.admin.schedule(question, daily)
		running := a.admin.start(t.Context(), "POST", "/api/questions/"+question+"/run", object{"stored": true})
		a.awaitActive(1)
		change(connection, question)
		if r := parse(t, readAll(t, running)); r.failure() != nil || rowsOf(r) != "1" {
			t.Errorf("%s: the person gets %v %v", name, r.rows, r.last)
		}
		if got := a.storedResults(); got != 0 {
			t.Errorf("%s: %d results", name, got)
		}
	}
}

func TestLimitsOfStoredResults(t *testing.T) {
	t.Parallel()
	a := newAPI(t, func(c *config.Config) { c.ResultMegabytes, c.ResultTotalMegabytes = 1, 2 })
	connection := a.connection("row_limit", 500_000, "byte_limit_megabytes", 1000)
	a.exec("UPDATE plotgres.users SET email = 'admin@example.com' WHERE id = $1", a.admin.id)
	// Text that cannot be compressed by more than a half.
	random := func(rows int) string {
		return fmt.Sprintf("SELECT md5(i::text) || md5((i + 1000000)::text) FROM generate_series(1, %d) i", rows)
	}
	large := a.question(connection, random(60_000))
	a.admin.schedule(large, daily)
	if r := a.admin.see(large); r.failure() != nil || len(r.rows) != 60_000 {
		t.Errorf("the person gets %d rows, %v", len(r.rows), r.last)
	}
	if got := a.storedResults(); got != 0 {
		t.Errorf("%d results that are too large", got)
	}
	a.due()
	if last := a.awaitRun(large, "failed"); last["error"] != "The result needs more than 1 MB, so it is not stored. Return fewer rows or columns, for example by summarizing them." || last["failures"] != 1.0 {
		t.Errorf("run = %v", last)
	}

	// Each has about 0.7 MB in several chunks, so the first makes room for the third.
	var questions []string
	for i := range 3 {
		id := a.question(connection, random(18_000), "name", fmt.Sprint(i))
		a.admin.schedule(id, daily)
		first := a.admin.see(id)
		if r := a.admin.see(id); i < 2 && r.source["stored"] == nil || len(r.rows) != 18_000 || rowsOf(r) != rowsOf(first) {
			t.Errorf("result %d: %v, %d rows", i, r.source, len(r.rows))
		}
		questions = append(questions, id)
	}
	if got := scan[int](t, a.metadata, "SELECT min(count) FROM (SELECT count(*) FROM plotgres.question_result_chunks GROUP BY result_id) c"); got < 3 {
		t.Errorf("%d chunks", got)
	}
	if got := scan[bool](t, a.metadata, "SELECT sum(byte_count) = (SELECT sum(length(data)) FROM plotgres.question_result_chunks) AND sum(byte_count) <= 2000000 FROM plotgres.question_results"); !got {
		t.Error("the sizes are wrong")
	}
	if got := scan[bool](t, a.metadata, "SELECT EXISTS (SELECT FROM plotgres.question_results WHERE question_id = $1)", questions[0]); got {
		t.Error("the oldest result is still there")
	}

	// The connection cuts the result. An export then has all rows.
	a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "row_limit", 2)).want(http.StatusOK)
	cut := a.question(connection, "SELECT generate_series(1, 3)")
	a.admin.schedule(cut, daily)
	a.admin.see(cut)
	if r := a.admin.see(cut); r.source["stored"] == nil || r.last["truncated"] != true || r.last["truncation_reason"] != "row_limit" || len(r.rows) != 2 {
		t.Errorf("a cut result: %v %v", r.source, r.last)
	}
	if got := a.admin.send("POST", "/api/questions/"+cut+"/export", object{"stored": true}).want(http.StatusOK).body; !strings.Contains(got, "3\r\n") || strings.Contains(got, "INCOMPLETE") {
		t.Errorf("its export = %q", got)
	}
}

func TestWhoMaySchedule(t *testing.T) {
	t.Parallel()
	a := newAPI(t, func(c *config.Config) { c.SchedulesPerUser = 2 })
	connection := a.connection()
	author, reader := a.person("Author", server.RoleEditor), a.person("Reader", server.RoleEditor)
	a.grant(connection, author, access.SQL)
	a.grant(connection, reader, access.View)
	question := a.question(connection, "SELECT 1")
	path := "/api/questions/" + question + "/schedule"
	reader.send("PUT", path, daily).wantError(http.StatusForbidden, "forbidden")
	reader.send("DELETE", path, nil).wantError(http.StatusForbidden, "forbidden")

	for code, schedule := range map[string]object{
		"invalid_interval_minutes": {"frequency": "interval", "interval_minutes": 4},
		"invalid_frequency":        {"frequency": "yearly"},
		"invalid_time":             {"frequency": "daily", "time": "7", "time_zone": "UTC"},
		"invalid_time_zone":        {"frequency": "daily", "time": "07:00", "time_zone": "Mars"},
		"invalid_weekdays":         {"frequency": "weekly", "time": "07:00", "time_zone": "UTC"},
	} {
		author.send("PUT", path, schedule).wantError(http.StatusUnprocessableEntity, code)
	}
	author.schedule(question, object{"frequency": "interval", "interval_minutes": 5})
	author.schedule(question, object{"frequency": "weekly", "time": "07:00", "time_zone": "Europe/Rome", "weekdays": []int{1, 2, 3, 4, 5}})
	author.schedule(a.question(connection, "SELECT 2"), daily)
	third := "/api/questions/" + a.question(connection, "SELECT 3") + "/schedule"
	author.send("PUT", third, daily).wantError(http.StatusConflict, "too_many_schedules")
	// Changing one is not one more. Whoever changes that of someone else gets it.
	author.schedule(question, daily)
	if got := a.admin.schedule(question, daily)["owner"].(object)["id"]; got != a.admin.id {
		t.Errorf("owner = %v", got)
	}
	author.send("PUT", third, daily).want(http.StatusOK)
	author.send("PUT", path, daily).wantError(http.StatusConflict, "too_many_schedules")
	want := "created Author, changed Author, created Author, changed Author, changed Admin, created Author"
	if got := scan[string](t, a.metadata, "SELECT string_agg(substr(action, 10) || ' ' || actor_name, ', ' ORDER BY occurred_at, id) FROM plotgres.audit_events WHERE action LIKE 'schedule_%'"); got != want {
		t.Errorf("audit log = %s\nwant %s", got, want)
	}

	for code, id := range map[string]string{
		"schedule_identity":        a.question(a.connection("expose_user_identity", true), "SELECT 1"),
		"stored_results_forbidden": a.question(a.connection("forbid_stored_results", true), "SELECT 1"),
		"schedule_needs_defaults": a.question(connection, "SELECT {{p}}", "parameters",
			[]object{{"name": "p", "label": "", "type": "text", "default_value": nil, "required": true}}),
	} {
		a.admin.send("PUT", "/api/questions/"+id+"/schedule", daily).wantError(http.StatusUnprocessableEntity, code)
		if got := a.admin.send("GET", "/api/questions/"+id+"/schedule", nil).decode(); got["refusal"] == nil || got["schedule"] != nil {
			t.Errorf("%s: %v", code, got)
		}
	}
}

func TestSchedulesThatStandStill(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	owner := a.person("Owner", server.RoleEditor)
	a.grant(connection, owner, access.SQL)
	question := a.question(connection, "SELECT 1")
	owner.schedule(question, daily)
	owner.see(question)
	id := scan[string](t, a.metadata, "SELECT id::text FROM plotgres.schedules")
	problem := func() any {
		t.Helper()
		return a.admin.see(question).source["stored"].(object)["problem"]
	}
	a.work()
	pause := func(action string) {
		t.Helper()
		a.admin.send("POST", "/api/schedules/"+id+"/"+action, nil).want(http.StatusNoContent)
	}
	pause("pause")
	if got := problem(); got != nil {
		t.Errorf("before its next time: %v", got)
	}
	a.exec("UPDATE plotgres.schedules SET next_run_at = now() - interval '1 hour', due_at = now() - interval '1 hour'")
	if got := problem(); got != "The schedule is paused. An administrator paused it." {
		t.Errorf("paused: %v", got)
	}
	// Saving it again does not start what an administrator paused.
	if got := owner.schedule(question, daily)["paused"]; got == nil {
		t.Error("the owner started it again")
	}
	owner.send("POST", "/api/schedules/"+id+"/resume", nil).wantError(http.StatusForbidden, "forbidden")

	a.exec("UPDATE plotgres.users SET active = false WHERE id = $1", owner.id)
	pause("resume")
	a.exec("UPDATE plotgres.schedules SET next_run_at = now() - interval '1 hour', due_at = now() - interval '1 hour'")
	if got := problem(); got != "The owner of the schedule was deactivated. An administrator can give it to someone else." {
		t.Errorf("deactivated: %v", got)
	}
	// Someone without access gets it.
	stranger := a.person("Stranger", server.RoleEditor)
	a.admin.send("PUT", "/api/schedules/"+id+"/owner", object{"owner_id": stranger.id}).want(http.StatusNoContent)
	a.due()
	if last := a.awaitRun(question, "failed"); last["error"] != "The owner of the schedule has no access to the question any more. Someone who has can save the schedule again." {
		t.Errorf("run = %v", last)
	}
	if got := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions WHERE scheduled"); got != 0 {
		t.Errorf("%d queries without access", got)
	}
}

// Storing and showing a result keeps only a part of it in memory.
func TestStoredResultsDoNotGrowMemory(t *testing.T) {
	a := newAPI(t, func(c *config.Config) { c.ResultMegabytes, c.ResultTotalMegabytes = 100, 200 })
	connection := a.connection("row_limit", 500_000, "byte_limit_megabytes", 1000)
	question := a.question(connection, "SELECT i, repeat(md5(i::text), 10), now() FROM generate_series(1, 300000) i")
	a.admin.schedule(question, daily)
	a.admin.value(connection, "SELECT 1")
	for _, stored := range []bool{false, true} {
		runtime.GC()
		var before, stats runtime.MemStats
		runtime.ReadMemStats(&before)
		response := a.admin.start(t.Context(), "POST", "/api/questions/"+question+"/run", object{"stored": true})
		var peak uint64
		var lines int
		buffer := make([]byte, 64<<10)
		for reads := 0; ; reads++ {
			n, err := response.Body.Read(buffer)
			lines += bytes.Count(buffer[:n], []byte{'\n'})
			if reads%200 == 0 {
				runtime.ReadMemStats(&stats)
				peak = max(peak, stats.HeapAlloc)
			}
			if err != nil {
				break
			}
		}
		grown := (int64(peak) - int64(before.HeapAlloc)) >> 20
		t.Logf("stored %t: %d lines, the heap grew by at most %d MB", stored, lines, grown)
		if lines < 300_003 || lines > 300_010 || grown > 32 { // There are more or fewer lines with the state.
			t.Errorf("stored %t: %d lines, the heap grew by %d MB", stored, lines, grown)
		}
	}
	if got := a.executions(); got != 2 {
		t.Errorf("%d queries", got)
	}
}
