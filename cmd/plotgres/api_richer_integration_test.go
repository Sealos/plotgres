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

func note(body string, changes ...any) object {
	return with(object{"kind": "text", "title": "", "body": body, "x": 0, "y": 0, "width": 6, "height": 2}, changes...)
}

// layout says which text is on which tab and where, in the order of the answer.
func layout(dashboard object) string {
	names := map[any]string{}
	for _, t := range dashboard["tabs"].([]any) {
		names[t.(object)["id"]] = t.(object)["name"].(string)
	}
	var cards []string
	for _, c := range cardsOf(dashboard) {
		cards = append(cards, fmt.Sprintf("%s:%v@%v", names[c["tab_id"]], c["body"], c["y"]))
	}
	return strings.Join(cards, " ")
}

func TestTabsOfADashboard(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	board := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "tabs": []object{{"name": " One "}, {"name": "Two"}},
		"cards": []object{note("b", "tab", "Two", "x", 6), note("a"), note("c", "tab", "Two", "y", 2)}}).want(http.StatusCreated).decode()
	if got := layout(board); got != "One:a@0 Two:b@0 Two:c@2" {
		t.Fatalf("the dashboard has %s", got)
	}
	path := "/api/dashboards/" + board["id"].(string)
	tabs, cards := board["tabs"].([]any), cardsOf(board)
	one, two := tabs[0].(object), tabs[1].(object)
	kept := func(card object, changes ...any) object {
		return with(object{"id": card["id"], "x": card["x"], "y": card["y"], "width": card["width"], "height": card["height"]}, changes...)
	}
	version := 1
	put := func(changes ...any) answer {
		return a.admin.send("PUT", path, with(object{"name": "Board", "version": version, "cards": []object{kept(cards[0]), kept(cards[1]), kept(cards[2])}}, changes...))
	}
	saved := func(want string, changes ...any) object {
		t.Helper()
		got := put(changes...).want(http.StatusOK).decode()
		version++
		if layout(got) != want {
			t.Errorf("%v: %s, want %s", changes, layout(got), want)
		}
		return got
	}
	saved("One:a@0 Two:b@0 Two:c@2") // What is left out stays.
	// They swap their names and places, so the cards come in another order.
	saved("One:b@0 One:c@2 Two:a@0", "tabs", []object{{"id": two["id"], "name": "One"}, {"id": one["id"], "name": "Two"}})
	saved("Two:a@0 New:b@0 New:c@2", "tabs", []object{{"id": one["id"], "name": "Two"}, {"name": "New"}},
		"cards", []object{kept(cards[0]), kept(cards[1], "tab", "New"), kept(cards[2], "tab", "New")})
	for what, changes := range map[string][]any{
		"the same name":  {"tabs", []object{{"name": "X"}, {"name": "X "}}},
		"no name":        {"tabs", []object{{"name": " "}}},
		"two lines":      {"tabs", []object{{"name": "a\nb"}}},
		"an unknown tab": {"cards", []object{kept(cards[0], "tab", "Nowhere")}},
		"too many": {"tabs", func() (all []object) {
			for i := range 21 {
				all = append(all, object{"name": fmt.Sprint(i)})
			}
			return all
		}()},
	} {
		if got := put(changes...); got.status != http.StatusUnprocessableEntity || !strings.Contains(got.body, `"code":"invalid_tab"`) {
			t.Errorf("%s: %d %s", what, got.status, got.body)
		}
	}
	// A tab of another dashboard is not moved here. This one gets a new tab with the name.
	other := a.admin.send("POST", "/api/dashboards", object{"name": "Other", "tabs": []object{{"name": "Theirs"}}, "cards": []object{note("x")}}).want(http.StatusCreated).decode()
	stolen := saved("Mine:a@0 Mine:b@0 Mine:c@2", "tabs", []object{{"id": other["tabs"].([]any)[0].(object)["id"], "name": "Mine"}})
	if got := a.admin.send("GET", "/api/dashboards/"+other["id"].(string), nil).decode(); layout(got) != "Theirs:x@0" || stolen["tabs"].([]any)[0].(object)["id"] == got["tabs"].([]any)[0].(object)["id"] {
		t.Errorf("the other dashboard has %s", layout(got))
	}
	saved(":a@0 :b@0 :c@2", "tabs", []object{})
	a.admin.send("POST", "/api/library/archive", object{"items": []object{ref("dashboard", other["id"].(string))}}).want(http.StatusNoContent)
	a.admin.send("POST", "/api/library/delete", object{"items": []object{ref("dashboard", other["id"].(string))}}).want(http.StatusNoContent)
	if left := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.dashboard_tabs"); left != 0 {
		t.Errorf("%d tabs are left", left)
	}
}

func TestFormatOfTexts(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	board := a.dashboard(note("# New"), note("*as it is*", "y", 2, "format", "plain"))
	formats := func(board object) string {
		return fmt.Sprint(cardsOf(board)[0]["format"], " ", cardsOf(board)[1]["format"])
	}
	if got := formats(board); got != "markdown plain" {
		t.Fatalf("formats = %s", got)
	}
	path := "/api/dashboards/" + board["id"].(string)
	first, second := cardsOf(board)[0], cardsOf(board)[1]
	keep := func(card object, changes ...any) object {
		return with(object{"id": card["id"], "x": 0, "y": card["y"], "width": 6, "height": 2}, changes...)
	}
	changed := a.admin.send("PUT", path, object{"name": "B", "version": 1, "cards": []object{keep(first, "body", "x"), keep(second, "format", "markdown")}}).want(http.StatusOK).decode()
	if got := formats(changed); got != "markdown markdown" {
		t.Errorf("formats = %s", got)
	}
	a.admin.send("PUT", path, object{"name": "B", "version": 2, "cards": []object{keep(first, "format", "html")}}).wantError(http.StatusUnprocessableEntity, "invalid_card")
	question := a.question(a.connection(), "SELECT 1")
	a.admin.send("POST", "/api/dashboards", object{"name": "B", "cards": []object{with(cardFor(question), "format", "plain")}}).wantError(http.StatusUnprocessableEntity, "invalid_card")
}

func TestTabsThroughAPublicLink(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.allowLinks()
	board := s.admin.send("POST", "/api/dashboards", object{"name": "Tabs", "tabs": []object{{"name": "Orders"}, {"name": "Salaries"}, {"name": "Notes"}, {"name": "Empty"}}, "cards": []object{
		with(cardFor(s.question), "tab", "Orders"), with(cardFor(s.hiddenQuestion), "tab", "Salaries"), note("[x](/)", "tab", "Notes"), note("below", "tab", "Notes", "y", 2),
	}}).want(http.StatusCreated).decode()
	link, _ := s.editor.share(board["id"].(string), object{})
	single, _ := s.editor.share(board["id"].(string), object{"card_id": cardsOf(board)[2]["id"]})
	s.grant(s.people, s.editor, access.None)
	dashboard, cards := link.cards()
	tabs := dashboard["tabs"].([]any)
	if len(tabs) != 2 || tabs[0].(object)["name"] != "Orders" || tabs[1].(object)["name"] != "Notes" || len(tabs[0].(object)) != 2 {
		t.Fatalf("a visitor sees the tabs %v", tabs)
	}
	if len(cards) != 3 || cards[0]["tab"] != tabs[0].(object)["key"] || cards[1]["tab"] != tabs[1].(object)["key"] || cards[1]["y"] != 0.0 || cards[2]["y"] != 2.0 || cards[1]["format"] != "markdown" {
		t.Errorf("the cards are %v", cards)
	}
	for _, tab := range board["tabs"].([]any) {
		if id := tab.(object)["id"].(string); strings.Contains(link.open().body, id) {
			t.Error("a visitor learns the identifier of a tab")
		}
	}
	link.run(dashboard, cards[0], object{}).want(http.StatusOK)
	if one, only := single.cards(); len(one["tabs"].([]any)) != 0 || len(only) != 1 || only[0]["tab"] != nil {
		t.Errorf("a link to one card has %v and %v", one["tabs"], only)
	}
}

func TestTabsAndTextsInAReport(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	board := a.admin.send("POST", "/api/dashboards", object{"name": "Report", "tabs": []object{{"name": "First <tab>"}, {"name": "Second"}, {"name": "Nothing here"}}, "cards": []object{
		note("## Heading\n**Bold** <i>no</i> and [orders](/dashboards/1?a=b&c=d) [bad](javascript:alert(1))\n\n- item", "tab", "First <tab>"),
		note("*plain*", "tab", "Second", "format", "plain"),
	}}).want(http.StatusCreated).decode()
	preview := a.admin.send("POST", "/api/dashboards/"+board["id"].(string)+"/reports/preview", weekly()).want(http.StatusOK).decode()
	wantTexts(t, "the email", preview["html"].(string), []string{
		"First &lt;tab&gt;</h2>", "Heading</h4>", "<strong>Bold</strong> &lt;i&gt;no&lt;/i&gt;", `<a href="https://plotgres.example.com/dashboards/1?a=b&amp;c=d"`, "[bad](javascript:alert(1))", "<li>item</li>", "Second</h2>", "*plain*",
	}, []string{`href="javascript`, "<i>no", "Nothing here"})
	wantTexts(t, "the text", preview["text"].(string), []string{"First <tab>\n###########\n\nHeading\n\nBold <i>no</i> and orders (https://plotgres.example.com/dashboards/1?a=b&c=d)", "- item", "Second\n######", "*plain*"}, nil)
}

// An administrator can own a dashboard with a question that is private to somebody else, which they may not send.
func TestAMissingCardStaysOnItsTabInAReport(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	connection := a.connection()
	owner := a.sql(connection, "Owner")
	question := owner.questionIn(library.Personal, connection)
	board := owner.send("POST", "/api/dashboards", object{"name": "Report", "folder_id": library.Personal, "tabs": []object{{"name": "First tab"}, {"name": "Second tab"}}, "cards": []object{
		with(cardFor(a.question(connection, "SELECT 2 AS left_over")), "tab", "First tab"),
		with(cardFor(question), "tab", "Second tab"),
		note("below", "tab", "Second tab", "y", 4),
	}}).want(http.StatusCreated).id()
	a.admin.send("POST", "/api/library/transfer", object{"items": []object{ref("dashboard", board)}, "owner_id": a.admin.id}).want(http.StatusNoContent)
	text := a.admin.send("POST", "/api/dashboards/"+board+"/reports/preview", weekly()).want(http.StatusOK).decode()["text"].(string)
	first, second, missing := strings.Index(text, "First tab\n"), strings.Index(text, "Second tab\n"), strings.Index(text, "A card that cannot be shown")
	if first < 0 || second < first || missing < second || strings.Count(text, "Second tab\n") != 1 {
		t.Errorf("the tabs are at %d and %d, and the missing card at %d: %s", first, second, missing, text)
	}
}

func TestProgramsUseTabs(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	owner := a.sql(a.connection(), "Owner")
	token := owner.issue("Assistant", allScopes...)
	shape := func(d object) string {
		var cards []string
		for i, c := range d["cards"].([]any) {
			cards = append(cards, fmt.Sprintf("%v:%v@%s", c.(object)["tab"], c.(object)["text"], strings.Fields(strings.Split(placesOf(d), " | ")[i])[0]))
		}
		return fmt.Sprint(d["tabs"], " ", strings.Join(cards, " "))
	}
	made := token.does("create_dashboard", object{"name": "Tabs", "folder_id": library.Personal, "tabs": []string{"One", "Two"},
		"cards": []object{{"text": "a"}, {"text": "b", "tab": "Two"}, {"text": "c", "tab": "Two"}}})
	if got := shape(made); got != "[One Two] One:a@0,0 Two:b@0,0 Two:c@0,2" {
		t.Fatalf("made %s", got)
	}
	ids, version := cardIDs(made), 1
	change := func(want string, arguments object) object {
		t.Helper()
		got := token.does("change_dashboard", with(arguments, "id", made["id"], "version", version))
		version++
		if shape(got) != want {
			t.Errorf("%v: %s, want %s", arguments, shape(got), want)
		}
		return got
	}
	change("[Two First] Two:c@0,0 First:a@0,0 First:b@0,2", object{"rename_tabs": object{"One": "First"}, "tabs": []string{"Two", "First"}, "change_cards": []object{{"id": ids[1], "tab": "First"}}})
	token.refused("change_dashboard", object{"id": made["id"], "version": version, "tabs": []string{"First"}}, "has cards")
	token.refused("change_dashboard", object{"id": made["id"], "version": version, "rename_tabs": object{"One": "X"}}, "no tab named")
	token.refused("change_dashboard", object{"id": made["id"], "version": version, "add_cards": []object{{"text": "x", "tab": "One"}}}, "no tab named")
	change("[First] First:a@0,0 First:b@0,2", object{"tabs": []string{"First"}, "remove_cards": []string{ids[2]}})
	change("[First Last] First:b@0,0 First:a@0,2 Last:d@0,0", object{"tabs": []string{"First", "Last"}, "order_cards": []string{ids[1], ids[0]}, "add_cards": []object{{"text": "d", "tab": "Last"}}})
	change("[] <nil>:b@0,0 <nil>:a@0,2 <nil>:d@0,4", object{"tabs": []string{}})
	change("[Again] Again:b@0,0 Again:a@0,2 Again:d@0,4", object{"tabs": []string{"Again"}})

	// The addresses take and give the same.
	got := token.send("PATCH", "/api/v1/dashboards/"+made["id"].(string), object{"version": version, "change_cards": []object{{"id": ids[0], "text_format": "plain"}}}).want(http.StatusOK).decode()
	if card := got["cards"].([]any)[1].(object); card["text_format"] != "plain" || card["tab"] != "Again" || fmt.Sprint(got["tabs"]) != "[Again]" {
		t.Errorf("the address answers %v", got)
	}
}

func TestCopyOfADashboard(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.allowLinks()
	s.grant(s.orders, s.editor, access.SQL)
	s.grant(s.people, s.editor, access.None)
	private := s.editor.send("POST", "/api/questions", questionOn(s.orders, "SELECT 'mine' AS city", "name", "Mine", "folder_id", library.Personal)).want(http.StatusCreated).id()
	board := s.admin.send("POST", "/api/dashboards", object{"name": "Original", "description": "About", "refresh_seconds": 60, "tags": []string{"sales"},
		"tabs": []object{{"name": "One"}, {"name": "Two"}},
		"filters": []object{
			{"name": "city", "label": "City", "type": "text", "default_value": "Oslo", "choices": object{"from": "question", "question_id": s.question, "only": true}},
			{"name": "secret", "label": "Secret", "type": "text"}},
		"cards": []object{
			with(cardFor(s.hiddenQuestion), "tab", "One"), note("*Text*", "tab", "One", "y", 4),
			with(cardFor(s.question), "tab", "Two", "mappings", feeds("city", "city", "zebra_secret", "secret")), with(cardFor(s.question), "tab", "Two", "y", 4, "title", "Again"),
		}}).want(http.StatusCreated).decode()
	id := board["id"].(string)
	s.admin.share(id, object{})
	path := "/api/dashboards/" + id + "/copy"

	s.editor.send("POST", path, object{"name": "Copy"}).wantError(http.StatusUnprocessableEntity, "unknown_folder")
	s.editor.send("POST", path, object{"name": " ", "folder_id": library.Personal}).wantError(http.StatusUnprocessableEntity, "invalid_name")
	viewer := s.person("Viewer", server.RoleViewer)
	viewer.send("POST", path, object{"name": "Copy", "folder_id": library.Personal}).wantError(http.StatusForbidden, "forbidden")

	open := func(made object) object {
		return s.editor.send("GET", "/api/dashboards/"+made["id"].(string), nil).want(http.StatusOK).decode()
	}
	questionsOf := func(board object) string {
		var names []string
		for _, c := range cardsOf(board) {
			if q, ok := c["question"].(object); ok {
				names = append(names, fmt.Sprint(q["name"], "/", c["title"]))
			}
		}
		return strings.Join(names, ", ")
	}
	made := s.editor.send("POST", path, object{"name": "Copy", "folder_id": library.Personal}).want(http.StatusCreated).decode()
	copied := open(made)
	if made["cards_left_out"] != 1.0 || made["questions_shared"] != 0.0 || made["lists_left_out"] != 0.0 {
		t.Errorf("the answer is %v", made)
	}
	if layout(copied) != "One:*Text*@0 Two:<nil>@0 Two:<nil>@4" || questionsOf(copied) != "Orders by city/, Orders by city/Again" {
		t.Errorf("the copy has %s with %s", layout(copied), questionsOf(copied))
	}
	if copied["owner"].(object)["id"] != s.editor.id || copied["folder_id"] != library.Personal || copied["description"] != "About" || copied["refresh_seconds"] != 60.0 ||
		fmt.Sprint(copied["tags"]) != "[sales]" || copied["version"] != 1.0 || len(filtersOf(copied)) != 2 || len(cardsOf(copied)[1]["mappings"].([]any)) != 2 {
		t.Errorf("the copy is %v", copied)
	}
	if n := scan[int](t, s.metadata, "SELECT count(*) FROM plotgres.share_links WHERE dashboard_id = $1", made["id"]); n != 0 {
		t.Error("the copy has a public link")
	}

	// With its questions, each of them once. A filter reads its list from the copy too.
	made = s.editor.send("POST", path, object{"name": "Whole", "folder_id": library.Top, "with_questions": true}).want(http.StatusCreated).decode()
	copied = open(made)
	if got := questionsOf(copied); got != "Orders by city (copy)/Orders by city, Orders by city (copy)/Again" {
		t.Errorf("the copy has %s", got)
	}
	question := cardsOf(copied)[1]["question"].(object)
	if other := cardsOf(copied)[2]["question"].(object); question["id"] == s.question || other["id"] != question["id"] || question["owner"].(object)["id"] != s.editor.id || question["folder_id"] != library.Top {
		t.Errorf("the copied questions are %v and %v", question, other)
	}
	if list := filtersOf(copied)[0]["choices"].(object); list["question_id"] != question["id"] || list["only"] != true {
		t.Errorf("the list is %v", list)
	}
	card := cardsOf(copied)[1]["id"].(string)
	if got := s.editor.runAt("/api/dashboards/"+made["id"].(string)+"/cards/"+card+"/run", object{}); got.failure() != nil || len(got.rows) != 1 || *got.rows[0][0] != "Oslo" {
		t.Errorf("the card of the copy: %v", got)
	}

	// A question that somebody may only see stays the same one.
	s.grant(s.orders, s.editor, access.View)
	made = s.editor.send("POST", path, object{"name": "Seen", "folder_id": library.Top, "with_questions": true}).want(http.StatusCreated).decode()
	if made["questions_shared"] != 1.0 || questionsOf(open(made)) != "Orders by city/, Orders by city/Again" {
		t.Errorf("the answer is %v", made)
	}
	s.grant(s.orders, s.editor, access.SQL)

	// A private question does not get onto a dashboard of the team, unless it is copied into that folder.
	mine := s.editor.send("POST", "/api/dashboards", object{"name": "Mine", "folder_id": library.Personal, "cards": []object{cardFor(private)}}).want(http.StatusCreated).id()
	s.editor.send("POST", "/api/dashboards/"+mine+"/copy", object{"name": "Team", "folder_id": library.Top}).wantError(http.StatusConflict, "private_question")
	s.admin.send("POST", "/api/dashboards/"+mine+"/copy", object{"name": "Taken", "folder_id": library.Personal}).wantError(http.StatusConflict, "private_question")
	s.editor.send("POST", "/api/dashboards/"+mine+"/copy", object{"name": "Again", "folder_id": library.Personal}).want(http.StatusCreated)
	s.editor.send("POST", "/api/dashboards/"+mine+"/copy", object{"name": "Team", "folder_id": library.Top, "with_questions": true}).want(http.StatusCreated)
	if folder := scan[*string](t, s.metadata, "SELECT folder_id::text FROM plotgres.questions WHERE id = $1", private); folder != nil {
		t.Error("the private question was shared")
	}
	s.person("Other", server.RoleEditor).send("POST", "/api/dashboards/"+mine+"/copy", object{"name": "X", "folder_id": library.Personal}).wantError(http.StatusNotFound, "not_found")
}

// The question of a card can change after a filter was mapped to it. The copy must not show rows that nobody filtered.
func TestCopyWithAFilterThatDoesNotFit(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	question := a.question(connection, "SELECT {{city}}::text", "parameters", []object{parameter("city", "text")})
	board := a.admin.send("POST", "/api/dashboards", object{"name": "D", "tabs": []object{{"name": "One"}}, "filters": []object{filter("city", "text")},
		"cards": []object{with(cardFor(question), "mappings", feeds("city", "city"))}}).want(http.StatusCreated).decode()
	for i, change := range [][]any{
		{"sql", "SELECT coalesce({{town}}::text, 'all')", "parameters", []object{parameter("town", "text")}},
		{"sql", "SELECT coalesce({{city}}::text, 'all')", "parameters", []object{parameter("city", "integer")}},
	} {
		a.admin.send("PUT", "/api/questions/"+question, questionOn(connection, "", append(change, "version", i+1)...)).want(http.StatusOK)
		for _, withQuestions := range []bool{false, true} {
			made := a.admin.send("POST", "/api/dashboards/"+board["id"].(string)+"/copy", object{"name": "Copy", "folder_id": library.Top, "with_questions": withQuestions}).want(http.StatusCreated).id()
			copied := a.admin.send("GET", "/api/dashboards/"+made, nil).want(http.StatusOK).decode()
			for _, d := range []object{board, copied} {
				run := runPath(d, cardsOf(d)[0])
				a.admin.send("POST", run, object{"filters": object{"city": "7"}}).wantError(http.StatusUnprocessableEntity, "filter_outdated")
				if got := a.admin.rowOf(run, object{}); got != "all" {
					t.Errorf("without a value: %q", got)
				}
			}
		}
	}
}

func TestOwnersWithdrawLinksOfOthers(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.allowLinks()
	owner, other := s.person("Owner", server.RoleEditor), s.person("Other", server.RoleEditor)
	board := owner.send("POST", "/api/dashboards", object{"name": "Board", "cards": []object{note("x")}}).want(http.StatusCreated).id()
	path := "/api/dashboards/" + board + "/share-links"
	seen := func(p *person) int {
		return len(p.send("GET", path, nil).want(http.StatusOK).decode()["links"].([]any))
	}
	link, id := s.editor.share(board, object{})
	if seen(owner) != 1 || seen(s.editor) != 1 || seen(other) != 0 {
		t.Error("somebody sees too much or too little")
	}
	other.send("DELETE", "/api/share-links/"+id, nil).wantError(http.StatusNotFound, "not_found")
	other.send("GET", "/api/share-links/"+id+"/tables", nil).wantError(http.StatusNotFound, "not_found")
	owner.send("DELETE", "/api/share-links/"+id, nil).want(http.StatusNoContent)
	link.open().gone("a link that the owner withdrew")
	event := s.admin.events("?kind=sharing")[0]
	if text := fmt.Sprint(event); event["action"] != "share_link_revoked" || !strings.Contains(text, "share_link_maker") || !strings.Contains(text, "Zebra") || !strings.Contains(text, "Owner") {
		t.Errorf("the audit log has %v", event)
	}

	// The right goes with the ownership, and an owner has to be an editor.
	_, id = s.editor.share(board, object{})
	s.admin.send("POST", "/api/library/transfer", object{"items": []object{ref("dashboard", board)}, "owner_id": other.id}).want(http.StatusNoContent)
	owner.send("DELETE", "/api/share-links/"+id, nil).wantError(http.StatusNotFound, "not_found")
	s.exec("UPDATE plotgres.users SET role = 'viewer' WHERE id = $1", other.id)
	other.send("DELETE", "/api/share-links/"+id, nil).wantError(http.StatusNotFound, "not_found")
	s.exec("UPDATE plotgres.users SET role = 'editor' WHERE id = $1", other.id)
	other.send("DELETE", "/api/share-links/"+id, nil).want(http.StatusNoContent)
}
