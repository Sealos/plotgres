package alerts

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/timeline"
)

const (
	dates      = 1082
	timestamps = 1184
)

// read runs rows of a date, a number and another date through a condition. An empty text is NULL.
func read(t *testing.T, c Condition, summary query.Summary, rows ...[3]string) finding {
	t.Helper()
	found, _ := readWith(t, c, summary, sampleColumns(), rows...)
	return found
}

func sampleColumns() []query.Column {
	return []query.Column{{Name: "month", TypeOID: timestamps, Type: "timestamp with time zone", Period: "month"}, {Name: "n", TypeOID: numeric, Type: "numeric"},
		{Name: "due", TypeOID: dates, Type: "date"}, {Name: "note", TypeOID: words, Type: "text"}}
}

// plain are those without a period and without anything else than dates and numbers.
func plain(newestFirst bool) []query.Column {
	columns := sampleColumns()[:3]
	columns[0].Period, columns[0].NewestFirst = "", newestFirst
	columns[2].Type, columns[2].TypeOID = "numeric", numeric
	return columns
}

// now is in the middle of December, in Rome.
var now = timeline.At(time.Date(2026, 12, 23, 12, 30, 0, 0, time.FixedZone("", 3600)))

func readWith(t *testing.T, c Condition, summary query.Summary, columns []query.Column, rows ...[3]string) (finding, *observation) {
	t.Helper()
	if err := c.validate(); err != nil {
		t.Fatal(err)
	}
	o := observe(&c)
	o.About(timeline.Run{Now: now})
	if err := o.Columns(t.Context(), columns); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		values := [][]byte{nil, nil, nil, []byte("x")}[:len(columns)]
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
	return c.judge(o, summary), o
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
		"the first row, which is the latest": {first, whole, falling, finding{state: Triggered, value: "593", date: "Dec 2026 (not over yet)"}},
		"the first row in no order":          {first, whole, [][3]string{{november, "800"}, {october, "851"}, {december, "593"}}, finding{state: Normal, value: "800", date: "Nov 2026"}},
		"the first row alone":                {first, whole, rising[:1], finding{state: Normal, value: "851", date: "Oct 2026"}},
		"the first row of a cut result":      {first, cut, rising, finding{state: Normal, value: "851", date: "Oct 2026", oldestBy: "month"}},
		"the first row at the limit":         {first, query.Summary{Limited: true}, rising, finding{state: Normal, value: "851", date: "Oct 2026", oldestBy: "month"}},
		"the first row without a date":       {first, whole, [][3]string{{"", "1"}, {october, "851"}, {december, "593"}}, finding{state: Triggered, value: "1"}},
		"the first row of several dates":     {first, whole, [][3]string{{october, "851"}, {december, "1"}, {december, "2"}}, finding{state: Normal, value: "851", date: "Oct 2026", oldestBy: "month"}},
		// The date of something else in the row can be another one than that of the number, so it is there only
		// with the notice.
		"the first row by another column": {first, whole, [][3]string{{"", "851", "2026-01-01"}, {"", "593", "2026-01-02"}}, finding{state: Normal, value: "851", date: "2026-01-01", oldestBy: "due"}},
		// The change since the period before is always NULL there.
		"NULL in the first row, which is the oldest": {first, whole, [][3]string{{october, ""}, {november, "5"}},
			finding{state: Failed, problem: "The column “n” is NULL in the first row, so there is no number to compare.", oldestBy: "month"}},

		"the latest of rising dates":             {latest, whole, rising, finding{state: Triggered, value: "593", date: "Dec 2026 (not over yet)"}},
		"the latest of falling dates":            {latest, whole, falling, finding{state: Triggered, value: "593", date: "Dec 2026 (not over yet)"}},
		"the latest of any order":                {latest, whole, [][3]string{{november, "800"}, {december, "593"}, {october, "1"}}, finding{state: Triggered, value: "593", date: "Dec 2026 (not over yet)"}},
		"by the moment and not by the text":      {latest, whole, [][3]string{{"2026-10-25 02:00:00+02", "1"}, {"2026-10-25 02:00:00+01", "800"}, {"2026-10-25 01:59:00+02", "2"}}, finding{state: Normal, value: "800", date: "2026-10-25 02:00:00+01"}},
		"NULL and the distant past do not count": {latest, whole, [][3]string{{"", "1"}, {october, "851"}, {"-infinity", "2"}, {"", "3"}}, finding{state: Normal, value: "851", date: "Oct 2026"}},
		"the same number twice":                  {latest, whole, [][3]string{{december, "593"}, {december, "593.0"}}, finding{state: Triggered, value: "593", date: "Dec 2026 (not over yet)"}},
		// A calendar to the end of the year, or a forecast.
		"rows after now do not count": {latest, whole, append(slices.Clone(rising), [3]string{"2027-01-01 00:00:00+01", "0"}, [3]string{"2027-02-01 00:00:00+01", "900"}), finding{state: Triggered, value: "593", date: "Dec 2026 (not over yet)"}},
		"one row is the latest":       {latest, whole, [][3]string{{"", "0"}}, finding{state: Triggered, value: "0"}},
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
		"different numbers":                 {latest, whole, [][3]string{{december, "593"}, {december, "594"}, {october, "1"}}, "Several rows have the latest date"},
		"a number and NULL":                 {latest, whole, [][3]string{{december, "593"}, {december, ""}}, "Several rows have the latest date"},
		"NULL in the latest":                {latest, whole, [][3]string{{october, "1"}, {december, ""}}, "NULL in the latest row"},
		"NaN in the latest":                 {latest, whole, [][3]string{{october, "1"}, {december, "NaN"}}, "(NaN) in the latest row"},
		"no date at all":                    {latest, whole, [][3]string{{"", "1"}, {"", "2"}}, "No row has a date"},
		"a cut result":                      {latest, cut, rising, "the latest one may be missing"},
		"a cut result with only a date":     {latest, cut, [][3]string{{december, "1"}, {december, "1"}}, "the latest one may be missing"},
		"a cut result that falls by chance": {latest, cut, falling, "the latest one may be missing"},
		"as many rows as the limit":         {latest, query.Summary{Limited: true}, rising, "by a limit or an offset of its own"},
		"a table before the name":           {latest, query.Summary{Limited: true}, falling, "In SQL, write only the name of the column there, without its table"},
		"still valid":                       {latest, whole, [][3]string{{october, "851"}, {"infinity", "2"}}, "“still valid”"},
		"one row after now":                 {latest, whole, [][3]string{{"2027-01-01 00:00:00+01", "900"}}, "is after now"},
		"only rows after now":               {latest, whole, [][3]string{{"2027-01-01 00:00:00+01", "1"}, {"2027-02-01 00:00:00+01", "2"}}, "is after now"},
		"no such column":                    {by("Month"), whole, rising, "no column “Month”"},
		"a text":                            {by("note"), whole, rising, "“note” has no dates or times"},
		"no row":                            {latest, whole, nil, "returned no row"},
	} {
		if got := read(t, test.c, test.summary, test.rows...); got.state != Failed || !strings.Contains(got.problem, test.want) || got.value != "" || got.date != "" || strings.Contains(got.problem, "59") {
			t.Errorf("%s: %+v, want %q", name, got, test.want)
		}
	}
	// Certain only if the question sorts by the date before anything else, and went on to an older one.
	regions := [][3]string{{december, "1"}, {november, "2"}, {october, "3"}} // Those of the first region.
	for _, newestFirst := range []bool{false, true} {
		for name, summary := range map[string]query.Summary{"cut": cut, "limited": {Limited: true}} {
			if got, _ := readWith(t, latest, summary, plain(newestFirst), regions...); (got.state == Triggered) != newestFirst || (got.state == Failed) == newestFirst {
				t.Errorf("%s, newest first %t: %+v", name, newestFirst, got)
			}
			if got, _ := readWith(t, latest, summary, plain(newestFirst), regions[0], regions[0]); got.state != Failed {
				t.Errorf("%s, in the middle of the latest date: %+v", name, got)
			}
		}
	}
	twice := observe(&latest)
	_ = twice.Columns(t.Context(), []query.Column{{Name: "n", TypeOID: numeric}, {Name: "month", TypeOID: dates}, {Name: "month", TypeOID: dates}})
	if got := latest.judge(twice, query.Summary{}); !strings.Contains(got.problem, "2 columns with the name “month”") {
		t.Errorf("two columns of dates with one name: %+v", got)
	}
}

// A result that is no time series can still have been meant as one.
func TestTheOldestRowOfAnyResult(t *testing.T) {
	first := Condition{Kind: Above, Column: "n", Upper: text("1000")}
	columns := sampleColumns()
	columns[0].Period, columns[0].Type, columns[0].TypeOID = "", "text", words // Such as the name of a host.
	for name, test := range map[string]struct {
		rows [][3]string
		want finding
	}{
		"the oldest first":               {[][3]string{{"a", "5", "2026-12-01"}, {"b", "6", "2026-12-02"}}, finding{state: Normal, value: "5", date: "2026-12-01", oldestBy: "due"}},
		"several with the latest date":   {[][3]string{{"a", "5", "2026-12-01"}, {"a", "6", "2026-12-02"}, {"b", "7", "2026-12-02"}}, finding{state: Normal, value: "5", date: "2026-12-01", oldestBy: "due"}},
		"the oldest by chance":           {[][3]string{{"a", "5", "2026-12-01"}, {"b", "6", "2026-12-20"}, {"c", "7", "2026-12-03"}}, finding{state: Normal, value: "5", date: "2026-12-01", oldestBy: "due"}},
		"another one is older":           {[][3]string{{"a", "5", "2026-12-02"}, {"b", "6", "2026-12-20"}, {"c", "7", "2026-12-01"}}, finding{state: Normal, value: "5"}},
		"what is due first":              {[][3]string{{"a", "5", "2026-12-24"}, {"b", "6", "2026-12-25"}}, finding{state: Normal, value: "5"}},
		"the last one before a forecast": {[][3]string{{"a", "5", "2026-12-23"}, {"b", "6", "2026-12-24"}}, finding{state: Normal, value: "5"}},
	} {
		if got, _ := readWith(t, first, query.Summary{}, columns, test.rows...); got != test.want {
			t.Errorf("%s: %+v, want %+v", name, got, test.want)
		}
	}
}

// In SQL the dates themselves tell that they are periods, as in charts.
func TestPeriodsOfSQLAreNotOver(t *testing.T) {
	latest := Condition{Kind: Below, Column: "n", Lower: text("700"), LatestBy: "month"}
	months := [][3]string{{october, "851", "1"}, {november, "800", "1"}, {december, "593", "1"}}
	for name, test := range map[string]struct {
		rows [][3]string
		date string
	}{
		"rising":        {months, "2026-12-01 (not over yet)"},
		"in no order":   {[][3]string{months[2], months[0], months[1]}, "2026-12-01 (not over yet)"},
		"two are few":   {months[1:], "2026-12-01"},
		"no months":     {[][3]string{{october, "1", "1"}, {"2026-11-05 10:07:00+01", "1", "1"}, {december, "593", "1"}}, "2026-12-01"},
		"after its end": {[][3]string{{"2026-09-01 00:00:00+02", "1", "1"}, months[0], {november, "593", "1"}}, "2026-11-01"},
	} {
		if got, _ := readWith(t, latest, query.Summary{}, plain(false), test.rows...); got.value != "593" || got.date != test.date {
			t.Errorf("%s: %+v, want the date %q", name, got, test.date)
		}
	}
}

func TestTimesWithoutAZoneAreExplained(t *testing.T) {
	latest := Condition{Kind: Below, Column: "n", Lower: text("700"), LatestBy: "month"}
	for _, has := range []bool{true, false} {
		columns := plain(false)
		if columns[0].TypeOID = timestamps; !has {
			columns[0].TypeOID, columns[0].Type = timestampWithoutZone, "timestamp without time zone"
		}
		got, _ := readWith(t, latest, query.Summary{}, columns, [3]string{"2026-12-23 14:00:00", "1", "1"})
		if got.state != Failed || strings.Contains(got.problem, "Its times have no time zone") == has {
			t.Errorf("with a time zone %t: %+v", has, got)
		}
	}
}

// A new alert reads the latest row only of a time series.
func TestWhatIsASeriesForAnAlert(t *testing.T) {
	rows := Condition{Kind: HasRows}
	for want, columns := range map[string][]query.Column{"month": plain(false), "": sampleColumns()[1:]} {
		if _, o := readWith(t, rows, query.Summary{}, columns, [3]string{october, "1"}, [3]string{november, "2"}); o.seriesBy() != want {
			t.Errorf("a series by %q, want %q", o.seriesBy(), want)
		}
	}
}

func TestMessagesNameTheRow(t *testing.T) {
	a := &alert{name: "Orders", condition: Condition{Kind: Below, Column: "count", Lower: text("700"), LatestBy: "ordered_at_month"},
		titles: map[string]string{"count": "Number of rows", "ordered_at_month": "Month of ordered at"}, include: inclusion{Condition: true, Value: true}}
	fields := func() (all []string) {
		for _, f := range a.message(told{state: Triggered, value: "593", date: "Dec 2026 (not over yet)", at: time.Now()}, address.Public{}).Fields {
			all = append(all, f.Name+": "+f.Value)
		}
		return all
	}
	if got, want := strings.Join(fields(), "\n"), "Condition: Number of rows is below 700 in the latest row by Month of ordered at\nNumber of rows: 593 on Dec 2026 (not over yet)"; got != want {
		t.Errorf("the latest row:\n%s", got)
	}
	a.condition.LatestBy = ""
	if got, want := strings.Join(fields(), "\n"), "Condition: Number of rows is below 700\nNumber of rows: 593 in the first row"; got != want {
		t.Errorf("the first row:\n%s", got)
	}
}
