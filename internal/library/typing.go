package library

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	// maxCorrected is how many words a search can have to be corrected, because each is compared with every word of the library.
	maxCorrected = 8
	// minInside is how many letters a word needs to be looked for inside of others. Nearly every word has one or two letters inside.
	minInside = 3
	// maxClose is how many words can take the place of one.
	maxClose = 50
)

// closeTo returns a query, as text of the type tsquery, for a search that found nothing: each word that no item has is
// replaced by the words that have it inside, or else by those that differ from it by a typing error. It is empty if
// there are none, or if the search has nothing to correct. The words are only those of what the user may see, so nobody
// learns from it that something else exists. ADR 45 has the reasons and the measurements.
func (s *Service) closeTo(ctx context.Context, db access.DB, user server.User, levels access.Levels, text string) (string, error) {
	rows, _ := db.Query(ctx, "SELECT lower(word) FROM regexp_split_to_table("+plain("$1::text")+`, '\s+') word WHERE word <> ''`, text)
	asked, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return "", fmt.Errorf("split a search into words: %w", err)
	}
	if len(asked) == 0 || len(asked) > maxCorrected {
		return "", nil
	}
	words := make([]*misspelt, len(asked))
	for i, word := range asked {
		words[i] = &misspelt{letters: []rune(word), distance: tolerance(word) + 1}
	}
	rows, _ = db.Query(ctx, `
		WITH `+texts(queryFor("$1"), "$2", "$3", "$4")+`
		SELECT DISTINCT lexeme FROM texts, unnest(words)`,
		text, user.PrivateID(), levels.Allowing(access.View), levels.Allowing(access.SQL))
	var lexeme string
	if _, err := pgx.ForEachRow(rows, []any{&lexeme}, func() error {
		for _, word := range words {
			word.compare(lexeme)
		}
		return nil
	}); err != nil {
		return "", fmt.Errorf("find the words of the library: %w", err)
	}
	parts, corrected := make([]string, len(words)), false
	for i, word := range words {
		switch {
		case word.known:
			parts[i] = quoteLexeme(string(word.letters)) + ":*"
		case len(word.close) == 0:
			return "", nil
		default:
			corrected = true
			parts[i] = "(" + strings.Join(word.best(), " | ") + ")"
		}
	}
	if !corrected {
		return "", nil
	}
	return strings.Join(parts, " & "), nil
}

// misspelt is a word of a search, and what it can mean.
type misspelt struct {
	letters []rune
	// known is whether a word of the library begins with it. Then it is right as it is.
	known bool
	// distance is that of the words in close. It is 0 if they have the word inside.
	distance int
	close    []string
}

// tolerance is how many typing errors a word can have. Short words are too close to each other, and so are numbers.
func tolerance(word string) int {
	length := utf8.RuneCountInString(word)
	switch {
	case length < 4 || strings.ContainsAny(word, "0123456789"):
		return 0
	case length < 8:
		return 1
	}
	return 2
}

func (m *misspelt) compare(lexeme string) {
	word := string(m.letters)
	if m.known || strings.HasPrefix(lexeme, word) {
		m.known = true
		return
	}
	distance := 0
	if len(m.letters) < minInside || !strings.Contains(lexeme, word) {
		if m.distance == 0 || tolerance(word) == 0 {
			return
		}
		distance = typingErrors(m.letters, []rune(lexeme), m.distance)
	}
	if distance > min(m.distance, tolerance(word)) {
		return
	}
	if distance < m.distance {
		m.distance, m.close = distance, nil
	}
	m.close = append(m.close, lexeme)
}

// best are the words that are nearest in length, quoted.
func (m *misspelt) best() []string {
	slices.SortFunc(m.close, func(a, b string) int {
		if len(a) != len(b) {
			return len(a) - len(b)
		}
		return strings.Compare(a, b)
	})
	quoted := make([]string, min(len(m.close), maxClose))
	for i := range quoted {
		quoted[i] = quoteLexeme(m.close[i])
	}
	return quoted
}

// quoteLexeme writes a word as the type tsquery reads it.
func quoteLexeme(word string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, "'", "''").Replace(word) + "'"
}

// typingErrors counts the letters to add, to leave out, to replace, or to swap with the next one, until a word begins
// lexeme. It stops at more than most, which it then returns plus one.
func typingErrors(word, lexeme []rune, most int) int {
	// Longer beginnings of lexeme than this have too many letters.
	width := min(len(lexeme), len(word)+most)
	if len(word)-width > most {
		return most + 1
	}
	before, last, now := make([]int, width+1), make([]int, width+1), make([]int, width+1)
	for j := range last {
		last[j] = j
	}
	for i := 1; i <= len(word); i++ {
		now[0] = i
		least := i
		for j := 1; j <= width; j++ {
			replaced := last[j-1]
			if word[i-1] != lexeme[j-1] {
				replaced++
			}
			now[j] = min(replaced, last[j]+1, now[j-1]+1)
			if i > 1 && j > 1 && word[i-1] == lexeme[j-2] && word[i-2] == lexeme[j-1] {
				now[j] = min(now[j], before[j-2]+1)
			}
			least = min(least, now[j])
		}
		if least > most {
			return most + 1
		}
		before, last, now = last, now, before
	}
	return slices.Min(last)
}
