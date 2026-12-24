package importing

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Sealos/plotgres/internal/parameters"
)

var (
	// pastUnits is as Metabase writes it: past7days, and past7days~ with the present one.
	pastUnits = regexp.MustCompile(`^past([1-9][0-9]{0,3})(day|week|month|quarter|year)s(~?)$`)
	oneMonth  = regexp.MustCompile(`^(\d{4})-(\d\d)$`)
	oneQuart  = regexp.MustCompile(`^Q([1-4])-(\d{4})$`)
	dayOfTime = regexp.MustCompile(`^(\d{4}-\d\d-\d\d)(?:[T ].*)?$`)
)

// recent are the ranges of Redash that end now. They begin that many days, months or years before the present one, at the
// start of the day. So "last 7 days" has 8 days.
var recent = map[string]string{
	"d_today": "today", "d_yesterday": "yesterday",
	"d_this_week": "this-week", "d_this_month": "this-month", "d_this_year": "this-year",
	"d_last_week": "last-week", "d_last_month": "last-month", "d_last_year": "last-year",
	"d_last_7_days": "last-8-days-including-current", "d_last_14_days": "last-15-days-including-current", "d_last_30_days": "last-31-days-including-current",
	"d_last_60_days": "last-61-days-including-current", "d_last_90_days": "last-91-days-including-current",
}

// convertValue returns a value of the other product in the form of Plotgres.
func convertValue(kind parameters.Type, value string) (string, bool) {
	switch kind {
	case parameters.Period:
		return convertPeriod(value)
	case parameters.Date:
		if match := dayOfTime.FindStringSubmatch(value); match != nil {
			return match[1], true
		}
		return "", false
	case parameters.Integer:
		if number, err := strconv.ParseFloat(value, 64); err == nil && number == float64(int64(number)) {
			return strconv.FormatInt(int64(number), 10), true
		}
		return "", false
	case parameters.Text, parameters.Number, parameters.Boolean, parameters.Timestamp, parameters.UUID:
	}
	return value, true
}

func convertPeriod(value string) (string, bool) {
	if word, ok := recent[value]; ok {
		return word, true
	}
	switch value {
	case "thisday", "today":
		return "today", true
	case "yesterday", "past1days":
		return "yesterday", true
	case "thisweek", "thismonth", "thisquarter", "thisyear":
		return "this-" + value[len("this"):], true
	case "lastweek", "lastmonth", "lastquarter", "lastyear":
		return "last-" + value[len("last"):], true
	}
	if match := pastUnits.FindStringSubmatch(value); match != nil {
		word := "last-" + match[1] + "-" + match[2] + "s"
		if match[3] != "" {
			// Metabase counts the present one on top.
			n, _ := strconv.Atoi(match[1]) // It has at most four digits.
			word = fmt.Sprintf("last-%d-%ss-including-current", n+1, match[2])
		}
		return word, true
	}
	if match := oneMonth.FindStringSubmatch(value); match != nil {
		return span(match[1]+"-"+match[2]+"-01", 1)
	}
	if match := oneQuart.FindStringSubmatch(value); match != nil {
		quarter, _ := strconv.Atoi(match[1])
		return span(fmt.Sprintf("%s-%02d-01", match[2], 3*quarter-2), 3)
	}
	from, to, isRange := strings.Cut(value, "~")
	if !isRange {
		to = from
	}
	isOpen := isRange && (from == "" || to == "")
	for _, day := range []*string{&from, &to} {
		if *day == "" {
			continue
		}
		match := dayOfTime.FindStringSubmatch(*day)
		if match == nil {
			return "", false
		}
		*day = match[1]
		if isOpen { // "After" and "before" do not include the day that they name.
			step := 1
			if day == &to {
				step = -1
			}
			parsed, err := time.Parse(time.DateOnly, *day)
			if err != nil {
				return "", false
			}
			*day = parsed.AddDate(0, 0, step).Format(time.DateOnly)
		}
	}
	if from == "" && to == "" {
		return "", false
	}
	return from + ".." + to, true
}

// span is some months from a day on.
func span(first string, months int) (string, bool) {
	start, err := time.Parse(time.DateOnly, first)
	if err != nil {
		return "", false
	}
	return first + ".." + start.AddDate(0, months, -1).Format(time.DateOnly), true
}
