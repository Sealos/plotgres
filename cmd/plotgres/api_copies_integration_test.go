//go:build integration

package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/library"
)

// questionsOn returns those of the cards of a dashboard, in the order of the cards.
func questionsOn(dashboard object) []object {
	var found []object
	for _, card := range cardsOf(dashboard) {
		if q, ok := card["question"].(object); ok {
			found = append(found, q)
		}
	}
	return found
}

func (p *person) open(kind, id string) object {
	p.a.t.Helper()
	return p.send("GET", "/api/"+kind+"/"+id, nil).want(http.StatusOK).decode()
}

func (p *person) copyWithQuestions(board, folder string) object {
	p.a.t.Helper()
	id := p.send("POST", "/api/dashboards/"+board+"/copy", object{"name": "Copy", "folder_id": folder, "with_questions": true}).want(http.StatusCreated).id()
	return p.open("dashboards", id)
}

// sourceOf returns the question that another one reads.
func (p *person) sourceOf(question any) any {
	p.a.t.Helper()
	return p.open("questions", question.(string))["definition"].(object)["source"].(object)["question_id"]
}

func TestCopiesOfQuestionsReadEachOther(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	owner, colleague := a.sql(id, "Owner"), a.sql(id, "Colleague")
	private := []any{"folder_id", library.Personal}
	on := func(question string) object { return with(countItems, "source", readingFrom(question)) }
	first := owner.build(id, countItems, private...)
	second := owner.build(id, on(first), private...)
	third := owner.build(id, on(second), private...)

	// Whatever comes first on the dashboard. All are private, and their copies are not.
	for _, order := range [][3]string{{third, second, first}, {first, second, third}, {second, third, first}} {
		var cards []object
		for i, question := range order {
			cards = append(cards, with(cardFor(question), "y", 4*i))
		}
		copied := owner.copyWithQuestions(owner.dashboardIn(library.Personal, cards...), library.Top)
		of := map[string]any{}
		for i, q := range questionsOn(copied) {
			of[order[i]] = q["id"]
		}
		if of[first] == first || owner.sourceOf(of[second]) != of[first] || owner.sourceOf(of[third]) != of[second] {
			t.Errorf("the copies %v read %v and %v", of, owner.sourceOf(of[second]), owner.sourceOf(of[third]))
		}
		colleague.runAt("/api/questions/"+of[third].(string)+"/run", object{})
	}
	if owner.sourceOf(third) != second || owner.sourceOf(second) != first {
		t.Error("the originals changed")
	}

	// What is not on the dashboard stays the original, and can then not be private.
	board := owner.dashboardIn(library.Personal, cardFor(third), with(cardFor(first), "y", 4))
	owner.send("POST", "/api/dashboards/"+board+"/copy", object{"name": "Copy", "folder_id": library.Top, "with_questions": true}).wantError(http.StatusConflict, "reads_private")
	if got := owner.sourceOf(questionsOn(owner.copyWithQuestions(board, library.Personal))[0]["id"]); got != second {
		t.Errorf("the copy reads %v", got)
	}
}

// A list of values can come from another question too.
func TestCopiesOfQuestionsTakeTheirListsFromEachOther(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	cities := a.question(id, "SELECT 'Oslo' AS city")
	asking := a.question(id, "SELECT {{city}}::text", "parameters", []object{with(parameter("city", "text"), "choices", object{"from": "question", "question_id": cities})})
	copied := questionsOn(a.admin.copyWithQuestions(a.dashboard(cardFor(asking), with(cardFor(cities), "y", 4))["id"].(string), library.Top))
	list := a.admin.open("questions", copied[0]["id"].(string))["parameters"].([]any)[0].(object)["choices"].(object)
	if copied[1]["id"] == cities || list["question_id"] != copied[1]["id"] {
		t.Errorf("the list is %v, and the copies are %v", list, copied)
	}
}

// Whoever cannot see what a question reads gets a copy as if it was deleted.
func TestCopiesSayNothingOfHiddenSources(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	owner, colleague := a.sql(id, "Owner"), a.sql(id, "Colleague")
	copies := map[string]string{}
	for _, state := range []string{"private", "deleted"} {
		source := owner.build(id, countItems, "name", "Zebra")
		reader := colleague.build(id, with(countItems, "source", readingFrom(source)), "folder_id", library.Personal)
		board := colleague.dashboardIn(library.Personal, cardFor(reader), with(cardFor(source), "y", 4))
		if state == "private" {
			owner.send("POST", "/api/library/move", moveTo(library.Personal, ref("question", source))).want(http.StatusNoContent)
		} else {
			owner.destroy("question", source)
		}
		answer := colleague.send("POST", "/api/dashboards/"+board+"/copy", object{"name": "Copy", "folder_id": library.Top, "with_questions": true}).want(http.StatusCreated)
		copied := colleague.open("dashboards", answer.id())
		question := questionsOn(copied)[0]["id"].(string)
		said := answer.body + fmt.Sprint(copied) + colleague.send("GET", "/api/questions/"+question, nil).body + colleague.send("POST", "/api/questions/"+question+"/run", object{}).failure()
		if strings.Contains(said, "Zebra") {
			t.Errorf("%s: the colleague reads %s", state, said)
		}
		made := answer.decode()
		copies[state] = fmt.Sprint(made["cards_left_out"], made["questions_shared"], colleague.send("POST", "/api/questions/"+question+"/run", object{}).failure())
	}
	if copies["private"] != copies["deleted"] {
		t.Errorf("a private source and a deleted one differ: %v", copies)
	}
}

func TestLinksOfCopiesLeadToTheCopy(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.grant(s.orders, s.editor, "sql")
	s.grant(s.people, s.editor, "none")
	other := s.admin.send("POST", "/api/dashboards", object{"name": "Other", "cards": []object{}, "filters": []object{filter("city", "text")}}).want(http.StatusCreated).decode()
	shown := s.question
	board := s.admin.send("POST", "/api/dashboards", object{"name": "Original",
		"filters": []object{filter("city", "text"), filter("secret", "text")},
		"cards": []object{
			with(cardFor(shown), "mappings", feeds("city", "city")),
			// Only this card has the other filter, and the editor does not see it.
			with(cardFor(s.api.question(s.people, "SELECT {{a}}::text", "parameters", []object{parameter("a", "text")})), "y", 4, "mappings", feeds("a", "secret")),
		}}).want(http.StatusCreated).decode()
	id := board["id"].(string)
	city, secret := filterOf(board, 0), filterOf(board, 1)
	settings := table(
		object{"column": "city", "link": linkTo(id, city, "city")},
		object{"column": "length", "link": linkTo(id)},
		object{"column": "a", "link": linkTo(id, city, "city", secret, "length")},
		object{"column": "b", "link": linkTo(other["id"], filterOf(other, 0), "city")},
	)
	saved := s.admin.open("questions", shown)
	s.admin.send("PUT", "/api/questions/"+shown, questionOn(s.orders, saved["sql"].(string), "parameters", saved["parameters"], "visualization", settings, "version", 1)).want(http.StatusOK)
	before := columnsOf(s.admin.open("questions", shown))

	links := func(question any) []object {
		var found []object
		for _, column := range columnsOf(s.editor.open("questions", question.(string))) {
			found = append(found, column["link"].(object))
		}
		return found
	}
	copied := s.editor.copyWithQuestions(id, library.Personal)
	got, own := links(questionsOn(copied)[0]["id"]), filterOf(copied, 0)
	if own == city || got[0]["dashboard_id"] != copied["id"] || fmt.Sprint(got[0]["filters"]) != fmt.Sprintf("[map[column:city filter_id:%s name:city type:text]]", own) {
		t.Errorf("the link with a filter is %v", got[0])
	}
	if got[1]["dashboard_id"] != copied["id"] || got[1]["dashboard_name"] != "Copy" {
		t.Errorf("the link without a filter is %v", got[1])
	}
	// Without the filter, the copy would show more than the link says.
	if got[2]["dashboard_id"] != id || got[2]["filters"].([]any)[1].(object)["filter_id"] != secret || got[2]["filters"].([]any)[0].(object)["filter_id"] != city {
		t.Errorf("the link with a filter that the copy does not have is %v", got[2])
	}
	if got[3]["dashboard_id"] != other["id"] || got[3]["filters"].([]any)[0].(object)["filter_id"] != filterOf(other, 0) {
		t.Errorf("the link to another dashboard is %v", got[3])
	}
	if after := columnsOf(s.admin.open("questions", shown)); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Errorf("the original has %v, and had %v", after, before)
	}
	// A question that both dashboards show leads where it did.
	made := s.editor.send("POST", "/api/dashboards/"+id+"/copy", object{"name": "Same questions", "folder_id": library.Personal}).want(http.StatusCreated).id()
	if q := questionsOn(s.editor.open("dashboards", made))[0]; q["id"] != shown || links(shown)[0]["dashboard_id"] != id {
		t.Errorf("without its questions, the copy has %v", q)
	}
}

// Connecting copies is a part of making them, and no change that somebody could take back.
func TestCopiesStartWithoutVersions(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	board := a.admin.dashboardIn(library.Top)
	source := a.admin.build(id, countItems)
	reader := a.admin.build(id, with(countItems, "source", readingFrom(source)), "visualization", table(object{"column": "count", "link": linkTo(board)}))
	a.admin.send("PUT", "/api/dashboards/"+board, object{"name": "Linked", "version": 1, "filters": []object{}, "known_filters": []string{}, "cards": []object{cardFor(reader), with(cardFor(source), "y", 4)}}).want(http.StatusOK)
	before := scan[int](t, a.metadata, "SELECT (SELECT count(*) FROM plotgres.question_versions) + (SELECT count(*) FROM plotgres.dashboard_versions)")

	copied := a.admin.copyWithQuestions(board, library.Top)
	made := questionsOn(copied)
	if copied["version"] != 1.0 || made[0]["version"] != 1.0 || made[1]["version"] != 1.0 {
		t.Errorf("the versions are %v, %v and %v", copied["version"], made[0]["version"], made[1]["version"])
	}
	if after := scan[int](t, a.metadata, "SELECT (SELECT count(*) FROM plotgres.question_versions) + (SELECT count(*) FROM plotgres.dashboard_versions)"); after != before {
		t.Errorf("the copy left %d versions", after-before)
	}

	// The first version of a copy already belongs to the copy.
	question := made[0]["id"].(string)
	path := "/api/questions/" + question
	a.admin.send("PUT", path, builtOn(id, countItems, "version", 1)).want(http.StatusOK)
	a.admin.restoreVersion(path, 1, 2).want(http.StatusOK)
	link := columnsOf(a.admin.open("questions", question))[0]["link"].(object)
	if a.admin.sourceOf(question) != made[1]["id"] || link["dashboard_id"] != copied["id"] {
		t.Errorf("restored, the copy reads %v and leads to %v", a.admin.sourceOf(question), link)
	}
}
