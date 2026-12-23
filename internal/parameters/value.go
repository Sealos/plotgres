package parameters

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Sealos/plotgres/internal/server"
)

// maxValues is how many values one parameter can have at once.
const maxValues = 1000

// Value is what a parameter has: nil for NULL, one text in PostgreSQL's format, or several if the
// parameter is Multiple. In JSON it is null, a text or a list of texts.
type Value []string

// One is a single value.
func One(text string) Value { return Value{text} }

// UnmarshalJSON implements json.Unmarshaler.
func (v *Value) UnmarshalJSON(encoded []byte) error {
	*v = nil
	switch {
	case string(encoded) == "null":
		return nil
	case len(encoded) > 0 && encoded[0] == '[':
		var texts []*string
		if err := json.Unmarshal(encoded, &texts); err != nil {
			return err
		}
		for _, text := range texts {
			if text == nil {
				return fmt.Errorf("a list of values has only texts")
			}
			*v = append(*v, *text)
		}
		return nil
	}
	var text string
	if err := json.Unmarshal(encoded, &text); err != nil {
		return err
	}
	*v = Value{text}
	return nil
}

// MarshalJSON implements json.Marshaler.
func (v Value) MarshalJSON() ([]byte, error) {
	switch len(v) {
	case 0:
		return []byte("null"), nil
	case 1:
		return json.Marshal(v[0])
	}
	return json.Marshal([]string(v))
}

// WithoutEmpty leaves out empty texts, which are no values in a filter.
func (v Value) WithoutEmpty() Value {
	return slices.DeleteFunc(slices.Clone(v), func(text string) bool { return text == "" })
}

// Bytes is how long the texts are together.
func (v Value) Bytes() (sum int) {
	for _, text := range v {
		sum += len(text)
	}
	return sum
}

// unique leaves out what is there already, and keeps the order.
func (v Value) unique() Value {
	if len(v) < 2 {
		return v
	}
	seen, kept := make(map[string]bool, len(v)), make(Value, 0, len(v))
	for _, text := range v {
		if !seen[text] {
			seen[text] = true
			kept = append(kept, text)
		}
	}
	return kept
}

var arrayEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

// Array writes several values as PostgreSQL gets them.
func (v Value) Array() string { return v.array() }

// array writes the values as one array of PostgreSQL. All of them are quoted, so that none can be
// taken for NULL or for a part of the array.
func (v Value) array() string {
	var out strings.Builder
	out.WriteByte('{')
	for i, text := range v {
		if i > 0 {
			out.WriteByte(',')
		}
		out.WriteByte('"')
		_, _ = arrayEscaper.WriteString(&out, text) // A strings.Builder never fails.
		out.WriteByte('"')
	}
	out.WriteByte('}')
	return out.String()
}

// bound has what PostgreSQL gets for each place, by its key. nil is NULL.
type bound map[string]*string

// bind writes the values as PostgreSQL gets them: several as one array, and both sides of periods.
func bind(declared []Parameter, values Values, calendar Calendar) bound {
	texts := make(bound, len(values))
	for _, p := range declared {
		switch value := values[p.Name]; {
		case value == nil:
			texts[p.Name] = nil
		case p.Multiple:
			text := value.array()
			texts[p.Name] = &text
		default:
			texts[p.Name] = &value[0]
		}
	}
	for name, bounds := range PeriodsIn(declared, values, calendar) {
		texts[place{name: name, side: sideStart}.key()], texts[place{name: name, side: sideEnd}.key()] = &bounds.Start, &bounds.End
	}
	return texts
}

// checkMultiple refuses SQL that compares several values as if they were one. PostgreSQL would take
// the list for a single text, and find nothing without an error.
func (t Template) checkMultiple(p place) error {
	const space = " \t\r\n"
	before, after := strings.TrimRight(t.sql[:p.start], space), strings.TrimLeft(t.sql[p.end:], space)
	isTyped := strings.HasPrefix(after, "::")
	// Parentheses around it alone change nothing.
	for !isTyped && !p.isListed && strings.HasSuffix(before, "(") && strings.HasPrefix(after, ")") && !endsWithWord(strings.TrimRight(before[:len(before)-1], space)) {
		before, after = strings.TrimRight(before[:len(before)-1], space), strings.TrimLeft(after[1:], space)
		isTyped = strings.HasPrefix(after, "::")
	}
	if isTyped {
		return nil // Whoever writes the type knows that it is an array.
	}
	compared := slices.ContainsFunc([]string{"=", "<>", "!=", "<=", ">=", "<", ">"}, func(sign string) bool {
		// Operators such as => and <@ are others.
		rest, isBefore := strings.CutSuffix(before, sign)
		next, isAfter := strings.CutPrefix(after, sign)
		return isBefore && !endsWithSign(rest) && !endsWithArray(strings.TrimRight(rest, space)) ||
			isAfter && (next == "" || !strings.ContainsRune(operatorSigns, rune(next[0]))) && !startsWithArray(strings.TrimLeft(next, space))
	})
	if !p.isListed && !compared {
		return nil
	}
	return server.Invalid("invalid_parameters", fmt.Sprintf(
		"%[1]s can have several values. Write column = ANY({{%[1]s}}), or column <> ALL({{%[1]s}}) for all others.", p.name))
}

// operatorSigns are those of which PostgreSQL makes operators.
const operatorSigns = "+-*/<>=~!@#%^&|`?"

var (
	// arrayCast is what makes an array of a value. The types with several words are named, so that the brackets are
	// not those of something further on.
	arrayCast      = `\s*::\s*(?i:double\s+precision|(?:character|bit)\s+varying|time(?:stamp)?\s*(?:\(\d\))?\s*with(?:out)?\s+time\s+zone|(?:"[^"]+"|\w+)(?:\.(?:"[^"]+"|\w+))?)\s*(?:\([\d, ]*\))?\s*(?:\[\d*\]\s*)+`
	arrayAtStart   = regexp.MustCompile(`^(?i:array\s*[\[(]|('([^']|'')*'|[\w".]+)` + arrayCast + `)`)
	arrayCastAtEnd = regexp.MustCompile(arrayCast + `$`)
	arrayWordAtEnd = regexp.MustCompile(`(?i)(^|[^\w".])array\s*$`)
)

// longestArrayCast is in bytes. To find something at the end, a pattern reads everything before it.
const longestArrayCast = 200

// startsWithArray and endsWithArray report whether an operand next to a comparison is written as an array, so that several
// values can be compared with it as a whole.
func startsWithArray(sql string) bool { return arrayAtStart.MatchString(sql) }

func endsWithArray(sql string) bool {
	if !strings.HasSuffix(sql, "]") {
		return false
	}
	if arrayCastAtEnd.MatchString(sql[max(0, len(sql)-longestArrayCast):]) {
		return true
	}
	// Otherwise the brackets are those of ARRAY[…], or of an element of a column.
	depth, quote := 0, byte(0)
	for at := len(sql) - 1; at >= 0; at-- {
		switch c := sql[at]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == ']':
			depth++
		case c == '[':
			if depth--; depth == 0 {
				return arrayWordAtEnd.MatchString(sql[max(0, at-longestArrayCast):at])
			}
		}
	}
	return false
}

func endsWithSign(sql string) bool {
	return sql != "" && strings.ContainsRune(operatorSigns, rune(sql[len(sql)-1]))
}

// endsWithWord also takes a quoted name and the end of a comment for a word, because a function can be there.
func endsWithWord(sql string) bool {
	return sql != "" && (isWord(sql[len(sql)-1]) || strings.HasSuffix(sql, `"`) || strings.HasSuffix(sql, "*/"))
}
