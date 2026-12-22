package builder

import (
	"fmt"

	"github.com/Sealos/plotgres/internal/catalog"
)

// condition is one filter as SQL: strings, and an operand for every value.
type condition struct {
	parts []any
	// For a filter with a parameter.
	parameter     string
	parameterType ParameterType
	valueType     valueType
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
	if t.category == catalog.CategoryEnum && t.domain {
		expression += "::text" // PostgreSQL cannot compare a domain over an enum.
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

// matchSQL looks for a text inside another, ignoring case. A parameter cannot be a
// pattern, because its special characters would have to be escaped in the SQL.
// ILIKE compares lower case as well, so both ways find the same. PostgreSQL refuses
// some of them for a column whose collation is not deterministic.
func matchSQL(expression string, t valueType, f Filter) []any {
	if t.name != typeText && t.name != typeVarchar {
		expression += "::text" // Without it, the padding of character(n) is part of the value.
	}
	if f.Parameter != "" {
		value := operand{parameter: f.Parameter}
		switch f.Operator { //nolint:exhaustive // The default is Contains.
		case StartsWith:
			return []any{"starts_with(lower(", expression, "), lower(", value, "))"}
		case EndsWith:
			return []any{"right(lower(", expression, "), length(lower(", value, "))) = lower(", value, ")"}
		case NotContains:
			return []any{"(strpos(lower(", expression, "), lower(", value, ")) = 0 OR ", expression, " IS NULL)"}
		default:
			return []any{"strpos(lower(", expression, "), lower(", value, ")) > 0"}
		}
	}

	pattern := likeEscaper.Replace(f.Operands[0])
	if f.Operator != StartsWith {
		pattern = "%" + pattern
	}
	if f.Operator != EndsWith {
		pattern += "%"
	}
	value := operand{value: pattern, literal: quoteLiteral(pattern)}
	if f.Operator == NotContains {
		return []any{"(", expression, " NOT ILIKE ", value, " OR ", expression, " IS NULL)"}
	}
	return []any{expression, " ILIKE ", value}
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
		if element.category == catalog.CategoryEnum {
			expression += "::text[]" // The elements could be of a domain over the enum.
		}
		parts = []any{value, fmt.Sprintf(" = ANY (%s)", expression)}
	}
	if f.Operator == NotIncludes {
		return append(append([]any{"("}, parts...), ") IS NOT TRUE")
	}
	return parts
}
