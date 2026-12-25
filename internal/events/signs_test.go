package events

import (
	"testing"
	"unicode"
)

func TestSignsThatNobodySees(t *testing.T) {
	t.Parallel()
	// Every one of the property, on its own and between letters.
	for c := rune(0); c <= unicode.MaxRune; c++ {
		if !unicode.In(c, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) || unicode.Is(unicode.Prepended_Concatenation_Mark, c) {
			continue
		}
		for _, text := range []string{string(c), "a" + string(c) + "b", "2" + string(c), "Rele" + string(c) + string(c) + "ase"} {
			if !hidesSigns(text, true) {
				t.Errorf("%U passes in %q", c, text)
			}
		}
	}
	for _, text := range []string{
		"\u034f", "\u17b4", "\ufff9", "\U0001d173", "\u200d", "\u2800", "a\u2028b", "a\u2029b", "a\x00", "a\x1b[31m", "\u202etxt.exe", "\u3164", "\uffa0",
		"-\ufe0f1", "1\ufe0f", "❤\ufe0f\ufe0f", "👩\u200d", "\u200d👩", "👩\u200d\u200d💻", "می\u200c", "می\u200c خ", "a\u200cb",
		"Release\U000e0067\U000e0062\U000e007f", "\U0001f3f4\U000e0067", "字\U000e0100\U000e0101",
	} {
		if !hidesSigns(text, true) {
			t.Errorf("%q passes", text)
		}
	}
	for _, text := range []string{
		"Release 2.4", "Größe — “neu” …", "リリース", "می\u200cخواهم", "क्\u200dष", "👩\u200d💻", "🏳\ufe0f\u200d🌈", "❤\ufe0f\u200d🔥", "👨\u200d👩\u200d👧", "👍🏽", "1\ufe0f\u20e3", "#\ufe0f\u20e3", "✔\ufe0e", "©\ufe0f",
		"\U0001f3f4\U000e0067\U000e0062\U000e0073\U000e0063\U000e0074\U000e007f", "字\U000e0100", "🇮🇹", "é e\u0301",
	} {
		if hidesSigns(text, false) {
			t.Errorf("%q is refused", text)
		}
	}
	if hidesSigns("a\r\n\tb", true) || !hidesSigns("a\nb", false) {
		t.Error("only a text of several lines can have more than one")
	}
}
