package reports

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/Sealos/plotgres/internal/pictures"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/timeline"
)

// This file decides what the picture of a Sankey diagram shows, as web/src/charts/sankeyModel.ts does for the web app.

const (
	mostNodes = 60
	mostFlows = 200
	otherFrom = "other from"
	otherTo   = "other to"
)

type sankeyNode struct {
	label, text string
	color       int
}

type sankeyFlow struct {
	pictures.Flow
	text, share string
}

type sankey struct {
	nodes []sankeyNode
	flows []sankeyFlow
}

// foundFlow is a flow between two names, before it is decided what is drawn.
type foundFlow struct {
	from, to string
	rows     int
	text     string
	value    float64
	parts    []foundFlow
}

// largerFirst compares two numbers with their exact texts.
func largerFirst(a, b string) int {
	return cmp.Or(cmp.Compare(toNumberAsIs(b), toNumberAsIs(a)), compareNumbers(b, a))
}

func sumOf(texts []*string) string {
	if sum := combine(texts, "sum"); sum != nil {
		return *sum
	}
	return "0"
}

// mergedFlows has one flow for all those between the same two names, the largest first.
func mergedFlows(flows []foundFlow, endsOf func(foundFlow) (from, to string)) []foundFlow {
	places, pairs := map[[2]string]int{}, []foundFlow(nil)
	for _, f := range flows {
		from, to := endsOf(f)
		place, known := places[[2]string{from, to}]
		if !known {
			place = len(pairs)
			places[[2]string{from, to}] = place
			pairs = append(pairs, foundFlow{from: from, to: to})
		}
		pairs[place].parts = append(pairs[place].parts, f)
		pairs[place].rows += f.rows
	}
	for i := range pairs {
		texts := make([]*string, len(pairs[i].parts))
		for part := range texts {
			texts[part] = &pairs[i].parts[part].text
		}
		pairs[i].text = sumOf(texts)
		pairs[i].value = toNumberAsIs(pairs[i].text)
	}
	slices.SortStableFunc(pairs, func(a, b foundFlow) int { return largerFirst(a.text, b.text) })
	return pairs
}

// flowTotals is what flows in or out of each name, whichever is more. The names are in the order of the flows.
func flowTotals(flows []foundFlow) (names []string, totals map[string]string) {
	incoming, outgoing := map[string][]*string{}, map[string][]*string{}
	totals = map[string]string{}
	for i, f := range flows {
		for _, name := range []string{f.from, f.to} {
			if _, known := totals[name]; !known {
				totals[name] = "0"
				names = append(names, name)
			}
		}
		outgoing[f.from], incoming[f.to] = append(outgoing[f.from], &flows[i].text), append(incoming[f.to], &flows[i].text)
	}
	for _, name := range names {
		in, out := sumOf(incoming[name]), sumOf(outgoing[name])
		if totals[name] = in; compareNumbers(out, in) >= 0 {
			totals[name] = out
		}
	}
	return names, totals
}

// largestOf returns the flows that are drawn, out of flows that have the largest first, and the others.
func largestOf(flows []foundFlow) (drawn, leftOut []foundFlow) {
	names, totals := flowTotals(flows)
	if len(names) <= mostNodes {
		return atMostFlows(mergedFlows(flows, sameEnds), nil)
	}
	// Many small names in the middle can leave little or nothing for the largest names. Then the largest flows say more.
	drawn, leftOut = largestNames(flows, names, totals)
	if others, rest := largestFlows(flows); compareNumbers(sumOfFlows(others), sumOfFlows(drawn)) > 0 {
		return others, rest
	}
	return drawn, leftOut
}

func sameEnds(f foundFlow) (from, to string) { return f.from, f.to }

func sumOfFlows(flows []foundFlow) string {
	texts := make([]*string, len(flows))
	for i := range flows {
		texts[i] = &flows[i].text
	}
	return sumOf(texts)
}

func atMostFlows(flows, leftOut []foundFlow) (drawn, rest []foundFlow) {
	most := min(mostFlows, len(flows))
	for _, f := range flows[most:] {
		leftOut = append(leftOut, f.parts...)
	}
	return flows[:most], leftOut
}

// largestNames keeps the largest names. A small one that only has flows in one direction becomes a part of "Other". The flows of one in the
// middle are left out, because "Other" would connect names that have nothing to do with each other.
func largestNames(flows []foundFlow, names []string, totals map[string]string) (drawn, leftOut []foundFlow) {
	slices.SortStableFunc(names, func(a, b string) int { return largerFirst(totals[a], totals[b]) })
	kept, starts, ends := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, name := range names[:mostNodes-2] {
		kept[name] = true
	}
	for _, f := range flows {
		starts[f.from], ends[f.to] = true, true
	}
	var fitting []foundFlow
	for _, f := range flows {
		if (kept[f.from] || !ends[f.from]) && (kept[f.to] || !starts[f.to]) {
			fitting = append(fitting, f)
		} else {
			leftOut = append(leftOut, f)
		}
	}
	return atMostFlows(mergedFlows(fitting, func(f foundFlow) (string, string) {
		from, to := f.from, f.to
		if !kept[from] {
			from = otherFrom
		}
		if !kept[to] {
			to = otherTo
		}
		return from, to
	}), leftOut)
}

// largestFlows keeps the largest flows whose names have room.
func largestFlows(flows []foundFlow) (drawn, leftOut []foundFlow) {
	names := map[string]bool{}
	var fitting []foundFlow
	for _, f := range flows {
		added := 0
		for _, name := range []string{f.from, f.to} {
			if !names[name] {
				added++
			}
		}
		if len(names)+added > mostNodes {
			leftOut = append(leftOut, f)
			continue
		}
		names[f.from], names[f.to] = true, true
		fitting = append(fitting, f)
	}
	return atMostFlows(mergedFlows(fitting, sameEnds), leftOut)
}

// The reasons why a row is not shown, in the order in which they are said.
var notShown = [][2]string{
	{"row with the value zero", "rows with the value zero"},
	{"row without a value", "rows without a value"},
	{"row with a negative value", "rows with a negative value"},
	{"row with a value that is not a finite number", "rows with values that are not finite numbers"},
	{"row that starts and ends at the same name", "rows that start and end at the same name"},
}

// reasonNotShown is a place in notShown, or -1.
func reasonNotShown(value *string, isSame bool) int {
	number := numberFrom(value)
	switch {
	case isSame:
		return 4
	case value == nil:
		return 1
	case !(math.Abs(number) <= largest):
		return 3
	case number == 0:
		return 0
	case number < 0:
		return 2
	}
	return -1
}

// flowNames has the names of both columns, by what tells them apart.
type flowNames struct {
	froms, tos    []string // of each row
	labels, names map[string]string
}

func (p *plan) flowNames(columns []query.Column) flowNames {
	n := flowNames{labels: map[string]string{}, names: map[string]string{}}
	keyOf := func(value *string, column query.Column) string {
		if value == nil {
			return "null"
		}
		if number, digits := read(*value); number != nil && timeline.IsNumeric(column.Type) {
			return "value " + withoutZeros(number.FloatString(digits))
		}
		return "value " + *value
	}
	from, to := columns[p.x], columns[p.group]
	var own, others []string // the names that are written as those of the first column, and as those of the second one
	values := map[string]*string{}
	for row := range p.kept[p.x] {
		start, end := p.kept[p.x][row], p.kept[p.group][row]
		n.froms, n.tos = append(n.froms, keyOf(start, from)), append(n.tos, keyOf(end, to))
		if _, known := values[n.froms[row]]; !known {
			values[n.froms[row]] = start
			own = append(own, n.froms[row])
		}
		if _, known := values[n.tos[row]]; !known {
			values[n.tos[row]] = end
			if from.Type == to.Type {
				own = append(own, n.tos[row])
			} else {
				others = append(others, n.tos[row])
			}
		}
	}
	write := func(keys []string, column query.Column) {
		texts := make([]*string, len(keys))
		for i, key := range keys {
			texts[i] = values[key]
		}
		for i, label := range labelsOf(texts, column, p.v.DateStyle) {
			n.labels[keys[i]], n.names[keys[i]] = label, nameOf(texts[i])
		}
	}
	write(own, from)
	write(others, to)
	return n
}

func (p *plan) sankey(columns []query.Column) (s sankey, notes []string, ok bool) {
	names, values, style := p.flowNames(columns), p.kept[p.series[0].column], styleOf(p.v)
	skipped := make([]int, len(notShown))
	var rows []foundFlow
	for row, value := range values {
		if reason := reasonNotShown(value, names.froms[row] == names.tos[row]); reason >= 0 {
			skipped[reason]++
			continue
		}
		rows = append(rows, foundFlow{from: names.froms[row], to: names.tos[row], rows: 1, text: *value, value: numberFrom(value)})
	}
	if len(rows) == 0 {
		return s, nil, false
	}
	flows, leftOut := largestOf(mergedFlows(rows, sameEnds))
	keys, totals := flowTotals(flows)
	members := map[string]map[string]bool{otherFrom: {}, otherTo: {}}
	starts, several := map[string]bool{}, 0
	for _, f := range flows {
		starts[f.from] = true
		for _, part := range f.parts {
			if f.from == otherFrom {
				members[otherFrom][part.from] = true
			}
			if f.to == otherTo {
				members[otherTo][part.to] = true
			}
		}
		if slices.ContainsFunc(f.parts, func(part foundFlow) bool { return part.rows > 1 }) {
			several++
		}
	}
	colors := flowColors(keys, totals, starts, names.names)
	places := map[string]int{}
	for i, key := range keys {
		places[key] = i
		label := names.labels[key]
		if key == otherFrom || key == otherTo {
			label = otherLabel(len(members[key]))
		}
		s.nodes = append(s.nodes, sankeyNode{label, totals[key], colors[key]})
	}
	drawn := make([]pictures.Flow, len(flows))
	for i, f := range flows {
		drawn[i] = pictures.Flow{From: places[f.from], To: places[f.to], Value: f.value}
	}
	pictures.MarkFlowsBack(len(keys), drawn)
	back := 0
	for i, f := range flows {
		total := totals[f.from]
		if s.flows = append(s.flows, sankeyFlow{drawn[i], f.text, writeShare(&f.text, &total)}); drawn[i].Back {
			back++
		}
	}
	notes = p.sankeyNotes(several, skipped, back, len(members[otherFrom])+len(members[otherTo]), leftOut, style)
	return s, notes, true
}

// flowColors gives a colour to every name, or to the largest ones with a flow that leaves them, which has the same one.
func flowColors(keys []string, totals map[string]string, starts map[string]bool, names map[string]string) map[string]int {
	colored := slices.DeleteFunc(slices.Clone(keys), func(key string) bool { return key == otherFrom || key == otherTo })
	if len(colored) > colorSlots {
		colored = slices.DeleteFunc(colored, func(key string) bool { return !starts[key] })
		slices.SortStableFunc(colored, func(a, b string) int { return largerFirst(totals[a], totals[b]) })
		colored = colored[:min(colorSlots, len(colored))]
	}
	texts := make([]string, len(colored))
	for i, key := range colored {
		texts[i] = names[key]
	}
	colors := map[string]int{}
	for i, slot := range assignColors(texts) {
		colors[colored[i]] = slot
	}
	return colors
}

func (p *plan) sankeyNotes(several int, skipped []int, back, small int, leftOut []foundFlow, style numberStyle) (notes []string) {
	if len(p.v.Series) > 1 {
		notes = append(notes, "A Sankey diagram shows one number. This one is \""+p.series[0].label+"\".")
	}
	if several > 0 {
		notes = append(notes, plural(several, "flow adds", "flows add")+" up several rows.")
	}
	var reasons []string
	for i, count := range skipped {
		if count > 0 {
			reasons = append(reasons, plural(count, notShown[i][0], notShown[i][1]))
		}
	}
	if last := len(reasons) - 1; last >= 0 {
		text := reasons[last]
		if last > 0 {
			text = strings.Join(reasons[:last], ", ") + " and " + text
		}
		notes = append(notes, "Not shown: "+text+".")
	}
	if back > 0 {
		notes = append(notes, plural(back, "flow goes back to an earlier name, so it is", "flows go back to an earlier name, so they are")+" dashed.")
	}
	if small > 0 {
		notes = append(notes, plural(small, "small name is", "small names are")+" grouped as \"Other\".")
	}
	if len(leftOut) > 0 {
		them := "them"
		if len(leftOut) == 1 {
			them = "it"
		}
		notes = append(notes, plural(len(leftOut), "small flow is", "small flows are")+" left out, "+style.write(sumOfFlows(leftOut))+" in total. The numbers next to the names do not include "+them+".")
	}
	return notes
}

func (t *table) drawSankey(ctx context.Context) (drawn *pictures.Picture, alt string, notes []string, err error) {
	s, notes, ok := t.plan.sankey(t.columns)
	if !ok {
		return nil, "", nil, nil
	}
	style, picture := styleOf(t.plan.v), pictures.Sankey{}
	for _, node := range s.nodes {
		picture.Nodes = append(picture.Nodes, pictures.Node{Name: oneLine([]byte(node.label)), Text: style.write(node.text), Color: node.color})
	}
	said, list := make([]string, len(s.flows)), pictures.Lying{}
	for i, f := range s.flows {
		picture.Flows = append(picture.Flows, f.Flow)
		from, to, text := picture.Nodes[f.From], picture.Nodes[f.To], style.write(f.text)
		said[i] = inBrief(from.Name) + " to " + inBrief(to.Name) + " " + inBrief(text)
		if len(list.Rows) < pictures.MaxLying {
			list.Rows = append(list.Rows, pictures.Row{Name: from.Name + " to " + to.Name, Color: from.Color, Value: f.Value, Text: text})
		}
	}
	alt = "Sankey diagram of " + inBrief(t.plan.series[0].label) + ", from " + inBrief(t.columns[t.plan.x].Heading()) + " to " + inBrief(t.columns[t.plan.group].Heading()) +
		", with " + plural(len(s.nodes), "name", "names") + " and " + plural(len(s.flows), "flow", "flows") + ": " + listed(said, ", ") + "."
	if drawn, err = picture.Draw(ctx); errors.Is(err, pictures.ErrRoom) {
		// A long chain has no room for its names, so its flows are bars, as in the web app. These are never dashed.
		for i := range notes {
			notes[i] = strings.NewReplacer(", so it is dashed", "", ", so they are dashed", "").Replace(notes[i])
		}
		if len(s.flows) > len(list.Rows) {
			notes = append(notes, "The picture has the largest "+strconv.Itoa(len(list.Rows))+" of "+plural(len(s.flows), "flow", "flows")+".")
		}
		drawn, err = list.Draw(ctx)
	}
	return drawn, alt, notes, err
}
