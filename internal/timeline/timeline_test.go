package timeline

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/readable"
)

// The web app has the same cases.
func TestSeriesAndTheirLatestRow(t *testing.T) {
	content, err := os.ReadFile("../../web/src/results/timelineCases.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Now            time.Time
		Types, Periods map[string]string
		Cases          []struct {
			Name          string
			Columns       []string
			Visualization struct {
				Type questions.ChartType
				X    *string
			}
			Rows        [][]*string
			Limited     bool
			NewestFirst string `json:"newest_first"`
			Series      *string
			Oldest      bool
			By          string
			Latest      *int
		}
	}
	if err := json.Unmarshal(content, &file); err != nil || len(file.Cases) == 0 {
		t.Fatalf("%d cases, %v", len(file.Cases), err)
	}
	now := At(file.Now)
	for _, test := range file.Cases {
		columns := make([]query.Column, len(test.Columns))
		for i, name := range test.Columns {
			columns[i] = query.Column{Name: name, Type: file.Types[name], Period: file.Periods[name], NewestFirst: name == test.NewestFirst}
		}
		follow := func(at int) *Dates {
			d := Follow(now, columns[at])
			for _, row := range test.Rows {
				var text []byte
				if row[at] != nil {
					text = []byte(*row[at])
				}
				d.Add(text)
			}
			return d
		}
		series := ""
		at := Column(questions.Visualization{Type: test.Visualization.Type, XColumn: test.Visualization.X}, columns)
		if at >= 0 && follow(at).IsSeries() {
			series = columns[at].Name
		}
		if want := test.Series; want == nil && series != "" || want != nil && series != *want {
			t.Errorf("%s: a series by %q", test.Name, series)
		}
		by := series
		if test.By != "" {
			by = test.By
		}
		if by == "" {
			continue
		}
		if got := follow(only(columns, by)).FirstIsOldest(); got != test.Oldest {
			t.Errorf("%s: the first row is the oldest: %t", test.Name, got)
		}
		got, why := follow(only(columns, by)).Find(query.Summary{Limited: test.Limited})
		if (why == Known) != (test.Latest != nil) || test.Latest != nil && got != *test.Latest {
			t.Errorf("%s: the latest is %d, unknown for %d", test.Name, got, why)
		}
	}
}

func TestPeriodsThatGoOn(t *testing.T) {
	// 00:30 in Rome, where the year is over.
	rome := At(time.Date(2027, 1, 1, 0, 30, 0, 0, time.FixedZone("", 3600)))
	for _, test := range []struct {
		text, period string
		want         bool
	}{
		{"2026-12-01", "month", false}, {"2027-01-01", "month", true}, {"2027-01-01 00:00:00+01", "month", true}, {"2026-10-01", "quarter", false}, {"2027-01-01", "year", true},
		{"2026-12-28", "week", true}, {"2026-12-21", "week", false}, {"2027-01-01", "day", true}, {"2027-01-01 00:00:00", "hour", true}, {"2026-12-31 23:00:00", "hour", false}, {"2027-01-01", "", false},
	} {
		date, _ := readable.Parse(test.text)
		if got := rome.IsGoingOn(date, test.period); got != test.want {
			t.Errorf("%s %s: %t", test.period, test.text, got)
		}
		if (Moment{}).IsGoingOn(date, test.period) {
			t.Error("a period goes on although nobody knows the time")
		}
	}
}

// The web app is tested with the same cases.
func TestIsReference(t *testing.T) {
	content, err := os.ReadFile("../../web/src/results/referenceCases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct{ References, Amounts []string }
	if err := json.Unmarshal(content, &cases); err != nil || len(cases.References) == 0 || len(cases.Amounts) == 0 {
		t.Fatalf("%+v: %v", cases, err)
	}
	for _, name := range cases.References {
		if !IsReference(name) {
			t.Errorf("%s is an amount", name)
		}
	}
	for _, name := range cases.Amounts {
		if IsReference(name) {
			t.Errorf("%s is a reference", name)
		}
	}
}
