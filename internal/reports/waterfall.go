package reports

import (
	"context"
	"math"

	"github.com/Sealos/plotgres/internal/pictures"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/timeline"
)

// These are the ways of a bar, as in web/src/charts/waterfallModel.ts. One without a bar has none.
const (
	wayUp    = "up"
	wayDown  = "down"
	wayTotal = "total"
)

// waterfallStep is a bar of a waterfall. Its texts are exact, and its numbers only say where it is drawn. They are NaN if they are too
// large for that.
type waterfallStep struct {
	name, way     string
	from, to      float64
	change, after string // change is empty for the total
	isTotal       bool
	isZero        bool // Then it has no bar, but its number is written.
}

// waterfall is prepareWaterfall in web/src/charts/waterfallModel.ts. The steps stay in the order of the rows, because only the question
// knows which one comes first.
func (p *plan) waterfall(columns []query.Column, mayLackRows bool) (steps []waterfallStep, notes []string, ok bool) {
	values, style := p.kept[p.series[0].column], styleOf(p.v)
	names := labelsOf(p.kept[p.x], columns[p.x], p.v.DateStyle)
	sum, missing, tooLarge := "0", 0, 0
	for i, value := range values {
		step := waterfallStep{name: names[i], from: numberOf(&sum)}
		if number, _ := read(valueOr(value, "")); number == nil {
			missing++
			step.to, step.change, step.after = step.from, valueOr(value, ""), style.write(sum)
			steps = append(steps, step)
			continue
		}
		sum = *combine([]*string{&sum, value}, "sum")
		step.to, step.change, step.after = numberOf(&sum), style.write(*value), style.write(sum)
		direction := compareNumbers(*value, "0")
		if direction > 0 && step.change != style.write("0") {
			step.change = "+" + step.change
		}
		switch {
		case math.IsNaN(step.from) || math.IsNaN(step.to):
			tooLarge++
		case direction > 0:
			step.way = wayUp
		case direction < 0:
			step.way = wayDown
		default:
			step.isZero = true
		}
		steps = append(steps, step)
	}
	if missing+tooLarge == len(values) {
		return nil, nil, false
	}
	if p.v.ShowTotals && !mayLackRows {
		total := waterfallStep{name: "Total", to: numberOf(&sum), after: style.write(sum), isTotal: true}
		if total.isZero = total.to == 0; !total.isZero && !math.IsNaN(total.to) {
			total.way = wayTotal
		}
		steps = append(steps, total)
	}
	if len(p.v.Series) > 1 {
		notes = append(notes, "A waterfall chart shows one column, here \""+p.series[0].label+"\".")
	}
	if missing > 0 {
		notes = append(notes, plural(missing, "step without a value is", "steps without a value are")+" not shown.")
	}
	if tooLarge > 0 {
		notes = append(notes, plural(tooLarge, "step is", "steps are")+" too large to draw.")
	}
	if p.v.ShowTotals && mayLackRows {
		notes = append(notes, "The total is left out because some rows may be missing.")
	}
	return steps, notes, true
}

func valueOr(value *string, other string) string {
	if value == nil {
		return other
	}
	return *value
}

func (t *table) drawWaterfall(ctx context.Context, mayLackRows bool) (drawn *pictures.Picture, alt string, notes []string, err error) {
	steps, notes, ok := t.plan.waterfall(t.columns, mayLackRows)
	if !ok || len(steps) > pictures.MaxBars {
		return nil, "", nil, nil
	}
	x := t.columns[t.plan.x]
	chart := pictures.Chart{Across: pictures.Across{KeepWhole: timeline.IsTemporal(x.Type) || timeline.IsNumeric(x.Type), KeepLast: steps[len(steps)-1].isTotal}, Left: pictures.Up{Write: styleOf(t.plan.v).tick}, FromZero: true, GoingOn: -1}
	said := make([]string, len(steps))
	has := map[string]bool{}
	for i, step := range steps {
		name := oneLine([]byte(step.name))
		chart.Across.Names, chart.Levels = append(chart.Across.Names, name), append(chart.Levels, step.to)
		has[step.way] = true
		switch {
		case step.isTotal:
			said[i] = name + " " + inBrief(step.after)
		case step.change == "":
			said[i] = inBrief(name) + " no value, running total " + inBrief(step.after)
		default:
			said[i] = inBrief(name) + " " + inBrief(step.change) + ", running total " + inBrief(step.after)
		}
	}
	if !has[wayUp] && !has[wayDown] && !has[wayTotal] {
		has[wayUp] = true // Every step is zero. The axis and the numbers still say so.
	}
	// The colours and names are those of the web app.
	for _, way := range []struct {
		id, name string
		color    int
	}{{wayUp, "Up", 1}, {wayDown, "Down", 3}, {wayTotal, "Total", 4}} {
		if !has[way.id] {
			continue
		}
		series := pictures.Series{Name: way.name, Color: way.color, Form: pictures.Bar, Striped: way.id == wayDown}
		for _, step := range steps {
			from, to, label := math.NaN(), math.NaN(), ""
			if step.way == way.id || step.isZero && len(chart.Series) == 0 { // The first series also writes the zeros.
				if from, to, label = step.from, step.to, step.change; step.isTotal {
					label = step.after
				}
			}
			series.From, series.Values, series.Labels = append(series.From, from), append(series.Values, to), append(series.Labels, label)
		}
		chart.Series = append(chart.Series, series)
	}
	// If all steps go the same way, a legend would add nothing.
	chart.HideLegend = !t.plan.v.ShowLegend || !has[wayUp] || !has[wayDown]
	if drawn, err = chart.Draw(ctx); err != nil {
		return nil, "", nil, err
	}
	if drawn.NamesLeftOut {
		notes = append(notes, "There is no room for every name in the picture.")
	}
	dates := &model{texts: t.plan.kept[t.plan.x], goingOn: -1}
	if dates.findPeriod(x, t.run.Now); dates.goingOn >= 0 {
		notes = append(notes, steps[dates.goingOn].name+" is not over yet, so its values can still change.")
	}
	count := len(dates.texts)
	alt = "Waterfall chart of " + inBrief(t.plan.series[0].label) + " by " + inBrief(x.Heading()) + ", with " + plural(count, "step", "steps") + ": " + listed(said, "; ") + "."
	return drawn, alt, notes, nil
}
