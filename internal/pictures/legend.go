package pictures

import "slices"

// entry is a series in the legend, and where it begins.
type entry struct {
	series int
	name   string
	left   float64
}

var dotted = []float64{2, 4}

const (
	sample    = 26.0 // the width of a mark and the room after it
	entryRoom = 18.0
)

// legend puts the names of the series into lines. A single one is named by the title above the picture.
func (d *drawing) legend() [][]entry {
	if len(d.Series) < 2 || d.HideLegend {
		return nil
	}
	lines := [][]entry{nil}
	left := margin
	for i, s := range d.Series {
		detail := ""
		if s.Right {
			detail = " (right axis)"
		}
		name := d.fit(s.Name, 220) + detail
		width := sample + d.width(name)
		if left > margin && left+width > Width-margin {
			lines, left = append(lines, nil), margin
		}
		last := len(lines) - 1
		lines[last] = append(lines[last], entry{i, name, left})
		left += width + entryRoom
	}
	return lines
}

func (d *drawing) drawLegend(lines [][]entry) {
	hasLeft := slices.ContainsFunc(d.Series, func(s Series) bool { return !s.Right && s.Form != Bar })
	for n, line := range lines {
		middle := margin + (float64(n)+0.5)*lineHeight
		for _, e := range line {
			s := d.Series[e.series]
			if s.Form == Bar {
				d.rect(s.fill(), box{e.left + 2, middle - 7, e.left + 18, middle + 7})
			} else {
				dashes := []float64(nil)
				if s.Right && hasLeft {
					dashes = dotted
				}
				d.line(colorOf(s.Color), 2, []point{{e.left, middle}, {e.left + 20, middle}}, dashes...)
				d.mark(s.Color, point{e.left + 10, middle})
			}
			d.text(d.pen, ink, e.name, point{e.left + sample, middle + ascent/2}, rightOf)
		}
	}
}
