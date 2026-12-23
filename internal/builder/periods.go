package builder

import (
	"fmt"
	"strings"

	"github.com/Sealos/plotgres/internal/catalog"
)

// filling is what a query needs that adds the periods without rows.
type filling struct {
	// inner makes the groups, and outer selects from them and the added ones.
	inner, outer []string
	periods      string
	bucket       string
	others       []string
	// missing has the columns of an added row.
	missing []string
}

// steps are how the periods go back from the last one, and how far.
var steps = map[TimeBucket]struct{ step, reach string }{
	Hour:    {"1 hour", "10 years"},
	Day:     {"1 day", "200 years"},
	Week:    {"7 days", "1000 years"},
	Month:   {"1 month", "1000 years"},
	Quarter: {"3 months", "1000 years"},
	Year:    {"1 year", "1000 years"},
}

// maxAdded is how many rows periods and other groups can make together.
const maxAdded = 1_000_000

func (b *compiler) checkFilling(aggregated bool) {
	if !b.definition.FillPeriods {
		return
	}
	if buckets, _ := b.groupsOf(); len(buckets) != 1 || !aggregated {
		b.fail("fill_periods", needsOneBucket)
	}
}

// filling puts the names of the columns in place of their expressions, for what comes
// after the periods were added.
func (b *compiler) filling(expressions []expression, names []string) filling {
	var f filling
	buckets, others := b.groupsOf()
	for i, c := range b.definition.Columns {
		e, name := &expressions[i], quoteIdentifier(names[i])
		f.inner = append(f.inner, named(e.sql, names[i], isPlain(c) && names[i] == c.Column))
		e.sql = name
		switch c.Aggregate {
		case "":
			f.missing = append(f.missing, name)
		case Count, CountDistinct, Sum:
			f.missing = append(f.missing, "'0'") // Quoted, it takes the type of the column, also for a duration.
		case Average, Minimum, Maximum:
			f.missing = append(f.missing, "NULL")
			e.nullable = true
		}
	}
	bucket := b.definition.Columns[buckets[0]]
	f.bucket = expressions[buckets[0]].sql
	f.periods = periodsSQL(f.bucket, bucket.TimeBucket, expressions[buckets[0]].t)
	for _, i := range others {
		f.others = append(f.others, expressions[i].sql)
	}
	return f
}

// periodsSQL goes from the last period to the first one. A day is a step on the clock of
// the session, because a step in time would drift where clocks change at midnight. An hour
// is one in time, because the clock shows some twice. date_trunc() then gives the start of
// the period just as it does for the rows.
func periodsSQL(name string, bucket TimeBucket, t valueType) string {
	step := steps[bucket]
	clock, result := "", ""
	switch {
	case t.category == catalog.CategoryDate:
		clock, result = "::timestamp", "::date"
	case t.name == typeTimestamptz && bucket != Hour:
		clock, result = "::timestamp", "::timestamptz"
	}
	return fmt.Sprintf(`SELECT date_trunc('%[1]s', period)%[2]s AS %[3]s
  FROM (SELECT min(%[3]s)%[4]s AS first, max(%[3]s)%[4]s AS last FROM result WHERE isfinite(%[3]s)) AS span,
    generate_series(last, greatest(first, last - interval '%[6]s'), interval '-%[5]s') AS period`,
		bucket, result, name, clock, step.step, step.reach)
}

// fillPeriods puts the query into a WITH, and what adds the periods after it.
func (q *Query) fillPeriods(f filling) {
	q.head = "WITH result AS (\n" + q.head
	columns := strings.Join(append([]string{f.bucket}, f.others...), ", ")
	from, others := "periods", ""
	if len(f.others) > 0 {
		from = "periods CROSS JOIN others"
		others = "\n), others AS (\n  SELECT DISTINCT " + strings.Join(f.others, ", ") + " FROM result"
		// The series begins with the last period, so the newest ones stay.
		f.periods += fmt.Sprintf("\n  LIMIT (SELECT %d / greatest(count(*), 1) FROM others)", maxAdded)
	}
	q.tail += others + "\n), periods AS (\n  " + f.periods +
		"\n), missing AS (\n  SELECT " + columns + " FROM " + from + "\n  EXCEPT\n  SELECT " + columns + " FROM result" +
		"\n), complete AS (\n  SELECT * FROM result\n  UNION ALL\n  SELECT " + strings.Join(f.missing, ", ") + " FROM missing\n)" +
		"\nSELECT\n  " + strings.Join(f.outer, ",\n  ") + "\nFROM complete"
}
