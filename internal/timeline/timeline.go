// Package timeline decides whether a result is a time series, and which of its rows is the latest. Alerts
// and reports ask it, and web/src/results/timeline.ts does the same for charts and for the form of an
// alert: web/src/results/timelineCases.json has examples that the tests of both check.
//
// The rule: the latest row is the one with the latest date up to now. A period that has begun
// counts, also while it is not over. A date after now does not count.
//
// Now is what the clock of the data server showed when the query began. Whoever writes the rows can have
// another clock, so a time that is less than a minute ahead still counts, unless it is a whole minute: that is
// how periods and plans begin, and tomorrow must not count a minute before midnight.
package timeline

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/readable"
)

// skew is how far other clocks can be ahead.
const skew = time.Minute

// Moment is when a query began. The zero value is not known, and then every date counts.
type Moment struct {
	instant time.Time
	// clock is what a clock in the time zone of the connection showed, as if that were UTC.
	clock time.Time
}

// At returns the moment of a time, whose offset is that of the time zone of the connection.
func At(now time.Time) Moment { return Moment{now, readable.Stamp{At: now}.Clock()} }

// HasBegun reports whether a date is not after now, see skew.
func (m Moment) HasBegun(date readable.Stamp) bool {
	if m.instant.IsZero() {
		return true
	}
	now := m.clock
	if date.HasOffset {
		now = m.instant
	}
	if !date.At.After(now) {
		return true
	}
	return date.At.Before(now.Add(skew)) && !date.At.Equal(date.At.Truncate(time.Minute))
}

// IsGoingOn reports whether the period that begins with a date is not over yet.
func (m Moment) IsGoingOn(date readable.Stamp, period string) bool {
	return period != "" && !m.instant.IsZero() && readable.Start(date.Clock(), period).Equal(readable.Start(m.clock, period))
}

// Run is what a result does not say itself.
type Run struct {
	Now           Moment
	Visualization questions.Visualization
}

// Aware is a query.Consumer that needs to know it. It is told before the columns, and again if another form
// of the statement runs.
type Aware interface{ About(run Run) }

// Column returns the position of the column by which a result is a time series, as far as its columns tell, or
// -1. A list of things that have a date is none: of invoices by their due date, the first ones
// matter. So it has to be the axis of a chart, a date that the builder cut to a period, or the
// only column besides amounts. A pie and a key figure have no axis. A text or a boolean beside the date can
// belong to a series as well as to a list, such as that of servers with when each was last seen, so it is none.
func Column(v questions.Visualization, columns []query.Column) int {
	if v.XColumn != nil && v.Type.Kind().InOrder {
		if at := only(columns, *v.XColumn); at >= 0 && IsTemporal(columns[at].Type) {
			return at
		}
	}
	found := -1
	for i, column := range columns {
		switch {
		case IsTemporal(column.Type) && column.Period != "":
			return i
		case IsTemporal(column.Type) && found < 0:
			found = i
		case !isAmount(column.Type) || IsReference(column.Name):
			found = len(columns) // Something else than amounts.
		}
	}
	if found == len(columns) {
		return -1
	}
	return found
}

// only returns the position of the only column with a name, or -1.
func only(columns []query.Column, name string) int {
	has := func(c query.Column) bool { return c.Name == name }
	at := slices.IndexFunc(columns, has)
	if at < 0 || slices.ContainsFunc(columns[at+1:], has) {
		return -1
	}
	return at
}

// IsNumeric reports whether a type is one that charts draw.
func IsNumeric(name string) bool {
	return slices.Contains([]string{"smallint", "integer", "bigint", "numeric", "real", "double precision"}, name)
}

// isAmount is also true for money and durations, which charts do not draw. A list with them beside the date
// is no other one than with numbers.
func isAmount(name string) bool { return IsNumeric(name) || name == "money" || name == "interval" }

// IsTemporal reports whether a type is date, timestamp or timestamp with time zone.
func IsTemporal(name string) bool {
	return name == "date" || strings.HasPrefix(name, "timestamp") && !strings.HasSuffix(name, "[]")
}

// Numbers that name something, such as an order or a year, are no amounts. These are the rules
// of web/src/results/resultSet.ts.
var (
	twoWords    = regexp.MustCompile(`([a-z\d])([A-Z])`)
	reference   = regexp.MustCompile(`(?i)(id|zip|code|year)$|(^|[^a-z])(ids|number|no|nr|phone|version)$`)
	noReference = regexp.MustCompile(`(?i)(^|[^a-z])(bid|aid|valid|invalid|void|solid|liquid|fluid|grid|hybrid|covid|gzip)$|paid$|per[^a-z]?year$`)
)

// IsReference reports whether the numbers of a column with this name are no amounts.
func IsReference(name string) bool {
	words := twoWords.ReplaceAllString(strings.TrimSpace(name), "${1}_${2}")
	return reference.MatchString(words) && !noReference.MatchString(words)
}

// Dates follows the dates of one column through the rows of a result.
type Dates struct {
	now    Moment
	column query.Column

	// Rows, Dated, Later and Endless count the rows, those with a date, those with one after now, and those
	// with infinity.
	Rows, Dated, Later, Endless int
	// Latest is the number of the latest row that counts, from 1, or 0.
	Latest       int
	at           readable.Stamp // of the latest row
	first, last  readable.Stamp // that has one
	firstText    string         // the date of the first row as PostgreSQL wrote it
	repeats      bool           // whether two rows that follow each other have the same date
	firstDated   bool           // whether the first row has a date
	rises, falls bool           // whether no row has an earlier, or a later, date than the one before
	// passed is whether an older row, or one without a date, came after all with the latest date.
	passed bool
	// isOldest is whether no row has an earlier date than the first one.
	isOldest bool
	// starts are what clocks showed at the dates, as long as they can be the starts of periods.
	starts []time.Time
	mixed  bool // whether they cannot
}

// Place is where a row is compared with those before.
type Place int

// The places of a row.
const (
	NotLatest Place = iota
	Latest          // later than each one before
	Tied            // as late as the latest one before
)

// Follow returns Dates for a column of a result.
func Follow(now Moment, column query.Column) *Dates {
	return &Dates{now: now, column: column, rises: true, falls: true}
}

// Add tells the date of the next row, or nil for NULL. NULL, and what is no usual year, has no place among
// the dates, as in charts.
func (d *Dates) Add(text []byte) Place {
	d.Rows++
	if string(text) == "infinity" {
		d.Endless++
		return NotLatest
	}
	date, ok := readable.Parse(string(text))
	if !ok {
		d.passed = d.passed || d.Latest > 0
		return NotLatest
	}
	if d.Dated++; d.Dated == 1 {
		if d.first, d.firstDated = date, d.Rows == 1; d.firstDated {
			d.firstText = string(text)
		}
	} else {
		d.repeats = d.repeats || date.At.Equal(d.last.At)
		d.rises, d.falls = d.rises && !date.At.Before(d.last.At), d.falls && !date.At.After(d.last.At)
	}
	d.last = date
	d.isOldest = d.firstDated && (d.Dated == 1 || d.isOldest && !date.At.Before(d.first.At))
	d.collect(date.Clock())
	switch {
	case !d.now.HasBegun(date):
		d.Later++
		return NotLatest
	case d.Latest == 0 || date.At.After(d.at.At):
		d.at, d.Latest, d.passed = date, d.Rows, false
		return Latest
	case date.At.Equal(d.at.At):
		return Tied
	}
	d.passed = true
	return NotLatest
}

// collect keeps the dates from which Period infers something.
func (d *Dates) collect(clock time.Time) {
	switch n := len(d.starts); {
	case d.mixed || d.column.Period != "" || n > 0 && d.starts[n-1].Equal(clock):
		return
	case !readable.Start(clock, "hour").Equal(clock):
		d.starts, d.mixed = nil, true
		return
	}
	d.starts = append(d.starts, clock)
}

// Period returns what the dates were cut to. The builder says so, and of SQL the dates themselves tell, as in
// charts. It is empty if they do not. All rows must be there.
func (d *Dates) Period() string {
	if d.column.Period != "" {
		return d.column.Period
	}
	return readable.PeriodOfClocks(slices.Clone(d.starts))
}

// IsRising reports whether no date so far was earlier than the one before.
func (d *Dates) IsRising() bool { return d.rises }

// Rises reports whether the rows came with the oldest first, with more than one date.
func (d *Dates) Rises() bool {
	return d.rises && d.Endless == 0 && d.Dated > 1 && d.last.At.After(d.first.At)
}

// IsSeries reports whether the rows are a time series: periods of the builder always are, and other dates
// if they are in order. A single row, such as a count with the last date, is none.
func (d *Dates) IsSeries() bool {
	return d.column.Period != "" || (d.rises || d.falls) && d.Endless == 0 && d.Dated > 1 && !d.last.At.Equal(d.first.At)
}

// FirstIsOldest reports whether no row is older than the first one, although there is a later one up to now. It
// says nothing about whether the latest one is known, and nothing about rows that a limit left out.
func (d *Dates) FirstIsOldest() bool {
	return d.isOldest && d.Latest > 1 && d.at.At.After(d.first.At)
}

// The values of FirstRow.Place.
const (
	PlaceOldest = "oldest"
	PlaceLatest = "latest"
)

// FirstRow is what tells people which row a key figure shows. firstRowOf in web/src/results/firstRow.ts is the same. Visitors learn only a part of
// it, see internal/runs.
type FirstRow struct {
	// Rows is how many rows the result has, and More whether it was cut after them. Limited is whether the question itself can have
	// left out others: then nobody knows if there are any.
	Rows    int
	More    bool
	Limited bool
	// Date is that of the row as PostgreSQL wrote it, and Period what the dates were cut to. Both can be empty.
	Date   string
	Period string
	// Place is PlaceOldest, PlaceLatest or empty.
	Place string
	// Each is whether the rows are in order and every one has a date of its own, so that they can be counted as months.
	Each bool
	// GoingOn is whether the period of the row is not over yet.
	GoingOn bool
}

// IsOne reports whether there is a single row, so that nobody has to be told which one it is. A question that asks for one has chosen it.
func (f FirstRow) IsOne() bool { return f.Rows == 1 && !f.More }

// First describes the first of the rows of a result. d is nil if it has no column of dates. All rows must be there, and at least one.
func First(d *Dates, rows int, summary query.Summary) FirstRow {
	f := FirstRow{Rows: rows, More: summary.Truncation != query.Complete, Limited: summary.Limited}
	if d == nil {
		return f
	}
	f.Date, f.Period = d.firstText, d.Period()
	f.Each = d.Dated == d.Rows && (d.rises || d.falls) && !d.repeats
	f.GoingOn = d.GoingOn()(f.Date)
	if latest, why := d.Find(summary); d.FirstIsOldest() {
		f.Place = PlaceOldest
	} else if d.firstDated && why == Known && latest == 1 {
		f.Place = PlaceLatest
	}
	return f
}

// Unknown is why nobody can say which row is the latest.
type Unknown int

// The reasons. The zero value means that it is known.
const (
	Known Unknown = iota
	// Endless is infinity in the column, which often means "still valid".
	Endless
	// Cut is a result in which rows are missing, by a limit of the connection, and Limited one from which
	// the question itself can have left out rows. The latest can be among those that are not there.
	Cut
	Limited
	// AllLater means that every date is after now, and Undated that there is none.
	AllLater
	Undated
)

// Find returns the number of the latest row, from 1, or why it is not known. A single row
// without a date is the latest one: there is nothing to choose, for example for a count and the last date of nothing. The
// result must have a row.
func (d *Dates) Find(summary query.Summary) (int, Unknown) {
	// If the question asks for the newest row alone, it has chosen between several with the same date.
	isChosen := d.Rows == 1 && d.column.NewestFirst && d.Latest == 1
	switch {
	case d.Rows == 1 && d.Dated == 0 && d.Endless == 0 && summary.Truncation == query.Complete && !summary.Limited:
		return 1, Known
	case d.Endless > 0:
		return 0, Endless
	case summary.Truncation != query.Complete && !d.isLatestThere():
		return 0, Cut
	case summary.Limited && !d.isLatestThere() && !isChosen:
		return 0, Limited
	case d.Latest == 0 && d.Later > 0:
		return 0, AllLater
	case d.Latest == 0:
		return 0, Undated
	}
	return d.Latest, Known
}

// isLatestThere reports whether the latest row is there although rows are missing in the result. That is
// certain only if the question sorts by this column before anything else, with the newest first, and the rows went
// on to an older date.
func (d *Dates) isLatestThere() bool { return d.column.NewestFirst && d.falls && d.passed }

// GoingOn returns what reports whether the period of a date of this column is not over yet. It asks Period
// only once, so all rows must be there.
func (d *Dates) GoingOn() func(text string) bool {
	period := d.Period()
	return func(text string) bool {
		date, ok := readable.Parse(text)
		return ok && d.now.IsGoingOn(date, period)
	}
}
