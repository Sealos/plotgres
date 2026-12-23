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
	return find(ctx, db, "filter_id IN (SELECT id FROM plotgres.dashboard_filters WHERE dashboard_id = $1)", id)
}

// find returns the lists for which a condition is true, which is a constant of this package.
func find(ctx context.Context, db access.DB, condition string, arg any) (map[Key]*parameters.Choices, error) {
	found, byID := map[Key]*parameters.Choices{}, map[string]*parameters.Choices{}
	var ids []string
	rows, _ := db.Query(ctx, `
		SELECT id::text, coalesce(question_id::text, ''), coalesce(parameter_name, ''), coalesce(filter_id::text, ''), source, only_listed,
			coalesce(connection_id::text, ''), schema_name, table_name, coalesce(list_question_id::text, ''), value_column, label_column
		FROM plotgres.choice_lists WHERE `+condition, arg)
	_, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (struct{}, error) {
		var (
			id  string
			key Key
			c   parameters.Choices
		)
		err := row.Scan(&id, &key.QuestionID, &key.Parameter, &key.FilterID, &c.From, &c.Only, &c.ConnectionID, &c.Schema, &c.Table, &c.QuestionID, &c.ValueColumn, &c.LabelColumn)
		found[key], byID[id], ids = &c, &c, append(ids, id)
		return struct{}{}, err
	})
	if err != nil {
		return nil, fmt.Errorf("find lists of values: %w", err)
	}
	if len(ids) == 0 {
		return found, nil
	}
	var id, value, label string
	rows, _ = db.Query(ctx, "SELECT list_id::text, value, label FROM plotgres.choice_values WHERE list_id = ANY ($1) ORDER BY list_id, position", ids)
	if _, err := pgx.ForEachRow(rows, []any{&id, &value, &label}, func() error {
		byID[id].Values = append(byID[id].Values, parameters.Choice{Value: value, Label: label})
		return nil
	}); err != nil {
		return nil, fmt.Errorf("find the values of lists: %w", err)
	}
	rows, _ = db.Query(ctx, "SELECT list_id::text, depends_on, target FROM plotgres.choice_dependencies WHERE list_id = ANY ($1) ORDER BY list_id, position", ids)
	if _, err := pgx.ForEachRow(rows, []any{&id, &value, &label}, func() error {
		byID[id].DependsOn = append(byID[id].DependsOn, parameters.Dependency{On: value, Target: label})
		return nil
	}); err != nil {
		return nil, fmt.Errorf("find what lists depend on: %w", err)
	}
	return found, nil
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
