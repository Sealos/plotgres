package questions

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/server"
)

// The values of the settings that are a choice. The first one is the default.
var (
	combinations = []string{"none", "sum", "average", "min", "max"}
	numberStyles = []string{"auto", "plain", "compact", "percent"}
	dateStyles   = []string{"auto", "iso", "short", "long", "month", "year"}
)

const (
	maxSeries     = 50
	maxColumnName = 63 // PostgreSQL cuts longer ones.
	maxTitle      = 100
	maxUnit       = 20
	maxDecimals   = 10
)

// Visualization names result columns. Whether the result has them is only known
// after running the query.
type Visualization struct {
	Type ChartType `json:"type"`
	// XColumn has the positions, the names of the slices of a pie or the rows of a pivot table, or the
	// places of a map.
	XColumn *string `json:"x_column"`
	// GroupColumn splits the values into one series for each of its values. In a
	// pivot table these are the columns, on a map the colours, and in a treemap or a sunburst the parts of each part.
	GroupColumn *string `json:"group_column"`
	// LevelColumns divide the parts of a sunburst further, after XColumn and GroupColumn.
	LevelColumns []string `json:"level_columns"`
	// CompareColumn has the number that a KPI card compares its own with.
	CompareColumn *string `json:"compare_column"`
	// LatitudeColumn and LongitudeColumn have the places of a map that has none in XColumn, and SizeColumn how
	// large they are drawn. The series of a map are what is shown of a place, and can be of any type.
	LatitudeColumn  *string `json:"latitude_column"`
	LongitudeColumn *string `json:"longitude_column"`
	SizeColumn      *string `json:"size_column"`
	// Combine says what becomes of several rows for the same place of a grouped chart or a pivot table.
	Combine    string `json:"combine"`
	Stacked    bool   `json:"stacked"`
	ShowLegend bool   `json:"show_legend"`
	ShowLabels bool   `json:"show_labels"`
	ShowTotals bool   `json:"show_totals"`
	XTitle     string `json:"x_title"`
	YTitle     string `json:"y_title"`
	// YMin and YMax are nil if the values decide.
	YMin        *float64 `json:"y_min"`
	YMax        *float64 `json:"y_max"`
	NumberStyle string   `json:"number_style"`
	// Decimals is nil for as many as the values have.
	Decimals     *int     `json:"decimals"`
	NumberPrefix string   `json:"number_prefix"`
	NumberSuffix string   `json:"number_suffix"`
	DateStyle    string   `json:"date_style"`
	Series       []Series `json:"series"`
	// Goals are lines across the chart.
	Goals []Goal `json:"goals"`
	// Ranges divide a gauge between YMin and YMax. Without YMin or YMax, the number decides about that end.
	Ranges []Range `json:"ranges"`
	// These are for the second axis, which is there if a series uses it.
	RightTitle        string `json:"right_title"`
	RightNumberStyle  string `json:"right_number_style"`
	RightDecimals     *int   `json:"right_decimals"`
	RightNumberPrefix string `json:"right_number_prefix"`
	RightNumberSuffix string `json:"right_number_suffix"`
	// ShowShading colours the cells of a pivot table by their value.
	ShowShading bool `json:"show_shading"`
	// HideEvents leaves out the lines that say what happened, which only a chart over time has.
	HideEvents bool `json:"hide_events"`
	// Columns are the settings of the table, which a question also has beside a chart.
	Columns []Column `json:"columns"`
}

// Drawn returns the visualization with only those of its columns that a chart of its type draws, and with those
// settings of a table that are for everybody.
// prepareChart in web/src/charts/model.ts decides that, so both have to change
// together. web/src/charts/drawnCases.json has examples that the tests of both check.
func (v Visualization) Drawn() Visualization {
	kind := v.Type.Kind()
	if !kind.Places {
		v.XColumn = nil
	}
	if !kind.Located {
		v.LatitudeColumn, v.LongitudeColumn, v.SizeColumn = nil, nil, nil
	}
	if !kind.Groups {
		v.GroupColumn = nil
	}
	if v.GroupColumn == nil {
		v.LevelColumns = nil
	}
	v.LevelColumns = append([]string{}, v.LevelColumns[:min(kind.moreLevels(), len(v.LevelColumns))]...)
	if !kind.Compares {
		v.CompareColumn = nil
	}
	most := kind.Series
	if kind.Axes && v.GroupColumn != nil {
		most = 1
	}
	if most > 0 {
		v.Series = v.Series[:min(most, len(v.Series))]
	}
	v.Goals = v.Goals[:min(kind.goals(), len(v.Goals))]
	if v.Type == Table {
		v.Columns = v.columnsForVisitors()
	} else {
		v.Columns = []Column{}
	}
	return v
}

// DrawnRows returns how many rows of a result are drawn at most, or 0 for all of them. A key figure is
// from the first row, and so is the number that it is compared with. So is a chart without the names of its places.
func (v Visualization) DrawnRows() int {
	if kind := v.Type.Kind(); !kind.Whole || v.XColumn != nil {
		return kind.Rows
	}
	return 1
}

// FitsCohorts reports whether a chart of the result of a builder.Cohort gives every cohort and period a mark of its own.
// Percents of different cohorts cannot be added up, and no single number stands for all. fitsCohorts in
// web/src/charts/cohorts.ts is the same.
func (v Visualization) FitsCohorts() bool {
	if v.Type == Table || v.Type == Cohort {
		return true
	}
	kind := v.Type.Kind()
	is := func(column *string, name string) bool { return column != nil && *column == name }
	areInPlace := is(v.XColumn, builder.CohortLater) && is(v.GroupColumn, builder.CohortStart) ||
		v.Type == Pivot && is(v.XColumn, builder.CohortStart) && is(v.GroupColumn, builder.CohortLater)
	return kind.Groups && !kind.Located && kind.Series != 1 && areInPlace && !v.Stacked && (v.Type != Pivot || !v.ShowTotals)
}

// IsForVisitors reports whether somebody without an account gets a column of the result with this name, if there is one.
func (v Visualization) IsForVisitors(column string) bool {
	if v.Type == Table {
		return !slices.ContainsFunc(v.Columns, func(c Column) bool { return c.Column == column && c.Hidden })
	}
	return slices.Contains(v.Drawn().UsedColumns(), column)
}

// UsedColumns returns the names of the columns of the result that the visualization names.
func (v Visualization) UsedColumns() []string {
	var names []string
	for _, name := range []*string{v.XColumn, v.GroupColumn, v.CompareColumn, v.LatitudeColumn, v.LongitudeColumn, v.SizeColumn} {
		if name != nil {
			names = append(names, *name)
		}
	}
	names = append(names, v.LevelColumns...)
	names = append(names, v.Type.Kind().Reads...)
	for _, s := range v.Series {
		names = append(names, s.Column)
	}
	for _, goal := range v.Goals {
		if goal.Column != nil {
			names = append(names, *goal.Column)
		}
	}
	return names
}

// Series is a result column with values to draw.
type Series struct {
	Column string `json:"column"`
	Label  string `json:"label"`
	// Color is a place in the palette, from 1 to 8, or nil for an automatic one.
	Color *int `json:"color"`
	// AsLine draws it as a line over the bars of the others.
	AsLine bool `json:"as_line"`
	// RightAxis gives it the second axis.
	RightAxis bool `json:"right_axis"`
}

const visualizationColumns = `v.type, v.x_column, v.group_column, v.compare_column, v.combine, v.stacked, v.show_legend, v.show_labels, v.show_totals,
	v.x_title, v.y_title, v.y_min, v.y_max, v.number_style, v.decimals, v.number_prefix, v.number_suffix, v.date_style,
	v.right_title, v.right_number_style, v.right_decimals, v.right_number_prefix, v.right_number_suffix, v.show_shading,
	v.latitude_column, v.longitude_column, v.size_column, v.hide_events, v.level_columns`

// fields are in the order of visualizationColumns.
func (v *Visualization) fields() []any {
	return []any{&v.Type, &v.XColumn, &v.GroupColumn, &v.CompareColumn, &v.Combine, &v.Stacked, &v.ShowLegend, &v.ShowLabels, &v.ShowTotals,
		&v.XTitle, &v.YTitle, &v.YMin, &v.YMax, &v.NumberStyle, &v.Decimals, &v.NumberPrefix, &v.NumberSuffix, &v.DateStyle,
		&v.RightTitle, &v.RightNumberStyle, &v.RightDecimals, &v.RightNumberPrefix, &v.RightNumberSuffix, &v.ShowShading,
		&v.LatitudeColumn, &v.LongitudeColumn, &v.SizeColumn, &v.HideEvents, &v.LevelColumns}
}

func invalidVisualization(message string) error {
	return server.Invalid("invalid_visualization", message)
}

// validate also fills in the settings that are left out.
func (v *Visualization) validate() error {
	if !slices.Contains(ChartTypes(), string(v.Type)) {
		return invalidVisualization("The type of a visualization must be " + typesInWords() + ".")
	}
	return errors.Join(v.checkColumns(), v.checkSeries(), v.checkSettings(), v.checkAxes(), v.CheckTable())
}

func (v *Visualization) checkColumns() error {
	kind := v.Type.Kind()
	switch {
	case v.Type == Table:
		if v.XColumn != nil || v.GroupColumn != nil || len(v.Series) > 0 {
			return invalidVisualization("A table shows every column, so it has no axis and no series.")
		}
	case v.Type == Cohort:
		shown := []string{builder.CohortPercent, builder.CohortPeople}
		if v.XColumn != nil || v.GroupColumn != nil || len(v.Series) != 1 || !slices.Contains(shown, v.Series[0].Column) {
			return invalidVisualization("Cohorts show one value, percent or people, and have no axis and no groups.")
		}
	case v.Type == Histogram:
		if v.XColumn != nil || v.GroupColumn != nil || len(v.Series) > 0 {
			return invalidVisualization("A histogram has no axis, no groups and no series: it draws the columns " + strings.Join(kind.Reads, ", ") + ".")
		}
	case !kind.Places:
		if v.XColumn != nil || v.GroupColumn != nil || len(v.Series) == 0 {
			if kind.Ranges {
				return invalidVisualization("A gauge needs a column with its value, and has no axis and no groups.")
			}
			return invalidVisualization("A KPI card needs a column with its value, and has no axis and no groups.")
		}
	case kind.Located:
		if (v.XColumn != nil) == (v.LatitudeColumn != nil) || (v.LatitudeColumn != nil) != (v.LongitudeColumn != nil) {
			return invalidVisualization("A map needs either a column with its places, or one with the latitude and one with the longitude.")
		}
	case v.Type == Boxplot:
		if len(v.Series) > 0 {
			return invalidVisualization("A box plot has no series: it draws the columns " + strings.Join(kind.Reads, ", ") + ".")
		}
	case kind.Rings() && (v.XColumn == nil || v.GroupColumn == nil || len(v.Series) == 0):
		return invalidVisualization("A sunburst needs a column for each of its first two rings, and one with the sizes.")
	case kind.Flows && (v.XColumn == nil || v.GroupColumn == nil || len(v.Series) == 0):
		return invalidVisualization("A Sankey diagram needs a column that says where its flows start, one that says where they end, and one with their values.")
	case v.Type == Treemap && (v.XColumn == nil || len(v.Series) == 0):
		return invalidVisualization("A treemap needs a column that names its areas, and one with their sizes.")
	case v.XColumn == nil || len(v.Series) == 0:
		return invalidVisualization("A chart needs a column for its axis and at least one with values.")
	}
	if !kind.Located && (v.LatitudeColumn != nil || v.LongitudeColumn != nil || v.SizeColumn != nil) {
		return invalidVisualization("Only a map has a latitude, a longitude and a size.")
	}
	if v.GroupColumn != nil && !kind.Groups && v.Type != Pie { // A pie ignores them.
		return invalidVisualization("Only lines, areas, bars, dots, treemaps, sunbursts, pivot tables, maps and Sankey diagrams have groups.")
	}
	if v.LevelColumns == nil {
		v.LevelColumns = []string{}
	}
	if len(v.LevelColumns) > kind.moreLevels() {
		return invalidVisualization("Only a sunburst has level_columns, and at most two: with x_column and group_column, these are four rings.")
	}
	for _, column := range v.LevelColumns {
		if err := server.CheckText("column", column, 1, maxColumnName); err != nil {
			return err
		}
	}
	if v.CompareColumn != nil && !kind.Compares {
		return invalidVisualization("Only a KPI card compares its value with another one.")
	}
	if v.Stacked && !kind.Stacks {
		return invalidVisualization("Only areas and bars can be stacked.")
	}
	for _, column := range []*string{v.XColumn, v.GroupColumn, v.CompareColumn, v.LatitudeColumn, v.LongitudeColumn, v.SizeColumn} {
		if column != nil {
			if err := server.CheckText("column", *column, 1, maxColumnName); err != nil {
				return err
			}
		}
	}
	return nil
}

func (v *Visualization) checkSeries() error {
	if len(v.Series) > maxSeries {
		return invalidVisualization(fmt.Sprintf("A chart can have at most %d series.", maxSeries))
	}
	for _, series := range v.Series {
		if series.Color != nil && (*series.Color < 1 || *series.Color > 8) {
			return invalidVisualization("The colour of a series must be from 1 to 8.")
		}
		if err := server.CheckText("column", series.Column, 1, maxColumnName); err != nil {
			return err
		}
		if err := server.CheckLine("series_label", series.Label, 0, 200); err != nil {
			return err
		}
	}
	return nil
}

func (v *Visualization) checkSettings() error {
	if err := checkChoice("combine", &v.Combine, combinations); err != nil {
		return err
	}
	if v.YMin != nil && v.YMax != nil && *v.YMin >= *v.YMax {
		return invalidVisualization("The lowest value of an axis or a gauge must be below the highest.")
	}
	return errors.Join(
		checkFormat(&v.NumberStyle, &v.DateStyle, v.Decimals, v.NumberPrefix, v.NumberSuffix),
		server.CheckLine("axis_title", v.XTitle, 0, maxTitle),
		server.CheckLine("axis_title", v.YTitle, 0, maxTitle),
		server.CheckLine("axis_title", v.RightTitle, 0, maxTitle),
		checkNumberFormat("right_number_style", &v.RightNumberStyle, v.RightDecimals, v.RightNumberPrefix, v.RightNumberSuffix),
	)
}

// checkFormat validates how numbers and dates are written, in a chart or in a column of a table.
func checkFormat(numbers, dates *string, decimals *int, prefix, suffix string) error {
	return errors.Join(checkNumberFormat("number_style", numbers, decimals, prefix, suffix), checkChoice("date_style", dates, dateStyles))
}

// checkNumberFormat is also for the second axis, whose style is a setting with another name.
func checkNumberFormat(name string, style *string, decimals *int, prefix, suffix string) error {
	if err := checkChoice(name, style, numberStyles); err != nil {
		return err
	}
	if decimals != nil && (*decimals < 0 || *decimals > maxDecimals) {
		return invalidVisualization(fmt.Sprintf("The decimals must be from 0 to %d.", maxDecimals))
	}
	return errors.Join(server.CheckLine("number_unit", prefix, 0, maxUnit), server.CheckLine("number_unit", suffix, 0, maxUnit))
}

// checkChoice also fills in the first choice if there is none.
func checkChoice(name string, value *string, allowed []string) error {
	if *value == "" {
		*value = allowed[0]
	}
	if !slices.Contains(allowed, *value) {
		return invalidVisualization(fmt.Sprintf("The setting %s must be one of: %s.", name, strings.Join(allowed, ", ")))
	}
	return nil
}

func (v *Visualization) queue(batch *pgx.Batch, questionID string) {
	batch.Queue("DELETE FROM plotgres.visualizations WHERE question_id = $1", questionID)
	batch.Queue(`INSERT INTO plotgres.visualizations (question_id, type, x_column, group_column, compare_column, combine, stacked, show_legend, show_labels,
			show_totals, x_title, y_title, y_min, y_max, number_style, decimals, number_prefix, number_suffix, date_style,
			right_title, right_number_style, right_decimals, right_number_prefix, right_number_suffix, show_shading,
			latitude_column, longitude_column, size_column, hide_events, level_columns)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25, $26, $27, $28, $29, $30)`,
		questionID, v.Type, v.XColumn, v.GroupColumn, v.CompareColumn, v.Combine, v.Stacked, v.ShowLegend, v.ShowLabels,
		v.ShowTotals, v.XTitle, v.YTitle, v.YMin, v.YMax, v.NumberStyle, v.Decimals, v.NumberPrefix, v.NumberSuffix, v.DateStyle,
		v.RightTitle, v.RightNumberStyle, v.RightDecimals, v.RightNumberPrefix, v.RightNumberSuffix, v.ShowShading,
		v.LatitudeColumn, v.LongitudeColumn, v.SizeColumn, v.HideEvents, v.LevelColumns)
	for i, series := range v.Series {
		batch.Queue(`INSERT INTO plotgres.visualization_series (question_id, position, column_name, label, color, as_line, right_axis)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, questionID, i+1, series.Column, series.Label, series.Color, series.AsLine, series.RightAxis)
	}
	queueGoals(batch, questionID, v.Goals)
	queueRanges(batch, questionID, v.Ranges)
	queueColumns(batch, questionID, v.Columns)
}
