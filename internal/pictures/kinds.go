package pictures

import (
	"context"
	"image"
	"math"
	"slices"
	"strconv"
)

// These keep the pictures of lists small.
const (
	MaxSteps = 25
	MaxBoxes = 40
)

// Funnel shows how many are left after each step. The steps have an order that means something, so they lie below each other in it.
type Funnel struct {
	Color int
	Steps []Step
}

// Step is one of a funnel.
type Step struct {
	Name string
	// Size is from 0 to 1, of the largest step.
	Size float64
	Text string
	// Shares say how many these are of others. It can be empty.
	Shares string
}

// Draw draws it. See Chart.Draw.
func (f Funnel) Draw(ctx context.Context) (*Picture, error) {
	const high = 46.0
	p, err := newPen()
	if err != nil {
		return nil, err
	}
	names, room, values := make([]string, len(f.Steps)), 0.0, 0.0
	for i, step := range f.Steps {
		names[i], values = step.Name, max(values, p.width(step.Text))
	}
	if values > widestValue {
		return nil, ErrRoom
	}
	names = p.shorten(names, Width*0.32)
	for _, name := range names {
		room = max(room, p.width(name))
	}
	height := 2*margin + float64(len(f.Steps))*high
	c := newCanvas(ctx, Width, height)
	left, right := margin+room+14, Width-margin-values-14
	for i, step := range f.Steps {
		top := margin + float64(i)*high
		c.text(p, ink, names[i], point{margin, top + 9 + ascent/2}, rightOf)
		c.text(p, ink, step.Text, point{Width - margin, top + 9 + ascent/2}, leftOf)
		if step.Size > 0 {
			half, middle := max((right-left)*step.Size/2, 0.75), (left+right)/2
			c.rect(colorOf(f.Color), box{middle - half, top, middle + half, top + 18})
		}
		c.text(p, muted, step.Shares, point{(left + right) / 2, top + 20 + ascent + 2}, centered)
	}
	return c.finish(height, false)
}

// Gauge is one number between two others. Its places are from 0 to 1.
type Gauge struct {
	Color int
	Text  string
	// At is where the number is, or NaN without one.
	At        float64
	Low, High string
	Ranges    []Part
	// Current is the range that has the number, or -1.
	Current int
	// Goal is where its goal is, or NaN.
	Goal                 float64
	GoalName, GoalNumber string
	Title                string
}

// Part is a range of a gauge.
type Part struct {
	From, To float64
	// Name can be empty. Numbers are never cut.
	Name, Numbers string
	Color         string // of a rule for cells
}

// ruleColors are those of the light theme for what has a meaning.
var ruleColors = map[string]uint32{"red": 0xa92318, "orange": 0xa04400, "green": 0x1d6b38, "blue": 0x3671d5, "gray": 0x625e56}

var track = solid(0xf0eee8)

// Draw draws a half circle, with a list beside it. See Chart.Draw.
func (g Gauge) Draw(ctx context.Context) (*Picture, error) {
	const inner, outer = 72.0, 98.0
	p, err := newPen()
	if err != nil {
		return nil, err
	}
	big := p.sized(26)
	for big.width(g.Text) > 2*inner-16 && big.em >= p.em {
		big = p.sized(float64(big.em)/64/scale - 1)
	}
	// A number with very many digits stands in the list, where it has more room.
	inside, beside := g.Text, ""
	if big.em < p.em {
		inside, beside = "", g.Text
	}
	if max(p.width(g.Low), p.width(g.High)) > 110 {
		return nil, ErrRoom
	}
	lines := 0.0
	for _, there := range []bool{g.Title != "", beside != "", g.GoalNumber != ""} {
		if there {
			lines++
		}
	}
	list := (lines + float64(len(g.Ranges))) * rowHeight
	height := 2*margin + max(outer+20+lineHeight, list)
	c := newCanvas(ctx, Width, height)
	middle := point{margin + 122, height/2 + (outer+20)/2 - lineHeight/2 + 10}
	ring := func(ink image.Image, from, to, inner, outer float64) {
		if to > from {
			c.polygons(ink, arc(middle, inner, outer, -0.5+from/2, -0.5+to/2))
		}
	}
	colorOfRange := func(i int) image.Image { return patterned(ruleColors[g.Ranges[i].Color], (i%colorsWithPattern)+1) }
	ring(track, 0, 1, inner, outer)
	if !math.IsNaN(g.At) {
		// The whole colour, because a pattern would look like one of the ranges.
		full := colorOf(g.Color)
		if g.Current >= 0 {
			full = solid(ruleColors[g.Ranges[g.Current].Color])
		}
		ring(full, 0, g.At, inner, outer)
	}
	for i, r := range g.Ranges {
		from, to := r.From, r.To
		if i > 0 { // A gap shows where one ends.
			from += 0.005
		}
		wide := 7.0
		if i == g.Current {
			wide = 13
		}
		ring(colorOfRange(i), from, max(to, from+0.004), outer+3, outer+3+wide)
	}
	if !math.IsNaN(g.Goal) {
		sin, cos := math.Sincos(math.Pi * (1 - g.Goal))
		c.polygons(ink, quad(point{middle.x + (inner-7)*cos, middle.y - (inner-7)*sin}, point{middle.x + (outer+17)*cos, middle.y - (outer+17)*sin}, 3))
	}
	c.text(big, ink, inside, point{middle.x, middle.y - 6}, centered)
	c.text(p, muted, g.Low, point{middle.x - (inner+outer)/2, middle.y + 6 + ascent}, centered)
	c.text(p, muted, g.High, point{middle.x + (inner+outer)/2, middle.y + 6 + ascent}, centered)

	left := middle.x + outer + 44
	right := Width - margin
	y := (height-list)/2 + rowHeight/2
	line := func(ink image.Image, text string) {
		if text != "" {
			c.text(p, ink, p.fit(text, right-left), point{left, y + ascent/2}, rightOf)
			y += rowHeight
		}
	}
	if p.width(beside) > right-left {
		return nil, ErrRoom
	}
	line(ink, g.Title)
	line(ink, beside)
	for i, r := range g.Ranges {
		c.rect(colorOfRange(i), box{left, y - 7, left + 16, y + 7})
		words := muted
		if i == g.Current { // An arrow, so that nobody has to compare colours.
			c.polygons(ink, []point{{left - 12, y - 5}, {left - 4, y}, {left - 12, y + 5}})
			words = ink
		}
		text, ok := p.withNumber(r.Name, r.Numbers, right-left-sample)
		if !ok {
			return nil, ErrRoom
		}
		c.text(p, words, text, point{left + sample, y + ascent/2}, rightOf)
		y += rowHeight
	}
	if g.GoalNumber != "" {
		c.rect(ink, box{left + 6.5, y - 8, left + 9.5, y + 8})
		text, ok := p.withNumber(g.GoalName, g.GoalNumber, right-left-sample)
		if !ok {
			return nil, ErrRoom
		}
		c.text(p, ink, text, point{left + sample, y + ascent/2}, rightOf)
	}
	return c.finish(height, false)
}

// colorsWithPattern is how many patterns there are.
const colorsWithPattern = 8

// Boxes show how numbers spread. All places are from 0 to 1.
type Boxes struct {
	Rows  []Box
	Ticks []Tick
}

// Box is one group: its whiskers go from Low to High, and half of the numbers are from First to Third.
type Box struct {
	Name                           string
	Low, First, Median, Third, End float64
	Outliers                       []float64
	Text                           string // of the median
}

// Draw draws them below each other. See Chart.Draw.
func (b Boxes) Draw(ctx context.Context) (*Picture, error) {
	const heading = "Median"
	p, err := newPen()
	if err != nil {
		return nil, err
	}
	names, room, values := make([]string, len(b.Rows)), 0.0, p.width(heading)
	for i, row := range b.Rows {
		names[i], values = row.Name, max(values, p.width(row.Text))
	}
	if values > widestValue {
		return nil, ErrRoom
	}
	names = p.shorten(names, Width*0.3)
	for _, name := range names {
		room = max(room, p.width(name))
	}
	top := margin + lineHeight
	bottom := top + float64(len(b.Rows))*rowHeight
	height := bottom + 6 + lineHeight + margin
	c := newCanvas(ctx, Width, height)
	left, right := margin+room+16, Width-margin-values-20
	x := func(at float64) float64 { return left + at*(right-left) }
	c.text(p, muted, heading, point{Width - margin, margin + ascent}, leftOf)
	end := math.Inf(-1)
	for _, tick := range b.Ticks {
		at, half := x(tick.At), p.width(tick.Text)/2
		c.rect(grid, box{at - 0.5, top, at + 0.5, bottom})
		if at-half > end+10 {
			c.text(p, muted, tick.Text, point{at, bottom + 8 + ascent}, centered)
			end = at + half
		}
	}
	fill := pale(1, 0.35)
	for i, row := range b.Rows {
		y := top + (float64(i)+0.5)*rowHeight
		c.text(p, ink, names[i], point{margin, y + ascent/2}, rightOf)
		for _, whisker := range [][2]float64{{row.Low, row.First}, {row.Third, row.End}} {
			c.rect(colorOf(1), box{x(whisker[0]), y - 0.75, x(whisker[1]), y + 0.75})
		}
		for _, at := range []float64{row.Low, row.End} {
			c.rect(colorOf(1), box{x(at) - 0.75, y - 5, x(at) + 0.75, y + 5})
		}
		c.rect(colorOf(1), box{x(row.First) - 0.75, y - 8, x(row.Third) + 0.75, y + 8})
		c.rect(fill, box{x(row.First) + 0.75, y - 6.5, x(row.Third) - 0.75, y + 6.5})
		c.rect(ink, box{x(row.Median) - 1.5, y - 8, x(row.Median) + 1.5, y + 8})
		for _, at := range row.Outliers {
			c.polygons(colorOf(1), circle(point{x(at), y}, 3))
			c.polygons(ground, circle(point{x(at), y}, 1.7))
		}
		c.text(p, ink, row.Text, point{Width - margin, y + ascent/2}, leftOf)
	}
	return c.finish(height, false)
}

// Regions is a map with countries that have a shade.
type Regions struct {
	// Land are the outlines of all countries, which are drawn below the others.
	Land []Ring
	// Areas are drawn one after the other.
	Areas []Region
	// Shades explain the colours, from the lowest to the highest.
	Shades []Shade
	// Named are the most important ones, with their number. The map has their place in this list.
	Named []Named
}

// Ring goes around an area.
type Ring []Position

// Position is a place on the Earth, in degrees.
type Position struct{ Latitude, Longitude float64 }

// Region is a country.
type Region struct {
	Rings []Ring // with holes
	Shade int    // from 1 to 5, or 0 without a number
	// Main are the corners of what has to be on the map.
	Main []Position
	// Dot is whether the country is too small to be seen without one.
	Dot bool
	// Middle is where a dot and a number are.
	Middle Position
}

// Shade is a colour with what it stands for.
type Shade struct {
	Shade int
	Text  string
}

// Named is a country in the list below the map.
type Named struct {
	Middle Position
	Name   string
	Text   string
}

// Those of --chart-step-1 to 5. In grey they get darker with the number, too. The first one is that of the stripes without a number.
var steps = [...]uint32{0x827d72, 0xa3c0ef, 0x6f9be5, 0x3671d5, 0x2453a3, 0x143468}

var (
	land   = solid(0xefede6)
	border = solid(0xc4bfb2)
)

// shadeOf has stripes for a country without a number. A grey as in the app would look like the shade in the middle to people who see no colours.
func shadeOf(shade int) image.Image {
	if shade == 0 {
		return &texture{dark: rgb(0xffffff), light: rgb(steps[0]), number: 4}
	}
	return solid(steps[shade])
}

// project is the projection of maps in the web, in which the whole world is from 0 to 1.
func project(at Position) point {
	sin := math.Sin(min(max(at.Latitude, -85.0511287798), 85.0511287798) * math.Pi / 180)
	return point{(at.Longitude + 180) / 360, 0.5 - math.Log((1+sin)/(1-sin))/(4*math.Pi)}
}

// Draw draws a map that shows all regions. See Chart.Draw.
func (r Regions) Draw(ctx context.Context) (*Picture, error) {
	const margins, least, most = 16.0, 180.0, 340.0
	p, err := newPen()
	if err != nil {
		return nil, err
	}
	bounds := box{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, region := range r.Areas {
		for _, corner := range region.Main {
			at := project(corner)
			bounds = box{min(bounds.left, at.x), min(bounds.top, at.y), max(bounds.right, at.x), max(bounds.bottom, at.y)}
		}
	}
	size := min((Width-2*margin-2*margins)/bounds.width(), (most-2*margins)/bounds.height(), 256*(1<<19))
	high := min(max(bounds.height()*size+2*margins, least), most)

	// The shades, in lines.
	type item struct {
		shade      Shade
		left, line float64
	}
	var items []item
	left, line := margin, 0.0
	for _, s := range r.Shades {
		width := sample + p.width(s.Text)
		if left > margin && left+width > Width-margin {
			left, line = margin, line+1
		}
		if width > Width-2*margin {
			return nil, ErrRoom
		}
		items = append(items, item{s, left, line})
		left += width + entryRoom
	}
	frame := box{margin, margin + (line+1)*lineHeight + 6, Width - margin, 0}
	frame.bottom = frame.top + high
	rows := (len(r.Named) + 1) / 2
	height := frame.bottom + 10 + float64(rows)*lineHeight + margin
	c := newCanvas(ctx, Width, height)
	for _, i := range items {
		y := margin + (i.line+0.5)*lineHeight
		if i.shade.Shade == 0 { // White stripes need an edge.
			c.rect(solid(steps[0]), box{i.left - 1, y - 8, i.left + 17, y + 8})
		}
		c.rect(shadeOf(i.shade.Shade), box{i.left, y - 7, i.left + 16, y + 7})
		c.text(p, ink, i.shade.Text, point{i.left + sample, y + ascent/2}, rightOf)
	}

	center := point{(bounds.left + bounds.right) / 2, (bounds.top + bounds.bottom) / 2}
	place := func(at Position) point {
		projected := project(at)
		return point{(projected.x-center.x)*size + (frame.left+frame.right)/2, (projected.y-center.y)*size + (frame.top+frame.bottom)/2}
	}
	outline := func(ring Ring) []point {
		points := make([]point, len(ring))
		inside := box{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
		for i, at := range ring {
			points[i] = place(at)
			inside = box{min(inside.left, points[i].x), min(inside.top, points[i].y), max(inside.right, points[i].x), max(inside.bottom, points[i].y)}
		}
		if !inside.meets(frame) {
			return nil
		}
		// What is far outside would only cost memory.
		return clipped(points, box{frame.left - 5, frame.top - 5, frame.right + 5, frame.bottom + 5})
	}
	edge := func(ink image.Image, points []point, width float64) {
		if len(points) > 1 {
			c.line(ink, width, append(slices.Clone(points), points[0]))
		}
	}
	c.clip = frame
	for _, ring := range r.Land {
		if points := outline(ring); points != nil {
			c.polygons(land, points)
			edge(border, points, 0.75)
		}
	}
	for _, region := range r.Areas {
		var rings [][]point
		for _, ring := range region.Rings {
			if points := outline(ring); points != nil {
				rings = append(rings, points)
			}
		}
		if len(rings) > 0 { // A hole goes around the other way, so it stays empty.
			c.polygons(shadeOf(region.Shade), rings...)
		}
		around := ground
		if region.Shade == 0 {
			around = solid(steps[0])
		}
		for _, points := range rings {
			edge(around, points, 0.75)
		}
		if region.Dot {
			c.polygons(around, circle(place(region.Middle), 5))
			c.polygons(shadeOf(region.Shade), circle(place(region.Middle), 4))
		}
	}
	edge(border, corners(box{frame.left + 0.5, frame.top + 0.5, frame.right - 0.5, frame.bottom - 0.5}), 1)

	var taken []box
	for i, n := range r.Named {
		c.number(p, i+1, place(n.Middle), frame, &taken)
	}
	column := (Width - 2*margin - 20) / 2.0
	for i, n := range r.Named {
		left, y := margin+float64(i/rows)*(column+20), frame.bottom+10+(float64(i%rows)+0.5)*lineHeight
		text := strconv.Itoa(i+1) + "  "
		value := p.width(n.Text)
		if value > column*0.6 {
			return nil, ErrRoom
		}
		c.text(p, ink, text+p.fit(n.Name, column-value-p.width(text)-10), point{left, y + ascent/2}, rightOf)
		c.text(p, ink, n.Text, point{left + column, y + ascent/2}, leftOf)
	}
	return c.finish(height, false)
}

// number writes the place in the list on the map, beside the country if there is no room on it. Without any, only the list has it.
func (c *canvas) number(p *pen, number int, at point, frame box, taken *[]box) {
	const radius = 9.0
	if at.x < frame.left || at.x > frame.right || at.y < frame.top || at.y > frame.bottom {
		return
	}
	for _, distance := range []float64{0, 20, 32, 46, 60} {
		for turn := range 12 {
			sin, cos := math.Sincos(2 * math.Pi * float64(turn) / 12)
			middle := point{at.x + distance*cos, at.y + distance*sin}
			b := box{middle.x - radius - 1, middle.y - radius - 1, middle.x + radius + 1, middle.y + radius + 1}
			if b.left < frame.left || b.right > frame.right || b.top < frame.top || b.bottom > frame.bottom || slices.ContainsFunc(*taken, b.meets) {
				if distance == 0 {
					break
				}
				continue
			}
			*taken = append(*taken, b)
			if distance > 0 {
				c.line(ink, 1, []point{at, middle})
				c.polygons(ink, circle(at, 2))
			}
			c.polygons(ink, circle(middle, radius))
			c.polygons(ground, circle(middle, radius-1))
			c.text(p.sized(12), ink, strconv.Itoa(number), point{middle.x, middle.y + 4.3}, centered)
			return
		}
	}
}

// clipped cuts an area at the four sides of a box, as Sutherland and Hodgman do it.
func clipped(points []point, b box) []point {
	for _, side := range []struct {
		inside func(point) bool
		cross  func(from, to point) point
	}{
		{func(p point) bool { return p.x >= b.left }, func(from, to point) point { return between(from, to, (b.left-from.x)/(to.x-from.x)) }},
		{func(p point) bool { return p.x <= b.right }, func(from, to point) point { return between(from, to, (b.right-from.x)/(to.x-from.x)) }},
		{func(p point) bool { return p.y >= b.top }, func(from, to point) point { return between(from, to, (b.top-from.y)/(to.y-from.y)) }},
		{func(p point) bool { return p.y <= b.bottom }, func(from, to point) point { return between(from, to, (b.bottom-from.y)/(to.y-from.y)) }},
	} {
		var kept []point
		for i, to := range points {
			from := points[(i+len(points)-1)%len(points)]
			if side.inside(from) != side.inside(to) {
				kept = append(kept, side.cross(from, to))
			}
			if side.inside(to) {
				kept = append(kept, to)
			}
		}
		points = kept
	}
	return points
}
