//go:build integration

package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/quotedprintable"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testslack"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

// weekly is a report to one address.
func weekly(changes ...any) object {
	return with(object{"name": "Weekly numbers", "filters": object{}, "include_files": false, "destinations": to("bo@example.com"),
		"schedule": object{"frequency": "weekly", "time": "07:00", "weekdays": []int{1}, "time_zone": "Europe/Rome"}}, changes...)
}

func (p *person) report(dashboard, report any) string {
	p.a.t.Helper()
	return p.send("POST", "/api/dashboards/"+dashboard.(string)+"/reports", report).want(http.StatusCreated).id()
}

func (p *person) reportRuns(id string) []object {
	p.a.t.Helper()
	var all []object
	for _, run := range p.send("GET", "/api/reports/"+id+"/runs", nil).want(http.StatusOK).decode()["runs"].([]any) {
		all = append(all, run.(object))
	}
	return all
}

// deliver lets the next time of every schedule come, and waits until all of them ran. It
// returns the last run of a report.
func (a *api) deliver(id string) object {
	a.t.Helper()
	a.runDue(a.nothingDue)
	runs := a.admin.reportRuns(id)
	if len(runs) == 0 {
		a.t.Fatal("the report did not run")
	}
	return runs[0]
}

func (a *api) nothingDue() bool {
	return scan[int](a.t, a.metadata, "SELECT count(*) FROM plotgres.schedules WHERE due_at < now() + interval '3 minutes'") == 0
}

// awaitSent waits until no message waits any more.
func (a *api) awaitSent() {
	a.t.Helper()
	a.await("the end of the messages", func() bool {
		return scan[int](a.t, a.metadata, "SELECT count(*) FROM plotgres.deliveries WHERE status = 'waiting'") == 0
	})
}

func (a *api) contents() int {
	a.t.Helper()
	return scan[int](a.t, a.metadata, "SELECT count(*) FROM plotgres.report_contents")
}

// readable decodes the texts of a message.
func readable(t *testing.T, message testsmtp.Message) string {
	t.Helper()
	text, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(message.Content)))
	if err != nil {
		text = []byte(strings.ReplaceAll(message.Content, "=\r\n", "")) // Files are not in this form.
	}
	return strings.ReplaceAll(string(text), "\r", "")
}

func at0(card object, y int, changes ...any) object {
	return with(with(card, "y", y), changes...)
}

func wantTexts(t *testing.T, what, content string, wanted, refused []string) {
	t.Helper()
	for _, text := range wanted {
		if !strings.Contains(content, text) {
			t.Errorf("%s has no %q:\n%s", what, text, content)
		}
	}
	for _, text := range refused {
		if strings.Contains(content, text) {
			t.Errorf("%s has %q:\n%s", what, text, content)
		}
	}
}

func TestReportIsSentByEmailAndToSlack(t *testing.T) {
	t.Parallel()
	mail, workspace := (&testsmtp.Server{}).Start(t), new(testslack.Server).Start(t)
	a := newAPI(t, withMail(mail))
	a.useSlack(workspace)
	a.admin.send("PUT", "/api/slack", viaToken()).want(http.StatusOK)
	a.execData(`CREATE TABLE orders AS SELECT n AS id, CASE n % 2 WHEN 0 THEN 'Rome' ELSE 'Bern' END AS city, CASE WHEN n = 2 THEN '=1+1' ELSE 'note ' || n END AS note, n * 1000 AS total
		FROM generate_series(1, 60) n; GRANT SELECT ON orders TO ` + a.reader)
	connection := a.connection()
	city := []object{{"name": "city", "type": "text"}}
	where := " FROM orders WHERE city = coalesce({{city}}, city)"
	rows := a.question(connection, "SELECT id, city, note, total"+where+" ORDER BY id", "name", "Orders", "parameters", city)
	sum := a.question(connection, "SELECT sum(total) AS revenue"+where, "name", "Revenue", "parameters", city)
	owner := a.person("Owner", server.RoleViewer)
	a.grant(connection, owner, access.View)
	board := a.admin.send("POST", "/api/dashboards", object{"name": "Sales <board>", "filters": []object{{"name": "city", "label": "City", "type": "text"}}, "cards": []object{
		{"kind": "text", "title": "", "body": "Hello <b>all</b>", "x": 0, "y": 0, "width": 12, "height": 2},
		at0(cardFor(sum), 2, "mappings", feeds("city", "city")), at0(cardFor(rows), 6, "mappings", feeds("city", "city")),
	}}).want(http.StatusCreated).decode()
	id := owner.report(board["id"], weekly("filters", object{"city": "Rome"}, "include_files", true,
		"destinations", append(to("bo@example.com", "cy@example.com"), object{"channel": "slack", "recipient": "#sales"})))
	a.exec("DELETE FROM plotgres.sessions WHERE user_id = $1", owner.id) // It needs no session.

	run := a.deliver(id)
	if run["problem"] != nil || run["missing"] != 0.0 || len(run["omitted"].([]any)) != 0 || len(run["messages"].([]any)) != 3 {
		t.Fatalf("the run is %v", run)
	}
	// Until it is sent, what it found is there, and nobody can read it.
	if stored := scan[string](t, a.metadata, "SELECT string_agg(encode(data, 'escape'), '') FROM plotgres.report_contents"); a.contents() != 4 || strings.Contains(stored, "note 4") {
		t.Errorf("%d parts: %s", a.contents(), stored)
	}
	a.post()
	a.awaitSent()
	if got := titles(mail); !slices.Equal(got, []string{"bo Weekly numbers", "cy Weekly numbers"}) || a.contents() != 0 {
		t.Errorf("messages = %q, and %d parts are left", got, a.contents())
	}
	content := readable(t, mail.Messages()[0])
	wantTexts(t, "the email", content, []string{
		"Sales <board>\n", "Sales &lt;board&gt;", "City: Rome", "Hello <b>all</b>", "Hello &lt;b&gt;all&lt;/b&gt;", "revenue: 930,000", "(Europe/Rome)",
		"The first 20 of 30 rows.", "All rows are in the file Orders.csv.", "https://plotgres.example.com/dashboards/" + board["id"].(string) + "?city=Rome",
		"This report belongs to Owner in Plotgres", "prefers-color-scheme:dark",
	}, []string{"Bern", "<b>all</b></p>"})
	_, file, _ := strings.Cut(strings.ReplaceAll(mail.Messages()[0].Content, "\r", ""), "filename=Orders.csv")
	_, file, _ = strings.Cut(file, "\n\n")
	file, _, _ = strings.Cut(file, "\n--")
	decoded, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(file, "\n", ""))
	if err != nil {
		t.Fatalf("%q: %v", file, err)
	}
	// The same as an export, also for what a spreadsheet would run.
	exported := a.admin.send("POST", "/api/questions/"+rows+"/export", object{"values": object{"city": "Rome"}}).want(http.StatusOK).body
	if string(decoded) != exported || !strings.Contains(exported, `"'=1+1"`) {
		t.Errorf("the file is %q, and the export %q", decoded, exported)
	}
	sent := workspace.Requests()
	if len(sent) != 1 || sent[0].Message["channel"] != "#sales" {
		t.Fatalf("Slack got %v", sent)
	}
	wantTexts(t, "Slack", sent[0].Body, []string{"930,000", "The first 10 of 30 rows.", "?city=Rome", `\u0026lt;b\u0026gt;all`, "note 4"}, []string{"Orders.csv", `\u003cb`, "note 40"})

	if got := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions WHERE scheduled AND user_id = $1", owner.id); got != 2 {
		t.Errorf("%d queries of the owner", got)
	}
	if last := a.admin.send("GET", "/api/reports/all", nil).want(http.StatusOK).decode()["reports"].([]any)[0].(object); last["last_run"].(object)["id"] != run["id"] || last["filters"] != nil {
		t.Errorf("the list has %v", last)
	}
	if all, _ := a.admin.deliveries(""); len(all) != 3 || all[0]["kind"] != "report" {
		t.Errorf("deliveries = %v", all)
	}
}

func TestMissingCardsAreNamed(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	a.post()
	open, closed := a.connection(), a.connection("name", "Closed")
	private, forbidden := a.connection("name", "Private", "expose_user_identity", true), a.connection("name", "Forbidden", "forbid_stored_results", true)
	owner := a.person("Owner", server.RoleViewer)
	for _, connection := range []string{open, private, forbidden} {
		a.grant(connection, owner, access.View)
	}
	gone := a.question(open, "SELECT 1", "name", "Gone")
	board := a.dashboard(
		at0(cardFor(a.question(open, "SELECT 12 AS n", "name", "Good")), 0), at0(cardFor(a.question(closed, "SELECT 1", "name", "Hidden name")), 4, "title", "Hidden title"),
		at0(cardFor(gone), 8), at0(cardFor(a.question(private, "SELECT 1", "name", "Personal")), 12), at0(cardFor(a.question(forbidden, "SELECT 1", "name", "Kept")), 16),
		at0(cardFor(a.question(open, "SELECT secret_column FROM nowhere", "name", "Broken")), 20),
		at0(cardFor(a.question(open, "SELECT {{x}}::int", "name", "Needy", "parameters", []object{{"name": "x", "type": "integer", "required": true}})), 24),
	)
	a.admin.send("DELETE", "/api/questions/"+gone, nil).want(http.StatusNoContent)
	id := owner.report(board["id"], weekly())
	run := a.deliver(id)
	a.awaitSent()
	reasons := map[any]string{}
	for _, o := range owner.reportRuns(id)[0]["omitted"].([]any) {
		reasons[o.(object)["title"]] += o.(object)["reason"].(string)
	}
	if run["missing"] != 6.0 || len(reasons) != 6 || reasons["A card that was deleted"] != "Its question was deleted." || !strings.Contains(reasons[nil], "no access") || !strings.Contains(reasons["Broken"], "42P01") || !strings.Contains(reasons["Needy"], "no default") {
		t.Errorf("%v are missing: %v", run["missing"], reasons)
	}
	wantTexts(t, "the email", readable(t, mail.Messages()[0]), []string{
		"6 of 7 cards are missing.", "n: 12", "A card that cannot be shown", "The owner of this report has no access to it.", "Its question was deleted.",
		"Personal", "shows each person other rows", "Kept", "does not allow its data in reports", "Broken", "Its query failed or took too long.", "Needy", "does not fit the settings",
	}, []string{"Hidden", "42P01", "nowhere", "secret_column", "Closed", a.reader, "Gone"})

	// Only what somebody may not see has no name.
	text := a.dashboard(object{"kind": "text", "body": "Text", "x": 0, "y": 0, "width": 6, "height": 4})
	id = owner.report(text["id"], weekly())
	a.deliver(id)
	a.exec(`INSERT INTO plotgres.report_omissions (run_id, card_id, reason) SELECT k.id, c, 'Too long.' FROM plotgres.report_runs k, unnest($2::uuid[]) c WHERE k.report_id = $1`,
		id, []string{cardsOf(text)[0]["id"].(string), "ffffffff-0000-4000-8000-000000000000"})
	var titles []string
	for _, o := range owner.reportRuns(id)[0]["omitted"].([]any) {
		titles = append(titles, fmt.Sprint(o.(object)["title"]))
	}
	if slices.Sort(titles); !slices.Equal(titles, []string{"A card that was deleted", "A text"}) {
		t.Errorf("the missing cards are %q", titles)
	}
}

// The next time replaces a report that is late, but it stays in the history.
func TestMissedReportsAreInTheHistory(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	connection := a.connection()
	board := a.dashboard(cardFor(a.question(connection, "SELECT 1 AS n")))
	id := a.admin.report(board["id"], weekly("schedule", object{"frequency": "interval", "interval_minutes": 60}))
	pass := func(interval string) {
		a.exec("UPDATE plotgres.schedules SET next_run_at = now() - $1::text::interval, due_at = now() - $1::text::interval, updated_at = now() - interval '1 month'", interval)
	}
	recorded := func(count int) func() bool {
		return func() bool {
			return a.nothingDue() && scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.report_runs") == count
		}
	}
	pass("3 hours 1 minute")
	a.runJobs(recorded(2))
	runs := a.admin.reportRuns(id)
	if runs[0]["problem"] != nil || runs[0]["missed"] != false || runs[1]["missed"] != true || !strings.HasPrefix(fmt.Sprint(runs[1]["problem"]), "3 times in a row were missed. ") {
		t.Errorf("the runs are %v", runs)
	}
	// A change of the schedule takes the time that is overdue away.
	other := a.admin.report(board["id"], weekly())
	a.exec("UPDATE plotgres.schedules SET next_run_at = now() - interval '1 day' WHERE id = $1", other)
	for range 2 {
		a.admin.send("PUT", "/api/reports/"+other, weekly("schedule", object{"frequency": "daily", "time": "08:00", "time_zone": "UTC"})).want(http.StatusOK)
	}
	if got := a.admin.reportRuns(other); len(got) != 1 || got[0]["missed"] != true || !strings.Contains(fmt.Sprint(got[0]["problem"]), "was changed before it could begin") {
		t.Errorf("the runs after a change are %v", got)
	}
	a.admin.send("DELETE", "/api/reports/"+other, nil).want(http.StatusNoContent)
	// One that waits for another attempt.
	a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "port", 1)).want(http.StatusOK)
	a.runDue(func() bool {
		return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.schedule_runs WHERE status = 'waiting'") == 1
	})
	a.admin.send("PUT", "/api/connections/"+connection, a.settings).want(http.StatusOK)
	pass("1 second")
	a.runJobs(recorded(4))
	// Time went by faster than for the first one, so they are not in order.
	runs = a.admin.reportRuns(id)
	if runs[0]["problem"] != nil || !slices.ContainsFunc(runs, func(run object) bool {
		return run["missed"] == true && strings.HasPrefix(fmt.Sprint(run["problem"]), "The next regular time came first. ")
	}) {
		t.Errorf("the runs are %v", runs)
	}
}

// Slack gets no files, so nothing about them matters to a message that waits for it.
func TestAChangeLeavesOtherMessagesAlone(t *testing.T) {
	t.Parallel()
	slack, bo := object{"channel": "slack", "recipient": "#sales"}, object{"channel": "email", "recipient": "bo@example.com"}
	for name, test := range map[string]struct {
		before, after []any // report fields
		mails         int
	}{
		"an address is added":   {[]any{"include_files", true, "destinations", []object{slack}}, []any{"include_files", true, "destinations", []object{slack, bo}}, 0},
		"an address is removed": {[]any{"include_files", true, "destinations", []object{slack, bo}}, []any{"include_files", true, "destinations", []object{slack}}, 0},
		"files are added":       {[]any{"destinations", []object{slack, bo}}, []any{"include_files", true, "destinations", []object{slack, bo}}, 0},
		"another name and time": {[]any{"include_files", true, "destinations", []object{slack, bo}},
			[]any{"include_files", true, "destinations", []object{slack, bo}, "name", "Other", "schedule", object{"frequency": "daily", "time": "08:00", "time_zone": "UTC"}}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			mail, workspace := (&testsmtp.Server{}).Start(t), new(testslack.Server).Start(t)
			a := newAPI(t, withMail(mail))
			a.useSlack(workspace)
			a.admin.send("PUT", "/api/slack", viaToken()).want(http.StatusOK)
			board := a.dashboard(cardFor(a.question(a.connection(), "SELECT 1 AS n")))
			id := a.admin.report(board["id"], weekly(test.before...))
			a.deliver(id)
			a.admin.send("PUT", "/api/reports/"+id, weekly(test.after...)).want(http.StatusOK)
			a.post()
			a.awaitSent()
			if len(workspace.Requests()) != 1 || len(mail.Messages()) != test.mails || a.contents() != 0 {
				t.Errorf("%d messages to Slack, %d emails, %d parts", len(workspace.Requests()), len(mail.Messages()), a.contents())
			}
		})
	}
}

// A report is changed for the dashboard as it is, not for one of which a part is older.
func TestAChangeWaitsForTheDashboard(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	question := a.question(a.connection(), "SELECT {{n}}::int AS n", "parameters", []object{{"name": "n", "type": "integer", "required": true}})
	board := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "filters": []object{{"name": "n", "label": "Number", "type": "integer"}},
		"cards": []object{with(cardFor(question), "mappings", feeds("n", "n"))}}).want(http.StatusCreated).decode()
	report := weekly("filters", object{"n": "7"})
	id := a.admin.report(board["id"], report)
	tx, err := a.metadata.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	for _, sql := range []string{"SELECT FROM plotgres.dashboards FOR UPDATE", "DELETE FROM plotgres.dashboard_filters"} {
		if _, err := tx.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	answered := make(chan answer, 1)
	go func() { answered <- a.admin.send("PUT", "/api/reports/"+id, report) }()
	a.await("the wait of the change", func() bool {
		var waits bool
		if err := tx.QueryRow(t.Context(), "SELECT EXISTS (SELECT FROM pg_locks WHERE NOT granted AND pg_backend_pid() = ANY (pg_blocking_pids(pid)))").Scan(&waits); err != nil {
			t.Fatal(err)
		}
		return waits || len(answered) > 0
	})
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	(<-answered).wantError(http.StatusUnprocessableEntity, "unknown_filter")
}

func TestReportEndsWithTheAccess(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	connection := a.connection()
	owner := a.person("Owner", server.RoleEditor)
	a.grant(connection, owner, access.View)
	board := a.dashboard(cardFor(a.question(connection, "SELECT 1 AS n")), object{"kind": "text", "body": "Secret plans", "x": 0, "y": 5, "width": 6, "height": 4})
	id := owner.report(board["id"], weekly())
	a.grant(connection, owner, access.None)
	run := a.deliver(id)
	if problem, _ := run["problem"].(string); !strings.Contains(problem, "has no access") || len(run["messages"].([]any)) != 0 || a.contents() != 0 {
		t.Errorf("the run is %v", run)
	}
	runs := a.admin.send("GET", "/api/schedule-runs", nil).want(http.StatusOK).decode()["runs"].([]any)
	if last := runs[0].(object); last["status"] != "failed" || last["kind"] != "report" || last["title"] != "Weekly numbers" {
		t.Errorf("the run of the schedule is %v", last)
	}
}

// What was found is not sent if something changed before, and does not stay either.
func TestAWaitingReportIsDropped(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		change func(a *api, owner *person, connection, id string)
		// at is whether what was found is deleted at once, and not only when the message is due.
		at bool
	}{
		"access": {func(a *api, owner *person, connection, _ string) { a.grant(connection, owner, access.None) }, false},
		"forbidden": {func(a *api, _ *person, connection, _ string) {
			a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "forbid_stored_results", true)).want(http.StatusOK)
		}, true},
		"identity": {func(a *api, _ *person, connection, _ string) {
			a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "expose_user_identity", true)).want(http.StatusOK)
		}, true},
		// Its own parts are deleted at once, and the others when the message is due.
		"connection deleted": {func(a *api, _ *person, connection, _ string) {
			question := scan[string](a.t, a.metadata, "SELECT id::text FROM plotgres.questions")
			a.admin.send("DELETE", "/api/questions/"+question, nil).want(http.StatusNoContent)
			a.admin.send("DELETE", "/api/connections/"+connection, nil).want(http.StatusNoContent)
			if a.contents() != 1 {
				a.t.Errorf("%d parts are left of a connection that was deleted", a.contents())
			}
		}, false},
		"paused": {func(_ *api, owner *person, _, id string) {
			owner.send("POST", "/api/reports/"+id+"/pause", nil).want(http.StatusNoContent)
		}, true},
		"paused by an administrator": {func(a *api, _ *person, _, id string) {
			a.admin.send("POST", "/api/schedules/"+id+"/pause", nil).want(http.StatusNoContent)
		}, false},
		"given away": {func(a *api, _ *person, _, id string) {
			a.admin.send("PUT", "/api/schedules/"+id+"/owner", object{"owner_id": a.admin.id}).want(http.StatusNoContent)
		}, false},
		"deactivated": {func(a *api, owner *person, _, _ string) {
			a.admin.send("PATCH", "/api/users/"+owner.id, object{"active": false}).want(http.StatusOK)
		}, false},
		"another recipient": {func(_ *api, owner *person, _, id string) {
			owner.send("PUT", "/api/reports/"+id, weekly("destinations", to("cy@example.com"))).want(http.StatusOK)
		}, false},
		"other content": {func(_ *api, owner *person, _, id string) {
			owner.send("PUT", "/api/reports/"+id, weekly("include_files", true)).want(http.StatusOK)
		}, false},
		"deleted": {func(_ *api, owner *person, _, id string) {
			owner.send("DELETE", "/api/reports/"+id, nil).want(http.StatusNoContent)
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			mail := (&testsmtp.Server{}).Start(t)
			a := newAPI(t, withMail(mail))
			connection := a.connection()
			owner := a.person("Owner", server.RoleEditor)
			a.grant(connection, owner, access.View)
			board := a.dashboard(cardFor(a.question(connection, "SELECT 1 AS n")))
			id := owner.report(board["id"], weekly())
			if run := a.deliver(id); run["problem"] != nil || a.contents() != 2 {
				t.Fatalf("%d parts of %v", a.contents(), run)
			}
			test.change(a, owner, connection, id)
			if left := a.contents() > 0; left == test.at {
				t.Errorf("%d parts are left", a.contents())
			}
			a.post()
			a.awaitSent()
			if got := titles(mail); len(got) != 0 || a.contents() != 0 {
				t.Errorf("messages = %q, and %d parts are left", got, a.contents())
			}
		})
	}
}

// Without its filter, a report would send more than its owner wanted.
func TestReportWithoutItsFilterStops(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	question := a.question(a.connection(), "SELECT {{n}}::int AS n", "parameters", []object{{"name": "n", "type": "integer", "required": true}})
	filter := []object{{"name": "n", "label": "Number", "type": "integer"}}
	card := with(cardFor(question), "mappings", feeds("n", "n"))
	board := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "filters": filter, "cards": []object{card}}).want(http.StatusCreated).decode()
	path := "/api/dashboards/" + board["id"].(string)
	for _, refused := range []struct {
		filters object
		code    string
	}{{object{}, "filter_required"}, {object{"n": "x"}, "invalid_parameter_value"}, {object{"n": "1", "other": "1"}, "unknown_filter"}} {
		a.admin.send("POST", path+"/reports", weekly("filters", refused.filters)).wantError(http.StatusUnprocessableEntity, refused.code)
	}
	id := a.admin.report(board["id"], weekly("filters", object{"n": "7"}))
	if run := a.deliver(id); run["problem"] != nil || run["missing"] != 0.0 {
		t.Fatalf("the run is %v", run)
	}
	stored := board["filters"].([]any)[0].(object)
	a.admin.send("PUT", path, object{"name": "Board", "version": 1, "filters": []object{}, "known_filters": []any{stored["id"]}, "cards": []object{keep(cardsOf(board)[0])}}).want(http.StatusOK)
	if run := a.deliver(id); !strings.Contains(fmt.Sprint(run["problem"]), "A filter that this report uses is not on the dashboard any more") {
		t.Errorf("the run is %v", run)
	}
	if got := a.admin.send("GET", "/api/reports/"+id, nil).want(http.StatusOK).decode(); got["lost_filters"] != 1.0 || len(got["filters"].(object)) != 0 {
		t.Errorf("the report is %v", got)
	}
}

func TestReportsBelongToTheirOwner(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail), func(c *config.Config) { c.ReportsPerUser = 1 })
	connection := a.connection()
	owner, other := a.person("Owner", server.RoleViewer), a.person("Other", server.RoleEditor)
	a.grant(connection, owner, access.View)
	a.grant(connection, other, access.SQL)
	board := a.dashboard(cardFor(a.question(connection, "SELECT 1 AS n")))
	id := owner.report(board["id"], weekly())
	path, list := "/api/reports/"+id, "/api/dashboards/"+board["id"].(string)+"/reports"
	owner.send("POST", list, weekly()).wantError(http.StatusConflict, "too_many_reports")
	for _, r := range []struct {
		method, path string
		body         any
		admin        int
	}{
		{"GET", path, nil, 200}, {"GET", path + "/runs", nil, 200}, {"PUT", path, weekly(), 403}, {"POST", path + "/pause", nil, 403}, {"POST", path + "/resume", nil, 403},
	} {
		other.send(r.method, r.path, r.body).wantError(http.StatusNotFound, "not_found")
		a.admin.send(r.method, r.path, r.body).want(r.admin)
	}
	other.send("DELETE", path, nil).wantError(http.StatusNotFound, "not_found")
	count := func(p *person, path string) int {
		return len(p.send("GET", path, nil).want(http.StatusOK).decode()["reports"].([]any))
	}
	if count(owner, "/api/reports") != 1 || count(other, "/api/reports") != 0 || count(owner, list) != 1 || count(other, list) != 0 || count(a.admin, list) != 1 {
		t.Error("the lists are wrong")
	}
	owner.send("PUT", path, weekly("name", "Other name", "destinations", to("cy@example.com"))).want(http.StatusOK)
	owner.send("PUT", path, weekly("name", "Other name", "destinations", to("cy@example.com"))).want(http.StatusOK) // No change.
	owner.send("POST", path+"/pause", nil).want(http.StatusNoContent)
	owner.send("POST", path+"/resume", nil).want(http.StatusNoContent)
	a.admin.send("DELETE", path, nil).want(http.StatusNoContent)
	var events []string
	for _, event := range a.admin.events("?kind=report") {
		events = append(events, describe(event))
	}
	slices.Reverse(events)
	want := []string{
		"Owner report_created Weekly numbers dashboard:>Dashboard recipients:>email: bo@example.com",
		"Owner report_changed Weekly numbers name recipients:email: bo@example.com>email: cy@example.com",
		"Owner report_paused Other name", "Owner report_resumed Other name", "Admin report_deleted Other name",
	}
	for i := range want {
		if i >= len(events) || strings.Fields(events[i])[1] != strings.Fields(want[i])[1] {
			t.Fatalf("events = %q, want %q", events, want)
		}
	}
	if !strings.Contains(events[1], "cy@example.com") || !strings.Contains(events[0], "Dashboard") {
		t.Errorf("events = %q", events)
	}
	// Whoever deletes the dashboard deletes its reports.
	owner.report(board["id"], weekly())
	a.admin.send("DELETE", "/api/dashboards/"+board["id"].(string), nil).want(http.StatusNoContent)
	if got := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.schedules"); got != 0 {
		t.Errorf("%d schedules are left", got)
	}
}

func TestReportsAreRefused(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	owner := a.person("Owner", server.RoleViewer)
	connection, private := a.connection(), a.connection("name", "Private", "expose_user_identity", true, "default_access", "view")
	open := a.dashboard(object{"kind": "text", "body": "Text", "x": 0, "y": 0, "width": 6, "height": 4})["id"].(string)
	for name, test := range map[string]struct {
		board  string
		report object
		code   string
	}{
		"empty":         {a.dashboard()["id"].(string), weekly(), "report_refused"},
		"no access":     {a.dashboard(cardFor(a.question(connection, "SELECT 1")))["id"].(string), weekly(), "report_refused"},
		"identity":      {a.dashboard(cardFor(a.question(private, "SELECT 1")))["id"].(string), weekly(), "report_refused"},
		"no name":       {open, weekly("name", " "), "invalid_name"},
		"no recipient":  {open, weekly("destinations", to()), "recipients_required"},
		"other domain":  {open, weekly("destinations", to("bo@example.org")), "recipient_not_allowed"},
		"eleven":        {open, weekly("destinations", to(strings.Fields("a@example.com b@example.com c@example.com d@example.com e@example.com f@example.com g@example.com h@example.com i@example.com j@example.com k@example.com")...)), "too_many_destinations"},
		"no Slack":      {open, weekly("destinations", []object{{"channel": "slack", "recipient": "#a"}}), "channel_not_allowed"},
		"too often":     {open, weekly("schedule", object{"frequency": "interval", "interval_minutes": 30}), "invalid_interval_minutes"},
		"no time zone":  {open, weekly("schedule", object{"frequency": "daily", "time": "07:00", "time_zone": "Nowhere"}), "invalid_time_zone"},
		"other filters": {open, weekly("filters", object{"x": "1"}), "unknown_filter"},
	} {
		if got := owner.send("POST", "/api/dashboards/"+test.board+"/reports", test.report); got.status != http.StatusUnprocessableEntity || !strings.Contains(got.body, `"`+test.code+`"`) {
			t.Errorf("%s: %d %s", name, got.status, got.body)
		}
	}
	// The form says it before.
	refused := a.dashboard(cardFor(a.question(private, "SELECT 1")))["id"].(string)
	if got := owner.send("GET", "/api/dashboards/"+refused+"/reports", nil).want(http.StatusOK).decode(); !strings.Contains(fmt.Sprint(got["refusal"]), "shows each person other rows") || got["may_test"] != true {
		t.Errorf("the form gets %v", got)
	}
	if got := owner.send("GET", "/api/dashboards/"+open+"/reports", nil).want(http.StatusOK).decode(); got["refusal"] != nil {
		t.Errorf("the form gets %v", got)
	}
}

func TestReportIsTriedBefore(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	connection := a.connection()
	owner := a.person("Owner", server.RoleViewer)
	a.grant(connection, owner, access.View)
	board := a.dashboard(at0(cardFor(a.question(connection, "SELECT 5 AS n, 'x' AS t", "name", "Good")), 0), at0(cardFor(a.question(connection, "SELECT 1/0", "name", "Broken")), 4))
	path := "/api/dashboards/" + board["id"].(string) + "/reports"
	// Recipients are not needed yet.
	draft := weekly("include_files", true, "destinations", to())
	var preview struct {
		Title, HTML, Text string
		Files             []struct {
			Name  string
			Bytes int
		}
		Omitted []struct{ Title, Reason string }
	}
	if err := json.Unmarshal([]byte(owner.send("POST", path+"/preview", draft).want(http.StatusOK).body), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Title != "Weekly numbers" || !strings.Contains(preview.HTML, "<h2") || !strings.Contains(preview.Text, "1 of 2 cards is missing.") ||
		len(preview.Files) != 1 || preview.Files[0].Name != "Good.csv" || preview.Files[0].Bytes != len("n,t\r\n5,x\r\n") ||
		len(preview.Omitted) != 1 || preview.Omitted[0].Title != "Broken" || !strings.Contains(preview.Omitted[0].Reason, "22012") {
		t.Errorf("the preview is %+v", preview)
	}
	if len(mail.Messages()) != 0 {
		t.Error("the preview was sent")
	}
	owner.send("POST", path+"/test", draft).want(http.StatusNoContent)
	if got := mail.Messages(); len(got) != 1 || got[0].To != "TO:<"+owner.email+">" || !strings.Contains(got[0].Content, "Subject: Test: Weekly numbers") {
		t.Errorf("the test is %v", got)
	}
	if events := a.admin.events("?kind=report"); len(events) != 1 || events[0]["action"] != "report_tested" {
		t.Errorf("events = %v", events)
	}
	if got := scan[int](t, a.metadata, "SELECT (SELECT count(*) FROM plotgres.reports) + (SELECT count(*) FROM plotgres.report_contents) + (SELECT count(*) FROM plotgres.deliveries)"); got != 0 {
		t.Errorf("%d records are left", got)
	}
	a.exec("UPDATE plotgres.users SET email = 'owner@example.org' WHERE id = $1", owner.id)
	owner.send("POST", path+"/test", draft).wantError(http.StatusUnprocessableEntity, "email_failed")
}

// A database that is away for a moment does not make a report incomplete.
func TestReportIsTriedAgain(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	connection := a.connection()
	board := a.dashboard(cardFor(a.question(connection, "SELECT 1 AS n")))
	id := a.admin.report(board["id"], weekly())
	a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "port", 1)).want(http.StatusOK)
	waits := func(failures int) func() bool {
		return func() bool {
			return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.schedule_runs WHERE status = 'waiting' AND failures = $1", failures) == 1
		}
	}
	a.runDue(waits(1))
	if got := len(a.admin.reportRuns(id)); got != 0 || a.contents() != 0 {
		t.Errorf("%d runs after the first attempt", got)
	}
	a.exec("UPDATE plotgres.schedule_runs SET failures = 4")
	a.exec("UPDATE plotgres.schedules SET due_at = now()")
	a.runJobs(func() bool { return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.report_runs") == 1 })
	if run := a.admin.reportRuns(id)[0]; run["problem"] != nil || run["missing"] != 1.0 {
		t.Errorf("the last attempt is %v", run)
	}
}

func TestReportsHaveALimitOfMessages(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	board := a.dashboard(cardFor(a.question(a.connection(), "SELECT 1 AS n")))
	id := a.admin.report(board["id"], weekly("destinations", to("a@example.com", "b@example.com")))
	a.exec(`INSERT INTO plotgres.deliveries (channel, kind, user_id, subject_id, recipient, expires_at, status, finished_at)
		SELECT 'email', 'report', $1, gen_random_uuid(), 'x@example.com', now(), 'sent', now() FROM generate_series(1, 199)`, a.admin.id)
	if run := a.deliver(id); run["dropped"] != 1.0 || run["problem"] != nil || len(run["messages"].([]any)) != 1 {
		t.Errorf("the run is %v", run)
	}
	if run := a.deliver(id); run["dropped"] != 2.0 || !strings.Contains(fmt.Sprint(run["problem"]), "200 messages a day") {
		t.Errorf("the next run is %v", run)
	}
}

// The body of a request can arrive long after the session was checked.
func TestReportIsNotMadeAfterTheAccessEnded(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	connection := a.connection()
	path := "/api/dashboards/" + a.dashboard(cardFor(a.question(connection, "SELECT 1 AS n")))["id"].(string) + "/reports"
	for sql, want := range map[string]int{
		"DELETE FROM plotgres.sessions WHERE user_id = $1":                         http.StatusUnauthorized,
		"UPDATE plotgres.connection_grants SET access = 'none' WHERE user_id = $1": http.StatusUnprocessableEntity,
	} {
		for _, end := range []string{"", "/test"} {
			person := a.person("Person", server.RoleEditor)
			a.grant(connection, person, access.View)
			person.sendLate("POST", path+end, weekly(), func() { a.exec(sql, person.id) }).want(want)
		}
	}
	if got := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.reports"); got != 0 || len(mail.Messages()) != 0 {
		t.Errorf("%d reports, %d messages", got, len(mail.Messages()))
	}
}

// The name of a card that is missing belongs to its connection too.
func TestNamesOfMissingCardsNeedTheAccess(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	open, closing := a.connection(), a.connection("name", "Closing")
	owner := a.person("Owner", server.RoleViewer)
	a.grant(open, owner, access.View)
	a.grant(closing, owner, access.View)
	broken := a.question(closing, "SELECT 1/0", "name", "Secret layoffs")
	board := a.dashboard(at0(cardFor(a.question(open, "SELECT 1 AS n")), 0), at0(cardFor(broken), 4))
	id := owner.report(board["id"], weekly())
	if run := a.deliver(id); run["missing"] != 1.0 || a.contents() != 3 {
		t.Fatalf("the run is %v", run)
	}
	a.grant(closing, owner, access.None)
	a.post()
	a.awaitSent()
	if got := mail.Messages(); len(got) != 0 || a.contents() != 0 {
		t.Errorf("%d messages, %d parts", len(got), a.contents())
	}

	// While a query before it runs.
	a.grant(closing, owner, access.View)
	slow, unlock := a.lock(4721)
	board = a.dashboard(at0(cardFor(a.question(open, slow)), 0), at0(cardFor(broken), 4))
	owner.send("DELETE", "/api/reports/"+id, nil).want(http.StatusNoContent)
	owner.report(board["id"], weekly())
	a.runDue(func() bool {
		if scan[int](t, a.data, "SELECT count(*) FROM pg_stat_activity WHERE usename = $1 AND state = 'active'", a.reader) == 1 {
			a.grant(closing, owner, access.None)
			unlock()
		}
		return a.nothingDue()
	})
	a.awaitSent()
	if got := mail.Messages(); len(got) != 1 || strings.Contains(got[0].Content, "layoffs") || !strings.Contains(got[0].Content, "A card that cannot be shown") {
		t.Errorf("the messages are %v", got)
	}
}
