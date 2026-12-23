package alerts

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/readable"
)

// observation is a query.Consumer that keeps what a condition needs of a result: how many rows
// there are, and the value of one column in the first and in the latest row.
type observation struct {
	column   string // empty if no value is compared
	latestBy string // empty for the first row

	columns   []query.Column
	number    place
	isNumeric bool
	rows      int64
	first     reading
	// dated is where the dates are of the rows that are compared: the column latestBy, or each one
	// by which the first row could be the oldest.
	dated  []*sequence
	latest *sequence // that of latestBy, or nil
}

// place is where a column is, and how many have its name.
type place struct{ at, matches int }

// reading is the value of a column of numbers in one row, and the date of the row for people. A
// value of nil is NULL.
type reading struct {
	value *string
	date  string
}

// sequence follows the dates of one column through the rows.
type sequence struct {
	at     int
	name   string
	period string
	// row is the latest one so far, ties how many have its date, and differ whether their numbers
	// are not the same.
	row    reading
	time   time.Time
	ties   int
	differ bool

	last             time.Time
	dates            int  // rows with a date
	rising, falling  bool // whether no row had an earlier, or a later, date than the one before
	firstRowHasADate bool
}

func observe(c *Condition) *observation { return &observation{column: c.Column, latestBy: c.LatestBy} }

// Columns can be called again as long as there was no row, when another form of the
// statement runs.
func (o *observation) Columns(_ context.Context, columns []query.Column) error {
	*o = observation{column: o.column, latestBy: o.latestBy, columns: slices.Clone(columns)}
	if o.column == "" {
		return nil
	}
	o.number = o.find(o.column)
	o.isNumeric = o.number.matches == 1 && isNumber(columns[o.number.at].TypeOID)
	for i, column := range columns {
		// A name that two columns have cannot be chosen.
		if isDate(column.TypeOID) && (o.latestBy == "" || o.latestBy == column.Name) && o.find(column.Name).matches == 1 {
			o.dated = append(o.dated, &sequence{at: i, name: column.Name, period: column.Period, rising: true, falling: true})
		}
	}
	if o.latestBy != "" && len(o.dated) > 0 {
		o.latest = o.dated[0]
	}
	return nil
}

func (o *observation) find(name string) place {
	var p place
	for i, column := range o.columns {
		if column.Name == name {
			p.at, p.matches = i, p.matches+1
		}
	}
	return p
}

func (o *observation) Row(_ context.Context, values [][]byte) error {
	o.rows++
	if !o.isNumeric {
		return nil
	}
	value := values[o.number.at]
	for _, s := range o.dated {
		s.add(values[s.at], value, o.rows == 1)
	}
	if o.rows == 1 {
		o.first.value = textOf(value)
		// The first column of dates is what people take for the date of a row.
		if len(o.dated) > 0 && o.dated[0].firstRowHasADate {
			o.first.date = o.dated[0].row.date
		}
	}
	return nil
}

// add compares the date of a row with the latest one. NULL, infinity and what is no usual year
// have no place among the dates, as in charts.
func (s *sequence) add(date, value []byte, isFirst bool) {
	at, ok := readable.Time(string(date))
	if !ok {
		return
	}
	if s.dates++; s.dates > 1 {
		s.rising, s.falling = s.rising && !at.Before(s.last), s.falling && !at.After(s.last)
	}
	s.last = at
	s.firstRowHasADate = s.firstRowHasADate || isFirst
	switch {
	case s.dates == 1 || at.After(s.time):
		s.time, s.ties, s.differ = at, 1, false
		s.row = reading{textOf(value), readable.Date(string(date), s.period)}
	case at.Equal(s.time):
		s.ties++
		s.differ = s.differ || !sameNumber(s.row.value, value)
	}
}

func textOf(value []byte) *string {
	if value == nil {
		return nil
	}
	text := string(value)
	return &text
}

// sameNumber is also true for 1 and 1.0.
func sameNumber(a *string, b []byte) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if *a == string(b) {
		return true
	}
	one, other := number(*a), number(string(b))
	return one != nil && other != nil && one.Cmp(other) == 0
}

// whyNoLatest is why nobody can say which row is the latest, or empty. It is stored and shown
// without the rules for values, so it has nothing of the rows.
func (o *observation) whyNoLatest(by string, summary query.Summary) string {
	s, name := o.latest, quoted(by)
	switch matches := o.find(by).matches; {
	case matches == 0:
		return fmt.Sprintf("The result has no column %s to find the latest row.", name)
	case matches > 1:
		return fmt.Sprintf("The result has %d columns with the name %s. Give each one a name of its own.", matches, name)
	case s == nil:
		return fmt.Sprintf("The column %s has no dates or times, so there is no latest row.", name)
	case o.rows == 0:
		return "" // As for the first row.
	case summary.Truncation != query.Complete && !s.isNewestFirst():
		return fmt.Sprintf("The result has more rows than the connection allows, so the latest one may be missing. Sort the question by %s with the newest first, or let it return fewer rows.", name)
	case s.dates == 0:
		return fmt.Sprintf("No row has a date in the column %s, so there is no latest row.", name)
	case s.differ:
		return fmt.Sprintf("Several rows have the latest date in the column %s, with different numbers. Let the question return one row for each date.", name)
	}
	return ""
}

// isNewestFirst reports whether the rows came with the newest first, as far as they came. Then the
// latest is there, whatever was cut. Rows with one date alone do not tell.
func (s *sequence) isNewestFirst() bool { return s.falling && s.ties < s.dates }

// oldestBy returns a column by which the first row is the oldest one and one other row the latest,
// or an empty text.
func (o *observation) oldestBy() string {
	for _, s := range o.dated {
		if s.firstRowHasADate && s.rising && s.ties == 1 && s.dates > 1 {
			return s.name
		}
	}
	return ""
}

// isDate reports whether a type is date, timestamp or timestamp with time zone.
func isDate(oid uint32) bool { return slices.Contains([]uint32{1082, 1114, 1184}, oid) }
