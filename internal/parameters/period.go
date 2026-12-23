package parameters

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Period is a type with two bounds, which SQL uses as {{name.start}} and {{name.end}}. Its value
// is a word such as last-7-days, or two days such as 2026-01-01..2026-01-31, of which one can be
// missing. What a word means is decided for each run, see Calendar.
const Period Type = "period"

// Calendar is what the words of periods depend on.
type Calendar struct {
	// Today is the day in the time zone of the connection. Only its date counts.
	Today time.Time
	// FirstWeekday is with which day a week begins.
	FirstWeekday time.Weekday
}

// Bounds are the first day of a period and the first one after it. An open one is infinite.
//
// They are days without a time, so they are right for every type of column: PostgreSQL takes a
// day as midnight, in the time zone of the session where the column has one.
type Bounds struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// The two sides in SQL.
const (
	sideStart = "start"
	sideEnd   = "end"
)

type unit string

const (
	unitDay     unit = "day"
	unitWeek    unit = "week"
	unitMonth   unit = "month"
	unitQuarter unit = "quarter"
	unitYear    unit = "year"
)

// period is a value that was read.
type period struct {
	// from and to are the first and the last day, or zero for an open side. Then the rest is empty.
	from, to time.Time
	unit     unit
	// count is how many units it has, which end with the current one or before it.
	count   int
	current bool
	// named is whether it is written this-month and last-month, and not last-1-months.
	named bool
}

var (
	validRecent = regexp.MustCompile(`^last-([1-9][0-9]{0,3})-(day|week|month|quarter|year)s(-including-current)?$`)
	validNamed  = regexp.MustCompile(`^(this|last)-(week|month|quarter|year)$`)
)

// readPeriod returns false if the text is no period. web/src/sql/periods.ts reads the same, and
// both are tested with period-cases.json.
func readPeriod(value string) (period, bool) {
	switch value {
	case "today":
		return period{unit: unitDay, count: 1, current: true, named: true}, true
	case "yesterday":
		return period{unit: unitDay, count: 1, named: true}, true
	}
	if match := validNamed.FindStringSubmatch(value); match != nil {
		return period{unit: unit(match[2]), count: 1, current: match[1] == "this", named: true}, true
	}
	if match := validRecent.FindStringSubmatch(value); match != nil {
		count, _ := strconv.Atoi(match[1]) // It has at most four digits.
		return period{unit: unit(match[2]), count: count, current: match[3] != ""}, true
	}
	from, to, isRange := strings.Cut(value, "..")
	if !isRange || from == "" && to == "" || from != "" && !validDate(from) || to != "" && !validDate(to) || from != "" && to != "" && from > to {
		return period{}, false
	}
	p := period{}
	p.from, _ = time.Parse(time.DateOnly, from) // Empty is zero, and the others were checked.
	p.to, _ = time.Parse(time.DateOnly, to)
	return p, true
}

// startOf returns the first day of the unit that has this day.
func (c Calendar) startOf(u unit) time.Time {
	y, m, d := c.Today.Date()
	switch u {
	case unitDay:
	case unitWeek:
		d -= (int(c.Today.Weekday()) - int(c.FirstWeekday) + 7) % 7
	case unitMonth:
		d = 1
	case unitQuarter:
		m, d = m-(m-1)%3, 1
	case unitYear:
		m, d = 1, 1
	}
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// move goes some units on from the start of one.
func (u unit) move(start time.Time, count int) time.Time {
	switch u {
	case unitDay:
		return start.AddDate(0, 0, count)
	case unitWeek:
		return start.AddDate(0, 0, 7*count)
	case unitMonth:
		return start.AddDate(0, count, 0)
	case unitQuarter:
		return start.AddDate(0, 3*count, 0)
	case unitYear:
	}
	return start.AddDate(count, 0, 0)
}

func (p period) bounds(c Calendar) Bounds {
	if p.unit == "" {
		b := Bounds{"-infinity", "infinity"}
		if !p.from.IsZero() {
			b.Start = p.from.Format(time.DateOnly)
		}
		if !p.to.IsZero() {
			b.End = p.to.AddDate(0, 0, 1).Format(time.DateOnly)
		}
		return b
	}
	end := c.startOf(p.unit)
	if p.current {
		end = p.unit.move(end, 1)
	}
	start := p.unit.move(end, -p.count)
	if start.Year() < 1 { // PostgreSQL writes earlier years in another way.
		start = time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	return Bounds{start.Format(time.DateOnly), end.Format(time.DateOnly)}
}

// Recent is a period that is counted from the present day.
type Recent struct {
	Unit string // day, week, month, quarter or year
	// Count is how many of them there are, and Current whether the present one is the last.
	Count   int
	Current bool
}

// ReadRecent returns false for a value that is no period, or that has its days itself.
func ReadRecent(value string) (Recent, bool) {
	p, ok := readPeriod(value)
	return Recent{string(p.unit), p.count, p.current}, ok && p.unit != ""
}

// PeriodBounds returns what a period means. It returns false if the value is none.
func PeriodBounds(value string, c Calendar) (Bounds, bool) {
	p, ok := readPeriod(value)
	if !ok {
		return Bounds{}, false
	}
	return p.bounds(c), true
}

// Describe writes a value for people. Only periods differ from what is stored.
func (t Type) Describe(value string) string {
	p, ok := readPeriod(value)
	if t != Period || !ok {
		return value
	}
	return p.words()
}

func (p period) words() string {
	const layout = "2 Jan 2006"
	from, to := p.from.Format(layout), p.to.Format(layout)
	switch {
	case p.unit == "" && p.to.IsZero():
		return "Since " + from
	case p.unit == "" && p.from.IsZero():
		return "Until " + to
	case p.unit == "" && from == to:
		return from
	case p.unit == "":
		return from + " to " + to
	case p.unit == unitDay && p.named && p.current:
		return "Today"
	case p.unit == unitDay && p.named:
		return "Yesterday"
	case p.named && p.current:
		return "This " + string(p.unit)
	case p.named:
		return "Last " + string(p.unit)
	}
	words := fmt.Sprintf("Last %d %ss", p.count, p.unit)
	if p.count == 1 {
		words = strings.TrimSuffix(words, "s")
	}
	switch {
	case p.current && p.unit == unitDay:
		words += ", including today"
	case p.current:
		words += ", including this " + string(p.unit)
	}
	return words
}

// Describe writes the first and the last day for people.
func (b Bounds) Describe() string {
	start, startErr := time.Parse(time.DateOnly, b.Start)
	end, endErr := time.Parse(time.DateOnly, b.End)
	p := period{from: start}
	if endErr == nil {
		p.to = end.AddDate(0, 0, -1)
	}
	if startErr != nil && endErr != nil {
		return ""
	}
	return p.words()
}

// IsWord reports whether a value means other days on another day.
func (t Type) IsWord(value string) bool {
	p, ok := readPeriod(value)
	return t == Period && ok && p.unit != ""
}

// HasPeriods reports whether one of these parameters is a period, so that a run needs a Calendar.
func HasPeriods(declared []Parameter) bool {
	for _, p := range declared {
		if p.Type == Period {
			return true
		}
	}
	return false
}

// PeriodsIn returns what the periods among the values mean, by the name of the parameter. The
// values must have been resolved.
func PeriodsIn(declared []Parameter, values Values, c Calendar) map[string]Bounds {
	found := map[string]Bounds{}
	for _, p := range declared {
		if value := values[p.Name]; p.Type == Period && value != nil {
			found[p.Name], _ = PeriodBounds(value[0], c)
		}
	}
	return found
}
