package importing

import (
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Sealos/plotgres/internal/questions"
)

// convert takes over how a query is drawn.
func (v rdVisualization) convert(q *foundQuestion) {
	q.Visualization = chart(questions.Table)
	switch v.Type {
	case "TABLE":
		v.convertTable(q)
	case "CHART":
		v.convertAxes(q)
	case "COUNTER":
		v.convertCounter(q)
	case "PIVOT":
		v.convertPivot(q)
	case "CHOROPLETH":
		v.convertRegions(q)
	case "FUNNEL":
		v.convertFunnel(q)
	case "SUNBURST_SEQUENCE":
		q.convertStages()
	case "MAP":
		v.convertMap(q)
	case "SANKEY":
		// It takes its steps from whatever columns the query returns, in the order of their names, and an export does not say which these are.
		q.asTable("Redash makes its Sankey diagram from a column for each step. Plotgres needs one row for each flow, with where it starts and where it ends. It is a table here.",
			"Change the SQL as the guide shows under Sankey diagrams, and choose that chart.")
	default:
		q.asTable(fmt.Sprintf("Plotgres has no chart of the kind %q. It is a table here.", cut(v.Type, 40)), chooseChart)
	}
}

func (v rdVisualization) convertAxes(q *foundQuestion) {
	o := v.Options
	kinds := map[string]questions.ChartType{"line": questions.Line, "column": questions.Bar, "area": questions.Area, "pie": questions.Pie, "scatter": questions.Scatter, "bubble": questions.Scatter}
	name := o.text("globalSeriesType")
	kind, ok := kinds[name]
	if name == "box" {
		kind, ok = questions.Boxplot, true
	}
	if !ok {
		q.asTable(fmt.Sprintf("Plotgres has no chart of the kind %q. It is a table here.", cut(name, 40)), chooseChart)
		return
	}
	mapping := map[string]string{}
	o.into("columnMapping", &mapping)
	var x, group string
	values := []string{}
	for _, column := range keysInOrder(o["columnMapping"]) {
		switch mapping[column] {
		case "x":
			x = column
		case "series":
			group = column
		case "y":
			values = append(values, column)
		}
	}
	if x == "" || len(values) == 0 {
		q.asTable("It is not known which columns the chart shows. It is a table here.", chooseChart)
		return
	}
	if kind == questions.Boxplot {
		if q.boxes(x, values[0]); group != "" || len(values) > 1 {
			q.aboutBoxes("Its boxes are of several numbers, or are split twice. Plotgres shows one number, split by one column.")
		}
		return
	}
	series := o.under("seriesOptions")
	// Redash draws them in this order. That of the names is up to its database since version 26.
	layerOf := func(column string) float64 {
		if at := series.under(column).number("zIndex"); at != nil {
			return *at
		}
		return 0
	}
	slices.SortStableFunc(values, func(a, b string) int { return cmp.Compare(layerOf(a), layerOf(b)) })
	if kind == questions.Pie && (group != "" || len(values) > 1) {
		q.asTable("It has several pies, and Plotgres draws one. It is a table here.", chooseChart)
		return
	}
	c := chart(kind)
	c.XColumn = &x
	if group != "" {
		c.GroupColumn = &group
		if len(values) > 1 {
			q.approximate("The chart has groups and several numbers at once. Plotgres shows the groups of the first number.", "")
		}
	}
	for _, column := range values {
		one := series.under(column)
		label := cut(oneLine(one.text("name")), 200)
		if label == column {
			label = ""
		}
		c.Series = append(c.Series, questions.Series{Column: column, Label: label})
	}
	names := values
	if group != "" { // The settings are those of the groups.
		names = keysInOrder(o["seriesOptions"])
	}
	layers := make([]layer, len(names))
	for i, column := range names {
		one := series.under(column)
		layers[i].form = kind
		if other := one.text("type"); other != "" {
			layers[i].form = kinds[other]
		}
		axis := one.number("yAxis")
		layers[i].right = axis != nil && *axis == 1
	}
	q.arrange(&c, layers)
	kind = c.Type
	stacking := o.under("series").text("stacking")
	if kind == questions.Bar || kind == questions.Area {
		c.Stacked = slices.Contains([]string{"stack", "normal", "percent"}, stacking) // The last two are of old charts.
	}
	if o.under("series").flag("percentValues") || stacking == "percent" {
		q.approximate("It shows percentages. Plotgres shows the numbers themselves.", "")
	}
	if o.flag("swappedAxes") {
		q.approximate("Its bars are horizontal. In Plotgres, they are so only if their names are long.", "")
	}
	if name == "bubble" {
		q.approximate("The sizes of its points are left out.", "")
	}
	if _, chosen := o["legend"]; chosen {
		shown := true
		o.under("legend").into("enabled", &shown)
		c.ShowLegend = shown
	}
	c.ShowLabels = kind == questions.Pie // As Redash does it if nobody chose.
	o.into("showDataLabels", &c.ShowLabels)
	c.XTitle = cut(oneLine(o.under("xAxis").under("title").text("text")), 100)
	var axes []settings
	if o.into("yAxis", &axes) && len(axes) > 0 {
		if len(axes) > 1 && group == "" && !slices.ContainsFunc(layers, func(l layer) bool { return !l.right }) {
			axes = axes[1:] // Everything is on the second axis, which is the only one here.
		}
		c.YTitle = cut(oneLine(axes[0].under("title").text("text")), 100)
		c.YMin, c.YMax = axes[0].number("rangeMin"), axes[0].number("rangeMax")
		if axes[0].text("type") == "logarithmic" {
			q.approximate("Its axis is logarithmic, and a plain one here.", "")
		}
		if len(axes) > 1 && c.HasRightAxis() {
			c.RightTitle = cut(oneLine(axes[1].under("title").text("text")), 100)
			if axes[1].number("rangeMin") != nil || axes[1].number("rangeMax") != nil || axes[1].text("type") == "logarithmic" {
				q.approximate("The ends or the scale of its second axis are left out.", "")
			}
		}
	}
	q.Visualization = c
	q.fitLimits()
}

// rdNumber is a format as numeral.js reads it, such as 0,0.00 or $0,0 or 0.0%.
var rdNumber = regexp.MustCompile(`^([$€£¥]?)0(,0)?(\[\.\]0+|\.(0+))?( ?%)?$`)

func (v rdVisualization) convertTable(q *foundQuestion) {
	var columns []struct {
		Name    string `json:"name"`
		Title   string `json:"title"`
		Visible *bool  `json:"visible"`
		As      string `json:"displayAs"`
		Number  string `json:"numberFormat"`
		Date    string `json:"dateTimeFormat"`
		URL     string `json:"linkUrlTemplate"`
		Text    string `json:"linkTextTemplate"`
	}
	v.Options.into("columns", &columns)
	names := []string{}
	for _, c := range columns {
		names = append(names, c.Name)
		next := questions.Column{Column: c.Name, Hidden: c.Visible != nil && !*c.Visible}
		if next.Hidden {
			q.addColumn(next)
			continue
		}
		if title := cut(oneLine(c.Title), 200); title != c.Name {
			next.Label = title
		}
		switch c.As {
		case "number":
			if format := rdNumber.FindStringSubmatch(c.Number); format != nil {
				next.NumberPrefix = format[1]
				if format[2] == "" {
					next.NumberStyle = "plain"
				}
				if digits := len(format[4]); !strings.HasPrefix(format[3], "[") && digits <= 10 {
					next.Decimals = &digits
				}
				if format[5] != "" {
					next.NumberStyle = "percent"
				}
			} else if c.Number != "" {
				q.approximate("The formats of some of its numbers are left out.", "")
			}
		case "datetime":
			if strings.HasPrefix(c.Date, "YYYY-MM-DD") {
				next.DateStyle = "iso"
			}
		case "link":
			next.Link = linkTo(cmp.Or(c.URL, "{{ @ }}"), c.Name, "@")
			if text := strings.ReplaceAll(c.Text, " ", ""); text != "" && text != "{{@}}" && text != "{{"+strings.ReplaceAll(c.Name, " ", "")+"}}" {
				q.approximate("Some of its links have a text of their own. Here they show the value of their column.", "Make a column with the text in the SQL, and give it the link.")
			}
		case "image":
			q.approximate("Pictures in its cells are shown as text.", "")
		}
		q.addColumn(next)
	}
	q.noteRenamed(names, "")
}

func (v rdVisualization) convertRegions(q *foundQuestion) {
	o := v.Options
	place, value := cmp.Or(o.text("countryCodeColumn"), o.text("keyColumn")), o.text("valueColumn") // The first is the older name, and counts more.
	if place == "" || value == "" {
		q.asTable("It is not known which columns the map shows. It is a table here.", chooseChart)
		return
	}
	if kind := o.text("mapType"); kind != "" && kind != "countries" {
		q.asTable(noRegions, chooseChart)
		return
	}
	q.regions(place, value)
}

func (v rdVisualization) convertFunnel(q *foundQuestion) {
	o := v.Options
	step, value, sort := o.under("stepCol").text("colName"), o.under("valueCol").text("colName"), o.under("sortKeyCol")
	if step == "" || value == "" {
		q.asTable("It is not known which columns the funnel shows. It is a table here.", chooseChart)
		return
	}
	c := chart(questions.Funnel)
	c.XColumn, c.Series = &step, []questions.Series{{Column: value}}
	q.Visualization = c
	sorts := true
	o.into("autoSort", &sorts)
	if sorts {
		q.approximate("Redash sorts the steps of its funnel by their numbers. Plotgres shows them in the order of the rows.", "If they are not in the right order, sort the steps in the SQL.")
	} else if sort.text("colName") != "" || sort.flag("reverse") {
		q.approximate("Redash sorts the steps of its funnel by a column. Plotgres shows them in the order of the rows.", "Sort the steps in the SQL.")
	}
}

// sqlToken finds the names and everything else in SQL: a comment, a text, a name in quotes, a name, or another sign.
var sqlToken = regexp.MustCompile(`(--[^\n]*|(?s:/\*.*?\*/))|'[^']*'|"([^"]*)"|\b([A-Za-z_][A-Za-z0-9_]*)|\S`)

// afterColumns are the words that end the list of columns of a SELECT.
var afterColumns = []string{"from", "into", "where", "group", "having", "window", "union", "intersect", "except", "order", "limit", "offset", "fetch", "for"}

// returnedNames are the names of the columns that a SELECT returns, as far as its text says them. Those of SELECT * are not known.
func returnedNames(sql string) map[string]bool {
	names := map[string]bool{}
	depth, isInList, last := 0, false, ""
	for _, match := range sqlToken.FindAllStringSubmatch(sql, -1) {
		if match[1] != "" {
			continue
		}
		word := strings.ToLower(match[3]) // PostgreSQL writes names without quotes in small letters.
		switch sign := match[0]; {
		case sign == "(":
			depth++
		case sign == ")":
			depth--
		case depth > 0: // A subquery, or what a function gets.
			continue
		case !isInList:
			isInList = word == "select"
			continue
		case sign == ",":
			names[last] = true
		case sign == ";" || slices.Contains(afterColumns, word):
			names[last] = true
			delete(names, "")
			return names
		}
		last = match[2] + word // The last name of a column is what it is called: "kind AS stage1", "kind stage1" or "p.stage1".
	}
	if isInList {
		names[last] = true
	}
	delete(names, "")
	return names
}

// convertStages makes a sunburst of what Redash draws as one. It has no settings there: it finds its columns by their names once it
// has the rows. So the list of columns in the SQL has to say them.
func (q *foundQuestion) convertStages() {
	const todo = "Return one row for each path, with a column for each ring and one with the number, and choose the sunburst in the question."
	found := returnedNames(q.SQL)
	var rings []string
	for i := 1; found["stage"+strconv.Itoa(i)]; i++ {
		rings = append(rings, "stage"+strconv.Itoa(i))
	}
	if len(rings) < 2 || !found["value"] {
		q.asTable("Redash finds the rings of its sunburst by the names of the columns, and the SQL does not name stage1, stage2 and value among the columns that it returns. Rows with sequence, stage and node have another form, which Plotgres cannot draw. It is a table here.", todo)
		return
	}
	if len(rings) > 4 {
		q.approximate("Its sunburst has "+strconv.Itoa(len(rings))+" rings. Plotgres shows the inner four.", "")
		rings = rings[:4]
	}
	q.sunburst(rings, "value")
	q.approximate("The rings of its sunburst are the columns stage1, stage2 and so on of the SQL. Where a path ends early, Redash leaves a gap, and here the outer rings say NULL.", "Check the rings in the settings of the chart.")
}

func (v rdVisualization) convertMap(q *foundQuestion) {
	latitude, longitude := cmp.Or(v.Options.text("latColName"), "lat"), cmp.Or(v.Options.text("lonColName"), "lon")
	c := chart(questions.Map)
	c.LatitudeColumn, c.LongitudeColumn = &latitude, &longitude
	if group := v.Options.text("classify"); group != "" && group != "none" {
		c.GroupColumn = &group
	}
	q.Visualization = c
	q.approximate("What people read when they click on a place is left out.", "Choose the columns under “Shown for a place” in the settings of the map.")
}

func (v rdVisualization) convertCounter(q *foundQuestion) {
	o := v.Options
	column := o.text("counterColName")
	row := o.number("rowNumber")
	if o.flag("countRow") || column == "" || row != nil && *row != 1 && *row != 0 {
		q.asTable("The number counts rows, or is not in the first row. Plotgres takes the number of a KPI card from the first row. It is a table here.", "Let the SQL return the number in its first row, and choose the KPI card.")
		return
	}
	c := chart(questions.KPI)
	c.Series = []questions.Series{{Column: column, Label: cut(oneLine(o.text("counterLabel")), 200)}}
	if goal := o.text("targetColName"); goal != "" {
		if at := o.number("targetRowNumber"); at == nil || *at == 1 || *at == 0 {
			c.CompareColumn = &goal
		} else {
			q.approximate("The number that it is compared with is not in the first row, and is left out.", "")
		}
	}
	c.NumberPrefix, c.NumberSuffix = unit(o.text("stringPrefix")), unit(o.text("stringSuffix"))
	if decimals := o.number("stringDecimal"); decimals != nil && *decimals >= 0 && *decimals <= 10 {
		places := int(*decimals)
		c.Decimals = &places
	}
	q.Visualization = c
}

func (v rdVisualization) convertPivot(q *foundQuestion) {
	o := v.Options
	rows, columns, values := o.texts("rows"), o.texts("cols"), o.texts("vals")
	combine := map[string]string{"Sum": "sum", "Integer Sum": "sum", "Average": "average", "Minimum": "min", "Maximum": "max"}[o.text("aggregatorName")]
	if len(rows) != 1 || len(columns) != 1 || len(values) != 1 || combine == "" {
		q.asTable("It is a pivot table with several rows or columns, or it counts. It is a table here.", "Choose the pivot table in the question, with one of each. Count in the SQL.")
		return
	}
	q.pivot(rows[0], columns[0], values[0])
	q.Visualization.Combine = combine
	totals := o.under("rendererOptions").under("table")
	shown := true
	totals.into("rowTotals", &shown)
	q.Visualization.ShowTotals = shown
	var filters map[string]json.RawMessage
	if o.into("valueFilter", &filters) && len(filters) > 0 {
		q.approximate("Some values are hidden in its pivot table in Redash, and shown here.", "Leave them out in the SQL.")
	}
}
