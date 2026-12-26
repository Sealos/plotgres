package builder

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Sealos/plotgres/internal/catalog"
)

// filling is what a query needs that adds the periods without rows.
type filling struct {
	// inner makes the groups, and outer selects from them and the added ones.
	inner, outer []string
	steps        steps
	bucket       string
	others       []string
	// missing has the columns of an added row.
	missing []string
}

const (
	// maxGap is how many periods later the next one with rows can be, so that those between
	// them are added. A wrong date is further away from the others, and nothing leads to it.
	maxGap = 1000
	// maxFilled is how many rows all periods and all other groups can make together. With
	// more, none is added.
	maxFilled = 1_000_000
)

var intervals = map[TimeBucket]string{Hour: "1 hour", Day: "1 day", Week: "7 days", Month: "1 month", Quarter: "3 months", Year: "1 year"}

// steps go from the start of a period to that of the next one.
type steps struct {
	interval string
	// clock is a cast for the start of a period, before an interval is added.
	clock string
	// start is a format for the start of the period in which the sum is.
	start string
}

// stepsOf counts days and longer periods on the clock of the session, because a step in time
// would drift where clocks change at midnight. An hour is one in time, because the clock
// shows some twice. date_trunc() then gives the start of the period just as it does for the
// rows, also of a day without a midnight.
func stepsOf(bucket TimeBucket, t valueType) steps {
	s := steps{interval: "interval '" + intervals[bucket] + "'", start: "%s"}
	switch {
	case t.category == catalog.CategoryDate:
		s.clock, s.start = "::timestamp", "(%s)::date"
	case t.name != typeTimestamptz:
	case bucket == Hour:
		s.start = "date_trunc('hour', %s)"
	default:
		s.clock, s.start = "::timestamp", "date_trunc('"+string(bucket)+"', %s)::timestamptz"
	}
	return s
}

// after gives the start of the period that comes right after another one.
func (s steps) after(period string) string {
	return fmt.Sprintf(s.start, period+s.clock+" + "+s.interval)
}

func (b *compiler) isFilling() bool { return b.definition.AddsPeriods() }

func (b *compiler) isAggregated() bool { return b.definition.IsAggregated() }

// AddsPeriods tells whether periods without rows are added. FillPeriods means nothing without exactly one
// column of periods, so that it does not have to change each time that the columns do.
func (d Definition) AddsPeriods() bool {
	buckets := 0
	for _, c := range d.Columns {
		if c.TimeBucket != "" {
			buckets++
		}
	}
	return d.FillPeriods && buckets == 1 && d.IsAggregated()
}

// IsAggregated tells whether a column is worked out from several rows.
func (d Definition) IsAggregated() bool {
	return slices.ContainsFunc(d.Columns, func(c Column) bool { return c.Aggregate != "" })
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
	f.bucket = expressions[buckets[0]].sql
	f.steps = stepsOf(b.definition.Columns[buckets[0]].TimeBucket, expressions[buckets[0]].t)
	for _, i := range others {
		f.others = append(f.others, expressions[i].sql)
	}
	return f
}

// fillPeriods puts the query into a WITH, and what adds the periods after it. found has each
// period with rows and the next one, and periods also those between two that are near. The
// limit is only there to stop: with so many, none is added.
func (q *Query) fillPeriods(f filling) {
	line := "\n" + q.outer
	q.head = q.outer + "WITH result AS (\n" + q.head
	columns := strings.Join(append([]string{f.bucket}, f.others...), ", ")
	from, others, groups := "periods", "", ""
	if len(f.others) > 0 {
		from = "periods CROSS JOIN others"
		others = line + "), others AS (" + line + "  SELECT DISTINCT " + strings.Join(f.others, ", ") + " FROM result"
		groups = " * (SELECT count(*) FROM others)"
	}
	q.tail += others + fmt.Sprintf(strings.ReplaceAll(`
), found AS (
  SELECT period, next, next - %[1]d * %[2]s <= period AS is_near
  FROM (SELECT %[3]s AS period, lead(%[3]s) OVER (ORDER BY %[3]s) AS next FROM result WHERE isfinite(%[3]s) GROUP BY %[3]s) AS starts
), periods AS (
  SELECT period AS %[3]s FROM found
  UNION ALL
  (SELECT period FROM (
    SELECT %[4]s AS period, next FROM found, generate_series(period%[5]s + %[2]s, next%[5]s, %[2]s) AS step WHERE is_near
  ) AS steps WHERE period < next LIMIT %[6]d)
), size AS (
  SELECT count(*)%[7]s AS amount FROM periods
), missing AS (
  SELECT %[8]s FROM %[9]s WHERE (SELECT amount FROM size) <= %[10]d
  EXCEPT
  SELECT %[8]s FROM result
), complete AS (
  SELECT * FROM result
  UNION ALL
  SELECT %[11]s FROM missing
)
SELECT
  %[12]s`, "\n", line),
		maxGap, f.steps.interval, f.bucket, fmt.Sprintf(f.steps.start, "step"), f.steps.clock, maxFilled+1, groups, columns, from, maxFilled,
		strings.Join(f.missing, ", "), strings.Join(f.outer, ","+line+"  "))
	name := "has_gaps"
	for slices.Contains(q.Columns, name) {
		name += "_"
	}
	// With too many rows nothing is added, but nothing is missing either if all are there.
	q.gaps = fmt.Sprintf(","+line+"  (SELECT amount FROM size) > greatest(%d, (SELECT count(*) FROM result WHERE isfinite(%s))) OR EXISTS (SELECT FROM found WHERE NOT is_near) AS %s",
		maxFilled, f.bucket, name)
	q.end = line + "FROM complete"
}
