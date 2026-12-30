// Package pictures draws charts for where no browser can do it, such as an email. It knows nothing of questions:
// package reports decides what a chart shows, and writes every number and name. docs/adr/0058-pictures-in-emails.md has the reasons.
package pictures

import (
	"context"
	"image"
	"math"
	"slices"
)

// Width is that of every picture, on a page. Its height depends on what it has.
const Width = 560

// These keep a picture small. Whoever has more cannot have one.
const (
	MaxPoints = 80_000 // of all series together
	MaxBars   = 500    // places
	MaxLying  = 25     // bars below each other
)

// Picture is a PNG, with the size that it has on a page. It has twice as many pixels.
type Picture struct {
	PNG           []byte
	Width, Height int
	// NamesLeftOut is whether there was no room for the names of all places, and nobody can guess the others.
	NamesLeftOut bool
}

// Form is how a series is drawn.
type Form int

// The forms.
const (
	Line Form = iota
	Area
	Bar
)

// Series are the values at each place. NaN is none.
type Series struct {
	Name string
	// Color is a place in the palette, from 1 to 8, or Other.
	Color  int
	Form   Form
	Stacks bool // on those before it that stack too
	Right  bool // whether it belongs to the second axis
	Values []float64
	// From is where each bar begins, for bars that begin where another one ends. Values are then where they end. All such series share
	// the width of a place, because at most one of them has a bar there.
	From []float64
	// Striped sets a series with From apart from the others, which are plain.
	Striped bool
	// Labels are written beside the marks, if there are any.
	Labels []string
}

// Goal is a line across the chart, with a value at each place. NaN is none.
type Goal struct {
	Name string
	// Number is the value if it is the same everywhere, in words. It is never cut.
	Number   string
	Values   []float64
	Constant bool
	Right    bool
}

// Tick is a mark of the horizontal axis.
type Tick struct {
	At   float64
	Text string
}

// Across is the horizontal axis.
type Across struct {
	Title string
	// Names are those of places beside each other. If KeepWhole, they are dates or numbers, which are wrong if a part is missing,
	// and between which others can be guessed.
	Names     []string
	KeepWhole bool
	// KeepLast is whether the last name is written even if others have to make room.
	KeepLast bool
	// At are the positions on an axis of numbers or times, from the least on. Then Ticks has its marks, and there are no Names.
	At    []float64
	Ticks []Tick
	// Joined is whether At has the ends of bars that touch each other. There is one more of them than there are bars.
	Joined bool
}

func (a Across) places() int {
	if a.Joined {
		return len(a.At) - 1
	}
	return max(len(a.Names), len(a.At))
}

// Up is a vertical axis.
type Up struct {
	Title string
	// Write writes a mark. The distance of two of them, and the largest one, only decide how short it is.
	Write func(value, step, largest float64) string
	// Least and Most are ends that a person chose, or nil.
	Least, Most *float64
}

// Chart is one with axes.
type Chart struct {
	Across      Across
	Left, Right Up // Right is there if a series uses it.
	Series      []Series
	Goals       []Goal
	// FromZero is whether the vertical axis has to have zero, because lengths or areas are compared.
	FromZero bool
	// Levels are joined by thin lines behind the bars, from each place to the next one. NaN is none.
	Levels []float64
	// HideLegend leaves out the names of several series.
	HideLegend bool
	// GoingOn is the place of the period that is not over yet, or -1. Its marks are dashed.
	GoingOn int
}

// drawing is a chart while it is drawn.
type drawing struct {
	*canvas
	*pen
	Chart
	plot        box
	left, right ticks
	hasRight    bool
	taken       []box // by texts in the plot
}

const (
	margin     = 10.0
	plotHeight = 220.0
	// widestValue is the most room for a number. Without its end it would be another one.
	widestValue = 170.0
	count       = 5 // of marks of a vertical axis, about
)

// Draw draws a chart with axes. It returns ErrLetters if the font lacks a letter that has to be written.
func (c Chart) Draw(ctx context.Context) (*Picture, error) {
	p, err := newPen()
	if err != nil {
		return nil, err
	}
	d := &drawing{pen: p, Chart: c}
	d.hasRight = slices.ContainsFunc(c.Series, func(s Series) bool { return s.Right })
	d.scaleAxes()
	if d.widest(c.Left, d.left) > widestValue || d.hasRight && d.widest(c.Right, d.right) > widestValue {
		return nil, ErrRoom
	}

	legend := d.legend()
	top := margin + float64(len(legend))*lineHeight
	if len(legend) > 0 {
		top += 6
	}
	titles := top + ascent
	if c.Left.Title != "" || d.hasRight && c.Right.Title != "" {
		top += lineHeight + 2
	}
	if slices.ContainsFunc(c.Series, func(s Series) bool { return s.Labels != nil }) {
		top += 12 // For those above the highest marks.
	}
	d.plot = box{margin + d.widest(c.Left, d.left) + 8, top + 8, Width - margin, top + 8 + plotHeight}
	if d.hasRight {
		d.plot.right -= d.widest(c.Right, d.right) + 8
	}
	height := d.plot.bottom + 6 + lineHeight + margin
	if c.Across.Title != "" {
		height += lineHeight
	}
	names, leftOut := d.names()

	d.canvas = newCanvas(ctx, Width, height)
	d.drawLegend(legend)
	d.text(p, muted, p.fit(c.Left.Title, Width/2-2*margin), point{margin, titles}, rightOf)
	if d.hasRight {
		d.text(p, muted, p.fit(c.Right.Title, Width/2-2*margin), point{Width - margin, titles}, leftOf)
	}
	d.drawAxes(names)
	d.text(p, muted, p.fit(c.Across.Title, d.plot.width()), point{(d.plot.left + d.plot.right) / 2, height - margin - 3}, centered)

	d.clip = box{d.plot.left - 7, d.plot.top - 7, d.plot.right + 7, d.plot.bottom}
	d.drawLevels()
	d.drawBars()
	d.drawAreas()
	if c.Left.Least == nil { // What is below an end that a person chose stays out of sight.
		d.clip.bottom += 7
	}
	d.drawLines()
	d.drawZero()
	d.drawGoals()
	d.drawLabels()
	return d.finish(height, leftOut)
}

func (c *canvas) finish(height float64, leftOut bool) (*Picture, error) {
	content, err := c.encode()
	if err != nil {
		return nil, err
	}
	return &Picture{PNG: content, Width: Width, Height: int(math.Ceil(height)), NamesLeftOut: leftOut}, nil
}

// scaleAxes decides the ends of the vertical axes.
func (d *drawing) scaleAxes() {
	of := func(right bool) []float64 {
		var values []float64
		for i, s := range d.Series {
			if s.Right == right {
				_, ends := d.ends(i)
				values = append(values, ends...)
			}
		}
		for _, g := range d.Goals {
			if g.Right == right {
				values = append(values, g.Values...)
			}
		}
		return values
	}
	fixed := limits{d.Left.Least, d.Left.Most}
	if !d.hasRight {
		d.left = singleAxis(of(false), d.FromZero, fixed, count)
		return
	}
	if !fixed.any() {
		d.left, d.right = alignedAxes(of(false), of(true), count)
		return
	}
	var together bool
	if d.left, d.right, together = besideFixed(fixed, of(false), of(true), count); !together {
		d.left, d.right = singleAxis(of(false), d.FromZero, fixed, count), singleAxis(of(true), true, limits{}, count)
	}
}

// ends returns where the marks of a series begin and end on their axis. Those of a stack begin where the ones before end. A stack grows from
// zero in both directions.
func (d *drawing) ends(series int) (begin, end []float64) {
	s := d.Series[series]
	if s.From != nil {
		return s.From, s.Values
	}
	begin = make([]float64, len(s.Values))
	if !s.Stacks {
		return begin, s.Values
	}
	end = make([]float64, len(s.Values))
	for i, value := range s.Values {
		for _, other := range d.Series[:series] {
			if below := other.Values[i]; other.Stacks && other.Right == s.Right && !math.IsNaN(below) && (below < 0) == (value < 0) {
				begin[i] += below
			}
		}
		end[i] = begin[i] + value
	}
	return begin, end
}

func (d *drawing) widest(axis Up, t ticks) float64 {
	widest := 0.0
	for _, place := range t.places() {
		widest = max(widest, d.width(d.write(axis, t, place)))
	}
	return widest
}

func (*drawing) write(axis Up, t ticks, place float64) string {
	return axis.Write(place, t.step, max(math.Abs(t.least), math.Abs(t.most)))
}

// x is where a place is.
func (d *drawing) x(place int) float64 {
	if d.Across.Joined {
		return d.plot.left + (float64(place)+0.5)*d.plot.width()/float64(d.Across.places())
	}
	if at := d.Across.At; at != nil {
		if first, last := at[0], at[len(at)-1]; last > first {
			return d.xAt(at[place])
		}
		return (d.plot.left + d.plot.right) / 2
	}
	n := float64(len(d.Across.Names))
	if d.hasBars() || n == 1 {
		return d.plot.left + (float64(place)+0.5)*d.plot.width()/n
	}
	return d.plot.left + float64(place)*d.plot.width()/(n-1)
}

// xAt is where a position on an axis of numbers or times is.
func (d *drawing) xAt(at float64) float64 {
	first, last := d.Across.At[0], d.Across.At[len(d.Across.At)-1]
	if last == first {
		return (d.plot.left + d.plot.right) / 2
	}
	// Half of each first, because the whole distance can be too large for a number.
	return d.plot.left + (at/2-first/2)/(last/2-first/2)*d.plot.width()
}

func (d *drawing) y(value float64, right bool) float64 {
	t := d.left
	if right {
		t = d.right
	}
	return d.plot.bottom - (value/2-t.least/2)/(t.most/2-t.least/2)*d.plot.height()
}

func (d *drawing) hasBars() bool {
	return slices.ContainsFunc(d.Series, func(s Series) bool { return s.Form == Bar })
}

// drawAxes draws the lines behind the chart, and everything around it.
func (d *drawing) drawAxes(names []named) {
	marks := func(axis Up, t ticks, right bool) {
		for _, place := range t.places() {
			y := d.y(place, right)
			if !right {
				d.rect(grid, box{d.plot.left, y - 0.5, d.plot.right, y + 0.5})
				d.text(d.pen, muted, d.write(axis, t, place), point{d.plot.left - 8, y + ascent/2}, leftOf)
			} else {
				d.text(d.pen, muted, d.write(axis, t, place), point{d.plot.right + 8, y + ascent/2}, rightOf)
			}
		}
	}
	marks(d.Left, d.left, false)
	if d.hasRight {
		marks(d.Right, d.right, true)
	}
	d.rect(axis, box{d.plot.left, d.plot.bottom - 0.5, d.plot.right, d.plot.bottom + 0.5})
	for _, n := range names {
		if !d.hasBars() || d.Across.Joined {
			d.rect(axis, box{n.mark - 0.5, d.plot.bottom, n.mark + 0.5, d.plot.bottom + 4})
		}
		d.text(d.pen, muted, n.text, point{n.middle, d.plot.bottom + 8 + ascent}, centered)
	}
}

// drawZero draws the line from which bars and areas go, if some go down.
func (d *drawing) drawZero() {
	if y := d.y(0, false); d.FromZero && d.left.least < 0 && d.left.most > 0 {
		d.rect(axis, box{d.plot.left, y - 0.5, d.plot.right, y + 0.5})
	}
}

// fill is how the bars of a series look beside those of others, without relying on colours.
func (s Series) fill() image.Image {
	switch {
	case s.Striped:
		return patterned(palette[slot(s.Color)], 2)
	case s.From != nil:
		return colorOf(s.Color)
	}
	return textured(s.Color)
}

func (d *drawing) drawLevels() {
	for i := 1; i < len(d.Levels); i++ {
		if level := d.Levels[i-1]; !math.IsNaN(level) {
			y := d.y(level, false)
			d.rect(muted, box{d.x(i - 1), y - 0.5, d.x(i), y + 0.5})
		}
	}
}

// drawBars draws the bars of each place beside each other, or on each other.
func (d *drawing) drawBars() {
	var bars []int
	for i, s := range d.Series {
		if s.Form == Bar {
			bars = append(bars, i)
		}
	}
	if len(bars) == 0 {
		return
	}
	left, width, beside := d.barPlaces(len(bars), d.Series[bars[0]].Stacks || d.Series[bars[0]].From != nil)
	for n, i := range bars {
		s := d.Series[i]
		begin, end := d.ends(i)
		full := colorOf(s.Color)
		if len(bars) > 1 || s.Striped {
			full = s.fill()
		}
		for place, value := range s.Values {
			if math.IsNaN(value) || begin[place] == end[place] {
				continue
			}
			from := d.x(place) + left + float64(n)*beside
			top, bottom := d.y(max(begin[place], end[place]), false), d.y(min(begin[place], end[place]), false)
			b := box{from, max(top, d.plot.top-50), from + width, min(bottom, d.plot.bottom+50)}
			if s.Stacks && b.height() > 3 {
				b.top++ // The ground shows between two parts of a stack.
			}
			if place != d.GoingOn {
				d.rect(full, b)
				continue
			}
			d.rect(pale(s.Color, 0.35), b)
			if width > 4 {
				in := box{b.left + 0.75, b.top + 0.75, b.right - 0.75, b.bottom - 0.75}
				border := corners(in)
				d.line(colorOf(s.Color), 1.5, append(border, border[0]), 4, 3)
			}
		}
	}
}

// barPlaces returns where the first bar of a place begins, seen from its middle, how wide one is, and how far it is to the next.
func (d *drawing) barPlaces(bars int, stacked bool) (left, width, beside float64) {
	if stacked {
		bars = 1
	}
	band := d.plot.width() / float64(d.Across.places())
	if d.Across.Joined {
		width = max(band-1, band*0.8)
		return -width / 2, width, band
	}
	beside = min(band*0.7/float64(bars), 40)
	width = beside * 0.92
	if bars == 1 {
		width = beside
	}
	if stacked {
		beside = 0
	}
	return -(float64(bars)*max(beside, width) - (max(beside, width) - width)) / 2, width, beside
}

// parts calls a function for each stretch of places that have a value, from the first to the last one.
func parts(values []float64, use func(first, last int)) {
	first := -1
	for i := range values {
		if math.IsNaN(values[i]) {
			if first >= 0 {
				use(first, i-1)
			}
			first = -1
		} else if first < 0 {
			first = i
		}
	}
	if first >= 0 {
		use(first, len(values)-1)
	}
}

func (d *drawing) path(values []float64, first, last int, right bool) []point {
	points := make([]point, 0, last-first+1)
	for i := first; i <= last; i++ {
		points = append(points, point{d.x(i), d.y(values[i], right)})
	}
	return points
}

func (d *drawing) drawAreas() {
	for i, s := range d.Series {
		if s.Form != Area {
			continue
		}
		begin, end := d.ends(i)
		share := 0.12
		if s.Stacks {
			share = 0.45
		}
		parts(end, func(first, last int) {
			above, below := within(d.path(end, first, last, s.Right), d.clip), within(d.path(begin, first, last, s.Right), d.clip)
			slices.Reverse(below)
			d.polygons(faded(s.Color, share), append(above, below...))
		})
	}
}

var goingOn = []float64{6, 4}

func (d *drawing) drawLines() {
	hasLeft := slices.ContainsFunc(d.Series, func(s Series) bool { return !s.Right && s.Form != Bar })
	number := -1
	for i, s := range d.Series {
		if s.Form == Bar {
			continue
		}
		number++
		_, end := d.ends(i)
		color, dashes := colorOf(s.Color), []float64(nil)
		if s.Right && hasLeft {
			dashes = dotted
		}
		draw := func(first, last int, dashes []float64) {
			if last > first {
				d.line(color, 2, d.path(end, first, last, s.Right), dashes...)
			}
		}
		parts(end, func(first, last int) {
			if first == last { // No line reaches it.
				d.polygons(color, circle(point{d.x(first), d.y(end[first], s.Right)}, 4))
				return
			}
			if now := d.GoingOn; now < first || now > last {
				draw(first, last, dashes)
			} else {
				draw(first, now-1, dashes)
				draw(max(now-1, first), min(now+1, last), goingOn)
				draw(now+1, last, dashes)
			}
		})
		if len(d.Series) > 1 {
			d.drawMarks(s, end, number)
		}
	}
}

// drawMarks puts a shape on a line at some places, so that lines can be told apart without seeing colours.
func (d *drawing) drawMarks(s Series, end []float64, number int) {
	const most = 6
	step, first := 1, 0
	if len(end) > 16 {
		step = len(end) / most
		first = (step * (number%4 + 1) / 5) // Not above those of the others.
	}
	for i := first; i < len(end); i += step {
		if at := (point{d.x(i), d.y(end[i], s.Right)}); !math.IsNaN(end[i]) && at.y >= d.plot.top-4 && at.y <= d.plot.bottom+4 {
			d.mark(s.Color, at)
		}
	}
}

// mark draws the shape of a colour.
func (c *canvas) mark(number int, at point) {
	c.polygons(ground, symbol(number, at, 6.2))
	c.polygons(colorOf(number), symbol(number, at, 4.6))
}

func symbol(number int, at point, size float64) []point {
	turned := func(points int, first float64, sizes ...float64) []point {
		shape := make([]point, points)
		for i := range shape {
			sin, cos := math.Sincos(first + 2*math.Pi*float64(i)/float64(points))
			radius := size * sizes[i%len(sizes)]
			shape[i] = point{at.x + radius*cos, at.y + radius*sin}
		}
		return shape
	}
	const up = -math.Pi / 2
	switch slot(number) {
	case 2:
		return turned(4, up/2, 1.2) // a square
	case 3:
		return turned(3, up, 1.3) // a triangle
	case 4:
		return turned(4, up, 1.2) // a diamond
	case 5:
		return turned(3, -up, 1.3) // a triangle upside down
	case 6:
		return turned(10, up, 1.45, 0.6) // a star
	case 7:
		return turned(8, up/2, 1.4, 0.55) // a cross
	case 8:
		return turned(6, up, 1.15) // six corners
	case Other:
		half := size * 0.5
		return corners(box{at.x - size*1.2, at.y - half, at.x + size*1.2, at.y + half}) // a dash
	}
	return circle(at, size)
}

func (d *drawing) drawGoals() {
	for i, g := range d.Goals {
		if g.Constant {
			y := d.y(g.Values[0], g.Right)
			d.line(ink, 1.5, []point{{d.plot.left, y}, {d.plot.right, y}}, 6, 4)
		} else {
			parts(g.Values, func(first, last int) { d.line(ink, 1.5, d.steps(g, first, last), 6, 4) })
		}
		// The next name is at the other end, and the one after that on the other side of its line.
		place := slices.IndexFunc(g.Values, func(v float64) bool { return !math.IsNaN(v) })
		if place < 0 {
			continue
		}
		at, where := point{d.plot.left + 4, 0}, rightOf
		if i%2 == 1 {
			for j, v := range g.Values {
				if !math.IsNaN(v) {
					place = j
				}
			}
			at.x, where = d.plot.right-4, leftOf
		}
		at.y = d.y(g.Values[place], g.Right)
		name, ok := d.withNumber(g.Name, g.Number, d.plot.width()*0.45)
		if !ok { // A long unit. The names can then meet, but a chart without its picture is worse.
			name, ok = d.withNumber(g.Name, g.Number, d.plot.width()-8)
		}
		if !ok {
			d.err = ErrRoom
			return
		}
		width := d.width(name)
		left := at.x
		if where == leftOf {
			left -= width
		}
		shifts := []float64{-5, 5 + ascent, -5 - lineHeight, 5 + ascent + lineHeight, -5 - 2*lineHeight, 5 + ascent + 2*lineHeight}
		for n, shift := range shifts {
			// Without room anywhere, a name that covers something is better than a line that nobody can explain.
			if n == 0 && !slices.ContainsFunc(shifts, func(shift float64) bool { return d.isFree(nameBox(left, width, at.y+shift)) }) {
				d.outlined(d.pen, ink, name, point{at.x, min(max(at.y+shift, d.plot.top+ascent), d.plot.bottom-4)}, where)
				break
			}
			b := nameBox(left, width, at.y+shift)
			if d.isFree(b) {
				d.taken = append(d.taken, b)
				d.outlined(d.pen, ink, name, point{at.x, at.y + shift}, where)
				break
			}
		}
	}
}

// nameBox is the room of a name that stands on a line at this height.
func nameBox(left, width, y float64) box {
	return box{left - 2, y - ascent - 1, left + width + 2, y + 3}
}

// steps goes to the middle between two places, because a goal holds for the whole of each.
func (d *drawing) steps(g Goal, first, last int) []point {
	var points []point
	for i := first; i <= last; i++ {
		x, y := d.x(i), d.y(g.Values[i], g.Right)
		from, to := x-14, x+14
		if i > first {
			from = (d.x(i-1) + x) / 2
		} else if len(g.Values) > 1 && first != last {
			from = x - min(14, (d.x(i+1)-x)/2)
		}
		if i < last {
			to = (d.x(i+1) + x) / 2
		} else if len(g.Values) > 1 && first != last {
			to = x + min(14, (x-d.x(i-1))/2)
		}
		points = append(points, point{from, y}, point{to, y})
	}
	return points
}

func (d *drawing) isFree(b box) bool {
	return b.top >= d.plot.top-20 && b.bottom <= d.plot.bottom && b.left >= 0 && b.right <= Width && !slices.ContainsFunc(d.taken, b.meets)
}

// drawLabels writes values beside their marks, as long as none covers another.
func (d *drawing) drawLabels() {
	var bars []int
	for i, s := range d.Series {
		if s.Form == Bar {
			bars = append(bars, i)
		}
	}
	for i, s := range d.Series {
		if s.Labels == nil {
			continue
		}
		begin, end := d.ends(i)
		shift, width := 0.0, 0.0
		if n := slices.Index(bars, i); n >= 0 {
			left, wide, beside := d.barPlaces(len(bars), s.Stacks || s.From != nil)
			shift, width = left+float64(n)*beside+wide/2, wide
		}
		for place, label := range s.Labels {
			if label == "" || math.IsNaN(end[place]) {
				continue
			}
			size := d.width(label)
			at := point{d.x(place) + shift, d.y(end[place], s.Right) - 6}
			if s.From != nil { // Always above the bar, where the next one never is.
				if size > d.plot.width()/float64(d.Across.places())-2 {
					continue
				}
				at.y = d.y(max(begin[place], end[place]), s.Right) - 5
			} else if s.Form == Bar && s.Stacks {
				from, to := d.y(begin[place], s.Right), d.y(end[place], s.Right)
				if at.y = (from+to)/2 + ascent/2; math.Abs(from-to) < ascent+6 || size > width-4 {
					continue // It does not fit into its part.
				}
			} else if s.Form == Bar && end[place] < 0 {
				at.y += 6 + ascent + 5
			}
			at.x = min(max(at.x, size/2+2), Width-size/2-2)
			if b := (box{at.x - size/2 - 2, at.y - ascent - 1, at.x + size/2 + 2, at.y + 2}); d.isFree(b) {
				d.taken = append(d.taken, b)
				d.outlined(d.pen, ink, label, at, centered)
			}
		}
	}
}

func faded(number int, share float64) image.Image {
	c := rgb(palette[slot(number)])
	part := func(value uint8) uint8 { return uint8(math.Round(float64(value) * share)) }
	c.R, c.G, c.B, c.A = part(c.R), part(c.G), part(c.B), part(c.A)
	return image.NewUniform(c)
}
