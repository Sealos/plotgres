package pictures

import (
	"image"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/text/unicode/norm"
)

// letters is the size of all texts. On a phone, a picture is drawn at about 60% of its width, and they can still be read.
const letters = 14.0

const (
	// ascent is how far capital letters are above the line on which a text stands, and lineHeight the distance of two lines.
	ascent     = 10.2
	lineHeight = 20.0
)

// typeface reads the font at the first picture, so that a server without reports does not have it in memory.
var typeface = sync.OnceValues(func() (*sfnt.Font, error) { return sfnt.Parse(goregular.TTF) })

// pen knows the letters of the font.
type pen struct {
	font *sfnt.Font
	// em is the size of the letters, in pixels of the picture.
	em     fixed.Int26_6
	buffer sfnt.Buffer
}

func newPen() (*pen, error) {
	f, err := typeface()
	return &pen{font: f, em: letters * scale * 64}, err
}

// sized is the same pen with letters of another size.
func (p *pen) sized(size float64) *pen {
	return &pen{font: p.font, em: fixed.Int26_6(size * scale * 64)}
}

// plain is a text as it is drawn: with letters and their accents in one, if there is such a letter, and with ordinary spaces.
func plain(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if r == '\ufeff' { // Nobody sees it in a browser either.
			return -1
		}
		return r
	}, norm.NFC.String(text))
}

// glyphOf returns 0 for a letter that the font does not have. Accents that are not part of a letter have no place, so they count as missing.
func (p *pen) glyphOf(r rune) sfnt.GlyphIndex {
	if unicode.In(r, unicode.M, unicode.C) {
		return 0
	}
	glyph, err := p.font.GlyphIndex(&p.buffer, r)
	if err != nil {
		return 0
	}
	return glyph
}

// knows reports whether the font has all letters of a text.
func (p *pen) knows(text string) bool {
	for _, r := range plain(text) {
		if p.glyphOf(r) == 0 {
			return false
		}
	}
	return true
}

// each calls a function with every glyph and its place.
func (p *pen) each(text string, use func(glyph sfnt.GlyphIndex, x float64)) (width float64) {
	var before sfnt.GlyphIndex
	for _, r := range plain(text) {
		glyph := p.glyphOf(r)
		if before != 0 {
			if kern, err := p.font.Kern(&p.buffer, before, glyph, p.em, font.HintingNone); err == nil {
				width += float64(kern) / 64 / scale
			}
		}
		use(glyph, width)
		if advance, err := p.font.GlyphAdvance(&p.buffer, glyph, p.em, font.HintingNone); err == nil {
			width += float64(advance) / 64 / scale
		}
		before = glyph
	}
	return width
}

func (p *pen) width(text string) float64 {
	return p.each(text, func(sfnt.GlyphIndex, float64) {})
}

// fit cuts a text to a width. The last character is then an ellipsis. A text with letters that the font lacks stays, so
// that they are found also at an end that would be cut.
func (p *pen) fit(text string, width float64) string {
	text = plain(text)
	if p.width(text) <= width || !p.knows(text) {
		return text
	}
	runes := []rune(text)
	low, high := 0, len(runes)
	for low < high { // How many letters fit.
		middle := (low + high + 1) / 2
		if p.width(strings.TrimRight(string(runes[:middle]), " ")+"…") <= width {
			low = middle
		} else {
			high = middle - 1
		}
	}
	return strings.TrimRight(string(runes[:low]), " ") + "…"
}

// withNumber is a name with a number behind it, for a width. Only the name is cut: without its end, a number would be another one. Where not even
// the number has room, it returns false.
func (p *pen) withNumber(name, number string, width float64) (text string, ok bool) {
	if name == "" || number == "" {
		text = name + number
		if number == "" {
			text = p.fit(name, width)
		}
		return text, p.width(text) <= width || !p.knows(text)
	}
	rest := ": " + plain(number)
	room := width - p.width(rest)
	if room < p.width("…") {
		return "", false
	}
	return p.fit(name, room) + rest, true
}

// align is where a text is, seen from its point.
type align int

const (
	rightOf align = iota
	centered
	leftOf
)

// text writes on the line through a point. If the font lacks a letter, the whole picture fails.
func (c *canvas) text(p *pen, ink image.Image, text string, at point, where align) {
	if c.err != nil {
		return
	}
	if !p.knows(text) {
		c.err = ErrLetters
		return
	}
	switch where {
	case rightOf:
	case centered:
		at.x -= p.width(text) / 2
	case leftOf:
		at.x -= p.width(text)
	}
	clip := c.clip
	bounds := c.image.Bounds()
	c.clip = box{0, 0, float64(bounds.Dx()) / scale, float64(bounds.Dy()) / scale}
	defer func() { c.clip = clip }()
	p.each(text, func(glyph sfnt.GlyphIndex, x float64) {
		segments, err := p.font.LoadGlyph(&p.buffer, glyph, p.em, nil)
		if err != nil {
			c.err = err
			return
		}
		place := func(f fixed.Point26_6) point {
			return point{at.x + x + float64(f.X)/64/scale, at.y + float64(f.Y)/64/scale}
		}
		s := make(shape, len(segments))
		for i, segment := range segments {
			s[i].begins = segment.Op == sfnt.SegmentOpMoveTo
			s[i].count = map[sfnt.SegmentOp]int{sfnt.SegmentOpMoveTo: 1, sfnt.SegmentOpLineTo: 1, sfnt.SegmentOpQuadTo: 2, sfnt.SegmentOpCubeTo: 3}[segment.Op]
			for j := range s[i].count {
				s[i].points[j] = place(segment.Args[j])
			}
		}
		c.paint(ink, func(add func(shape)) { add(s) })
	})
}

// outlined writes a text with a border in the colour of the ground, so that it can be read over marks.
func (c *canvas) outlined(p *pen, ink image.Image, text string, at point, where align) {
	for _, shift := range circle(point{}, 1.6) {
		if c.err == nil {
			c.text(p, ground, text, point{at.x + shift.x, at.y + shift.y}, where)
		}
	}
	c.text(p, ink, text, at, where)
}
