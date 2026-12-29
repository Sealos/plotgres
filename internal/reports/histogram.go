package reports

import (
	"cmp"
	"context"
	"math"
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
	slices.SortStableFunc(bins, func(a, b bin) int { return cmp.Compare(a.start, b.start) })
	first := bins[0]
	width := first.end - first.start
	isNear := func(a, b float64) bool {
		return math.Abs(a-b) <= max(width*1e-6, max(math.Abs(a), math.Abs(b))*1e-12)
	}
	places := math.Round((bins[len(bins)-1].start-first.start)/width) + 1
	if !(width > 0) || !(places <= mostBins) {
		return h, nil, false
	}
	style := styleOf(p.v)
	written := func(number float64) string { return style.writeFloat(toPrecision(number, 12)) }
	h.names, h.counts = make([]string, int(places)), make([]float64, int(places))
	for i := range h.names {
		start := first.start + float64(i)*width
		h.names[i] = written(start) + " to " + written(start+width)
	}
	isThere := map[int]bool{}
	for _, one := range bins {
		place := int(math.Round((one.start - first.start) / width))
		if isThere[place] || !isNear(one.end-one.start, width) || !isNear(first.start+float64(place)*width, one.start) {
			return h, nil, false
		}
		isThere[place] = true
		h.names[place], h.counts[place] = style.write(*froms[one.row])+" to "+style.write(*tos[one.row]), one.number
	}
	h.from, h.to = first.start, first.start+places*width
	if h.missing > 0 {
		are := map[bool]string{true: "is", false: "are"}[h.missing == 1]
		notes = append(notes, pluralOf(h.missing, "row has", "rows have")+" no number, and "+are+" in no group.")
	}
	if uncounted > 0 {
		are := map[bool]string{true: "is", false: "are"}[uncounted == 1]
		notes = append(notes, plural(uncounted, "group has", "groups have")+" no count, and "+are+" drawn as empty.")
	}
	return h, notes, true
}

// edgeTicks are the ends of groups that are written: every one, or every second, fifth, tenth and so on. It is edgeTicks in
// web/src/charts/options.ts.
func edgeTicks(h histogram, style numberStyle) []pictures.Tick {
	groups := float64(len(h.counts))
	every := 200.0
	for _, count := range []float64{100, 50, 20, 10, 5, 2, 1} {
		if groups/count <= mostTicks {
			every = count
		}
	}
	width := (h.to - h.from) / groups
	step := width * every
	var ticks []pictures.Tick
	for i := math.Ceil(h.from/step - 1e-9); i*step <= h.to+step*1e-9; i++ {
		at := toPrecision(i*step, 12) + 0
		ticks = append(ticks, pictures.Tick{At: at, Text: style.tick(at, width, max(math.Abs(h.from), math.Abs(h.to)))})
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
		edges[i] = h.from + (h.to-h.from)*(float64(i)/float64(len(h.counts)))
	}
	chart := pictures.Chart{
		Across:   pictures.Across{At: edges, Ticks: edgeTicks(h, styleOf(t.plan.v)), Joined: true},
		Left:     pictures.Up{Write: numberStyle{}.tick},
		Series:   []pictures.Series{series},
		FromZero: true, GoingOn: -1,
	}
	drawn, err = chart.Draw(ctx)
	return drawn, "Histogram with " + strconv.Itoa(len(h.names)) + " groups: " + listed(said, ", ") + ".", notes, err
}
