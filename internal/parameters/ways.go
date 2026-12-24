package parameters

import (
	"fmt"
	"slices"
	"strings"
)

// maxFreeParts is how many different optional parts can be combined with each other. Each more doubles the ways.
const maxFreeParts = 5

// Ways are all statements that a template can become, for work that needs no values. What PostgreSQL finds in
// all of those that it accepts is all that any values can give.
type Ways struct {
	All []Way
	// Parts is how many optional parts there are. One that is in no way that PostgreSQL accepts was not looked at.
	Parts int
	// Incomplete means that there are too many to have them all.
	Incomplete bool
}

// Way is one statement, with some of the optional parts.
type Way struct {
	// SQL has its forms, as Bind returns them. The first that PostgreSQL accepts counts.
	SQL []string
	// Parts are the numbers of the optional parts that are in it.
	Parts []int
	// Otherwise are looked at in its place if PostgreSQL refuses it.
	Otherwise []Way
}

// Plain are the ways of SQL without parameters.
func Plain(sql string) Ways { return Ways{All: []Way{{SQL: []string{sql}}}} }

// partGroup has the optional parts that are always there together, because they need the same parameters.
type partGroup struct {
	names []string
	// isCondition is whether each of them only adds a condition, see conditions.
	isCondition bool
}

// Ways returns the statements for each choice of parameters that have a value, as far as it can matter.
//
// A part can hide a table as well as name one: "WITH [[ secret AS (SELECT {{x}}), ]] …" makes a table look like
// something else. So the parts are tried in all combinations. Those that only add a condition, such as
// [[ AND country = {{country}} ]], cannot change what the rest means, so all of them are tried at once. Only if
// PostgreSQL refuses that, each is tried by itself.
func (t Template) Ways() Ways {
	ways := Ways{Parts: len(t.parts)}
	var free, conditions []partGroup
	for _, g := range t.partGroups() {
		if g.isCondition {
			conditions = append(conditions, g)
		} else {
			free = append(free, g)
		}
	}
	for _, chosen := range combinations(len(free), &ways.Incomplete) {
		given := bound{}
		for i, g := range free {
			if chosen[i] {
				given.give(g.names)
			}
		}
		none := t.way(given)
		if len(conditions) == 0 {
			ways.All = append(ways.All, none)
			continue
		}
		whole := given.copy()
		single := []Way{none}
		for _, g := range conditions {
			whole.give(g.names)
			one := given.copy()
			one.give(g.names)
			single = append(single, t.way(one))
		}
		all := t.way(whole)
		if t.freeParts(all.Parts) != t.freeParts(none.Parts) {
			ways.All = append(ways.All, single...) // The values also bring another part, so this is not the same way.
			continue
		}
		all.Otherwise = distinct(single, map[string]bool{all.key(): true})
		ways.All = append(ways.All, all)
	}
	// First those that are looked at in other forms too.
	slices.SortStableFunc(ways.All, func(a, b Way) int { return len(b.Otherwise) - len(a.Otherwise) })
	ways.All = distinct(ways.All, map[string]bool{})
	return ways
}

// give says that these parameters have a value. Which one does not matter.
func (b bound) give(names []string) {
	for _, name := range names {
		b[name] = new(string)
	}
}

func (b bound) copy() bound {
	next := make(bound, len(b))
	for name, value := range b {
		next[name] = value
	}
	return next
}

// way is the statement in which these parameters have a value.
func (t Template) way(given bound) Way {
	separate, shared := t.statement(given, false), t.statement(given, true)
	w := Way{SQL: []string{separate.SQL}}
	if len(separate.Values) != len(shared.Values) {
		w.SQL = append(w.SQL, shared.SQL)
	}
	for i, part := range t.parts {
		if !slices.ContainsFunc(part.names, func(name string) bool { return given[name] == nil }) {
			w.Parts = append(w.Parts, i)
		}
	}
	return w
}

// freeParts names those of the parts that do more than add a condition.
func (t Template) freeParts(parts []int) string {
	isCondition := t.conditions()
	return fmt.Sprint(slices.DeleteFunc(slices.Clone(parts), func(i int) bool { return isCondition[i] }))
}

// distinct leaves out ways that are there already.
func distinct(ways []Way, known map[string]bool) []Way {
	return slices.DeleteFunc(ways, func(w Way) bool {
		was := known[w.key()]
		known[w.key()] = true
		return was
	})
}

func (w Way) key() string { return fmt.Sprint(w.Parts) }

// combinations returns each choice among n things. If there are too many, it is all, none, and each one alone or left out.
func combinations(n int, incomplete *bool) [][]bool {
	var found [][]bool
	if n <= maxFreeParts {
		for set := 1<<n - 1; set >= 0; set-- {
			choice := make([]bool, n)
			for i := range choice {
				choice[i] = set&(1<<i) != 0
			}
			found = append(found, choice)
		}
		return found
	}
	*incomplete = true
	found = append(found, slices.Repeat([]bool{true}, n), make([]bool, n))
	for i := range min(n, 4*maxFreeParts) {
		alone, without := make([]bool, n), slices.Repeat([]bool{true}, n)
		alone[i], without[i] = true, false
		found = append(found, alone, without)
	}
	return found
}

func (t Template) partGroups() []partGroup {
	var groups []partGroup
	index := map[string]int{}
	isCondition := t.conditions()
	for i, part := range t.parts {
		names := slices.Sorted(slices.Values(part.names))
		key := strings.Join(names, " ")
		at, known := index[key]
		if !known {
			at = len(groups)
			index[key] = at
			groups = append(groups, partGroup{names, true})
		}
		groups[at].isCondition = groups[at].isCondition && isCondition[i]
	}
	return groups
}

// beyondCondition are words that begin something else than a condition, outside of parentheses.
var beyondCondition = []string{
	"select", "values", "table", "with", "from", "where", "group", "having", "window", "order", "limit", "offset", "fetch", "for",
	"union", "intersect", "except", "join", "inner", "left", "right", "full", "cross", "natural", "on", "using", "lateral",
	"as", "when", "then", "else", "end", "returning", "into",
}

// conditions tells of each optional part whether it only adds a condition to one that is there: it begins with AND or OR, and
// nothing in it ends the condition. Without it, everything around it means the same.
func (t Template) conditions() []bool {
	found := make([]bool, len(t.parts))
	isBetween := false // whether BETWEEN still waits for its AND
	part, depth, first := 0, 0, true
	places := t.places
	var before [3]string // the words right before, or empty for something else
	isOpen := false      // whether a point is right before
	for at := 0; at < len(t.sql) && part < len(t.parts); {
		p := t.parts[part]
		if at == p.start {
			at, depth, first, found[part], before = at+len("[["), 0, true, true, [3]string{}
			continue
		}
		inside := at > p.start
		if len(places) > 0 && at == places[0].start { // Its name is not a word of the SQL.
			if inside && first {
				found[part] = false
			}
			at, places, before, isOpen = places[0].end, places[1:], [3]string{}, false
			continue
		}
		if inside && at == p.end-len("]]") {
			// After IS, NOT, DISTINCT or a point, words behind the part such as FROM would mean something else without it.
			found[part] = found[part] && depth == 0 && !first && !isBetween && !isOpen && !slices.Contains([]string{"is", "not", "distinct"}, before[2])
			at = p.end
			part++
			continue
		}
		c := t.sql[at]
		end := max(skipQuoted(t.sql, at), at+1)
		if strings.IndexByte(" \t\n\r\f\v", c) >= 0 || isComment(t.sql[at:]) {
			at = end
			continue
		}
		word := ""
		if isNameStart(c) {
			word = strings.ToLower(t.sql[at:end])
		}
		if inside {
			begins := word == "and" && !isBetween || word == "or"
			// IS DISTINCT FROM and IS NOT DISTINCT FROM compare two values.
			compares := word == "from" && (before == [3]string{"is", "not", "distinct"} || before[1] == "is" && before[2] == "distinct")
			switch {
			case first && !begins, depth == 0 && !compares && (c == ',' || c == ';' || slices.Contains(beyondCondition, word)):
				found[part] = false
			case c == '(' || c == '[':
				depth++
			case c == ')' || c == ']':
				if depth--; depth < 0 {
					found[part] = false
				}
			}
			first = false
		}
		switch word {
		case "between":
			isBetween = true
		case "and":
			isBetween = false
		}
		before, isOpen = [3]string{before[1], before[2], word}, c == '.' && end == at+1
		at = end
	}
	return found
}
