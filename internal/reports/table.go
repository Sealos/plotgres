package reports

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/readable"
)

const (
	// maxFigures is how many numbers of a single row are read at once, as in the web app.
	maxFigures = 6
	nullText   = "NULL"

	// maxPoints is of how many rows a trend can be, and maxMarks how wide it is.
	maxPoints = 10_000
	maxMarks  = 30

	// largest is the largest number that a chart of the web app draws.
	largest = 1e300
)

// table is a query.Consumer that keeps the first rows of a result, the last ones of a time series,
// and what a trend and bars need of all rows. Whatever it shows of a chart is what the web app shows for the same result:
// web/src/charts/reportCases.json has examples that the tests of both check.
type table struct {
	question *questions.Question
	most     int // rows
	columns  []query.Column
	rows     [][]*string // the first columns only
	count    int
	points   []point
	// timeline is the column of a time series, or -1. Its rows come with the oldest first as long
	// as rising is true. Then last has the latest ones.
	timeline int
	rising   bool
	date     time.Time // of the last row that has one
	moved    bool      // whether any date is later than the first
	last     [][]*string
	// hasTimes is whether any position of a trend has a time that says something.
	hasTimes bool
	// longest is the largest value of a bar chart or a pie, and negative whether one is below zero.
	longest  float64
	negative bool
}

type point struct {
	at, text string
	// order is where it is on the axis. It is the same for all if their names are no positions.
	order, value float64
}

func newTable(q *questions.Question, most int) *table { return &table{question: q, most: most} }

// Columns implements query.Consumer. It can be called again as long as there was no row.
func (t *table) Columns(_ context.Context, columns []query.Column) error {
	t.columns = slices.Clone(columns)
	t.timeline = t.findTimeline()
	t.rising = t.timeline >= 0
	return nil
}

// Row implements query.Consumer.
func (t *table) Row(_ context.Context, values [][]byte) error {
	t.count++
	t.keep(values)
	t.follow(values)
	if series, at := t.trendOf(); series >= 0 && t.count <= maxPoints {
		t.addPoint(values[at], values[series], t.columns[at].Type)
	}
	if series, _ := t.barsOf(); series >= 0 {
		if value, ok := toNumber(values[series]); ok {
			t.longest, t.negative = max(t.longest, value), t.negative || value < 0
		}
	}
	return nil
}

// keep adds a row if it is one of the first, or of the largest slices of a pie.
func (t *table) keep(values [][]byte) {
	place := len(t.rows)
	if series, _ := t.slicesOf(); series >= 0 {
		size, isSlice := toNumber(values[series])
		for isSlice && place > 0 && isSmaller(t.rows[place-1][series], size) {
			place--
		}
	}
	if place >= t.most {
		return
	}
	t.rows = slices.Insert(t.rows, place, t.textsOf(values))
	t.rows = t.rows[:min(len(t.rows), t.most)]
}

// follow keeps the last rows as long as they are the latest ones.
func (t *table) follow(values [][]byte) {
	if !t.rising {
		return
	}
	// Rows without a date have no place in time. They stay where the question has them.
	if at, ok := readable.Time(string(values[t.timeline])); ok {
		if at.Before(t.date) { // The first one is after the zero time.
			t.rising, t.last = false, nil
			return
		}
		t.moved = t.moved || !t.date.IsZero() && at.After(t.date)
		t.date = at
	}
	if t.last = append(t.last, t.textsOf(values)); len(t.last) > t.most {
		t.last[0] = nil
		t.last = t.last[1:]
	}
}

// findTimeline returns the column by which the result is a time series, or -1. A list of things that have
// a date is none: of invoices by their due date, the first ones matter. So it has to be the axis of a
// chart, a date that the builder cut to a period, or the only column besides amounts.
func (t *table) findTimeline() int {
	v := t.question.Visualization
	if v.Type == questions.Pie || v.Type == questions.KPI {
		return -1
	}
	if at := t.indexOf(v.XColumn); v.Type != questions.Table && at >= 0 && isTemporal(t.columns[at].Type) {
		return at
	}
	found := -1
	for i, column := range t.columns {
		switch {
		case isTemporal(column.Type) && column.Period != "":
			return i
		case isTemporal(column.Type) && found < 0:
			found = i
		case !isNumeric(column.Type) || isReference(column.Name):
			found = len(t.columns) // Something else than amounts.
		}
	}
	if found == len(t.columns) {
		return -1
	}
	return found
}

// textsOf returns the values of a row that can be shown.
func (t *table) textsOf(values [][]byte) []*string {
	row := make([]*string, len(values))
	for i, value := range values {
		// A figure or a bar can be of a column that the table does not show.
		if value != nil && (i < maxColumns || t.isDrawn(i)) {
			text := string(value) // A number that is cut would be another one.
			if !isNumeric(t.columns[i].Type) || len(value) > maxDigits {
				text = oneLine(value)
			}
			row[i] = &text
		}
	}
	return row
}

// isSmaller is also true for what a pie leaves out.
func isSmaller(value *string, size float64) bool {
	if value == nil {
		return true
	}
	other, isSlice := toNumber([]byte(*value))
	return !isSlice || other < size
}

// addPoint adds a point of a trend, if it has a place on the axis and a value.
func (t *table) addPoint(at, text []byte, axis string) {
	p := point{at: oneLine(at), text: string(text)}
	placed := true
	switch {
	case isNumeric(axis):
		p.order, placed = toNumber(at)
	case isTemporal(axis):
		p.order, placed = toTime(string(at))
		t.hasTimes = t.hasTimes || at != nil && axis != "date" && !midnight.Match(at)
	case at == nil:
		p.at = nullText
	case len(at) == 0:
		p.at = "(empty)"
	case axis == "boolean":
		p.at = strconv.FormatBool(p.at == "t")
	}
	var drawn bool
	if p.value, drawn = toNumber(text); placed && drawn {
		t.points = append(t.points, p)
	}
}

// toNumber returns the position of a number. NULL, NaN and what is too large have none.
func toNumber(text []byte) (float64, bool) {
	value, err := strconv.ParseFloat(string(text), 64)
	return value, err == nil && math.Abs(value) <= largest
}

// toTime returns the position of a date or a time. Infinity and years before 1 or after 9999 have
// none.
func toTime(text string) (float64, bool) {
	at, ok := readable.Time(text)
	return float64(at.UnixMicro()), ok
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

// indexOf returns -1 if there is no such column, or more than one: then the web app draws nothing.
func (t *table) indexOf(name *string) int {
	found := -1
	for i, column := range t.columns {
		if name != nil && column.Name == *name {
			if found >= 0 {
				return -1
			}
			found = i
		}
	}
	return found
}

// numbersOf is indexOf for a column that must have numbers.
func (t *table) numbersOf(name *string) int {
	if i := t.indexOf(name); i >= 0 && isNumeric(t.columns[i].Type) {
		return i
	}
	return -1
}

func (t *table) isSeries(column int) bool {
	return slices.ContainsFunc(t.question.Visualization.Series, func(s questions.Series) bool { return s.Column == t.columns[column].Name })
}

func (t *table) isDrawn(column int) bool {
	return t.isSeries(column) || column == t.indexOf(t.question.Visualization.CompareColumn)
}

// single returns the columns of a chart with one series, or -1.
func (t *table) single(types ...questions.ChartType) (series, at int) {
	v := t.question.Visualization
	// A pie shows its first series, and has no groups.
	if !slices.Contains(types, v.Type) || len(v.Series) == 0 || v.Type != questions.Pie && (len(v.Series) > 1 || v.GroupColumn != nil) {
		return -1, -1
	}
	series, at = t.numbersOf(&v.Series[0].Column), t.indexOf(v.XColumn)
	if series < 0 || at < 0 {
		return -1, -1
	}
	return series, at
}

func (t *table) trendOf() (series, at int)  { return t.single(questions.Line, questions.Area) }
func (t *table) barsOf() (series, at int)   { return t.single(questions.Bar, questions.Pie) }
func (t *table) slicesOf() (series, at int) { return t.single(questions.Pie) }

func isNumeric(name string) bool {
	return slices.Contains([]string{"smallint", "integer", "bigint", "numeric", "real", "double precision"}, name)
}

func isTemporal(name string) bool {
	return name == "date" || strings.HasPrefix(name, "timestamp") && !strings.HasSuffix(name, "[]")
}

// section shows the result, and says if periods without rows are missing in it.
func (t *table) section(title string, summary query.Summary) delivery.Section {
	s := t.content(summary)
	s.Title = title
	if summary.HasGaps {
		s.Note = strings.TrimSpace(s.Note + " Some periods without rows are missing.") // As in the web app.
	}
	return s
}

// content shows the result as figures if that is possible, and as a table otherwise.
func (t *table) content(summary query.Summary) delivery.Section {
	var s delivery.Section
	if s.Figures = t.figures(); len(s.Figures) > 0 {
		if summary.Truncation != query.Complete {
			s.Note = "From the first of more than " + rowsInWords(t.count) + "."
		} else if t.count > 1 {
			s.Note = "From the first of " + rowsInWords(t.count) + "."
		}
		return s
	}
	s.Trend, s.TrendNote = t.trend(summary)
	// In a result that was cut, the last rows are not the latest.
	latestLast := t.rising && t.moved && summary.Truncation == query.Complete
	if latestLast {
		t.rows = t.last
	}
	s.Table = &delivery.Table{Rows: [][]string{}, Total: summary.Rows, AtLeast: summary.Truncation != query.Complete, HiddenColumns: max(0, len(t.columns)-maxColumns), LatestLast: latestLast}
	shown := t.columns[:min(len(t.columns), maxColumns)]
	write := make([]func(string) string, len(shown))
	for i, column := range shown {
		s.Table.Columns = append(s.Table.Columns, delivery.Column{Name: oneLine([]byte(column.Heading())), Right: isNumeric(column.Type) || column.Type == "money"})
		write[i] = t.writer(i)
	}
	for _, row := range t.rows {
		cells := make([]string, len(shown))
		for i := range cells {
			if cells[i] = nullText; row[i] != nil {
				cells[i] = delivery.Shorten(write[i](*row[i]), maxCell)
			}
		}
		s.Table.Rows = append(s.Table.Rows, cells)
	}
	s.Table.Bars = t.bars()
	return s
}

func rowsInWords(count int) string {
	if count == 1 {
		return "1 row"
	}
	return numberStyle{}.group(strconv.Itoa(count)) + " rows"
}

var midnight = readable.Midnight

// writer returns how the values of a column are written for people.
func (t *table) writer(column int) func(string) string {
	c := t.columns[column]
	switch {
	case isNumeric(c.Type) && t.isSeries(column):
		return styleOf(t.question.Visualization).write // As beside the bars, and in the trend.
	case isNumeric(c.Type) && column != t.indexOf(t.question.Visualization.XColumn): // Those are names.
		return styleOfColumn(c.Name, true).write
	case c.Type == "boolean":
		return func(text string) string {
			if text == "t" {
				return "true"
			}
			return "false"
		}
	case isTemporal(c.Type) && c.Period != "":
		return func(text string) string { return readable.Date(text, c.Period) }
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
		column, before := t.numbersOf(&v.Series[0].Column), t.numbersOf(v.CompareColumn)
		if column < 0 || v.CompareColumn != nil && before < 0 {
			return nil
		}
		f, style := delivery.Figure{Name: v.Series[0].Label, Value: nullText}, styleOf(v)
		if f.Name == "" {
			f.Name = oneLine([]byte(t.columns[column].Heading()))
		}
		if first[column] != nil {
			f.Value = delivery.Shorten(style.write(*first[column]), maxCell)
		}
		if before >= 0 {
			f.Detail = delivery.Shorten(style.compare(first[column], first[before], oneLine([]byte(t.columns[before].Heading()))), 2*maxCell)
		}
		return []delivery.Figure{f}
	}
	if v.Type != questions.Table || t.count != 1 || len(t.columns) > maxFigures || slices.ContainsFunc(t.columns, func(c query.Column) bool { return !isNumeric(c.Type) }) {
		return nil
	}
	figures := make([]delivery.Figure, len(t.columns))
	for i, column := range t.columns {
		if figures[i] = (delivery.Figure{Name: oneLine([]byte(column.Heading())), Value: nullText}); first[i] != nil {
			figures[i].Value = delivery.Shorten(styleOfColumn(column.Name, false).write(*first[i]), maxCell)
		}
	}
	return figures
}

// bars compare the rows of a bar or pie chart with one series with the longest of all, also of
// those that the table does not have. There are none if a value is below zero.
func (t *table) bars() []float64 {
	series, _ := t.barsOf()
	if series < 0 || len(t.rows) < 2 || t.negative || t.longest == 0 {
		return nil
	}
	bars := make([]float64, len(t.rows))
	for i, row := range t.rows {
		if row[series] == nil {
			continue
		}
		if value, ok := toNumber([]byte(*row[series])); ok {
			bars[i] = value / t.longest
		}
	}
	return bars
}

var marks = []rune(delivery.TrendMarks)

// inOrder returns the points of a trend in the order of its axis, as prepareSeries in
// web/src/charts/model.ts has them.
func (t *table) inOrder() []point {
	points := slices.Clone(t.points)
	_, at := t.trendOf()
	slices.SortStableFunc(points, func(a, b point) int { return cmp.Compare(a.order, b.order) })
	for i := range points {
		if period := t.columns[at].Period; period != "" {
			points[i].at = readable.Date(points[i].at, period)
		} else if isTemporal(t.columns[at].Type) && !t.hasTimes {
			points[i].at = withoutMidnight(points[i].at)
		}
	}
	return points
}

// trend draws the line of a chart with one series. Each mark is the average of as many rows as
// needed.
func (t *table) trend(summary query.Summary) (line, note string) {
	if series, _ := t.trendOf(); series < 0 || len(t.points) < 3 || summary.Truncation != query.Complete || t.count > maxPoints {
		return "", ""
	}
	points := t.inOrder()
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
	style, first, last := styleOf(t.question.Visualization), points[0], points[len(points)-1]
	write := func(p point) string { return delivery.Shorten(style.write(p.text), maxCell) }
	return line, "From " + write(first) + " (" + first.at + ") to " + write(last) + " (" + last.at +
		"). Lowest " + write(slices.MinFunc(points, byValue)) + ", highest " + write(slices.MaxFunc(points, byValue)) + "."
}

// byValue also tells numbers apart that are the same after they were rounded for their position.
func byValue(a, b point) int {
	if order := cmp.Compare(a.value, b.value); order != 0 {
		return order
	}
	exact, _ := read(a.text)
	other, _ := read(b.text)
	if exact == nil || other == nil {
		return 0
	}
	return exact.Cmp(other)
}
