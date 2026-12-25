package events

import (
	"strings"
	"unicode"
)

// brailleBlank is a sign of its own for Unicode, and shows nothing.
const brailleBlank = '\u2800'

// isJoining reports whether a sign shows nothing, but can change how the ones beside it look: the joiners of emoji and of
// writings such as Persian, the variation selectors, and the tags of the flag of a part of a country. They pass wherever they
// are, because it is worse to lose an event than to have two names that look the same.
func isJoining(c rune) bool {
	return c == '\u200c' || c == '\u200d' || c >= '\U000e0020' && c <= '\U000e007f' || unicode.Is(unicode.Variation_Selector, c)
}

// isUseless reports whether a sign has no use in a text of a program: control characters, those that turn the direction of
// writing, and those that show nothing.
func isUseless(c rune) bool {
	if isJoining(c) || unicode.Is(unicode.Prepended_Concatenation_Mark, c) { // Some languages write the latter around a number.
		return false
	}
	return c == brailleBlank || unicode.IsControl(c) || unicode.In(c, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Other_Default_Ignorable_Code_Point)
}

// showsNothing reports whether a text has nothing that anybody could see.
func showsNothing(text string) bool {
	return !strings.ContainsFunc(text, func(c rune) bool { return !unicode.IsSpace(c) && !isJoining(c) && !isUseless(c) })
}
