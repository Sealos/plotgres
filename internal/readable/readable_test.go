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

// web/src/charts/clear.test.tsx has the same examples.
func TestPeriodsOfSQL(t *testing.T) {
	for want, texts := range map[string][]string{
		"month": {"2026-01-01", "2026-02-01", "2026-05-01"},
		"year":  {"2024-01-01", "2025-01-01", "2026-01-01"},
		"week":  {"2026-12-07", "2026-12-14", "", "2026-12-21"},
		"day":   {"2026-12-07", "2026-12-08", "2026-12-21"},
		"hour":  {"2026-12-07 09:00:00", "2026-12-07 10:00:00", "2026-12-08 00:00:00"},
	} {
		if got := PeriodOf(texts); got != want {
			t.Errorf("%v: %q, want %q", texts, got, want)
		}
	}
	for _, texts := range [][]string{{"2026-01-01", "2026-02-01"}, {"2026-01-03", "2026-02-09", "2026-05-01"}, {"2026-12-07 09:12:01", "2026-12-07 10:00:00", "2026-12-08 00:00:00"}} {
		if got := PeriodOf(texts); got != "" {
			t.Errorf("%v: %q", texts, got)
		}
	}
}
