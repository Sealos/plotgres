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
	drawn, pictured := typesIn(t, "drawnCases.json"), typesIn(t, "pictureCases.json")
	forms := []ReportForm{ReportRows, ReportFigure, ReportTrend, ReportBars, ReportShares}
	for i, k := range described {
		if !slices.Contains(forms, k.Report) {
			t.Errorf("a report cannot show the kind %s as %q", k.Type, k.Report)
		}
		for _, list := range []struct {
			name         string
			has, belongs bool
		}{
			{"kinds.json", slices.ContainsFunc(shared, func(other ChartKind) bool { return other.Type == k.Type }), true},
			{"drawnCases.json", drawn[k.Type], k.Type != Table},
			{"pictureCases.json", pictured[k.Type], k.Picture},
		} {
			if list.has != list.belongs {
				t.Errorf("web/src/charts/%s has the kind %s: %t, want %t", list.name, k.Type, list.has, list.belongs)
			}
		}
		// Only the server needs these.
		described[i].Report, described[i].Picture, described[i].Small = "", false, false
	}
	if !reflect.DeepEqual(described, shared) {
		t.Errorf("the server has %v, and kinds.json %v", described, shared)
	}
}

// typesIn returns the kinds that have an example in which something is drawn.
func typesIn(t *testing.T, name string) map[ChartType]bool {
	t.Helper()
	content, err := os.ReadFile("../../web/src/charts/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Visualization  struct{ Type ChartType }
		Columns, Drawn any
	}
	if err := json.Unmarshal(content, &cases); err != nil {
		t.Fatal(err)
	}
	types := map[ChartType]bool{}
	for _, c := range cases {
		types[c.Visualization.Type] = types[c.Visualization.Type] || c.Columns != nil && (c.Drawn != nil || name == "drawnCases.json")
	}
	return types
}
