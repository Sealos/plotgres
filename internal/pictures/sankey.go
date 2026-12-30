package pictures

import (
	"context"
	"image"
	"image/color"
	"math"
)

// Sankey shows how much goes from where to where.
type Sankey struct {
	Nodes []Node
	Flows []Flow
}

// Node is a name with flows. Text is its number.
type Node struct {
	Name, Text string
	Color      int
}

// Draw draws it. See Chart.Draw. It returns ErrRoom if it has too many layers for the names between them.
func (s Sankey) Draw(ctx context.Context) (*Picture, error) {
	const (
		nodeWidth, gap, nodeRoom = 10.0, 18.0, 30.0
		lastStep, narrowestStep  = 1.5, 110.0 // As in web/src/charts/Sankey.tsx.
	)
	p, err := newPen()
	if err != nil {
		return nil, err
	}
	if len(s.Flows) == 0 {
		return nil, ErrRoom
	}
	layers := OrderFlows(len(s.Nodes), s.Flows)
	last, most, back := len(layers)-1, 0, 0
	for _, layer := range layers {
		most = max(most, len(layer))
	}
	for _, f := range s.Flows {
		if f.Back {
			back++
		}
	}
	side, lanes, below := margin, min(float64(back)*6, 60), 0.0
	if back > 0 {
		side, below = margin+20, lanes+12
	}
	room := Width - 2*side - nodeWidth
	step := room / (float64(last-1) + lastStep)
	if last < 1 || step < narrowestStep-10 {
		return nil, ErrRoom
	}
	inner := max(240, float64(most)*nodeRoom)
	nodes, flows := PlaceFlows(len(s.Nodes), s.Flows, layers, inner, gap)
	edgeOf := func(layer int) float64 {
		if layer == last {
			return side + room
		}
		return side + step*float64(layer)
	}

	height := inner + below + 2*margin
	c := newCanvas(ctx, Width, height)
	lane := 0
	for i, f := range s.Flows {
		placed := flows[i]
		start, end := edgeOf(nodes[f.From].Layer)+nodeWidth, edgeOf(nodes[f.To].Layer)
		thick := max(placed.Height, 1)
		a, b := margin+placed.FromTop, margin+placed.ToTop
		if !f.Back {
			c.paint(sheer(s.Nodes[f.From].Color, 0.36), func(add func(shape)) { add(ribbon(start, a, end, b, thick)) })
			continue
		}
		shift := 9 + float64(lane%4)*3
		bottom := margin + inner + 8 + lanes/float64(back)*(float64(lane)+0.5)
		lane++
		c.rect(sheer(s.Nodes[f.From].Color, 0.5), box{start, a, start + 5, a + thick})
		c.rect(sheer(s.Nodes[f.From].Color, 0.5), box{end - 5, b, end, b + thick})
		a, b = a+placed.Height/2, b+placed.Height/2
		c.line(colorOf(s.Nodes[f.From].Color), 1.5, []point{{start, a}, {start + shift, a}, {start + shift, bottom}, {end - shift, bottom}, {end - shift, b}, {end, b}}, 5, 4)
	}
	for i, node := range nodes {
		left := edgeOf(node.Layer)
		c.rect(colorOf(s.Nodes[i].Color), box{left, margin + node.Top, left + nodeWidth, margin + node.Top + max(node.Height, 1)})
	}
	for i, node := range nodes {
		width := step - nodeWidth - 12
		if node.Layer >= last-1 {
			width = (step*lastStep-nodeWidth)/2 - 8
		}
		at, where := point{edgeOf(node.Layer) + nodeWidth + 6, margin + node.Top + node.Height/2 + ascent/2}, rightOf
		if node.Layer == last {
			at.x, where = edgeOf(node.Layer)-6, leftOf
		}
		name, text := plain(s.Nodes[i].Name), plain(s.Nodes[i].Text)
		if p.width(text) > width {
			return nil, ErrRoom
		}
		if node.Height+gap >= 38 {
			c.outlined(p, ink, p.fit(name, width), point{at.x, at.y - 8.5}, where)
			c.outlined(p, muted, text, point{at.x, at.y + 8.5}, where)
			continue
		}
		line, ok := p.withNumber(name, text, width)
		if !ok {
			return nil, ErrRoom
		}
		c.outlined(p, ink, line, at, where)
	}
	return c.finish(height, false)
}

// ribbon is a band between two places that is as high at one end as at the other.
func ribbon(fromX, fromY, toX, toY, thick float64) shape {
	middle := (fromX + toX) / 2
	line := func(x, y float64) step { return step{points: [3]point{{x, y}}, count: 1} }
	return shape{
		{begins: true, points: [3]point{{fromX, fromY}}, count: 1},
		{points: [3]point{{middle, fromY}, {middle, toY}, {toX, toY}}, count: 3},
		line(toX, toY+thick),
		{points: [3]point{{middle, toY + thick}, {middle, fromY + thick}, {fromX, fromY + thick}}, count: 3},
	}
}

// sheer is a colour through which others can be seen.
func sheer(number int, share float64) image.Image {
	c := rgb(palette[slot(number)])
	return image.NewUniform(color.NRGBA{c.R, c.G, c.B, uint8(math.Round(share * 255))})
}
