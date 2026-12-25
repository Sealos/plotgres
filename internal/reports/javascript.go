package reports

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// The rules that a report shares with the web app are written in JavaScript there. These functions read a text exactly as it does,
// because Go has other ideas of what a space is.

// spaces are those of \s and of trim. In Go, \s knows only those of ASCII, and strings.TrimSpace has one more and one less.
const spaces = `\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

var outerSpaces = regexp.MustCompile(`^[` + spaces + `]+|[` + spaces + `]+$`)

func trim(text string) string { return outerSpaces.ReplaceAllString(text, "") }

var (
	decimalNumber = regexp.MustCompile(`^[+-]?(?:Infinity|(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:[eE][+-]?[0-9]+)?)$`)
	wholeNumber   = regexp.MustCompile(`^0(?:[xX][0-9a-fA-F]+|[oO][0-7]+|[bB][01]+)$`)
)

// toNumberAsIs is Number: an empty text is zero, what is no number is NaN, and what is too large is infinite.
func toNumberAsIs(text string) float64 {
	switch text = trim(text); {
	case text == "":
		return 0
	case decimalNumber.MatchString(text):
		number, _ := strconv.ParseFloat(text, 64) // Its only error is one for infinity.
		return number
	case wholeNumber.MatchString(text):
		if number, err := strconv.ParseUint(strings.ToLower(text), 0, 64); err == nil {
			return float64(number)
		}
	}
	return math.NaN()
}
