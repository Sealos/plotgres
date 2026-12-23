package reports

import (
	"math"
	"math/big"
	"regexp"
	"slices"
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

// finite is a number as PostgreSQL writes it. NaN and Infinity stay as they are, and so do
// numbers that are too long to be read.
var finite = regexp.MustCompile(`^-?[0-9]{1,400}(\.([0-9]{1,100}))?(e([+-]?[0-9]{1,3}))?$`)

// write returns a number for people. It is rounded only if the style asks for it.
func (s numberStyle) write(text string) string {
	match := finite.FindStringSubmatch(text)
	if match == nil {
		return text
	}
	number, _ := new(big.Rat).SetString(text)
	exponent, _ := strconv.Atoi(match[4])
	digits, percent := max(0, len(match[2])-exponent), ""
	switch s.kind {
	case "percent":
		number.Mul(number, big.NewRat(100, 1))
		digits, percent = min(max(digits-2, 0), 2), "%"
	case "compact":
		if s.decimals == nil {
			return s.withUnits(compact(number))
		}
		var unit string
		number, unit = shorten(number)
		percent = unit
	}
	if s.decimals != nil {
		digits = *s.decimals
	}
	written := number.FloatString(digits)
	if s.kind == "percent" && s.decimals == nil {
		written = withoutZeros(written)
	}
	if strings.Trim(written, "-0.") == "" {
		written = strings.TrimPrefix(written, "-")
	}
	return s.withUnits(s.group(written) + percent)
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

// shorten divides a number by the largest unit that fits.
func shorten(number *big.Rat) (*big.Rat, string) {
	thousand, unit := big.NewRat(1000, 1), 0
	number = new(big.Rat).Set(number)
	for ; unit < len(units)-1 && new(big.Rat).Abs(number).Cmp(thousand) >= 0; unit++ {
		number.Quo(number, thousand)
	}
	return number, units[unit]
}

// compact writes a number with three digits and a unit.
func compact(number *big.Rat) string {
	short, unit := shorten(number)
	approximate, _ := short.Float64()
	digits := 2
	if approximate != 0 {
		digits = min(max(2-int(math.Floor(math.Log10(math.Abs(approximate)))), 0), 20)
	}
	written := withoutZeros(short.FloatString(digits))
	if i := slices.Index(units, unit); strings.TrimPrefix(written, "-") == "1000" && i < len(units)-1 {
		written, unit = strings.Replace(written, "1000", "1", 1), units[i+1]
	}
	return written + unit
}

// change says how a number differs from an earlier one, such as "+5 (+10%) from 50". It is
// empty if one of them is no number.
func (s numberStyle) change(now, before string) string {
	if !finite.MatchString(now) || !finite.MatchString(before) {
		return ""
	}
	a, _ := new(big.Rat).SetString(now)
	b, _ := new(big.Rat).SetString(before)
	difference := new(big.Rat).Sub(a, b)
	digits := func(text string) int {
		_, fraction, _ := strings.Cut(text, ".")
		return len(fraction)
	}
	text := s.write(difference.FloatString(min(max(digits(now), digits(before)), 100)))
	if difference.Sign() > 0 {
		text = "+" + text
	}
	if b.Sign() != 0 && difference.Sign() != 0 {
		share := new(big.Rat).Quo(difference, new(big.Rat).Abs(b))
		percent := withoutZeros(share.Mul(share, big.NewRat(100, 1)).FloatString(1)) + "%"
		if difference.Sign() > 0 {
			percent = "+" + percent
		}
		text += " (" + percent + ")"
	}
	return text + " from " + s.write(before)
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
