// Package readable writes dates that were cut to a period for people. The web app writes them the
// same: web/src/results/readableCases.json has examples that the tests of both check.
package readable

import (
	"fmt"
	"regexp"
	"slices"
	"time"
)

// layouts are how PostgreSQL writes dates and times. Each one also reads fractions of a second. Those from
// firstOffset have an offset.
var layouts = []string{"2006-01-02", "2006-01-02 15:04:05", "2006-01-02 15:04:05-07", "2006-01-02 15:04:05-07:00", "2006-01-02 15:04:05-07:00:00"}

const firstOffset = 2

// Stamp is a date or a time of PostgreSQL. Without an offset, At is as if it were in UTC.
type Stamp struct {
	At        time.Time
	HasOffset bool
}

// Clock is what a clock showed at the time, as if that were UTC.
func (s Stamp) Clock() time.Time {
	at := s.At
	return time.Date(at.Year(), at.Month(), at.Day(), at.Hour(), at.Minute(), at.Second(), at.Nanosecond(), time.UTC)
}

// Parse reads a date or a time of PostgreSQL. Infinity and years before 1 or after 9999 are none.
func Parse(text string) (Stamp, bool) {
	for i, layout := range layouts {
		if at, err := time.Parse(layout, text); err == nil {
			return Stamp{at, i >= firstOffset}, true
		}
	}
	return Stamp{}, false
}

// Time returns the moment of a date or a time. See Parse.
func Time(text string) (time.Time, bool) {
	stamp, ok := Parse(text)
	return stamp.At, ok
}

// Periods are the values of builder.TimeBucket, the longest first.
var periods = []string{"year", "quarter", "month", "week", "day", "hour"}

// Start returns the beginning of the period in which a clock shows this time, as if it were UTC.
func Start(clock time.Time, period string) time.Time {
	year, month, day := clock.Date()
	switch period {
	case "hour":
		return clock.Truncate(time.Hour)
	case "week":
		day -= (int(clock.Weekday()) + 6) % 7
	case "month":
		day = 1
	case "quarter":
		month, day = month-(month-1)%3, 1
	case "year":
		month, day = time.January, 1
	}
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// PeriodOf returns what dates were probably cut to, or an empty text: they are all the start of a
// period, there are three or more, and two follow each other. GROUP BY date_trunc is how a
// series is made. web/src/charts/periods.ts has the same rule.
func PeriodOf(texts []string) string {
	var clocks []time.Time
	for _, text := range texts {
		if stamp, ok := Parse(text); ok {
			clocks = append(clocks, stamp.Clock())
		}
	}
	return PeriodOfClocks(clocks)
}

// PeriodOfClocks is PeriodOf for what Stamp.Clock returns. It sorts them.
func PeriodOfClocks(clocks []time.Time) string {
	slices.SortFunc(clocks, time.Time.Compare)
	clocks = slices.CompactFunc(clocks, time.Time.Equal)
	if len(clocks) < 3 {
		return ""
	}
	for _, period := range periods {
		starts, follow := true, false
		for i, clock := range clocks {
			starts = starts && Start(clock, period).Equal(clock)
			follow = follow || i > 0 && Start(clock.Add(-time.Nanosecond), period).Equal(clocks[i-1])
		}
		if starts && follow {
			return period
		}
	}
	return ""
}

// Midnight is the time in what date_trunc makes, which says nothing.
var Midnight = regexp.MustCompile(` 00:00:00([+-][0-9:]+)?$`)

// months are those of British English, as browsers write them.
var months = [...]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sept", "Oct", "Nov", "Dec"}

// Date writes the beginning of a period: "Jan 2025" for a month. The period is that of
// builder.TimeBucket. Without one, or if the date is no beginning, the text only loses a midnight.
func Date(text, period string) string {
	at, ok := Time(text)
	isDay := at.Hour() == 0 && at.Minute() == 0 && at.Second() == 0 && at.Nanosecond() == 0
	month := months[(at.Month()+11)%12]
	day := fmt.Sprintf("%d %s %d", at.Day(), month, at.Year())
	switch {
	case !ok:
	case period == "hour" && at.Minute() == 0 && at.Second() == 0 && at.Nanosecond() == 0:
		return day + ", " + at.Format("15:04")
	case !isDay:
	case period == "day", period == "week" && at.Weekday() == time.Monday:
		return day
	case at.Day() != 1:
	case period == "month":
		return fmt.Sprintf("%s %d", month, at.Year())
	case period == "quarter" && at.Month()%3 == 1:
		return fmt.Sprintf("Q%d %d", (at.Month()+2)/3, at.Year())
	case period == "year" && at.Month() == time.January:
		return fmt.Sprint(at.Year())
	}
	return Midnight.ReplaceAllString(text, "")
}

// Styled writes a date or a time in one of the styles that people choose for charts and tables, as browsers do in
// British English: iso, short, long, month or year. The time is left out if it says nothing.
func Styled(text, style string) string {
	stamp, ok := Parse(text)
	plain := Midnight.ReplaceAllString(text, "")
	if !ok {
		return plain
	}
	at := stamp.At
	clock, separator := "", ", "
	if len(plain) > len("2006-01-02") {
		clock = at.Format("15:04")
		if at.Second() != 0 || at.Nanosecond() != 0 {
			clock = at.Format("15:04:05")
		}
	}
	switch style {
	case "short":
		plain = at.Format("02/01/2006")
	case "long":
		plain, separator = at.Format("2 January 2006"), " at "
	case "month":
		return fmt.Sprintf("%s %d", months[(at.Month()+11)%12], at.Year())
	case "year":
		return fmt.Sprint(at.Year())
	default:
		return plain
	}
	if clock != "" {
		plain += separator + clock
	}
	return plain
}
