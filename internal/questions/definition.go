package questions

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/builder"
)

// findDefinition reads the definition of a built question from its tables. The
// parameters are those of the question.
func findDefinition(ctx context.Context, db access.DB, id string) (*builder.Definition, error) {
	batch := &pgx.Batch{}
	definition := queueReading(batch, id)
	if err := db.SendBatch(ctx, batch).Close(); err != nil {
		return nil, fmt.Errorf("find definition: %w", err)
	}
	return definition()
}

// queueReading is findDefinition in a batch. The function that it returns is for after the batch, and has an error if
// the question is not a built one.
func queueReading(batch *pgx.Batch, id string) func() (*builder.Definition, error) {
	d, found := &builder.Definition{}, false
	batch.Queue(`
		SELECT alias, schema_name, table_name, coalesce(row_limit, 0), fill_periods FROM plotgres.builder_sources WHERE question_id = $1`, id).Query(func(rows pgx.Rows) error {
		_, err := pgx.ForEachRow(rows, []any{&d.Source.Alias, &d.Source.Schema, &d.Source.Table, &d.RowLimit, &d.FillPeriods}, func() error {
			found = true
			return nil
		})
		return err
	})
	queueList(batch, &d.Joins, `
		SELECT j.type, j.left_alias, j.alias, j.schema_name, j.table_name,
			array_agg(c.left_column ORDER BY c.position), array_agg(c.right_column ORDER BY c.position)
		FROM plotgres.builder_joins j
		JOIN plotgres.builder_join_columns c ON c.question_id = j.question_id AND c.join_position = j.position
		WHERE j.question_id = $1 GROUP BY j.question_id, j.position ORDER BY j.position`, id, func(j *builder.Join) []any {
		return []any{&j.Type, &j.LeftAlias, &j.Alias, &j.Schema, &j.Table, &j.LeftColumns, &j.RightColumns}
	})
	queueList(batch, &d.Columns, `
		SELECT coalesce(source_alias, ''), coalesce(column_name, ''), json_path, coalesce(json_type, ''), coalesce(time_bucket, ''),
			coalesce(aggregate, ''), coalesce(window_function, ''), coalesce(label, ''),
			json_lenient, each_element
		FROM plotgres.builder_columns WHERE question_id = $1 ORDER BY position`, id, func(c *builder.Column) []any {
		return []any{&c.Alias, &c.Column, &c.JSONPath, &c.JSONType, &c.TimeBucket, &c.Aggregate, &c.WindowFunction, &c.Label, &c.JSONLenient, &c.EachElement}
	})
	queueList(batch, &d.Filters, `
		SELECT source_alias, column_name, json_path, coalesce(json_type, ''), operator, coalesce(parameter_name, ''), json_lenient,
			ARRAY(SELECT o.value FROM plotgres.builder_filter_operands o
				WHERE o.question_id = f.question_id AND o.filter_position = f.position ORDER BY o.position)
		FROM plotgres.builder_filters f WHERE question_id = $1 ORDER BY position`, id, func(f *builder.Filter) []any {
		return []any{&f.Alias, &f.Column, &f.JSONPath, &f.JSONType, &f.Operator, &f.Parameter, &f.JSONLenient, &f.Operands}
	})
	queueList(batch, &d.Sorts, `
		SELECT column_position - 1, descending FROM plotgres.builder_sorts WHERE question_id = $1 ORDER BY position`, id, func(s *builder.Sort) []any {
		return []any{&s.Column, &s.Descending}
	})
	return func() (*builder.Definition, error) {
		if !found {
			return nil, fmt.Errorf("find definition: %w", pgx.ErrNoRows)
		}
		return d, nil
	}
}

// queueList reads a part of a definition into a list, which is not nil afterwards.
func queueList[T any](batch *pgx.Batch, into *[]T, sql, id string, fields func(*T) []any) {
	batch.Queue(sql, id).Query(func(rows pgx.Rows) (err error) {
		*into, err = pgx.AppendRows([]T{}, rows, func(row pgx.CollectableRow) (item T, err error) {
			return item, row.Scan(fields(&item)...)
		})
		return err
	})
}

// Headings returns those of the columns of built questions. Others have none.
func Headings(ctx context.Context, db access.DB, ids []string) (map[string][]builder.Heading, error) {
	rows, _ := db.Query(ctx, `
		SELECT question_id::text, coalesce(source_alias, ''), coalesce(column_name, ''), json_path, coalesce(time_bucket, ''),
			coalesce(aggregate, ''), coalesce(window_function, ''), coalesce(label, '')
		FROM plotgres.builder_columns WHERE question_id = ANY ($1::uuid[]) ORDER BY question_id, position`, ids)
	columns := map[string][]builder.Column{}
	_, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (struct{}, error) {
		var (
			id string
			c  builder.Column
		)
		err := row.Scan(&id, &c.Alias, &c.Column, &c.JSONPath, &c.TimeBucket, &c.Aggregate, &c.WindowFunction, &c.Label)
		columns[id] = append(columns[id], c)
		return struct{}{}, err
	})
	if err != nil {
		return nil, fmt.Errorf("find the headings of questions: %w", err)
	}
	headings := make(map[string][]builder.Heading, len(columns))
	for id, all := range columns {
		headings[id] = builder.Headings(builder.Definition{Columns: all})
	}
	return headings, nil
}

// queueRemoval removes the definition of a question, if it has one. The filters refer to
// the parameters, so it comes before them.
func queueRemoval(batch *pgx.Batch, id string) {
	batch.Queue("DELETE FROM plotgres.builder_sources WHERE question_id = $1", id)
}

// queueDefinition writes a definition that was compiled, after the parameters. The
// constraints of the tables are for what this package misses.
func queueDefinition(batch *pgx.Batch, id string, d builder.Definition) {
	batch.Queue(`INSERT INTO plotgres.builder_sources (question_id, alias, schema_name, table_name, row_limit, fill_periods)
		VALUES ($1, $2, $3, $4, nullif($5, 0), $6)`, id, d.Source.Alias, d.Source.Schema, d.Source.Table, d.RowLimit, d.FillPeriods)
	for i, j := range d.Joins {
		batch.Queue(`INSERT INTO plotgres.builder_joins (question_id, position, type, left_alias, alias, schema_name, table_name)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, id, i+1, j.Type, j.LeftAlias, j.Alias, j.Schema, j.Table)
		batch.Queue(`INSERT INTO plotgres.builder_join_columns (question_id, join_position, position, left_column, right_column)
			SELECT $1, $2, position, l, r FROM unnest($3::text[], $4::text[]) WITH ORDINALITY AS pair (l, r, position)`,
			id, i+1, j.LeftColumns, j.RightColumns)
	}
	for i, c := range d.Columns {
		batch.Queue(`INSERT INTO plotgres.builder_columns
				(question_id, position, source_alias, column_name, json_path, json_type, time_bucket, aggregate, window_function, label,
					json_lenient, each_element)
			VALUES ($1, $2, nullif($3, ''), nullif($4, ''), $5, nullif($6, ''), nullif($7, ''), nullif($8, ''), nullif($9, ''), nullif($10, ''), $11, $12)`,
			id, i+1, c.Alias, c.Column, path(c.Field), c.JSONType, c.TimeBucket, c.Aggregate, c.WindowFunction, c.Label, c.JSONLenient, c.EachElement)
	}
	for i, f := range d.Filters {
		batch.Queue(`INSERT INTO plotgres.builder_filters
				(question_id, position, source_alias, column_name, json_path, json_type, operator, parameter_name, json_lenient)
			VALUES ($1, $2, $3, $4, $5, nullif($6, ''), $7, nullif($8, ''), $9)`,
			id, i+1, f.Alias, f.Column, path(f.Field), f.JSONType, f.Operator, f.Parameter, f.JSONLenient)
		if len(f.Operands) > 0 {
			batch.Queue(`INSERT INTO plotgres.builder_filter_operands (question_id, filter_position, position, value)
				SELECT $1, $2, position, value FROM unnest($3::text[]) WITH ORDINALITY AS operand (value, position)`, id, i+1, f.Operands)
		}
	}
	for i, s := range d.Sorts {
		batch.Queue(`INSERT INTO plotgres.builder_sorts (question_id, position, column_position, descending)
			VALUES ($1, $2, $3, $4)`, id, i+1, s.Column+1, s.Descending)
	}
}

// path is nil, which becomes null, if there is none.
func path(f builder.Field) []string {
	if len(f.JSONPath) == 0 {
		return nil
	}
	return f.JSONPath
}
