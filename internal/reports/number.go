package reports

import (
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/Sealos/plotgres/internal/questions"
)

// numberStyle is how a number is written, as in the charts of the web app, but always in English.
type numberStyle struct {
	kind           string // of a visualization
	decimals       *int
	prefix, suffix string
	// fromFiveDigits groups digits only in numbers with five or more, because four are often years.
	fromFiveDigits bool
}

func styleOf(v questions.Visualization) numberStyle {
	return numberStyle{kind: v.NumberStyle, decimals: v.Decimals, prefix: v.NumberPrefix, suffix: v.NumberSuffix}
}

// finite is a number as PostgreSQL writes it. NaN and Infinity stay as they are.
var finite = regexp.MustCompile(`^-?[0-9]+(?:\.([0-9]+))?(?:e([+-]?[0-9]{1,3}))?$`)

// maxDigits is the length of a number that is read. Longer ones stay as they are.
const maxDigits = 1000

// read returns a number with its exact digits after the point, also for one such as 5e-05. It
// returns nil for what is no number.
func read(text string) (number *big.Rat, decimals int) {
	match := finite.FindStringSubmatch(text)
	if match == nil || len(text) > maxDigits {
		return nil, 0
	}
	number, _ = new(big.Rat).SetString(text)
	exponent, _ := strconv.Atoi(match[2])
	return number, max(0, len(match[1])-exponent)
}

// write returns a number for people. It is rounded only if the style asks for it.
func (s numberStyle) write(text string) string {
	if s.fromFiveDigits {
		// A cell has no room for all the zeros of 3.2e-25.
		if digits, exponent, found := strings.Cut(text, "e"); found {
			return s.write(digits) + "e" + exponent
		}
	}
	number, digits := read(text)
	if number == nil {
		return text
	}
	unit := ""
	switch s.kind {
	case "percent":
		number.Mul(number, big.NewRat(100, 1))
		digits, unit = 2, "%"
	case "compact":
		s.fromFiveDigits = true
		round := func(number *big.Rat) string { return significant(number, 3) }
		if s.decimals != nil {
			round = func(number *big.Rat) string { return number.FloatString(*s.decimals) }
		}
		short, thousands := shorten(number, round)
		return s.withUnits(s.group(withoutSign(short)) + thousands)
	}
	if s.decimals != nil {
		digits = *s.decimals
	}
	written := number.FloatString(digits)
	// So many digits come from a division, and the app leaves the zeros out too.
	if s.decimals == nil && (s.kind == "percent" || digits > 20) {
		written = withoutZeros(written)
	}
	return s.withUnits(s.group(withoutSign(written)) + unit)
}

// notZero writes a number that is not zero, and never as one: with more digits than the style
// asks for, if it is that small.
func (s numberStyle) notZero(text string) string {
	written := s.write(text)
	number, _ := read(text)
	if number == nil || written != s.write("0") {
		return written
	}
	unit := ""
	if s.kind == "percent" {
		number.Mul(number, big.NewRat(100, 1))
		unit = "%"
	}
	return s.withUnits(significant(number, 2) + unit)
}

// withoutSign takes it from a number that was rounded to zero.
func withoutSign(written string) string {
	if strings.Trim(written, "-0.") == "" {
		return strings.TrimPrefix(written, "-")
	}
	return written
}

func (s numberStyle) withUnits(written string) string {
	if rest, negative := strings.CutPrefix(written, "-"); negative {
		return "-" + s.prefix + rest + s.suffix
	}
	return s.prefix + written + s.suffix
}

// group puts a comma between thousands.
func (s numberStyle) group(written string) string {
	rest, negative := strings.CutPrefix(written, "-")
	whole, fraction, hasFraction := strings.Cut(rest, ".")
	if s.kind == "plain" || s.fromFiveDigits && len(whole) < 5 {
		return written
	}
	var b strings.Builder
	if negative {
		b.WriteByte('-')
	}
	for i, digit := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(digit)
	}
	if hasFraction {
		b.WriteString("." + fraction)
	}
	return b.String()
}

func withoutZeros(written string) string {
	if !strings.Contains(written, ".") {
		return written
	}
	return strings.TrimRight(strings.TrimRight(written, "0"), ".")
}

var units = []string{"", "K", "M", "B", "T"}

// shorten divides a number by the largest unit that fits after it is rounded: 999,999 is 1M.
func shorten(number *big.Rat, round func(*big.Rat) string) (written, unit string) {
	thousand := big.NewRat(1000, 1)
	number = new(big.Rat).Set(number)
	for _, unit = range units {
		written = round(number)
		if rounded, _ := new(big.Rat).SetString(written); rounded.Abs(rounded).Cmp(thousand) < 0 {
			break
		}
		if unit != units[len(units)-1] {
			number.Quo(number, thousand)
		}
	}
	return written, unit
}

// significant writes a number with at most this many digits that are not zeros before or after
// the others.
func significant(number *big.Rat, most int) string {
	approximate, _ := number.Float64()
	if approximate == 0 {
		return "0"
	}
	_, after, _ := strings.Cut(strconv.FormatFloat(approximate, 'e', -1, 64), "e")
	exponent, _ := strconv.Atoi(after)
	digits := most - 1 - exponent
	if digits >= 0 {
		return withoutZeros(number.FloatString(digits))
	}
	zeros := strings.Repeat("0", -digits)
	unit, _ := new(big.Rat).SetString("1" + zeros)
	return new(big.Rat).Quo(number, unit).FloatString(0) + zeros
}

// compare says how a number differs from an earlier one with this name, such as "+5 (+10%) from
// 50, last year". Where nothing can be calculated, it has only the earlier one.
func (s numberStyle) compare(now, before *string, name string) string {
	if before == nil {
		return name + ": " + nullText
	}
	b, decimals := read(*before)
	if now == nil || b == nil {
		return name + ": " + s.write(*before)
	}
	a, more := read(*now)
	if a == nil {
		return name + ": " + s.write(*before)
	}
	difference := new(big.Rat).Sub(a, b)
	exact, sign := difference.FloatString(max(decimals, more)), ""
	text := s.write(exact)
	if difference.Sign() != 0 {
		text = s.notZero(exact)
	}
	if difference.Sign() > 0 {
		sign = "+"
	}
	text = sign + text
	if b.Sign() != 0 {
		share := difference.Quo(difference, new(big.Rat).Abs(b))
		if share.Sign() != 0 && new(big.Rat).Abs(share).Cmp(big.NewRat(5, 10_000)) < 0 {
			text += " (less than 0.1%)"
		} else {
			percent := withoutZeros(share.Mul(share, big.NewRat(100, 1)).FloatString(1))
			text += " (" + sign + numberStyle{}.group(percent) + "%)"
		}
	}
	return text + " from " + s.write(*before) + ", " + name
}

// Numbers that name something, such as an order or a year, are no amounts. These are the rules
// of web/src/results/resultSet.ts.
var (
	twoWords    = regexp.MustCompile(`([a-z\d])([A-Z])`)
	reference   = regexp.MustCompile(`(?i)(id|zip|code|year)$|(^|[^a-z])(ids|number|no|nr|phone|version)$`)
	noReference = regexp.MustCompile(`(?i)(^|[^a-z])(bid|aid|valid|invalid|void|solid|liquid|fluid|grid|hybrid|covid|gzip)$|paid$|per[^a-z]?year$`)
)

func isReference(name string) bool {
	words := twoWords.ReplaceAllString(strings.TrimSpace(name), "${1}_${2}")
	return reference.MatchString(words) && !noReference.MatchString(words)
}

// styleOfColumn is how the numbers of a column are written.
func styleOfColumn(name string, inTable bool) numberStyle {
	if isReference(name) {
		return numberStyle{kind: "plain"}
	}
	return numberStyle{fromFiveDigits: inTable}
}
