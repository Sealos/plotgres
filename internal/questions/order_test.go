package questions

import (
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/query"
)

func TestOrderOfSQL(t *testing.T) {
	for sql, want := range map[string]Order{
		"SELECT 1":                               {},
		"SELECT day, n FROM t ORDER BY day DESC": {column: "day"},
		"SELECT day, n FROM t\nORDER BY Day desc nulls last, n\nLIMIT 12;\n":     {Limit: 12, column: "day"},
		`SELECT day AS "The ""day""" FROM t ORDER BY "The ""day""" DESC LIMIT 5`: {Limit: 5, column: `The "day"`},
		"SELECT day, n FROM t ORDER BY 1 DESC FETCH FIRST 3 ROWS ONLY":           {Limit: 3, position: 1},
		"SELECT day, n FROM t ORDER BY region, day DESC LIMIT 12":                {Limit: 12},
		"SELECT day, n FROM t ORDER BY day LIMIT 12":                             {Limit: 12},
		"SELECT day, n FROM t ORDER BY t.day DESC":                               {}, // It can be another column than that of the result.
		"SELECT day, n FROM t ORDER BY date_trunc('day', at) DESC LIMIT 2":       {Limit: 2},
		"SELECT day, n FROM t ORDER BY day DESC LIMIT 2 OFFSET 4":                {Limit: 2, maySkip: true},
		"SELECT day, n FROM t ORDER BY day DESC OFFSET 4 LIMIT 2":                {Limit: 2, maySkip: true},
		"SELECT * FROM (SELECT day FROM t ORDER BY day DESC LIMIT 12) x":         {},
		"SELECT day, rank() OVER (ORDER BY day DESC) FROM t":                     {unsorted: true},
		"SELECT day FROM t -- ORDER BY day DESC":                                 {unsorted: true},
		"SELECT day FROM t -- LIMIT 5":                                           {unsorted: true},
		"SELECT day FROM t ORDER BY day DESC -- not region":                      {column: "day"},
		"SELECT day FROM t ORDER BY day /* DESC */ DESC":                         {column: "day"},
		"SELECT day FROM t WHERE x = 'ORDER BY day DESC LIMIT 3'":                {unsorted: true},
		"SELECT day FROM t ORDER BY day DESC LIMIT {{n}}":                        {maySkip: true, column: "day"},
		"SELECT day FROM t ORDER BY day LIMIT {{n}}":                             {maySkip: true},
		"SELECT day FROM t ORDER BY day LIMIT 100 OFFSET 0":                      {Limit: 100},
		"SELECT day FROM t ORDER BY day LIMIT 100 -- the first hundred":          {Limit: 100},
		"SELECT day FROM t ORDER BY day LIMIT 50 + 50":                           {maySkip: true},
		"SELECT day FROM t ORDER BY day LIMIT ALL":                               {},
		"SELECT day FROM t ORDER BY day FETCH FIRST ROW ONLY":                    {Limit: 1},
		"SELECT day FROM t ORDER BY day FETCH NEXT 3 ROWS WITH TIES":             {maySkip: true},
		"SELECT day, n AS limit FROM t ORDER BY day DESC FOR SHARE":              {column: "day"},
		"SELECT day FROM t ORDER BY day DESC, (SELECT 1 LIMIT 1)":                {column: "day"},
		"SELECT day FROM t ORDER BY day + 1 DESC":                                {},
		"SELECT day FROM t LIMIT 5":                                              {Limit: 5, unsorted: true},
		"(SELECT day FROM t ORDER BY day) LIMIT 5":                               {Limit: 5}, // Its order is most often kept.
	} {
		if got := OrderOfSQL(sql); got != want {
			t.Errorf("%s: %+v, want %+v", sql, got, want)
		}
	}
}

func TestSortsRows(t *testing.T) {
	for sql, want := range map[string]bool{
		"SELECT * FROM t LIMIT 10":            false,
		"SELECT * FROM t ORDER BY a LIMIT 10": true,
		"SELECT customer_id, array_agg(id ORDER BY id) FROM t GROUP BY customer_id LIMIT 10":                false,
		"SELECT string_agg((a || b), ',' ORDER BY a), array_agg((a) ORDER BY a) FROM t GROUP BY c LIMIT 10": false,
		"SELECT a, sum(b) OVER (PARTITION BY c ORDER BY d) FROM t LIMIT 10":                                 false,
		"SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY a) FROM t GROUP BY b LIMIT 10":                  false,
		"WITH r AS (SELECT * FROM t ORDER BY a) SELECT * FROM r LIMIT 10":                                   true,
		"WITH r AS (SELECT * FROM t) SELECT * FROM r LIMIT 10":                                              false,
		"SELECT * FROM (SELECT * FROM t ORDER BY a) x LIMIT 10":                                             true,
		"SELECT * FROM ((SELECT * FROM t ORDER BY a)) x LIMIT 10":                                           true,
		"SELECT array_agg((SELECT 1) + a ORDER BY a), b FROM t GROUP BY b LIMIT 10":                         false,
		"SELECT array_agg((SELECT amount) ORDER BY id), b FROM t GROUP BY b LIMIT 10":                       false,
		"SELECT * FROM t, ((SELECT 1) UNION (SELECT 2) ORDER BY 1) x LIMIT 10":                              true,
		"SELECT * FROM ((SELECT 1) UNION (SELECT 2)) x LIMIT 10":                                            false,
		"WITH a AS (SELECT 1) (SELECT n FROM t) UNION ALL SELECT 2 LIMIT 5":                                 false,
		"WITH a AS (SELECT 1) (SELECT n FROM t ORDER BY n) UNION ALL SELECT 2 LIMIT 5":                      true,
		"SELECT * FROM (a JOIN (SELECT * FROM t ORDER BY a) x ON true) LIMIT 10":                            true,
		"SELECT * FROM (SELECT array_agg(a ORDER BY a) FROM t GROUP BY b) x LIMIT 10":                       false,
		"((SELECT 1) UNION (SELECT 2) ORDER BY 1) LIMIT 10":                                                 true,
		"(SELECT * FROM t ORDER BY a) LIMIT 10":                                                             true,
		"SELECT \"order\", o.order FROM t LIMIT 10":                                                         false,
	} {
		if got := !OrderOfSQL(sql).unsorted; got != want {
			t.Errorf("%s: %t", sql, got)
		}
	}
}

func TestSingleRow(t *testing.T) {
	const certain, likely, no = "certain", "likely", "no"
	for sql, want := range map[string]string{
		"SELECT count(*) FROM t LIMIT 1": certain,
		"select Sum(a), max(b) AS b, min(c) d, avg(e) \"The e\" from t where c in (select d from u group by d) limit 1;": certain,
		"SELECT count(*) FILTER (WHERE a > 1) AS n, count(DISTINCT (a, b)) FROM t LIMIT 1":                               certain,
		"SELECT count(*) AS limit FROM t HAVING count(*) > 1 LIMIT 1":                                                    certain,
		"SELECT bool_and(a) LIMIT 1": certain,

		// These most likely have one row, which is not certain.
		"SELECT coalesce(sum(a), 0) FROM t LIMIT 1":                                  likely,
		"SELECT round(avg(a)::numeric(10, 2), 2) FROM t LIMIT 1":                     likely,
		"SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY a) FROM t LIMIT 1":       likely,
		"SELECT string_agg(a, ',') FROM t LIMIT 1":                                   likely,
		"SELECT max(a, b) FROM t LIMIT 1":                                            likely,
		"SELECT sum(1, 2) FROM t LIMIT 1":                                            likely,
		"SELECT count() FROM t LIMIT 1":                                              likely,
		"SELECT public.count(a) FROM t LIMIT 1":                                      likely,
		"SELECT 1 + count(*) FROM t LIMIT 1":                                         likely,
		"SELECT count(*) + generate_series(1, 3) FROM t LIMIT 3":                     likely,
		"SELECT count(*) IS DISTINCT FROM 0 LIMIT 1":                                 likely,
		"SELECT count(*) AS limit, generate_series(1,3) FROM t LIMIT 3":              likely,
		"SELECT count(*) AS group FROM t LIMIT 1":                                    likely,
		"SELECT unnest(array_agg(a)) FROM t LIMIT 1":                                 likely,
		"SELECT count(*) FROM t ORDER BY generate_series(1, 5) LIMIT 1":              likely,
		"SELECT count(*) FROM t WINDOW w AS (ORDER BY generate_series(1,3)) LIMIT 1": likely,
		"SELECT count(*) FROM t UNION ALL SELECT 2 LIMIT 1":                          likely,
		"WITH r AS (SELECT a FROM t GROUP BY a) SELECT count(*) FROM r LIMIT 1":      likely,

		"SELECT ((SELECT 10) + generate_series(1,3)) LIMIT 3":               likely,
		"WITH a AS (SELECT 1) (SELECT n FROM t) UNION ALL SELECT 2 LIMIT 5": no,
		"WITH t AS (SELECT 1 AS n) TABLE t UNION ALL SELECT 2 LIMIT 1":      no,
		"SELECT amount AS distinct FROM orders LIMIT 1":                     no,
		"SELECT count(*) FROM orders AS within GROUP BY day LIMIT 1":        no,
		"SELECT 1 LIMIT 1": likely,
		"SELECT (SELECT count(*) FROM t) AS a, 1 AS b LIMIT 1":                                                  likely,
		"SELECT (SELECT count(*) FROM orders) AS orders, (SELECT count(*) FROM customers) AS customers LIMIT 1": likely,
		"SELECT 1 UNION SELECT 2 LIMIT 1":                                                                       no,
		"SELECT amount FROM t LIMIT 1":                                                                          no,
		"SELECT amount FROM t WHERE a = (SELECT max(a) FROM t) LIMIT 1":                                         no,
		"SELECT (SELECT max(a) FROM t) FROM u LIMIT 1":                                                          no,
		"SELECT a, count(*) FROM t GROUP BY a LIMIT 1":                                                          no,
		"SELECT count(*) OVER () FROM t LIMIT 1":                                                                no,
		"SELECT count(*) FILTER (WHERE a) OVER () FROM t LIMIT 1":                                               no,
		"SELECT generate_series(1, 5) LIMIT 1":                                                                  likely,
		"SELECT \"count\"(a) FROM t LIMIT 1":                                                                    no,
		"SELECT count FROM t LIMIT 1":                                                                           no,
		"(SELECT count(*) FROM t) LIMIT 1":                                                                      no,
		"VALUES (1), (2) LIMIT 1":                                                                               no,
		"TABLE t LIMIT 1":                                                                                       no,
		"":                                                                                                      no,
	} {
		o := OrderOfSQL(sql)
		o.Limit = 1
		got := o.Complete(query.Summary{Rows: 1})
		// Alerts look at Limited, which does not depend on what the text seems to mean.
		if !got.Limited || got.SingleRow != (want == certain) {
			t.Errorf("%s: %+v", sql, got)
		}
		// The order in it is that of a row that is not certain to be alone.
		if sorts := strings.Contains(sql, "ORDER BY generate_series(1, 5)"); got.Unsorted != (want == no) && !sorts {
			t.Errorf("%s: unsorted %t", sql, got.Unsorted)
		}
	}
	// An offset leaves out a row also if there is only one.
	if got := OrderOfSQL("SELECT count(*) FROM t OFFSET 1").Complete(query.Summary{}); !got.Limited || got.SingleRow {
		t.Errorf("with an offset: %+v", got)
	}
}

// A question that reads another one gets its rows in the order of that one, if it has one there.
func TestOrderOfTheSource(t *testing.T) {
	id, count := builder.Column{Field: builder.Field{Alias: "q", Column: "id"}}, builder.Column{Aggregate: builder.Count}
	month := builder.Column{Field: builder.Field{Alias: "o", Column: "at"}, TimeBucket: builder.Month}
	table := builder.Definition{Source: builder.Source{Table: "o"}, Columns: []builder.Column{id}, RowLimit: 100}
	with := func(d builder.Definition, change func(*builder.Definition)) builder.Definition {
		change(&d)
		return d
	}
	reading := func(d builder.Definition) builder.Source {
		return builder.Source{QuestionID: "a", Nested: &builder.Nested{Definition: d}}
	}
	sorted := with(table, func(d *builder.Definition) { d.Sorts = []builder.Sort{{Column: 0}} })
	for name, test := range map[string]struct {
		source builder.Source
		want   bool
	}{
		"a table":                     {table.Source, true},
		"an unsorted question":        {reading(table), true},
		"a sorted question":           {reading(sorted), false},
		"a sorted one without limit":  {reading(with(sorted, func(d *builder.Definition) { d.RowLimit = 0 })), true},
		"one that reads a sorted one": {reading(with(table, func(d *builder.Definition) { d.Source = reading(sorted) })), false},
		"a summary of a sorted one": {reading(with(table, func(d *builder.Definition) {
			d.Source, d.Columns = reading(sorted), []builder.Column{id, count}
		})), true},
		"months without gaps": {reading(with(table, func(d *builder.Definition) {
			d.Columns, d.FillPeriods = []builder.Column{month, count}, true
		})), false},
		"cohorts":                 {reading(builder.Definition{Cohort: &builder.Cohort{}}), false},
		"one that nobody may see": {builder.Source{QuestionID: "a"}, false},
	} {
		list := builder.Definition{Source: test.source, Columns: []builder.Column{id}, RowLimit: 10}
		if got := OrderOfDefinition(list).unsorted; got != test.want {
			t.Errorf("%s: %t", name, got)
		}
		groups := builder.Definition{Source: test.source, Columns: []builder.Column{id, count}, RowLimit: 10, Behind: &builder.Behind{Limit: 10}}
		if !OrderOfDefinition(groups).unsorted {
			t.Errorf("%s: groups are sorted", name)
		}
		if got := OrderOfRowsBehind(groups).unsorted; got != test.want {
			t.Errorf("the rows behind groups of %s: %t", name, got)
		}
		groups.Columns = []builder.Column{month, count}
		if OrderOfRowsBehind(groups).unsorted {
			t.Errorf("the rows behind months of %s are unsorted", name)
		}
		// PostgreSQL does not sort by these, see lister in the builder.
		inJSON, repeated := month, groups
		inJSON.JSONPath = []string{"at"}
		repeated.Joins = []builder.Join{{Alias: "o", RightColumns: []string{"at"}}}
		groups.Columns = []builder.Column{inJSON, count}
		for _, d := range []builder.Definition{groups, repeated} {
			if got := OrderOfRowsBehind(d).unsorted; got != test.want {
				t.Errorf("the rows behind months that are not in the list, of %s: %t", name, got)
			}
		}
	}
}

func TestOrderOfDefinition(t *testing.T) {
	month := builder.Column{Field: builder.Field{Alias: "o", Column: "at"}, TimeBucket: builder.Month}
	d := builder.Definition{Columns: []builder.Column{{Aggregate: builder.Count}, month}, Sorts: []builder.Sort{{Column: 1, Descending: true}, {Column: 0}}, RowLimit: 10}
	columns := []query.Column{{Name: "count"}, {Name: "at_month"}}
	o := OrderOfDefinition(d)
	o.Mark(columns)
	if columns[0].NewestFirst || !columns[1].NewestFirst {
		t.Errorf("sorted by %+v", columns)
	}
	for rows, want := range map[int64]bool{9: false, 10: true} {
		if got := o.Complete(query.Summary{Rows: rows}).Limited; got != want {
			t.Errorf("%d rows: %t", rows, got)
		}
	}
	complete := func(d builder.Definition, s query.Summary) bool { return OrderOfDefinition(d).Complete(s).Unsorted }
	unsorted, filled, single := d, d, d
	unsorted.Sorts, filled.Sorts, filled.FillPeriods = nil, nil, true
	withoutMonth := filled // The setting stays when the column goes.
	withoutMonth.Columns = []builder.Column{{Aggregate: builder.Count}, {Field: month.Field}}
	single.Sorts, single.Columns, single.RowLimit = nil, []builder.Column{{Aggregate: builder.Count}}, 1
	for name, test := range map[string]struct {
		definition builder.Definition
		summary    query.Summary
		want       bool
	}{
		"sorted":                         {d, query.Summary{Rows: 10}, false},
		"unsorted":                       {unsorted, query.Summary{Rows: 10}, true},
		"unsorted, with all rows":        {unsorted, query.Summary{Rows: 9}, false},
		"unsorted, cut by Plotgres":      {unsorted, query.Summary{Rows: 9, Truncation: query.TruncatedRows}, true},
		"by period, with a row for each": {filled, query.Summary{Rows: 10}, false},
		"periods without a period":       {withoutMonth, query.Summary{Rows: 10}, true},
		"a number alone":                 {single, query.Summary{Rows: 1}, false},
	} {
		if got := complete(test.definition, test.summary); got != test.want {
			t.Errorf("%s: %t", name, got)
		}
	}
	if got := OrderOfDefinition(single).Complete(query.Summary{Rows: 1}); got.Limited {
		t.Error("alerts cannot decide on a number that is alone for certain")
	}
	d.Sorts = slices.Insert(d.Sorts, 0, builder.Sort{Column: 0, Descending: true})
	columns[1].NewestFirst = false
	OrderOfDefinition(d).Mark(columns)
	if columns[1].NewestFirst {
		t.Error("sorted by something else first")
	}
	twice := []query.Column{{Name: "day"}, {Name: "day"}}
	OrderOfSQL("SELECT 1 ORDER BY day DESC").Mark(twice)
	if twice[0].NewestFirst || twice[1].NewestFirst {
		t.Error("nobody knows which of two columns is meant")
	}
}
