package questions

import (
	"encoding/json"
	"os"
	"testing"
)

// The web app is tested with the same cases.
func TestFitsCohorts(t *testing.T) {
	content, err := os.ReadFile("../../web/src/charts/cohortCases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Visualization
		Fits bool
	}
	if err := json.Unmarshal(content, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("%d cases: %v", len(cases), err)
	}
	for _, test := range cases {
		if got := test.FitsCohorts(); got != test.Fits {
			t.Errorf("%+v: %t", test, got)
		}
	}
}
