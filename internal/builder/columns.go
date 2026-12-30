package builder

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Sealos/plotgres/internal/catalog"
)

// selection is what the columns of a definition are in SQL.
type selection struct {
	selected []string
	// groups are the positions of the columns without an aggregate, which is shorter than
	// repeating them and cannot be mistaken for a column of a table.
	groups   []string
	nullable []bool
	fill     filling
	// expressions are the columns before the window functions.
	expressions []expression
}

// columns writes the select list, and fills the names of the result's columns.
func (b *compiler) columns(query *Query) selection {
	columns := b.definition.Columns
	if len(columns) == 0 {
		b.fail("columns", "must have at least one column")
	}
	most := maxColumns
	if b.isListing {
		most = maxTableColumns
	}
	if len(columns) == 0 || b.tooMany("columns", len(columns), most) {
		return selection{}
	}
	aggregated := b.isAggregated()
	expressions := make([]expression, len(columns))
	for i, c := range columns {
		expressions[i] = b.column(fmt.Sprintf("columns[%d]", i), c, aggregated)
	}
	b.checkElements(aggregated)
	query.Columns = b.names(expressions)
	var list selection
	list.expressions = slices.Clone(expressions)
	isFilling := b.isFilling()
	if isFilling && len(b.errors) == 0 {
		// The window functions come after the periods were added, and use the names.
		list.fill = b.filling(expressions, query.Columns)
	}
	b.windows(expressions)
	if len(b.errors) > 0 {
		return selection{}
	}
	for i, e := range expressions {
		if isFilling {
			list.fill.outer = append(list.fill.outer, named(e.sql, query.Columns[i], e.sql == quoteIdentifier(query.Columns[i])))
			list.nullable = append(list.nullable, e.nullable)
			continue
		}
		list.selected = append(list.selected, named(e.sql, query.Columns[i], isPlain(columns[i]) && query.Columns[i] == columns[i].Column))
		list.nullable = append(list.nullable, e.nullable)
	}
	if isFilling {
		list.selected = list.fill.inner
	}
	for i, c := range columns {
		if aggregated && c.Aggregate == "" {
			list.groups = append(list.groups, strconv.Itoa(i+1))
		}
	}
	return list
}

func named(sql, name string, hasName bool) string {
	if hasName {
		return sql
	}
	return sql + " AS " + quoteIdentifier(name)
}

// checkElements refuses arrays beside each other: PostgreSQL would pair their elements.
func (b *compiler) checkElements(aggregated bool) {
	found := false
	for i, c := range b.definition.Columns {
		if !c.EachElement {
			continue
		}
		part := fmt.Sprintf("columns[%d].each_element", i)
		switch {
		case found:
			b.fail(part, "can be used for only one column")
		case !aggregated:
			b.fail(part, "needs a calculation, because it forms groups")
		}
		found = true
	}
}

// isPlain says that PostgreSQL names the column of the result like that of the table.
func isPlain(c Column) bool {
	return c.Formula == "" && c.TimeBucket == "" && c.Aggregate == "" && len(c.JSONPath) == 0 && !c.EachElement
}

func (b *compiler) column(part string, c Column, aggregated bool) expression {
	if c.WindowFunction != "" && c.Aggregate == "" {
		b.fail(part+".window_function", "needs an aggregate")
	}
	if c.TimeBucket != "" && c.Aggregate != "" {
		b.fail(part+".time_bucket", "cannot be combined with an aggregate")
		return expression{}
	}
	if c.EachElement && (c.TimeBucket != "" || c.Aggregate != "") {
		b.fail(part+".each_element", "cannot be combined with a time period or a calculation")
		return expression{}
	}
	if c.Alias == "" && c.Column == "" && len(c.JSONPath) == 0 && c.JSONType == "" && !c.JSONLenient && !c.EachElement && c.Formula == "" {
		if c.Aggregate != Count {
			b.fail(part+".column", "is required, except to count rows")
			return expression{}
		}
		b.checkWindow(part, c, OptionsForRows())
		return expression{sql: "count(*)", name: windowName("count", c)}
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
	case c.EachElement:
		if !e.t.options().EachElement {
			b.fail(part+".each_element", "needs a list whose values have an order")
			return expression{}
		}
		e.sql, e.nullable = b.element(e.sql), true
		return e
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
	// Without groups there is always one row, also if it is made of none.
	buckets, others := b.groupsOf()
	canBeOfNothing := len(buckets)+len(others) == 0
	return expression{
		sql:      sql,
		name:     windowName(string(c.Aggregate)+"_"+e.name, c),
		t:        e.t,
		nullable: (e.nullable || canBeOfNothing) && c.Aggregate != Count && c.Aggregate != CountDistinct,
	}
}

// element takes a list apart: a row becomes one for each value. In the select list, that is short and easy to read. But a window
// function that compares the values of each group repeats the expression, and from version 19 on, PostgreSQL refuses it there. Then
// it is a part of FROM, with the same rows. With added periods, the window functions use the names of the columns anyway.
func (b *compiler) element(list string) string {
	compares := slices.ContainsFunc(b.definition.Columns, func(c Column) bool {
		return c.WindowFunction == RunningTotal || c.WindowFunction == Change || c.WindowFunction == ChangePercent
	})
	if !compares || b.isFilling() {
		return "unnest(" + list + ")"
	}
	element, value := b.freeName("element"), b.freeName("value")
	b.elements = "CROSS JOIN LATERAL unnest(" + list + ") AS " + element + " (" + value + ")"
	return element + "." + value
}

// freeName returns a name that no table in FROM and none of their columns has. Without joins, columns are written without their
// table, so another one with the same name would make them ambiguous.
func (b *compiler) freeName(name string) string {
	taken := map[string]bool{}
	for alias, r := range b.relations {
		taken[alias] = true
		if r.table != nil {
			taken[r.table.Name] = true
			for _, column := range r.table.Columns {
				taken[column.Name] = true
			}
		}
	}
	for taken[name] {
		name += "_"
	}
	return name
}

func windowName(name string, c Column) string {
	if c.WindowFunction == "" {
		return name
	}
	return name + "_" + string(c.WindowFunction)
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

// groupsOf separates the columns that form groups into time buckets and others.
func (b *compiler) groupsOf() (buckets, others []int) {
	for i, c := range b.definition.Columns {
		if c.TimeBucket != "" {
			buckets = append(buckets, i)
		} else if c.Aggregate == "" {
			others = append(others, i)
		}
	}
	return buckets, others
}

const needsOneBucket = "needs exactly one date that forms groups, such as by month"

// windows wraps aggregates in their window functions.
func (b *compiler) windows(expressions []expression) {
	bucketsAt, othersAt := b.groupsOf()
	var others []string
	for _, i := range othersAt {
		others = append(others, expressions[i].sql)
	}
	var bucket expression
	if len(bucketsAt) == 1 {
		bucket = expressions[bucketsAt[0]]
	}
	for i, c := range b.definition.Columns {
		e := &expressions[i]
		if c.WindowFunction == "" || c.Aggregate == "" || e.sql == "" {
			continue
		}
		part := fmt.Sprintf("columns[%d].window_function", i)
		hasBucket := len(bucketsAt) == 1
		switch c.WindowFunction {
		case PercentOfTotal:
			e.percentOf("", c.Aggregate)
			continue
		case PercentOfPeriod:
			if !hasBucket {
				b.fail(part, needsOneBucket)
				continue
			}
			if len(others) == 0 {
				b.fail(part, "needs another group besides the date, because each period would be 100 percent. Add a group, or choose another comparison")
				continue
			}
			e.percentOf("PARTITION BY "+bucket.sql, c.Aggregate)
			continue
		case Rank:
			over := "ORDER BY " + e.sql + " DESC"
			if hasBucket && len(others) > 0 {
				over = "PARTITION BY " + bucket.sql + " " + over
			}
			rank := fmt.Sprintf("rank() OVER (%s)", over)
			if e.nullable {
				rank = fmt.Sprintf("CASE WHEN %s IS NOT NULL THEN rank() OVER (%s NULLS LAST) END", e.sql, over)
			}
			e.sql = rank
			continue
		case RunningTotal, Change, ChangePercent:
		}
		if !hasBucket {
			b.fail(part, needsOneBucket)
			continue
		}
		over := "ORDER BY " + bucket.sql
		if len(others) > 0 {
			over = "PARTITION BY " + strings.Join(others, ", ") + " " + over
		}
		if c.WindowFunction == RunningTotal {
			e.sql = fmt.Sprintf("sum(%s) OVER (%s)", e.sql, over)
			continue
		}
		current, before := e.sql, fmt.Sprintf("lag(%s) OVER (%s)", e.sql, over)
		isWide := integerBits[e.t.name] != 0 && (c.Aggregate == Minimum || c.Aggregate == Maximum)
		if isWide {
			current += "::numeric" // The difference may not fit the type of the column.
		}
		e.sql = current + " - " + before
		if c.WindowFunction == ChangePercent {
			if isWide { // The smallest integer has no absolute value.
				before += "::numeric"
			}
			size := "NULLIF(abs(" + before + "), 0)"
			if e.t.isFloat() && c.Aggregate != Count && c.Aggregate != CountDistinct {
				e.sql = "(" + e.sql + ") / " + size + " * 100" // As for a percent of the total.
			} else {
				e.sql = "100.0 * (" + e.sql + ") / " + size
			}
		}
		// The row before is not always the period before: one can be missing between them.
		isNext := fmt.Sprintf("%s = %s", stepsOf(b.definition.Columns[bucketsAt[0]].TimeBucket, bucket.t).after(fmt.Sprintf("lag(%s) OVER (%s)", bucket.sql, over)), bucket.sql)
		if bucket.nullable { // Not after the last one either: the latest time of PostgreSQL has none.
			isNext = bucket.sql + " IS NOT NULL AND " + isNext
		}
		e.sql = fmt.Sprintf("CASE WHEN %s THEN %s END", isNext, e.sql)
		e.nullable = true
	}
}

// percentOf divides a sum or a count by that of all rows in the partition.
func (e *expression) percentOf(partition string, aggregate Aggregate) {
	total := fmt.Sprintf("NULLIF(sum(%s) OVER (%s), 0)", e.sql, partition)
	if aggregate == Sum && e.t.isFloat() {
		e.sql = e.sql + " / " + total + " * 100" // A hundred times the sum may not fit.
	} else {
		e.sql = "100.0 * " + e.sql + " / " + total // The division rounds, so it comes last.
	}
	e.nullable = true
}

// names returns the labels, and makes a unique name where there is none.
func (b *compiler) names(expressions []expression) []string {
	names := make([]string, len(expressions))
	used := map[string]bool{}
	if b.definition.Box != nil { // A column that is called median gets a number, as the second one of a name does.
		for _, name := range BoxColumns() {
			used[name] = true
		}
	}
	for i, c := range b.definition.Columns {
		if c.Label == "" {
			continue
		}
		part := fmt.Sprintf("columns[%d].label", i)
		if b.checkName(part, c.Label) && used[c.Label] {
			if b.definition.Box != nil {
				b.fail(part, "is that of a column that every box has: %s. Choose another one, or leave it out", strings.Join(BoxColumns(), ", "))
			} else {
				b.fail(part, "is already used")
			}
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
