package alerts

import (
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
	// Column is the one whose value is compared, for the first three kinds.
	Column string `json:"column,omitempty"`
	// LatestBy is a column of dates or times. The row with the latest one up to now is compared, or
	// the first row if it is empty. See the package timeline.
	LatestBy string `json:"latest_by,omitempty"`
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
	if !c.compares() && (c.Column != "" || c.LatestBy != "") || !needsLower && c.Lower != nil || !needsUpper && c.Upper != nil {
		return server.Invalid("invalid_condition", "The condition has a field that does not belong to its kind.")
	}
	if !c.compares() {
		return nil
	}
	if err := server.CheckText("column", c.Column, 1, maxColumnLength); err != nil {
		return err
	}
	if err := server.CheckText("latest_by", c.LatestBy, 0, maxColumnLength); err != nil {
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

// words describes when the condition is met. titleOf is for the names of columns.
func (c *Condition) words(titleOf func(string) string) string {
	row := ""
	if c.LatestBy != "" {
		row = " in the latest row by " + titleOf(c.LatestBy)
	}
	switch c.Kind {
	case Above:
		return titleOf(c.Column) + " is above " + *c.Upper + row
	case Below:
		return titleOf(c.Column) + " is below " + *c.Lower + row
	case Outside:
		return titleOf(c.Column) + " is below " + *c.Lower + " or above " + *c.Upper + row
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
	// value is the number that was compared, or how many rows there were, and date the one of the
	// row with the number, for people. They are data of the connection, unlike the rest.
	value, date string
	// problem says why it failed, or why the question did.
	problem string
	// oldestBy is a column of dates by which the first row is the oldest and another one clearly
	// the latest, or empty.
	oldestBy string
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
	case o.number.matches == 0:
		return failed("The result has no column %s.", quoted(c.Column))
	case o.number.matches > 1:
		return failed("The result has %d columns with the name %s. Give each one a name of its own.", o.number.matches, quoted(c.Column))
	case !o.isNumeric:
		return failed("The column %s has no numbers. Convert it in the query, for example with ::numeric.", quoted(c.Column))
	}
	if c.LatestBy != "" {
		if problem := o.columnProblem(c.LatestBy); problem != "" {
			return failed("%s", problem)
		}
	}
	if o.rows == 0 {
		return failed("The question returned no row, so there is no number to compare. If that is normal, let it return 0, for example with count, or choose a condition about rows.")
	}
	read, row, oldestBy := o.first, "first", ""
	if c.LatestBy != "" {
		var problem string
		if read, problem = o.readLatest(c.LatestBy, summary); problem != "" {
			return failed("%s", problem)
		}
		row = "latest"
	} else if summary.Truncation == query.Complete && !summary.Limited {
		oldestBy = o.oldestBy() // Also if there is no number, such as a change in the first period.
	}
	failed := func(format string, args ...any) finding {
		found := failed(format, args...)
		found.oldestBy = oldestBy
		return found
	}
	if read.value == nil {
		return failed("The column %s is NULL in the %s row, so there is no number to compare.", quoted(c.Column), row)
	}
	found := finding{date: read.date, oldestBy: oldestBy}
	value := *read.value
	switch value {
	case "NaN":
		return failed("The column %s is not a number (NaN) in the %s row.", quoted(c.Column), row)
	case "Infinity":
		found.state, found.value = stateIf(c.Upper != nil), value
		return found
	case "-Infinity":
		found.state, found.value = stateIf(c.Lower != nil), value
		return found
	}
	exact := number(value)
	if exact == nil {
		return failed("The column %s has no number in the %s row.", quoted(c.Column), row)
	}
	met := c.Lower != nil && exact.Cmp(number(*c.Lower)) < 0 || c.Upper != nil && exact.Cmp(number(*c.Upper)) > 0
	found.state, found.value = stateIf(met), shorten(value)
	return found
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
