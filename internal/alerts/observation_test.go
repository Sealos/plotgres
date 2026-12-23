package alerts

import (
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/query"
)

const (
	dates      = 1082
	timestamps = 1184
)

// read runs rows of a date, a number and another date through a condition. An empty text is NULL.
func read(t *testing.T, c Condition, summary query.Summary, rows ...[3]string) finding {
	t.Helper()
	if err := c.validate(); err != nil {
		t.Fatal(err)
	}
	o := observe(&c)
	columns := []query.Column{{Name: "month", TypeOID: timestamps, Period: "month"}, {Name: "n", TypeOID: numeric}, {Name: "due", TypeOID: dates}, {Name: "note", TypeOID: words}}
	if err := o.Columns(t.Context(), columns); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		values := [][]byte{nil, nil, nil, []byte("x")}
		for i, text := range row {
			if text != "" {
				values[i] = []byte(text)
			}
		}
		if err := o.Row(t.Context(), values); err != nil {
			t.Fatal(err)
		}
		for _, value := range values { // They are valid only during the call.
			clear(value)
		}
	}
	summary.Rows = int64(len(rows))
	return c.judge(o, summary)
}

const (
	october  = "2026-10-01 00:00:00+02"
	november = "2026-11-01 00:00:00+01"
	december = "2026-12-01 00:00:00+01"
)

func TestTheRowThatCounts(t *testing.T) {
	whole, cut := query.Summary{}, query.Summary{Truncation: query.TruncatedRows}
	first := Condition{Kind: Below, Column: "n", Lower: text("700")}
	latest := first
	latest.LatestBy = "month"
	rising := [][3]string{{october, "851"}, {november, "800"}, {december, "593"}}
	falling := [][3]string{{december, "593"}, {november, "800"}, {october, "851"}}
	for name, test := range map[string]struct {
		c       Condition
		summary query.Summary
		rows    [][3]string
		want    finding
	}{
		// What every alert did before, and what it says now.
		"the first row, which is the oldest": {first, whole, rising, finding{state: Normal, value: "851", date: "Oct 2026", oldestBy: "month"}},
		"the first row, which is the latest": {first, whole, falling, finding{state: Triggered, value: "593", date: "Dec 2026"}},
		"the first row in no order":          {first, whole, [][3]string{{november, "800"}, {october, "851"}, {december, "593"}}, finding{state: Normal, value: "800", date: "Nov 2026"}},
		"the first row alone":                {first, whole, rising[:1], finding{state: Normal, value: "851", date: "Oct 2026"}},
		"the first row of a cut result":      {first, cut, rising, finding{state: Normal, value: "851", date: "Oct 2026"}},
		"the first row without a date":       {first, whole, [][3]string{{"", "1"}, {october, "851"}, {december, "593"}}, finding{state: Triggered, value: "1"}},
		"the first row of several dates":     {first, whole, [][3]string{{october, "851"}, {december, "1"}, {december, "2"}}, finding{state: Normal, value: "851", date: "Oct 2026"}},
		"the first row by another column":    {first, whole, [][3]string{{"", "851", "2026-01-01"}, {"", "593", "2026-01-02"}}, finding{state: Normal, value: "851", oldestBy: "due"}},

		"the latest of rising dates":         {latest, whole, rising, finding{state: Triggered, value: "593", date: "Dec 2026"}},
		"the latest of falling dates":        {latest, whole, falling, finding{state: Triggered, value: "593", date: "Dec 2026"}},
		"the latest of any order":            {latest, whole, [][3]string{{november, "800"}, {december, "593"}, {october, "1"}}, finding{state: Triggered, value: "593", date: "Dec 2026"}},
		"by the moment and not by the text":  {latest, whole, [][3]string{{"2026-10-25 02:00:00+02", "1"}, {"2026-10-25 02:00:00+01", "800"}, {"2026-10-25 01:59:00+02", "2"}}, finding{state: Normal, value: "800", date: "2026-10-25 02:00:00+01"}},
		"NULL and infinity are no dates":     {latest, whole, [][3]string{{"", "1"}, {october, "851"}, {"infinity", "2"}, {"", "3"}}, finding{state: Normal, value: "851", date: "Oct 2026"}},
		"the same number twice":              {latest, whole, [][3]string{{december, "593"}, {december, "593.0"}}, finding{state: Triggered, value: "593", date: "Dec 2026"}},
		"a cut result with the newest first": {latest, cut, append([][3]string{{"", "1"}}, falling...), finding{state: Triggered, value: "593", date: "Dec 2026"}},
	} {
		if got := read(t, test.c, test.summary, test.rows...); got != test.want {
			t.Errorf("%s: %+v, want %+v", name, got, test.want)
		}
	}

	by := func(column string) Condition {
		c := latest
		c.LatestBy = column
		return c
	}
	for name, test := range map[string]struct {
		c       Condition
		summary query.Summary
		rows    [][3]string
		want    string
	}{
		"different numbers":             {latest, whole, [][3]string{{december, "593"}, {december, "594"}, {october, "1"}}, "Several rows have the latest date"},
		"a number and NULL":             {latest, whole, [][3]string{{december, "593"}, {december, ""}}, "Several rows have the latest date"},
		"NULL in the latest":            {latest, whole, [][3]string{{october, "1"}, {december, ""}}, "NULL in the latest row"},
		"NaN in the latest":             {latest, whole, [][3]string{{october, "1"}, {december, "NaN"}}, "(NaN) in the latest row"},
		"no date at all":                {latest, whole, [][3]string{{"", "1"}, {"infinity", "2"}}, "No row has a date"},
		"a cut result":                  {latest, cut, rising, "the latest one may be missing"},
		"a cut result with only a date": {latest, cut, [][3]string{{december, "1"}, {december, "1"}}, "the latest one may be missing"},
		"no such column":                {by("Month"), whole, rising, "no column “Month”"},
		"a text":                        {by("note"), whole, rising, "“note” has no dates or times"},
		"no row":                        {latest, whole, nil, "returned no row"},
	} {
		if got := read(t, test.c, test.summary, test.rows...); got.state != Failed || !strings.Contains(got.problem, test.want) || got.value != "" || got.date != "" || strings.Contains(got.problem, "59") {
			t.Errorf("%s: %+v, want %q", name, got, test.want)
		}
	}
	twice := observe(&latest)
	_ = twice.Columns(t.Context(), []query.Column{{Name: "n", TypeOID: numeric}, {Name: "month", TypeOID: dates}, {Name: "month", TypeOID: dates}})
	if got := latest.judge(twice, query.Summary{}); !strings.Contains(got.problem, "2 columns with the name “month”") {
		t.Errorf("two columns of dates with one name: %+v", got)
	}
}

func TestMessagesNameTheRow(t *testing.T) {
	a := &alert{name: "Orders", condition: Condition{Kind: Below, Column: "count", Lower: text("700"), LatestBy: "ordered_at_month"},
		titles: map[string]string{"count": "Number of rows", "ordered_at_month": "Month of ordered at"}, include: inclusion{Condition: true, Value: true}}
	fields := func() (all []string) {
		for _, f := range a.message(told{state: Triggered, value: "593", date: "Dec 2026", at: time.Now()}, "").Fields {
			all = append(all, f.Name+": "+f.Value)
		}
		return all
	}
	if got, want := strings.Join(fields(), "\n"), "Condition: Number of rows is below 700 in the latest row by Month of ordered at\nNumber of rows: 593 on Dec 2026"; got != want {
		t.Errorf("the latest row:\n%s", got)
	}
	a.condition.LatestBy = ""
	if got, want := strings.Join(fields(), "\n"), "Condition: Number of rows is below 700\nNumber of rows: 593 in the first row"; got != want {
		t.Errorf("the first row:\n%s", got)
	}
}
