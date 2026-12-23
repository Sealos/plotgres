package catalog

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Limits of the values that a CHECK lists. A longer list is no help to somebody who writes a
// query, so there is none then, and never a part of it.
const (
	maxAllowed      = 300
	maxAllowedBytes = 200
	maxCheckText    = 20_000
)

// startOfCheck is a condition as SQL, or the start of one that is too long to be read.
func startOfCheck(relation string) string {
	return fmt.Sprintf(`left(pg_get_expr(con.conbin, %s), %d)`, relation, maxCheckText+1)
}

// isShortCheck leaves out most of those that are too long before they are written.
var isShortCheck = fmt.Sprintf(`pg_column_size(con.conbin) <= %d`, 4*maxCheckText)

// plainText are settings for the statements that read a CHECK as SQL. Without them, the text of
// strings and names depends on what the role has set.
const plainText = "; SET LOCAL standard_conforming_strings = on; SET LOCAL quote_all_identifiers = off"

// tableChecksSQL selects the conditions of tables that can list the values of one column.
//
// PostgreSQL can write a condition as SQL, but opens the table for the names of its columns. That
// would wait for whoever changes the table. So this lends it the names of another relation, which nobody
// locks: the condition is about one column, and only the number of that column counts. The view is
// there because pg_class has few columns. Columns further behind have no list.
//
// A condition that is NOT VALID or NOT ENFORCED does not hold for every row, and neither does one with
// NO INHERIT for the rows of child tables. PostgreSQL enforces none on foreign tables,
// also if they are partitions or children of the table.
var tableChecksSQL = `
	SELECT con.conrelid, 'c', ` + lentName + `, con.conkey, 0, NULL, ` + startOfCheck("lent.relation") + `
	FROM pg_constraint con
	JOIN pg_class c ON c.oid = con.conrelid AND c.relkind IN ('r', 'p')
	CROSS JOIN LATERAL (SELECT CASE
		WHEN con.conkey[1] BETWEEN 1 AND 30 THEN 'pg_class'::regclass::oid
		WHEN con.conkey[1] BETWEEN 31 AND 80 THEN (` + manyColumns + `)
	END) lent(relation)
	WHERE con.conrelid = ANY ($1::oid[]) AND con.contype = 'c' AND con.convalidated
		AND cardinality(con.conkey) = 1 AND lent.relation IS NOT NULL
		AND ` + isShortCheck + `
		AND NOT (con.connoinherit AND EXISTS (SELECT FROM pg_inherits i WHERE i.inhparent = con.conrelid))
		AND con.conrelid NOT IN (
			WITH RECURSIVE above(oid) AS (
				SELECT i.inhparent FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid AND c.relkind = 'f'
				UNION
				SELECT i.inhparent FROM pg_inherits i JOIN above ON above.oid = i.inhrelid
			)
			SELECT oid FROM above
		)`

// manyColumns finds the view without its name in SQL, which would be an error for a role that may not use its schema.
const manyColumns = `SELECT v.oid FROM pg_class v JOIN pg_namespace n ON n.oid = v.relnamespace
			WHERE n.nspname = 'information_schema' AND v.relname = 'routines'`

const lentName = `(SELECT quote_ident(a.attname) FROM pg_attribute a WHERE a.attrelid = lent.relation AND a.attnum = con.conkey[1])`

// domainChecksSQL is an array of the conditions of the domain t.
var domainChecksSQL = `CASE WHEN t.typtype = 'd' THEN ARRAY(
	SELECT coalesce(` + startOfCheck("0") + `, '')
	FROM pg_constraint con
	WHERE con.contypid = t.oid AND con.contype = 'c' AND con.convalidated AND ` + isShortCheck + `
	ORDER BY con.conname
) END`

// domainValue is how PostgreSQL writes the value in a condition of a domain.
const domainValue = "VALUE"

// check is what a condition says about the values of one column, other than null. Without
// isList it can have any value but those in not.
type check struct {
	isList bool
	values []checkedValue
	not    []checkedValue
	// casts are the types that the column is converted to before it is compared.
	casts []string
}

// checkedValue is a constant. kind is one of the two below, or the name of its type.
type checkedValue struct{ text, kind string }

const (
	kindText   = " text"
	kindNumber = " number"
)

func (c *check) size() int {
	bytes := 0
	for _, v := range append(slices.Clone(c.values), c.not...) {
		bytes += stringBytes + len(v.text)
	}
	return bytes
}

// and combines two conditions that both hold. The order is that of the first list.
func (c check) and(other check) check {
	both := check{
		isList: c.isList || other.isList,
		values: c.values,
		not:    append(slices.Clone(c.not), other.not...),
		casts:  append(slices.Clone(c.casts), other.casts...),
	}
	switch {
	case !c.isList:
		both.values = other.values
	case other.isList:
		both.values = filter(c.values, func(v checkedValue) bool { return slices.Contains(other.values, v) })
	}
	if both.isList {
		both.values = filter(both.values, func(v checkedValue) bool { return !slices.Contains(both.not, v) })
		both.not = nil
	}
	return both
}

func filter[T any](all []T, keep func(T) bool) (kept []T) {
	for _, each := range all {
		if keep(each) {
			kept = append(kept, each)
		}
	}
	return kept
}

// allowed returns the values that a column of a type can have, or nil if that is not certain.
// typeName is the innermost type of the column.
func (c check) allowed(t Type, typeName string) []string {
	if !c.isList || len(c.values) == 0 || len(c.values) > maxAllowed {
		return nil
	}
	kind, casts := typeName, []string{typeName}
	switch {
	case t.Category == CategoryText:
		kind, casts = kindText, []string{"text", "character varying"}
	case t.Category == CategoryNumber:
		kind = kindNumber
		if casts = widerNumbers(typeName); casts == nil {
			return nil
		}
	case t.Category != CategoryEnum:
		return nil
	}
	if slices.ContainsFunc(c.casts, func(name string) bool { return !slices.Contains(casts, name) }) {
		return nil
	}
	values := make([]string, 0, len(c.values))
	for _, v := range c.values {
		isWhole := typeName != "numeric" && typeName != "double precision"
		if v.kind != kind || len(v.text) > maxAllowedBytes || kind == kindNumber && isWhole && strings.Contains(v.text, ".") {
			return nil
		}
		if !slices.Contains(values, v.text) {
			values = append(values, v.text)
		}
	}
	if t.Category == CategoryEnum && len(t.Values) > 0 {
		return filter(t.Values, func(label string) bool { return slices.Contains(values, label) })
	}
	return values
}

// widerNumbers are the types that hold every number of a type exactly. The numbers of real are not
// those that people write, so it has none.
func widerNumbers(typeName string) []string {
	exact := []string{"smallint", "integer", "bigint", "numeric"}
	if at := slices.Index(exact, typeName); at >= 0 {
		return exact[at:]
	}
	if typeName == "double precision" {
		return []string{typeName}
	}
	return nil
}

// readCheck reads a condition that PostgreSQL wrote, with nothing but pg_catalog in its
// search_path: then a plain "=" is the one of PostgreSQL, and any other has its schema. It
// understands few forms, and says nothing about the rest. column is how the text names the column.
func readCheck(text, column string) check {
	if len(text) > maxCheckText {
		return check{}
	}
	tokens, ok := checkTokens(text)
	if !ok {
		return check{}
	}
	r := checkReader{text: text, tokens: tokens, column: column}
	found, _ := r.condition(0, len(tokens))
	return found
}

type checkToken struct {
	from, to int
	// kind is the first character of a string, a quoted name, or a sign, 'a' for a word and '0' for a number.
	kind byte
	// end is the parenthesis or bracket that closes this one.
	end int
}

var (
	checkWord   = regexp.MustCompile(`^[A-Za-z_\x{80}-\x{10ffff}][A-Za-z0-9_$\x{80}-\x{10ffff}]*`)
	checkNumber = regexp.MustCompile(`^[0-9][0-9.]*(?:[eE][+-]?[0-9]+)?`)
	checkSigns  = regexp.MustCompile(`^[-+*/<>=~!@#%^&|?` + "`" + `]+`)
	plainNumber = regexp.MustCompile(`^-?[0-9]{1,100}(?:\.[0-9]{1,100})?$`)
	wholeNumber = regexp.MustCompile(`^-?[0-9]{1,100}$`)
)

func checkTokens(text string) (tokens []checkToken, ok bool) {
	var open []int
	for at := 0; at < len(text); {
		t := checkToken{from: at, to: at + 1, kind: text[at]}
		switch c := text[at]; {
		case strings.IndexByte(" \n\t\r", c) >= 0:
			at++
			continue
		case c == '\'' || c == '"':
			if t.to = closingQuote(text, at); t.to < 0 {
				return nil, false
			}
		case c == '(' || c == '[':
			open = append(open, len(tokens))
		case c == ')' || c == ']':
			if len(open) == 0 {
				return nil, false
			}
			tokens[open[len(open)-1]].end = len(tokens)
			open = open[:len(open)-1]
		case strings.HasPrefix(text[at:], "::"):
			t.to = at + 2
		default:
			if word := checkWord.FindString(text[at:]); word != "" {
				t.kind, t.to = 'a', at+len(word)
			} else if number := checkNumber.FindString(text[at:]); number != "" {
				t.kind, t.to = '0', at+len(number)
			} else if signs := checkSigns.FindString(text[at:]); signs != "" {
				t.to = at + len(signs)
			}
		}
		tokens = append(tokens, t)
		at = t.to
	}
	return tokens, len(open) == 0
}

// closingQuote returns the place behind the quote that ends what starts at from, or -1.
func closingQuote(text string, from int) int {
	for at := from + 1; at < len(text); at++ {
		if text[at] == text[from] {
			if at+1 == len(text) || text[at+1] != text[from] {
				return at + 1
			}
			at++
		}
	}
	return -1
}

// checkReader reads parts of a condition, each between two tokens.
type checkReader struct {
	text   string
	tokens []checkToken
	column string
}

func (r *checkReader) is(at int, text string) bool {
	return at < len(r.tokens) && r.text[r.tokens[at].from:r.tokens[at].to] == text
}

func (r *checkReader) hasKind(at int, kind byte) bool {
	return at < len(r.tokens) && r.tokens[at].kind == kind
}

// bare removes the parentheses around all of a part.
func (r *checkReader) bare(from, to int) (int, int) {
	for from < to && r.hasKind(from, '(') && r.tokens[from].end == to-1 {
		from, to = from+1, to-1
	}
	return from, to
}

// next is the token behind the one at a place, or behind what it opens.
func (r *checkReader) next(at int) int {
	if end := r.tokens[at].end; end > 0 {
		return end + 1
	}
	return at + 1
}

// split cuts a part at each token with a text that is not inside of parentheses.
func (r *checkReader) split(from, to int, separator string) (parts [][2]int) {
	start := from
	for at := from; at < to; at = r.next(at) {
		if r.is(at, separator) {
			parts = append(parts, [2]int{start, at})
			start = at + 1
		}
	}
	return append(parts, [2]int{start, to})
}

// condition reads a part. known is whether that was possible.
func (r *checkReader) condition(from, to int) (found check, known bool) {
	from, to = r.bare(from, to)
	alternatives, together := r.split(from, to, "OR"), r.split(from, to, "AND")
	switch {
	case len(alternatives) > 1 && len(together) > 1:
		return check{}, false // PostgreSQL would write parentheses.
	case len(alternatives) > 1:
		found.isList = true
		for _, part := range alternatives {
			// A part that is null for a value lets that value in, so each has to be known.
			either, known := r.condition(part[0], part[1])
			if !known || !either.isList {
				return check{}, false
			}
			found.values = append(found.values, either.values...)
			found.casts = append(found.casts, either.casts...)
		}
		return found, true
	case len(together) > 1:
		for _, part := range together {
			// What is not known can only take values away.
			if both, ok := r.condition(part[0], part[1]); ok {
				found, known = found.and(both), true
			}
		}
		return found, known
	}
	return r.comparison(from, to)
}

// comparison reads "column = value", "column = ANY (ARRAY[value, …])", the same with "<>", and "column IS NULL".
func (r *checkReader) comparison(from, to int) (check, bool) {
	if to-from >= 3 && r.is(to-2, "IS") && r.is(to-1, "NULL") {
		casts, ok := r.columnAt(from, to-2)
		return check{isList: true, casts: casts}, ok
	}
	at := from
	for at < to && !r.is(at, "=") && !r.is(at, "<>") {
		at = r.next(at)
	}
	if at >= to {
		return check{}, false
	}
	isEqual := r.is(at, "=")
	left, right := [2]int{from, at}, [2]int{at + 1, to}
	casts, ok := r.columnAt(left[0], left[1])
	if !ok {
		left, right = right, left
		if casts, ok = r.columnAt(left[0], left[1]); !ok {
			return check{}, false
		}
	}
	var values []checkedValue
	if value, ok := r.value(right[0], right[1]); ok {
		values = []checkedValue{value}
	} else if every := "ANY"; right[0] == at+1 {
		if !isEqual {
			every = "ALL"
		}
		if !r.is(right[0], every) || !r.hasKind(right[0]+1, '(') || r.next(right[0]+1) != right[1] {
			return check{}, false
		}
		if values, ok = r.array(right[0]+2, right[1]-1); !ok {
			return check{}, false
		}
	} else {
		return check{}, false
	}
	if isEqual {
		return check{isList: true, values: values, casts: casts}, true
	}
	return check{not: values, casts: casts}, true
}

// array reads "ARRAY[value, …]", which can be converted to another type of array.
func (r *checkReader) array(from, to int) ([]checkedValue, bool) {
	from, to = r.bare(from, to)
	var cast string
	if parts := r.split(from, to, "::"); len(parts) == 2 {
		element, isArray := strings.CutSuffix(r.textOf(parts[1]), "[]")
		if !isArray {
			return nil, false
		}
		cast = element
		from, to = r.bare(parts[0][0], parts[0][1])
	}
	if !r.is(from, "ARRAY") || !r.hasKind(from+1, '[') || r.next(from+1) != to {
		return nil, false
	}
	var values []checkedValue
	for _, part := range r.split(from+2, to-1, ",") {
		value, ok := r.value(part[0], part[1])
		if ok && cast != "" {
			value, ok = value.as(cast)
		}
		if !ok || len(values) > maxAllowed {
			return nil, false
		}
		values = append(values, value)
	}
	return values, true
}

func (r *checkReader) textOf(part [2]int) string {
	if part[0] >= part[1] {
		return ""
	}
	return r.text[r.tokens[part[0]].from:r.tokens[part[1]-1].to]
}

// columnAt reads the column, and the types that it is converted to.
func (r *checkReader) columnAt(from, to int) (casts []string, ok bool) {
	from, to = r.bare(from, to)
	parts := r.split(from, to, "::")
	if len(parts) > 1 {
		for _, part := range parts[1:] {
			casts = append(casts, r.textOf(part))
		}
		inner, ok := r.columnAt(parts[0][0], parts[0][1])
		return append(inner, casts...), ok
	}
	return nil, to == from+1 && r.is(from, r.column)
}

// value reads a constant that is not null.
func (r *checkReader) value(from, to int) (checkedValue, bool) {
	from, to = r.bare(from, to)
	parts := r.split(from, to, "::")
	if len(parts) == 1 {
		if to != from+1 {
			return checkedValue{}, false
		}
		text := r.textOf(parts[0]) // Copied below, because the condition can be long and the values stay in memory.
		switch r.tokens[from].kind {
		case '0':
			return checkedValue{text: strings.Clone(text)}.as("numeric")
		case '\'':
			return checkedValue{text: strings.Clone(strings.ReplaceAll(text[1:len(text)-1], "''", "'"))}, true
		}
		return checkedValue{}, false
	}
	value, ok := r.value(parts[0][0], parts[0][1])
	for _, part := range parts[1:] {
		if ok {
			value, ok = value.as(r.textOf(part))
		}
	}
	return value, ok
}

// as converts a constant to a type, if that surely leaves it as it is. A length, as in
// "character varying(3)", is another type here, because it can cut the text.
func (v checkedValue) as(typeName string) (checkedValue, bool) {
	kind := typeName
	switch typeName {
	case "text", "character varying":
		kind = kindText
	case "bpchar":
		kind = kindText
		v.text = strings.TrimRight(v.text, " ") // They mean nothing there.
	case "smallint", "integer", "bigint":
		kind = kindNumber
		if !wholeNumber.MatchString(v.text) {
			return v, false
		}
	case "numeric", "double precision":
		kind = kindNumber
		if !plainNumber.MatchString(v.text) {
			return v, false
		}
		if strings.Contains(v.text, ".") {
			v.text = strings.TrimRight(strings.TrimRight(v.text, "0"), ".")
		}
	}
	if v.kind != "" && v.kind != kind {
		return v, false
	}
	v.kind = kind
	return v, true
}
