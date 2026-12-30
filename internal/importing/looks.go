package importing

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/questions"
)

// layer is how one of the series of a chart is drawn there.
type layer struct {
	form  questions.ChartType // Line, Area or Bar. Anything else counts as different from the rest
	right bool
}

// maxDrawn is how many series Plotgres draws.
const maxDrawn = 8

// arrange draws lines and bars together, and gives a second axis to the series that have one there. There is a layer for each
// series. What does not fit is named.
func (q *foundQuestion) arrange(v *questions.Visualization, layers []layer) {
	const otherWay = "Some of its series are drawn in another way than the rest."
	has := func(form questions.ChartType) bool {
		return slices.ContainsFunc(layers, func(l layer) bool { return l.form == form })
	}
	hasRight := slices.ContainsFunc(layers, func(l layer) bool { return l.right })
	if v.GroupColumn != nil || !v.Type.Kind().SecondAxis {
		if slices.ContainsFunc(layers, func(l layer) bool { return l.form != v.Type }) {
			q.approximate(otherWay+" Plotgres draws all groups in the same way.", "")
		}
		if hasRight {
			q.approximate("It has a second axis. In Plotgres, only lines, areas and bars without groups can have one.", "")
		}
		return
	}
	if slices.ContainsFunc(layers, func(l layer) bool { return !l.form.Kind().SecondAxis }) {
		q.approximate(otherWay, "")
	}
	switch hasBars, hasLines, hasAreas := has(questions.Bar), has(questions.Line), has(questions.Area); {
	case hasBars:
		v.Type = questions.Bar
		for i := range v.Series {
			v.Series[i].AsLine = layers[i].form == questions.Line || layers[i].form == questions.Area
		}
		if hasAreas {
			q.approximate("Its areas are lines here, because it has bars too.", "")
		}
	case hasLines:
		v.Type = questions.Line
		if hasAreas {
			q.approximate("Its areas are lines here, because it has lines too.", "")
		}
	case hasAreas:
		v.Type = questions.Area
	}
	isLeft := false
	for i := range v.Series {
		s := &v.Series[i]
		if layers[i].right && v.Type == questions.Bar && !s.AsLine {
			q.approximate("Some of its bars have a second axis. In Plotgres, only lines can have it, so these bars are on the first one.", "Draw them as lines in the settings of the chart.")
		} else {
			s.RightAxis = layers[i].right
		}
		isLeft = isLeft || i < maxDrawn && !s.RightAxis
	}
	if !isLeft { // With everything on one axis, its side does not matter.
		for i := range v.Series {
			v.Series[i].RightAxis = false
		}
	}
}

// numbers is how numbers are written, on an axis or in a column.
type numbers struct {
	style          string
	decimals       *int
	prefix, suffix string
}

// writeNumbers sets the formats of both axes. of returns the one for a column.
func writeNumbers(v *questions.Visualization, of func(column string) numbers) {
	left, right := false, false
	for _, s := range v.Series {
		switch {
		case !s.RightAxis && !left:
			n := of(s.Column)
			v.NumberStyle, v.Decimals, v.NumberPrefix, v.NumberSuffix, left = n.style, n.decimals, n.prefix, n.suffix, true
		case s.RightAxis && !right:
			n := of(s.Column)
			v.RightNumberStyle, v.RightDecimals, v.RightNumberPrefix, v.RightNumberSuffix, right = n.style, n.decimals, n.prefix, n.suffix, true
		}
	}
}

// accepts is whether Plotgres takes the settings of a column.
func accepts(c questions.Column) bool {
	return (&questions.Visualization{Columns: []questions.Column{c}}).CheckTable() == nil
}

// addColumn adds the settings of a column to the table. What Plotgres would refuse is left out, so that it does not stop the
// question. All defaults are written, because what is stored must not depend on who looked at it before.
func (q *foundQuestion) addColumn(c questions.Column) {
	v := &q.Visualization
	if slices.ContainsFunc(v.Columns, func(other questions.Column) bool { return other.Column == c.Column }) {
		return
	}
	if c.NumberStyle == "" {
		c.NumberStyle = "auto"
	}
	if c.DateStyle == "" {
		c.DateStyle = "auto"
	}
	if c.Colors == nil {
		c.Colors = []questions.Rule{}
	}
	if c.Link != nil && strings.HasPrefix(c.Link.URL, "/") {
		c.Link = nil
		q.approximate(fmt.Sprintf("The links in the column %s are left out. They have no host, so they led to pages of the other product.", strconv.Quote(cut(c.Column, 63))), "Write the whole address in the settings of the column, or link a page of Plotgres.")
	}
	if c.Link != nil && !accepts(c) {
		c.Link = nil
		q.approximate(fmt.Sprintf("The links in the column %s are left out. In Plotgres, only what comes after the host of an address can be a value.", strconv.Quote(cut(c.Column, 63))), "Write the address in the settings of the column.")
	}
	if !accepts(c) {
		q.approximate("The settings of some of its columns are left out, because Plotgres does not accept them.", "")
		if c = (questions.Column{Column: c.Column, Hidden: c.Hidden, NumberStyle: "auto", DateStyle: "auto", Colors: []questions.Rule{}}); !accepts(c) {
			return
		}
	}
	v.Columns = append(v.Columns, c)
}

// dropPlainColumns removes the settings of the table if they say nothing: every column is there, in the order of the result.
// Without names, the order is not known.
func (q *foundQuestion) dropPlainColumns(names []string) {
	v := &q.Visualization
	for i, c := range v.Columns {
		if i >= len(names) || c.Column != names[i] || c.Hidden || c.Label != "" || c.HasNumberFormat() || c.DateStyle != "auto" || c.Link != nil || len(c.Colors) > 0 {
			return
		}
	}
	v.Columns = []questions.Column{}
}

// linkTo makes the link of a column of a template, in which own stands for the value itself.
func linkTo(template, column, own string) *questions.Link {
	template = columnInText.ReplaceAllStringFunc(strings.TrimSpace(template), func(match string) string {
		name := strings.TrimSpace(match[2 : len(match)-2])
		if name == own {
			name = column
		}
		return "{{" + name + "}}"
	})
	if template == "{{"+column+"}}" {
		template = ""
	}
	return &questions.Link{Kind: questions.LinkURL, URL: template, Filters: []questions.LinkFilter{}}
}

var columnInText = regexp.MustCompile(`\{\{.+?\}\}`)

// noteRenamed warns of columns that are hidden under a name which the result does not have: both products number columns that
// share a name, and PostgreSQL does not. separator is what they put before the number.
func (q *foundQuestion) noteRenamed(names []string, separator string) {
	for _, c := range q.Visualization.Columns {
		base := strings.TrimRight(c.Column, "0123456789")
		if !c.Hidden || base == c.Column || !strings.HasSuffix(base, separator) || !slices.Contains(names, strings.TrimSuffix(base, separator)) {
			continue
		}
		q.approximate(fmt.Sprintf("The column %s is hidden there. If several columns of the result share a name, it is shown here.", strconv.Quote(c.Column)), "Give each column a name of its own in the SQL, and hide it again.")
	}
}

// nearestColor returns the colour of Plotgres for cells that is nearest to one like #ef8c8c.
func nearestColor(hex string) string {
	hex = strings.TrimPrefix(hex, "#")
	value, err := strconv.ParseUint(hex, 16, 32)
	if err != nil || len(hex) != 6 {
		return "blue"
	}
	r, g, b := int(value>>16), int(value>>8&255), int(value&255)
	most, least := max(r, g, b), min(r, g, b)
	span := most - least
	if span < 30 {
		return "gray"
	}
	hue := 0
	switch most {
	case r:
		hue = (60*(g-b)/span + 360) % 360
	case g:
		hue = 60*(b-r)/span + 120
	default:
		hue = 60*(r-g)/span + 240
	}
	switch {
	case hue < 20 || hue >= 330:
		return "red"
	case hue < 70:
		return "orange"
	case hue < 170:
		return "green"
	}
	return "blue"
}

// rename gives the columns the names that they have in the SQL which Metabase made: its settings call those of joined tables
// differently. People go on reading the heading of Metabase.
func (q *mbQuestion) rename(columns []mbColumn) {
	q.aliases = map[string]string{}
	headings := map[string]string{}
	for _, c := range columns {
		if c.Alias != "" && c.Alias != c.Name {
			q.aliases[c.Name], headings[c.Name] = c.Alias, cut(oneLine(cmp.Or(c.Heading, c.Name)), 200)
		}
	}
	v := &q.Visualization
	for _, name := range []**string{&v.XColumn, &v.GroupColumn, &v.CompareColumn, &v.LatitudeColumn, &v.LongitudeColumn, &v.SizeColumn} {
		if *name != nil && q.aliases[**name] != "" {
			alias := q.aliases[**name]
			*name = &alias
		}
	}
	for i, name := range v.LevelColumns {
		v.LevelColumns[i] = cmp.Or(q.aliases[name], name)
	}
	for i := range v.Series {
		if s := &v.Series[i]; q.aliases[s.Column] != "" {
			s.Label, s.Column = cmp.Or(s.Label, headings[s.Column]), q.aliases[s.Column]
		}
	}
	for i := range v.Columns {
		c := &v.Columns[i]
		if c.Link != nil {
			c.Link.URL = columnInText.ReplaceAllStringFunc(c.Link.URL, func(match string) string {
				return "{{" + cmp.Or(q.aliases[match[2:len(match)-2]], match[2:len(match)-2]) + "}}"
			})
		}
		if q.aliases[c.Column] != "" {
			c.Label, c.Column = cmp.Or(c.Label, headings[c.Column]), q.aliases[c.Column]
		}
	}
}

// checkNames looks whether the SQL that was made of a question without SQL gives its columns the names that the settings use.
// Older versions do not say what those of joined tables are called.
func (q *foundQuestion) checkNames() {
	names := q.Visualization.UsedColumns()
	if q.Visualization.Type == questions.Boxplot { // Its own ones come from the SQL that follows, see workOutBoxes.
		names = slices.DeleteFunc(names, func(name string) bool { return slices.Contains(builder.BoxColumns(), name) })
	}
	for _, c := range q.Visualization.Columns {
		names = append(names, c.Column)
	}
	for _, name := range names {
		if !strings.Contains(q.SQL, `AS "`+strings.ReplaceAll(name, `"`, `""`)+`"`) {
			q.approximate(fmt.Sprintf("The column %s can have another name in the SQL. Its settings, also whether it is hidden, are then without effect.", strconv.Quote(cut(name, 63))), "Look at the question, and choose the column again.")
			return
		}
	}
}
