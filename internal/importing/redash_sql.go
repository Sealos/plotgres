package importing

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Sealos/plotgres/internal/parameters"
)

// rdValues reads what a parameter of Redash has: a value, several, or the start and the end of a range.
func rdValues(raw json.RawMessage) []string {
	var span struct {
		Start string `json:"start"`
		End   string `json:"end"`
	}
	if json.Unmarshal(raw, &span) == nil && (span.Start != "" || span.End != "") {
		return []string{span.Start + "~" + span.End}
	}
	return valuesOf(raw)
}

// rdInput is a parameter while its SQL is converted.
type rdInput struct {
	rdParameter
	name string
	// raw is where the value was put into the SQL without quotes, although it is a text.
	raw bool
}

var isNumber = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)

func (p rdParameter) options() []string {
	options := []string{}
	for _, line := range strings.Split(p.Enum, "\n") {
		if line = strings.TrimRight(line, "\r"); line != "" {
			options = append(options, line)
		}
	}
	return options
}

// hasNumbers is whether everything that is known about its values says that they are numbers.
func (p rdParameter) hasNumbers() bool {
	known := append(p.options(), rdValues(p.Value)...)
	return len(known) > 0 && !slices.ContainsFunc(known, func(value string) bool { return !isNumber.MatchString(value) })
}

func (p rdParameter) isRange() bool {
	return strings.HasSuffix(p.Type, "-range") || strings.HasSuffix(p.Type, "-range-with-seconds")
}

func (p rdParameter) hasTime() bool { return strings.HasPrefix(p.Type, "datetime") }

// quotes is whether Redash itself puts each of several values into quotes.
func (p rdParameter) quotes() bool {
	return p.Multi != nil && p.Multi.Prefix == "'" && p.Multi.Suffix == "'"
}

// convertSQL writes the query of Redash for Plotgres. Redash puts the text of a value into the SQL, and Plotgres gives it to
// PostgreSQL apart from the SQL. So the quotes around it go.
func (q *rdQuestion) convertSQL() error {
	if len(q.query.Query) > maxBytesOfSQL {
		return errors.New("it is too long")
	}
	pieces, err := split(q.query.Query, false)
	if err != nil {
		return err
	}
	if len(pieces) > 2*maxTags {
		return errors.New("it uses parameters in too many places")
	}
	given, inputs := newNames(), map[string]*rdInput{}
	order := []*rdInput{}
	add := func(p rdParameter) *rdInput {
		input := &rdInput{rdParameter: p, name: given.of(p.Name)}
		inputs[p.Name] = input
		order = append(order, input)
		return input
	}
	for _, p := range q.query.Options.Parameters {
		if _, ok := inputs[p.Name]; !ok {
			add(p)
		}
	}
	// find returns the parameter of a tag, and which side of a range it is.
	find := func(text string) (*rdInput, string, error) {
		text = strings.TrimSpace(strings.TrimPrefix(text, "&"))
		if text == "" || strings.ContainsRune("#^/>=", rune(text[0])) {
			return nil, "", cannot("it has the condition {{%s}}, which is no parameter", cut(text, 60))
		}
		if input, ok := inputs[text]; ok && !input.isRange() {
			return input, "", nil
		}
		for _, side := range []string{"start", "end"} {
			if input := inputs[strings.TrimSuffix(text, "."+side)]; input != nil && input.isRange() && strings.HasSuffix(text, "."+side) {
				return input, side, nil
			}
		}
		if input, ok := inputs[text]; ok {
			return nil, "", cannot("it uses the range %s without its start or end", input.Name)
		}
		return add(rdParameter{Name: text, Title: text, Type: "text"}), "", nil
	}
	out := &strings.Builder{}
	for _, p := range pieces {
		switch p.kind {
		case code:
			out.WriteString(p.text)
		case tag:
			if strings.HasPrefix(p.text, "!") { // A comment.
				continue
			}
			input, side, err := find(p.text)
			if err != nil {
				return err
			}
			if isAfterOrder(out.String()) {
				return errOrder
			}
			expression, err := input.unquoted(side)
			if err != nil {
				return err
			}
			out.WriteString(expression)
		case quoted:
			expression, err := q.quoted(p, find)
			if err != nil {
				return err
			}
			appendValue(out, expression)
		case open, closing: // Only Metabase has them.
		}
	}
	for _, input := range order {
		if err := q.declare(input); err != nil {
			return err
		}
	}
	q.SQL = useArrays(out.String(), q.Parameters)
	return nil
}

// unquoted is for a value that stands in the SQL without quotes.
func (p *rdInput) unquoted(side string) (string, error) {
	switch {
	case p.isRange():
		return p.bound(side), nil
	case p.Type == "number":
	case strings.HasPrefix(p.Type, "date"):
	case p.Multi != nil && (p.quotes() || p.Multi.Prefix == "" && p.hasNumbers()):
		if separator := strings.TrimSpace(p.Multi.Separator); separator != "" && separator != "," {
			return "", cannot("the values of %s have %q between them", p.Name, separator)
		}
	case p.Multi == nil && p.hasNumbers():
		p.raw = true
	default:
		return "", cannot("the value of %s becomes a part of the SQL itself, such as the name of a column. Plotgres gives PostgreSQL only values", p.Name)
	}
	return placeholder(p.name), nil
}

// bound is one side of a range. The end of a period in Plotgres is the first day after it, and that of Redash the last one.
func (p *rdInput) bound(side string) string {
	switch {
	case side == "start":
		return "{{" + p.name + ".start}}"
	case p.Type == "datetime-range-with-seconds":
		return "({{" + p.name + ".end}}::date - interval '1 second')"
	case p.hasTime():
		return "({{" + p.name + ".end}}::date - interval '1 minute')"
	}
	return "({{" + p.name + ".end}}::date - 1)"
}

var timeOfDay = regexp.MustCompile(`^[ T]([0-9]{1,2}:[0-9]{2}(?::[0-9]{2}(?:\.[0-9]+)?)?)$`)

// quoted is for a string with values in it.
func (q *rdQuestion) quoted(p piece, find func(string) (*rdInput, string, error)) (string, error) {
	// A day with a time after it, such as '{{ day }} 23:59:59', has to stay a point in time.
	if len(p.parts) == 2 && p.parts[0].kind == tag && p.parts[1].kind == code {
		input, side, err := find(p.parts[0].text)
		if err != nil {
			return "", err
		}
		if match := timeOfDay.FindStringSubmatch(p.parts[1].text); match != nil && (input.Type == "date" || input.Type == "date-range") {
			day := placeholder(input.name)
			if input.isRange() {
				day = input.bound(side)
			}
			return "(" + day + "::date + time '" + match[1] + "')", nil
		}
	}
	return p.join(func(text string) (string, error) {
		input, side, err := find(text)
		switch {
		case err != nil:
			return "", err
		case input.isRange():
			if bound := input.bound(side); len(p.parts) == 1 {
				return bound, nil
			} else if side == "start" {
				return "{{" + input.name + ".start}}::text", nil
			} else {
				return bound + "::text", nil
			}
		case input.Multi != nil:
			separator := input.Multi.Separator
			if separator == "" {
				separator = ","
			}
			if input.Multi.Prefix != "" || input.Multi.Suffix != "" {
				return "", cannot("%s has several values with quotes inside of a text", input.Name)
			}
			return "array_to_string({{" + input.name + "}}::text[], '" + strings.ReplaceAll(separator, "'", "''") + "')", nil
		}
		return placeholder(input.name), nil
	})
}

// declare adds the parameter to the question.
func (q *rdQuestion) declare(input *rdInput) error {
	p := parameters.Parameter{Name: input.name, Label: cut(oneLine(input.Title), 200), Type: parameters.Text, Multiple: input.Multi != nil}
	switch {
	case input.isRange():
		p.Type = parameters.Period
		if input.hasTime() {
			q.approximate(fmt.Sprintf("%s was a range with times. It is a period of whole days here.", labelOf(p)), "")
		}
	case input.Type == "date":
		p.Type = parameters.Date
	case input.hasTime():
		p.Type = parameters.Timestamp
	case input.Type == "number", input.raw, p.Multiple && !input.quotes() && input.hasNumbers():
		p.Type = parameters.Number
	case input.Type == "text-pattern":
		q.approximate(fmt.Sprintf("The pattern for the values of %s is left out.", labelOf(p)), "")
	}
	// Redash asks for a value before it runs.
	p.Required = true
	values := rdValues(input.Value)
	if slices.ContainsFunc(values, func(value string) bool { return value == "d_now" || value == "d_yesterday" }) && p.Type != parameters.Period {
		q.approximate(fmt.Sprintf("%s began with the present day. A date in Plotgres has no default that moves.", labelOf(p)), "Use a period, or current_date in the SQL.")
		values = nil
	}
	if input.Type == "enum" {
		options := input.options()
		if len(values) == 0 && len(options) > 0 && !p.Multiple {
			values = options[:1] // As Redash does.
		}
		list := &parameters.Choices{From: parameters.FromValues, Only: true}
		for _, option := range options {
			list.Values = append(list.Values, parameters.Choice{Value: option, Label: cut(oneLine(option), 200)})
		}
		if len(options) > 0 {
			p.Choices = checkedList(&q.item, p, list)
		}
	}
	if input.Type == "query" && input.QueryID != 0 {
		p.Choices = &parameters.Choices{From: parameters.FromQuestion, QuestionID: strconv.Itoa(input.QueryID)}
	}
	setDefault(&q.item, &p, values)
	q.Parameters = append(q.Parameters, p)
	q.inputs[input.Name] = p.Name
	return nil
}
