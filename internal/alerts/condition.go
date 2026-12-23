package alerts

import (
	"context"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"

	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/server"
)

// ConditionKind is what an alert looks for.
type ConditionKind string

// The values are the ones stored in the metadata database.
const (
	Above   ConditionKind = "above"
	Below   ConditionKind = "below"
	Outside ConditionKind = "outside"
	HasRows ConditionKind = "rows"
	NoRows  ConditionKind = "no_rows"
	// Failure is met if PostgreSQL returns an error for the query or ends it after its time, or
	// if the data server cannot be reached.
	Failure ConditionKind = "failure"
)

// Condition is when an alert is triggered. It is also the form in which the API has it.
type Condition struct {
	Kind ConditionKind `json:"kind"`
	// Column is the one whose value in the first row is compared, for the first three kinds.
	Column string `json:"column,omitempty"`
	// Lower and Upper are decimal numbers. Below has the lower one, Above the upper one and
	// Outside both. A value that equals one of them is still normal.
	Lower *string `json:"lower,omitempty"`
	Upper *string `json:"upper,omitempty"`
}

// maxColumnLength is more than PostgreSQL allows for a name.
const maxColumnLength = 200

// decimal is what people can enter. The length keeps it readable, not exact.
var decimal = regexp.MustCompile(`^-?[0-9]{1,40}(\.[0-9]{1,40})?$`)

func (c *Condition) compares() bool { return c.Kind == Above || c.Kind == Below || c.Kind == Outside }

func (c *Condition) validate() error {
	if !slices.Contains([]ConditionKind{Above, Below, Outside, HasRows, NoRows, Failure}, c.Kind) {
		return server.Invalid("invalid_condition", "The condition must be above, below, outside, rows, no_rows or failure.")
	}
	needsLower, needsUpper := c.Kind == Below || c.Kind == Outside, c.Kind == Above || c.Kind == Outside
	if !c.compares() && c.Column != "" || !needsLower && c.Lower != nil || !needsUpper && c.Upper != nil {
		return server.Invalid("invalid_condition", "The condition has a field that does not belong to its kind.")
	}
	if !c.compares() {
		return nil
	}
	if err := server.CheckText("column", c.Column, 1, maxColumnLength); err != nil {
		return err
	}
	for _, bound := range []struct {
		needed bool
		text   *string
	}{{needsLower, c.Lower}, {needsUpper, c.Upper}} {
		if bound.needed && (bound.text == nil || !decimal.MatchString(*bound.text)) {
			return server.Invalid("invalid_bound", "Enter a number such as 1000 or -0.5, with at most 40 digits before and after the point.")
		}
	}
	if c.Kind == Outside && number(*c.Lower).Cmp(number(*c.Upper)) > 0 {
		return server.Invalid("invalid_bound", "The lower number must not be more than the upper one.")
	}
	return nil
}

// words describes when the condition is met.
func (c *Condition) words() string {
	switch c.Kind {
	case Above:
		return c.Column + " is above " + *c.Upper
	case Below:
		return c.Column + " is below " + *c.Lower
	case Outside:
		return c.Column + " is below " + *c.Lower + " or above " + *c.Upper
	case HasRows:
		return "The question returns rows"
	case NoRows:
		return "The question returns no rows"
	case Failure:
		return "The question fails"
	}
	return string(c.Kind)
}

func number(text string) *big.Rat {
	parsed, _ := new(big.Rat).SetString(text)
	return parsed
}

// observation is a query.Consumer that keeps what a condition needs of a result: how many
// rows there are, and one value of the first.
type observation struct {
	column string // empty if no value is compared

	names   []string // of all columns
	matches int      // how many columns have the name
	at      int
	numeric bool
	rows    int64
	value   *string // of a column of numbers. nil is NULL.
}

// Columns can be called again as long as there was no row, when another form of the
// statement runs.
func (o *observation) Columns(_ context.Context, columns []query.Column) error {
	*o = observation{column: o.column}
	for i, column := range columns {
		o.names = append(o.names, column.Name)
		if o.column != "" && column.Name == o.column {
			o.matches, o.at, o.numeric = o.matches+1, i, isNumber(column.TypeOID)
		}
	}
	return nil
}

func (o *observation) Row(_ context.Context, values [][]byte) error {
	if o.rows++; o.rows == 1 && o.matches == 1 && o.numeric && values[o.at] != nil {
		value := string(values[o.at])
		o.value = &value
	}
	return nil
}

// isNumber reports whether a type is bigint, smallint, integer, real, double precision or
// numeric. A domain has the type below it here. Everything else is not compared, also not a
// text that looks like a number.
func isNumber(oid uint32) bool { return slices.Contains([]uint32{20, 21, 23, 700, 701, 1700}, oid) }

// State is what a check found.
type State string

// The values are the ones stored in the metadata database.
const (
	Normal    State = "normal"
	Triggered State = "triggered"
	// Failed means that nobody can say whether the condition is met.
	Failed State = "failed"
	// Cancelled is a check whose query a person ended. It says nothing, so an alert never has
	// this state.
	Cancelled State = "cancelled"
)

// finding is the outcome of a check.
type finding struct {
	state State
	// value is the number that was compared, or how many rows there were. It is data of the
	// connection, unlike the rest.
	value string
	// problem says why it failed, or why the question did.
	problem string
}

func failed(format string, args ...any) finding {
	return finding{state: Failed, problem: fmt.Sprintf(format, args...)}
}

// judge compares what a question that succeeded returned with the condition.
func (c *Condition) judge(o *observation, summary query.Summary) finding {
	stateIf := func(met bool) State {
		if met {
			return Triggered
		}
		return Normal
	}
	switch {
	case c.Kind == Failure:
		return finding{state: Normal}
	case summary.Rows == 0 && summary.Truncation != query.Complete:
		return failed("The first row is larger than this connection allows, so Plotgres cannot read it.")
	case c.Kind == HasRows || c.Kind == NoRows:
		count := fmt.Sprint(summary.Rows)
		if summary.Truncation != query.Complete {
			count = "at least " + count
		}
		return finding{state: stateIf((summary.Rows > 0) == (c.Kind == HasRows)), value: count}
	case o.matches == 0:
		return failed("The result has no column %s.", quoted(c.Column))
	case o.matches > 1:
		return failed("The result has %d columns with the name %s. Give each one a name of its own.", o.matches, quoted(c.Column))
	case !o.numeric:
		return failed("The column %s has no numbers. Convert it in the query, for example with ::numeric.", quoted(c.Column))
	case o.rows == 0:
		return failed("The question returned no row, so there is no number to compare.")
	case o.value == nil:
		return failed("The column %s is NULL in the first row, so there is no number to compare.", quoted(c.Column))
	}
	value := *o.value
	switch value {
	case "NaN":
		return failed("The column %s is not a number (NaN) in the first row.", quoted(c.Column))
	case "Infinity":
		return finding{state: stateIf(c.Upper != nil), value: value}
	case "-Infinity":
		return finding{state: stateIf(c.Lower != nil), value: value}
	}
	exact := number(value)
	if exact == nil {
		return failed("The column %s has no number in the first row.", quoted(c.Column))
	}
	met := c.Lower != nil && exact.Cmp(number(*c.Lower)) < 0 || c.Upper != nil && exact.Cmp(number(*c.Upper)) > 0
	return finding{state: stateIf(met), value: shorten(value)}
}

// shorten is for people. The comparison used the whole number, which can have more than
// 100,000 digits.
func shorten(value string) string {
	const most = 100
	if len(value) <= most {
		return value
	}
	return value[:most] + "…"
}

// quoted writes a name that somebody chose as a part of a sentence.
func quoted(name string) string { return "“" + strings.ToValidUTF8(name, "�") + "”" }
