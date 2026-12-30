package importing

import (
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/parameters"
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

func TestTreemaps(t *testing.T) {
	x := func(v questions.Visualization) string {
		if v.GroupColumn == nil {
			return *v.XColumn
		}
		return *v.XColumn + " > " + *v.GroupColumn
	}
	for name, test := range map[string]struct{ settings, want string }{
		"chosen":                     {`{"treemap.grouping": "shop", "treemap.sub_grouping": "kind", "treemap.value": "n"}`, "shop > kind"},
		"without a second level":     {`{"treemap.grouping": "kind", "treemap.sub_grouping": null, "treemap.value": "n"}`, "kind"},
		"as Metabase does by itself": {`{}`, "kind > shop"},
		"one column chosen":          {`{"treemap.grouping": "shop"}`, "shop > kind"},
	} {
		q := drawn(t, (&mbCard{Display: "treemap", Settings: raw(t, test.settings), Columns: []mbColumn{{Name: "kind", BaseType: "type/Text"}, {Name: "shop", BaseType: "type/Text"}, {Name: "n", BaseType: "type/Integer"}}}).convertChart)
		if v := q.Visualization; lines(v) != "treemap, n" || x(v) != test.want || len(q.Notes) > 0 {
			t.Errorf("%s: %+v, %+v", name, v, q.Notes)
		}
	}
	const columns = `"treemap.grouping": "shop", "treemap.value": "n"`
	formatted := metabaseChart(t, "treemap", `{`+columns+`, "treemap.decimal_places": 1, "column_settings": {"[\"name\",\"n\"]": {"prefix": "€"}}}`, "shop", "n")
	if v := formatted.Visualization; v.NumberPrefix != "€" || v.Decimals == nil || *v.Decimals != 1 {
		t.Errorf("the format is %+v", v)
	}
	for _, row := range []string{`{"key": "a", "name": "A", "originalName": "a"}`, `{"key": "a", "name": "a", "originalName": "a", "enabled": false}`} {
		metabaseChart(t, "treemap", `{`+columns+`, "treemap.rows": [`+row+`]}`, "shop", "n").says(t, "hidden or renamed")
	}
	if unknown := metabaseChart(t, "treemap", `{}`); unknown.Visualization.Type != questions.Table {
		t.Errorf("it is %+v", unknown.Visualization)
	}
}

func ringsOf(v questions.Visualization) string {
	return strings.Join(append([]string{*v.XColumn, *v.GroupColumn}, v.LevelColumns...), " > ")
}

func TestPiesWithRings(t *testing.T) {
	two := metabaseChart(t, "pie", `{"pie.dimension": ["region", "shop"], "pie.metric": "n", "column_settings": {"[\"name\",\"n\"]": {"prefix": "€"}}}`, "region", "shop", "n")
	if v := two.Visualization; lines(v) != "sunburst, n" || ringsOf(v) != "region > shop" || v.NumberPrefix != "€" || len(two.Notes) > 0 {
		t.Errorf("two rings: %+v, %+v", v, two.Notes)
	}
	three := metabaseChart(t, "pie", `{"pie.dimension": ["a", "b", "c"], "pie.metric": "n"}`, "a", "b", "c", "n").Visualization
	if ringsOf(three) != "a > b > c" {
		t.Errorf("three rings: %+v", three)
	}
	joined := &mbQuestion{foundQuestion: &foundQuestion{}}
	joined.Visualization = three
	joined.rename([]mbColumn{{Name: "b", Alias: "Shops__b"}, {Name: "c", Alias: "Kinds__c"}})
	if rings := ringsOf(joined.Visualization); rings != "a > Shops__b > Kinds__c" {
		t.Errorf("the rings of joined tables: %s", rings)
	}
	if one := metabaseChart(t, "pie", `{"pie.dimension": ["a"], "pie.metric": "n"}`, "a", "n").Visualization; lines(one) != "pie, n" || *one.XColumn != "a" {
		t.Errorf("one ring: %+v", one)
	}
}

func TestSunburstsOfRedash(t *testing.T) {
	convert := func(sql string) *foundQuestion {
		return drawn(t, func(q *foundQuestion) {
			q.SQL = sql
			rdVisualization{Type: "SUNBURST_SEQUENCE", Options: raw(t, `{}`)}.convert(q)
		})
	}
	three := convert(`SELECT region AS stage1, shop as "stage2", kind AS Stage3, count(*) AS value FROM sales GROUP BY 1, 2, 3`)
	if v := three.Visualization; lines(v) != "sunburst, value" || ringsOf(v) != "stage1 > stage2 > stage3" {
		t.Errorf("three stages: %+v", v)
	}
	three.says(t, "here the outer rings say NULL")
	for _, sql := range []string{"SELECT stage1, stage2, value FROM paths", `SELECT region stage1, shop "stage2", count(*) value FROM sales GROUP BY 1, 2`} {
		if v := convert(sql).Visualization; lines(v) != "sunburst, value" || ringsOf(v) != "stage1 > stage2" {
			t.Errorf("%s: %+v", sql, v)
		}
	}
	for _, sql := range []string{
		"SELECT stage1, stage2, value FROM paths WHERE stage3 IS NOT NULL",
		"WITH steps AS (SELECT a AS stage1, b AS stage2, c AS stage3, n AS value FROM t) SELECT s.stage1, /* , stage3 */ s.stage2, sum(s.value) AS value FROM steps s GROUP BY 1, 2 -- stage3",
		"SELECT coalesce(stage3, 'none') AS stage1, (SELECT max(stage3) FROM t) stage2, stage3 + 1, 5 AS value",
	} {
		if v := convert(sql).Visualization; lines(v) != "sunburst, value" || ringsOf(v) != "stage1 > stage2" {
			t.Errorf("%s: %+v", sql, v)
		}
	}
	// The chart is converted before the SQL is.
	r := &rdReader{questions: map[int]*rdQuestion{}, lists: map[int]string{}, sources: map[int]rdSource{1: {ID: 1, Type: "pg"}}}
	query := &rdQuery{ID: 5, SourceID: 1, Name: "Paths", Query: "SELECT a AS stage1, b AS stage2, n AS value FROM t WHERE a = '{{ a }}'", Visualizations: []rdVisualization{{ID: 1, Type: "SUNBURST_SEQUENCE"}}}
	if q := r.convert(query, map[int]bool{})[0]; q.Visualization.Type != questions.Sunburst || !strings.HasSuffix(q.SQL, "a = {{a}}") {
		t.Errorf("a query with a sunburst: %+v, %s", q.Visualization, q.SQL)
	}
	if five := convert("SELECT 1 AS stage1, 2 AS stage2, 3 AS stage3, 4 AS stage4, 5 AS stage5, 6 AS value"); ringsOf(five.Visualization) != "stage1 > stage2 > stage3 > stage4" {
		t.Errorf("five stages: %+v", five.Visualization)
	} else {
		five.says(t, "the inner four")
	}
	for name, sql := range map[string]string{
		"the other form": "SELECT id AS sequence, n AS stage, page AS node, count AS value FROM paths",
		"other letters":  `SELECT a AS "Stage1", b AS "Stage2", c AS value FROM t`,
		"only in texts":  "SELECT 'stage1', 'stage2' AS value FROM t -- stage1, stage2",
		"one stage":      "SELECT a AS stage1, b AS value FROM t", "no value": "SELECT a AS stage1, b AS stage2 FROM t", "everything": "SELECT * FROM paths",
		"only in a subquery": "WITH p AS (SELECT stage1, stage2, value FROM paths) SELECT * FROM p", "only a condition": "SELECT stage1, value FROM paths WHERE stage2 <> ''",
	} {
		q := convert(sql)
		if q.says(t, "It is a table here"); q.Visualization.Type != questions.Table {
			t.Errorf("%s: %+v", name, q.Visualization)
		}
	}
}

func TestWaterfalls(t *testing.T) {
	const columns = `"graph.dimensions": ["step"], "graph.metrics": ["amount"]`
	plain := metabaseChart(t, "waterfall", `{`+columns+`, "column_settings": {"[\"name\",\"amount\"]": {"prefix": "€"}}}`, "id", "step", "amount")
	if v := plain.Visualization; lines(v) != "waterfall, amount" || *v.XColumn != "step" || !v.ShowTotals || v.NumberPrefix != "€" || len(plain.Notes) > 0 {
		t.Errorf("the waterfall is %+v, %+v", v, plain.Notes)
	}
	if without := metabaseChart(t, "waterfall", `{`+columns+`, "waterfall.show_total": false}`, "step", "amount"); without.Visualization.ShowTotals {
		t.Error("it has a total")
	}
	metabaseChart(t, "waterfall", `{`+columns+`, "waterfall.increase_color": "#84BB4C"}`, "step", "amount").says(t, "Its colours are left out")
	metabaseChart(t, "waterfall", `{`+columns+`, "graph.show_goal": true}`, "step", "amount").says(t, "goal line is left out")
	named := metabaseChart(t, "waterfall", `{`+columns+`, "series_settings": {"amount": {"title": "Profit"}}, "graph.y_axis.title_text": "Euro"}`, "step", "amount")
	if named.says(t, "titles and the fixed range"); named.Visualization.Series[0].Label != "Profit" {
		t.Errorf("the series is %+v", named.Visualization.Series)
	}
	for scale, isSaid := range map[string]bool{"timeseries": true, "ordinal": false} {
		card := &mbCard{Display: "waterfall", Settings: raw(t, `{`+columns+`, "graph.x_axis.scale": "`+scale+`"}`), Columns: []mbColumn{{Name: "step", BaseType: "type/Date"}, {Name: "amount", BaseType: "type/Integer"}}}
		if q := drawn(t, card.convertChart); (len(q.Notes) > 0) != isSaid {
			t.Errorf("steps on an axis that is %s: %+v", scale, q.Notes)
		}
	}
	if guessed := metabaseChart(t, "waterfall", `{}`, "step", "n"); guessed.Visualization.Type != questions.Waterfall && guessed.Visualization.Type != questions.Table {
		t.Errorf("it is %+v", guessed.Visualization)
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

// What Plotgres would refuse is left out, which drawn checks.
func TestGaugesThatDoNotFit(t *testing.T) {
	metabaseChart(t, "gauge", `{"gauge.segments": [{"min": 5, "max": 5}, {"min": 1, "max": 2}, {"min": 1, "max": 4}]}`, "n")
	metabaseChart(t, "progress", `{"progress.goal": -4}`, "n")
	metabaseChart(t, "funnel", `{}`, "stage", "n")
}

func TestBoxPlots(t *testing.T) {
	q := metabaseChart(t, "boxplot", `{"graph.dimensions": ["shop", "kind"], "graph.metrics": ["total", "costs"], "boxplot.whisker_type": "min-max"}`, "shop", "kind", "total", "costs")
	if v := q.Visualization; lines(v) != "boxplot" || *v.XColumn != "shop" {
		t.Errorf("the boxes are %+v", v)
	}
	q.says(t, "one number")
	q.says(t, "ends of its whiskers")
	contains(t, q.SQL, `SELECT shop AS part, (total)::double precision AS value`)
	contains(t, q.SQL, "FROM (\nSELECT 1\n) AS result")
	contains(t, q.SQL, `part AS shop`)

	plotly := redashChart(t, "CHART", `{"globalSeriesType": "box", "columnMapping": {"shop": "x", "to\"tal": "y"}}`)
	if v := plotly.Visualization; lines(v) != "boxplot" || *v.XColumn != "shop" {
		t.Errorf("the boxes are %+v", v)
	}
	plotly.says(t, "PostgreSQL works out")
	contains(t, plotly.SQL, `("to""tal")::double precision`)
	if unknown := redashChart(t, "CHART", `{"globalSeriesType": "box", "columnMapping": {"shop": "x"}}`); unknown.Visualization.Type != questions.Table {
		t.Errorf("it is %+v", unknown.Visualization)
	}
}

// The SQL of somebody can end in many ways.
func TestBoxesOfAnySQL(t *testing.T) {
	x := "shop"
	for _, sql := range []string{"SELECT 1", "SELECT 1;", "SELECT 1 -- all", "SELECT 1; -- all\n", "WITH a AS (SELECT 1) SELECT * FROM a ;"} {
		q := &foundQuestion{SQL: sql, Visualization: questions.Visualization{Type: questions.Boxplot, XColumn: &x, Series: []questions.Series{{Column: "n"}}}}
		if q.workOutBoxes(); strings.Contains(q.SQL, ";") || !strings.Contains(q.SQL, "\n) AS result") {
			t.Errorf("%q becomes\n%s", sql, q.SQL)
		}
	}
}

func TestRegions(t *testing.T) {
	world := metabaseChart(t, "map", `{"map.type": "region", "map.region": "world_countries", "map.dimension": "country", "map.metric": "n"}`, "country", "n")
	if v := world.Visualization; lines(v) != "regions, n" || *v.XColumn != "country" || v.Combine != "sum" || len(world.Notes) > 0 {
		t.Errorf("the map is %+v, %+v", v, world.Notes)
	}
	states := metabaseChart(t, "map", `{"map.type": "region", "map.region": "us_states", "map.dimension": "state", "map.metric": "n"}`, "state", "n")
	if states.says(t, "Plotgres has only countries"); states.Visualization.Type != questions.Table {
		t.Errorf("the map is %+v", states.Visualization)
	}
	for name, place := range map[string]mbColumn{"by its meaning": {Name: "code", Semantic: "type/Country"}, "by its name": {Name: "Customer Country"}} {
		q := drawn(t, (&mbCard{Display: "map", Settings: raw(t, `{"map.type": "region"}`), Columns: []mbColumn{place, {Name: "n", BaseType: "type/Integer"}}}).convertChart)
		if q.says(t, "does not say which regions"); q.Visualization.Type != questions.Regions || *q.Visualization.XColumn != place.Name {
			t.Errorf("%s: %+v", name, q.Visualization)
		}
	}
	for text, place := range map[string]mbColumn{"Plotgres has only countries": {Name: "state", Semantic: "type/State"}, "does not say which regions": {Name: "area"}} {
		q := drawn(t, (&mbCard{Display: "map", Settings: raw(t, `{"map.type": "region"}`), Columns: []mbColumn{place, {Name: "n", BaseType: "type/Integer"}}}).convertChart)
		if q.says(t, text); q.Visualization.Type != questions.Table {
			t.Errorf("%s: %+v", place.Name, q.Visualization)
		}
	}
	countries := redashChart(t, "CHOROPLETH", `{"mapType": "countries", "keyColumn": "code", "targetField": "iso_a3", "valueColumn": "total"}`)
	if v := countries.Visualization; lines(v) != "regions, total" || *v.XColumn != "code" || len(countries.Notes) > 0 {
		t.Errorf("the map is %+v, %+v", v, countries.Notes)
	}
	if v := redashChart(t, "CHOROPLETH", `{"countryCodeColumn": "old", "valueColumn": "total"}`).Visualization; *v.XColumn != "old" {
		t.Errorf("the map is %+v", v)
	}
	redashChart(t, "CHOROPLETH", `{"mapType": "usa", "keyColumn": "code", "valueColumn": "total"}`).says(t, "Plotgres has only countries")
}

// The SQL of a box plot is another one than that of its rows, on which a list depends.
func TestBoxesThatGiveAList(t *testing.T) {
	x := "shop"
	box := func(id string) *foundQuestion {
		q := &foundQuestion{SQL: "SELECT shop, n FROM sales"}
		q.ID, q.Visualization = id, chart(questions.Boxplot)
		q.Visualization.XColumn, q.Visualization.Series = &x, []questions.Series{{Column: "n"}}
		q.Visualization.Columns = []questions.Column{{Column: "n", Hidden: true}}
		return q
	}
	listFrom := func(id string) []parameters.Parameter {
		return []parameters.Parameter{{Name: "shop", Choices: &parameters.Choices{From: parameters.FromQuestion, QuestionID: id}}}
	}
	alone, ofQuestion, ofDashboard := box("1"), box("2"), box("3")
	reader := &foundQuestion{SQL: "SELECT {{shop}}", Parameters: listFrom("2")}
	(&found{Questions: []*foundQuestion{alone, ofQuestion, ofDashboard, reader}, Dashboards: []*foundDashboard{{Filters: listFrom("3")}}}).workOutBoxes()
	if alone.says(t, "PostgreSQL works out"); alone.Visualization.Type != questions.Boxplot || !strings.Contains(alone.SQL, "percentile_cont") {
		t.Errorf("a box plot on its own: %+v\n%s", alone.Visualization, alone.SQL)
	}
	for _, q := range []*foundQuestion{ofQuestion, ofDashboard} {
		if q.says(t, "also gives the values of a list"); q.Visualization.Type != questions.Table || q.SQL != "SELECT shop, n FROM sales" || len(q.Visualization.Columns) != 1 || len(q.Notes) != 1 {
			t.Errorf("one with a list: %+v, %+v\n%s", q.Visualization, q.Notes, q.SQL)
		}
	}
}

func TestBoxesWarnOfNoColumnsOfTheirOwn(t *testing.T) {
	x := "shop"
	q := &foundQuestion{SQL: `SELECT s.name AS "shop", s.n AS "n" FROM s`}
	q.Visualization = chart(questions.Boxplot)
	q.Visualization.XColumn, q.Visualization.Series = &x, []questions.Series{{Column: "n"}}
	if q.checkNames(); len(q.Notes) > 0 {
		t.Errorf("it says %+v", q.Notes)
	}
	q.Visualization.Series[0].Column = "total"
	q.checkNames()
	q.says(t, `"total" can have another name`)
}

// A box has columns that are called so, and the result can have each name only once.
func TestBoxesByAColumnWithATakenName(t *testing.T) {
	for name, want := range map[string]string{"median": "median_2", "low": "low_2", "shop": "shop"} {
		q := metabaseChart(t, "boxplot", `{"graph.dimensions": ["`+name+`"], "graph.metrics": ["n"]}`, name, "n")
		if x := q.Visualization.XColumn; x == nil || *x != want {
			t.Errorf("%s: the boxes are named by %v", name, x)
		}
		contains(t, q.SQL, "SELECT "+name+" AS part")
		contains(t, q.SQL, "part AS "+want+",")
	}
}

// What the report says about boxes is wrong once there are none.
func TestTablesInPlaceOfBoxesSayNothingOfThem(t *testing.T) {
	card := &mbCard{Display: "boxplot", Settings: raw(t, `{"graph.dimensions": ["shop", "kind"], "graph.metrics": ["n"], "boxplot.whisker_type": "min-max"}`)}
	redash := rdVisualization{Type: "CHART", Options: raw(t, `{"globalSeriesType": "box", "columnMapping": {"shop": "x", "kind": "series", "n": "y"}}`)}
	for name, convert := range map[string]func(*foundQuestion){"Metabase": card.convertChart, "Redash": redash.convert} {
		q := &foundQuestion{SQL: "SELECT 1"}
		q.ID = "1"
		q.approximate("Something else.", "")
		convert(q)
		reader := &foundQuestion{Parameters: []parameters.Parameter{{Name: "shop", Choices: &parameters.Choices{From: parameters.FromQuestion, QuestionID: "1"}}}}
		(&found{Questions: []*foundQuestion{q, reader}}).workOutBoxes()
		if len(q.Notes) != 2 || q.Notes[0].Text != "Something else." || !strings.Contains(q.Notes[1].Text, "also gives the values of a list") {
			t.Errorf("%s says %+v", name, q.Notes)
		}
	}
}

func TestSankeyDiagrams(t *testing.T) {
	q := metabaseChart(t, "sankey", `{"sankey.source": "page", "sankey.target": "next", "sankey.value": "visits", "column_settings": {"[\"name\",\"visits\"]": {"suffix": " x"}}}`, "next", "page", "visits")
	if v := q.Visualization; lines(v) != "sankey, visits" || *v.XColumn != "page" || *v.GroupColumn != "next" || v.NumberSuffix != " x" {
		t.Errorf("the diagram is %+v", v)
	}
	// Without some of its settings, the columns are those that fit.
	card := &mbCard{Display: "sankey", Settings: raw(t, `{"sankey.target": "a"}`), Columns: []mbColumn{{Name: "a", BaseType: "type/Text"}, {Name: "b", BaseType: "type/Text"}, {Name: "n", BaseType: "type/Integer"}}}
	q = drawn(t, card.convertChart)
	if v := q.Visualization; lines(v) != "sankey, n" || *v.XColumn != "b" || *v.GroupColumn != "a" {
		t.Errorf("the diagram is %+v", v)
	}
	q.says(t, "the first ones that fit")
	metabaseChart(t, "sankey", `{"sankey.target": "a"}`, "a", "a", "a").says(t, "not known which columns")
	metabaseChart(t, "sankey", `{"sankey.source": "a"}`, "a").says(t, "not known which columns")
	redash := redashChart(t, "SANKEY", `{}`)
	if redash.Visualization.Type != questions.Table {
		t.Errorf("the diagram of Redash is %+v", redash.Visualization)
	}
	redash.says(t, "a column for each step")
}
