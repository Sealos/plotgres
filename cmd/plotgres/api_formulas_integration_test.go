//go:build integration

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

// grossSales has formulas of each kind, and filters in groups.
var grossSales = object{
	"source": items,
	"formulas": []object{
		{"name": "width", "operands": []object{
			column("items", "details", "json_path", []string{"size", "width"}, "json_type", "number", "json_lenient", true, "empty_as_zero", true), {"operator": "plus", "number": "1.50"}}},
		{"name": "gross", "operands": []object{column("items", "price"), {"operator": "times", "number": "1.19"}, {"operator": "divide", "formula": "width"}}},
	},
	"columns": []object{column("items", "state"), {"formula": "gross", "aggregate": "sum", "label": "Gross"}, {"formula": "width", "aggregate": "maximum"}},
	"filters": []object{
		{"formula": "gross", "operator": "greater", "parameter": "least", "group": 1},
		column("items", "state", "operator", "equals", "operands", []string{"sold"}, "group", 1),
		column("items", "id", "operator", "less", "operands", []string{"3"}),
	},
	"match_any": true,
	"sorts":     []object{{"column": 0}},
}

func TestQuestionWithFormulas(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	author, viewer := a.person("Author", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	a.grant(id, author, access.Explore)
	a.grant(id, viewer, access.View)
	least := object{"name": "least", "label": "", "type": "number", "default_value": "1", "required": false}

	created := author.send("POST", "/api/questions", builtOn(id, grossSales, "parameters", []object{least})).want(http.StatusCreated)
	path := "/api/questions/" + created.id()
	encoded, err := json.Marshal(grossSales)
	if err != nil {
		t.Fatal(err)
	}
	got := author.send("GET", path, nil).want(http.StatusOK).decode()["definition"]
	if want := (answer{t: t, body: string(encoded)}).decode(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("definition = %v\nwant %v", got, want)
	}
	for value, condition := range map[string]string{"1": "id < 3 OR gross > 1 AND state = 'sold'", "": "id < 3 OR state = 'sold'"} {
		want := rowsOf(a.admin.run(id, `
			SELECT state, sum(gross), max(width) FROM (
				SELECT *, price * 1.19 / width AS gross FROM (SELECT *, (details #>> '{size,width}')::numeric + 1.50 AS width FROM items) AS a) AS b
			WHERE `+condition+` GROUP BY 1 ORDER BY 1`))
		values := object{"least": value}
		if value == "" {
			values["least"] = nil
		}
		if r := viewer.runAt(path+"/run", object{"values": values}); r.failure() != nil || want == "" || rowsOf(r) != want {
			t.Errorf("with %q:\n%s\nwant\n%s\n%v", value, rowsOf(r), want, r.last)
		} else if r.columns[1]["name"] != "Gross" || r.columns[2]["title"] != "Maximum of width" {
			t.Errorf("columns = %v", r.columns)
		}
	}
	// A repeated save replaces all of it.
	author.send("PUT", path, builtOn(id, grossSales, "parameters", []object{least}, "version", 1, "name", "Again")).want(http.StatusOK)
	author.send("PUT", path, builtOn(id, countItems, "version", 2)).want(http.StatusOK)
	if left := scan[int](t, a.metadata, "SELECT (SELECT count(*) FROM plotgres.builder_formulas) + (SELECT count(*) FROM plotgres.builder_formula_operands)"); left != 0 {
		t.Errorf("%d rows are left", left)
	}

	compiled := author.send("POST", "/api/connections/"+id+"/builder/compile", object{"definition": with(countItems, "formulas", []object{
		{"name": "gross", "operands": []object{column("items", "price"), {"operator": "times", "number": "1; SELECT 1"}}}})}).want(http.StatusOK)
	if problems := compiled.decode()["problems"].([]any); len(problems) != 1 || problems[0].(object)["part"] != "formulas[0].operands[1].number" {
		t.Errorf("compiled = %s", compiled.body)
	}
}
