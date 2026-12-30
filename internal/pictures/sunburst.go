package pictures

import (
	"context"
	"image"
	"math"
)

// Sunburst has its parts as rings around each other: those of a part are outside of it, over the same angle.
type Sunburst struct {
	// Total is written in the middle.
	Total    string
	Portions []Portion
	// Shares are the parts of the whole in words, one for each portion of the first ring.
	Shares []string
}

// depth is how many rings there are.
func depth(portions []Portion) int {
	most := 0
	for _, portion := range portions {
		most = max(most, 1+depth(portion.Parts))
	}
	return most
}

// endsOf divides an angle by the sizes of portions, and returns where each of them ends.
func endsOf(portions []Portion, from, to float64) []float64 {
	total, sum := 0.0, 0.0
	for _, portion := range portions {
		total += portion.Size
	}
	ends := make([]float64, len(portions))
	for i, portion := range portions {
		sum += portion.Size
		if ends[i] = to; i < len(portions)-1 && total > 0 {
			ends[i] = from + (to-from)*(sum/total)
		}
	}
	return ends
}

// Draw draws the rings, with a list of the first one beside them. The first ring and the list have patterns, so that nobody has to compare
// colours. Its names are only in the list, because they could not be read on a pattern. See Chart.Draw.
func (s Sunburst) Draw(ctx context.Context) (*Picture, error) {
	const outer = 145.0
	p, err := newPen()
	if err != nil {
		return nil, err
	}
	names, shares, values := make([]string, len(s.Portions)), 0.0, 0.0
	for i, portion := range s.Portions {
		names[i] = portion.Name
		shares, values = max(shares, p.width(s.Shares[i])), max(values, p.width(portion.Text))
	}
	left, right := margin+2*outer+20, Width-margin
	if room := right - left - sample; values > widestValue || values+shares+28+40 > room {
		return nil, ErrRoom
	}
	names = p.shorten(names, right-shares-14-values-14-left-sample)
	list := float64(len(s.Portions)+1) * rowHeight
	height := 2*margin + max(2*outer, list)
	c := newCanvas(ctx, Width, height)
	middle := point{margin + outer, height / 2}
	hole := outer * 0.3
	thickness := (outer - hole) / float64(max(depth(s.Portions), 1))
	leftOut := false

	var add func(portions []Portion, level int, from, to float64)
	add = func(portions []Portion, level int, from, to float64) {
		inner, ends := hole+float64(level)*thickness, endsOf(portions, from, to)
		for i, portion := range portions {
			end := ends[i]
			fill, words := tint(portion.Color, level)
			if level == 0 {
				fill = textured(portion.Color)
			}
			c.ring(fill, middle, inner, inner+thickness, from, end)
			if !p.knows(portion.Name) {
				c.err = ErrLetters
			}
			if level > 0 {
				if at, ok := placeInRing(p.width(portion.Name), inner, inner+thickness, from, end); ok {
					c.text(p, words, portion.Name, point{middle.x + at.x, middle.y + at.y + ascent/2}, centered)
				} else {
					leftOut = true
				}
			}
			add(portion.Parts, level+1, from, end)
			from = end
		}
	}
	add(s.Portions, 0, 0, 1)

	y := (height-list)/2 + rowHeight/2
	row := func(name, value, share string) {
		c.text(p, ink, name, point{left + sample, y + ascent/2}, rightOf)
		c.text(p, muted, value, point{right - shares - 14, y + ascent/2}, leftOf)
		c.text(p, ink, share, point{right, y + ascent/2}, leftOf)
		y += rowHeight
	}
	for i, portion := range s.Portions {
		c.rect(textured(portion.Color), box{left, y - 7, left + 16, y + 7})
		row(names[i], portion.Text, s.Shares[i])
	}
	for size := 18.0; size >= 12; size -= 3 {
		if big := p.sized(size); big.width(s.Total) <= 2*hole-10 {
			c.text(big, ink, s.Total, point{middle.x, middle.y + ascent/2*size/letters}, centered)
			return c.finish(height, leftOut)
		}
	}
	if p.width(s.Total) > right-left-sample-p.width("Total")-14 {
		return nil, ErrRoom
	}
	row("Total", "", s.Total)
	return c.finish(height, leftOut)
}

// ring draws a part of a ring from the top on to the right, with a gap to its neighbours. from and to are shares of a turn.
func (c *canvas) ring(fill image.Image, middle point, inner, outer, from, to float64) {
	const gap = 2.0
	if to-from >= 1-1e-9 { // It has no neighbours at its sides.
		c.polygons(fill, arc(middle, inner+gap/2, outer-gap/2, from-0.25, to-0.25))
		return
	}
	// The gap is as wide outside as inside, so the angle that it takes differs.
	trim := func(radius float64) float64 { return gap / 2 / (2 * math.Pi * radius) }
	least, most := inner+gap/2, outer-gap/2
	if to-from <= 2*trim(most) {
		return
	}
	parts := max(int(math.Ceil((to-from)*180)), 1)
	points := make([]point, 0, 2*parts+2)
	add := func(radius float64, i int) {
		start, end := from+trim(radius), to-trim(radius)
		if start > end {
			start, end = (from+to)/2, (from+to)/2
		}
		at := onCircle(radius, start+(end-start)*float64(i)/float64(parts))
		points = append(points, point{middle.x + at.x, middle.y + at.y})
	}
	for i := 0; i <= parts; i++ {
		add(most, i)
	}
	for i := parts; i >= 0; i-- {
		add(least, i)
	}
	c.polygons(fill, points)
}

// onCircle is a point seen from the middle, with the angle as a share of a turn from the top on.
func onCircle(radius, share float64) point {
	sin, cos := math.Sincos(2 * math.Pi * (share - 0.25))
	return point{radius * cos, radius * sin}
}

// placeInRing returns where the middle of a level text is in a part of a ring, or false if it has no room.
func placeInRing(width, inner, outer, from, to float64) (point, bool) {
	center := (from + to) / 2
	at := onCircle((inner+outer)/2, center)
	for _, across := range []float64{-1, -0.5, 0, 0.5, 1} {
		for _, down := range []float64{-1, 1} {
			x, y := at.x+across*width/2, at.y+down*7
			radius := math.Hypot(x, y)
			distance := math.Atan2(y, x)/(2*math.Pi) + 0.25 - center
			distance -= math.Round(distance)
			if radius < inner+3 || radius > outer-3 || math.Abs(distance) > (to-from)/2-3/(2*math.Pi*radius) {
				return point{}, false
			}
		}
	}
	return at, true
}
