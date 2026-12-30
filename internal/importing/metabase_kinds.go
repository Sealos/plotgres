package importing

import (
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
)

// first returns a setting that names a column, or else what Metabase takes if nobody chose.
func (s settings) first(key string, others []string) string {
	if name := s.text(key); name != "" || len(others) == 0 {
		return name
	}
	return others[0]
}

// firstOf is the same for a setting with a list of columns.
func (s settings) firstOf(key string, others []string) string {
	if names := append(s.texts(key), others...); len(names) > 0 {
		return names[0]
	}
	return ""
}

func (c *mbCard) convertFunnel(q *foundQuestion) {
	s := c.Settings
	dimensions, metrics := c.guess()
	step, value := s.first("funnel.dimension", dimensions), s.first("funnel.metric", metrics)
	if step == "" || value == "" {
		q.asTable("It is not known which columns the funnel shows. It is a table here.", chooseChart)
		return
	}
	v := chart(questions.Funnel)
	v.XColumn, v.Series = &step, []questions.Series{{Column: value}}
	q.Visualization = v
	c.convertNumbers(q, value)
	if s.text("funnel.type") == "bar" {
		q.approximate("Its steps are drawn as bars that stand. Plotgres draws a funnel.", "")
	}
	// Metabase follows the order that somebody chose only as long as it is about the same column.
	if s.has("funnel.rows") && s.text("funnel.order_dimension") == step {
		q.approximate("Someone chose the order of its steps, or left some out. Plotgres shows all of them in the order of the rows.", "Sort and filter the steps in the SQL.")
	}
}

// convertRings makes a sunburst of a pie with several dimensions, the first of which is the inner ring there too.
func (c *mbCard) convertRings(q *foundQuestion, rings []string, value string) {
	if len(rings) > 4 {
		q.approximate("Its pie has more than four rings. The outer ones are left out.", "")
		rings = rings[:4]
	}
	q.sunburst(rings, value)
	c.convertNumbers(q, value)
}

// sunburst has at least two rings, from the middle outwards.
func (q *foundQuestion) sunburst(rings []string, value string) {
	v := chart(questions.Sunburst)
	v.XColumn, v.GroupColumn, v.LevelColumns, v.Series = &rings[0], &rings[1], append(v.LevelColumns, rings[2:]...), []questions.Series{{Column: value}}
	q.Visualization = v
}

func (c *mbCard) convertTreemap(q *foundQuestion) {
	s := c.Settings
	dimensions, metrics := c.guess()
	group, value := s.first("treemap.grouping", dimensions), s.first("treemap.value", metrics)
	if group == "" || value == "" {
		q.asTable("It is not known which columns the treemap shows. It is a table here.", chooseChart)
		return
	}
	inside := s.text("treemap.sub_grouping")
	if _, chosen := s["treemap.sub_grouping"]; !chosen { // Metabase takes the next column if nobody chose, also not to have one.
		for _, dimension := range dimensions {
			if dimension != group && dimension != value {
				inside = dimension
				break
			}
		}
	}
	v := chart(questions.Treemap)
	v.XColumn, v.Series = &group, []questions.Series{{Column: value}}
	if inside != "" {
		v.GroupColumn = &inside
	}
	q.Visualization = v
	c.convertNumbers(q, value)
	if decimals := s.number("treemap.decimal_places"); decimals != nil && *decimals >= 0 && *decimals <= 10 {
		places := int(*decimals)
		q.Visualization.Decimals = &places
	}
	var rows []struct {
		Name     string `json:"name"`
		Original string `json:"originalName"`
		Enabled  *bool  `json:"enabled"`
	}
	s.into("treemap.rows", &rows)
	for _, row := range rows {
		if row.Enabled != nil && !*row.Enabled || row.Original != "" && row.Name != row.Original {
			q.approximate("Some of its areas were hidden or renamed in Metabase. Here all of them are shown, with their own names.", "Filter or rename them in the SQL.")
			break
		}
	}
}

// isSorted reports whether a column has dates, times or numbers.
func isSorted(baseType string) bool {
	return slices.ContainsFunc([]string{"Date", "Time", "Integer", "Decimal", "Float", "Number"}, func(part string) bool { return strings.Contains(baseType, part) })
}

func (c *mbCard) convertWaterfall(q *foundQuestion) {
	s := c.Settings
	dimensions, metrics := c.guess()
	step, value := s.firstOf("graph.dimensions", dimensions), s.firstOf("graph.metrics", metrics)
	if step == "" || value == "" {
		q.asTable("It is not known which columns the waterfall chart shows. It is a table here.", chooseChart)
		return
	}
	v := chart(questions.Waterfall)
	v.XColumn, v.Series = &step, []questions.Series{{Column: value, Label: cut(oneLine(s.under("series_settings").under(value).text("title")), 200)}}
	v.ShowTotals = true // Metabase stores it only if somebody changed it.
	s.into("waterfall.show_total", &v.ShowTotals)
	q.Visualization = v
	c.convertNumbers(q, value)
	if s.has("waterfall.increase_color") || s.has("waterfall.decrease_color") || s.has("waterfall.total_color") {
		q.approximate("Its colours are left out. Plotgres has its own for up, down and the total.", "")
	}
	if s.flag("graph.show_goal") {
		q.approximate("Its goal line is left out, because a waterfall chart has none in Plotgres.", "")
	}
	automatic := true
	s.into("graph.y_axis.auto_range", &automatic)
	if !automatic || s.text("graph.x_axis.title_text") != "" || s.text("graph.y_axis.title_text") != "" {
		q.approximate("The titles and the fixed range of its axes are left out.", "")
	}
	// Metabase sorts dates and numbers before it adds them up, whatever the order of the rows is.
	if s.text("graph.x_axis.scale") != "ordinal" && slices.ContainsFunc(c.Columns, func(column mbColumn) bool { return column.Name == step && isSorted(column.BaseType) }) {
		q.approximate("Metabase sorts its steps by date or number. Plotgres shows them in the order of the rows.", "If the order is wrong, sort the steps in the question.")
	}
}

// number is the first column of the result, unless a setting names another one.
func (c *mbCard) firstNumber(q *foundQuestion, name string) string {
	if name == "" && len(c.Columns) > 0 {
		name = c.Columns[0].Name
	}
	if name == "" {
		q.asTable("It is not known which column has the number. It is a table here.", "Choose the gauge in the question, and its column.")
	}
	return name
}

func (c *mbCard) convertGauge(q *foundQuestion) {
	value := c.firstNumber(q, "") // scalar.field only says whose format it has.
	if value == "" {
		return
	}
	v := chart(questions.Gauge)
	v.Series = []questions.Series{{Column: value}}
	var segments []struct {
		Min   json.RawMessage `json:"min"`
		Max   json.RawMessage `json:"max"`
		Color string          `json:"color"`
		Label string          `json:"label"`
	}
	c.Settings.into("gauge.segments", &segments)
	type part struct {
		from, to float64
		shown    questions.Range
	}
	parts, left := []part{}, false
	for _, one := range segments {
		var from, to *float64
		if json.Unmarshal(one.Min, &from) != nil || json.Unmarshal(one.Max, &to) != nil || from == nil || to == nil || *from == *to {
			left = true
			continue
		}
		low, high := min(*from, *to), max(*from, *to)
		parts = append(parts, part{low, high, questions.Range{From: low, Label: cut(oneLine(one.Label), 100), Color: nearestColor(one.Color)}})
	}
	slices.SortStableFunc(parts, func(a, b part) int {
		if a.from < b.from {
			return -1
		}
		return 1
	})
	for i, one := range parts {
		if v.YMin == nil {
			v.YMin = &parts[0].from
		}
		if v.YMax == nil || one.to > *v.YMax {
			v.YMax = &parts[i].to
		}
		if i > 0 && one.from != parts[i-1].to {
			left = true // Here, a range ends where the next one starts.
		}
		if last := len(v.Ranges); last == 8 || last > 0 && v.Ranges[last-1].From == one.from {
			left = true
			continue
		}
		v.Ranges = append(v.Ranges, one.shown)
	}
	q.Visualization = v
	c.convertNumbers(q, value)
	if left {
		q.approximate("Some ranges of its gauge have a number from elsewhere, have gaps, or lie above each other. Here each one starts at a fixed number and ends where the next one starts.", "Check the ranges in the settings of the gauge.")
	}
	if len(v.Ranges) == 0 {
		q.approximate("Nobody chose the ranges of its gauge. Metabase makes some of the number itself, and Plotgres has none.", "Choose its lowest and highest value and the ranges in the question.")
	}
}

// convertProgress makes a gauge of a bar that goes from nothing to a goal.
func (c *mbCard) convertProgress(q *foundQuestion) {
	s := c.Settings
	_, metrics := c.guess()
	value := s.text("progress.value")
	if value == "" && len(metrics) > 0 && len(c.Columns) > 1 {
		value = metrics[0]
	}
	if value = c.firstNumber(q, value); value == "" {
		return
	}
	v := chart(questions.Gauge)
	v.Series = []questions.Series{{Column: value}}
	goal, column := 0.0, s.text("progress.goal")
	switch {
	case column != "":
		v.Goals = []questions.Goal{{Column: &column}}
	case s.into("progress.goal", &goal) && goal > 0:
		zero := 0.0
		v.Goals, v.YMin, v.YMax = []questions.Goal{{Value: &goal}}, &zero, &goal
	}
	q.Visualization = v
	c.convertNumbers(q, value)
	text := "It is a bar that fills up to a goal in Metabase, and a gauge with a goal here."
	if len(v.Goals) == 0 {
		text = "It is a bar that fills up to a goal in Metabase, whose goal is missing or comes from another question. It is a gauge without a goal here."
	}
	q.approximate(text, "")
}

func (c *mbCard) convertRegions(q *foundQuestion) {
	s := c.Settings
	dimensions, metrics := c.guess()
	place, value := s.first("map.dimension", dimensions), s.first("map.metric", metrics)
	if place == "" || value == "" {
		q.asTable("It is not known which columns the map shows. It is a table here.", chooseChart)
		return
	}
	region := s.text("map.region")
	if region == "" {
		region = c.regionOf(place)
	}
	switch region {
	case "":
		q.asTable("Its export does not say which regions the map shows. It is a table here.", "If they are countries, choose the map of regions in the question.")
		return
	case worldCountries:
	default:
		q.asTable(noRegions, chooseChart)
		return
	}
	q.regions(place, value)
	c.convertNumbers(q, value)
	if !s.has("map.region") {
		q.approximate("Its export does not say which regions the map shows. By the column "+strconv.Quote(cut(place, 63))+", they are countries.", "")
	}
}

const worldCountries = "world_countries"

var countryName = regexp.MustCompile(`(?i)(^|[_ ])country($|[_ ])`)

// regionOf says of a map without a region what its column has, by what Metabase knows of the column or by its name. Metabase
// decides in the same way when it draws the map, but does not look at the name.
func (c *mbCard) regionOf(place string) string {
	if i := slices.IndexFunc(c.Columns, func(column mbColumn) bool { return column.Name == place }); i >= 0 {
		switch c.Columns[i].Semantic {
		case "type/Country":
			return worldCountries
		case "type/State":
			return "us_states"
		}
	}
	if countryName.MatchString(place) {
		return worldCountries
	}
	return ""
}

const noRegions = "It is a map of states or of other regions, and Plotgres has only countries. It is a table here."

// regions is a map of countries. Both products add up the rows of a country, or have one for each.
func (q *foundQuestion) regions(place, value string) {
	v := chart(questions.Regions)
	v.XColumn, v.Series, v.Combine = &place, []questions.Series{{Column: value}}, "sum"
	q.Visualization = v
}

func (c *mbCard) convertSankey(q *foundQuestion) {
	s := c.Settings
	from, to, value := s.text("sankey.source"), s.text("sankey.target"), s.text("sankey.value")
	isKnown := from != "" && to != "" && value != ""
	if dimensions, metrics := c.guess(); !isKnown && len(dimensions) >= 2 && len(metrics) > 0 {
		other := func(end string) string { // It stays empty if there is none.
			for _, name := range dimensions {
				if name != end {
					return name
				}
			}
			return ""
		}
		if from == "" {
			from = other(to)
		}
		if to == "" {
			to = other(from)
		}
		value = cmp.Or(value, metrics[0])
	}
	if from == "" || to == "" || value == "" {
		q.asTable("It is not known which columns the Sankey diagram shows. It is a table here.", chooseChart)
		return
	}
	v := chart(questions.Sankey)
	v.XColumn, v.GroupColumn, v.Series = &from, &to, []questions.Series{{Column: value}}
	q.Visualization = v
	c.convertNumbers(q, value)
	if !isKnown {
		q.approximate("Its export does not name all columns of its Sankey diagram, so Plotgres took the first ones that fit.", "Check in the settings of the chart where the flows start and end.")
	}
}

func (c *mbCard) convertBoxes(q *foundQuestion) {
	s := c.Settings
	dimensions, metrics := s.texts("graph.dimensions"), s.texts("graph.metrics")
	if len(dimensions) == 0 || len(metrics) == 0 {
		dimensions, metrics = c.guess()
	}
	if len(dimensions) == 0 || len(metrics) == 0 {
		q.asTable("It is not known which columns the box plot shows. It is a table here.", chooseChart)
		return
	}
	q.boxes(dimensions[0], metrics[0])
	c.convertNumbers(q, metrics[0])
	if len(dimensions) > 1 || len(metrics) > 1 {
		q.aboutBoxes("Its boxes are of several numbers, or are split twice. Plotgres shows one number, split by one column.")
	}
	if s.text("boxplot.whisker_type") == "min-max" {
		q.aboutBoxes("The ends of its whiskers are the lowest and the highest value in Metabase. Here, what is far from the box is an outlier.")
	}
}

// boxes is a box plot of the rows that the SQL returns. workOutBoxes has to follow once the SQL is there.
func (q *foundQuestion) boxes(group, value string) {
	v := chart(questions.Boxplot)
	v.XColumn, v.Series = &group, []questions.Series{{Column: value}}
	q.Visualization = v
}

// aboutBoxes is approximate for what counts only as long as the question stays a box plot, see workOutBoxes.
func (q *foundQuestion) aboutBoxes(text string) { q.boxNotes = append(q.boxNotes, text) }

const boxesByPostgres = "Its browser works out the boxes from all rows there. Here PostgreSQL works out the quartiles, in SQL around that of the question. What else the chart shows, such as the average, is left out."

// workOutBoxes puts the SQL for the quartiles around that of a box plot. Until then its only series is the number.
func (q *foundQuestion) workOutBoxes() {
	v := &q.Visualization
	if v.Type != questions.Boxplot || v.XColumn == nil || len(v.Series) == 0 || q.SQL == "" {
		return
	}
	q.approximate(boxesByPostgres, "Compare the boxes with those from before.")
	for _, text := range q.boxNotes {
		q.approximate(text, "")
	}
	var name string
	q.SQL, name = builder.BoxSQL(parameters.WithoutEnd(q.SQL), *v.XColumn, v.Series[0].Column)
	v.XColumn = &name
	v.Series, v.Columns = []questions.Series{}, []questions.Column{} // The table beside it has other columns now.
}

// workOutBoxes does so for all questions. A list of values has to stay what it is, so a question that gives one is a table.
func (f *found) workOutBoxes() {
	givesList := map[string]bool{}
	note := func(all []parameters.Parameter) {
		for _, p := range all {
			if p.Choices != nil && p.Choices.From == parameters.FromQuestion {
				givesList[p.Choices.QuestionID] = true
			}
		}
	}
	for _, q := range f.Questions {
		note(q.Parameters)
	}
	for _, d := range f.Dashboards {
		note(d.Filters)
	}
	for _, q := range f.Questions {
		if q.Visualization.Type == questions.Boxplot && givesList[q.ID] {
			columns := q.Visualization.Columns
			q.asTable("It is a box plot, and it also gives the values of a list. PostgreSQL would have to work out the boxes in the SQL, and the list would be gone. It is a table here.",
				"For the boxes, make another question of it, as the guide says under Box plots.")
			q.Visualization.Columns = columns
		}
		q.workOutBoxes()
	}
}
