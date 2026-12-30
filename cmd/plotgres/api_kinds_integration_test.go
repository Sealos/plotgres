//go:build integration

package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/library"
)

// pricesByMaker asks how the prices of the items spread. The even ones are of maker 1, and cost 3, 6, 9, 12, 15 and 18.
var pricesByMaker = object{"source": items, "columns": []object{column("items", "maker_id")}, "box": column("items", "price")}

// TestBoxesAreQuestions goes through what every question can do: it is saved, run, exported, read by another one, and leads to
// the rows behind a box.
func TestBoxesAreQuestions(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	connection := a.connection()
	drawn := object{"type": "boxplot", "x_column": "maker_id", "series": []object{}, "y_max": 20}
	saved := a.admin.send("POST", "/api/questions", builtOn(connection, pricesByMaker, "visualization", drawn)).want(http.StatusCreated).decode()
	id := saved["id"].(string)
	if box := fmt.Sprint(saved["definition"].(object)["box"]); box != "map[alias:items column:price]" {
		t.Errorf("the box is saved as %s", box)
	}

	all := a.admin.send("POST", "/api/questions/"+id+"/run", object{"values": object{}}).want(http.StatusOK).body
	for _, part := range []string{`"title":"Median of price"`, `["1","3","6.75","10.5","14.25","18","{}","0","6"]`, `"row_count":2`} {
		if !strings.Contains(all, part) {
			t.Errorf("the answer lacks %s: %s", part, all)
		}
	}
	if csv := a.admin.send("POST", "/api/questions/"+id+"/export", object{"format": "csv", "values": object{}}).want(http.StatusOK).body; !strings.Contains(csv, "maker_id,low,q1,median,q3,high,outliers,outlier_count,value_count") {
		t.Errorf("the file: %s", csv)
	}
	reader := object{"source": object{"alias": "b", "question_id": id}, "columns": []object{column("b", "median", "aggregate", "maximum")}}
	a.admin.send("POST", "/api/connections/"+connection+"/builder/run", object{"definition": reader, "parameters": []object{}, "values": object{}}).want(http.StatusOK)

	part := object{"groups": []object{{"column": 0, "values": []string{"1"}}}}
	asked := object{"definition": pricesByMaker, "parameters": []object{}, "values": object{}, "behind": part}
	if rows := a.admin.send("POST", "/api/connections/"+connection+"/builder/run", asked).want(http.StatusOK).body; !strings.Contains(rows, `"row_count":6`) {
		t.Errorf("the rows behind a box: %s", rows)
	}
	next := a.admin.send("POST", "/api/connections/"+connection+"/builder/steps", object{"definition": pricesByMaker, "parameters": []object{}, "behind": part, "measure": 3}).want(http.StatusOK).decode()
	if next["compare"] != nil {
		t.Errorf("quartiles are compared: %v", next["compare"])
	}
	for _, step := range next["steps"].([]any) {
		if step.(object)["definition"].(object)["box"] == nil {
			t.Errorf("the box is gone in %v", step)
		}
	}
	for name, wrong := range map[string]object{
		"two groups": with(pricesByMaker, "columns", []object{column("items", "maker_id"), column("items", "state")}),
		"a text":     with(pricesByMaker, "box", column("items", "state")),
		"a sort":     with(pricesByMaker, "sorts", []object{{"column": 0}}),
	} {
		if status := a.admin.send("POST", "/api/questions", builtOn(connection, wrong)).status; status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", name, status)
		}
	}
	named := object{"definition": with(pricesByMaker, "columns", []object{column("items", "maker_id"), column("items", "state", "label", "State")}), "parameters": []object{}, "values": object{}}
	refused := a.admin.send("POST", "/api/connections/"+connection+"/builder/run", named)
	refused.wantError(http.StatusUnprocessableEntity, "invalid_definition")
	delete(named, "values")
	compiled := a.admin.send("POST", "/api/connections/"+connection+"/builder/compile", named)
	for path, got := range map[string]string{"run": refused.body, "compile": compiled.body} {
		if !strings.Contains(got, "can be split by one column only") {
			t.Errorf("%s says %s", path, got)
		}
	}
	a.admin.send("POST", "/api/questions", builtOn(connection, pricesByMaker, "visualization", with(drawn, "series", []object{{"column": "median", "label": ""}}))).want(http.StatusUnprocessableEntity)
}

// TestHistogramsAreQuestions does the same for groups of numbers. The prices are those of items, from 1 on.
func TestHistogramsAreQuestions(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	connection := a.connection()
	prices := object{"source": items, "columns": []object{}, "histogram": with(column("items", "price"), "width", 5)}
	drawn := object{"type": "histogram", "series": []object{}}
	saved := a.admin.send("POST", "/api/questions", builtOn(connection, prices, "visualization", drawn)).want(http.StatusCreated).decode()
	id := saved["id"].(string)
	if histogram := fmt.Sprint(saved["definition"].(object)["histogram"]); histogram != "map[alias:items column:price width:5]" {
		t.Errorf("the histogram is saved as %s", histogram)
	}
	asked := object{"definition": prices, "parameters": []object{}, "values": object{}}
	lines := strings.Split(strings.TrimSpace(a.admin.send("POST", "/api/questions/"+id+"/export", object{"format": "csv", "values": object{}}).want(http.StatusOK).body), "\r\n")
	if lines[0] != "bin_from,bin_to,value_count" || len(lines) < 3 {
		t.Fatalf("the file: %q", lines)
	}
	if all := a.admin.send("POST", "/api/questions/"+id+"/run", object{"values": object{}}).want(http.StatusOK).body; !strings.Contains(all, `"title":"From price"`) || !strings.Contains(all, `"title":"Number of rows"`) {
		t.Errorf("the titles: %s", all)
	}
	for _, line := range lines[1:] {
		bin := strings.Split(line, ",")
		group := func(at int) object {
			if bin[at] == "" {
				return object{"column": at, "empty": true}
			}
			return object{"column": at, "values": []string{bin[at]}}
		}
		part := object{"groups": []object{group(0), group(1)}}
		if rows := a.admin.send("POST", "/api/connections/"+connection+"/builder/run", with(asked, "behind", part)).want(http.StatusOK).body; !strings.Contains(rows, `"row_count":`+bin[2]) {
			t.Errorf("the rows behind %s: %s", line, rows)
		}
	}
	for name, wrong := range map[string]object{
		"a text":             with(prices, "histogram", column("items", "state")),
		"groups and a width": with(prices, "histogram", with(column("items", "price"), "width", 5, "groups", 5)),
		"a column":           with(prices, "columns", []object{column("items", "state")}),
		"a box plot":         with(prices, "box", column("items", "price")),
	} {
		if status := a.admin.send("POST", "/api/questions", builtOn(connection, wrong)).status; status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", name, status)
		}
	}
	a.admin.send("POST", "/api/questions", builtOn(connection, prices, "visualization", with(drawn, "x_column", "bin_from"))).want(http.StatusUnprocessableEntity)
}

// Programs write and read the new settings, and what they read can be written again.
func TestProgramsBuildGaugesFunnelsAndBoxes(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	a.createItems()
	connection := a.connection()
	token := a.sql(connection, "Owner").issue("Assistant", allScopes...)
	draft := object{"connection_id": connection, "folder_id": library.Personal}
	gauge := object{"type": "gauge", "series": []object{{"column": "score"}}, "y_min": 0, "y_max": 100,
		"ranges": []object{{"from": 0, "color": "red", "label": "Low"}, {"from": 50, "color": "green"}}, "goals": []object{{"value": 80}}}
	for name, made := range map[string]object{
		"gauge":   with(draft, "name", "Score", "sql", "SELECT 72 AS score", "visualization", gauge),
		"funnel":  with(draft, "name", "Steps", "sql", "SELECT 'Visit' AS step, 9 AS n", "visualization", object{"type": "funnel", "x_column": "step", "series": []object{{"column": "n"}}}),
		"box":     with(draft, "name", "Prices", "definition", pricesByMaker, "visualization", object{"type": "boxplot", "x_column": "maker_id"}),
		"sankey":  with(draft, "name", "Flows", "sql", "SELECT 'Home' AS page, 'Shop' AS next, 9 AS n", "visualization", object{"type": "sankey", "x_column": "page", "group_column": "next", "series": []object{{"column": "n"}}}),
		"treemap": with(draft, "name", "Areas", "sql", "SELECT 'North' AS region, 'Hats' AS product, 9 AS n", "visualization", object{"type": "treemap", "x_column": "region", "group_column": "product", "series": []object{{"column": "n"}}}),
		"sunburst": with(draft, "name", "Rings", "sql", "SELECT 'North' AS region, 'Hats' AS product, 'Web' AS channel, 9 AS n", "visualization",
			object{"type": "sunburst", "x_column": "region", "group_column": "product", "level_columns": []string{"channel"}, "series": []object{{"column": "n"}}}),
		"histogram": with(draft, "name", "Often", "definition", object{"source": items, "histogram": with(column("items", "price"), "groups", 8)}, "visualization", object{"type": "histogram"}),
		"waterfall": with(draft, "name", "Profit", "sql", "SELECT 'Sales' AS step, 9 AS n", "visualization", object{"type": "waterfall", "x_column": "step", "series": []object{{"column": "n"}}}),
		"no total":  with(draft, "name", "Changes", "sql", "SELECT 'Sales' AS step, 9 AS n", "visualization", object{"type": "waterfall", "x_column": "step", "show_totals": false, "series": []object{{"column": "n"}}}),
	} {
		id := token.does("create_question", made)["id"]
		read := token.does("get_question", object{"id": id})
		token.does("change_question", object{"id": id, "version": read["version"], "visualization": read["visualization"]})
		now := token.does("get_question", object{"id": id})
		if fmt.Sprint(now["visualization"], now["definition"]) != fmt.Sprint(read["visualization"], read["definition"]) {
			t.Errorf("%s: read %v, then %v", name, read, now)
		}
		// A waterfall has its total unless somebody says otherwise.
		if shown := a.admin.send("GET", fmt.Sprint("/api/questions/", id), nil).decode()["visualization"].(object)["show_totals"]; shown != (name == "waterfall") {
			t.Errorf("%s: show_totals is %v", name, shown)
		}
		if words := fmt.Sprint(read); name == "gauge" && !strings.Contains(words, "map[color:red from:0 label:Low]") || name == "box" && !strings.Contains(words, "box:map[") || name == "sunburst" && !strings.Contains(words, "level_columns:[channel]") {
			t.Errorf("%s: %s", name, words)
		}
	}
	token.refused("create_question", with(draft, "name", "Flows", "sql", "SELECT 'Home' AS page, 9 AS n", "visualization", object{"type": "sankey", "x_column": "page", "series": []object{{"column": "n"}}}), "where they end")
	token.refused("create_question", with(draft, "name", "Areas", "sql", "SELECT 9 AS n", "visualization", object{"type": "treemap", "series": []object{{"column": "n"}}}), "A treemap needs")
	for wrong, visualization := range map[string]object{
		"A sunburst needs":  {"type": "sunburst", "x_column": "a", "series": []object{{"column": "n"}}},
		"Only a sunburst":   {"type": "treemap", "x_column": "a", "group_column": "b", "level_columns": []string{"c"}, "series": []object{{"column": "n"}}},
		"at most two: with": {"type": "sunburst", "x_column": "a", "group_column": "b", "level_columns": []string{"c", "d", "e"}, "series": []object{{"column": "n"}}},
	} {
		token.refused("create_question", with(draft, "name", "Rings", "sql", "SELECT 9 AS n", "visualization", visualization), wrong)
	}
	token.refused("create_question", with(draft, "name", "Score", "sql", "SELECT 72 AS score", "visualization", with(gauge, "type", "kpi")), "Only a")
}
