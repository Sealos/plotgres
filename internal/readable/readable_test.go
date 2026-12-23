package readable

import (
	"encoding/json"
	"os"
	"testing"
)

func TestDates(t *testing.T) {
	content, err := os.ReadFile("../../web/src/results/readableCases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Period, Text, Written string }
	if err := json.Unmarshal(content, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("%d cases, %v", len(cases), err)
	}
	for _, test := range cases {
		if got := Date(test.Text, test.Period); got != test.Written {
			t.Errorf("%s %s: %s, want %s", test.Period, test.Text, got, test.Written)
		}
	}
}
