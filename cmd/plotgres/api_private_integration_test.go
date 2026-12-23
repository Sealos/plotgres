//go:build integration

package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

const missingID = "00000000-0000-4000-8000-00000000000f"

// sql returns an editor who may do everything with a connection.
func (a *api) sql(connection, name string) *person {
	a.t.Helper()
	p := a.person(name, server.RoleEditor)
	a.grant(connection, p, access.SQL)
	return p
}

func (p *person) dashboardIn(folder string, cards ...object) string {
	p.a.t.Helper()
	return p.send("POST", "/api/dashboards", object{"name": "Private plans", "folder_id": folder, "cards": append([]object{}, cards...)}).want(http.StatusCreated).id()
}

func (p *person) questionIn(folder, connection string) string {
	p.a.t.Helper()
	return p.send("POST", "/api/questions", questionOn(connection, "SELECT 1 AS n", "name", "Private plans", "folder_id", folder)).want(http.StatusCreated).id()
}

// failure is what somebody can learn from a refusal.
func (r answer) failure() string {
	r.t.Helper()
	failure := r.decode()["error"].(object)
	return fmt.Sprint(r.status, failure["code"], failure["message"])
}

// Nobody but the owner and administrators can tell a private item from one that does not exist.
func TestPrivateItemsAreHidden(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withMail((&testsmtp.Server{}).Start(t)), publicLinksOn, tokensOn)
	connection := a.connection()
	owner, colleague := a.sql(connection, "Owner"), a.sql(connection, "Colleague")
	question := owner.questionIn(library.Personal, connection)
	dashboard := owner.dashboardIn(library.Personal, cardFor(question))
	card := cardsOf(owner.send("GET", "/api/dashboards/"+dashboard, nil).want(http.StatusOK).decode())[0]["id"].(string)
	schedule := owner.schedule(question, daily)
	if schedule["schedule"] == nil {
		t.Errorf("a private question has no schedule: %v", schedule)
	}
	for _, test := range []struct {
		method, path, id string
		body             any
	}{
		{"GET", "/api/questions/ID", question, nil},
		{"PUT", "/api/questions/ID", question, questionOn(connection, "SELECT 1", "version", 1)},
		{"DELETE", "/api/questions/ID", question, nil},
		{"POST", "/api/questions/ID/run", question, object{}},
		{"POST", "/api/questions/ID/run", question, object{"stored": true}},
		{"POST", "/api/questions/ID/export", question, object{}},
		{"GET", "/api/questions/ID/schedule", question, nil},
		{"PUT", "/api/questions/ID/schedule", question, daily},
		{"DELETE", "/api/questions/ID/schedule", question, nil},
		{"GET", "/api/questions/ID/usage", question, nil},
		{"GET", "/api/questions/ID/alerts", question, nil},
		{"POST", "/api/questions/ID/alerts", question, returnsRows},
		{"POST", "/api/questions/ID/alerts/test", question, object{"condition": object{"kind": "rows"}}},
		{"GET", "/api/dashboards/ID", dashboard, nil},
		{"PUT", "/api/dashboards/ID", dashboard, object{"name": "New", "version": 7, "cards": []any{}}},
		{"DELETE", "/api/dashboards/ID", dashboard, nil},
		{"GET", "/api/dashboards/ID/usage", dashboard, nil},
		{"GET", "/api/dashboards/ID/share-links", dashboard, nil},
		{"POST", "/api/dashboards/ID/share-links", dashboard, object{}},
		{"GET", "/api/dashboards/ID/reports", dashboard, nil},
		{"POST", "/api/dashboards/ID/reports", dashboard, weekly()},
		{"POST", "/api/dashboards/ID/reports/preview", dashboard, weekly()},
		{"POST", "/api/dashboards/ID/reports/test", dashboard, weekly()},
		{"POST", "/api/dashboards/ID/cards/" + card + "/run", dashboard, object{}},
		{"POST", "/api/library/move", question, object{"items": []object{ref("question", "ID")}, "folder_id": library.Top}},
		{"POST", "/api/library/move", dashboard, object{"items": []object{ref("dashboard", "ID")}, "folder_id": library.Top, "with_questions": true}},
		{"POST", "/api/library/archive", question, object{"items": []object{ref("question", "ID")}}},
		{"POST", "/api/library/restore", dashboard, object{"items": []object{ref("dashboard", "ID")}}},
		{"POST", "/api/library/delete", dashboard, object{"items": []object{ref("dashboard", "ID")}}},
		{"POST", "/api/library/favourite", question, object{"kind": "question", "id": "ID", "favourite": true}},
		{"POST", "/api/library/favourite", dashboard, object{"kind": "dashboard", "id": "ID", "favourite": true}},
		{"POST", "/api/library/transfer", dashboard, object{"items": []object{ref("dashboard", "ID")}, "owner_id": colleague.id}},
		{"POST", "/api/dashboards", question, object{"name": "New", "cards": []object{cardFor("ID")}}},
	} {
		send := func(id string) string {
			body := test.body
			if fields, ok := body.(object); ok {
				if _, chosen := fields["items"]; chosen {
					body = with(fields, "items", []object{ref(fields["items"].([]object)[0]["kind"].(string), id)})
				} else if fields["id"] == "ID" {
					body = with(fields, "id", id)
				} else if cards, isNew := fields["cards"].([]object); isNew {
					body = with(fields, "cards", []object{with(cards[0], "question_id", id)})
				}
			}
			return colleague.send(test.method, strings.Replace(test.path, "ID", id, 1), body).failure()
		}
		if hidden, missing := send(test.id), send(missingID); hidden != missing || !strings.HasPrefix(hidden, "404") {
			t.Errorf("%s %s: hidden %q, missing %q", test.method, test.path, hidden, missing)
		}
	}
	// The addresses for tokens, with that of a colleague, of an administrator and of nobody.
	for _, token := range []*person{colleague.issue("Program", allScopes...), a.admin.issue("Program", allScopes...), a.service("Service", "editor", allScopes, connection, "sql")} {
		for _, test := range []struct {
			method, path, id string
			body             any
		}{
			{"GET", "/api/v1/questions/ID", question, nil},
			{"PATCH", "/api/v1/questions/ID", question, object{"version": 1, "name": "New"}},
			{"POST", "/api/v1/questions/ID/run", question, object{}},
			{"POST", "/api/v1/questions/ID/run", question, object{"stored": true}},
			{"GET", "/api/v1/dashboards/ID", dashboard, nil},
			{"PATCH", "/api/v1/dashboards/ID", dashboard, object{"version": 1, "name": "New"}},
			{"POST", "/api/v1/dashboards/ID/cards/" + card + "/run", dashboard, object{}},
		} {
			send := func(id string) string {
				return token.send(test.method, strings.Replace(test.path, "ID", id, 1), test.body).failure()
			}
			if hidden, missing := send(test.id), send(missingID); hidden != missing || !strings.HasPrefix(hidden, "404") {
				t.Errorf("%s %s: hidden %q, missing %q", test.method, test.path, hidden, missing)
			}
		}
		for tool, id := range map[string]string{"get_question": question, "run_question": question, "get_dashboard": dashboard} {
			if hidden, missing := token.tool(tool, object{"id": id}), token.tool(tool, object{"id": missingID}); hidden != missing || !hidden.failed {
				t.Errorf("%s: hidden %v, missing %v", tool, hidden, missing)
			}
		}
	}
	for _, who := range []*person{colleague, a.admin} {
		if who.listed("question", question) != nil || who.listed("dashboard", dashboard) != nil {
			t.Error("a private item is in the list of someone else")
		}
	}
	if q := owner.listed("question", question); q["folder_id"] != "personal" || q["owner"].(object)["id"] != owner.id || owner.listed("dashboard", dashboard) == nil {
		t.Errorf("the owner has %v", q)
	}
	// Administrators open them, and have a list of them.
	a.admin.send("GET", "/api/questions/"+question, nil).want(http.StatusOK)
	a.admin.send("GET", "/api/dashboards/"+dashboard, nil).want(http.StatusOK)
	private := a.admin.send("GET", "/api/library/private", nil).want(http.StatusOK)
	if items := private.decode()["items"].([]any); len(items) != 2 || items[0].(object)["owner"].(object)["name"] != "Owner" {
		t.Errorf("private items = %s", private.body)
	}
	if answer := owner.send("POST", "/api/questions/"+question+"/run", object{}); parse(t, answer.want(http.StatusOK).body).failure() != nil {
		t.Errorf("the owner gets %s", answer.body)
	}
}

// What others made about a question while it was shared says nothing about it once it is private.
func TestAQuestionBecomesPrivate(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withMail((&testsmtp.Server{}).Start(t)))
	a.execData("CREATE TABLE counter AS SELECT 12 AS n; GRANT SELECT ON counter TO " + a.reader)
	connection := a.connection()
	owner, colleague := a.sql(connection, "Owner"), a.sql(connection, "Colleague")
	question := owner.send("POST", "/api/questions", questionOn(connection, "SELECT n FROM counter", "name", "Secret question")).want(http.StatusCreated).id()
	alert := colleague.alert(question, alertWhen(above10, "destinations", to("bo@example.com"), "include", object{"question": true, "condition": false, "value": true}))
	ofAdmin, ofOwner := a.admin.alert(question, alertWhen(above10)), owner.alert(question, alertWhen(above10))
	colleague.send("POST", "/api/questions/"+question+"/run", object{}).want(http.StatusOK)
	other := colleague.dashboardIn(library.Personal, cardFor(question))

	colleague.send("POST", "/api/library/move", moveTo(library.Personal, ref("question", question))).wantError(http.StatusForbidden, "not_owner")
	owner.send("POST", "/api/library/move", moveTo(library.Personal, ref("question", question))).want(http.StatusNoContent)

	for path, body := range map[string]string{
		"the history": colleague.send("GET", "/api/executions", nil).body, "the alert": colleague.send("GET", "/api/alerts/"+alert, nil).body,
		"the alerts": colleague.send("GET", "/api/alerts", nil).body, "the dashboard": colleague.send("GET", "/api/dashboards/"+other, nil).body,
	} {
		if strings.Contains(body, "Secret question") || strings.Contains(body, question) {
			t.Errorf("%s names the question: %s", path, body)
		}
	}
	if status := cardsOf(colleague.send("GET", "/api/dashboards/"+other, nil).decode())[0]["status"]; status != "no_access" {
		t.Errorf("the card is %v", status)
	}
	if last := a.check(alert); last["state"] != "failed" || last["notified"] != false || last["value"] != nil {
		t.Errorf("the check found %v", last)
	}
	// An administrator can still open it, but not send it to others.
	if last := a.check(ofAdmin); last["state"] != "failed" || last["notified"] != false || last["value"] != nil || !strings.Contains(last["problem"].(string), "private to someone else") {
		t.Errorf("the check of the administrator found %v", last)
	}
	a.admin.send("POST", "/api/questions/"+question+"/alerts", alertWhen(above10)).wantError(http.StatusUnprocessableEntity, "alert_question_private")
	if refusal, _ := a.admin.send("GET", "/api/questions/"+question+"/alerts", nil).want(http.StatusOK).decode()["refusal"].(string); !strings.Contains(refusal, "private to someone else") {
		t.Errorf("an administrator reads %q", refusal)
	}
	if last := a.check(ofOwner); last["state"] != "triggered" {
		t.Errorf("the check of the owner found %v", last)
	}
	// Who may see it then sees everything again.
	owner.send("POST", "/api/library/move", moveTo(library.Top, ref("question", question))).want(http.StatusNoContent)
	for _, id := range []string{alert, ofAdmin} {
		if last := a.check(id); last["state"] != "triggered" {
			t.Errorf("the check found %v", last)
		}
	}
	events := a.admin.send("GET", "/api/audit-events?kind=library", nil).body
	if !strings.Contains(events, `"library_made_private"`) || !strings.Contains(events, `"library_shared"`) {
		t.Errorf("events = %s", events)
	}
}

func TestARunningQueryEndsWhenItsQuestionBecomesPrivate(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.work()
	connection := a.connection()
	owner, colleague := a.sql(connection, "Owner"), a.sql(connection, "Colleague")
	question := owner.send("POST", "/api/questions", questionOn(connection, "SELECT pg_sleep(60)")).want(http.StatusCreated).id()
	running := colleague.start(t.Context(), "POST", "/api/questions/"+question+"/run", object{})
	a.awaitActive(1)
	owner.send("POST", "/api/library/move", moveTo(library.Personal, ref("question", question))).want(http.StatusNoContent)
	if r := parse(t, readAll(t, running)); r.failure() == nil {
		t.Errorf("it went on: %v", r)
	}
	a.awaitActive(0)
}

// A dashboard that others see never has a question that they may not know about.
func TestNoPrivateQuestionOnASharedDashboard(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	owner := a.sql(connection, "Owner")
	private, shared := owner.questionIn(library.Personal, connection), owner.questionIn("", connection)
	folder := owner.folder("Sales", nil)
	owner.send("POST", "/api/dashboards", object{"name": "D", "cards": []object{cardFor(private)}}).wantError(http.StatusConflict, "private_question")
	team := owner.dashboardIn("", cardFor(shared))
	owner.send("PUT", "/api/dashboards/"+team, object{"name": "D", "version": 1, "cards": []object{cardFor(private)}}).wantError(http.StatusConflict, "private_question")
	owner.send("POST", "/api/library/move", moveTo(library.Personal, ref("question", shared))).wantError(http.StatusConflict, "on_shared_dashboard")
	// Together it is fine.
	owner.send("POST", "/api/library/move", moveTo(library.Personal, ref("question", shared), ref("dashboard", team))).want(http.StatusNoContent)

	own := owner.dashboardIn(library.Personal, cardFor(private), with(cardFor(shared), "y", 4))
	move := moveTo(folder, ref("dashboard", own))
	owner.send("POST", "/api/library/move", move).wantError(http.StatusConflict, "private_question")
	owner.send("POST", "/api/library/move", with(move, "with_questions", true)).want(http.StatusNoContent)
	for _, id := range []string{private, shared} {
		if got := a.admin.listed("question", id); got == nil || got["folder_id"] != folder {
			t.Errorf("the question is %v", got)
		}
	}
	// One that is private to somebody else is not shared by accident.
	other := a.sql(connection, "Other")
	owner.send("POST", "/api/library/move", moveTo(library.Personal, ref("dashboard", own), ref("question", private))).want(http.StatusNoContent)
	owner.send("POST", "/api/library/transfer", object{"items": []object{ref("dashboard", own)}, "owner_id": other.id}).want(http.StatusNoContent)
	other.send("POST", "/api/library/move", with(move, "with_questions", true)).wantError(http.StatusConflict, "private_to_others")
	if body := other.send("POST", "/api/library/move", move).body; strings.Contains(body, private) {
		t.Errorf("the refusal has the question: %s", body)
	}
}

// Adding a question to a shared dashboard and making it private at the same time never does both.
func TestPrivacyUnderTwoChanges(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	owner := a.sql(connection, "Owner")
	for range 8 {
		question := owner.questionIn("", connection)
		team, own := owner.dashboardIn(""), owner.dashboardIn(library.Personal, cardFor(question))
		at2(func() int {
			return owner.send("PUT", "/api/dashboards/"+team, object{"name": "D", "version": 1, "cards": []object{cardFor(question)}}).status
		}, func() int {
			return owner.send("POST", "/api/library/move", moveTo(library.Personal, ref("question", question))).status
		})
		at2(func() int {
			return owner.send("POST", "/api/library/move", moveTo(library.Top, ref("dashboard", own))).status
		},
			func() int {
				return owner.send("POST", "/api/library/move", moveTo(library.Personal, ref("question", question))).status
			})
		if n := scan[int](t, a.metadata, `SELECT count(*) FROM plotgres.cards c JOIN plotgres.questions q ON q.id = c.question_id
			JOIN plotgres.dashboards d ON d.id = c.dashboard_id WHERE q.folder_id IS NULL AND d.folder_id IS NOT NULL`); n != 0 {
			t.Fatal("a shared dashboard has a private question")
		}
	}
}

// Giving a private dashboard away takes only those private questions along that nothing else of the old owner needs.
func TestGivingAwayLeavesWhatIsNeeded(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withMail((&testsmtp.Server{}).Start(t)))
	a.execData("CREATE TABLE visits (city text, n integer); GRANT SELECT ON visits TO " + a.reader)
	connection := a.connection()
	owner, heir := a.sql(connection, "Owner"), a.sql(connection, "Heir")
	private := func(name string) string {
		return owner.send("POST", "/api/questions", questionOn(connection, "SELECT {{n}}::int AS n", "name", name, "description", "About "+name, "folder_id", library.Personal, "tags", []string{"money"},
			"parameters", []object{{"name": "n", "label": "Number", "type": "integer", "default_value": "7", "required": true}})).want(http.StatusCreated).id()
	}
	only, elsewhere, archived, scheduled, watched := private("Only"), private("Elsewhere"), private("Archived"), private("Scheduled"), private("Watched")
	built := owner.send("POST", "/api/questions", object{"connection_id": connection, "name": "Built", "kind": "builder", "folder_id": library.Personal, "parameters": []object{}, "visualization": object{"type": "table"},
		"definition": object{"source": object{"alias": "visits", "schema": "public", "table": "visits"}, "columns": []object{{"aggregate": "count"}}}}).want(http.StatusCreated).id()
	cards := []object{}
	for i, id := range []string{only, elsewhere, archived, scheduled, watched, built} {
		cards = append(cards, with(cardFor(id), "y", i*4))
	}
	given := owner.dashboardIn(library.Personal, cards...)
	kept := owner.dashboardIn(library.Personal, with(cards[1], "y", 0), with(cards[5], "y", 4))
	owner.send("DELETE", "/api/dashboards/"+owner.dashboardIn(library.Personal, with(cards[2], "y", 0)), nil).want(http.StatusNoContent)
	owner.schedule(scheduled, daily)
	owner.alert(watched, returnsRows)

	names := func(list any) string {
		var all []string
		for _, q := range list.([]any) {
			all = append(all, q.(object)["name"].(string))
		}
		return strings.Join(all, " ")
	}
	heir.send("POST", "/api/library/transfer/preview", these(ref("dashboard", given))).wantError(http.StatusNotFound, "not_found")
	preview := owner.send("POST", "/api/library/transfer/preview", these(ref("dashboard", given))).want(http.StatusOK).decode()
	if moved, copied := names(preview["moved"]), names(preview["copied"]); moved != "Only" || copied != "Archived Built Elsewhere Scheduled Watched" {
		t.Errorf("moved %q, copied %q", moved, copied)
	}
	// To oneself, nothing happens.
	owner.send("POST", "/api/library/transfer", object{"items": []object{ref("dashboard", given)}, "owner_id": owner.id, "with_questions": true}).want(http.StatusNoContent)
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.questions"); n != 6 {
		t.Errorf("there are %d questions", n)
	}
	owner.send("POST", "/api/library/transfer", object{"items": []object{ref("dashboard", given)}, "owner_id": heir.id, "with_questions": true}).want(http.StatusNoContent)

	for name, id := range map[string]string{"elsewhere": elsewhere, "archived": archived, "scheduled": scheduled, "watched": watched, "built": built} {
		if owner.listed("question", id) == nil {
			t.Errorf("the old owner lost the question %s", name)
		}
	}
	if owner.listed("question", only) != nil || heir.listed("question", only) == nil {
		t.Error("what nothing else needs did not go along")
	}
	for _, card := range cardsOf(owner.send("GET", "/api/dashboards/"+kept, nil).want(http.StatusOK).decode()) {
		if card["status"] != "ready" {
			t.Errorf("a card of the old owner is %v", card)
		}
	}
	// Someone who still has it open cannot put the questions of the old owner back.
	a.admin.send("PUT", "/api/dashboards/"+given, object{"name": "D", "version": 1, "cards": []any{}}).wantError(http.StatusConflict, "version_conflict")
	for i, card := range cardsOf(heir.send("GET", "/api/dashboards/"+given, nil).want(http.StatusOK).decode()) {
		q, ready := card["question"].(object)
		if !ready || q["owner"].(object)["id"] != heir.id || q["folder_id"] != library.Personal || q["created_by"].(object)["id"] != owner.id {
			t.Fatalf("card %d of the new owner is %v", i, card)
		}
		id := q["id"].(string)
		if q["name"] != "Built" {
			if whole := heir.send("GET", "/api/questions/"+id, nil).decode(); whole["description"] != "About "+q["name"].(string) || fmt.Sprint(whole["tags"]) != "[money]" ||
				whole["sql"] != "SELECT {{n}}::int AS n" || len(whole["parameters"].([]any)) != 1 {
				t.Errorf("the copy is %v", whole)
			}
		}
		answer := heir.send("POST", "/api/dashboards/"+given+"/cards/"+card["id"].(string)+"/run", object{})
		if failed := parse(t, answer.want(http.StatusOK).body).failure(); failed != nil {
			t.Errorf("the card %v fails: %v", q["name"], failed)
		}
	}
}

// The same holds for an administrator who takes a dashboard into their own personal folder.
func TestTakingADashboardTakesItsQuestions(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	owner := a.sql(connection, "Owner")
	only, shared := owner.questionIn(library.Personal, connection), owner.questionIn(library.Personal, connection)
	taken := owner.dashboardIn(library.Personal, cardFor(only), with(cardFor(shared), "y", 4))
	owner.dashboardIn(library.Personal, cardFor(shared))
	a.admin.send("POST", "/api/library/move", moveTo(library.Personal, ref("dashboard", taken))).want(http.StatusNoContent)
	if owner.listed("question", only) != nil || a.admin.listed("question", only) == nil || owner.listed("question", shared) == nil {
		t.Error("the wrong questions went along")
	}
	// Everything on it is theirs, so they can share it.
	a.admin.send("POST", "/api/library/move", with(moveTo(library.Top, ref("dashboard", taken)), "with_questions", true)).want(http.StatusNoContent)
}

func TestTakingOver(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	leaver, heir := a.sql(connection, "Leaver"), a.sql(connection, "Heir")
	stranger, viewer := a.person("Stranger", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	question := leaver.questionIn(library.Personal, connection)
	dashboard := leaver.dashboardIn(library.Personal, cardFor(question))
	shared := leaver.questionIn("", connection)
	give := func(owner string, items ...object) object {
		return object{"items": items, "owner_id": owner, "with_questions": true}
	}
	heir.send("POST", "/api/library/transfer", give(heir.id, ref("question", shared))).wantError(http.StatusForbidden, "not_owner")
	for _, nobody := range []string{viewer.id, missingID, "x"} {
		a.admin.send("POST", "/api/library/transfer", give(nobody, ref("question", shared))).wantError(http.StatusUnprocessableEntity, "invalid_owner")
	}
	a.admin.send("POST", "/api/library/transfer", give(stranger.id, ref("question", shared))).wantError(http.StatusUnprocessableEntity, "owner_without_access")
	if _, err := a.metadata.Exec(t.Context(), "UPDATE plotgres.users SET active = false WHERE id = $1", leaver.id); err != nil {
		t.Fatal(err)
	}
	a.admin.send("POST", "/api/library/transfer", give(heir.id, ref("dashboard", dashboard), ref("question", shared))).want(http.StatusNoContent)
	for kind, id := range map[string]string{"dashboard": dashboard, "question": question} {
		if got := heir.listed(kind, id); got == nil || got["folder_id"] != "personal" || got["owner"].(object)["id"] != heir.id || got["created_by"].(object)["id"] != leaver.id {
			t.Errorf("the heir has %v", got)
		}
	}
	if status := cardsOf(heir.send("GET", "/api/dashboards/"+dashboard, nil).want(http.StatusOK).decode())[0]["status"]; status != "ready" {
		t.Errorf("the card is %v", status)
	}
	// An administrator can also take it, or share it.
	a.admin.send("POST", "/api/library/move", object{"items": []object{ref("dashboard", dashboard)}, "folder_id": "personal", "with_questions": true}).want(http.StatusNoContent)
	if a.admin.listed("dashboard", dashboard) == nil || heir.listed("dashboard", dashboard) != nil {
		t.Error("the administrator did not take it")
	}
	if got := a.admin.send("GET", "/api/library/owners", nil).body; strings.Contains(got, "Leaver") || strings.Contains(got, "Viewer") || !strings.Contains(got, "Heir") {
		t.Errorf("owners = %s", got)
	}
}
