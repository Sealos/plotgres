package importing

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Sealos/plotgres/internal/questions"
)

// chart starts a visualization of a type, with what people expect to see.
func chart(kind questions.ChartType) questions.Visualization {
	return questions.Visualization{Type: kind, ShowLegend: true, Series: []questions.Series{}}
}

// asTable is for what cannot be drawn. The numbers are there, and somebody can choose a chart.
func (q *foundQuestion) asTable(text, todo string) {
	q.Visualization = chart(questions.Table)
	q.approximate(text, todo)
}

const chooseChart = "Choose a chart in the question if a table is not enough."

// convertChart takes over how a card is drawn.
func (c *mbCard) convertChart(q *foundQuestion) {
	s := c.Settings
	q.Visualization = chart(questions.Table)
	switch c.Display {
	case "table", "":
		c.convertTable(q)
	case "line", "area", "bar", "row", "scatter", "combo", "waterfall":
		c.convertAxes(q)
	case "pie":
		slices, value := s.texts("pie.dimension"), s.text("pie.metric")
		if len(slices) == 0 || value == "" {
			dimensions, metrics := c.guess()
			if len(dimensions) > 0 && len(metrics) > 0 {
				slices, value = dimensions[:1], metrics[0]
			}
		}
		if len(slices) == 0 || value == "" {
			q.asTable("It is not known which columns the pie shows. It is a table here.", chooseChart)
			return
		}
		q.Visualization = chart(questions.Pie)
		q.Visualization.XColumn, q.Visualization.Series = &slices[0], []questions.Series{{Column: value}}
		c.convertNumbers(q, value)
		if len(slices) > 1 {
			q.approximate("The pie has rings inside of each other in Metabase, and one ring here.", "")
		}
	case "scalar":
		value := s.text("scalar.field")
		if value == "" && len(c.Columns) > 0 {
			value = c.Columns[0].Name
		}
		if value == "" {
			q.asTable("It is not known which column has the number. It is a table here.", "Choose the key figure in the question, and its column.")
			return
		}
		q.Visualization = chart(questions.KPI)
		q.Visualization.Series = []questions.Series{{Column: value}}
		c.convertNumbers(q, value)
	case "smartscalar":
		// The first row of a time series is its oldest value, so a key figure would be wrong.
		c.convertAxes(q)
		if q.Visualization.Type != questions.Table {
			q.Visualization.Type = questions.Line
		}
		q.approximate("In Metabase, it shows the latest number and how it changed. Plotgres shows the line.", "For a single number, let the SQL return one row, with the earlier number in a second column.")
	case "pivot":
		c.convertPivot(q)
	default:
		q.asTable(fmt.Sprintf("Plotgres has no chart of the kind %q. It is a table here.", cut(c.Display, 40)), chooseChart)
	}
}

// guess returns the columns that Metabase would draw by itself.
func (c *mbCard) guess() (dimensions, metrics []string) {
	for i, column := range c.Columns {
		kind := strings.TrimPrefix(column.BaseType, "type/")
		if i > 0 && slices.Contains([]string{"Integer", "BigInteger", "SmallInteger", "Decimal", "Float", "Number"}, kind) {
			metrics = append(metrics, column.Name)
		} else {
			dimensions = append(dimensions, column.Name)
		}
	}
	return dimensions, metrics
}

func (c *mbCard) convertAxes(q *foundQuestion) {
	s := c.Settings
	dimensions, metrics := s.texts("graph.dimensions"), s.texts("graph.metrics")
	if len(dimensions) == 0 || len(metrics) == 0 {
		dimensions, metrics = c.guess()
	}
	if len(dimensions) == 0 || len(metrics) == 0 {
		q.asTable("It is not known which columns the chart shows. It is a table here.", chooseChart)
		return
	}
	kinds := map[string]questions.ChartType{"line": questions.Line, "area": questions.Area, "bar": questions.Bar, "row": questions.Bar, "scatter": questions.Scatter, "combo": questions.Bar, "waterfall": questions.Bar, "smartscalar": questions.Line}
	v := chart(kinds[c.Display])
	v.XColumn = &dimensions[0]
	if len(dimensions) > 1 {
		v.GroupColumn = &dimensions[1]
		if len(metrics) > 1 {
			q.approximate("The chart has groups and several numbers at once. Plotgres shows the groups of the first number.", "")
		}
	}
	if len(dimensions) > 2 {
		q.approximate("The chart groups by more than one column. Plotgres groups by the first.", "")
	}
	series := s.under("series_settings")
	for _, metric := range metrics {
		one := series.under(metric)
		v.Series = append(v.Series, questions.Series{Column: metric, Label: cut(oneLine(one.text("title")), 200)})
		if display := one.text("display"); display != "" && display != c.Display && c.Display != "combo" {
			q.approximate("Some of its series are drawn in another way than the rest.", "")
		}
		if one.text("axis") == "right" {
			q.approximate("It has a second axis, which Plotgres does not have.", "")
		}
	}
	switch c.Display {
	case "combo":
		q.approximate("It has lines and bars together. Plotgres draws all of them as bars.", "")
	case "row":
		q.approximate("Its bars lie. In Plotgres, they do so only if their names are long.", "")
	case "waterfall":
		q.approximate("It is a waterfall chart in Metabase, and one with bars here.", "")
	}
	if v.Type == questions.Bar || v.Type == questions.Area {
		stack := s.text("stackable.stack_type")
		_, chosen := s["stackable.stack_type"]
		v.Stacked = stack != "" || !chosen && v.Type == questions.Area && (len(dimensions) > 1 || len(metrics) > 1)
		if stack == "normalized" {
			q.approximate("It is stacked to 100 %. Plotgres stacks the numbers themselves.", "")
		}
	}
	if s.flag("graph.show_goal") {
		q.approximate("Its goal line is left out.", "")
	}
	if s.flag("graph.show_trendline") {
		q.approximate("Its trend line is left out.", "")
	}
	if c.Display == "scatter" && s.text("scatter.bubble") != "" {
		q.approximate("The sizes of its points are left out.", "")
	}
	v.ShowLabels = s.flag("graph.show_values")
	v.XTitle, v.YTitle = cut(oneLine(s.text("graph.x_axis.title_text")), 100), cut(oneLine(s.text("graph.y_axis.title_text")), 100)
	var automatic = true
	s.into("graph.y_axis.auto_range", &automatic)
	if !automatic {
		v.YMin, v.YMax = s.number("graph.y_axis.min"), s.number("graph.y_axis.max")
	}
	q.Visualization = v
	c.convertNumbers(q, metrics[0])
}

// convertNumbers takes over the format of the column that is drawn.
func (c *mbCard) convertNumbers(q *foundQuestion, column string) {
	all := c.Settings.under("column_settings")
	name, err := json.Marshal([]string{"name", column})
	if err != nil {
		return
	}
	s := all.under(string(name))
	v := &q.Visualization
	switch s.text("number_style") {
	case "percent":
		v.NumberStyle = "percent"
	case "currency":
		currency := s.text("currency")
		if currency == "" {
			currency = "USD"
		}
		signs := map[string]string{"USD": "$", "EUR": "€", "GBP": "£", "JPY": "¥"}
		if v.NumberPrefix = signs[currency]; v.NumberPrefix == "" {
			v.NumberPrefix = cut(currency, 10) + " "
		}
	case "scientific":
		q.approximate("Its numbers have another format.", "")
	}
	if decimals := s.number("decimals"); decimals != nil && *decimals >= 0 && *decimals <= 10 {
		places := int(*decimals)
		v.Decimals = &places
	}
	if prefix := s.text("prefix"); prefix != "" {
		v.NumberPrefix = cut(oneLine(prefix), 20)
	}
	if suffix := s.text("suffix"); suffix != "" {
		v.NumberSuffix = cut(oneLine(suffix), 20)
	}
	if scale := s.number("scale"); scale != nil && *scale != 1 {
		q.approximate(fmt.Sprintf("Metabase multiplies the numbers by %g when it shows them. Plotgres shows them as they are.", *scale), "Multiply them in the SQL.")
	}
}

func (c *mbCard) convertTable(q *foundQuestion) {
	s := c.Settings
	var columns []struct {
		Name    string `json:"name"`
		Enabled *bool  `json:"enabled"`
	}
	s.into("table.columns", &columns)
	for _, column := range columns {
		if column.Enabled != nil && !*column.Enabled {
			q.approximate("Some of its columns are hidden in Metabase. Plotgres shows all columns of the result.", "Take what nobody should see out of the SQL.")
			break
		}
	}
	if s.has("table.column_formatting") {
		q.approximate("The colours of its cells are left out.", "")
	}
	if s.flag("table.pivot") && s.text("table.pivot_column") != "" && s.text("table.cell_column") != "" && len(c.Columns) == 3 {
		for _, column := range c.Columns {
			if name := column.Name; name != s.text("table.pivot_column") && name != s.text("table.cell_column") {
				q.pivot(name, s.text("table.pivot_column"), s.text("table.cell_column"))
			}
		}
	}
}

func (q *foundQuestion) pivot(row, column, value string) {
	v := chart(questions.Pivot)
	v.XColumn, v.GroupColumn, v.Series = &row, &column, []questions.Series{{Column: value}}
	q.Visualization = v
}

func (c *mbCard) convertPivot(q *foundQuestion) {
	split := c.Settings.under("pivot_table.column_split")
	names := func(key string) []string {
		var parts []json.RawMessage
		split.into(key, &parts)
		found := []string{}
		for _, part := range parts {
			var name string
			if json.Unmarshal(part, &name) == nil {
				found = append(found, name)
			} else if ref, ok := parseFieldRef(part); ok && ref.name != "" {
				found = append(found, ref.name)
			}
		}
		return found
	}
	rows, columns, values := names("rows"), names("columns"), names("values")
	if len(rows) != 1 || len(columns) != 1 || len(values) != 1 {
		q.asTable("It is a pivot table with several rows, columns or numbers. It is a table here.", "Choose the pivot table in the question, with one of each.")
		return
	}
	q.pivot(rows[0], columns[0], values[0])
	q.Visualization.Combine = "sum"
	q.Visualization.ShowTotals = true
	c.convertNumbers(q, values[0])
}
