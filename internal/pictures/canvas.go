package pictures

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"math"

	"golang.org/x/image/vector"
)

// scale is how many pixels of a picture are one of the page, so that it is sharp on good screens.
const scale = 2

type point struct{ x, y float64 }

// box is a part of the picture, from its upper left corner to the lower right one.
type box struct{ left, top, right, bottom float64 }

func (b box) width() float64  { return b.right - b.left }
func (b box) height() float64 { return b.bottom - b.top }

// meets reports whether two boxes have a part in common.
func (b box) meets(o box) bool {
	return b.left < o.right && o.left < b.right && b.top < o.bottom && o.top < b.bottom
}

// canvas draws shapes. Its unit is a pixel of the page. After an error, such as the end of its time, it does nothing.
type canvas struct {
	ctx   context.Context //nolint:containedctx // It lives as long as one drawing.
	image *image.RGBA
	fill  vector.Rasterizer
	// clip is where shapes are drawn. Text is never cut.
	clip box
	err  error
}

func newCanvas(ctx context.Context, width, height float64) *canvas {
	c := &canvas{ctx: ctx, image: image.NewRGBA(image.Rect(0, 0, int(width*scale), int(math.Ceil(height*scale)))), clip: box{0, 0, width, height}}
	draw.Draw(c.image, c.image.Bounds(), ground, image.Point{}, draw.Src)
	return c
}

func (c *canvas) encode() ([]byte, error) {
	if c.err != nil {
		return nil, c.err
	}
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, c.image); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// polygons fills shapes. They must all go around in the same direction, see quad: where two of them overlap, it is
// filled once.
func (c *canvas) polygons(ink image.Image, shapes ...[]point) {
	c.paint(ink, func(add func(shape)) {
		for _, s := range shapes {
			add(outline(s))
		}
	})
}

// shape is an outline of lines and curves.
type shape []step

// step goes to its last point. With one point, it is a line, and with two a quadratic curve. The first step of an outline begins it.
type step struct {
	begins bool
	points [3]point
	count  int
}

func outline(points []point) shape {
	s := make(shape, len(points))
	for i, p := range points {
		s[i] = step{begins: i == 0, points: [3]point{p}, count: 1}
	}
	return s
}

// paint fills what the function adds, all of it at once.
func (c *canvas) paint(ink image.Image, build func(add func(shape))) {
	if c.err == nil && c.ctx.Err() != nil {
		c.err = context.Cause(c.ctx)
	}
	if c.err != nil {
		return
	}
	var shapes []shape
	bounds := box{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	build(func(s shape) {
		shapes = append(shapes, s)
		for _, step := range s {
			for _, p := range step.points[:step.count] {
				bounds = box{min(bounds.left, p.x), min(bounds.top, p.y), max(bounds.right, p.x), max(bounds.bottom, p.y)}
			}
		}
	})
	area := image.Rect(
		int(math.Floor(max(bounds.left, c.clip.left)*scale)), int(math.Floor(max(bounds.top, c.clip.top)*scale)),
		int(math.Ceil(min(bounds.right, c.clip.right)*scale)), int(math.Ceil(min(bounds.bottom, c.clip.bottom)*scale))).Intersect(c.image.Bounds())
	if len(shapes) == 0 || area.Empty() || bounds.left > c.clip.right || bounds.top > c.clip.bottom {
		return
	}
	c.fill.Reset(area.Dx(), area.Dy())
	at := func(p point) (x, y float32) {
		return float32(p.x*scale - float64(area.Min.X)), float32(p.y*scale - float64(area.Min.Y))
	}
	for _, s := range shapes {
		for _, step := range s {
			x, y := at(step.points[0])
			switch {
			case step.begins:
				c.fill.ClosePath()
				c.fill.MoveTo(x, y)
			case step.count == 1:
				c.fill.LineTo(x, y)
			case step.count == 2:
				toX, toY := at(step.points[1])
				c.fill.QuadTo(x, y, toX, toY)
			default:
				secondX, secondY := at(step.points[1])
				toX, toY := at(step.points[2])
				c.fill.CubeTo(x, y, secondX, secondY, toX, toY)
			}
		}
	}
	c.fill.ClosePath()
	c.fill.Draw(c.image, area, ink, area.Min)
}

func (c *canvas) rect(ink image.Image, b box) { c.polygons(ink, corners(b)) }

func corners(b box) []point {
	return []point{{b.left, b.top}, {b.right, b.top}, {b.right, b.bottom}, {b.left, b.bottom}}
}

// circle goes around in the same direction as corners.
func circle(center point, radius float64) []point {
	const parts = 24
	points := make([]point, parts)
	for i := range points {
		sin, cos := math.Sincos(2 * math.Pi * float64(i) / parts)
		points[i] = point{center.x + radius*cos, center.y + radius*sin}
	}
	return points
}

// quad is a straight line as a shape, always in the direction of corners. It is nil for a line without a length.
func quad(from, to point, width float64) []point {
	length := math.Hypot(to.x-from.x, to.y-from.y)
	if length == 0 {
		return nil
	}
	dx, dy := (to.x-from.x)/length*width/2, (to.y-from.y)/length*width/2
	return []point{{from.x + dy, from.y - dx}, {to.x + dy, to.y - dx}, {to.x - dy, to.y + dx}, {from.x - dy, from.y + dx}}
}

// line draws a line through points. dashes are the lengths of what is drawn and of what is not, in turn. Without
// any, the line is whole.
func (c *canvas) line(ink image.Image, width float64, points []point, dashes ...float64) {
	points = within(points, c.clip)
	var shapes [][]point
	add := func(from, to point) {
		if q := quad(from, to, width); q != nil {
			shapes = append(shapes, q)
		}
	}
	part, left := 0, 0.0
	if len(dashes) > 0 {
		left = dashes[0]
	}
	for i, to := range points {
		if i == 0 {
			continue
		}
		from := points[i-1]
		length := math.Hypot(to.x-from.x, to.y-from.y)
		if len(dashes) == 0 {
			add(from, to)
			// A bend without this has a gap. Nobody sees that of the shortest steps, or of a thin line.
			if i > 1 && length > 0.5 && width > 1 {
				shapes = append(shapes, circle(from, width/2))
			}
			continue
		}
		for done := 0.0; done < length; {
			next := min(done+left, length)
			if part%2 == 0 {
				add(between(from, to, done/length), between(from, to, next/length))
			}
			// A rest that is too small to change done would keep this going for ever.
			if left -= next - done; left < 1e-6 {
				part++
				left = dashes[part%len(dashes)]
			}
			done = next
		}
		// A long line that goes up and down has very many dashes. This also ends the work when its time is over.
		if len(shapes) > 5000 {
			c.polygons(ink, shapes...)
			if shapes = shapes[:0]; c.err != nil {
				return
			}
		}
	}
	c.polygons(ink, shapes...)
}

func between(from, to point, share float64) point {
	return point{from.x + (to.x-from.x)*share, from.y + (to.y-from.y)*share}
}

// within cuts what is far above or below the clip out of a line, because a fixed end of an axis can leave out values of
// any size. The points where it was cut are out of sight.
func within(points []point, clip box) []point {
	least, most := clip.top-50, clip.bottom+50
	inside := func(p point) bool { return p.y >= least && p.y <= most }
	cut := make([]point, 0, len(points))
	for i, p := range points {
		if i > 0 {
			from := points[i-1]
			// Where the line from the point before crosses the two edges, in the order in which it does.
			edges := []float64{least, most}
			if from.y > p.y {
				edges = []float64{most, least}
			}
			for _, edge := range edges {
				if (from.y < edge) != (p.y < edge) && p.y != edge && from.y != edge {
					cut = append(cut, point{from.x + (p.x-from.x)*((edge-from.y)/(p.y-from.y)), edge})
				}
			}
		}
		if inside(p) {
			cut = append(cut, p)
		} else {
			cut = append(cut, point{p.x, min(max(p.y, least), most)})
		}
	}
	return cut
}

// These are why something is not drawn.
var (
	ErrLetters = errors.New("the font does not have all letters of a text")
	ErrRoom    = errors.New("a number is too long for a picture")
)
