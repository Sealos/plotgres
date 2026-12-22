package builder

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Sealos/plotgres/internal/catalog"
)

// columns writes the select list, and fills the names of the result's columns. The
// groups are the positions of the columns without an aggregate, which is shorter than
// repeating them and cannot be mistaken for a column of a table.
func (b *compiler) columns(query *Query) (selected, groups []string, nullable []bool) {
	columns := b.definition.Columns
	if len(columns) == 0 {
		b.fail("columns", "must have at least one column")
	}
	if len(columns) == 0 || b.tooMany("columns", len(columns), maxColumns) {
		return nil, nil, nil
	}
	aggregated := slices.ContainsFunc(columns, func(c Column) bool { return c.Aggregate != "" })
	expressions := make([]expression, len(columns))
	for i, c := range columns {
		expressions[i] = b.column(fmt.Sprintf("columns[%d]", i), c, aggregated)
	}
	b.windows(expressions)
	query.Columns = b.names(expressions)
	if len(b.errors) > 0 {
		return nil, nil, nil
	}
	for i, e := range expressions {
		sql := e.sql
		if !isPlain(columns[i]) || query.Columns[i] != columns[i].Column {
			sql += " AS " + quoteIdentifier(query.Columns[i])
		}
		selected = append(selected, sql)
		nullable = append(nullable, e.nullable)
		if aggregated && columns[i].Aggregate == "" {
			groups = append(groups, strconv.Itoa(i+1))
		}
	}
	return selected, groups, nullable
}

// isPlain says that PostgreSQL names the column of the result like that of the table.
func isPlain(c Column) bool {
	return c.TimeBucket == "" && c.Aggregate == "" && len(c.JSONPath) == 0
}

func (b *compiler) column(part string, c Column, aggregated bool) expression {
	if c.WindowFunction != "" && c.Aggregate == "" {
		b.fail(part+".window_function", "needs an aggregate")
	}
	if c.TimeBucket != "" && c.Aggregate != "" {
		b.fail(part+".time_bucket", "cannot be combined with an aggregate")
		return expression{}
	}
	if c.Alias == "" && c.Column == "" && len(c.JSONPath) == 0 && c.JSONType == "" {
		if c.Aggregate != Count {
			b.fail(part+".column", "is required, except to count rows")
			return expression{}
		}
		b.checkWindow(part, c, OptionsForRows())
		return expression{sql: "count(*)", name: "count"}
	}
	e, ok := b.field(part, c.Field)
	if !ok {
		return expression{}
	}
	switch {
	case c.TimeBucket != "":
		if !slices.Contains(e.t.timeBuckets(), c.TimeBucket) {
			b.fail(part+".time_bucket", "does not fit the type of the column")
			return expression{}
		}
		sql := fmt.Sprintf("date_trunc('%s', %s)", c.TimeBucket, e.sql)
		if e.t.category == catalog.CategoryDate {
			// PostgreSQL would choose a timestamp with time zone, in which a day can be
			// missing: two dates would become one.
			sql = fmt.Sprintf("date_trunc('%s', %s::timestamp)::date", c.TimeBucket, e.sql)
		}
		return expression{sql: sql, name: e.name + "_" + string(c.TimeBucket), t: e.t, nullable: e.nullable}
	case c.Aggregate == "":
		if aggregated && !e.t.groupable() {
			b.fail(part+".column", "cannot form groups, because its type has no order")
		}
		return e
	}

	if !b.checkWindow(part, c, e.t.aggregates()) {
		return expression{}
	}
	sql := ""
	switch c.Aggregate {
	case Count:
		sql = "count(" + e.sql + ")"
	case CountDistinct:
		sql = "count(DISTINCT " + e.sql + ")"
	case Sum:
		sql = "sum(" + e.sql + ")"
		if e.t.name == typeReal {
			sql = "sum(" + e.sql + "::double precision)" // As a real, it would lose small values.
		}
	case Average:
		sql = "avg(" + e.sql + ")"
	case Minimum:
		sql = "min(" + e.sql + ")"
	case Maximum:
		sql = "max(" + e.sql + ")"
	}
	return expression{
		sql:      sql,
		name:     string(c.Aggregate) + "_" + e.name,
		t:        e.t,
		nullable: e.nullable && c.Aggregate != Count && c.Aggregate != CountDistinct,
	}
}

func (b *compiler) checkWindow(part string, c Column, options []AggregateOption) bool {
	at := slices.IndexFunc(options, func(o AggregateOption) bool { return o.Aggregate == c.Aggregate })
	if at < 0 {
		b.fail(part+".aggregate", "does not fit the type of the column")
		return false
	}
	if c.WindowFunction != "" && !slices.Contains(options[at].WindowFunctions, c.WindowFunction) {
		b.fail(part+".window_function", "does not fit the aggregate and the type of the column")
		return false
	}
	return true
}

// windows wraps aggregates in their window functions.
func (b *compiler) windows(expressions []expression) {
	var buckets []expression
	var others []string
	for i, c := range b.definition.Columns {
		if c.TimeBucket != "" {
			buckets = append(buckets, expressions[i])
		} else if c.Aggregate == "" {
			others = append(others, expressions[i].sql)
		}
	}
	for i, c := range b.definition.Columns {
		e := &expressions[i]
		if c.WindowFunction == "" || c.Aggregate == "" || e.sql == "" {
			continue
		}
		e.name += "_" + string(c.WindowFunction)
		if c.WindowFunction == PercentOfTotal {
			total := fmt.Sprintf("NULLIF(sum(%s) OVER (), 0)", e.sql)
			if c.Aggregate == Sum && e.t.isFloat() {
				e.sql = e.sql + " / " + total + " * 100" // A hundred times the sum may not fit.
			} else {
				e.sql = "100.0 * " + e.sql + " / " + total // The division rounds, so it comes last.
			}
			e.nullable = true
			continue
		}
		if len(buckets) != 1 {
			b.fail(fmt.Sprintf("columns[%d].window_function", i), "needs exactly one date that forms groups, such as by month")
			continue
		}
		over := "ORDER BY " + buckets[0].sql
		if len(others) > 0 {
			over = "PARTITION BY " + strings.Join(others, ", ") + " " + over
		}
		if c.WindowFunction == RunningTotal {
			e.sql = fmt.Sprintf("sum(%s) OVER (%s)", e.sql, over)
		} else {
			current := e.sql
			if integerBits[e.t.name] != 0 && (c.Aggregate == Minimum || c.Aggregate == Maximum) {
				current += "::numeric" // The difference may not fit the type of the column.
			}
			e.sql = fmt.Sprintf("%s - lag(%s) OVER (%s)", current, e.sql, over)
			if buckets[0].nullable { // The last period does not come before the rows without a time.
				e.sql = fmt.Sprintf("CASE WHEN %s IS NOT NULL THEN %s END", buckets[0].sql, e.sql)
			}
			e.nullable = true
		}
	}
}

// names returns the labels, and makes a unique name where there is none.
func (b *compiler) names(expressions []expression) []string {
	names := make([]string, len(expressions))
	used := map[string]bool{}
	for i, c := range b.definition.Columns {
		if c.Label == "" {
			continue
		}
		part := fmt.Sprintf("columns[%d].label", i)
		if b.checkName(part, c.Label) && used[c.Label] {
			b.fail(part, "is already used")
		}
		used[c.Label] = true
		names[i] = c.Label
	}
	for i, e := range expressions {
		if names[i] != "" {
			continue
		}
		base := e.name
		if base == "" {
			base = "value" // An empty JSON key.
		}
		names[i] = cut(base, maxNameBytes)
		for n := 2; used[names[i]]; n++ {
			suffix := "_" + strconv.Itoa(n)
			names[i] = cut(base, maxNameBytes-len(suffix)) + suffix
		}
		used[names[i]] = true
	}
	return names
}

// cut shortens a text to at most limit bytes without splitting a character.
func cut(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit]
}
