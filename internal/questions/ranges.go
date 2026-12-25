package questions

import (
	"fmt"
	"math"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/server"
)

// maxRanges is more than anybody can tell apart on a gauge.
const maxRanges = 8

// Range is a part of a gauge, such as "Too low". It ends where the next one starts, and the last one at the highest value.
type Range struct {
	From  float64 `json:"from"`
	Label string  `json:"label"`
	// Color is one of those of the rules for cells.
	Color string `json:"color"`
}

func (v *Visualization) checkRanges(kind ChartKind) error {
	if v.Ranges == nil {
		v.Ranges = []Range{}
	}
	if len(v.Ranges) > 0 && !kind.Ranges {
		return invalidVisualization("Only a gauge can have ranges.")
	}
	if len(v.Ranges) > maxRanges {
		return invalidVisualization(fmt.Sprintf("A gauge can have at most %d ranges.", maxRanges))
	}
	for i, r := range v.Ranges {
		if math.IsNaN(r.From) || math.IsInf(r.From, 0) {
			return invalidVisualization("A range has to start at a number.")
		}
		if i > 0 && r.From <= v.Ranges[i-1].From {
			return invalidVisualization("Each range of a gauge has to start above the one before it.")
		}
		if v.YMax != nil && r.From >= *v.YMax {
			return invalidVisualization("Every range of a gauge has to start below its highest value.")
		}
		if !slices.Contains(ruleColors, r.Color) {
			return invalidVisualization("A range of a gauge has a colour that does not exist.")
		}
		if err := server.CheckLine("range_label", r.Label, 0, maxTitle); err != nil {
			return err
		}
	}
	return nil
}

func queueRanges(batch *pgx.Batch, questionID string, ranges []Range) {
	for i, r := range ranges {
		batch.Queue(`INSERT INTO plotgres.visualization_ranges (question_id, position, starts_at, label, color)
			VALUES ($1, $2, $3, $4, $5)`, questionID, i+1, r.From, r.Label, r.Color)
	}
}

// queueFindRanges reads in a batch the ranges of questions. add is that of queueFind.
func queueFindRanges(batch *pgx.Batch, ids []string, add func(id string, part func(*Question))) {
	batch.Queue(`
		SELECT question_id, starts_at, label, color
		FROM plotgres.visualization_ranges WHERE question_id = ANY (`+string(onlyThese)+`) ORDER BY question_id, position`, ids).Query(func(rows pgx.Rows) error {
		var (
			id string
			r  Range
		)
		_, err := pgx.ForEachRow(rows, []any{&id, &r.From, &r.Label, &r.Color}, func() error {
			own := r
			add(id, func(q *Question) { q.Visualization.Ranges = append(q.Visualization.Ranges, own) })
			return nil
		})
		return err
	})
}
