package reports

import (
	"slices"
	"unicode/utf16"
)

// The colours of a chart are those of the web app, so that a name has the same one in a report. This is web/src/charts/colors.ts.

const colorSlots = 8

// looksAlike is for people with a colour vision deficiency.
func looksAlike(a, b int) bool {
	low, high := min(a, b), max(a, b)
	return low == 3 && high == 7 || low == 6 && high == 8
}

// allDistinct is how many colours can all be told apart. With more of them, only neighbours can.
const allDistinct = 4

// hash is a number that is always the same for a name.
func hash(name string) uint32 {
	value := uint32(0x811c9dc5) // FNV-1a
	for _, unit := range utf16.Encode([]rune(name)) {
		value = (value ^ uint32(unit)) * 0x01000193
	}
	return value ^ value>>15
}

// assignColors returns a colour for each of at most eight names. A name decides its own colour, and not its rank. Only if
// two want the same one, or ones that look alike, does one of them get another.
func assignColors(names []string) []int {
	given := make([]int, len(names)) // 0 is none.
	open := make([]int, len(names))
	units := make([][]uint16, len(names))
	for i, name := range names {
		open[i], units[i] = i, utf16.Encode([]rune(name))
	}
	// In an order that does not depend on the result.
	slices.SortStableFunc(open, func(a, b int) int { return slices.Compare(units[a], units[b]) })
	fits := func(slot, index int) bool {
		for place, other := range given {
			if other != 0 && looksAlike(slot, other) && (len(names) <= allDistinct || max(place-index, index-place) <= 1) {
				return false
			}
		}
		return true
	}
	// Tries the colours from the preferred one on, and goes back when nothing is left for the others.
	var assign func(position int, strict bool) bool
	assign = func(position int, strict bool) bool {
		if position == len(open) {
			return true
		}
		index := open[position]
		preferred := int(hash(names[index]) % colorSlots)
		for step := range colorSlots {
			slot := (preferred+step)%colorSlots + 1
			if slices.Contains(given, slot) || strict && !fits(slot, index) {
				continue
			}
			given[index] = slot
			if assign(position+1, strict) {
				return true
			}
			given[index] = 0
		}
		return false
	}
	if !assign(0, true) {
		assign(0, false)
	}
	return given
}

// colorsInOrder returns a colour for each column: the one that a person chose, or the next one of the palette.
func colorsInOrder(chosen []*int) []int {
	colors := make([]int, len(chosen))
	var free []int
	for slot := 1; slot <= colorSlots; slot++ {
		if !slices.ContainsFunc(chosen, func(c *int) bool { return c != nil && *c == slot }) {
			free = append(free, slot)
		}
	}
	for i, c := range chosen {
		switch {
		case c != nil:
			colors[i] = *c
		case len(free) > 0:
			colors[i], free = free[0], free[1:]
		default:
			colors[i] = 1
		}
	}
	return colors
}
