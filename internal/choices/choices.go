// Package choices stores the lists of values that people can choose from, for the parameters of
// questions and the filters of dashboards. The package runs loads what they have.
package choices

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/parameters"
)

// Key is what a list belongs to: a parameter of a question by the identifier of the question and
// its name, or a filter by its identifier.
type Key struct{ QuestionID, Parameter, FilterID string }

// OfQuestions returns the lists of the parameters of these questions.
func OfQuestions(ctx context.Context, db access.DB, ids ...string) (map[Key]*parameters.Choices, error) {
	return find(ctx, db, "question_id = ANY ($1)", ids)
}

// OfDashboard returns the lists of the filters of a dashboard.
func OfDashboard(ctx context.Context, db access.DB, id string) (map[Key]*parameters.Choices, error) {
	return find(ctx, db, ofDashboard, id)
}

const ofDashboard = "filter_id IN (SELECT id FROM plotgres.dashboard_filters WHERE dashboard_id = $1)"

// QueueOfQuestions is OfQuestions in a batch. The lists are in the result once the batch was read. Its transaction
// has to be a snapshot, or have locked the questions.
func QueueOfQuestions(batch *pgx.Batch, ids ...string) map[Key]*parameters.Choices {
	return queue(batch, "question_id = ANY ($1)", ids)
}

// QueueOfDashboard is the same for OfDashboard.
func QueueOfDashboard(batch *pgx.Batch, id string) map[Key]*parameters.Choices {
	return queue(batch, ofDashboard, id)
}

func find(ctx context.Context, db access.DB, condition string, arg any) (map[Key]*parameters.Choices, error) {
	batch := &pgx.Batch{}
	found := queue(batch, condition, arg)
	if err := db.SendBatch(ctx, batch).Close(); err != nil {
		return nil, fmt.Errorf("find lists of values: %w", err)
	}
	return found, nil
}

// queue reads the lists for which a condition is true, which is a constant of this package.
func queue(batch *pgx.Batch, condition string, arg any) map[Key]*parameters.Choices {
	found, byID := map[Key]*parameters.Choices{}, map[string]*parameters.Choices{}
	batch.Queue(`
		SELECT id::text, coalesce(question_id::text, ''), coalesce(parameter_name, ''), coalesce(filter_id::text, ''), source, only_listed,
			coalesce(connection_id::text, ''), schema_name, table_name, coalesce(list_question_id::text, ''), value_column, label_column
		FROM plotgres.choice_lists WHERE `+condition, arg).Query(func(rows pgx.Rows) error {
		_, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (struct{}, error) {
			var (
				id  string
				key Key
				c   parameters.Choices
			)
			err := row.Scan(&id, &key.QuestionID, &key.Parameter, &key.FilterID, &c.From, &c.Only, &c.ConnectionID, &c.Schema, &c.Table, &c.QuestionID, &c.ValueColumn, &c.LabelColumn)
			found[key], byID[id] = &c, &c
			return struct{}{}, err
		})
		return err
	})
	parts := func(columns, table string, add func(c *parameters.Choices, first, second string)) {
		batch.Queue("SELECT list_id::text, "+columns+" FROM "+table+" WHERE list_id IN (SELECT id FROM plotgres.choice_lists WHERE "+condition+") ORDER BY list_id, position", arg).Query(func(rows pgx.Rows) error {
			var id, first, second string
			_, err := pgx.ForEachRow(rows, []any{&id, &first, &second}, func() error {
				if c := byID[id]; c != nil { // Otherwise it was made since the first statement.
					add(c, first, second)
				}
				return nil
			})
			return err
		})
	}
	parts("value, label", "plotgres.choice_values", func(c *parameters.Choices, value, label string) {
		c.Values = append(c.Values, parameters.Choice{Value: value, Label: label})
	})
	parts("depends_on, target", "plotgres.choice_dependencies", func(c *parameters.Choices, on, target string) {
		c.DependsOn = append(c.DependsOn, parameters.Dependency{On: on, Target: target})
	})
	return found
}

// QueueRemoval removes the list of a filter, before it is written again. Those of a question go
// with its parameters.
func QueueRemoval(batch *pgx.Batch, filterID string) {
	batch.Queue("DELETE FROM plotgres.choice_lists WHERE filter_id = $1", filterID)
}

// Queue writes a list, if there is one. What it belongs to must have been written before.
func Queue(batch *pgx.Batch, key Key, c *parameters.Choices) {
	if c == nil {
		return
	}
	values, labels := make([]string, len(c.Values)), make([]string, len(c.Values))
	for i, choice := range c.Values {
		values[i], labels[i] = choice.Value, choice.Label
	}
	on, targets := make([]string, len(c.DependsOn)), make([]string, len(c.DependsOn))
	for i, d := range c.DependsOn {
		on[i], targets[i] = d.On, d.Target
	}
	batch.Queue(`
		WITH list AS (
			INSERT INTO plotgres.choice_lists (question_id, parameter_name, filter_id, source, only_listed, connection_id, schema_name, table_name, list_question_id, value_column, label_column)
			VALUES (nullif($1, '')::uuid, nullif($2, ''), nullif($3, '')::uuid, $4, $5, nullif($6, '')::uuid, $7, $8, nullif($9, '')::uuid, $10, $11) RETURNING id
		), listed AS (
			INSERT INTO plotgres.choice_values (list_id, position, value, label)
			SELECT id, position, value, label FROM list, unnest($12::text[], $13::text[]) WITH ORDINALITY v (value, label, position)
		)
		INSERT INTO plotgres.choice_dependencies (list_id, position, depends_on, target)
		SELECT id, position, depends_on, target FROM list, unnest($14::text[], $15::text[]) WITH ORDINALITY d (depends_on, target, position)`,
		key.QuestionID, key.Parameter, key.FilterID, c.From, c.Only, c.ConnectionID, c.Schema, c.Table, c.QuestionID, c.ValueColumn, c.LabelColumn, values, labels, on, targets)
}
