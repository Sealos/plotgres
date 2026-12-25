package builder

import (
	"fmt"
	"slices"

	"github.com/Sealos/plotgres/internal/catalog"
	"github.com/Sealos/plotgres/internal/parameters"
)

// condition is one filter as SQL: strings, and an operand for every value.
type condition struct {
	parts []any
	// For a filter with a parameter.
	parameter     string
	parameterType ParameterType
	valueType     valueType
	group         int
	// choosesCohorts means that it is about the first time of people and not about rows, see Cohort.
	choosesCohorts bool
}

// where joins conditions. Those of a group are together, where the first of them is, and joined the other way
// than the groups.
func where(conditions []condition, matchAny bool, line string) []any {
	var parts []any
	between, inside := line+"  AND ", " OR "
	if matchAny {
		between, inside = line+"   OR ", " AND "
	}
	written := map[int]bool{}
	for _, c := range conditions {
		if c.group != 0 && written[c.group] {
			continue
		}
		together := []condition{c}
		if c.group != 0 {
			written[c.group] = true
			together = slices.DeleteFunc(slices.Clone(conditions), func(other condition) bool { return other.group != c.group })
		}
		if len(parts) > 0 {
			parts = append(parts, between)
		}
		isGroup := len(together) > 1
		if isGroup {
			parts = append(parts, "(")
		}
		for i, each := range together {
			if i > 0 {
				parts = append(parts, inside)
			}
			// AND binds more tightly than OR, but not everybody knows that.
			isPair := slices.Contains(each.parts, any(" AND ")) && (isGroup && !matchAny || !isGroup && matchAny)
			if isPair {
				parts = append(parts, "(")
			}
			parts = append(parts, each.parts...)
			if isPair {
				parts = append(parts, ")")
			}
		}
		if isGroup {
			parts = append(parts, ")")
		}
	}
	return parts
}

// narrowing are the operators with which a value says exactly which rows somebody can see. A new one is not among them by itself.
var narrowing = []Operator{Equals, In, Includes, Less, LessOrEqual, Greater, GreaterOrEqual, Between, InPeriod}

// AlwaysFilters reports whether a row has to match each filter with this parameter, whatever the other filters are: none of
// them is joined with or. It says what where does, for all filters: one without a value is not looked at more closely.
// The value also has to be what is in the row, or its limit. Contains lets Joanna through for Ann, and not equals everybody else.
func (d Definition) AlwaysFilters(parameter string) bool {
	for i, f := range d.Filters {
		if f.Parameter != parameter {
			continue
		}
		if !slices.Contains(narrowing, f.Operator) || d.choosesCohorts(f.Field) { // A cohort is always whole.
			return false
		}
		for j, other := range d.Filters {
			isTogether := f.Group != 0 && f.Group == other.Group
			if i != j && isTogether != d.MatchAny { // Inside of a group, it is the other way round.
				return false
			}
		}
	}
	return true
}

// comparisons are the operators that compare with one operand. A date on a column
// with a time stands for the whole day, so a comparison is with its start or its end.
var comparisons = map[Operator]struct{ symbol, daySymbol string }{
	Less:           {"<", "<"},
	LessOrEqual:    {"<=", "<"},
	Greater:        {">", ">="},
	GreaterOrEqual: {">=", ">="},
}

// usesDayEnd says that a comparison with a day is with the start of the next one.
func usesDayEnd(operator Operator) bool { return operator == LessOrEqual || operator == Greater }

// filterSQL writes a checked filter on the expression. Values are the operands, or
// one parameter.
func filterSQL(expression string, t valueType, f Filter, p ParameterType) []any {
	if f.Operator == IsEmpty || f.Operator == IsNotEmpty {
		test := map[Operator]string{IsEmpty: " IS NULL", IsNotEmpty: " IS NOT NULL"}[f.Operator]
		if t.category == catalog.CategoryOther {
			// For a composite type, IS NULL and IS NOT NULL look at each of its fields.
			test = map[Operator]string{IsEmpty: " IS NOT DISTINCT FROM NULL", IsNotEmpty: " IS DISTINCT FROM NULL"}[f.Operator]
		}
		return []any{expression, test}
	}
	if t.category == catalog.CategoryArray || t.category == catalog.CategoryRange {
		return includesSQL(expression, t, f)
	}
	if t.category == catalog.CategoryDate && len(f.JSONPath) == 0 {
		// The column can have become a timestamp since the schema was read. PostgreSQL would
		// compare it with midnight, without an error. For a date, the cast does nothing.
		expression += "::date"
	}
	if t.category == catalog.CategoryEnum && t.domain {
		expression += "::text" // PostgreSQL cannot compare a domain over an enum.
	}
	if f.Operator == InPeriod {
		side := func(isEnd bool) operand {
			o := operand{parameter: f.Parameter, period: true, isEnd: isEnd}
			if f.Parameter == "" {
				o.value = f.Operands[0]
			}
			return o
		}
		return []any{expression, " >= ", side(false), " AND ", expression, " < ", side(true)}
	}
	if f.Parameter != "" && f.Operator == In {
		return []any{expression, " = ANY (", operand{parameter: f.Parameter, several: true}, ")"}
	}
	if f.Parameter != "" && f.Operator == NotIn {
		return []any{"(", expression, " <> ALL (", operand{parameter: f.Parameter, several: true}, ") OR ", expression, " IS NULL)"}
	}
	if t.category == catalog.CategoryTimestamp && f.Operator != Between {
		if p == ParameterDate || p == "" && isDate(f.Operands[0]) {
			return daySQL(expression, f)
		}
	}

	value := func(i int) operand {
		if f.Parameter != "" {
			return operand{parameter: f.Parameter}
		}
		return t.fixed(f.Operands[i])
	}
	switch f.Operator { //nolint:exhaustive // The default covers the comparisons.
	case Equals:
		return []any{expression, " = ", value(0)}
	case NotEquals:
		return []any{expression, " IS DISTINCT FROM ", value(0)}
	case In, NotIn:
		parts := []any{expression, " IN ("}
		if f.Operator == NotIn {
			parts = []any{"(", expression, " NOT IN ("}
		}
		for i := range f.Operands {
			if i > 0 {
				parts = append(parts, ", ")
			}
			parts = append(parts, value(i))
		}
		parts = append(parts, ")")
		if f.Operator == NotIn {
			parts = append(parts, " OR ", expression, " IS NULL)")
		}
		return parts
	case Between:
		if t.category != catalog.CategoryTimestamp || !isDate(f.Operands[1]) {
			return []any{expression, " BETWEEN ", value(0), " AND ", value(1)}
		}
		return []any{expression, " >= ", value(0), " AND ", expression, " < ", t.fixed(nextDay(f.Operands[1]))}
	case Contains, NotContains, StartsWith, EndsWith:
		return matchSQL(expression, t, f)
	default:
		return []any{expression, " " + comparisons[f.Operator].symbol + " ", value(0)}
	}
}

// daySQL compares a timestamp with a whole day. Adding one to a date, unlike adding
// 24 hours to a time, is right when daylight saving changes.
func daySQL(expression string, f Filter) []any {
	day := func(end bool) []any {
		if f.Parameter != "" {
			if end {
				return []any{operand{parameter: f.Parameter}, "::date + 1"}
			}
			return []any{operand{parameter: f.Parameter}, "::date"}
		}
		value := f.Operands[0]
		if end {
			value = nextDay(value)
		}
		return []any{operand{value: value, literal: quoteLiteral(value)}}
	}
	join := func(groups ...[]any) []any {
		var parts []any
		for _, group := range groups {
			parts = append(parts, group...)
		}
		return parts
	}
	switch f.Operator { //nolint:exhaustive // The default covers the comparisons.
	case Equals:
		return join([]any{expression, " >= "}, day(false), []any{" AND ", expression, " < "}, day(true))
	case NotEquals:
		return join([]any{"(", expression, " < "}, day(false), []any{" OR ", expression, " >= "}, day(true),
			[]any{" OR ", expression, " IS NULL)"})
	default:
		return join([]any{expression, " " + comparisons[f.Operator].daySymbol + " "}, day(usesDayEnd(f.Operator)))
	}
}

// matchSQL looks for a text inside another, ignoring case. A parameter is compared with
// the same operator as a fixed value, which takes lower case from the collation of the
// column for both sides.
func matchSQL(expression string, t valueType, f Filter) []any {
	if t.name != typeText && t.name != typeVarchar {
		expression += "::text" // Without it, the padding of character(n) is part of the value.
	}
	if t.nondeterministic {
		// PostgreSQL has no ILIKE for these. The default of the database is never one.
		expression += ` COLLATE "default"`
	}
	anyStart, anyEnd := f.Operator != StartsWith, f.Operator != EndsWith
	var pattern []any
	if f.Parameter != "" {
		// Not the usual backslash, which would need more escaping in a literal.
		pattern = []any{"replace(replace(replace(", operand{parameter: f.Parameter}, ", '!', '!!'), '%', '!%'), '_', '!_')"}
		if anyStart {
			pattern = append([]any{"'%' || "}, pattern...)
		}
		if anyEnd {
			pattern = append(pattern, " || '%'")
		}
		pattern = append(pattern, " ESCAPE '!'")
	} else {
		text := likeEscaper.Replace(f.Operands[0])
		if anyStart {
			text = "%" + text
		}
		if anyEnd {
			text += "%"
		}
		pattern = []any{operand{value: text, literal: quoteLiteral(text)}}
	}
	if f.Operator == NotContains {
		return append(append([]any{"(", expression, " NOT ILIKE "}, pattern...), " OR ", expression, " IS NULL)")
	}
	return append([]any{expression, " ILIKE "}, pattern...)
}

// includesSQL looks for a value in an array or a range. IS NOT TRUE also covers an
// array that has empty elements, for which PostgreSQL answers null.
func includesSQL(expression string, t valueType, f Filter) []any {
	element, _ := t.elementType()
	value := operand{parameter: f.Parameter}
	if f.Parameter == "" {
		value = element.fixed(f.Operands[0])
	}
	var parts []any
	if t.category == catalog.CategoryRange {
		cast := element.name
		if cast == typeTimestamptz {
			cast = "timestamptz"
		}
		if f.Parameter == "" {
			value = operand{value: value.value, literal: quoteLiteral(value.value)}
		}
		parts = []any{expression, " @> ", value, "::" + cast}
	} else {
		switch element.category { //nolint:exhaustive // The others compare as they are.
		case catalog.CategoryEnum:
			expression += "::text[]" // The elements could be of a domain over the enum.
		case catalog.CategoryDate:
			expression += "::date[]" // As for a single date.
		}
		parts = []any{value, fmt.Sprintf(" = ANY (%s)", expression)}
	}
	if f.Operator == NotIncludes {
		return append(append([]any{"("}, parts...), ") IS NOT TRUE")
	}
	return parts
}

// matchingSQL writes a filter with a Match.
func matchingSQL(expression string, t valueType, f Filter) []any {
	text := "format('%s', " + expression + ")" // The same as the text of a result, which a cast is not for every type.
	if f.Operator == Contains {
		return matchSQL(text, valueType{category: catalog.CategoryText, name: typeText, nondeterministic: t.nondeterministic}, f)
	}
	var alike [][]any
	texts, fitting := []string{}, []string{}
	comparable := slices.ContainsFunc(t.operators(), func(o OperatorOption) bool { return o.Operator == Equals })
	for _, value := range f.Operands {
		switch {
		case f.Match == MatchText || !comparable || t.check(value) != nil:
			texts = append(texts, value)
		case t.category == catalog.CategoryTimestamp: // A date stands for its whole day.
			alike = append(alike, filterSQL(expression, t, Filter{Operator: Equals, Operands: []string{value}}, ""))
		default:
			fitting = append(fitting, value)
		}
	}
	if len(fitting) > 0 {
		alike = append(alike, filterSQL(expression, t, Filter{Operator: In, Operands: fitting}, ""))
	}
	if len(texts) > 0 {
		array := parameters.Value(texts).Array()
		// Byte for byte, whatever the collation of the column is.
		alike = append(alike, []any{text, ` COLLATE "C" = ANY (`, operand{value: array, literal: quoteLiteral(array), boundCast: "::text[]"}, ")"})
	}
	parts := []any{"("}
	for i, each := range alike {
		if i > 0 {
			parts = append(parts, " OR ")
		}
		parts = append(parts, each...)
	}
	return append(parts, ")")
}
