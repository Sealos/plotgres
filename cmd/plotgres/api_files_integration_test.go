//go:build integration

package main

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

var fileScopes = []string{"library:read", "files:write", "admin:read", "admin:write"}

// command runs one of the commands for files as a person with a token, and returns what it prints.
func (p *person) command(args ...string) (string, error) {
	p.a.t.Helper()
	var output bytes.Buffer
	getenv := func(name string) string {
		return map[string]string{"PLOTGRES_URL": p.a.url, "PLOTGRES_TOKEN": p.token}[name]
	}
	var err error
	if args[0] == "export" {
		err = exportFiles(p.a.t.Context(), args[1:], getenv, &output)
	} else {
		err = applyFiles(p.a.t.Context(), args[1:], getenv, strings.NewReader("no\n"), &output)
	}
	return output.String(), err
}

func (p *person) must(args ...string) string {
	p.a.t.Helper()
	output, err := p.command(args...)
	if err != nil {
		p.a.t.Fatalf("%v: %v\n%s", args, err, output)
	}
	return output
}

// mustFail returns what a command prints that has to fail.
func (p *person) mustFail(args ...string) string {
	p.a.t.Helper()
	output, err := p.command(args...)
	if err == nil {
		p.a.t.Fatalf("%v succeeded:\n%s", args, output)
	}
	return output + err.Error()
}

func contentsOf(t *testing.T, directory string) map[string]string {
	t.Helper()
	found, err := readFiles(directory)
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]string{}
	for _, f := range found {
		all[f.Path] = f.Content
	}
	return all
}

func sameFiles(t *testing.T, what string, before, after map[string]string) {
	t.Helper()
	for path, content := range before {
		if after[path] != content {
			t.Errorf("%s: %s was\n%s\nand is\n%s", what, path, content, after[path])
		}
	}
	for path := range after {
		if _, ok := before[path]; !ok {
			t.Errorf("%s: %s is new:\n%s", what, path, after[path])
		}
	}
}

func put(t *testing.T, directory, path, content string) {
	t.Helper()
	at := filepath.Join(directory, path)
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// edit replaces a text in the file that has it.
func edit(t *testing.T, directory, old, next string) string {
	t.Helper()
	for path, content := range contentsOf(t, directory) {
		if strings.Contains(content, old) {
			put(t, directory, path, strings.Replace(content, old, next, 1))
			return path
		}
	}
	t.Fatalf("no file has %q", old)
	return ""
}

// everything makes one of each thing that files can have.
func everything(a *api) {
	t := a.t
	a.execData("CREATE TABLE orders (id int, customer int, country text, city text, total numeric, paid_at timestamptz); GRANT SELECT ON orders TO " + a.reader)
	send := func(path string, body object) object {
		t.Helper()
		return a.admin.send("POST", path, body).want(http.StatusCreated).decode()
	}
	ana := a.person("Ana", server.RoleEditor)
	a.person("Ben", server.RoleViewer)
	connection := a.connection("default_access", "view", "forbid_public_links", false, "first_weekday", "sunday")
	a.grant(connection, ana, access.SQL)
	team := send("/api/people-groups", object{"name": "Finance"})["id"].(string)
	a.admin.send("POST", "/api/people-groups/"+team+"/members", object{"user_ids": []string{ana.id}}).want(http.StatusNoContent)
	a.admin.send("PUT", "/api/people-groups/"+team+"/connections/"+connection, object{"access": "explore"}).want(http.StatusNoContent)
	folder := send("/api/folders", object{"name": "Finance"})["id"].(string)
	inside := send("/api/folders", object{"name": "Monthly: all", "parent_id": folder})["id"].(string)

	countries := a.question(connection, "SELECT DISTINCT country FROM orders", "name", "Countries", "folder_id", folder)
	target := send("/api/dashboards", object{"name": "One customer", "folder_id": folder, "cards": []object{with(cardFor(a.question(connection, "SELECT {{customer}}::int AS n", "name", "Customer", "folder_id", folder,
		"parameters", []object{parameter("customer", "integer", "label", "Customer")})), "mappings", []object{{"parameter": "customer", "filter": "customer"}})},
		"filters": []object{{"name": "customer", "label": "", "type": "integer", "default_value": nil}}})
	customer := target["filters"].([]any)[0].(object)["id"].(string)
	revenue := a.question(connection, "SELECT date_trunc('month', paid_at) AS month, country, sum(total) AS total, 1 AS customer\nFROM orders\nWHERE country = ANY ({{country}})  \n  AND paid_at >= {{period.start}} AND paid_at < {{period.end}} [[AND city = {{city}}]]\nGROUP BY 1, 2\n",
		"name", "Revenue \"by\" month", "description", "Two lines\nof text", "folder_id", inside, "tags", []string{"money", "a tag"},
		"parameters", []object{
			with(parameter("country", "text", "label", "Country", "choices", object{"from": "question", "question_id": countries, "only": true}), "multiple", true, "default_values", []string{"no", "it"}),
			parameter("period", "period", "default_value", "last-30-days"),
			parameter("city", "text", "default_value", "", "choices", object{"from": "column", "schema": "public", "table": "orders", "value_column": "city", "depends_on": []object{{"on": "country", "target": "country"}}}),
		},
		"visualization", object{"type": "bar", "x_column": "month", "group_column": nil, "stacked": true, "show_legend": true, "show_labels": true, "x_title": "Month", "y_title": "EUR", "y_min": 0, "y_max": 1000.5,
			"number_style": "compact", "decimals": 0, "number_prefix": "€ ", "date_style": "month", "hide_events": true, "right_title": "Right", "right_decimals": 2, "right_number_style": "percent",
			"series": []object{{"column": "total", "label": "Total", "color": 3}, {"column": "customer", "label": "", "as_line": true, "right_axis": true}}, "goals": []object{{"label": "Plan", "value": 0}, {"label": "", "column": "customer", "right_axis": true}},
			"columns": []object{
				{"column": "customer", "label": "Who", "width": 120, "number_style": "plain", "link": object{"kind": "dashboard", "url": "", "dashboard_id": target["id"], "filters": []object{{"filter_id": customer, "column": "customer"}}},
					"colors": []object{{"operator": "greater", "value": "10", "color": "red"}}},
				{"column": "country", "label": "", "hidden": true, "link": object{"kind": "url", "url": "https://example.org/{{country}}", "filters": []object{}}},
			}})
	definition := object{"source": object{"alias": "o", "schema": "public", "table": "orders"},
		"formulas": []object{{"name": "taxed", "operands": []object{{"alias": "o", "column": "total"}, {"operator": "times", "number": "1.2"}}}},
		"columns":  []object{{"alias": "o", "column": "country"}, {"aggregate": "sum", "formula": "taxed", "label": "With tax"}},
		"filters":  []object{{"alias": "o", "column": "country", "operator": "in", "operands": []string{"it", "se"}}}, "sorts": []object{{"column": 0}, {"column": 1, "descending": true}}, "row_limit": 100}
	built := send("/api/questions", object{"connection_id": connection, "name": "Built", "description": "", "kind": "builder", "folder_id": folder, "definition": definition, "parameters": []object{}, "visualization": object{"type": "table"}})["id"].(string)
	send("/api/questions", object{"connection_id": connection, "name": "Reads another", "description": "", "kind": "builder", "folder_id": folder, "parameters": []object{}, "visualization": object{"type": "table"},
		"definition": object{"source": object{"alias": "q", "question_id": built}, "columns": []object{{"alias": "q", "column": "country"}}}})
	send("/api/questions", object{"connection_id": connection, "name": "Who comes back", "description": "", "kind": "builder", "parameters": []object{},
		"visualization": object{"type": "cohort", "series": []object{{"column": "percent", "label": ""}}},
		"definition": object{"source": object{"alias": "o", "schema": "public", "table": "orders"}, "columns": []object{},
			"cohort": object{"who": object{"alias": "o", "column": "customer"}, "time": object{"alias": "o", "column": "paid_at"}, "period": "month", "periods": 6}}})
	board := send("/api/dashboards", object{"name": "Sales", "description": "All of it", "folder_id": inside, "tags": []string{"money"}, "refresh_seconds": 60, "hide_events": true,
		"tabs": []object{{"name": "Numbers"}, {"name": "Notes"}},
		"filters": []object{
			{"name": "land", "label": "Country", "type": "text", "default_value": nil, "multiple": true, "default_values": []string{"se"}, "choices": object{"from": "values", "values": []object{{"value": "se", "label": "Sweden"}, {"value": "no", "label": "Norway"}}}},
			{"name": "time", "label": "", "type": "period", "default_value": "last-7-days"},
		},
		"cards": []object{
			with(cardFor(revenue), "tab", "Numbers", "title", "Money", "mappings", []object{{"parameter": "country", "filter": "land"}, {"parameter": "period", "filter": "time"}},
				"click", object{"kind": "filter", "values": []object{{"column": "month", "filter": "time", "period": "month"}}}),
			with(cardFor(revenue), "tab", "Numbers", "x", 6, "click", object{"kind": "dashboard", "dashboard_id": target["id"], "values": []object{{"column": "customer", "filter_id": customer}}}),
			with(cardFor(built), "tab", "Numbers", "y", 9, "click", object{"kind": "rows"}),
			with(cardFor(countries), "tab", "Notes", "y", 4, "click", object{"kind": "none"}),
			{"kind": "text", "body": "# Read me\n\nIt is *new*.\n", "tab": "Notes", "x": 2, "y": 1, "width": 7, "height": 3},
		}})
	// A question that leads to a dashboard that shows it: neither can be there first.
	a.admin.send("PUT", "/api/questions/"+countries, questionOn(connection, "SELECT DISTINCT country FROM orders", "name", "Countries", "version", 1, "visualization", object{"type": "table",
		"columns": []object{{"column": "country", "label": "", "link": object{"kind": "dashboard", "url": "", "dashboard_id": board["id"], "filters": []object{{"filter_id": board["filters"].([]any)[0].(object)["id"], "column": "country"}}}}}})).want(http.StatusOK)
	a.admin.send("POST", "/api/events", object{"name": "New prices", "description": "For all", "day": "2026-03-12", "folder_id": folder}).want(http.StatusCreated)
	a.admin.send("POST", "/api/events", object{"name": "Outage", "description": "", "at": "2026-03-12T09:30:00.5+01:00"}).want(http.StatusCreated)
}

// TestMain cannot set it for one test only, and tests that change the environment cannot run beside others.
func init() { _ = os.Setenv("PLOTGRES_SECRET_SHOP_PASSWORD", readerPassword) }

func TestFilesKeepEverything(t *testing.T) {
	t.Parallel()
	first, directory := newAPI(t, tokensOn), t.TempDir()
	everything(first)
	from := first.admin.issue("Files", fileScopes...)
	t.Log(from.must("export", directory))
	files := contentsOf(t, directory)
	if len(files) != 1+3+1+1+2+6+2+2 {
		t.Errorf("there are %d files: %v", len(files), files)
	}
	all := strings.Join(slicesOf(files), "")
	for _, secret := range []string{readerPassword, "argon2"} {
		if strings.Contains(all, secret) {
			t.Errorf("the files have %s", secret)
		}
	}
	if out := os.Getenv("PLOTGRES_TEST_EXPORT"); out != "" { // To look at it.
		for path, content := range files {
			put(t, out, path, content)
		}
	}

	// Where they come from, nothing changes, also not before anything was applied.
	output := from.must("apply", "-dry-run", directory)
	if !strings.Contains(output, "Everything is like the files already.") {
		t.Errorf("a dry run at home:\n%s", output)
	}

	second := newAPI(t, tokensOn)
	second.exec("UPDATE plotgres.users SET email = $2, name = 'Admin' WHERE id = $1", second.admin.id, first.admin.email)
	to := second.admin.issue("Files", fileScopes...)
	dry := to.must("apply", directory, "-dry-run")
	if n := scan[int](t, second.metadata, "SELECT (SELECT count(*) FROM plotgres.questions) + (SELECT count(*) FROM plotgres.connections) + (SELECT count(*) FROM plotgres.import_sources)"); n != 0 {
		t.Errorf("a dry run left %d rows", n)
	}
	if output, err := to.command("apply", directory); err == nil || !strings.Contains(output, "Type yes") {
		t.Errorf("it did not ask: %v\n%s", err, output)
	}
	applied := to.must("apply", directory, "-yes")
	if strings.TrimSuffix(applied, "Applied.\n") != strings.TrimSuffix(dry, "This was a dry run. Nothing was applied.\n") {
		t.Errorf("the dry run said\n%s\nand the run\n%s", dry, applied)
	}
	again := t.TempDir()
	to.must("export", again)
	sameFiles(t, "the other installation", files, contentsOf(t, again))
	if output := to.must("apply", directory, "-dry-run"); !strings.Contains(output, "Everything is like the files already.") {
		t.Errorf("a second run:\n%s", output)
	}
	// It works there, with the password that the file only names.
	id := scan[string](t, second.metadata, "SELECT id::text FROM plotgres.connections")
	if got := second.admin.value(id, "SELECT 'works'"); got != "works" {
		t.Errorf("the connection answers %s", got)
	}
}

func slicesOf(files map[string]string) (all []string) {
	for _, content := range files {
		all = append(all, content)
	}
	return all
}

var _ = []any{fmt.Sprint, slices.Sort[[]string], library.Top}
