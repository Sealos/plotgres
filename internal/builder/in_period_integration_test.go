//go:build integration

package builder

import (
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/parameters"
)

// TestPeriodFilters compares the days that Plotgres works out with the SQL that people see, which asks
// the database for the day.
func TestPeriodFilters(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `CREATE TABLE facts (d date, t timestamp, z timestamptz, doc jsonb)`)
	for _, zone := range []string{"UTC", "Europe/Rome", "Pacific/Kiritimati", "America/New_York"} {
		exec(t, conn, "SET TimeZone = '"+zone+"'; TRUNCATE facts; INSERT INTO facts SELECT day::date, day::timestamp + interval '23:59:59', day, jsonb_build_object('d', day::date, 't', day) "+
			"FROM generate_series(current_date - 900, current_date + 400, interval '1 day') day; INSERT INTO facts VALUES (NULL)")
		days, err := run(t, conn, "SELECT current_date::text", nil)
		if err != nil {
			t.Fatal(err)
		}
		today, err := time.Parse(time.DateOnly, days[0][0])
		if err != nil {
			t.Fatal(err)
		}
		for _, first := range []time.Weekday{time.Monday, time.Saturday, time.Sunday} {
			calendar := parameters.Calendar{Today: today, FirstWeekday: first}
			for _, period := range []string{
				"today", "yesterday", "this-week", "last-week", "this-month", "last-month", "this-quarter", "last-quarter", "this-year", "last-year",
				"last-7-days", "last-7-days-including-current", "last-3-weeks", "last-3-weeks-including-current", "last-5-months", "last-5-months-including-current",
				"last-2-quarters", "last-2-years", "last-9999-years", "last-9999-days", "2026-01-01..2026-01-31", "2026-06-01..", "..2026-06-01",
			} {
				for _, f := range []Field{field("facts", "d"), field("facts", "t"), field("facts", "z"), {Alias: "facts", Column: "doc", JSONPath: []string{"d"}, JSONType: JSONDate}, {Alias: "facts", Column: "doc", JSONPath: []string{"t"}, JSONType: JSONTimestamp}} {
					d := Definition{Source: Source{Alias: "facts", Schema: "public", Table: "facts"}, Columns: []Column{{Field: field("facts", "d")}}, Sorts: []Sort{{}},
						Filters: []Filter{{Field: f, Operator: InPeriod, Operands: []string{period}}}}
					query := mustCompile(t, c, d)
					query.FirstWeekday = first
					statement, err := query.BindAll(nil, calendar)
					if err != nil {
						t.Fatal(err)
					}
					bound, err := run(t, conn, statement.SQL, statement.Values)
					if err != nil {
						t.Fatalf("%s: %v\n%s", period, err, statement.SQL)
					}
					written, err := run(t, conn, query.SQL(), nil)
					if err != nil {
						t.Fatalf("%s: %v\n%s", period, err, query.SQL())
					}
					bounds, _ := parameters.PeriodBounds(period, calendar)
					want, err := run(t, conn, "SELECT d::text FROM facts WHERE d >= '"+bounds.Start+"' AND d < '"+bounds.End+"' ORDER BY d", nil)
					if err != nil {
						t.Fatal(err)
					}
					if flat(bound) != flat(want) || flat(written) != flat(want) {
						t.Errorf("%s of %v in %s, with weeks from %s: %d rows bound, %d written, want %d\n%s", period, f, zone, first, len(bound), len(written), len(want), query.SQL())
					}

					// The same period from a parameter.
					d.Filters, d.Parameters = []Filter{{Field: f, Operator: InPeriod, Parameter: "p"}}, []Parameter{{Name: "p", Type: ParameterPeriod}}
					asked, err := mustCompile(t, c, d).BindAll(map[string][]string{"p": {period}}, calendar)
					if err != nil || asked.SQL != statement.SQL || strings.Join(asked.Values, " ") != strings.Join(statement.Values, " ") {
						t.Errorf("%s from a parameter: %v %v, %v", period, asked.SQL, asked.Values, err)
					}
				}
			}
		}
	}
}

func TestSeveralValuesFromAParameter(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `CREATE TYPE size AS ENUM ('S', 'M'); CREATE DOMAIN sized AS size;
		CREATE TABLE facts (id int, text text, code char(3), number int, real real, day date, size size, sized sized, net inet, uid uuid);
		INSERT INTO facts VALUES (1, 'a,b', 'x', 1, 0.1, '2026-01-01', 'S', 'S', '10.0.0.1', '00000000-0000-0000-0000-000000000001'),
			(2, 'NULL', 'y', 2, 0.2, '2026-01-02', 'M', 'M', '10.0.0.2', '00000000-0000-0000-0000-000000000002'); INSERT INTO facts VALUES (3)`)
	for column, values := range map[string][]string{
		"text": {"a,b", `{"`}, "code": {"x", "z"}, "number": {"1", "7"}, "real": {"0.1", "5"}, "day": {"2026-01-01", "2027-01-01"}, "size": {"S"}, "sized": {"S"},
		"net": {"10.0.0.1", "10.0.0.9"}, "uid": {"00000000-0000-0000-0000-000000000001"},
	} {
		kind := map[string]ParameterType{"number": ParameterNumber, "real": ParameterNumber, "day": ParameterDate}[column]
		if kind == "" {
			kind = ParameterText
		}
		for operator, want := range map[Operator]string{In: "1", NotIn: "2, 3"} {
			d := Definition{Source: Source{Alias: "facts", Schema: "public", Table: "facts"}, Columns: []Column{{Field: field("facts", "id")}}, Sorts: []Sort{{}},
				Filters: []Filter{{Field: field("facts", column), Operator: operator, Parameter: "p"}}, Parameters: []Parameter{{Name: "p", Type: kind, Multiple: true}}}
			statement, err := mustCompile(t, c, d).BindAll(map[string][]string{"p": values}, parameters.Calendar{})
			if err != nil {
				t.Fatal(err)
			}
			rows, err := run(t, conn, statement.SQL, statement.Values)
			if err != nil {
				t.Fatalf("%s: %v\n%s", column, err, statement.SQL)
			}
			equal(t, string(operator)+" "+column, flat(rows), want)
			if none, err := mustCompile(t, c, d).BindAll(nil, parameters.Calendar{}); err != nil || len(none.Values) != 0 {
				t.Errorf("without values: %v, %v", none, err)
			}
		}
	}
}

func TestParametersThatDoNotFitTheirOperator(t *testing.T) {
	t.Parallel()
	_, c := database(t, `CREATE TABLE facts (id int, text text, day date)`)
	for name, test := range map[string]struct {
		f Filter
		p Parameter
	}{
		"one value for many":  {Filter{Field: field("facts", "text"), Operator: In}, Parameter{Type: ParameterText}},
		"many values for one": {Filter{Field: field("facts", "text"), Operator: Equals}, Parameter{Type: ParameterText, Multiple: true}},
		"a date for a period": {Filter{Field: field("facts", "day"), Operator: InPeriod}, Parameter{Type: ParameterDate}},
		"a period for a date": {Filter{Field: field("facts", "day"), Operator: Equals}, Parameter{Type: ParameterPeriod}},
		"a period of a text":  {Filter{Field: field("facts", "text"), Operator: InPeriod}, Parameter{Type: ParameterPeriod}},
	} {
		test.f.Parameter, test.p.Name = "p", "p"
		d := Definition{Source: Source{Alias: "facts", Schema: "public", Table: "facts"}, Columns: []Column{{Field: field("facts", "id")}}, Filters: []Filter{test.f}, Parameters: []Parameter{test.p}}
		if _, err := Compile(c, d); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	for _, period := range []string{"", "last week", "2026-01-01"} {
		d := Definition{Source: Source{Alias: "facts", Schema: "public", Table: "facts"}, Columns: []Column{{Field: field("facts", "id")}}, Filters: []Filter{{Field: field("facts", "day"), Operator: InPeriod, Operands: []string{period}}}}
		if _, err := Compile(c, d); err == nil {
			t.Errorf("the period %q was accepted", period)
		}
	}
}
