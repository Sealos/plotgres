package reports

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
)

func tableOf(t *testing.T, v questions.Visualization, columns []query.Column, rows ...[]*string) *table {
	t.Helper()
	table := newTable(&questions.Question{Visualization: v}, 3)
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
	if want := []delivery.Figure{{Name: "All orders", Value: "1,234 pcs", Detail: "+234 pcs (+23.4%) from 1,000 pcs, last_year"}}; !reflect.DeepEqual(got.Figures, want) {
		t.Errorf("a key figure: %+v", got)
	}
	if got.Note != "From the first of 2 rows." {
		t.Errorf("the note is %q", got.Note)
	}
	gaps, one := query.Summary{HasGaps: true}, "1"
	pair := []*string{&one, &one}
	if note := tableOf(t, kpi, numbers, pair, pair).section("", gaps).Note; note != "From the first of 2 rows. Some periods without rows are missing." {
		t.Errorf("the note about gaps is %q", note)
	}
	if note := tableOf(t, questions.Visualization{Type: questions.Table}, numbers, pair, pair).section("", gaps).Note; note != "Some periods without rows are missing." {
		t.Errorf("the note about gaps under a table is %q", note)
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
