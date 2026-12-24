package readable

import (
	"encoding/json"
	"os"
	"testing"
)

func TestPlace(t *testing.T) {
	content, err := os.ReadFile("../../web/src/results/placeCases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Value string
		Text  *string
	}
	if err := json.Unmarshal(content, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("%d cases: %v", len(cases), err)
	}
	for _, test := range cases {
		got, ok := Place(test.Value)
		if ok != (test.Text != nil) || ok && got != *test.Text {
			t.Errorf("%s: %q, %t", test.Value, got, ok)
		}
	}
}
