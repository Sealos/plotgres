package builder

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/catalog"
)

func equal(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got %#v\nwant %#v", what, got, want)
	}
}

// shop is a small catalog: customers have orders, orders have items.
func shop() *catalog.Catalog {
	types := map[string]uint32{}
	c := &catalog.Catalog{Types: map[uint32]catalog.Type{}}
	add := func(name string, t catalog.Type) {
		types[name] = uint32(len(types) + 1)
		c.Types[types[name]] = t
	}
	add("integer", catalog.Type{Category: catalog.CategoryNumber})
	add("numeric(10,2)", catalog.Type{Category: catalog.CategoryNumber})
	add("text", catalog.Type{Category: catalog.CategoryText})
	add("date", catalog.Type{Category: catalog.CategoryDate})
	add("timestamp with time zone", catalog.Type{Category: catalog.CategoryTimestamp})
	add("timestamp without time zone", catalog.Type{Category: catalog.CategoryTimestamp})
	add("boolean", catalog.Type{Category: catalog.CategoryBoolean})
	add("uuid", catalog.Type{Category: catalog.CategoryUUID})
	add("json", catalog.Type{Category: catalog.CategoryJSON})
	add("jsonb", catalog.Type{Category: catalog.CategoryJSONB})
	add("point", catalog.Type{Category: catalog.CategoryOther})
	add("text[]", catalog.Type{Category: catalog.CategoryArray, Element: catalog.CategoryText, ElementType: "text"})
	add("daterange", catalog.Type{Category: catalog.CategoryRange, Element: catalog.CategoryDate})
	add("int4range", catalog.Type{Category: catalog.CategoryRange, Element: catalog.CategoryNumber})
	add("shop.state", catalog.Type{Category: catalog.CategoryEnum, Values: []string{"new", "paid"}})
	add("cidr", catalog.Type{Category: catalog.CategoryNetwork})
	add("name", catalog.Type{Category: catalog.CategoryText})
	add("interval", catalog.Type{Category: catalog.CategoryInterval})

	table := func(name string, key []string, columns ...string) catalog.Table {
		result := catalog.Table{Name: name, PrimaryKey: key}
		for _, column := range columns {
			name, typeName, _ := strings.Cut(column, " ")
			typeName, nullable := strings.CutSuffix(typeName, "?")
			if types[typeName] == 0 {
				panic(typeName)
			}
			result.Columns = append(result.Columns, catalog.Column{
				Name: name, Type: typeName, TypeOID: types[typeName], Nullable: nullable, Position: int16(len(result.Columns) + 1),
			})
		}
		return result
	}
	key := func(name, column, target string) catalog.ForeignKey {
		return catalog.ForeignKey{Name: name, Columns: []string{column},
			References: catalog.Reference{Schema: "shop", Table: target, Columns: []string{"id"}}}
	}
	customers := table("customers", []string{"id"}, "id integer", "name text", "country text?", "credit numeric(10,2)",
		"referred_by integer?", "profile jsonb?")
	customers.ForeignKeys = []catalog.ForeignKey{key("customers_referred_by_fkey", "referred_by", "customers")}
	orders := table("orders", []string{"id"}, "id integer", "customer_id integer", "total numeric(10,2)", "state shop.state",
		"created_at timestamp with time zone", "shipped_at timestamp without time zone?", "due date?", "tags text[]?",
		"valid daterange?", "seats int4range?", "raw json?", "spot point?", "token uuid?", "gift boolean?", "took interval?",
		"net cidr?", "tag name?")
	orders.ForeignKeys = []catalog.ForeignKey{key("orders_customer_id_fkey", "customer_id", "customers")}
	items := table("items", []string{"order_id", "line"}, "order_id integer", "line integer", "quantity integer", "price numeric(10,2)")
	items.ForeignKeys = []catalog.ForeignKey{key("items_order_id_fkey", "order_id", "orders")}
	events := table("events", []string{"id"}, "id integer", "at timestamp with time zone")
	events.HasChildren = true
	events.ForeignKeys = []catalog.ForeignKey{}
	visits := table("visits", nil, "event_id integer")
	visits.ForeignKeys = []catalog.ForeignKey{key("visits_event_id_fkey", "event_id", "events")}
	c.Schemas = []catalog.Schema{{Name: "shop", Tables: []catalog.Table{customers, events, items, orders, visits}}}
	return c
}

func field(alias, column string, path ...string) Field {
	f := Field{Alias: alias, Column: column, JSONPath: path}
	if len(path) > 0 {
		f.JSONType = JSONText
	}
	return f
}

var (
	orders       = Source{Alias: "orders", Schema: "shop", Table: "orders"}
	withCustomer = Join{JoinInner, "orders", "customers", "shop", "customers", []string{"customer_id"}, []string{"id"}, ""}
	withItems    = Join{JoinLeft, "orders", "items", "shop", "items", []string{"id"}, []string{"order_id"}, ""}
)

func mustCompile(t *testing.T, c *catalog.Catalog, d Definition) *Query {
	t.Helper()
	query, err := Compile(c, d)
	if err != nil {
		t.Fatalf("Compile(%+v): %v", d, err)
	}
	return query
}

func TestReadableSQL(t *testing.T) {
	t.Parallel()
	d := Definition{
		Source: Source{Alias: "o", Schema: "shop", Table: "orders"},
		Joins:  []Join{{JoinInner, "o", "c", "shop", "customers", []string{"customer_id"}, []string{"id"}, ""}},
		Columns: []Column{
			{Field: field("o", "created_at"), TimeBucket: Month, Label: "month"},
			{Field: field("c", "country")},
			{Field: field("o", "total"), Aggregate: Sum, Label: "Revenue"},
			{Field: field("o", "total"), Aggregate: Sum, WindowFunction: RunningTotal},
			{Aggregate: Count, WindowFunction: Change, Label: "more_orders"},
			{Field: field("o", "total"), Aggregate: Sum, WindowFunction: PercentOfTotal, Label: "share"},
		},
		Filters: []Filter{
			{Field: field("o", "state"), Operator: In, Operands: []string{"new", "paid"}},
			{Field: field("o", "created_at"), Operator: LessOrEqual, Operands: []string{"2026-01-31"}},
			{Field: field("o", "created_at"), Operator: GreaterOrEqual, Parameter: "from"},
			{Field: field("c", "name"), Operator: Contains, Operands: []string{`50%_\ O'Neil`}},
			{Field: field("c", "name"), Operator: Contains, Parameter: "search"},
		},
		Sorts:      []Sort{{Column: 0}, {Column: 2, Descending: true}, {Column: 1, Descending: true}},
		RowLimit:   100,
		Parameters: []Parameter{{Name: "from", Type: ParameterDate}, {Name: "search", Type: ParameterText}},
	}
	query := mustCompile(t, shop(), d)
	equal(t, "columns", query.Columns,
		[]string{"month", "country", "Revenue", "sum_total_running_total", "more_orders", "share"})
	equal(t, "warnings", len(query.Warnings), 0)

	const head = `SELECT
  date_trunc('month', o.created_at) AS month,
  c.country,
  sum(o.total) AS "Revenue",
  sum(sum(o.total)) OVER (PARTITION BY c.country ORDER BY date_trunc('month', o.created_at)) AS sum_total_running_total,
  CASE WHEN date_trunc('month', lag(date_trunc('month', o.created_at)) OVER (PARTITION BY c.country ORDER BY date_trunc('month', o.created_at))::timestamp + interval '1 month')::timestamptz = date_trunc('month', o.created_at) THEN count(*) - lag(count(*)) OVER (PARTITION BY c.country ORDER BY date_trunc('month', o.created_at)) END AS more_orders,
  100.0 * sum(o.total) / NULLIF(sum(sum(o.total)) OVER (), 0) AS share
FROM shop.orders AS o
JOIN shop.customers AS c ON o.customer_id = c.id
`
	const tail = `
GROUP BY 1, 2
ORDER BY month, "Revenue" DESC, country DESC NULLS LAST
LIMIT 100`
	equal(t, "SQL question", query.SQL(), head+`WHERE o.state IN ('new', 'paid')
  AND o.created_at < '2026-02-01'
  AND o.created_at >= {{from}}::date
  AND c.name ILIKE E'%50\\%\\_\\\\ O''Neil%'
  AND c.name ILIKE '%' || replace(replace(replace({{search}}, '!', '!!'), '%', '!%'), '_', '!_') || '%' ESCAPE '!'`+tail)

	statement, err := query.Bind(map[string]string{"from": "2026-01-01"})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "bound SQL", statement.SQL, head+`WHERE o.state IN ($1, $2)
  AND o.created_at < $3
  AND o.created_at >= $4::date
  AND c.name ILIKE $5`+tail)
	equal(t, "values", statement.Values, []string{"new", "paid", "2026-02-01", "2026-01-01", `%50\%\_\\ O'Neil%`})

	// Everything a map could put in another order.
	for range 20 {
		again := mustCompile(t, shop(), d)
		equal(t, "repeated", again.SQL(), query.SQL())
	}
}

// The web app names the columns itself while somebody changes them, and is tested with the
// same cases.
func TestColumnNames(t *testing.T) {
	t.Parallel()
	content, err := os.ReadFile("../../web/src/builder/column-names.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name    string
		Columns []Column
		Names   []string
	}
	if err := json.Unmarshal(content, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("%d cases, %v", len(cases), err)
	}
	formulas := []Formula{{"total", []FormulaOperand{value("orders", "id", ""), constant("2", Times)}}}
	for _, test := range cases {
		query := mustCompile(t, shop(), Definition{Source: orders, Joins: []Join{withCustomer}, Formulas: formulas, Columns: test.Columns})
		equal(t, test.Name, query.Columns, test.Names)
		var names []string
		for _, heading := range Headings(Definition{Columns: test.Columns}) {
			names = append(names, heading.Name)
		}
		equal(t, test.Name+", as headings", names, test.Names)
	}
}

func TestHeadings(t *testing.T) {
	t.Parallel()
	total, placed := field("orders", "total"), field("orders", "ordered_at")
	want := []Heading{
		{"ordered_at_month", "Month of ordered at", Month}, {"Day", "", Day}, {"count", "Number of rows", ""}, {"sum_total", "Sum of total", ""},
		{"sum_total_2", "Sum of total (2)", ""}, {"average_total", "Average of total", ""}, {"id", "", ""}, {"count_running_total", "Number of rows, running total", ""},
		{"sum_unit_price", "Sum of raw › unit price", ""}, {"count_change_percent", "Number of rows, change since the period before in percent", ""},
		{"count_percent_of_period", "Number of rows, percent of the period", ""}, {"count_rank", "Number of rows, rank from the largest", ""}, {"tags", "", ""},
	}
	price := field("orders", "raw", "unit_price")
	price.JSONType = JSONNumber
	equal(t, "headings", Headings(Definition{Columns: []Column{
		{Field: placed, TimeBucket: Month}, {Field: placed, TimeBucket: Day, Label: "Day"}, {Aggregate: Count}, {Field: total, Aggregate: Sum},
		{Field: field("customers", "total"), Aggregate: Sum}, {Field: total, Aggregate: Average}, {Field: field("orders", "id")},
		{Aggregate: Count, WindowFunction: RunningTotal}, {Field: price, Aggregate: Sum},
		{Aggregate: Count, WindowFunction: ChangePercent}, {Aggregate: Count, WindowFunction: PercentOfPeriod}, {Aggregate: Count, WindowFunction: Rank},
		{Field: field("orders", "tags"), EachElement: true},
	}}), want)
}

// Where a value is in a document is nothing for people outside.
func TestHeadingsForVisitors(t *testing.T) {
	t.Parallel()
	price := field("orders", "metadata", "billing", "unit_price")
	price.JSONType = JSONNumber
	d := Definition{Columns: []Column{{Field: price, Aggregate: Sum}}}
	equal(t, "headings", HeadingsForVisitors(d), []Heading{{"sum_unit_price", "Sum of unit price", ""}})
	equal(t, "headings of others", Headings(d), []Heading{{"sum_unit_price", "Sum of metadata › billing › unit price", ""}})
}

func TestSmallSQL(t *testing.T) {
	t.Parallel()
	number := field("orders", "raw", "price")
	number.JSONType = JSONNumber
	time := field("orders", "raw", "at")
	time.JSONType = JSONTimestamp
	for name, test := range map[string]struct {
		d    Definition
		want string
	}{
		"plain": {
			Definition{Columns: []Column{{Field: field("orders", "id")}, {Field: field("orders", "total"), Label: "amount"}}},
			"SELECT\n  id,\n  total AS amount\nFROM shop.orders",
		},
		"alias is not needed for one table": {
			Definition{Source: Source{Alias: "o", Schema: "shop", Table: "orders"}, Columns: []Column{{Field: field("o", "id")}}},
			"SELECT\n  id\nFROM shop.orders",
		},
		"count without groups": {
			Definition{Columns: []Column{{Aggregate: Count}}},
			"SELECT\n  count(*) AS count\nFROM shop.orders",
		},
		"self-join and equal names": {
			Definition{
				Source: Source{Alias: "customers", Schema: "shop", Table: "customers"},
				Joins: []Join{{JoinLeft, "customers", "Referrer", "shop", "customers",
					[]string{"referred_by"}, []string{"id"}, ""}},
				Columns: []Column{{Field: field("customers", "name")}, {Field: field("Referrer", "name")}},
			},
			"SELECT\n  customers.name,\n  \"Referrer\".name AS name_2\nFROM shop.customers\n" +
				"LEFT JOIN shop.customers AS \"Referrer\" ON customers.referred_by = \"Referrer\".id",
		},
		"json": {
			Definition{Columns: []Column{
				{Field: number}, {Field: time, TimeBucket: Hour}, {Field: field("orders", "raw", "it's", "b")},
				{Field: field("orders", "raw", "lines", "0", "sku")},
			}},
			"SELECT\n  (raw ->> 'price')::numeric AS price,\n  date_trunc('hour', (raw ->> 'at')::timestamptz) AS at_hour,\n" +
				"  raw -> 'it''s' ->> 'b' AS b,\n  raw #>> ARRAY['lines', '0', 'sku'] AS sku\nFROM shop.orders",
		},
		"date bucket": {
			Definition{Columns: []Column{{Field: field("orders", "due"), TimeBucket: Week}, {Aggregate: Count}}},
			"SELECT\n  date_trunc('week', due::timestamp)::date AS due_week,\n  count(*) AS count\nFROM shop.orders\nGROUP BY 1",
		},
		"empty values": {
			Definition{Columns: []Column{{Field: field("orders", "id")}}, Filters: []Filter{
				{Field: field("orders", "token"), Operator: NotEquals, Operands: []string{"00000000-0000-0000-0000-000000000001"}},
				{Field: field("orders", "total"), Operator: NotIn, Operands: []string{"1", "2.5"}},
				{Field: field("orders", "tags"), Operator: NotIncludes, Operands: []string{"a"}},
				{Field: field("orders", "valid"), Operator: Includes, Operands: []string{"2026-01-31"}},
				{Field: field("orders", "due"), Operator: IsEmpty},
			}},
			"SELECT\n  id\nFROM shop.orders\nWHERE token IS DISTINCT FROM '00000000-0000-0000-0000-000000000001'\n" +
				"  AND (total NOT IN (1, 2.5) OR total IS NULL)\n  AND ('a' = ANY (tags)) IS NOT TRUE\n" +
				"  AND valid @> '2026-01-31'::date\n  AND due IS NULL",
		},
	} {
		if test.d.Source.Alias == "" {
			test.d.Source = orders
		}
		equal(t, name, mustCompile(t, shop(), test.d).SQL(), test.want)
	}
}

// TestNewestFirst has NULLS LAST only where a time can be empty: PostgreSQL cannot read
// the latest rows from an ordinary index with it.
func TestNewestFirst(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		change func(*catalog.Table)
		last   bool
	}{
		"table":                  {func(*catalog.Table) {}, false},
		"table with children":    {func(o *catalog.Table) { o.HasChildren = true }, true},
		"foreign table":          {func(o *catalog.Table) { o.Kind = catalog.KindForeignTable }, true},
		"partitioned with a key": {func(o *catalog.Table) { o.Kind = catalog.KindPartitionedTable }, false},
		"partitioned, only unique": {func(o *catalog.Table) {
			o.Kind, o.PrimaryKey, o.Unique = catalog.KindPartitionedTable, nil, [][]string{{"id"}}
		}, false},
		"partitioned without key": {func(o *catalog.Table) { o.Kind, o.PrimaryKey = catalog.KindPartitionedTable, nil }, true},
	} {
		c := shop()
		tables := c.Schemas[0].Tables
		test.change(&tables[slices.IndexFunc(tables, func(t catalog.Table) bool { return t.Name == "orders" })])
		sql := mustCompile(t, c, Definition{
			Source: orders, Columns: []Column{{Field: field("orders", "created_at")}}, Sorts: []Sort{{Descending: true}},
		}).SQL()
		equal(t, name, strings.HasSuffix(sql, "DESC NULLS LAST"), test.last)
	}
}

func TestInvalidDefinitions(t *testing.T) {
	t.Parallel()
	id := Column{Field: field("orders", "id")}
	columns := func(columns ...Column) func(*Definition) {
		return func(d *Definition) { d.Columns = columns }
	}
	filter := func(column string, operator Operator, operands ...string) func(*Definition) {
		return func(d *Definition) {
			d.Filters = []Filter{{Field: field("orders", column), Operator: operator, Operands: operands}}
		}
	}
	parameter := func(column string, operator Operator, name string) func(*Definition) {
		return func(d *Definition) {
			d.Filters = []Filter{{Field: field("orders", column), Operator: operator, Parameter: name}}
			d.Parameters = []Parameter{{Name: "text", Type: ParameterText}, {Name: "day", Type: ParameterDate}, {Name: "at", Type: ParameterTimestamp}}
		}
	}
	join := func(change func(*Join)) func(*Definition) {
		return func(d *Definition) {
			j := withCustomer
			change(&j)
			d.Joins = []Join{j}
		}
	}
	for name, test := range map[string]struct {
		change func(*Definition)
		parts  string
	}{
		"no columns":              {columns(), "columns"},
		"too many columns":        {columns(slices.Repeat([]Column{id}, 51)...), "columns"},
		"unknown table":           {func(d *Definition) { d.Source.Table = "nothing" }, "source.table"},
		"system schema":           {func(d *Definition) { d.Source.Schema = "pg_catalog" }, "source.schema"},
		"information schema":      {func(d *Definition) { d.Source.Schema = "information_schema" }, "source.schema"},
		"metadata schema":         {join(func(j *Join) { j.Schema = "plotgres" }), "joins[0].schema"},
		"no source alias":         {func(d *Definition) { d.Source.Alias = "" }, "source.alias columns[0].alias"},
		"unknown column":          {columns(Column{Field: field("orders", "nothing")}), "columns[0].column"},
		"unknown alias":           {columns(id, Column{Field: field("o", "id")}), "columns[1].alias"},
		"equal labels":            {columns(Column{Field: id.Field, Label: "a"}, Column{Field: id.Field, Label: "a"}), "columns[1].label"},
		"long label":              {columns(Column{Field: id.Field, Label: strings.Repeat("é", 32)}), "columns[0].label"},
		"null in label":           {columns(Column{Field: id.Field, Label: "a\x00"}), "columns[0].label"},
		"sum of text":             {columns(Column{Field: field("orders", "state"), Aggregate: Sum}), "columns[0].aggregate"},
		"unknown aggregate":       {columns(Column{Field: id.Field, Aggregate: "sum)--"}), "columns[0].aggregate"},
		"sum of nothing":          {columns(Column{Aggregate: Sum}), "columns[0].column"},
		"bucket of a number":      {columns(Column{Field: id.Field, TimeBucket: Day}), "columns[0].time_bucket"},
		"hour of a date":          {columns(Column{Field: field("orders", "due"), TimeBucket: Hour}), "columns[0].time_bucket"},
		"bucket and aggregate":    {columns(Column{Field: field("orders", "due"), TimeBucket: Day, Aggregate: Count}), "columns[0].time_bucket"},
		"group by json":           {columns(Column{Field: field("orders", "raw")}, Column{Aggregate: Count}), "columns[0].column"},
		"distinct points":         {columns(Column{Field: field("orders", "spot"), Aggregate: CountDistinct}), "columns[0].aggregate"},
		"window without bucket":   {columns(id, Column{Aggregate: Count, WindowFunction: RunningTotal}), "columns[1].window_function"},
		"window without group":    {columns(Column{Field: id.Field, WindowFunction: Change}), "columns[0].window_function"},
		"running average":         {columns(Column{Field: id.Field, Aggregate: Average, WindowFunction: RunningTotal}), "columns[0].window_function"},
		"percent of time":         {columns(Column{Field: field("orders", "took"), Aggregate: Sum, WindowFunction: PercentOfTotal}), "columns[0].window_function"},
		"path into text":          {columns(Column{Field: field("orders", "state", "a")}), "columns[0].json_path"},
		"path without type":       {columns(Column{Field: Field{Alias: "orders", Column: "raw", JSONPath: []string{"a"}}}), "columns[0].json_type"},
		"type without path":       {columns(Column{Field: Field{Alias: "orders", Column: "raw", JSONType: JSONText}}), "columns[0].json_path"},
		"null in path":            {columns(Column{Field: field("orders", "raw", "a", "\x00")}), "columns[0].json_path[1]"},
		"two problems":            {columns(Column{Field: field("orders", "a")}, Column{Field: field("orders", "b")}), "columns[0].column columns[1].column"},
		"unconnected join":        {join(func(j *Join) { j.LeftAlias = "customers" }), "joins[0].left_alias"},
		"join type":               {join(func(j *Join) { j.Type = "cross" }), "joins[0].type"},
		"join alias":              {join(func(j *Join) { j.Alias = "orders" }), "joins[0].alias"},
		"join without columns":    {join(func(j *Join) { j.LeftColumns = nil }), "joins[0].left_columns"},
		"join with uneven sides":  {join(func(j *Join) { j.RightColumns = []string{"id", "name"} }), "joins[0].right_columns"},
		"join of other types":     {join(func(j *Join) { j.RightColumns = []string{"name"} }), "joins[0].right_columns[0]"},
		"join on json":            {join(func(j *Join) { j.LeftColumns = []string{"raw"} }), "joins[0].right_columns[0]"},
		"join on a missing one":   {join(func(j *Join) { j.LeftColumns = []string{"x"} }), "joins[0].left_columns[0]"},
		"too many joins":          {func(d *Definition) { d.Joins = make([]Join, 11) }, "joins"},
		"too many filters":        {func(d *Definition) { d.Filters = make([]Filter, 51) }, "filters"},
		"operator":                {filter("id", Contains, "1"), "filters[0].operator"},
		"unknown operator":        {filter("id", "= 1 OR", "1"), "filters[0].operator"},
		"json operator":           {filter("raw", Equals, "{}"), "filters[0].operator"},
		"empty list":              {filter("id", In), "filters[0].operands"},
		"one of two":              {filter("id", Between, "1"), "filters[0].operands"},
		"operand of is empty":     {filter("id", IsEmpty, "1"), "filters[0].operands"},
		"too many operands":       {filter("id", In, slices.Repeat([]string{"1"}, 1001)...), "filters[0].operands"},
		"text as number":          {filter("id", In, "1", "2 OR true"), "filters[0].operands[1]"},
		"not a number":            {filter("total", Equals, "NaN"), "filters[0].operands[0]"},
		"boolean":                 {filter("gift", Equals, "yes"), "filters[0].operands[0]"},
		"no such day":             {filter("due", Equals, "2026-02-30"), "filters[0].operands[0]"},
		"time on a date":          {filter("due", Equals, "2026-02-03T10:00"), "filters[0].operands[0]"},
		"relative time":           {filter("created_at", Less, "now"), "filters[0].operands[0]"},
		"offset without zone":     {filter("shipped_at", Less, "2026-02-03T10:00Z"), "filters[0].operands[0]"},
		"enum":                    {filter("state", Equals, "old"), "filters[0].operands[0]"},
		"uuid":                    {filter("token", Equals, "1"), "filters[0].operands[0]"},
		"null in text":            {filter("tags", Includes, "\x00"), "filters[0].operands[0]"},
		"invalid text":            {filter("tags", Includes, "\xff"), "filters[0].operands[0]"},
		"half a seat":             {filter("seats", Includes, "1.5"), "filters[0].operands[0]"},
		"host in a network":       {filter("net", In, "10.0.0.0/8", "10.0.0.1/8"), "filters[0].operands[1]"},
		"long name":               {filter("tag", Equals, strings.Repeat("a", 64)), "filters[0].operands[0]"},
		"repeated unit":           {filter("took", Equals, "1 day 2 days"), "filters[0].operands[0]"},
		"unknown parameter":       {parameter("state", Equals, "nothing"), "filters[0].parameter"},
		"parameter for a list":    {parameter("state", In, "text"), "filters[0].parameter"},
		"parameter of other type": {parameter("id", Equals, "text"), "filters[0].parameter"},
		"time parameter on date":  {parameter("due", Equals, "at"), "filters[0].parameter"},
		"parameter name": {func(d *Definition) {
			d.Parameters = []Parameter{{Name: "a}}", Type: ParameterText}, {Name: "b", Type: ParameterText}, {Name: "b", Type: ParameterText}, {Name: "c", Type: "money"}}
		}, "parameters[0].name parameters[2].name parameters[3].type"},
		"too many joins in use": {func(d *Definition) {
			d.Joins = slices.Repeat([]Join{withCustomer}, 11)
			d.Columns = append(d.Columns, Column{Field: field("customers", "name")})
			d.Filters = []Filter{{Field: field("customers", "name"), Operator: IsEmpty}}
		}, "joins"},
		"too many parameters in use": {func(d *Definition) {
			d.Parameters = slices.Repeat([]Parameter{{Name: "p", Type: ParameterText}}, 51)
			d.Filters = []Filter{{Field: field("orders", "state"), Operator: Equals, Parameter: "p"}}
		}, "parameters"},
		"sort":            {func(d *Definition) { d.Sorts = []Sort{{Column: 1}, {Column: -1}} }, "sorts[0].column sorts[1].column"},
		"sort twice":      {func(d *Definition) { d.Sorts = []Sort{{Column: 0}, {Column: 0}} }, "sorts[1].column"},
		"too many sorts":  {func(d *Definition) { d.Sorts = make([]Sort, 51) }, "sorts"},
		"sort by a point": {func(d *Definition) { d.Columns[0] = Column{Field: field("orders", "spot")}; d.Sorts = []Sort{{}} }, "sorts[0].column"},
		"row limit":       {func(d *Definition) { d.RowLimit = -1 }, "row_limit"},
	} {
		d := Definition{Source: orders, Columns: []Column{id}}
		test.change(&d)
		_, err := Compile(shop(), d)
		var problems Errors
		if !errors.As(err, &problems) {
			t.Errorf("%s: error = %v", name, err)
			continue
		}
		var parts []string
		for _, problem := range problems {
			parts = append(parts, problem.Part)
		}
		equal(t, name, strings.Join(parts, " "), test.parts)
	}
}

func TestInvalidParameterValues(t *testing.T) {
	t.Parallel()
	d := Definition{
		Source: orders, Columns: []Column{{Aggregate: Count}},
		Parameters: []Parameter{{Name: "number", Type: ParameterNumber}, {Name: "day", Type: ParameterDate}, {Name: "at", Type: ParameterTimestamp}, {Name: "token", Type: ParameterText}},
		Filters: []Filter{
			{Field: field("orders", "id"), Operator: Equals, Parameter: "number"},
			{Field: field("orders", "created_at"), Operator: Equals, Parameter: "day"},
			{Field: field("orders", "created_at"), Operator: Less, Parameter: "at"},
			{Field: field("orders", "token"), Operator: Equals, Parameter: "token"},
		},
	}
	query := mustCompile(t, shop(), d)
	for name, values := range map[string]map[string]string{
		"number": {"number": "1.5"}, "day": {"day": "2026-01-31T10:00"}, "at": {"at": "2026-01-31"},
		"token": {"token": "' OR true"}, "other": {"other": "1"},
	} {
		_, err := query.Bind(values)
		var problems Errors
		if !errors.As(err, &problems) || len(problems) != 1 || problems[0].Part != "parameters."+name {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	statement, err := query.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "all filters skipped", statement, Statement{SQL: "SELECT\n  count(*) AS count\nFROM shop.orders", Values: []string{}})
}

func TestWarnings(t *testing.T) {
	t.Parallel()
	sum := func(alias, column string) Column { return Column{Field: field(alias, column), Aggregate: Sum} }
	toEvents := Join{JoinInner, "orders", "events", "shop", "events", []string{"id"}, []string{"id"}, ""}
	itemsByKey := withItems
	itemsByKey.LeftColumns, itemsByKey.RightColumns = []string{"id", "id"}, []string{"order_id", "line"}
	for name, test := range map[string]struct {
		joins  []Join
		column Column
		by     string
	}{
		"one table":                    {nil, sum("orders", "total"), ""},
		"to one":                       {[]Join{withCustomer}, sum("orders", "total"), ""},
		"to one, summing that one":     {[]Join{withCustomer}, sum("customers", "credit"), "orders"},
		"to many":                      {[]Join{withItems}, sum("orders", "total"), "items"},
		"to many, summing the many":    {[]Join{withItems}, sum("items", "price"), ""},
		"to many by its whole key":     {[]Join{itemsByKey}, sum("orders", "total"), ""},
		"to many, counting rows":       {[]Join{withItems}, Column{Aggregate: Count}, "items"},
		"to many, largest":             {[]Join{withItems}, Column{Field: field("orders", "total"), Aggregate: Maximum}, ""},
		"to many, distinct":            {[]Join{withItems}, Column{Field: field("orders", "id"), Aggregate: CountDistinct}, ""},
		"to many, two steps away":      {[]Join{withCustomer, withItems}, sum("customers", "credit"), "orders"},
		"to many, through a table":     {[]Join{withItems, withCustomer}, sum("items", "price"), ""},
		"to a table with children":     {[]Join{toEvents}, sum("orders", "total"), "events"},
		"no aggregate, so no warnings": {[]Join{withItems}, Column{Field: field("orders", "total")}, ""},
	} {
		query := mustCompile(t, shop(), Definition{Source: orders, Joins: test.joins, Columns: []Column{test.column}})
		if test.by == "" {
			equal(t, name, len(query.Warnings), 0)
		} else if len(query.Warnings) != 1 || query.Warnings[0].Part != "columns[0]" ||
			!strings.Contains(query.Warnings[0].Message, "several rows of "+test.by) {
			t.Errorf("%s: warnings = %v", name, query.Warnings)
		}
	}
}

// Foreign tables have no keys, so names and types have to do.
func TestGuessJoins(t *testing.T) {
	t.Parallel()
	types := map[uint32]catalog.Type{23: {Category: catalog.CategoryNumber}, 20: {Category: catalog.CategoryNumber}, 25: {Category: catalog.CategoryText}, 2950: {Category: catalog.CategoryUUID}}
	column := func(name, typ string) catalog.Column {
		oid := map[string]uint32{"integer": 23, "bigint": 20, "text": 25, "uuid": 2950}[typ]
		return catalog.Column{Name: name, Type: typ, TypeOID: oid}
	}
	table := func(name string, kind catalog.Kind, key []string, columns ...catalog.Column) catalog.Table {
		return catalog.Table{Name: name, Kind: kind, PrimaryKey: key, Columns: columns}
	}
	c := &catalog.Catalog{Types: types, Schemas: []catalog.Schema{
		{Name: "public", Tables: []catalog.Table{
			table("customers", catalog.KindTable, []string{"id"}, column("id", "integer"), column("name", "text"), column("country_code", "text")),
			table("products", catalog.KindTable, []string{"sku"}, column("sku", "text"), column("name", "text")),
			table("notes", catalog.KindTable, []string{"id"}, column("id", "integer"), column("customer_id", "integer")),
			table("part", catalog.KindTable, []string{"id"}, column("id", "integer")),
			table("countries", catalog.KindTable, []string{"id"}, column("id", "integer")),
		}},
		{Name: "remote", Tables: []catalog.Table{
			table("tickets", catalog.KindForeignTable, nil, column("id", "bigint"), column("Customer_ID", "bigint"), column("name", "text")),
			table("stock", catalog.KindForeignTable, nil, column("sku", "text"), column("name", "text")),
			table("logins", catalog.KindForeignTable, nil, column("id", "uuid"), column("customer_id", "text")),
			table("replies", catalog.KindForeignTable, nil, column("ticket_id", "bigint"), column("name", "text")),
			table("guests", catalog.KindForeignTable, nil, column("party_id", "bigint"), column("country_id", "bigint")),
		}},
	}}
	guesses := func(schema, name string) (lines []string) {
		for _, s := range SuggestJoins(c, Definition{Source: Source{Alias: name, Schema: schema, Table: name}}) {
			equal(t, s.Join.Table+": marked as a guess", s.ForeignKey, "")
			equal(t, s.Join.Table+": can repeat", s.MultipliesRows, !slices.Contains([]string{"customers", "products", "countries"}, s.Join.Table))
			lines = append(lines, strings.Join(s.Join.LeftColumns, ",")+" = "+s.Join.Alias+"."+strings.Join(s.Join.RightColumns, ","))
		}
		return lines
	}
	equal(t, "by the name of the table", guesses("public", "customers"), []string{"id = tickets.Customer_ID"})
	equal(t, "by a key with the same name", guesses("public", "products"), []string{"sku = stock.sku"})
	equal(t, "between foreign tables too", guesses("remote", "tickets"), []string{"Customer_ID = customers.id", "id = replies.ticket_id"})
	equal(t, "by the singular, and party is not that of part", guesses("remote", "guests"), []string{"country_id = countries.id"})
	equal(t, "not between local tables, nor by other types", guesses("public", "notes"), []string(nil))
}

func TestSuggestJoins(t *testing.T) {
	t.Parallel()
	c := shop()
	summary := func(d Definition) []string {
		var lines []string
		for _, s := range SuggestJoins(c, d) {
			line := s.Join.LeftAlias + "." + strings.Join(s.Join.LeftColumns, ",") + " = " +
				s.Join.Alias + "." + strings.Join(s.Join.RightColumns, ",")
			if s.MultipliesRows {
				line += " many"
			}
			lines = append(lines, line)
			d := d
			d.Columns = []Column{{Aggregate: Count}}
			if len(mustCompile(t, c, d).Warnings) > 0 {
				continue
			}
			d.Joins = append(slices.Clone(d.Joins), s.Join)
			query := mustCompile(t, c, d)
			equal(t, line+": warned", len(query.Warnings) > 0, s.MultipliesRows)
		}
		return lines
	}
	equal(t, "orders", summary(Definition{Source: orders}),
		[]string{"orders.customer_id = customers.id", "orders.id = items.order_id many"})
	equal(t, "self-reference", summary(Definition{Source: Source{Alias: "customers", Schema: "shop", Table: "customers"}}), []string{
		"customers.referred_by = customers_2.id", "customers.id = customers_2.referred_by many", "customers.id = orders.customer_id many"})
	equal(t, "after a join", summary(Definition{Source: orders, Joins: []Join{withCustomer}}), []string{
		"orders.id = items.order_id many", "customers.referred_by = customers_2.id", "customers.id = customers_2.referred_by many"})
	fromCustomers := Join{JoinLeft, "customers", "orders", "shop", "orders", []string{"id"}, []string{"customer_id"}, ""}
	equal(t, "after a join against the key", summary(Definition{Source: Source{Alias: "customers", Schema: "shop", Table: "customers"}, Joins: []Join{fromCustomers}}), []string{
		"customers.referred_by = customers_2.id", "customers.id = customers_2.referred_by many", "orders.id = items.order_id many"})
	referrer := Join{JoinLeft, "customers", "r", "shop", "customers", []string{"referred_by"}, []string{"id"}, ""}
	equal(t, "after a self-join", summary(Definition{Source: Source{Alias: "customers", Schema: "shop", Table: "customers"}, Joins: []Join{referrer}}), []string{
		"customers.id = customers_2.referred_by many", "customers.id = orders.customer_id many",
		"r.referred_by = customers_2.id", "r.id = orders.customer_id many"})
	byOther := withCustomer
	byOther.LeftColumns = []string{"id"}
	equal(t, "after a join by other columns", summary(Definition{Source: orders, Joins: []Join{byOther}})[0], "orders.customer_id = customers_2.id")
	for _, count := range []int{maxJoins, 100_000} {
		equal(t, "no more joins allowed", SuggestJoins(c, Definition{Source: orders, Joins: slices.Repeat([]Join{withItems}, count)}), []JoinSuggestion{})
	}
	equal(t, "to a table with children", summary(Definition{Source: Source{Alias: "visits", Schema: "shop", Table: "visits"}}),
		[]string{"visits.event_id = events.id many"})
	equal(t, "unknown table", summary(Definition{}), []string(nil))
}

func TestOptions(t *testing.T) {
	t.Parallel()
	c := shop()
	options := func(column string) string {
		found, _ := findColumn(findTable(c, "shop", "orders"), column)
		encoded, err := json.Marshal(OptionsForColumn(c, found))
		if err != nil {
			t.Fatal(err)
		}
		return string(encoded)
	}
	equal(t, "point", options("spot"), `{"operators":[{"operator":"is_empty","operands":"none","keeps_empty":true},`+
		`{"operator":"is_not_empty","operands":"none"}],"aggregates":[{"aggregate":"count",`+
		`"window_functions":["running_total","change","change_percent","percent_of_total","percent_of_period","rank"]}]}`)
	equal(t, "boolean", options("gift"), `{"operators":[{"operator":"equals","operands":"one","parameter_types":["boolean"]},`+
		`{"operator":"not_equals","operands":"one","parameter_types":["boolean"],"keeps_empty":true},`+
		`{"operator":"is_empty","operands":"none","keeps_empty":true},{"operator":"is_not_empty","operands":"none"}],`+
		`"aggregates":[{"aggregate":"count","window_functions":["running_total","change","change_percent","percent_of_total","percent_of_period","rank"]},`+
		`{"aggregate":"count_distinct","window_functions":["change","change_percent","rank"]}],"sortable":true}`)
	equal(t, "buckets of a date", OptionsForJSON(JSONDate).TimeBuckets, []TimeBucket{Day, Week, Month, Quarter, Year})
	equal(t, "path", OptionsForColumn(c, findTable(c, "shop", "customers").Columns[5]).JSONPath, true)
}

// The domain model stores a definition in typed columns, so nothing may be nested
// deeper than a list in a child table.
func TestDefinitionIsFlat(t *testing.T) {
	t.Parallel()
	var check func(path string, fields reflect.Type, depth int)
	check = func(path string, fields reflect.Type, depth int) {
		for i := range fields.NumField() {
			f := fields.Field(i)
			kind := f.Type
			switch {
			case f.Tag.Get("json") == "-": // It is stored with the question or the list that it is.
			case path+f.Name == "Cohort", path+f.Name == "Box": // Its fields are columns of the source.
				check(path+f.Name+".", kind.Elem(), depth)
			case path+f.Name == "Formulas.Operands", path+f.Name == "Histogram": // It has a table of its own.
				check(path+f.Name+".", kind.Elem(), depth)
			case f.Anonymous || kind.Kind() == reflect.Struct && depth == 0:
				check(path+f.Name+".", kind, depth+1)
			case kind.Kind() == reflect.Slice && kind.Elem().Kind() == reflect.Struct && depth == 0:
				check(path+f.Name+".", kind.Elem(), depth+1)
			case kind.Kind() == reflect.Slice && kind.Elem().Kind() == reflect.String,
				kind.Kind() == reflect.String, kind.Kind() == reflect.Int, kind.Kind() == reflect.Bool, kind.Kind() == reflect.Float64:
			default:
				t.Errorf("%s%s needs a table of its own", path, f.Name)
			}
		}
	}
	check("", reflect.TypeFor[Definition](), 0)
}

// TestCalculations has the SQL of what is calculated over the result.
func TestCalculations(t *testing.T) {
	t.Parallel()
	month := Column{Field: field("orders", "created_at"), TimeBucket: Month, Label: "month"}
	state := Column{Field: field("orders", "state")}
	count := func(window WindowFunction, label string) Column {
		return Column{Aggregate: Count, WindowFunction: window, Label: label}
	}
	query := mustCompile(t, shop(), Definition{Source: orders, Columns: []Column{month, state,
		count(ChangePercent, "growth"), count(PercentOfPeriod, "share"), count(Rank, "place"),
		{Field: field("orders", "total"), Aggregate: Average, WindowFunction: Rank, Label: "dearest"}}})
	equal(t, "groups", query.SQL(), `SELECT
  date_trunc('month', created_at) AS month,
  state,
  CASE WHEN date_trunc('month', lag(date_trunc('month', created_at)) OVER (PARTITION BY state ORDER BY date_trunc('month', created_at))::timestamp + interval '1 month')::timestamptz = date_trunc('month', created_at) THEN 100.0 * (count(*) - lag(count(*)) OVER (PARTITION BY state ORDER BY date_trunc('month', created_at))) / NULLIF(abs(lag(count(*)) OVER (PARTITION BY state ORDER BY date_trunc('month', created_at))), 0) END AS growth,
  100.0 * count(*) / NULLIF(sum(count(*)) OVER (PARTITION BY date_trunc('month', created_at)), 0) AS share,
  rank() OVER (PARTITION BY date_trunc('month', created_at) ORDER BY count(*) DESC) AS place,
  rank() OVER (PARTITION BY date_trunc('month', created_at) ORDER BY avg(total) DESC) AS dearest
FROM shop.orders
GROUP BY 1, 2`)

	query = mustCompile(t, shop(), Definition{Source: orders, FillPeriods: true, RowLimit: 5,
		Columns: []Column{month, state, count("", ""), count(Change, "more"), {Field: field("orders", "took"), Aggregate: Sum}, {Field: field("orders", "total"), Aggregate: Maximum}},
		Filters: []Filter{{Field: field("orders", "gift"), Operator: Equals, Operands: []string{"true"}}, {Field: field("orders", "total"), Operator: Greater, Operands: []string{"5"}}},
		Sorts:   []Sort{{Column: 0}, {Column: 5, Descending: true}},
	})
	equal(t, "periods without rows", query.SQL(), `WITH result AS (
  SELECT
    date_trunc('month', created_at) AS month,
    state,
    count(*) AS count,
    count(*) AS more,
    sum(took) AS sum_took,
    max(total) AS maximum_total
  FROM shop.orders
  WHERE gift = true
    AND total > 5
  GROUP BY 1, 2
), others AS (
  SELECT DISTINCT state FROM result
), found AS (
  SELECT period, next, next - 1000 * interval '1 month' <= period AS is_near
  FROM (SELECT month AS period, lead(month) OVER (ORDER BY month) AS next FROM result WHERE isfinite(month) GROUP BY month) AS starts
), periods AS (
  SELECT period AS month FROM found
  UNION ALL
  (SELECT period FROM (
    SELECT date_trunc('month', step)::timestamptz AS period, next FROM found, generate_series(period::timestamp + interval '1 month', next::timestamp, interval '1 month') AS step WHERE is_near
  ) AS steps WHERE period < next LIMIT 1000001)
), size AS (
  SELECT count(*) * (SELECT count(*) FROM others) AS amount FROM periods
), missing AS (
  SELECT month, state FROM periods CROSS JOIN others WHERE (SELECT amount FROM size) <= 1000000
  EXCEPT
  SELECT month, state FROM result
), complete AS (
  SELECT * FROM result
  UNION ALL
  SELECT month, state, '0', '0', '0', NULL FROM missing
)
SELECT
  month,
  state,
  count,
  CASE WHEN date_trunc('month', lag(month) OVER (PARTITION BY state ORDER BY month)::timestamp + interval '1 month')::timestamptz = month THEN more - lag(more) OVER (PARTITION BY state ORDER BY month) END AS more,
  sum_took,
  maximum_total
FROM complete
ORDER BY month, maximum_total DESC NULLS LAST
LIMIT 5`)
	// What runs has one more column at the end of the last SELECT, and nothing else.
	statement, err := query.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "gaps", []any{statement.TellsGaps, strings.Contains(statement.SQL, `
  maximum_total,
  (SELECT amount FROM size) > greatest(1000000, (SELECT count(*) FROM result WHERE isfinite(month))) OR EXISTS (SELECT FROM found WHERE NOT is_near) AS has_gaps
FROM complete
ORDER BY month`)}, []any{true, true})

	// The wish to fill does nothing, and is no mistake, while there are not exactly one group of
	// periods and a calculation. So nothing has to forget it.
	for name, columns := range map[string][]Column{
		"no period": {state, count("", "")}, "periods in a list": {month},
		"two periods": {month, {Field: field("orders", "due"), TimeBucket: Day}, count("", "")},
	} {
		equal(t, name, mustCompile(t, shop(), Definition{Source: orders, FillPeriods: true, Columns: columns}).SQL(),
			mustCompile(t, shop(), Definition{Source: orders, Columns: columns}).SQL())
	}
	_, err = Compile(shop(), Definition{Source: orders, Columns: []Column{month, count(PercentOfPeriod, "")}})
	if problems := (Errors)(nil); !errors.As(err, &problems) || problems[0].Sentence() !=
		"The comparison needs another group besides the date, because each period would be 100 percent. Add a group, or choose another comparison." {
		t.Errorf("percent of the period without another group: %v", err)
	}

	tag := Column{Field: field("orders", "tags"), EachElement: true}
	query = mustCompile(t, shop(), Definition{Source: orders, Columns: []Column{tag, count("", ""), count(PercentOfTotal, "share")}})
	equal(t, "each value of a list", query.SQL(), `SELECT
  unnest(tags) AS tags,
  count(*) AS count,
  100.0 * count(*) / NULLIF(sum(count(*)) OVER (), 0) AS share
FROM shop.orders
GROUP BY 1`)
	if len(query.Warnings) != 1 || query.Warnings[0].Part != "columns[2]" {
		t.Errorf("warnings = %v", query.Warnings)
	}

	price := field("orders", "raw", "it's")
	price.JSONType, price.JSONLenient = JSONNumber, true
	equal(t, "what does not fit is empty", mustCompile(t, shop(), Definition{Source: orders, Columns: []Column{{Field: price}}}).SQL(),
		"SELECT\n  substring(raw ->> 'it''s' FROM '^ *([+-]?(?:[0-9]{1,255}[.]?[0-9]{0,255}|[.][0-9]{1,255})(?:[eE][+-]?[0-9]{1,3})?) *$')::numeric AS \"it's\"\nFROM shop.orders")

	for name, test := range map[string]struct {
		d    Definition
		part string
	}{
		"no list":              {Definition{Columns: []Column{{Field: field("orders", "state"), EachElement: true}, count("", "")}}, "columns[0].each_element"},
		"two lists":            {Definition{Columns: []Column{tag, tag, count("", "")}}, "columns[1].each_element"},
		"list of rows":         {Definition{Columns: []Column{tag}}, "columns[0].each_element"},
		"calculated list":      {Definition{Columns: []Column{{Field: tag.Field, EachElement: true, Aggregate: Count}}}, "columns[0].each_element"},
		"lenient without path": {Definition{Columns: []Column{{Field: Field{Alias: "orders", Column: "raw", JSONLenient: true}}}}, "columns[0].json_type"},
		"no other group":       {Definition{Columns: []Column{month, count(PercentOfPeriod, "")}}, "columns[1].window_function"},
		"percent of durations": {Definition{Columns: []Column{month, {Field: field("orders", "took"), Aggregate: Sum, WindowFunction: ChangePercent}}}, "columns[1].window_function"},
	} {
		test.d.Source = orders
		_, err := Compile(shop(), test.d)
		var problems Errors
		if !errors.As(err, &problems) || problems[0].Part != test.part {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestExplain(t *testing.T) {
	t.Parallel()
	d := Definition{
		Source:  Source{Alias: "orders", Schema: "shop", Table: "orders"},
		Columns: []Column{{Aggregate: Count, WindowFunction: RunningTotal}, {Field: field("orders", "gone")}},
		Filters: []Filter{{Field: field("orders", "total"), Operator: Less, Operands: []string{"x"}}, {Field: field("orders", "total"), Operator: Less}},
	}
	_, err := Compile(shop(), d)
	var problems Errors
	if !errors.As(err, &problems) || !problems.Missing() {
		t.Fatalf("Compile: %v", err)
	}
	equal(t, "explanation", problems.Explain(), `The column "orders.gone" does not exist, or the connection cannot read it. `+
		"Column 1: The comparison needs exactly one date that forms groups, such as by month. "+
		"Filter 1: The value must be a number, such as 12.5, that the type can hold. There are more problems.")
	d.Columns, d.Filters = d.Columns[:0], nil
	_, err = Compile(shop(), d)
	if !errors.As(err, &problems) || problems.Missing() {
		t.Fatalf("Compile: %v", err)
	}
	equal(t, "explanation", problems.Explain(), "The question must have at least one column.")
}

func TestPreviewOfNothing(t *testing.T) {
	t.Parallel()
	for name, table := range map[string][2]string{"empty": {}, "only a schema": {"shop", ""}, "only a table": {"", "orders"}, "gone": {"shop", "gone"}, "of PostgreSQL": {"pg_catalog", "pg_authid"}} {
		_, err := Preview(shop(), table[0], table[1], 10)
		var problems Errors
		if !errors.As(err, &problems) || len(problems) != 1 {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A condition that decides whose rows somebody sees must hold for every row.
func TestAlwaysFilters(t *testing.T) {
	filter := func(parameter string, group int) Filter {
		return Filter{Operator: Equals, Parameter: parameter, Group: group}
	}
	for name, test := range map[string]struct {
		filters  []Filter
		matchAny bool
		want     bool
	}{
		"alone":                     {[]Filter{filter("a", 0)}, false, true},
		"alone, any":                {[]Filter{filter("a", 0)}, true, true},
		"alone in a group":          {[]Filter{filter("a", 1), filter("b", 0)}, false, true},
		"all":                       {[]Filter{filter("a", 0), filter("b", 0)}, false, true},
		"any":                       {[]Filter{filter("a", 0), filter("b", 0)}, true, false},
		"beside a group":            {[]Filter{filter("a", 0), filter("b", 1), filter("", 1)}, false, true},
		"in a group":                {[]Filter{filter("a", 1), filter("b", 1)}, false, false},
		"in the only group, any":    {[]Filter{filter("a", 1), filter("b", 1)}, true, true},
		"in one of two groups, any": {[]Filter{filter("a", 1), filter("b", 1), filter("", 2), filter("", 2)}, true, false},
		"beside a filter, any":      {[]Filter{filter("a", 1), filter("b", 1), filter("", 0)}, true, false},
		"twice, once in a group":    {[]Filter{filter("a", 0), filter("a", 1), filter("b", 1)}, false, false},
		"twice, in all":             {[]Filter{filter("a", 0), filter("a", 0), filter("b", 0)}, false, true},
	} {
		if got := (Definition{Filters: test.filters, MatchAny: test.matchAny}).AlwaysFilters("a"); got != test.want {
			t.Errorf("%s: %t", name, got)
		}
	}
	for operator, want := range map[Operator]bool{
		Equals: true, In: true, Includes: true, Less: true, LessOrEqual: true, Greater: true, GreaterOrEqual: true, Between: true, InPeriod: true,
		NotEquals: false, NotIn: false, NotIncludes: false, Contains: false, NotContains: false, StartsWith: false, EndsWith: false,
	} {
		if got := (Definition{Filters: []Filter{{Operator: operator, Parameter: "a"}}}).AlwaysFilters("a"); got != want {
			t.Errorf("%s: %t", operator, got)
		}
	}
}
