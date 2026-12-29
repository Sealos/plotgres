package reports

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/readable"
	"github.com/Sealos/plotgres/internal/timeline"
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
	// public is where people open Plotgres, for links in cells.
	public  address.Public
	columns []query.Column
	// shown are the columns of the table that are not hidden, and needed those whose values are kept for it: the
	// first ones, and those that their links name.
	shown  []questions.Shown
	needed []bool
	rows   [][]*string // the first columns only
	count  int
	points []point
	// timeline is the column of a time series, or -1, and dates follow it, or are nil. As long as its rows
	// come with the oldest first, last has the latest ones up to now, and next the first ones after now.
	timeline   int
	dates      *timeline.Dates
	run        timeline.Run
	last, next [][]*string
	begun      int // rows up to the first one after now
	// hasTimes is whether any position of a trend has a time that says something.
	hasTimes bool
	// longest is the largest value of a bar chart or a pie, and negative whether one is below zero.
	longest  float64
	negative bool
	// draws is whether a picture is wanted, and plan what it needs. It is nil if there can be none.
	draws bool
	plan  *plan
}

type point struct {
	at, text string
	date     string // as PostgreSQL wrote it, on an axis of dates
	// order is where it is on the axis. It is the same for all if their names are no positions.
	order, value float64
}

func newTable(q *questions.Question, most int, public address.Public) *table {
	return &table{question: q, most: most, public: public}
}

// About implements timeline.Aware.
func (t *table) About(run timeline.Run) { t.run = run }

// Columns implements query.Consumer. It can be called again as long as there was no row.
func (t *table) Columns(_ context.Context, columns []query.Column) error {
	t.columns = slices.Clone(columns)
	t.shown = t.question.Visualization.Arrange(namesOf(columns))
	t.needed = make([]bool, len(columns))
	for _, s := range t.displayed() {
		t.needed[s.Position] = true
		if s.Settings != nil {
			for _, name := range s.Settings.Link.Columns() {
				if at := t.indexOf(&name); at >= 0 {
					t.needed[at] = true
				}
			}
		}
	}
	if t.timeline = timeline.Column(t.question.Visualization, columns); t.timeline >= 0 {
		t.dates = timeline.Follow(t.run.Now, columns[t.timeline])
	}
	if t.draws {
		t.plan = t.planOf()
	}
	return nil
}

// displayed are the columns of the table in a message. Below a box plot, it leaves out the list with up to 100 outliers of each group, which nobody
// reads: the picture has them, and the table how many there are. A file has the list.
func (t *table) displayed() []questions.Shown {
	shown := t.shown
	if t.question.Visualization.Type == questions.Boxplot {
		shown = slices.DeleteFunc(slices.Clone(shown), func(s questions.Shown) bool { return t.columns[s.Position].Name == builder.BoxOutliers })
	}
	return shown[:min(len(shown), maxColumns)]
}

func namesOf(columns []query.Column) []string {
	names := make([]string, len(columns))
	for i, column := range columns {
		names[i] = column.Name
	}
	return names
}

// Row implements query.Consumer.
func (t *table) Row(_ context.Context, values [][]byte) error {
	t.count++
	t.keep(values)
	t.follow(values)
	if t.plan != nil && !t.plan.add(t.columns, values) {
		t.plan = nil
	}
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
	if t.dates == nil {
		return
	}
	t.dates.Add(values[t.timeline])
	if t.dates.Endless > 0 || !t.dates.IsRising() {
		t.last, t.next = nil, nil
		return
	}
	// Rows without a date have no place in time. They stay where the question has them.
	if t.dates.Later > 0 {
		if len(t.next) < t.most {
			t.next = append(t.next, t.textsOf(values))
		}
		return
	}
	t.begun++
	if t.last = append(t.last, t.textsOf(values)); len(t.last) > t.most {
		t.last[0] = nil
		t.last = t.last[1:]
	}
}

// endsWithLatest reports whether the last rows are the latest. In a result that was cut they are not, and
// neither in one that the question itself cut.
func (t *table) endsWithLatest(summary query.Summary) bool {
	return t.dates != nil && t.dates.Rises() && t.question.Visualization.Type.Kind().Report != questions.ReportShares && len(t.last) > 0 &&
		summary.Truncation == query.Complete && !summary.MayLackRows()
}

// textsOf returns the values of a row that can be shown. See wordsAt for what is behind them.
func (t *table) textsOf(values [][]byte) []*string {
	row := make([]*string, len(values), 2*len(values))
	for i, value := range values {
		// A figure or a bar can be of a column that the table does not show.
		if value != nil && (t.needed[i] || t.isDrawn(i) || i == t.timeline) {
			var text string
			switch isNumber := timeline.IsNumeric(t.columns[i].Type); {
			case isNumber && len(value) <= maxDigits:
				text = string(value) // A number that is cut would be another one.
			case !isNumber && t.hasLooks():
				text = strings.ToValidUTF8(string(value[:min(len(value), maxKept)]), "�")
			default:
				text = oneLine(value)
			}
			row[i] = &text
			if words, ok := t.placeOf(i, value); ok {
				row = row[:cap(row)]
				row[len(values)+i] = &words
			}
		}
	}
	return row
}

// wordsAt returns what people read of a value in place of itself, or nil. textsOf keeps it behind the values, because links
// and colours are about the value.
func (t *table) wordsAt(row []*string, column int) *string {
	if at := len(t.columns) + column; at < len(row) {
		return row[at]
	}
	return nil
}

// placeOf writes a place in words, if the column has any. Nobody can read its coordinates in a message.
func (t *table) placeOf(column int, value []byte) (string, bool) {
	if v := t.question.Visualization; !t.columns[column].IsPlace() && (!v.Type.Kind().Located || column != t.indexOf(v.XColumn)) {
		return "", false
	}
	return readable.Place(string(value))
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
	case timeline.IsNumeric(axis):
		p.order, placed = toNumber(at)
	case timeline.IsTemporal(axis):
		p.order, placed = toTime(string(at))
		p.date = string(at)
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
	if i := t.indexOf(name); i >= 0 && timeline.IsNumeric(t.columns[i].Type) {
		return i
	}
	return -1
}

func (t *table) isSeries(column int) bool {
	return slices.ContainsFunc(t.question.Visualization.Series, func(s questions.Series) bool { return s.Column == t.columns[column].Name })
}

// styleInChart returns how the chart writes the numbers of a series or a goal, or nil for other columns.
func (t *table) styleInChart(column int) *numberStyle {
	name, v := t.columns[column].Name, t.question.Visualization
	if i := slices.IndexFunc(v.Series, func(s questions.Series) bool { return s.Column == name }); i >= 0 {
		style := styleOfAxis(v, v.Series[i].RightAxis)
		return &style
	}
	if i := slices.IndexFunc(v.Goals, func(g questions.Goal) bool { return g.Column != nil && *g.Column == name }); i >= 0 {
		style := styleOfAxis(v, v.Goals[i].RightAxis)
		return &style
	}
	return nil
}

// goals are those that are a number. The others are columns of the table.
func (t *table) goals() string {
	v := t.question.Visualization
	var texts []string
	for _, g := range v.Goals {
		if g.Value != nil {
			texts = append(texts, cmp.Or(g.Label, "Goal")+": "+styleOfAxis(v, g.RightAxis).write(strconv.FormatFloat(*g.Value, 'f', -1, 64))+".")
		}
	}
	return strings.Join(texts, " ")
}

// goalOfFigure is that of a gauge, whose goal can be in the same row.
func (t *table) goalOfFigure(row []*string) string {
	for _, g := range t.question.Visualization.Goals {
		if at := t.numbersOf(g.Column); at >= 0 && !t.isHidden(at) && row[at] != nil {
			return cmp.Or(g.Label, oneLine([]byte(t.columns[at].Heading()))) + ": " + styleOfAxis(t.question.Visualization, false).write(*row[at])
		}
	}
	return strings.TrimSuffix(t.goals(), ".")
}

// isHidden reports whether somebody hid a column in the table.
func (t *table) isHidden(column int) bool {
	return !slices.ContainsFunc(t.shown, func(c questions.Shown) bool { return c.Position == column })
}

func (t *table) isDrawn(column int) bool {
	return t.isSeries(column) || column == t.indexOf(t.question.Visualization.CompareColumn)
}

// single returns the columns of a chart with one series, or -1.
func (t *table) single(forms ...questions.ReportForm) (series, at int) {
	v := t.question.Visualization
	kind := v.Type.Kind()
	// A pie shows its first series, and has no groups.
	if !slices.Contains(forms, kind.Report) || len(v.Series) == 0 || kind.Series != 1 && (len(v.Series) > 1 || v.GroupColumn != nil) {
		return -1, -1
	}
	series, at = t.numbersOf(&v.Series[0].Column), t.indexOf(v.XColumn)
	if series < 0 || at < 0 {
		return -1, -1
	}
	return series, at
}

func (t *table) trendOf() (series, at int) { return t.single(questions.ReportTrend) }
func (t *table) barsOf() (series, at int) {
	return t.unlessHidden(t.single(questions.ReportBars, questions.ReportShares))
}
func (t *table) slicesOf() (series, at int) { return t.unlessHidden(t.single(questions.ReportShares)) }

// unlessHidden leaves out a series that is hidden in the table: the length of a bar and the order of the rows would tell its values.
func (t *table) unlessHidden(series, at int) (visible, place int) {
	if series >= 0 && t.isHidden(series) {
		return -1, -1
	}
	return series, at
}

// hiddenFigure stands in the place of a number, because hiding a column is how somebody keeps it out of messages.
const hiddenFigure = "The number is from a column that is hidden in the table, so it is left out of messages."

// section shows the result, and says if periods without rows are missing in it.
func (t *table) section(title string, summary query.Summary) delivery.Section {
	s := t.content(summary)
	s.Title = title
	if t.question.Visualization.Type.Kind().Located && t.count > 0 {
		s.Note = strings.TrimSpace(s.Note + " Plotgres shows these places on a map.")
	}
	if summary.HasGaps {
		s.Note = strings.TrimSpace(s.Note + " Some periods without rows are missing.") // As in the web app.
	}
	return s
}

// content shows the result as figures if that is possible, and as a table otherwise.
func (t *table) content(summary query.Summary) delivery.Section {
	var s delivery.Section
	if s.Figures = t.figures(); len(s.Figures) > 0 {
		if t.question.Visualization.Type.Kind().Report != questions.ReportFigure {
			if summary.Truncation != query.Complete {
				s.Note = "From the first of more than 1 row."
			}
			return s
		}
		if t.isHidden(t.numbersOf(&t.question.Visualization.Series[0].Column)) {
			return delivery.Section{Note: hiddenFigure}
		}
		first := timeline.First(t.dates, t.count, summary)
		if t.dates != nil && t.isHidden(t.timeline) {
			first.Date = "" // No message has it, whatever its channel.
		}
		s.Figures[0].Row = rowInWords(first)
		if first.GoingOn {
			s.Note = cmp.Or(readable.Date(first.Date, first.Period), "This period") + " is not over yet, so its values can still change."
		}
		return s
	}
	s.Trend, s.TrendNote = t.trend(summary)
	latestLast, later := t.endsWithLatest(summary), 0
	if latestLast {
		later = t.count - t.begun
		if t.rows = t.last; t.count <= t.most {
			t.rows = append(t.last, t.next...)
		}
	}
	s.Table = &delivery.Table{Rows: [][]string{}, Total: summary.Rows, AtLeast: summary.Truncation != query.Complete, HiddenColumns: len(t.shown) - len(t.displayed()), LatestLast: latestLast, Later: int64(later)}
	shown := t.displayed()
	write := make([]func(string) string, len(shown))
	for i, c := range shown {
		column := t.columns[c.Position]
		s.Table.Columns = append(s.Table.Columns, delivery.Column{Name: t.headingOf(c), Right: timeline.IsNumeric(column.Type) || column.Type == "money"})
		write[i] = t.writer(c)
	}
	isGoingOn := func(string) bool { return false }
	if t.dates != nil {
		isGoingOn = t.dates.GoingOn()
	}
	for _, row := range t.rows {
		cells := make([]string, len(shown))
		for i, c := range shown {
			if cells[i] = nullText; row[c.Position] != nil {
				text := *row[c.Position]
				if words := t.wordsAt(row, c.Position); words != nil {
					cells[i] = *words
				} else if cells[i] = write[i](text); t.hasLooks() {
					cells[i] = oneLine([]byte(cells[i]))
				}
				cells[i] = delivery.Shorten(cells[i], maxCell)
				if c.Position == t.timeline && isGoingOn(text) {
					cells[i] += ", not over yet" // As in the trend.
				}
			}
		}
		s.Table.Rows = append(s.Table.Rows, cells)
		if t.hasLooks() {
			s.Table.Looks = append(s.Table.Looks, t.looksOf(row, shown))
		}
	}
	s.Table.Bars = t.bars()
	s.Note = t.goals()
	return s
}

// maxKept is how much of a text is kept for links and colours. No link has so much of one, so none is made of a text
// that was cut.
const maxKept = 2100

// hasLooks reports whether a cell can have a link or a colour.
func (t *table) hasLooks() bool {
	return slices.ContainsFunc(t.question.Visualization.Columns, func(c questions.Column) bool { return c.Link != nil || len(c.Colors) > 0 })
}

func (t *table) looksOf(row []*string, shown []questions.Shown) []delivery.Look {
	cellAt := func(position int) questions.Cell {
		return questions.Cell{Text: row[position], Type: t.columns[position].Type}
	}
	looks := make([]delivery.Look, len(shown))
	for i, c := range shown {
		if c.Settings == nil {
			continue
		}
		looks[i].Color = c.Settings.ColorOf(cellAt(c.Position))
		looks[i].Address = c.Settings.Link.Address(cellAt(c.Position), func(name string) questions.Cell {
			if at := t.indexOf(&name); at >= 0 {
				return cellAt(at)
			}
			return questions.Cell{}
		})
		if strings.HasPrefix(looks[i].Address, "/") {
			looks[i].Address = t.public.To(looks[i].Address)
		}
	}
	return looks
}

// headingOf is what people read above a column.
func (t *table) headingOf(c questions.Shown) string {
	if c.Settings != nil && c.Settings.Label != "" {
		return c.Settings.Label
	}
	return oneLine([]byte(t.columns[c.Position].Heading()))
}

// rowInWords says from which row a figure is, such as "Jul 2024, the oldest of 24 months", or nothing if there is only one.
// textOfFirstRow in web/src/results/firstRow.ts writes the same.
func rowInWords(f timeline.FirstRow) string {
	if f.IsOne() {
		return ""
	}
	date, place, unit := readable.Date(f.Date, f.Period), cmp.Or(f.Place, "first"), "date"
	if f.Period != "" {
		unit = f.Period
	}
	of := func(unit string) string {
		count := plural(f.Rows, unit, unit+"s")
		switch {
		case f.More && unit == "row":
			return "more than " + count
		case f.More || f.Limited: // The next row can have the date of the last one again, and a limit can have left out nothing.
			return "at least " + count
		}
		return count
	}
	var text string
	switch {
	case f.Each:
		text = "the " + place + " of " + of(unit)
	case f.Place != "":
		text = "the " + place + " " + unit + ", from the first of " + of("row")
	default:
		text = "the first of " + of("row")
	}
	if date == "" {
		return strings.ToUpper(text[:1]) + text[1:]
	}
	return date + ", " + text
}

var midnight = readable.Midnight

// writer returns how the values of a column are written for people.
func (t *table) writer(shown questions.Shown) func(string) string {
	column := shown.Position
	c := t.columns[column]
	own := shown.Settings
	switch {
	case own != nil && timeline.IsNumeric(c.Type) && own.HasNumberFormat():
		return styleOfSettings(own).write
	case own != nil && timeline.IsTemporal(c.Type) && own.DateStyle != "auto":
		return func(text string) string { return readable.Styled(text, own.DateStyle) }
	case timeline.IsNumeric(c.Type) && t.styleInChart(column) != nil:
		return t.styleInChart(column).write // As beside the bars, and in the trend.
	case timeline.IsNumeric(c.Type) && column != t.indexOf(t.question.Visualization.XColumn): // Those are names.
		return styleOfColumn(c.Name, true).write
	case c.Type == "boolean":
		return func(text string) string {
			if text == "t" {
				return "true"
			}
			return "false"
		}
	case timeline.IsTemporal(c.Type) && c.Period != "":
		return func(text string) string { return readable.Date(text, c.Period) }
	case timeline.IsTemporal(c.Type) && !slices.ContainsFunc(t.rows, func(row []*string) bool { return row[column] != nil && !midnight.MatchString(*row[column]) }):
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
	if v.Type.Kind().Report == questions.ReportFigure && len(v.Series) > 0 {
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
		if before >= 0 && !t.isHidden(before) {
			f.Detail = delivery.Shorten(style.compare(first[column], first[before], oneLine([]byte(t.columns[before].Heading()))), 2*maxCell)
		}
		if v.Type.Kind().Ranges { // It has no table for the goal of a column.
			f.Detail = delivery.Shorten(t.goalOfFigure(first), 2*maxCell)
		}
		return []delivery.Figure{f}
	}
	if v.Type != questions.Table || t.count != 1 || len(t.shown) > maxFigures || slices.ContainsFunc(t.shown, func(c questions.Shown) bool { return !timeline.IsNumeric(t.columns[c.Position].Type) }) {
		return nil
	}
	figures, looks := make([]delivery.Figure, len(t.shown)), t.looksOf(first, t.shown)
	for i, c := range t.shown {
		style := styleOfColumn(t.columns[c.Position].Name, false)
		if c.Settings != nil && c.Settings.HasNumberFormat() {
			style = styleOfSettings(c.Settings)
		}
		if figures[i] = (delivery.Figure{Name: t.headingOf(c), Value: nullText, Look: looks[i]}); first[c.Position] != nil {
			figures[i].Value = delivery.Shorten(style.write(*first[c.Position]), maxCell)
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
		} else if timeline.IsTemporal(t.columns[at].Type) && !t.hasTimes {
			points[i].at = withoutMidnight(points[i].at)
		}
	}
	return points
}

// trend draws the line of a chart with one series. Each mark is the average of as many rows as
// needed. Like a picture, it is not there if it has a column that is hidden in the table: its note names dates and values.
func (t *table) trend(summary query.Summary) (line, note string) {
	if series, at := t.trendOf(); series < 0 || t.isHidden(series) || t.isHidden(at) || len(t.points) < 3 || summary.Truncation != query.Complete || t.count > maxPoints {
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
	when := t.whenOf(points)
	upToNow := ""
	if at := slices.IndexFunc(points, func(p point) bool { return t.isLater(p) }); at > 0 {
		upToNow = " Up to now " + write(points[at-1]) + " (" + when(points[at-1]) + ")."
	}
	missing := ""
	if summary.MayLackRows() {
		missing = " The question has a limit, so other rows can be missing."
	}
	return line, "From " + write(first) + " (" + when(first) + ") to " + write(last) + " (" + when(last) +
		")." + upToNow + " Lowest " + write(slices.MinFunc(points, byValue)) + ", highest " + write(slices.MaxFunc(points, byValue)) + "." + missing
}

// isLater reports whether a point is after now.
func (t *table) isLater(p point) bool {
	date, ok := readable.Parse(p.date)
	return ok && !t.run.Now.HasBegun(date)
}

// whenOf returns how the points are named, which says of a period that it is not over. The points are in order.
func (t *table) whenOf(points []point) func(point) string {
	_, at := t.trendOf()
	period := t.columns[at].Period
	if period == "" {
		dates := make([]string, len(points))
		for i, p := range points {
			dates[i] = p.date
		}
		period = readable.PeriodOf(dates)
	}
	return func(p point) string {
		if date, ok := readable.Parse(p.date); ok && t.run.Now.IsGoingOn(date, period) {
			return p.at + ", not over yet"
		}
		return p.at
	}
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
