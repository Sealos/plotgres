package dashboards

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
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

// The web app is tested with the same cases.
func TestCompact(t *testing.T) {
	t.Parallel()
	content, err := os.ReadFile("../../web/src/dashboards/arrangeCases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name            string
		First           *int
		Cards, Arranged []string
	}
	if err := json.Unmarshal(content, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("%d cases: %v", len(cases), err)
	}
	for _, test := range cases {
		cards := make([]*place, len(test.Cards))
		for i, card := range test.Cards {
			cards[i] = &place{}
			if _, err := fmt.Sscan(card, &cards[i].X, &cards[i].Y, &cards[i].Width, &cards[i].Height); err != nil {
				t.Fatal(err)
			}
		}
		compact(cards, func(p *place) bool { return test.First != nil && p == cards[*test.First] })
		got := make([]string, len(cards))
		for i, c := range cards {
			got[i] = fmt.Sprintf("%d %d %d %d", c.X, c.Y, c.Width, c.Height)
		}
		if !slices.Equal(got, test.Arranged) {
			t.Errorf("%s: %q, want %q", test.Name, got, test.Arranged)
		}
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
