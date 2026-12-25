package questions

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"testing"
)

// A kind that only the server or only the web app knows would break questions. web/src/charts/kinds.test.ts checks the
// same file.
func TestKindsAreThoseOfTheWebApp(t *testing.T) {
	content, err := os.ReadFile("../../web/src/charts/kinds.json")
	if err != nil {
		t.Fatal(err)
	}
	var shared []ChartKind
	if err := json.Unmarshal(content, &shared); err != nil {
		t.Fatal(err)
	}
	described := ChartKinds()
	forms := []ReportForm{ReportRows, ReportFigure, ReportTrend, ReportBars, ReportShares}
	for i, k := range described {
		if !slices.Contains(forms, k.Report) {
			t.Errorf("a report cannot show the kind %s as %q", k.Type, k.Report)
		}
		// Only the server needs these.
		described[i].Rows, described[i].Report, described[i].Small = 0, "", false
	}
	if !reflect.DeepEqual(described, shared) {
		t.Errorf("the server has %v, and kinds.json %v", described, shared)
	}
}
