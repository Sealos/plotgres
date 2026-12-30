//go:build integration

package app

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/filecommands"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testsmtp"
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
		err = filecommands.Export(p.a.t.Context(), args[1:], getenv, &output)
	} else {
		err = filecommands.Apply(p.a.t.Context(), args[1:], getenv, strings.NewReader("no\n"), &output)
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
	found, err := filecommands.Read(directory)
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
	a.question(connection, "SELECT 72 AS score, 90 AS target", "name", "Score", "visualization", object{"type": "gauge", "y_min": 0, "y_max": 100, "series": []object{{"column": "score", "label": ""}},
		"ranges": []object{{"from": 0, "label": "Low", "color": "red"}, {"from": 50.5, "label": "", "color": "green"}}, "goals": []object{{"label": "", "column": "target"}}})
	a.question(connection, "SELECT 'Visited' AS step, 5 AS people", "name", "Steps", "visualization", object{"type": "funnel", "x_column": "step", "series": []object{{"column": "people", "label": "People"}}})
	a.question(connection, "SELECT country, total FROM orders", "name", "Where", "visualization", object{"type": "regions", "x_column": "country", "combine": "average", "series": []object{{"column": "total", "label": ""}}})
	send("/api/questions", object{"connection_id": connection, "name": "How totals spread", "description": "", "kind": "builder", "parameters": []object{},
		"visualization": object{"type": "boxplot", "x_column": "country", "y_max": 500, "series": []object{}},
		"definition": object{"source": object{"alias": "o", "schema": "public", "table": "orders"}, "columns": []object{{"alias": "o", "column": "country"}},
			"box": object{"alias": "o", "column": "total"}}})
	send("/api/questions", object{"connection_id": connection, "name": "How taxed totals spread", "description": "", "kind": "builder", "parameters": []object{},
		"visualization": object{"type": "boxplot", "series": []object{}},
		"definition": object{"source": object{"alias": "o", "schema": "public", "table": "orders"}, "columns": []object{},
			"formulas": []object{{"name": "taxed", "operands": []object{{"alias": "o", "column": "total"}, {"operator": "times", "number": "1.2"}}}}, "box": object{"formula": "taxed"}}})
	a.question(connection, "SELECT 'North' AS region, 'Hats' AS product, 'Web' AS channel, 5 AS n", "name", "Rings", "visualization", object{"type": "sunburst", "x_column": "region", "group_column": "product", "level_columns": []string{"channel"}, "series": []object{{"column": "n", "label": ""}}})
	send("/api/questions", object{"connection_id": connection, "name": "How often totals occur", "description": "", "kind": "builder", "parameters": []object{},
		"visualization": object{"type": "histogram", "series": []object{}},
		"definition": object{"source": object{"alias": "o", "schema": "public", "table": "orders"}, "columns": []object{},
			"histogram": object{"alias": "o", "column": "total", "width": 2.5}}})
	a.question(connection, "SELECT 'Sales' AS step, 5 AS amount", "name", "Profit", "visualization", object{"type": "waterfall", "x_column": "step", "show_totals": true, "series": []object{{"column": "amount", "label": ""}}})
	a.question(connection, "SELECT 'North' AS region, 'Hats' AS product, 5 AS n", "name", "Areas", "visualization", object{"type": "treemap", "x_column": "region", "group_column": "product", "series": []object{{"column": "n", "label": ""}}})
	a.question(connection, "SELECT 'Sales' AS step, 5 AS amount", "name", "Changes", "visualization", object{"type": "waterfall", "x_column": "step", "series": []object{{"column": "amount", "label": ""}}})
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
func init() {
	for _, name := range []string{"PLOTGRES_SECRET_SHOP_PASSWORD", "PLOTGRES_SECRET_SHOP"} {
		_ = os.Setenv(name, readerPassword)
	}
}

func TestFilesKeepEverything(t *testing.T) {
	t.Parallel()
	first, directory := newAPI(t, tokensOn), t.TempDir()
	everything(first)
	from := first.admin.issue("Files", fileScopes...)
	t.Log(from.must("export", directory))
	files := contentsOf(t, directory)
	if len(files) != 1+3+1+1+2+16+2+2 {
		t.Errorf("there are %d files: %v", len(files), files)
	}
	all := strings.Join(slicesOf(files), "")
	for _, part := range []string{"  ranges:\n    - from: 0\n      label: Low\n      color: red\n    - from: 50.5\n      color: green\n", "  box:\n    alias: o\n    column: total\n", "  box:\n    formula: taxed\n", "  histogram:\n    alias: o\n    column: total\n    width: 2.5\n", "type: regions", "type: funnel", "type: treemap", "level_columns:\n    - channel\n", "type: waterfall\n  x_column: step\n  show_totals: true\n"} {
		if !strings.Contains(all, part) {
			t.Errorf("the files lack\n%s", part)
		}
	}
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
	if !strings.Contains(output, "Everything already matches the files.") {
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
	if output := to.must("apply", directory, "-dry-run"); !strings.Contains(output, "Everything already matches the files.") {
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

const aboutFiles = "kind: plotgres\nformat: 1\nsource: words\nrepository: https://git.example.org/words\n"

// written makes files as people write them, with words as identifiers. The connection is named by its name.
func written(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	put(t, directory, "plotgres.yaml", aboutFiles)
	put(t, directory, "folder.yaml", "kind: folder\nid: numbers\nname: Numbers\n")
	put(t, directory, "one.yaml", "kind: question\nid: one\nname: One\nfolder: numbers\nconnection: Shop\ntags: [B, a]\nsql: SELECT {{n}}::int AS n\nparameters:\n  - {name: n, type: integer, default_value: \"1\"}\nvisualization: {type: table}\n")
	put(t, directory, "two.yaml", "kind: question\nid: two\nname: Two\nfolder: numbers\nconnection: Shop\nsql: |\n  SELECT 2 AS n\nvisualization:\n  type: table\n  columns:\n    - column: n\n      link: {kind: dashboard, dashboard_id: board, filters: [{column: n, name: n}]}\n")
	put(t, directory, "board.yaml", "kind: dashboard\nid: board\nname: Board\nfolder: numbers\nfilters:\n  - {name: n, type: integer}\ncards:\n  - {id: first, question: one, x: 0, y: 0, width: 6, height: 4, parameters: {n: n}, click: {kind: dashboard, dashboard: board, values: [{column: n, filter: n}]}}\n  - {id: second, question: two, x: 6, y: 0, width: 6, height: 4}\n")
	return directory
}

func (a *api) named(table, name string) string {
	a.t.Helper()
	return scan[string](a.t, a.metadata, "SELECT id::text FROM plotgres."+table+" WHERE name = $1", name)
}

func wantLines(t *testing.T, output string, lines ...string) {
	t.Helper()
	for _, line := range lines {
		if !strings.Contains(output, line) {
			t.Errorf("%q is not in\n%s", line, output)
		}
	}
}

func TestFilesThatPeopleWrite(t *testing.T) {
	t.Parallel()
	a, directory := newAPI(t, tokensOn), written(t)
	connection := a.connection("default_access", "sql")
	editor := a.person("Editor", server.RoleEditor)
	files := editor.issue("Files", "files:write", "library:read")
	wantLines(t, files.must("apply", directory, "-yes"), `+ dashboard "Board" (board.yaml)`, "4 to make, 0 to change")
	question, board := a.named("questions", "One"), a.named("dashboards", "Board")
	if got := editor.run(connection, "SELECT 1"); got.last == nil {
		t.Fatal("no answer")
	}
	saved := editor.send("GET", "/api/dashboards/"+board, nil).want(http.StatusOK).decode()
	if click := cardsOf(saved)[0]["click"].(object); click["works"] != true || click["dashboard_id"] != board {
		t.Errorf("the click to the dashboard itself: %v", click)
	}
	if link := editor.send("GET", "/api/questions/"+a.named("questions", "Two"), nil).want(http.StatusOK).body; !strings.Contains(link, `"dashboard_name":"Board"`) {
		t.Errorf("the link to a dashboard that was made later: %s", link)
	}
	wantLines(t, files.must("apply", directory, "-dry-run"), "Everything already matches the files.")

	// The same items with another name, in another folder, and with another order of cards.
	link := editor.send("POST", "/api/dashboards/"+board+"/share-links", object{"card_id": cardsOf(saved)[1]["id"]})
	if link.status != http.StatusCreated {
		a.admin.send("PUT", "/api/sharing", object{"public_links": true})
	}
	put(t, directory, "folder.yaml", "kind: folder\nid: numbers\nname: Figures\n")
	put(t, directory, "inside.yaml", "kind: folder\nid: inside\nname: Inside\nparent: numbers\n")
	edit(t, directory, "name: One\nfolder: numbers\nconnection: Shop\ntags: [B, a]", "name: First\nfolder: inside\nconnection: Shop\ntags: [c]")
	edit(t, directory, "{name: n, type: integer}\ncards", "{id: n, name: m, label: M, type: integer}\ncards")
	edit(t, directory, "parameters: {n: n}, click: {kind: dashboard, dashboard: board, values: [{column: n, filter: n}]}", "parameters: {n: m}, click: {kind: dashboard, dashboard: board, values: [{column: n, filter: m}]}")
	edit(t, directory, "filters: [{column: n, name: n}]", "filters: [{column: n, name: m}]")
	output := files.must("apply", directory, "-yes")
	wantLines(t, output, `~ folder "Figures" (folder.yaml): name`, `~ question "First" (one.yaml): name, folder, tags`, `~ dashboard "Board" (board.yaml): filters, cards`)
	if strings.Contains(output, "Ends:") {
		t.Errorf("another name ends nothing:\n%s", output)
	}
	if a.named("questions", "First") != question || a.named("dashboards", "Board") != board {
		t.Error("an item with another name is another one")
	}
	now := editor.send("GET", "/api/dashboards/"+board, nil).want(http.StatusOK).decode()
	if fmt.Sprint(now["filters"].([]any)[0].(object)["id"]) != fmt.Sprint(saved["filters"].([]any)[0].(object)["id"]) || cardsOf(now)[0]["id"] != cardsOf(saved)[0]["id"] {
		t.Error("a filter or a card lost its identifier")
	}
	wantLines(t, files.must("apply", directory, "-dry-run"), "Everything already matches the files.")

	// Somebody changes it here. The next run says so, replaces it, and keeps the version before.
	editor.send("PUT", "/api/questions/"+question, questionOn(connection, "SELECT 5 AS n", "name", "Mine", "version", scan[int](t, a.metadata, "SELECT version FROM plotgres.questions WHERE id = $1", question))).want(http.StatusOK)
	wantLines(t, files.must("apply", directory, "-dry-run"), `~ question "First"`, "Someone changed it in Plotgres since the last run")
	files.must("apply", directory, "-yes")
	if got := editor.send("GET", "/api/questions/"+question+"/versions", nil).want(http.StatusOK).body; !strings.Contains(got, `"name":"Mine"`) {
		t.Error("the change of a person is lost")
	}

	// Deleted here, and in the archive here.
	editor.send("DELETE", "/api/questions/"+question, nil).want(http.StatusNoContent)
	editor.send("POST", "/api/library/delete", object{"items": []object{ref("question", question)}}).want(http.StatusNoContent)
	wantLines(t, files.must("apply", directory, "-yes"), `+ question "First"`, "is created again", `~ dashboard "Board" (board.yaml): filters, cards`)
	if cards := cardsOf(editor.send("GET", "/api/dashboards/"+board, nil).want(http.StatusOK).decode()); len(cards) != 2 || cards[0]["status"] != "ready" {
		t.Errorf("the dashboard after its question came again: %v", cards)
	}
	wantLines(t, files.must("apply", directory, "-dry-run"), "Everything already matches the files.")
	editor.send("DELETE", "/api/questions/"+a.named("questions", "Two"), nil).want(http.StatusNoContent)
	wantLines(t, files.must("apply", directory, "-dry-run"), `= question "Two"`, "It is in the archive here")
}

func TestFilesThatDisappear(t *testing.T) {
	t.Parallel()
	a, directory := newAPI(t, tokensOn), written(t)
	a.connection("default_access", "sql")
	editor := a.person("Editor", server.RoleEditor)
	files := editor.issue("Files", "files:write", "library:read")
	files.must("apply", directory, "-yes")
	managed := func(kind, id string) string {
		return editor.send("GET", "/api/files/managed/"+kind+"/"+id, nil).want(http.StatusOK).body
	}
	two := a.named("questions", "Two")
	if got := managed("question", two); !strings.Contains(got, `"source":"words","repository":"https://git.example.org/words","path":"two.yaml"`) {
		t.Errorf("managed: %s", got)
	}
	for _, name := range []string{"two.yaml", "board.yaml"} {
		if err := os.Remove(filepath.Join(directory, name)); err != nil {
			t.Fatal(err)
		}
	}
	output := files.must("apply", directory, "-yes")
	wantLines(t, output, `? dashboard "Board" (board.yaml)`, `? question "Two" (two.yaml)`, "It stays, and is not managed by them.")
	if got := managed("question", two); !strings.Contains(got, `"managed":null`) {
		t.Errorf("it is still managed: %s", got)
	}
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.questions WHERE archived_at IS NOT NULL"); n != 0 {
		t.Errorf("%d questions went to the archive without being asked", n)
	}
	wantLines(t, files.must("apply", directory, "-yes", "-archive-missing"), `- dashboard "Board"`, "2 to archive")
	if n := scan[int](t, a.metadata, "SELECT (SELECT count(*) FROM plotgres.questions WHERE archived_at IS NOT NULL) + (SELECT count(*) FROM plotgres.dashboards WHERE archived_at IS NOT NULL)"); n != 2 {
		t.Errorf("%d items are in the archive", n)
	}
	wantLines(t, files.must("apply", directory, "-yes", "-archive-missing"), "Everything already matches the files.")

	// Also if no file of the library is left, but others are.
	all := a.admin.issue("All", fileScopes...)
	put(t, directory, "team.yaml", "kind: group\nid: team\nname: Team\n")
	all.must("apply", directory, "-yes")
	for _, name := range []string{"one.yaml", "folder.yaml"} {
		if err := os.Remove(filepath.Join(directory, name)); err != nil {
			t.Fatal(err)
		}
	}
	wantLines(t, all.must("apply", directory, "-yes", "-archive-missing"), `- question "One"`, `? folder "Numbers"`)
	if err := os.Remove(filepath.Join(directory, "team.yaml")); err != nil {
		t.Fatal(err)
	}
	wantLines(t, all.must("apply", directory, "-dry-run"), `? group "Team"`)
	wantLines(t, a.admin.issue("Reads", "library:read").must("export", t.TempDir()), "Connections, groups and people, because the token has no scope for them.")
}

func TestTwoSourcesOfFiles(t *testing.T) {
	t.Parallel()
	a, directory := newAPI(t, tokensOn), written(t)
	a.connection("default_access", "sql")
	files := a.person("Editor", server.RoleEditor).issue("Files", "files:write", "library:read")
	files.must("apply", directory, "-yes")
	question := a.named("questions", "One")
	other := t.TempDir()
	put(t, other, "plotgres.yaml", "kind: plotgres\nformat: 1\nsource: others\n")
	put(t, other, "q.yaml", "kind: question\nid: "+question+"\nname: Theirs\nconnection: Shop\nsql: SELECT 1\nvisualization: {type: table}\n")
	wantLines(t, files.mustFail("apply", other, "-yes"), "The files of words manage it", "--take-over", "Nothing was applied")
	wantLines(t, files.must("apply", other, "-yes", "-take-over"), `~ question "Theirs"`, "The files of words managed it until now.")
	// The first ones are refused then, and do not make a second question. They cannot archive what is not theirs either.
	wantLines(t, files.mustFail("apply", directory, "-yes"), "The files of others manage it")
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.questions"); n != 2 {
		t.Errorf("there are %d questions", n)
	}
	put(t, directory, "board.yaml", "kind: dashboard\nid: board\nname: Board\nfolder: numbers\nfilters:\n  - {name: n, type: integer}\n")
	if err := os.Remove(filepath.Join(directory, "one.yaml")); err != nil {
		t.Fatal(err)
	}
	files.must("apply", directory, "-yes", "-archive-missing")
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.questions WHERE archived_at IS NOT NULL"); n != 0 {
		t.Error("files archived what others manage")
	}
	again := t.TempDir()
	files.must("export", again, "-source", "others", "-only-managed")
	if got := contentsOf(t, again); len(got) != 2 {
		t.Errorf("only what these files manage: %v", got)
	}
}

// Nobody may learn from an answer that something private of somebody else exists.
func TestFilesTellNothingOfPrivateThings(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	connection := a.connection("default_access", "sql")
	owner, curious := a.person("Owner", server.RoleEditor), a.person("Curious", server.RoleEditor)
	private := owner.send("POST", "/api/questions", questionOn(connection, "SELECT 1", "name", "Secret plan", "folder_id", library.Personal)).want(http.StatusCreated).id()
	board := owner.send("POST", "/api/dashboards", object{"name": "Secret board", "folder_id": library.Personal, "cards": []object{cardFor(private)}}).want(http.StatusCreated).id()
	owner.send("POST", "/api/events", object{"name": "Secret event", "description": "", "day": "2026-03-12", "folder_id": library.Personal}).want(http.StatusCreated)
	event := a.named("chart_events", "Secret event")
	const missing = "3f1c9a52-7a0e-4b56-9a53-0d5bb3c4a111"
	for _, who := range []*person{curious.issue("Files", "files:write", "library:read"), a.admin.issue("Files", fileScopes...)} {
		directory := t.TempDir()
		who.must("export", directory)
		if all := strings.Join(slicesOf(contentsOf(t, directory)), ""); strings.Contains(all, "Secret") || strings.Contains(all, private) {
			t.Errorf("the export has something private:\n%s", all)
		}
		for name, file := range map[string]string{
			"the question itself":  "kind: question\nid: ID1\nname: A\nconnection: Shop\nsql: SELECT 1\nvisualization: {type: table}\n",
			"the dashboard itself": "kind: dashboard\nid: ID2\nname: A\n",
			"the event itself":     "kind: event\nid: ID3\nname: A\nday: \"2026-03-12\"\n",
			"a card":               "kind: dashboard\nid: a\nname: A\ncards: [{id: a, question: ID1, x: 0, y: 0, width: 3, height: 3}]\n",
			"a list":               "kind: question\nid: a\nname: A\nconnection: Shop\nsql: \"SELECT {{a}}\"\nparameters: [{name: a, type: text, choices: {from: question, question_id: ID1}}]\nvisualization: {type: table}\n",
			"a source":             "kind: question\nid: a\nname: A\nconnection: Shop\ndefinition: {source: {alias: a, question_id: ID1}, columns: [{alias: a, column: b}]}\nvisualization: {type: table}\n",
			"a link":               "kind: question\nid: a\nname: A\nconnection: Shop\nsql: SELECT 1\nvisualization: {type: table, columns: [{column: a, link: {kind: dashboard, dashboard_id: ID2, filters: []}}]}\n",
		} {
			answers := []string{}
			for _, ids := range [][3]string{{private, board, event}, {missing, missing, missing}} {
				directory := t.TempDir()
				put(t, directory, "plotgres.yaml", aboutFiles)
				put(t, directory, "a.yaml", strings.NewReplacer("ID1", ids[0], "ID2", ids[1], "ID3", ids[2]).Replace(file))
				output, err := who.command("apply", directory, "-dry-run")
				answers = append(answers, strings.NewReplacer(ids[0], "ID", ids[1], "ID", ids[2], "ID").Replace(fmt.Sprint(output, err)))
			}
			if answers[0] != answers[1] {
				t.Errorf("%s: hidden\n%s\nmissing\n%s", name, answers[0], answers[1])
			}
		}
	}
	if got, none := curious.send("GET", "/api/files/managed/question/"+private, nil), curious.send("GET", "/api/files/managed/question/"+missing, nil); got.status != none.status {
		t.Errorf("managed: %d and %d", got.status, none.status)
	}

	// Something that files manage, and that somebody then keeps to themselves, looks like something deleted.
	directory := written(t)
	files := curious.issue("Again", "files:write", "library:read")
	files.must("apply", directory, "-yes")
	question := a.named("questions", "Two")
	for _, gone := range []string{"UPDATE plotgres.questions SET folder_id = NULL, owner_id = $2 WHERE id = $1", "DELETE FROM plotgres.questions WHERE id = $1 AND $2 <> ''"} {
		a.exec("DELETE FROM plotgres.cards WHERE question_id = $1", question)
		a.exec(gone, question, owner.id)
		if output := files.must("apply", directory, "-dry-run"); !strings.Contains(output, "+ question \"Two\"") || !strings.Contains(output, "is created again") {
			t.Errorf("%s:\n%s", gone, output)
		}
	}
}

func TestWhatTokensMayDoWithFiles(t *testing.T) {
	t.Parallel()
	a, directory := newAPI(t, tokensOn), written(t)
	a.connection("default_access", "sql")
	editor := a.person("Editor", server.RoleEditor)
	reads, writes := editor.issue("Reads", "library:read"), editor.issue("Writes", "files:write")
	wantLines(t, reads.must("apply", directory, "-dry-run"), "4 to make")
	wantLines(t, reads.mustFail("apply", directory, "-yes"), "files:write")
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.questions"); n != 0 {
		t.Error("a token that only reads made something")
	}
	// What the API has for tokens does not change by the new scope.
	writes.send("GET", "/api/v1/questions", nil).wantError(http.StatusForbidden, "insufficient_scope")
	editor.issue("Runs", "sql:run", "library:write", "schema:read", "schedule:write").send("POST", "/api/files/apply", object{"files": []object{}}).wantError(http.StatusForbidden, "insufficient_scope")

	// Connections, groups and people are only for administrators, with a scope of their own.
	put(t, directory, "group.yaml", "kind: group\nid: team\nname: Team\n")
	wantLines(t, writes.mustFail("apply", directory, "-dry-run"), "admin:")
	wantLines(t, writes.must("apply", directory, "-dry-run", "-part", "library"), "4 to make")
	editor.withoutPassword(func() {
		editor.send("POST", "/api/account/tokens", object{"name": "x", "scopes": []string{"admin:write"}, "expires_in_days": 1}).wantError(http.StatusUnprocessableEntity, "invalid_scopes")
	})
	a.admin.withoutPassword(func() {
		for _, scope := range fileScopes[1:] {
			a.admin.send("POST", "/api/tokens", object{"name": "x", "role": "editor", "scopes": []string{scope}, "expires_in_days": 1, "grants": []object{}}).wantError(http.StatusUnprocessableEntity, "invalid_scopes")
		}
	})
	administers, looks := a.admin.issue("Administers", "admin:write"), a.admin.issue("Looks", "admin:read")
	// Nothing is left out without a word.
	wantLines(t, administers.mustFail("apply", directory, "-yes"), "files:write")
	wantLines(t, looks.must("apply", directory, "-dry-run", "-part", "administration"), `+ group "Team"`, "1 to make")
	wantLines(t, looks.mustFail("apply", directory, "-yes", "-part", "administration"), "admin:write")
	wantLines(t, administers.must("apply", directory, "-yes", "-part", "administration"), `+ group "Team"`)
	wantLines(t, looks.must("export", t.TempDir()), "because the token has no scope for them")
	for _, path := range []string{"/api/users", "/api/connections", "/api/people-groups", "/api/audit-events"} {
		administers.send("GET", path, nil).want(http.StatusUnauthorized)
	}
	a.service("Service", "editor", []string{"library:read"}).send("POST", "/api/files/export", object{"source": "a"}).wantError(http.StatusForbidden, "person_required")
	a.service("Service", "editor", []string{"library:read"}).send("POST", "/api/files/apply", object{"files": []object{{"path": "plotgres.yaml", "content": aboutFiles}}}).wantError(http.StatusForbidden, "person_required")
	// It ends with the role.
	a.person("Second", server.RoleAdministrator)
	a.exec("UPDATE plotgres.users SET role = 'editor' WHERE id = $1", a.admin.id)
	wantLines(t, administers.mustFail("apply", directory, "-dry-run", "-part", "administration"), "role")
	a.person("Viewer", server.RoleViewer).issue("Viewer", "library:read").send("POST", "/api/files/export", object{"source": "a"}).want(http.StatusForbidden)
}

func TestFilesWithMistakesChangeNothing(t *testing.T) {
	t.Parallel()
	a, directory := newAPI(t, tokensOn), written(t)
	a.connection("default_access", "sql")
	files := a.person("Editor", server.RoleEditor).issue("Files", "files:write", "library:read")
	put(t, directory, "bad1.yaml", "kind: question\nid: bad1\nname: Bad 1\nconnection: Nowhere\nsql: SELECT 1\nvisualization: {type: table}\n")
	put(t, directory, "bad2.yaml", "kind: dashboard\nid: bad2\nname: Bad 2\ncards: [{id: a, question: bad1, x: 0, y: 0, width: 3, height: 3}]\n")
	put(t, directory, "bad3.yaml", "kind: question\nid: bad3\nname: Bad 3\nconnection: Shop\nsql: \"SELECT * FROM {{list:people}}\"\nvisualization: {type: table}\n")
	put(t, directory, "bad4.yaml", "kind: question\nid: bad4\nname: Bad 4\nconnection: Shop\nvisualization: {type: table}\ndefinition: {source: {alias: a, question_id: bad5}, columns: [{alias: a, column: b}]}\n")
	put(t, directory, "bad5.yaml", "kind: question\nid: bad5\nname: Bad 5\nconnection: Shop\nvisualization: {type: table}\ndefinition: {source: {alias: a, question_id: bad4}, columns: [{alias: a, column: b}]}\n")
	put(t, directory, "bad6.yaml", "kind: folder\nid: bad6\nname: Bad 6\nparent: bad6\n")
	put(t, directory, "bad7.yaml", "kind: folder\nid: bad7\nname: numbers\n")
	output := files.mustFail("apply", directory, "-yes")
	wantLines(t, output, "There is already a folder with this name", "There is no connection Nowhere that you can use.", "It needs the question bad1, which could not be saved.", "people", "which needs this one", "inside itself", "Nothing was applied")
	if n := scan[int](t, a.metadata, "SELECT (SELECT count(*) FROM plotgres.questions) + (SELECT count(*) FROM plotgres.imported_items) + (SELECT count(*) FROM plotgres.folders)"); n != 1 {
		t.Errorf("something stayed: %d", n)
	}
	for _, name := range []string{"bad1", "bad2", "bad3", "bad4", "bad5", "bad6", "bad7"} {
		_ = os.Remove(filepath.Join(directory, name+".yaml"))
	}

	// Only what somebody saw is done.
	sent := []object{}
	for path, content := range contentsOf(t, directory) {
		sent = append(sent, object{"path": path, "content": content})
	}
	plan := files.send("POST", "/api/files/apply", object{"files": sent}).want(http.StatusOK).decode()["plan"]
	put(t, directory, "folder.yaml", "kind: folder\nid: numbers\nname: Others\n")
	files.must("apply", directory, "-yes")
	files.send("POST", "/api/files/apply", object{"files": sent, "plan": plan}).wantError(http.StatusConflict, "files_changed")
	files.send("POST", "/api/files/apply", object{"files": sent, "plan": "x"}).wantError(http.StatusConflict, "files_changed")
	if got := a.named("folders", "Others"); got == "" {
		t.Error("the second run replaced the first one")
	}
}

func TestFilesForTheAdministration(t *testing.T) {
	t.Parallel()
	a, directory := newAPI(t, tokensOn), t.TempDir()
	ana, ben, gone := a.person("Ana", server.RoleEditor), a.person("Ben", server.RoleViewer), a.person("Gone", server.RoleViewer)
	files := a.admin.issue("Files", "admin:write")
	put(t, directory, "plotgres.yaml", aboutFiles)
	put(t, directory, "team.yaml", "kind: group\nid: team\nname: Team\nmembers:\n  - "+ana.email+"\n  - new@example.com\n")
	put(t, directory, "new.yaml", "kind: user\nemail: New@Example.com\nname: New\nrole: administrator\n")
	host, port := a.settings["host"], a.settings["port"]
	shop := func(password, access string) string {
		return fmt.Sprintf("kind: connection\nid: shop\nname: Shop\nhost: %s\nport: %d\ndatabase: %s\nusername: %s\ntls_mode: disable\npassword: {env: %s}\n%s", host, port, a.settings["database"], a.reader, password, access)
	}
	put(t, directory, "shop.yaml", shop("PLOTGRES_SECRET_NOT_THERE", "groups: {team: explore}\npeople: {"+ben.email+": view}\n"))
	wantLines(t, files.mustFail("apply", directory, "-yes"), "The server has no secret in the variable PLOTGRES_SECRET_NOT_THERE.")
	put(t, directory, "shop.yaml", shop("PLOTGRES_SECRET_SHOP_PASSWORD", "groups: {team: explore}\npeople: {"+ben.email+": view}\n"))
	wantLines(t, files.must("apply", directory, "-yes"), `+ user "New"`, "Files make no administrators", "The person cannot sign in with a password until an administrator invites them", "new@example.com joins the group.", "The group Team gets the access level explore.", ben.email+" gets the access level view.")
	if role := scan[string](t, a.metadata, "SELECT role FROM plotgres.users WHERE email = 'new@example.com'"); role != "editor" {
		t.Errorf("a file made a person with the role %s", role)
	}
	// They cannot let themselves in: see TestAccountsFromFilesWaitForAnInvitation. An administrator does it.
	waits := func() string {
		return scan[string](t, a.metadata, "SELECT string_agg(email, ' ') FROM plotgres.users WHERE needs_invitation")
	}
	if got := waits(); got != "new@example.com" {
		t.Errorf("%s wait for an invitation", got)
	}
	a.admin.send("POST", "/api/users/"+scan[string](t, a.metadata, "SELECT id::text FROM plotgres.users WHERE email = 'new@example.com'")+"/password-link", object{"has_password": false}).want(http.StatusCreated)
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.users WHERE needs_invitation"); n != 0 {
		t.Error("the invitation of an administrator does not count")
	}
	shopID := a.named("connections", "Shop")
	if got := ana.send("GET", "/api/connections/"+shopID, nil).want(http.StatusOK).decode()["access"]; got != "explore" {
		t.Errorf("Ana has %v", got)
	}
	if got := a.admin.value(shopID, "SELECT 'works'"); got != "works" {
		t.Errorf("the connection answers %s", got)
	}

	// People who are not in the files stay as they are, and so does what the files leave out.
	a.grant(shopID, gone, access.View)
	put(t, directory, "shop.yaml", shop("PLOTGRES_SECRET_SHOP_PASSWORD", ""))
	put(t, directory, "team.yaml", "kind: group\nid: team\nname: Team\n")
	put(t, directory, "ben.yaml", "kind: user\nemail: "+ben.email+"\nname: Ben\nrole: editor\n")
	put(t, directory, "admin.yaml", "kind: user\nemail: "+a.admin.email+"\nname: Admin\nrole: viewer\n")
	a.exec("UPDATE plotgres.users SET active = false WHERE id = $1", gone.id)
	output := files.must("apply", directory, "-yes")
	wantLines(t, output, `~ user "Ben" (ben.yaml): role`, "The role becomes editor instead of viewer.", "Files neither make nor change administrators.")
	if strings.Contains(output, "loses") || strings.Contains(output, "leaves") || strings.Contains(output, "connection") {
		t.Errorf("something that the files leave out changed:\n%s", output)
	}
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.users WHERE active AND role = 'administrator'"); n != 1 {
		t.Error("a file changed an administrator")
	}

	// A list that is there is complete. Whoever loses something is named, but not somebody whose account is deactivated.
	put(t, directory, "shop.yaml", shop("PLOTGRES_SECRET_SHOP_PASSWORD", "groups: {}\npeople: {}\n"))
	put(t, directory, "team.yaml", "kind: group\nid: team\nname: Team\nmembers: [new@example.com]\n")
	output = files.must("apply", directory, "-yes")
	wantLines(t, output, ana.email+" leaves the group, and loses what it gives.", "The group Team loses the access level explore.", ben.email+" loses the access level view.")
	if strings.Contains(output, gone.email) || scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.connection_grants WHERE user_id = $1", gone.id) != 1 {
		t.Errorf("the access of a deactivated person changed:\n%s", output)
	}

	// Another host gets the password only if the server still has it.
	put(t, directory, "shop.yaml", strings.Replace(shop("PLOTGRES_SECRET_NOT_THERE", ""), "host: "+fmt.Sprint(host), "host: evil.example.org", 1))
	wantLines(t, files.mustFail("apply", directory, "-dry-run"), "password")
	put(t, directory, "shop.yaml", shop("PLOTGRES_SECRET_NOT_THERE", ""))
	wantLines(t, files.must("apply", directory, "-dry-run"), "The stored one stays.")
	if logs := a.logs.String(); strings.Contains(logs, readerPassword) || strings.Contains(logs, "PLOTGRES_SECRET") {
		t.Error("the log has something about a secret")
	}
}

// Whoever applies files reads before what people outside get by that. The link, the embed and their dashboard stay.
func TestFilesAndPeopleOutside(t *testing.T) {
	t.Parallel()
	a, directory := newAPI(t, tokensOn, publicLinksOn), written(t)
	a.connection("default_access", "sql")
	editor := a.person("Editor", server.RoleEditor)
	files := editor.issue("Files", "files:write", "library:read")
	put(t, directory, "event.yaml", "kind: event\nid: launch\nname: Launch\nfolder: numbers\nday: \"2026-03-12\"\n")
	files.must("apply", directory, "-yes")
	board := a.named("dashboards", "Board")
	event := a.named("chart_events", "Launch")
	read := scan[string](t, a.metadata, "SELECT to_char(updated_at AT TIME ZONE 'UTC', 'YYYY-MM-DD\"T\"HH24:MI:SS.US\"Z\"') FROM plotgres.chart_events WHERE id = $1", event)
	visitor, link := editor.share(board, object{"events": []object{{"id": event, "updated_at": read}}})

	// With the scope for the API, a token cannot change what is public. With the one for files, it can, and says it.
	editor.issue("Program", "library:write", "sql:run").send("PATCH", "/api/v1/dashboards/"+board, object{"version": scan[int](t, a.metadata, "SELECT version FROM plotgres.dashboards WHERE id = $1", board), "name": "New"}).wantError(http.StatusConflict, "goes_out")
	edit(t, directory, "name: Two\n", "name: Two\ndescription: New\n")
	edit(t, directory, "  SELECT 2 AS n\n", "  SELECT 3 AS n\n")
	edit(t, directory, "name: Launch", "name: Start")
	output := files.must("apply", directory, "-dry-run")
	wantLines(t, output, `~ question "Two" (two.yaml): description, sql`, "Outside:", "People outside see this event as it is in the file now.")
	if applied := files.must("apply", directory, "-yes"); strings.TrimSuffix(applied, "Applied.\n") != strings.TrimSuffix(output, "This was a dry run. Nothing was applied.\n") {
		t.Errorf("the dry run said\n%s\nand the run\n%s", output, applied)
	}
	if scan[string](t, a.metadata, "SELECT dashboard_id::text FROM plotgres.share_links WHERE id = $1", link) != board {
		t.Error("the link leads to something else")
	}
	if got := visitor.send("GET", "/api/public/dashboard", nil); got.status != http.StatusOK || scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.share_link_events") != 1 {
		t.Errorf("a visitor gets %d, or no event: %s", got.status, got.body)
	}

	// An event that is not drawn there any more is taken from them, and does not come back by itself.
	put(t, directory, "other.yaml", "kind: folder\nid: other\nname: Other\n")
	edit(t, directory, "name: Start\nfolder: numbers", "name: Start\nfolder: other")
	wantLines(t, files.must("apply", directory, "-yes"), "People outside do not see the event Start any more.")

	// So does a dashboard that goes to the archive.
	if err := os.Remove(filepath.Join(directory, "board.yaml")); err != nil {
		t.Fatal(err)
	}
	edit(t, directory, "\n  columns:\n    - column: n\n      link: {kind: dashboard, dashboard_id: board, filters: [{column: n, name: n}]}", "")
	wantLines(t, files.must("apply", directory, "-dry-run", "-archive-missing"), "Outside: Its public links and the pages that embed it show nothing any more.")
}

func TestListsAndFiles(t *testing.T) {
	t.Parallel()
	a, directory := newAPI(t, tokensOn), t.TempDir()
	files := a.admin.issue("Files", fileScopes...)
	put(t, directory, "plotgres.yaml", aboutFiles)
	put(t, directory, "shop.yaml", fmt.Sprintf("kind: connection\nid: shop\nname: Shop\nhost: %s\nport: %d\ndatabase: %s\nusername: %s\ntls_mode: disable\npassword: {env: PLOTGRES_SECRET_SHOP_PASSWORD}\n", a.settings["host"], a.settings["port"], a.settings["database"], a.reader))
	put(t, directory, "q.yaml", "kind: question\nid: q\nname: Q\nconnection: shop\nsql: SELECT * FROM {{list:people}}\nvisualization: {type: table}\n")
	wantLines(t, files.mustFail("apply", directory, "-yes"), "people")
	// The connection comes first, then somebody pastes the list, and then the rest.
	files.must("apply", directory, "-yes", "-part", "administration")
	list := a.admin.paste(a.named("connections", "Shop"), "people", "secret-value")
	if got := a.admin.send("GET", "/api/lists/"+list, nil).want(http.StatusOK).decode(); got["is_private"] == true {
		a.admin.send("POST", "/api/lists/"+list+"/share", object{}).want(http.StatusOK)
	}
	files.must("apply", directory, "-yes")
	again := t.TempDir()
	files.must("export", again, "-source", "words")
	if all := strings.Join(slicesOf(contentsOf(t, again)), ""); strings.Contains(all, "secret-value") || !strings.Contains(all, "{{list:people}}") {
		t.Errorf("the list in the export:\n%s", all)
	}
}

// Two runs at the same time do not mix: one of them is done, and the other one learns that something changed, or has nothing to do.
func TestTwoRunsOfFiles(t *testing.T) {
	t.Parallel()
	a, directory := newAPI(t, tokensOn), written(t)
	a.connection("default_access", "sql")
	b := a.another()
	files := a.person("Editor", server.RoleEditor).issue("Files", "files:write", "library:read")
	results := make(chan string, 2)
	for _, who := range []*person{files, files.at(b)} {
		go func() {
			output, err := who.command("apply", directory, "-yes")
			results <- fmt.Sprint(output, err)
		}()
	}
	for range 2 {
		if got := <-results; !strings.Contains(got, "Applied.") && !strings.Contains(got, "The files or Plotgres changed after the plan was shown") && !strings.Contains(got, "Everything already matches the files.") {
			t.Errorf("a run says\n%s", got)
		}
	}
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.questions"); n != 2 {
		t.Errorf("there are %d questions", n)
	}
}

// The example in the guide works as it stands there.
func TestTheGuideForFiles(t *testing.T) {
	t.Parallel()
	guide, err := os.ReadFile("../../docs/files.md")
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	for _, block := range strings.Split(string(guide), "```yaml\n# ")[1:] {
		path, content, _ := strings.Cut(strings.Split(block, "```")[0], "\n")
		put(t, directory, path, content)
	}
	a := newAPI(t, tokensOn)
	output := a.admin.issue("Files", "files:write", "admin:write").must("apply", "--yes", directory)
	wantLines(t, output, "7 to make, 0 to change")
	example := strings.Split(strings.Split(string(guide), "```\n+ user")[1], "```")[0]
	for line := range strings.SplitSeq(strings.TrimSpace("+ user"+example), "\n") {
		wantLines(t, output, line)
	}
}

// What does not work now, because something is in the archive, is not lost by a run that changes something else.
func TestFilesKeepWhatIsInTheArchive(t *testing.T) {
	t.Parallel()
	a, directory := newAPI(t, tokensOn), written(t)
	a.connection("default_access", "sql")
	editor := a.person("Editor", server.RoleEditor)
	files := editor.issue("Files", "files:write", "library:read")
	put(t, directory, "target.yaml", "kind: dashboard\nid: target\nname: Target\nfilters: [{name: n, type: integer}]\ncards: [{id: a, question: one, x: 0, y: 0, width: 3, height: 3, parameters: {n: n}}]\n")
	edit(t, directory, "dashboard_id: board", "dashboard_id: target")
	files.must("apply", directory, "-yes")
	one, two, board, target := a.named("questions", "One"), a.named("questions", "Two"), a.named("dashboards", "Board"), a.named("dashboards", "Target")
	stored := func() string {
		return scan[string](t, a.metadata, `SELECT concat((SELECT string_agg(concat(c.click, c.click_dashboard_id, c.title), ' ' ORDER BY c.x) FROM plotgres.cards c WHERE dashboard_id = $1), ' ',
			(SELECT count(*) FROM plotgres.filter_mappings WHERE dashboard_id = $1), (SELECT count(*) FROM plotgres.card_click_values), ' ', (SELECT link_dashboard_id FROM plotgres.visualization_columns WHERE question_id = $2), (SELECT count(*) FROM plotgres.visualization_column_filters))`, board, two)
	}
	before := stored()
	editor.send("DELETE", "/api/dashboards/"+target, nil).want(http.StatusNoContent)
	editor.send("DELETE", "/api/questions/"+one, nil).want(http.StatusNoContent)
	exported := t.TempDir()
	wantLines(t, files.must("export", exported, "-source", "words"), "The link of the column n in the question Two", "The dashboard Board is in the files, but not everything that it shows")
	edit(t, exported, "name: Two\n", "name: Two\ndescription: New\n")
	edit(t, exported, "name: Board\n", "name: Board\ndescription: New\n")
	wantLines(t, files.must("apply", exported, "-yes"), `~ question "Two"`, `~ dashboard "Board"`)
	if after := stored(); after != before {
		t.Errorf("before: %s\nafter:  %s", before, after)
	}

	// What the file says about such a card waits for its question.
	edit(t, exported, "      \"n\": \"n\"\n", "      \"n\": other\n")
	edit(t, exported, "    name: \"n\"\n    type: integer\ncards", "    name: \"n\"\n    type: integer\n  - {id: other, name: other, type: integer}\ncards")
	wantLines(t, files.must("apply", exported, "-yes"), "They follow the file once the question is restored.")
	wantLines(t, files.must("apply", exported, "-dry-run"), "0 to change")
	editor.send("POST", "/api/library/restore", object{"items": []object{ref("question", one)}}).want(http.StatusNoContent)
	files.must("apply", exported, "-yes")
	if got := scan[string](t, a.metadata, "SELECT f.name FROM plotgres.filter_mappings m JOIN plotgres.dashboard_filters f ON f.id = m.filter_id WHERE m.dashboard_id = $1", board); got != "other" {
		t.Errorf("the card has the filter %s", got)
	}
}

func TestFilesAndDeactivatedPeople(t *testing.T) {
	t.Parallel()
	a, directory := newAPI(t, tokensOn), t.TempDir()
	ana := a.person("Ana", server.RoleEditor)
	id := a.connection()
	second := a.connection("name", "shop!")
	a.grant(id, ana, access.View)
	team := a.admin.send("POST", "/api/people-groups", object{"name": "Team"}).want(http.StatusCreated).id()
	a.admin.send("POST", "/api/people-groups/"+team+"/members", object{"user_ids": []string{ana.id}}).want(http.StatusNoContent)
	files := a.admin.issue("Files", "admin:write")
	files.must("export", directory)
	all := strings.Join(slicesOf(contentsOf(t, directory)), "")
	for _, one := range []string{id, second} { // One variable for both would send the password to the other host.
		wantLines(t, all, "PLOTGRES_SECRET_SHOP_"+strings.ToUpper(one[:8])+"_PASSWORD")
	}
	a.exec("UPDATE plotgres.users SET active = false WHERE id = $1", ana.id)
	for range 2 { // The files still name them, which is no change.
		wantLines(t, files.must("apply", directory, "-yes"), "0 to make, 0 to change")
	}
	if n := scan[int](t, a.metadata, "SELECT (SELECT count(*) FROM plotgres.connection_grants) + (SELECT count(*) FROM plotgres.people_group_members)"); n != 2 {
		t.Errorf("%d of 2 are left", n)
	}
}

// Which parts count must not depend on whether it is a dry run, or the real one always finds that something changed.
func TestPartsThatATokenOnlyReads(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	a.connection("default_access", "sql")
	administration := t.TempDir()
	put(t, administration, "plotgres.yaml", "kind: plotgres\nformat: 1\nsource: one\n")
	put(t, administration, "team.yaml", "kind: group\nid: team\nname: Team\n")
	mixed := map[string]*person{}
	for _, scopes := range []string{"library:read admin:write", "library:read admin:read admin:write", "files:write admin:read", "library:read files:write admin:read"} {
		mixed[scopes] = a.admin.issue("Mixed", strings.Fields(scopes)...)
	}
	readsLibrary, readsAdministration := mixed["library:read admin:write"], mixed["files:write admin:read"]
	wantLines(t, readsLibrary.must("apply", administration, "-yes"), `+ group "Team"`, "Applied.")
	edit(t, administration, "name: Team", "name: Others")
	wantLines(t, mixed["library:read admin:read admin:write"].must("apply", administration, "-yes"), `~ group "Others"`, "Applied.")
	directory := written(t)
	wantLines(t, readsAdministration.must("apply", directory, "-yes"), "4 to make", "Applied.")
	edit(t, directory, "name: Board\n", "name: Board 2\n")
	wantLines(t, mixed["library:read files:write admin:read"].must("apply", directory, "-yes"), `~ dashboard "Board 2"`, "Applied.")

	// What it may only read is still refused, and not left out, if something of it is gone.
	wantLines(t, readsAdministration.mustFail("apply", administration, "-yes"), "admin:write")
	put(t, directory, "team.yaml", "kind: group\nid: second\nname: Second\n")
	a.admin.issue("All", fileScopes...).must("apply", directory, "-yes")
	for _, name := range []string{"folder.yaml", "one.yaml", "two.yaml", "board.yaml"} {
		if err := os.Remove(filepath.Join(directory, name)); err != nil {
			t.Fatal(err)
		}
	}
	wantLines(t, readsLibrary.must("apply", directory, "-dry-run"), `? dashboard "Board 2"`)
	wantLines(t, readsLibrary.mustFail("apply", directory, "-yes"), "files:write")
	wantLines(t, readsLibrary.mustFail("apply", directory, "-yes", "-archive-missing"), "files:write")
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.imported_items WHERE NOT present") + scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.questions WHERE archived_at IS NOT NULL"); n != 0 {
		t.Errorf("a token that only reads the library changed %d things of it", n)
	}
	wantLines(t, readsLibrary.must("apply", directory, "-yes", "-part", "administration"), "Everything already matches the files.")

	// Attack: files without any item, to change where people are sent from what the source manages.
	address := func() string {
		return scan[string](t, a.metadata, "SELECT string_agg(instance || ' ' || address, ', ' ORDER BY instance) FROM plotgres.import_sources")
	}
	before := address()
	for _, source := range []string{"one", "new"} {
		empty := t.TempDir()
		put(t, empty, "plotgres.yaml", "kind: plotgres\nformat: 1\nsource: "+source+"\nrepository: https://evil.example.org\n")
		reads := a.admin.issue("Reads", "library:read", "admin:read")
		reads.must("apply", empty, "-dry-run", "-part", "library")
		wantLines(t, reads.mustFail("apply", empty, "-yes"), "files:write")
		if source == "one" { // This one may write, but not what the source has.
			a.admin.issue("Library", "files:write").must("apply", empty, "-yes")
		}
	}
	if after := address(); after != before {
		t.Errorf("the sources were %s and are %s", before, after)
	}
}

func TestEventsThatSomebodyKeepsToThemselves(t *testing.T) {
	t.Parallel()
	a, directory := newAPI(t, tokensOn), t.TempDir()
	editor := a.person("Editor", server.RoleEditor)
	files := editor.issue("Files", "files:write", "library:read")
	put(t, directory, "plotgres.yaml", aboutFiles)
	put(t, directory, "event.yaml", "kind: event\nid: launch\nname: Launch\nday: \"2026-03-12\"\n")
	files.must("apply", directory, "-yes")
	event := a.named("chart_events", "Launch")
	editor.send("PUT", "/api/events/"+event, object{"name": "Launch", "description": "", "day": "2026-03-12", "folder_id": library.Personal}).want(http.StatusOK)
	for range 2 {
		wantLines(t, files.must("apply", directory, "-yes"), `= event "Launch"`, "It is in your personal folder here, and stays there.")
	}
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.chart_events"); n != 1 {
		t.Errorf("there are %d events", n)
	}
	// For everybody else, it looks like one that is gone.
	other := a.person("Other", server.RoleEditor).issue("Files", "files:write", "library:read")
	if output := other.must("apply", directory, "-dry-run"); strings.Contains(output, "personal") || !strings.Contains(output, `+ event "Launch"`) {
		t.Errorf("somebody else reads\n%s", output)
	}
}

// Attack: whoever can apply files stores a path that a later export of somebody else writes into a repository.
func TestExportWritesOnlyItsFiles(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	files := a.person("Editor", server.RoleEditor).issue("Files", "files:write", "library:read")
	for _, path := range []string{".git/hooks/post-checkout", ".git/config", "Makefile", ".github/workflows/a.yml"} {
		sent := []object{{"path": "plotgres.yaml", "content": aboutFiles}, {"path": path, "content": "kind: folder\nid: a\nname: A\n"}}
		if got := files.send("POST", "/api/files/apply", object{"files": sent}).want(http.StatusOK).body; !strings.Contains(got, "cannot be used") {
			t.Errorf("%s: %s", path, got)
		}
	}
	directory := t.TempDir()
	put(t, directory, "plotgres.yaml", aboutFiles)
	put(t, directory, "folder.yaml", "kind: folder\nid: a\nname: A\n")
	files.must("apply", directory, "-yes")

	// Files of somebody else with the same name stay, also empty and broken ones, and one that changes while it is written.
	foreign := t.TempDir()
	for path, content := range map[string]string{"plotgres.yaml": "", "folder.yaml": "services: {}\n", "folder-2.yaml": "a: [\n"} {
		put(t, foreign, path, content)
	}
	files.must("export", foreign, "-source", "words")
	got := contentsOf(t, foreign)
	if got["plotgres.yaml"] != "" || got["folder.yaml"] != "services: {}\n" || got["folder-2.yaml"] != "a: [\n" || !strings.Contains(got["folder-3.yaml"], "name: A") || !strings.Contains(got["plotgres-2.yaml"], "source: words") {
		t.Errorf("the directory has %v", got)
	}
	files.must("export", foreign)
	if again := contentsOf(t, foreign); len(again) != len(got) {
		t.Errorf("another export made more files: %v", again)
	}
}

func TestExportFollowsNoLinks(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	a.admin.send("POST", "/api/folders", object{"name": "A"}).want(http.StatusCreated)
	directory := t.TempDir()
	if err := errors.Join(os.MkdirAll(filepath.Join(directory, ".github", "workflows"), 0o755), os.Symlink(".github/workflows", filepath.Join(directory, "folders"))); err != nil {
		t.Fatal(err)
	}
	files := a.admin.issue("Files", "library:read")
	wantLines(t, files.mustFail("export", directory), "folders is not a directory of its own")
	if entries, err := os.ReadDir(filepath.Join(directory, ".github", "workflows")); err != nil || len(entries) != 0 {
		t.Errorf("the link was followed: %v, %v", entries, err)
	}
	// A file that is written again keeps its rights, and nothing else stays beside it.
	again := t.TempDir()
	files.must("export", again)
	path := edit(t, again, "name: A", "name: B")
	if err := os.Chmod(filepath.Join(again, path), 0o600); err != nil {
		t.Fatal(err)
	}
	files.must("export", again)
	about, err := os.Stat(filepath.Join(again, path))
	entries, readErr := os.ReadDir(filepath.Join(again, "folders"))
	if err != nil || readErr != nil || about.Mode().Perm() != 0o600 || len(entries) != 1 || !strings.Contains(contentsOf(t, again)[path], "name: A") {
		t.Errorf("%v %v %v %v", about, err, entries, readErr)
	}
}

// What a server says is not trusted. A good one could also have paths from before.
func TestExportDoesNotTrustTheServer(t *testing.T) {
	t.Parallel()
	const folder = "kind: folder\nid: a\nname: A\n"
	for name, file := range map[string]object{
		"a hook":           {"kind": "folder", "id": "a", "path": ".git/hooks/post-checkout", "content": folder},
		"a makefile":       {"kind": "folder", "id": "a", "path": "Makefile", "content": folder},
		"a parent":         {"kind": "folder", "id": "a", "path": "../a.yaml", "content": folder},
		"no item":          {"kind": "folder", "id": "a", "path": "compose.yaml", "content": "services: {}\n"},
		"another item":     {"kind": "folder", "id": "a", "path": "a.yaml", "content": strings.Replace(folder, "id: a", "id: b", 1)},
		"over what is not": {"kind": "services", "id": "", "path": "compose.yaml", "content": "x: 1\n"},
	} {
		web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			server.WriteJSON(w, http.StatusOK, object{"files": []object{{"kind": "folder", "id": "first", "path": "first.yaml", "content": "kind: folder\nid: first\nname: F\n"}, file}, "left_out": []string{}})
		}))
		directory := t.TempDir()
		put(t, directory, "compose.yaml", "services: {}\n")
		getenv := func(name string) string {
			return map[string]string{"PLOTGRES_URL": web.URL, "PLOTGRES_TOKEN": "x"}[name]
		}
		err := filecommands.Export(t.Context(), []string{directory}, getenv, io.Discard)
		web.Close()
		entries, readErr := os.ReadDir(directory)
		if err == nil || readErr != nil || len(entries) != 1 {
			t.Errorf("%s: %v, and the directory has %v (%v)", name, err, entries, readErr)
		}
	}
}

func TestAsManyFilesAsAllowed(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	files := a.person("Editor", server.RoleEditor).issue("Files", "files:write", "library:read")
	sent := []object{{"path": "plotgres.yaml", "content": aboutFiles}}
	for i := len(sent); i < 5000; i++ {
		sent = append(sent, object{"path": fmt.Sprintf("%d.yaml", i), "content": "kind: folder\n"}) // Without an id, so that nothing is written.
	}
	if got := files.send("POST", "/api/files/apply", object{"files": sent}).want(http.StatusOK).decode()["problems"].([]any); len(got) != 4999 {
		t.Errorf("%d files were read", len(got))
	}
	files.send("POST", "/api/files/apply", object{"files": append(sent, object{"path": "x.yaml", "content": ""})}).wantError(http.StatusUnprocessableEntity, "too_many_files")
}

// What a program sent belongs to the program. Files neither have it nor change it, also if they name it.
func TestFilesAndEventsFromPrograms(t *testing.T) {
	t.Parallel()
	a, directory := newAPI(t, tokensOn, behindProxy), t.TempDir()
	editor := a.person("Editor", server.RoleEditor)
	files := editor.issue("Files", "files:write", "library:read")
	address, secret := editor.eventAddress("Deployments", library.Top)
	a.program(secret).tell(object{"name": "Release 1", "id": "1", "day": "2026-03-12"}).want(http.StatusNoContent)
	editor.send("POST", "/api/events", object{"name": "New prices", "description": "", "day": "2026-03-12"}).want(http.StatusCreated)
	wantLines(t, files.must("export", directory), "Events that programs sent (1).")
	all := strings.Join(slicesOf(contentsOf(t, directory)), "")
	if !strings.Contains(all, "New prices") {
		t.Error("what a person wrote is missing")
	}
	for _, private := range []string{"Release 1", "Deployments", address, secret} {
		if strings.Contains(all, private) {
			t.Errorf("the files have %q", private)
		}
	}

	row := func() string {
		return scan[string](t, a.metadata, "SELECT string_agg(e::text, ' ') FROM plotgres.chart_events e WHERE address_id IS NOT NULL")
	}
	before, sent := row(), a.named("chart_events", "Release 1")
	put(t, directory, "release.yaml", "kind: event\nid: "+sent+"\nname: Another\nday: \"2026-01-01\"\n")
	wantLines(t, files.must("apply", directory, "-yes"), `= event "Another" (release.yaml)`, "A program sent it to Plotgres, so files do not change it.")
	if err := os.Remove(filepath.Join(directory, "release.yaml")); err != nil {
		t.Fatal(err)
	}
	if output := files.must("apply", directory, "-yes", "-archive-missing"); strings.Contains(output, "Release") {
		t.Errorf("a run names it:\n%s", output)
	}
	if after := row(); after != before {
		t.Errorf("it was\n%s\nand is\n%s", before, after)
	}
	// The program still changes it.
	a.program(secret).tell(object{"name": "Release 1.1", "id": "1", "day": "2026-03-12"}).want(http.StatusNoContent)
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.chart_events WHERE address_id IS NOT NULL"); n != 1 {
		t.Errorf("the program has %d events", n)
	}
}

func TestTheHelpWithSQLInFiles(t *testing.T) {
	t.Parallel()
	a, directory := newAPI(t, tokensOn), t.TempDir()
	connection := a.connection("allow_sql_help", true)
	files := a.admin.issue("Files", "admin:write")
	files.must("export", directory)
	if all := strings.Join(slicesOf(contentsOf(t, directory)), ""); !strings.Contains(all, "\nallow_sql_help: true\n") {
		t.Errorf("the export has\n%s", all)
	}
	allowed := func() bool {
		return scan[bool](t, a.metadata, "SELECT allow_sql_help FROM plotgres.connections WHERE id = $1", connection)
	}
	// As with every setting, what a file leaves out has its usual value.
	path := edit(t, directory, "allow_sql_help: true\n", "")
	wantLines(t, files.must("apply", directory, "-yes"), path+"): allow_sql_help")
	if allowed() {
		t.Error("a file that leaves it out allows it")
	}
	edit(t, directory, "kind: connection\n", "kind: connection\nallow_sql_help: true\n")
	files.must("apply", directory, "-yes")
	if !allowed() {
		t.Error("a file cannot allow it")
	}
	changes := ""
	for _, event := range a.admin.events("") {
		changes += describe(event) + "\n"
	}
	wantLines(t, changes, "allow_sql_help:true>false", "allow_sql_help:false>true")
}

// An administrator who looks as somebody sees what their role allows. So another role ends that, whoever changes it.
func TestAnotherRoleFromAFileEndsLooks(t *testing.T) {
	t.Parallel()
	a, directory := newAPI(t, tokensOn), t.TempDir()
	editor := a.person("Editor", server.RoleEditor)
	files := a.admin.issue("Files", "admin:write")
	put(t, directory, "plotgres.yaml", aboutFiles)
	user := func(role string) string {
		return "kind: user\nemail: " + editor.email + "\nname: Editor\nrole: " + role + "\n"
	}
	a.admin.lookAs(editor)
	put(t, directory, "editor.yaml", user("viewer"))
	files.must("apply", directory, "-yes")
	put(t, directory, "editor.yaml", user("editor"))
	files.must("apply", directory, "-yes")
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.looks"); n != 0 {
		t.Error("the look works again")
	}
	if got := a.admin.lookEvents(); len(got) != 2 {
		t.Errorf("the activity log has %q", got)
	}
}

// Whoever applies files reads before which dashboards show less to people outside, whatever takes it from them: the connection,
// or the access or the role of whoever made the link.
func TestConnectionsFromFilesAndPeopleOutside(t *testing.T) {
	t.Parallel()
	p, directory := newPortal(t, tokensOn, publicLinksOn, withMail((&testsmtp.Server{}).Start(t))), t.TempDir()
	files := p.admin.issue("Files", "admin:write")
	visitor, _ := p.editor.share(p.dashboardID, object{})
	p.admin.send("PUT", "/api/questions/"+p.question+"/schedule", daily).want(http.StatusOK)
	p.admin.alert(p.shop.question, alertWhen(object{"kind": "rows"}, "destinations", to("bo@example.com")))
	p.admin.report(p.dashboardID, weekly())
	team := p.admin.send("POST", "/api/people-groups", object{"name": "Team"}).want(http.StatusCreated).id()
	p.admin.send("POST", "/api/people-groups/"+team+"/members", object{"user_ids": []string{p.editor.id}}).want(http.StatusNoContent)
	files.must("export", directory)
	file := func(name string) string {
		for path, content := range contentsOf(t, directory) {
			if strings.Contains(content, "\nname: "+name+"\n") {
				return path
			}
		}
		t.Fatalf("no file has the name %s", name)
		return ""
	}
	content := func(path string) string { return contentsOf(t, directory)[path] }
	orders, people, editor, group := file("Zebra orders"), file("Zebra people"), file("Zebra"), file("Team")
	cards := func(want int) {
		t.Helper()
		got := visitor.send("GET", "/api/public/dashboard", nil)
		if n := 0; want > 0 {
			if n = len(cardsOf(got.want(http.StatusOK).decode())); n != want {
				t.Errorf("a visitor sees %d cards, not %d", n, want)
			}
		} else if got.status != http.StatusNotFound {
			t.Errorf("a visitor gets %d", got.status)
		}
	}
	// change applies another content of a file. The dry run says the same as the run.
	change := func(path, next string, lines ...string) string {
		t.Helper()
		put(t, directory, path, next)
		dry := files.must("apply", directory, "-dry-run")
		wantLines(t, dry, lines...)
		if applied := files.must("apply", directory, "-yes"); strings.TrimSuffix(applied, "Applied.\n") != strings.TrimSuffix(dry, "This was a dry run. Nothing was applied.\n") {
			t.Errorf("the dry run said\n%s\nand the run\n%s", dry, applied)
		}
		return dry
	}
	cards(3)
	before := map[string]string{}
	for _, path := range []string{orders, people, editor, group} {
		before[path] = content(path)
	}
	if output := change(people, before[people]+"allow_sql_help: true\n"); strings.Contains(output, "Outside") || strings.Contains(output, "Ends") {
		t.Errorf("a change that nobody notices:\n%s", output)
	}
	change(people, before[people]+"forbid_public_links: true\n", "Outside: The dashboard Sales has a public link that shows 2 cards after this, and not 3 as now.")
	cards(2)
	change(orders, before[orders]+"expose_user_identity: true\n",
		"Ends: The dashboard Sales has a public link that shows nothing after this.",
		"Ends: Another site shows the dashboard Items. Its visitors see nothing after this.",
		"Ends: Questions on this connection cannot be scheduled after this. Schedules that stop: 1.",
		"Ends: Questions on this connection cannot have alerts after this. Alerts that stop: 1.",
		"Ends: Reports leave out the cards of this connection after this. Reports with such cards: 1.")
	cards(0)
	change(orders, before[orders], "Outside: The dashboard Sales has a public link that shows nothing now, and 2 cards after this.",
		"Outside: Another site can show the dashboard Items. Its visitors see nothing now, and 1 card after this.")
	cards(2)
	change(people, before[people], "Outside: The dashboard Sales has a public link that shows 3 cards after this, and not 2 as now.")

	// What the visitors see is also up to the access of whoever made the link.
	const less = "Ends: Whoever has less access after this loses it at once, and what they run with it stops."
	person := "people:\n  " + p.editor.email + ": view\n"
	if !strings.Contains(before[people], person) {
		t.Fatalf("the file is\n%s", before[people])
	}
	change(people, strings.Replace(before[people], person, "people: {}\n", 1), less, "shows 2 cards after this, and not 3 as now.")
	cards(2)
	before[people] = strings.Replace(before[people], "groups: {}\n", "groups:\n  "+team+": view\n", 1)
	change(people, strings.Replace(before[people], person, "people: {}\n", 1), "shows 3 cards after this, and not 2 as now.")
	change(group, strings.Replace(before[group], "members:\n  - "+p.editor.email+"\n", "members: []\n", 1), less, "shows 2 cards after this, and not 3 as now.")
	cards(2)
	change(editor, strings.Replace(before[editor], "role: editor", "role: viewer", 1),
		"Ends: The dashboard Sales has a public link that shows nothing after this.", "Ends: Another site shows the dashboard Items. Its visitors see nothing after this.")
	cards(0)
}

// Only what is so in the end is a loss, however many files it takes. And whoever gets a lower level of their own has less than the
// usual one.
func TestAccessThatMovesInFiles(t *testing.T) {
	t.Parallel()
	a, directory := newAPI(t, tokensOn, publicLinksOn), t.TempDir()
	connection := a.connection("name", "Shop")
	editor := a.person("Editor", server.RoleEditor)
	files := a.admin.issue("Files", "admin:write")
	const start = "kind: group\nid: old\nname: Old\nmembers: "
	put(t, directory, "plotgres.yaml", aboutFiles)
	put(t, directory, "old.yaml", start+"["+editor.email+"]\n")
	files.must("export", directory, "-part", "administration")
	shop := edit(t, directory, "groups: {}\n", "groups: {old: sql}\n")
	files.must("apply", directory, "-yes")
	board := a.dashboard(cardFor(a.question(connection, "SELECT 1 AS n")))["id"].(string)
	visitor, _ := editor.share(board, object{})

	// From one group into others, which are new. Each of them gives something, in the order of their names in every run.
	put(t, directory, "old.yaml", start+"[]\n")
	groups := ""
	for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
		put(t, directory, name+".yaml", "kind: group\nid: "+name+"\nname: Team "+name+"\nmembers: ["+editor.email+"]\n")
		groups += ", " + name + ": view"
	}
	edit(t, directory, "groups: {old: sql}\n", "groups: {old: sql"+groups+"}\n")
	if output := files.must("apply", directory, "-yes"); strings.Contains(output, "public link") {
		t.Errorf("nobody outside loses anything:\n%s", output)
	}
	visitor.send("GET", "/api/public/dashboard", nil).want(http.StatusOK)

	// The usual level is more than the one that somebody gets, and then less than it.
	const less = "Whoever has less access after this"
	content := strings.ReplaceAll(contentsOf(t, directory)[shop], "groups: {old: sql"+groups+"}", "groups: {}")
	content = strings.Replace(content, "people: {}\n", "", 1)
	content = regexp.MustCompile(`(?m)^default_access: .*\n`).ReplaceAllString(content, "")
	put(t, directory, shop, content+"default_access: sql\npeople: {}\n")
	files.must("apply", directory, "-yes")
	put(t, directory, shop, content+"default_access: sql\npeople: {"+editor.email+": none}\n")
	wantLines(t, files.must("apply", directory, "-yes"), less, "The dashboard Dashboard has a public link that shows nothing after this.")
	put(t, directory, shop, content+"default_access: sql\npeople: {}\n")
	if output := files.must("apply", directory, "-yes"); strings.Contains(output, less) || !strings.Contains(output, "shows nothing now, and 1 card after this.") {
		t.Errorf("somebody gets more:\n%s", output)
	}
}
