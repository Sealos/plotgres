package dashboards

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Sealos/plotgres/internal/questions"
)

// Programs say how wide and high a card is in words, and get a place for it. Nobody has to know the grid.

// Width is how much of the width of a dashboard a card takes, and Height how high it is. Empty is the usual one for
// what the card shows.
type (
	Width  string
	Height string
)

// Widths and Heights are the words, the smallest first.
var (
	Widths  = []Width{"quarter", "third", "half", "two_thirds", "three_quarters", "full"}
	Heights = []Height{"small", "medium", "large"}

	columnsOf = map[Width]int{"quarter": gridColumns / 4, "third": gridColumns / 3, "half": gridColumns / 2, "two_thirds": gridColumns * 2 / 3, "three_quarters": gridColumns * 3 / 4, "full": gridColumns}
	rowsOf    = map[Height]int{"small": 3, "medium": 6, "large": 9}
)

// Place is exactly where a card is on the grid.
type Place = place

func (w Width) check() error {
	if w != "" && columnsOf[w] == 0 {
		return invalidCard(fmt.Sprintf("The width of a card must be one of: %s.", join(Widths)))
	}
	return nil
}

func (h Height) check() error {
	if h != "" && rowsOf[h] == 0 {
		return invalidCard(fmt.Sprintf("The height of a card must be one of: %s.", join(Heights)))
	}
	return nil
}

func join[T ~string](words []T) string {
	texts := make([]string, len(words))
	for i, word := range words {
		texts[i] = string(word)
	}
	return strings.Join(texts, ", ")
}

// sizeOfQuestion is the usual size of a question that is drawn in a way.
func sizeOfQuestion(t questions.ChartType) (width, height int) {
	switch t {
	case questions.KPI:
		return columnsOf["quarter"], rowsOf["small"]
	case questions.Table, questions.Line, questions.Area, questions.Bar, questions.Pie, questions.Scatter, questions.Pivot, questions.Map:
	}
	return columnsOf["half"], rowsOf["medium"]
}

// sizeOfText makes a text as high as it probably is over the full width.
func sizeOfText(text string) (width, height int) {
	lines := 0
	for line := range strings.Lines(text) {
		lines += 1 + utf8.RuneCountInString(line)/120
	}
	return gridColumns, min(1+(lines+1)/2, rowsOf["large"])
}

// flow gives cards their places from a row on, as words in a text: from the left to the right, and in a new line
// where one does not fit any more. Only their width and height count.
func flow(cards []*place, y int) {
	x, height := 0, 0
	for _, c := range cards {
		if x+c.Width > gridColumns {
			x, y, height = 0, y+height, 0
		}
		c.X, c.Y = x, y
		x, height = x+c.Width, max(height, c.Height)
	}
}

// compact moves everything up as far as it goes, in reading order, so that nothing covers something else and there are no
// gaps. It does what the editor of the web app does: see arrange in web/src/dashboards/layout.ts. Of cards that start in
// the same row, those for which first is true keep it.
func compact(cards []*place, first func(*place) bool) {
	inOrder := slices.Clone(cards)
	slices.SortStableFunc(inOrder, func(a, b *place) int {
		if a.Y == b.Y && first(a) != first(b) {
			if first(a) {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.Y, b.Y), cmp.Compare(a.X, b.X))
	})
	for i, c := range inOrder {
		y := 0
		for _, above := range inOrder[:i] {
			if c.X < above.X+above.Width && above.X < c.X+c.Width {
				y = max(y, above.Y+above.Height)
			}
		}
		c.Y = y
	}
}

// bottom is the first row below all cards.
func bottom(cards []*place) int {
	y := 0
	for _, c := range cards {
		y = max(y, c.Y+c.Height)
	}
	return y
}
