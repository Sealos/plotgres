package parameters

import (
	"encoding/json"
	"fmt"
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
	before := strings.TrimRight(t.sql[:p.start], " \t\r\n")
	after := strings.TrimLeft(t.sql[p.end:], " \t\r\n")
	if strings.HasPrefix(after, "::") {
		return nil // Whoever writes the type knows that it is an array.
	}
	list, inParentheses := strings.CutSuffix(before, "(")
	list = strings.TrimRight(list, " \t\r\n")
	isIn := inParentheses && len(list) > 2 && strings.EqualFold(list[len(list)-2:], "in") && !isWord(list[len(list)-3])
	if !isIn && !strings.HasSuffix(before, "=") && !strings.HasSuffix(before, "<>") {
		return nil
	}
	return server.Invalid("invalid_parameters", fmt.Sprintf(
		"%[1]s can have several values. Write column = ANY({{%[1]s}}), or column <> ALL({{%[1]s}}) for all others.", p.name))
}
