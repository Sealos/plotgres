package pictures

import (
	"math"
	"regexp"
	"slices"
)

// named is a name below the horizontal axis.
type named struct {
	text string
	// mark is the place that it is about, and middle that of the text, which can be moved into the picture.
	mark, middle float64
}

// narrowest is the least width of a place in which a name that was cut still says something.
const narrowest = 44

// sequence are dates and numbers, with every space that JavaScript has for the same rule in web/src/charts/names.ts.
var sequence = regexp.MustCompile(`^[0-9][0-9\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}.:/+-]*$`)

// IsInSequence reports whether a name is a date or a number, between two of which people can guess the others.
func IsInSequence(name string) bool { return sequence.MatchString(name) }

// names returns what is written below the axis, and whether names are missing that nobody can guess.
func (d *drawing) names() (names []named, leftOut bool) {
	add := func(text string, at float64) {
		half := d.width(text) / 2
		n := named{text, at, min(max(at, half+2), Width-half-2)}
		if len(names) > 0 {
			before := names[len(names)-1]
			if n.middle-half < before.middle+d.width(before.text)/2+10 {
				return
			}
		}
		names = append(names, n)
	}
	if d.Across.At != nil {
		for _, tick := range d.Across.Ticks {
			if x := d.xAt(tick.At); x >= d.plot.left-0.5 && x <= d.plot.right+0.5 {
				add(tick.Text, x)
			}
		}
		return names, false
	}
	all := d.Across.Names
	band := d.plot.width() / float64(len(all))
	shown, every := all, 1
	if widest := d.widestName(all, band); widest > band-10 {
		cut := []string(nil)
		if !d.Across.KeepWhole && band >= narrowest {
			cut = d.cutNames(all, band-10)
		}
		if shown = cut; cut == nil {
			widest = min(widest, 150)
			every = int(math.Ceil((widest + 12) / band))
			shown = nil
			for i := 0; i < len(all); i += every {
				shown = append(shown, all[i])
			}
			if !d.Across.KeepWhole {
				shown = d.shorten(shown, max(150, band-10))
			}
			leftOut = !d.Across.KeepWhole && slices.ContainsFunc(all, func(name string) bool { return !IsInSequence(name) })
		}
	}
	for i, text := range shown {
		add(text, d.x(i*every))
	}
	if last := len(all) - 1; d.Across.KeepLast && last%every != 0 {
		text := d.fit(all[last], 150)
		left := min(d.x(last), Width-d.width(text)/2-2) - d.width(text)/2
		names = slices.DeleteFunc(names, func(n named) bool { return n.middle+d.width(n.text)/2+10 > left })
		add(text, d.x(last))
	}
	return names, leftOut
}

// widestName does not measure thousands of names that cannot fit.
func (d *drawing) widestName(names []string, band float64) float64 {
	if band < 12 {
		names = []string{slices.MaxFunc(names, func(a, b string) int { return len(a) - len(b) })}
	}
	widest := 0.0
	for _, name := range names {
		widest = max(widest, d.width(name))
	}
	return widest
}

// cutNames returns names of this width, or nil if two of them would look the same then.
func (p *pen) cutNames(names []string, width float64) []string {
	cut, known := make([]string, len(names)), map[string]string{}
	for i, name := range names {
		cut[i] = p.fit(name, width)
		if before, exists := known[cut[i]]; exists && before != name {
			return nil
		}
		known[cut[i]] = name
	}
	return cut
}

// shorten is cutNames where every name has to be there. If two would look the same, they lose their middle and not their end.
func (p *pen) shorten(names []string, width float64) []string {
	if cut := p.cutNames(names, width); cut != nil {
		return cut
	}
	cut := make([]string, len(names))
	for i, name := range names {
		cut[i] = p.fitMiddle(name, width)
	}
	return cut
}

func (p *pen) fitMiddle(text string, width float64) string {
	text = plain(text)
	if !p.knows(text) {
		return text
	}
	runes := []rune(text)
	for kept := len(runes); p.width(text) > width && kept > 1; {
		kept--
		text = string(runes[:(kept+1)/2]) + "…" + string(runes[len(runes)-kept/2:])
	}
	return text
}
