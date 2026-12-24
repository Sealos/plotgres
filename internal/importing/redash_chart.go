package importing

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/Sealos/plotgres/internal/questions"
)

// convert takes over how a query is drawn.
func (v rdVisualization) convert(q *foundQuestion) {
	q.Visualization = chart(questions.Table)
	switch v.Type {
	case "TABLE":
		var columns []struct {
			Visible *bool `json:"visible"`
		}
		v.Options.into("columns", &columns)
		if slices.ContainsFunc(columns, func(c struct {
			Visible *bool `json:"visible"`
		}) bool {
			return c.Visible != nil && !*c.Visible
		}) {
			q.approximate("Some of its columns are hidden in Redash. Plotgres shows all columns of the result.", "Take what nobody should see out of the SQL.")
		}
	case "CHART":
		v.convertAxes(q)
	case "COUNTER":
		v.convertCounter(q)
	case "PIVOT":
		v.convertPivot(q)
	default:
		q.asTable(fmt.Sprintf("Plotgres has no chart of the kind %q. It is a table here.", cut(v.Type, 40)), chooseChart)
	}
}

func (v rdVisualization) convertAxes(q *foundQuestion) {
	o := v.Options
	kinds := map[string]questions.ChartType{"line": questions.Line, "column": questions.Bar, "area": questions.Area, "pie": questions.Pie, "scatter": questions.Scatter, "bubble": questions.Scatter}
	name := o.text("globalSeriesType")
	kind, ok := kinds[name]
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
	series := o.under("seriesOptions")
	index := func(column string) float64 {
		if at := series.under(column).number("index"); at != nil {
			return *at
		}
		return 0
	}
	slices.SortStableFunc(values, func(a, b string) int { return cmp.Compare(index(a), index(b)) })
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
	for _, column := range keysInOrder(o["seriesOptions"]) {
		one := series.under(column)
		if other := one.text("type"); other != "" && other != name {
			q.approximate("Some of its series are drawn in another way than the rest.", "")
		}
		if axis := one.number("yAxis"); axis != nil && *axis == 1 {
			q.approximate("It has a second axis, which Plotgres does not have.", "")
		}
	}
	if kind == questions.Bar || kind == questions.Area {
		c.Stacked = o.under("series").text("stacking") == "stack"
	}
	if o.under("series").flag("percentValues") {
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
	c.ShowLabels = o.flag("showDataLabels")
	c.XTitle = cut(oneLine(o.under("xAxis").under("title").text("text")), 100)
	var axes []settings
	if o.into("yAxis", &axes) && len(axes) > 0 {
		c.YTitle = cut(oneLine(axes[0].under("title").text("text")), 100)
		c.YMin, c.YMax = axes[0].number("rangeMin"), axes[0].number("rangeMax")
		if axes[0].text("type") == "logarithmic" {
			q.approximate("Its axis is logarithmic, and a plain one here.", "")
		}
	}
	q.Visualization = c
	q.fitLimits()
}

func (v rdVisualization) convertCounter(q *foundQuestion) {
	o := v.Options
	column := o.text("counterColName")
	row := o.number("rowNumber")
	if o.flag("countRow") || column == "" || row != nil && *row != 1 {
		q.asTable("The number counts rows, or is not in the first row. Plotgres takes a key figure from the first row. It is a table here.", "Let the SQL return the number in its first row, and choose the key figure.")
		return
	}
	c := chart(questions.KPI)
	c.Series = []questions.Series{{Column: column, Label: cut(oneLine(o.text("counterLabel")), 200)}}
	if goal := o.text("targetColName"); goal != "" {
		if at := o.number("targetRowNumber"); at == nil || *at == 1 {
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
