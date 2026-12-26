package questions

import (
	"slices"
	"strings"

	"github.com/Sealos/plotgres/internal/parameters"
)

// plainAggregates make one row of all if there is nothing else, and take one argument or *.
var plainAggregates = []string{"count", "sum", "avg", "min", "max", "bool_and", "bool_or", "every"}

// afterList is what can follow the list of a SELECT.
var afterList = []string{"from", "where", "having", "limit", "offset", "fetch", "for", ";"}

// isSingleRow tells whether a query certainly returns one row at most, unless the database has a function or a column of that
// name. That is so only for the simplest form, because any other function or operator can make several rows:
// SELECT count(*) FILTER (WHERE paid) AS paid, sum(total) FROM orders.
// PostgreSQL refuses to make several rows inside an aggregate, so nothing has to be known of what is in its parentheses.
func isSingleRow(query *parameters.Group) bool {
	if !isWord(query, 0, "select") {
		return false
	}
	// Wherever they stand, and also if they are only names there.
	for i := range query.Words {
		if isWord(query, i, "union", "intersect", "except", "group", "window", "over", "order") {
			return false
		}
	}
	for i, groups := 1, 0; ; i++ {
		if !isWord(query, i, plainAggregates...) || !isWord(query, i+1, "()") {
			return false
		}
		// With none or several arguments, it is a function of the database that has the same name.
		if arguments := query.Groups[groups].Words; len(arguments) == 0 || slices.Contains(arguments, ",") {
			return false
		}
		i, groups = i+2, groups+1
		if isWord(query, i, "filter") && isWord(query, i+1, "()") {
			i, groups = i+2, groups+1
		}
		if isWord(query, i, "as") {
			i++
			if !isName(query, i) {
				return false
			}
			i++
		} else if isName(query, i) && !isWord(query, i, afterList...) {
			i++
		}
		if !isWord(query, i, ",") {
			return i >= len(query.Words) || isWord(query, i, afterList...)
		}
	}
}

// sortsRows tells whether an order can be that of the rows: at the end of a query, or in a subquery or WITH, whose order
// most often stays. The one of an aggregate, of OVER or of WITHIN GROUP says nothing about them.
func sortsRows(query *parameters.Group) bool {
	return hasOrder(query) || slices.ContainsFunc(partsOf(query), holdsSorted)
}

func hasOrder(g *parameters.Group) bool {
	for i := range g.Words {
		if isWord(g, i, "order") && isWord(g, i+1, "by") {
			return true
		}
	}
	return false
}

// part is what is in parentheses, and where they are.
type part struct {
	*parameters.Group
	in *parameters.Group
	at int
}

func partsOf(g *parameters.Group) []part {
	parts := make([]part, 0, len(g.Groups))
	for i, word := range g.Words {
		if word == "()" {
			parts = append(parts, part{g.Groups[len(parts)], g, i})
		}
	}
	return parts
}

// holdsSorted also looks into parentheses that are no query themselves, such as those of a join.
func holdsSorted(p part) bool {
	return p.isQuery() && hasOrder(p.Group) || slices.ContainsFunc(partsOf(p.Group), holdsSorted)
}

// beforeQuery are the names that can stand before a query in parentheses. After any other, there are the arguments of a function.
var beforeQuery = []string{"select", "from", "join", "lateral", "as", "materialized", "in", "exists", "any", "some", "all", "distinct", "union", "intersect", "except"}

// isQuery tells whether there is a query in the parentheses, which can begin with another one: (SELECT 1) UNION (SELECT 2).
func (p part) isQuery() bool {
	if !isWord(p.Group, 0, "()") {
		return isWord(p.Group, 0, "select", "with", "values", "table")
	}
	if isName(p.in, p.at-1) && !isWord(p.in, p.at-1, beforeQuery...) {
		return false
	}
	return partsOf(p.Group)[0].isQuery() &&
		(len(p.Words) == 1 || isWord(p.Group, 1, "union", "intersect", "except", "order", "limit", "offset", "fetch", "for"))
}

// aggregates are names that most likely are those of aggregates.
var aggregates = append([]string{"string_agg", "array_agg", "json_agg", "jsonb_agg", "json_object_agg", "jsonb_object_agg", "stddev", "stddev_pop", "stddev_samp",
	"variance", "var_pop", "var_samp", "corr", "mode", "percentile_cont", "percentile_disc"}, plainAggregates...)

// maybeSingleRow tells whether a query without groups most likely returns one row: it seems to have an aggregate in its list, such as in
// round(avg(total), 2), or it reads no table itself, as with a subquery for each number. That is not certain, but nobody should be
// warned then of a row that the database chose.
func maybeSingleRow(query *parameters.Group) bool {
	start, end, isCombined := -1, len(query.Words), false
	for i := range query.Words {
		switch {
		case isWord(query, i, "group") && isWord(query, i+1, "by"):
			return false
		case isWord(query, i, "union", "intersect", "except"):
			isCombined = true
		case start < 0 && isWord(query, i, "select"):
			start = i
		case start >= 0 && end == len(query.Words) && isWord(query, i, "from"):
			end = i
		}
	}
	readsNothing := end == len(query.Words) && !isCombined
	return start >= 0 && (readsNothing || slices.ContainsFunc(partsOf(query), func(p part) bool { return p.at > start && p.at < end && p.isAggregated() }))
}

// isAggregated tells whether these are the parentheses of an aggregate, or have one in them.
func (p part) isAggregated() bool {
	over := p.at + 1
	if isWord(p.in, over, "filter") {
		over += 2
	}
	return isWord(p.in, p.at-1, aggregates...) && !isWord(p.in, over, "over") || !p.isQuery() && slices.ContainsFunc(partsOf(p.Group), part.isAggregated)
}

// isWord tells whether the word at i is one of these, which are in small letters.
func isWord(g *parameters.Group, i int, words ...string) bool {
	return i >= 0 && i < len(g.Words) && slices.Contains(words, strings.ToLower(g.Words[i]))
}

// isName tells whether there is a name at i, also a quoted one, and not a character such as a comma.
func isName(g *parameters.Group, i int) bool {
	if i < 0 || i >= len(g.Words) {
		return false
	}
	c := g.Words[i][0]
	return c == '"' || c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}
