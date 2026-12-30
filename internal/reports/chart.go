package reports

import (
	"cmp"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/pictures"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/readable"
	"github.com/Sealos/plotgres/internal/timeline"
)

// This file decides what the picture of a chart shows: the same as the web app. prepareChart in web/src/charts/model.ts does it there, and
// web/src/charts/pictureCases.json has examples that the tests of both check.

const (
	// maxDrawn is how much of a result is kept for a picture, in bytes. The rows are limited by maxPoints.
	maxDrawn = 4 << 20
	// maxName is the length of a value that is kept. A longer one could be taken for another that begins the same.
	maxName = 2000
	// maxOutliers is the same for the array with those of a box, which are up to 100 numbers.
	maxOutliers = 8000
	// drawnGroups is how many series a chart has at most, and slices a pie.
	drawnGroups = colorSlots
)

// forms are the kinds of charts with axes that can be a picture. The others are drawn by functions of their own, see picture.
var forms = map[questions.ChartType]pictures.Form{questions.Line: pictures.Line, questions.Area: pictures.Area, questions.Bar: pictures.Bar}

// plan is which columns a chart draws. It is nil if there is no picture.
type plan struct {
	v     questions.Visualization
	x     int // or -1 for a kind that can do without one
	group int // or -1
	// deeper are the columns of the levels after the group.
	deeper []int
	series []plannedSeries
	goals  []plannedGoal
	// kept are the values of the columns that are drawn, by the position of the column. The others are nil.
	kept [][]*string
	size int
	// first is whether only the first row is drawn, and count how many are kept.
	first bool
	count int
	// digits are those of an average, once they were counted.
	digits int
}

type plannedSeries struct {
	column int
	label  string
	color  *int
	// asLine is whether it is a line over bars, and right whether it has the second axis.
	asLine, right bool
}

type plannedGoal struct {
	questions.Goal
	column int // or -1
	label  string
}

// planOf finds the columns of a chart. It returns nil if the web app would not draw it either, and also if it draws a column that is hidden
// in its table. One that the table only has no room for is no secret, and a chart with eight series needs nine.
func (t *table) planOf() *plan {
	v := t.question.Visualization
	kind := v.Type.Kind()
	if !kind.Picture || len(v.Series) == 0 && len(kind.Reads) == 0 || hasCohorts(t.columns) && !v.FitsCohorts() {
		return nil
	}
	p := &plan{v: v, x: -1, group: -1, kept: make([][]*string, len(t.columns)), first: v.DrawnRows() == 1}
	var used []int
	if kind.Places && (v.XColumn != nil || !kind.Whole) {
		p.x = t.indexOf(v.XColumn)
		used = append(used, p.x)
	}
	for _, name := range kind.Reads {
		column := t.indexOf(&name)
		if column < 0 || name != builder.BoxOutliers && !timeline.IsNumeric(t.columns[column].Type) {
			return nil
		}
		used = append(used, column)
	}
	if kind.Flows && v.GroupColumn == nil {
		return nil
	}
	most := kind.Series
	if kind.Groups && v.GroupColumn != nil {
		p.group, most = t.indexOf(v.GroupColumn), 1
		used = append(used, p.group)
	}
	if kind.Rings() {
		if v.GroupColumn == nil {
			return nil
		}
		for i := range v.LevelColumns {
			p.deeper = append(p.deeper, t.indexOf(&v.LevelColumns[i]))
		}
		used = append(used, p.deeper...)
	}
	for i, s := range v.Series[:min(most, len(v.Series))] {
		column := t.numbersOf(&v.Series[i].Column)
		if used = append(used, column); column < 0 {
			return nil
		}
		// One series alone, and groups, are drawn as their chart is.
		asLine := kind.Lines && v.GroupColumn == nil && len(v.Series) > 1 && s.AsLine
		p.series = append(p.series, plannedSeries{column, cmp.Or(s.Label, t.columns[column].Heading()), s.Color, asLine,
			kind.SecondAxis && v.GroupColumn == nil && s.RightAxis && (asLine || !kind.Lines)})
	}
	if !slices.ContainsFunc(p.series, func(s plannedSeries) bool { return !s.right }) {
		for i := range p.series { // Without anything on the left, the axis on the right is the only one.
			p.series[i].right = false
		}
	}
	hasRight := slices.ContainsFunc(p.series, func(s plannedSeries) bool { return s.right })
	if kind.Axes || kind.Ranges {
		for _, g := range v.Goals {
			g.RightAxis = g.RightAxis && hasRight
			goal := plannedGoal{g, -1, cmp.Or(g.Label, "Goal")}
			if g.Column != nil {
				if goal.column = t.numbersOf(g.Column); goal.column < 0 {
					return nil
				}
				goal.label = cmp.Or(g.Label, t.columns[goal.column].Heading())
				used = append(used, goal.column)
			}
			p.goals = append(p.goals, goal)
		}
	}
	for _, column := range used {
		if column < 0 || !slices.ContainsFunc(t.shown, func(s questions.Shown) bool { return s.Position == column }) {
			return nil
		}
		p.kept[column] = []*string{}
	}
	return p
}

// hasCohorts reports whether a result is about who comes back. Other kinds of charts would add up what cannot be added up.
func hasCohorts(columns []query.Column) bool {
	for _, name := range builder.CohortColumns() {
		if len(slices.DeleteFunc(namesOf(columns), func(other string) bool { return other != name })) != 1 {
			return false
		}
	}
	return true
}

// add keeps a row. It returns false if there is too much for a picture.
func (p *plan) add(columns []query.Column, values [][]byte) bool {
	if p.first && p.count > 0 {
		return true
	}
	if p.count++; p.count > maxPoints {
		return false
	}
	for column, kept := range p.kept {
		if kept == nil {
			continue
		}
		most := maxName
		if columns[column].Name == builder.BoxOutliers {
			most = maxOutliers
		}
		if len(values[column]) > most || timeline.IsNumeric(columns[column].Type) && len(values[column]) > maxDigits {
			return false
		}
		var text *string
		if value := values[column]; value != nil {
			t := strings.ToValidUTF8(string(value), "�")
			text = &t
		}
		p.size += len(values[column]) + 32
		p.kept[column] = append(kept, text)
	}
	return p.size <= maxDrawn
}

func (p *plan) rows() int { return p.count }

// model is what a chart with axes shows.
type model struct {
	form    pictures.Form
	stacked bool
	// at are the positions on an axis of numbers or times, and nil if the places are beside each other.
	at     []float64
	isTime bool
	// texts are the values of the places, and names how they are written.
	texts  []*string
	names  []string
	series []drawnSeries
	goals  []drawnGoal
	// goingOn is the place of the period that is not over yet, or -1, and period what the dates were cut to.
	goingOn int
	period  string
	notes   []string
}

type drawnSeries struct {
	label         string
	color         int
	asLine, right bool
	stacks        bool
	numbers       []float64
	// texts are the values. absent is whether there is no row at a place.
	texts  []*string
	absent []bool
}

type drawnGoal struct {
	plannedGoal
	numbers []float64
	texts   []*string
	// constant is its text if it is the same everywhere.
	constant *string
}

// points are the places before they have a position.
type points struct {
	rows, sizes []int // the first row of each, and how many it stands for
	series      []drawnSeries
	names       []string // decide the colours of groups
	chosen      []*int
	notes       []string
}

func numberOf(text *string) float64 {
	if text != nil {
		if number, ok := toNumber([]byte(*text)); ok {
			return number
		}
	}
	return math.NaN()
}

// plural is for a sentence that begins with a number.
func plural(count int, one, many string) string { return pluralOf(float64(count), one, many) }

// pluralOf is plural for a count from a result, which can be larger than any int.
func pluralOf(count float64, one, many string) string {
	if count == 1 {
		return "1 " + one
	}
	return numberStyle{}.group(strconv.FormatFloat(count, 'f', -1, 64)) + " " + many
}

// chart returns what is drawn, or false if the web app says instead why it cannot be drawn.
func (p *plan) chart(columns []query.Column, now timeline.Moment) (*model, bool) {
	if p.rows() == 0 {
		return nil, false
	}
	m := &model{form: forms[p.v.Type], goingOn: -1}
	x := columns[p.x]
	var all points
	if p.group < 0 {
		all = p.ofColumns()
	} else if grouped, ok := p.ofGroups(columns); ok {
		all = grouped
	} else {
		return nil, false
	}
	m.stacked = p.v.Stacked && p.v.Type.Kind().Stacks
	if m.stacked && m.form == pictures.Area && all.haveBothSigns() {
		// Where a series changes to the other side of zero, its area would cover all of the others.
		m.form, m.stacked = pictures.Line, false
	}

	texts := make([]*string, len(all.rows))
	for i, row := range all.rows {
		texts[i] = p.kept[p.x][row]
	}
	order := make([]int, len(texts))
	for i := range order {
		order[i] = i
	}
	m.isTime = m.form != pictures.Bar && timeline.IsTemporal(x.Type)
	if m.isTime || m.form != pictures.Bar && timeline.IsNumeric(x.Type) {
		order, m.at = placed(texts, m.isTime)
		missing := p.rows()
		for _, point := range order {
			missing -= all.sizes[point]
		}
		if missing > 0 {
			m.notes = append(m.notes, plural(missing, "row is", "rows are")+" not drawn, because "+quoted(x.Heading())+" has no position on the axis.")
		}
	}
	m.notes = append(m.notes, all.notes...)
	names := labelsOf(texts, x, p.v.DateStyle)
	rows := make([]int, len(order))
	for i, point := range order {
		m.texts, m.names, rows[i] = append(m.texts, texts[point]), append(m.names, names[point]), all.rows[point]
	}

	colors := colorsInOrder(all.chosen)
	if p.group >= 0 {
		colors = assignColors(all.names)
	}
	gaps, isEmpty := 0, true
	for i, s := range all.series {
		if i < len(colors) {
			s.color = colors[i]
		} else {
			s.color = pictures.Other
		}
		s.stacks = m.stacked && !s.asLine
		s.numbers = make([]float64, len(order))
		values, absent := make([]*string, len(order)), make([]bool, len(order))
		for place, point := range order {
			values[place], absent[place] = s.texts[point], s.absent[point]
			number := numberOf(values[place])
			switch {
			case absent[place] && s.stacks:
				number = 0 // Nothing adds nothing to a stack. Elsewhere, nobody knows whether it is a zero.
			case !absent[place] && math.IsNaN(number):
				gaps++
			}
			s.numbers[place], isEmpty = number, isEmpty && math.IsNaN(number)
		}
		s.texts, s.absent = values, absent
		m.series = append(m.series, s)
	}
	if isEmpty {
		return nil, false
	}
	if gaps > 0 {
		m.notes = append(m.notes, plural(gaps, "value is", "values are")+" NULL, not finite or too large, and left out.")
	}
	if p.group < 0 {
		m.notes = append(m.notes, sharedPlace(m, x)...)
	}
	m.goals = p.drawnGoals(rows)
	for _, g := range m.goals {
		if missing := len(slices.DeleteFunc(slices.Clone(g.numbers), func(n float64) bool { return !math.IsNaN(n) })); missing > 0 {
			m.notes = append(m.notes, quoted(g.label)+" has no single number at "+plural(missing, "place", "places")+".")
		}
	}
	m.findPeriod(x, now)
	return m, true
}

// sharedPlace says that several rows have the same place although there are no groups: a line then runs up and down between them.
func sharedPlace(m *model, x query.Column) []string {
	count := map[string]int{}
	for _, text := range m.texts {
		if text != nil {
			count[*text]++
		}
	}
	for i, text := range m.texts {
		if text != nil && count[*text] > 1 {
			return []string{"Several rows have the same " + quoted(x.Heading()) + ": " + plural(count[*text], "row", "rows") + " for " + quoted(m.names[i]) + "."}
		}
	}
	return nil
}

func quoted(name string) string { return "“" + oneLine([]byte(name)) + "”" }

// placed returns the points that have a position on an axis, in its order, and the positions, which never go back. A clock shows one hour twice when
// daylight saving time ends. The second time, points stay where the first ended until the clock has caught up.
func placed(texts []*string, isTime bool) (order []int, at []float64) {
	type place struct {
		point       int
		position    float64
		orderOnAxis float64
	}
	var places []place
	for point, text := range texts {
		if text == nil {
			continue
		}
		if isTime {
			if stamp, ok := readable.Parse(*text); ok {
				places = append(places, place{point, milliseconds(stamp.Clock()), milliseconds(stamp.At)})
			}
		} else if number := numberOf(text); !math.IsNaN(number) {
			places = append(places, place{point, number, number})
		}
	}
	slices.SortStableFunc(places, func(a, b place) int { return cmp.Compare(a.orderOnAxis, b.orderOnAxis) })
	for i, p := range places {
		switch {
		case i == 0 || p.position > at[i-1]:
			at = append(at, p.position)
		case p.orderOnAxis == places[i-1].orderOnAxis:
			at = append(at, at[i-1])
		default:
			at = append(at, at[i-1]+1)
		}
		order = append(order, p.point)
	}
	return order, at
}

func milliseconds(at time.Time) float64 { return float64(at.UnixMicro()) / 1000 }

// ofColumns has a series for each column.
func (p *plan) ofColumns() points {
	all := points{}
	for row := range p.rows() {
		all.rows, all.sizes = append(all.rows, row), append(all.sizes, 1)
	}
	for _, s := range p.series {
		all.series = append(all.series, drawnSeries{label: s.label, asLine: s.asLine, right: s.right, texts: p.kept[s.column], absent: make([]bool, p.rows())})
		all.chosen = append(all.chosen, s.color)
	}
	if len(p.series) < len(p.v.Series) {
		all.notes = append(all.notes, "The picture has the first "+strconv.Itoa(len(p.series))+" of "+strconv.Itoa(len(p.v.Series))+" series.")
	}
	return all
}

// ofGroups has a series for each value of a column. Points at the same position become one. It returns false if somebody has to
// decide what becomes of several rows for one place.
func (p *plan) ofGroups(columns []query.Column) (points, bool) {
	all, column := points{}, p.kept[p.series[0].column]
	if len(p.v.Series) > 1 {
		all.notes = append(all.notes, "A chart with groups shows one column. This one is "+quoted(p.series[0].label)+".")
	}
	table := newCrossTable(p.kept[p.x], p.kept[p.group], columns[p.x], columns[p.group], p.v.DateStyle)
	combinedCells := 0
	values := map[*heading]map[*heading]*string{}
	amounts := map[*heading][]*string{}
	for _, place := range table.rows {
		values[place] = map[*heading]*string{}
		for group, rows := range table.cells[place] {
			some := make([]*string, len(rows))
			for i, row := range rows {
				some[i] = column[row]
			}
			value := some[0]
			if len(rows) > 1 {
				if combinedCells++; p.v.Combine == "" || p.v.Combine == "none" {
					return all, false
				}
				value = combine(some, p.v.Combine)
			}
			values[place][group] = value
			if !math.IsNaN(numberOf(value)) {
				amount := strings.TrimPrefix(*value, "-")
				amounts[group] = append(amounts[group], &amount)
			}
		}
	}
	if combinedCells > 0 {
		all.notes = append(all.notes, plural(combinedCells, "value stands", "values stand")+" for several rows: "+combinedAs[p.v.Combine]+".")
	}

	stacked := p.v.Stacked && p.v.Type.Kind().Stacks
	shown, rest := table.columns, []*heading(nil)
	switch most := drawnGroups; {
	case len(shown) > most && areCohorts(columns[p.x], columns[p.group]):
		// The newest cohorts have the fewest periods, so for them the size says nothing.
		shown = sorted(shown, compareAs(columns[p.group].Type, shown))[len(shown)-most:]
		all.notes = append(all.notes, "The picture has the newest "+strconv.Itoa(most)+" of "+strconv.Itoa(len(table.columns))+" cohorts.")
	default:
		if len(shown) > most && stacked {
			most-- // That leaves a colour for the others.
		}
		sizes := map[*heading]string{}
		for _, group := range shown {
			sizes[group] = "0"
			if sum := combine(amounts[group], "sum"); sum != nil {
				sizes[group] = *sum
			}
		}
		ranked := slices.Clone(shown)
		slices.SortStableFunc(ranked, func(a, b *heading) int { return compareNumbers(sizes[b], sizes[a]) })
		most = min(most, len(ranked))
		// Not in the order of their size, which changes with every report.
		shown, rest = sorted(ranked[:most], compareAs(columns[p.group].Type, ranked)), ranked[most:]
		if len(rest) > 0 && !stacked {
			all.notes = append(all.notes, "The picture has the largest "+strconv.Itoa(most)+" of "+plural(len(table.columns), "group", "groups")+".")
		}
	}

	for _, place := range table.rows {
		size := 0
		for _, rows := range table.cells[place] {
			size += len(rows)
		}
		all.rows, all.sizes = append(all.rows, place.row), append(all.sizes, size)
	}
	for _, group := range shown {
		s := drawnSeries{label: group.label}
		for _, place := range table.rows {
			value, there := values[place][group]
			s.texts, s.absent = append(s.texts, value), append(s.absent, !there)
		}
		all.series, all.names = append(all.series, s), append(all.names, nameOf(group.value))
	}
	if stacked && len(rest) > 0 {
		all.series = append(all.series, others(table.rows, values, rest)...)
	}
	return all, true
}

var combinedAs = map[string]string{"sum": "their sum", "average": "their average", "min": "the smallest of them", "max": "the largest of them"}

// nameOf decides the colour of a value. No text of PostgreSQL has the character that marks NULL.
func nameOf(value *string) string {
	if value == nil {
		return "\x00NULL"
	}
	return *value
}

func areCohorts(x, group query.Column) bool {
	return x.Name == builder.CohortLater && group.Name == builder.CohortStart && timeline.IsTemporal(group.Type)
}

func otherLabel(count int) string {
	return "Other (" + numberStyle{}.group(strconv.Itoa(count)) + ")"
}

// others are the sums of the groups that have no series of their own. A stack grows from zero in both directions, so if
// some values are above zero and some below, each of them have their own sum. Together, they would cancel each other out.
func others(places []*heading, values map[*heading]map[*heading]*string, rest []*heading) []drawnSeries {
	isSmall := map[*heading]bool{}
	for _, group := range rest {
		isSmall[group] = true
	}
	all, above, below := drawnSeries{label: otherLabel(len(rest))}, drawnSeries{label: otherLabel(len(rest)) + ", above zero"}, drawnSeries{label: otherLabel(len(rest)) + ", below zero"}
	add := func(s *drawnSeries, values []*string) {
		s.texts, s.absent = append(s.texts, combine(values, "sum")), append(s.absent, len(values) == 0)
	}
	hasBoth := false
	for _, place := range places {
		var up, down, without []*string
		isAbove := false
		for group, value := range values[place] {
			switch number := numberOf(value); {
			case !isSmall[group]:
			case math.IsNaN(number):
				without = append(without, value)
			case number < 0:
				down = append(down, value)
			default:
				up, isAbove = append(up, value), isAbove || number > 0
			}
		}
		hasBoth = hasBoth || isAbove && len(down) > 0
		if len(up)+len(down) == 0 { // What is left says why there is no value.
			up = without
		}
		add(&all, slices.Concat(up, down))
		add(&above, up)
		add(&below, down)
	}
	if hasBoth {
		return []drawnSeries{above, below}
	}
	return []drawnSeries{all}
}

// haveBothSigns reports whether a stack has values above zero and below. Each axis has a stack of its own, and one series alone on
// the right covers no other.
func (all points) haveBothSigns() bool {
	for _, right := range []bool{false, true} {
		series, above, below := 0, false, false
		for _, s := range all.series {
			if s.right != right {
				continue
			}
			series++
			for _, text := range s.texts {
				number := numberOf(text)
				above, below = above || number > 0, below || number < 0
			}
		}
		if above && below && (!right || series > 1) {
			return true
		}
	}
	return false
}

// drawnGoals has the goals at the places, which begin with these rows. Groups share a place, so their rows have to agree on the goal.
func (p *plan) drawnGoals(rows []int) []drawnGoal {
	goals := make([]drawnGoal, len(p.goals))
	for i, g := range p.goals {
		texts := make([]*string, len(rows))
		if g.column < 0 {
			value := strconv.FormatFloat(*g.Value, 'f', -1, 64)
			for place := range rows {
				texts[place] = &value
			}
		} else {
			atPlace := map[string]*string{}
			if p.group >= 0 {
				differs := map[string]bool{}
				for row, x := range p.kept[p.x] {
					key, text := nameOf(x), p.kept[g.column][row]
					if known := atPlace[key]; text == nil || known != nil && *known == *text {
						continue
					} else if known != nil {
						differs[key] = true
					}
					atPlace[key] = text
				}
				for key := range differs {
					atPlace[key] = nil
				}
			}
			for place, row := range rows {
				if texts[place] = p.kept[g.column][row]; p.group >= 0 {
					texts[place] = atPlace[nameOf(p.kept[p.x][row])]
				}
			}
		}
		goal := drawnGoal{plannedGoal: g, texts: texts, numbers: make([]float64, len(rows))}
		isConstant := true
		for place, text := range texts {
			goal.numbers[place] = numberOf(text)
			isConstant = isConstant && goal.numbers[place] == goal.numbers[0]
		}
		if isConstant && len(rows) > 0 {
			goal.constant = texts[0]
		}
		goals[i] = goal
	}
	return goals
}

// findPeriod finds the period that was not over when the query ran.
func (m *model) findPeriod(x query.Column, now timeline.Moment) {
	if !timeline.IsTemporal(x.Type) {
		return
	}
	if m.period = x.Period; m.period == "" {
		var dates []string
		for _, text := range m.texts {
			if text != nil {
				dates = append(dates, *text)
			}
		}
		m.period = readable.PeriodOf(dates)
	}
	m.goingOn = slices.IndexFunc(m.texts, func(text *string) bool {
		if text == nil {
			return false
		}
		date, ok := readable.Parse(*text)
		return ok && now.IsGoingOn(date, m.period)
	})
}

// numberOfPeriod is the place of a date among all periods of a kind, so that the next period has the next number.
func numberOfPeriod(text *string, period string) (int64, bool) {
	if text == nil {
		return 0, false
	}
	date, ok := readable.Parse(*text)
	start := readable.Start(date.Clock(), period)
	months := int64(start.Year())*12 + int64(start.Month()) - 1
	switch period {
	case "year":
		return int64(start.Year()), ok
	case "quarter":
		return months / 3, ok
	case "month":
		return months, ok
	case "week":
		return start.Unix() / (7 * 24 * 3600), ok // All of them begin on a Monday.
	case "day":
		return start.Unix() / (24 * 3600), ok
	}
	return date.At.Unix() / 3600, ok // Clocks skip an hour once a year, and nothing is missing then.
}

// missingPeriods says that periods between the first and the last one have no rows, or is empty. Nothing in the picture shows it:
// bars move together, and a line goes across them if it has a value on both sides. missingPeriods in web/src/charts/periods.ts
// is the same, and web/src/charts/missingCases.json has examples that the tests of both check.
func (m *model) missingPeriods() string {
	type place struct {
		number int64
		index  int
	}
	var places []place
	for i, text := range m.texts {
		if number, ok := numberOfPeriod(text, m.period); ok && m.period != "" {
			places = append(places, place{number, i})
		}
	}
	slices.SortStableFunc(places, func(a, b place) int { return cmp.Compare(a.number, b.number) })
	missing, crossed, crossing := 0, 0, map[int]bool{}
	for i := 1; i < len(places); i++ {
		before, after := places[i-1], places[i]
		between := int(max(after.number-before.number-1, 0))
		missing += between
		isCrossed := false
		for line, s := range m.series {
			if between > 0 && !math.IsNaN(s.numbers[before.index]) && !math.IsNaN(s.numbers[after.index]) {
				crossing[line], isCrossed = true, true
			}
		}
		if isCrossed {
			crossed += between
		}
	}
	if missing == 0 {
		return ""
	}
	have, are, them := " have", "are", "them"
	if missing == 1 {
		have, are, them = " has", "is", "it"
	}
	text := plural(missing, m.period, m.period+"s") + have + " no rows"
	if m.form == pictures.Bar {
		return text + " and " + are + " left out."
	}
	if crossed == 0 {
		return text + "."
	}
	if crossed < missing {
		them = numberStyle{}.group(strconv.Itoa(crossed)) + " of them"
	}
	which, goes := "the line", "goes"
	if m.form == pictures.Area {
		which = "the area"
	}
	if len(m.series) > 1 {
		which += "s"
	}
	if len(crossing) < len(m.series) {
		which = numberStyle{}.group(strconv.Itoa(len(crossing))) + " of " + which
	}
	if len(crossing) > 1 {
		goes = "go"
	}
	return text + ", and " + which + " " + goes + " straight across " + them + "."
}

// slices returns the slices of a pie, the largest first, and the small ones added up. It returns false if there are none, or if
// one is below zero.
func (p *plan) slices(columns []query.Column) (parts []drawnSlice, notes []string, ok bool) {
	names, seen := labelsOf(p.kept[p.x], columns[p.x], p.v.DateStyle), map[string]int{}
	total := 0.0
	for row, text := range p.kept[p.series[0].column] {
		name, kind := nameOf(p.kept[p.x][row]), "null"
		if p.kept[p.x][row] != nil {
			kind = "text " + name
		}
		if seen[kind]++; seen[kind] > 1 {
			name = kind + " " + strconv.Itoa(seen[kind])
		}
		number := numberOf(text)
		if math.IsNaN(number) {
			continue
		}
		if number < 0 {
			return nil, nil, false
		}
		total += number
		parts = append(parts, drawnSlice{label: names[row], name: name, value: number, text: *text})
	}
	if total == 0 {
		return nil, nil, false
	}
	if len(p.v.Series) > 1 {
		notes = append(notes, "A pie shows one column. This one is "+quoted(p.series[0].label)+".")
	}
	if left := p.rows() - len(parts); left > 0 {
		notes = append(notes, plural(left, "row is", "rows are")+" left out, because the value is NULL, not finite or too large.")
	}
	slices.SortStableFunc(parts, func(a, b drawnSlice) int { return cmp.Compare(b.value, a.value) })
	var rest []drawnSlice
	if len(parts) > drawnGroups {
		parts, rest = parts[:drawnGroups-1], parts[drawnGroups-1:]
	}
	named := make([]string, len(parts))
	for i, part := range parts {
		named[i] = part.name
	}
	for i, color := range assignColors(named) {
		parts[i].color = color
	}
	if len(rest) > 0 {
		other := drawnSlice{label: otherLabel(len(rest)), color: pictures.Other}
		texts := make([]*string, len(rest))
		for i := range rest {
			other.value += rest[i].value
			texts[i] = &rest[i].text
		}
		other.text = *combine(texts, "sum")
		parts = append(slices.Clone(parts), other)
	}
	return parts, notes, true
}

type drawnSlice struct {
	label, name, text string
	value             float64
	color             int
}

var looksLikeNothing = regexp.MustCompile(`^"*(NULL|\(empty\))"*$`)

// labelsOf writes the values of a column as names, never the same for two different dates. One without a value differs from an
// empty text, and a text that looks like that gets quotes.
func labelsOf(texts []*string, column query.Column, style string) []string {
	labels := make([]string, len(texts))
	if timeline.IsTemporal(column.Type) {
		return datesOf(texts, column, style)
	}
	for i, text := range texts {
		switch {
		case text == nil:
			labels[i] = nullText
		case *text == "":
			labels[i] = "(empty)"
		case column.Type == "boolean":
			labels[i] = strconv.FormatBool(*text == "t")
		case looksLikeNothing.MatchString(*text):
			labels[i] = `"` + *text + `"`
		default:
			labels[i] = *text
		}
	}
	return labels
}

// datesOf writes dates as the rest of a report does: as 2026-01-31, or as people chose it, or as the period that the builder cut them to.
func datesOf(texts []*string, column query.Column, style string) []string {
	areDays := !slices.ContainsFunc(texts, func(text *string) bool { return text != nil && column.Type != "date" && !midnight.MatchString(*text) })
	plain := func(text string) string {
		if areDays {
			return withoutMidnight(text)
		}
		return text
	}
	write := plain
	switch {
	case style != "" && style != "auto" && style != "iso":
		write = func(text string) string { return readable.Styled(text, style) }
	case style != "iso" && column.Period != "":
		write = func(text string) string { return readable.Date(text, column.Period) }
	}
	labels, known, isShared := make([]string, len(texts)), map[string]string{}, false
	for i, text := range texts {
		if text == nil {
			labels[i] = nullText
			continue
		}
		labels[i] = write(*text)
		before, exists := known[labels[i]]
		isShared = isShared || exists && before != *text
		known[labels[i]] = *text
	}
	if isShared { // Only the month was asked for, for example, and there are several dates in it.
		for i, text := range texts {
			if text != nil {
				labels[i] = plain(*text)
			}
		}
	}
	return labels
}
