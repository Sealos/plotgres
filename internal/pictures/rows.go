package pictures

import (
	"context"
	"math"
)

// Row is a bar that lies, or a slice of a pie.
type Row struct {
	Name  string
	Color int
	// Value is NaN for none. Text is what is written for it.
	Value float64
	Text  string
}

// Lying are bars below each other, with their names before them and their values behind.
type Lying struct{ Rows []Row }

const rowHeight = 26.0

// Draw draws them. See Chart.Draw.
func (l Lying) Draw(ctx context.Context) (*Picture, error) {
	p, err := newPen()
	if err != nil {
		return nil, err
	}
	names, room, values, longest := make([]string, len(l.Rows)), 0.0, 0.0, 0.0
	for i, row := range l.Rows {
		names[i] = row.Name
		values = max(values, p.width(row.Text))
		if !math.IsNaN(row.Value) {
			longest = max(longest, row.Value)
		}
	}
	if values > widestValue {
		return nil, ErrRoom
	}
	names = p.shorten(names, Width*0.36)
	for _, name := range names {
		room = max(room, p.width(name))
	}
	height := 2*margin + float64(len(l.Rows))*rowHeight
	c := newCanvas(ctx, Width, height)
	left := margin + room + 10
	most := max(Width-margin-values-8-left, 40)
	for i, row := range l.Rows {
		middle := margin + (float64(i)+0.5)*rowHeight
		c.text(p, ink, names[i], point{margin, middle + ascent/2}, rightOf)
		end := left
		if !math.IsNaN(row.Value) && row.Value > 0 {
			end += max(row.Value/longest*most, 1)
			c.rect(colorOf(row.Color), box{left, middle - 8, end, middle + 8})
		}
		c.text(p, ink, row.Text, point{end + 6, middle + ascent/2}, rightOf)
	}
	c.rect(axis, box{left - 1, margin, left, height - margin})
	return c.finish(height, false)
}

// Pie has its slices in their order, from the top on to the right. Its values are not negative, and not all zero.
type Pie struct {
	Rows []Row
	// Shares are the parts of the whole in words, one for each slice.
	Shares []string
}

// Draw draws a ring, with a list beside it. See Chart.Draw.
func (pie Pie) Draw(ctx context.Context) (*Picture, error) {
	const outer, inner = 88.0, 54.0
	p, err := newPen()
	if err != nil {
		return nil, err
	}
	total, shares, values := 0.0, 0.0, 0.0
	for i, row := range pie.Rows {
		total += row.Value
		shares, values = max(shares, p.width(pie.Shares[i])), max(values, p.width(row.Text))
	}
	if values > widestValue {
		return nil, ErrRoom
	}
	list := float64(len(pie.Rows)) * rowHeight
	height := 2*margin + max(2*outer, list)
	c := newCanvas(ctx, Width, height)
	middle := point{margin + outer + 4, height / 2}
	from := -0.25
	for _, row := range pie.Rows {
		to := from + row.Value/total
		if row.Value > 0 {
			c.polygons(textured(row.Color), arc(middle, inner, outer, from, to))
		}
		from = to
	}
	from = -0.25
	for _, row := range pie.Rows { // The ground between two slices.
		if row.Value > 0 {
			sin, cos := math.Sincos(2 * math.Pi * from)
			if row.Value < total {
				c.polygons(ground, quad(point{middle.x + (inner-1)*cos, middle.y + (inner-1)*sin}, point{middle.x + (outer+1)*cos, middle.y + (outer+1)*sin}, 2))
			}
			from += row.Value / total
		}
	}
	left := middle.x + outer + 28
	right := Width - margin
	names := make([]string, len(pie.Rows))
	for i, row := range pie.Rows {
		names[i] = row.Name
	}
	names = p.shorten(names, max(right-shares-14-values-14-left-sample, 60))
	for i, row := range pie.Rows {
		y := (height-list)/2 + (float64(i)+0.5)*rowHeight
		c.rect(textured(row.Color), box{left, y - 7, left + 16, y + 7})
		c.text(p, ink, names[i], point{left + sample, y + ascent/2}, rightOf)
		c.text(p, muted, row.Text, point{right - shares - 14, y + ascent/2}, leftOf)
		c.text(p, ink, pie.Shares[i], point{right, y + ascent/2}, leftOf)
	}
	return c.finish(height, false)
}

// arc is a part of a ring. from and to are shares of a turn.
func arc(middle point, inner, outer, from, to float64) []point {
	parts := max(int(math.Ceil((to-from)*180)), 1)
	points := make([]point, 0, 2*parts+2)
	at := func(i int, radius float64) point {
		sin, cos := math.Sincos(2 * math.Pi * (from + (to-from)*float64(i)/float64(parts)))
		return point{middle.x + radius*cos, middle.y + radius*sin}
	}
	for i := 0; i <= parts; i++ {
		points = append(points, at(i, outer))
	}
	for i := parts; i >= 0; i-- {
		points = append(points, at(i, inner))
	}
	return points
}
