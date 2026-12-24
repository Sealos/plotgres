package builder

import (
	"fmt"
	"time"

	"github.com/Sealos/plotgres/internal/parameters"
)

// periodSQL writes the words of a period as SQL that means the same each day: with current_date, which is
// the day in the time zone of the session. What runs has the days themselves instead, so that a
// stored result is known to be about them.
func periodSQL(value string, isEnd bool, first time.Weekday) string {
	recent, ok := parameters.ReadRecent(value)
	if !ok {
		bounds, _ := parameters.PeriodBounds(value, parameters.Calendar{}) // It has no words, so no day matters.
		if isEnd {
			return quoteLiteral(bounds.End)
		}
		return quoteLiteral(bounds.Start)
	}
	// How many units the side is away from the start of the present one.
	steps := 0
	if recent.Current {
		steps = 1
	}
	if !isEnd {
		steps -= recent.Count
	}
	days := func(start string, count int) string {
		switch {
		case count < 0:
			return fmt.Sprintf("%s - %d", start, -count)
		case count > 0:
			return fmt.Sprintf("%s + %d", start, count)
		}
		return start
	}
	switch recent.Unit {
	case "day":
		return days("current_date", steps)
	case "week":
		// PostgreSQL begins weeks on Monday.
		shift := (8 - int(first)) % 7
		return days("date_trunc('week', "+days("current_date", shift)+")::date", 7*steps-shift)
	}
	start := fmt.Sprintf("date_trunc('%s', current_date)", recent.Unit)
	switch {
	case steps < 0 && recent.Unit == "year" && steps < -1900:
		return quoteLiteral("0001-01-01") // PeriodBounds ends there too.
	case steps == 0:
		return start + "::date"
	case recent.Unit == "quarter":
		return fmt.Sprintf("(%s %s interval '%d months')::date", start, sign(steps), 3*abs(steps))
	}
	return fmt.Sprintf("(%s %s interval '%d %ss')::date", start, sign(steps), abs(steps), recent.Unit)
}

func sign(n int) string {
	if n < 0 {
		return "-"
	}
	return "+"
}

func abs(n int) int { return max(n, -n) }

// UsesPeriods returns the values of the filters on periods that are fixed, whose meaning depends on the day. Those of
// the question that it reads are too, also with a parameter.
func (d Definition) UsesPeriods() []string {
	var all []string
	if nested := d.Source.Nested; nested != nil {
		all = nested.Definition.UsesPeriods()
		for _, p := range nested.Definition.Parameters {
			if p.Type == ParameterPeriod {
				all = append(all, nested.Values[p.Name]...)
			}
		}
	}
	for _, f := range d.Filters {
		if f.Operator == InPeriod && f.Parameter == "" && len(f.Operands) == 1 {
			all = append(all, f.Operands[0])
		}
	}
	return all
}
