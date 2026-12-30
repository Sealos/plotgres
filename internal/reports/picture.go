package reports

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/pictures"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/readable"
	"github.com/Sealos/plotgres/internal/timeline"
)

const (
	// maxPicture is the size of one picture, and maxPictures that of all in a message, in bytes. With the files and the texts, a message
	// stays below the 10 MB that many mail servers accept.
	maxPicture  = 400_000
	maxPictures = 1_500_000
	// maxDrawing is how long one picture can take. The largest ones need a fraction of a second.
	maxDrawing = 10 * time.Second
	// maxLabelled is how many places a chart has at most that has its values beside its marks.
	maxLabelled = 2000
	// maxAlt is how long a list in an alternative text gets, in bytes, and brief how many characters each name and number in one has, so that
	// there is room for every series and every goal.
	maxAlt, brief = 5000, 40
)

// draw adds a picture to the section of a chart, if there can be one. Without it, the section is as it is for channels that have no
// pictures. So nothing that goes wrong here stops the report.
func (c *collection) draw(section *delivery.Section, t *table, title, cardID string, summary query.Summary) {
	if t.plan == nil || section.Table == nil && len(section.Figures) == 0 {
		return
	}
	select { // One at a time, because each needs a few megabytes.
	case c.drawings <- struct{}{}:
		defer func() { <-c.drawings }()
	case <-c.r.Context().Done():
		return
	}
	ctx, cancel := context.WithTimeout(c.r.Context(), maxDrawing)
	defer cancel()
	picture, err := safely(func() (*delivery.Picture, error) { return t.picture(ctx, title, summary) })
	switch {
	case errors.Is(err, pictures.ErrLetters), errors.Is(err, pictures.ErrRoom):
	case err != nil:
		if c.r.Context().Err() == nil {
			c.logger.LogAttrs(c.r.Context(), slog.LevelError, "a chart of a report has no picture", slog.String("card_id", cardID), slog.Any("error", err))
		}
	case picture != nil && weightOf(picture) <= min(maxPicture, maxPictures-c.pictures):
		section.Picture = picture
	}
}

// weightOf is what a picture adds to a message, with its texts.
func weightOf(p *delivery.Picture) int { return len(p.PNG) + len(p.Alt) + len(p.Note) }

// inBrief is a name or a number in an alternative text.
func inBrief(text string) string { return delivery.Shorten(oneLine([]byte(text)), brief) }

// listed joins the parts of a list as long as there is room, and says how many are missing. None is cut.
func listed(parts []string, separator string) string {
	length := 0
	for i, part := range parts {
		if length += len(part) + len(separator); length > maxAlt {
			return strings.Join(parts[:i], separator) + separator + "and " + numberStyle{}.group(strconv.Itoa(len(parts)-i)) + " more"
		}
	}
	return strings.Join(parts, separator)
}

// safely turns a panic into an error, so that one bad chart does not end a report with others. The value of the panic can have data, so only its type is told.
func safely(draw func() (*delivery.Picture, error)) (picture *delivery.Picture, err error) {
	defer func() {
		if reason := recover(); reason != nil {
			picture, err = nil, fmt.Errorf("drawing failed with a %T", reason)
		}
	}()
	return draw()
}

// picture draws the chart of a result. It returns nil if the web app would not draw it, or if rows are missing.
func (t *table) picture(ctx context.Context, title string, summary query.Summary) (*delivery.Picture, error) {
	if t.plan == nil || t.plan.rows() == 0 || summary.Truncation != query.Complete && !t.plan.first {
		return nil, nil //nolint:nilnil // There is nothing to draw, and nothing is wrong.
	}
	var (
		drawn *pictures.Picture
		alt   string
		notes []string
		err   error
	)
	switch t.question.Visualization.Type { //nolint:exhaustive // Without a plan, the kinds that have no picture do not get here.
	case questions.Funnel:
		drawn, alt, notes, err = t.drawFunnel(ctx)
	case questions.Gauge:
		drawn, alt, notes, err = t.drawGauge(ctx)
	case questions.Boxplot:
		drawn, alt, notes, err = t.drawSpreads(ctx)
	case questions.Histogram:
		drawn, alt, notes, err = t.drawHistogram(ctx)
	case questions.Sankey:
		drawn, alt, notes, err = t.drawSankey(ctx)
	case questions.Treemap:
		drawn, alt, notes, err = t.drawTreemap(ctx)
	case questions.Sunburst:
		drawn, alt, notes, err = t.drawSunburst(ctx)
	case questions.Waterfall:
		drawn, alt, notes, err = t.drawWaterfall(ctx, summary.MayLackRows())
	case questions.Regions:
		drawn, alt, notes, err = t.drawRegions(ctx)
	case questions.Pie:
		parts, said, ok := t.plan.slices(t.columns)
		if !ok {
			return nil, nil //nolint:nilnil // As above.
		}
		notes = said
		drawn, alt, err = t.drawPie(ctx, parts)
	default:
		m, ok := t.plan.chart(t.columns, t.run.Now)
		if !ok {
			return nil, nil //nolint:nilnil // As above.
		}
		_, said := t.trend(summary) // It stands below the picture too.
		if notes = m.notes; m.goingOn >= 0 && said == "" {
			notes = append(notes, m.names[m.goingOn]+" is not over yet, so its values can still change.")
		}
		if note := m.missingPeriods(); note != "" && !summary.HasGaps && !summary.MayLackRows() { // A limit can have left out their rows.
			notes = append(notes, note)
		}
		if summary.MayLackRows() && t.dates != nil && said == "" {
			notes = append(notes, "The question has a limit, so other rows can be missing.")
		}
		drawn, alt, err = t.drawModel(ctx, m, &notes)
	}
	if err != nil || drawn == nil {
		return nil, err
	}
	if title != "" {
		alt = oneLine([]byte(title)) + ". " + alt
	}
	return &delivery.Picture{PNG: drawn.PNG, Width: drawn.Width, Height: drawn.Height, Alt: alt, Note: strings.Join(notes, " ")}, nil
}

func (t *table) drawPie(ctx context.Context, parts []drawnSlice) (drawn *pictures.Picture, alt string, err error) {
	total := 0.0
	for _, part := range parts {
		total += part.value
	}
	style, pie := styleOf(t.plan.v), pictures.Pie{}
	said := make([]string, len(parts))
	for i, part := range parts {
		row := pictures.Row{Name: oneLine([]byte(part.label)), Color: part.color, Value: part.value}
		if t.plan.v.ShowLabels {
			row.Text = style.write(part.text)
		}
		share := strconv.FormatFloat(math.Round(part.value/total*1000)/10, 'f', -1, 64) + "%"
		pie.Rows, pie.Shares = append(pie.Rows, row), append(pie.Shares, share)
		said[i] = inBrief(row.Name) + " " + share
	}
	drawn, err = pie.Draw(ctx)
	return drawn, "Pie chart. " + listed(said, ", ") + ".", err
}

// drawModel also adds to the notes what only the picture knows.
func (t *table) drawModel(ctx context.Context, m *model, notes *[]string) (drawn *pictures.Picture, alt string, err error) {
	v := t.plan.v
	places := len(m.names)
	if m.form == pictures.Bar && places > pictures.MaxBars || places*len(m.series) > pictures.MaxPoints {
		return nil, "", nil
	}
	names := make([]string, places)
	for i, name := range m.names {
		names[i] = oneLine([]byte(name))
	}
	alt = t.describe(m, names)
	x := t.columns[t.plan.x]
	isNamed := !timeline.IsTemporal(x.Type) && !timeline.IsNumeric(x.Type)
	if m.isListOfAmounts(v, isNamed) {
		list, s := pictures.Lying{}, m.series[0]
		for i, name := range names {
			list.Rows = append(list.Rows, pictures.Row{Name: name, Color: s.color, Value: s.numbers[i], Text: t.writeValue(s, i)})
		}
		drawn, err = list.Draw(ctx)
		return drawn, alt, err
	}

	fromZero := m.form != pictures.Line
	chart := pictures.Chart{
		Across: pictures.Across{Title: v.XTitle, Names: names, KeepWhole: !isNamed}, FromZero: fromZero, GoingOn: m.goingOn,
		Left:  pictures.Up{Title: v.YTitle, Write: styleOf(v).tick},
		Right: pictures.Up{Title: v.RightTitle, Write: styleOfAxis(v, true).tick},
	}
	if m.at != nil {
		chart.Across.Names, chart.Across.At = nil, m.at
		if m.isTime {
			chart.Across.Ticks = timeTicks(m.at, m.period, v.DateStyle)
		} else {
			chart.Across.Ticks = numberTicks(m.at)
		}
	}
	chart.Left.Least, chart.Left.Most = m.limits(v, fromZero)
	var left, right []string
	averaged := 0
	for _, s := range m.series {
		drawnAs := pictures.Series{Name: oneLine([]byte(s.label)), Color: s.color, Form: m.form, Stacks: s.stacks, Right: s.right, Values: s.numbers}
		if s.asLine {
			drawnAs.Form = pictures.Line
		}
		if drawnAs.Form != pictures.Bar && !s.stacks && isDense(s.numbers) {
			averaged++
			drawnAs.Values = averages(s.numbers)
		}
		if v.ShowLabels && places <= maxLabelled {
			drawnAs.Labels = make([]string, places)
			for i, text := range s.texts {
				if text != nil {
					drawnAs.Labels[i] = t.writeValue(s, i)
				}
			}
		}
		if s.right {
			right = append(right, drawnAs.Name)
		} else {
			left = append(left, drawnAs.Name)
		}
		chart.Series = append(chart.Series, drawnAs)
	}
	if len(right) > 0 { // Each of two axes needs a name.
		chart.Left.Title, chart.Right.Title = cmp.Or(v.YTitle, strings.Join(left, ", ")), cmp.Or(v.RightTitle, strings.Join(right, ", "))
	}
	for _, g := range m.goals {
		if slices.ContainsFunc(g.numbers, func(n float64) bool { return !math.IsNaN(n) }) {
			goal := pictures.Goal{Name: oneLine([]byte(g.label)), Values: g.numbers, Constant: g.constant != nil, Right: g.RightAxis}
			if goal.Constant {
				goal.Number = styleOfAxis(v, g.RightAxis).write(*g.constant)
			}
			chart.Goals = append(chart.Goals, goal)
		}
	}
	if drawn, err = chart.Draw(ctx); err != nil {
		return nil, "", err
	}
	if averaged > 0 {
		which := map[bool]string{true: "the line shows", false: "some lines show"}[len(m.series) == 1]
		*notes = append(*notes, plural(places, "point is", "points are")+" too many to be told apart, so "+which+" averages of neighbours, without single peaks.")
	}
	if outside := m.outside(chart.Left.Least, chart.Left.Most); outside > 0 {
		*notes = append(*notes, plural(outside, "value is", "values are")+" outside the vertical axis, which has fixed ends.")
	}
	if drawn.NamesLeftOut {
		*notes = append(*notes, "There is no room for every name in the picture.")
	}
	return drawn, alt, nil
}

// manyPoints is how many points a line has at least that can be a solid block, and shownPoints how many a picture can show.
const manyPoints, shownPoints = 2000, 1000

// isDense reports whether a line goes up and down so often that nothing is left between. A long smooth one does not. It is
// isDense in web/src/charts/model.ts.
func isDense(numbers []float64) bool {
	if len(numbers) <= manyPoints {
		return false
	}
	least, most, way, before := math.Inf(1), math.Inf(-1), 0.0, math.NaN()
	for _, number := range numbers {
		if math.IsNaN(number) {
			continue
		}
		if least, most = min(least, number), max(most, number); !math.IsNaN(before) {
			way += math.Abs(number - before)
		}
		before = number
	}
	return most > least && way/(most-least) > 500 // How many times it crosses the whole height.
}

// averages has at each place the average of those around it that share its pixels.
func averages(numbers []float64) []float64 {
	around := len(numbers)/shownPoints/2 + 1
	smooth := make([]float64, len(numbers))
	for i := range numbers {
		sum, count := 0.0, 0.0
		for _, number := range numbers[max(0, i-around):min(len(numbers), i+around+1)] {
			if !math.IsNaN(number) {
				sum, count = sum+number, count+1
			}
		}
		if smooth[i] = sum / count; math.IsNaN(numbers[i]) {
			smooth[i] = numbers[i]
		}
	}
	return smooth
}

// writeValue writes a value as the chart does. An average has more digits than anybody wants to read.
func (t *table) writeValue(s drawnSeries, place int) string {
	text := s.texts[place]
	if text == nil {
		return nullText
	}
	style := styleOfAxis(t.plan.v, s.right)
	if t.plan.group >= 0 && t.plan.v.Combine == "average" && style.decimals == nil && style.kind != "percent" && style.kind != "compact" {
		if number, digits := read(*text); number != nil && digits > t.plan.averageDigits() {
			return style.write(withoutZeros(number.FloatString(t.plan.averageDigits())))
		}
	}
	return delivery.Shorten(style.write(*text), maxCell)
}

// averageDigits are four more than the values have.
func (p *plan) averageDigits() int {
	if p.digits == 0 {
		for _, text := range p.kept[p.series[0].column] {
			if text != nil {
				_, digits := read(*text)
				p.digits = max(p.digits, digits)
			}
		}
		p.digits += 4
	}
	return p.digits
}

// isListOfAmounts reports whether the bars lie, with their names before them. They do if they compare amounts of things that have names, and
// nothing was set that needs a vertical axis, as areLying in web/src/charts/Bars.tsx decides.
func (m *model) isListOfAmounts(v questions.Visualization, isNamed bool) bool {
	if m.form != pictures.Bar || !isNamed || len(m.names) > pictures.MaxLying || len(m.series) != 1 || m.series[0].asLine || len(m.goals) > 0 ||
		v.YMin != nil || v.YMax != nil || v.XTitle != "" || v.YTitle != "" {
		return false
	}
	return !slices.ContainsFunc(m.series[0].numbers, func(n float64) bool { return n < 0 }) &&
		slices.ContainsFunc(m.names, func(name string) bool { return !pictures.IsInSequence(name) })
}

// limits are the ends of the vertical axis on the left that a person chose. Those of lengths and areas include zero, and no goal is
// outside.
func (m *model) limits(v questions.Visualization, fromZero bool) (least, most *float64) {
	var included []float64
	if fromZero {
		included = append(included, 0)
	}
	for _, g := range m.goals {
		if !g.RightAxis {
			included = append(included, slices.DeleteFunc(slices.Clone(g.numbers), math.IsNaN)...)
		}
	}
	if v.YMin != nil {
		end := slices.Min(append(included, *v.YMin))
		least = &end
	}
	if v.YMax != nil {
		end := slices.Max(append(included, *v.YMax))
		most = &end
	}
	if least != nil && most != nil && *least >= *most {
		return nil, nil
	}
	return least, most
}

// outside counts the marks on the left that end beyond a fixed end of the axis.
func (m *model) outside(least, most *float64) int {
	if least == nil && most == nil {
		return 0
	}
	count := 0
	for place := range m.names {
		above, below := 0.0, 0.0
		for _, s := range m.series {
			number := s.numbers[place]
			if s.right || math.IsNaN(number) || s.absent[place] {
				continue
			}
			end := number
			if s.stacks {
				if number < 0 {
					below += number
					end = below
				} else {
					above += number
					end = above
				}
			}
			// 0.1 and 0.2 end a little above 0.3.
			if least != nil && *least-end > math.Abs(*least)*1e-12 || most != nil && end-*most > math.Abs(*most)*1e-12 {
				count++
			}
		}
	}
	return count
}

// describe says what is in the picture, for people who cannot see it.
func (t *table) describe(m *model, names []string) string {
	kind := map[pictures.Form]string{pictures.Line: "Line chart", pictures.Area: "Area chart", pictures.Bar: "Bar chart"}[m.form]
	said := make([]string, len(m.series))
	for i, s := range m.series {
		if said[i] = inBrief(s.label); s.asLine {
			said[i] += " (a line)"
		}
		if s.right {
			said[i] += " (on the right axis)"
		}
	}
	text := kind + " of " + strings.Join(said, ", ") + " by " + inBrief(t.columns[t.plan.x].Heading()) + ", with " + plural(len(names), "point", "points") + "."
	for _, s := range m.series {
		first, last, least, most := -1, -1, -1, -1
		for place, number := range s.numbers {
			if math.IsNaN(number) || s.absent[place] {
				continue
			}
			if last = place; first < 0 {
				first, least, most = place, place, place
			}
			if number < s.numbers[least] {
				least = place
			}
			if number > s.numbers[most] {
				most = place
			}
		}
		if first < 0 {
			continue
		}
		at := func(place int) string { return inBrief(t.writeValue(s, place)) + " (" + inBrief(names[place]) + ")" }
		text += " "
		if len(m.series) > 1 {
			text += inBrief(s.label) + ": "
		}
		if m.at != nil || m.period != "" {
			text += "from " + at(first) + " to " + at(last) + ", lowest " + at(least) + ", highest " + at(most) + "."
		} else {
			text += "lowest " + at(least) + ", highest " + at(most) + "."
		}
	}
	for _, g := range m.goals {
		style := styleOfAxis(t.plan.v, g.RightAxis)
		if g.constant != nil {
			text += " " + inBrief(g.label) + ": " + inBrief(style.write(*g.constant)) + "."
			continue
		}
		least, most := -1, -1
		for place, number := range g.numbers {
			if math.IsNaN(number) {
				continue
			}
			if least < 0 || number < g.numbers[least] {
				least = place
			}
			if most < 0 || number > g.numbers[most] {
				most = place
			}
		}
		if least >= 0 {
			text += " " + inBrief(g.label) + ": from " + inBrief(style.write(*g.texts[least])) + " to " + inBrief(style.write(*g.texts[most])) + "."
		}
	}
	return text
}

// tick writes a mark of an axis with all the digits that it has, so that no two look the same. The distance to the next one and the
// largest of them only decide whether a short form is easier to read. It is tick in web/src/charts/format.ts.
func (s numberStyle) tick(value, step, largest float64) string {
	// Without what calculating with fractions adds.
	exact := value
	if short, err := strconv.ParseFloat(strconv.FormatFloat(value, 'g', 15, 64), 64); err == nil && math.Abs(short-value)*1000 < step {
		exact = short
	}
	digits := func(number float64) string {
		text := strconv.FormatFloat(number, 'f', -1, 64)
		if s.kind == "plain" || largest < 10_000 { // Four digits are often years.
			return text
		}
		return numberStyle{}.group(text)
	}
	if s.kind == "percent" {
		percent, _ := strconv.ParseFloat(strconv.FormatFloat(exact*100, 'g', 15, 64), 64)
		return s.withUnits(digits(percent) + "%")
	}
	unit := math.Pow(1000, math.Floor(math.Log10(max(largest, 1))/3))
	if s.kind == "compact" || s.kind != "plain" && largest >= 10_000 && step >= unit/100 {
		short, sign := math.Abs(exact), 0
		for short >= 1000 && sign < len(units)-1 {
			short, sign = short/1000, sign+1
		}
		short, _ = strconv.ParseFloat(strconv.FormatFloat(short, 'g', 15, 64), 64)
		text := strconv.FormatFloat(short, 'f', -1, 64)
		if _, fraction, _ := strings.Cut(text, "."); len(fraction) <= 4 {
			if largest >= 10_000 {
				text = numberStyle{}.group(text)
			}
			if text += units[sign]; exact < 0 {
				text = "-" + text
			}
			return s.withUnits(text)
		}
	}
	return s.withUnits(digits(exact))
}

// mostTicks is how many marks a horizontal axis has at most, so that their names have room.
const mostTicks = 6

// numberTicks are at round numbers between the ends of an axis.
func numberTicks(at []float64) []pictures.Tick {
	first, last := at[0], at[len(at)-1]
	if first == last {
		return []pictures.Tick{{At: first, Text: numberStyle{}.tick(first, 1, math.Abs(first))}}
	}
	step := pictures.RoundStep((last/mostTicks - first/mostTicks), false)
	var ticks []pictures.Tick
	for i := math.Ceil(first/step - 1e-9); i*step <= last+step*1e-9 && len(ticks) <= 2*mostTicks; i++ {
		ticks = append(ticks, pictures.Tick{At: i*step + 0, Text: numberStyle{}.tick(i*step+0, step, max(math.Abs(first), math.Abs(last)))})
	}
	return ticks
}

// timeTicks are at the beginnings of periods between the ends of an axis, whose positions are in milliseconds.
func timeTicks(at []float64, period, style string) []pictures.Tick {
	first, last := time.UnixMilli(int64(at[0])).UTC(), time.UnixMilli(int64(at[len(at)-1])).UTC()
	fits := func(size time.Duration) bool { return last.Sub(first)/size <= mostTicks }
	var ticks []pictures.Tick
	add := func(at time.Time, text string) {
		ticks = append(ticks, pictures.Tick{At: float64(at.UnixMilli()), Text: text})
	}

	const day = 24 * time.Hour
	onlyMonths := style == "month" || style == "" || style == "auto"
	leastMonths, leastTime := 1, time.Duration(0)
	switch {
	case style == "year", period == "year":
		leastMonths, leastTime = 12, 1<<62
	case period == "quarter":
		leastMonths, leastTime = 3, 1<<62
	case style == "month", period == "month":
		leastTime = 1 << 62
	case period == "day", period == "week":
		leastTime = day
	}
	for _, step := range []time.Duration{time.Millisecond, 10 * time.Millisecond, 100 * time.Millisecond, time.Second, 5 * time.Second, 15 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute,
		time.Hour, 3 * time.Hour, 6 * time.Hour, 12 * time.Hour, day, 2 * day, 7 * day, 14 * day} {
		if step < leastTime || !fits(step) {
			continue
		}
		begin := first
		if step < day || first.Truncate(day) != first {
			if begin = first.Truncate(min(step, day)); begin.Before(first) {
				begin = begin.Add(min(step, day))
			}
		}
		for at := begin; !at.After(last); at = at.Add(step) {
			text := at.Format("2006-01-02 15:04:05.999")
			switch {
			case at.Truncate(day).Equal(at):
				text = styledDay(at, style)
			case len(ticks) == 0:
				text = strings.TrimSuffix(text, ":00")
			case step >= time.Minute:
				text = at.Format("15:04")
			default:
				text = at.Format("15:04:05.999")
			}
			add(at, text)
		}
		return ticks
	}
	for _, months := range []int{1, 2, 3, 6, 12, 24, 60, 120, 240, 600, 1200, 2400, 6000, 12000, 24000} {
		if months < leastMonths || !fits(time.Duration(months)*30*day) {
			continue
		}
		// Counted in months since the year 0.
		for month := first.Year()*12 + int(first.Month()) - 1; ; month++ {
			at := time.Date(month/12, time.Month(month%12+1), 1, 0, 0, 0, 0, time.UTC)
			if at.After(last) {
				break
			}
			if at.Before(first) || month%months != 0 {
				continue
			}
			text := at.Format("2006-01-02")
			switch {
			case months%12 == 0 && style != "iso", style == "year":
				text = strconv.Itoa(at.Year())
			case period == "quarter" && style != "iso" && style != "month":
				text = readable.Date(text, "quarter")
			case onlyMonths:
				text = readable.Styled(text, "month")
			default:
				text = readable.Styled(text, style)
			}
			add(at, text)
		}
		break
	}
	if len(ticks) == 0 { // Everything is within one period.
		add(first, styledDay(first, style))
	}
	return ticks
}

func styledDay(at time.Time, style string) string {
	if style == "" || style == "auto" {
		style = "iso"
	}
	return readable.Styled(at.Format("2006-01-02"), style)
}
