package reports

import (
	"cmp"
	"context"
	"math/big"
	"slices"
	"strings"

	"github.com/Sealos/plotgres/internal/pictures"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
)

// tree is what prepareTree in web/src/charts/treeModel.ts makes of a result: parts of a whole, which can have parts themselves.
type tree struct {
	total string
	parts []treePart
}

type treePart struct {
	// path is the name with those of the parts that it is in.
	label, path string
	text        string // the exact sum
	size        float64
	ofWhole     string
	ofParent    string // empty on the first level
	color       int
	rows        []int
	parts       []treePart
}

// leastPart is the smallest share of the whole that has a part of its own in a treemap or a sunburst, unless it is the only one that is so small.
const leastPart, leastArc = 0.002, 0.005

// alwaysParts is how many of the largest siblings stay, however small they are.
const alwaysParts = 7

// limits are how many siblings there are at most on each level, and how small they can be. The web app has the same ones.
func (p *plan) limits() (most []int, least float64) {
	switch {
	case p.v.Type == questions.Sunburst:
		return []int{drawnGroups, 12, 12, 12}, leastArc
	case p.group < 0:
		return []int{30}, leastPart
	}
	return []int{drawnGroups, 20}, leastPart
}

// reasons say why values have no area, for one and for several.
var reasons = [...][2]string{{"has no value", "have no value"}, {"is not a finite number", "are not finite numbers"}, {"is zero", "are zero"}, {"is negative", "are negative"}}

// skippedNote says how many rows are not shown, by the place of their reason.
func skippedNote(counts [len(reasons)]int) string {
	var said, alone []string
	rows := 0
	for i, count := range counts {
		if count > 0 {
			rows += count
			said = append(said, plural(count, reasons[i][0], reasons[i][1]))
			alone = []string{"it " + reasons[i][0], "they " + reasons[i][1]}
		}
	}
	text := plural(rows, "row is", "rows are") + " not shown"
	switch {
	case rows == 0:
		return ""
	case len(said) > 1:
		return text + ": " + strings.Join(said[:len(said)-1], ", ") + " and " + said[len(said)-1] + "."
	case rows == 1:
		return text + " because " + alone[0] + "."
	}
	return text + " because " + alone[1] + "."
}

// levels are the columns that divide the whole, from the first one on.
func (p *plan) levels() []int {
	if p.group < 0 {
		return []int{p.x}
	}
	return append([]int{p.x, p.group}, p.deeper...)
}

func (p *plan) tree(columns []query.Column) (whole tree, notes []string, ok bool) {
	values := p.kept[p.series[0].column]
	isCounted := make([]bool, len(values))
	var counts [len(reasons)]int
	var all, counted []int
	for row, value := range values {
		all = append(all, row)
		if value == nil {
			counts[0]++
			continue
		}
		switch number, _ := read(*value); {
		case number == nil:
			counts[1]++
		case number.Sign() == 0:
			counts[2]++
		case number.Sign() < 0:
			counts[3]++
		default:
			isCounted[row] = true
			counted = append(counted, row)
		}
	}
	if len(counted) == 0 {
		return whole, nil, false
	}
	levels := p.levels()
	byRow := make([][]*heading, len(levels))
	for i, column := range levels {
		_, byRow[i] = headingsOf(p.kept[column], columns[column], p.v.DateStyle)
	}
	sum := func(rows []int) string {
		var texts []*string
		for _, row := range rows {
			if isCounted[row] {
				texts = append(texts, values[row])
			}
		}
		return *combine(texts, "sum")
	}
	whole.total = sum(all)
	d := divider{total: whole.total, byRow: byRow, sum: sum, isCounted: isCounted}
	d.most, d.least = p.limits()
	whole.parts = d.divide(all, 0, nil)

	if len(p.v.Series) > 1 {
		notes = append(notes, "Only one column can set the size. This is \""+p.series[0].label+"\".")
	}
	if note := skippedNote(counts); note != "" {
		notes = append(notes, note)
	}
	if shared := sharedParts(counted, byRow); shared > 0 {
		notes = append(notes, plural(shared, "part adds up several rows.", "parts add up several rows."))
	}
	return whole, notes, true
}

// sharedParts counts the parts of the last level that have several rows.
func sharedParts(rows []int, byRow [][]*heading) int {
	paths, shared := map[[4]*heading]int{}, 0
	for _, row := range rows {
		var path [4]*heading
		for level := range byRow {
			path[level] = byRow[level][row]
		}
		if paths[path]++; paths[path] == 2 {
			shared++
		}
	}
	return shared
}

// divider makes the parts of a tree.
type divider struct {
	most      []int
	least     float64
	total     string
	byRow     [][]*heading
	sum       func(rows []int) string
	isCounted []bool
}

type sizedPart struct {
	heading *heading
	rows    []int
	text    string
	number  float64
	size    float64
}

func (d divider) divide(rows []int, level int, parent *treePart) []treePart {
	siblings, order := map[*heading][]int{}, []*heading{}
	for _, row := range rows {
		h := d.byRow[level][row]
		if siblings[h] == nil {
			order = append(order, h)
		}
		siblings[h] = append(siblings[h], row)
	}
	var sized []sizedPart
	for _, h := range order {
		own := siblings[h]
		if !slices.ContainsFunc(own, func(row int) bool { return d.isCounted[row] }) {
			continue
		}
		part := sizedPart{heading: h, rows: own, text: d.sum(own)}
		number, _ := read(part.text)
		whole, _ := read(d.total)
		part.number, _ = number.Float64()
		part.size, _ = new(big.Rat).Quo(number, whole).Float64()
		sized = append(sized, part)
	}
	// Close numbers can be the same as a float64, and only then does it need all of their digits.
	slices.SortStableFunc(sized, func(a, b sizedPart) int {
		return cmp.Or(cmp.Compare(b.number, a.number), compareNumbers(b.text, a.text))
	})
	shown := len(sized)
	if shown > d.most[level] {
		shown = d.most[level] - 1
	}
	if small := slices.IndexFunc(sized, func(s sizedPart) bool { return s.size < d.least }); small >= 0 && max(small, alwaysParts) < len(sized)-1 { // "Other (1)" would say less than the name.
		shown = min(shown, max(small, alwaysParts))
	}
	var colors []int
	if parent == nil {
		colored := min(shown, colorSlots)
		if len(sized) > colorSlots {
			colored = min(shown, colorSlots-1)
		}
		names := make([]string, colored)
		for i := range names {
			names[i] = nameOf(sized[i].heading.value)
		}
		colors = assignColors(names)
	}
	parts := make([]treePart, 0, shown+1)
	for i, one := range sized[:shown] {
		made := d.part(one.heading.label, one, parent)
		if parent == nil && i < len(colors) {
			made.color = colors[i]
		}
		if level+1 < len(d.byRow) {
			made.parts = d.divide(one.rows, level+1, &made)
		}
		parts = append(parts, made)
	}
	if rest := sized[shown:]; len(rest) > 0 {
		var other sizedPart
		texts := make([]*string, len(rest))
		for i, one := range rest {
			other.rows, other.size, texts[i] = append(other.rows, one.rows...), other.size+one.size, &rest[i].text
		}
		other.text = *combine(texts, "sum")
		parts = append(parts, d.part(otherLabel(len(rest)), other, parent))
	}
	return parts
}

func (d divider) part(label string, s sizedPart, parent *treePart) treePart {
	made := treePart{label: label, path: label, text: s.text, size: s.size, color: pictures.Other, rows: s.rows, ofWhole: writeShare(&s.text, &d.total)}
	if parent != nil {
		made.path, made.color, made.ofParent = parent.path+", "+label, parent.color, writeShare(&s.text, &parent.text)
	}
	return made
}

// portions are the parts as a picture has them.
func (p *plan) portions(parts []treePart) []pictures.Portion {
	style, areas := styleOf(p.v), make([]pictures.Portion, len(parts))
	for i, part := range parts {
		areas[i] = pictures.Portion{Name: oneLine([]byte(part.label)), Text: style.write(part.text), Size: part.size, Color: part.color, Parts: p.portions(part.parts)}
	}
	return areas
}

// said names every part with its value and its share of the whole.
func (p *plan) said(parts []treePart) []string {
	var said []string
	style := styleOf(p.v)
	for _, part := range parts {
		text := inBrief(oneLine([]byte(part.label))) + " " + inBrief(style.write(part.text)) + " (" + part.ofWhole + ")"
		if inside := p.said(part.parts); len(inside) > 0 {
			if part.ofParent == "" {
				text += " with " + strings.Join(inside, ", ")
			} else { // Otherwise nobody knows where it ends.
				text += " [" + strings.Join(inside, ", ") + "]"
			}
		}
		said = append(said, text)
	}
	return said
}

func (t *table) drawTreemap(ctx context.Context) (drawn *pictures.Picture, alt string, notes []string, err error) {
	return t.drawTree("Treemap", func(portions []pictures.Portion, _ tree) (*pictures.Picture, error) {
		return pictures.Treemap{Portions: portions}.Draw(ctx)
	})
}

func (t *table) drawSunburst(ctx context.Context) (drawn *pictures.Picture, alt string, notes []string, err error) {
	return t.drawTree("Sunburst", func(portions []pictures.Portion, whole tree) (*pictures.Picture, error) {
		picture := pictures.Sunburst{Portions: portions, Total: styleOf(t.plan.v).write(whole.total)}
		for _, part := range whole.parts {
			picture.Shares = append(picture.Shares, part.ofWhole)
		}
		return picture.Draw(ctx)
	})
}

func (t *table) drawTree(kind string, draw func([]pictures.Portion, tree) (*pictures.Picture, error)) (drawn *pictures.Picture, alt string, notes []string, err error) {
	whole, notes, ok := t.plan.tree(t.columns)
	if !ok {
		return nil, "", nil, nil
	}
	if drawn, err = draw(t.plan.portions(whole.parts), whole); err != nil {
		return nil, "", nil, err
	}
	if drawn.NamesLeftOut {
		notes = append(notes, "Some areas are too small for their names.")
	}
	return drawn, kind + " of " + oneLine([]byte(t.plan.series[0].label)) + ", " + styleOf(t.plan.v).write(whole.total) + " in total: " + listed(t.plan.said(whole.parts), "; ") + ".", notes, nil
}
