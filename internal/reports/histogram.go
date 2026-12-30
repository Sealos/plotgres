package reports

import (
	"context"
	"math"
	"math/big"
	"slices"
	"strconv"

	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/pictures"
	"github.com/Sealos/plotgres/internal/query"
)

// mostBins is that of web/src/charts/histogramModel.ts.
const mostBins = 500

// histogram is what prepareHistogram in web/src/charts/histogramModel.ts makes of a result: the groups that PostgreSQL counted, and
// those between them that have no row.
type histogram struct {
	names    []string
	counts   []float64
	from, to float64
	missing  float64
	// edge writes the border before a group.
	edge func(place int) string
}

func (p *plan) histogram(columns []query.Column) (h histogram, notes []string, ok bool) {
	at := func(name string) []*string {
		return p.kept[slices.IndexFunc(columns, func(c query.Column) bool { return c.Name == name })]
	}
	froms, tos, counts := at(builder.BinFrom), at(builder.BinTo), at(builder.BinCount)
	type bin struct {
		row                int
		start, end, number float64
	}
	var bins []bin
	uncounted := 0
	for row := range froms {
		one := bin{row, numberFrom(froms[row]), numberFrom(tos[row]), numberFrom(counts[row])}
		switch {
		case !isFinite(one.start) || !isFinite(one.end):
			if isFinite(one.number) {
				h.missing += one.number
			}
		case !isFinite(one.number):
			uncounted++
		case one.number < 0:
			return h, nil, false
		default:
			bins = append(bins, one)
		}
	}
	if len(bins) == 0 {
		return h, nil, false
	}
	exact := func(text *string) *big.Rat {
		if number, _ := read(*text); number != nil {
			return number
		}
		return new(big.Rat)
	}
	// Exactly, because large numbers next to each other can be the same as a float.
	slices.SortStableFunc(bins, func(a, b bin) int { return exact(froms[a.row]).Cmp(exact(froms[b.row])) })
	first, last := bins[0], bins[len(bins)-1]
	// between is how far it is from one end to another one. The texts are exact, and large numbers next to each other can be the same.
	between := func(a, b *string) float64 {
		one, _ := read(*a)
		other, _ := read(*b)
		if one == nil || other == nil {
			return math.NaN()
		}
		size, _ := new(big.Rat).Sub(other, one).Float64()
		return size
	}
	firstWidth := between(froms[first.row], tos[first.row])
	isNear := func(a, b float64) bool { return math.Abs(a-b) <= firstWidth*1e-3 }
	places := math.Round(between(froms[first.row], froms[last.row])/firstWidth) + 1
	if !(firstWidth > 0) || !(places >= 1 && places <= mostBins) {
		return h, nil, false
	}
	width := between(froms[first.row], tos[last.row]) / places
	style := styleOf(p.v)
	column := columns[slices.IndexFunc(columns, func(c query.Column) bool { return c.Name == builder.BinFrom })]
	written := func(place int) string {
		start, digits := read(*froms[first.row])
		end, more := read(*tos[first.row])
		digits = max(digits, more)
		if column.Type == "double precision" || column.Type == "real" {
			// 0.1 + 0.2 is 0.30000000000000004 there. A thousandth of a group is enough.
			digits = max(3-int(math.Floor(math.Log10(width))), 0)
		}
		step := new(big.Rat).Sub(end, start)
		return withoutZeros(step.Add(start, step.Mul(step, big.NewRat(int64(place), 1))).FloatString(digits))
	}
	h.names, h.counts = make([]string, int(places)), make([]float64, int(places))
	for i := range h.names {
		h.names[i] = style.write(written(i)) + " to " + style.write(written(i+1))
	}
	isThere := map[int]bool{}
	for _, one := range bins {
		distance := between(froms[first.row], froms[one.row])
		place := int(math.Round(distance / width))
		if place < 0 || place >= len(h.names) || isThere[place] || !isNear(between(froms[one.row], tos[one.row]), firstWidth) || !isNear(float64(place)*width, distance) {
			return h, nil, false
		}
		isThere[place] = true
		h.names[place], h.counts[place] = style.write(*froms[one.row])+" to "+style.write(*tos[one.row]), one.number
	}
	h.from, h.to = first.start, first.start+places*width
	largest := max(math.Abs(first.start), math.Abs(last.end))
	isExact := math.Ldexp(largest, -50) < width*0.01 // Whether a float can tell the borders apart.
	h.edge = func(place int) string {
		text := written(place)
		if number, err := strconv.ParseFloat(text, 64); err == nil && isExact {
			return style.tick(number, width, largest)
		}
		return style.write(text)
	}
	if h.missing > 0 {
		notes = append(notes, pluralOf(h.missing, "row without a value is", "rows without a value are")+" not shown.")
	}
	if uncounted > 0 {
		are := map[bool]string{true: "is", false: "are"}[uncounted == 1]
		notes = append(notes, plural(uncounted, "group has", "groups have")+" no count and "+are+" drawn as empty.")
	}
	return h, notes, true
}

// edgeTicks are the borders of groups that are written: every one, or every second, fifth, tenth and so on, at round numbers. They
// are counted from the first border, because adding to a large number can leave it as it was. It is edgeTicks in
// web/src/charts/options.ts.
func (h histogram) edgeTicks() []pictures.Tick {
	groups := len(h.counts)
	every := 200
	for _, count := range []int{100, 50, 20, 10, 5, 2, 1} {
		if float64(groups)/float64(count) <= mostTicks {
			every = count
		}
	}
	first := 0
	if before := math.Round(h.from / ((h.to - h.from) / float64(groups))); math.Abs(before) < 1<<52 {
		first = int(before)
	}
	var ticks []pictures.Tick
	for i := range groups + 1 {
		if (first+i)%every == 0 {
			ticks = append(ticks, pictures.Tick{At: float64(i), Text: h.edge(i)})
		}
	}
	return ticks
}

func (t *table) drawHistogram(ctx context.Context) (drawn *pictures.Picture, alt string, notes []string, err error) {
	h, notes, ok := t.plan.histogram(t.columns)
	if !ok {
		return nil, "", nil, nil
	}
	series := pictures.Series{Color: 1, Form: pictures.Bar, Values: h.counts}
	said := make([]string, len(h.names))
	for i, count := range h.counts {
		text := numberStyle{}.writeFloat(count)
		said[i] = inBrief(oneLine([]byte(h.names[i]))) + ": " + text
		if t.plan.v.ShowLabels && count > 0 {
			series.Labels = append(series.Labels, text)
		} else if t.plan.v.ShowLabels {
			series.Labels = append(series.Labels, "")
		}
	}
	edges := make([]float64, len(h.counts)+1)
	for i := range edges {
		edges[i] = float64(i)
	}
	chart := pictures.Chart{
		Across:   pictures.Across{At: edges, Ticks: h.edgeTicks(), Joined: true},
		Left:     pictures.Up{Write: numberStyle{}.tick},
		Series:   []pictures.Series{series},
		FromZero: true, GoingOn: -1,
	}
	drawn, err = chart.Draw(ctx)
	return drawn, "Histogram with " + strconv.Itoa(len(h.names)) + " groups: " + listed(said, ", ") + ".", notes, err
}
