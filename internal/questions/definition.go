package questions

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/builder"
)

// definitions are those of built questions, by the identifiers of the questions.
type definitions map[string]*builder.Definition

// of returns the definition of a question that is a built one.
func (d definitions) of(id string) (*builder.Definition, error) {
	if found, ok := d[id]; ok {
		return found, nil
	}
	return nil, fmt.Errorf("find definition: %w", pgx.ErrNoRows)
}

// findDefinition reads the definition of a built question from its tables. The
// parameters are those of the question.
func findDefinition(ctx context.Context, db access.DB, id string) (*builder.Definition, error) {
	batch := &pgx.Batch{}
	found := queueDefinitions(batch, onlyThese, id)
	if err := db.SendBatch(ctx, batch).Close(); err != nil {
		return nil, fmt.Errorf("find definition: %w", err)
	}
	return found.of(id)
}

// queueDefinitions reads in a batch the definitions of those of the questions that are built ones. They are in the
// result once the batch was read.
func queueDefinitions(batch *pgx.Batch, which reach, ids ...string) definitions {
	found := definitions{}
	batch.Queue(`
		SELECT question_id::text, alias, coalesce(schema_name, ''), coalesce(table_name, ''), coalesce(source_question_id::text, ''), coalesce(row_limit, 0), fill_periods, match_any,
			coalesce(cohort_who_alias, ''), coalesce(cohort_who_column, ''), coalesce(cohort_time_alias, ''), coalesce(cohort_time_column, ''), coalesce(cohort_period, ''), coalesce(cohort_periods, 0),
			box_alias IS NOT NULL OR box_formula IS NOT NULL, coalesce(box_alias, ''), coalesce(box_column, ''), box_json_path, coalesce(box_json_type, ''), box_json_lenient, coalesce(box_formula, '')
		FROM plotgres.builder_sources WHERE question_id = ANY (`+string(which)+`)`, ids).Query(func(rows pgx.Rows) error {
		_, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (struct{}, error) {
			var id string
			d := &builder.Definition{Joins: []builder.Join{}, Formulas: []builder.Formula{}, Columns: []builder.Column{}, Filters: []builder.Filter{}, Sorts: []builder.Sort{}}
			var c builder.Cohort
			var box builder.Box
			var hasBox bool
			err := row.Scan(&id, &d.Source.Alias, &d.Source.Schema, &d.Source.Table, &d.Source.QuestionID, &d.RowLimit, &d.FillPeriods, &d.MatchAny,
				&c.Who.Alias, &c.Who.Column, &c.Time.Alias, &c.Time.Column, &c.Period, &c.Periods,
				&hasBox, &box.Alias, &box.Column, &box.JSONPath, &box.JSONType, &box.JSONLenient, &box.Formula)
			if hasBox {
				d.Box = &box
			}
			if c.Period != "" {
				d.Cohort = &c
			}
			found[id] = d
			return struct{}{}, err
		})
		return err
	})
	queueList(batch, found, `
		SELECT j.question_id::text, j.type, j.left_alias, j.alias, coalesce(j.schema_name, ''), coalesce(j.table_name, ''), coalesce(j.list_name, ''),
			array_agg(c.left_column ORDER BY c.position), array_agg(c.right_column ORDER BY c.position)
		FROM plotgres.builder_joins j
		JOIN plotgres.builder_join_columns c ON c.question_id = j.question_id AND c.join_position = j.position
		WHERE j.question_id = ANY (`+string(which)+`) GROUP BY j.question_id, j.position ORDER BY j.question_id, j.position`, ids,
		func(d *builder.Definition) *[]builder.Join { return &d.Joins }, func(j *builder.Join) []any {
			return []any{&j.Type, &j.LeftAlias, &j.Alias, &j.Schema, &j.Table, &j.List, &j.LeftColumns, &j.RightColumns}
		})
	queueFormulas(batch, found, which, ids)
	queueList(batch, found, `
		SELECT question_id::text, coalesce(source_alias, ''), coalesce(column_name, ''), json_path, coalesce(json_type, ''), coalesce(time_bucket, ''),
			coalesce(aggregate, ''), coalesce(window_function, ''), coalesce(label, ''),
			json_lenient, each_element, coalesce(formula_name, '')
		FROM plotgres.builder_columns WHERE question_id = ANY (`+string(which)+`) ORDER BY question_id, position`, ids,
		func(d *builder.Definition) *[]builder.Column { return &d.Columns }, func(c *builder.Column) []any {
			return []any{&c.Alias, &c.Column, &c.JSONPath, &c.JSONType, &c.TimeBucket, &c.Aggregate, &c.WindowFunction, &c.Label, &c.JSONLenient, &c.EachElement, &c.Formula}
		})
	queueList(batch, found, `
		SELECT question_id::text, coalesce(source_alias, ''), coalesce(column_name, ''), json_path, coalesce(json_type, ''), operator, coalesce(parameter_name, ''), json_lenient,
			coalesce(formula_name, ''), coalesce(group_number, 0), coalesce(list_name, ''), coalesce(list_column, ''),
			ARRAY(SELECT o.value FROM plotgres.builder_filter_operands o
				WHERE o.question_id = f.question_id AND o.filter_position = f.position ORDER BY o.position)
		FROM plotgres.builder_filters f WHERE question_id = ANY (`+string(which)+`) ORDER BY question_id, position`, ids,
		func(d *builder.Definition) *[]builder.Filter { return &d.Filters }, func(f *builder.Filter) []any {
			return []any{&f.Alias, &f.Column, &f.JSONPath, &f.JSONType, &f.Operator, &f.Parameter, &f.JSONLenient, &f.Formula, &f.Group, &f.List, &f.ListColumn, &f.Operands}
		})
	batch.Queue(`
		SELECT question_id::text, coalesce(source_alias, ''), coalesce(column_name, ''), json_path, coalesce(json_type, ''), json_lenient, coalesce(formula_name, ''),
			coalesce(group_count, 0), coalesce(group_width, 0)
		FROM plotgres.builder_histograms WHERE question_id = ANY (`+string(which)+`)`, ids).Query(func(rows pgx.Rows) error {
		_, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (struct{}, error) {
			var id string
			var h builder.Histogram
			err := row.Scan(&id, &h.Alias, &h.Column, &h.JSONPath, &h.JSONType, &h.JSONLenient, &h.Formula, &h.Groups, &h.Width)
			if d, ok := found[id]; ok { // Otherwise it was created since the first statement.
				d.Histogram = &h
			}
			return struct{}{}, err
		})
		return err
	})
	queueList(batch, found, `
		SELECT question_id::text, column_position - 1, descending
		FROM plotgres.builder_sorts WHERE question_id = ANY (`+string(which)+`) ORDER BY question_id, position`, ids,
		func(d *builder.Definition) *[]builder.Sort { return &d.Sorts }, func(s *builder.Sort) []any {
			return []any{&s.Column, &s.Descending}
		})
	return found
}

// queueList reads a part of definitions into a list of each. The first column is the question.
func queueList[T any](batch *pgx.Batch, into definitions, sql string, ids []string, list func(*builder.Definition) *[]T, fields func(*T) []any) {
	batch.Queue(sql, ids).Query(func(rows pgx.Rows) error {
		_, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (struct{}, error) {
			var (
				id   string
				item T
			)
			err := row.Scan(append([]any{&id}, fields(&item)...)...)
			if d, ok := into[id]; ok { // Otherwise it was created since the first statement.
				all := list(d)
				*all = append(*all, item)
			}
			return struct{}{}, err
		})
		return err
	})
}

func queueFormulas(batch *pgx.Batch, into definitions, which reach, ids []string) {
	batch.Queue(`
		SELECT f.question_id::text, f.position, f.name, coalesce(o.operator, ''), coalesce(o.source_alias, ''), coalesce(o.column_name, ''), o.json_path, coalesce(o.json_type, ''), o.json_lenient,
			coalesce(o.formula_name, ''), coalesce(o.number, ''), o.empty_as_zero
		FROM plotgres.builder_formulas f
		JOIN plotgres.builder_formula_operands o ON o.question_id = f.question_id AND o.formula_position = f.position
		WHERE f.question_id = ANY (`+string(which)+`) ORDER BY f.question_id, f.position, o.position`, ids).Query(func(rows pgx.Rows) error {
		type key struct {
			question string
			position int
		}
		var last key
		_, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (struct{}, error) {
			var (
				at   key
				name string
				o    builder.FormulaOperand
			)
			err := row.Scan(&at.question, &at.position, &name, &o.Operator, &o.Alias, &o.Column, &o.JSONPath, &o.JSONType, &o.JSONLenient, &o.Formula, &o.Number, &o.EmptyAsZero)
			d, ok := into[at.question]
			if err != nil || !ok {
				return struct{}{}, err
			}
			if at != last {
				last = at
				d.Formulas = append(d.Formulas, builder.Formula{Name: name})
			}
			formula := &d.Formulas[len(d.Formulas)-1]
			formula.Operands = append(formula.Operands, o)
			return struct{}{}, nil
		})
		return err
	})
}

// Headings returns those of the columns of built questions. Others have none.
func Headings(ctx context.Context, db access.DB, ids []string) (map[string][]builder.Heading, error) {
	rows, _ := db.Query(ctx, `
		SELECT s.question_id::text, coalesce(s.cohort_period, ''), s.box_alias IS NOT NULL OR s.box_formula IS NOT NULL, coalesce(s.box_column, ''), s.box_json_path, coalesce(s.box_formula, ''),
			h.question_id IS NOT NULL, coalesce(h.column_name, ''), h.json_path, coalesce(h.formula_name, ''),
			c.position IS NOT NULL, coalesce(c.source_alias, ''), coalesce(c.column_name, ''), c.json_path, coalesce(time_bucket, ''),
			coalesce(aggregate, ''), coalesce(window_function, ''), coalesce(label, ''), coalesce(c.formula_name, '')
		FROM plotgres.builder_sources s LEFT JOIN plotgres.builder_columns c ON c.question_id = s.question_id
		LEFT JOIN plotgres.builder_histograms h ON h.question_id = s.question_id
		WHERE s.question_id = ANY ($1::uuid[]) ORDER BY s.question_id, c.position`, ids)
	columns := map[string][]builder.Column{}
	cohorts := map[string]*builder.Cohort{}
	boxes := map[string]*builder.Box{}
	histograms := map[string]*builder.Histogram{}
	_, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (struct{}, error) {
		var (
			id           string
			c            builder.Column
			period       builder.TimeBucket
			box          builder.Box
			hasBox       bool
			histogram    builder.Histogram
			hasHistogram bool
			isOne        bool // A box of all rows has no columns, and a histogram never has some.
		)
		err := row.Scan(&id, &period, &hasBox, &box.Column, &box.JSONPath, &box.Formula, &hasHistogram, &histogram.Column, &histogram.JSONPath, &histogram.Formula, &isOne, &c.Alias, &c.Column, &c.JSONPath, &c.TimeBucket, &c.Aggregate, &c.WindowFunction, &c.Label, &c.Formula)
		if columns[id] = append(columns[id], c); !isOne {
			columns[id] = []builder.Column{}
		}
		if hasBox {
			boxes[id] = &box
		}
		if hasHistogram {
			histograms[id] = &histogram
		}
		if period != "" {
			cohorts[id] = &builder.Cohort{Period: period}
		}
		return struct{}{}, err
	})
	if err != nil {
		return nil, fmt.Errorf("find the headings of questions: %w", err)
	}
	headings := make(map[string][]builder.Heading, len(columns))
	for id, all := range columns {
		headings[id] = builder.Headings(builder.Definition{Columns: all, Cohort: cohorts[id], Box: boxes[id], Histogram: histograms[id]})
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
	var c builder.Cohort
	if d.Cohort != nil {
		c = *d.Cohort
	}
	var box builder.Box
	if d.Box != nil {
		box = *d.Box
	}
	batch.Queue(`INSERT INTO plotgres.builder_sources (question_id, alias, schema_name, table_name, row_limit, fill_periods, match_any, source_question_id,
			cohort_who_alias, cohort_who_column, cohort_time_alias, cohort_time_column, cohort_period, cohort_periods,
			box_alias, box_column, box_json_path, box_json_type, box_json_lenient, box_formula)
		VALUES ($1, $2, nullif($3, ''), nullif($4, ''), nullif($5, 0), $6, $7, nullif($8, '')::uuid,
			nullif($9, ''), nullif($10, ''), nullif($11, ''), nullif($12, ''), nullif($13, ''), nullif($14, 0),
			nullif($15, ''), nullif($16, ''), $17, nullif($18, ''), $19, nullif($20, ''))`,
		id, d.Source.Alias, d.Source.Schema, d.Source.Table, d.RowLimit, d.FillPeriods, d.MatchAny, d.Source.QuestionID,
		c.Who.Alias, c.Who.Column, c.Time.Alias, c.Time.Column, c.Period, c.Periods,
		box.Alias, box.Column, path(box.Field), box.JSONType, box.JSONLenient, box.Formula)
	if h := d.Histogram; h != nil {
		batch.Queue(`INSERT INTO plotgres.builder_histograms (question_id, source_alias, column_name, json_path, json_type, json_lenient, formula_name, group_count, group_width)
			VALUES ($1, nullif($2, ''), nullif($3, ''), $4, nullif($5, ''), $6, nullif($7, ''), nullif($8, 0), nullif($9, 0::double precision))`,
			id, h.Alias, h.Column, path(h.Field), h.JSONType, h.JSONLenient, h.Formula, h.Groups, h.Width)
	}
	for i, j := range d.Joins {
		batch.Queue(`INSERT INTO plotgres.builder_joins (question_id, position, type, left_alias, alias, schema_name, table_name, list_name)
			VALUES ($1, $2, $3, $4, $5, nullif($6, ''), nullif($7, ''), nullif($8, ''))`, id, i+1, j.Type, j.LeftAlias, j.Alias, j.Schema, j.Table, j.List)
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
				(question_id, position, source_alias, column_name, json_path, json_type, operator, parameter_name, json_lenient, formula_name, group_number, list_name, list_column)
			VALUES ($1, $2, nullif($3, ''), nullif($4, ''), $5, nullif($6, ''), $7, nullif($8, ''), $9, nullif($10, ''), nullif($11, 0), nullif($12, ''), nullif($13, ''))`,
			id, i+1, f.Alias, f.Column, path(f.Field), f.JSONType, f.Operator, f.Parameter, f.JSONLenient, f.Formula, f.Group, f.List, f.ListColumn)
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
