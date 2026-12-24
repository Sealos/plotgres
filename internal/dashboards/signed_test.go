package dashboards

import (
	"testing"

	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/versions"
)

func TestSignedFiltersThatActOnTheSame(t *testing.T) {
	t.Parallel()
	text := filter{ID: "f", Type: parameters.Text}
	one, two, three := actingOn{card: "1"}, actingOn{card: "2"}, actingOn{card: "3"}
	list := actingOn{list: "g"}
	before := signedFilter{filter: text, acts: map[actingOn]string{one: "a", two: "b", list: "l"}, questions: map[actingOn]string{one: "q1", two: "q2", list: "q3"}}
	for name, c := range map[string]struct {
		now   map[actingOn]string
		cards []string
		kind  parameters.Type
		same  bool
	}{
		"nothing changed":             {map[actingOn]string{one: "a", two: "b", list: "l"}, []string{"1", "2"}, parameters.Text, true},
		"a card is gone":              {map[actingOn]string{one: "a", list: "l"}, []string{"1"}, parameters.Text, true},
		"a card is new":               {map[actingOn]string{one: "a", two: "b", three: "c", list: "l"}, []string{"1", "2", "3"}, parameters.Text, true},
		"a list is gone":              {map[actingOn]string{one: "a", two: "b"}, []string{"1", "2"}, parameters.Text, true},
		"a list shows something else": {map[actingOn]string{one: "a", two: "b", list: "m"}, []string{"1", "2"}, parameters.Text, false},
		"a card asks something else":  {map[actingOn]string{one: "a", two: "c", list: "l"}, []string{"1", "2"}, parameters.Text, false},
		"it does not act on a card":   {map[actingOn]string{one: "a", list: "l"}, []string{"1", "2"}, parameters.Text, false},
		"all cards are new":           {map[actingOn]string{three: "a", list: "l"}, []string{"3"}, parameters.Text, false},
		"nothing is left":             {map[actingOn]string{}, nil, parameters.Text, false},
		"another type":                {map[actingOn]string{one: "a", two: "b", list: "l"}, []string{"1", "2"}, parameters.Number, false},
	} {
		cards := map[string]bool{}
		for _, id := range c.cards {
			cards[id] = true
		}
		now := signedFilter{filter: filter{ID: "f", Type: c.kind}, acts: c.now}
		if same, _ := before.isSame(now, cards); same != c.same {
			t.Errorf("%s: %t", name, same)
		}
	}
}

// Somebody can delete a report while it is looked at.
func TestEndingsWithoutAReport(t *testing.T) {
	t.Parallel()
	before := uses{reports: []reportUse{{id: "1", name: "Gone"}, {id: "2", name: "Weekly"}}}
	after := uses{reports: []reportUse{{id: "2", name: "Weekly", trouble: "no card is left that it can send"}}}
	if got := endings(body{}, before, after, versions.Importing, nil).Ends; len(got) != 1 || got[0] != "The report Weekly stops, because no card is left that it can send." {
		t.Errorf("it says %q", got)
	}
}
