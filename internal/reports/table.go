package reports

import (
	"context"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
)

const (
	// maxFigures is how many numbers of a single row are read at once, as in the web app.
	maxFigures = 6
	nullText   = "NULL"

	// maxPoints is of how many rows a trend can be, and maxMarks how wide it is.
	maxPoints = 10_000
	maxMarks  = 30
)

// table is a query.Consumer that keeps the first rows of a result, and what a trend needs.
type table struct {
	question *questions.Question
	most     int // rows
	columns  []query.Column
	rows     [][]*string // the first columns only
	count    int
	points   []point
}

type point struct {
	at, text string
	value    float64
}

func newTable(q *questions.Question, most int) *table { return &table{question: q, most: most} }

// Columns implements query.Consumer. It can be called again as long as there was no row.
func (t *table) Columns(_ context.Context, columns []query.Column) error {
	t.columns = slices.Clone(columns)
	return nil
}

// Row implements query.Consumer.
func (t *table) Row(_ context.Context, values [][]byte) error {
	if t.count++; t.count <= t.most {
		row := make([]*string, len(values))
		for i, value := range values {
			// A figure or a bar can be of a column that the table does not show.
			if value != nil && (i < maxColumns || t.isDrawn(i)) {
				text := oneLine(value)
				row[i] = &text
			}
		}
		t.rows = append(t.rows, row)
	}
	if series, at := t.trendOf(); series >= 0 && t.count <= maxPoints && values[series] != nil {
		text := string(values[series])
		if value, err := strconv.ParseFloat(text, 64); err == nil && !math.IsNaN(value) && !math.IsInf(value, 0) {
			t.points = append(t.points, point{oneLine(values[at]), text, value})
		}
	}
	return nil
}

// oneLine is a value without line breaks, and not longer than a cell.
func oneLine(value []byte) string {
	// More bytes than this many characters have.
	if len(value) > 4*maxCell+4 {
		value = value[:4*maxCell+4]
	}
	return delivery.Shorten(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(string(value), "�")), maxCell)
}

func (t *table) indexOf(name *string) int {
	return slices.IndexFunc(t.columns, func(c query.Column) bool { return name != nil && c.Name == *name })
}

func (t *table) isDrawn(column int) bool {
	v := t.question.Visualization
	return column == t.indexOf(v.CompareColumn) || slices.ContainsFunc(v.Series, func(s questions.Series) bool { return s.Column == t.columns[column].Name })
}

// single returns the columns of a chart with one series, or -1.
func (t *table) single(types ...questions.ChartType) (series, at int) {
	v := t.question.Visualization
	if !slices.Contains(types, v.Type) || len(v.Series) != 1 || v.GroupColumn != nil {
		return -1, -1
	}
	series, at = t.indexOf(&v.Series[0].Column), t.indexOf(v.XColumn)
	if series < 0 || at < 0 || !isNumeric(t.columns[series].Type) {
		return -1, -1
	}
	return series, at
}

func (t *table) trendOf() (series, at int) { return t.single(questions.Line, questions.Area) }

func isNumeric(name string) bool {
	return slices.Contains([]string{"smallint", "integer", "bigint", "numeric", "real", "double precision"}, name)
}

func isTemporal(name string) bool { return name == "date" || strings.HasPrefix(name, "timestamp") }

// section shows the result as figures if that is possible, and as a table otherwise.
func (t *table) section(title string, summary query.Summary) delivery.Section {
	s := delivery.Section{Title: title}
	if s.Figures = t.figures(); len(s.Figures) > 0 {
		return s
	}
	s.Trend, s.TrendNote = t.trend(summary)
	s.Table = &delivery.Table{Rows: [][]string{}, Total: summary.Rows, AtLeast: summary.Truncation != query.Complete, HiddenColumns: max(0, len(t.columns)-maxColumns)}
	shown := t.columns[:min(len(t.columns), maxColumns)]
	write := make([]func(string) string, len(shown))
	for i, column := range shown {
		s.Table.Columns = append(s.Table.Columns, delivery.Column{Name: oneLine([]byte(column.Name)), Right: isNumeric(column.Type) || column.Type == "money"})
		write[i] = t.writer(i)
	}
	for _, row := range t.rows {
		cells := make([]string, len(shown))
		for i := range cells {
			if cells[i] = nullText; row[i] != nil {
				cells[i] = write[i](*row[i])
			}
		}
		s.Table.Rows = append(s.Table.Rows, cells)
	}
	s.Table.Bars = t.bars()
	return s
}

// midnight is the time in what date_trunc makes, which says nothing.
var midnight = regexp.MustCompile(` 00:00:00([+-][0-9:]+)?$`)

// writer returns how the values of a column are written for people.
func (t *table) writer(column int) func(string) string {
	c := t.columns[column]
	switch {
	case isNumeric(c.Type):
		return styleOfColumn(c.Name, true).write
	case c.Type == "boolean":
		return func(text string) string {
			if text == "t" {
				return "true"
			}
			return "false"
		}
	case isTemporal(c.Type) && !slices.ContainsFunc(t.rows, func(row []*string) bool { return row[column] != nil && !midnight.MatchString(*row[column]) }):
		return withoutMidnight
	}
	return func(text string) string { return text }
}

func withoutMidnight(text string) string { return midnight.ReplaceAllString(text, "") }

// figures are the number of a KPI card, or those of a single row that has nothing else.
func (t *table) figures() []delivery.Figure {
	if len(t.rows) == 0 {
		return nil
	}
	first, v := t.rows[0], t.question.Visualization
	if v.Type == questions.KPI && len(v.Series) > 0 {
		column := t.indexOf(&v.Series[0].Column)
		if column < 0 || !isNumeric(t.columns[column].Type) {
			return nil
		}
		f, style := delivery.Figure{Name: v.Series[0].Label, Value: nullText}, styleOf(v)
		if f.Name == "" {
			f.Name = v.Series[0].Column
		}
		if first[column] != nil {
			f.Value = style.write(*first[column])
			if before := t.indexOf(v.CompareColumn); before >= 0 && first[before] != nil {
				if change := style.change(*first[column], *first[before]); change != "" {
					f.Detail = change + ", " + t.columns[before].Name
				}
			}
		}
		return []delivery.Figure{f}
	}
	if t.count != 1 || len(t.columns) > maxFigures || slices.ContainsFunc(t.columns, func(c query.Column) bool { return !isNumeric(c.Type) }) {
		return nil
	}
	figures := make([]delivery.Figure, len(t.columns))
	for i, column := range t.columns {
		if figures[i] = (delivery.Figure{Name: oneLine([]byte(column.Name)), Value: nullText}); first[i] != nil {
			figures[i].Value = styleOfColumn(column.Name, false).write(*first[i])
		}
	}
	return figures
}

// bars compare the rows of a bar or pie chart with one series. There are none if a value has no
// length.
func (t *table) bars() []float64 {
	series, _ := t.single(questions.Bar, questions.Pie)
	if series < 0 || len(t.rows) < 2 {
		return nil
	}
	bars, most := make([]float64, len(t.rows)), 0.0
	for i, row := range t.rows {
		if row[series] == nil {
			continue
		}
		value, err := strconv.ParseFloat(*row[series], 64)
		if err != nil || !(value >= 0) || math.IsInf(value, 0) {
			return nil
		}
		bars[i], most = value, max(most, value)
	}
	if most == 0 {
		return nil
	}
	for i := range bars {
		bars[i] /= most
	}
	return bars
}

var marks = []rune(delivery.TrendMarks)

// trend draws the line of a chart with one series. Each mark is the average of as many rows as
// needed.
func (t *table) trend(summary query.Summary) (line, note string) {
	series, at := t.trendOf()
	points := t.points
	if series < 0 || len(points) < 3 || summary.Truncation != query.Complete || t.count > maxPoints {
		return "", ""
	}
	first, last := points[0], points[len(points)-1]
	if isTemporal(t.columns[at].Type) && first.at > last.at { // The newest row came first.
		points = slices.Clone(points)
		slices.Reverse(points)
		first, last = last, first
	}
	count := min(len(points), maxMarks)
	averages := make([]float64, count)
	for i := range averages {
		some := points[i*len(points)/count : (i+1)*len(points)/count]
		for _, p := range some {
			averages[i] += p.value / float64(len(some))
		}
	}
	low, high := slices.Min(averages), slices.Max(averages)
	for _, average := range averages {
		mark := 0
		if high > low {
			mark = int(math.Round((average - low) / (high - low) * float64(len(marks)-1)))
		}
		line += string(marks[mark])
	}
	style, by := styleOf(t.question.Visualization), func(a, b point) int { return int(math.Copysign(1, a.value-b.value)) }
	return line, "From " + style.write(first.text) + " (" + withoutMidnight(first.at) + ") to " + style.write(last.text) + " (" + withoutMidnight(last.at) +
		"). Lowest " + style.write(slices.MinFunc(points, by).text) + ", highest " + style.write(slices.MaxFunc(points, by).text) + "."
}
