package pictures

import (
	"math"
	"slices"
)

// The rules of this file are those of web/src/charts/axes.ts, and of verticalAxis in options.ts.

// ticks are the ends of an axis, and how far its marks are from each other.
type ticks struct{ least, most, step float64 }

// places are the multiples of the step between the ends.
func (t ticks) places() []float64 {
	first, last := math.Ceil(t.least/t.step-1e-9), math.Floor(t.most/t.step+1e-9)
	var places []float64
	for i := first; i <= last && len(places) < 50; i++ {
		places = append(places, i*t.step+0) // Zero has no sign.
	}
	return places
}

// RoundStep returns the smallest round number that is not less. Between whole numbers, there is none in halves.
func RoundStep(least float64, whole bool) float64 {
	if least <= 0 {
		return 1
	}
	power := math.Pow(10, math.Floor(math.Log10(least)))
	for _, factor := range []float64{1, 2, 2.5, 5, 10} {
		if step := factor * power; step >= least*(1-1e-9) && (!whole || step == math.Trunc(step)) {
			return step
		}
	}
	return max(10*power, 1)
}

// spread is what an axis has to show.
type spread struct {
	least, most float64
	whole       bool // whether all are whole numbers
	any         bool
}

func spreadOf(values []float64) spread {
	s := spread{whole: true}
	for _, value := range values {
		if math.IsNaN(value) {
			continue
		}
		if !s.any {
			s.least, s.most, s.any = value, value, true
		}
		s.least, s.most, s.whole = min(s.least, value), max(s.most, value), s.whole && value == math.Trunc(value)
	}
	return s
}

// isNearZero reports whether a line keeps at least half of the height if its axis starts at zero. An axis that is cut makes a
// change look larger.
func (s spread) isNearZero() bool {
	return s.least >= 0 && s.least <= s.most/2 || s.most <= 0 && s.most >= s.least/2
}

func (s spread) withZero() spread {
	s.least, s.most = min(s.least, 0), max(s.most, 0)
	return s
}

// limits are the ends that a person chose. nil is none.
type limits struct{ least, most *float64 }

func (l limits) any() bool { return l.least != nil || l.most != nil }

// singleAxis is for an axis alone. Lengths and areas are compared from zero, lines only if that costs them little.
func singleAxis(values []float64, fromZero bool, fixed limits, count int) ticks {
	s := spreadOf(values)
	if fromZero || !s.any || !fixed.any() && s.isNearZero() {
		s = s.withZero()
	}
	least, most := s.least, s.most
	if fixed.least != nil {
		least = *fixed.least
		if fixed.most == nil && most <= least { // Everything is below the end, so the axis would be upside down.
			most = least + orOne(math.Abs(least))
		}
	}
	if fixed.most != nil {
		most = *fixed.most
		if fixed.least == nil && least >= most {
			least = most - orOne(math.Abs(most))
		}
	}
	s.whole = s.whole && (!fixed.any() || spreadOf([]float64{least, most}).whole)
	if most == least {
		if most == 0 {
			most = 1
		} else {
			step := RoundStep(math.Abs(most)/10, s.whole)
			least, most = least-step, most+step
		}
	}
	// Closer marks would be the same number.
	step := RoundStep(max((most-least)/float64(count), max(math.Abs(least), math.Abs(most))*0x1p-48), s.whole)
	t := ticks{least, most, step}
	if fixed.least == nil {
		t.least = math.Floor(least/step+1e-9) * step
	}
	if fixed.most == nil {
		t.most = math.Ceil(most/step-1e-9) * step
	}
	return t
}

func orOne(value float64) float64 {
	if value == 0 {
		return 1
	}
	return value
}

// alignedAxes returns ends and ticks for two axes beside each other. Both have zero, at the same height, and as many ticks, so that the lines
// behind the chart belong to each. Otherwise a chart could show any two series as close as somebody wants.
func alignedAxes(left, right []float64, count int) (ticks, ticks) {
	sides := []spread{spreadOf(left).withZero(), spreadOf(right).withZero()}
	var best []ticks
	waste := math.Inf(1)
	for n := max(count, 2); n >= max(count-2, 2); n-- {
		for below := 0; below <= n; below++ {
			above := n - below
			isWrong := func(s spread) bool { return s.least < 0 && below == 0 || s.most > 0 && above == 0 }
			if slices.ContainsFunc(sides, isWrong) || below > 0 && sides[0].least == 0 && sides[1].least == 0 {
				continue
			}
			some, empty := make([]ticks, 2), 0.0
			for i, s := range sides {
				step := RoundStep(max(part(s.most, above), part(-s.least, below)), s.whole)
				some[i] = ticks{-float64(below) * step, float64(above) * step, step}
				if size := s.most - s.least; size > 0 {
					empty += step * float64(n) / size
				} else {
					empty++
				}
			}
			if empty < waste-1e-9 {
				best, waste = some, empty
			}
		}
	}
	return best[0], best[1]
}

// part is a size for each of some steps, of which there may be none.
func part(size float64, steps int) float64 {
	if steps == 0 {
		return 0
	}
	return size / float64(steps)
}

// besideFixed is alignedAxes if a person fixed an end of the left axis, which the right one follows. It returns false if
// that is not possible: zero is not between the ends, or there is no room for what the right axis has on one side of it.
func besideFixed(fixed limits, left, right []float64, count int) (ticks, ticks, bool) {
	own, other := spreadOf(left).withZero(), spreadOf(right).withZero()
	least, most := own.least, own.most
	if fixed.least != nil {
		least = *fixed.least
	}
	if fixed.most != nil {
		most = *fixed.most
	}
	if least > 0 || most < 0 || least >= most {
		return ticks{}, ticks{}, false
	}
	step := RoundStep((most-least)/float64(max(count, 2)), own.whole && least == math.Trunc(least) && most == math.Trunc(most))
	steps := func(size float64, needed bool) float64 {
		n := math.Ceil(size/step - 1e-9)
		if needed {
			n = max(n, 1)
		}
		return n
	}
	below, above := steps(-least, other.least < 0), steps(most, other.most > 0)
	if fixed.least != nil {
		below = -least / step
	} else {
		least = -below * step
	}
	if fixed.most != nil {
		above = most / step
	} else {
		most = above * step
	}
	if other.least < 0 && below < 1 || other.most > 0 && above < 1 {
		return ticks{}, ticks{}, false
	}
	needed := 0.0
	if below > 0 {
		needed = -other.least / below
	}
	if above > 0 {
		needed = max(needed, other.most/above)
	}
	beside := RoundStep(needed, other.whole)
	return ticks{least, most, step}, ticks{-below * beside, above * beside, beside}, true
}
