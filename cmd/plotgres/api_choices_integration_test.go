//go:build integration

package main

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

// fromColumn is a list of the values of a column of the table places.
func fromColumn(column string, changes ...any) object {
	return with(object{"from": "column", "schema": "public", "table": "places", "value_column": column}, changes...)
}

func on(pairs ...string) []object {
	all := []object{}
	for i := 0; i < len(pairs); i += 2 {
		all = append(all, object{"on": pairs[i], "target": pairs[i+1]})
	}
	return all
}

func (a *api) places() {
	a.t.Helper()
	a.execData(`CREATE TABLE places (city text, code int, country text, name text, founded date);
		INSERT INTO places VALUES ('Rome', 1, 'IT', 'Italy', '2020-01-01'), ('Milan', 2, 'IT', 'Italy', '2021-01-01'), ('Berlin', 3, 'DE', 'Germany', '2022-01-01'),
			('Bonn', 4, 'DE', 'Germany', '2023-01-01'), ('Paris', 5, 'FR', 'France', '2024-01-01'), (NULL, 6, 'FR', 'France', NULL), ('Rome', 7, 'IT', 'Italy', NULL);
		GRANT SELECT ON places TO ` + a.reader)
}

// listed describes a part of a list: value=label, and + at the end if there are more.
func (r answer) listed(field string) string {
	r.t.Helper()
	body := r.want(http.StatusOK).decode()
	var all []string
	for _, item := range body[field].([]any) {
		choice := item.(object)
		text := choice["value"].(string)
		if choice["label"] != text {
			text += "=" + choice["label"].(string)
		}
		all = append(all, text)
	}
	if field == "choices" && body["more"] == true {
		all = append(all, "+")
	}
	return strings.Join(all, " ")
}

func listPath(question, name string) string {
	return "/api/questions/" + question + "/parameters/" + name + "/choices"
}

func TestListsOfParameters(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.places()
	id := a.connection("default_access", "view")
	source := a.question(id, "SELECT country AS code, name, city FROM places WHERE city IS NOT NULL [[ AND country = {{only}} ]] ORDER BY name DESC", "parameters", []object{parameter("only", "text")})
	byHand := object{"from": "values", "values": []object{{"value": "b", "label": "Second"}, {"value": "a", "label": ""}}}
	question := a.question(id, "SELECT {{hand}}::text, {{city}}::text, {{country}}::text, {{number}}::int, {{named}}::text, {{asked}}::text", "parameters", []object{
		parameter("hand", "text", "choices", byHand),
		parameter("city", "text", "choices", fromColumn("city", "depends_on", on("country", "country"))),
		several("country", "text", "choices", fromColumn("country", "label_column", "name")),
		parameter("number", "integer", "choices", fromColumn("city")),
		parameter("named", "text", "choices", object{"from": "question", "question_id": source, "depends_on": on("country", "only")}),
		parameter("asked", "text", "choices", object{"from": "question", "question_id": source, "value_column": "city"}),
	})
	viewer := a.person("Viewer", server.RoleViewer)
	for _, test := range []struct {
		name string
		body object
		want string
	}{
		{"hand", object{}, "b=Second a"},
		{"hand", object{"search": "SEC"}, "b=Second"},
		{"city", object{}, "Berlin Bonn Milan Paris Rome"},
		{"city", object{"search": "%"}, ""},
		{"city", object{"values": object{"country": []string{"IT", "FR"}}}, "Milan Paris Rome"},
		{"city", object{"values": object{"country": "DE"}, "search": " bo"}, "Bonn"},
		{"city", object{"values": object{"country": "' OR true --"}}, ""},
		{"country", object{}, "FR=France DE=Germany IT=Italy"},
		{"country", object{"search": "ger"}, "DE=Germany"},
		// What the parameter does not take cannot be chosen.
		{"number", object{}, ""},
		{"named", object{}, "IT=Italy DE=Germany FR=France"},
		{"named", object{"values": object{"country": "DE"}}, "DE=Germany"},
		{"asked", object{}, "Rome Milan Berlin Bonn Paris"},
	} {
		if got := viewer.send("POST", listPath(question, test.name), test.body).listed("choices"); got != test.want {
			t.Errorf("%s with %v: %q, want %q", test.name, test.body, got, test.want)
		}
	}
	if got := viewer.send("POST", listPath(question, "country"), object{"selected": []string{"IT", "XX", "FR"}}).listed("selected"); got != "IT=Italy FR=France" {
		t.Errorf("the labels are %q", got)
	}
	viewer.send("POST", listPath(question, "unknown"), object{}).wantError(http.StatusNotFound, "not_found")
	viewer.send("POST", listPath(question, "city"), object{"search": strings.Repeat("x", 201)}).wantError(http.StatusUnprocessableEntity, "invalid_search")
	// A list accepts other values, unless its author says otherwise.
	run := "/api/questions/" + question + "/run"
	if r := viewer.runAt(run, object{"values": object{"city": "Atlantis", "hand": "c"}}); r.failure() != nil {
		t.Errorf("another value: %v", r.last)
	}

	// Someone who may not explore does not learn where a list comes from, but an editor does.
	seen := viewer.send("GET", "/api/questions/"+question, nil).want(http.StatusOK).body
	if strings.Contains(seen, "places") || strings.Contains(seen, source) || strings.Contains(seen, "Second") || !strings.Contains(seen, `{"from":"","depends_on":[{"on":"country"}],"hidden":true}`) {
		t.Errorf("a viewer sees %s", seen)
	}
	saved := a.admin.send("GET", "/api/questions/"+question, nil).want(http.StatusOK).decode()
	if got := fmt.Sprint(saved["parameters"].([]any)[1].(object)["choices"]); got != "map[depends_on:[map[on:country target:country]] from:column schema:public table:places value_column:city]" {
		t.Errorf("the list was saved as %s", got)
	}
	// A new list asks nothing else, so a stored result stays.
	a.admin.send("PUT", "/api/questions/"+question, with(questionOn(id, saved["sql"].(string)), "version", 1, "parameters", saved["parameters"])).want(http.StatusOK)
	if got := scan[int](t, a.metadata, "SELECT query_version FROM plotgres.questions WHERE id = $1", question); got != 1 {
		t.Errorf("the version of the query is %d", got)
	}

	a.admin.send("DELETE", "/api/questions/"+source, nil).want(http.StatusNoContent)
	viewer.send("POST", listPath(question, "asked"), object{}).wantError(http.StatusUnprocessableEntity, "choices_failed")
	a.execData("ALTER TABLE places RENAME city TO town")
	broken := viewer.send("POST", listPath(question, "city"), object{"refresh": true})
	broken.wantError(http.StatusUnprocessableEntity, "choices_failed")
	if strings.Contains(broken.body, "city") || strings.Contains(broken.body, "places") {
		t.Errorf("the error names the column: %s", broken.body)
	}
}

func TestListsAreChecked(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.places()
	id := a.connection()
	private := a.sql(id, "Owner").questionIn(library.Personal, id)
	colleague := a.sql(id, "Colleague")
	values := func(all ...object) object { return object{"from": "values", "values": all} }
	for name, declared := range map[string][]object{
		"no source":       {parameter("a", "text", "choices", object{"from": "table"})},
		"nothing in it":   {parameter("a", "text", "choices", values())},
		"twice":           {parameter("a", "text", "choices", values(object{"value": "x"}, object{"value": "x", "label": "y"}))},
		"no column":       {parameter("a", "text", "choices", object{"from": "column", "schema": "public", "table": "places"})},
		"a period":        {parameter("a", "period", "choices", fromColumn("city"))},
		"unknown parent":  {parameter("a", "text", "choices", fromColumn("city", "depends_on", on("b", "country")))},
		"itself":          {parameter("a", "text", "choices", fromColumn("city", "depends_on", on("a", "country")))},
		"no target":       {parameter("a", "text", "choices", fromColumn("city", "depends_on", on("b", ""))), parameter("b", "text")},
		"a circle":        {parameter("a", "text", "choices", fromColumn("city", "depends_on", on("b", "country"))), parameter("b", "text", "choices", fromColumn("country", "depends_on", on("a", "city")))},
		"private to them": {parameter("a", "text", "choices", object{"from": "question", "question_id": private})},
		"not there":       {parameter("a", "text", "choices", object{"from": "question", "question_id": missingID})},
	} {
		a.t.Log(name)
		colleague.send("POST", "/api/questions", questionOn(id, "SELECT 1", "parameters", declared)).wantError(http.StatusUnprocessableEntity, "invalid_choices")
	}
	// Before it is saved, a list says as little.
	draft := func(question string) string {
		return colleague.send("POST", "/api/choices", object{"parameter": "a", "parameters": []object{parameter("a", "text", "choices", object{"from": "question", "question_id": question})}}).failure()
	}
	if hidden, missing := draft(private), draft(missingID); hidden != missing || !strings.HasPrefix(hidden, "422") {
		t.Errorf("a draft with a hidden question gives %q, and with a missing one %q", hidden, missing)
	}
	colleague.send("POST", "/api/questions", questionOn(id, "SELECT 1", "parameters", []object{parameter("a", "integer", "choices", values(object{"value": "x"}))})).
		wantError(http.StatusUnprocessableEntity, "invalid_parameter_value")
}

// Only the values of a list are accepted where its author wants it, whoever runs the question.
func TestOnlyListedValues(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.allowLinks()
	a.places()
	id := a.connection("default_access", "view")
	question := a.question(id, "SELECT {{city}}::text || coalesce({{country}}::text, '')", "parameters", []object{
		parameter("city", "text", "default_value", "Anywhere", "choices", fromColumn("city", "only", true, "depends_on", on("country", "country"))),
		parameter("country", "text", "choices", object{"from": "values", "only": true, "values": []object{{"value": "IT"}, {"value": "DE"}}}),
	})
	viewer := a.person("Viewer", server.RoleViewer)
	run := "/api/questions/" + question + "/run"
	for want, values := range map[string]object{"Anywhere": {}, "Rome": {"city": "Rome"}, "RomeIT": {"city": "Rome", "country": "IT"}, "AnywhereDE": {"country": "DE"}} {
		if r := viewer.runAt(run, object{"values": values}); r.failure() != nil || rowsOf(r) != want {
			t.Errorf("%v: %v %v", values, r.rows, r.last)
		}
	}
	for _, values := range []object{{"city": "Atlantis"}, {"city": "rome"}, {"city": "Rome", "country": "DE"}, {"country": "FR"}} {
		viewer.send("POST", run, object{"values": values}).wantError(http.StatusUnprocessableEntity, "value_not_listed")
	}

	open := a.question(id, "SELECT {{city}}::text", "parameters", []object{several("city", "text")})
	board := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "cards": []object{with(cardFor(open), "mappings", feeds("city", "city"))},
		"filters": []object{with(filter("city", "text"), "multiple", true, "label", "Town", "choices", fromColumn("city", "only", true, "connection_id", id))}}).want(http.StatusCreated).decode()
	card := runPath(board, cardsOf(board)[0])
	if got := viewer.rowOf(card, object{"city": []string{"Rome", "Bonn"}}); got != `{"Rome","Bonn"}` && got != "{Rome,Bonn}" {
		t.Errorf("listed values give %s", got)
	}
	viewer.send("POST", card, object{"filters": object{"city": []string{"Rome", "Atlantis"}}}).wantError(http.StatusUnprocessableEntity, "value_not_listed")
	link, _ := a.admin.share(board["id"].(string), object{"show_lists": true})
	shown, cards := link.cards()
	link.run(shown, cards[0], object{"city": "Atlantis"}).wantError(http.StatusUnprocessableEntity, "value_not_listed")
	link.run(shown, cards[0], object{"city": "Rome"}).want(http.StatusOK)
}

var requestID = regexp.MustCompile(`"request_id":"\w+"`)

// progress is a line that an answer has only if it took a while.
var progress = regexp.MustCompile(`\{[^{}\n]*"state":"\w+"\}\n`)

// A link that does not show a list says the same about a value that is in it and about one that is not, and asks the
// database about neither.
func TestVisitorsDoNotLearnWhatIsInAHiddenList(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.allowLinks()
	a.places()
	id := a.connection()
	strict := func(column string, more ...any) object {
		return fromColumn(column, append([]any{"only", true}, more...)...)
	}
	places := a.question(id, "SELECT city FROM places WHERE city IS NOT NULL")
	free := a.question(id, "SELECT coalesce({{city}}::text, 'Nowhere')", "parameters", []object{parameter("city", "text")})
	// This one has a list of its own, whatever the filter has.
	own := a.question(id, "SELECT coalesce({{city}}::text, 'Nowhere'), {{country}}::text", "parameters", []object{
		parameter("city", "text", "default_value", "Bonn", "choices", strict("city", "depends_on", on("country", "country"))), parameter("country", "text")})
	// Its list depends on a parameter that the SQL does not use, so it never has a value.
	loose := a.question(id, "SELECT {{city}}::text", "parameters", []object{
		parameter("city", "text", "choices", strict("city", "depends_on", on("country", "country"))), parameter("country", "text")})
	needs := a.question(id, "SELECT {{city}}::text", "parameters", []object{parameter("city", "text", "required", true)})
	byColumn := func(more ...any) object { return strict("city", append([]any{"connection_id", id}, more...)...) }
	onQuestion := object{"from": "question", "question_id": places, "only": true}
	byHand := object{"from": "values", "only": true, "values": []object{{"value": "Rome", "label": ""}}}

	const fixed, open = "filter_fixed", ""
	for _, test := range []struct {
		name     string
		question string
		city     object
		body     object // of the link
		listed   string // what "Rome" gives, or open
		other    string // what "Atlantis" gives
		isFixed  bool
	}{
		{"a column", free, object{"choices": byColumn()}, object{}, fixed, fixed, true},
		{"a question", free, object{"choices": onQuestion}, object{}, fixed, fixed, true},
		{"by hand", free, object{"choices": byHand}, object{}, fixed, fixed, true},
		{"with a default", free, object{"choices": byColumn(), "default_value": "Milan"}, object{}, fixed, fixed, true},
		{"without a value", needs, object{"choices": byColumn()}, object{}, fixed, fixed, true},
		{"that takes others", free, object{"choices": fromColumn("city", "connection_id", id)}, object{}, open, open, false},
		{"of the question", own, object{}, object{}, fixed, fixed, true},
		{"of the question, and others are shown", own, object{"choices": onQuestion}, object{"show_lists": true}, fixed, fixed, true},
		{"of the question, narrowed", own, object{"choices": byColumn()}, object{"show_lists": true}, fixed, fixed, true},
		{"of the question, and it is shown", own, object{"choices": byColumn("depends_on", on("country", "country"))}, object{"show_lists": true}, open, "value_not_listed", false},
		{"narrowed by nothing, and it is shown", loose, object{"choices": byColumn()}, object{"show_lists": true}, open, "value_not_listed", false},
		{"that is shown", free, object{"choices": byColumn()}, object{"show_lists": true}, open, "value_not_listed", false},
	} {
		mappings := feeds("city", "city")
		if test.question == own {
			mappings = feeds("city", "city", "country", "country")
		}
		city := filter("city", "text")
		for key, value := range test.city {
			city[key] = value
		}
		board := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "cards": []object{with(cardFor(test.question), "mappings", mappings)},
			"filters": []object{city, filter("country", "text")}}).want(http.StatusCreated).decode()
		sharing := a.admin.send("GET", "/api/dashboards/"+board["id"].(string)+"/share-links", nil).want(http.StatusOK).decode()["fixed_filters"].([]any)
		named := len(sharing) == 2 && sharing[0].(object)["card_id"] == nil && sharing[1].(object)["card_id"] == cardsOf(board)[0]["id"] && sharing[0].(object)["name"] == "city" && (test.body["show_lists"] != true || sharing[0].(object)["with_lists"] == true)
		if named != test.isFixed {
			t.Errorf("%s: whoever shares it reads %v", test.name, sharing)
		}
		link, _ := a.admin.share(board["id"].(string), test.body)
		shown, cards := link.cards()
		if got := shown["filters"].([]any)[0].(object)["fixed"] == true; got != test.isFixed {
			t.Errorf("%s: fixed is %v", test.name, got)
		}
		said := map[string]string{}
		before := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions")
		for value, want := range map[string]string{"Rome": test.listed, "Atlantis": test.other} {
			got := link.run(shown, cards[0], object{"city": value})
			got.header.Del("Date")
			got.header.Del("X-Request-Id")
			said[value] = strings.ReplaceAll(fmt.Sprint(got.status, requestID.ReplaceAllString(progress.ReplaceAllString(got.body, ""), ""), got.header), value, "?")
			if want == open {
				got.want(http.StatusOK)
			} else {
				got.wantError(http.StatusUnprocessableEntity, want)
			}
		}
		if test.listed == test.other && said["Rome"] != said["Atlantis"] {
			t.Errorf("%s: the answers are %s and %s", test.name, said["Rome"], said["Atlantis"])
		}
		if after := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions"); test.listed == fixed && after != before {
			t.Errorf("%s: it ran %d queries", test.name, after-before)
		}
		// The default works, also if somebody sends it.
		if chosen := test.city["default_value"]; chosen != nil {
			for _, values := range []object{{}, {"city": chosen}} {
				if got := link.run(shown, cards[0], values).want(http.StatusOK); !strings.Contains(got.body, chosen.(string)) {
					t.Errorf("%s: the default gives %s", test.name, got.body)
				}
			}
		} else if test.question != needs {
			link.run(shown, cards[0], object{}).want(http.StatusOK)
		} else if got := link.run(shown, cards[0], object{}); !strings.Contains(got.body, "cannot be chosen with this link") {
			t.Errorf("without a value: %s", got.body)
		}
		// The default of the question is none that a visitor knows.
		if test.question == own && test.isFixed {
			link.run(shown, cards[0], object{"city": "Bonn"}).wantError(http.StatusUnprocessableEntity, fixed)
		}
	}
}

// A list never shows more than what the person who asks may read at that moment.
func TestListsNeedTheAccessOfWhoAsks(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	a.places()
	open, secret := a.connection("name", "Open", "default_access", "view"), a.connection("name", "Secret")
	people := a.question(secret, "SELECT city FROM places WHERE city IS NOT NULL ORDER BY 1")
	question := a.question(open, "SELECT {{city}}::text", "parameters", []object{parameter("city", "text", "choices", object{"from": "question", "question_id": people})})
	card := with(cardFor(question), "mappings", feeds("city", "city"))
	board := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "cards": []object{card, with(cardFor(question), "y", 5, "mappings", feeds("city", "column"))},
		"filters": []object{with(filter("city", "text"), "choices", object{"from": "question", "question_id": people}), with(filter("column", "text"), "choices", fromColumn("city", "connection_id", secret))},
	}).want(http.StatusCreated).decode()
	filterPath := func(index int) string {
		return "/api/dashboards/" + board["id"].(string) + "/filters/" + filtersOf(board)[index]["id"].(string) + "/choices"
	}
	viewer := a.person("Viewer", server.RoleViewer)
	paths := []string{listPath(question, "city"), filterPath(0), filterPath(1)}
	refused := func(when string) {
		t.Helper()
		for _, path := range paths {
			if r := viewer.send("POST", path, object{}); r.status < 400 || strings.Contains(r.body, "Rome") {
				t.Errorf("%s, %s gives %d %s", when, path, r.status, r.body)
			}
		}
	}
	refused("without access")
	// The rest of the dashboard works for them, and says what is wrong with the filter.
	for index := range 2 {
		viewer.send("POST", filterPath(index), object{}).wantError(http.StatusUnprocessableEntity, "choices_failed")
	}
	strict := a.admin.send("POST", "/api/dashboards", object{"name": "Strict", "cards": []object{with(cardFor(a.question(open, "SELECT {{city}}::text", "parameters", []object{parameter("city", "text")})), "mappings", feeds("city", "column"))},
		"filters": []object{with(filter("column", "text"), "default_value", "Rome", "choices", fromColumn("city", "connection_id", secret, "only", true))}}).want(http.StatusCreated).decode()
	if got := viewer.rowOf(runPath(strict, cardsOf(strict)[0]), object{}); got != "Rome" {
		t.Errorf("the default gives %s", got)
	}
	if got := viewer.send("POST", runPath(strict, cardsOf(strict)[0]), object{"filters": object{"column": "Bonn"}}); got.status != http.StatusUnprocessableEntity || !strings.Contains(got.body, "only the default works for you") {
		t.Errorf("without the list: %d %s", got.status, got.body)
	}
	a.grant(secret, viewer, access.View)
	for _, path := range paths {
		if got := viewer.send("POST", path, object{}).listed("choices"); got != "Berlin Bonn Milan Paris Rome" {
			t.Errorf("with access, %s gives %q", path, got)
		}
	}
	// What was read a moment ago is of no use without the access.
	a.grant(secret, viewer, access.None)
	refused("after the access ended")
	a.grant(secret, viewer, access.View)

	// It is kept for one person, and read again on demand.
	a.execData("INSERT INTO places VALUES ('Aachen')")
	if got := viewer.send("POST", paths[0], object{}).listed("choices"); strings.Contains(got, "Aachen") {
		t.Errorf("the list was not kept: %s", got)
	}
	other := a.person("Other", server.RoleViewer)
	a.grant(secret, other, access.View)
	if got := other.send("POST", paths[0], object{}).listed("choices"); !strings.HasPrefix(got, "Aachen ") {
		t.Errorf("another person gets %s", got)
	}
	if got := viewer.send("POST", paths[0], object{"refresh": true}).listed("choices"); !strings.HasPrefix(got, "Aachen ") {
		t.Errorf("after a refresh: %s", got)
	}

	// Only somebody who may explore a connection offers its columns to others.
	editor := a.person("Editor", server.RoleEditor)
	a.grant(secret, editor, access.View)
	draft := object{"name": "Board", "cards": []object{card}, "filters": []object{with(filter("city", "text"), "choices", fromColumn("city", "connection_id", secret))}}
	editor.send("POST", "/api/dashboards", draft).wantError(http.StatusForbidden, "forbidden")
	try := object{"parameter": "p", "parameters": []object{parameter("p", "text", "choices", fromColumn("city", "connection_id", secret))}}
	editor.send("POST", "/api/choices", try).wantError(http.StatusForbidden, "forbidden")
	viewer.send("POST", "/api/choices", try).wantError(http.StatusForbidden, "forbidden")
	// They keep such a list when they change something else, and do not learn where it comes from.
	path := "/api/dashboards/" + board["id"].(string)
	seen := editor.send("GET", path, nil).want(http.StatusOK)
	if strings.Contains(seen.body, "places") {
		t.Errorf("the editor learns the table: %s", seen.body)
	}
	shown := seen.decode()
	next := []object{}
	for _, f := range filtersOf(shown) {
		next = append(next, sent(f, "choices", f["choices"], "label", "New"))
	}
	editor.send("PUT", path, object{"name": "Board", "version": 1, "filters": next, "known_filters": known(shown), "cards": []object{keep(cardsOf(shown)[0]), keep(cardsOf(shown)[1])}}).want(http.StatusOK)
	if got := viewer.send("POST", paths[2], object{"refresh": true}).listed("choices"); !strings.HasPrefix(got, "Aachen ") {
		t.Errorf("after the change of the editor: %q", got)
	}
	a.grant(secret, editor, access.Explore)
	editor.send("POST", "/api/dashboards", draft).want(http.StatusCreated)
	if got := editor.send("POST", "/api/choices", with(try, "search", "ro")).listed("choices"); got != "Rome" {
		t.Errorf("a draft gives %q", got)
	}
	editor.send("POST", "/api/choices", object{"parameter": "p", "parameters": []object{parameter("p", "text", "choices", with(fromColumn("rolname", "connection_id", secret), "schema", "pg_catalog", "table", "pg_roles"))}}).
		wantError(http.StatusUnprocessableEntity, "choices_failed")

	// A filter that acts only on cards that somebody cannot see is not there for them.
	hidden := a.admin.send("POST", "/api/dashboards", object{"name": "Hidden", "filters": []object{with(filter("city", "text"), "choices", fromColumn("city", "connection_id", open))}, "cards": []object{
		with(cardFor(a.question(secret, "SELECT {{city}}::text", "parameters", []object{parameter("city", "text")})), "mappings", feeds("city", "city"))}}).want(http.StatusCreated).decode()
	a.grant(secret, viewer, access.None)
	viewer.send("POST", "/api/dashboards/"+hidden["id"].(string)+"/filters/"+filtersOf(hidden)[0]["id"].(string)+"/choices", object{}).wantError(http.StatusNotFound, "not_found")
}

// With row-level security, each person has other values.
func TestListsKnowWhoAsks(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData(`CREATE TABLE places (city text, owner text); ALTER TABLE places ENABLE ROW LEVEL SECURITY;
		CREATE POLICY own ON places USING (owner = current_setting('plotgres.user', true)); GRANT SELECT ON places TO ` + a.reader)
	id := a.connection("default_access", "view", "expose_user_identity", true)
	question := a.question(id, "SELECT {{city}}::text", "parameters", []object{parameter("city", "text", "choices", fromColumn("city"))})
	for _, name := range []string{"Ada", "Bo"} {
		p := a.person(name, server.RoleViewer)
		a.execData(fmt.Sprintf("INSERT INTO places VALUES ('of %s', '%s')", name, p.email))
		if got := p.send("POST", listPath(question, "city"), object{}).listed("choices"); got != "of "+name {
			t.Errorf("%s gets %q", name, got)
		}
	}
}

func TestVisitorsSeeListsOnlyIfTheMakerAllowsIt(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.allowLinks()
	a.places()
	id := a.connection()
	maker := a.person("Maker", server.RoleEditor)
	a.grant(id, maker, access.SQL)
	question := a.question(id, "SELECT {{city}}::text, {{country}}::text", "parameters", []object{parameter("city", "text"), parameter("country", "text")})
	board := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "cards": []object{with(cardFor(question), "mappings", feeds("city", "city", "country", "country"))}, "filters": []object{
		with(filter("city", "text"), "choices", fromColumn("city", "connection_id", id, "depends_on", on("country", "country"))),
		with(filter("country", "text"), "choices", object{"from": "values", "values": []object{{"value": "IT", "label": "Italy"}}}),
		with(filter("unused", "text"), "choices", fromColumn("name", "connection_id", id)),
	}}).want(http.StatusCreated).decode()
	list := func(v *visitor, name string, body object) answer {
		return v.send("POST", "/api/public/filters/"+name+"/choices", body)
	}
	silent, _ := maker.share(board["id"].(string), object{})
	if body := silent.open().want(http.StatusOK).body; strings.Contains(body, "choices") || strings.Contains(body, "Italy") {
		t.Errorf("a link without lists shows %s", body)
	}
	for _, name := range []string{"city", "country", "unused", "other"} {
		list(silent, name, object{}).wantError(http.StatusUnprocessableEntity, "choices_failed")
	}
	allowed, linkID := maker.share(board["id"].(string), object{"show_lists": true})
	if body := allowed.open().want(http.StatusOK).body; !strings.Contains(body, `"choices":{"from":"","depends_on":[{"on":"country"}],"hidden":true}`) || strings.Contains(body, "places") {
		t.Errorf("a link with lists shows %s", body)
	}
	if got := list(allowed, "city", object{"filters": object{"country": "IT"}}).listed("choices"); got != "Milan Rome" {
		t.Errorf("a visitor gets %q", got)
	}
	if got := list(allowed, "country", object{}).listed("choices"); got != "IT=Italy" {
		t.Errorf("a visitor gets %q", got)
	}
	list(allowed, "unused", object{}).wantError(http.StatusUnprocessableEntity, "choices_failed")
	if got := fmt.Sprint(a.admin.events("?kind=sharing")); !strings.Contains(got, "share_lists") {
		t.Errorf("the audit log does not say it: %s", got)
	}
	a.grant(id, maker, access.None)
	list(allowed, "city", object{}).gone("without the access of the maker")
	a.grant(id, maker, access.SQL)
	list(allowed, "city", object{}).want(http.StatusOK)
	maker.send("DELETE", "/api/share-links/"+linkID, nil).want(http.StatusNoContent)
	list(allowed, "city", object{}).gone("after it was withdrawn")
}

func TestLongListsAreSearchedByTheDatabase(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData("CREATE TABLE places AS SELECT 'Place ' || to_char(n, 'FM00000') AS city, n AS number FROM generate_series(1, 6000) n; GRANT SELECT ON places TO " + a.reader)
	id := a.connection("default_access", "view", "row_limit", 10_000)
	question := a.question(id, "SELECT {{city}}::text, {{number}}::int", "parameters", []object{
		parameter("city", "text", "choices", fromColumn("city", "only", true)), parameter("number", "integer", "choices", fromColumn("number"))})
	send := func(name string, body object) answer { return a.admin.send("POST", listPath(question, name), body) }
	if got := send("city", object{}).listed("choices"); !strings.HasPrefix(got, "Place 00001 ") || !strings.HasSuffix(got, "Place 00100 +") {
		t.Errorf("the beginning is %q", got)
	}
	if got := send("city", object{"search": "05999"}).listed("choices"); got != "Place 05999" {
		t.Errorf("the end is %q", got)
	}
	if got := send("city", object{"selected": []string{"Place 05998", "Place 07000"}}).listed("selected"); got != "Place 05998" {
		t.Errorf("looked up: %q", got)
	}
	if got := send("number", object{"search": "499"}).listed("choices"); !strings.HasPrefix(got, "499 1499 2499") {
		t.Errorf("numbers: %q", got)
	}
	run := "/api/questions/" + question + "/run"
	if r := a.admin.runAt(run, object{"values": object{"city": "Place 05997"}}); r.failure() != nil {
		t.Errorf("a value at the end: %v", r.last)
	}
	a.admin.send("POST", run, object{"values": object{"city": "Place 07000"}}).wantError(http.StatusUnprocessableEntity, "value_not_listed")
}

// A list can depend on a filter that somebody cannot see. They do not learn of it, and keep it.
func TestListsThatDependOnHiddenFilters(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.places()
	open, secret := a.connection("name", "Open", "default_access", "explore"), a.connection("name", "Secret")
	question := func(connection string) string {
		return a.question(connection, "SELECT {{city}}::text, {{country}}::text", "parameters", []object{parameter("city", "text"), parameter("country", "text")})
	}
	mine := question(open)
	board := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "filters": []object{
		with(filter("city", "text"), "choices", fromColumn("city", "connection_id", open, "depends_on", on("zebra", "country", "code", "code"))), filter("zebra", "text"), filter("code", "text"),
	}, "cards": []object{with(cardFor(mine), "mappings", feeds("city", "city", "country", "code")), with(cardFor(question(secret)), "y", 5, "mappings", feeds("country", "zebra"))}}).want(http.StatusCreated).decode()
	path := "/api/dashboards/" + board["id"].(string)
	editor := a.person("Editor", server.RoleEditor)
	stored := func() string {
		t.Helper()
		return fmt.Sprint(filtersOf(a.admin.send("GET", path, nil).want(http.StatusOK).decode())[0]["choices"].(object)["depends_on"])
	}
	save := func(version int, change func(filters []object) []object) {
		t.Helper()
		seen := editor.send("GET", path, nil).want(http.StatusOK)
		if strings.Contains(seen.body, "zebra") {
			t.Fatalf("the editor sees %s", seen.body)
		}
		shown, sentAgain, cards := seen.decode(), []object{}, []object{}
		for _, f := range filtersOf(shown) {
			f = with(f)
			delete(f, "locked")
			sentAgain = append(sentAgain, f)
		}
		for _, c := range cardsOf(shown) {
			cards = append(cards, keep(c))
		}
		editor.send("PUT", path, object{"name": "Board", "version": version, "filters": change(sentAgain), "known_filters": known(shown), "cards": cards}).want(http.StatusOK)
	}
	save(1, func(filters []object) []object { return filters })
	if got := stored(); got != "[map[on:zebra target:country] map[on:code target:code]]" {
		t.Errorf("after a change of nothing: %s", got)
	}
	// Another column keeps what they do not know of, and a new name is followed.
	save(2, func(filters []object) []object {
		filters[0]["choices"] = with(filters[0]["choices"].(object), "label_column", "name")
		return filters
	})
	if got := stored(); got != "[map[on:code target:code] map[on:zebra target:country]]" {
		t.Errorf("after another column: %s", got)
	}

	// Without the level for the source, they can still remove a filter that the list depends on.
	a.grant(open, editor, access.View)
	save(3, func(filters []object) []object {
		if filters[0]["choices"].(object)["hidden"] != true {
			t.Errorf("the source is not hidden: %v", filters[0])
		}
		filters[0]["choices"] = with(filters[0]["choices"].(object), "depends_on", []object{})
		return filters[:1]
	})
	if got := stored(); got != "[map[on:zebra target:country]]" {
		t.Errorf("after the removal of a filter: %s", got)
	}
}

// If the database is away for a moment, a report tries again, and does not leave the card out for good.
func TestPassingFailuresOfListsStayPassing(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.places()
	id := a.connection()
	question := a.question(id, "SELECT {{city}}::text", "parameters", []object{parameter("city", "text", "choices", fromColumn("city", "only", true))})
	a.execData("ALTER ROLE " + a.reader + " CONNECTION LIMIT 0")
	r := a.admin.send("POST", "/api/questions/"+question+"/run", object{"values": object{"city": "Rome"}})
	if r.status < 500 && r.status != http.StatusTooManyRequests && !strings.Contains(r.body, "data_server_") {
		t.Errorf("a database that is away looks like a broken list: %d %s", r.status, r.body)
	}
	a.execData("ALTER ROLE " + a.reader + " CONNECTION LIMIT -1")
	if r := a.admin.runAt("/api/questions/"+question+"/run", object{"values": object{"city": "Rome"}}); r.failure() != nil {
		t.Errorf("afterwards: %v", r.last)
	}
}

// A value with several labels fills the rows that are read. The list knows that others are missing, and finds them.
func TestListsWithManyLabelsLoseNothing(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	// The first 600 of 800 have more than 5,000 labels, which come first in the alphabet.
	a.execData(`CREATE TABLE places AS SELECT n AS code, 'A ' || to_char(n, 'FM000') || ' ' || l AS name FROM generate_series(1, 600) n, generate_series(1, 10) l
		UNION ALL SELECT n, 'B ' || n FROM generate_series(601, 800) n UNION ALL SELECT n, 'Some ' || n FROM generate_series(10001, 10200) n
		UNION ALL SELECT 20000, 'Some'; GRANT SELECT ON places TO ` + a.reader)
	question := a.question(a.connection("default_access", "view", "row_limit", 100_000), "SELECT {{code}}::int", "parameters",
		[]object{parameter("code", "integer", "choices", fromColumn("code", "label_column", "name", "only", true))})
	send := func(body object) answer { return a.admin.send("POST", listPath(question, "code"), body) }
	if got := send(object{}).decode()["more"]; got != true {
		t.Error("the list says that it is complete")
	}
	if got := send(object{"search": "b 777"}).listed("choices"); got != "777=B 777" {
		t.Errorf("a search finds %q", got)
	}
	if got := send(object{"selected": []string{"777", "801", "1"}}).listed("selected"); got != "777=B 777 1=A 001 1" {
		t.Errorf("looked up: %q", got)
	}
	if got := send(object{"search": "777"}).listed("choices"); got != "777=B 777" {
		t.Errorf("a search for a value finds %q", got)
	}
	if got := send(object{"search": "20000"}).listed("choices"); got != "20000=Some" {
		t.Errorf("a search for a value finds %q", got)
	}
	// Exactly this comes first, also if a hundred others have it in their names.
	if got := send(object{"search": "Some"}).listed("choices"); !strings.HasPrefix(got, "20000=Some 10001=Some 10001 ") {
		t.Errorf("a search for a name finds %.100q", got)
	}
	run := "/api/questions/" + question + "/run"
	if r := a.admin.runAt(run, object{"values": object{"code": "777"}}); r.failure() != nil {
		t.Errorf("a value of the list: %v", r.last)
	}
	a.admin.send("POST", run, object{"values": object{"code": "801"}}).wantError(http.StatusUnprocessableEntity, "value_not_listed")
}

// A value is looked up in all of a long list, whatever the type of its column is.
func TestValuesAreLookedUpInTheWholeSource(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData(`CREATE TABLE places AS SELECT timestamp '2026-01-01' + n * interval '1 minute' AS at, n AS number, interval '1 second' * n AS took, 'g' || n % 2 AS half, timestamp '2026-01-01' + n % 3 * interval '1 hour' AS slot
		FROM generate_series(1, 6000) n; GRANT SELECT ON places TO ` + a.reader)
	id := a.connection("default_access", "view", "row_limit", 6000)
	source := a.question(id, "SELECT number FROM places ORDER BY number")
	long := a.question(id, "SELECT n FROM generate_series(1, 7000) n ORDER BY n")
	question := a.question(id, "SELECT coalesce({{at}}::text, {{number}}::text, {{took}}::text, {{asked}}::text, {{long}}::text, {{slots}}::text)", "parameters", []object{
		parameter("at", "timestamp", "choices", fromColumn("at", "only", true)), parameter("number", "text", "choices", fromColumn("number", "only", true)),
		parameter("took", "text", "choices", fromColumn("took", "only", true)),
		parameter("asked", "integer", "choices", object{"from": "question", "question_id": source, "only": true}),
		parameter("long", "integer", "choices", object{"from": "question", "question_id": long, "only": true}),
		several("slots", "timestamp"), several("halves", "text"),
		parameter("half", "text", "choices", fromColumn("half", "only", true, "depends_on", on("slots", "slot"))),
		parameter("later", "integer", "choices", fromColumn("number", "only", true, "depends_on", on("halves", "number"))),
	})
	run := func(values object) answer {
		return a.admin.send("POST", "/api/questions/"+question+"/run", object{"values": values})
	}
	for _, test := range []struct{ name, there, missing string }{
		{"at", "2026-01-05 03:59:00", "2026-02-05 03:59:00"}, {"number", "5999", "6001"}, {"number", "5998", "five"}, {"took", "01:39:58", "09:00:00"}, {"asked", "5999", "6001"},
	} {
		if got := run(object{test.name: test.there}); parse(t, got.want(http.StatusOK).body).failure() != nil {
			t.Errorf("%s of %s: %s", test.there, test.name, got.body)
		}
		run(object{test.name: test.missing}).wantError(http.StatusUnprocessableEntity, "value_not_listed")
		if got := a.admin.send("POST", listPath(question, test.name), object{"selected": []string{test.there, test.missing}}); got.listed("selected") != test.there || got.decode()["unchecked"] != nil {
			t.Errorf("%s: %s", test.name, got.body[len(got.body)-200:])
		}
	}
	// Every type can be searched.
	if got := a.admin.send("POST", listPath(question, "took"), object{"search": "01:39:58"}).listed("choices"); got != "01:39:58" {
		t.Errorf("a search for a duration finds %q", got)
	}

	// The answer of this question is longer than its connection allows, so nobody can know.
	got := a.admin.send("POST", listPath(question, "long"), object{"selected": []string{"5999", "6500"}})
	if got.listed("selected") != "5999" || fmt.Sprint(got.decode()["unchecked"]) != "[6500]" {
		t.Errorf("a list that is too long: %s", got.body[len(got.body)-200:])
	}
	if got := run(object{"long": "6500"}); parse(t, got.want(http.StatusOK).body).failure() != nil {
		t.Errorf("a value that cannot be checked: %s", got.body)
	}

	// Several times narrow a list, and so does what the column cannot have.
	narrowed := func(name string, values object) string {
		return a.admin.send("POST", listPath(question, name), object{"values": values}).listed("choices")
	}
	if got := narrowed("half", object{"slots": []string{"2026-01-01 01:00", "2026-01-01 02:00"}}); got != "g0 g1" {
		t.Errorf("two times give %q", got)
	}
	if got := narrowed("later", object{"halves": []string{"7", "x", "9"}}); got != "7 9" {
		t.Errorf("a text for a number gives %q", got)
	}
	if got := narrowed("later", object{"halves": "x"}); got != "" {
		t.Errorf("only a text for a number gives %q", got)
	}
}

// What cannot be stored is refused or left out, and is no failure of the server.
func TestOddListsAreNoFailure(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.places()
	id := a.connection()
	byHand := object{"from": "values", "values": []object{{"value": "x"}}, "question_id": "nothing", "value_column": "city"}
	question := a.question(id, "SELECT {{a}}::text, {{b}}::text, {{c}}::text", "parameters", []object{several("a", "text", "default_values", []string{}), parameter("b", "text", "default_values", []string{}),
		parameter("c", "text", "choices", byHand), parameter("d", "text", "choices", with(fromColumn("city"), "question_id", missingID, "values", []object{{"value": "x"}}))})
	if got := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.choice_lists WHERE question_id = $1 AND list_question_id IS NULL", question); got != 2 {
		t.Errorf("%d lists were saved", got)
	}
	a.admin.send("POST", "/api/dashboards", object{"name": "Board", "filters": []object{with(filter("a", "text"), "multiple", true, "default_values", []string{}), with(filter("c", "text"), "choices", byHand),
		with(filter("d", "text"), "choices", with(fromColumn("city", "connection_id", id), "question_id", "nothing"))}, "cards": []object{cardFor(question)}}).want(http.StatusCreated)
	for name, list := range map[string]object{"no such question": {"from": "question", "question_id": "nothing"}, "no such connection": fromColumn("city", "connection_id", "nothing")} {
		if got := a.admin.send("POST", "/api/choices", object{"parameter": "a", "parameters": []object{parameter("a", "text", "choices", list)}}); got.status >= 500 {
			t.Errorf("%s: %d %s", name, got.status, got.body)
		}
	}
}

// A filter can get another name although the list of one that is locked depends on it.
func TestAFilterOfALockedListIsRenamed(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.places()
	open, secret := a.connection("name", "Open", "default_access", "explore"), a.connection("name", "Secret")
	question := func(connection string) string {
		return a.question(connection, "SELECT {{city}}::text, {{country}}::text", "parameters", []object{parameter("city", "text"), parameter("country", "text")})
	}
	board := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "filters": []object{
		with(filter("city", "text"), "choices", fromColumn("city", "connection_id", open, "depends_on", on("country", "country"))), filter("country", "text"),
	}, "cards": []object{with(cardFor(question(open)), "mappings", feeds("city", "city", "country", "country")), with(cardFor(question(secret)), "y", 5, "mappings", feeds("city", "city"))}}).want(http.StatusCreated).decode()
	path := "/api/dashboards/" + board["id"].(string)
	editor := a.person("Editor", server.RoleEditor)
	save := func(version int, name, target string) answer {
		t.Helper()
		shown := editor.send("GET", path, nil).want(http.StatusOK).decode()
		filters := filtersOf(shown)
		if filters[0]["locked"] != true || filters[1]["locked"] == true {
			t.Fatalf("the filters are %v", filters)
		}
		list := with(filters[0]["choices"].(object), "depends_on", on(name, target))
		cards := []object{with(keep(cardsOf(shown)[0]), "mappings", feeds("city", "city", "country", name)), keep(cardsOf(shown)[1])}
		return editor.send("PUT", path, object{"name": "Board", "version": version, "filters": []object{sent(filters[0], "choices", list), sent(filters[1], "name", name)}, "known_filters": known(shown), "cards": cards})
	}
	save(1, "land", "country").want(http.StatusOK)
	if got := fmt.Sprint(filtersOf(a.admin.send("GET", path, nil).decode())[0]["choices"].(object)["depends_on"]); got != "[map[on:land target:country]]" {
		t.Errorf("the list depends on %s", got)
	}
	// Anything else about it stays locked.
	save(2, "country", "name").wantError(http.StatusForbidden, "filter_locked")
}

// The default of a filter is what the author of a dashboard wrote, so it needs no list and no query.
func TestTheDefaultOfAFilterIsNotLookedUp(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.places()
	id := a.connection()
	question := a.question(id, "SELECT {{city}}::text", "parameters", []object{parameter("city", "text", "choices", fromColumn("city", "only", true))})
	board := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "cards": []object{with(cardFor(question), "mappings", feeds("city", "town"))},
		"filters": []object{with(filter("town", "text"), "default_value", "Anywhere")}}).want(http.StatusCreated).decode()
	card := runPath(board, cardsOf(board)[0])
	if got := a.admin.rowOf(card, object{}); got != "Anywhere" {
		t.Errorf("the default gives %s", got)
	}
	if got := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions WHERE for_list"); got != 0 {
		t.Errorf("%d lists were read", got)
	}
	a.admin.send("POST", card, object{"filters": object{"town": "Elsewhere"}}).wantError(http.StatusUnprocessableEntity, "value_not_listed")
}

// Many cards ask for one list at once. It is read once, is not in the history of the person, and one that takes too
// long is not tried again at once.
func TestCardsShareTheListOfAFilter(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.places()
	a.execData("CREATE VIEW slow AS SELECT city, pg_sleep(30)::text AS slept FROM places; GRANT SELECT ON slow TO " + a.reader)
	id, impatient := a.connection(), a.connection("name", "Impatient", "statement_timeout_seconds", 1)
	open := a.question(id, "SELECT {{city}}::text", "parameters", []object{parameter("city", "text")})
	var cards []object
	for i := range 6 {
		cards = append(cards, with(cardFor(open), "y", 5*i, "mappings", feeds("city", "city")))
	}
	board := func(list object) object {
		return a.admin.send("POST", "/api/dashboards", object{"name": "Board", "cards": cards,
			"filters": []object{with(filter("city", "text"), "choices", list)}}).want(http.StatusCreated).decode()
	}
	run := func(b object) (answers []answer) {
		waiting := make(chan answer)
		for _, card := range cardsOf(b) {
			go func() { waiting <- a.admin.send("POST", runPath(b, card), object{"filters": object{"city": "Rome"}}) }()
		}
		for range cards {
			answers = append(answers, <-waiting)
		}
		return answers
	}
	reads := func() int {
		return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions WHERE for_list")
	}
	for _, got := range run(board(fromColumn("city", "only", true, "connection_id", id))) {
		if parse(t, got.want(http.StatusOK).body).failure() != nil {
			t.Error(got.body)
		}
	}
	if got := reads(); got != 1 {
		t.Errorf("the list was read %d times", got)
	}
	for _, e := range a.admin.history("/api/executions") {
		if strings.Contains(e["sql"].(string), "places") {
			t.Errorf("the history of the person has the list: %v", e)
		}
	}
	kinds := map[any]int{}
	for _, e := range a.admin.history("/api/executions/all") {
		if strings.Contains(e["sql"].(string), "places") != e["for_list"].(bool) {
			t.Errorf("administrators see %v", e)
		}
		kinds[e["for_list"]]++
	}
	if kinds[true] != 1 || kinds[false] == 0 {
		t.Errorf("administrators see %v", kinds)
	}

	slow := board(fromColumn("city", "only", true, "connection_id", impatient, "table", "slow", "label_column", "slept"))
	for range 2 {
		for _, got := range run(slow) {
			// Nobody knows whether the value is there, so it is not refused.
			if parse(t, got.want(http.StatusOK).body).failure() != nil {
				t.Error(got.body)
			}
		}
	}
	a.admin.send("POST", "/api/dashboards/"+slow["id"].(string)+"/filters/"+filtersOf(slow)[0]["id"].(string)+"/choices", object{"refresh": true}).wantError(http.StatusUnprocessableEntity, "choices_failed")
	if got := reads(); got != 2 {
		t.Errorf("the slow list was tried %d times", got-1)
	}
}

// The columns of a built question have a heading for people, who write that one into the settings of a list.
func TestAListKnowsTheHeadingsOfItsQuestion(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.places()
	id := a.connection()
	source := a.admin.send("POST", "/api/questions", builtOn(id, object{"source": object{"alias": "places", "schema": "public", "table": "places"},
		"columns": []object{column("places", "country"), column("places", "name", "aggregate", "minimum")}, "sorts": []object{{"column": 0}}})).want(http.StatusCreated).id()
	question := a.question(id, "SELECT {{by_heading}}::text, {{by_name}}::text", "parameters", []object{
		parameter("by_heading", "text", "choices", object{"from": "question", "question_id": source, "value_column": "country", "label_column": "Minimum of name"}),
		parameter("by_name", "text", "choices", object{"from": "question", "question_id": source, "value_column": "country", "label_column": "minimum_name"})})
	read := func(p *person) {
		t.Helper()
		for _, name := range []string{"by_heading", "by_name"} {
			if got := p.send("POST", listPath(question, name), object{}).listed("choices"); got != "DE=Germany FR=France IT=Italy" {
				t.Errorf("%s: %q", name, got)
			}
		}
	}
	read(a.admin)
	a.admin.schedule(source, daily) // Then the list comes from the stored result.
	a.admin.send("POST", "/api/questions/"+source+"/run", object{}).want(http.StatusOK)
	other := a.person("Other", server.RoleViewer) // Nothing is kept for them.
	a.grant(id, other, access.View)
	reads := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions WHERE for_list")
	read(other)
	if got := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions WHERE for_list"); got != reads {
		t.Errorf("the stored result was not used: %d queries", got-reads)
	}
}

// What is exactly what somebody typed comes first in a long list. That is worth little time, and none for a text that the
// column cannot have.
func TestExactValuesDoNotHoldUpASearch(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	// Only the queries that look for an exact value have format in them.
	a.execData(`CREATE FUNCTION slowly(n int) RETURNS int STABLE COST 100000 LANGUAGE plpgsql AS $$ BEGIN
			IF position('format(' in current_query()) > 0 THEN PERFORM pg_sleep(30); END IF; RETURN n; END $$;
		CREATE VIEW places AS SELECT slowly(n) AS code, 'Place ' || n AS name FROM generate_series(1, 6000) n; GRANT SELECT ON places TO ` + a.reader)
	question := a.question(a.connection("row_limit", 10_000), "SELECT {{code}}::int, {{text}}::text", "parameters", []object{
		parameter("code", "integer", "choices", fromColumn("code", "label_column", "name")), parameter("text", "text", "choices", fromColumn("code", "label_column", "name"))})
	reads := func() int {
		return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions WHERE for_list")
	}
	// One query reads the beginning of the list, and one searches.
	for i, name := range []string{"code", "text"} {
		search := fmt.Sprintf("place 599%d", i)
		before := reads()
		if got := a.admin.send("POST", listPath(question, name), object{"search": search}).listed("choices"); got != fmt.Sprintf("599%d=Place 599%d", i, i) {
			t.Errorf("%s: %q", name, got)
		}
		if got := reads() - before; got != 2 {
			t.Errorf("%s: %d queries for a text in a column of numbers", name, got)
		}
	}
	began := time.Now()
	if got := a.admin.send("POST", listPath(question, "code"), object{"search": "5998"}).listed("choices"); got != "5998=Place 5998" {
		t.Errorf("a number: %q", got)
	}
	if took := time.Since(began); took > 20*time.Second {
		t.Errorf("the search waited %s", took)
	}
}

// Whoever shares a dashboard reads what visitors could not change or see, for all of it and for each card.
func TestWhatVisitorsCannotChangeIsSaidBefore(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.allowLinks()
	a.places()
	id, closed := a.connection(), a.connection("forbid_public_links", true)
	list := fromColumn("city", "only", true)
	strict := a.question(id, "SELECT {{city}}::text", "parameters", []object{parameter("city", "text", "required", true, "choices", list)})
	free := a.question(id, "SELECT {{city}}::text", "parameters", []object{parameter("city", "text")})
	both := a.question(id, "SELECT {{city}}::text, {{other}}::text", "parameters", []object{parameter("city", "text", "choices", list), parameter("other", "text")})
	unseen, unseenStrict := a.question(closed, "SELECT {{city}}::text", "parameters", []object{parameter("city", "text")}),
		a.question(closed, "SELECT {{city}}::text", "parameters", []object{parameter("city", "text", "required", true, "choices", list)})
	town := feeds("city", "town")
	for _, test := range []struct {
		name      string
		questions []string
		mappings  []object
		value     any    // the default of the filter
		fixed     string // for the whole dashboard and then for each card
		blocked   int
	}{
		{"fixed on one card and free on another", []string{strict, free}, town, "Rome", "0", 0},
		{"without a default", []string{strict, free}, town, nil, "0", 1},
		{"one card refuses for one of two parameters", []string{both}, feeds("city", "town", "other", "town"), nil, "all 0", 0},
		// A link leaves out the cards of a closed connection.
		{"free only on a card that no link shows", []string{strict, unseen}, town, "Rome", "all 0", 0},
		{"fixed only on a card that no link shows", []string{free, unseenStrict}, town, nil, "", 0},
	} {
		var cards []object
		for i, question := range test.questions {
			cards = append(cards, with(cardFor(question), "y", 5*i, "mappings", test.mappings))
		}
		board := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "cards": cards, "filters": []object{with(filter("town", "text"), "default_value", test.value)}}).want(http.StatusCreated).decode()
		said := a.admin.send("GET", "/api/dashboards/"+board["id"].(string)+"/share-links", nil).want(http.StatusOK).decode()
		var fixed []string
		for _, one := range said["fixed_filters"].([]any) {
			where := "all"
			for i, card := range cardsOf(board) {
				if one.(object)["card_id"] == card["id"] {
					where = fmt.Sprint(i)
				}
			}
			fixed = append(fixed, where)
		}
		if got := strings.Join(fixed, " "); got != test.fixed {
			t.Errorf("%s: fixed for %q, want %q", test.name, got, test.fixed)
		}
		blocked := said["blocked_cards"].([]any)
		if len(blocked) != test.blocked || test.blocked == 1 && blocked[0].(object)["card_id"] != cardsOf(board)[0]["id"] {
			t.Errorf("%s: blocked are %v", test.name, blocked)
		}
		// Visitors get the same.
		link, _ := a.admin.share(board["id"].(string), object{})
		shown, seen := link.cards()
		if got, want := shown["filters"].([]any)[0].(object)["fixed"] == true, strings.HasPrefix(test.fixed, "all"); got != want {
			t.Errorf("%s: for a visitor, fixed is %v", test.name, got)
		}
		if test.blocked == 1 {
			link.run(shown, seen[0], object{}).wantError(http.StatusUnprocessableEntity, "filter_fixed")
		}
		if strings.HasPrefix(test.fixed, "all") {
			link.run(shown, seen[0], object{"town": "Bonn"}).wantError(http.StatusUnprocessableEntity, "filter_fixed")
		}
	}
	// A private one has no links.
	private := a.admin.dashboardIn(library.Personal, with(cardFor(strict), "mappings", []object{}))
	if said := a.admin.send("GET", "/api/dashboards/"+private+"/share-links", nil).want(http.StatusOK).decode(); len(said["fixed_filters"].([]any)) != 0 {
		t.Errorf("a private dashboard has %v", said)
	}
}

// A question that only gives the list of a filter is used there too: for its details, and for the activity if the dashboard is public.
func TestAQuestionThatGivesAList(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.allowLinks()
	a.places()
	id := a.connection("default_access", "view")
	source := a.question(id, "SELECT city FROM places WHERE city IS NOT NULL")
	shown := a.question(id, "SELECT {{city}}::text", "parameters", []object{parameter("city", "text")})
	board := func(name, folder string) string {
		return a.admin.send("POST", "/api/dashboards", object{"name": name, "folder_id": folder, "cards": []object{with(cardFor(shown), "mappings", feeds("city", "city"))},
			"filters": []object{with(filter("city", "text"), "label", "Town", "choices", object{"from": "question", "question_id": source}), filter("other", "text")}}).want(http.StatusCreated).id()
	}
	public, silent, _ := board("Public", library.Top), board("Silent", library.Top), board("Private", library.Personal)
	a.admin.share(public, object{})
	uses := func(p *person) string {
		var all []string
		for _, one := range p.send("GET", "/api/questions/"+source+"/usage", nil).want(http.StatusOK).decode()["filters"].([]any) {
			all = append(all, fmt.Sprint(one.(object)["name"], " on ", one.(object)["dashboard"].(object)["name"]))
		}
		return strings.Join(all, ", ")
	}
	if got := uses(a.admin); got != "Town on Private, Town on Public, Town on Silent" {
		t.Errorf("the owner finds %q", got)
	}
	if got := uses(a.sql(id, "Colleague")); got != "Town on Public, Town on Silent" {
		t.Errorf("a colleague finds %q", got)
	}
	// Viewers learn that there is a list, and not where it comes from.
	if got := uses(a.person("Viewer", server.RoleViewer)); got != "" {
		t.Errorf("a viewer finds %q", got)
	}
	a.admin.send("PUT", "/api/questions/"+source, questionOn(id, "SELECT name FROM places", "name", "Names", "version", 1)).want(http.StatusOK)
	var changed []string
	for _, event := range a.admin.events("?kind=sharing") {
		if event["action"] == "public_dashboard_changed" {
			changed = append(changed, fmt.Sprint(event["target"].(object)["id"], " ", event["changes"]))
		}
	}
	if len(changed) != 1 || !strings.HasPrefix(changed[0], public) || !strings.Contains(changed[0], "Names") || strings.Contains(changed[0], silent) {
		t.Errorf("the activity has %q", changed)
	}
}

// The title of a card leads to its question with the values of the filters. What somebody wrote as the default of a filter works
// there as it does on the card, also for people who cannot see where the list of the parameter comes from.
func TestDefaultsOfFiltersWorkInTheQuestion(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.places()
	open, secret := a.connection("default_access", "view"), a.connection()
	source := a.question(secret, "SELECT city FROM places WHERE city IS NOT NULL")
	question := a.question(open, "SELECT {{city}}::text", "parameters", []object{parameter("city", "text", "required", true, "choices", object{"from": "question", "question_id": source, "only": true})})
	board := func(folder, value string) object {
		return a.admin.send("POST", "/api/dashboards", object{"name": "Board", "folder_id": folder, "cards": []object{with(cardFor(question), "mappings", feeds("city", "town"))},
			"filters": []object{with(filter("town", "text"), "default_value", value)}}).want(http.StatusCreated).decode()
	}
	shared := board(library.Top, "Rome")
	board(library.Personal, "Paris")
	viewer, run := a.person("Viewer", server.RoleViewer), "/api/questions/"+question+"/run"
	if got := viewer.rowOf(runPath(shared, cardsOf(shared)[0]), object{}); got != "Rome" {
		t.Errorf("the card gives %s", got)
	}
	if r := viewer.runAt(run, object{"values": object{"city": "Rome"}}); r.failure() != nil || rowsOf(r) != "Rome" {
		t.Errorf("the question gives %v %v", r.rows, r.last)
	}
	// Everything else is refused as before, also the default on a dashboard that they cannot see.
	for _, value := range []string{"Paris", "Bonn", "Atlantis"} {
		if got := viewer.send("POST", run, object{"values": object{"city": value}}); got.status != http.StatusUnprocessableEntity || !strings.Contains(got.body, "only the default works for you") {
			t.Errorf("%s: %d %s", value, got.status, got.body)
		}
	}
}
