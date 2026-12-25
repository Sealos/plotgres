//go:build integration

package main

import (
	"net/http"
	"strings"
	"testing"
)

// returningMakers asks which makers of the items come back, with a period as a parameter.
var returningMakers = object{"source": items, "columns": []object{},
	"cohort":  object{"who": column("items", "maker_id"), "time": column("items", "made_at"), "period": "month", "periods": 3},
	"filters": []object{column("items", "made_at", "operator", "in_period", "parameter", "days")}}

// TestCohortsAreQuestions goes through what every question can do: it is saved, run, filtered, exported, copied, stored and read by
// another one.
func TestCohortsAreQuestions(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	connection := a.connection()
	days := []object{parameter("days", "period")}
	drawn := object{"type": "cohort", "series": []object{{"column": "percent", "label": ""}}}
	body := builtOn(connection, returningMakers, "parameters", days, "visualization", drawn)
	saved := a.admin.send("POST", "/api/questions", body).want(http.StatusCreated).decode()
	id := saved["id"].(string)

	// Items 1 to 12 are made every 10 days from 25 January on, by two makers in turn.
	run := func(values object) string {
		t.Helper()
		return a.admin.send("POST", "/api/questions/"+id+"/run", object{"values": values}).want(http.StatusOK).body
	}
	all := run(object{})
	for _, part := range []string{`"title":"First month"`, `"period":"month"`, `"title":"Months later"`, `"2026-01-01"`, `"row_count":6`} {
		if !strings.Contains(all, part) {
			t.Errorf("the answer lacks %s: %s", part, all)
		}
	}
	if none := run(object{"days": "2026-03-01..2026-03-31"}); !strings.Contains(none, `"row_count":0`) {
		t.Errorf("nobody came for the first time in March: %s", none)
	}
	if one := run(object{"days": "2026-02-01..2026-02-28"}); strings.Contains(one, `"2026-01-01"`) || !strings.Contains(one, `"row_count":3`) {
		t.Errorf("the cohort of February: %s", one)
	}
	csv := a.admin.send("POST", "/api/questions/"+id+"/export", object{"format": "csv", "values": object{}}).want(http.StatusOK).body
	if !strings.HasPrefix(csv, "cohort,people_in_cohort,periods_later,people,percent,is_over\r\n") && !strings.HasPrefix(csv, "\ufeffcohort,") && !strings.HasPrefix(csv, "cohort,people_in_cohort") {
		t.Errorf("the file: %s", csv)
	}

	compiled := a.admin.send("POST", "/api/connections/"+connection+"/builder/compile", object{"definition": returningMakers, "parameters": days}).want(http.StatusOK).decode()
	if sql, _ := compiled["sql"].(string); !strings.Contains(sql, "{{days.start}}") || !strings.Contains(sql, "WITH visits AS") {
		t.Errorf("the SQL: %v", compiled)
	}
	reader := object{"source": object{"alias": "c", "question_id": id}, "columns": []object{column("c", "percent", "aggregate", "average")}}
	a.admin.send("POST", "/api/connections/"+connection+"/builder/run", object{"definition": reader, "parameters": []object{}, "values": object{}}).want(http.StatusOK)

	// Nothing leads further from a cell yet.
	behind := object{"definition": returningMakers, "parameters": days, "values": object{}, "behind": object{"groups": []object{{"column": 0, "values": []string{"2026-01-01"}}}}}
	a.admin.send("POST", "/api/connections/"+connection+"/builder/run", behind).want(http.StatusUnprocessableEntity)
	compare := object{"definition": returningMakers, "parameters": days, "values": object{},
		"compare": object{"part": behind["behind"], "with": "2026-02-01", "measure": 3, "by": column("items", "state")}}
	for _, path := range []string{"run", "export"} {
		refused := a.admin.send("POST", "/api/connections/"+connection+"/builder/"+path, compare)
		refused.wantError(http.StatusUnprocessableEntity, "invalid_definition")
		if !strings.Contains(refused.body, "cannot be compared with another period, because the same person comes in several") {
			t.Errorf("%s says %s", path, refused.body)
		}
	}
	delete(behind, "values")
	behind["measure"] = 3
	if next := a.admin.send("POST", "/api/connections/"+connection+"/builder/steps", behind).want(http.StatusOK).decode(); len(next["steps"].([]any)) != 0 || next["compare"] != nil {
		t.Errorf("next steps: %v", next)
	}

	for name, wrong := range map[string]object{
		"an axis": {"type": "cohort", "x_column": "cohort", "series": drawn["series"]}, "another value": {"type": "cohort", "series": []object{{"column": "is_over", "label": ""}}}, "no value": {"type": "cohort", "series": []object{}},
		"a pie": {"type": "pie", "x_column": "cohort", "series": drawn["series"]}, "a key figure": {"type": "kpi", "series": drawn["series"]},
		"a stack": {"type": "bar", "x_column": "periods_later", "group_column": "cohort", "stacked": true, "series": drawn["series"]},
	} {
		if status := a.admin.send("POST", "/api/questions", with(body, "visualization", wrong)).status; status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", name, status)
		}
	}
}
