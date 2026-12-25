package questions

import (
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/server"
)

// maxGoals is more than anybody can tell apart in a small chart.
const maxGoals = 4

// Goal is a line across a chart, such as a target or a limit.
type Goal struct {
	// Label is empty for "Goal", or for the name of the column.
	Label string `json:"label"`
	// Value is the same everywhere. A goal has either this or a Column of the result.
	Value  *float64 `json:"value"`
	Column *string  `json:"column"`
	// RightAxis is whether it belongs to the second axis.
	RightAxis bool `json:"right_axis"`
}

// HasRightAxis reports whether a series uses the second axis.
func (v Visualization) HasRightAxis() bool {
	return slices.ContainsFunc(v.Series, func(s Series) bool { return s.RightAxis })
}

// HasSameUnits reports whether there are two axes for numbers that are written the same way. Then one axis would compare
// them, and two only pretend to.
func (v Visualization) HasSameUnits() bool {
	return v.HasRightAxis() && v.NumberPrefix == v.RightNumberPrefix && v.NumberSuffix == v.RightNumberSuffix &&
		(v.NumberStyle == "percent") == (v.RightNumberStyle == "percent")
}

func (v *Visualization) checkAxes() error {
	kind := v.Type.Kind()
	left := false
	for i, s := range v.Series {
		// One that is not drawn does not count, as in placeSeries in web/src/charts/axes.ts.
		left = left || !s.RightAxis && (kind.Series == 0 || i < kind.Series)
		switch {
		case s.AsLine && !kind.Lines:
			return invalidVisualization("Only a series of a bar chart can be drawn as a line instead.")
		case s.RightAxis && !kind.SecondAxis:
			return invalidVisualization("Only lines, areas and bars can have a second axis.")
		case s.RightAxis && kind.Lines && !s.AsLine:
			// Bars side by side look as if their heights could be compared.
			return invalidVisualization("In a bar chart, a series on the right axis has to be drawn as a line. Set as_line too.")
		case (s.AsLine || s.RightAxis) && v.GroupColumn != nil:
			return invalidVisualization("A chart with groups draws all of them in the same way, and on the same axis.")
		}
	}
	if v.HasRightAxis() && !left {
		return invalidVisualization("At least one series that is drawn has to be on the left axis.")
	}
	if v.ShowShading && !kind.Shades {
		return invalidVisualization("Only a pivot table can have shaded cells.")
	}
	return errors.Join(v.checkGoals(kind), v.checkRanges(kind))
}

// goals is how many a kind can have.
func (k ChartKind) goals() int {
	switch {
	case k.Axes:
		return maxGoals
	case k.Ranges:
		return 1
	}
	return 0
}

func (v *Visualization) checkGoals(kind ChartKind) error {
	if len(v.Goals) > 0 && kind.goals() == 0 {
		return invalidVisualization("Only a chart with axes and a gauge can have goals.")
	}
	if len(v.Goals) > kind.goals() {
		return invalidVisualization(fmt.Sprintf("A chart can have at most %d goals, and a gauge one.", maxGoals))
	}
	for _, goal := range v.Goals {
		if (goal.Value == nil) == (goal.Column == nil) {
			return invalidVisualization("A goal needs either a value or a column.")
		}
		if goal.RightAxis && !v.HasRightAxis() {
			return invalidVisualization("A goal can only be on the right axis if a series is there too.")
		}
		if goal.Column != nil {
			if err := server.CheckText("column", *goal.Column, 1, maxColumnName); err != nil {
				return err
			}
		}
		if err := server.CheckLine("goal_label", goal.Label, 0, maxTitle); err != nil {
			return err
		}
	}
	return nil
}

func queueGoals(batch *pgx.Batch, questionID string, goals []Goal) {
	for i, goal := range goals {
		batch.Queue(`INSERT INTO plotgres.visualization_goals (question_id, position, label, value, column_name, right_axis)
			VALUES ($1, $2, $3, $4, $5, $6)`, questionID, i+1, goal.Label, goal.Value, goal.Column, goal.RightAxis)
	}
}

// queueFindGoals reads in a batch the goals of questions. add is that of queueFind.
func queueFindGoals(batch *pgx.Batch, ids []string, add func(id string, part func(*Question))) {
	batch.Queue(`
		SELECT question_id, label, value, column_name, right_axis
		FROM plotgres.visualization_goals WHERE question_id = ANY (`+string(onlyThese)+`) ORDER BY question_id, position`, ids).Query(func(rows pgx.Rows) error {
		_, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (struct{}, error) {
			var (
				id   string
				goal Goal
			)
			err := row.Scan(&id, &goal.Label, &goal.Value, &goal.Column, &goal.RightAxis)
			add(id, func(q *Question) { q.Visualization.Goals = append(q.Visualization.Goals, goal) })
			return struct{}{}, err
		})
		return err
	})
}
