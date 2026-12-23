//go:build integration

package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

// Programs give several values, periods and values of lists as people do, or hear why not.
func TestProgramsUseEveryKindOfValue(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	a.places()
	a.clockAt("2026-03-18T12:00:00Z")
	id := a.connection()
	owner := a.sql(id, "Owner")
	declared := []object{several("cities", "text", "default_values", []string{"Rome"}), periodOf("days", "default_value", "yesterday"),
		parameter("country", "text", "choices", fromColumn("country", "only", true))}
	const sql = "SELECT array_to_string({{cities}}::text[], '+') || ' ' || {{days.start}}::date || ' ' || {{days.end}}::date || coalesce(' ' || {{country}}, '') AS all"
	question := a.question(id, sql, "parameters", declared)
	run := "/api/v1/questions/" + question + "/run"
	board := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "cards": []object{with(cardFor(question), "mappings", feeds("cities", "cities", "days", "days", "country", "country"))},
		"filters": []object{with(filter("cities", "text"), "multiple", true), filter("days", "period"), with(filter("country", "text"), "choices", fromColumn("country", "only", true, "connection_id", id))}}).want(http.StatusCreated).decode()
	card := "/api/v1" + strings.TrimPrefix(runPath(board, cardsOf(board)[0]), "/api")

	for of, token := range map[string]*person{"a person": owner.issue("Program", allScopes...), "nobody": a.service("Service", "editor", allScopes, id, "sql")} {
		schemas := token.send("GET", "/api/v1/openapi.json", nil).want(200).decode()["components"].(object)["schemas"].(object)
		answers := func(path string, body object, want, days string) {
			t.Helper()
			got := token.send("POST", path, body).want(http.StatusOK)
			described := got.decode()
			if fmt.Sprint(described["rows"]) != "[["+want+"]]" || fmt.Sprint(described["periods"].(object)["days"]) != days {
				t.Errorf("%s with %v gets %s", of, body, got.body)
			}
			if problem := misfit(schemas, schemas["result"].(object), any(described), "answer"); problem != "" {
				t.Error(problem)
			}
		}
		const yesterday, january = "map[end:2026-03-18 start:2026-03-17]", "map[end:2026-02-01 start:2026-01-01]"
		all := object{"cities": []string{"Bonn", "a,b"}, "days": "2026-01-01..2026-01-31", "country": "IT"}
		answers(run, object{}, "Rome 2026-03-17 2026-03-18", yesterday)
		answers(run, object{"values": all}, "Bonn+a,b 2026-01-01 2026-02-01 IT", january)
		answers(run, object{"values": object{"cities": "Bonn", "country": nil}}, "Bonn 2026-03-17 2026-03-18", yesterday)
		answers(card, object{"filters": all}, "Bonn+a,b 2026-01-01 2026-02-01 IT", january)
		for path, field := range map[string]string{run: "values", card: "filters"} {
			token.send("POST", path, object{field: object{"country": "XX"}}).wantError(http.StatusUnprocessableEntity, "value_not_listed")
			token.send("POST", path, object{field: object{"country": []string{"IT", "DE"}}}).wantError(http.StatusUnprocessableEntity, "invalid_parameter_value")
			token.send("POST", path, object{field: object{"days": "last-week-or-so"}}).wantError(http.StatusUnprocessableEntity, "invalid_parameter_value")
		}
		answers("/api/v1/connections/"+id+"/run", object{"sql": strings.Replace(sql, "{{country}}", "''", 1), "values": object{"cities": []string{"Oslo"}},
			"parameters": []object{several("cities", "text"), periodOf("days", "default_value", "today")}}, "Oslo 2026-03-18 2026-03-19 ", "map[end:2026-03-19 start:2026-03-18]")

		// The same with the MCP server, which also says what a period meant.
		if got := token.tool("run_question", object{"id": question, "values": all}); got.failed || !strings.Contains(got.text, "Bonn+a,b 2026-01-01 2026-02-01 IT") || !strings.Contains(got.text, "The period days means these days here: 1 Jan 2026 to 31 Jan 2026.") {
			t.Errorf("a tool for %s says %s", of, got.text)
		}
		if got := token.tool("run_question", object{"id": question, "values": object{"country": "XX"}}); !got.failed || !strings.Contains(got.text, "is not in the list of country") {
			t.Errorf("a tool for %s says %s", of, got.text)
		}

		shown := token.send("GET", "/api/v1/questions/"+question, nil).want(200).decode()["parameters"].([]any)
		if got := fmt.Sprint(shown); !strings.Contains(got, "default_values:[Rome]") || !strings.Contains(got, "multiple:true") || !strings.Contains(got, "only_listed:true") || !strings.Contains(got, "type:period") {
			t.Errorf("the parameters are %s", got)
		}
	}
}

// A program cannot change lists, so what it changes does not remove them.
func TestAChangeByAProgramKeepsLists(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	a.places()
	id := a.connection()
	source := a.questionInPersonal(id)
	question := a.question(id, "SELECT {{city}}::text, {{country}}::text, {{hidden}}::text", "parameters", []object{
		parameter("city", "text", "choices", fromColumn("city", "only", true, "depends_on", on("country", "country"))), several("country", "text"),
		parameter("hidden", "text", "choices", object{"from": "question", "question_id": source}),
	})
	lists := func() string {
		return scan[string](t, a.metadata, `SELECT string_agg(parameter_name || ' ' || source || ' ' || only_listed || ' ' || coalesce(list_question_id::text, table_name), ', ' ORDER BY parameter_name)
			FROM plotgres.choice_lists WHERE question_id = $1`, question)
	}
	before := lists()
	token := a.sql(id, "Owner").issue("Program", allScopes...)
	path := "/api/v1/questions/" + question
	shown := token.send("GET", path, nil).want(200).decode()
	token.send("PATCH", path, object{"version": 1, "name": "Another"}).want(200)
	// What was read can be sent back.
	token.send("PATCH", path, object{"version": 2, "parameters": shown["parameters"]}).want(200)
	if now := lists(); now != before || strings.Count(now, ",") != 1 {
		t.Errorf("the lists were %s and are %s", before, now)
	}
	if got := scan[bool](t, a.metadata, "SELECT multiple FROM plotgres.question_parameters WHERE question_id = $1 AND name = 'country'", question); !got {
		t.Error("the parameter has only one value now")
	}
	// A list that does not fit any more is refused, and not dropped.
	changed := shown["parameters"].([]any)
	token.send("PATCH", path, object{"version": 3, "parameters": []any{with(changed[0].(object), "type", "period"), changed[1], changed[2]}}).wantError(http.StatusUnprocessableEntity, "invalid_choices")
	token.send("PATCH", path, object{"version": 3, "sql": "SELECT {{city}}::text", "parameters": []any{changed[0]}}).wantError(http.StatusUnprocessableEntity, "invalid_choices")
}

// questionInPersonal is one that only administrators and its owner see.
func (a *api) questionInPersonal(connection string) string {
	a.t.Helper()
	return a.admin.questionIn(library.Personal, connection)
}

// A list shows a program no more than its person, or its own grants, may read.
func TestStrictListsFollowTheAccessOfTokens(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	a.places()
	open, secret := a.connection("name", "Open", "default_access", "view"), a.connection("name", "Secret")
	source := a.question(secret, "SELECT city FROM places WHERE city IS NOT NULL")
	question := a.question(open, "SELECT {{city}}::text", "parameters", []object{parameter("city", "text", "choices", object{"from": "question", "question_id": source, "only": true})})
	run := "/api/v1/questions/" + question + "/run"
	values := object{"values": object{"city": "Rome"}}
	viewer := a.person("Viewer", server.RoleViewer)
	token, narrow, wide := viewer.issue("Program", "library:read"), a.service("Narrow", "viewer", []string{"library:read"}, open, "view"),
		a.service("Wide", "viewer", []string{"library:read"}, open, "view", secret, "view")
	for of, who := range map[string]*person{"a person": token, "a service": narrow} {
		if got := who.send("POST", run, values); got.status != http.StatusUnprocessableEntity || !strings.Contains(got.body, "choices_failed") || !strings.Contains(got.body, "only the default works for you") {
			t.Errorf("%s without the access gets %d %s", of, got.status, got.body)
		}
	}
	wide.send("POST", run, values).want(http.StatusOK)
	a.grant(secret, viewer, "view")
	token.send("POST", run, values).want(http.StatusOK)
	// What was read a moment ago is of no use once the access ended.
	a.grant(secret, viewer, "none")
	token.send("POST", run, values).wantError(http.StatusUnprocessableEntity, "choices_failed")
}
