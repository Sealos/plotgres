//go:build integration

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

// createItems makes the tables that built questions ask in these tests.
func (a *api) createItems() {
	a.t.Helper()
	a.execData(`
		CREATE TYPE state AS ENUM ('new', 'sold');
		CREATE TABLE makers (id int PRIMARY KEY, name text NOT NULL);
		CREATE TABLE items (id int PRIMARY KEY, maker_id int NOT NULL REFERENCES makers, state state NOT NULL, price numeric(10,2) NOT NULL,
			made_at timestamptz NOT NULL, details jsonb NOT NULL);
		CREATE TABLE parts (item_id int NOT NULL REFERENCES items, name text NOT NULL);
		CREATE MATERIALIZED VIEW stock AS SELECT 7 AS pieces;
		INSERT INTO makers VALUES (1, 'Ada'), (2, 'Bob');
		INSERT INTO items SELECT n, 1 + n % 2, CASE WHEN n % 3 = 0 THEN 'sold' ELSE 'new' END::state, n * 1.5,
			timestamptz '2026-01-15 12:00Z' + n * interval '10 days', jsonb_build_object('size', jsonb_build_object('width', n))
			FROM generate_series(1, 12) n;
		INSERT INTO parts SELECT id, part FROM items, unnest(ARRAY['a', 'b']) part;
		GRANT SELECT ON makers, items, parts, stock TO ` + a.reader)
}

var (
	items      = object{"alias": "items", "schema": "public", "table": "items"}
	countItems = object{"source": items, "columns": []object{{"aggregate": "count"}}}
)

func builtOn(connection string, definition object, changes ...any) object {
	return with(object{"connection_id": connection, "name": "Built", "description": "", "kind": "builder", "definition": definition,
		"parameters": []object{}, "visualization": object{"type": "table"}}, changes...)
}

func column(alias, name string, changes ...any) object {
	return with(object{"alias": alias, "column": name}, changes...)
}

// salesByMaker uses everything that a definition can have.
var salesByMaker = object{
	"source": items,
	"joins": []object{{"type": "inner", "left_alias": "items", "alias": "makers", "schema": "public", "table": "makers",
		"left_columns": []string{"maker_id"}, "right_columns": []string{"id"}}},
	"columns": []object{
		column("items", "made_at", "time_bucket", "month"),
		column("makers", "name", "label", "Maker"),
		{"aggregate": "count", "window_function": "running_total"},
		column("items", "price", "aggregate", "sum", "label", "Sales"),
		column("items", "details", "json_path", []string{"size", "width"}, "json_type", "number", "aggregate", "maximum"),
	},
	"filters": []object{
		column("items", "state", "operator", "in", "operands", []string{"new", "sold"}),
		column("items", "made_at", "operator", "greater_or_equal", "parameter", "since"),
		column("items", "details", "json_path", []string{"size", "width"}, "json_type", "number", "operator", "between", "operands", []string{"2", "11"}),
		column("makers", "name", "operator", "is_not_empty"),
	},
	"sorts":     []object{{"column": 0}, {"column": 3, "descending": true}},
	"row_limit": 100,
}

const salesByMakerSQL = `
	SELECT date_trunc('month', i.made_at), m.name, sum(count(*)) OVER (PARTITION BY m.name ORDER BY date_trunc('month', i.made_at)),
		sum(i.price), max((i.details #>> '{size,width}')::numeric)
	FROM items i JOIN makers m ON m.id = i.maker_id
	WHERE i.made_at >= $since AND (i.details #>> '{size,width}')::numeric BETWEEN 2 AND 11
	GROUP BY 1, 2 ORDER BY 1, 4 DESC LIMIT 100`

var since = object{"name": "since", "label": "Since", "type": "date", "default_value": "2026-02-10", "required": false}

func rowsOf(r result) string {
	var rows []string
	for _, row := range r.rows {
		var values []string
		for _, value := range row {
			if value == nil {
				values = append(values, "NULL")
			} else {
				values = append(values, *value)
			}
		}
		rows = append(rows, strings.Join(values, "|"))
	}
	return strings.Join(rows, "\n")
}

func (p *person) runAt(path string, body object) result {
	p.a.t.Helper()
	return parse(p.a.t, p.send("POST", path, body).want(http.StatusOK).body)
}

func TestBuiltQuestion(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	author, viewer := a.person("Author", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	a.grant(id, author, access.Explore)
	a.grant(id, viewer, access.View)

	created := author.send("POST", "/api/questions", builtOn(id, salesByMaker, "parameters", []object{since})).want(http.StatusCreated).decode()
	path := "/api/questions/" + created["id"].(string)
	got := author.send("GET", path, nil).want(http.StatusOK).decode()
	if fmt.Sprint(got) != fmt.Sprint(created) || got["access"] != "explore" || got["kind"] != "builder" || got["sql"] != nil {
		t.Errorf("read %v, created %v", got, created)
	}
	// What was stored is what was sent, apart from what is empty.
	encoded, err := json.Marshal(salesByMaker)
	if err != nil {
		t.Fatal(err)
	}
	if sent := (answer{t: t, body: string(encoded)}).decode(); fmt.Sprint(got["definition"]) != fmt.Sprint(sent) {
		t.Errorf("definition = %v\nwant %v", got["definition"], sent)
	}

	want := func(day string) string {
		return rowsOf(a.admin.run(id, strings.ReplaceAll(salesByMakerSQL, "$since", "'"+day+"'")))
	}
	if want("2026-02-10") == want("2026-04-01") || want("2026-04-01") == "" {
		t.Fatal("the hand-written SQL does not tell the values apart")
	}
	for name, run := range map[string]func(values object) result{
		"question": func(values object) result { return viewer.runAt(path+"/run", object{"values": values}) },
		"unsaved": func(values object) result {
			return author.runAt("/api/connections/"+id+"/builder/run", object{"definition": salesByMaker, "parameters": []object{since}, "values": values})
		},
	} {
		for day, values := range map[string]object{"2026-02-10": {}, "2026-04-01": {"since": "2026-04-01"}, "2000-01-01": {"since": nil}} {
			if r := run(values); r.failure() != nil || rowsOf(r) != want(day) {
				t.Errorf("%s with %v:\n%s\nwant\n%s\n%v", name, values, rowsOf(r), want(day), r.last)
			} else if first := r.columns[0]; first["name"] != "made_at_month" || first["title"] != "Month of made at" || first["period"] != "month" || r.columns[3]["title"] != nil || r.zone != "UTC" {
				t.Errorf("%s: the columns are %v in %q", name, r.columns, r.zone)
			}
		}
	}
	card := a.dashboard(cardFor(created["id"].(string)))
	r := viewer.runAt("/api/dashboards/"+card["id"].(string)+"/cards/"+cardsOf(card)[0]["id"].(string)+"/run", object{})
	if rowsOf(r) != want("2026-02-10") || r.source["question_version"] != 1.0 {
		t.Errorf("card: %v %s", r.source, rowsOf(r))
	}
	csv := viewer.send("POST", path+"/export", object{}).want(http.StatusOK)
	if !strings.HasPrefix(csv.body, "made_at_month,Maker,count_running_total,Sales,maximum_width\r\n") {
		t.Errorf("export = %s", csv.body)
	}

	// Viewers learn nothing about how it is made, also from the history.
	for _, shown := range []answer{viewer.send("GET", path, nil), viewer.send("GET", "/api/executions", nil), viewer.send("GET", "/api/dashboards/"+card["id"].(string), nil)} {
		if strings.Contains(shown.want(http.StatusOK).body, "maker_id") || strings.Contains(shown.body, "definition") {
			t.Errorf("the viewer sees %s", shown.body)
		}
	}
	entry := author.history("/api/executions")[0]
	if entry["kind"] != "builder" || !strings.Contains(fmt.Sprint(entry["sql"]), "{{since}}") {
		t.Errorf("history = %v", entry)
	}

	updated := author.send("PUT", path, builtOn(id, countItems, "version", 1)).want(http.StatusOK).decode()
	if updated["version"] != 2.0 || len(updated["definition"].(object)["columns"].([]any)) != 1 || updated["definition"].(object)["joins"] != nil {
		t.Errorf("updated = %v", updated)
	}
	author.send("PUT", path, builtOn(id, countItems, "version", 1)).wantError(http.StatusConflict, "version_conflict")
	// It never becomes another kind, and nothing of it stays.
	a.admin.send("PUT", path, questionOn(id, "SELECT 1", "version", 2)).wantError(http.StatusUnprocessableEntity, "invalid_kind")
	author.destroy("question", strings.TrimPrefix(path, "/api/questions/"))
	if left := scan[int](t, a.metadata, `SELECT (SELECT count(*) FROM plotgres.builder_sources) + (SELECT count(*) FROM plotgres.builder_columns)
		+ (SELECT count(*) FROM plotgres.builder_filters) + (SELECT count(*) FROM plotgres.builder_filter_operands)`); left != 0 {
		t.Errorf("%d rows are left", left)
	}
}

// With parameters and filters that use them, everything is removed in one statement.
func TestDeleteBuiltQuestionWithParameters(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	question := a.admin.send("POST", "/api/questions", builtOn(id, salesByMaker, "parameters", []object{since})).want(http.StatusCreated).id()
	a.admin.send("PUT", "/api/questions/"+question, builtOn(id, salesByMaker, "parameters", []object{with(since, "label", "From")}, "version", 1)).want(http.StatusOK)
	a.admin.destroy("question", question)
}

func TestCompile(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	editor := a.person("Editor", server.RoleEditor)
	a.grant(id, editor, access.Explore)
	compile := func(definition object, changes ...any) object {
		return editor.send("POST", "/api/connections/"+id+"/builder/compile", with(object{"definition": definition}, changes...)).want(http.StatusOK).decode()
	}

	got := compile(salesByMaker, "parameters", []object{since})
	if fmt.Sprint(got["columns"]) != "[made_at_month Maker count_running_total Sales maximum_width]" || len(got["problems"].([]any)) != 0 {
		t.Errorf("compiled = %v", got)
	}
	// The SQL question that it can become has the same result.
	sql := a.admin.send("POST", "/api/connections/"+id+"/run", object{"sql": got["sql"], "parameters": []object{since}}).want(http.StatusOK)
	built := editor.runAt("/api/connections/"+id+"/builder/run", object{"definition": salesByMaker, "parameters": []object{since}})
	if rows := rowsOf(parse(t, sql.body)); rows == "" || rows != rowsOf(built) {
		t.Errorf("as SQL:\n%s\nbuilt:\n%s", rows, rowsOf(built))
	}

	parts := object{"type": "left", "left_alias": "items", "alias": "parts", "schema": "public", "table": "parts",
		"left_columns": []string{"id"}, "right_columns": []string{"item_id"}}
	got = compile(with(countItems, "joins", []object{parts}))
	if warnings := got["warnings"].([]any); len(warnings) != 1 || warnings[0].(object)["part"] != "columns[0]" {
		t.Errorf("a join that repeats rows: %v", got)
	}

	// Known also while something else is wrong.
	repeating := editor.send("POST", "/api/connections/"+id+"/builder/choices", object{"definition": with(countItems, "joins", []object{parts}, "columns", []object{})})
	if joins := repeating.want(http.StatusOK).decode()["multiplying_joins"]; fmt.Sprint(joins) != "[0]" {
		t.Errorf("multiplying joins = %v", joins)
	}

	got = compile(with(countItems, "filters", []object{column("items", "price", "operator", "less", "operands", []string{"many"}), column("items", "colour", "operator", "is_empty")}))
	problems := fmt.Sprint(got["problems"])
	if got["sql"] != nil || !strings.Contains(problems, "filters[0].operands[0]") || !strings.Contains(problems, "The value must be a number") ||
		!strings.Contains(problems, `The column "items.colour" does not exist`) {
		t.Errorf("problems = %v", got)
	}
	for _, body := range []object{{}, {"definition": with(countItems, "parameters", []object{{"name": "a", "type": "text"}})},
		{"definition": with(countItems, "columns", make([]object, 51))}} {
		editor.send("POST", "/api/connections/"+id+"/builder/compile", body).wantError(http.StatusUnprocessableEntity, "invalid_definition")
	}

	choices := editor.send("POST", "/api/connections/"+id+"/builder/choices", object{"definition": countItems}).want(http.StatusOK)
	joins := fmt.Sprint(choices.decode()["joins"])
	if !strings.Contains(joins, "makers") || !strings.Contains(joins, "parts") || len(choices.decode()["types"].(object)) != 5 {
		t.Errorf("choices = %s", choices.body)
	}
	keys := editor.send("POST", "/api/connections/"+id+"/builder/json-keys", object{"schema": "public", "table": "items", "column": "details", "path": []string{"size"}}).want(http.StatusOK)
	if fmt.Sprint(keys.decode()["keys"]) != "[map[key:width read_as:number rows:12 types:[number] unfit:map[boolean:11 date:12 number:0 timestamp:12] values:12]]" {
		t.Errorf("keys = %s", keys.body)
	}
	for _, other := range []string{"price", "colour"} {
		editor.send("POST", "/api/connections/"+id+"/builder/json-keys", object{"schema": "public", "table": "items", "column": other}).wantError(http.StatusUnprocessableEntity, "no_json_keys")
	}
}

// A request with values that do not fit is refused before anything runs.
func TestBuiltQuestionRefusesValues(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	path := "/api/questions/" + a.admin.send("POST", "/api/questions", builtOn(a.connection(), salesByMaker, "parameters", []object{since})).want(http.StatusCreated).id() + "/run"
	for code, values := range map[string]object{
		"invalid_parameter_value": {"since": "x"}, "unknown_parameter": {"until": "2026-01-01"},
	} {
		a.admin.send("POST", path, object{"values": values}).wantError(http.StatusUnprocessableEntity, code)
	}
	// Neither is it saved with a default that no run could use.
	wide := with(countItems, "filters", []object{column("items", "id", "operator", "equals", "parameter", "n")})
	number := object{"name": "n", "label": "", "type": "number", "default_value": "1.5", "required": false}
	a.admin.send("POST", "/api/questions", builtOn(a.connection(), wide, "parameters", []object{number})).wantError(http.StatusUnprocessableEntity, "invalid_parameter_value")
	if entries := a.admin.history("/api/executions"); len(entries) != 0 {
		t.Errorf("history = %v", entries)
	}
}

// The schema in memory is older than the change, so only PostgreSQL notices it at first.
func TestChangedTables(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	editor, viewer := a.person("Editor", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	a.grant(id, editor, access.Explore)
	a.grant(id, viewer, access.View)
	path := "/api/questions/" + editor.send("POST", "/api/questions", builtOn(id, salesByMaker, "parameters", []object{since})).want(http.StatusCreated).id()
	before := rowsOf(viewer.runAt(path+"/run", object{}))

	message := func(p *person) string {
		got := p.send("POST", path+"/run", object{})
		if got.status == http.StatusOK {
			failure := parse(t, got.body).failure()
			if failure == nil || failure["code"] != "invalid_definition" {
				t.Fatalf("answer = %s", got.body)
			}
			return failure["message"].(string)
		}
		got.wantError(http.StatusUnprocessableEntity, "invalid_definition")
		return got.decode()["error"].(object)["message"].(string)
	}
	a.execData("ALTER TABLE items RENAME price TO amount")
	for range 2 { // First noticed by PostgreSQL, then known.
		if got := message(editor); !strings.Contains(got, "items.price") {
			t.Errorf("the editor reads %q", got)
		}
		if got := message(viewer); strings.Contains(got, "price") || !strings.Contains(got, "can repair it") {
			t.Errorf("the viewer reads %q", got)
		}
	}
	// It can still be opened, and the problem has a place.
	definition := editor.send("GET", path, nil).want(http.StatusOK).decode()["definition"].(object)
	compiled := editor.send("POST", "/api/connections/"+id+"/builder/compile", object{"definition": definition, "parameters": []object{since}}).want(http.StatusOK)
	if problems := compiled.decode()["problems"].([]any); len(problems) != 1 || problems[0].(object)["part"] != "columns[3].column" {
		t.Errorf("compiled = %s", compiled.body)
	}
	editor.send("PUT", path, builtOn(id, with(definition, "row_limit", 5), "parameters", []object{since}, "version", 1)).wantError(http.StatusUnprocessableEntity, "invalid_definition")
	// A new name needs nothing of the database.
	editor.send("PUT", path, builtOn(id, definition, "parameters", []object{since}, "version", 1, "name", "Renamed")).want(http.StatusOK)
	plain := "/api/questions/" + editor.send("POST", "/api/questions", builtOn(id, countItems)).want(http.StatusCreated).id()
	a.execData("ALTER TABLE items RENAME TO things")
	editor.send("POST", "/api/connections/"+id+"/schema/refresh", nil).want(http.StatusOK)
	renamed := builtOn(id, countItems, "version", 1, "name", "Renamed")
	delete(renamed, "parameters")
	editor.send("PUT", plain, renamed).want(http.StatusOK)
	a.execData("ALTER TABLE things RENAME TO items")
	editor.send("POST", "/api/connections/"+id+"/schema/refresh", nil).want(http.StatusOK)
	columns := slices.Clone(definition["columns"].([]any))
	columns[3] = with(columns[3].(object), "column", "amount")
	editor.send("PUT", path, builtOn(id, with(definition, "columns", columns), "parameters", []object{since}, "version", 2)).want(http.StatusOK)
	if after := rowsOf(viewer.runAt(path+"/run", object{})); after != before {
		t.Errorf("after the repair:\n%s\nwant\n%s", after, before)
	}

	// Another type still works, although PostgreSQL refuses the statement for the old one.
	count := builtOn(id, with(countItems, "filters", []object{column("items", "state", "operator", "equals", "operands", []string{"new"})}))
	question := "/api/questions/" + editor.send("POST", "/api/questions", count).want(http.StatusCreated).id() + "/run"
	a.execData("ALTER TABLE items DROP CONSTRAINT items_maker_id_fkey; DROP TABLE makers")
	a.execData("ALTER TABLE items ALTER state TYPE text")
	if got := rowsOf(viewer.runAt(question, object{})); got != "8" {
		t.Errorf("after the change of the type: %s", got)
	}
	if got := message(editor); !strings.Contains(got, `The table "public.makers"`) {
		t.Errorf("the editor reads %q", got)
	}
}

func TestProblemsNeedAccess(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	open, closed := a.connection(), a.connection()
	editor := a.person("Editor", server.RoleEditor)
	a.grant(open, editor, access.View)
	secret := with(countItems, "filters", []object{column("items", "secret", "operator", "is_empty")})
	// Whether a table or a column exists is not told to someone who may not explore.
	editor.send("POST", "/api/questions", builtOn(open, secret)).wantError(http.StatusForbidden, "forbidden")
	editor.send("POST", "/api/questions", builtOn(closed, secret)).wantError(http.StatusNotFound, "not_found")
	editor.send("POST", "/api/connections/"+open+"/builder/run", object{"definition": secret}).wantError(http.StatusForbidden, "forbidden")
}

func TestLargeDefinitions(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	operands := func(count int) []string {
		values := make([]string, count)
		for i := range values {
			values[i] = fmt.Sprint(i)
		}
		return values
	}
	ids := func(count int) object {
		return with(countItems, "filters", []object{column("items", "id", "operator", "in", "operands", operands(count))})
	}
	created := a.admin.send("POST", "/api/questions", builtOn(id, ids(1000))).want(http.StatusCreated)
	if got := rowsOf(a.admin.runAt("/api/questions/"+created.id()+"/run", object{})); got != "12" {
		t.Errorf("rows = %s", got)
	}
	long := strings.Repeat("a", 9_000)
	deep := column("items", "details", "json_path", []string{long}, "json_type", "text")
	for name, definition := range map[string]object{
		"operands": ids(1001), "paths": with(countItems, "columns", []object{deep, deep}),
		"joins": with(countItems, "joins", make([]object, 11)), "filters": with(countItems, "filters", make([]object, 51)),
		"sorts": with(countItems, "sorts", make([]object, 51)),
	} {
		got := a.admin.send("POST", "/api/connections/"+id+"/builder/run", object{"definition": definition})
		if got.status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %.200s", name, got.status, got.body)
		}
	}
	a.admin.send("POST", "/api/connections/"+id+"/builder/run", object{"definition": with(countItems, "filters", make([]object, 20_000))}).want(http.StatusRequestEntityTooLarge)
}

// Exports and deletions of built questions are in the audit log like those of others.
func TestBuiltQuestionsAreAudited(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	editor := a.person("Edda", server.RoleEditor)
	a.grant(id, editor, access.Explore)
	question := editor.send("POST", "/api/questions", builtOn(id, countItems, "name", "Items")).want(http.StatusCreated).id()
	editor.send("POST", "/api/connections/"+id+"/builder/export", object{"definition": countItems}).want(http.StatusOK)
	editor.send("POST", "/api/questions/"+question+"/export", object{}).want(http.StatusOK)
	editor.send("DELETE", "/api/questions/"+question, nil).want(http.StatusNoContent)
	var got []string
	for _, event := range a.admin.events("?user_id=" + editor.id) {
		if event["actor"].(object)["id"] == editor.id {
			got = append(got, describe(event))
		}
	}
	if want := "Edda question_archived question=Items @Shop, Edda result_exported question=Items @Shop, Edda result_exported connection=Shop"; strings.Join(got, ", ") != want {
		t.Errorf("events = %q\nwant %q", got, want)
	}
}

// Everything that the builder reads, it reads as the person who asks. A policy can show
// nothing without an identity, or everything.
func TestBuilderReadsWithTheIdentityOfThePerson(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	const identity = "current_setting('plotgres.user', true)"
	for table, policy := range map[string]string{
		"strict": "owner = " + identity,
		"open":   "coalesce(" + identity + ", '') IN ('', owner)",
		// Fails without an identity.
		"loud": "owner = current_setting('plotgres.user')",
		// The rest of the session is that of a query too.
		"zoned": "owner = " + identity + " AND current_setting('TimeZone') = 'Asia/Tokyo' AND current_setting('DateStyle') = 'ISO, YMD'",
	} {
		a.execData(fmt.Sprintf(`CREATE TABLE %[1]s (owner text, details jsonb); ALTER TABLE %[1]s ENABLE ROW LEVEL SECURITY;
			CREATE POLICY own ON %[1]s USING (%[2]s); GRANT SELECT ON %[1]s TO %[3]s`, table, policy, a.reader))
	}
	tables := []string{"strict", "open", "loud", "zoned"}
	exposed, hidden := a.connection("expose_user_identity", true, "time_zone", "Asia/Tokyo"), a.connection()
	var people []*person
	for _, name := range []string{"Ada", "Bob"} {
		p := a.person(name, server.RoleEditor)
		a.grant(exposed, p, access.Explore)
		a.grant(hidden, p, access.Explore)
		for _, table := range tables {
			a.execData(fmt.Sprintf(`INSERT INTO %[1]s VALUES ('%[2]s', '{"%[2]s": 1}')`, table, p.email))
		}
		people = append(people, p)
	}
	keysOf := func(p *person, connection, table string) string {
		return p.send("POST", "/api/connections/"+connection+"/builder/json-keys", object{"schema": "public", "table": table, "column": "details"}).want(http.StatusOK).body
	}
	for _, p := range slices.Concat(people, people) {
		for _, table := range tables {
			if got := keysOf(p, exposed, table); !strings.Contains(got, p.email) || strings.Count(got, "@") != 1 {
				t.Errorf("%s: %s gets the keys %s", table, p.email, got)
			}
			definition := object{"source": object{"alias": table, "schema": "public", "table": table}, "columns": []object{column(table, "owner")}}
			if got := rowsOf(p.runAt("/api/connections/"+exposed+"/builder/run", object{"definition": definition})); got != p.email {
				t.Errorf("%s: %s sees %q", table, p.email, got)
			}
			csv := p.send("POST", "/api/connections/"+exposed+"/builder/export", object{"definition": definition}).want(http.StatusOK).body
			if !strings.Contains(csv, p.email) || strings.Count(csv, "@") != 1 {
				t.Errorf("%s: %s exports %q", table, p.email, csv)
			}
		}
	}
	// Nothing of it stays where the connection does not tell who asks.
	if got := keysOf(people[0], hidden, "open"); strings.Count(got, "@") != 2 {
		t.Errorf("without an identity: %s", got)
	}
}

// A column can become one with a time while the schema in memory still says date. A day
// must then still be the whole day.
func TestDateThatBecameATimestamp(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	a.execData("CREATE TABLE visits (at date); INSERT INTO visits VALUES ('2026-01-30'), ('2026-01-31'), ('2026-02-01'); GRANT SELECT ON visits TO " + a.reader)
	question := builtOn(id, object{
		"source":  object{"alias": "visits", "schema": "public", "table": "visits"},
		"columns": []object{{"aggregate": "count"}},
		"filters": []object{column("visits", "at", "operator", "less_or_equal", "operands", []string{"2026-01-31"})},
	})
	run := "/api/questions/" + a.admin.send("POST", "/api/questions", question).want(http.StatusCreated).id() + "/run"
	if got := rowsOf(a.admin.runAt(run, object{})); got != "2" {
		t.Fatalf("as a date: %s", got)
	}
	a.execData("ALTER TABLE visits ALTER at TYPE timestamptz; UPDATE visits SET at = at + interval '10 hours'")
	if got := rowsOf(a.admin.runAt(run, object{})); got != "2" {
		t.Errorf("as a timestamp: %s", got)
	}
}

// It can also become a text. PostgreSQL then only notices when it reads a value that is no
// date, after the query started.
func TestDateThatBecameAText(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	a.execData("CREATE TABLE visits (id int, at date); INSERT INTO visits VALUES (1, '2026-01-30'), (2, '2026-01-31'); GRANT SELECT ON visits TO " + a.reader)
	// Each connection has its own schema in memory.
	other := a.connection()
	runOf := func(id string, definition object) string {
		return "/api/questions/" + a.admin.send("POST", "/api/questions", builtOn(id, definition)).want(http.StatusCreated).id() + "/run"
	}
	visits := object{"alias": "visits", "schema": "public", "table": "visits"}
	on := column("visits", "at", "operator", "equals", "operands", []string{"2026-01-31"})
	counted := runOf(other, object{"source": visits, "columns": []object{{"aggregate": "count"}}, "filters": []object{on}})
	listed := runOf(id, object{"source": visits, "columns": []object{column("visits", "id")}, "filters": []object{on}})
	a.execData("ALTER TABLE visits ALTER at TYPE text; INSERT INTO visits VALUES (3, 'TBD')")
	// This one already gave a row, so it fails. But the next one knows the new type.
	if got := a.admin.runAt(listed, object{}); got.failure() == nil || got.failure()["sqlstate"] != "22007" {
		t.Fatalf("with a part of the rows: %v", got)
	}
	if got := a.admin.runAt(listed, object{}); got.failure() != nil || rowsOf(got) != "2" {
		t.Errorf("afterwards: %v", got)
	}
	// Nothing was sent yet here, so nobody notices, also if several ask at the same time.
	const people = 6
	results := make(chan string)
	for range people {
		go func() { results <- a.admin.send("POST", counted, object{}).body }()
	}
	for range people {
		if got := <-results; !strings.Contains(got, `["1"]`) {
			t.Errorf("counted: %s", got)
		}
	}
	// That helped, so it is done again when it happens again.
	a.execData("ALTER TABLE visits ALTER at TYPE date USING CASE WHEN at <> 'TBD' THEN at::date END")
	a.admin.send("POST", "/api/connections/"+other+"/schema/refresh", nil).want(http.StatusOK)
	a.execData("ALTER TABLE visits ALTER at TYPE text; UPDATE visits SET at = 'TBD' WHERE at IS NULL")
	if got := rowsOf(a.admin.runAt(counted, object{})); got != "1" {
		t.Errorf("counted again: %s", got)
	}
}

// Several people can open the same dashboard just after the database changed.
func TestChangedTablesForSeveralAtOnce(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	question := builtOn(id, with(countItems, "filters", []object{column("items", "state", "operator", "equals", "operands", []string{"new"})}))
	run := "/api/questions/" + a.admin.send("POST", "/api/questions", question).want(http.StatusCreated).id() + "/run"
	a.execData("ALTER TABLE items ALTER state TYPE text")
	results := make(chan string)
	const people = 6
	for range people {
		go func() { results <- a.admin.send("POST", run, object{}).body }()
	}
	for range people {
		if got := <-results; !strings.Contains(got, `"8"`) {
			t.Errorf("answer = %s", got)
		}
	}
}
