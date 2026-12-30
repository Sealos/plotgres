package publicapi

import (
	"net/http"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/alerts"
	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/jobs"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/runs"
	"github.com/Sealos/plotgres/internal/server"
)

// What programs make is described here, with the operations for it. The MCP server has tools for the same operations
// and describes them with the same types, so that both do the same. The rules are those of the packages that own the
// questions, the dashboards and the rest.

// source is a table with a name for this use of it, or another question.
type source struct {
	Alias      string `json:"alias,omitempty" doc:"What the columns call it. Without one, it is the name of the table, or source for a question."`
	Schema     string `json:"schema,omitempty"`
	Table      string `json:"table,omitempty"`
	QuestionID string `json:"question_id,omitempty" doc:"Another question of the kind builder on the same connection, in place of schema and table. Its columns have the names that its result has. Its parameters have their defaults, and its row_limit counts."`
}

type join struct {
	Type         builder.JoinType `json:"type" enum:"inner,left"`
	LeftAlias    string           `json:"left_alias,omitempty" doc:"The table to which this one is joined: the source, or an earlier join. Without one, it is the source."`
	Alias        string           `json:"alias,omitempty" doc:"What the columns call this table. Without one, it is the name of the table."`
	Schema       string           `json:"schema,omitempty"`
	Table        string           `json:"table,omitempty"`
	LeftColumns  []string         `json:"left_columns" doc:"Together with right_columns, pairs that must be equal."`
	RightColumns []string         `json:"right_columns"`
	List         string           `json:"list,omitempty" doc:"The name of a list that someone pasted, on the same connection, in place of schema and table."`
}

// field is a column of a table, or something inside of a JSON column.
type field struct {
	Alias       string           `json:"alias,omitempty" doc:"The table that has the column. Without one, it is the source."`
	Column      string           `json:"column,omitempty" doc:"Only the aggregate count can be without a column: then it counts rows."`
	JSONPath    []string         `json:"json_path,omitempty" doc:"The keys to a value inside a json or jsonb column. It needs json_type."`
	JSONType    builder.JSONType `json:"json_type,omitempty" enum:"text,number,boolean,date,timestamp"`
	JSONLenient bool             `json:"json_lenient,omitempty" doc:"Makes a value that does not fit json_type empty, in place of an error."`
	Formula     string           `json:"formula,omitempty" doc:"The name of a formula, in place of a column."`
}

type formula struct {
	Name     string           `json:"name" doc:"Columns, filters and later formulas use it with this name."`
	Operands []formulaOperand `json:"operands" doc:"At least two. They are worked out from the first to the last: 2 plus 3 times 4 is 20. Use another formula for parentheses."`
}

type formulaOperand struct {
	Operator builder.Arithmetic `json:"operator,omitempty" enum:"plus,minus,times,divide" doc:"Between what comes before and this one. The first one has none. Dividing by zero gives an empty value."`
	field
	Number      string `json:"number,omitempty" doc:"A fixed number, such as 1.19, in place of a column. Always a text."`
	EmptyAsZero bool   `json:"empty_as_zero,omitempty" doc:"Takes 0 for a missing value. Without it, the result is empty then."`
}

type definedColumn struct {
	field
	TimeBucket     builder.TimeBucket     `json:"time_bucket,omitempty" enum:"hour,day,week,month,quarter,year"`
	EachElement    bool                   `json:"each_element,omitempty" doc:"Makes a group for each element of an array."`
	Aggregate      builder.Aggregate      `json:"aggregate,omitempty" enum:"count,count_distinct,sum,average,minimum,maximum" doc:"If any column has one, those without form the groups."`
	WindowFunction builder.WindowFunction `json:"window_function,omitempty" enum:"running_total,change,change_percent,percent_of_total,percent_of_period,rank" doc:"Compares the aggregate with other groups."`
	Label          string                 `json:"label,omitempty" doc:"The name of the column in the result. Give one to each column that a visualization names."`
}

type condition struct {
	field
	Operator   builder.Operator `json:"operator" enum:"equals,not_equals,in,not_in,less,less_or_equal,greater,greater_or_equal,between,in_period,contains,not_contains,starts_with,ends_with,includes,not_includes,is_empty,is_not_empty"`
	Operands   []string         `json:"operands,omitempty" doc:"Always texts, such as 12.5 or 2026-01-31. between has two, in and not_in one or more, in_period a word such as last-7-days, is_empty and is_not_empty none."`
	Parameter  string           `json:"parameter,omitempty" doc:"The parameter of the question that gives the value, in place of operands. Without a value, the filter is skipped."`
	Group      int              `json:"group,omitempty" doc:"Filters with the same number, from 1, count as one: any of them must be true, or all of them with match_any."`
	List       string           `json:"list,omitempty" doc:"The name of a list that someone pasted, on the same connection. in and not_in then compare with its column list_column, in place of operands."`
	ListColumn string           `json:"list_column,omitempty"`
}

type sorting struct {
	Column     int  `json:"column" doc:"The position in columns, from 0."`
	Descending bool `json:"descending,omitempty"`
}

type definition struct {
	Source      source          `json:"source"`
	Joins       []join          `json:"joins,omitempty"`
	Formulas    []formula       `json:"formulas,omitempty" doc:"Numbers that are made of others in the same row, such as price times quantity. To calculate with sums, use this question as the source of another one."`
	Columns     []definedColumn `json:"columns,omitempty" doc:"The columns of the result. Every definition needs them, except one with a cohort or a histogram. With a box, there is at most one, which forms the groups."`
	Filters     []condition     `json:"filters,omitempty" doc:"All of them must be true, unless match_any or a group says otherwise."`
	MatchAny    bool            `json:"match_any,omitempty" doc:"One filter, or one group of them, is enough."`
	Sorts       []sorting       `json:"sorts,omitempty"`
	RowLimit    int             `json:"row_limit,omitempty"`
	FillPeriods bool            `json:"fill_periods,omitempty" doc:"Adds the periods without rows. It needs exactly one time_bucket, and an aggregate."`
	Cohort      *cohort         `json:"cohort,omitempty" doc:"Asks who comes back, in place of columns, sorts and a limit. The result has a row for each cohort and each period after it, with the columns cohort, people_in_cohort, periods_later, people, percent and is_over. Draw it with the visualization type cohort."`
	Box         *box            `json:"box,omitempty" doc:"Asks how the numbers of a column or a formula spread, one of which it needs, in place of calculations, sorts and a limit. The result has a row for each group, with the columns low, q1, median, q3, high, outliers, outlier_count and value_count. Draw it with the visualization boxplot, with the column of the groups as x_column."`
	Histogram   *histogram      `json:"histogram,omitempty" doc:"Asks how often the numbers of a column or a formula occur, one of which it needs, in place of columns, sorts and a limit. PostgreSQL counts every row in groups of equal width. The result has a row for each group that is not empty, with the columns bin_from, bin_to and value_count, and one without ends for rows without a number. Draw it with the visualization histogram."`
}

type cohort struct {
	Who     cohortColumn       `json:"who" doc:"Tells people apart, such as the customer of an order."`
	Time    cohortColumn       `json:"time" doc:"When they came. Filters on this column only choose which cohorts are shown. All others also decide what counts as the first time of someone."`
	Period  builder.TimeBucket `json:"period" enum:"week,month"`
	Periods int                `json:"periods" doc:"How many cohorts are shown, the newest ones, and how many periods of each. From 2 to 60."`
}

type box struct {
	field
}

type histogram struct {
	field
	Groups int     `json:"groups,omitempty" doc:"About how many groups there are, from 2 to 200. Their width is a round number. 20 unless you say otherwise."`
	Width  float64 `json:"width,omitempty" doc:"How wide each group is, in place of their number."`
}

type cohortColumn struct {
	Alias  string `json:"alias,omitempty" doc:"The alias of the source or of a join. Without one, it is the source."`
	Column string `json:"column"`
}

func (f field) internal(source string) builder.Field {
	if f.Alias == "" && f.Column != "" {
		f.Alias = source
	}
	return builder.Field(f)
}

func or(text, otherwise string) string {
	if text == "" {
		return otherwise
	}
	return text
}

func (d *definition) internal() *builder.Definition {
	if d == nil {
		return nil
	}
	from := or(d.Source.Alias, or(d.Source.Table, "source"))
	built := &builder.Definition{Source: builder.Source{Alias: from, Schema: d.Source.Schema, Table: d.Source.Table, QuestionID: d.Source.QuestionID}, RowLimit: d.RowLimit, FillPeriods: d.FillPeriods, MatchAny: d.MatchAny}
	for _, j := range d.Joins {
		j.LeftAlias, j.Alias = or(j.LeftAlias, from), or(j.Alias, or(j.Table, j.List))
		built.Joins = append(built.Joins, builder.Join(j))
	}
	for _, f := range d.Formulas {
		made := builder.Formula{Name: f.Name}
		for _, o := range f.Operands {
			made.Operands = append(made.Operands, builder.FormulaOperand{Operator: o.Operator, Field: o.internal(from), Number: o.Number, EmptyAsZero: o.EmptyAsZero})
		}
		built.Formulas = append(built.Formulas, made)
	}
	for _, c := range d.Columns {
		built.Columns = append(built.Columns, builder.Column{Field: c.internal(from), TimeBucket: c.TimeBucket, EachElement: c.EachElement,
			Aggregate: c.Aggregate, WindowFunction: c.WindowFunction, Label: c.Label})
	}
	if c := d.Cohort; c != nil {
		c.Who.Alias, c.Time.Alias = or(c.Who.Alias, from), or(c.Time.Alias, from)
		built.Cohort = &builder.Cohort{Who: builder.CohortColumn(c.Who), Time: builder.CohortColumn(c.Time), Period: c.Period, Periods: c.Periods}
	}
	if d.Box != nil {
		built.Box = &builder.Box{Field: d.Box.internal(from)}
	}
	if h := d.Histogram; h != nil {
		built.Histogram = &builder.Histogram{Field: h.internal(from), Groups: h.Groups, Width: h.Width}
	}
	for _, f := range d.Filters {
		built.Filters = append(built.Filters, builder.Filter{Field: f.internal(from), Operator: f.Operator, Operands: f.Operands, Parameter: f.Parameter, Group: f.Group, List: f.List, ListColumn: f.ListColumn})
	}
	for _, s := range d.Sorts {
		built.Sorts = append(built.Sorts, builder.Sort(s))
	}
	return built
}

func definitionOf(d *builder.Definition) *definition {
	if d == nil {
		return nil
	}
	shown := &definition{Source: source{d.Source.Alias, d.Source.Schema, d.Source.Table, d.Source.QuestionID}, Columns: []definedColumn{}, RowLimit: d.RowLimit, FillPeriods: d.FillPeriods, MatchAny: d.MatchAny}
	for _, j := range d.Joins {
		shown.Joins = append(shown.Joins, join(j))
	}
	for _, f := range d.Formulas {
		made := formula{Name: f.Name}
		for _, o := range f.Operands {
			made.Operands = append(made.Operands, formulaOperand{o.Operator, field(o.Field), o.Number, o.EmptyAsZero})
		}
		shown.Formulas = append(shown.Formulas, made)
	}
	for _, c := range d.Columns {
		shown.Columns = append(shown.Columns, definedColumn{field(c.Field), c.TimeBucket, c.EachElement, c.Aggregate, c.WindowFunction, c.Label})
	}
	if c := d.Cohort; c != nil {
		shown.Cohort = &cohort{Who: cohortColumn(c.Who), Time: cohortColumn(c.Time), Period: c.Period, Periods: c.Periods}
	}
	if d.Box != nil {
		shown.Box = &box{field(d.Box.Field)}
	}
	if h := d.Histogram; h != nil {
		shown.Histogram = &histogram{field(h.Field), h.Groups, h.Width}
	}
	for _, f := range d.Filters {
		shown.Filters = append(shown.Filters, condition{field(f.Field), f.Operator, f.Operands, f.Parameter, f.Group, f.List, f.ListColumn})
	}
	for _, s := range d.Sorts {
		shown.Sorts = append(shown.Sorts, sorting(s))
	}
	return shown
}

type series struct {
	Column string `json:"column" doc:"A column of the result with numbers, or for a map any column."`
	Label  string `json:"label,omitempty"`
	Color  *int   `json:"color,omitempty" doc:"A place in the palette, from 1 to 8. Without one, it is chosen."`
	AsLine bool   `json:"as_line,omitempty" doc:"Only for bar: draws this series as a line over the bars of the others."`
	// The doc is the only place where a model learns when not to use it.
	RightAxis bool `json:"right_axis,omitempty" doc:"Gives this series a second axis, on the right. Only for another unit than that of the others, such as % beside €: where lines on two axes meet says nothing. For line, area and bar. In a bar chart it needs as_line too. Set right_title and the right_number_ settings with it."`
}

type goal struct {
	Label     string   `json:"label,omitempty" doc:"What it is, such as Target. Without one it is Goal, or the name of the column."`
	Value     *float64 `json:"value,omitempty" doc:"The same number everywhere. Give either this or a column."`
	Column    *string  `json:"column,omitempty" doc:"A column of the result with the number for each place."`
	RightAxis bool     `json:"right_axis,omitempty" doc:"Whether it belongs to the right axis."`
}

type gaugeRange struct {
	From  float64 `json:"from" doc:"Where it starts. It ends where the next one starts, and the last one at y_max."`
	Label string  `json:"label,omitempty" doc:"What it means, such as Too low."`
	Color string  `json:"color" enum:"red,orange,green,blue,gray"`
}

type visualization struct {
	Type questions.ChartType `json:"type" doc:"kpi is one large number, from the first row. cohort is for a definition with a cohort: its only series is percent or people. treemap shows parts of a whole as areas of these sizes, on one level or two, and rows with the same names are added up. sunburst shows the same as rings around each other, from two to four levels: x_column, group_column and level_columns, from the middle outwards. funnel says how many are left after each step, in the order of the rows. gauge is one number between y_min and y_max, from the first row. boxplot draws a definition with a box, or SQL that returns the same columns, and has no series. histogram draws a definition with a histogram, or SQL that returns bin_from, bin_to and value_count, and has no x_column and no series. waterfall starts each bar where the one before ended: x_column has the names of the steps, in the order of the rows, and the only series has the changes, positive and negative. It adds up the total itself, so the result needs no row for it. sankey shows how much goes from the names of x_column to those of group_column, and needs both. regions colours countries by a number: x_column has their ISO codes or names."`
	// The names of columns are those of the result, so nobody checks them when a question is saved.
	XColumn         *string      `json:"x_column,omitempty" doc:"The column of the horizontal axis, of the names of a pie, of the areas of a treemap or of the first ring of a sunburst, of the steps of a funnel or a waterfall, of the countries of regions, of the names where the flows of a sankey start, of the rows of a pivot, or of the places of a map: a geometry or geography of PostGIS, GeoJSON or an encoded polyline. Every type but table, kpi, gauge, boxplot, histogram and cohort needs one, and a map can have a latitude and a longitude instead."`
	GroupColumn     *string      `json:"group_column,omitempty" doc:"Splits the values into one series for each of its values. For a pivot, it has the columns, for a map the colours, for a treemap the parts into which each area is divided, and for a sankey the names where the flows end. A sunburst needs it for its second ring."`
	LevelColumns    []string     `json:"level_columns,omitempty" doc:"Only for sunburst: up to two more columns that divide the parts further, after x_column and group_column. These are the outer rings."`
	LatitudeColumn  *string      `json:"latitude_column,omitempty" doc:"Only for map, together with longitude_column, if no column has the whole place."`
	LongitudeColumn *string      `json:"longitude_column,omitempty"`
	SizeColumn      *string      `json:"size_column,omitempty" doc:"Only for map: a column with numbers that decide how large points and how wide lines are."`
	CompareColumn   *string      `json:"compare_column,omitempty" doc:"Only for kpi: the column with the number to compare with."`
	Combine         string       `json:"combine,omitempty" enum:"none,sum,average,min,max" doc:"What becomes of several rows for the same place of a chart with groups, of a pivot or of regions. A sankey always adds them up."`
	Stacked         bool         `json:"stacked,omitempty" doc:"Only for area and bar."`
	ShowLegend      *bool        `json:"show_legend,omitempty" doc:"True unless you say otherwise."`
	ShowLabels      bool         `json:"show_labels,omitempty"`
	ShowTotals      *bool        `json:"show_totals,omitempty" doc:"The totals of a pivot, or the bar with the total at the end of a waterfall. Without it, a waterfall has one and a pivot has none."`
	XTitle          string       `json:"x_title,omitempty"`
	YTitle          string       `json:"y_title,omitempty"`
	YMin            *float64     `json:"y_min,omitempty"`
	YMax            *float64     `json:"y_max,omitempty"`
	NumberStyle     string       `json:"number_style,omitempty" enum:"auto,plain,compact,percent"`
	Decimals        *int         `json:"decimals,omitempty"`
	NumberPrefix    string       `json:"number_prefix,omitempty" doc:"Such as €."`
	NumberSuffix    string       `json:"number_suffix,omitempty"`
	DateStyle       string       `json:"date_style,omitempty" enum:"auto,iso,short,long,month,year"`
	Series          []series     `json:"series,omitempty" doc:"The columns with the values to draw. Every type but table, map, boxplot and histogram needs at least one. With group_column, only the first one counts, except on a map: there they are what people read of a place, of any type."`
	Goals           []goal       `json:"goals,omitempty" doc:"Up to 4 goals or limits, as lines across a line, area, bar or scatter chart. A gauge has at most one."`
	Ranges          []gaugeRange `json:"ranges,omitempty" doc:"Only for gauge: up to 8 parts of it, from the lowest to the highest."`

	RightTitle        string `json:"right_title,omitempty" doc:"The name of the right axis. Without one, it has the names of its series."`
	RightNumberStyle  string `json:"right_number_style,omitempty" enum:"auto,plain,compact,percent"`
	RightDecimals     *int   `json:"right_decimals,omitempty"`
	RightNumberPrefix string `json:"right_number_prefix,omitempty"`
	RightNumberSuffix string `json:"right_number_suffix,omitempty"`
	ShowShading       bool   `json:"show_shading,omitempty" doc:"Only for pivot: shades each cell by its value, as a heat map."`
	HideEvents        bool   `json:"hide_events,omitempty" doc:"Leaves out the lines of events, which charts over time show in the web app."`

	Columns []tableColumn `json:"columns,omitempty" doc:"How a table shows its columns, in this order. A column that is left out looks as usual, and follows the one before it in the result."`
}

type tableColumn struct {
	Column       string       `json:"column" doc:"The name in the result."`
	Label        string       `json:"label,omitempty" doc:"What people read in place of the name."`
	Hidden       bool         `json:"hidden,omitempty" doc:"Whoever may open the question can still read its values."`
	Width        *int         `json:"width,omitempty" doc:"In pixels, from 48 to 1200."`
	NumberStyle  string       `json:"number_style,omitempty" enum:"auto,plain,compact,percent"`
	Decimals     *int         `json:"decimals,omitempty"`
	NumberPrefix string       `json:"number_prefix,omitempty"`
	NumberSuffix string       `json:"number_suffix,omitempty"`
	DateStyle    string       `json:"date_style,omitempty" enum:"auto,iso,short,long,month,year"`
	Link         *tableLink   `json:"link,omitempty" doc:"Where the values lead."`
	Colors       []tableColor `json:"colors,omitempty" doc:"The first rule that is true for a value gives it its colour."`
}

type tableLink struct {
	Kind        questions.LinkKind `json:"kind" enum:"url,dashboard"`
	URL         string             `json:"url,omitempty" doc:"Starts with https://, http:// or /, with values of the row behind the host, as in https://example.org/{{id}}. Without it, the value of the column is the address."`
	DashboardID *string            `json:"dashboard_id,omitempty"`
	Filters     []tableFilter      `json:"filters,omitempty" doc:"The filters of the dashboard that get a value of the row."`
}

type tableFilter struct {
	FilterID *string `json:"filter_id,omitempty" doc:"The identifier of a filter of the dashboard. One that was deleted is missing, and the link does not work."`
	Column   string  `json:"column" doc:"The column with the value."`
}

type tableColor struct {
	Operator string `json:"operator" enum:"equals,not_equals,less,less_or_equal,greater,greater_or_equal,contains,is_empty"`
	Value    string `json:"value,omitempty"`
	Color    string `json:"color" enum:"red,orange,green,blue,gray"`
}

func (c tableColumn) internal() questions.Column {
	shown := questions.Column{Column: c.Column, Label: c.Label, Hidden: c.Hidden, Width: c.Width, NumberStyle: c.NumberStyle, Decimals: c.Decimals,
		NumberPrefix: c.NumberPrefix, NumberSuffix: c.NumberSuffix, DateStyle: c.DateStyle}
	if c.Link != nil {
		shown.Link = &questions.Link{Kind: c.Link.Kind, URL: c.Link.URL, DashboardID: c.Link.DashboardID}
		for _, f := range c.Link.Filters {
			shown.Link.Filters = append(shown.Link.Filters, questions.LinkFilter{FilterID: f.FilterID, Column: f.Column})
		}
	}
	for _, rule := range c.Colors {
		shown.Colors = append(shown.Colors, questions.Rule(rule))
	}
	return shown
}

func columnOf(c questions.Column) tableColumn {
	shown := tableColumn{Column: c.Column, Label: c.Label, Hidden: c.Hidden, Width: c.Width, NumberStyle: c.NumberStyle, Decimals: c.Decimals,
		NumberPrefix: c.NumberPrefix, NumberSuffix: c.NumberSuffix, DateStyle: c.DateStyle}
	if c.Link != nil {
		shown.Link = &tableLink{Kind: c.Link.Kind, URL: c.Link.URL, DashboardID: c.Link.DashboardID}
		for _, f := range c.Link.Filters {
			shown.Link.Filters = append(shown.Link.Filters, tableFilter{f.FilterID, f.Column})
		}
	}
	for _, rule := range c.Colors {
		shown.Colors = append(shown.Colors, tableColor(rule))
	}
	return shown
}

// hasTotals fills in the setting if nobody chose.
func hasTotals(kind questions.ChartType, chosen *bool) bool {
	if chosen == nil {
		return kind == questions.Waterfall
	}
	return *chosen
}

func (v visualization) internal() questions.Visualization {
	drawn := questions.Visualization{Type: v.Type, XColumn: v.XColumn, GroupColumn: v.GroupColumn, CompareColumn: v.CompareColumn, LevelColumns: v.LevelColumns, Combine: v.Combine,
		Stacked: v.Stacked, ShowLegend: v.ShowLegend == nil || *v.ShowLegend, ShowLabels: v.ShowLabels, ShowTotals: hasTotals(v.Type, v.ShowTotals), XTitle: v.XTitle, YTitle: v.YTitle,
		YMin: v.YMin, YMax: v.YMax, NumberStyle: v.NumberStyle, Decimals: v.Decimals, NumberPrefix: v.NumberPrefix, NumberSuffix: v.NumberSuffix, DateStyle: v.DateStyle,
		RightTitle: v.RightTitle, RightNumberStyle: v.RightNumberStyle, RightDecimals: v.RightDecimals, RightNumberPrefix: v.RightNumberPrefix, RightNumberSuffix: v.RightNumberSuffix,
		ShowShading: v.ShowShading, LatitudeColumn: v.LatitudeColumn, LongitudeColumn: v.LongitudeColumn, SizeColumn: v.SizeColumn, HideEvents: v.HideEvents}
	for _, s := range v.Series {
		drawn.Series = append(drawn.Series, questions.Series(s))
	}
	for _, g := range v.Goals {
		drawn.Goals = append(drawn.Goals, questions.Goal(g))
	}
	for _, r := range v.Ranges {
		drawn.Ranges = append(drawn.Ranges, questions.Range(r))
	}
	for _, c := range v.Columns {
		drawn.Columns = append(drawn.Columns, c.internal())
	}
	return drawn
}

func visualizationOf(v questions.Visualization) visualization {
	shown := visualization{Type: v.Type, XColumn: v.XColumn, GroupColumn: v.GroupColumn, CompareColumn: v.CompareColumn, LevelColumns: v.LevelColumns, Combine: v.Combine,
		Stacked: v.Stacked, ShowLegend: &v.ShowLegend, ShowLabels: v.ShowLabels, XTitle: v.XTitle, YTitle: v.YTitle,
		YMin: v.YMin, YMax: v.YMax, NumberStyle: v.NumberStyle, Decimals: v.Decimals, NumberPrefix: v.NumberPrefix, NumberSuffix: v.NumberSuffix, DateStyle: v.DateStyle,
		RightTitle: v.RightTitle, RightNumberStyle: v.RightNumberStyle, RightDecimals: v.RightDecimals, RightNumberPrefix: v.RightNumberPrefix, RightNumberSuffix: v.RightNumberSuffix,
		ShowShading: v.ShowShading, LatitudeColumn: v.LatitudeColumn, LongitudeColumn: v.LongitudeColumn, SizeColumn: v.SizeColumn, HideEvents: v.HideEvents}
	if v.ShowTotals != hasTotals(v.Type, nil) {
		shown.ShowTotals = &v.ShowTotals
	}
	for _, s := range v.Series {
		shown.Series = append(shown.Series, series(s))
	}
	for _, g := range v.Goals {
		shown.Goals = append(shown.Goals, goal(g))
	}
	for _, r := range v.Ranges {
		shown.Ranges = append(shown.Ranges, gaugeRange(r))
	}
	for _, c := range v.Columns {
		shown.Columns = append(shown.Columns, columnOf(c))
	}
	return shown
}

// orTable is how a question is shown if nobody says it.
func (v *visualization) orTable() questions.Visualization {
	if v == nil {
		return questions.Visualization{Type: questions.Table}
	}
	return v.internal()
}

type choice struct {
	Value string `json:"value"`
	Label string `json:"label" doc:"What people read. It can be the same."`
}

type dependency struct {
	On     string `json:"on" doc:"The name of another parameter, or of another filter for a list of a filter."`
	Target string `json:"target" doc:"The column of the table that has its value, or the parameter of the question that gets it."`
}

// choices are the values that people can choose from.
type choices struct {
	From         parameters.ChoicesFrom `json:"from" enum:"none,values,column,question" doc:"Where the values come from. none takes the list away."`
	Only         bool                   `json:"only,omitempty" doc:"Refuses every other value."`
	Values       []choice               `json:"values,omitempty" doc:"For values."`
	ConnectionID string                 `json:"connection_id,omitempty" doc:"For column, and only for a filter of a dashboard. A question has its own."`
	Schema       string                 `json:"schema,omitempty" doc:"For column."`
	Table        string                 `json:"table,omitempty" doc:"For column."`
	QuestionID   string                 `json:"question_id,omitempty" doc:"For question. Its first column has the values, and the second one what people read, unless you name others."`
	ValueColumn  string                 `json:"value_column,omitempty" doc:"For column it is needed."`
	LabelColumn  string                 `json:"label_column,omitempty"`
	DependsOn    []dependency           `json:"depends_on,omitempty" doc:"Makes the list shorter by what is chosen elsewhere."`
}

func (c *choices) internal() *parameters.Choices {
	if c == nil {
		return nil
	}
	list := &parameters.Choices{From: c.From, Only: c.Only, ConnectionID: c.ConnectionID, Schema: c.Schema, Table: c.Table, QuestionID: c.QuestionID,
		ValueColumn: c.ValueColumn, LabelColumn: c.LabelColumn}
	for _, v := range c.Values {
		list.Values = append(list.Values, parameters.Choice(v))
	}
	for _, d := range c.DependsOn {
		list.DependsOn = append(list.DependsOn, parameters.Dependency(d))
	}
	return list
}

// choicesOf is nil if the person may use the list, and not know where it comes from.
func choicesOf(list *parameters.Choices) *choices {
	if list == nil || list.Hidden {
		return nil
	}
	shown := &choices{From: list.From, Only: list.Only, ConnectionID: list.ConnectionID, Schema: list.Schema, Table: list.Table, QuestionID: list.QuestionID,
		ValueColumn: list.ValueColumn, LabelColumn: list.LabelColumn}
	for _, v := range list.Values {
		shown.Values = append(shown.Values, choice(v))
	}
	for _, d := range list.DependsOn {
		shown.DependsOn = append(shown.DependsOn, dependency(d))
	}
	return shown
}

type newQuestion struct {
	ConnectionID  string         `json:"connection_id"`
	Name          string         `json:"name"`
	Description   string         `json:"description,omitempty" doc:"What it is for, and how it computes something."`
	SQL           *string        `json:"sql,omitempty" doc:"One SELECT statement of PostgreSQL. {{name}} is the value of a parameter, and [[ AND country = {{country}} ]] is left out while it has none. Give either this or a definition."`
	Definition    *definition    `json:"definition,omitempty" doc:"A question that is built without SQL. People can change it without SQL later."`
	Parameters    []parameter    `json:"parameters,omitempty" doc:"Declares each parameter that the SQL or the definition uses."`
	Visualization *visualization `json:"visualization,omitempty" doc:"How the result is drawn. Without one, it is a table."`
	FolderID      string         `json:"folder_id" doc:"The identifier of a folder, or personal for the personal folder. In a folder, everybody with access to the connection sees it."`
	Tags          []string       `json:"tags,omitempty"`
}

func (in newQuestion) draft() questions.Draft {
	return questions.Draft{ConnectionID: in.ConnectionID, Name: in.Name, Description: in.Description, SQL: in.SQL, Definition: in.Definition.internal(),
		Parameters: internalParameters(in.Parameters), Visualization: in.Visualization.orTable(), FolderID: in.FolderID, Tags: in.Tags}
}

type questionChange struct {
	Version       int            `json:"version" doc:"The version that you read. If there is a newer one, the answer is 409."`
	Name          *string        `json:"name,omitempty"`
	Description   *string        `json:"description,omitempty"`
	Tags          *[]string      `json:"tags,omitempty" doc:"All of them."`
	SQL           *string        `json:"sql,omitempty" doc:"Only for a question of the kind sql. Needs the scope sql:run too."`
	Definition    *definition    `json:"definition,omitempty" doc:"All of it. Only for a question of the kind builder. Needs the scope sql:run too."`
	Parameters    *[]parameter   `json:"parameters,omitempty" doc:"All of them. One that keeps its name keeps its list of values, unless it has choices. Needs the scope sql:run too."`
	Visualization *visualization `json:"visualization,omitempty" doc:"All of it: what is left out gets its usual value."`
}

// Exported for the MCP server, whose tools take the same.
type (
	Dashboard       = dashboard
	Choices         = choices
	NewQuestion     = newQuestion
	QuestionChange  = questionChange
	NewDashboard    = newDashboard
	DashboardChange = dashboardChange
	NewFolder       = newFolder
	Moving          = moving
	Schedule        = schedule
	NewAlert        = newAlert
	SQLRun          = sqlRun
)

// Question returns a question.
func (s *Service) Question(r *http.Request, id string) (question, error) {
	q, err := s.questions.Get(r, id)
	return s.questionOf(q), err
}

// CreateQuestion saves a new question.
func (s *Service) CreateQuestion(r *http.Request, in NewQuestion) (question, error) {
	q, err := s.questions.Create(r, in.draft())
	return s.questionOf(q), err
}

// ChangeQuestion edits a question.
func (s *Service) ChangeQuestion(r *http.Request, id string, in QuestionChange) (question, error) {
	edit := questions.Edit{Version: in.Version, Name: in.Name, Description: in.Description, Tags: in.Tags, SQL: in.SQL, Definition: in.Definition.internal()}
	if in.Parameters != nil {
		declared := internalParameters(*in.Parameters)
		edit.Parameters = &declared
	}
	if in.Visualization != nil {
		drawn := in.Visualization.internal()
		edit.Visualization = &drawn
	}
	q, err := s.questions.Change(r, id, edit)
	return s.questionOf(q), err
}

// AskFor is what a program runs without saving it.
func AskFor(connectionID string, in SQLRun) runs.Ask {
	return runs.Ask{ConnectionID: connectionID, SQL: in.SQL, Definition: in.Definition.internal(), Parameters: unsavedParameters(in.Parameters), Values: in.Values}
}

// unsavedParameters are those of something that is not saved, so there are no lists from before. A list from nothing is
// then no list.
func unsavedParameters(given []parameter) []parameters.Parameter {
	declared := internalParameters(given)
	for i, p := range declared {
		declared[i].Choices = p.Choices.Instead(nil)
	}
	return declared
}

// trial is a question that a program tries before it saves it.
type trial struct {
	ConnectionID  string            `json:"connection_id"`
	SQL           *string           `json:"sql,omitempty" doc:"As in create_question."`
	Definition    *definition       `json:"definition,omitempty" doc:"As in create_question, in place of sql."`
	Parameters    []parameter       `json:"parameters,omitempty" doc:"As in create_question."`
	Values        parameters.Values `json:"values,omitempty" doc:"Values of the parameters by name, always as text. What is left out has its default."`
	Visualization *visualization    `json:"visualization,omitempty" doc:"As in create_question. The answer says if it names a column that the result does not have."`

	// What says nothing about the result is checked too, so that the arguments of create_question fit.
	Name        string   `json:"name,omitempty" doc:"As in create_question. It and the next ones change nothing about the result. Whether the folder exists is only checked when the question is saved."`
	Description string   `json:"description,omitempty"`
	FolderID    string   `json:"folder_id,omitempty"`
	Tags        []string `json:"tags,omitempty"`
}

// Trial is exported as the types above.
type Trial = trial

// Ask returns what to run, or what CreateQuestion would refuse, as far as that can be known without the database.
func (t trial) Ask() (runs.Ask, error) {
	draft := newQuestion{ConnectionID: t.ConnectionID, Name: t.Name, Description: t.Description, SQL: t.SQL, Definition: t.Definition, Parameters: t.Parameters,
		Visualization: t.Visualization, FolderID: t.FolderID, Tags: t.Tags}.draft()
	id, err := access.ParseID(t.ConnectionID)
	if err == nil {
		err = draft.Check()
	}
	ask := runs.Ask{ConnectionID: id, Definition: draft.Definition, Parameters: unsavedParameters(t.Parameters), Values: t.Values}
	if draft.SQL != nil {
		ask.SQL = *draft.SQL
	}
	return ask, err
}

// HasSameUnits is whether two axes only seem to be needed.
func (t trial) HasSameUnits() bool {
	return t.Visualization != nil && t.Visualization.internal().HasSameUnits()
}

// Columns are the names that the visualization needs in the result.
func (t trial) Columns() []string {
	if t.Visualization == nil {
		return nil
	}
	v := t.Visualization.internal()
	names := v.UsedColumns()
	for _, c := range v.Columns {
		names = append(names, c.Column)
	}
	return names
}

type cardPlace struct {
	X      int `json:"x" doc:"The first of the 12 columns, from 0."`
	Y      int `json:"y" doc:"The first row, from 0. If you send a place, all cards move up as far as they can, and none covers another one."`
	Width  int `json:"width" doc:"In columns."`
	Height int `json:"height" doc:"In rows."`
}

// cardSize is how programs place a card.
type cardSize struct {
	Width  dashboards.Width  `json:"width,omitempty" enum:"quarter,third,half,two_thirds,three_quarters,full" doc:"How much of the width of the dashboard it takes. Cards flow from the left to the right as words do, so two of half are side by side. Without it, a KPI card takes a quarter, any other question half, and a text all."`
	Height dashboards.Height `json:"height,omitempty" enum:"small,medium,large"`
	Place  *cardPlace        `json:"place,omitempty" doc:"Exactly where it is, in place of width and height. Usually these two are enough."`
}

func (s cardSize) internal() dashboards.Size {
	size := dashboards.Size{Width: s.Width, Height: s.Height}
	if s.Place != nil {
		place := dashboards.Place(*s.Place)
		size.Place = &place
	}
	return size
}

type newCard struct {
	QuestionID *string `json:"question_id,omitempty" doc:"Shows this question. Give either this or a text."`
	Text       *string `json:"text,omitempty" doc:"Shows this text, in Markdown: # headings, lists, **bold**, *italic*, code between backticks, and [links](https://example.com) to http, https, mailto and pages of Plotgres such as /dashboards/ and an identifier."`
	TextFormat *string `json:"text_format,omitempty" enum:"markdown,plain" doc:"Of a text. It is markdown unless you say plain, which shows every character as it is."`
	Title      string  `json:"title,omitempty" doc:"Without one, a question has its name."`
	Tab        string  `json:"tab,omitempty" doc:"The name of its tab. Without one, it is on the first tab, if there are any."`
	cardSize
	Parameters map[string]string `json:"parameters,omitempty" doc:"For each parameter of the question that a filter gives its value, the name of the filter, such as {\"country\": \"country\"}. The types of both must be the same."`
}

type cardChange struct {
	ID    string  `json:"id"`
	Title *string `json:"title,omitempty"`
	Text  *string `json:"text,omitempty"`

	TextFormat *string `json:"text_format,omitempty" enum:"markdown,plain" doc:"Of a text. What was written before there was any formatting is plain. Send markdown to format it."`
	Tab        *string `json:"tab,omitempty" doc:"The name of the tab to which it moves, below the cards that are there."`
	cardSize
	Parameters *map[string]string `json:"parameters,omitempty" doc:"All of them: for each parameter of the question that a filter gives its value, the name of the filter."`
}

type newDashboard struct {
	Name           string    `json:"name"`
	Description    string    `json:"description,omitempty"`
	RefreshSeconds *int      `json:"refresh_seconds,omitempty" doc:"How often it runs its questions again while someone looks at it, from 10. Without it, it does not."`
	Filters        []filter  `json:"filters,omitempty" doc:"Inputs for the whole dashboard. A filter does nothing until a card names it in parameters."`
	Tabs           []string  `json:"tabs,omitempty" doc:"The names of its tabs, in their order. Most dashboards need none. With tabs, only the open one runs its questions, and the filters are for all of them."`
	Cards          []newCard `json:"cards,omitempty" doc:"In the order in which people read them."`
	FolderID       string    `json:"folder_id" doc:"The identifier of a folder, or personal for the personal folder. In a folder, everybody sees it. A private question can only be on a private dashboard."`
	Tags           []string  `json:"tags,omitempty"`
}

type dashboardChange struct {
	Version        int       `json:"version" doc:"The version that you read. If there is a newer one, the answer is 409."`
	Name           *string   `json:"name,omitempty"`
	Description    *string   `json:"description,omitempty"`
	Tags           *[]string `json:"tags,omitempty" doc:"All of them."`
	RefreshSeconds *int      `json:"refresh_seconds,omitempty" doc:"0 for never."`
	SetFilters     []filter  `json:"set_filters,omitempty" doc:"Adds filters. One with the name of a filter that is there takes its place, and stays connected to the cards."`
	RemoveFilters  []string  `json:"remove_filters,omitempty" doc:"The names of filters to remove."`
	AddCards       []newCard `json:"add_cards,omitempty" doc:"They come below the others."`

	RenameTabs map[string]string `json:"rename_tabs,omitempty" doc:"The new names of tabs, by their names now. Everything else in the same change uses the new ones."`
	Tabs       *[]string         `json:"tabs,omitempty" doc:"The names of all tabs, in their order: it adds, orders and removes them. A tab that is removed must have no cards, so move them with change_cards in the same change. The first tabs of a dashboard take all of its cards onto the first one. An empty list puts all cards onto one page again."`

	ChangeCards []cardChange `json:"change_cards,omitempty" doc:"Changes cards, by their identifiers. What is left out stays."`
	RemoveCards []string     `json:"remove_cards,omitempty" doc:"The identifiers of cards to remove. Their questions stay."`
	OrderCards  []string     `json:"order_cards,omitempty" doc:"The identifiers of cards in a new order. All cards get new places, so none of change_cards can have a place, and those that are not named come after these. New cards have no identifier yet, so they need a second change."`
}

func (f filter) internal() dashboards.FilterDraft {
	return dashboards.FilterDraft{Name: f.Name, Label: f.Label, Type: f.Type, DefaultValue: f.DefaultValue, Multiple: f.Multiple, DefaultValues: f.DefaultValues, Choices: f.Choices.internal()}
}

func internalFilters(given []filter) []dashboards.FilterDraft {
	drafts := make([]dashboards.FilterDraft, len(given))
	for i, f := range given {
		drafts[i] = f.internal()
	}
	return drafts
}

func internalCards(given []newCard) []dashboards.CardDraft {
	drafts := make([]dashboards.CardDraft, len(given))
	for i, c := range given {
		drafts[i] = dashboards.CardDraft{QuestionID: c.QuestionID, Text: c.Text, Format: (*dashboards.Format)(c.TextFormat), Title: c.Title, Tab: c.Tab, Size: c.internal(), Parameters: c.Parameters}
	}
	return drafts
}

// Dashboard returns a dashboard.
func (s *Service) Dashboard(r *http.Request, id string) (dashboard, error) {
	d, err := s.dashboards.Get(r, id)
	return s.dashboardOf(d), err
}

// CreateDashboard saves a new dashboard.
func (s *Service) CreateDashboard(r *http.Request, in NewDashboard) (dashboard, error) {
	d, err := s.dashboards.Create(r, dashboards.Draft{Name: in.Name, Description: in.Description, RefreshSeconds: in.RefreshSeconds,
		Filters: internalFilters(in.Filters), Tabs: in.Tabs, Cards: internalCards(in.Cards), FolderID: in.FolderID, Tags: in.Tags})
	return s.dashboardOf(d), err
}

// ChangeDashboard edits a dashboard.
func (s *Service) ChangeDashboard(r *http.Request, id string, in DashboardChange) (dashboard, error) {
	edit := dashboards.Edit{Version: in.Version, Name: in.Name, Description: in.Description, Tags: in.Tags, RefreshSeconds: in.RefreshSeconds,
		SetFilters: internalFilters(in.SetFilters), RemoveFilters: in.RemoveFilters, RenameTabs: in.RenameTabs, Tabs: in.Tabs, AddCards: internalCards(in.AddCards), RemoveCards: in.RemoveCards, Order: in.OrderCards}
	for _, c := range in.ChangeCards {
		edit.ChangeCards = append(edit.ChangeCards, dashboards.CardEdit{ID: c.ID, Title: c.Title, Text: c.Text, Format: (*dashboards.Format)(c.TextFormat), Tab: c.Tab, Size: c.internal(), Parameters: c.Parameters})
	}
	d, err := s.dashboards.Change(r, id, edit)
	return s.dashboardOf(d), err
}

type folder struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	ParentID *string `json:"parent_id" doc:"The folder in which it is. Null only for the one at the top."`
}

type folderList struct {
	Folders []folder `json:"folders"`
}

type newFolder struct {
	Name     string  `json:"name"`
	ParentID *string `json:"parent_id,omitempty" doc:"The folder in which it is made. Without one, it is at the top."`
}

// Folders returns all folders of the team.
func (s *Service) Folders(r *http.Request) ([]folder, error) {
	found, err := s.library.Folders(r.Context())
	shown := make([]folder, len(found))
	for i, f := range found {
		shown[i] = folder(f)
	}
	return shown, err
}

// CreateFolder makes a folder.
func (s *Service) CreateFolder(r *http.Request, in NewFolder) (folder, error) {
	made, err := s.library.CreateFolder(r, in.Name, in.ParentID)
	return folder(made), err
}

type itemReference struct {
	Kind library.Kind `json:"kind" enum:"question,dashboard"`
	ID   string       `json:"id"`
}

type moving struct {
	Items         []itemReference `json:"items"`
	FolderID      string          `json:"folder_id" doc:"The identifier of a folder, or personal for the personal folder. To move something out of the personal folder shows it to everybody who may use its connection. What others depend on does not move into it."`
	WithQuestions bool            `json:"with_questions,omitempty" doc:"Moves the private questions on private dashboards along."`
}

// Move puts questions and dashboards into a folder.
func (s *Service) Move(r *http.Request, in Moving) error {
	items := make([]library.Reference, len(in.Items))
	for i, item := range in.Items {
		items[i] = library.Reference(item)
	}
	return s.library.Move(r, items, in.FolderID, in.WithQuestions)
}

type schedule struct {
	Frequency       jobs.Frequency `json:"frequency" enum:"interval,daily,weekly,monthly"`
	IntervalMinutes int            `json:"interval_minutes,omitempty" doc:"Only for interval, from 5 to 1440."`
	Time            string         `json:"time,omitempty" doc:"The time of day, such as 08:30, for every frequency but interval."`
	Weekdays        []int          `json:"weekdays,omitempty" doc:"Only for weekly: from 1 for Monday to 7 for Sunday."`
	MonthDay        int            `json:"month_day,omitempty" doc:"Only for monthly. A shorter month has it on its last day."`
	TimeZone        string         `json:"time_zone,omitempty" doc:"The time zone of the time, such as Europe/Rome."`
}

type scheduleState struct {
	Schedule  *schedule  `json:"schedule" doc:"Null if there is none."`
	Owner     *named     `json:"owner" doc:"The person whose access it uses."`
	NextRunAt *time.Time `json:"next_run_at"`
	StoredAt  *time.Time `json:"stored_at" doc:"From when the stored result is."`
}

// QuestionSchedule returns when a question runs by itself.
func (s *Service) QuestionSchedule(r *http.Request, id string) (scheduleState, error) {
	found, err := s.results.Get(r, id)
	state := scheduleState{NextRunAt: found.NextRunAt}
	if found.Schedule != nil {
		shown := schedule(*found.Schedule)
		state.Schedule = &shown
	}
	if found.Owner != nil {
		state.Owner = &named{found.Owner.ID, found.Owner.Name}
	}
	if found.Result != nil {
		state.StoredAt = &found.Result.At
	}
	return state, err
}

// ScheduleQuestion says when a question runs by itself.
func (s *Service) ScheduleQuestion(r *http.Request, id string, in Schedule) (scheduleState, error) {
	if _, err := s.results.Put(r, id, jobs.Schedule(in)); err != nil {
		return scheduleState{}, err
	}
	return s.QuestionSchedule(r, id)
}

type alertCondition struct {
	Kind     alerts.ConditionKind `json:"kind" enum:"above,below,outside,rows,no_rows,failure" doc:"above, below and outside compare a number in the first row, or in the latest one with latest_by. rows and no_rows look at whether there are any, and failure at whether the question fails."`
	Column   string               `json:"column,omitempty" doc:"The column with the number, for the first three kinds."`
	LatestBy string               `json:"latest_by,omitempty" doc:"A column of dates or times. The row with the latest one up to now is compared, in place of the first row. Use it for values over time, because their first row is often the oldest."`
	Lower    *string              `json:"lower,omitempty" doc:"A number as a text, for below and outside."`
	Upper    *string              `json:"upper,omitempty" doc:"A number as a text, for above and outside."`
}

type repetition struct {
	Kind         alerts.Repeat `json:"kind" enum:"once,every_check,after_pause" doc:"once tells you when it begins and when it is over."`
	PauseMinutes int           `json:"pause_minutes,omitempty" doc:"Only for after_pause, from 5."`
}

type newAlert struct {
	Name      string         `json:"name"`
	Condition alertCondition `json:"condition"`
	Schedule  schedule       `json:"schedule" doc:"When it looks."`
	Repeat    *repetition    `json:"repeat,omitempty" doc:"How often it tells you. Without it, once."`
	Email     bool           `json:"email,omitempty" doc:"Sends an email to the address of your account. Without it, the alert is only shown in Plotgres. A token can make no alert for others."`
	Value     bool           `json:"value,omitempty" doc:"Whether the email has the value too."`
}

type alert struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Condition alertCondition `json:"condition"`
	Schedule  schedule       `json:"schedule"`
	State     *alerts.State  `json:"state" enum:"normal,triggered,failed" doc:"Null before the first check."`
	NextRunAt time.Time      `json:"next_run_at"`
	URL       string         `json:"url" doc:"The address of the page with your alerts. If the server has no PLOTGRES_PUBLIC_URL, it is only the path."`
}

type alertList struct {
	Alerts []alert `json:"alerts"`
}

func (s *Service) alertOf(a alerts.Alert) alert {
	return alert{a.ID, a.Name, alertCondition(a.Condition), schedule(a.Schedule), a.State, a.NextRunAt, s.public.To("/alerts")}
}

// CreateAlert makes an alert for the person of the token.
func (s *Service) CreateAlert(r *http.Request, questionID string, in NewAlert) (alert, error) {
	draft := alerts.Draft{Name: in.Name, Condition: alerts.Condition(in.Condition), Schedule: jobs.Schedule(in.Schedule), Repeat: alerts.Repetition{Kind: alerts.Once}, ByEmail: in.Email, WithValue: in.Value}
	if in.Repeat != nil {
		draft.Repeat = alerts.Repetition(*in.Repeat)
	}
	made, err := s.alerts.Create(r, questionID, draft)
	return s.alertOf(made), err
}

// Alerts returns the alerts of the person of the token on a question.
func (s *Service) Alerts(r *http.Request, questionID string) ([]alert, error) {
	found, err := s.alerts.OnQuestion(r, questionID)
	shown := make([]alert, len(found))
	for i, a := range found {
		shown[i] = s.alertOf(a)
	}
	return shown, err
}

// on answers with what do returns about the item in the path. in has the body, unless it is a GET.
func on[In, Out any](s *Service, status int, do func(*http.Request, string, In) (Out, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in In
		if r.Method != http.MethodGet && !server.ReadJSON(w, r, &in) {
			return
		}
		id, err := access.PathID(r, "id")
		var out Out
		if err == nil {
			out, err = do(r, id, in)
		}
		s.answer(w, r, status, out, err)
	}
}

// with is on without an item in the path.
func with[In, Out any](s *Service, status int, do func(*http.Request, In) (Out, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in In
		if r.Method != http.MethodGet && !server.ReadJSON(w, r, &in) {
			return
		}
		out, err := do(r, in)
		s.answer(w, r, status, out, err)
	}
}

// read is an operation that needs nothing but the identifier.
func read[Out any](do func(*http.Request, string) (Out, error)) func(*http.Request, string, struct{}) (Out, error) {
	return func(r *http.Request, id string, _ struct{}) (Out, error) { return do(r, id) }
}

func (s *Service) listFolders(r *http.Request, _ struct{}) (folderList, error) {
	found, err := s.Folders(r)
	return folderList{found}, err
}

func (s *Service) listAlerts(r *http.Request, id string) (alertList, error) {
	found, err := s.Alerts(r, id)
	return alertList{found}, err
}

func (s *Service) move(w http.ResponseWriter, r *http.Request) {
	var in moving
	if !server.ReadJSON(w, r, &in) {
		return
	}
	if err := s.Move(r, in); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
