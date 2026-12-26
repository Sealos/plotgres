//go:build integration

package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

func these(items ...object) object { return object{"items": items} }

func (p *person) archived() []object {
	p.a.t.Helper()
	var items []object
	for _, item := range p.send("GET", "/api/library/archive", nil).want(http.StatusOK).decode()["items"].([]any) {
		items = append(items, item.(object))
	}
	return items
}

// destroy deletes something for good, which only what is in the archive can be.
func (p *person) destroy(kind, id string) {
	p.a.t.Helper()
	p.send("DELETE", "/api/"+kind+"s/"+id, nil).want(http.StatusNoContent)
	p.send("POST", "/api/library/delete", these(ref(kind, id))).want(http.StatusNoContent)
}

// What is deleted counts as gone everywhere, and comes back with everything that belongs to it.
func TestArchiveAndRestore(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withMail((&testsmtp.Server{}).Start(t)))
	a.execData("CREATE TABLE counter AS SELECT 12 AS n; GRANT SELECT ON counter TO " + a.reader)
	connection := a.connection()
	editor, colleague := a.sql(connection, "Editor"), a.sql(connection, "Colleague")
	folder := editor.folder("Sales", nil)
	question := editor.send("POST", "/api/questions", questionOn(connection, "SELECT n FROM counter", "name", "Secret name", "folder_id", folder, "tags", []string{"money"})).want(http.StatusCreated).id()
	dashboard := editor.send("POST", "/api/dashboards", object{"name": "D", "cards": []object{with(cardFor(question), "title", "Secret title")}}).want(http.StatusCreated).id()
	editor.schedule(question, daily)
	paused := editor.schedule(a.question(connection, "SELECT 2"), daily)
	alert := colleague.alert(question, alertWhen(above10, "destinations", to("bo@example.com")))
	colleague.send("POST", "/api/questions/"+question+"/run", object{}).want(http.StatusOK)
	a.await("a stored result", func() bool { return a.storedResults() == 1 })

	editor.send("DELETE", "/api/questions/"+question, nil).want(http.StatusNoContent)
	for _, path := range []string{"", "/schedule", "/alerts", "/usage"} {
		for _, who := range []*person{editor, a.admin} {
			who.send("GET", "/api/questions/"+question+path, nil).wantError(http.StatusNotFound, "not_found")
		}
	}
	editor.send("DELETE", "/api/questions/"+question, nil).wantError(http.StatusNotFound, "not_found")
	editor.send("POST", "/api/library/move", moveTo(library.Top, ref("question", question))).wantError(http.StatusNotFound, "not_found")
	shown := colleague.send("GET", "/api/dashboards/"+dashboard, nil).want(http.StatusOK)
	if card := cardsOf(shown.decode())[0]; card["status"] != "question_archived" || strings.Contains(shown.body, "Secret") {
		t.Errorf("the card is %v", card)
	}
	if status := cardsOf(a.person("Stranger", server.RoleEditor).send("GET", "/api/dashboards/"+dashboard, nil).decode())[0]["status"]; status != "no_access" {
		t.Errorf("for a stranger the card is %v", status)
	}
	card := cardsOf(shown.decode())[0]["id"].(string)
	colleague.send("POST", "/api/dashboards/"+dashboard+"/cards/"+card+"/run", object{}).wantError(http.StatusNotFound, "not_found")
	if body := colleague.send("GET", "/api/executions", nil).body + colleague.send("GET", "/api/alerts", nil).body; strings.Contains(body, "Secret") {
		t.Errorf("the history or the alerts name it: %s", body)
	}
	if by := colleague.alertOf(alert)["paused"].(object)["by"]; by != "archive" {
		t.Errorf("the alert is paused by %v", by)
	}
	if n := a.storedResults(); n != 0 {
		t.Errorf("%d results are still stored", n)
	}
	// Nothing about it runs. The other schedule shows that jobs do.
	before := a.executions()
	a.runDue(func() bool { return a.executions() > before })
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions WHERE question_id = $1 AND scheduled", question); n != 0 {
		t.Errorf("it ran %d times", n)
	}
	_ = paused

	a.admin.send("DELETE", "/api/connections/"+connection, nil).wantError(http.StatusConflict, "connection_in_use")
	if items := editor.archived(); len(items) != 1 || items[0]["name"] != "Secret name" || items[0]["archived_by"].(object)["name"] != "Editor" {
		t.Errorf("the archive has %v", items)
	}
	viewing := a.person("Viewing", server.RoleEditor)
	a.grant(connection, viewing, access.View)
	if items := viewing.archived(); len(items) != 0 {
		t.Errorf("someone who may not edit it finds %v", items)
	}
	viewing.send("POST", "/api/library/restore", these(ref("question", question))).wantError(http.StatusForbidden, "forbidden")

	// Its folder went meanwhile, so it is where the contents of that went.
	editor.send("DELETE", "/api/folders/"+folder+"?contents=move", nil).want(http.StatusNoContent)
	colleague.send("POST", "/api/library/restore", these(ref("question", question))).want(http.StatusNoContent)
	if got := colleague.listed("question", question); got["folder_id"] != library.Top || fmt.Sprint(got["tags"]) != "[money]" {
		t.Errorf("restored: %v", got)
	}
	if status := cardsOf(colleague.send("GET", "/api/dashboards/"+dashboard, nil).decode())[0]["status"]; status != "ready" {
		t.Errorf("the card is %v", status)
	}
	if last := a.check(alert); last["state"] != "triggered" {
		t.Errorf("the alert found %v", last)
	}
	if editor.send("GET", "/api/questions/"+question+"/schedule", nil).decode()["paused"] != nil {
		t.Error("the schedule is still paused")
	}
}

// Deleting for good is possible only in the archive, and takes everything along.
func TestDeletingForGood(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withMail((&testsmtp.Server{}).Start(t)))
	connection := a.connection()
	owner, colleague := a.sql(connection, "Owner"), a.sql(connection, "Colleague")
	question := owner.questionIn("", connection)
	dashboard := owner.dashboardIn("", cardFor(question))
	owner.schedule(question, daily)
	colleague.alert(question, returnsRows)
	both := these(ref("question", question), ref("dashboard", dashboard))
	owner.send("POST", "/api/library/delete", both).wantError(http.StatusNotFound, "not_found")
	colleague.send("POST", "/api/library/archive", both).want(http.StatusNoContent)
	if len(colleague.archived()) != 2 {
		t.Error("the archive does not have both")
	}
	colleague.send("POST", "/api/library/delete", both).wantError(http.StatusForbidden, "not_owner")
	owner.send("POST", "/api/library/delete", both).want(http.StatusNoContent)
	if n := scan[int](t, a.metadata, "SELECT (SELECT count(*) FROM plotgres.questions) + (SELECT count(*) FROM plotgres.dashboards) + (SELECT count(*) FROM plotgres.schedules)"); n != 0 {
		t.Errorf("%d things are left", n)
	}
	a.admin.send("DELETE", "/api/connections/"+connection, nil).want(http.StatusNoContent)
}

func TestPrivacyOfTheArchive(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	owner, colleague := a.sql(connection, "Owner"), a.sql(connection, "Colleague")
	private, shared := owner.questionIn(library.Personal, connection), owner.questionIn("", connection)
	own, team := owner.dashboardIn(library.Personal, cardFor(private)), owner.dashboardIn("", cardFor(shared))
	owner.send("POST", "/api/library/archive", these(ref("question", private), ref("dashboard", team))).want(http.StatusNoContent)
	if items := colleague.archived(); len(items) != 1 || items[0]["id"] != team {
		t.Errorf("the archive of a colleague has %v", items)
	}
	if len(owner.archived()) != 2 || len(a.admin.archived()) != 2 {
		t.Error("the owner and the administrator do not have both")
	}
	colleague.send("POST", "/api/library/restore", these(ref("question", private))).wantError(http.StatusNotFound, "not_found")
	// Restoring the dashboard would show a private question to others.
	owner.send("POST", "/api/library/move", moveTo(library.Personal, ref("question", shared))).wantError(http.StatusConflict, "on_shared_dashboard")
	// The question on the dashboard is in the archive, so it can be shared, and the question cannot come back then.
	owner.send("POST", "/api/library/move", moveTo(library.Top, ref("dashboard", own))).want(http.StatusNoContent)
	owner.send("POST", "/api/library/restore", these(ref("question", private))).wantError(http.StatusConflict, "restored_question_private")
	owner.send("PUT", "/api/dashboards/"+own, object{"name": "D", "version": 1, "cards": []any{}}).want(http.StatusOK)
	owner.send("POST", "/api/library/restore", these(ref("question", private))).want(http.StatusNoContent)
}

// A private question can come back to a dashboard that was shared meanwhile. The person decides what gives way.
func TestRestoringAPrivateQuestionOfASharedDashboard(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	owner, colleague := a.sql(connection, "Owner"), a.sql(connection, "Colleague")
	folder := owner.folder("Sales", nil)
	prepare := func() (question, dashboard string) {
		question = owner.questionIn(library.Personal, connection)
		dashboard = owner.dashboardIn(library.Personal, cardFor(question), object{"kind": "text", "body": "Stays", "x": 0, "y": 9, "width": 4, "height": 2})
		owner.send("DELETE", "/api/questions/"+question, nil).want(http.StatusNoContent)
		owner.send("POST", "/api/library/move", moveTo(folder, ref("dashboard", dashboard))).want(http.StatusNoContent)
		return question, dashboard
	}
	restore := func(question, choice string) answer {
		return owner.send("POST", "/api/library/restore", with(these(ref("question", question)), "private_questions", choice))
	}

	question, dashboard := prepare()
	refused := restore(question, "")
	refused.wantError(http.StatusConflict, "restored_question_private")
	if !strings.Contains(refused.body, "was shared in the meantime") || strings.Contains(refused.body, "before you make it private") {
		t.Errorf("the refusal is %s", refused.body)
	}
	restore(question, "other").wantError(http.StatusUnprocessableEntity, "invalid_private_questions")
	if len(owner.archived()) != 1 {
		t.Error("a refusal restored it")
	}
	restore(question, "share").want(http.StatusNoContent)
	if got := colleague.listed("question", question); got == nil || got["folder_id"] != folder {
		t.Errorf("the shared question is %v", got)
	}
	if status := cardsOf(colleague.send("GET", "/api/dashboards/"+dashboard, nil).decode())[0]["status"]; status != "ready" {
		t.Errorf("the card is %v", status)
	}

	question, dashboard = prepare()
	before := colleague.send("GET", "/api/dashboards/"+dashboard, nil).decode()
	restore(question, "remove").want(http.StatusNoContent)
	if got := owner.listed("question", question); got == nil || got["folder_id"] != library.Personal || colleague.listed("question", question) != nil {
		t.Errorf("the private question is %v", got)
	}
	after := colleague.send("GET", "/api/dashboards/"+dashboard, nil).decode()
	if cards := cardsOf(after); len(cards) != 1 || cards[0]["body"] != "Stays" || after["version"].(float64) != before["version"].(float64)+1 {
		t.Errorf("the dashboard is %v", after)
	}
}

// A folder can be deleted with what is in it, except for what the person may not delete.
func TestArchivingAFolder(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection, hidden := a.connection(), a.connection()
	editor := a.sql(connection, "Editor")
	outer := editor.folder("Outer", nil)
	inner := editor.folder("Inner", outer)
	deep := editor.folder("Deep", inner)
	question, secret := editor.questionIn(deep, connection), a.question(hidden, "SELECT 1", "folder_id", inner)
	dashboard := editor.dashboardIn(outer)
	editor.send("DELETE", "/api/folders/"+outer+"?contents=archive", nil).want(http.StatusNoContent)
	if got := fmt.Sprint(editor.paths()); got != "[Team]" {
		t.Errorf("folders = %s", got)
	}
	if items := editor.archived(); len(items) != 2 {
		t.Errorf("the archive has %v", items)
	}
	if got := a.admin.listed("question", secret); got == nil || got["folder_id"] != library.Top {
		t.Errorf("what the person may not see is %v", got)
	}
	editor.send("POST", "/api/library/restore", these(ref("question", question), ref("dashboard", dashboard))).want(http.StatusNoContent)
	if got := editor.listed("question", question)["folder_id"]; got != library.Top {
		t.Errorf("restored into %v", got)
	}
}

// What stands still, or what its owner cannot find any more to remove it, does not use up the limits.
func TestLimitsCountOnlyWhatTheOwnerCanSee(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withMail((&testsmtp.Server{}).Start(t)), func(c *config.Config) { c.SchedulesPerUser, c.AlertsPerUser = 1, 1 })
	connection, other := a.connection(), a.connection()
	owner := a.sql(connection, "Owner")
	a.grant(other, owner, access.SQL)
	use := func(connection string) (question string) {
		question = a.question(connection, "SELECT 1 AS n")
		owner.schedule(question, daily)
		owner.alert(question, returnsRows)
		return question
	}
	full := func(when string) {
		next := "/api/questions/" + a.question(connection, "SELECT 2 AS n")
		if got := owner.send("PUT", next+"/schedule", daily).failure(); !strings.Contains(got, "too_many_schedules") {
			t.Errorf("%s: %s", when, got)
		}
		if got := owner.send("POST", next+"/alerts", returnsRows).failure(); !strings.Contains(got, "too_many_alerts") {
			t.Errorf("%s: %s", when, got)
		}
	}
	question := use(connection)
	full("at first")
	a.admin.send("DELETE", "/api/questions/"+question, nil).want(http.StatusNoContent)
	question = use(connection)
	full("after one went to the archive")
	a.admin.send("POST", "/api/library/move", moveTo(library.Personal, ref("question", question))).want(http.StatusNoContent)
	use(other)
	full("after one became private to someone else")
	a.grant(other, owner, access.None)
	use(connection)
	full("after the access to one ended")
}

func TestFavouritesUsageAndAuthors(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	owner, colleague := a.sql(connection, "Owner"), a.sql(connection, "Colleague")
	question := owner.questionIn("", connection)
	seen, hidden := owner.dashboardIn("", cardFor(question)), owner.dashboardIn(library.Personal, cardFor(question))
	usage := func(p *person) string {
		var ids []string
		for _, d := range p.send("GET", "/api/questions/"+question+"/usage", nil).want(http.StatusOK).decode()["dashboards"].([]any) {
			ids = append(ids, d.(object)["id"].(string))
		}
		return strings.Join(ids, " ")
	}
	if got := usage(colleague); got != seen {
		t.Errorf("a colleague finds %s", got)
	}
	if got := usage(owner); !strings.Contains(got, seen) || !strings.Contains(got, hidden) {
		t.Errorf("the owner finds %s", got)
	}
	empty := owner.send("POST", "/api/dashboards", object{"name": "Empty", "cards": []object{}}).want(http.StatusCreated).id()
	if colleague.listed("dashboard", seen)["has_questions"] != true || owner.listed("dashboard", empty)["has_questions"] != false {
		t.Error("the list does not say which dashboard has a question")
	}
	mark := func(p *person, kind, id string, on bool) {
		p.send("POST", "/api/library/favourite", with(ref(kind, id), "favourite", on)).want(http.StatusNoContent)
	}
	for range 2 {
		mark(colleague, "question", question, true)
	}
	mark(colleague, "dashboard", seen, true)
	if colleague.listed("question", question)["favourite"] != true || colleague.listed("dashboard", seen)["favourite"] != true || owner.listed("question", question)["favourite"] != false {
		t.Error("the favourites are wrong")
	}
	mark(colleague, "question", question, false)
	if colleague.listed("question", question)["favourite"] != false {
		t.Error("it is still a favourite")
	}
	colleague.send("PUT", "/api/questions/"+question, questionOn(connection, "SELECT 3", "version", 1)).want(http.StatusOK)
	if q := owner.listed("question", question); q["updated_by"].(object)["name"] != "Colleague" || q["owner"].(object)["name"] != "Owner" || q["created_by"].(object)["name"] != "Owner" {
		t.Errorf("the question is %v", q)
	}
	if d := owner.listed("dashboard", seen); d["updated_by"].(object)["name"] != "Owner" {
		t.Errorf("the dashboard is %v", d)
	}
}

// A run ends when its question goes to the archive, and stores nothing there.
func TestARunThatEndsInTheArchive(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.work()
	connection := a.connection()
	question := a.question(connection, "SELECT 1 FROM pg_sleep(60)")
	a.admin.schedule(question, daily)
	running := a.admin.start(t.Context(), "POST", "/api/questions/"+question+"/run", object{})
	a.awaitActive(1)
	a.admin.send("DELETE", "/api/questions/"+question, nil).want(http.StatusNoContent)
	archived := time.Now()
	if r := parse(t, readAll(t, running)); r.failure() == nil || time.Since(archived) > 30*time.Second {
		t.Errorf("the run ended after %s with %v", time.Since(archived), r.last)
	}
	a.await("the end of the execution", func() bool {
		return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions WHERE status = 'running'") == 0
	})
	a.admin.send("POST", "/api/library/restore", these(ref("question", question))).want(http.StatusNoContent)
	if n := a.storedResults(); n != 0 {
		t.Errorf("%d results are stored", n)
	}
}
