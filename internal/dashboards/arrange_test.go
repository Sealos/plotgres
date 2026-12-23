package dashboards

import (
	"fmt"
	"strings"
	"testing"
)

func drawn(cards []*place) string {
	var texts []string
	for _, c := range cards {
		texts = append(texts, fmt.Sprintf("%d,%d %dx%d", c.X, c.Y, c.Width, c.Height))
	}
	return strings.Join(texts, " | ")
}

func placed(all ...place) []*place {
	cards := make([]*place, len(all))
	for i := range all {
		cards[i] = &all[i]
	}
	return cards
}

func TestCardsFlowAsWordsDo(t *testing.T) {
	t.Parallel()
	cards := placed(place{Width: 3, Height: 3}, place{Width: 3, Height: 3}, place{Width: 6, Height: 6}, place{Width: 8, Height: 2}, place{Width: 6, Height: 2}, place{Width: 6, Height: 1})
	flow(cards, 4)
	if got := drawn(cards); got != "0,4 3x3 | 3,4 3x3 | 6,4 6x6 | 0,10 8x2 | 0,12 6x2 | 6,12 6x1" {
		t.Error(got)
	}
}

func TestNoCardCoversAnother(t *testing.T) {
	t.Parallel()
	// The second one became wider, so the first one makes space for it. What was below goes on being there.
	cards := placed(place{0, 0, 6, 4}, place{0, 0, 12, 4}, place{0, 4, 6, 4}, place{6, 20, 6, 4})
	compact(cards, func(p *place) bool { return p == cards[1] })
	if got := drawn(cards); got != "0,4 6x4 | 0,0 12x4 | 0,8 6x4 | 6,4 6x4" {
		t.Error(got)
	}
}

func TestATextIsAsHighAsItNeeds(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]int{"": 1, "A title": 2, strings.Repeat("line\n", 6): 4, strings.Repeat("x", 100_000): 9} {
		if width, height := sizeOfText(text); width != gridColumns || height != want {
			t.Errorf("%.10q has %d rows, want %d", text, height, want)
		}
	}
}
