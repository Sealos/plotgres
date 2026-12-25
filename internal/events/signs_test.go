package events

import (
	"strings"
	"testing"
	"unicode"
)

func TestSignsOfPrograms(t *testing.T) {
	t.Parallel()
	const joiner, nonJoiner, shadda = "\u200d", "\u200c", "\u0651"
	for _, text := range []string{
		"Release 2.4", "Größe — “neu” …", "リリース", "é e\u0301", "字\U000e0100",
		"ℹ\ufe0f Maintenance tonight", "A" + nonJoiner + "PI", "می" + nonJoiner + "خواهم", "مح" + shadda + nonJoiner + "ل", "۲" + nonJoiner + "م", "क्" + joiner + "ष",
		"👩" + joiner + "💻", "🏳\ufe0f" + joiner + "🌈", "👨" + joiner + "👩" + joiner + "👧", "👍🏽", "1\ufe0f\u20e3", "✔\ufe0e", "🇮🇹", "\U0001f3f4\U000e0067\U000e0062\U000e0073\U000e0063\U000e0074\U000e007f",
	} {
		if err := checkOutside("name", text, 1, maxName, false); err != nil {
			t.Errorf("%q: %v", text, err)
		}
	}
	for _, sign := range []string{"\x00", "\x1b", "\u007f", "\u202e", "\u2066", "\u200e", "\u061c", "\u200b", "\u00ad", "\u034f", "\u17b4", "\u115f", "\u3164", "\uffa0", "\u2060", "\ufeff", "\ufff9", "\U0001d173", "\U000e0001", "\u2028", "\u2029", "\u2800", "\n"} {
		if checkOutside("name", "Rele"+sign+"ase", 1, maxName, false) == nil {
			t.Errorf("%+q passes", sign)
		}
	}
	for _, text := range []string{"", " ", "\u00a0\u2003", joiner, nonJoiner + " " + joiner, "\ufe0f", "\U000e0067\U000e007f"} {
		if checkOutside("name", text, 1, maxName, false) == nil {
			t.Errorf("%+q passes, and shows nothing", text)
		}
	}
	if checkOutside("description", "a\r\n\tb", 0, maxDescription, true) != nil || checkOutside("description", "", 0, maxDescription, true) != nil || checkOutside("description", "a\x1bb", 0, maxDescription, true) == nil {
		t.Error("a description can have several lines and be empty, and nothing else more")
	}
	// Nothing that shows nothing counts as something to see.
	for c := rune(0); c <= unicode.MaxRune; c++ {
		if unicode.In(c, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) && !unicode.Is(unicode.Prepended_Concatenation_Mark, c) && !showsNothing(strings.Repeat(string(c), 2)) {
			t.Errorf("%U counts as visible", c)
		}
	}
}
