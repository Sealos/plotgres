package importing

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
)

// replay converts the answers of a product that TestLive recorded.
func replay(t *testing.T, product Product, name string, change ...func(map[string]json.RawMessage)) *found {
	t.Helper()
	encoded, err := os.ReadFile("testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	answers := &recorded{}
	if err := json.Unmarshal(encoded, &answers.Answers); err != nil {
		t.Fatal(err)
	}
	for _, f := range change {
		f(answers.Answers)
	}
	f, err := readFrom(t.Context(), product, answers)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range f.Questions {
		if q.Why == nil {
			if err := q.draft().Check(); err != nil {
				t.Errorf("%s: %v\n%s", q.Name, err, q.SQL)
			}
		}
	}
	return f
}

func (f *found) question(t *testing.T, name string) *foundQuestion {
	t.Helper()
	i := slices.IndexFunc(f.Questions, func(q *foundQuestion) bool { return q.Name == name })
	if i < 0 {
		t.Fatalf("there is no question %q", name)
	}
	return f.Questions[i]
}

func (i *item) says(t *testing.T, part string) {
	t.Helper()
	if !slices.ContainsFunc(notesOf(i), func(n note) bool { return strings.Contains(n.Text, part) }) {
		t.Errorf("%s does not say %q: %+v", i.Name, part, notesOf(i))
	}
}

func contains(t *testing.T, sql, part string) {
	t.Helper()
	if !strings.Contains(sql, part) {
		t.Errorf("this does not have %q:\n%s", part, sql)
	}
}

func textOf(value *string) string {
	if value == nil {
		return "nothing"
	}
	return *value
}

func TestMetabase(t *testing.T) {
	for _, version := range []string{"metabase-58", "metabase-66"} {
		t.Run(version, func(t *testing.T) {
			f := replay(t, Metabase, version)
			if f.Instance == "" || len(f.Connections) != 1 || f.Connections[0].Host == "" || f.Connections[0].Username != "reader" || f.Connections[0].FirstWeekday != "sunday" {
				t.Errorf("the installation is %q with %+v", f.Instance, f.Connections)
			}

			revenue := f.question(t, "Revenue by day")
			contains(t, revenue.SQL, `(TRUE [[AND "public"."orders"."created_at" >= {{created.start}} AND "public"."orders"."created_at" < {{created.end}}]]) [[AND status = {{status}}]] AND status <> 'refunded'`)
			created, _ := revenue.parameter("created")
			if status, _ := revenue.parameter("status"); created.Type != parameters.Period || textOf(created.DefaultValue) != "last-31-days-including-current" || status.Type != parameters.Text || status.Required {
				t.Errorf("the parameters are %+v", revenue.Parameters)
			}
			if v := revenue.Visualization; v.Type != questions.Line || *v.XColumn != "day" || v.Series[0].Column != "revenue" || v.YTitle != "EUR" {
				t.Errorf("the chart is %+v", v)
			}
			if goals := revenue.Visualization.Goals; len(goals) != 1 || *goals[0].Value != 500 {
				t.Errorf("the goals are %+v", goals)
			}
			revenue.says(t, "Snippets")
			if !slices.Equal(revenue.Folder, []string{"Sales"}) || revenue.Private != "" || revenue.Description != "Paid and open orders" {
				t.Errorf("it is in %v, private %q", revenue.Folder, revenue.Private)
			}

			byCountry := f.question(t, "Orders by country")
			contains(t, byCountry.SQL, "o.total >= {{least}} AND (TRUE [[AND c.country = ANY({{country}})]])")
			if country, _ := byCountry.parameter("country"); !country.Multiple || country.Choices == nil || country.Choices.Table != "customers" {
				t.Errorf("the country is %+v", country)
			}
			if v := byCountry.Visualization; !v.Stacked || *v.GroupColumn != "status" {
				t.Errorf("the chart is %+v", v)
			}
			if v := f.question(t, "Total").Visualization; v.Type != questions.KPI || v.NumberPrefix != "€" || *v.Decimals != 0 {
				t.Errorf("the key figure is %+v", v)
			}

			built := f.question(t, "Built without SQL")
			built.says(t, "without SQL")
			contains(t, built.SQL, `(TRUE [[AND "public"."orders"."created_at" >= {{when.start}} AND "public"."orders"."created_at" < {{when.end}}]])`)
			f.question(t, "On top of another").says(t, `"States"`)
			if v := f.question(t, "Steps").Visualization; lines(v) != "funnel, n" || *v.XColumn != "status" {
				t.Errorf("the funnel is %+v", v)
			}
			f.question(t, "Good orders").says(t, "model")
			contains(t, f.question(t, "Orders by month and unit").SQL, `date_trunc({{unit}}, "public"."orders"."created_at")`)
			for _, name := range []string{"For the board", "My own"} {
				if f.question(t, name).Private == "" {
					t.Errorf("%s would become visible to everybody", name)
				}
			}
			if top := f.question(t, "At the top"); top.Private != "" || len(top.Folder) != 0 {
				t.Errorf("the one at the top is %+v", top.item)
			}

			d := f.Dashboards[0]
			names := []string{}
			for _, filter := range d.Filters {
				names = append(names, filter.Name)
			}
			if !slices.Equal(names, []string{"when", "country", "state"}) || textOf(d.Filters[0].DefaultValue) != "last-7-days" {
				t.Errorf("the filters are %+v", d.Filters)
			}
			if country := d.Filters[1].Choices; country == nil || country.Values[1] != (parameters.Choice{Value: "France", Label: "La France"}) {
				t.Errorf("the list is %+v", country)
			}
			if state := d.Filters[2]; state.Multiple || state.Choices == nil || state.Choices.ValueColumn != "status" {
				t.Errorf("the state is %+v", state)
			}
			if !slices.Equal(d.Tabs, []string{"Money", "More"}) || d.Cards[0].Tab != "Money" || d.Cards[0].Text != "## Money" || d.Cards[len(d.Cards)-1].Tab != "More" {
				t.Errorf("the tabs are %q with %+v", d.Tabs, d.Cards)
			}
			if i := slices.IndexFunc(d.Cards, func(c foundCard) bool { return strings.HasPrefix(c.Text, "**Note**") }); i < 0 || d.Cards[i].Format != dashboards.Markdown {
				t.Errorf("the texts are %+v", d.Cards)
			}
			d.says(t, `"iframe"`)
			d.says(t, `"Nothing"`)
			acts := map[string]map[string]string{}
			for _, c := range d.Cards {
				if c.QuestionID != "" {
					acts[c.QuestionID] = c.Parameters
				}
			}
			if acts[revenue.ID]["created"] != "when" || acts[revenue.ID]["status"] != "state" || acts[built.ID]["when"] != "when" || acts[byCountry.ID]["country"] != "country" {
				t.Errorf("the filters act on %v", acts)
			}
			checkPlaces(t, d)
		})
	}
}

// checkPlaces makes sure that no card covers another one on its tab.
func checkPlaces(t *testing.T, d *foundDashboard) {
	t.Helper()
	for i, a := range d.Cards {
		if a.X < 0 || a.Width < 1 || a.X+a.Width > gridColumns || a.Height < 1 {
			t.Errorf("a card is at %+v", a)
		}
		for _, b := range d.Cards[:i] {
			if a.Tab == b.Tab && a.X < b.X+b.Width && b.X < a.X+a.Width && a.Y < b.Y+b.Height && b.Y < a.Y+a.Height {
				t.Errorf("these cover each other: %+v and %+v", a, b)
			}
		}
	}
}

func TestRedash(t *testing.T) {
	for _, version := range []string{"redash-10", "redash-26"} {
		t.Run(version, func(t *testing.T) {
			f := replay(t, Redash, version)
			revenue := f.question(t, "Revenue by day")
			contains(t, revenue.SQL, "BETWEEN {{When.start}} AND ({{When.end}}::date - 1)\n  AND status = ANY({{State}}) AND total >= {{least}}")
			when, _ := revenue.parameter("When")
			state, _ := revenue.parameter("State")
			if textOf(when.DefaultValue) != "last-31-days-including-current" || !slices.Equal(state.DefaultValues, []string{"paid", "open"}) || state.Choices.ValueColumn != "value" || state.Choices.LabelColumn != "name" {
				t.Errorf("the parameters are %+v", revenue.Parameters)
			}
			if giver := f.question(t, "States"); state.Choices.QuestionID != giver.ID {
				t.Errorf("the list comes from %s, and not from %s", state.Choices.QuestionID, giver.ID)
			}
			if v := revenue.Visualization; v.Type != questions.Line || *v.GroupColumn != "status" || *v.YMin != 0 {
				t.Errorf("the chart is %+v", v)
			}
			revenue.says(t, "2 charts")
			if bars := f.question(t, "Revenue by day: Stacked bars"); !bars.Visualization.Stacked || bars.SQL != revenue.SQL {
				t.Errorf("the second chart is %+v", bars.Visualization)
			}
			contains(t, f.question(t, "Customers with a name").SQL, "ILIKE ('%' || {{part_of_name}} || '%') AND country = {{country}} AND created_at < {{until}}")
			if v := f.question(t, "Total").Visualization; v.Type != questions.KPI || *v.CompareColumn != "goal" || v.NumberPrefix != "EUR " {
				t.Errorf("the key figure is %+v", v)
			}
			if v := f.question(t, "Pivot").Visualization; v.Type != questions.Pivot || v.Combine != "sum" || !v.ShowTotals {
				t.Errorf("the pivot table is %+v", v)
			}
			if raw := f.question(t, "Sorted as you like"); raw.Why == nil {
				t.Error("a name of a column is no value")
			}
			if elsewhere := f.question(t, "Somewhere else"); elsewhere.Why == nil {
				t.Error("this is not PostgreSQL")
			}
			if draft := f.question(t, "A draft"); draft.Private == "" {
				t.Error("a draft would become visible to everybody")
			}

			d := f.Dashboards[0]
			labels := []string{}
			for _, filter := range d.Filters {
				labels = append(labels, filter.Label)
			}
			if !slices.Equal(labels, []string{"When", "State", "least of Revenue by day", "since of Total", "least of Revenue by day: Stacked bars"}) {
				t.Errorf("the filters are %q", labels)
			}
			if textOf(d.Filters[2].DefaultValue) != "50" {
				t.Errorf("the fixed value is %+v", d.Filters[2])
			}
			checkPlaces(t, d)
			states := slices.IndexFunc(d.Cards, func(c foundCard) bool { return c.QuestionID == f.question(t, "States").ID })
			if right := d.Cards[states]; right.X != 6 || right.Width != 6 {
				t.Errorf("the card on the right is at %+v", right)
			}
		})
	}
}

// TestRedashSQL has the ways in which people write parameters.
func TestRedashSQL(t *testing.T) {
	span := rdParameter{Name: "r", Type: "date-range", Value: json.RawMessage(`{"start":"2026-01-01","end":"2026-01-31"}`)}
	times := rdParameter{Name: "r", Type: "datetime-range", Value: json.RawMessage(`"d_this_month"`)}
	day := rdParameter{Name: "d", Type: "date", Value: json.RawMessage(`"2026-01-31"`)}
	word := rdParameter{Name: "my word", Type: "text", Value: json.RawMessage(`"a"`)}
	digits := rdParameter{Name: "n", Type: "text", Value: json.RawMessage(`"5"`)}
	ids := rdParameter{Name: "ids", Type: "enum", Enum: "1\n2\n3", Value: json.RawMessage(`["1","2"]`)}
	ids.Multi = &struct {
		Prefix    string `json:"prefix"`
		Suffix    string `json:"suffix"`
		Separator string `json:"separator"`
	}{"", "", ","}
	for _, c := range []struct {
		name, sql string
		with      rdParameter
		want      string // or empty if it cannot be converted
	}{
		{"a text", "x = '{{ my word }}'", word, "x = {{my_word}}"},
		{"three braces", "x = '{{{my word}}}'", word, "x = {{my_word}}"},
		{"a part of a text", "x LIKE '{{my word}}%'", word, "x LIKE ({{my_word}} || '%')"},
		{"a quote in the text", "x = 'it''s {{my word}}'", word, "x = ('it''s ' || {{my_word}})"},
		{"a cast", "x = '{{my word}}'::uuid", word, "x = {{my_word}}::uuid"},
		{"a type before it", "x > date '{{d}}'", day, "x > CAST({{d}} AS date)"},
		{"an interval", "x > now() - INTERVAL '{{n}} days'", digits, "x > now() - CAST(({{n}} || ' days') AS interval)"},
		{"a name of a column", "SELECT {{my word}} FROM t", word, ""},
		{"a name in quotes", `SELECT "{{my word}}" FROM t`, word, ""},
		{"a part of a name", "SELECT * FROM t_{{n}}", digits, "SELECT * FROM t_{{n}}"},
		{"digits without quotes", "x = {{n}}", digits, "x = {{n}}"},
		{"the place of a column", "SELECT * FROM t ORDER BY a, {{n}}", digits, ""},
		{"the place of a column after a function", "SELECT * FROM t ORDER BY lower(a || ')'), {{n}}", digits, ""},
		{"a limit after an order", "SELECT * FROM t ORDER BY a LIMIT {{n}}", digits, "SELECT * FROM t ORDER BY a LIMIT {{n}}"},
		{"a comment", "SELECT 1 -- {{my word}}\n", word, "SELECT 1 -- {{my word}}\n"},
		{"a day and a time", "x <= '{{d}} 23:59:59'", day, "x <= ({{d}}::date + time '23:59:59')"},
		{"a range", "x BETWEEN '{{r.start}}' AND '{{r.end}}'", span, "x BETWEEN {{r.start}} AND ({{r.end}}::date - 1)"},
		{"a range and a time", "x <= '{{ r.end }} 23:59'", span, "x <= (({{r.end}}::date - 1)::date + time '23:59')"},
		{"a range of times", "x <= '{{r.end}}'", times, "x <= ({{r.end}}::date - interval '1 minute')"},
		{"a range without a side", "x = '{{r}}'", span, ""},
		{"several numbers", "x IN ({{ids}})", ids, "x = ANY({{ids}})"},
		{"none of several", "x NOT IN ( {{ ids }} )", ids, "x <> ALL({{ids}})"},
		{"several in a text", "x = ANY(string_to_array('{{ids}}', ','))", ids, "x = ANY(string_to_array(array_to_string({{ids}}::text[], ','), ','))"},
		{"a condition", "SELECT 1 {{#my word}} WHERE x {{/my word}}", word, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			q := &rdQuestion{query: &rdQuery{Query: c.sql}, inputs: map[string]string{}, foundQuestion: &foundQuestion{}}
			q.query.Options.Parameters = []rdParameter{c.with}
			err := q.convertSQL()
			if c.want == "" {
				if err == nil {
					t.Errorf("it became %s", q.SQL)
				}
				return
			}
			if err != nil || q.SQL != c.want {
				t.Errorf("it became %s, %v", q.SQL, err)
			}
		})
	}
}

func TestPeriods(t *testing.T) {
	// The days are those that Metabase itself gives in its SQL.
	for value, want := range map[string]string{
		"past7days": "last-7-days", "past7days~": "last-8-days-including-current", "past1days": "yesterday", "past3months~": "last-4-months-including-current",
		"thisweek": "this-week", "lastmonth": "last-month", "thisday": "today",
		"2026-01-05~": "2026-01-06..", "~2026-01-05": "..2026-01-04", "2026-02": "2026-02-01..2026-02-28", "Q1-2026": "2026-01-01..2026-03-31",
		"2026-01-01~2026-01-31": "2026-01-01..2026-01-31", "2026-01-05": "2026-01-05..2026-01-05", "2026-01-05T10:00:00~2026-01-06": "2026-01-05..2026-01-06",
		"d_last_7_days": "last-8-days-including-current", "past12hours": "", "next7days": "", "exclude-days-Mon": "", "~": "",
	} {
		if got, ok := convertValue(parameters.Period, value); got != want || ok != (want != "") {
			t.Errorf("%s became %q", value, got)
		}
		if p := (parameters.Parameter{Name: "p", Type: parameters.Period}); want != "" && p.CheckValue(parameters.One(want)) != nil {
			t.Errorf("Plotgres does not know %s", want)
		}
	}
}

func TestAddresses(t *testing.T) {
	for text, want := range map[string][2]string{
		"https://Metabase.example.org/": {"https://metabase.example.org", "metabase.example.org:443"},
		"http://redash:5000/default":    {"http://redash:5000/default", "redash:5000"},
		" https://example.org/bi ":      {"https://example.org/bi", "example.org:443"},
		"metabase.example.org":          {}, "ftp://example.org": {}, "https://user:secret@example.org": {}, "https://example.org/?x=1": {}, "https://": {}, "": {},
	} {
		address, place, err := parseAddress(text)
		if (err == nil) != (want[0] != "") || address != want[0] || place != want[1] {
			t.Errorf("%q became %q at %q, %v", text, address, place, err)
		}
	}
}

// compiler answers as Metabase would for a question of its builder on one table.
type compiler struct{}

func (c compiler) get(_ context.Context, path string, target any) error {
	name := map[string]string{"/api/field/1": "created_at", "/api/field/2": "shipped_at"}[path]
	return json.Unmarshal([]byte(`{"id": 1, "name": "`+name+`", "base_type": "type/DateTime", "table": {"name": "orders", "schema": "public"}}`), target)
}

func (c compiler) compile(_ context.Context, _ string, query, target any) error {
	encoded, err := json.Marshal(query)
	if err != nil {
		return err
	}
	sql, word := "SELECT count(*) FROM orders", " WHERE "
	for id, name := range map[string]string{"1": "created_at", "2": "shipped_at"} {
		if strings.Contains(string(encoded), `["field",`+id+`,null]`) {
			sql, word = sql+word+`"public"."orders"."`+name+`" IS NULL`, " AND "
		}
	}
	target.(*mbCompiled).Query = sql
	return nil
}

// Two dashboards can have a filter with the same name, for different columns of the same question.
func TestFiltersWithTheSameName(t *testing.T) {
	r := &mbReader{ask: compiler{}, databases: map[int]mbDatabase{1: {Engine: "postgres"}}, open: map[string]bool{"root": true}}
	card := &mbCard{ID: 7, Name: "Orders", Display: "table", DatabaseID: 1, Query: json.RawMessage(`{"database":1,"type":"query","query":{"source-table":1}}`)}
	targets := []fieldTarget{{ref: fieldRef{id: 1}, widget: "date/range", slug: "date"}, {ref: fieldRef{id: 2}, widget: "date/range", slug: "date"}}
	q, err := r.question(t.Context(), card, targets)
	if err != nil {
		t.Fatal(err)
	}
	first, second := q.inputs[targets[0].key()], q.inputs[targets[1].key()]
	if first == "" || second == "" || first == second {
		t.Fatalf("the parameters are %q and %q in\n%s", first, second, q.SQL)
	}
	contains(t, q.SQL, `"created_at" >= {{`+first+`.start}}`)
	contains(t, q.SQL, `"shipped_at" >= {{`+second+`.start}}`)
}

// What Plotgres would refuse or show differently must not stop a question, and never go without a note.
func TestChartsThatDoNotFit(t *testing.T) {
	columns := []mbColumn{{Name: "at", BaseType: "type/DateTime"}, {Name: "rating", BaseType: "type/Integer"}, {Name: "count", BaseType: "type/BigInteger"}}
	convert := func(card mbCard) *foundQuestion {
		q := &foundQuestion{SQL: "SELECT 1"}
		q.Name = "Chart"
		card.convertChart(q)
		if err := q.draft().Check(); err != nil {
			t.Errorf("%s: %v", card.Display, err)
		}
		return q
	}
	raw := func(text string) settings {
		var s settings
		if err := json.Unmarshal([]byte(text), &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	pivot := convert(mbCard{Display: "pivot", Settings: raw(`{"pivot_table.column_split": {"rows": ["at"], "columns": ["rating"], "values": ["avg"]}}`)})
	pivot.says(t, "totals")
	if v := pivot.Visualization; v.ShowTotals || v.Combine == "sum" {
		t.Errorf("averages are added up: %+v", v)
	}
	grouped := convert(mbCard{Display: "line", Columns: columns, Query: json.RawMessage(`{"stages": [{"breakout": [1, 2]}]}`)}).Visualization
	if *grouped.GroupColumn != "rating" || grouped.Series[0].Column != "count" {
		t.Errorf("the chart is %+v", grouped)
	}
	table := convert(mbCard{Display: "table", Settings: raw(`{"column_settings": {"[\"name\",\"cents\"]": {"scale": 0.01, "prefix": "x"}}}`)})
	table.says(t, "multiplies")
	table.says(t, "The formats of some of its columns")
	if v := convert(mbCard{Display: "scalar", Settings: raw(`{"scalar.field": "R&D", "column_settings": {"[\"name\",\"R&D\"]": {"number_style": "percent"}}}`)}).Visualization; v.NumberStyle != "percent" {
		t.Errorf("the format is %+v", v)
	}
	convert(mbCard{Display: "line", Columns: columns, Settings: raw(`{"graph.y_axis.auto_range": false, "graph.y_axis.min": 100, "graph.y_axis.max": 100}`)}).says(t, "range")
	wide := mbCard{Display: "line", Columns: columns[:1]}
	for i := range 60 {
		wide.Columns = append(wide.Columns, mbColumn{Name: "n" + strconv.Itoa(i), BaseType: "type/Integer"})
	}
	convert(wide).says(t, "60 columns")

	pies := &foundQuestion{SQL: "SELECT 1"}
	rdVisualization{Type: "CHART", Options: raw(`{"globalSeriesType": "pie", "columnMapping": {"a": "x", "b": "y", "c": "series"}}`)}.convert(pies)
	pies.says(t, "several pies")
}

func TestTwoFiltersOnOneParameter(t *testing.T) {
	q := &foundQuestion{Parameters: []parameters.Parameter{{Name: "at", Type: parameters.Period}}}
	d := &foundDashboard{Cards: []foundCard{{QuestionID: "1", Parameters: map[string]string{}}}}
	act := []target{{question: q, parameter: "at"}}
	d.wire([]candidate{{name: "a", label: "A", targets: act}, {name: "b", label: "B", targets: act}})
	if len(d.Filters) != 1 || d.Cards[0].Parameters["at"] != "a" {
		t.Errorf("the filters are %+v", d.Filters)
	}
	d.says(t, "the filter a acts on the same there")
}

// Metabase compares as the filter of the dashboard says, also with a field filter of another kind.
func TestFiltersThatCompareInAnotherWay(t *testing.T) {
	for _, widget := range []string{"string/!=", "string/contains", "number/>="} {
		f := replay(t, Metabase, "metabase-66", func(answers map[string]json.RawMessage) {
			var d map[string]any
			if err := json.Unmarshal(answers["/api/dashboard/1"], &d); err != nil {
				t.Fatal(err)
			}
			d["parameters"].([]any)[1].(map[string]any)["type"] = widget
			answers["/api/dashboard/1"], _ = json.Marshal(d)
		})
		d := f.Dashboards[0]
		d.says(t, "compares in another way")
		if slices.ContainsFunc(d.Filters, func(p parameters.Parameter) bool { return p.Name == "country" }) {
			t.Errorf("%s is connected to a condition that says =", widget)
		}
	}
}

// Each snippet has the next one ten times, which would be ten thousand million in the end.
func TestSnippetsThatGrow(t *testing.T) {
	for _, last := range []string{"", "x"} {
		r := &mbReader{databases: map[int]mbDatabase{1: {Engine: "postgres"}}, open: map[string]bool{"root": true}, snippets: map[string]string{"s9": last}}
		for i := range 9 {
			r.snippets["s"+strconv.Itoa(i)] = strings.Repeat("{{snippet: s"+strconv.Itoa(i+1)+"}} ", 10)
		}
		card := &mbCard{ID: 1, Name: "Large", DatabaseID: 1, Query: json.RawMessage(`{"native": {"query": "SELECT {{snippet: s0}}"}}`)}
		q, err := r.question(t.Context(), card, nil)
		if err != nil {
			t.Fatal(err)
		}
		if q.Why == nil {
			t.Fatal("it was converted")
		}
		q.says(t, "too long")
	}
}

func TestReadingEndsInTime(t *testing.T) {
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/session/properties":
			_, _ = io.WriteString(w, `{"version": {"tag": "v0.66.3"}}`)
		case "/api/dashboard":
			_, _ = io.WriteString(w, `[{"id": 1}, {"id": 2}, {"id": 3}, {"id": 4}, {"id": 5}]`)
		case "/api/collection", "/api/card", "/api/native-query-snippet":
			_, _ = io.WriteString(w, "[]")
		case "/api/collection/graph", "/api/database":
			_, _ = io.WriteString(w, "{}")
		default:
			<-release
		}
	}))
	defer slow.Close()
	defer close(release)
	from := newSource(Metabase, slow.URL, config.NewSecret([]byte("key")), func(ctx context.Context, host string, port uint16) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(int(port))))
	})
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	_, err := from.readAll(ctx)
	if known := new(server.APIError); !errors.As(err, &known) || known.Code != "source_too_slow" {
		t.Errorf("the error is %v", err)
	}
}

func TestIsAfterOrder(t *testing.T) {
	for sql, want := range map[string]bool{
		"SELECT * FROM t ORDER BY ": true, "SELECT a FROM t GROUP  BY f(a, (b)), ": true, "SELECT sum(x) OVER (ORDER BY a, ": true,
		"SELECT * FROM t ORDER BY a LIMIT ": false, "SELECT f(ORDER BY a), ": false, "SELECT a FROM t ORDER BY f(": false,
		"(SELECT a FROM t ORDER BY a) UNION SELECT b, ": false, "SELECT 'order by ', ": false, "SELECT border_by, ": false,
	} {
		if got := isAfterOrder(sql); got != want {
			t.Errorf("%q: %t", sql, got)
		}
	}
	// Removing one pair after the other took minutes for this.
	const depth = 100_000
	done := make(chan bool, 1)
	go func() {
		done <- isAfterOrder("SELECT 1 ORDER BY " + strings.Repeat("(", depth) + strings.Repeat(")", depth) + ", ")
	}()
	select {
	case got := <-done:
		if !got {
			t.Error("deep parentheses hide the order")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("deep parentheses take too long")
	}
}

func TestANewChartTakesOnlyAClearPlace(t *testing.T) {
	id := "here"
	there, longGone, deleted := localItem{known: true, id: &id, wasPresent: true}, localItem{known: true, id: &id}, localItem{known: true, wasPresent: true}
	archived := there
	archived.archived = true
	for name, c := range map[string]struct {
		items map[string]localItem
		want  string
	}{
		"gone now":           {map[string]localItem{"5/7": there}, "5/7"},
		"gone now, not then": {map[string]localItem{"5/10": longGone, "5/7": there}, "5/7"},
		"gone for long":      {map[string]localItem{"5/7": longGone}, ""},
		"deleted here":       {map[string]localItem{"5/7": deleted}, ""},
		"archived here":      {map[string]localItem{"5/7": archived}, ""},
		"two are gone":       {map[string]localItem{"5/7": there, "5/8": there}, ""},
		"another query":      {map[string]localItem{"55/7": there}, ""},
		"still there":        {map[string]localItem{"5/6": there}, ""},
	} {
		q := &foundQuestion{Origin: "5"}
		q.ID = "5/9"
		if _, got := remembered(q, c.items, map[string]bool{"5/6": true, "5/9": true}); got != c.want {
			t.Errorf("%s: it took %q", name, got)
		}
	}
}
