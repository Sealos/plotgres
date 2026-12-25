package builder

import (
	"strings"
	"testing"
)

// cohortOfOrders asks which customers come back each month.
func cohortOfOrders(filters ...Filter) Definition {
	return Definition{Source: orders, Filters: filters,
		Cohort: &Cohort{Who: CohortColumn{"orders", "customer_id"}, Time: CohortColumn{"orders", "created_at"}, Period: Month, Periods: 12}}
}

func TestCohortSQL(t *testing.T) {
	t.Parallel()
	d := cohortOfOrders(
		Filter{Field: field("orders", "gift"), Operator: Equals, Operands: []string{"true"}},
		Filter{Field: field("orders", "created_at"), Operator: InPeriod, Parameter: "days"})
	d.Parameters = []Parameter{{Name: "days", Type: ParameterPeriod}}
	query := mustCompile(t, shop(), d)
	equal(t, "columns", query.Columns, CohortColumns())
	equal(t, "SQL", query.SQL(), `WITH visits AS (
  SELECT customer_id AS who, date_trunc('month', created_at)::date AS period, min(created_at) AS first_time
  FROM shop.orders
  WHERE gift = true
    AND customer_id IS NOT NULL AND created_at > '-infinity' AND created_at < current_date + 1
  GROUP BY 1, 2
), people AS (
  SELECT period, min(period) OVER (PARTITION BY who) AS cohort, first_time
  FROM visits
), cohorts AS (
  SELECT cohort, count(*) AS size
  FROM people
  WHERE period = cohort
  GROUP BY cohort
  HAVING bool_or(first_time >= {{days.start}} AND first_time < {{days.end}})
  ORDER BY cohort DESC
  LIMIT 12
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
  (cohorts.cohort + (later + 1) * interval '1 month')::date <= current_date AS is_over
FROM cohorts CROSS JOIN generate_series(0, 11) AS later
LEFT JOIN came ON came.cohort = cohorts.cohort AND period = (cohorts.cohort + later * interval '1 month')::date
WHERE (cohorts.cohort + later * interval '1 month')::date <= current_date
ORDER BY 1, 3`)

	// A filter of a dashboard without a value is skipped, and then the newest cohorts are shown.
	statement, err := query.Bind(nil)
	if err != nil || strings.Contains(statement.SQL, "HAVING") {
		t.Errorf("without a value: %v\n%s", err, statement.SQL)
	}
	if d.AlwaysFilters("days") {
		t.Error("the filter that chooses the cohorts seems to keep only what matches it")
	}
	equal(t, "headings", Headings(d)[2], Heading{Name: "periods_later", Title: "Months later"})
}

func TestCohortProblems(t *testing.T) {
	t.Parallel()
	gift := Filter{Field: field("orders", "gift"), Operator: Equals, Operands: []string{"true"}}
	recent := Filter{Field: field("orders", "created_at"), Operator: Greater, Operands: []string{"2026-01-01"}}
	inGroup := func(f Filter) Filter { f.Group = 1; return f }
	for name, test := range map[string]struct {
		change func(*Definition)
		part   string
	}{
		"columns":           {func(d *Definition) { d.Columns = []Column{{Aggregate: Count}} }, "cohort"},
		"limit":             {func(d *Definition) { d.RowLimit = 5 }, "cohort"},
		"rows behind":       {func(d *Definition) { d.Behind = &Behind{} }, "cohort"},
		"what changed":      {func(d *Definition) { d.Comparison = &Comparison{} }, "cohort"},
		"days":              {func(d *Definition) { d.Cohort.Period = Day }, "cohort.period"},
		"one period":        {func(d *Definition) { d.Cohort.Periods = 1 }, "cohort.periods"},
		"many periods":      {func(d *Definition) { d.Cohort.Periods = 61 }, "cohort.periods"},
		"who is gone":       {func(d *Definition) { d.Cohort.Who.Column = "gone" }, "cohort.who.column"},
		"who is a point":    {func(d *Definition) { d.Cohort.Who.Column = "spot" }, "cohort.who.column"},
		"no time":           {func(d *Definition) { d.Cohort.Time.Column = "gift" }, "cohort.time.column"},
		"any of both":       {func(d *Definition) { d.Filters, d.MatchAny = []Filter{gift, recent}, true }, "filters[1].group"},
		"a group with both": {func(d *Definition) { d.Filters = []Filter{inGroup(recent), inGroup(gift)} }, "filters[1].group"},
	} {
		d := cohortOfOrders()
		test.change(&d)
		_, err := Compile(shop(), d)
		problems, ok := err.(Errors) //nolint:errorlint // It promises this type.
		if !ok || problems[0].Part != test.part {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, filters := range [][]Filter{{gift, recent}, {inGroup(recent), inGroup(recent), gift}} {
		mustCompile(t, shop(), cohortOfOrders(filters...))
	}
	if steps, err := Steps(shop(), cohortOfOrders(), Part{}); err != nil || len(steps) != 0 {
		t.Errorf("next steps: %v %v", steps, err)
	}
	month := Part{Groups: []PartGroup{{Column: 0, Values: []string{"2026-01-01"}}}}
	if found, err := Compare(shop(), cohortOfOrders(), month, 3); err != nil || found != nil {
		t.Errorf("it can be compared: %v %v", found, err)
	}
}
