//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

func parameter(name, kind string, changes ...any) object {
	return with(object{"name": name, "label": "", "type": kind, "default_value": nil, "required": false}, changes...)
}

func filter(name, kind string, changes ...any) object {
	return with(object{"name": name, "label": "", "type": kind, "default_value": nil}, changes...)
}

// feeds maps parameters to filters, given as pairs.
func feeds(pairs ...string) []object {
	mappings := []object{}
	for i := 0; i < len(pairs); i += 2 {
		mappings = append(mappings, object{"parameter": pairs[i], "filter": pairs[i+1]})
	}
	return mappings
}

// keep is an existing card without changes.
func keep(card object) object {
	return object{"id": card["id"], "x": card["x"], "y": card["y"], "width": card["width"], "height": card["height"]}
}

func filtersOf(dashboard object) []object {
	filters := []object{}
	for _, f := range dashboard["filters"].([]any) {
		filters = append(filters, f.(object))
	}
	return filters
}

// sent is an existing filter as an editor sends it.
func sent(f object, changes ...any) object {
	return with(object{"id": f["id"], "name": f["name"], "label": f["label"], "type": f["type"], "default_value": f["default_value"]}, changes...)
}

// known has the identifiers of the filters that somebody saw.
func known(dashboard object) []any {
	ids := []any{}
	for _, f := range filtersOf(dashboard) {
		ids = append(ids, f["id"])
	}
	return ids
}

// describeFilters lists the filters without their identifiers.
func describeFilters(dashboard object) string {
	shown := []string{}
	for _, f := range filtersOf(dashboard) {
		shown = append(shown, strings.TrimSpace(fmt.Sprint(f["name"], " ", f["label"], " ", f["default_value"], " ", f["locked"])))
	}
	return strings.Join(shown, ", ")
}

func runPath(dashboard, card object) string {
	return "/api/dashboards/" + dashboard["id"].(string) + "/cards/" + card["id"].(string) + "/run"
}

// rowOf runs a card that has one row, and returns it.
func (p *person) rowOf(path string, filters object) string {
	p.a.t.Helper()
	r := parse(p.a.t, p.send("POST", path, object{"filters": filters}).want(http.StatusOK).body)
	if r.failure() != nil || len(r.rows) != 1 {
		p.a.t.Fatalf("%v: %v", filters, r.last)
	}
	return strings.Join(texts(r.rows)[0], " ")
}

func TestFilters(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection("default_access", "view")
	orders := a.question(id, "SELECT {{city}}::text, {{since}}::date", "name", "Orders", "parameters",
		[]object{parameter("city", "text", "default_value", "Rome"), parameter("since", "date", "required", true)})
	places := a.question(id, "SELECT {{place}}::text, {{other}}::text", "parameters", []object{parameter("place", "text"), parameter("other", "text")})
	dashboard := a.admin.send("POST", "/api/dashboards", object{"name": "Sales", "filters": []object{
		filter("since", "date", "label", "From"), filter("city", "text", "default_value", "Oslo"), filter("empty", "text", "default_value", ""),
	}, "cards": []object{
		with(cardFor(orders), "mappings", feeds("city", "city", "since", "since")),
		with(cardFor(places), "y", 4, "mappings", feeds("place", "city")),
	}}).want(http.StatusCreated).decode()
	viewer := a.person("Viewer", server.RoleViewer)
	path := "/api/dashboards/" + dashboard["id"].(string)
	shown := viewer.send("GET", path, nil).want(http.StatusOK)
	if got := describeFilters(shown.decode()); got != "since From <nil> false, city  Oslo false, empty  <nil> false" {
		t.Errorf("filters = %s", got)
	}
	if strings.Contains(shown.body, "SELECT") {
		t.Errorf("a viewer sees SQL: %s", shown.body)
	}
	cards := cardsOf(shown.decode())
	if got := fmt.Sprint(cards[0]["mappings"]); got != fmt.Sprint(feeds("city", "city", "since", "since")) {
		t.Errorf("mappings = %s", got)
	}

	first, second := runPath(dashboard, cards[0]), runPath(dashboard, cards[1])
	for want, filters := range map[string]object{
		"Oslo 2026-01-31":  {"since": "2026-01-31"},
		"Paris 2026-01-31": {"since": "2026-01-31", "city": "Paris"},
		"Oslo 2026-02-01":  {"since": "2026-02-01", "city": ""},
	} {
		if got := viewer.rowOf(first, filters); got != want {
			t.Errorf("%v: %q, want %q", filters, got, want)
		}
	}
	if got := viewer.rowOf(second, object{"city": "Paris"}); !strings.HasPrefix(got, "Paris ") {
		t.Errorf("the second card has %q", got)
	}
	for code, filters := range map[string]object{
		"filter_required":         {},
		"invalid_parameter_value": {"since": "yesterday"},
		"unknown_filter":          {"since": "2026-01-31", "empty": "x"}, // Of the dashboard, but not of this card.
	} {
		viewer.send("POST", first, object{"filters": filters}).wantError(http.StatusUnprocessableEntity, code)
	}
	// A parameter without a filter cannot be set, whatever its name is.
	viewer.send("POST", second, object{"filters": object{"other": "x"}}).wantError(http.StatusUnprocessableEntity, "unknown_filter")

	// What a change leaves out stays.
	editor := a.person("Editor", server.RoleEditor)
	unchanged := editor.send("PUT", path, object{"name": "Sales", "version": 1, "cards": []object{keep(cards[0]), keep(cards[1])}}).want(http.StatusOK).decode()
	if fmt.Sprint(unchanged["filters"], cardsOf(unchanged)[0]["mappings"]) != fmt.Sprint(shown.decode()["filters"], cards[0]["mappings"]) {
		t.Errorf("after a change of something else: %v", unchanged)
	}
	// Another order, a removed filter with its mapping, and a mapping that goes.
	old := filtersOf(shown.decode())
	changed := editor.send("PUT", path, object{"name": "Sales", "version": 2, "filters": []object{sent(old[2]), sent(old[0])}, "known_filters": known(shown.decode()),
		"cards": []object{keep(cards[0]), with(keep(cards[1]), "mappings", feeds("other", "empty"))}}).want(http.StatusOK).decode()
	cards = cardsOf(changed)
	if got := fmt.Sprint(cards[0]["mappings"], cards[1]["mappings"]); got != fmt.Sprint(feeds("since", "since"), feeds("other", "empty")) {
		t.Errorf("mappings afterwards = %s", got)
	}
	if got := viewer.rowOf(first, object{"since": "2026-01-31"}); got != "Rome 2026-01-31" {
		t.Errorf("without its filter, the parameter has %q", got)
	}
}

func TestInvalidFilters(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	question := a.question(a.connection(), "SELECT {{city}}::text, {{since}}::date -- {{unused}}", "parameters",
		[]object{parameter("city", "text"), parameter("since", "date"), parameter("unused", "text")})
	many := []object{}
	for i := range 21 {
		many = append(many, filter(fmt.Sprintf("f%d", i), "text"))
	}
	long := strings.Repeat("a", 10_000)
	text := object{"kind": "text", "body": "x", "x": 0, "y": 0, "width": 1, "height": 1}
	for _, test := range []struct {
		code     string
		filters  []object
		card     object
		mappings []object
	}{
		{"invalid_filter", many, nil, nil},
		{"invalid_filter", []object{filter("a-b", "text")}, nil, nil},
		{"invalid_filter", []object{filter("a", "text"), filter("a", "date")}, nil, nil},
		{"invalid_filter", []object{filter("a", "money")}, nil, nil},
		{"invalid_filter_label", []object{filter("a", "text", "label", "a\nb")}, nil, nil},
		{"invalid_parameter_value", []object{filter("a", "date", "default_value", "x")}, nil, nil},
		{"invalid_parameter_value", []object{filter("a", "text", "default_value", long+"a")}, nil, nil},
		{"invalid_filter", []object{filter("a", "text", "default_value", long), filter("b", "text", "default_value", long), filter("c", "text", "default_value", long),
			filter("d", "text", "default_value", long), filter("e", "text", "default_value", long), filter("f", "text", "default_value", "x")}, nil, nil},
		{"invalid_filter", []object{filter("a", "text")}, nil, feeds("city", "b")},
		{"invalid_filter", []object{filter("a", "text")}, nil, feeds("town", "a")},
		{"invalid_filter", []object{filter("a", "text")}, nil, feeds("unused", "a")},
		{"invalid_filter", []object{filter("a", "text")}, nil, feeds("city", "a", "city", "a")},
		// Two types cannot have one filter.
		{"invalid_filter", []object{filter("a", "text")}, nil, feeds("city", "a", "since", "a")},
		{"invalid_card", []object{filter("a", "text")}, text, feeds("city", "a")},
	} {
		card := test.card
		if card == nil {
			card = cardFor(question)
		}
		got := a.admin.send("POST", "/api/dashboards", object{"name": "D", "filters": test.filters, "cards": []object{with(card, "mappings", test.mappings)}})
		got.wantError(http.StatusUnprocessableEntity, test.code)
	}
	if count := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.dashboards"); count != 0 {
		t.Errorf("%d refused dashboards were stored", count)
	}
}

// The question of a card can change after a filter was mapped to it.
func TestFilterWhoseParameterChanged(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	question := a.question(id, "SELECT {{city}}::text", "parameters", []object{parameter("city", "text")})
	dashboard := a.admin.send("POST", "/api/dashboards", object{"name": "D", "filters": []object{filter("city", "text")},
		"cards": []object{with(cardFor(question), "mappings", feeds("city", "city"))}}).want(http.StatusCreated).decode()
	card := cardsOf(dashboard)[0]
	path, run := "/api/dashboards/"+dashboard["id"].(string), runPath(dashboard, card)
	city := filtersOf(dashboard)[0]
	version := 1
	for _, change := range [][]any{
		{"sql", "SELECT 'all'", "parameters", []object{}},
		// Declared, but its part is commented out.
		{"sql", "SELECT 'all' -- {{city}}", "parameters", []object{parameter("city", "text")}},
		{"sql", "SELECT coalesce({{city}}::text, 'all')", "parameters", []object{parameter("city", "integer")}},
	} {
		a.admin.send("PUT", "/api/questions/"+question, questionOn(id, "", append(change, "version", version)...)).want(http.StatusOK)
		// Without a value nothing is wrong. With one, the rows would not be filtered.
		if got := a.admin.rowOf(run, object{}); got != "all" {
			t.Errorf("without a value: %q", got)
		}
		a.admin.send("POST", run, object{"filters": object{"city": "7"}}).wantError(http.StatusUnprocessableEntity, "filter_outdated")
		// It does not keep anybody from saving something else.
		a.admin.send("PUT", path, object{"name": "D", "version": version, "filters": []object{sent(city, "label", "City")},
			"cards": []object{with(keep(card), "mappings", feeds("city", "city"))}}).want(http.StatusOK)
		version++
	}
	// Someone who has to enter a value could enter none that fits.
	a.admin.send("PUT", "/api/questions/"+question, questionOn(id, "", "sql", "SELECT coalesce({{city}}::text, 'all')", "version", version,
		"parameters", []object{parameter("city", "integer", "required", true)})).want(http.StatusOK)
	a.admin.send("POST", run, object{}).wantError(http.StatusUnprocessableEntity, "filter_outdated")
	// Once the type of the filter changes, everything has to fit again.
	a.admin.send("PUT", path, object{"name": "D", "version": version, "filters": []object{sent(city, "type", "date")}, "cards": []object{keep(card)}}).
		wantError(http.StatusUnprocessableEntity, "invalid_filter")
	a.admin.send("PUT", path, object{"name": "D", "version": version, "filters": []object{sent(city, "type", "integer")}, "cards": []object{keep(card)}}).want(http.StatusOK)
	if got := a.admin.rowOf(run, object{"city": "7"}); got != "7" {
		t.Errorf("after the repair: %q", got)
	}
}

func TestFiltersOfHiddenCards(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	open, closed := a.connection("default_access", "view"), a.connection()
	parameters := []object{parameter("p", "text"), parameter("q", "text")}
	seen := a.question(open, "SELECT {{p}}::text, {{q}}::text", "parameters", parameters)
	hidden := a.question(closed, "SELECT {{p}}::text, {{q}}::text", "parameters", parameters)
	filters := []object{filter("secret", "text", "label", "Secret label", "default_value", "Secret value"), filter("both", "text"), filter("open", "text")}
	dashboard := a.admin.send("POST", "/api/dashboards", object{"name": "D", "filters": filters, "cards": []object{
		with(cardFor(seen), "mappings", feeds("p", "both", "q", "open")), with(cardFor(hidden), "y", 4, "mappings", feeds("p", "both", "q", "secret")),
	}}).want(http.StatusCreated).decode()
	cards := cardsOf(dashboard)
	path := "/api/dashboards/" + dashboard["id"].(string)
	editor := a.person("Editor", server.RoleEditor)

	got := editor.send("GET", path, nil).want(http.StatusOK)
	if strings.Contains(strings.ToLower(got.body), "secret") || describeFilters(got.decode()) != "both  <nil> true, open  <nil> false" {
		t.Errorf("the editor sees %s", got.body)
	}
	if _, ok := cardsOf(got.decode())[1]["mappings"]; ok {
		t.Errorf("the editor sees the mappings of a hidden card: %s", got.body)
	}
	editor.send("POST", runPath(dashboard, cards[1]), object{"filters": object{"nothing": "x"}}).wantError(http.StatusNotFound, "not_found")
	editor.send("POST", runPath(dashboard, cards[0]), object{"filters": object{"secret": "x"}}).wantError(http.StatusUnprocessableEntity, "unknown_filter")

	both, visible := sent(filtersOf(got.decode())[0]), sent(filtersOf(got.decode())[1])
	put := func(filters []object, first, second object) answer {
		return editor.send("PUT", path, object{"name": "D", "version": 1, "filters": filters, "known_filters": known(got.decode()), "cards": []object{first, second}})
	}
	first, second := keep(cards[0]), keep(cards[1])
	rest := []object{both, visible}
	for name, refused := range map[string]answer{
		"removed":         put(rest[1:], first, second),
		"changed":         put([]object{with(both, "label", "Other"), visible}, first, second),
		"mapping removed": put(rest, with(first, "mappings", feeds("q", "open")), second),
		"mapping added":   put(rest, with(first, "mappings", feeds("p", "both", "q", "both")), second),
	} {
		if refused.status != http.StatusForbidden || !strings.Contains(refused.body, "filter_locked") {
			t.Errorf("%s: %d %s", name, refused.status, refused.body)
		}
	}
	// That the name is taken is all that anybody learns.
	taken := put(append(rest, filter("secret", "text")), first, second)
	taken.wantError(http.StatusUnprocessableEntity, "filter_name_taken")
	if strings.Contains(taken.body, "Secret") {
		t.Errorf("the message says too much: %s", taken.body)
	}
	for _, name := range []string{"secret", "nothing"} {
		put(rest, with(first, "mappings", feeds("p", "both", "q", name)), second).wantError(http.StatusUnprocessableEntity, "invalid_filter")
	}

	// Everything else can change, and what is hidden stays.
	put([]object{filter("new", "text"), with(visible, "label", "Open"), both}, with(first, "mappings", feeds("p", "both", "q", "new")),
		// Ignored, because the question can have been visible when they began to edit.
		with(second, "mappings", feeds())).want(http.StatusOK)
	after := a.admin.send("GET", path, nil).want(http.StatusOK).decode()
	if describeFilters(after) != "secret Secret label Secret value false, new  <nil> false, open Open <nil> false, both  <nil> false" ||
		fmt.Sprint(cardsOf(after)[1]["mappings"]) != fmt.Sprint(feeds("p", "both", "q", "secret")) {
		t.Errorf("afterwards: %v", after)
	}
	// Without the card that they see, the locked filter becomes a secret, and stays.
	gone := editor.send("PUT", path, object{"name": "D", "version": 2, "filters": []object{both}, "known_filters": known(after), "cards": []object{second}}).want(http.StatusOK).decode()
	if len(filtersOf(gone)) != 0 || len(filtersOf(a.admin.send("GET", path, nil).decode())) != 2 {
		t.Errorf("without the visible card: %v", gone)
	}
	// With the card, the reason to lock its filters goes too.
	editor.send("PUT", path, object{"name": "D", "version": 3, "filters": []object{}, "cards": []object{}}).want(http.StatusOK)
	if count := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.dashboard_filters"); count != 0 {
		t.Errorf("%d filters are left", count)
	}
}

// Access can change without the version, so a save has to say what its editor saw.
func TestSavesKeepFiltersThatTheirEditorDidNotSee(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	open, closed := a.connection("default_access", "view"), a.connection()
	declared := []object{parameter("p", "text")}
	seen, hidden := a.question(open, "SELECT {{p}}::text", "parameters", declared), a.question(closed, "SELECT {{p}}::text", "parameters", declared)
	dashboard := a.admin.send("POST", "/api/dashboards", object{"name": "D", "filters": []object{filter("mine", "text"), filter("theirs", "text", "label", "Theirs")}, "cards": []object{
		with(cardFor(seen), "mappings", feeds("p", "mine")), with(cardFor(hidden), "y", 4, "mappings", feeds("p", "theirs")),
	}}).want(http.StatusCreated).decode()
	path, editor := "/api/dashboards/"+dashboard["id"].(string), a.person("Editor", server.RoleEditor)
	loaded := editor.send("GET", path, nil).want(http.StatusOK).decode()
	first, second := keep(cardsOf(loaded)[0]), keep(cardsOf(loaded)[1])
	mine := sent(filtersOf(loaded)[0])
	save := func(version int, known any, filters ...object) answer {
		return editor.send("PUT", path, object{"name": "D", "version": version, "filters": filters, "known_filters": known, "cards": []object{first, second}})
	}

	a.grant(closed, editor, access.View)
	save(1, known(loaded), mine).want(http.StatusOK)
	now := a.admin.send("GET", path, nil).decode()
	if describeFilters(now) != "mine  <nil> false, theirs Theirs <nil> false" || fmt.Sprint(cardsOf(now)[1]["mappings"]) != fmt.Sprint(feeds("p", "theirs")) {
		t.Fatalf("after a save by someone who got access meanwhile: %v", now)
	}
	// Also one that they could see by now.
	save(2, known(loaded), mine, filter("theirs", "text")).wantError(http.StatusUnprocessableEntity, "filter_name_taken")
	// Nothing goes unless the save says that it knew it.
	save(2, nil).want(http.StatusOK)
	theirs := sent(filtersOf(now)[1])
	// Two can swap their names, and the mappings follow.
	swapped := save(3, known(now), with(mine, "name", "theirs"), with(theirs, "name", "mine")).want(http.StatusOK).decode()
	if fmt.Sprint(cardsOf(swapped)[0]["mappings"], cardsOf(swapped)[1]["mappings"]) != fmt.Sprint(feeds("p", "theirs"), feeds("p", "mine")) {
		t.Errorf("after swapping the names: %v", swapped)
	}
	save(4, known(now), theirs, filter("other", "text", "id", theirs["id"])).wantError(http.StatusUnprocessableEntity, "invalid_filter")
	if left := save(4, known(now), theirs).want(http.StatusOK).decode(); describeFilters(left) != "theirs Theirs <nil> false" {
		t.Errorf("after one was removed: %v", left)
	}
}

// Someone who saves over a newer version cannot know whether a filter is gone or hidden.
func TestSavesWithFiltersThatAreNotThereAnyMore(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	open, closed := a.connection("default_access", "view"), a.connection()
	declared := []object{parameter("p", "text"), parameter("q", "text")}
	seen, hidden := a.question(open, "SELECT {{p}}::text, {{q}}::text", "parameters", declared), a.question(closed, "SELECT {{p}}::text, {{q}}::text", "parameters", declared)
	dashboard := a.admin.send("POST", "/api/dashboards", object{"name": "D", "filters": []object{filter("both", "text", "label", "Both"), filter("gone", "text")}, "cards": []object{
		with(cardFor(seen), "mappings", feeds("p", "both", "q", "gone")), with(cardFor(hidden), "y", 4, "mappings", feeds("p", "both")),
	}}).want(http.StatusCreated).decode()
	path, editor := "/api/dashboards/"+dashboard["id"].(string), a.person("Editor", server.RoleEditor)
	loaded := editor.send("GET", path, nil).want(http.StatusOK).decode()
	second := keep(cardsOf(loaded)[1])
	both, gone := sent(filtersOf(loaded)[0]), sent(filtersOf(loaded)[1])
	// Somebody removes the card that they saw, and one filter.
	a.admin.send("PUT", path, object{"name": "D", "version": 1, "filters": []object{both}, "known_filters": known(dashboard), "cards": []object{second}}).want(http.StatusOK)

	saved := editor.send("PUT", path, object{"name": "D", "version": 2, "filters": []object{with(both, "label", "Mine"), gone}, "known_filters": known(loaded),
		"cards": []object{with(cardFor(seen), "mappings", feeds("p", "both", "q", "gone")), second}}).want(http.StatusOK).decode()
	if describeFilters(saved) != "gone  <nil> false" || fmt.Sprint(cardsOf(saved)[0]["mappings"]) != fmt.Sprint(feeds("q", "gone")) {
		t.Errorf("the editor sees %v", saved)
	}
	after := a.admin.send("GET", path, nil).want(http.StatusOK).decode()
	if describeFilters(after) != "both Both <nil> false, gone  <nil> false" || fmt.Sprint(cardsOf(after)[1]["mappings"]) != fmt.Sprint(feeds("p", "both")) {
		t.Errorf("afterwards: %v", after)
	}
}

// What a dashboard shows and what its cards run must be of the same version.
func TestCardsRunOnlyForTheVersionThatIsShown(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	question := a.question(a.connection("default_access", "view"), "SELECT coalesce({{city}}::text, 'all')", "parameters", []object{parameter("city", "text")})
	dashboard := a.admin.send("POST", "/api/dashboards", object{"name": "D", "filters": []object{filter("city", "text", "default_value", "Rome")},
		"cards": []object{with(cardFor(question), "mappings", feeds("city", "city")), with(cardFor(question), "y", 4)}}).want(http.StatusCreated).decode()
	path, cards, viewer := "/api/dashboards/"+dashboard["id"].(string), cardsOf(dashboard), a.person("Viewer", server.RoleViewer)
	run := func(card object, version int) answer {
		return viewer.send("POST", runPath(dashboard, card), object{"version": version})
	}
	run(cards[0], 1).want(http.StatusOK)

	a.admin.send("PUT", path, object{"name": "D", "version": 1, "filters": []object{sent(filtersOf(dashboard)[0], "default_value", nil)},
		"cards": []object{keep(cards[0])}}).want(http.StatusOK)
	for _, card := range cards { // The second one is gone.
		run(card, 1).wantError(http.StatusConflict, "version_conflict")
	}
	if r := parse(t, run(cards[0], 2).want(http.StatusOK).body); *r.rows[0][0] != "all" {
		t.Errorf("with the new version: %v", texts(r.rows))
	}
	// Somebody who calls the API can leave it out.
	if got := viewer.rowOf(runPath(dashboard, cards[0]), object{}); got != "all" {
		t.Errorf("without a version: %q", got)
	}
}

// A filter gives its value to a question from the builder too, which leaves out its own
// filters without a value.
func TestFiltersOfBuiltQuestions(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection("default_access", "view")
	definition := with(countItems, "filters", []object{column("items", "state", "operator", "equals", "parameter", "state")})
	state := parameter("state", "text")
	question := a.admin.send("POST", "/api/questions", builtOn(id, definition, "parameters", []object{state, parameter("unused", "text")})).want(http.StatusCreated).decode()
	input := func(parameter string) object {
		return object{"name": "D", "filters": []object{filter("state", "text", "default_value", "sold")},
			"cards": []object{with(cardFor(question["id"].(string)), "mappings", feeds(parameter, "state"))}}
	}
	a.admin.send("POST", "/api/dashboards", input("unused")).wantError(http.StatusUnprocessableEntity, "invalid_filter")
	dashboard := a.admin.send("POST", "/api/dashboards", input("state")).want(http.StatusCreated).decode()
	run, viewer := runPath(dashboard, cardsOf(dashboard)[0]), a.person("Viewer", server.RoleViewer)
	if got := viewer.rowOf(run, object{}) + " " + viewer.rowOf(run, object{"state": "new"}); got != "4 8" {
		t.Errorf("sold and new: %s", got)
	}

	// The definition loses its filter, but the question still declares the parameter.
	a.admin.send("PUT", "/api/questions/"+question["id"].(string), builtOn(id, countItems, "parameters", []object{state}, "version", 1)).want(http.StatusOK)
	viewer.send("POST", run, object{"filters": object{}}).wantError(http.StatusUnprocessableEntity, "filter_outdated")
}

// A secret must not come out because the card that it was about is gone.
func TestSecretFiltersStaySecret(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	editor := a.person("Editor", server.RoleEditor)
	create := func() (path, question string, dashboard object) {
		question = a.question(id, "SELECT {{p}}::text", "parameters", []object{parameter("p", "text")})
		dashboard = a.admin.send("POST", "/api/dashboards", object{"name": "D", "filters": []object{filter("f", "text", "label", "Secret")},
			"cards": []object{with(cardFor(question), "mappings", feeds("p", "f"))}}).want(http.StatusCreated).decode()
		return "/api/dashboards/" + dashboard["id"].(string), question, dashboard
	}
	for _, change := range []object{{}, {"filters": []object{}}} {
		path, _, _ := create()
		if got := editor.send("PUT", path, with(object{"name": "D", "version": 1, "cards": []object{}}, "filters", change["filters"])).want(http.StatusOK); strings.Contains(got.body, "Secret") {
			t.Errorf("after the card was removed: %s", got.body)
		}
	}
	path, question, dashboard := create()
	card, f := keep(cardsOf(dashboard)[0]), sent(filtersOf(dashboard)[0])
	a.admin.send("DELETE", "/api/questions/"+question, nil).want(http.StatusNoContent)
	save := func(version int, filters []object, known []any, cards ...object) answer {
		return editor.send("PUT", path, object{"name": "D", "version": version, "filters": filters, "known_filters": known, "cards": cards})
	}
	for _, got := range []answer{editor.send("GET", path, nil), save(1, []object{}, nil, card)} {
		if got.want(http.StatusOK); strings.Contains(got.body, "Secret") {
			t.Errorf("after the question was deleted: %s", got.body)
		}
	}
	// It stays, also with its name, until its card goes.
	save(2, []object{filter("f", "date")}, nil, card).wantError(http.StatusUnprocessableEntity, "filter_name_taken")
	// Someone who had it open can still save it, or remove it.
	a.admin.send("PUT", path, object{"name": "D", "version": 2, "filters": []object{with(f, "type", "date")},
		"cards": []object{with(card, "title", "", "mappings", feeds("p", "f"))}}).want(http.StatusOK)
	save(3, []object{filter("f", "date")}, nil).want(http.StatusOK)
}

// waiting starts a request that joins a running query, and returns what gives its answer.
func (p *person) waiting(ctx context.Context, path string, body object) func() string {
	p.a.t.Helper()
	const message = "waiting for the same query"
	before := strings.Count(p.a.logs.String(), message)
	answer := make(chan string, 1)
	go func() {
		content := ""
		defer func() { answer <- content }()
		encoded, _ := json.Marshal(body)
		r, err := http.NewRequestWithContext(ctx, "POST", p.a.url+path, bytes.NewReader(encoded))
		if err != nil {
			return
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Cookie", "__Host-plotgres_session="+p.cookie)
		for name, value := range p.header {
			r.Header.Set(name, value)
		}
		response, err := http.DefaultClient.Do(r)
		if err != nil {
			return
		}
		defer func() { _ = response.Body.Close() }()
		read, _ := io.ReadAll(response.Body)
		content = string(read)
	}()
	p.a.await("a request that waits", func() bool { return strings.Count(p.a.logs.String(), message) > before })
	return func() string { return <-answer }
}

// The same query of the same person runs once while it waits for its first row.
func TestIdenticalQueriesRunOnce(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection("expose_user_identity", true, "default_access", "view", "max_connections", 10)
	// It waits for a lock that this test holds.
	const sql = "SELECT current_setting('plotgres.user'), {{n}}::int, pg_advisory_xact_lock_shared(4711)::text"
	declared := []object{parameter("n", "integer")}
	question, twin := a.question(id, sql, "parameters", declared), a.question(id, sql, "parameters", declared)
	hold := func() { a.execData("SELECT pg_advisory_lock(4711)") }
	release := func() { a.execData("SELECT pg_advisory_unlock(4711)") }
	path := "/api/questions/" + question + "/run"
	one, other := a.person("One", server.RoleViewer), a.person("Other", server.RoleViewer)
	body := func(n string) object { return object{"values": object{"n": n}} }
	execution := func(r incoming) string { return r.Header.Get("Plotgres-Execution-Id") }

	hold()
	ctx, leave := context.WithCancel(t.Context())
	first := one.start(ctx, "POST", path, body("1"))
	same := one.waiting(t.Context(), path, body("1"))
	fromTwin := one.start(t.Context(), "POST", "/api/questions/"+twin+"/run", body("1"))
	otherValue := one.start(t.Context(), "POST", path, body("2"))
	otherPerson := other.start(t.Context(), "POST", path, body("1"))
	a.awaitActive(4)
	// Each question has its own entry in the history.
	if count := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions"); count != 4 {
		t.Errorf("%d executions", count)
	}
	// The others go on without the one that came first.
	leave()
	release()
	for _, test := range []struct {
		body   string
		person *person
		n      string
	}{{same(), one, "1"}, {readAll(t, fromTwin), one, "1"}, {readAll(t, otherValue), one, "2"}, {readAll(t, otherPerson), other, "1"}} {
		r := parse(t, test.body)
		if r.failure() != nil || len(r.rows) != 1 || *r.rows[0][0] != test.person.email || *r.rows[0][1] != test.n {
			t.Errorf("%s with %s gets %q %v", test.person.email, test.n, texts(r.rows), r.last)
		}
	}
	// It has ended, so the next one runs again.
	if again := one.start(t.Context(), "POST", path, body("1")); execution(again) == execution(first) {
		t.Error("an earlier result was used")
	} else {
		readAll(t, again)
	}

	// The query stops once nobody waits for it any more, and nobody can join it then.
	hold()
	ctx, leave = context.WithCancel(t.Context())
	stopped := one.start(ctx, "POST", path, body("1"))
	one.waiting(ctx, path, body("1"))
	a.awaitActive(1)
	leave()
	a.awaitActive(0)
	next := one.start(t.Context(), "POST", path, body("1"))
	joined := one.waiting(t.Context(), path, body("1"))
	if execution(next) == execution(stopped) {
		t.Error("a query that was cancelled was joined")
	}
	// Cancelling it is for everyone who waits.
	one.send("POST", "/api/executions/"+execution(next)+"/cancel", nil).want(http.StatusNoContent)
	for _, body := range []string{readAll(t, next), joined()} {
		if r := parse(t, body); r.failure()["code"] != "query_canceled" {
			t.Errorf("a cancelled query ends with %v", r.last)
		}
	}
	release()

	// Whoever writes SQL gets every query that they ask for.
	hold()
	a.admin.start(t.Context(), "POST", "/api/connections/"+id+"/run", object{"sql": "SELECT pg_advisory_xact_lock_shared(4711)::text"})
	a.admin.start(t.Context(), "POST", "/api/connections/"+id+"/run", object{"sql": "SELECT pg_advisory_xact_lock_shared(4711)::text"})
	a.awaitActive(2)
	release()
}

// A client that stops reading must not take the time of another one that joined its query.
func TestSlowClientsDoNotHarmOthers(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection("statement_timeout_seconds", 5, "row_limit", 100_000, "byte_limit_megabytes", 100)
	a.admin.header = map[string]string{"Accept-Encoding": "identity"} // All of it would fit into the buffers if it was compressed.
	for name, test := range map[string]struct {
		sql        string
		rows       int
		executions int
	}{
		"rows":    {"SELECT n, repeat('x', 100) FROM generate_series(1, 900) n, (SELECT pg_advisory_xact_lock_shared(4712) OFFSET 0) l", 900, 1},
		"failure": {"SELECT 1 / (n - 600) FROM generate_series(1, 900) n, (SELECT pg_advisory_xact_lock_shared(4712) OFFSET 0) l", 599, 1},
		// More than the buffers between the server and a client that does not read. Each runs its own.
		"large": {"SELECT n, repeat('x', 1000) FROM generate_series(1, 50000) n, (SELECT pg_advisory_xact_lock_shared(4712) OFFSET 0) l", 50_000, 2},
	} {
		question := a.question(id, test.sql)
		path := "/api/questions/" + question + "/run"
		a.execData("SELECT pg_advisory_lock(4712)")
		ctx, leave := context.WithCancel(t.Context())
		a.admin.start(ctx, "POST", path, object{}) // Never read.
		reader := a.admin.waiting(t.Context(), path, object{})
		a.execData("SELECT pg_advisory_unlock(4712)")
		r := parse(t, reader())
		if len(r.rows) != test.rows || (r.failure() != nil) != (name == "failure") {
			t.Errorf("%s: %d rows and %v", name, len(r.rows), r.last)
		}
		if count := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions WHERE question_id = $1", question); count != test.executions {
			t.Errorf("%s: %d executions", name, count)
		}
		leave()
	}
}
