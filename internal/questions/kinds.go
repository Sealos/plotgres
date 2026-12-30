package questions

import (
	"slices"
	"strings"

	"github.com/Sealos/plotgres/internal/builder"
)

// ChartType says how a result is drawn.
type ChartType string

// The values are the ones stored in the metadata database.
const (
	Table   ChartType = "table"
	Line    ChartType = "line"
	Area    ChartType = "area"
	Bar     ChartType = "bar"
	Pie     ChartType = "pie"
	Scatter ChartType = "scatter"
	KPI     ChartType = "kpi"
	Pivot   ChartType = "pivot"
	Map     ChartType = "map"
	Cohort  ChartType = "cohort"
	Funnel  ChartType = "funnel"
	Gauge   ChartType = "gauge"
	Boxplot ChartType = "boxplot"
	Regions ChartType = "regions"

	Histogram ChartType = "histogram"
	Sankey    ChartType = "sankey"
	Waterfall ChartType = "waterfall"
	Treemap   ChartType = "treemap"
	Sunburst  ChartType = "sunburst"
)

// ChartKind is what the server has to know of a ChartType. Everything that differs between them is here, and nothing
// else lists them. web/src/charts/kinds.ts is the same for the web app, and web/src/charts/kinds.json has the facts that
// the tests of both check. docs/development.md says how to add one.
type ChartKind struct {
	Type ChartType `json:"type"`
	// Places is whether an x_column says where the values are. A table shows every column, and a key figure is a single number.
	Places bool `json:"places"`
	// Whole is whether it can do without an x_column, and then shows all rows as one.
	Whole bool `json:"whole"`
	// Located is whether its places are on the Earth. They can also be in a latitude_column and a longitude_column, and a
	// size_column can say how large they are. Its series are what is read of a place: of any type, or none at all.
	Located bool `json:"located"`
	// Groups is whether a group_column can split the values.
	Groups bool `json:"groups"`
	// Levels is how many columns can divide its values, each inside the parts of the one before: the x_column, the group_column and
	// then the level_columns. It is 0 if its groups are something else.
	Levels int `json:"levels"`
	// Flows is whether its values go from its x_column to its group_column, so that it needs both.
	Flows bool `json:"flows"`
	// Compares is whether it shows the number of a compare_column.
	Compares bool `json:"compares"`
	// Axes is whether the values are along a vertical axis, which can have goals.
	Axes bool `json:"axes"`
	// Stacks is whether its series can be stacked.
	Stacks bool `json:"stacks"`
	// Lines is whether some of its series can be drawn as lines instead.
	Lines bool `json:"lines"`
	// SecondAxis is whether some of its series can have a vertical axis of their own, on the right.
	SecondAxis bool `json:"second_axis"`
	// Shades is whether its cells can be shaded by their value.
	Shades bool `json:"shades"`
	// Ranges is whether it shows one number between y_min and y_max, which can be divided into ranges and have one goal.
	Ranges bool `json:"ranges"`
	// InOrder is whether its places have an order, so that dates among them make a time series of it.
	InOrder bool `json:"in_order"`
	// Series is how many series it draws at most, or 0 for all of them. With groups, a kind with axes draws one.
	Series int `json:"series"`
	// Rows is how many rows it draws at most, or 0 for all of them.
	Rows int `json:"rows"`
	// Reads are the columns that it always draws, by their names. A visualization does not name them, and needs no series if
	// they have the values.
	Reads []string `json:"reads,omitempty"`
	// Report is what a report by email adds to the rows, or has in their place.
	Report ReportForm `json:"report"`
	// Picture is whether a report also has a picture of it, see internal/reports/picture.go.
	Picture bool `json:"picture"`
	// Small is whether a quarter of the width of a dashboard is enough.
	Small bool `json:"small"`
}

// ReportForm is how a report by email shows a chart. A picture can stand beside it, see
// ChartKind.Picture. This is what can be read without one.
type ReportForm string

// Without a form, there are only the rows.
const (
	ReportRows   ReportForm = "rows"
	ReportFigure ReportForm = "figure"
	ReportTrend  ReportForm = "trend"
	ReportBars   ReportForm = "bars"
	// ReportShares are bars with the largest first.
	ReportShares ReportForm = "shares"
)

// drawnSeries is how many series a chart draws at most: the colours that can be told apart.
const drawnSeries = 8

// chartKinds are in the order in which people read them.
var chartKinds = []ChartKind{
	{Type: Table, Report: ReportRows},
	{Type: Line, Places: true, Groups: true, Axes: true, SecondAxis: true, InOrder: true, Series: drawnSeries, Report: ReportTrend, Picture: true},
	{Type: Area, Places: true, Groups: true, Axes: true, Stacks: true, SecondAxis: true, InOrder: true, Series: drawnSeries, Report: ReportTrend, Picture: true},
	{Type: Bar, Places: true, Groups: true, Axes: true, Stacks: true, Lines: true, SecondAxis: true, InOrder: true, Series: drawnSeries, Report: ReportBars, Picture: true},
	{Type: Pie, Places: true, Series: 1, Report: ReportShares, Picture: true},
	{Type: Treemap, Places: true, Groups: true, Levels: 2, Series: 1, Report: ReportShares, Picture: true},
	{Type: Sunburst, Places: true, Groups: true, Levels: 4, Series: 1, Report: ReportShares, Picture: true},
	{Type: Scatter, Places: true, Groups: true, Axes: true, InOrder: true, Series: drawnSeries, Report: ReportRows},
	{Type: KPI, Compares: true, Series: 1, Rows: 1, Report: ReportFigure, Small: true},
	{Type: Pivot, Places: true, Groups: true, Shades: true, InOrder: true, Report: ReportRows},
	{Type: Map, Places: true, Located: true, Groups: true, Report: ReportRows},
	{Type: Cohort, Series: 1, Reads: builder.CohortColumns(), Report: ReportRows},
	{Type: Funnel, Places: true, Series: 1, Report: ReportBars, Picture: true},
	{Type: Gauge, Ranges: true, Series: 1, Rows: 1, Report: ReportFigure, Picture: true, Small: true},
	{Type: Boxplot, Places: true, Whole: true, Reads: builder.BoxColumns(), Report: ReportRows, Picture: true},
	{Type: Histogram, Reads: builder.BinColumns(), Report: ReportRows, Picture: true},
	{Type: Sankey, Places: true, Groups: true, Flows: true, Series: 1, Report: ReportRows, Picture: true},
	{Type: Waterfall, Places: true, InOrder: true, Series: 1, Report: ReportRows, Picture: true},
	{Type: Regions, Places: true, Series: 1, Report: ReportBars, Picture: true},
}

// moreLevels is how many level_columns it can have.
func (k ChartKind) moreLevels() int { return max(k.Levels-2, 0) }

// Rings is whether it is only drawn with at least two levels.
func (k ChartKind) Rings() bool { return k.moreLevels() > 0 }

// ChartKinds returns all kinds.
func ChartKinds() []ChartKind { return slices.Clone(chartKinds) }

// Kind describes a type. That of an unknown one has none of the properties.
func (t ChartType) Kind() ChartKind {
	if i := slices.IndexFunc(chartKinds, func(k ChartKind) bool { return k.Type == t }); i >= 0 {
		return chartKinds[i]
	}
	return ChartKind{Type: t}
}

// ChartTypes returns the names of all kinds.
func ChartTypes() []string {
	names := make([]string, len(chartKinds))
	for i, k := range chartKinds {
		names[i] = string(k.Type)
	}
	return names
}

// typesInWords is "a, b or c".
func typesInWords() string {
	names := ChartTypes()
	last := len(names) - 1
	return strings.Join(names[:last], ", ") + " or " + names[last]
}
