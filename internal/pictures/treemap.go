package pictures

import (
	"context"
	"image"
	"math"
	"strings"
)

// Portion is a part of a whole, which can have parts itself.
type Portion struct {
	Name  string
	Text  string
	Size  float64
	Color int
	Parts []Portion
}

// Treemap has its parts as rectangles, whose areas are their sizes. It has one level or two.
type Treemap struct{ Portions []Portion }

// onColors are black or white, whichever is easier to read on a colour of the palette: --chart-on-other, and --chart-on-1 to 8.
var onColors = [len(palette)]image.Image{solid(0), solid(0xffffff), solid(0), solid(0), solid(0xffffff), solid(0), solid(0xffffff), solid(0), solid(0xffffff)}

// tints are how much of its colour a part keeps on each level. web/src/charts/treeColors.ts has the same.
var tints = [...]float64{1, 0.45, 0.3, 0.18}

// tint returns the colour of a part, and that of a text on it.
func tint(color, level int) (fill, text image.Image) {
	if level == 0 {
		return colorOf(color), onColors[slot(color)]
	}
	return pale(color, tints[level]), ink
}

// squarify divides a box by these sizes, in their order, so that the parts are as square as possible (Bruls, Huizing and van Wijk,
// 2000). squarify in web/src/charts/treemapLayout.ts is the same, and squarifyCases.json has examples for the tests of both.
func squarify(sizes []float64, b box) []box {
	total := 0.0
	for _, size := range sizes {
		total += size
	}
	scaled := make([]float64, len(sizes))
	for i, size := range sizes {
		if total > 0 {
			scaled[i] = size * (b.width() * b.height() / total)
		}
	}
	boxes := make([]box, 0, len(sizes))
	left, top, width, height := b.left, b.top, b.width(), b.height()
	for start := 0; start < len(scaled); {
		side := min(width, height)
		// The furthest from a square of a strip with these areas.
		worst := func(sum, largest, smallest float64) float64 {
			return max(side*side*largest/(sum*sum), sum*sum/(side*side*smallest))
		}
		sum := scaled[start]
		largest, smallest, end := sum, sum, start+1
		for ; end < len(scaled); end++ {
			next := scaled[end]
			most, least := max(largest, next), min(smallest, next)
			if worst(sum+next, most, least) > worst(sum, largest, smallest)*(1+1e-9) { // Rounding decides nothing.
				break
			}
			sum, largest, smallest = sum+next, most, least
		}
		isTall := width >= height // The strip stands at the left, or lies at the top.
		depth := 0.0
		if side > 0 {
			depth = min(sum/side, max(width, height))
		}
		at := left
		if isTall {
			at = top
		}
		for _, area := range scaled[start:end] {
			length := 0.0
			if sum > 0 {
				length = side * area / sum
			}
			if isTall {
				boxes = append(boxes, box{left, at, left + depth, at + length})
			} else {
				boxes = append(boxes, box{at, top, at + length, top + depth})
			}
			at += length
		}
		if isTall {
			left, width = left+depth, width-depth
		} else {
			top, height = top+depth, height-depth
		}
		start = end
	}
	return boxes
}

const (
	areaGap     = 2.0
	areaHeading = 22.0
	areaLine    = 17.0
	areaPadding = 6.0
)

// divided leaves a gap between neighbours, and none at the edge. An area smaller than the gap still gets a pixel inside.
func divided(areas []Portion, b box, gap float64) []box {
	sizes := make([]float64, len(areas))
	for i, area := range areas {
		sizes[i] = area.Size
	}
	half := gap / 2
	boxes := squarify(sizes, box{b.left - half, b.top - half, b.right + half, b.bottom + half})
	for i, one := range boxes {
		x := max(min(math.Round(one.left+half), math.Floor(b.right)-1), b.left)
		y := max(min(math.Round(one.top+half), math.Floor(b.bottom)-1), b.top)
		boxes[i] = box{x, y, max(math.Round(one.right-half), x+1), max(math.Round(one.bottom-half), y+1)}
	}
	return boxes
}

// wrapped writes a name in lines that fit, or returns none: half of a name can be another one.
func (p *pen) wrapped(name string, width float64, most int) []string {
	var lines []string
	for _, word := range strings.Fields(plain(name)) {
		last := len(lines) - 1
		switch {
		case last >= 0 && p.width(lines[last]+" "+word) <= width:
			lines[last] += " " + word
		case p.width(word) <= width && len(lines) < most:
			lines = append(lines, word)
		default:
			return nil
		}
	}
	return lines
}

// Draw draws it. See Chart.Draw.
func (t Treemap) Draw(ctx context.Context) (*Picture, error) {
	const height = 340.0
	p, err := newPen()
	if err != nil {
		return nil, err
	}
	c := newCanvas(ctx, Width, height)
	leftOut := false
	leaf := func(area Portion, level int, b box) {
		fill, words := tint(area.Color, level)
		c.rect(fill, b)
		across, down := b.width()-2*areaPadding, b.height()-2*areaPadding
		if !p.knows(area.Name) || !p.knows(area.Text) {
			c.err = ErrLetters
		}
		lines := p.wrapped(area.Name, across, int(max(down, 0)/areaLine))
		leftOut = leftOut || len(lines) == 0
		if len(lines) > 0 && float64(len(lines)+1)*areaLine <= down && p.width(area.Text) <= across {
			lines = append(lines, area.Text)
		}
		for i, line := range lines {
			c.text(p, words, line, point{b.left + areaPadding, b.top + areaPadding + ascent + 1 + float64(i)*areaLine}, rightOf)
		}
	}
	between := areaGap
	for _, area := range t.Portions {
		if len(area.Parts) > 0 {
			between = 2 * areaGap
		}
	}
	for i, b := range divided(t.Portions, box{margin, margin, Width - margin, height - margin}, between) {
		area := t.Portions[i]
		if len(area.Parts) == 0 {
			leaf(area, 0, b)
			continue
		}
		if b.height() >= 2*areaHeading && b.width() >= 40 {
			fill, words := tint(area.Color, 0)
			c.rect(fill, box{b.left, b.top, b.right, b.top + areaHeading})
			room, base := b.width()-2*areaPadding, b.top+areaHeading/2+ascent/2
			text := area.Name + "  " + area.Text
			if p.width(text) > room {
				text = p.fit(area.Name, room)
				leftOut = leftOut || p.width(area.Name) > room
			}
			c.text(p, words, text, point{b.left + areaPadding, base}, rightOf)
			b.top += areaHeading + areaGap
		} else {
			leftOut = true
		}
		for j, inner := range divided(area.Parts, b, areaGap) {
			leaf(area.Parts[j], 1, inner)
		}
	}
	return c.finish(height, leftOut)
}
