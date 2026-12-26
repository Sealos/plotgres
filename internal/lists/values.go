package lists

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Sealos/plotgres/internal/parameters"
)

// Numbers and days are written in different ways, and some texts mean something else in each: 1.234 and 03/04/2026. So a
// column is read in one way, which has to follow from its values or from what a person says. A value is never read in a way
// that is only likely.

// Numbers is how decimals are written.
type Numbers string

// The ways to write a number.
const (
	WithPoint Numbers = "point" // 1,234.50
	WithComma Numbers = "comma" // 1.234,50
)

// Days is which part comes first in 03/04/2026. 2026-12-24 and 24.12.2026 have only one meaning.
type Days string

// The ways to write a day.
const (
	DayFirst   Days = "day"
	MonthFirst Days = "month"
)

var (
	plainDigits = regexp.MustCompile(`^[0-9]+$`)
	// The groups of a number are separated by one of these, which is the same in all of it.
	groupSigns = []string{".", ",", " ", "\u00a0", "\u202f", "'", "’"}
)

// readNumber returns a number as PostgreSQL writes it, if it is one in this way of writing. A number that begins with a zero, such as
// a postal code, is none, and neither is one with an exponent, of which a spreadsheet has hidden digits.
func readNumber(text string, way Numbers) (string, bool) {
	sign := ""
	if rest, isNegative := strings.CutPrefix(strings.Replace(text, "−", "-", 1), "-"); isNegative {
		sign, text = "-", rest
	}
	decimal := "."
	if way == WithComma {
		decimal = ","
	}
	whole, fraction, hasFraction := strings.Cut(text, decimal)
	if hasFraction && !plainDigits.MatchString(fraction) {
		return "", false
	}
	for _, group := range groupSigns {
		if group == decimal || !strings.Contains(whole, group) {
			continue
		}
		parts := strings.Split(whole, group)
		for i, part := range parts {
			if !plainDigits.MatchString(part) || i > 0 && len(part) != 3 || i == 0 && len(part) > 3 {
				return "", false
			}
		}
		if group == "." && isAddress(parts) {
			return "", false
		}
		whole = strings.Join(parts, "")
		break
	}
	if !plainDigits.MatchString(whole) || len(whole) > 1 && whole[0] == '0' {
		return "", false
	}
	if hasFraction {
		whole += "." + fraction
	}
	return sign + whole, true
}

// isAddress reports whether the parts between points are those of an address in a network, such as 192.168.100.200.
func isAddress(parts []string) bool {
	return len(parts) == 4 && !slices.ContainsFunc(parts, func(part string) bool {
		number, _ := strconv.Atoi(part)
		return number > 255
	})
}

var (
	isoDay     = regexp.MustCompile(`^(\d{4})[-/](\d{1,2})[-/](\d{1,2})$`)
	dottedDay  = regexp.MustCompile(`^(\d{1,2})\.(\d{1,2})\.(\d{4})$`)
	unclearDay = regexp.MustCompile(`^(\d{1,2})[/-](\d{1,2})[/-](\d{4})$`)
	dayAndTime = regexp.MustCompile(`^([0-9./-]+)(?:T|,? +)(\d{1,2}):(\d\d)(?::(\d\d)(\.\d{1,6})?)?(?: ?([AaPp])[Mm])?$`)
)

// readDay returns a day as 2026-12-24.
func readDay(text string, way Days) (string, bool) {
	var year, month, day string
	if m := isoDay.FindStringSubmatch(text); m != nil {
		year, month, day = m[1], m[2], m[3]
	} else if m := dottedDay.FindStringSubmatch(text); m != nil {
		year, month, day = m[3], m[2], m[1]
	} else if m := unclearDay.FindStringSubmatch(text); m != nil {
		if year, month, day = m[3], m[2], m[1]; way == MonthFirst {
			month, day = day, month
		}
	} else {
		return "", false
	}
	written := year + "-" + twoDigits(month) + "-" + twoDigits(day)
	found, err := time.Parse(time.DateOnly, written)
	return written, err == nil && found.Year() > 0
}

// readTime returns a day with a time as 2026-12-24 18:30:00. A day alone is its midnight.
func readTime(text string, way Days) (string, bool) {
	m := dayAndTime.FindStringSubmatch(text)
	if m == nil {
		day, ok := readDay(text, way)
		return day + " 00:00:00", ok
	}
	day, ok := readDay(m[1], way)
	hour, _ := strconv.Atoi(m[2])
	if half := strings.ToLower(m[6]); half != "" {
		if hour < 1 || hour > 12 {
			return "", false
		}
		if hour %= 12; half == "p" {
			hour += 12
		}
	}
	seconds := m[4]
	if seconds == "" {
		seconds = "00"
	}
	if hour > 23 || m[3] > "59" || seconds > "59" {
		return "", false
	}
	return day + " " + twoDigits(strconv.Itoa(hour)) + ":" + m[3] + ":" + seconds + m[5], ok
}

func twoDigits(number string) string {
	if len(number) == 1 {
		return "0" + number
	}
	return number
}

// words are how yes and no are written by people and by spreadsheets in English, German and Swedish.
var words = map[string]string{
	"yes": "true", "true": "true", "ja": "true", "wahr": "true", "sant": "true",
	"no": "false", "false": "false", "nein": "false", "falsch": "false", "nej": "false", "falskt": "false",
}

func readBoolean(text string) (string, bool) {
	value, ok := words[strings.ToLower(text)]
	return value, ok
}

// ways is how a column is read.
type ways struct {
	numbers Numbers
	days    Days
	// contradicts is whether the columns of the list are written in different ways. A spreadsheet has one, so some of them mean
	// something else than it seems, such as 12.2026 beside 1,5.
	contradicts bool
}

// both returns what a text means in either way. One of them is empty if it is no such value there.
func both(t parameters.Type, text string) (first, second string) {
	switch t { //nolint:exhaustive // The others have one way.
	case parameters.Integer, parameters.Number:
		first, _ = readNumber(text, WithPoint)
		second, _ = readNumber(text, WithComma)
	case parameters.Date:
		first, second = only(readDay(text, DayFirst)), only(readDay(text, MonthFirst))
	case parameters.Timestamp:
		first, second = only(readTime(text, DayFirst)), only(readTime(text, MonthFirst))
	}
	return first, second
}

func only(value string, ok bool) string {
	if !ok {
		return ""
	}
	return value
}

// read returns a cell as PostgreSQL gets it, or what is wrong with it, as the end of a sentence that begins with the value.
func read(t parameters.Type, text string, by ways) (value, problem string) {
	if first, second := both(t, text); by.contradicts && first != second {
		what := "numbers"
		if isDay(t) {
			what = "days"
		}
		return "", "is written in another way than " + what + " in another column. Choose how " + what + " are written"
	}
	switch t { //nolint:exhaustive // Everything else is text.
	case parameters.Integer, parameters.Number:
		first, second := both(t, text)
		if first != "" && second != "" && first != second && by.numbers == "" {
			return "", "can mean " + first + " or " + second + ". Choose how numbers are written"
		}
		if value = first; by.numbers == WithComma || by.numbers == "" && first == "" {
			value = second
		}
		return value, problemOfNumber(t, text, value)
	case parameters.Date, parameters.Timestamp:
		first, second := both(t, text)
		if first != "" && second != "" && first != second && by.days == "" {
			return "", "can mean " + first + " or " + second + ". Choose how days are written"
		}
		if value = first; by.days == MonthFirst || by.days == "" && first == "" {
			value = second
		}
		if value == "" && t == parameters.Date {
			return "", "is not a day, such as 2026-12-24 or 24.12.2026"
		}
		if value == "" {
			return "", "is not a day with a time, such as 2026-12-24 18:30"
		}
	case parameters.Boolean:
		value, ok := readBoolean(text)
		if !ok {
			return "", "is not yes or no"
		}
		return value, ""
	default:
		return text, ""
	}
	return value, ""
}

var leadingZero = regexp.MustCompile(`^[-−]?0[0-9]`)

func problemOfNumber(t parameters.Type, text, value string) string {
	switch {
	case leadingZero.MatchString(text):
		return "begins with a zero, which a number loses. Keep the column as text"
	case value == "" && t == parameters.Integer:
		return "is not a whole number"
	case value == "":
		return "is not a number"
	case t == parameters.Integer && strings.Contains(value, "."):
		return "has decimals, so it is not a whole number"
	case t == parameters.Integer && !fitsInteger(value):
		return "is too large for a whole number. Choose number or text"
	}
	return ""
}

func fitsInteger(value string) bool {
	_, err := strconv.ParseInt(value, 10, 64)
	return err == nil
}
