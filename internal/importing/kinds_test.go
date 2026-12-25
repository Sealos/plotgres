package importing

import (
	"testing"

	"github.com/Sealos/plotgres/internal/questions"
)

func TestFunnels(t *testing.T) {
	plain := metabaseChart(t, "funnel", `{"funnel.dimension": "stage", "funnel.metric": "n", "funnel.rows": [{"key": "Buy", "enabled": false}]}`, "n", "stage")
	if v := plain.Visualization; lines(v) != "funnel, n" || *v.XColumn != "stage" || len(plain.Notes) > 0 {
		t.Errorf("the funnel is %+v, %+v", v, plain.Notes)
	}
	metabaseChart(t, "funnel", `{"funnel.dimension": "stage", "funnel.metric": "n", "funnel.order_dimension": "stage", "funnel.rows": [{"key": "Buy"}]}`, "stage", "n").
		says(t, "order of its steps")

	const options = `"stepCol": {"colName": "stage"}, "valueCol": {"colName": "users"}`
	sorted := redashChart(t, "FUNNEL", `{`+options+`}`)
	if sorted.says(t, "sorts the steps of its funnel by their numbers"); lines(sorted.Visualization) != "funnel, users" || *sorted.Visualization.XColumn != "stage" {
		t.Errorf("the funnel is %+v", sorted.Visualization)
	}
	if kept := redashChart(t, "FUNNEL", `{`+options+`, "autoSort": false}`); len(kept.Notes) > 0 {
		t.Errorf("it says %+v", kept.Notes)
	}
	redashChart(t, "FUNNEL", `{`+options+`, "autoSort": false, "sortKeyCol": {"colName": "at"}}`).says(t, "by a column")
	if unknown := redashChart(t, "FUNNEL", `{}`); unknown.Visualization.Type != questions.Table {
		t.Errorf("the funnel is %+v", unknown.Visualization)
	}
}

func TestGauges(t *testing.T) {
	full := metabaseChart(t, "gauge", `{"gauge.segments": [{"min": 50, "max": 100, "color": "#84BB4C", "label": "Good"}, {"min": 0, "max": 50, "color": "#ED6E6E", "label": ""}],
		"column_settings": {"[\"name\",\"score\"]": {"suffix": " %"}}}`, "score", "other")
	v := full.Visualization
	if lines(v) != "gauge, score" || *v.YMin != 0 || *v.YMax != 100 || v.NumberSuffix != " %" || len(full.Notes) > 0 {
		t.Errorf("the gauge is %+v, %+v", v, full.Notes)
	}
	if len(v.Ranges) != 2 || v.Ranges[0] != (questions.Range{From: 0, Color: "red"}) || v.Ranges[1] != (questions.Range{From: 50, Label: "Good", Color: "green"}) {
		t.Errorf("the ranges are %+v", v.Ranges)
	}
	for _, segments := range []string{
		`[{"min": 0, "max": 10, "color": "#ED6E6E"}, {"min": 20, "max": 30, "color": "#84BB4C"}]`,
		`[{"min": 0, "max": "goal", "color": "#ED6E6E"}, {"min": 20, "max": 30, "color": "#84BB4C"}]`,
		`[{"min": 0, "max": 10, "color": "#ED6E6E"}, {"min": 0, "max": 30, "color": "#84BB4C"}]`,
	} {
		metabaseChart(t, "gauge", `{"gauge.segments": `+segments+`}`, "score").says(t, "Some ranges of its gauge")
	}
	metabaseChart(t, "gauge", `{}`, "score").says(t, "Nobody chose the ranges")

	fixed := metabaseChart(t, "progress", `{"progress.value": "revenue", "progress.goal": 500}`, "at", "revenue")
	if v := fixed.Visualization; lines(v) != "gauge, revenue" || *v.YMax != 500 || *v.Goals[0].Value != 500 {
		t.Errorf("the gauge is %+v", v)
	}
	column := metabaseChart(t, "progress", `{"progress.value": "revenue", "progress.goal": "target"}`, "revenue", "target")
	if v := column.Visualization; v.YMax != nil || *v.Goals[0].Column != "target" {
		t.Errorf("the gauge is %+v", v)
	}
	metabaseChart(t, "progress", `{"progress.goal": {"type": "card", "id": 5}}`, "revenue").says(t, "without a goal")
}

// Whatever an import makes has to be something that Plotgres takes.
func TestImportedKindsCanBeSaved(t *testing.T) {
	for _, q := range []*foundQuestion{
		metabaseChart(t, "gauge", `{"gauge.segments": [{"min": 5, "max": 5}, {"min": 1, "max": 2}, {"min": 1, "max": 4}]}`, "n"),
		metabaseChart(t, "progress", `{"progress.goal": -4}`, "n"),
		metabaseChart(t, "funnel", `{}`, "stage", "n"),
	} {
		if err := q.Visualization.Check(); err != nil {
			t.Errorf("%+v: %v", q.Visualization, err)
		}
	}
}
