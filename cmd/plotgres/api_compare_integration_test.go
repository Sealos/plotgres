//go:build integration

package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

// What changed between two periods, from the menu to the parts, for whoever may explore the connection and nobody else.
func TestWhatChangedBetweenPeriods(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	a.modules.calendars.SetClock(func() time.Time { return time.Date(2026, 3, 9, 12, 0, 0, 0, time.UTC) })
	connection := a.connection()
	author, viewer := a.person("Author", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	a.grant(connection, author, access.Explore)
	a.grant(connection, viewer, access.View)
	path := "/api/connections/" + connection + "/builder/"
	definition := object{"source": items, "columns": []object{column("items", "made_at", "time_bucket", "month"), column("items", "price", "aggregate", "sum")},
		"filters": []object{column("items", "price", "operator", "greater", "parameter", "least")}}
	least := parameter("least", "number", "default_value", "1000")
	march := object{"groups": []object{{"column": 0, "values": []string{"2026-03-01 00:00:00+00"}}}}
	about := object{"definition": definition, "parameters": []object{least}}

	offered := author.send("POST", path+"steps", with(about, "behind", march, "measure", 1)).want(http.StatusOK).decode()["compare"].(object)
	columns := offered["columns"].([]any)
	if offered["with"] != "2026-02-01" || offered["today"] != "2026-03-09" || offered["tried"] != 1.0 || columns[0].(object)["title"] != "state" {
		t.Errorf("what can be compared is %v", offered)
	}
	body := with(about, "values", object{"least": "3"}, "compare", object{"part": march, "with": "2026-02-01", "measure": 1, "by": columns[0].(object)["field"]})
	want := func(limit string) string {
		return rowsOf(a.admin.run(connection, `SELECT state, 'f', sum(price) FILTER (WHERE made_at >= '2026-03-01Z'), sum(price) FILTER (WHERE made_at < '2026-03-01Z'), 1
			FROM items WHERE price > 3 AND made_at >= '2026-02-01Z' AND made_at < '2026-04-01Z' `+limit+`
			GROUP BY 1 ORDER BY abs(coalesce(sum(price) FILTER (WHERE made_at >= '2026-03-01Z'), 0) - coalesce(sum(price) FILTER (WHERE made_at < '2026-03-01Z'), 0)) DESC, 1`))
	}
	got := author.runAt(path+"run", body)
	if rowsOf(got) != want("") || len(got.rows) == 0 {
		t.Errorf("the parts are\n%s\nwant\n%s", rowsOf(got), want(""))
	}
	first := with(march, "first_days", 9)
	body["compare"].(object)["part"] = first
	if got := author.runAt(path+"run", body); rowsOf(got) != want(`AND extract(day FROM made_at AT TIME ZONE 'UTC') <= 9`) {
		t.Errorf("the parts of the first days are\n%s", rowsOf(got))
	}

	// Nobody reads in the history what was pressed.
	last := author.history("/api/executions")[0]
	if sql := last["sql"].(string); last["question"] != nil || !strings.Contains(sql, "{{clicked_1}}") || strings.Contains(sql, "2026-0") {
		t.Errorf("the history has %v", last)
	}
	question := author.build(connection, definition, "parameters", []object{least})
	author.runAt(path+"run", with(body, "question_id", question))
	if last := author.history("/api/executions")[0]; last["question"] != nil {
		t.Errorf("the history has a comparison as a run of the question: %v", last)
	}

	for name, wrong := range map[string]object{
		"nothing":          {},
		"another field":    {"part": march, "with": "2026-02-01", "measure": 1, "by": object{"alias": "items", "column": "gone"}},
		"a group":          {"part": march, "with": "2026-02-01", "measure": 0, "by": object{"alias": "items", "column": "state"}},
		"too many days":    {"part": with(march, "first_days", 100_000), "with": "2026-02-01", "measure": 1, "by": object{"alias": "items", "column": "state"}},
		"no date at all":   {"part": object{}, "with": "2026-02-01", "measure": 1, "by": object{"alias": "items", "column": "state"}},
		"SQL as a field":   {"part": march, "with": "2026-02-01", "measure": 1, "by": object{"alias": "items", "column": `state"; DROP TABLE items; --`}},
		"the same period":  {"part": march, "with": "2026-03-01 00:00:00+00", "measure": 1, "by": object{"alias": "items", "column": "state"}},
		"no such position": {"part": march, "with": "2026-02-01", "measure": 99, "by": object{"alias": "items", "column": "state"}},
	} {
		if got := author.send("POST", path+"run", with(body, "compare", wrong)); got.status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", name, got.status, got.body)
		}
	}
	author.send("POST", path+"run", with(body, "behind", march)).wantError(http.StatusUnprocessableEntity, "invalid_definition")
	// A date that is none is a value, so PostgreSQL refuses it.
	if got := author.runAt(path+"run", with(body, "compare", object{"part": march, "with": "'; DROP TABLE items; --", "measure": 1, "by": object{"alias": "items", "column": "state"}})); got.failure() == nil {
		t.Errorf("a period that is none gave %v", rowsOf(got))
	}

	// An average has nothing to offer.
	average := with(about, "definition", with(definition, "columns", []object{definition["columns"].([]object)[0], column("items", "price", "aggregate", "average")}))
	if got := author.send("POST", path+"steps", with(average, "behind", march, "measure", 1)).want(http.StatusOK).decode(); got["compare"] != nil {
		t.Errorf("an average can be compared: %v", got["compare"])
	}

	for _, what := range []string{"run", "export"} {
		viewer.send("POST", path+what, body).wantError(http.StatusForbidden, "forbidden")
	}
	a.grant(connection, author, access.View)
	author.send("POST", path+"run", body).wantError(http.StatusForbidden, "forbidden")
}
