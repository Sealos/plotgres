package builder

import (
	"errors"
	"fmt"
	"math"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Sealos/plotgres/internal/catalog"
	"github.com/Sealos/plotgres/internal/parameters"
)

// operand is a value in a filter. The SQL that runs has $1 and so on in its place, a
// SQL question has the literal, or {{parameter}}.
type operand struct {
	parameter string
	value     string
	literal   string
	// boundCast follows only the bound form, where the literal says its type itself.
	boundCast string
	// period says that value, or that of the parameter, is a period of which this is the first day, or
	// with isEnd the one after the last.
	period, isEnd bool
	// several says that the parameter has several values, as one array.
	several bool
}

var (
	numberPattern   = regexp.MustCompile(`^-?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d{1,3})?$`)
	integerPattern  = regexp.MustCompile(`^-?\d+$`)
	uuidPattern     = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
	offsetPattern   = regexp.MustCompile(`(Z|[+-](0\d|1[0-5])(:[0-5]\d)?)$`)
	intervalPattern = regexp.MustCompile(`^-?\d{1,6}(\.\d{1,6})? (second|minute|hour|day|week|month|year)s?$`)
)

const maxOperandBytes = 10_000

var integerBits = map[string]int{"smallint": 16, "integer": 32, "bigint": 64}

// isInteger reports whether PostgreSQL can read the value as the integer type.
func isInteger(typeName, value string) bool {
	_, err := strconv.ParseInt(value, 10, integerBits[typeName])
	return err == nil && integerPattern.MatchString(value)
}

// checkText accepts what PostgreSQL can store in a text.
func checkText(value string) error {
	switch {
	case len(value) > maxOperandBytes:
		return fmt.Errorf("must be at most %d bytes long", maxOperandBytes)
	case !utf8.ValidString(value) || strings.ContainsRune(value, 0):
		return errors.New("must be valid text without null characters")
	}
	return nil
}

// check says what is wrong with a value for this type. Without this, PostgreSQL
// would refuse the query with an error that does not name the filter.
func (t valueType) check(value string) error {
	if err := checkText(value); err != nil {
		return err
	}
	if t.name == "name" && len(value) > maxNameBytes {
		return fmt.Errorf("must be at most %d bytes long", maxNameBytes) // PostgreSQL would cut it.
	}
	valid, expected := true, ""
	switch t.category { //nolint:exhaustive // The others accept every text, or have no operands.
	case catalog.CategoryNumber:
		valid, expected = checkNumber(t.name, value), "a number, such as 12.5, that the type can hold"
	case catalog.CategoryBoolean:
		valid, expected = value == "true" || value == "false", "true or false"
	case catalog.CategoryDate:
		valid, expected = isDate(value), "a date, such as 2026-01-31"
	case catalog.CategoryTimestamp:
		valid, expected = isDate(value) || isTimestamp(value), "a date or a time, such as 2026-01-31 or 2026-01-31T08:30"
		if valid && !isDate(value) && t.name != typeTimestamptz && offsetPattern.MatchString(value[len("2026-01-31"):]) {
			return errors.New("must have no time zone, because the column has none") // PostgreSQL would ignore it.
		}
	case catalog.CategoryTime:
		clock := value
		if t.name == typeTimetz {
			clock = offsetPattern.ReplaceAllString(value, "")
		}
		valid, expected = parses(clock, "15:04", "15:04:05"), "a time of day, such as 08:30"
	case catalog.CategoryInterval:
		valid, expected = isInterval(value), "a duration with each unit once, such as 3 days or 1 hour 30 minutes"
	case catalog.CategoryUUID:
		valid, expected = uuidPattern.MatchString(value), "a UUID"
	case catalog.CategoryNetwork:
		valid, expected = isNetwork(value), "an address or a network, such as 10.0.0.0/8"
		if prefix, err := netip.ParsePrefix(value); err == nil && t.name == "cidr" && prefix != prefix.Masked() {
			return fmt.Errorf("must be a network, such as %s", prefix.Masked())
		}
	case catalog.CategoryEnum:
		// A truncated catalog has no labels.
		valid, expected = len(t.values) == 0 || slices.Contains(t.values, value), "one of the values of the type"
	}
	if !valid {
		return errors.New("must be " + expected)
	}
	return nil
}

func checkNumber(typeName, value string) bool {
	if !numberPattern.MatchString(value) {
		return false
	}
	bits := 64
	switch typeName {
	case typeReal:
		bits = 32
	case typeDouble:
	default:
		return true
	}
	number, err := strconv.ParseFloat(value, bits)
	mantissa, _, _ := strings.Cut(strings.ToLower(value), "e")
	return err == nil && !math.IsInf(number, 0) && (number != 0 || !strings.ContainsAny(mantissa, "123456789"))
}

func parses(value string, layouts ...string) bool {
	return slices.ContainsFunc(layouts, func(layout string) bool {
		_, err := time.Parse(layout, value)
		// Go accepts a comma before fractions of a second, and hours of one digit.
		return err == nil && !strings.Contains(value, ",") && len(value) >= len(layout) && len(value) <= 40
	})
}

func isDate(value string) bool {
	date, err := time.Parse(time.DateOnly, value)
	return err == nil && date.Year() > 0
}

func isTimestamp(value string) bool {
	if len(value) <= len("2026-01-31") || !isDate(value[:len("2026-01-31")]) || !strings.ContainsAny(value[10:11], " T") {
		return false
	}
	clock := offsetPattern.ReplaceAllString(value[11:], "")
	offset := value[11+len(clock):]
	return parses(clock, "15:04", "15:04:05") &&
		(offset == "" || offset == "Z" || parses(offset, "-07", "-07:00"))
}

// isInterval reads pairs of a number and a unit. PostgreSQL refuses a unit that repeats.
func isInterval(value string) bool {
	words := strings.Split(value, " ")
	seen := map[string]bool{}
	for i := 0; i < len(words); i += 2 {
		if i+1 == len(words) || !intervalPattern.MatchString(words[i]+" "+words[i+1]) {
			return false
		}
		unit := strings.TrimSuffix(words[i+1], "s")
		if seen[unit] {
			return false
		}
		seen[unit] = true
	}
	return true
}

func isNetwork(value string) bool {
	if _, err := netip.ParsePrefix(value); err == nil {
		return true
	}
	address, err := netip.ParseAddr(value)
	return err == nil && address.Zone() == ""
}

// fixed makes an operand of a value that was checked. The literal gives the same
// comparison as the bound value, whose type PostgreSQL infers from the column.
func (t valueType) fixed(value string) operand {
	o := operand{value: value, literal: quoteLiteral(value)}
	switch t.name { // A real stays quoted: a literal 0.1 would be exact, and never equal to it.
	case "boolean", typeNumeric, typeDouble:
		o.literal = value
	case "smallint", "integer", "bigint":
		o.literal = value
		if !isInteger(t.name, value) {
			// Comparing an integer with 1.5 is meaningful, but 1.5 is not an integer.
			o.boundCast = "::numeric"
		}
	}
	return o
}

// checkParameter also refuses what only a fixed value can do, because the SQL cannot
// depend on the value of a parameter.
func (t valueType) checkParameter(p ParameterType, value string) error {
	if p == ParameterPeriod {
		if _, valid := parameters.PeriodBounds(value, parameters.Calendar{}); !valid {
			return errors.New("must be a period, such as last-7-days or 2026-01-01..2026-01-31")
		}
		return nil
	}
	if err := t.check(value); err != nil {
		return err
	}
	switch {
	case p == ParameterDate && !isDate(value):
		return errors.New("must be a date, such as 2026-01-31")
	case p == ParameterTimestamp && isDate(value):
		return errors.New("must have a time, such as 2026-01-31T08:30")
	case integerBits[t.name] != 0 && !isInteger(t.name, value):
		return errors.New("must be a whole number that the column can hold")
	}
	return nil
}

// nextDay returns the day after a date that was checked.
func nextDay(date string) string {
	day, _ := time.Parse(time.DateOnly, date)
	return day.AddDate(0, 0, 1).Format(time.DateOnly)
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
