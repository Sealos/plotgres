package parameters

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
	"time"
)

// The web app is tested with the same cases.
func TestPeriods(t *testing.T) {
	content, err := os.ReadFile("testdata/period-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	if other, err := os.ReadFile("../../web/src/sql/period-cases.json"); err != nil || !bytes.Equal(content, other) {
		t.Errorf("the web app has other cases: %v", err)
	}
	var file struct {
		Cases []struct {
			Value, Words, Today, Start, End string
			FirstWeekday                    string `json:"first_weekday"`
		}
		Invalid []string
	}
	if err := json.Unmarshal(content, &file); err != nil {
		t.Fatal(err)
	}
	weekdays := map[string]time.Weekday{"monday": time.Monday, "saturday": time.Saturday, "sunday": time.Sunday}
	for _, test := range file.Cases {
		today, err := time.Parse(time.DateOnly, test.Today)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := PeriodBounds(test.Value, Calendar{today, weekdays[test.FirstWeekday]})
		if want := (Bounds{test.Start, test.End}); !ok || got != want || !Period.valid(test.Value) {
			t.Errorf("%s on %s: %v, want %v", test.Value, test.Today, got, want)
		}
		if got := Period.Describe(test.Value); got != test.Words {
			t.Errorf("%s in words: %q, want %q", test.Value, got, test.Words)
		}
	}
	for bounds, want := range map[Bounds]string{
		{"2026-01-01", "2026-02-01"}: "1 Jan 2026 to 31 Jan 2026", {"2026-01-01", "2026-01-02"}: "1 Jan 2026",
		{"2026-01-01", "infinity"}: "Since 1 Jan 2026", {"-infinity", "2026-02-01"}: "Until 31 Jan 2026", {"-infinity", "infinity"}: "",
	} {
		if got := bounds.Describe(); got != want {
			t.Errorf("%v in words: %q, want %q", bounds, got, want)
		}
	}
	for _, value := range file.Invalid {
		if got, ok := PeriodBounds(value, Calendar{}); ok || Period.valid(value) {
			t.Errorf("%q is %v", value, got)
		}
	}
	if got := Text.Describe("today"); got != "today" {
		t.Errorf("a text became %q", got)
	}
}

// Whatever the day is, periods that follow each other have no gap and do not overlap.
func TestPeriodsFitTogether(t *testing.T) {
	for _, first := range []time.Weekday{time.Monday, time.Saturday, time.Sunday} {
		for day := time.Date(2023, 12, 1, 0, 0, 0, 0, time.UTC); day.Year() < 2025; day = day.AddDate(0, 0, 1) {
			calendar := Calendar{day, first}
			bounds := func(value string) Bounds {
				b, ok := PeriodBounds(value, calendar)
				if !ok || b.Start >= b.End {
					t.Fatalf("%s on %s: %v", value, day.Format(time.DateOnly), b)
				}
				return b
			}
			today := bounds("today")
			for _, unit := range []string{"week", "month", "quarter", "year"} {
				now, before := bounds("this-"+unit), bounds("last-"+unit)
				if now.Start > today.Start || now.End < today.End || before.End != now.Start {
					t.Errorf("%s on %s: %v after %v", unit, day.Format(time.DateOnly), now, before)
				}
				if one := bounds("last-1-" + unit + "s"); one != before {
					t.Errorf("last-1-%ss = %v, want %v", unit, one, before)
				}
				if with, without := bounds("last-3-"+unit+"s-including-current"), bounds("last-2-"+unit+"s"); with.Start != without.Start || with.End != now.End {
					t.Errorf("three %ss with this one = %v, want two more than %v", unit, with, without)
				}
			}
		}
	}
}

func TestBindPeriod(t *testing.T) {
	template, err := Parse("{{p.start}} {{ p.end }} {{p.start}} [[ {{p.end}} ]] {{q.start}} [[ {{q.end}} ]]")
	if err != nil {
		t.Fatal(err)
	}
	declared := []Parameter{{Name: "p", Type: Period, DefaultValue: text("yesterday")}, {Name: "q", Type: Period}}
	if err := template.Check(declared); err != nil {
		t.Fatal(err)
	}
	got, err := template.Bind(declared, Values{}, Calendar{Today: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[1].SQL != "$1 $2 $1    $2    $3  " {
		t.Fatalf("Bind = %v", got)
	}
	if v := got[1].Values; *v[0] != "2025-12-31" || *v[1] != "2026-01-01" || v[2] != nil {
		t.Errorf("values = %v", v)
	}
	if message := got[1].Message("type of $2"); message != "type of {{p.end}}" {
		t.Errorf("message = %q", message)
	}
	other := []Parameter{{Name: "p", Type: Period}, {Name: "q", Type: Date}}
	if err := template.Check(other); code(err) != "invalid_parameters" {
		t.Errorf("the start of a date: %v", err)
	}
}
