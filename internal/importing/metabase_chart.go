package importing

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/Sealos/plotgres/internal/questions"
)

// chart starts a visualization of a type, with what people expect to see.
func chart(kind questions.ChartType) questions.Visualization {
	return questions.Visualization{Type: kind, ShowLegend: true, LevelColumns: []string{}, Series: []questions.Series{}, Goals: []questions.Goal{}, Ranges: []questions.Range{}, Columns: []questions.Column{}}
}

// asTable is for what cannot be drawn. The numbers are there, and somebody can choose a chart.
func (q *foundQuestion) asTable(text, todo string) {
	q.Visualization = chart(questions.Table)
	q.approximate(text, todo)
}

// fitLimits leaves out what Plotgres would refuse, so that the rest of the question is imported.
func (q *foundQuestion) fitLimits() {
	const most = 50
	v := &q.Visualization
	if len(v.Series) > maxDrawn && v.GroupColumn == nil {
		q.approximate(fmt.Sprintf("It shows %d columns with numbers. Plotgres draws the first %d.", len(v.Series), maxDrawn), "")
	}
	v.Series = v.Series[:min(len(v.Series), most)]
	if v.YMin != nil && v.YMax != nil && *v.YMin >= *v.YMax {
		v.YMin, v.YMax = nil, nil
		q.approximate("The range of its axis has no height, and is left out.", "")
	}
}

const chooseChart = "Choose a chart in the question if a table is not enough."

// convertChart takes over how a card is drawn, and how the table beside it looks: what is hidden there stays so.
func (c *mbCard) convertChart(q *foundQuestion) {
	c.draw(q)
	if c.Display != "table" && c.Display != "" && c.Settings.has("table.columns") {
		c.convertColumns(q)
	}
}

func (c *mbCard) draw(q *foundQuestion) {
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
				if slices, value = dimensions[:1], metrics[0]; len(dimensions) > 1 {
					q.approximate("Nobody chose the columns of its pie. Metabase can then draw several rings, depending on the rows. Here it has one.", "For more rings, choose the sunburst in the question.")
				}
			}
		}
		if len(slices) == 0 || value == "" {
			q.asTable("It is not known which columns the pie shows. It is a table here.", chooseChart)
			return
		}
		if len(slices) > 1 {
			c.convertRings(q, slices, value)
			return
		}
		q.Visualization = chart(questions.Pie)
		q.Visualization.XColumn, q.Visualization.Series = &slices[0], []questions.Series{{Column: value}}
		c.convertNumbers(q, value)
	case "treemap":
		c.convertTreemap(q)
	case "scalar":
		value := s.text("scalar.field")
		if value == "" && len(c.Columns) > 0 {
			value = c.Columns[0].Name
		}
		if value == "" {
			q.asTable("It is not known which column has the number. It is a table here.", "Choose the KPI card in the question, and its column.")
			return
		}
		q.Visualization = chart(questions.KPI)
		q.Visualization.Series = []questions.Series{{Column: value}}
		c.convertNumbers(q, value)
	case "smartscalar":
		// The first row of a time series is its oldest value, so a key figure would be wrong.
		c.convertAxes(q)
		if v := &q.Visualization; v.Type != questions.Table {
			v.Type, v.Stacked = questions.Line, false
			for i := range v.Series {
				v.Series[i].AsLine = false
			}
		}
		q.approximate("In Metabase, it shows the latest number and how it changed. Plotgres shows the line.", "For a single number, let the SQL return one row, with the earlier number in a second column.")
	case "funnel":
		c.convertFunnel(q)
	case "gauge":
		c.convertGauge(q)
	case "boxplot":
		c.convertBoxes(q)
	case "progress":
		c.convertProgress(q)
	case "pivot":
		c.convertPivot(q)
	case "map":
		c.convertMap(q)
	default:
		q.asTable(fmt.Sprintf("Plotgres has no chart of the kind %q. It is a table here.", cut(c.Display, 40)), chooseChart)
	}
}

// guess returns the columns that Metabase would draw by itself.
func (c *mbCard) guess() (dimensions, metrics []string) {
	if groups := breakouts(c.Query); groups > 0 && groups < len(c.Columns) { // They come first in the result.
		for i, column := range c.Columns {
			if i < groups {
				dimensions = append(dimensions, column.Name)
			} else {
				metrics = append(metrics, column.Name)
			}
		}
		return dimensions, metrics
	}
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

// breakouts returns by how many columns a question of the builder groups.
func breakouts(raw json.RawMessage) int {
	type part struct {
		Breakout []json.RawMessage `json:"breakout"`
	}
	var query struct {
		Query  part   `json:"query"`
		Stages []part `json:"stages"`
	}
	if json.Unmarshal(raw, &query) != nil {
		return 0
	}
	if len(query.Stages) > 0 {
		return len(query.Stages[len(query.Stages)-1].Breakout)
	}
	return len(query.Query.Breakout)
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
	names := metrics
	if v.GroupColumn != nil { // The settings are those of the groups.
		names = slices.Sorted(maps.Keys(series))
	}
	forms := map[string]questions.ChartType{"line": questions.Line, "area": questions.Area, "bar": questions.Bar}
	layers := []layer{}
	for i, name := range names {
		one := series.under(name)
		form, known := forms[one.text("display")]
		switch {
		case known:
		case c.Display != "combo":
			form = v.Type
		case i == 0 && v.GroupColumn == nil: // As Metabase does it if nobody chose.
			form = questions.Line
		default:
			form = questions.Bar
		}
		if neverSplit(c.Display) { // What is left of another kind of chart counts for nothing.
			layers = append(layers, layer{form: v.Type})
		} else {
			layers = append(layers, layer{form, one.text("axis") == "right"})
		}
	}
	for _, metric := range metrics {
		v.Series = append(v.Series, questions.Series{Column: metric, Label: cut(oneLine(series.under(metric).text("title")), 200)})
	}
	q.arrange(&v, layers)
	switch c.Display {
	case "combo":
		if v.GroupColumn != nil {
			q.approximate("It has lines and bars together. Plotgres draws all groups as bars.", "")
		}
	case "row":
		q.approximate("Its bars are horizontal. In Plotgres, they are so only if their names are long.", "")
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
	c.noteOwnAxes(q, v, metrics)
	if s.flag("graph.show_goal") {
		if s.text("stackable.stack_type") == "normalized" {
			q.approximate("Its goal line is left out, because it is about percentages.", "")
		} else {
			value, isNumber := 0.0, true
			if s.has("graph.goal_value") {
				isNumber = s.into("graph.goal_value", &value)
			}
			label := cut(oneLine(s.text("graph.goal_label")), 100)
			if label == "Goal" { // The usual name, which Plotgres writes in the language of the reader.
				label = ""
			}
			if isNumber {
				v.Goals = append(v.Goals, questions.Goal{Label: label, Value: &value})
			} else {
				q.approximate("Its goal line is left out, because its number comes from another question.", "Add the number as a column of the result, and choose that as the goal.")
			}
		}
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
		least, most := 0.0, 100.0 // What Metabase uses, and does not store, if nobody changed it.
		s.into("graph.y_axis.min", &least)
		s.into("graph.y_axis.max", &most)
		v.YMin, v.YMax = &least, &most
	}
	q.Visualization = v
	q.fitLimits()
	writeNumbers(&q.Visualization, func(column string) numbers { return c.numbersOf(q, column) })
}

// neverSplit is for the charts that have one axis for numbers in Metabase, whatever their settings say.
func neverSplit(display string) bool { return display == "row" || display == "waterfall" }

// noteOwnAxes says where Metabase decides about the axes when it draws: only then does it know the numbers. It looks for the
// best way to divide all series, and moves those for which nobody chose an axis. The first series is always on the left then.
func (c *mbCard) noteOwnAxes(q *foundQuestion, v questions.Visualization, metrics []string) {
	s := c.Settings
	if neverSplit(c.Display) {
		return
	}
	if s.flag("graph.split_panels") && len(metrics) > 1 {
		q.approximate("Each of its series has a panel of its own. Plotgres draws them in one chart.", "")
		return
	}
	isOn := true
	s.into("graph.y_axis.auto_split", &isOn)
	if !isOn || s.has("stackable.stack_type") || v.Stacked || v.GroupColumn != nil || len(metrics) < 2 || !v.Type.Kind().SecondAxis || c.Display == "smartscalar" {
		return
	}
	series := s.under("series_settings")
	if slices.ContainsFunc(metrics[1:], func(metric string) bool { return series.under(metric).text("axis") == "" }) {
		q.approximate("If its numbers are of different sizes, Metabase gives some of them a second axis by itself. Plotgres draws them on the first one if nobody chose.", "If a line is flat, give it the second axis in the settings of the chart.")
	}
}

// convertNumbers takes over the format of the column that is drawn.
func (c *mbCard) convertNumbers(q *foundQuestion, column string) {
	n, v := c.numbersOf(q, column), &q.Visualization
	v.NumberStyle, v.Decimals, v.NumberPrefix, v.NumberSuffix = n.style, n.decimals, n.prefix, n.suffix
}

// columnOf returns the name of the column that a key of column_settings is about, or nothing. The key is JSON, in which the
// same name can be written in several ways.
func (c *mbCard) columnOf(key string) string {
	var parts []json.RawMessage
	var word, name string
	if json.Unmarshal([]byte(key), &parts) != nil || len(parts) != 2 || json.Unmarshal(parts[0], &word) != nil {
		return ""
	}
	if word == "name" {
		_ = json.Unmarshal(parts[1], &name) // Otherwise it is empty.
		return name
	}
	ref, ok := parseFieldRef(parts[1])
	if word != "ref" || !ok || ref.id == 0 {
		return ref.name
	}
	for _, column := range c.Columns {
		if column.ID == ref.id {
			if name != "" {
				return "" // It is there twice, for example by month and by year.
			}
			name = column.Name
		}
	}
	return name
}

// usualStyle is how Metabase writes numbers by their meaning if nobody chose. Money is in dollars unless a setting says more.
var usualStyle = map[string]string{
	"type/Percentage": "percent",
	"type/Currency":   "currency", "type/Income": "currency", "type/Discount": "currency", "type/Price": "currency", "type/GrossMargin": "currency", "type/Cost": "currency",
}

// settingsOf returns those of a column. What the question does not say is as the administrator chose it for the field.
func (c *mbCard) settingsOf(column string) settings {
	next := settings{}
	if at := slices.IndexFunc(c.Columns, func(one mbColumn) bool { return one.Name == column }); at >= 0 {
		maps.Copy(next, c.Columns[at].Settings)
		if style := usualStyle[c.Columns[at].Semantic]; style != "" && !next.has("number_style") {
			next["number_style"] = json.RawMessage(strconv.Quote(style))
		}
	}
	all := c.Settings.under("column_settings")
	for _, key := range slices.Sorted(maps.Keys(all)) {
		if c.columnOf(key) == column {
			maps.Copy(next, all.under(key))
			break
		}
	}
	return next
}

func (c *mbCard) numbersOf(q *foundQuestion, column string) numbers {
	s, n := c.settingsOf(column), numbers{}
	switch s.text("number_style") {
	case "percent":
		n.style = "percent"
	case "currency":
		currency := s.text("currency")
		if currency == "" {
			currency = "USD"
		}
		signs := map[string]string{"USD": "$", "EUR": "€", "GBP": "£", "JPY": "¥"}
		sign, style := signs[currency], s.text("currency_style")
		if style != "" && style != "symbol" && style != "narrowSymbol" {
			sign = ""
		}
		switch isAfter := style == "name" || s.text("currency_position") == "after"; {
		case isAfter && sign != "":
			n.suffix = " " + sign
		case isAfter:
			n.suffix = " " + cut(currency, 10)
		case sign != "":
			n.prefix = sign
		default:
			n.prefix = cut(currency, 10) + " "
		}
	case "scientific", "duration":
		q.approximate("Some of its numbers have another format.", "")
	}
	if decimals := s.number("decimals"); decimals != nil && *decimals >= 0 && *decimals <= 10 {
		places := int(*decimals)
		n.decimals = &places
	}
	if prefix := s.text("prefix"); prefix != "" {
		n.prefix = unit(prefix)
	}
	if suffix := s.text("suffix"); suffix != "" {
		n.suffix = unit(suffix)
	}
	if scale := s.number("scale"); scale != nil && *scale != 1 {
		q.approximate(fmt.Sprintf("Metabase multiplies the numbers of %s by %g when it shows them. Plotgres shows them as they are.", strconv.Quote(cut(column, 63)), *scale), "Multiply them in the SQL.")
	}
	return n
}

func (c *mbCard) convertTable(q *foundQuestion) {
	s := c.Settings
	if s.flag("table.pivot") && s.text("table.pivot_column") != "" && s.text("table.cell_column") != "" && len(c.Columns) == 3 {
		for _, column := range c.Columns {
			if name := column.Name; name != s.text("table.pivot_column") && name != s.text("table.cell_column") {
				q.pivot(name, s.text("table.pivot_column"), s.text("table.cell_column"))
				c.convertNumbers(q, s.text("table.cell_column"))
				c.shade(q)
				return
			}
		}
	}
	c.convertColumns(q)
}

// tableColumns returns the names of the columns that somebody arranged, and which of them are hidden.
func (s settings) tableColumns() (names []string, hidden map[string]bool) {
	var chosen []struct {
		Name    string `json:"name"`
		Enabled *bool  `json:"enabled"`
	}
	s.into("table.columns", &chosen)
	hidden = map[string]bool{}
	for _, column := range chosen {
		names = append(names, column.Name)
		if column.Enabled != nil && !*column.Enabled {
			hidden[column.Name] = true
		}
	}
	return names, hidden
}

// convertColumns takes over the settings of the columns of the table.
func (c *mbCard) convertColumns(q *foundQuestion) {
	s := c.Settings
	names, hidden := s.tableColumns()
	inResult := make([]string, len(c.Columns))
	seen := map[string]int{}
	for i, column := range c.Columns {
		inResult[i] = column.Name
		// Metabase numbers those that share a name once somebody has opened the question, and not before.
		if seen[column.Name]++; seen[column.Name] > 1 {
			inResult[i] = fmt.Sprintf("%s_%d", column.Name, seen[column.Name])
		}
	}
	if len(names) == 0 {
		names = inResult
	}
	colors := c.rules(q)
	for _, name := range names {
		q.addColumn(c.tableColumn(q, name, hidden[name], colors[name]))
	}
	formats := s.under("column_settings")
	for _, key := range slices.Sorted(maps.Keys(formats)) {
		name := c.columnOf(key)
		if slices.Contains(names, name) || !formats.has(key) || name != "" && len(names) > 0 { // It can be about a column that is gone.
			continue
		}
		if name != "" {
			c.numbersOf(q, name) // It names what matters most.
		}
		q.approximate("The formats of some of its columns are left out, because it is not clear which columns they are.", "Choose them in the settings of the columns.")
	}
	q.dropPlainColumns(inResult)
}

// tableColumn converts how a table shows a column.
func (c *mbCard) tableColumn(q *foundQuestion, name string, isHidden bool, colors []questions.Rule) questions.Column {
	next := questions.Column{Column: name, Hidden: isHidden, Colors: colors}
	if isHidden {
		return next // Nobody sees the rest.
	}
	s, n := c.settingsOf(name), c.numbersOf(q, name)
	next.NumberStyle, next.Decimals, next.NumberPrefix, next.NumberSuffix = n.style, n.decimals, n.prefix, n.suffix
	next.Label = cut(oneLine(s.text("column_title")), 200)
	switch s.text("date_granularity") {
	case "", "default":
	case "month", "year":
		next.DateStyle = s.text("date_granularity")
	default:
		q.approximate("The dates of some of its columns have another format.", "")
	}
	if next.DateStyle == "" && (s.has("date_style") || s.has("date_abbreviate")) {
		style := s.text("date_style")
		switch {
		case strings.HasPrefix(style, "YYYY") && s.text("date_separator") == "-":
			next.DateStyle = "iso"
		case !strings.Contains(style, "MMMM") && style != "":
			next.DateStyle = "short"
		case !s.flag("date_abbreviate"):
			next.DateStyle = "long"
		}
	}
	switch s.text("view_as") {
	case "link":
		next.Link = linkTo(s.text("link_url"), name, name)
		if text := strings.ReplaceAll(s.text("link_text"), " ", ""); text != "" && text != "{{"+strings.ReplaceAll(name, " ", "")+"}}" {
			q.approximate("Some of its links have a text of their own. Here they show the value of their column.", "Make a column with the text in the SQL, and give it the link.")
		}
	case "image", "email_link":
		q.approximate("Pictures and email addresses in its cells are shown as text.", "")
	}
	if s.flag("show_mini_bar") {
		q.approximate("The small bars in its cells are left out.", "")
	}
	if s.under("click_behavior").has("type") {
		q.approximate("What happens after a click on its cells is left out.", "Add a link in the settings of the column.")
	}
	return next
}

// mbRule is a rule for the colours of cells.
type mbRule struct {
	Columns  []string        `json:"columns"`
	Type     string          `json:"type"`
	Operator string          `json:"operator"`
	Value    json.RawMessage `json:"value"`
	Color    string          `json:"color"`
	WholeRow bool            `json:"highlight_row"`
}

// rules returns the colours of cells by their columns. In both products, the first rule that is true decides.
func (c *mbCard) rules(q *foundQuestion) map[string][]questions.Rule {
	const most = 20
	var all []mbRule
	c.Settings.into("table.column_formatting", &all)
	operators := map[string]string{"=": "equals", "!=": "not_equals", "<": "less", "<=": "less_or_equal", ">": "greater", ">=": "greater_or_equal", "is-null": "is_empty", "is-true": "equals", "is-false": "equals"}
	found := map[string][]questions.Rule{}
	for _, rule := range all {
		next := questions.Rule{Operator: operators[rule.Operator], Color: nearestColor(rule.Color)}
		values := valuesOf(rule.Value)
		switch {
		case rule.Operator == "is-true", rule.Operator == "is-false":
			next.Value = strings.TrimPrefix(rule.Operator, "is-")
		case rule.Operator != "is-null" && len(values) == 1:
			next.Value = values[0]
		}
		fits := rule.Type == "single" && !rule.WholeRow && next.Operator != "" && (next.Value != "" || next.Operator == "is_empty") &&
			accepts(questions.Column{Column: "a", Colors: []questions.Rule{next}})
		for _, column := range rule.Columns {
			if fits && len(found[column]) < most {
				found[column] = append(found[column], next)
			} else {
				fits = false
			}
		}
		if !fits {
			q.approximate("Some of the rules for the colours of its cells are left out.", "Plotgres compares a value with one other value, and colours only its own cell.")
		}
	}
	return found
}

// shade colours the cells of a pivot table by their value if they are so there.
func (c *mbCard) shade(q *foundQuestion) {
	var all []mbRule
	c.Settings.into("table.column_formatting", &all)
	for _, rule := range all {
		if rule.Type == "range" {
			q.Visualization.ShowShading = true
		} else {
			q.approximate("Some of the rules for the colours of its cells are left out.", "A pivot table can have cells that are shaded by their value.")
		}
	}
}

// convertMap takes over a map of points, or of countries.
func (c *mbCard) convertMap(q *foundQuestion) {
	s := c.Settings
	latitude, longitude, kind := s.text("map.latitude_column"), s.text("map.longitude_column"), s.text("map.type")
	for _, column := range c.Columns { // Metabase finds them by their meaning if nobody chose.
		if latitude == "" && column.Semantic == "type/Latitude" {
			latitude = column.Name
		}
		if longitude == "" && column.Semantic == "type/Longitude" {
			longitude = column.Name
		}
	}
	if kind == "region" {
		c.convertRegions(q)
		return
	}
	if latitude == "" || longitude == "" {
		q.asTable("It is not known which columns have the places of its map. It is a table here.", "For a map, let the SQL return the places, as a latitude and a longitude or from PostGIS, or the countries.")
		return
	}
	v := chart(questions.Map)
	v.LatitudeColumn, v.LongitudeColumn = &latitude, &longitude
	isDense := func(name string) bool { return name == "heat" || name == "grid" }
	if isDense(kind) || isDense(s.text("map.pin_type")) {
		if metric := s.text("map.metric_column"); metric != "" {
			v.SizeColumn = &metric
		}
		q.approximate("It is a map of heat or of squares in Metabase, and one of points here.", "")
	}
	_, hidden := s.tableColumns()
	for _, column := range c.Columns { // Metabase shows all of them for a place.
		if name := column.Name; !hidden[name] && name != latitude && name != longitude && len(v.Series) < 50 {
			v.Series = append(v.Series, questions.Series{Column: name})
		}
	}
	q.Visualization = v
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
	// Each cell has one row. Adding up averages would give wrong totals, so there are none.
	q.approximate("The totals of its pivot table are left out.", "If they can be added up, show the totals in the question.")
	c.convertNumbers(q, values[0])
	c.shade(q)
}
