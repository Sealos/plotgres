//go:build integration

package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

// reportOf returns a report from the list of a person.
func (p *person) reportOf(id string) object {
	p.a.t.Helper()
	for _, r := range p.send("GET", "/api/reports", nil).want(http.StatusOK).decode()["reports"].([]any) {
		if r.(object)["id"] == id {
			return r.(object)
		}
	}
	p.a.t.Fatal("the report is not in the list")
	return nil
}

func (a *api) problemOf(id string) string {
	a.t.Helper()
	problem, _ := a.admin.reportRuns(id)[0]["problem"].(string)
	return problem
}

func TestReportsOfTheArchiveStandStill(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	connection := a.connection()
	owner, colleague := a.sql(connection, "Owner"), a.sql(connection, "Colleague")
	question := owner.questionIn("", connection)
	dashboard, other := owner.dashboardIn("", cardFor(question)), owner.dashboardIn("", cardFor(question))
	report, paused, running := colleague.report(dashboard, weekly()), colleague.report(dashboard, weekly("name", "Paused")), colleague.report(other, weekly("name", "Other"))
	colleague.send("POST", "/api/reports/"+paused+"/pause", nil).want(http.StatusNoContent)
	a.runDue(func() bool { return len(a.admin.reportRuns(report)) == 1 && len(a.admin.reportRuns(running)) == 1 })
	if a.contents() != 4 {
		t.Fatalf("%d parts wait", a.contents())
	}

	owner.send("DELETE", "/api/dashboards/"+dashboard, nil).want(http.StatusNoContent)
	if a.contents() != 2 {
		t.Errorf("%d parts wait, and those of the other dashboard are 2", a.contents())
	}
	for _, r := range []object{colleague.reportOf(report), colleague.send("GET", "/api/reports/"+report, nil).want(http.StatusOK).decode()} {
		if r["dashboard"] != nil || r["paused"].(object)["by"] != "archive" || r["paused"].(object)["reason"] != "Its dashboard is in the archive." {
			t.Errorf("the report is %v", r)
		}
	}
	if body := colleague.send("GET", "/api/reports", nil).body; strings.Count(body, "Private plans") != 1 { // The other one.
		t.Errorf("the list names what is in the archive: %s", body)
	}
	colleague.reportRuns(report) // Its history is still there.
	a.post()
	a.runDue(func() bool { return len(a.admin.reportRuns(running)) == 2 })
	a.awaitSent()
	if got := titles(mail); slices.ContainsFunc(got, func(title string) bool { return title != "bo Other" }) || len(a.admin.reportRuns(report)) != 1 {
		t.Errorf("messages = %q, and the report ran %d times", got, len(a.admin.reportRuns(report)))
	}

	a.exec("UPDATE plotgres.schedules SET next_run_at = now() - interval '15 days', due_at = now() - interval '15 days', updated_at = now() - interval '20 days' WHERE id = $1", report)
	// Otherwise the earlier run would be the newer one.
	a.exec("UPDATE plotgres.report_runs SET scheduled_for = scheduled_for - interval '30 days' WHERE report_id = $1", report)
	owner.send("POST", "/api/library/restore", these(ref("dashboard", dashboard))).want(http.StatusNoContent)
	if by := colleague.reportOf(paused)["paused"].(object)["by"]; by != "owner" {
		t.Errorf("the report that was paused before is paused by %v", by)
	}
	if r := colleague.reportOf(report); r["paused"] != nil || r["dashboard"].(object)["id"] != dashboard {
		t.Errorf("the report is %v", r)
	}
	// Once for the times that it missed there, and once for the latest.
	a.runJobs(func() bool { return len(a.admin.reportRuns(report)) == 3 })
	missed := slices.ContainsFunc(a.admin.reportRuns(report), func(run object) bool {
		return run["missed"] == true && strings.Contains(run["problem"].(string), "in the archive")
	})
	if !missed {
		t.Errorf("the history does not say why times are missing: %v", a.admin.reportRuns(report))
	}
	a.awaitSent()
	if got := titles(mail); !slices.Contains(got, "bo Weekly numbers") || slices.Contains(got, "bo Paused") {
		t.Errorf("messages = %q", got)
	}
}

// Only its owner sends what is private, also if an administrator can open it.
func TestReportsOfAPrivateDashboard(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	connection := a.connection()
	owner, colleague := a.sql(connection, "Owner"), a.sql(connection, "Colleague")
	question := owner.questionIn("", connection)
	dashboard := owner.dashboardIn("", cardFor(question))
	reports := map[*person]string{
		owner: owner.report(dashboard, weekly("name", "Mine")), colleague: colleague.report(dashboard, weekly("name", "Theirs")), a.admin: a.admin.report(dashboard, weekly("name", "Admins")),
	}
	a.runDue(a.nothingDue)
	if a.contents() != 6 {
		t.Fatalf("%d parts wait", a.contents())
	}

	// What waits is checked again when it is sent.
	both := []object{ref("dashboard", dashboard), ref("question", question)}
	owner.send("POST", "/api/library/move", moveTo(library.Personal, both...)).want(http.StatusNoContent)
	a.post()
	a.awaitMail(mail, "bo Mine")
	if a.contents() != 0 {
		t.Errorf("%d parts are left", a.contents())
	}

	a.runDue(a.nothingDue)
	a.awaitMail(mail, "bo Mine", "bo Mine")
	for who, problem := range map[*person]string{owner: "", colleague: "private to someone else now", a.admin: "only they can send it"} {
		if got := a.problemOf(reports[who]); got != problem && (problem == "" || !strings.Contains(got, problem)) {
			t.Errorf("the problem of %s is %q", who.id, got)
		}
	}
	if r := colleague.reportOf(reports[colleague]); r["dashboard"] != nil {
		t.Errorf("a colleague still sees %v", r["dashboard"])
	}
	for _, path := range []string{"", "/runs"} {
		if body := colleague.send("GET", "/api/reports/"+reports[colleague]+path, nil).want(http.StatusOK).body; strings.Contains(body, "Private plans") {
			t.Errorf("%s names the dashboard: %s", path, body)
		}
	}
	colleague.send("PUT", "/api/reports/"+reports[colleague], weekly()).wantError(http.StatusNotFound, "not_found")
	for _, path := range []string{"", "/preview", "/test"} {
		a.admin.send("POST", "/api/dashboards/"+dashboard+"/reports"+path, weekly()).wantError(http.StatusUnprocessableEntity, "report_refused")
	}
	if refusal, _ := a.admin.send("GET", "/api/dashboards/"+dashboard+"/reports", nil).want(http.StatusOK).decode()["refusal"].(string); !strings.Contains(refusal, "private to someone else") {
		t.Errorf("an administrator reads %q", refusal)
	}

	owner.send("POST", "/api/library/move", moveTo(library.Top, both...)).want(http.StatusNoContent)
	a.runDue(a.nothingDue)
	a.awaitMail(mail, "bo Mine", "bo Mine", "bo Mine", "bo Theirs", "bo Admins")
}

// An administrator can take a private dashboard without its private question, and may still not send that.
func TestAReportHasNoQuestionThatIsPrivateToOthers(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	connection := a.connection()
	owner := a.sql(connection, "Owner")
	question := owner.questionIn(library.Personal, connection)
	dashboard := owner.dashboardIn(library.Personal, cardFor(question), at0(cardFor(a.question(connection, "SELECT 2 AS left_over")), 4))
	a.admin.send("POST", "/api/library/transfer", object{"items": []object{ref("dashboard", dashboard)}, "owner_id": a.admin.id}).want(http.StatusNoContent)
	id := a.admin.report(dashboard, weekly())
	if run := a.deliver(id); run["problem"] != nil || run["missing"] != 1.0 {
		t.Errorf("the run is %v", run)
	}
	a.post()
	a.awaitMail(mail, "bo Weekly numbers")
	wantTexts(t, "the email", readable(t, mail.Messages()[0]), []string{"left_over", "A card that cannot be shown"}, []string{"\nn: 1"})
}

// A question in the archive is missing in a report, and what waited with its rows is not sent.
func TestAQuestionLeavesAReport(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	connection := a.connection()
	owner := a.sql(connection, "Owner")
	gone := a.question(connection, "SELECT 1 AS gone", "name", "Secret name")
	board := a.dashboard(cardFor(gone), at0(cardFor(a.question(connection, "SELECT 2 AS left_over")), 4))
	id := owner.report(board["id"], weekly())
	if run := a.deliver(id); run["problem"] != nil || a.contents() != 3 {
		t.Fatalf("%d parts of %v", a.contents(), run)
	}
	a.admin.send("DELETE", "/api/questions/"+gone, nil).want(http.StatusNoContent)
	a.post()
	a.awaitSent()
	if got := titles(mail); len(got) != 0 || a.contents() != 0 {
		t.Errorf("messages = %q, and %d parts are left", got, a.contents())
	}
	if run := a.deliver(id); run["missing"] != 1.0 || !strings.Contains(fmt.Sprint(run["omitted"]), "Its question is in the archive.") {
		t.Errorf("the run is %v", run)
	}
	a.awaitMail(mail, "bo Weekly numbers")
	wantTexts(t, "the email", readable(t, mail.Messages()[0]), []string{"left_over", "Its question is in the archive."}, []string{"Secret name", "gone"})
}

func TestUsageHasAlertsAndReports(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withMail((&testsmtp.Server{}).Start(t)))
	connection := a.connection()
	owner, colleague, viewer := a.sql(connection, "Owner"), a.sql(connection, "Colleague"), a.person("Viewer", server.RoleViewer)
	a.grant(connection, viewer, "view")
	question := owner.questionIn("", connection)
	dashboard := owner.dashboardIn("", cardFor(question))
	alert, report := colleague.alert(question, returnsRows), colleague.report(dashboard, weekly())
	for _, test := range []struct {
		who  *person
		mine bool
	}{{owner, false}, {colleague, true}, {viewer, false}, {a.admin, true}} {
		for path, want := range map[string][2]string{"/api/questions/" + question: {"alerts", alert}, "/api/dashboards/" + dashboard: {"reports", report}} {
			got := test.who.send("GET", path+"/usage", nil).want(http.StatusOK).decode()
			mine := got[want[0]].([]any)
			if (len(mine) == 1) != test.mine || test.mine && mine[0].(object)["id"] != want[1] {
				t.Errorf("%s finds %v", path, got)
			}
		}
	}
}
