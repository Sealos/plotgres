package reports

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/runs"
	"github.com/Sealos/plotgres/internal/timeline"
)

func tableOf(t *testing.T, v questions.Visualization, columns []query.Column, rows ...[]*string) *table {
	t.Helper()
	table := newTable(&questions.Question{Visualization: v}, 3, address.MustParse("https://plotgres.example.org"))
	if err := table.Columns(t.Context(), columns); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		values := make([][]byte, len(row))
		for i, value := range row {
			if value != nil {
				values[i] = []byte(*value)
			}
		}
		if err := table.Row(t.Context(), values); err != nil {
			t.Fatal(err)
		}
	}
	return table
}

func sectionOf(t *testing.T, v questions.Visualization, columns []query.Column, rows ...[]string) delivery.Section {
	t.Helper()
	values := make([][]*string, len(rows))
	for i, row := range rows {
		values[i] = make([]*string, len(row))
		for c := range row {
			if row[c] != nullText {
				values[i][c] = &row[c]
			}
		}
	}
	return tableOf(t, v, columns, values...).section("Card", query.Summary{Rows: int64(len(rows))})
}

func TestGoalsAndTheSecondAxisHaveTheirOwnFormat(t *testing.T) {
	v := drawn(questions.Bar, "month", "revenue")
	v.NumberPrefix, v.RightNumberStyle = "€", "percent"
	v.Series = append(v.Series, questions.Series{Column: "rate", AsLine: true, RightAxis: true})
	revenue, rate, target := 50000.0, 0.25, "target"
	v.Goals = []questions.Goal{{Value: &revenue}, {Label: "Least", Value: &rate, RightAxis: true}, {Column: &target}}
	s := sectionOf(t, v, []query.Column{{Name: "month", Type: "text"}, {Name: "revenue", Type: "numeric"}, {Name: "rate", Type: "numeric"}, {Name: "target", Type: "numeric"}},
		[]string{"May", "40000", "0.5", "45000"})
	if got := fmt.Sprint(s.Table.Rows); got != "[[May €40,000 50% €45,000]]" {
		t.Errorf("rows = %s", got)
	}
	if s.Note != "Goal: €50,000. Least: 25%." {
		t.Errorf("note = %q", s.Note)
	}
}

func TestTheTableOfAChartWithGoalsHasItsSettings(t *testing.T) {
	v := drawn(questions.Bar, "month", "revenue")
	v.NumberPrefix = "€"
	plan, target, limit := 50000.0, "target", "limit"
	v.Goals = []questions.Goal{{Value: &plan}, {Column: &target}, {Column: &limit}}
	v.Columns = []questions.Column{
		{Column: "target", Label: "Goal of the month", NumberStyle: "compact", DateStyle: "auto", Link: &questions.Link{Kind: questions.LinkURL, URL: "https://example.org/{{limit}}"}},
		{Column: "limit", Hidden: true, NumberStyle: "auto", DateStyle: "auto"},
	}
	s := sectionOf(t, v, []query.Column{{Name: "month", Type: "text"}, {Name: "revenue", Type: "numeric"}, {Name: "target", Type: "numeric"}, {Name: "limit", Type: "numeric"}},
		[]string{"May", "40000", "45000", "60000"})
	// A column without settings of its own is written as in the chart.
	if got := fmt.Sprint(s.Table.Columns, s.Table.Rows); got != "[{month false} {revenue true} {Goal of the month true}] [[May €40,000 45K]]" {
		t.Errorf("table = %s", got)
	}
	if len(s.Table.Looks) != 1 || s.Table.Looks[0][2].Address != "https://example.org/60000" {
		t.Errorf("looks = %v", s.Table.Looks)
	}
	if s.Note != "Goal: €50,000." {
		t.Errorf("note = %q", s.Note)
	}
}

func TestChartsAreThoseOfTheApp(t *testing.T) {
	columns := func(x string) []query.Column {
		return []query.Column{{Name: "x", Type: x}, {Name: "y", Type: "numeric"}}
	}
	c := readCases(t)
	for _, test := range c.Lines {
		got := [][]string{}
		for _, p := range tableOf(t, drawn(questions.Line, "x", "y"), columns(test.Type), test.Rows...).inOrder() {
			got = append(got, []string{p.at, p.text})
		}
		if !reflect.DeepEqual(got, test.Points) {
			t.Errorf("%s: %v, want %v", test.Name, got, test.Points)
		}
	}
	for _, test := range c.Bars {
		table := tableOf(t, drawn(questions.Bar, "x", "y"), columns("text"), test.Rows...)
		if got, want := table.bars(), test.Lengths; want == nil && got != nil || want != nil && !reflect.DeepEqual(got, want[:min(len(want), table.most)]) {
			t.Errorf("%s: %v, want %v", test.Name, got, want)
		}
	}
	for _, test := range c.Pies {
		pie, group := drawn(questions.Pie, "x", "y"), "x"
		pie.GroupColumn, pie.Series = &group, append(pie.Series, questions.Series{Column: "x"}) // It has no use for them.
		table := tableOf(t, pie, columns("text"), test.Rows...)
		got := table.section("", query.Summary{}).Table.Rows
		if want := test.Slices[:min(len(test.Slices), table.most)]; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", test.Name, got, want)
		}
	}
	for _, test := range c.Figures {
		kpi := questions.Visualization{Type: questions.KPI, Series: []questions.Series{{Column: "y"}}}
		if got := tableOf(t, kpi, columns("date"), test.Rows...).section("", query.Summary{}).Figures; len(got) != 1 || got[0].Value != test.Value {
			t.Errorf("%s: %+v, want %s", test.Name, got, test.Value)
		}
	}
	for _, test := range c.Tables {
		for _, v := range []questions.Visualization{{Type: questions.Table}, drawn(questions.Line, "x", "y"), drawn(questions.Bar, "x", "y")} {
			got, shown := tableOf(t, v, columns("date"), test.Rows...).section("", query.Summary{Rows: int64(len(test.Rows))}), []string{}
			for _, row := range got.Table.Rows {
				shown = append(shown, row[1])
			}
			if note := got.Table.Rest(3, 8); !reflect.DeepEqual(shown, test.Shown) || note != test.Note {
				t.Errorf("%s as a %s: %v %q, want %v %q", test.Name, v.Type, shown, note, test.Shown, test.Note)
			}
			// What the chart ends with is the same row.
			if v.Type == questions.Line && test.Note != "" && strings.HasPrefix(test.Note, "The last") && !strings.Contains(got.TrendNote, " to "+latestIn(test.Rows)+" (") {
				t.Errorf("%s: the trend is %s", test.Name, got.TrendNote)
			}
		}
	}
}

// latestIn returns the number of the last row with a date.
func latestIn(rows [][]*string) (latest string) {
	for _, row := range rows {
		if row[0] != nil {
			latest = *row[1]
		}
	}
	return latest
}

// Not everything with a date is a time series: of open invoices, the first ones matter.
func TestWhatIsATimeSeries(t *testing.T) {
	due, amount, text, id := query.Column{Name: "due", Type: "date"}, query.Column{Name: "amount", Type: "numeric"}, query.Column{Name: "customer", Type: "text"}, query.Column{Name: "invoice_id", Type: "integer"}
	month := query.Column{Name: "due_month", Type: "date", Period: "month"}
	for name, test := range map[string]struct {
		v       questions.Visualization
		columns []query.Column
		want    bool
	}{
		"a date and amounts":            {questions.Visualization{Type: questions.Table}, []query.Column{due, amount}, true},
		"a list of invoices":            {questions.Visualization{Type: questions.Table}, []query.Column{due, amount, id}, false},
		"a list of customers":           {questions.Visualization{Type: questions.Table}, []query.Column{due, text, amount}, false},
		"months for each customer":      {questions.Visualization{Type: questions.Table}, []query.Column{month, text, amount}, true},
		"a chart of the same":           {drawn(questions.Line, "due", "amount"), []query.Column{due, text, amount}, true},
		"a chart by customer":           {drawn(questions.Bar, "customer", "amount"), []query.Column{due, text, amount}, false},
		"two dates":                     {questions.Visualization{Type: questions.Table}, []query.Column{due, amount, {Name: "paid", Type: "date"}}, false},
		"a pie, with the largest first": {drawn(questions.Pie, "due", "amount"), []query.Column{due, amount}, false},
	} {
		if err := (func() error {
			table := newTable(&questions.Question{Visualization: test.v}, 2, address.Public{})
			if err := table.Columns(t.Context(), test.columns); err != nil {
				return err
			}
			for _, date := range []string{"2026-01-01", "2026-01-02", "2026-01-03"} {
				row := [][]byte{}
				for _, c := range test.columns {
					value := "1"
					if c.Type == "date" {
						value = date
					}
					row = append(row, []byte(value))
				}
				if err := table.Row(t.Context(), row); err != nil {
					return err
				}
			}
			if got := table.section("", query.Summary{Rows: 3}).Table.Rest(2, 8) == "The last 2 of 3 rows."; got != test.want {
				t.Errorf("%s: %t", name, got)
			}
			// The end of what was cut is not the latest.
			if got := table.section("", query.Summary{Rows: 3, Truncation: query.TruncatedRows}).Table; got.LatestLast {
				t.Errorf("%s: the end of a cut result", name)
			}
			return nil
		})(); err != nil {
			t.Fatal(err)
		}
	}
}

func drawn(kind questions.ChartType, x, series string) questions.Visualization {
	return questions.Visualization{Type: kind, XColumn: &x, Series: []questions.Series{{Column: series}}}
}

func TestFigures(t *testing.T) {
	numbers := []query.Column{{Name: "orders", Type: "bigint"}, {Name: "last_year", Type: "numeric"}}
	got := sectionOf(t, questions.Visualization{Type: questions.Table}, numbers, []string{"1234", "NULL"})
	if want := []delivery.Figure{{Name: "orders", Value: "1,234"}, {Name: "last_year", Value: "NULL"}}; !reflect.DeepEqual(got.Figures, want) || got.Table != nil {
		t.Errorf("a single row: %+v", got)
	}
	compare := "last_year"
	kpi := questions.Visualization{Type: questions.KPI, CompareColumn: &compare, NumberSuffix: " pcs", Series: []questions.Series{{Column: "orders", Label: "All orders"}}}
	got = sectionOf(t, kpi, numbers, []string{"1234", "1000"}, []string{"1", "1"})
	if want := []delivery.Figure{{Name: "All orders", Value: "1,234 pcs", Row: "The first of 2 rows", Detail: "+234 pcs (+23.4%) from 1,000 pcs, last_year"}}; !reflect.DeepEqual(got.Figures, want) {
		t.Errorf("a key figure: %+v", got)
	}
	if got.Note != "" {
		t.Errorf("the note is %q", got.Note)
	}
	gaps, one := query.Summary{HasGaps: true}, "1"
	pair := []*string{&one, &one}
	if note := tableOf(t, kpi, numbers, pair, pair).section("", gaps).Note; note != "Some periods without rows are missing." {
		t.Errorf("the note about gaps is %q", note)
	}
	if note := tableOf(t, questions.Visualization{Type: questions.Table}, numbers, pair, pair).section("", gaps).Note; note != "Some periods without rows are missing." {
		t.Errorf("the note about gaps under a table is %q", note)
	}
	if cut := tableOf(t, questions.Visualization{Type: questions.Table}, numbers, pair).section("", query.Summary{Truncation: query.TruncatedBytes}); len(cut.Figures) != 2 || cut.Note != "From the first of more than 1 row." {
		t.Errorf("a row of a cut result: %+v", cut)
	}
	// The web app draws nothing either.
	for name, columns := range map[string][]query.Column{
		"a text to compare with": {numbers[0], {Name: "last_year", Type: "text"}}, "nothing to compare with": {numbers[0], {Name: "x", Type: "integer"}}, "two of one name": {numbers[0], numbers[0]},
	} {
		if got := sectionOf(t, kpi, columns, []string{"1", "2"}); got.Figures != nil || got.Table == nil {
			t.Errorf("a key figure with %s: %+v", name, got)
		}
	}
	if got = sectionOf(t, kpi, numbers); got.Table == nil || got.Table.Rest(3, 8) != "There are no rows." {
		t.Errorf("a key figure without a row: %+v", got)
	}
	if got = sectionOf(t, questions.Visualization{}, []query.Column{{Name: "name", Type: "text"}}, []string{"x"}); got.Table == nil {
		t.Errorf("a text is a figure: %+v", got)
	}
}

// A single row is shown as large numbers, which have the colours and links of the table.
func TestFiguresHaveTheLooksOfTheTable(t *testing.T) {
	dashboard, name, filter := "d1", "Sales", "f1"
	columns := []query.Column{{Name: "low", Type: "integer"}, {Name: "high", Type: "integer"}, {Name: "none", Type: "integer"}, {Name: "id", Type: "integer"}, {Name: "code", Type: "text"}}
	red := []questions.Rule{{Operator: "less", Value: "10", Color: "red"}, {Operator: "is_empty", Color: "gray"}}
	v := questions.Visualization{Type: questions.Table, Columns: []questions.Column{
		{Column: "low", Colors: red, Link: &questions.Link{Kind: questions.LinkURL, URL: "https://example.org/{{id}}/{{code}}"}},
		{Column: "high", Colors: red, Link: &questions.Link{Kind: questions.LinkDashboard, DashboardID: &dashboard, DashboardName: &name, Filters: []questions.LinkFilter{{FilterID: &filter, Column: "code", Name: "town", Type: "text"}}}},
		{Column: "none", Colors: red, Link: &questions.Link{Kind: questions.LinkURL, URL: "/questions/{{id}}"}},
		{Column: "id", Hidden: true}, {Column: "code", Hidden: true},
	}}
	want := []delivery.Figure{
		{Name: "low", Value: "5", Look: delivery.Look{Color: "red", Address: "https://example.org/7/a%20%26%20b"}},
		{Name: "high", Value: "50", Look: delivery.Look{Address: "https://plotgres.example.org/dashboards/d1?town=a%20%26%20b"}},
		{Name: "none", Value: "NULL", Look: delivery.Look{Color: "gray"}},
	}
	got := sectionOf(t, v, columns, []string{"5", "50", "NULL", "7", "a & b"})
	if !reflect.DeepEqual(got.Figures, want) {
		t.Errorf("the figures are %+v", got.Figures)
	}
	if size := sizeOf(got); size != len("Cardlowhighnone550NULL")+len(want[0].Look.Address)+len(want[1].Look.Address) {
		t.Errorf("their size is %d", size)
	}
}

func TestTables(t *testing.T) {
	columns := []query.Column{{Name: "day", Type: "timestamp with time zone"}, {Name: "paid", Type: "boolean"}, {Name: "note", Type: "text"}, {Name: "total", Type: "numeric"}, {Name: "order_id", Type: "integer"}}
	rows := [][]string{
		{"2026-01-01 00:00:00+00", "t", "two\nlines\x00", "12345.60", "12345"}, {"2026-01-02 00:00:00+00", "f", "NULL", "1", "1"},
		{"NULL", "NULL", strings.Repeat("ä", 300), "1", "1"}, {"2026-01-04 00:00:00+00", "f", "", "1", "1"},
	}
	got := sectionOf(t, questions.Visualization{}, columns, rows...).Table
	want := [][]string{{"2026-01-01", "true", "two lines ", "12,345.60", "12345"}, {"2026-01-02", "false", "NULL", "1", "1"}, {"NULL", "NULL", strings.Repeat("ä", 199) + "…", "1", "1"}}
	if !reflect.DeepEqual(got.Rows, want) || got.Total != 4 || got.Columns[0].Right || !got.Columns[3].Right {
		t.Errorf("the table is %+v", got)
	}
	var many []query.Column
	var values []string
	for i := range 12 {
		many, values = append(many, query.Column{Name: fmt.Sprint(i), Type: "text"}), append(values, "x")
	}
	if got = sectionOf(t, questions.Visualization{}, many, values).Table; len(got.Rows[0]) != maxColumns || got.HiddenColumns != 4 {
		t.Errorf("a wide table is %+v", got)
	}
}

// What the builder made is written for people, and files keep the names and the text of PostgreSQL.
func TestHeadingsAndPeriods(t *testing.T) {
	columns := []query.Column{{Name: "placed_month", Title: "Month of placed", Period: "month", Type: "timestamp with time zone"}, {Name: "count", Title: "Number of rows", Type: "bigint"}}
	rows := [][]string{{"2026-09-01 00:00:00+02", "1"}, {"2026-10-01 00:00:00+02", "2"}, {"2026-11-01 00:00:00+01", "3"}, {"NULL", "4"}}
	got := sectionOf(t, drawn(questions.Line, "placed_month", "count"), columns, rows...)
	if want := [][]string{{"Oct 2026", "2"}, {"Nov 2026", "3"}, {"NULL", "4"}}; !reflect.DeepEqual(got.Table.Rows, want) || got.Table.Columns[0].Name != "Month of placed" || got.Table.Columns[1].Name != "Number of rows" {
		t.Errorf("the table is %+v", got.Table)
	}
	if want := "From 1 (Sept 2026) to 3 (Nov 2026). Lowest 1, highest 3."; got.TrendNote != want {
		t.Errorf("the trend is %q", got.TrendNote)
	}
	kpi := questions.Visualization{Type: questions.KPI, Series: []questions.Series{{Column: "count"}}}
	if got := sectionOf(t, kpi, columns, rows...).Figures; len(got) != 1 || got[0].Name != "Number of rows" {
		t.Errorf("the figure is %+v", got)
	}
	if got := sectionOf(t, questions.Visualization{Type: questions.Table}, columns[1:], []string{"12"}).Figures; len(got) != 1 || got[0].Name != "Number of rows" {
		t.Errorf("the figures of a row are %+v", got)
	}
}

func TestBars(t *testing.T) {
	columns := []query.Column{{Name: "country", Type: "text"}, {Name: "sales", Type: "numeric"}}
	for name, test := range map[string]struct {
		v    questions.Visualization
		rows [][]string
		want []float64
	}{
		"bars":      {drawn(questions.Bar, "country", "sales"), [][]string{{"IT", "10"}, {"DE", "5"}, {"FR", "NULL"}}, []float64{1, 0.5, 0}},
		"pie":       {drawn(questions.Pie, "country", "sales"), [][]string{{"IT", "10"}, {"DE", "0"}}, []float64{1, 0}},
		"negative":  {drawn(questions.Bar, "country", "sales"), [][]string{{"IT", "10"}, {"DE", "-5"}}, nil},
		"zeros":     {drawn(questions.Bar, "country", "sales"), [][]string{{"IT", "0"}, {"DE", "0"}}, nil},
		"NaN":       {drawn(questions.Bar, "country", "sales"), [][]string{{"IT", "NaN"}, {"DE", "1"}}, []float64{0, 1}},
		"longer":    {drawn(questions.Bar, "country", "sales"), [][]string{{"IT", "5"}, {"DE", "1"}, {"FR", "1"}, {"ES", "10"}}, []float64{0.5, 0.1, 0.1}},
		"less":      {drawn(questions.Bar, "country", "sales"), [][]string{{"IT", "5"}, {"DE", "1"}, {"FR", "1"}, {"ES", "-10"}}, nil},
		"a table":   {drawn(questions.Table, "country", "sales"), [][]string{{"IT", "10"}, {"DE", "5"}}, nil},
		"no column": {drawn(questions.Bar, "country", "gone"), [][]string{{"IT", "10"}, {"DE", "5"}}, nil},
	} {
		if got := sectionOf(t, test.v, columns, test.rows...).Table.Bars; !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestTrends(t *testing.T) {
	columns := []query.Column{{Name: "day", Type: "date"}, {Name: "sales", Type: "integer"}}
	rows := [][]string{{"2026-01-01", "1000"}, {"2026-01-02", "NULL"}, {"2026-01-03", "3000"}, {"2026-01-04", "2000"}, {"2026-01-05", "8000"}}
	const line, note = "▁▃▂█", "From 1,000 (2026-01-01) to 8,000 (2026-01-05). Lowest 1,000, highest 8,000."
	if got := sectionOf(t, drawn(questions.Line, "day", "sales"), columns, rows...); got.Trend != line || got.TrendNote != note || got.Table == nil {
		t.Errorf("%s %s", got.Trend, got.TrendNote)
	}
	for i := range len(rows) / 2 {
		rows[i], rows[len(rows)-1-i] = rows[len(rows)-1-i], rows[i]
	}
	if got := sectionOf(t, drawn(questions.Area, "day", "sales"), columns, rows...); got.Trend != line || got.TrendNote != note {
		t.Errorf("the newest first: %s %s", got.Trend, got.TrendNote)
	}
	var many [][]string
	for i := range 365 {
		many = append(many, []string{"2026-01-01", fmt.Sprint(i)})
	}
	if got := sectionOf(t, drawn(questions.Line, "day", "sales"), columns, many...).Trend; len([]rune(got)) != maxMarks || !strings.HasPrefix(got, "▁") || !strings.HasSuffix(got, "█") {
		t.Errorf("of many rows: %s", got)
	}
	if got := sectionOf(t, drawn(questions.Bar, "day", "sales"), columns, rows...).Trend; got != "" {
		t.Errorf("of bars: %s", got)
	}
}

// The same format as in the chart, and a number is never cut before it is written.
func TestValuesOfChartsHaveTheirFormat(t *testing.T) {
	columns := []query.Column{{Name: "code", Type: "integer"}, {Name: "share", Type: "numeric"}, {Name: "total", Type: "numeric"}}
	v := drawn(questions.Bar, "code", "share")
	v.NumberStyle = "percent"
	got := sectionOf(t, v, columns, []string{"12345", "0.25", "12345"}, []string{"2026", "0." + strings.Repeat("3", 300), "1"}).Table.Rows
	if want := [][]string{{"12345", "25%", "12,345"}, {"2026", "33.33%", "1"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("the rows are %v", got)
	}
	// Close numbers can have the same position.
	days := []query.Column{{Name: "day", Type: "date"}, {Name: "n", Type: "bigint"}}
	note := sectionOf(t, drawn(questions.Line, "day", "n"), days, []string{"2026-01-01", "9007199254740993"}, []string{"2026-01-02", "9007199254740992"}, []string{"2026-01-03", "9007199254740993"}).TrendNote
	if !strings.HasSuffix(note, "Lowest 9,007,199,254,740,992, highest 9,007,199,254,740,993.") {
		t.Error(note)
	}
}

// now is in the middle of December.
var now = timeline.At(time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC))

func sectionNow(t *testing.T, v questions.Visualization, summary query.Summary, columns []query.Column, rows ...[2]string) delivery.Section {
	t.Helper()
	table := newTable(&questions.Question{Visualization: v}, 3, address.MustParse("https://plotgres.example.org"))
	table.About(timeline.Run{Now: now, Visualization: v})
	if err := table.Columns(t.Context(), columns); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		values := [][]byte{nil, []byte(row[1])}
		if row[0] != "" {
			values[0] = []byte(row[0])
		}
		if err := table.Row(t.Context(), values); err != nil {
			t.Fatal(err)
		}
	}
	summary.Rows = int64(len(rows))
	return table.section("", summary)
}

func TestTheLatestRowsAreUpToNow(t *testing.T) {
	columns := []query.Column{{Name: "due", Type: "date"}, {Name: "amount", Type: "numeric"}}
	row := func(day string) [2]string { return [2]string{day, strings.TrimLeft(day[8:], "0")} }
	due := [][2]string{row("2026-12-01"), row("2026-12-02"), row("2026-12-03"), row("2026-12-23"), row("2026-12-24"), row("2026-12-25")}
	for name, test := range map[string]struct {
		summary query.Summary
		rows    [][2]string
		shown   string
		note    string
	}{
		"with later ones":         {query.Summary{}, due, "[2 3 23]", "The last 3 of 4 rows up to now. 2 rows after these are not shown."},
		"with one without a date": {query.Summary{}, append(slices.Clone(due), [2]string{"", "0"}), "[2 3 23]", "The last 3 of 4 rows up to now. 3 rows after these are not shown."},
		"all fit":                 {query.Summary{}, due[3:], "[23 24 25]", ""},
		"only later ones":         {query.Summary{}, [][2]string{row("2026-12-24"), row("2026-12-25"), row("2026-12-26"), row("2026-12-27")}, "[24 25 26]", "The first 3 of 4 rows."},
		"with infinity":           {query.Summary{}, append(slices.Clone(due), [2]string{"infinity", "0"}), "[1 2 3]", "The first 3 of 7 rows."},
		"at the limit":            {query.Summary{Limited: true}, due[:4], "[1 2 3]", "The first 3 of 4 rows."},
	} {
		got := sectionNow(t, questions.Visualization{Type: questions.Table}, test.summary, columns, test.rows...).Table
		shown := []string{}
		for _, row := range got.Rows {
			shown = append(shown, row[1])
		}
		if note := got.Rest(3, 8); fmt.Sprint(shown) != test.shown || note != test.note {
			t.Errorf("%s: %v %q, want %s %q", name, shown, note, test.shown, test.note)
		}
	}
}

func TestReportsMarkWhatIsNotOver(t *testing.T) {
	month, n := query.Column{Name: "month", Type: "date", Period: "month"}, query.Column{Name: "n", Type: "numeric"}
	months := [][2]string{{"2026-10-01", "5"}, {"2026-11-01", "9"}, {"2026-12-01", "4"}, {"2027-01-01", "0"}}
	for want, test := range map[string]struct {
		column query.Column
		rows   [][2]string
	}{
		"From 5 (Oct 2026) to 4 (Dec 2026, not over yet). Lowest 4, highest 9.":                         {month, months[:3]},
		"From 5 (Oct 2026) to 0 (Jan 2027). Up to now 4 (Dec 2026, not over yet). Lowest 0, highest 9.": {month, months},
		"From 5 (2026-10-01) to 4 (2026-12-01, not over yet). Lowest 4, highest 9.":                     {query.Column{Name: "month", Type: "date"}, months[:3]},
		"From 5 (2026-10-02) to 4 (2026-12-01). Lowest 4, highest 9.":                                   {query.Column{Name: "month", Type: "date"}, [][2]string{{"2026-10-02", "5"}, {"2026-11-01", "9"}, {"2026-12-01", "4"}}},
	} {
		if got := sectionNow(t, drawn(questions.Line, "month", "n"), query.Summary{}, []query.Column{test.column, n}, test.rows...).TrendNote; got != want {
			t.Errorf("the trend is %q, want %q", got, want)
		}
	}
	// Tables, bars and several series are tables in a report.
	sql, both := query.Column{Name: "month", Type: "date"}, drawn(questions.Line, "month", "n")
	both.Series = append(both.Series, questions.Series{Column: "month"})
	for name, test := range map[string]struct {
		v      questions.Visualization
		column query.Column
		rows   [][2]string
		want   string
	}{
		"a table":                {questions.Visualization{Type: questions.Table}, month, months[:3], "[Oct 2026 Nov 2026 Dec 2026, not over yet]"},
		"the last of more":       {questions.Visualization{Type: questions.Table}, month, months, "[Oct 2026 Nov 2026 Dec 2026, not over yet]"},
		"bars":                   {drawn(questions.Bar, "month", "n"), month, months[:3], "[Oct 2026 Nov 2026 Dec 2026, not over yet]"},
		"several series":         {both, month, months[:3], "[Oct 2026 Nov 2026 Dec 2026, not over yet]"},
		"SQL":                    {questions.Visualization{Type: questions.Table}, sql, months[:3], "[2026-10-01 2026-11-01 2026-12-01, not over yet]"},
		"SQL without any period": {questions.Visualization{Type: questions.Table}, sql, months[1:3], "[2026-11-01 2026-12-01]"},
	} {
		dates := []string{}
		for _, row := range sectionNow(t, test.v, query.Summary{}, []query.Column{test.column, n}, test.rows...).Table.Rows {
			dates = append(dates, row[0])
		}
		if fmt.Sprint(dates) != test.want {
			t.Errorf("%s: %v, want %s", name, dates, test.want)
		}
	}
	if got := sectionNow(t, drawn(questions.Line, "month", "n"), query.Summary{Limited: true}, []query.Column{month, n}, months[:3]...).TrendNote; !strings.HasSuffix(got, "The question has a limit, so other rows can be missing.") {
		t.Errorf("the trend at the limit is %q", got)
	}
	kpi := questions.Visualization{Type: questions.KPI, Series: []questions.Series{{Column: "n"}}}
	december := " is not over yet, so its values can still change."
	for _, test := range []struct{ row, note string }{{"Dec 2026, the latest of 2 months", "Dec 2026" + december}, {"The latest of 2 months", "This period" + december}} {
		got := sectionNow(t, kpi, query.Summary{}, []query.Column{month, n}, months[2], months[1])
		if got.Figures[0].Row != test.row || got.Note != test.note {
			t.Errorf("%q, %q, want %+v", got.Figures[0].Row, got.Note, test)
		}
		// What is hidden in the table is in no email.
		kpi.Columns = []questions.Column{{Column: "month", Hidden: true}}
	}
	for _, hidden := range []string{"month", "n"} {
		line := drawn(questions.Line, "month", "n")
		line.Columns = []questions.Column{{Column: hidden, Hidden: true}}
		if got := sectionNow(t, line, query.Summary{}, []query.Column{month, n}, months[:3]...); got.Trend != "" || got.TrendNote != "" {
			t.Errorf("the trend has the hidden column %s: %q", hidden, got.TrendNote)
		}
	}
}

// Hiding a column in the table is how somebody keeps it out of messages.
func TestFiguresFromHiddenColumns(t *testing.T) {
	compare, target := "last_year", "target"
	columns := []query.Column{{Name: "secret_sales", Type: "bigint"}, {Name: "last_year", Type: "numeric"}, {Name: "target", Type: "bigint"}}
	kpi := questions.Visualization{Type: questions.KPI, CompareColumn: &compare, Series: []questions.Series{{Column: "secret_sales", Label: "Sales"}}}
	gauge := questions.Visualization{Type: questions.Gauge, Goals: []questions.Goal{{Column: &target}}, Series: kpi.Series}
	for name, test := range map[string]struct {
		v      questions.Visualization
		hidden string
		want   delivery.Section
	}{
		"the number":               {kpi, "secret_sales", delivery.Section{Title: "Card", Note: hiddenFigure}},
		"the number of a gauge":    {gauge, "secret_sales", delivery.Section{Title: "Card", Note: hiddenFigure}},
		"what it is compared with": {kpi, "last_year", delivery.Section{Title: "Card", Figures: []delivery.Figure{{Name: "Sales", Value: "7,341"}}}},
		"the goal of a gauge":      {gauge, "target", delivery.Section{Title: "Card", Figures: []delivery.Figure{{Name: "Sales", Value: "7,341"}}}},
		"another column":           {kpi, "target", delivery.Section{Title: "Card", Figures: []delivery.Figure{{Name: "Sales", Value: "7,341", Detail: "+1,341 (+22.4%) from 6,000, last_year"}}}},
	} {
		test.v.Columns = []questions.Column{{Column: test.hidden, Hidden: true}}
		if got := sectionOf(t, test.v, columns, []string{"7341", "6000", "8000"}); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s: %+v, want %+v", name, got, test.want)
		}
	}
}

func TestAFileNeedsAColumn(t *testing.T) {
	columns := []query.Column{{Name: "sales", Type: "bigint"}, {Name: "target", Type: "bigint"}}
	for name, test := range map[string]struct {
		hidden []questions.Column
		want   string
	}{
		"every column is hidden": {[]questions.Column{{Column: "sales", Hidden: true}, {Column: "target", Hidden: true}}, ""},
		"one is left":            {[]questions.Column{{Column: "sales", Hidden: true}}, "target\r\n8000\r\n"},
	} {
		v := questions.Visualization{Type: questions.KPI, Series: []questions.Series{{Column: "sales"}}, Columns: test.hidden}
		c, table, file := &collection{names: map[string]bool{}}, newTable(&questions.Question{Visualization: v}, 3, address.Public{}), runs.NewFile(1000)
		to := both{table, file}
		if err := to.Columns(t.Context(), columns); err != nil {
			t.Fatal(err)
		}
		if err := to.Row(t.Context(), [][]byte{[]byte("7341"), []byte("8000")}); err != nil {
			t.Fatal(err)
		}
		section := table.section("Sales", query.Summary{Rows: 1})
		got := c.attach(&section, table, file, "Sales", query.Summary{Rows: 1})
		if (got != nil) != (test.want != "") || (section.FileNote != "") != (test.want != "") || got != nil && !strings.HasSuffix(string(got.Content), test.want) {
			t.Errorf("%s: %+v with %q", name, got, section.FileNote)
		}
	}
}

// The bars beside a table, and the order of slices, would tell the values of a hidden column.
func TestHiddenValuesHaveNoBarsAndNoOrder(t *testing.T) {
	columns := []query.Column{{Name: "city", Type: "text"}, {Name: "sales", Type: "bigint"}}
	rows := [][]string{{"Oslo", "10"}, {"Rome", "30"}, {"Bern", "20"}, {"Paris", "40"}} // One more than the table has room for.
	for _, kind := range []questions.ChartType{questions.Bar, questions.Pie} {
		v := drawn(kind, "city", "sales")
		if got := sectionOf(t, v, columns, rows...); len(got.Table.Bars) != 3 {
			t.Errorf("%s: without a hidden column, there are bars: %+v", kind, got.Table)
		}
		v.Columns = []questions.Column{{Column: "sales", Hidden: true}}
		got := sectionOf(t, v, columns, rows...)
		if want := [][]string{{"Oslo"}, {"Rome"}, {"Bern"}}; !reflect.DeepEqual(got.Table.Rows, want) || got.Table.Bars != nil {
			t.Errorf("%s: %v with the bars %v, want %v without any", kind, got.Table.Rows, got.Table.Bars, want)
		}
	}
}

// The web app has the same cases.
func TestTheRowOfAFigure(t *testing.T) {
	content, err := os.ReadFile("../../web/src/results/firstRowCases.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Now   time.Time
		Cases []struct {
			Name, Type, Period string
			More, Oldest       bool
			Limited            bool
			GoingOn            bool `json:"going_on"`
			Rows               []*string
			Text               *string
		}
	}
	if err := json.Unmarshal(content, &file); err != nil || len(file.Cases) == 0 {
		t.Fatalf("%d cases, %v", len(file.Cases), err)
	}
	for _, test := range file.Cases {
		var dates *timeline.Dates
		if kind := cmp.Or(test.Type, "date"); timeline.IsTemporal(kind) {
			dates = timeline.Follow(timeline.At(file.Now), query.Column{Name: "at", Type: kind, Period: test.Period})
			for _, text := range test.Rows {
				if text == nil {
					dates.Add(nil)
				} else {
					dates.Add([]byte(*text))
				}
			}
		}
		summary, want := query.Summary{Limited: test.Limited}, ""
		if test.More {
			summary.Truncation = query.TruncatedRows
		}
		if test.Text != nil {
			want = *test.Text
		}
		first := timeline.First(dates, len(test.Rows), summary)
		if got := rowInWords(first); got != want || (first.Place == timeline.PlaceOldest) != test.Oldest || first.GoingOn != test.GoingOn {
			t.Errorf("%s: %q and %+v, want %q", test.Name, got, first, want)
		}
	}
}

// Nobody can read coordinates in an email.
func TestPlacesAreInWords(t *testing.T) {
	place, long := `{"type":"Point","coordinates":[4.9,52.37]}`, `{"points":900,"type":"LineString","coordinates":[`+strings.Repeat("[1.5,2.5],", 200)+`[1,2]]}`
	x := "shape"
	for name, test := range map[string]struct {
		v    questions.Visualization
		kind string
		note string
	}{
		"a map":                     {questions.Visualization{Type: questions.Map, XColumn: &x}, "geography", "Plotgres shows these places on a map."},
		"a map of GeoJSON":          {questions.Visualization{Type: questions.Map, XColumn: &x}, "jsonb", "Plotgres shows these places on a map."},
		"a table with places in it": {questions.Visualization{Type: questions.Table}, "geometry", ""},
	} {
		section := sectionOf(t, test.v, []query.Column{{Name: "name", Type: "text"}, {Name: "shape", Type: test.kind}}, []string{"Shop", place}, []string{"Route", long}, []string{"Online", nullText})
		if got := fmt.Sprint(section.Table.Rows); got != "[[Shop 52.37° N, 4.9° E] [Route Line with 900 points] [Online NULL]]" || section.Note != test.note {
			t.Errorf("%s: %s, %q", name, got, section.Note)
		}
	}
}

// Links and colours are about the value and not about its words, as in the web app.
func TestPlacesKeepTheirLinksAndColours(t *testing.T) {
	place, long := `{"type":"Point","coordinates":[4.9,52.37]}`, `{"type":"LineString","coordinates":[`+strings.Repeat("[1.5,2.5],", 300)+`[1,2]]}`
	v := questions.Visualization{Type: questions.Table, Columns: []questions.Column{
		{Column: "secret", Hidden: true, NumberStyle: "auto", DateStyle: "auto"},
		{Column: "shape", Label: "Where", NumberStyle: "auto", DateStyle: "auto", Link: &questions.Link{Kind: questions.LinkURL, URL: "https://example.org/{{shape}}"},
			Colors: []questions.Rule{{Operator: "contains", Value: `"Point"`, Color: "green"}}},
	}}
	columns := []query.Column{{Name: "secret", Type: "geometry"}, {Name: "shape", Type: "geometry"}}
	table := sectionOf(t, v, columns, []string{place, place}, []string{place, long}).Table
	if got := fmt.Sprint(table.Rows); got != "[[52.37° N, 4.9° E] [Line with 301 points]]" || len(table.Columns) != 1 || table.Columns[0].Name != "Where" {
		t.Errorf("%s below %+v", got, table.Columns)
	}
	if look := table.Looks[0][0]; look.Color != "green" || look.Address != "https://example.org/"+strings.ReplaceAll(url.QueryEscape(place), "+", "%20") {
		t.Errorf("the point has %+v", look)
	}
	if look := table.Looks[1][0]; look.Color != "" || look.Address != "" {
		t.Errorf("the line, which is too long for a link, has %+v", look)
	}
}

func TestGaugesFunnelsAndBoxes(t *testing.T) {
	x, target, goal := "step", "target", 80.0
	numbers := []query.Column{{Name: "score", Type: "integer"}, {Name: "target", Type: "integer"}}
	gauge := questions.Visualization{Type: questions.Gauge, NumberSuffix: " %", Series: []questions.Series{{Column: "score", Label: "Score"}}}
	for name, test := range map[string]struct {
		goals []questions.Goal
		want  string
	}{
		"no goal":            {nil, ""},
		"a fixed goal":       {[]questions.Goal{{Value: &goal}}, "Goal: 80 %"},
		"a goal of a column": {[]questions.Goal{{Column: &target}}, "target: 90 %"},
	} {
		gauge.Goals = test.goals
		got := sectionOf(t, gauge, numbers, []string{"72", "90"})
		if want := []delivery.Figure{{Name: "Score", Value: "72 %", Detail: test.want}}; !reflect.DeepEqual(got.Figures, want) {
			t.Errorf("%s: %+v", name, got.Figures)
		}
	}
	funnel := questions.Visualization{Type: questions.Funnel, XColumn: &x, Series: []questions.Series{{Column: "people"}}}
	got := sectionOf(t, funnel, []query.Column{{Name: "step", Type: "text"}, {Name: "people", Type: "bigint"}}, []string{"Paid", "50"}, []string{"Visited", "200"})
	if got.Table == nil || len(got.Table.Bars) != 2 || got.Table.Rows[0][0] != "Paid" {
		t.Errorf("a funnel, in the order of its rows: %+v", got.Table)
	}
	box := questions.Visualization{Type: questions.Boxplot, Series: []questions.Series{}}
	got = sectionOf(t, box, []query.Column{{Name: "median", Type: "double precision"}, {Name: "outliers", Type: "double precision[]"}}, []string{"5", "{1,2}"})
	if got.Table == nil || len(got.Table.Rows[0]) != 1 || got.Table.HiddenColumns != 1 {
		t.Errorf("a box: %+v", got)
	}
}
