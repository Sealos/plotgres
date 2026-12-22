package questions

import (
	"context"
	"fmt"
	"slices"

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
)

const (
	maxSeries     = 50
	maxColumnName = 63 // PostgreSQL cuts longer ones.
)

// Visualization names result columns. Whether the result has them is only known
// after running the query.
type Visualization struct {
	Type ChartType `json:"type"`
	// XColumn has the positions, or the names of the slices of a pie.
	XColumn *string `json:"x_column"`
	// GroupColumn splits the values into one series for each of its values.
	GroupColumn *string  `json:"group_column"`
	Stacked     bool     `json:"stacked"`
	ShowLegend  bool     `json:"show_legend"`
	ShowLabels  bool     `json:"show_labels"`
	Series      []Series `json:"series"`
}

// Series is a result column with values to draw.
type Series struct {
	Column string `json:"column"`
	Label  string `json:"label"`
	// Color is a place in the palette, from 1 to 8, or nil for an automatic one.
	Color *int `json:"color"`
}

const visualizationColumns = "v.type, v.x_column, v.group_column, v.stacked, v.show_legend, v.show_labels"

// fields are in the order of visualizationColumns.
func (v *Visualization) fields() []any {
	return []any{&v.Type, &v.XColumn, &v.GroupColumn, &v.Stacked, &v.ShowLegend, &v.ShowLabels}
}

func (v Visualization) validate() error {
	invalid := func(message string) error { return server.Invalid("invalid_visualization", message) }
	if !slices.Contains([]ChartType{Table, Line, Area, Bar, Pie, Scatter}, v.Type) {
		return invalid("The type of a visualization must be table, line, area, bar, pie or scatter.")
	}
	if v.Type == Table {
		if v.XColumn != nil || v.GroupColumn != nil || len(v.Series) > 0 {
			return invalid("A table shows every column, so it has no axis and no series.")
		}
	} else if v.XColumn == nil || len(v.Series) == 0 {
		return invalid("A chart needs a column for its axis and at least one with values.")
	}
	if v.Stacked && v.Type != Area && v.Type != Bar {
		return invalid("Only areas and bars can be stacked.")
	}
	if len(v.Series) > maxSeries {
		return invalid(fmt.Sprintf("A chart can have at most %d series.", maxSeries))
	}
	var columns []string
	for _, column := range []*string{v.XColumn, v.GroupColumn} {
		if column != nil {
			columns = append(columns, *column)
		}
	}
	for _, series := range v.Series {
		columns = append(columns, series.Column)
		if err := server.CheckLine("series_label", series.Label, 0, 200); err != nil {
			return err
		}
		if series.Color != nil && (*series.Color < 1 || *series.Color > 8) {
			return invalid("The colour of a series must be from 1 to 8.")
		}
	}
	for _, column := range columns {
		if err := server.CheckText("column", column, 1, maxColumnName); err != nil {
			return err
		}
	}
	return nil
}

func (v Visualization) queue(batch *pgx.Batch, questionID string) {
	batch.Queue("DELETE FROM plotgres.visualizations WHERE question_id = $1", questionID)
	batch.Queue(`INSERT INTO plotgres.visualizations (question_id, type, x_column, group_column, stacked, show_legend, show_labels)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, questionID, v.Type, v.XColumn, v.GroupColumn, v.Stacked, v.ShowLegend, v.ShowLabels)
	for i, series := range v.Series {
		batch.Queue(`INSERT INTO plotgres.visualization_series (question_id, position, column_name, label, color)
			VALUES ($1, $2, $3, $4, $5)`, questionID, i+1, series.Column, series.Label, series.Color)
	}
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
