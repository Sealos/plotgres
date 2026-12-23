package alerts

import (
	"context"
	"fmt"
	"slices"

	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/readable"
	"github.com/Sealos/plotgres/internal/timeline"
)

// observation is a query.Consumer that keeps what a condition needs of a result: how many rows
// there are, and the value of one column in the first and in the latest row. The package timeline
// decides which one that is.
type observation struct {
	column   string // empty if no value is compared
	latestBy string // empty for the first row
	run      timeline.Run

	columns   []query.Column
	number    place
	isNumeric bool
	rows      int64
	first     reading
	// series is the column by which the result can be a time series, and latest that of latestBy. They
	// can be the same one, or nil.
	series, latest *sequence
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
	*timeline.Dates
	at     int
	name   string
	period string
	// row is the latest one so far, and differ whether several have its date and other numbers.
	row    reading
	differ bool
}

func observe(c *Condition) *observation { return &observation{column: c.Column, latestBy: c.LatestBy} }

// About implements timeline.Aware.
func (o *observation) About(run timeline.Run) { o.run = run }

// Columns can be called again as long as there was no row, when another form of the
// statement runs.
func (o *observation) Columns(_ context.Context, columns []query.Column) error {
	*o = observation{column: o.column, latestBy: o.latestBy, run: o.run, columns: slices.Clone(columns)}
	if o.column != "" {
		o.number = o.find(o.column)
		o.isNumeric = o.number.matches == 1 && isNumber(columns[o.number.at].TypeOID)
	}
	follow := func(at int) *sequence {
		return &sequence{Dates: timeline.Follow(o.run.Now, columns[at]), at: at, name: columns[at].Name, period: columns[at].Period}
	}
	// A name that two columns have cannot be chosen.
	if at := timeline.Column(o.run.Visualization, columns); at >= 0 && o.find(columns[at].Name).matches == 1 {
		o.series = follow(at)
	}
	if by := o.find(o.latestBy); o.latestBy != "" && by.matches == 1 && isDate(columns[by.at].TypeOID) {
		if o.latest = o.series; o.series == nil || o.series.at != by.at {
			o.latest = follow(by.at)
		}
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
	var value []byte // stays nil if there is no number to compare
	if o.isNumeric {
		value = values[o.number.at]
	}
	if o.series != nil {
		o.series.add(values[o.series.at], value)
	}
	if o.latest != nil && o.latest != o.series {
		o.latest.add(values[o.latest.at], value)
	}
	if o.rows == 1 {
		o.first.value = textOf(value)
		// Only the date of a time series is that of its rows. Any other one can be about something else.
		s := o.series
		if o.latest != nil {
			s = o.latest
		}
		if s != nil {
			o.first.date = s.write(values[s.at])
		}
	}
	return nil
}

func (s *sequence) add(date, value []byte) {
	switch s.Add(date) {
	case timeline.Latest:
		s.row, s.differ = reading{textOf(value), s.write(date)}, false
	case timeline.Tied:
		s.differ = s.differ || !sameNumber(s.row.value, value)
	case timeline.NotLatest:
	}
}

// write returns the date of a row for people, or an empty text.
func (s *sequence) write(date []byte) string {
	text := string(date)
	if _, ok := readable.Parse(text); !ok {
		return ""
	}
	if s.IsGoingOn(text) {
		return readable.Date(text, s.period) + " (not over yet)"
	}
	return readable.Date(text, s.period)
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

// columnProblem is why a column cannot tell which row is the latest, whatever its rows are.
func (o *observation) columnProblem(by string) string {
	name := quoted(by)
	switch matches := o.find(by).matches; {
	case matches == 0:
		return fmt.Sprintf("The result has no column %s to find the latest row.", name)
	case matches > 1:
		return fmt.Sprintf("The result has %d columns with the name %s. Give each one a name of its own.", matches, name)
	case o.latest == nil:
		return fmt.Sprintf("The column %s has no dates or times, so there is no latest row.", name)
	}
	return ""
}

// readLatest returns the latest row, or why nobody can say which one that is. The reason is stored and
// shown without the rules for values, so it has nothing of the rows. The result has at least one, and
// no columnProblem.
func (o *observation) readLatest(by string, summary query.Summary) (read reading, problem string) {
	s, name := o.latest, quoted(by)
	row, unknown := s.Find(summary)
	switch unknown {
	case timeline.Known:
	case timeline.Endless:
		return read, fmt.Sprintf("The column %s has infinity in some rows, which often means “still valid”. Plotgres cannot tell whether one of them is the latest. Choose another column or the first row, or filter these rows.", name)
	case timeline.Cut:
		return read, fmt.Sprintf("The result has more rows than the connection allows, so the latest one may be missing. Sort the question by %s before anything else, with the newest first, or let it return fewer rows.", name)
	case timeline.Limited:
		return read, fmt.Sprintf("The question can leave out rows by a limit or an offset of its own, so the latest one may be missing. Sort it by %s before anything else, with the newest first, or remove the limit.", name)
	case timeline.AllLater:
		return read, fmt.Sprintf("Every date in the column %s is after now, so there is no latest row yet. Choose the first row if you mean the next one.", name)
	case timeline.Undated:
		return read, fmt.Sprintf("No row has a date in the column %s, so there is no latest row.", name)
	}
	if row == 1 && o.rows == 1 {
		return o.first, ""
	}
	if s.differ {
		return read, fmt.Sprintf("Several rows have the latest date in the column %s, with different numbers. Let the question return one row for each date.", name)
	}
	return s.row, ""
}

// oldestBy returns the column of a time series whose first row is the oldest one and one other row the latest,
// or an empty text.
func (o *observation) oldestBy() string {
	if o.series == nil || !o.series.FirstIsOldest() {
		return ""
	}
	return o.series.name
}

// seriesBy returns the column by which the result is a time series, or an empty text.
func (o *observation) seriesBy() string {
	if o.series == nil || !o.series.IsSeries() {
		return ""
	}
	return o.series.name
}

// isDate reports whether a type is date, timestamp or timestamp with time zone.
func isDate(oid uint32) bool { return slices.Contains([]uint32{1082, 1114, 1184}, oid) }
