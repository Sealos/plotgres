package reports

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/pictures"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/web/src/charts"
)

// This file decides what the pictures of funnels, gauges, box plots and maps of regions show, as the files with these names in
// web/src/charts do. pictureCases.json there has examples that the tests of both check, also of what is said below.

// numberFrom is a number as JavaScript reads it: one that is too large is infinite, and NULL is none.
func numberFrom(text *string) float64 {
	if text == nil || *text == "" {
		return math.NaN()
	}
	return toNumberAsIs(*text)
}

func isFinite(number float64) bool { return !math.IsNaN(number) && !math.IsInf(number, 0) }

// atMost writes a number with at most this many digits after the point, unless the style says how many.
func (s numberStyle) atMost(text string, most int) string {
	if s.decimals == nil && s.kind != "percent" && s.kind != "compact" {
		if number, digits := read(text); number != nil && digits > most {
			return s.write(withoutZeros(number.FloatString(most)))
		}
	}
	return s.write(text)
}

// writeFloat writes a number that is no value of the result, such as the end of a scale.
func (s numberStyle) writeFloat(number float64) string {
	return s.write(strconv.FormatFloat(number, 'f', -1, 64))
}

type funnelStep struct {
	label, text       string
	value             *string
	size              float64
	ofFirst, ofBefore string // empty where there is nothing to compare with
}

// writeShare is a part of a whole. A few are not nobody, and nearly all are not all.
func writeShare(part, whole *string) string {
	if part == nil || whole == nil {
		return ""
	}
	a, _ := read(*part)
	b, _ := read(*whole)
	if a == nil || b == nil || b.Sign() == 0 {
		return ""
	}
	share := new(big.Rat).Quo(a, b.Abs(b))
	switch one := big.NewRat(1, 1); {
	case share.Sign() > 0 && share.Cmp(big.NewRat(1, 1000)) < 0:
		return "< 0.1%"
	case share.Cmp(big.NewRat(999, 1000)) > 0 && share.Cmp(one) < 0:
		return "> 99.9%"
	}
	return numberStyle{}.group(withoutZeros(share.Mul(share, big.NewRat(100, 1)).FloatString(1))) + "%"
}

// funnel has the steps in the order of the rows, because only the question knows which one comes first.
func (p *plan) funnel(columns []query.Column) (steps []funnelStep, notes []string, ok bool) {
	values, style := p.kept[p.series[0].column], styleOf(p.v)
	names := labelsOf(p.kept[p.x], columns[p.x], p.v.DateStyle)
	largest, before, unknown, grows := 0.0, math.Inf(1), 0, false
	for _, value := range values {
		number := numberFrom(value)
		switch {
		case number < 0:
			return nil, nil, false
		case !isFinite(number):
			unknown++
		default:
			largest = max(largest, number)
		}
		grows = grows || number > before
		before = number
	}
	if unknown == len(values) {
		return nil, nil, false
	}
	for i, value := range values {
		step := funnelStep{label: names[i], value: value, text: nullText}
		if value != nil {
			step.text = style.write(*value)
		}
		if number := numberFrom(value); largest > 0 && isFinite(number) {
			step.size = number / largest
		}
		if i > 0 {
			step.ofFirst, step.ofBefore = writeShare(value, values[0]), writeShare(value, values[i-1])
		}
		steps = append(steps, step)
	}
	if len(p.v.Series) > 1 {
		notes = append(notes, "A funnel shows one number. This one is \""+p.series[0].label+"\".")
	}
	if unknown > 0 {
		notes = append(notes, plural(unknown, "step has", "steps have")+" no number, so it is unknown how many are left there.")
	}
	if grows {
		notes = append(notes, "A step has more than the one before it. The steps are in the order of the rows, so sort the question if that is wrong.")
	}
	return steps, notes, true
}

func (s funnelStep) shares(index int) string {
	var parts []string
	if s.ofFirst != "" {
		parts = append(parts, s.ofFirst+" of the first step")
	}
	if s.ofBefore != "" && index > 1 { // After one step, both are the same.
		parts = append(parts, s.ofBefore+" of the step before")
	}
	return strings.Join(parts, ", ")
}

func (t *table) drawFunnel(ctx context.Context) (drawn *pictures.Picture, alt string, notes []string, err error) {
	steps, notes, ok := t.plan.funnel(t.columns)
	if !ok || len(steps) > pictures.MaxSteps {
		return nil, "", nil, nil
	}
	label := oneLine([]byte(t.plan.series[0].label))
	picture, said := pictures.Funnel{Color: t.plan.color()}, []string{}
	for i, step := range steps {
		one := pictures.Step{Name: oneLine([]byte(step.label)), Size: step.size, Text: step.text, Shares: step.shares(i)}
		picture.Steps = append(picture.Steps, one)
		text := inBrief(one.Name) + " " + inBrief(one.Text)
		if one.Shares != "" {
			text += " (" + one.Shares + ")"
		}
		said = append(said, text)
	}
	drawn, err = picture.Draw(ctx)
	return drawn, "Funnel of " + label + ", with " + plural(len(steps), "step", "steps") + ": " + listed(said, ", ") + ".", notes, err
}

// color is that of the first series.
func (p *plan) color() int {
	if len(p.series) > 0 && p.series[0].color != nil {
		return *p.series[0].color
	}
	return 1
}

type gaugeRange struct {
	start, end   float64
	label, color string
}

type gauge struct {
	value     *string
	number    float64 // or NaN
	low, high float64
	ranges    []gaugeRange
	current   int // or -1
	goal      *string
	goalName  string
}

// roundUp returns the next number that people would write at the end of a scale: 1, 2 or 5 and zeros.
func roundUp(number float64) float64 {
	if number <= 0 {
		return 0
	}
	power := math.Pow10(magnitude(number))
	for _, digit := range []float64{1, 2, 5, 10, 20} {
		// Rounded, because 5 times a power of ten can be a little less or more than what people write. No end is below the number.
		if end := toPrecision(digit*power, 1); number <= end && isFinite(end) {
			return end
		}
	}
	return number
}

// magnitude is the exponent of the first digit of a positive number: 3 for 1,000. A logarithm can be a little less than that.
func magnitude(number float64) int {
	_, exponent, _ := strings.Cut(strconv.FormatFloat(number, 'e', -1, 64), "e")
	size, _ := strconv.Atoi(exponent)
	return size
}

func toPrecision(number float64, digits int) float64 {
	short, _ := strconv.ParseFloat(strconv.FormatFloat(number, 'e', digits-1, 64), 64)
	return short
}

// ends are those of a gauge. Where nobody chose them, they include zero, the number and the goal, and something of every range: the last one
// starts below the end. lastStart is where, or NaN without ranges.
func (p *plan) ends(numbers []float64, lastStart float64) (low, high float64) {
	least, most := 0.0, 0.0
	for _, number := range numbers {
		least, most = min(least, number), max(most, number)
	}
	if low = 0 - roundUp(-least); p.v.YMin != nil {
		low = *p.v.YMin
	}
	if p.v.YMax != nil {
		if high = *p.v.YMax; low >= high {
			low = high - 1
		}
		return low, high
	}
	whole := math.NaN() // A percent is one of a hundred, whichever way it is written.
	if p.v.NumberStyle == "percent" {
		whole = 1
	} else if trim(p.v.NumberSuffix) == "%" {
		whole = 100
	}
	isAbove := func(end float64) bool { return end >= most && !(end <= lastStart) }
	switch rounded := roundUp(most); {
	case isAbove(whole):
		high = whole
	case isAbove(rounded):
		high = rounded
	case most > 0:
		high = roundUp(most * 1.001)
	default:
		high = max(-low, 1)
	}
	if high <= low {
		high = low + 1
	}
	return low, high
}

func (p *plan) gauge() (g gauge, notes []string) {
	finite := func(text *string) float64 {
		if number := numberFrom(text); isFinite(number) {
			return number
		}
		return math.NaN()
	}
	g = gauge{value: p.kept[p.series[0].column][0], current: -1}
	g.number = finite(g.value)
	goal := math.NaN()
	if len(p.goals) > 0 {
		first := p.goals[0]
		if first.column >= 0 {
			g.goal = p.kept[first.column][0]
		} else {
			text := strconv.FormatFloat(*first.Value, 'f', -1, 64)
			g.goal = &text
		}
		if goal = finite(g.goal); math.IsNaN(goal) {
			g.goal = nil
		}
		g.goalName = first.label
	}
	starts := slices.Clone(p.v.Ranges)
	slices.SortStableFunc(starts, func(a, b questions.Range) int { return cmp.Compare(a.From, b.From) })
	var numbers []float64
	for _, number := range []float64{g.number, goal} {
		if !math.IsNaN(number) {
			numbers = append(numbers, number)
		}
	}
	last := math.NaN()
	for _, r := range starts {
		last = r.From
		numbers = append(numbers, last)
	}
	g.low, g.high = p.ends(numbers, last)
	for i, r := range starts {
		start, end := max(r.From, g.low), g.high
		if i+1 < len(starts) {
			end = min(starts[i+1].From, g.high)
		}
		if start < end {
			g.ranges = append(g.ranges, gaugeRange{start, end, r.Label, r.Color})
		}
	}
	if !math.IsNaN(g.number) {
		// A number outside belongs to the range at that end, as long as there is one.
		inside := min(max(g.number, g.low), g.high)
		for i, r := range g.ranges {
			if r.start <= inside && (inside < r.end || r.end == g.high) {
				g.current = i
			}
		}
	}
	style := styleOf(p.v)
	if g.number > g.high {
		notes = append(notes, "The number is above the highest value of the gauge, "+style.writeFloat(g.high)+".")
	}
	if g.number < g.low {
		notes = append(notes, "The number is below the lowest value of the gauge, "+style.writeFloat(g.low)+".")
	}
	if goal < g.low || goal > g.high {
		notes = append(notes, "The goal is not between the ends of the gauge.")
	}
	return g, notes
}

func (t *table) drawGauge(ctx context.Context) (drawn *pictures.Picture, alt string, notes []string, err error) {
	g, notes := t.plan.gauge()
	style := styleOf(t.plan.v)
	place := func(number float64) float64 { // The distance of two ends can be too large for a number.
		return min(max((number/2-g.low/2)/(g.high/2-g.low/2), 0), 1)
	}
	picture := pictures.Gauge{Color: t.plan.color(), Text: nullText, At: math.NaN(), Low: style.writeFloat(g.low), High: style.writeFloat(g.high), Current: g.current, Goal: math.NaN(), Title: oneLine([]byte(t.plan.series[0].label))}
	if g.value != nil {
		picture.Text = style.write(*g.value)
	}
	if !math.IsNaN(g.number) {
		picture.At = place(g.number)
	}
	alt = "Gauge of " + picture.Title + ": " + picture.Text + ", between " + picture.Low + " and " + picture.High + "."
	var ranges []string
	for i, r := range g.ranges {
		part := pictures.Part{From: place(r.start), To: place(r.end), Name: oneLine([]byte(r.label)), Numbers: style.writeFloat(r.start) + " to " + style.writeFloat(r.end), Color: r.color}
		name := part.Numbers
		if part.Name != "" {
			name = inBrief(part.Name) + ": " + name
		}
		ranges = append(ranges, name)
		if picture.Ranges = append(picture.Ranges, part); i == g.current {
			alt += " It is in the range " + name + "."
		}
	}
	switch {
	case len(ranges) > 1:
		alt += " Its ranges are " + strings.Join(ranges, ", ") + "."
	case len(ranges) == 1 && g.current < 0:
		alt += " Its only range is " + ranges[0] + "."
	}
	if g.goal != nil {
		picture.GoalName, picture.GoalNumber = oneLine([]byte(g.goalName)), style.write(*g.goal)
		if goal := numberFrom(g.goal); goal >= g.low && goal <= g.high {
			picture.Goal = place(goal)
		}
		alt += " " + inBrief(picture.GoalName) + ": " + picture.GoalNumber + "."
	}
	drawn, err = picture.Draw(ctx)
	return drawn, alt, notes, err
}

type spreadMark struct {
	at   float64
	text string
}

type spread struct {
	label                     string
	low, q1, median, q3, high spreadMark
	outliers                  []float64
	outlierCount, valueCount  float64
}

type spreads struct {
	boxes []spread
	ticks []spreadMark
	// label is what was measured, and xLabel what the boxes are of, or empty for a single one.
	xLabel, label string
}

var arrayOfNumbers = regexp.MustCompile(`^[` + spaces + `]*(?:\{([^{}]*)\}|\[([^\[\]]*)\])[` + spaces + `]*$`)

// readNumbers reads an array of PostgreSQL or of JSON.
func readNumbers(text *string) ([]float64, bool) {
	if text == nil {
		return nil, true
	}
	match := arrayOfNumbers.FindStringSubmatch(*text)
	if match == nil {
		return nil, false
	}
	var numbers []float64
	for part := range strings.SplitSeq(match[1]+match[2], ",") {
		if part = trim(part); part == "" || strings.EqualFold(part, "null") {
			continue
		}
		if len(part) > 1 && part[0] == '"' && part[len(part)-1] == '"' {
			part = part[1 : len(part)-1]
		}
		number := toNumberAsIs(part)
		if math.IsNaN(number) {
			return nil, false
		}
		if isFinite(number) {
			numbers = append(numbers, number)
		}
	}
	return numbers, true
}

// scaleOf returns ends and steps that people would write on a scale.
func scaleOf(least, most float64, yMin, yMax *float64) (low, high float64, ticks []float64) {
	from, to := least, most
	if yMax != nil {
		to = *yMax
		if least >= to { // An end that was chosen can be below everything there is.
			from = to - max(math.Abs(to), 1)
		}
	}
	if yMin != nil {
		from = *yMin
	}
	span := to - from
	if span <= 0 {
		span = max(math.Abs(from), 1)
	}
	power := math.Pow10(magnitude(span / 4))
	step := 10 * power
	for _, digit := range []float64{1, 2, 5} {
		if span/4 <= digit*power*(1+1e-9) {
			step = digit * power
			break
		}
	}
	first, last := math.Floor(from/step+1e-9), math.Ceil((from+span)/step-1e-9)
	if to > from {
		last = math.Ceil(to/step - 1e-9)
	}
	tickAt := func(number float64) float64 { return toPrecision(number*step, 12) } // 3 times 0.1 is a little more than 0.3.
	// An end that nobody chose is never inside of what is drawn, however it is rounded.
	low, high = min(tickAt(first), from), max(tickAt(last), to)
	if yMin != nil {
		low = *yMin
	}
	if yMax != nil {
		high = *yMax
	}
	high = max(high, low+step*1e-6)
	for i := range min(int(last-first)+1, 12) {
		if tick := tickAt(first + float64(i)); tick >= low && tick <= high {
			ticks = append(ticks, tick)
		}
	}
	return low, high, ticks
}

// spreads reads what PostgreSQL worked out. rows is how many the result has.
func (p *plan) spreads(columns []query.Column, rows int) (s spreads, notes []string, ok bool) {
	at := map[string][]*string{}
	for i, column := range columns {
		if p.kept[i] != nil && slices.Contains(builder.BoxColumns(), column.Name) {
			at[column.Name] = p.kept[i]
		}
		if column.Name == builder.BoxMedian {
			s.label = column.Heading()
		}
	}
	type read struct {
		row      int
		numbers  [5]float64
		outliers []float64
	}
	var found []read
	least, most := math.Inf(1), math.Inf(-1)
	kept := min(p.count, mostSpreads)
	if p.x < 0 { // Without names, nobody could tell several boxes apart.
		kept = min(kept, 1)
	}
	for row := range kept {
		one := read{row: row}
		inOrder := true
		for i, name := range []string{builder.BoxLow, builder.BoxFirst, builder.BoxMedian, builder.BoxThird, builder.BoxHigh} {
			one.numbers[i] = numberFrom(at[name][row])
			inOrder = inOrder && isFinite(one.numbers[i]) && (i == 0 || one.numbers[i-1] <= one.numbers[i])
		}
		outliers, isArray := readNumbers(at[builder.BoxOutliers][row])
		if one.outliers = outliers; !inOrder || !isArray {
			continue
		}
		found = append(found, one)
		for _, number := range append([]float64{one.numbers[0], one.numbers[4]}, outliers...) {
			least, most = min(least, number), max(most, number)
		}
	}
	if len(found) == 0 {
		return s, nil, false
	}
	low, high, ticks := scaleOf(least, most, p.v.YMin, p.v.YMax)
	if !isFinite(high - low) {
		return s, nil, false
	}
	// Quartiles can have many digits that say nothing. A thousandth of the scale cannot be seen. Only digits after the point are
	// left out, and a small number keeps three that say something.
	digits, style := min(max(3-magnitude(high-low), 2), 12), styleOf(p.v)
	write := func(text string) string {
		own := digits
		if size := math.Abs(numberFrom(&text)); size > 0 && size < 1 {
			own = min(max(2-magnitude(size), digits), 100)
		}
		return style.atMost(text, own)
	}
	share := func(number float64) float64 { return (number - low) / (high - low) }
	isInside := func(number float64) bool { return number >= low && number <= high }
	place := func(number float64) float64 { return min(max(share(number), 0), 1) }
	for _, tick := range ticks {
		s.ticks = append(s.ticks, spreadMark{place(tick), write(strconv.FormatFloat(tick, 'f', -1, 64))})
	}
	var names []string
	if p.x >= 0 {
		names, s.xLabel = labelsOf(p.kept[p.x], columns[p.x], p.v.DateStyle), columns[p.x].Heading()
	}
	hidden, hiddenOutliers, notDrawn := 0, 0, 0.0
	for _, one := range found {
		count := func(name string) float64 {
			if number := numberFrom(at[name][one.row]); isFinite(number) {
				return number
			}
			return 0
		}
		// With the text of PostgreSQL, which can have more digits than a number has here.
		mark := func(name string, number float64) spreadMark {
			return spreadMark{place(number), write(*at[name][one.row])}
		}
		b := spread{low: mark(builder.BoxLow, one.numbers[0]), q1: mark(builder.BoxFirst, one.numbers[1]), median: mark(builder.BoxMedian, one.numbers[2]),
			q3: mark(builder.BoxThird, one.numbers[3]), high: mark(builder.BoxHigh, one.numbers[4]),
			outlierCount: max(count(builder.BoxOutlierCount), float64(len(one.outliers))), valueCount: count(builder.BoxValueCount)}
		if names != nil {
			b.label = names[one.row]
		}
		if !isInside(one.numbers[0]) || !isInside(one.numbers[4]) {
			hidden++
		}
		for _, number := range one.outliers {
			if isInside(number) {
				b.outliers = append(b.outliers, share(number))
			} else {
				hiddenOutliers++
			}
		}
		notDrawn += b.outlierCount - float64(len(one.outliers))
		s.boxes = append(s.boxes, b)
	}
	if p.x < 0 && rows > 1 {
		notes = append(notes, "From the first of "+plural(rows, "row", "rows")+". Choose the column that names the boxes to see all.")
	}
	if p.x >= 0 && rows > mostSpreads {
		notes = append(notes, fmt.Sprintf("The picture has the first %d of %s.", mostSpreads, plural(rows, "box", "boxes")))
	}
	if missing := kept - len(found); missing > 0 {
		notes = append(notes, plural(missing, "row has", "rows have")+" no box, because its numbers are missing or not in order.")
	}
	if notDrawn > 0 {
		notes = append(notes, "Only the furthest outliers are drawn. "+pluralOf(notDrawn, "more is", "more are")+" between them and the whiskers.")
	}
	if hidden > 0 {
		notes = append(notes, plural(hidden, "box goes beyond the ends that were chosen, and is", "boxes go beyond the ends that were chosen, and are")+" cut there.")
	}
	if hiddenOutliers > 0 {
		notes = append(notes, plural(hiddenOutliers, "outlier is", "outliers are")+" beyond the ends that were chosen.")
	}
	return s, notes, true
}

// mostSpreads is less than the app shows, which can scroll.
const mostSpreads = pictures.MaxBoxes

func (t *table) drawSpreads(ctx context.Context) (drawn *pictures.Picture, alt string, notes []string, err error) {
	s, notes, ok := t.plan.spreads(t.columns, t.count)
	if !ok {
		return nil, "", nil, nil
	}
	picture := pictures.Boxes{}
	for _, tick := range s.ticks {
		picture.Ticks = append(picture.Ticks, pictures.Tick{At: tick.at, Text: tick.text})
	}
	alt = "Box plot, " + oneLine([]byte(s.label))
	if s.xLabel != "" {
		alt += " by " + oneLine([]byte(s.xLabel))
	}
	var said []string
	for _, b := range s.boxes {
		name := oneLine([]byte(cmp.Or(b.label, "All")))
		picture.Rows = append(picture.Rows, pictures.Box{Name: name, Low: b.low.at, First: b.q1.at, Median: b.median.at, Third: b.q3.at, End: b.high.at, Outliers: b.outliers, Text: b.median.text})
		outliers := "no outliers"
		if b.outlierCount > 0 {
			outliers = pluralOf(b.outlierCount, "outlier", "outliers")
		}
		said = append(said, inBrief(name)+": median "+b.median.text+", half from "+b.q1.text+" to "+b.q3.text+", whiskers from "+b.low.text+" to "+b.high.text+", "+
			outliers+", "+pluralOf(b.valueCount, "value", "values"))
	}
	drawn, err = picture.Draw(ctx)
	return drawn, alt + ". " + listed(said, ". ") + ".", notes, err
}

// country is one of Natural Earth, or a place that it draws on its own.
type country struct {
	name  string
	areas [][]pictures.Ring // each with its outline first, and then its holes
	// main are the corners of its largest parts, for a map that shows it: France without its islands in other oceans. size is its larger side, in degrees.
	main   []pictures.Position
	size   float64
	middle pictures.Position
}

type countries struct {
	all          []*country
	codes, names map[string]*country
}

var separators = regexp.MustCompile(`[` + spaces + `_-]+`)

// plainName leaves out what people write in different ways: capitals, accents, spaces and hyphens. It is plain in countries.ts.
func plainName(text string) string {
	return trim(separators.ReplaceAllString(strings.NewReplacer("ı", "i", "’", "'", "`", "'").Replace(string(folded(text))), " "))
}

var number3 = regexp.MustCompile(`^[0-9]{1,3}$`)

func (c *countries) find(text string) *country {
	name := plainName(text)
	code := name
	if number3.MatchString(name) { // A number loses its zeros in a column with numbers: 40 is Austria.
		code = strings.Repeat("0", 3-len(name)) + name
	}
	if found := c.codes[code]; found != nil {
		return found
	}
	return c.names[name]
}

// readCountries reads the files of the web app. It takes a few milliseconds, so nothing of it stays in memory.
func readCountries() (*countries, error) {
	var (
		shapes struct {
			Lines     []string
			Countries []struct {
				Name, Code, Code3, Number string
				Areas                     [][][]int
			}
		}
		known struct{ Names []string }
	)
	if err := json.Unmarshal(charts.Countries, &shapes); err != nil {
		return nil, fmt.Errorf("read the shapes of countries: %w", err)
	}
	if err := json.Unmarshal(charts.CountryNames, &known); err != nil {
		return nil, fmt.Errorf("read the names of countries: %w", err)
	}
	names := known.Names
	if len(names) != len(shapes.Countries) {
		return nil, fmt.Errorf("there are names of %d countries, and shapes of %d", len(names), len(shapes.Countries))
	}
	lines := make([]pictures.Ring, len(shapes.Lines))
	for i, line := range shapes.Lines {
		lines[i] = decodeLine(line)
	}
	found := &countries{codes: map[string]*country{}, names: map[string]*country{}}
	for i, shape := range shapes.Countries {
		c := &country{name: shape.Name}
		for _, area := range shape.Areas {
			rings := make([]pictures.Ring, len(area))
			for r, numbers := range area {
				for _, number := range numbers {
					// A number below zero is a line that is drawn from its end.
					line := lines[max(number, ^number)]
					if number < 0 {
						line = slices.Clone(line)
						slices.Reverse(line)
					}
					rings[r] = append(rings[r], line[:len(line)-1]...)
				}
			}
			c.areas = append(c.areas, rings)
		}
		c.measure()
		for _, code := range []string{shape.Code, shape.Code3, shape.Number} {
			if code != "" {
				found.codes[strings.ToLower(code)] = c
			}
		}
		for name := range strings.SplitSeq(names[i], "|") {
			found.names[name] = c
		}
		found.all = append(found.all, c)
	}
	return found, nil
}

// decodeLine reads an encoded polyline with two digits after the point.
func decodeLine(text string) pictures.Ring {
	var (
		line  pictures.Ring
		at    int
		north int
		east  int
	)
	next := func() int {
		value, shift := 0, 0
		for at < len(text) {
			part := int(text[at]) - 63
			at++
			value |= (part & 31) << shift
			if shift += 5; part < 32 {
				break
			}
		}
		if value&1 == 1 {
			return ^(value >> 1)
		}
		return value >> 1
	}
	for at < len(text) {
		north += next()
		east += next()
		line = append(line, pictures.Position{Latitude: float64(north) / 100, Longitude: float64(east) / 100})
	}
	return line
}

// measure finds the parts of a country that are not much smaller than its largest one.
func (c *country) measure() {
	type extent struct{ south, west, north, east, area float64 }
	boxes, largest := make([]extent, len(c.areas)), 0.0
	for i, area := range c.areas {
		b := extent{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1), 0}
		for _, at := range area[0] {
			b.south, b.north, b.west, b.east = min(b.south, at.Latitude), max(b.north, at.Latitude), min(b.west, at.Longitude), max(b.east, at.Longitude)
		}
		b.area = (b.north - b.south) * (b.east - b.west)
		if b.area > largest {
			largest, c.middle = b.area, pictures.Position{Latitude: (b.south + b.north) / 2, Longitude: (b.west + b.east) / 2}
		}
		boxes[i], c.size = b, max(c.size, b.north-b.south, b.east-b.west)
	}
	for _, b := range boxes {
		if b.area >= largest/6 {
			c.main = append(c.main, pictures.Position{Latitude: b.south, Longitude: b.west}, pictures.Position{Latitude: b.north, Longitude: b.east})
		}
	}
}

// region is a country that rows are about.
type region struct {
	*country
	rows  []int
	value *string
	// called is what people read, which is the text of the result if there is one row.
	called, text string
	step         int // from 1 to 5, or 0 without a number
}

type regions struct {
	// drawn has the smallest ones last, so that they lie above the others, and ranked the largest value first.
	drawn, ranked []*region
	shades        []pictures.Shade
	// unplaced are the names that fit no country, besides those that a note says.
	unplaced []string
}

const (
	// smallestRegion is the size of a country, in degrees, below which it has a point too, as nobody would see its shape.
	smallestRegion = 1.5
	// mostUnknown is how many names that fit no country are said, and mostNamed how many countries are listed below a map.
	mostUnknown, mostNamed = 10, 10
	// mostUnplaced is how many more of them are said below the picture, as on paper.
	mostUnplaced = 60
)

func quotedPlace(name string) string {
	if runes := []rune(name); len(runes) > 40 {
		name = string(runes[:40]) + "…"
	}
	return `"` + name + `"`
}

// regions finds the countries of the rows, and says which rows are about none.
func (p *plan) regions(columns []query.Column, known *countries) (r regions, notes []string, ok bool) {
	places, values := p.kept[p.x], p.kept[p.series[0].column]
	byCountry := map[*country]*region{}
	var unknown []string
	isKnown := map[string]bool{} // of the unknown ones, which are said once
	without, lost, shared := 0, 0, 0
	for row, text := range places {
		if text == nil || trim(*text) == "" {
			without++
			continue
		}
		c := known.find(*text)
		if c == nil {
			if lost++; !isKnown[*text] {
				isKnown[*text], unknown = true, append(unknown, *text)
			}
			continue
		}
		one := byCountry[c]
		if one == nil {
			one = &region{country: c}
			byCountry[c], r.drawn = one, append(r.drawn, one)
		}
		one.rows = append(one.rows, row)
	}
	if lost > 0 {
		said := make([]string, min(len(unknown), mostUnknown))
		for i := range said {
			said[i] = quotedPlace(unknown[i])
		}
		more := ""
		if len(unknown) > mostUnknown {
			more = " and " + numberStyle{}.group(strconv.Itoa(len(unknown)-mostUnknown)) + " more"
		}
		notes = append(notes, plural(lost, "row is", "rows are")+" not on the map, because no country is called "+strings.Join(said, ", ")+more+". A country is found by its ISO code or its name.")
	}
	r.unplaced = unknown[min(len(unknown), mostUnknown):]
	if without > 0 {
		notes = append(notes, plural(without, "row has", "rows have")+" no "+columns[p.x].Heading()+".")
	}
	if len(r.drawn) == 0 {
		return r, nil, false
	}
	slices.SortStableFunc(r.drawn, func(a, b *region) int { return cmp.Compare(b.size, a.size) })
	digits := 0
	for _, one := range r.drawn {
		one.called, one.value = one.name, values[one.rows[0]]
		if len(one.rows) > 1 {
			if shared++; p.v.Combine == "" || p.v.Combine == "none" {
				return r, nil, false
			}
			some := make([]*string, len(one.rows))
			for i, row := range one.rows {
				some[i] = values[row]
			}
			one.value = combine(some, p.v.Combine)
		} else {
			one.called = *places[one.rows[0]]
		}
		if one.value != nil {
			_, scale := read(*one.value)
			digits = max(digits, min(scale, 4))
		}
	}
	if shared > 0 {
		notes = append(notes, plural(shared, "country has", "countries have")+" several rows, which are combined.")
	}
	style := styleOf(p.v)
	write := func(text string) string {
		if p.v.Combine == "average" && shared > 0 {
			return style.atMost(text, digits)
		}
		return style.write(text)
	}
	for _, one := range r.drawn {
		if one.text = nullText; one.value != nil {
			one.text = write(*one.value)
		}
	}
	r.shade(write)
	r.ranked = slices.Clone(r.drawn)
	slices.SortStableFunc(r.ranked, func(a, b *region) int {
		switch {
		case a.value == nil:
			return 1
		case b.value == nil:
			return -1
		}
		return compareNumbers(*b.value, *a.value)
	})
	return r, notes, true
}

// shade gives the countries one of five shades, with about as many in each. It is stepsOf in web/src/charts/mapModel.ts.
func (r *regions) shade(write func(string) string) {
	const steps = 5
	var sorted, different []string
	for _, one := range r.drawn {
		if one.value != nil && *one.value != "NaN" {
			sorted = append(sorted, *one.value)
		}
	}
	slices.SortStableFunc(sorted, compareNumbers)
	isSame := func(a, b string) bool { return compareNumbers(a, b) == 0 }
	different = slices.CompactFunc(slices.Clone(sorted), isSame)
	starts := different
	if len(different) > steps {
		starts = nil
		for step := range steps {
			starts = append(starts, sorted[step*len(sorted)/steps])
		}
		starts = slices.CompactFunc(starts, isSame)
	}
	stepOf := func(value string) int {
		at := 0
		for i, start := range starts {
			if compareNumbers(start, value) <= 0 {
				at = i
			}
		}
		return at
	}
	ends := slices.Clone(starts)
	for _, value := range different {
		ends[stepOf(value)] = value
	}
	colors := make([]int, len(starts))
	for i, start := range starts {
		if colors[i] = 3; len(starts) > 1 { // Few colours are far apart.
			colors[i] = int(math.Round(float64(i*(steps-1))/float64(len(starts)-1))) + 1
		}
		text := write(start)
		if !isSame(start, ends[i]) {
			text += " to " + write(ends[i])
		}
		r.shades = append(r.shades, pictures.Shade{Shade: colors[i], Text: text})
	}
	for _, one := range r.drawn {
		if one.value != nil && *one.value != "NaN" {
			one.step = colors[stepOf(*one.value)]
		}
	}
	if len(sorted) < len(r.drawn) {
		r.shades = append(r.shades, pictures.Shade{Text: "No number"})
	}
}

func (t *table) drawRegions(ctx context.Context) (drawn *pictures.Picture, alt string, notes []string, err error) {
	known, err := readCountries()
	if err != nil {
		return nil, "", nil, err
	}
	r, notes, ok := t.plan.regions(t.columns, known)
	if !ok {
		return nil, "", nil, nil
	}
	picture := pictures.Regions{Shades: r.shades}
	for _, c := range known.all {
		for _, area := range c.areas {
			picture.Land = append(picture.Land, area[0])
		}
	}
	for _, one := range r.drawn {
		region := pictures.Region{Shade: one.step, Main: one.main, Middle: one.middle, Dot: one.size < smallestRegion}
		for _, area := range one.areas {
			region.Rings = append(region.Rings, area...)
		}
		picture.Areas = append(picture.Areas, region)
	}
	said := make([]string, len(r.ranked))
	for i, one := range r.ranked {
		name := oneLine([]byte(one.called))
		if said[i] = inBrief(name) + ": " + inBrief(one.text); i < mostNamed {
			picture.Named = append(picture.Named, pictures.Named{Middle: one.middle, Name: name, Text: one.text})
		}
	}
	if rest := len(r.ranked) - mostNamed; rest > 0 {
		notes = append(notes, "The numbers of "+plural(rest, "other country", "other countries")+" are not below the map.")
	}
	if len(r.unplaced) > 0 {
		names := make([]string, min(len(r.unplaced), mostUnplaced))
		for i := range names {
			names[i] = quotedPlace(r.unplaced[i])
		}
		more := ""
		if rest := len(r.unplaced) - len(names); rest > 0 {
			more = ", and " + numberStyle{}.group(strconv.Itoa(rest)) + " more"
		}
		notes = append(notes, "No country either: "+strings.Join(names, ", ")+more+".")
	}
	notes = append(notes, "Shapes: Natural Earth.")
	drawn, err = picture.Draw(ctx)
	return drawn, "Map of regions, " + oneLine([]byte(t.plan.series[0].label)) + " by " + oneLine([]byte(t.columns[t.plan.x].Heading())) + ", the largest first. " + listed(said, ", ") + ".", notes, err
}
