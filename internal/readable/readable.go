// Package readable writes dates that were cut to a period for people. The web app writes them the
// same: web/src/results/readableCases.json has examples that the tests of both check.
package readable

import (
	"fmt"
	"regexp"
	"time"
)

// layouts are how PostgreSQL writes dates and times. Each one also reads fractions of a second.
var layouts = []string{"2006-01-02", "2006-01-02 15:04:05", "2006-01-02 15:04:05-07", "2006-01-02 15:04:05-07:00", "2006-01-02 15:04:05-07:00:00"}

// Time returns the moment of a date or a time of PostgreSQL. Infinity and years before 1 or after
// 9999 have none.
func Time(text string) (time.Time, bool) {
	for _, layout := range layouts {
		if at, err := time.Parse(layout, text); err == nil {
			return at, true
		}
	}
	return time.Time{}, false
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
