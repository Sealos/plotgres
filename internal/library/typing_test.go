package library

import (
	"slices"
	"testing"
)

func TestTypingErrors(t *testing.T) {
	for _, test := range []struct {
		word, lexeme string
		most, want   int
	}{
		{"revnue", "revenue", 1, 1},         // one is missing
		{"revennue", "revenue", 2, 1},       // one too many
		{"revemue", "revenue", 1, 1},        // another one
		{"reveneu", "revenue", 1, 1},        // two swapped
		{"costumer", "customers", 2, 2},     // only its beginning counts
		{"revn", "revenue", 1, 1},           // while it is still typed
		{"übersicth", "übersicht", 2, 1},    // letters, and not bytes
		{"profit", "revenue", 1, 2},         // more than that is not counted
		{"revenues", "rev", 1, 2},           // too short
		{"orders", "orders", 1, 0},          // none
		{"abcdefgh", "badcfehg", 2, 3},      // each pair is one
	} {
		if got := typingErrors([]rune(test.word), []rune(test.lexeme), test.most); got != test.want {
			t.Errorf("%s and %s: %d, want %d", test.word, test.lexeme, got, test.want)
		}
	}
}

func TestWordsThatAreClose(t *testing.T) {
	library := []string{"revenue", "reverse", "review", "orders", "border", "it's", "2024"}
	for word, want := range map[string][]string{
		"revenu": nil, // known, so nothing takes its place
		"revnue": {"'revenue'"},
		"venue":  {"'revenue'"}, // inside comes before a typing error
		"rder":   {"'border'", "'orders'"},
		"it'z":   {"'it''s'"},
		"2025":   {},
		"de":     {},
		"ord":    nil,
		"xyz":    {},
	} {
		m := &misspelt{letters: []rune(word), distance: tolerance(word) + 1}
		for _, lexeme := range library {
			m.compare(lexeme)
		}
		if got := m.best(); m.known != (want == nil) || !m.known && !slices.Equal(got, want) {
			t.Errorf("%s: %v, known: %v", word, got, m.known)
		}
	}
}
