package questions

import (
	"slices"
	"testing"

	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/query"
)

func TestOrderOfSQL(t *testing.T) {
	for sql, want := range map[string]Order{
		"SELECT 1":                               {unsorted: true},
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
		"SELECT day, rank() OVER (ORDER BY day DESC) FROM t":                     {},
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
	unsorted, filled := d, d
	unsorted.Sorts, filled.Sorts, filled.FillPeriods = nil, nil, true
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
	} {
		if got := complete(test.definition, test.summary); got != test.want {
			t.Errorf("%s: %t", name, got)
		}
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
