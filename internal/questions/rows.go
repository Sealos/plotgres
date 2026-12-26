package questions

import (
	"slices"
	"strings"

	"github.com/Sealos/plotgres/internal/parameters"
)

// sortsRows tells whether an order can be that of the rows: at the end of a query, or in a subquery or WITH, whose order
// most often stays. The one of an aggregate, of OVER or of WITHIN GROUP says nothing about them.
func sortsRows(g *parameters.Group) bool {
	if isQuery(g) || len(g.Words) == 0 || g.Words[0] != "()" {
		for i, word := range g.Words {
			if strings.EqualFold(word, "order") && i+1 < len(g.Words) && strings.EqualFold(g.Words[i+1], "by") {
				return true
			}
		}
	}
	return slices.ContainsFunc(g.Groups, holdsSorted)
}

// holdsSorted looks for such a query in parentheses that need not have one themselves, such as those of a join.
func holdsSorted(g *parameters.Group) bool {
	if isQuery(g) {
		return sortsRows(g)
	}
	return slices.ContainsFunc(g.Groups, holdsSorted)
}

// isQuery tells whether this is a query, which can begin with others in parentheses: (SELECT 1) UNION (SELECT 2).
func isQuery(g *parameters.Group) bool {
	for len(g.Words) > 0 && g.Words[0] == "()" {
		g = g.Groups[0]
	}
	return len(g.Words) > 0 && slices.Contains([]string{"select", "with", "values", "table"}, strings.ToLower(g.Words[0]))
}

var aggregates = wordsOf(`count sum avg min max every bool_and bool_or string_agg array_agg json_agg jsonb_agg json_object_agg
	jsonb_object_agg stddev stddev_pop stddev_samp variance var_pop var_samp corr mode percentile_cont percentile_disc`)

// harmless can stand before parentheses and never makes several rows of one, as unnest and functions of a database can.
var harmless = wordsOf(`select by on coalesce nullif greatest least round floor ceil ceiling abs trunc sqrt cast extract date_trunc date_part
	to_char concat now numeric decimal varchar char and or not in any some all exists between like ilike is case when then else
	distinct filter within group over`)

func wordsOf(text string) map[string]bool {
	words := map[string]bool{}
	for _, word := range strings.Fields(text) {
		words[word] = true
	}
	return words
}

// isSingleRow tells whether a query certainly returns one row at most: it has an aggregate and no groups, or reads no table.
// It is false whenever that is not certain, also for a function that it does not know.
func isSingleRow(query *parameters.Group) bool {
	words := make([]string, len(query.Words))
	for i, word := range query.Words {
		words[i] = strings.ToLower(word)
	}
	start := slices.Index(words, "select")
	if start < 0 || start > 0 && words[0] != "with" {
		return false
	}
	end, order, hasTable := len(words), len(words), false
	for i := start + 1; i < len(words); i++ {
		switch words[i] {
		case "union", "intersect", "except":
			return false
		case "group":
			if words[i-1] != "within" {
				return false
			}
		case "from":
			if words[i-1] != "distinct" { // IS DISTINCT FROM reads no table.
				hasTable, end = true, min(end, i)
			}
		case "where", "having", "window", "limit", "offset", "fetch":
			end = min(end, i)
		case "order":
			end, order = min(end, i), min(order, i)
		}
	}
	isKnown, isAggregated := calls(query, start+1, end)
	// A function that is only in the order can make several rows too.
	isOrderKnown, isOrderAggregated := calls(query, order, len(words))
	return isKnown && isOrderKnown && (isAggregated || isOrderAggregated || !hasTable)
}

// calls looks at what stands before the parentheses among these words. A subquery is a value, whatever is in it.
func calls(g *parameters.Group, from, to int) (isKnown, isAggregated bool) {
	at := -1 // The position in Groups.
	for i, word := range g.Words[:to] {
		if word != "()" {
			continue
		}
		at++
		if i < from {
			continue
		}
		if i > 0 {
			before := strings.ToLower(g.Words[i-1])
			isQualified := i > 1 && g.Words[i-2] == "."
			switch {
			case aggregates[before] && !isQualified:
				isAggregated = isAggregated || !isWindow(g.Words, i)
			case harmless[before] && !isQualified:
			case isNamed(before):
				return false, false
			}
		}
		if inner := g.Groups[at]; !isQuery(inner) {
			known, aggregated := calls(inner, 0, len(inner.Words))
			if !known {
				return false, false
			}
			isAggregated = isAggregated || aggregated
		}
	}
	return true, isAggregated
}

// isWindow tells whether OVER follows the arguments at i, also after FILTER (...).
func isWindow(words []string, i int) bool {
	next := func(word string) bool { return i+1 < len(words) && strings.EqualFold(words[i+1], word) }
	if next("filter") {
		i += 2
	}
	return next("over")
}

// isNamed tells whether a word is a name, also a quoted one, and not a character such as a comma.
func isNamed(word string) bool {
	c := word[0]
	return c == '"' || c == '_' || c >= 'a' && c <= 'z' || c >= 0x80
}
