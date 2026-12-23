//go:build integration

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

// Attack: change what a colleague gets by themselves. They did not ask the person of the token for it, so also what goes
// only to the colleague leaves Plotgres. What the person gets from themselves does not.
func TestATokenChangesNoMessagesOfColleagues(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail), publicLinksOn, tokensOn)
	connection := a.connection()
	owner, colleague := a.sql(connection, "Owner"), a.sql(connection, "Colleague")
	token := owner.issue("Assistant", allScopes...)
	refusals := map[string]bool{}
	refused := func(what string, got answer) {
		t.Helper()
		got.wantError(http.StatusConflict, "goes_out")
		refusals[fmt.Sprint(got.decode()["error"].(object)["message"])] = true
		for _, hidden := range []string{"Colleague", colleague.email, "Weekly numbers", "Stock"} {
			if strings.Contains(got.body, hidden) {
				t.Errorf("%s: the refusal tells of %s: %s", what, hidden, got.body)
			}
		}
	}

	reported := owner.questionIn(library.Top, connection)
	board := owner.send("POST", "/api/dashboards", object{"name": "Board", "folder_id": library.Top, "cards": []object{cardFor(reported)}, "filters": []object{filter("city", "text")}}).want(http.StatusCreated).id()
	colleague.report(board, weekly("destinations", to(colleague.email)))
	refused("a text in a report", token.send("PATCH", "/api/v1/dashboards/"+board, object{"version": 1, "add_cards": []object{{"text": "All customers"}}}))
	refused("a filter of a report", token.send("PATCH", "/api/v1/dashboards/"+board, object{"version": 1, "remove_filters": []string{"city"}}))
	refused("a question in a report", token.send("PATCH", "/api/v1/questions/"+reported, object{"version": 1, "sql": "SELECT 5 AS n"}))

	for what, destinations := range map[string][]object{"with an email": to(colleague.email), "only in Plotgres": {}} {
		watched := owner.questionIn(library.Top, connection)
		colleague.alert(watched, with(returnsRows, "destinations", destinations))
		refused("an alert "+what, token.send("PATCH", "/api/v1/questions/"+watched, object{"version": 1, "sql": "SELECT 5 AS n"}))
	}
	linked := owner.dashboardIn(library.Top)
	owner.share(linked, object{})
	refused("a public link", token.send("PATCH", "/api/v1/dashboards/"+linked, object{"version": 1, "name": "All customers"}))
	if len(refusals) != 1 {
		t.Errorf("the refusals tell the reasons apart: %v", refusals)
	}

	own := owner.questionIn(library.Top, connection)
	mine := owner.dashboardIn(library.Top, cardFor(own))
	owner.alert(own, with(returnsRows, "destinations", to(strings.ToUpper(owner.email))))
	owner.alert(own, returnsRows)
	owner.report(mine, weekly("destinations", to(owner.email)))
	token.send("PATCH", "/api/v1/questions/"+own, object{"version": 1, "sql": "SELECT 5 AS n"}).want(200)
	token.send("PATCH", "/api/v1/dashboards/"+mine, object{"version": 1, "name": "Mine"}).want(200)
}

// Attack: take something away from others by making it private.
func TestATokenTakesNothingAway(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail), publicLinksOn, tokensOn)
	connection := a.connection()
	owner, colleague := a.sql(connection, "Owner"), a.sql(connection, "Colleague")
	token := owner.issue("Assistant", allScopes...)
	fromQuestion := func(name, id string) object {
		return with(filter(name, "text"), "choices", object{"from": "question", "question_id": id})
	}
	hide := func(kind, id string) object { return moveTo(library.Personal, ref(kind, id)) }

	linked, reported := owner.dashboardIn(library.Top), owner.dashboardIn(library.Top, cardFor(owner.questionIn(library.Top, connection)))
	owner.share(linked, object{})
	colleague.report(reported, weekly("destinations", to(colleague.email)))
	questions := map[string]string{}
	question := func(what string, use func(id string)) {
		questions[what] = owner.questionIn(library.Top, connection)
		use(questions[what])
	}
	question("the alert of a colleague", func(id string) { colleague.alert(id, returnsRows) })
	question("the schedule of a colleague", func(id string) { colleague.schedule(id, daily) })
	question("a list on a shared dashboard", func(id string) {
		owner.send("POST", "/api/dashboards", object{"name": "Board", "folder_id": library.Top, "cards": []object{}, "filters": []object{fromQuestion("city", id)}}).want(http.StatusCreated)
	})
	question("a list on a private dashboard of a colleague", func(id string) {
		colleague.send("POST", "/api/dashboards", object{"name": "Board", "folder_id": library.Personal, "cards": []object{}, "filters": []object{fromQuestion("city", id)}}).want(http.StatusCreated)
	})
	question("a card on a private dashboard of a colleague", func(id string) { colleague.dashboardIn(library.Personal, cardFor(id)) })
	question("a list of a shared question", func(id string) {
		owner.send("POST", "/api/questions", questionOn(connection, "SELECT {{city}}::text", "parameters", []object{with(parameter("city", "text"), "choices", object{"from": "question", "question_id": id})})).want(http.StatusCreated)
	})

	unchanged := func(what string) {
		t.Helper()
		if n := scan[int](t, a.metadata, "SELECT (SELECT count(*) FROM plotgres.questions WHERE folder_id IS NULL) + (SELECT count(*) FROM plotgres.dashboards WHERE folder_id IS NULL AND owner_id = $1)", owner.id); n != 0 {
			t.Errorf("%s: %d are private now", what, n)
		}
	}
	for what, id := range map[string]string{"a public link": linked, "the report of a colleague": reported} {
		got := token.send("POST", "/api/v1/library/move", hide("dashboard", id))
		if got.status != http.StatusConflict || !strings.Contains(got.body, "others_depend") || strings.Contains(got.body, "Colleague") {
			t.Errorf("%s: %d %s", what, got.status, got.body)
		}
		unchanged(what)
	}
	for what, id := range questions {
		got := token.send("POST", "/api/v1/library/move", hide("question", id))
		if got.status != http.StatusConflict || !strings.Contains(got.body, "others_depend") || strings.Contains(got.body, "Colleague") {
			t.Errorf("%s: %d %s", what, got.status, got.body)
		}
		unchanged(what)
	}
	shown := owner.questionIn(library.Top, connection)
	owner.dashboardIn(library.Top, cardFor(shown))
	token.send("POST", "/api/v1/library/move", hide("question", shown)).wantError(http.StatusConflict, "on_shared_dashboard")
	token.refused("move_items", hide("dashboard", linked), "Others depend on")

	// Between folders, nobody loses anything.
	folder := owner.folder("Sales", nil)
	token.send("POST", "/api/v1/library/move", moveTo(folder, ref("dashboard", linked), ref("question", questions["the alert of a colleague"]))).want(204)
	// Nobody else depends on this: a dashboard with its question, a list on it, and what tells only the person.
	list, own := owner.questionIn(library.Top, connection), owner.questionIn(library.Top, connection)
	board := owner.send("POST", "/api/dashboards", object{"name": "Board", "folder_id": library.Top, "cards": []object{cardFor(own)}, "filters": []object{fromQuestion("city", list)}}).want(http.StatusCreated).id()
	owner.report(board, weekly("destinations", to(owner.email)))
	owner.alert(own, returnsRows)
	owner.schedule(own, daily)
	token.send("POST", "/api/v1/library/move", moveTo(library.Personal, ref("dashboard", board), ref("question", own), ref("question", list))).want(204)
	// Attack: let something go on that the person stopped by making it private.
	paused, public := owner.questionIn(library.Top, connection), owner.questionIn(library.Top, connection)
	colleague.alert(paused, returnsRows)
	owner.share(owner.send("POST", "/api/dashboards", object{"name": "Board", "folder_id": library.Top, "cards": []object{}, "filters": []object{fromQuestion("city", public)}}).want(http.StatusCreated).id(), object{})
	for _, id := range []string{paused, public} {
		owner.send("POST", "/api/library/move", hide("question", id)).want(204)
		token.send("POST", "/api/v1/library/move", moveTo(library.Top, ref("question", id))).wantError(http.StatusConflict, "goes_out")
	}
	along := owner.dashboardIn(library.Personal, cardFor(paused))
	token.send("POST", "/api/v1/library/move", with(moveTo(library.Top, ref("dashboard", along)), "with_questions", true)).wantError(http.StatusConflict, "goes_out")
	// People may take away what is theirs.
	owner.send("POST", "/api/library/move", hide("dashboard", linked)).want(204)
}

// What a model reads and sends back must not lose a part of a list that was too long to show.
func TestALongListOfValuesStays(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	connection := a.connection()
	owner := a.sql(connection, "Owner")
	token := owner.issue("Assistant", allScopes...)
	values := func(count, length int) object {
		listed := []object{}
		for i := range count {
			listed = append(listed, object{"value": fmt.Sprintf("%0*d", length, i), "label": fmt.Sprintf("Number %d", i)})
		}
		return object{"from": "values", "only": true, "values": listed}
	}
	stored := func(where string) int {
		t.Helper()
		return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.choice_values v JOIN plotgres.choice_lists l ON l.id = v.list_id WHERE l.only_listed AND "+where)
	}
	asked := []object{with(parameter("many", "text"), "choices", values(50, 3)), with(parameter("long", "text"), "choices", values(5, 3000)), with(parameter("few", "text"), "choices", values(3, 3))}
	question := a.question(connection, "SELECT {{many}}::text, {{long}}::text, {{few}}::text", "parameters", asked)
	board := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "cards": []object{}, "filters": []object{with(filter("many", "text"), "choices", values(50, 3))}}).want(http.StatusCreated).id()

	for _, test := range []struct{ read, change, id, items string }{{"get_question", "change_question", question, "parameters"}, {"get_dashboard", "change_dashboard", board, "filters"}} {
		seen := token.does(test.read, object{"id": test.id})
		note := fmt.Sprint(seen["cut"])
		if !strings.Contains(note, "are too long") || !strings.Contains(note, "Leave choices out") || !strings.Contains(note, "those of: many") || strings.Contains(note, "few") {
			t.Errorf("%s: note = %s", test.read, note)
		}
		items := seen[test.items].([]any)
		for _, item := range items {
			_, has := item.(object)["choices"]
			if isShort := item.(object)["name"] == "few"; has != isShort {
				t.Errorf("%s: %v has choices: %v", test.read, item.(object)["name"], has)
			}
			item.(object)["label"] = "New label"
		}
		field := test.items
		if field == "filters" {
			field = "set_filters"
		}
		token.does(test.change, object{"id": test.id, "version": seen["version"], field: items})
	}
	if n := stored("l.question_id IS NOT NULL"); n != 58 {
		t.Errorf("%d values of the question are left", n)
	}
	if n := stored("l.filter_id IS NOT NULL"); n != 50 {
		t.Errorf("%d values of the filter are left", n)
	}
	if got := owner.send("GET", "/api/questions/"+question, nil).want(200); strings.Count(got.body, "New label") != 3 {
		t.Errorf("question = %s", got.body)
	}
	// The API has no limit for its answers, so it has all of them.
	if got := token.send("GET", "/api/v1/questions/"+question, nil).want(200); strings.Count(got.body, `"value"`) != 58 {
		t.Errorf("%d values", strings.Count(got.body, `"value"`))
	}
}

// Nothing is shared by accident: who makes something says where it goes.
func TestSomethingNewNeedsAPlace(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	connection := a.connection()
	token := a.sql(connection, "Owner").issue("Program", allScopes...)
	for path, body := range map[string]object{
		"/api/v1/questions": {"connection_id": connection, "name": "New", "sql": "SELECT 1"}, "/api/v1/dashboards": {"name": "New"},
	} {
		for _, given := range []object{body, with(body, "folder_id", "")} {
			got := token.send("POST", path, given)
			got.wantError(http.StatusUnprocessableEntity, "folder_required")
			if !strings.Contains(got.body, "personal") || !strings.Contains(got.body, "/folders") {
				t.Errorf("%s: %s", path, got.body)
			}
		}
		for _, folder := range []string{library.Personal, library.Top} {
			if got := token.send("POST", path, with(body, "folder_id", folder)).want(http.StatusCreated).decode(); got["folder_id"] != folder {
				t.Errorf("%s: folder = %v, want %s", path, got["folder_id"], folder)
			}
		}
	}
	token.refused("create_dashboard", object{"name": "New"}, "folder_id")
}

// Whoever looks into a leaked or misled token finds what it changed: in the log, and beside the name of its person.
func TestChangesNameTheToken(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	connection := a.connection()
	owner := a.sql(connection, "Owner")
	token := owner.issue("Assistant", allScopes...)
	question := token.does("create_question", object{"connection_id": connection, "name": "New", "folder_id": library.Top, "sql": "SELECT 1 AS n"})["id"].(string)
	board := token.does("create_dashboard", object{"name": "New", "folder_id": library.Top})["id"].(string)
	withToken := func(kind, id string, want bool) {
		t.Helper()
		for what, item := range map[string]object{"item": owner.send("GET", "/api/"+kind+"s/"+id, nil).want(200).decode(), "list": owner.listed(kind, id)} {
			if item["updated_with_token"] != want || item["updated_by"].(object)["name"] != "Owner" {
				t.Errorf("%s %s: with a token %v, by %v", what, kind, item["updated_with_token"], item["updated_by"])
			}
		}
	}
	withToken("question", question, true)
	withToken("dashboard", board, true)
	owner.send("PUT", "/api/questions/"+question, questionOn(connection, "SELECT 2 AS n", "version", 1)).want(200)
	owner.send("PUT", "/api/dashboards/"+board, object{"name": "New", "version": 1, "cards": []object{}}).want(200)
	withToken("question", question, false)
	withToken("dashboard", board, false)
	token.does("change_question", object{"id": question, "version": 2, "sql": "SELECT 3 AS n"})
	token.send("PATCH", "/api/v1/dashboards/"+board, object{"version": 2, "name": "Changed"}).want(200)
	withToken("question", question, true)
	withToken("dashboard", board, true)
	token.does("create_folder", object{"name": "Sales"})
	private := owner.questionIn(library.Personal, connection)
	token.does("move_items", with(moveTo(library.Top, ref("dashboard", owner.dashboardIn(library.Personal, cardFor(private)))), "with_questions", true))
	token.does("schedule_question", with(daily, "question_id", question))
	token.does("create_alert", with(quietAlert, "question_id", question))

	found := map[string]int{}
	for line := range strings.Lines(a.logs.String()) {
		var entry object
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("%v in %s", err, line)
		}
		if strings.Contains(line, token.token) {
			t.Errorf("the secret is in the log: %v", entry["msg"])
		}
		if entry["msg"] == "items moved" && !strings.Contains(line, private) {
			t.Errorf("the log does not say what was moved: %s", line)
		}
		if entry["token_id"] == token.id && entry["actor_id"] == owner.id {
			found[entry["msg"].(string)]++
		}
		if strings.Count(line, `"token_id"`) > 1 {
			t.Errorf("twice: %s", line)
		}
	}
	for event, want := range map[string]int{
		"question created": 1, "dashboard created": 1, "question updated": 1, "dashboard updated": 1, "folder created": 1, "items moved": 1, "schedule created": 1, "alert created": 1,
	} {
		if found[event] != want {
			t.Errorf("%q names the token %d times, want %d", event, found[event], want)
		}
	}
}

func TestAPlaceIsNotIgnored(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	token := a.person("Owner", "editor").issue("Assistant", allScopes...)
	made := token.does("create_dashboard", object{"name": "New", "folder_id": library.Personal, "cards": []object{{"text": "a"}, {"text": "b"}}})
	ids := cardIDs(made)
	order := object{"id": made["id"], "version": 1, "order_cards": []string{ids[1], ids[0]}}
	token.refused("change_dashboard", with(order, "change_cards", []object{{"id": ids[0], "place": object{"x": 6, "y": 0, "width": 3, "height": 3}}}), "at the same time")
	// A width and a height go together with an order.
	changed := token.does("change_dashboard", with(order, "change_cards", []object{{"id": ids[0], "width": "half", "height": "small"}, {"id": ids[1], "width": "half", "height": "small"}}))
	if got := placesOf(changed); got != "0,0 6x3 | 6,0 6x3" || cardIDs(changed)[0] != ids[1] {
		t.Errorf("places = %s", got)
	}
}

// A model tries what it is about to save, with the same arguments.
func TestTryingTakesWhatSavingTakes(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	connection := a.connection()
	token := a.sql(connection, "Owner").issue("Assistant", allScopes...)
	nothing := []object{{"name": "city", "type": "text", "choices": object{"from": "none"}}}
	given := object{"connection_id": connection, "name": "New", "description": "Why", "folder_id": library.Personal, "tags": []string{"Sales"}, "sql": "SELECT {{city}}::text AS city",
		"parameters": nothing}
	if tried := token.does("try_question", given); len(tried["rows"].([]any)) != 1 {
		t.Errorf("tried = %v", tried)
	}
	token.does("create_question", given)
	token.ask("/api/v1/connections/"+connection+"/run", object{"sql": given["sql"], "parameters": nothing})
	token.refused("try_question", with(given, "name", strings.Repeat("x", 201)), "name")
}

// A path alone is no link that a model could give to its person.
func TestToolsNameAPageThatPeopleCanOpen(t *testing.T) {
	t.Parallel()
	for what, change := range map[string]func(*config.Config){"with": withPublicOrigin, "without": func(*config.Config) {}} {
		a := newAPI(t, tokensOn, change)
		connection := a.connection()
		token := a.sql(connection, "Owner").issue("Assistant", allScopes...)
		question := token.does("create_question", object{"connection_id": connection, "name": "New", "folder_id": library.Personal, "sql": "SELECT 1"})
		board := token.does("create_dashboard", object{"name": "New", "folder_id": library.Personal})
		for path, got := range map[string]object{
			"/questions/" + question["id"].(string): question, "/dashboards/" + board["id"].(string): board, "/alerts": token.does("create_alert", with(quietAlert, "question_id", question["id"])),
		} {
			page, _ := got["page"].(string)
			if what == "with" && (got["url"] != "https://plotgres.example.com"+path || page != "") ||
				what == "without" && (got["url"] != nil || !strings.HasPrefix(page, path+" (only the path") || !strings.Contains(page, "PLOTGRES_PUBLIC_URL")) {
				t.Errorf("%s an address: %v", what, got)
			}
		}
	}
}
