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
	d, err := readDefinition(ctx, db, id)
	if err != nil {
		return nil, fmt.Errorf("find definition: %w", err)
	}
	return d, nil
}

func readDefinition(ctx context.Context, db access.DB, id string) (*builder.Definition, error) {
	d := &builder.Definition{Joins: []builder.Join{}, Formulas: []builder.Formula{}, Columns: []builder.Column{}, Filters: []builder.Filter{}, Sorts: []builder.Sort{}}
	rows, _ := db.Query(ctx, `
		SELECT alias, coalesce(schema_name, ''), coalesce(table_name, ''), coalesce(source_question_id::text, ''), coalesce(row_limit, 0), fill_periods, match_any FROM plotgres.builder_sources WHERE question_id = $1`, id)
	_, err := pgx.CollectExactlyOneRow(rows, func(row pgx.CollectableRow) (struct{}, error) {
		return struct{}{}, row.Scan(&d.Source.Alias, &d.Source.Schema, &d.Source.Table, &d.Source.QuestionID, &d.RowLimit, &d.FillPeriods, &d.MatchAny)
	})
	if err != nil {
		return nil, err
	}

	rows, _ = db.Query(ctx, `
		SELECT j.type, j.left_alias, j.alias, j.schema_name, j.table_name,
			array_agg(c.left_column ORDER BY c.position), array_agg(c.right_column ORDER BY c.position)
		FROM plotgres.builder_joins j
		JOIN plotgres.builder_join_columns c ON c.question_id = j.question_id AND c.join_position = j.position
		WHERE j.question_id = $1 GROUP BY j.question_id, j.position ORDER BY j.position`, id)
	d.Joins, err = pgx.AppendRows(d.Joins, rows, func(row pgx.CollectableRow) (j builder.Join, err error) {
		err = row.Scan(&j.Type, &j.LeftAlias, &j.Alias, &j.Schema, &j.Table, &j.LeftColumns, &j.RightColumns)
		return j, err
	})
	if err != nil {
		return nil, err
	}

	if d.Formulas, err = readFormulas(ctx, db, id); err != nil {
		return nil, err
	}

	rows, _ = db.Query(ctx, `
		SELECT coalesce(source_alias, ''), coalesce(column_name, ''), json_path, coalesce(json_type, ''), coalesce(time_bucket, ''),
			coalesce(aggregate, ''), coalesce(window_function, ''), coalesce(label, ''),
			json_lenient, each_element, coalesce(formula_name, '')
		FROM plotgres.builder_columns WHERE question_id = $1 ORDER BY position`, id)
	d.Columns, err = pgx.AppendRows(d.Columns, rows, func(row pgx.CollectableRow) (c builder.Column, err error) {
		err = row.Scan(&c.Alias, &c.Column, &c.JSONPath, &c.JSONType, &c.TimeBucket, &c.Aggregate, &c.WindowFunction, &c.Label, &c.JSONLenient, &c.EachElement, &c.Formula)
		return c, err
	})
	if err != nil {
		return nil, err
	}

	rows, _ = db.Query(ctx, `
		SELECT coalesce(source_alias, ''), coalesce(column_name, ''), json_path, coalesce(json_type, ''), operator, coalesce(parameter_name, ''), json_lenient,
			coalesce(formula_name, ''), coalesce(group_number, 0),
			ARRAY(SELECT o.value FROM plotgres.builder_filter_operands o
				WHERE o.question_id = f.question_id AND o.filter_position = f.position ORDER BY o.position)
		FROM plotgres.builder_filters f WHERE question_id = $1 ORDER BY position`, id)
	d.Filters, err = pgx.AppendRows(d.Filters, rows, func(row pgx.CollectableRow) (f builder.Filter, err error) {
		err = row.Scan(&f.Alias, &f.Column, &f.JSONPath, &f.JSONType, &f.Operator, &f.Parameter, &f.JSONLenient, &f.Formula, &f.Group, &f.Operands)
		return f, err
	})
	if err != nil {
		return nil, err
	}

	rows, _ = db.Query(ctx, `
		SELECT column_position - 1, descending FROM plotgres.builder_sorts WHERE question_id = $1 ORDER BY position`, id)
	d.Sorts, err = pgx.AppendRows(d.Sorts, rows, func(row pgx.CollectableRow) (s builder.Sort, err error) {
		err = row.Scan(&s.Column, &s.Descending)
		return s, err
	})
	if err != nil {
		return nil, err
	}
	return d, nil
}

func readFormulas(ctx context.Context, db access.DB, id string) ([]builder.Formula, error) {
	formulas := []builder.Formula{}
	rows, _ := db.Query(ctx, `
		SELECT f.position, f.name, coalesce(o.operator, ''), coalesce(o.source_alias, ''), coalesce(o.column_name, ''), o.json_path, coalesce(o.json_type, ''), o.json_lenient,
			coalesce(o.formula_name, ''), coalesce(o.number, ''), o.empty_as_zero
		FROM plotgres.builder_formulas f
		JOIN plotgres.builder_formula_operands o ON o.question_id = f.question_id AND o.formula_position = f.position
		WHERE f.question_id = $1 ORDER BY f.position, o.position`, id)
	last := 0
	_, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (struct{}, error) {
		var (
			position int
			name     string
			o        builder.FormulaOperand
		)
		err := row.Scan(&position, &name, &o.Operator, &o.Alias, &o.Column, &o.JSONPath, &o.JSONType, &o.JSONLenient, &o.Formula, &o.Number, &o.EmptyAsZero)
		if position != last {
			last = position
			formulas = append(formulas, builder.Formula{Name: name})
		}
		formula := &formulas[len(formulas)-1]
		formula.Operands = append(formula.Operands, o)
		return struct{}{}, err
	})
	return formulas, err
}

// Headings returns those of the columns of built questions. Others have none.
func Headings(ctx context.Context, db access.DB, ids []string) (map[string][]builder.Heading, error) {
	rows, _ := db.Query(ctx, `
		SELECT question_id::text, coalesce(source_alias, ''), coalesce(column_name, ''), json_path, coalesce(time_bucket, ''),
			coalesce(aggregate, ''), coalesce(window_function, ''), coalesce(label, ''), coalesce(formula_name, '')
		FROM plotgres.builder_columns WHERE question_id = ANY ($1::uuid[]) ORDER BY question_id, position`, ids)
	columns := map[string][]builder.Column{}
	_, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (struct{}, error) {
		var (
			id string
			c  builder.Column
		)
		err := row.Scan(&id, &c.Alias, &c.Column, &c.JSONPath, &c.TimeBucket, &c.Aggregate, &c.WindowFunction, &c.Label, &c.Formula)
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
	batch.Queue(`INSERT INTO plotgres.builder_sources (question_id, alias, schema_name, table_name, row_limit, fill_periods, match_any, source_question_id)
		VALUES ($1, $2, nullif($3, ''), nullif($4, ''), nullif($5, 0), $6, $7, nullif($8, '')::uuid)`, id, d.Source.Alias, d.Source.Schema, d.Source.Table, d.RowLimit, d.FillPeriods, d.MatchAny, d.Source.QuestionID)
	for i, j := range d.Joins {
		batch.Queue(`INSERT INTO plotgres.builder_joins (question_id, position, type, left_alias, alias, schema_name, table_name)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, id, i+1, j.Type, j.LeftAlias, j.Alias, j.Schema, j.Table)
		batch.Queue(`INSERT INTO plotgres.builder_join_columns (question_id, join_position, position, left_column, right_column)
			SELECT $1, $2, position, l, r FROM unnest($3::text[], $4::text[]) WITH ORDINALITY AS pair (l, r, position)`,
			id, i+1, j.LeftColumns, j.RightColumns)
	}
	for i, f := range d.Formulas {
		batch.Queue("INSERT INTO plotgres.builder_formulas (question_id, position, name) VALUES ($1, $2, $3)", id, i+1, f.Name)
		for at, o := range f.Operands {
			batch.Queue(`INSERT INTO plotgres.builder_formula_operands
					(question_id, formula_position, position, operator, source_alias, column_name, json_path, json_type, json_lenient, formula_name, number, empty_as_zero)
				VALUES ($1, $2, $3, nullif($4, ''), nullif($5, ''), nullif($6, ''), $7, nullif($8, ''), $9, nullif($10, ''), nullif($11, ''), $12)`,
				id, i+1, at+1, o.Operator, o.Alias, o.Column, path(o.Field), o.JSONType, o.JSONLenient, o.Formula, o.Number, o.EmptyAsZero)
		}
	}
	for i, c := range d.Columns {
		batch.Queue(`INSERT INTO plotgres.builder_columns
				(question_id, position, source_alias, column_name, json_path, json_type, time_bucket, aggregate, window_function, label,
					json_lenient, each_element, formula_name)
			VALUES ($1, $2, nullif($3, ''), nullif($4, ''), $5, nullif($6, ''), nullif($7, ''), nullif($8, ''), nullif($9, ''), nullif($10, ''), $11, $12, nullif($13, ''))`,
			id, i+1, c.Alias, c.Column, path(c.Field), c.JSONType, c.TimeBucket, c.Aggregate, c.WindowFunction, c.Label, c.JSONLenient, c.EachElement, c.Formula)
	}
	for i, f := range d.Filters {
		batch.Queue(`INSERT INTO plotgres.builder_filters
				(question_id, position, source_alias, column_name, json_path, json_type, operator, parameter_name, json_lenient, formula_name, group_number)
			VALUES ($1, $2, nullif($3, ''), nullif($4, ''), $5, nullif($6, ''), $7, nullif($8, ''), $9, nullif($10, ''), nullif($11, 0))`,
			id, i+1, f.Alias, f.Column, path(f.Field), f.JSONType, f.Operator, f.Parameter, f.JSONLenient, f.Formula, f.Group)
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
