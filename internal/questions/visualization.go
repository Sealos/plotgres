package questions

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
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
)

// The values of the settings that are a choice. The first one is the default.
var (
	chartTypes   = []ChartType{Table, Line, Area, Bar, Pie, Scatter, KPI, Pivot}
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
	// XColumn has the positions, the names of the slices of a pie or the rows of a pivot table.
	XColumn *string `json:"x_column"`
	// GroupColumn splits the values into one series for each of its values. In a
	// pivot table these are the columns.
	GroupColumn *string `json:"group_column"`
	// CompareColumn has the number that a KPI card compares its own with.
	CompareColumn *string `json:"compare_column"`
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
	// Columns are the settings of the table, which a question also has beside a chart.
	Columns []Column `json:"columns"`
}

// drawnSeries is how many series a chart draws at most. A pivot table has all of them.
const drawnSeries = 8

// Drawn returns the visualization with only those of its columns that a chart of its type draws, and with those
// settings of a table that are for everybody.
// prepareChart in web/src/charts/model.ts decides that, so both have to change
// together. web/src/charts/drawnCases.json has examples that the tests of both check.
func (v Visualization) Drawn() Visualization {
	most := drawnSeries
	switch v.Type {
	case KPI:
		v.XColumn, v.GroupColumn, most = nil, nil, 1
	case Pie:
		v.GroupColumn, most = nil, 1
	case Pivot:
		most = len(v.Series)
	case Table, Line, Area, Bar, Scatter:
		if v.GroupColumn != nil {
			most = 1
		}
	}
	if v.Type != KPI {
		v.CompareColumn = nil
	}
	v.Series = v.Series[:min(most, len(v.Series))]
	if v.Type == Table {
		v.Columns = v.columnsForVisitors()
	} else {
		v.Columns = []Column{}
	}
	return v
}

// DrawnRows returns how many rows of a result are drawn at most, or 0 for all of them. A key figure is
// from the first row, and so is the number that it is compared with.
func (v Visualization) DrawnRows() int {
	if v.Type == KPI {
		return 1
	}
	return 0
}

// Series is a result column with values to draw.
type Series struct {
	Column string `json:"column"`
	Label  string `json:"label"`
	// Color is a place in the palette, from 1 to 8, or nil for an automatic one.
	Color *int `json:"color"`
}

const visualizationColumns = `v.type, v.x_column, v.group_column, v.compare_column, v.combine, v.stacked, v.show_legend, v.show_labels, v.show_totals,
	v.x_title, v.y_title, v.y_min, v.y_max, v.number_style, v.decimals, v.number_prefix, v.number_suffix, v.date_style`

// fields are in the order of visualizationColumns.
func (v *Visualization) fields() []any {
	return []any{&v.Type, &v.XColumn, &v.GroupColumn, &v.CompareColumn, &v.Combine, &v.Stacked, &v.ShowLegend, &v.ShowLabels, &v.ShowTotals,
		&v.XTitle, &v.YTitle, &v.YMin, &v.YMax, &v.NumberStyle, &v.Decimals, &v.NumberPrefix, &v.NumberSuffix, &v.DateStyle}
}

func invalidVisualization(message string) error {
	return server.Invalid("invalid_visualization", message)
}

// validate also fills in the settings that are left out.
func (v *Visualization) validate() error {
	if !slices.Contains(chartTypes, v.Type) {
		return invalidVisualization("The type of a visualization must be table, line, area, bar, pie, scatter, kpi or pivot.")
	}
	return errors.Join(v.checkColumns(), v.checkSeries(), v.checkSettings(), v.CheckTable())
}

func (v *Visualization) checkColumns() error {
	switch v.Type {
	case Table:
		if v.XColumn != nil || v.GroupColumn != nil || len(v.Series) > 0 {
			return invalidVisualization("A table shows every column, so it has no axis and no series.")
		}
	case KPI:
		if v.XColumn != nil || v.GroupColumn != nil || len(v.Series) == 0 {
			return invalidVisualization("A KPI card needs a column with its value, and has no axis and no groups.")
		}
	case Line, Area, Bar, Pie, Scatter, Pivot:
		if v.XColumn == nil || len(v.Series) == 0 {
			return invalidVisualization("A chart needs a column for its axis and at least one with values.")
		}
	}
	if v.CompareColumn != nil && v.Type != KPI {
		return invalidVisualization("Only a KPI card compares its value with another one.")
	}
	if v.Stacked && v.Type != Area && v.Type != Bar {
		return invalidVisualization("Only areas and bars can be stacked.")
	}
	for _, column := range []*string{v.XColumn, v.GroupColumn, v.CompareColumn} {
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
		return invalidVisualization("The vertical axis must start below its end.")
	}
	return errors.Join(
		checkFormat(&v.NumberStyle, &v.DateStyle, v.Decimals, v.NumberPrefix, v.NumberSuffix),
		server.CheckLine("axis_title", v.XTitle, 0, maxTitle),
		server.CheckLine("axis_title", v.YTitle, 0, maxTitle),
	)
}

// checkFormat validates how numbers and dates are written, in a chart or in a column of a table.
func checkFormat(numbers, dates *string, decimals *int, prefix, suffix string) error {
	if err := errors.Join(checkChoice("number_style", numbers, numberStyles), checkChoice("date_style", dates, dateStyles)); err != nil {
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
			show_totals, x_title, y_title, y_min, y_max, number_style, decimals, number_prefix, number_suffix, date_style)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)`,
		questionID, v.Type, v.XColumn, v.GroupColumn, v.CompareColumn, v.Combine, v.Stacked, v.ShowLegend, v.ShowLabels,
		v.ShowTotals, v.XTitle, v.YTitle, v.YMin, v.YMax, v.NumberStyle, v.Decimals, v.NumberPrefix, v.NumberSuffix, v.DateStyle)
	for i, series := range v.Series {
		batch.Queue(`INSERT INTO plotgres.visualization_series (question_id, position, column_name, label, color)
			VALUES ($1, $2, $3, $4, $5)`, questionID, i+1, series.Column, series.Label, series.Color)
	}
	queueColumns(batch, questionID, v.Columns)
}

func findSeries(ctx context.Context, db access.DB, ids []string, found map[string]Question) error {
	rows, _ := db.Query(ctx, `
		SELECT question_id, column_name, label, color
		FROM plotgres.visualization_series WHERE question_id = ANY ($1) ORDER BY question_id, position`, ids)
	var id string
	var series Series
	_, err := pgx.ForEachRow(rows, []any{&id, &series.Column, &series.Label, &series.Color}, func() error {
		if q, ok := found[id]; ok {
			q.Visualization.Series = append(q.Visualization.Series, series)
			found[id] = q
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("find series: %w", err)
	}
	return nil
}
