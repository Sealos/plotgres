//go:build integration

package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testdb"
)

func clickTo(kind string, changes ...any) object { return with(object{"kind": kind}, changes...) }

// setClick changes what a click on the first card with a question does, and nothing else.
func (p *person) setClick(board string, click any) answer {
	p.a.t.Helper()
	dashboard := p.open("dashboards", board)
	cards, isSet := []object{}, false
	for _, card := range cardsOf(dashboard) {
		kept := keep(card)
		if card["kind"] == "question" && !isSet {
			kept["click"], isSet = click, true
		}
		cards = append(cards, kept)
	}
	return p.send("PUT", "/api/dashboards/"+board, object{"name": dashboard["name"], "description": dashboard["description"], "refresh_seconds": dashboard["refresh_seconds"], "version": dashboard["version"], "cards": cards})
}

// clickOf is what somebody reads of the click of that card.
func (p *person) clickOf(board string) any {
	p.a.t.Helper()
	for _, card := range cardsOf(p.open("dashboards", board)) {
		if card["kind"] == "question" {
			return card["click"]
		}
	}
	return nil
}

// The other product knows nothing of what a click does here.
func TestImportKeepsClicks(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	o := newOther(t, "redash-26")
	board := itemOf(t, o.run(a.admin, nil), "dashboards", "Shop today")["local_id"].(string)
	first := filtersOf(a.admin.open("dashboards", board))[0]["name"]
	a.admin.setClick(board, clickTo("filter", "values", []object{{"column": "x", "filter": first}})).want(http.StatusOK)
	before := encoded(t, a.admin.clickOf(board))
	o.replace("/api/dashboards/1", `"Shop today"`, `"Shop now"`)
	id := itemOf(t, o.run(a.admin, nil), "dashboards", "Shop now")["id"]
	wantAction(t, o.run(a.admin, object{"overwrite": []object{{"kind": "dashboard", "id": id}}}), "dashboards", "Shop now", "update")
	if name := a.admin.open("dashboards", board)["name"]; name != "Shop now" {
		t.Fatalf("the dashboard is still %v", name)
	}
	if after := encoded(t, a.admin.clickOf(board)); after != before || !strings.Contains(after, `"works":true`) {
		t.Errorf("the click was %s, and is %s", before, after)
	}
}

func TestClicksOfCards(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	connection := a.connection()
	editor, viewer := a.sql(connection, "Editor"), a.person("Viewer", server.RoleViewer)
	a.grant(connection, viewer, access.View)
	written := a.question(connection, "SELECT {{land}}::text AS land, {{days.start}}::date AS day", "parameters", []object{parameter("land", "text"), parameter("days", "period", "default_value", "2026-01-01..2026-12-31")})
	built := editor.build(connection, countItems)
	board := editor.send("POST", "/api/dashboards", object{"name": "Board", "filters": []object{filter("land", "text", "multiple", true), filter("days", "period")},
		"cards": []object{cardFor(written), {"kind": "text", "body": "x", "x": 0, "y": 4, "width": 6, "height": 2}}}).want(http.StatusCreated).id()
	target := editor.send("POST", "/api/dashboards", object{"name": "Target", "filters": []object{filter("order", "integer")}, "cards": []any{}}).want(http.StatusCreated).decode()
	order := known(target)[0]

	if got := editor.clickOf(board); got != nil {
		t.Errorf("a new card does %v", got)
	}
	for _, test := range []struct {
		sent object
		want string // for viewers. Editors read the same.
	}{
		{clickTo("filter", "values", []object{{"column": "land", "filter": "land", "period": "day"}, {"column": "day", "filter": "days", "period": "month"}}),
			"filter: land→land text true, day→days period month"},
		{clickTo("dashboard", "dashboard_id", target["id"], "values", []object{{"column": "land", "filter_id": order}}), "dashboard Target: land→order integer"},
		{clickTo("dashboard", "dashboard_id", target["id"]), "dashboard Target:"},
		{clickTo("question", "question_id", written, "values", []object{{"column": "day", "parameter": "days", "period": "week"}}), "question Question: day→days period week"},
		{clickTo("none"), "none:"},
		{clickTo("steps"), ""},
	} {
		editor.setClick(board, test.sent).want(http.StatusOK)
		for _, who := range []*person{editor, viewer} {
			if got := describeClick(who.clickOf(board)); got != test.want {
				t.Errorf("%s of %v reads %q, want %q", who.email, test.sent, got, test.want)
			}
		}
		// Whoever saves something else changes nothing about it.
		dashboard := editor.open("dashboards", board)
		editor.send("PUT", "/api/dashboards/"+board, object{"name": "Board", "version": dashboard["version"], "cards": []object{keep(cardsOf(dashboard)[0]), keep(cardsOf(dashboard)[1])}}).want(http.StatusOK)
		if got := describeClick(editor.clickOf(board)); got != test.want {
			t.Errorf("another change left %q of %q", got, test.want)
		}
	}

	for what, sent := range map[string]object{
		"an unknown kind":                {"kind": "script"},
		"no filter":                      clickTo("filter"),
		"a filter that is not there":     clickTo("filter", "values", []object{{"column": "a", "filter": "zebra"}}),
		"a filter by its identifier":     clickTo("filter", "values", []object{{"column": "a", "filter_id": order}}),
		"a filter twice":                 clickTo("filter", "values", []object{{"column": "a", "filter": "land"}, {"column": "b", "filter": "land"}}),
		"no column":                      clickTo("filter", "values", []object{{"filter": "land"}}),
		"an unknown period":              clickTo("filter", "values", []object{{"column": "a", "filter": "days", "period": "decade"}}),
		"no dashboard":                   clickTo("dashboard"),
		"a dashboard that is not there":  clickTo("dashboard", "dashboard_id", missingID),
		"no identifier":                  clickTo("dashboard", "dashboard_id", "x"),
		"a filter of another dashboard":  clickTo("dashboard", "dashboard_id", target["id"], "values", []object{{"column": "a", "filter_id": missingID}}),
		"a target of another kind":       clickTo("filter", "dashboard_id", target["id"], "values", []object{{"column": "a", "filter": "land"}}),
		"no question":                    clickTo("question"),
		"a question that is not there":   clickTo("question", "question_id", missingID),
		"a parameter that is not there":  clickTo("question", "question_id", written, "values", []object{{"column": "a", "parameter": "zebra"}}),
		"the rows of a question in SQL":  clickTo("rows"),
		"values for what sets nothing":   clickTo("none", "values", []object{{"column": "a", "filter": "land"}}),
		"more values than a click takes": clickTo("filter", "values", many(21, func(i int) object { return object{"column": "a", "filter": fmt.Sprint("f", i)} })),
	} {
		if got := editor.setClick(board, sent); got.status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", what, got.status, got.body)
		}
	}
	text := editor.open("dashboards", board)
	editor.send("PUT", "/api/dashboards/"+board, object{"name": "Board", "version": text["version"], "cards": []object{keep(cardsOf(text)[0]), with(keep(cardsOf(text)[1]), "click", clickTo("none"))}}).
		wantError(http.StatusUnprocessableEntity, "invalid_click")

	// The rows behind a value are for who may explore the connection, whatever the card says.
	rows := editor.send("POST", "/api/dashboards", object{"name": "Rows", "cards": []object{with(cardFor(built), "click", clickTo("rows"))}}).want(http.StatusCreated).id()
	if got := editor.clickOf(rows); got.(object)["works"] != true || viewer.clickOf(rows) != nil {
		t.Errorf("an editor reads %v, and a viewer %v", got, viewer.clickOf(rows))
	}
	reader := a.person("Reader", server.RoleEditor)
	a.grant(connection, reader, access.View)
	if got := describeClick(reader.clickOf(rows)); got != "rows: broken" {
		t.Errorf("somebody who cannot explore reads %s", got)
	}
	reader.setClick(rows, clickTo("none")).want(http.StatusOK)
	reader.setClick(rows, clickTo("rows")).wantError(http.StatusForbidden, "forbidden")

	secondQuestion := a.question(connection, "SELECT 2", "name", "Second")
	opens := editor.dashboardIn(library.Top, with(cardFor(written), "click", clickTo("question", "question_id", secondQuestion)))
	// Without one of its parts, a click does nothing. Only editors hear of it.
	editor.setClick(board, clickTo("dashboard", "dashboard_id", target["id"], "values", []object{{"column": "land", "filter_id": order}})).want(http.StatusOK)
	editor.send("PUT", "/api/dashboards/"+target["id"].(string), object{"name": "Target", "cards": []any{}, "filters": []any{}, "known_filters": known(target), "version": 1}).want(http.StatusOK)
	if got := describeClick(editor.clickOf(board)); got != "dashboard Target: broken land→" || viewer.clickOf(board) != nil {
		t.Errorf("without its filter, an editor reads %q, and a viewer %v", got, viewer.clickOf(board))
	}
	toTarget := editor.dashboardIn(library.Top, with(cardFor(written), "click", clickTo("dashboard", "dashboard_id", target["id"])))
	a.admin.send("POST", "/api/library/archive", these(ref("dashboard", target["id"].(string)))).want(http.StatusNoContent)
	if got := editor.clickOf(board).(object); got["archived"] != true || got["target_name"] != "Target" || got["hidden"] != nil || got["works"] != nil || viewer.clickOf(board) != nil {
		t.Errorf("of a target in the archive, an editor reads %v, and a viewer %v", got, viewer.clickOf(board))
	}
	a.admin.send("POST", "/api/library/archive", these(ref("question", secondQuestion))).want(http.StatusNoContent)
	if got := editor.clickOf(opens).(object); got["archived"] != true || got["target_name"] != "Second" {
		t.Errorf("of a question in the archive, an editor reads %v", got)
	}
	// The archive does not list it for somebody who may not change it.
	if got := reader.clickOf(opens).(object); got["hidden"] != true || got["archived"] != nil || got["target_name"] != nil {
		t.Errorf("of a question that they do not see in the archive, somebody reads %v", got)
	}
	// Nothing new leads there.
	editor.setClick(rows, clickTo("question", "question_id", secondQuestion)).wantError(http.StatusUnprocessableEntity, "invalid_click")
	// Sent once more, it stays, and works again after both were restored.
	editor.setClick(opens, clickTo("question", "question_id", secondQuestion)).want(http.StatusOK)
	a.admin.send("POST", "/api/library/restore", these(ref("question", secondQuestion), ref("dashboard", target["id"].(string)))).want(http.StatusNoContent)
	if got := describeClick(editor.clickOf(opens)); got != "question Second:" {
		t.Errorf("after the question came back, a click is %s", got)
	}
	if got := describeClick(editor.clickOf(toTarget)); got != "dashboard Target:" {
		t.Errorf("after the dashboard came back, a click is %s", got)
	}
	a.admin.send("POST", "/api/library/archive", these(ref("dashboard", target["id"].(string)))).want(http.StatusNoContent)
	a.admin.send("POST", "/api/library/delete", these(ref("dashboard", target["id"].(string)))).want(http.StatusNoContent)
	if got := editor.clickOf(board).(object); got["dashboard_id"] != nil || got["kind"] != "dashboard" || got["works"] != nil {
		t.Errorf("without its target, an editor reads %v", got)
	}
}

func many(count int, make func(i int) object) []object {
	all := []object{}
	for i := range count {
		all = append(all, make(i))
	}
	return all
}

func describeClick(click any) string {
	c, ok := click.(object)
	if !ok {
		return ""
	}
	said := fmt.Sprint(c["kind"])
	if name, ok := c["target_name"].(string); ok {
		said += " " + name
	}
	said += ":"
	if c["works"] != true && c["kind"] != "none" {
		said += " broken"
	}
	values, _ := c["values"].([]any)
	var parts []string
	for _, each := range values {
		v := each.(object)
		var facts []string
		for _, field := range []string{"name", "type", "multiple", "period"} {
			if v[field] != nil {
				facts = append(facts, fmt.Sprint(v[field]))
			}
		}
		parts = append(parts, fmt.Sprint(v["column"], "→", strings.Join(facts, " ")))
	}
	if len(parts) > 0 {
		said += " " + strings.Join(parts, ", ")
	}
	return said
}

// Nobody learns through a click that something private exists, and whoever cannot see a target does not lose it.
func TestClicksKeepSecrets(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection, closed := a.connection(), a.connection("name", "Closed")
	owner, colleague, viewer := a.sql(connection, "Owner"), a.sql(connection, "Colleague"), a.person("Viewer", server.RoleViewer)
	a.grant(connection, viewer, access.View)
	a.grant(closed, owner, access.SQL)
	board := colleague.send("POST", "/api/dashboards", object{"name": "Board", "cards": []object{cardFor(a.question(connection, "SELECT 1 AS n"))}}).want(http.StatusCreated).id()
	private, secret := owner.dashboardIn(library.Personal), owner.questionIn(library.Personal, connection)
	elsewhere := owner.send("POST", "/api/questions", questionOn(closed, "SELECT 1", "name", "Private plans")).want(http.StatusCreated).id()

	missing := colleague.setClick(board, clickTo("dashboard", "dashboard_id", missingID)).failure()
	if got := colleague.setClick(board, clickTo("dashboard", "dashboard_id", private)).failure(); got != missing {
		t.Errorf("a private dashboard: %s, and one that is missing: %s", got, missing)
	}
	missing = colleague.setClick(board, clickTo("question", "question_id", missingID)).failure()
	for _, id := range []string{secret, elsewhere} {
		if got := colleague.setClick(board, clickTo("question", "question_id", id)).failure(); got != missing {
			t.Errorf("a hidden question: %s, and one that is missing: %s", got, missing)
		}
	}
	// Its owner cannot send others there either.
	owner.setClick(board, clickTo("dashboard", "dashboard_id", private)).wantError(http.StatusConflict, "private_target")
	owner.setClick(board, clickTo("question", "question_id", secret)).wantError(http.StatusConflict, "private_target")
	// From something private to something private of the same person is fine.
	own := owner.dashboardIn(library.Personal, with(cardFor(a.question(connection, "SELECT 1")), "click", clickTo("dashboard", "dashboard_id", private)))
	if got := describeClick(owner.clickOf(own)); got != "dashboard Private plans:" {
		t.Errorf("their own click is %s", got)
	}
	owner.send("POST", "/api/library/move", moveTo(library.Top, ref("dashboard", own))).want(http.StatusNoContent)
	if got := describeClick(owner.clickOf(own)); got != "dashboard: broken" || viewer.clickOf(own) != nil {
		t.Errorf("after only one of them was shared, the click is %s", got)
	}

	// A question on a connection that not everybody sees.
	owner.setClick(board, clickTo("question", "question_id", elsewhere)).want(http.StatusOK)
	for _, who := range []*person{colleague, viewer} {
		if body := who.send("GET", "/api/dashboards/"+board, nil).body; strings.Contains(body, "Private plans") || strings.Contains(body, elsewhere) {
			t.Errorf("%s learns of the target: %s", who.email, body)
		}
	}
	if got := colleague.clickOf(board).(object); got["hidden"] != true || viewer.clickOf(board) != nil {
		t.Errorf("an editor reads %v, and a viewer %v", got, viewer.clickOf(board))
	}
	dashboard := colleague.open("dashboards", board)
	colleague.send("PUT", "/api/dashboards/"+board, object{"name": "Renamed", "version": dashboard["version"], "cards": []object{keep(cardsOf(dashboard)[0])}}).want(http.StatusOK)
	if got := describeClick(owner.clickOf(board)); got != "question Private plans:" {
		t.Errorf("another editor left %s", got)
	}
	// A filter of the target that acts only on what somebody cannot see is as unknown to them here as there.
	target := owner.send("POST", "/api/dashboards", object{"name": "Target", "filters": []object{filter("zebra", "text")}, "cards": []object{
		with(cardFor(a.question(closed, "SELECT {{z}}::text", "parameters", []object{parameter("z", "text")})), "mappings", feeds("z", "zebra"))}}).want(http.StatusCreated).decode()
	to := clickTo("dashboard", "dashboard_id", target["id"], "values", []object{{"column": "n", "filter_id": known(target)[0]}})
	colleague.setClick(board, to).wantError(http.StatusUnprocessableEntity, "invalid_click")
	owner.setClick(board, to).want(http.StatusOK)
	if got := describeClick(owner.clickOf(board)); got != "dashboard Target: n→zebra text" {
		t.Errorf("its author reads %s", got)
	}
	for _, who := range []*person{colleague, viewer} {
		if body := who.send("GET", "/api/dashboards/"+board, nil).body; strings.Contains(body, "zebra") || strings.Contains(body, known(target)[0].(string)) {
			t.Errorf("%s learns of the filter: %s", who.email, body)
		}
	}
	// In the archive, it stays as unknown to whoever could not see it before.
	owner.setClick(board, clickTo("question", "question_id", elsewhere)).want(http.StatusOK)
	a.admin.send("POST", "/api/library/archive", these(ref("question", elsewhere))).want(http.StatusNoContent)
	if got := colleague.clickOf(board).(object); got["hidden"] != true || got["archived"] != nil || got["target_name"] != nil {
		t.Errorf("of a hidden question in the archive, an editor reads %v", got)
	}
	// The same in the versions, also for what was shared when it was saved.
	shared := owner.dashboardIn(library.Top)
	colleague.setClick(board, clickTo("dashboard", "dashboard_id", shared)).want(http.StatusOK)
	owner.send("POST", "/api/library/move", moveTo(library.Personal, ref("dashboard", shared))).want(http.StatusNoContent)
	colleague.setClick(board, clickTo("none")).want(http.StatusOK)
	if body := colleague.send("GET", "/api/dashboards/"+board+"/versions", nil).want(http.StatusOK).body; strings.Contains(body, "Private plans") || strings.Contains(body, shared) || strings.Contains(body, elsewhere) {
		t.Errorf("the versions tell of it: %s", body)
	}
	version := int(colleague.open("dashboards", board)["version"].(float64))
	restored := colleague.restoreVersion("/api/dashboards/"+board, version-1, version).want(http.StatusOK).decode()
	if left := said(restored, "left_out"); !strings.HasPrefix(left, "What a click on the card ") || strings.Contains(left, "Private plans") {
		t.Errorf("left out: %s", left)
	}
	if got := describeClick(colleague.clickOf(board)); got != "none:" {
		t.Errorf("the restored click is %s", got)
	}
}

// Before something is deleted, people learn on which dashboards a click opens it, except where they may not know that.
func TestUsageNamesClicks(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection, closed := a.connection(), a.connection("name", "Closed")
	owner, colleague, viewer := a.sql(connection, "Owner"), a.sql(connection, "Colleague"), a.person("Viewer", server.RoleViewer)
	a.grant(connection, viewer, access.View)
	a.grant(closed, owner, access.SQL)
	question, target := a.question(connection, "SELECT 1 AS n"), owner.dashboardIn(library.Top)
	hidden := owner.send("POST", "/api/questions", questionOn(closed, "SELECT 1", "name", "Hidden")).want(http.StatusCreated).id()
	opens := func(folder, of string, click object) string {
		return owner.dashboardIn(folder, with(cardFor(of), "click", click))
	}
	toQuestion, toDashboard := clickTo("question", "question_id", question), clickTo("dashboard", "dashboard_id", target)
	for path, click := range map[string]object{"/api/questions/" + question: toQuestion, "/api/dashboards/" + target: toDashboard} {
		shown := opens(library.Top, question, click)
		behindCard := opens(library.Top, hidden, click) // Only the owner sees the card with the click.
		private := opens(library.Personal, question, click)
		for _, test := range []struct {
			who  *person
			want []string
		}{{owner, []string{shown, behindCard, private}}, {colleague, []string{shown}}, {viewer, []string{shown}}} {
			body := test.who.send("GET", path+"/usage", nil).want(http.StatusOK)
			got := []string{}
			for _, one := range body.decode()["clicks"].([]any) {
				got = append(got, one.(object)["id"].(string))
			}
			slices.Sort(got)
			slices.Sort(test.want)
			if !slices.Equal(got, test.want) {
				t.Errorf("%s finds the clicks %v to %s, not %v", test.who.email, got, path, test.want)
			}
		}
	}
}

// Whoever cannot see a card changes nothing about its click, and can still save the dashboard.
func TestClicksOfHiddenCardsStay(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	closed := a.connection("name", "Closed")
	owner, colleague := a.sql(closed, "Owner"), a.person("Colleague", server.RoleEditor)
	question := owner.send("POST", "/api/questions", questionOn(closed, "SELECT 1 AS n", "name", "Hidden")).want(http.StatusCreated).id()
	board := owner.dashboardIn(library.Top, with(cardFor(question), "click", clickTo("question", "question_id", question)))
	for _, sent := range []object{clickTo("steps"), clickTo("none")} {
		colleague.setClick(board, sent).want(http.StatusOK)
		if got := describeClick(owner.clickOf(board)); got != "question Hidden:" {
			t.Errorf("after somebody who cannot see the card sent %v, its click is %s", sent, got)
		}
	}
}

// A click on another dashboard stops when its filter goes, so whoever restores a version reads it before.
func TestRestoringSaysWhichClicksStop(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	editor, owner := a.sql(connection, "Editor"), a.sql(connection, "Owner")
	target := editor.send("POST", "/api/dashboards", object{"name": "Target", "cards": []any{}}).want(http.StatusCreated).id()
	next := editor.send("PUT", "/api/dashboards/"+target, object{"name": "Target", "cards": []any{}, "filters": []object{filter("order", "integer", "label", "Order")}, "version": 1}).want(http.StatusOK).decode()
	click := clickTo("dashboard", "dashboard_id", target, "values", []object{{"column": "n", "filter_id": known(next)[0]}})
	card := with(cardFor(a.question(connection, "SELECT 1 AS n")), "click", click)
	editor.dashboardIn(library.Top, card, with(card, "y", 4))
	owner.dashboardIn(library.Personal, card) // Nobody else learns of this one.
	const want = "A click on 1 other dashboard leads here and sets the filter Order. That does not work after this, until somebody chooses another filter."
	if got := said(editor.restoreVersion("/api/dashboards/"+target, 1, 2).want(http.StatusOK).decode(), "ends"); !strings.Contains(got, want) {
		t.Errorf("it ends %s", got)
	}
}

// A click can lead to its own dashboard, with a filter that only the version has.
func TestRestoringAClickToItself(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	made := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "filters": []object{filter("land", "text")}, "cards": []object{cardFor(a.question(connection, "SELECT 1 AS n"))}}).want(http.StatusCreated).decode()
	board := made["id"].(string)
	a.admin.setClick(board, clickTo("dashboard", "dashboard_id", board, "values", []object{{"column": "n", "filter_id": known(made)[0]}})).want(http.StatusOK)
	before := encoded(t, a.admin.clickOf(board))
	a.admin.send("PUT", "/api/dashboards/"+board, object{"name": "Board", "version": 2, "filters": []any{}, "known_filters": known(made), "cards": []object{keep(cardsOf(made)[0])}}).want(http.StatusOK)
	restored := a.admin.restoreVersion("/api/dashboards/"+board, 2, 3).want(http.StatusOK).decode()
	if after := encoded(t, a.admin.clickOf(board)); after != before || said(restored, "left_out") != "" {
		t.Errorf("the click was %s, and is %s; left out: %s", before, after, said(restored, "left_out"))
	}
}

func TestCopiesKeepClicks(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection, closed := a.connection(), a.connection("name", "Closed")
	owner, colleague := a.sql(connection, "Owner"), a.sql(connection, "Colleague")
	a.grant(closed, owner, access.SQL)
	first := owner.send("POST", "/api/questions", questionOn(connection, "SELECT {{land}}::text AS land", "name", "First", "parameters", []object{parameter("land", "text")})).want(http.StatusCreated).id()
	hidden := owner.send("POST", "/api/questions", questionOn(closed, "SELECT 1", "name", "Hidden")).want(http.StatusCreated).id()
	board := owner.send("POST", "/api/dashboards", object{"name": "Board", "filters": []object{filter("land", "text")}, "cards": []object{
		with(cardFor(first), "title", "filters", "click", clickTo("filter", "values", []object{{"column": "land", "filter": "land"}})),
		with(cardFor(first), "title", "opens", "y", 4, "click", clickTo("question", "question_id", first, "values", []object{{"column": "land", "parameter": "land"}})),
		with(cardFor(first), "title", "lost", "y", 8, "click", clickTo("question", "question_id", hidden)),
		with(cardFor(first), "title", "itself", "y", 12),
	}}).want(http.StatusCreated).decode()
	id := board["id"].(string)
	cards := []object{}
	for i, card := range cardsOf(board) {
		cards = append(cards, keep(card))
		if i == 3 {
			cards[i]["click"] = clickTo("dashboard", "dashboard_id", id, "values", []object{{"column": "land", "filter_id": known(board)[0]}})
		}
	}
	owner.send("PUT", "/api/dashboards/"+id, object{"name": "Board", "version": 1, "cards": cards}).want(http.StatusOK)

	answer := colleague.send("POST", "/api/dashboards/"+id+"/copy", object{"name": "Copy", "folder_id": library.Personal, "with_questions": true}).want(http.StatusCreated).decode()
	if answer["clicks_left_out"] != 1.0 {
		t.Errorf("the copy says %v", answer)
	}
	copied := colleague.open("dashboards", answer["id"].(string))
	of := cardsOf(copied)
	if got := describeClick(of[0]["click"]); got != "filter: land→land text" || of[0]["click"].(object)["values"].([]any)[0].(object)["filter_id"] != known(copied)[0] {
		t.Errorf("the first click is %v", of[0]["click"])
	}
	if got := of[1]["click"].(object); got["question_id"] != of[1]["question"].(object)["id"] || got["question_id"] == first || got["works"] != true {
		t.Errorf("the second click is %v", got)
	}
	if of[2]["click"] != nil {
		t.Errorf("the third click is %v", of[2]["click"])
	}
	if got := of[3]["click"].(object); got["dashboard_id"] != copied["id"] || got["works"] != true || got["values"].([]any)[0].(object)["filter_id"] != known(copied)[0] {
		t.Errorf("the last click is %v", got)
	}
}

// Visitors get only what filters the page that they see, and only with filters that they can change.
func TestClicksOfVisitors(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.allowLinks()
	sql := "SELECT {{city}}::text AS city, {{land}}::text AS land, 1 AS n, 'x' AS zebra"
	declared := []object{parameter("city", "text"), parameter("land", "text")}
	chart := object{"type": "bar", "x_column": "city", "series": []object{{"column": "n", "label": ""}}}
	table := object{"type": "table", "columns": []object{{"column": "zebra", "hidden": true}}}
	strict := object{"from": "values", "only": true, "values": []object{{"value": "zebra land", "label": ""}}}
	target := s.dashboard["id"]
	filters := []object{filter("city", "text"), filter("land", "text", "choices", strict), filter("unused", "text")}
	mapped := feeds("city", "city", "land", "land")
	set := func(pairs ...string) object {
		values := []object{}
		for i := 0; i < len(pairs); i += 2 {
			values = append(values, object{"column": pairs[i], "filter": pairs[i+1]})
		}
		return clickTo("filter", "values", values)
	}
	for _, test := range []struct {
		what          string
		look          object
		click         object
		link          object
		want, inLists string
	}{
		{"a filter", chart, set("city", "city"), nil, "map[values:[map[column:city filter:city]]]", ""},
		{"a list that is not shown", chart, set("city", "land"), nil, "<nil>", "map[values:[map[column:city filter:land]]]"},
		{"half of it", chart, set("city", "city", "n", "land"), nil, "<nil>", "map[values:[map[column:city filter:city] map[column:n filter:land]]]"},
		{"a filter that they do not see", chart, set("city", "unused"), nil, "<nil>", ""},
		{"a column that they do not get", chart, set("zebra", "city"), nil, "<nil>", ""},
		{"a hidden column", table, set("zebra", "city"), nil, "<nil>", ""},
		{"a column of a table", table, set("land", "city"), nil, "map[values:[map[column:land filter:city]]]", ""},
		{"another dashboard", chart, clickTo("dashboard", "dashboard_id", target), nil, "<nil>", ""},
		{"a question", chart, clickTo("question", "question_id", s.question), nil, "<nil>", ""},
		{"nothing", chart, clickTo("none"), nil, "<nil>", ""},
	} {
		question := s.api.question(s.orders, sql, "parameters", declared, "visualization", test.look)
		board := s.admin.send("POST", "/api/dashboards", object{"name": "Clicks", "filters": filters,
			"cards": []object{with(cardFor(question), "mappings", mapped, "click", test.click)}}).want(http.StatusCreated).id()
		for showLists, want := range map[bool]string{false: test.want, true: test.inLists} {
			if want == "" {
				want = test.want
			}
			link, _ := s.editor.share(board, object{"show_lists": showLists})
			dashboard, cards := link.cards()
			if got := fmt.Sprint(cards[0]["click"]); got != want {
				t.Errorf("%s, with lists %v: %s, want %s", test.what, showLists, got, want)
			}
			body := link.open().body
			for _, secret := range []string{"unused", target.(string), s.question, `"kind":"none"`, `"steps"`} {
				if strings.Contains(body, secret) {
					t.Errorf("%s: the visitor reads %s in %s", test.what, secret, body)
				}
			}
			if !showLists && strings.Contains(body, "zebra land") {
				t.Errorf("%s: the list is there: %s", test.what, body)
			}
			// What the page would send after a click that was left out is refused, as before.
			if !showLists {
				link.run(dashboard, cards[0], object{"land": "zebra land"}).wantError(http.StatusUnprocessableEntity, "filter_fixed")
			}
		}
	}

	// The rows behind a value and the next steps need an account, whatever a visitor sends.
	link, _ := s.editor.share(s.dashboardID, object{})
	for _, path := range []string{"run", "export", "steps"} {
		link.send("POST", "/api/connections/"+s.orders+"/builder/"+path, object{"definition": countItems, "behind": object{}}).wantError(http.StatusUnauthorized, "sign_in_required")
		link.send("POST", "/api/connections/"+s.orders+"/builder/"+path, object{"definition": countItems, "compare": object{}}).wantError(http.StatusUnauthorized, "sign_in_required")
	}
}

// A signed value decides whose rows somebody sees, so no click touches it, also not together with one that the visitor may change.
func TestClicksInOtherSites(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	value := func(filter string) object { return object{"column": "item", "filter": filter} }
	for _, test := range []struct {
		values []object
		want   string
	}{
		{[]object{value("city")}, "map[values:[map[column:item filter:city]]]"},
		{[]object{value("customer")}, "<nil>"},
		{[]object{value("city"), value("customer")}, "<nil>"},
	} {
		p.admin.setClick(p.board, clickTo("filter", "values", test.values)).want(http.StatusOK)
		visitor := p.site.visitor(p.embed, object{"customer": "ada"})
		opened := visitor.open().want(http.StatusOK)
		if got := fmt.Sprint(cardsOf(opened.decode())[0]["click"]); got != test.want || strings.Contains(opened.body, "customer") {
			t.Errorf("%v: %s in %s", test.values, got, opened.body)
		}
		if ran := visitor.run(opened.decode(), cardsOf(opened.decode())[0], object{"customer": "bob"}); ran.status == http.StatusOK || strings.Contains(ran.body, "b1") {
			t.Errorf("a click on somebody else gave %s", ran.body)
		}
	}
}

func TestRowsBehindAValue(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	connection := a.connection()
	author, viewer := a.person("Author", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	a.grant(connection, author, access.Explore)
	a.grant(connection, viewer, access.View)
	path := "/api/connections/" + connection + "/builder/"
	definition := object{"source": items, "columns": []object{column("items", "made_at", "time_bucket", "month"), column("items", "state"), {"aggregate": "count"}},
		"filters": []object{column("items", "price", "operator", "greater", "parameter", "least")}}
	least := parameter("least", "number", "default_value", "1000")
	body := object{"definition": definition, "parameters": []object{least}, "values": object{"least": "3"},
		"behind": object{"groups": []object{{"column": 0, "values": []string{"2026-02-01 00:00:00+00"}}, {"column": 1, "values": []string{"new", "it's; DROP TABLE items"}}}}}
	question := author.build(connection, definition, "parameters", []object{least})

	want := rowsOf(a.admin.run(connection, `SELECT id, made_at FROM items WHERE price > 3 AND state = 'new' AND made_at >= '2026-02-01Z' AND made_at < '2026-03-01Z' ORDER BY made_at DESC`))
	got := author.runAt(path+"run", with(body, "question_id", question))
	shown := []string{}
	for _, row := range got.rows {
		shown = append(shown, *row[0]+"|"+*row[4])
	}
	// The enum refuses the second value, as it does for a filter.
	if len(got.rows) != 0 || got.failure() == nil {
		t.Errorf("a value that is none of the type gave %v", got)
	}
	body["behind"].(object)["groups"].([]object)[1]["values"] = []string{"new"}
	got = author.runAt(path+"run", with(body, "question_id", question))
	shown = shown[:0]
	for _, row := range got.rows {
		shown = append(shown, *row[0]+"|"+*row[4])
	}
	if strings.Join(shown, "\n") != want || want == "" {
		t.Errorf("the rows are %v, want %s", shown, want)
	}
	if last := author.history("/api/executions")[0]; last["question"] != nil || !strings.Contains(last["sql"].(string), `AND date_trunc('month', made_at) = {{clicked_1}}`) || strings.Contains(last["sql"].(string), "2026-02") {
		t.Errorf("the history has %v", last)
	}
	file := author.send("POST", path+"export", body).want(http.StatusOK).body
	if !strings.HasPrefix(file, "id,maker_id,state,price,made_at,details") || strings.Count(file, "\n") != len(shown)+1 {
		t.Errorf("the file is %s", file)
	}
	steps := author.send("POST", path+"steps", object{"definition": definition, "parameters": []object{least}, "behind": body["behind"]}).want(http.StatusOK).decode()["steps"].([]any)
	if len(steps) != 3 || steps[0].(object)["time_bucket"] != "day" {
		t.Errorf("the steps are %v", steps)
	}
	for _, step := range steps {
		author.runAt(path+"run", object{"definition": step.(object)["definition"], "parameters": []object{least}, "values": object{"least": "3"}})
	}
	for _, wrong := range []object{{"groups": []object{{"column": 2, "values": []string{"1"}}}}, {"groups": []object{{"column": 7, "empty": true}}}, {"groups": []object{{"column": 0}}}} {
		for _, what := range []string{"run", "export"} {
			author.send("POST", path+what, with(body, "behind", wrong)).wantError(http.StatusUnprocessableEntity, "invalid_definition")
		}
		author.send("POST", path+"steps", object{"definition": definition, "parameters": []object{least}, "behind": wrong}).wantError(http.StatusUnprocessableEntity, "invalid_definition")
	}
	for _, what := range []string{"run", "export", "steps"} {
		viewer.send("POST", path+what, body).wantError(http.StatusForbidden, "forbidden")
	}
	a.grant(connection, author, access.View)
	author.send("POST", path+"run", body).wantError(http.StatusForbidden, "forbidden")
}

// The page has the places of PostGIS as GeoJSON, which is not what the column has: comparing the two would give no rows, or fail. So
// no step may do that. The builder makes no groups of places, which is why there is never a number with rows behind such a value.
func TestClicksOnPlacesOfPostGIS(t *testing.T) {
	t.Parallel()
	testdb.NeedPostGIS(t)
	a := newAPI(t)
	a.execData(`CREATE EXTENSION postgis;
		CREATE DOMAIN spot AS geometry;
		CREATE TABLE shops (id int PRIMARY KEY, city text, place geometry(Point, 28992), globe geography, spot spot, places geometry[]);
		INSERT INTO shops SELECT n, CASE WHEN n < 3 THEN 'Amsterdam' ELSE 'Utrecht' END, p, ST_Transform(p, 4326)::geography, p, ARRAY[p]
			FROM generate_series(1, 3) n, ST_Transform(ST_SetSRID(ST_MakePoint(4.9, 52.37), 4326), 28992) p;
		INSERT INTO shops (id, city) VALUES (4, 'Nowhere');
		GRANT SELECT ON shops TO ` + a.reader)
	path := "/api/connections/" + a.connection() + "/builder/"
	shops := object{"alias": "shops", "schema": "public", "table": "shops"}
	count := object{"aggregate": "count"}
	send := func(what string, definition object, groups ...object) answer {
		return a.admin.send("POST", path+what, object{"definition": definition, "behind": object{"groups": groups}})
	}
	for _, name := range []string{"place", "globe", "spot", "places"} {
		grouped := object{"source": shops, "columns": []object{column("shops", name), count}}
		for _, what := range []string{"run", "steps"} {
			if got := send(what, grouped, object{"column": 0, "empty": true}); got.status != http.StatusUnprocessableEntity || !strings.Contains(got.body, "cannot form groups") {
				t.Errorf("%s of groups of %s: %d %s", what, name, got.status, got.body)
			}
		}
		list := object{"source": shops, "columns": []object{column("shops", "city"), column("shops", name)}, "sorts": []object{{"column": 0}}}
		shown := a.admin.runAt(path+"run", object{"definition": list})
		value := *shown.rows[0][1]
		if name != "places" && !strings.Contains(value, `"coordinates"`) {
			t.Fatalf("%s is shown as %s", name, value)
		}
		steps := func(group object) []any {
			return send("steps", list, group).want(http.StatusOK).decode()["steps"].([]any)
		}
		if got := steps(object{"column": 1, "values": []string{value}}); len(got) != 0 {
			t.Errorf("a value of %s has the steps %v", name, got)
		}
		// No place is no place, whatever is shown.
		if got := steps(object{"column": 1, "empty": true}); len(got) != 1 {
			t.Errorf("no value of %s has the steps %v", name, got)
		} else if rows := a.admin.runAt(path+"run", object{"definition": got[0].(object)["definition"]}); len(rows.rows) != 1 || *rows.rows[0][0] != "Nowhere" {
			t.Errorf("without %s are %s", name, rowsOf(rows))
		}
	}
	// The rows behind another value have their places as always.
	cities := object{"source": shops, "columns": []object{column("shops", "city"), count}}
	behind := a.admin.runAt(path+"run", object{"definition": cities, "behind": object{"groups": []object{{"column": 0, "values": []string{"Amsterdam"}}}}})
	if len(behind.rows) != 2 || !strings.Contains(*behind.rows[0][2], `"coordinates":[4.9,52.37]`) {
		t.Errorf("behind Amsterdam are %s", rowsOf(behind))
	}
}
