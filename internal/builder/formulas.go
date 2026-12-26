package builder

import (
	"fmt"
	"regexp"
	"slices"

	"github.com/Sealos/plotgres/internal/catalog"
)

// Arithmetic connects two operands of a formula.
type Arithmetic string

// The operators of a formula.
const (
	Plus   Arithmetic = "plus"
	Minus  Arithmetic = "minus"
	Times  Arithmetic = "times"
	Divide Arithmetic = "divide"
)

// Formula is a number that is made of others in the same row, such as price times quantity.
// Columns, filters and later formulas use it by its name, like a column.
type Formula struct {
	Name     string           `json:"name"`
	Operands []FormulaOperand `json:"operands"`
}

// FormulaOperand is a field, which can be an earlier formula, or a fixed Number.
type FormulaOperand struct {
	// Operator is between the result so far and this operand. The first one has none.
	Operator Arithmetic `json:"operator,omitempty"`
	Field
	Number string `json:"number,omitempty"`
	// EmptyAsZero takes 0 in place of a missing value. Otherwise the result is empty.
	EmptyAsZero bool `json:"empty_as_zero,omitempty"`
}

const (
	maxFormulas        = 20
	maxFormulaOperands = 10
	// maxFormulaBytes is for the SQL of one formula, with those inside of it.
	maxFormulaBytes = 2000
)

// fixedNumber has no exponent and no sign but a minus, and is short, because it is written into the SQL that runs.
var fixedNumber = regexp.MustCompile(`^-?\d{1,30}(\.\d{1,30})?$`)

var zero = regexp.MustCompile(`^-?0+(\.0+)?$`)

// binding is how tightly the parts of an expression hold together.
type binding int

const (
	single binding = iota
	product
	sum
)

// term is a part of a formula.
type term struct {
	expression
	binding binding
	// isWhole is whether PostgreSQL would calculate with integers, which overflow and divide without a rest.
	isWhole bool
	number  string
	tables  []string
	// addends has the tables of each part that is added up, as if there were no parentheses: a * (b + c) is a * b + a * c.
	// A fixed number is one without a table, and is left out beside others.
	addends [][]string
}

// checkFormulas prepares the formulas for whatever uses them. One that is wrong is known without its SQL,
// so that it is reported only once.
func (b *compiler) checkFormulas() {
	if b.tooMany("formulas", len(b.definition.Formulas), maxFormulas) {
		return
	}
	for i, f := range b.definition.Formulas {
		part := fmt.Sprintf("formulas[%d]", i)
		before := len(b.errors)
		if b.checkName(part+".name", f.Name) {
			if _, exists := b.formulas[f.Name]; exists {
				b.fail(part+".name", "is already used")
				continue
			}
		}
		result := b.formula(part, f)
		if len(b.errors) > before {
			result = nil
		}
		b.formulas[f.Name] = result
	}
}

func (b *compiler) formula(part string, f Formula) *term {
	if len(f.Operands) < 2 {
		b.fail(part+".operands", "must have at least two entries")
		return nil
	}
	if b.tooMany(part+".operands", len(f.Operands), maxFormulaOperands) {
		return nil
	}
	var result *term
	for i, o := range f.Operands {
		at := fmt.Sprintf("%s.operands[%d]", part, i)
		next := b.term(at, o)
		switch {
		case i == 0 && o.Operator != "":
			b.fail(at+".operator", "must be empty for the first value")
			return nil
		case i > 0 && !slices.Contains([]Arithmetic{Plus, Minus, Times, Divide}, o.Operator):
			b.fail(at+".operator", "must be plus, minus, times or divide")
			return nil
		case o.Operator == Divide && zero.MatchString(o.Number):
			b.fail(at+".number", "must not be zero, because nothing can be divided by it")
			return nil
		case next == nil: // The others can be wrong too.
			result = nil
			continue
		case i == 0:
			result = next
		case result != nil:
			result = calculate(*result, o.Operator, *next)
		}
		if result != nil && len(result.sql) > maxFormulaBytes {
			b.fail(part, "is too long, with the formulas in it")
			return nil
		}
	}
	if result != nil {
		result.name = f.Name
	}
	return result
}

// term checks an operand and writes it as SQL.
func (b *compiler) term(part string, o FormulaOperand) *term {
	if o.Number != "" {
		if !fixedNumber.MatchString(o.Number) {
			b.fail(part+".number", "must be a number, such as 12.5")
			return nil
		}
		if o.Alias != "" || o.Column != "" || o.Formula != "" || len(o.JSONPath) > 0 || o.JSONType != "" || o.JSONLenient {
			b.fail(part+".number", "cannot be combined with a column")
			return nil
		}
		t := term{expression: expression{sql: o.Number, t: valueType{category: catalog.CategoryNumber, name: typeNumeric}}, number: o.Number, addends: [][]string{nil}}
		t.isWhole = integerPattern.MatchString(o.Number)
		if o.Number[0] == '-' {
			t.sql = "(" + o.Number + ")" // Two in a row would begin a comment.
		}
		return &t
	}
	if o.Formula != "" {
		if _, exists := b.formulas[o.Formula]; !exists {
			b.fail(part+".formula", "must be a formula before this one")
			return nil
		}
	}
	e, ok := b.field(part, o.Field)
	if !ok {
		return nil
	}
	if e.t.category != catalog.CategoryNumber {
		b.fail(part+".column", "is not a number, so it cannot be used in a calculation")
		return nil
	}
	t := term{expression: e, isWhole: integerBits[e.t.name] != 0, tables: []string{o.Alias}, addends: [][]string{{o.Alias}}}
	if o.Formula != "" {
		inner := b.formulas[o.Formula]
		t.binding, t.tables, t.addends = inner.binding, inner.tables, inner.addends
	}
	if e.t.name == typeReal {
		t.sql += "::double precision" // As a real, the result would lose digits.
		t.t = valueType{category: catalog.CategoryNumber, name: typeDouble}
	}
	if o.EmptyAsZero && e.nullable && o.Operator != Divide { // Dividing by nothing and by zero gives the same.
		t.sql, t.binding, t.nullable = "COALESCE("+t.sql+", 0)", single, false
	}
	return &t
}

// calculate combines two terms. The result is a numeric, which neither overflows nor cuts off what is behind the
// point, unless one of them is a floating point number.
func calculate(left term, operator Arithmetic, right term) *term {
	result := term{binding: sum}
	result.t = valueType{category: catalog.CategoryNumber, name: typeNumeric}
	if left.t.isFloat() || right.t.isFloat() {
		result.t.name = typeDouble
	}
	result.nullable = left.nullable || right.nullable
	result.tables = together(left.tables, right.tables)
	result.addends = addendsOf(left, operator, right)
	if operator == Divide && right.number == "" {
		right.sql, right.binding, result.nullable = "NULLIF("+right.sql+", 0)", single, true
	}
	if left.isWhole && right.isWhole {
		if left.number != "" && right.number == "" {
			right.sql += "::numeric"
		} else {
			left.sql += "::numeric"
		}
	}
	symbol := map[Arithmetic]string{Plus: " + ", Minus: " - ", Times: " * ", Divide: " / "}[operator]
	if operator == Times || operator == Divide {
		result.binding = product
	}
	if left.binding > result.binding {
		left.sql = "(" + left.sql + ")"
	}
	if right.binding >= result.binding {
		right.sql = "(" + right.sql + ")"
	}
	result.sql = left.sql + symbol + right.sql
	return &result
}

// together returns the names in one of two lists, sorted.
func together(a, b []string) []string {
	all := slices.Concat(a, b)
	slices.Sort(all)
	return slices.Compact(all)
}

func addendsOf(left term, operator Arithmetic, right term) [][]string {
	var all [][]string
	switch operator {
	case Plus, Minus:
		all = slices.Concat(left.addends, right.addends)
		if len(left.tables)+len(right.tables) > 0 {
			all = slices.DeleteFunc(all, func(tables []string) bool { return len(tables) == 0 })
		}
	case Times:
		for _, l := range left.addends {
			for _, r := range right.addends {
				all = append(all, together(l, r))
			}
		}
	case Divide: // Dividing by a sum cannot be taken apart.
		for _, l := range left.addends {
			all = append(all, together(l, right.tables))
		}
	}
	slices.SortFunc(all, slices.Compare)
	return slices.CompactFunc(all, slices.Equal)
}

// addedUp returns the aliases from whose rows a column is made. If it adds up a formula, there is a list for each part
// that is added: price times quantity has a value for each pair of rows, but in shipping plus price each has its own.
func (b *compiler) addedUp(c Column) [][]string {
	if f := b.formulas[c.Formula]; f != nil && len(f.tables) > 0 {
		if c.Aggregate == Count {
			return [][]string{f.tables}
		}
		return f.addends
	}
	if c.Alias == "" {
		return [][]string{{b.definition.Source.Alias}} // Counting rows means those of the source.
	}
	return [][]string{{c.Alias}}
}
