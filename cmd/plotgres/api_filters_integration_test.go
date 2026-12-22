//go:build integration

package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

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
	if got := fmt.Sprint(shown.decode()["filters"]); got != fmt.Sprint([]object{
		filter("since", "date", "label", "From", "locked", false), filter("city", "text", "default_value", "Oslo", "locked", false), filter("empty", "text", "locked", false),
	}) {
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
	changed := editor.send("PUT", path, object{"name": "Sales", "version": 2, "filters": []object{filter("empty", "text"), filter("since", "date")},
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
	question := a.question(a.connection(), "SELECT {{city}}::text, {{since}}::date", "parameters", []object{parameter("city", "text"), parameter("since", "date")})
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
	version := 1
	for _, change := range [][]any{
		{"sql", "SELECT 'all'", "parameters", []object{}},
		{"sql", "SELECT coalesce({{city}}::text, 'all')", "parameters", []object{parameter("city", "integer")}},
	} {
		a.admin.send("PUT", "/api/questions/"+question, questionOn(id, "", append(change, "version", version)...)).want(http.StatusOK)
		// Without a value nothing is wrong. With one, the rows would not be filtered.
		if got := a.admin.rowOf(run, object{}); got != "all" {
			t.Errorf("without a value: %q", got)
		}
		a.admin.send("POST", run, object{"filters": object{"city": "7"}}).wantError(http.StatusUnprocessableEntity, "filter_outdated")
		// It does not keep anybody from saving something else.
		a.admin.send("PUT", path, object{"name": "D", "version": version, "filters": []object{filter("city", "text", "label", "City")},
			"cards": []object{with(keep(card), "mappings", feeds("city", "city"))}}).want(http.StatusOK)
		version++
	}
	// Once the type of the filter changes, everything has to fit again.
	a.admin.send("PUT", path, object{"name": "D", "version": version, "filters": []object{filter("city", "date")}, "cards": []object{keep(card)}}).
		wantError(http.StatusUnprocessableEntity, "invalid_filter")
	a.admin.send("PUT", path, object{"name": "D", "version": version, "filters": []object{filter("city", "integer")}, "cards": []object{keep(card)}}).want(http.StatusOK)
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
	both, visible := filter("both", "text", "locked", true), filter("open", "text", "locked", false)
	if strings.Contains(strings.ToLower(got.body), "secret") || fmt.Sprint(got.decode()["filters"]) != fmt.Sprint([]object{both, visible}) {
		t.Errorf("the editor sees %s", got.body)
	}
	if _, ok := cardsOf(got.decode())[1]["mappings"]; ok {
		t.Errorf("the editor sees the mappings of a hidden card: %s", got.body)
	}
	editor.send("POST", runPath(dashboard, cards[1]), object{"filters": object{"nothing": "x"}}).wantError(http.StatusNotFound, "not_found")
	editor.send("POST", runPath(dashboard, cards[0]), object{"filters": object{"secret": "x"}}).wantError(http.StatusUnprocessableEntity, "unknown_filter")

	put := func(filters []object, first, second object) answer {
		return editor.send("PUT", path, object{"name": "D", "version": 1, "filters": filters, "cards": []object{first, second}})
	}
	first, second := keep(cards[0]), keep(cards[1])
	rest := []object{filter("both", "text"), filter("open", "text")}
	for name, refused := range map[string]answer{
		"removed":         put(rest[1:], first, second),
		"changed":         put([]object{filter("both", "text", "label", "Other"), rest[1]}, first, second),
		"mapping removed": put(rest, with(first, "mappings", feeds("q", "open")), second),
		"mapping added":   put(rest, with(first, "mappings", feeds("p", "both", "q", "both")), second),
	} {
		if refused.status != http.StatusForbidden || !strings.Contains(refused.body, "filter_locked") {
			t.Errorf("%s: %d %s", name, refused.status, refused.body)
		}
	}
	put(append(rest, filter("secret", "text")), first, second).wantError(http.StatusUnprocessableEntity, "invalid_filter")
	put(rest, with(first, "mappings", feeds("p", "both", "q", "secret")), second).wantError(http.StatusUnprocessableEntity, "invalid_filter")

	// Everything else can change, and what is hidden stays.
	put([]object{filter("new", "text"), filter("open", "text", "label", "Open"), rest[0]}, with(first, "mappings", feeds("p", "both", "q", "new")),
		// Ignored, because the question can have been visible when they began to edit.
		with(second, "mappings", feeds())).want(http.StatusOK)
	after := a.admin.send("GET", path, nil).want(http.StatusOK).decode()
	names := []any{}
	for _, f := range after["filters"].([]any) {
		names = append(names, f.(object)["name"])
	}
	if fmt.Sprint(names) != "[secret new open both]" || fmt.Sprint(cardsOf(after)[1]["mappings"]) != fmt.Sprint(feeds("p", "both", "q", "secret")) {
		t.Errorf("afterwards: %v", after)
	}
	// Without the card that they see, the locked filter becomes a secret, and stays.
	shared := rest[0]
	gone := editor.send("PUT", path, object{"name": "D", "version": 2, "filters": []object{shared}, "cards": []object{second}}).want(http.StatusOK).decode()
	if len(gone["filters"].([]any)) != 0 || len(a.admin.send("GET", path, nil).decode()["filters"].([]any)) != 2 {
		t.Errorf("without the visible card: %v", gone)
	}
	// With the card, the reason to lock its filters goes too.
	editor.send("PUT", path, object{"name": "D", "version": 3, "filters": []object{}, "cards": []object{}}).want(http.StatusOK)
	if count := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.dashboard_filters"); count != 0 {
		t.Errorf("%d filters are left", count)
	}
}

// A secret must not come out because the card that it was about is gone.
func TestSecretFiltersStaySecret(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	editor := a.person("Editor", server.RoleEditor)
	create := func() (path, question string, card object) {
		question = a.question(id, "SELECT {{p}}::text", "parameters", []object{parameter("p", "text")})
		dashboard := a.admin.send("POST", "/api/dashboards", object{"name": "D", "filters": []object{filter("f", "text", "label", "Secret")},
			"cards": []object{with(cardFor(question), "mappings", feeds("p", "f"))}}).want(http.StatusCreated).decode()
		return "/api/dashboards/" + dashboard["id"].(string), question, cardsOf(dashboard)[0]
	}
	path, _, _ := create()
	if got := editor.send("PUT", path, object{"name": "D", "version": 1, "cards": []object{}}).want(http.StatusOK); strings.Contains(got.body, "Secret") {
		t.Errorf("after the card was removed: %s", got.body)
	}
	path, question, card := create()
	a.admin.send("DELETE", "/api/questions/"+question, nil).want(http.StatusNoContent)
	if got := editor.send("GET", path, nil).want(http.StatusOK); strings.Contains(got.body, "Secret") {
		t.Errorf("after the question was deleted: %s", got.body)
	}
	// Someone who had it open can still save, and the name is free.
	a.admin.send("PUT", path, object{"name": "D", "version": 1, "filters": []object{filter("f", "date")},
		"cards": []object{with(keep(card), "title", "", "mappings", feeds("p", "f"))}}).want(http.StatusOK)
}

// The same query of the same person runs once while it waits for its first row.
func TestIdenticalQueriesRunOnce(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection("expose_user_identity", true, "default_access", "view")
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
	count := func() int { return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions") }

	hold()
	ctx, leave := context.WithCancel(t.Context())
	first := one.start(ctx, "POST", path, body("1"))
	same := one.start(t.Context(), "POST", path, body("1"))
	fromTwin := one.start(t.Context(), "POST", "/api/questions/"+twin+"/run", body("1"))
	otherValue := one.start(t.Context(), "POST", path, body("2"))
	otherPerson := other.start(t.Context(), "POST", path, body("1"))
	if execution(first) != execution(same) || execution(first) != execution(fromTwin) {
		t.Error("the same query runs more than once")
	}
	if execution(first) == execution(otherValue) || execution(first) == execution(otherPerson) || count() != 3 {
		t.Errorf("different queries run together: %d executions", count())
	}
	// The others go on without the one that came first.
	a.awaitActive(3)
	leave()
	release()
	for _, test := range []struct {
		response incoming
		person   *person
		n        string
	}{{same, one, "1"}, {fromTwin, one, "1"}, {otherValue, one, "2"}, {otherPerson, other, "1"}} {
		r := parse(t, readAll(t, test.response))
		if r.failure() != nil || len(r.rows) != 1 || *r.rows[0][0] != test.person.email || *r.rows[0][1] != test.n {
			t.Errorf("%s with %s gets %q %v", test.person.email, test.n, texts(r.rows), r.last)
		}
	}
	// It has ended, so the next one runs again.
	if again := one.start(t.Context(), "POST", path, body("1")); execution(again) == execution(same) {
		t.Error("an earlier result was used")
	} else {
		readAll(t, again)
	}

	// The query stops once nobody waits for it any more, and nobody can join it then.
	hold()
	ctx, leave = context.WithCancel(t.Context())
	stopped := one.start(ctx, "POST", path, body("1"))
	one.start(ctx, "POST", path, body("1"))
	a.awaitActive(1)
	leave()
	a.awaitActive(0)
	next := one.start(t.Context(), "POST", path, body("1"))
	joined := one.start(t.Context(), "POST", path, body("1"))
	if execution(next) == execution(stopped) {
		t.Error("a query that was cancelled was joined")
	}
	// Cancelling it is for everyone who waits.
	one.send("POST", "/api/executions/"+execution(next)+"/cancel", nil).want(http.StatusNoContent)
	for _, response := range []incoming{next, joined} {
		if r := parse(t, readAll(t, response)); r.failure()["code"] != "query_canceled" {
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

// A query that fails, or has many rows, gives the same to everyone who joined it.
func TestJoinedQueriesEndAlike(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	for name, sql := range map[string]string{
		"rows":    "SELECT n, repeat('x', 100) FROM generate_series(1, 900) n, (SELECT pg_advisory_xact_lock_shared(4712) OFFSET 0) l",
		"failure": "SELECT 1 / (n - 600) FROM generate_series(1, 900) n, (SELECT pg_advisory_xact_lock_shared(4712) OFFSET 0) l",
	} {
		question := a.question(id, sql)
		a.execData("SELECT pg_advisory_lock(4712)")
		responses := []incoming{}
		for range 4 {
			responses = append(responses, a.admin.start(t.Context(), "POST", "/api/questions/"+question+"/run", object{}))
		}
		a.awaitActive(1)
		a.execData("SELECT pg_advisory_unlock(4712)")
		bodies := make([]string, len(responses))
		done := make(chan struct{})
		for i := range responses {
			go func() {
				defer func() { done <- struct{}{} }()
				bodies[i] = readAll(t, responses[i])
			}()
		}
		for range responses {
			<-done
		}
		for i, body := range bodies {
			if body != bodies[0] {
				t.Errorf("%s: reader %d got something else", name, i)
			}
		}
		if r := parse(t, bodies[0]); len(r.rows) < 500 || (r.failure() != nil) != (name == "failure") {
			t.Errorf("%s: %d rows and %v", name, len(r.rows), r.last)
		}
	}
}
