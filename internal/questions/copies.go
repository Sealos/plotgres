package questions

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

// Copies are questions that Duplicate made together, by the identifiers of their originals.
type Copies map[string]string

// Connect makes the copies read each other where their originals do, also for lists of values. It comes after all of them are
// made, so their order does not matter. What was not copied stays what they read, if everybody may see it who sees the copy.
func (c Copies) Connect(ctx context.Context, tx pgx.Tx) error {
	if len(c) == 0 {
		return nil
	}
	originals := slices.Sorted(maps.Keys(c))
	copied := make([]string, len(originals))
	for i, id := range originals {
		copied[i] = c[id]
	}
	for _, change := range []string{
		`UPDATE plotgres.builder_sources b SET source_question_id = c.copy FROM unnest($1::uuid[], $2::uuid[]) AS c (original, copy)
			WHERE b.source_question_id = c.original AND b.question_id = ANY ($2::uuid[])`,
		`UPDATE plotgres.choice_lists l SET list_question_id = c.copy FROM unnest($1::uuid[], $2::uuid[]) AS c (original, copy)
			WHERE l.list_question_id = c.original AND l.question_id = ANY ($2::uuid[])`,
	} {
		if _, err := tx.Exec(ctx, change, originals, copied); err != nil {
			return fmt.Errorf("let copies of questions read each other: %w", err)
		}
	}
	return library.CheckReaders(ctx, tx, server.CurrentUser(ctx), copied...)
}

// LeadTo makes the links of the copies that lead to a dashboard lead to its copy, with the filters that have the same names
// there. A link that sets a filter which the copy does not have stays as it is: without the filter, it would show more than
// it says.
func (c Copies) LeadTo(ctx context.Context, tx pgx.Tx, original, copied string) error {
	if len(c) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `
		WITH moved AS (
			UPDATE plotgres.visualization_columns c SET link_dashboard_id = $3
			WHERE c.question_id = ANY ($1::uuid[]) AND c.link_dashboard_id = $2 AND NOT EXISTS (
				SELECT FROM plotgres.visualization_column_filters l JOIN plotgres.dashboard_filters f ON f.id = l.filter_id
				WHERE l.question_id = c.question_id AND l.column_position = c.position
					AND NOT EXISTS (SELECT FROM plotgres.dashboard_filters n WHERE n.dashboard_id = $3 AND n.name = f.name))
			RETURNING c.question_id, c.position)
		UPDATE plotgres.visualization_column_filters l SET filter_id = n.id
		FROM moved, plotgres.dashboard_filters f, plotgres.dashboard_filters n
		WHERE l.question_id = moved.question_id AND l.column_position = moved.position AND f.id = l.filter_id AND n.dashboard_id = $3 AND n.name = f.name`,
		slices.Collect(maps.Values(c)), original, copied)
	if err != nil {
		return fmt.Errorf("let the links of copies lead to the copy: %w", err)
	}
	return nil
}
