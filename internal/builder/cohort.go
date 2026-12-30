package builder

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Sealos/plotgres/internal/catalog"
)

// Cohort asks who comes back. A cohort is everybody whose first time was in the same period, and the result has how many
// different people of each came in that period and in those after it. docs/adr/0051 has the reasons for what follows.
//
//   - The first time of somebody is their first in the whole table, among the rows that match the filters.
//   - Filters on the time are the exception. They only choose which cohorts are shown: those in which somebody came for the
//     first time at a time that matches. A cohort that is shown is whole, and so is what its people did later.
//   - Without somebody or without a time, a row counts for nothing. So it does with a time after today.
//   - A period that has begun and has nobody is 0. One that has not begun is not in the result. IsOver tells whether a
//     period ended before today, because more people can still come until then.
//   - Periods are those of the calendar in the time zone of the session. Weeks begin on Monday.
type Cohort struct {
	// Who tells people apart, and Time is when they came.
	Who  CohortColumn `json:"who"`
	Time CohortColumn `json:"time"`
	// Period is Week or Month.
	Period TimeBucket `json:"period"`
	// Periods is how many cohorts are shown, the newest ones, and also how many periods of each. The first one is that in
	// which the cohort began.
	Periods int `json:"periods"`
}

// CohortColumn is a column of a table.
type CohortColumn struct {
	Alias  string `json:"alias"`
	Column string `json:"column"`
}

// The columns of the result of a Cohort. The names are always the same, so that the web app knows how to draw them, also
// after the question became one in SQL.
const (
	CohortStart   = "cohort"
	CohortSize    = "people_in_cohort"
	CohortLater   = "periods_later"
	CohortPeople  = "people"
	CohortPercent = "percent"
	CohortIsOver  = "is_over"
)

// CohortColumns returns the names of the columns of the result, in their order.
func CohortColumns() []string {
	return []string{CohortStart, CohortSize, CohortLater, CohortPeople, CohortPercent, CohortIsOver}
}

const (
	minCohortPeriods = 2
	maxCohortPeriods = 60 // As many columns as a table of them shows.
)

// firstTime is what the time of a cohort is called in the SQL once each person has one.
const firstTime = "first_time"

// choosesCohorts reports whether a filter on the field only chooses which cohorts are shown.
func (d Definition) choosesCohorts(f Field) bool {
	return d.Cohort != nil && f.Formula == "" && f.Alias == d.Cohort.Time.Alias && f.Column == d.Cohort.Time.Column
}

// checkCohortFilters refuses a filter on the time that is an alternative to another one. The first decides about cohorts and
// the second about rows, so "or" between them has no meaning that people could guess.
func (b *compiler) checkCohortFilters() {
	d := b.definition
	for i, f := range d.Filters {
		for _, other := range d.Filters[:i] {
			if d.choosesCohorts(f.Field) == d.choosesCohorts(other.Field) {
				continue
			}
			if d.MatchAny || f.Group != 0 && f.Group == other.Group {
				b.fail(fmt.Sprintf("filters[%d].group", i), "mixes the time, which only chooses the cohorts that are shown, with another filter. Let rows match all filters, and keep the time on its own")
				return
			}
		}
	}
}

// cohort is what compile does for a Cohort, after the tables. The query has only the text around its filters.
func (b *compiler) cohort(query *Query, from []string) (*Query, error) {
	d, c := b.definition, *b.definition.Cohort
	if d.Box != nil || d.Histogram != nil || len(d.Columns) > 0 || len(d.Sorts) > 0 || d.RowLimit != 0 || d.FillPeriods {
		b.fail("cohort", "cannot be combined with columns, sorts, a limit of rows or periods without rows")
	}
	if d.Behind != nil {
		b.fail("cohort", "cannot show the rows behind a value")
	}
	if d.Comparison != nil {
		b.fail("cohort", "cannot be compared with another period, because the same person comes in several")
	}
	if c.Period != Week && c.Period != Month {
		b.fail("cohort.period", "must be week or month")
	}
	if c.Periods < minCohortPeriods || c.Periods > maxCohortPeriods {
		b.fail("cohort.periods", "must be between %d and %d", minCohortPeriods, maxCohortPeriods)
	}
	who, ok := b.field("cohort.who", Field{Alias: c.Who.Alias, Column: c.Who.Column})
	if ok && !who.t.groupable() {
		b.fail("cohort.who.column", "cannot tell people apart, because its type has no order")
	}
	at, ok := b.field("cohort.time", Field{Alias: c.Time.Alias, Column: c.Time.Column})
	if ok && !slices.Contains(at.t.timeBuckets(), Month) {
		b.fail("cohort.time.column", "must be a date or a time with a date")
	}
	b.checkCohortFilters()
	query.conditions, query.matchAny = b.filters(), d.MatchAny
	if len(b.errors) > 0 {
		return nil, b.errors
	}

	query.Warnings = b.warnings()
	query.Columns = CohortColumns()
	outer := "\n" + query.outer
	query.margin += "  "
	line := "\n" + query.margin
	of := at.sql
	if at.t.category == catalog.CategoryDate {
		of += "::timestamp" // As in column.
	}
	first, kept := "", ""
	if slices.ContainsFunc(d.Filters, func(f Filter) bool { return d.choosesCohorts(f.Field) }) {
		first = ", min(" + at.sql + ") AS " + firstTime
		kept = ", " + firstTime
	}
	query.head = fmt.Sprintf("%sWITH visits AS (%sSELECT %s AS who, date_trunc('%s', %s)::date AS period%s%sFROM ", query.outer, line, who.sql, c.Period, of, first, line)
	if query.source == nil {
		query.head += strings.Join(from, line)
	} else {
		query.joined = strings.Join(from, line)
	}
	// An infinite time has no period, and one without a value matches neither of the comparisons.
	query.behind = []any{fmt.Sprintf("%s IS NOT NULL AND %s > '-infinity' AND %s < current_date + 1", who.sql, at.sql, at.sql)}
	// A window and no join: "=" can be another one than that of the groups, as for a citext whose schema is not in the search_path.
	query.tail = line + "GROUP BY 1, 2" + strings.ReplaceAll(fmt.Sprintf(`
), people AS (
  SELECT period, min(period) OVER (PARTITION BY who) AS cohort%s
  FROM visits
), cohorts AS (
  SELECT cohort, count(*) AS size
  FROM people
  WHERE period = cohort
  GROUP BY cohort`, kept), "\n", outer)
	step := "interval '" + intervals[c.Period] + "'"
	query.end = strings.ReplaceAll(fmt.Sprintf(`
  ORDER BY cohort DESC
  LIMIT %[1]d
), came AS (
  SELECT cohort, period, count(*) AS people
  FROM people
  GROUP BY cohort, period
)
SELECT
  cohorts.cohort,
  size AS people_in_cohort,
  later AS periods_later,
  coalesce(people, 0) AS people,
  round(100.0 * coalesce(people, 0) / size, 2) AS percent,
  (cohorts.cohort + (later + 1) * %[2]s)::date <= current_date AS is_over
FROM cohorts CROSS JOIN generate_series(0, %[3]d) AS later
LEFT JOIN came ON came.cohort = cohorts.cohort AND period = (cohorts.cohort + later * %[2]s)::date
WHERE (cohorts.cohort + later * %[2]s)::date <= current_date
ORDER BY 1, 3`, c.Periods, step, c.Periods-1), "\n", outer)
	describeCohort(query)
	return query, nil
}

// describeCohort is describe for a cohort.
func describeCohort(query *Query) {
	query.types = map[uint32]catalog.Type{}
	for i, typeName := range []string{"date", typeBigint, "integer", typeBigint, typeNumeric, "boolean"} {
		known := builtin[typeName]
		query.types[known.oid] = catalog.Type{Category: known.category}
		query.results = append(query.results, catalog.Column{Name: query.Columns[i], Position: int16(i + 1), Type: typeName, TypeOID: known.oid})
	}
	query.keys.Unique = [][]string{{CohortStart, CohortLater}}
}

// cohortHeadings are those of the result of a Cohort.
func cohortHeadings(period TimeBucket) []Heading {
	name := string(period)
	return []Heading{
		{Name: CohortStart, Title: "First " + name, Period: period},
		{Name: CohortSize, Title: "People"},
		{Name: CohortLater, Title: strings.ToUpper(name[:min(len(name), 1)]) + name[min(len(name), 1):] + "s later"},
		{Name: CohortPeople, Title: "People who came"},
		{Name: CohortPercent, Title: "Percent of the cohort"},
		{Name: CohortIsOver, Title: "The " + name + " is over"},
	}
}
