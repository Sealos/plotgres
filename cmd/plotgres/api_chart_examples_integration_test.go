//go:build integration

package main

import (
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/questions"
)

// TestChartExamples applies docs/examples/charts as docs/files.md says, to the shop of the demo, and runs every question. So the
// examples that people copy work with this version, and with every PostgreSQL that the tests have. Which kinds of charts need one
// is in TestKindsAreThoseOfTheWebApp of internal/questions.
func TestChartExamples(t *testing.T) {
	t.Parallel()
	const directory = "../../docs/examples/charts/"
	a := newAPI(t, tokensOn)
	shop, err := os.ReadFile("../../web/demo/src/shop.sql")
	if err != nil {
		t.Fatal(err)
	}
	tables, _, found := strings.Cut(string(shop), "CREATE ROLE ") // Roles are for the whole server, and other tests use it.
	if !found {
		t.Fatal("shop.sql makes no role any more")
	}
	a.execData(tables + "GRANT SELECT ON ALL TABLES IN SCHEMA public TO " + a.reader)
	a.connection("name", "Shop")
	owner := a.admin.issue("Files", fileScopes...)
	t.Log(owner.must("apply", "--yes", directory))
	if again := owner.must("apply", "--dry-run", directory); !strings.Contains(again, "Everything already matches the files.") {
		t.Errorf("applying them again changes something:\n%s", again)
	}

	values := map[string]string{"country": "Spain", "category": "Tea", "carrier": "Nordpost", "device": "Phone"}
	shown := map[string]bool{}
	for _, listed := range a.admin.send("GET", "/api/dashboards", nil).want(http.StatusOK).decode()["dashboards"].([]any) {
		board := a.admin.send("GET", "/api/dashboards/"+listed.(object)["id"].(string), nil).want(http.StatusOK).decode()
		for _, card := range cardsOf(board) {
			if question, ok := card["question"].(object); ok {
				shown[question["id"].(string)] = true
			}
		}
	}
	all := a.admin.send("GET", "/api/questions", nil).want(http.StatusOK).decode()["questions"].([]any)
	if len(all) < len(questions.ChartKinds()) {
		t.Errorf("there are only %d questions", len(all))
	}
	for _, listed := range all {
		id, name := listed.(object)["id"].(string), listed.(object)["name"].(string)
		if !shown[id] {
			t.Errorf("%s: it is on none of the dashboards, so nobody finds it in the demo", name)
		}
		question := a.admin.send("GET", "/api/questions/"+id, nil).want(http.StatusOK).decode()
		given := []object{{}}
		for _, p := range question["parameters"].([]any) {
			if value, ok := values[p.(object)["name"].(string)]; ok {
				given = append(given, object{p.(object)["name"].(string): value})
			}
		}
		for _, chosen := range given {
			result := parse(t, a.admin.send("POST", "/api/questions/"+id+"/run", object{"values": chosen}).want(http.StatusOK).body)
			if problem := result.failure(); problem != nil {
				t.Errorf("%s with %v: %v", name, chosen, problem)
				continue
			}
			if len(result.rows) == 0 {
				t.Errorf("%s with %v has no rows", name, chosen)
			}
			names := []string{}
			for _, column := range result.columns {
				names = append(names, column["name"].(string))
			}
			for _, column := range drawnColumns(question["visualization"].(object)) {
				if !slices.Contains(names, column) {
					t.Errorf("%s draws the column %s, and its result has %v", name, column, names)
				}
			}
		}
	}
}

// drawnColumns are those that a visualization names.
func drawnColumns(visualization object) (names []string) {
	for field, value := range visualization {
		if name, ok := value.(string); ok && strings.HasSuffix(field, "_column") {
			names = append(names, name)
		}
	}
	levels, _ := visualization["level_columns"].([]any)
	for _, level := range levels {
		names = append(names, level.(string))
	}
	for _, list := range []string{"series", "goals", "columns"} {
		entries, _ := visualization[list].([]any)
		for _, entry := range entries {
			if name, ok := entry.(object)["column"].(string); ok {
				names = append(names, name)
			}
		}
	}
	return names
}
