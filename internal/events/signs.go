package events

import (
	"regexp"
	"unicode"
)

// Programs send names that people compare with their eyes. So nothing passes that shows nothing: a name could be blank, or look
// exactly like another one. The Unicode property Default_Ignorable_Code_Point says what that is. The package unicode has its parts,
// and not the property itself. The exceptions are signs that change what is seen, and only where they do.

// flag is that of a part of a country, such as Scotland. It names the part with signs that are not seen otherwise.
var flag = regexp.MustCompile(`\x{1F3F4}[\x{E0030}-\x{E0039}\x{E0061}-\x{E007A}]{3,6}\x{E007F}`)

const (
	joiner            = '\u200d' // makes one emoji out of several, and joins letters
	nonJoiner         = '\u200c' // keeps letters apart, as Persian needs it
	keycap            = '\u20e3'
	emojiVariation    = '\ufe0f'
	textVariation     = '\ufe0e'
	brailleWithoutDot = '\u2800'
)

// joined are the writings in which the joiners change how letters look.
var joined = []*unicode.RangeTable{
	unicode.Arabic, unicode.Syriac, unicode.Nko, unicode.Mongolian, unicode.Devanagari, unicode.Bengali, unicode.Gurmukhi, unicode.Gujarati, unicode.Oriya,
	unicode.Tamil, unicode.Telugu, unicode.Kannada, unicode.Malayalam, unicode.Sinhala, unicode.Khmer, unicode.Myanmar,
}

// isUnseen reports whether a sign shows nothing by itself. Those in Cf that are not ignorable only make a mess of a line.
func isUnseen(c rune) bool {
	if unicode.Is(unicode.Prepended_Concatenation_Mark, c) {
		return false // Some languages write them around a number.
	}
	return c == brailleWithoutDot || unicode.IsControl(c) ||
		unicode.In(c, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector, unicode.Bidi_Control)
}

// isPicture reports whether a sign can be an emoji, or a part of one. What is on every keyboard is not.
func isPicture(c rune) bool { return c > unicode.MaxASCII && unicode.In(c, unicode.S, unicode.P) }

// changes reports whether a sign that is not seen changes how the ones beside it look.
func changes(before, c, after rune) bool {
	switch c {
	case joiner:
		if (isPicture(before) || before == emojiVariation) && isPicture(after) {
			return true
		}
		fallthrough
	case nonJoiner:
		isJoined := func(c rune) bool {
			return unicode.In(c, unicode.L, unicode.M) && unicode.In(c, joined...) && !isUnseen(c)
		}
		return isJoined(before) && isJoined(after)
	case emojiVariation, textVariation:
		return isPicture(before) || after == keycap && (before >= '0' && before <= '9' || before == '#' || before == '*')
	}
	if unicode.Is(unicode.Variation_Selector, c) {
		return unicode.In(before, unicode.Han, unicode.Mongolian) && !isUnseen(before)
	}
	return false
}

// hidesSigns reports whether a text has signs that nobody sees. What is left without them has something to see, unless it is
// empty or only spaces.
func hidesSigns(text string, severalLines bool) bool {
	signs := []rune(flag.ReplaceAllString(text, "\U0001f3f4"))
	at := func(i int) rune {
		if i < 0 || i >= len(signs) {
			return ' '
		}
		return signs[i]
	}
	for i, c := range signs {
		isBreak := severalLines && (c == '\n' || c == '\r' || c == '\t')
		if !isBreak && isUnseen(c) && !changes(at(i-1), c, at(i+1)) {
			return true
		}
	}
	return false
}
