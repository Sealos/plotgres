package importing

import (
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/questions"
)

func raw(t *testing.T, text string) settings {
	t.Helper()
	var s settings
	if err := json.Unmarshal([]byte(text), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// drawn converts a chart, and makes sure that Plotgres accepts it and that looking at it changes nothing: a second import
// would take that for a change.
func drawn(t *testing.T, convert func(q *foundQuestion)) *foundQuestion {
	t.Helper()
	q := &foundQuestion{SQL: "SELECT 1"}
	q.Name = "Chart"
	convert(q)
	q.workOutBoxes()
	before := hashOf(q.Visualization)
	if err := q.draft().Check(); err != nil {
		t.Errorf("Plotgres does not accept %+v: %v", q.Visualization, err)
	}
	if !slices.Equal(before, hashOf(q.Visualization)) {
		t.Errorf("the check changed %+v", q.Visualization)
	}
	return q
}

func metabaseChart(t *testing.T, display, options string, columns ...string) *foundQuestion {
	t.Helper()
	card := &mbCard{Display: display, Settings: raw(t, options)}
	for i, name := range columns {
		card.Columns = append(card.Columns, mbColumn{Name: name, ID: i + 1})
	}
	return drawn(t, card.convertChart)
}

func redashChart(t *testing.T, kind, options string) *foundQuestion {
	t.Helper()
	return drawn(t, rdVisualization{Type: kind, Options: raw(t, options)}.convert)
}

// lines writes the series as "a line, b right".
func lines(v questions.Visualization) string {
	parts := []string{string(v.Type)}
	for _, s := range v.Series {
		part := s.Column
		if s.AsLine {
			part += " line"
		}
		if s.RightAxis {
			part += " right"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, ", ")
}

func TestSeriesOfTwoKinds(t *testing.T) {
	const three = `"graph.dimensions": ["day"], "graph.metrics": ["a", "b", "c"]`
	for name, c := range map[string]struct {
		display, options, want, note string
	}{
		"a combo that nobody changed": {"combo", `{` + three + `}`, "bar, a line, b, c", "a second axis by itself"},
		"a combo with choices":        {"combo", `{` + three + `, "series_settings": {"a": {"display": "bar"}, "b": {"display": "line", "axis": "right"}}}`, "bar, a, b line right, c", "a second axis by itself"},
		"one on the left":             {"line", `{` + three + `, "series_settings": {"a": {"axis": "left"}}}`, "line, a, b, c", "a second axis by itself"},
		"all but the first chosen":    {"line", `{` + three + `, "series_settings": {"b": {"axis": "left"}, "c": {"axis": "right"}}}`, "line, a, b, c right", ""},
		"areas on each other":         {"area", `{` + three + `}`, "area, a, b, c", ""},
		"a second axis turned off":    {"line", `{` + three + `, "graph.y_axis.auto_split": false}`, "line, a, b, c", ""},
		"panels":                      {"line", `{` + three + `, "graph.split_panels": true}`, "line, a, b, c", "a panel of its own"},
		"only lines after all":        {"combo", `{` + three + `, "series_settings": {"b": {"display": "line"}, "c": {"display": "line", "axis": "right"}}}`, "line, a, b, c right", "a second axis by itself"},
		"bars on the right":           {"bar", `{` + three + `, "series_settings": {"b": {"axis": "right"}}}`, "bar, a, b, c", "bars have a second axis"},
		"a line in an area":           {"area", `{` + three + `, "series_settings": {"b": {"display": "line"}}}`, "line, a, b, c", "areas are lines"},
		"everything on the right":     {"line", `{` + three + `, "series_settings": {"a": {"axis": "right"}, "b": {"axis": "right"}, "c": {"axis": "right"}}}`, "line, a, b, c", ""},
		"groups":                      {"line", `{"graph.dimensions": ["day", "country"], "graph.metrics": ["a"], "series_settings": {"Italy": {"axis": "right"}}}`, "line, a", "second axis"},
		"a group as bars":             {"line", `{"graph.dimensions": ["day", "country"], "graph.metrics": ["a"], "series_settings": {"Italy": {"display": "bar"}}}`, "line, a", "another way"},
	} {
		t.Run(name, func(t *testing.T) {
			q := metabaseChart(t, c.display, c.options)
			if got := lines(q.Visualization); got != c.want {
				t.Errorf("it is %s", got)
			}
			if c.note != "" {
				q.says(t, c.note)
			} else if len(q.Notes) > 0 {
				t.Errorf("it says %+v", q.Notes)
			}
		})
	}

	both := metabaseChart(t, "combo", `{"graph.dimensions": ["day"], "graph.metrics": ["sold", "rate"], "graph.show_goal": true, "graph.goal_value": 90, "graph.goal_label": "Plan",
		"series_settings": {"sold": {"display": "bar"}, "rate": {"display": "line", "axis": "right"}},
		"column_settings": {"[\"name\",\"rate\"]": {"number_style": "percent"}, "[\"name\",\"sold\"]": {"prefix": "€"}}}`).Visualization
	if both.NumberPrefix != "€" || both.RightNumberStyle != "percent" || both.NumberStyle != "" || both.Goals[0].Label != "Plan" || *both.Goals[0].Value != 90 {
		t.Errorf("the axes are %+v", both)
	}
	metabaseChart(t, "bar", `{"graph.dimensions": ["day"], "graph.metrics": ["a"], "graph.show_goal": true, "stackable.stack_type": "normalized"}`).says(t, "goal line is left out")

	metabaseChart(t, "bar", `{"graph.dimensions": ["day"], "graph.metrics": ["a"], "graph.show_goal": true, "graph.goal_value": {"type": "card", "id": 7, "column": "plan"}}`).says(t, "another question")
	if v := metabaseChart(t, "bar", `{"graph.dimensions": ["day"], "graph.metrics": ["a"], "graph.y_axis.auto_range": false, "graph.y_axis.min": 10}`).Visualization; *v.YMin != 10 || *v.YMax != 100 {
		t.Errorf("the axis is from %v to %v", *v.YMin, *v.YMax)
	}

	redash := redashChart(t, "CHART", `{"globalSeriesType": "column", "columnMapping": {"day": "x", "rate": "y", "sold": "y"},
		"seriesOptions": {"rate": {"zIndex": 1, "index": 0, "type": "line", "yAxis": 1}, "sold": {"zIndex": 0, "index": 0, "type": "column"}},
		"yAxis": [{"type": "linear", "title": {"text": "EUR"}}, {"type": "linear", "title": {"text": "Rate"}}]}`)
	if got := lines(redash.Visualization); got != "bar, sold, rate line right" || redash.Visualization.RightTitle != "Rate" || len(redash.Notes) > 0 {
		t.Errorf("it is %s, %+v", got, redash)
	}
}

// Bars that lie have one axis in Metabase, also if a setting of another kind of chart is left.
func TestLyingBarsHaveOneAxis(t *testing.T) {
	q := metabaseChart(t, "row", `{"graph.dimensions": ["day"], "graph.metrics": ["a", "b"], "series_settings": {"b": {"axis": "right", "display": "line"}}}`)
	if got := lines(q.Visualization); got != "bar, a, b" {
		t.Errorf("it is %s", got)
	}
	if len(q.Notes) != 1 || !strings.Contains(q.Notes[0].Text, "horizontal") {
		t.Errorf("it says %+v", q.Notes)
	}
}

// Metabase writes some numbers as money because of what they mean.
func TestMoneyByItsMeaning(t *testing.T) {
	for _, c := range []struct{ semantic, field, own, prefix string }{
		{"type/Income", `{"currency": "EUR"}`, `{}`, "€"},
		{"type/Price", `{}`, `{}`, "$"},
		{"type/Cost", `{"currency": "CHF"}`, `{}`, "CHF "},
		{"type/Currency", `{"currency": "EUR"}`, `{"number_style": "decimal"}`, ""},
		{"type/Quantity", `{"currency": "EUR"}`, `{}`, ""},
	} {
		card := &mbCard{Display: "table", Settings: raw(t, `{"column_settings": {"[\"name\",\"a\"]": `+c.own+`}}`), Columns: []mbColumn{{Name: "a", Semantic: c.semantic, Settings: raw(t, c.field)}}}
		got := ""
		if columns := drawn(t, card.convertChart).Visualization.Columns; len(columns) > 0 {
			got = columns[0].NumberPrefix
		}
		if got != c.prefix {
			t.Errorf("%s with %s and %s has %q before its numbers", c.semantic, c.field, c.own, got)
		}
	}
}

func TestTables(t *testing.T) {
	q := metabaseChart(t, "table", `{
		"table.columns": [{"name": "total", "enabled": true}, {"name": "id", "enabled": false}, {"name": "site", "enabled": true}, {"name": "at", "enabled": true}],
		"column_settings": {
			"[\"name\",\"total\"]": {"column_title": "Sold", "number_style": "currency", "currency": "EUR", "decimals": 2},
			"[\"ref\",[\"field\",3,null]]": {"view_as": "link", "link_url": "https://example.org/orders/{{id}}"},
			"[\"name\",\"at\"]": {"date_style": "YYYY/M/D", "date_separator": "-"}},
		"table.column_formatting": [
			{"columns": ["total"], "type": "single", "operator": ">", "value": 100, "color": "#84BB4C", "highlight_row": false},
			{"columns": ["total"], "type": "single", "operator": "<", "value": 0, "color": "#EF8C8C", "highlight_row": false}]}`, "id", "total", "site", "at")
	two := 2
	want := []questions.Column{
		{Column: "total", Label: "Sold", NumberStyle: "auto", Decimals: &two, NumberPrefix: "€", DateStyle: "auto", Colors: []questions.Rule{{Operator: "greater", Value: "100", Color: "green"}, {Operator: "less", Value: "0", Color: "red"}}},
		{Column: "id", Hidden: true, NumberStyle: "auto", DateStyle: "auto", Colors: []questions.Rule{}},
		{Column: "site", NumberStyle: "auto", DateStyle: "auto", Link: &questions.Link{Kind: questions.LinkURL, URL: "https://example.org/orders/{{id}}", Filters: []questions.LinkFilter{}}, Colors: []questions.Rule{}},
		{Column: "at", NumberStyle: "auto", DateStyle: "iso", Colors: []questions.Rule{}},
	}
	if !reflect.DeepEqual(q.Visualization.Columns, want) || len(q.Notes) > 0 {
		t.Errorf("the columns are %+v, and it says %+v", q.Visualization.Columns, q.Notes)
	}

	if plain := metabaseChart(t, "table", `{"table.columns": [{"name": "a", "enabled": true}, {"name": "b", "enabled": true}]}`, "a", "b"); len(plain.Visualization.Columns) != 0 {
		t.Errorf("nothing was chosen, and it has %+v", plain.Visualization.Columns)
	}
	odd := metabaseChart(t, "table", `{"table.columns": [{"name": "id", "enabled": true}, {"name": "id_2", "enabled": false}],
		"column_settings": {"[\"name\",\"id\"]": {"view_as": "link", "link_url": "https://{{id}}.example.org/"}},
		"table.column_formatting": [{"columns": ["id"], "type": "range", "colors": ["white", "red"]}, {"columns": ["id"], "type": "single", "operator": "contains", "value": "x", "color": "#EF8C8C"}]}`, "id", "id_2")
	odd.says(t, "only what comes after the host")
	odd.says(t, "rules for the colours")
	if columns := odd.Visualization.Columns; len(columns) != 2 || columns[0].Link != nil || !columns[1].Hidden {
		t.Errorf("the columns are %+v", columns)
	}

	redash := redashChart(t, "TABLE", `{"columns": [
		{"name": "site", "title": "Site", "visible": true, "displayAs": "link", "linkUrlTemplate": "{{ @ }}", "linkTextTemplate": "{{ @ }}"},
		{"name": "id", "title": "id", "visible": false, "displayAs": "number", "numberFormat": "0,0"},
		{"name": "rate", "title": "rate", "visible": true, "displayAs": "number", "numberFormat": "0.0%"},
		{"name": "page", "title": "page", "visible": true, "allowHTML": true, "displayAs": "link", "linkUrlTemplate": "https://example.org/{{ id }}/{{ @ }}"}]}`)
	columns := redash.Visualization.Columns
	if len(columns) != 4 || columns[0].Label != "Site" || columns[0].Link.URL != "" || !columns[1].Hidden || columns[2].NumberStyle != "percent" || *columns[2].Decimals != 1 ||
		columns[3].Link.URL != "https://example.org/{{id}}/{{page}}" || len(redash.Notes) > 0 {
		t.Errorf("the columns are %+v, and it says %+v", columns, redash.Notes)
	}
}

// Without a host, a link would lead to a page of Plotgres that does not exist.
func TestLinksToPagesOfTheOtherProduct(t *testing.T) {
	for name, q := range map[string]*foundQuestion{
		"Metabase": metabaseChart(t, "table", `{"table.columns": [{"name": "id", "enabled": true}], "column_settings": {"[\"name\",\"id\"]": {"view_as": "link", "link_url": "/question/12?id={{id}}", "column_title": "Order"}}}`, "id"),
		"Redash":   redashChart(t, "TABLE", `{"columns": [{"name": "id", "title": "Order", "displayAs": "link", "linkUrlTemplate": "/queries/12?p_id={{ @ }}"}]}`),
	} {
		q.says(t, `links in the column "id" are left out`)
		if columns := q.Visualization.Columns; len(columns) != 1 || columns[0].Link != nil || columns[0].Label != "Order" {
			t.Errorf("%s: the columns are %+v", name, columns)
		}
	}
}

func TestMaps(t *testing.T) {
	points := metabaseChart(t, "map", `{"map.type": "pin", "map.latitude_column": "lat", "map.longitude_column": "lng"}`, "name", "lat", "lng")
	if v := points.Visualization; v.Type != questions.Map || *v.LatitudeColumn != "lat" || *v.LongitudeColumn != "lng" || lines(v) != "map, name" || len(points.Notes) > 0 {
		t.Errorf("the map is %+v, %+v", v, points.Notes)
	}
	heat := metabaseChart(t, "map", `{"map.type": "heat", "map.latitude_column": "lat", "map.longitude_column": "lng", "map.metric_column": "n"}`, "lat", "lng", "n")
	if heat.says(t, "map of heat"); *heat.Visualization.SizeColumn != "n" {
		t.Errorf("the map is %+v", heat.Visualization)
	}
	regions := metabaseChart(t, "map", `{"map.type": "region", "map.region": "world_countries", "map.dimension": "country", "map.metric": "n"}`, "country", "n")
	if regions.Visualization.Type != questions.Regions {
		t.Errorf("it is %+v", regions.Visualization)
	}
	if v := redashChart(t, "MAP", `{"lonColName": "x", "classify": "kind"}`).Visualization; *v.LatitudeColumn != "lat" || *v.LongitudeColumn != "x" || *v.GroupColumn != "kind" {
		t.Errorf("the map is %+v", v)
	}
}

func TestTexts(t *testing.T) {
	for text, note := range map[string]string{
		"## Money\n* a\n* **b** and `c_d`\n\nsnake_case, 3 > 2 [there](https://example.org)": "",
		"| a | b |\n|---|---|": "Some formatting", "![logo](https://example.org/a.png)": "Some formatting", "some _word_": "Some formatting", "a<br>b": "Some formatting",
		"[Sales](/dashboard/3)": "without a host",
	} {
		d := &foundDashboard{}
		d.checkText(&foundCard{Text: text, Format: dashboards.Markdown}, Metabase)
		if note == "" && len(d.Notes) > 0 {
			t.Errorf("%q: %+v", text, d.Notes)
		}
		if note != "" {
			d.says(t, note)
		}
	}
	for address, want := range map[string]string{
		"https://example.org/a_(b)?c=*": `[https://example.org/a_(b)?c=\*](https://example.org/a_(b)?c=*)`,
		"https://example.org/?a[0]=1":   `[https://example.org/?a\[0\]=1](https://example.org/?a[0]=1)`,
		"/dashboard/3":                  "/dashboard/3", "javascript:alert(1)": "javascript:alert(1)",
	} {
		if got, format := linkText(address); got != want || (format == dashboards.Markdown) != (got != address) {
			t.Errorf("%q became %q as %s", address, got, format)
		}
	}
}

func TestTabs(t *testing.T) {
	m := &mbDashboard{Name: "Many"}
	if err := json.Unmarshal([]byte(`[{"id": 1, "name": "Same"}, {"id": 2, "name": "Same", "position": 1}, {"id": 3, "name": " ", "position": 2}]`), &m.Tabs); err != nil {
		t.Fatal(err)
	}
	last := m.Tabs[2]
	for i := 4; i <= 22; i++ {
		last.ID, last.Position = i, i
		m.Tabs = append(m.Tabs, last)
	}
	for i := range m.Tabs {
		m.Cards = append(m.Cards, mbDashcard{ID: i + 1, TabID: &m.Tabs[i].ID, SizeX: 24, SizeY: 4, Settings: raw(t, `{"text": "1 * 2 [a](b)", "virtual_card": {"display": "heading"}}`)})
	}
	d := (&mbReader{open: map[string]bool{"root": true}}).dashboard(m)
	if len(d.Tabs) != maxTabs || !slices.Equal(d.Tabs[:4], []string{"Same", "Same (2)", "Tab", "Tab (2)"}) {
		t.Errorf("the tabs are %q", d.Tabs)
	}
	d.says(t, "more than 20 tabs")
	if len(d.Cards) != 22 || d.Cards[21].Tab != d.Tabs[19] || d.Cards[21].Y <= d.Cards[19].Y || d.Cards[0].Text != `## 1 \* 2 \[a\](b)` {
		t.Errorf("the cards are %+v", d.Cards)
	}
	checkPlaces(t, d)
}

func TestNamesInMadeSQL(t *testing.T) {
	q := &foundQuestion{SQL: `SELECT "a"."id" AS "id", "c"."id" AS "Customers__id" FROM a`}
	q.Visualization = chart(questions.Table)
	q.addColumn(questions.Column{Column: "id"})
	if q.checkNames(); len(q.Notes) > 0 {
		t.Errorf("it says %+v", q.Notes)
	}
	q.addColumn(questions.Column{Column: "id_2", Hidden: true})
	q.checkNames()
	q.says(t, `"id_2" can have another name`)
}

// Whoever hid a column must not find it shown here without a word.
func TestHiddenColumnsAreNeverShownSilently(t *testing.T) {
	hides := func(q *foundQuestion, name string) bool {
		return slices.ContainsFunc(q.Visualization.Columns, func(c questions.Column) bool { return c.Column == name && c.Hidden })
	}
	const options = `"table.columns": [{"name": "country", "enabled": true}, {"name": "ssn", "enabled": false}], "graph.dimensions": ["country"], "graph.metrics": ["n"], "map.latitude_column": "lat", "map.longitude_column": "lng"`
	for _, display := range []string{"table", "bar", "gauge", "map"} {
		q := metabaseChart(t, display, `{`+options+`}`, "country", "ssn", "lat", "lng", "n")
		if !hides(q, "ssn") || slices.ContainsFunc(q.Visualization.Series, func(s questions.Series) bool { return s.Column == "ssn" }) {
			t.Errorf("%s: %+v", display, q.Visualization)
		}
	}

	query := &rdQuery{ID: 5, SourceID: 1, Query: "SELECT 1", Visualizations: []rdVisualization{
		{ID: 1, Type: "TABLE", Options: raw(t, `{"columns": [{"name": "ssn", "visible": false}]}`)},
		{ID: 2, Type: "TABLE", Options: raw(t, `{"columns": [{"name": "email", "visible": false}]}`)},
		{ID: 3, Type: "CHART", Options: raw(t, `{"globalSeriesType": "line", "columnMapping": {"a": "x", "b": "y"}}`)}}}
	reader := func() *rdReader {
		return &rdReader{sources: map[int]rdSource{1: {Type: "pg"}}, questions: map[int]*rdQuestion{}, lists: map[int]string{}}
	}
	charts := reader().convert(query, map[int]bool{})
	if len(charts) != 1 || !hides(charts[0].foundQuestion, "ssn") {
		t.Fatalf("it became %+v", charts)
	}
	charts[0].says(t, `hides the column "email"`)
	query.Visualizations = query.Visualizations[:2]
	reader().convert(query, map[int]bool{})[0].says(t, `hides the column "email"`)

	d := &foundDashboard{}
	d.noteOwnLooks(&mbQuestion{foundQuestion: &foundQuestion{}}, raw(t, `{"card.title": "x", "table.columns": [{"name": "email", "enabled": false}]}`))
	d.says(t, `hides the column "email"`)
	d.says(t, "settings of its own")
	quiet := &foundDashboard{}
	quiet.noteOwnLooks(&mbQuestion{foundQuestion: &foundQuestion{}}, raw(t, `{"card.title": "x", "column_settings": {"[]": {"click_behavior": {"type": "link"}}}}`))
	if len(quiet.Notes) > 0 {
		t.Errorf("it says %+v", quiet.Notes)
	}
}

func TestLeftovers(t *testing.T) {
	latest := metabaseChart(t, "smartscalar", `{"graph.dimensions": ["day"], "graph.metrics": ["n", "m"], "stackable.stack_type": "stacked", "series_settings": {"n": {"display": "area"}, "m": {"display": "bar"}}}`)
	if got := lines(latest.Visualization); got != "line, n, m" {
		t.Errorf("it is %s", got)
	}
	right := redashChart(t, "CHART", `{"globalSeriesType": "line", "columnMapping": {"day": "x", "a": "y"}, "seriesOptions": {"a": {"yAxis": 1}},
		"yAxis": [{"title": {"text": "Left"}, "rangeMax": 10}, {"title": {"text": "Revenue"}, "rangeMin": 0}]}`).Visualization
	if right.YTitle != "Revenue" || right.YMax != nil || *right.YMin != 0 || right.HasRightAxis() {
		t.Errorf("the axis is %+v", right)
	}
}

// What the real products answered for questions that have these settings. e2e/import makes them.
func TestRealLooks(t *testing.T) {
	names := func(q *foundQuestion) string {
		parts := []string{}
		for _, c := range q.Visualization.Columns {
			name := c.Column
			if c.Hidden {
				name += " hidden"
			}
			parts = append(parts, name)
		}
		return strings.Join(parts, ", ")
	}
	column := func(q *foundQuestion, name string) questions.Column {
		i := slices.IndexFunc(q.Visualization.Columns, func(c questions.Column) bool { return c.Column == name })
		if i < 0 {
			t.Fatalf("there is no column %s in %s", name, names(q))
		}
		return q.Visualization.Columns[i]
	}
	for _, version := range []string{"metabase-58", "metabase-66"} {
		f := replay(t, Metabase, version)
		both := f.question(t, "Sold and rate")
		if v := both.Visualization; lines(v) != "bar, sold, rate line right" || v.NumberPrefix != "€" || v.RightNumberStyle != "percent" || *v.Goals[0].Value != 4000 || v.Goals[0].Label != "Plan" || len(both.Notes) > 0 {
			t.Errorf("%s: the chart is %+v, %+v", version, v, both.Notes)
		}
		f.question(t, "A combination that nobody changed").says(t, "second axis by itself")
		if v := f.question(t, "Places").Visualization; v.Type != questions.Map || *v.LatitudeColumn != "lat" || lines(v) != "map, country, customers" {
			t.Errorf("%s: the map is %+v", version, v)
		}
		if v := f.question(t, "Shaded").Visualization; v.Type != questions.Pivot || !v.ShowShading {
			t.Errorf("%s: the pivot table is %+v", version, v)
		}
		table := f.question(t, "Orders as a table")
		if got := names(table); got != "total, status, page, details, created_at, shipped_on, large, id, secret hidden" {
			t.Errorf("%s: the columns are %s", version, got)
		}
		if total := column(table, "total"); total.Label != "Sold for" || total.NumberPrefix != "EUR " || len(total.Colors) != 2 || column(table, "created_at").DateStyle != "iso" || column(table, "details").Link != nil || column(table, "large").Colors[0].Value != "true" {
			t.Errorf("%s: the table is %+v", version, table.Visualization.Columns)
		}
		// Of a joined table, the settings and the SQL have different names.
		joined := f.question(t, "Orders with their customers")
		contains(t, joined.SQL, `AS "Customers__name"`)
		if got := names(joined); got != "id, status, total, Customers__id, Customers__name hidden, Customers__country, Customers__created_at" || column(joined, "Customers__id").Label != "Customers → ID" || column(joined, "total").NumberSuffix != " EUR" {
			t.Errorf("%s: the columns are %s", version, got)
		}
		f.question(t, "Two columns with one name").says(t, `"id_2" is hidden there`)
		i := slices.IndexFunc(f.Dashboards, func(d *foundDashboard) bool { return d.Name == "How it looks" })
		d := f.Dashboards[i]
		d.says(t, `hides the column "total"`)
		d.says(t, "without a host")
		checkPlaces(t, d)
	}
	for _, version := range []string{"redash-10", "redash-26"} {
		f := replay(t, Redash, version)
		if v := f.question(t, "Sold and rate").Visualization; lines(v) != "bar, sold, rate line right" || v.YTitle != "EUR" || v.RightTitle != "Rate" {
			t.Errorf("%s: the chart is %+v", version, v)
		}
		if v := f.question(t, "Places").Visualization; v.Type != questions.Map || *v.LongitudeColumn != "lng" || *v.GroupColumn != "country" {
			t.Errorf("%s: the map is %+v", version, v)
		}
		table := f.question(t, "Orders as a table")
		if got := names(table); got != "total, status, page, details, created_at, rate, id, secret hidden" || column(table, "rate").NumberStyle != "percent" || column(table, "created_at").DateStyle != "iso" {
			t.Errorf("%s: the table is %+v", version, table.Visualization.Columns)
		}
	}
}

// Of a joined table, the second id has a name of its own in the SQL, so it is hidden for certain.
func TestHiddenColumnOfAJoinedTable(t *testing.T) {
	shown := regexp.MustCompile(`("name":\s*"id_2",\s*"enabled":\s*)true`)
	f := replay(t, Metabase, "metabase-66", func(answers map[string]json.RawMessage) {
		if !shown.Match(answers["/api/card"]) {
			t.Fatal("no table shows id_2")
		}
		answers["/api/card"] = shown.ReplaceAll(answers["/api/card"], []byte("${1}false"))
	})
	joined := f.question(t, "Orders with their customers")
	if !slices.ContainsFunc(joined.Visualization.Columns, func(c questions.Column) bool { return c.Column == "Customers__id" && c.Hidden }) {
		t.Errorf("the columns are %+v", joined.Visualization.Columns)
	}
	if slices.ContainsFunc(joined.Notes, func(n note) bool { return strings.Contains(n.Text, "id_2") }) {
		t.Errorf("it says %+v", joined.Notes)
	}
	f.question(t, "Two columns with one name").says(t, `"id_2" is hidden there`)
}
