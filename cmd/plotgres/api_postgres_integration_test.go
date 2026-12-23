//go:build integration

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

func TestMaterializedViews(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	a.execData(`CREATE SCHEMA "Night jobs"; GRANT USAGE ON SCHEMA "Night jobs" TO ` + a.reader + `;
		CREATE MATERIALIZED VIEW "Night jobs"."Größe & Preis" AS SELECT id, price FROM items WITH NO DATA;
		CREATE MATERIALIZED VIEW hidden AS SELECT 1 AS n;
		GRANT SELECT ON "Night jobs"."Größe & Preis" TO ` + a.reader)
	id := a.connection()
	explorer, writer, viewer := a.person("Explorer", server.RoleEditor), a.person("Writer", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	a.grant(id, explorer, access.Explore)
	a.grant(id, writer, access.SQL)
	a.grant(id, viewer, access.View)
	of := func(p *person, schema, name string) answer {
		return p.send("GET", "/api/connections/"+id+"/materialized-view?"+url.Values{"schema": {schema}, "name": {name}}.Encode(), nil)
	}

	filled := of(writer, "public", "stock").want(http.StatusOK).decode()
	if filled["populated"] != true || filled["size_bytes"].(float64) < 8192 || !strings.Contains(filled["definition"].(string), "SELECT 7") || filled["analyzed_at"] != nil {
		t.Errorf("filled = %v", filled)
	}
	// Its definition is SQL, which someone who explores may not read.
	if got := of(explorer, "public", "stock").want(http.StatusOK).decode(); got["definition"] != nil || got["populated"] != true {
		t.Errorf("the explorer reads %v", got)
	}
	for _, name := range []string{"hidden", "items", "nothing", strings.Repeat("ß", 63)} {
		of(writer, "public", name).wantError(http.StatusNotFound, "not_found")
	}
	for _, name := range []string{"", "\xff"} {
		of(writer, "public", name).wantError(http.StatusUnprocessableEntity, "invalid_name")
	}

	const schema, name = "Night jobs", "Größe & Preis"
	if got := of(explorer, schema, name).want(http.StatusOK).decode(); got["populated"] != false {
		t.Errorf("empty = %v", got)
	}
	definition := object{"source": object{"alias": "v", "schema": schema, "table": name}, "columns": []object{{"aggregate": "count"}}}
	question := explorer.send("POST", "/api/questions", builtOn(id, definition)).want(http.StatusCreated).id()
	for who, p := range map[string]*person{"explorer": explorer, "viewer": viewer} {
		failure := p.runAt("/api/questions/"+question+"/run", object{}).failure()
		if failure == nil || failure["code"] != "view_not_filled" || len(failure) != 2 || strings.Contains(strings.ToLower(fmt.Sprint(failure["message"])), "view") {
			t.Errorf("the %s reads %v", who, failure)
		}
	}
	if failure := writer.runAt("/api/connections/"+id+"/run", object{"sql": `SELECT * FROM "Night jobs"."Größe & Preis"`}).failure(); failure["code"] != "view_not_filled" ||
		!strings.Contains(fmt.Sprint(failure["message"]), "REFRESH MATERIALIZED VIEW") || !strings.Contains(fmt.Sprint(failure["detail"]), "Größe") {
		t.Errorf("SQL: %v", failure)
	}
	a.execData(`REFRESH MATERIALIZED VIEW "Night jobs"."Größe & Preis"`)
	if got := rowsOf(viewer.runAt("/api/questions/"+question+"/run", object{})); got != "12" {
		t.Errorf("after the refresh: %s", got)
	}
}

// TestPostgresQuestion saves a question with everything that only PostgreSQL makes easy, and
// compares it with SQL written by hand.
func TestPostgresQuestion(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData(`CREATE TABLE "Log" (at timestamptz, tags text[], body jsonb);
		INSERT INTO "Log" VALUES ('2026-01-05', '{a,b}', '{"cost": "3.5", "on": "2026-01-01"}'), ('2026-01-06', '{a}', '{"cost": "n/a", "on": "2026-02-30"}'),
			('2026-04-01', '{b}', '{"cost": 2, "on": "2026-03-01T10:00:00Z"}'), ('2026-04-02', '{}', '{"cost": 100}');
		GRANT SELECT ON "Log" TO ` + a.reader)
	id := a.connection()
	cost := func(changes ...any) object {
		return column("l", "body", append([]any{"json_path", []string{"cost"}, "json_type", "number", "json_lenient", true}, changes...)...)
	}
	definition := object{
		"source": object{"alias": "l", "schema": "public", "table": "Log"},
		"columns": []object{
			column("l", "at", "time_bucket", "month"), column("l", "tags", "each_element", true),
			cost("aggregate", "sum"), cost("aggregate", "sum", "window_function", "change_percent"),
			{"aggregate": "count", "window_function": "percent_of_period"}, {"aggregate": "count", "window_function": "rank"},
		},
		"filters":      []object{cost("operator", "not_equals", "operands", []string{"77"})},
		"sorts":        []object{{"column": 0}, {"column": 1}},
		"fill_periods": true,
	}
	created := a.admin.send("POST", "/api/questions", builtOn(id, definition)).want(http.StatusCreated)
	encoded, err := json.Marshal(definition)
	if err != nil {
		t.Fatal(err)
	}
	if sent := (answer{t: t, body: string(encoded)}).decode(); fmt.Sprint(created.decode()["definition"]) != fmt.Sprint(sent) {
		t.Errorf("definition = %v\nwant %v", created.decode()["definition"], sent)
	}
	const byHand = `
		WITH costs(month, tag, cost, n) AS (VALUES
			(timestamptz '2026-01-01', 'a', 3.5, 2), ('2026-01-01', 'b', 3.5, 1), ('2026-02-01', 'a', 0, 0), ('2026-02-01', 'b', 0, 0),
			('2026-03-01', 'a', 0, 0), ('2026-03-01', 'b', 0, 0), ('2026-04-01', 'a', 0, 0), ('2026-04-01', 'b', 2, 1))
		SELECT month, tag, cost, CASE WHEN month = '2026-02-01' THEN -100 END, round(100.0 * n / nullif(sum(n) OVER (PARTITION BY month), 0), 3), rank() OVER (PARTITION BY month ORDER BY n DESC)
		FROM costs ORDER BY 1, 2`
	rounded := func(r result) string {
		return strings.NewReplacer("-100.0000000000000000", "-100", "66.6666666666666667", "66.667", "33.3333333333333333", "33.333", "100.0000000000000000", "100.000",
			"|0.00000000000000000000|", "|0.000|").Replace(rowsOf(r))
	}
	want := rowsOf(a.admin.run(id, byHand))
	path := "/api/questions/" + created.id()
	if got := rounded(a.admin.runAt(path+"/run", object{})); got != want {
		t.Errorf("built:\n%s\nwant\n%s", got, want)
	}
	// It can become a SQL question with the same answer.
	compiled := a.admin.send("POST", "/api/connections/"+id+"/builder/compile", object{"definition": definition}).want(http.StatusOK).decode()
	if got := rounded(a.admin.run(id, compiled["sql"].(string))); got != want {
		t.Errorf("as SQL:\n%s\nwant\n%s", got, want)
	}
	// What is not said is as it was: a value that does not fit fails, and nothing is added.
	strict := object{"source": definition["source"], "columns": []object{column("l", "body", "json_path", []string{"cost"}, "json_type", "number", "aggregate", "sum")}}
	a.admin.send("PUT", path, builtOn(id, strict, "version", 1)).want(http.StatusOK)
	if failure := a.admin.runAt(path+"/run", object{}).failure(); failure == nil || failure["sqlstate"] != "22P02" {
		t.Errorf("strict = %v", failure)
	}
}

// TestLongGapsAreTold has a wrong date, over which no periods are added. Everybody who gets the
// result is told, also from a stored one, and nobody sees the column that says it.
func TestLongGapsAreTold(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.allowLinks()
	a.execData(`CREATE TABLE visits (day date); INSERT INTO visits VALUES ('2026-01-05'), ('2026-03-01'), ('9999-12-31'); GRANT SELECT ON visits TO ` + a.reader)
	id := a.connection()
	definition := object{"source": object{"alias": "v", "schema": "public", "table": "visits"}, "fill_periods": true,
		"columns": []object{column("v", "day", "time_bucket", "month"), {"aggregate": "count", "label": "has_gaps"}, {"aggregate": "count", "window_function": "change"}},
		"sorts":   []object{{"column": 0}}}
	question := a.admin.send("POST", "/api/questions", builtOn(id, definition)).want(http.StatusCreated).id()
	const rows = "2026-01-01|1|NULL\n2026-02-01|0|-1\n2026-03-01|1|1\n9999-12-01|1|NULL"
	check := func(name string, r result, gaps any) {
		t.Helper()
		if len(r.columns) != 3 || rowsOf(r) != rows || r.last["has_gaps"] != gaps || r.last["truncated"] != false {
			t.Errorf("%s: %v\n%s\n%v", name, r.columns, rowsOf(r), r.last)
		}
	}
	check("not saved", a.admin.runAt("/api/connections/"+id+"/builder/run", object{"definition": definition}), true)
	a.admin.schedule(question, daily)
	check("first", a.admin.see(question), true)
	stored := a.admin.see(question)
	if stored.source["stored"] == nil {
		t.Error("the result is not stored")
	}
	check("stored", stored, true)
	if file := a.admin.send("POST", "/api/questions/"+question+"/export", object{}).want(http.StatusOK).body; strings.Contains(file, ",t") || strings.Count(file, "\r\n") != 5 {
		t.Errorf("export = %q", file)
	}
	link, _ := a.admin.share(a.dashboard(cardFor(question))["id"].(string), object{})
	if got := link.only().want(http.StatusOK).body; !strings.HasSuffix(got, `{"row_count":4,"truncated":false,"has_gaps":true}`+"\n") || strings.Contains(got, `"t"`) {
		t.Errorf("a visitor gets %s", got)
	}
	compiled := a.admin.send("POST", "/api/connections/"+id+"/builder/compile", object{"definition": definition}).want(http.StatusOK).decode()
	check("as SQL", a.admin.run(id, compiled["sql"].(string)), nil)
	a.execData("DELETE FROM visits WHERE day > '2027-01-01'")
	if r := a.admin.runAt("/api/questions/"+question+"/run", object{}); r.last["has_gaps"] != nil || len(r.rows) != 3 {
		t.Errorf("without the wrong date: %v %v", rowsOf(r), r.last)
	}
}
