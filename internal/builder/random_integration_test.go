//go:build integration

package builder

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/catalog"
)

// TestRandomDefinitions builds definitions from what the options offer. All of them
// must be valid and run, and mean the same as SQL questions.
func TestRandomDefinitions(t *testing.T) {
	t.Parallel()
	r, rounds := random(t, 1500)
	types := []string{
		"smallint", "integer", "bigint", "numeric", "numeric(6,2)", "real", "double precision", "text", "varchar(20)", "char(4)", "name",
		"boolean", "date", "time", "time(3) with time zone", "timestamp(3)", "timestamptz", "timestamptz(0)", "interval", "uuid", "json", "jsonb", "bytea",
		"inet", "cidr", "integer[]", "text[]", "real[]", "timestamptz[]", "json[]", "point", "point[]", "money", "xml", "tsvector", "bit(3)", `"char"`,
		"int4range", "int8range", "numrange", "daterange", "tsrange", "tstzrange", "int4multirange", "tstzmultirange", "int4range[]",
		`"My.Types"."Mo""od"`, `"My.Types"."Mo""od"[]`, `"My.Types"."enum domain"`, `"My.Types"."nested domain"`, `"My.Types"."enum domain"[]`,
		`"My.Types".citext`, `"My.Types"."int domain"`, `"My.Types"."int domain"[]`, `"My.Types"."array domain"`, `"My.Types"."range domain"`,
		`"My.Types"."time domain"`, `"My.Types"."json domain"`, `"My.Types"."real range"`,
		`"My.Types"."small int"`, `"My.Types"."small int"[]`, `"My.Types"."list of ints"`, `"My.Types"."small real"`, `"My.Types"."small real"[]`,
		`"My.Types"."start"`, `"My.Types"."network"[]`, `"My.Types"."enum list"`, `"My.Types"."code"`, `"My.Types"."code"[]`, `"My.Types"."stay"`, "bpchar",
	}
	var setup strings.Builder
	setup.WriteString(`
		CREATE SCHEMA "My.Types"; CREATE SCHEMA "O'Neil's {{schema}}";
		CREATE EXTENSION citext SCHEMA "My.Types";
		CREATE TYPE "My.Types"."Mo""od" AS ENUM ('sad', 'it''s \ "ok"', '{{p}}', 'é');
		CREATE DOMAIN "My.Types"."enum domain" AS "My.Types"."Mo""od";
		CREATE DOMAIN "My.Types"."nested domain" AS "My.Types"."enum domain";
		CREATE DOMAIN "My.Types"."int domain" AS integer; CREATE DOMAIN "My.Types"."array domain" AS text[];
		CREATE DOMAIN "My.Types"."range domain" AS daterange; CREATE DOMAIN "My.Types"."time domain" AS timestamptz(3);
		CREATE DOMAIN "My.Types"."json domain" AS jsonb; CREATE TYPE "My.Types"."real range" AS RANGE (subtype = float8);
		-- Domains over domains.
		CREATE DOMAIN "My.Types"."small int" AS "My.Types"."int domain"; CREATE DOMAIN "My.Types"."list of ints" AS "My.Types"."small int"[];
		CREATE DOMAIN "My.Types"."any real" AS real; CREATE DOMAIN "My.Types"."small real" AS "My.Types"."any real";
		CREATE DOMAIN "My.Types"."start" AS "My.Types"."time domain"; CREATE DOMAIN "My.Types"."network" AS cidr;
		CREATE DOMAIN "My.Types"."enum list" AS "My.Types"."nested domain"[]; CREATE DOMAIN "My.Types"."any code" AS varchar(9);
		CREATE DOMAIN "My.Types"."code" AS "My.Types"."any code"; CREATE DOMAIN "My.Types"."stay" AS "My.Types"."range domain";
		SET search_path = public, "My.Types";`)
	names := []string{"order", "Column", "a.b", `q"q`, "it's", "{{p}}", "$1", `b\s`, "naïve", "名前", "user", "n", "--"}
	tables := []string{`"O'Neil's {{schema}}"."Fact.s"`, `public."select"`, "public.plain"}
	for _, table := range tables {
		var columns []string
		for i, typeName := range types {
			columns = append(columns, pgx.Identifier{fmt.Sprintf("%s%d", names[i%len(names)], i)}.Sanitize()+" "+typeName)
		}
		r.Shuffle(len(columns), func(i, j int) { columns[i], columns[j] = columns[j], columns[i] })
		setup.WriteString("CREATE TABLE " + table + " (id integer PRIMARY KEY, parent integer REFERENCES " + table + ", " + strings.Join(columns, ", ") + ");")
		setup.WriteString("INSERT INTO " + table + " (id, parent) SELECT n, nullif(n / 2, 0) FROM generate_series(1, 6) n;")
	}
	conn, c := database(t, setup.String())
	fill(t, r, conn, c)
	// Without "My.Types", so that its types need their schema.
	exec(t, conn, "SET search_path = public; SET TimeZone = 'Europe/Rome'")

	withRows := 0
	for round := range rounds {
		d, values := randomDefinition(r, c, nil)
		checkTypes(t, conn, c, d)
		if r.IntN(3) == 0 { // Another question reads it.
			d.RowLimit = 0             // Which rows it leaves is open, so two runs can differ.
			for i := range d.Columns { // Joins below use the number of a row.
				if d.Columns[i].Label == "id" {
					d.Columns[i].Label = "identifier"
				}
			}
			if !slices.Contains(mustCompile(t, c, d).Columns, "id") {
				d.Columns = append(d.Columns, Column{Field: field(d.Source.Alias, "id"), Label: "id"})
			}
			nested := Nested{Name: "Nested", Definition: d, Values: map[string][]string{}}
			for name, value := range values {
				nested.Values[name] = []string{value}
			}
			d, values = randomDefinition(r, c, &Source{QuestionID: "nested", Nested: &nested})
			checkTypes(t, conn, c, d)
		}
		if rows := answer(t, conn, c, d, values); len(rows) > 0 {
			withRows++
		}
		if t.Failed() {
			t.Fatalf("round %d", round)
		}
	}
	t.Logf("%d of %d questions had rows", withRows, rounds)
	if withRows < rounds/3 {
		t.Errorf("only %d of %d questions had rows", withRows, rounds)
	}
}

// jsonDocuments can be read at the paths of randomField with their types.
var jsonDocuments = []string{
	`{"number": 1.5, "text": "it's", "boolean": true, "date": "2026-03-29", "timestamp": "2026-03-29T00:30:00Z", "in": [{"number": "7"}]}`,
	`{"number": "2", "text": "", "boolean": "false", "date": null, "timestamp": "2026-10-25 02:30", "in": []}`,
	`{"in": [{"number": null}, 1]}`, `[]`, `"scalar"`, `null`, `{}`,
}

// fill gives columns random values that filters can find.
func fill(t *testing.T, r *rand.Rand, conn *pgx.Conn, c *catalog.Catalog) {
	t.Helper()
	for _, schema := range c.Schemas {
		for _, table := range schema.Tables {
			for _, column := range table.Columns[2:] {
				ct := columnType(c, column)
				for id := 1; id <= 6; id++ {
					value := ""
					element, hasElement := ct.elementType()
					switch {
					case ct.hasJSONPath():
						value = pick(r, jsonDocuments)
					case ct.category == catalog.CategoryArray && hasElement:
						value = `{NULL,"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(randomValue(r, element)) + `"}`
					case ct.category == catalog.CategoryRange:
						value = pick(r, []string{"empty", "(,)"})
						if strings.Contains(ct.name, "multi") {
							value = pick(r, []string{"{}", "{(,)}"})
						}
					case ct.category == catalog.CategoryOther || ct.category == catalog.CategoryArray || ct.category == catalog.CategoryBinary:
						value = map[string]string{"point": "(1,2)", "money": "1", "xml": "<a/>", "tsvector": "a b", "bit": "101", "bytea": "abc"}[ct.name]
						if value == "" {
							continue
						}
					default:
						value = randomValue(r, ct)
						if r.IntN(5) == 0 {
							continue
						}
					}
					sql := "UPDATE " + pgx.Identifier{schema.Name, table.Name}.Sanitize() + " SET " + pgx.Identifier{column.Name}.Sanitize() +
						" = " + quoteLiteral(value) + " WHERE id = " + itoa(id)
					exec(t, conn, sql)
				}
			}
		}
	}
}

func randomValue(r *rand.Rand, t valueType) string {
	switch t.category { //nolint:exhaustive // The default covers the others.
	case catalog.CategoryNumber:
		if t.name == typeReal || t.name == typeDouble {
			return pick(r, []string{"0", "0.1", "-1", "7.5"})
		}
		return pick(r, []string{"0", "1", "2", "-1", "7", "100"})
	case catalog.CategoryBoolean:
		return pick(r, []string{"true", "false"})
	case catalog.CategoryDate:
		return pick(r, []string{"2026-03-29", "2026-10-25", "2026-10-26", "0001-01-01", "9999-12-31"})
	case catalog.CategoryTimestamp:
		return pick(r, []string{"2026-03-29T00:30", "2026-10-25 02:30:00.5", "2026-10-26T00:00:00"})
	case catalog.CategoryTime:
		return pick(r, []string{"00:00", "08:30:15", "23:59:59.999"})
	case catalog.CategoryInterval:
		return pick(r, []string{"1 day", "24 hours", "-1.5 months 3 seconds"})
	case catalog.CategoryUUID:
		return pick(r, []string{"00000000-0000-0000-0000-000000000001", "ABCDEFAB-0000-4000-8000-000000000001"})
	case catalog.CategoryNetwork:
		return pick(r, []string{"10.0.0.0/8", "192.168.1.1", "::1"})
	case catalog.CategoryEnum:
		return pick(r, t.values)
	default:
		return cut(pick(r, hostileTexts), 4)
	}
}

// checkTypes compares what another question would take the types of the columns for with what PostgreSQL says.
func checkTypes(t *testing.T, conn *pgx.Conn, c *catalog.Catalog, d Definition) {
	t.Helper()
	query := mustCompile(t, c, d)
	statement, err := query.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	described, err := conn.PgConn().Prepare(t.Context(), "", statement.SQL, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, statement.SQL)
	}
	for i, column := range query.results {
		known := query.types[column.TypeOID]
		// The smallest citext is a text if the schema of the extension is not in the search_path. Both are used alike.
		isText := known.Category == catalog.CategoryText && described.Fields[i].DataTypeOID == 25
		if got := described.Fields[i]; got.Name != column.Name || known.Base == "" && !isText && got.DataTypeOID != column.TypeOID {
			t.Errorf("column %+v of the type %+v is %+v\n%s", column, known, got, statement.SQL)
		}
	}
}

// randomDefinition begins with a random table if from is nil.
func randomDefinition(r *rand.Rand, c *catalog.Catalog, from *Source) (Definition, map[string]string) {
	hostile := []string{"a", "A", "from", "x.y", `"`, "'", "{{p}}", "$1", `\`, "é", "--", " ", "id", "count", "\n"}
	var tables [][2]string
	for _, schema := range c.Schemas {
		for _, table := range schema.Tables {
			tables = append(tables, [2]string{schema.Name, table.Name})
		}
	}
	aliases := slices.Clone(hostile)
	r.Shuffle(len(aliases), func(i, j int) { aliases[i], aliases[j] = aliases[j], aliases[i] })
	table := pick(r, tables)
	d := Definition{Source: Source{Alias: aliases[0], Schema: table[0], Table: table[1]}}
	if from != nil {
		d.Source, table = *from, [2]string{"", from.QuestionID}
		d.Source.Alias = aliases[0]
		c, _, _ = WithSource(c, d)
	}
	uses := map[string]*catalog.Table{aliases[0]: findTable(c, table[0], table[1])}
	for i := range r.IntN(4) {
		if suggestions := SuggestJoins(c, d); len(suggestions) > 0 && r.IntN(2) == 0 {
			join := pick(r, suggestions).Join
			join.Alias, join.Type = aliases[i+1], pick(r, []JoinType{JoinInner, JoinLeft})
			d.Joins = append(d.Joins, join)
		} else {
			table := pick(r, tables)
			left, right := uses[aliases[r.IntN(i+1)]], findTable(c, table[0], table[1])
			join := Join{Type: JoinLeft, Alias: aliases[i+1], Schema: table[0], Table: table[1]}
			for alias, use := range uses {
				if use == left {
					join.LeftAlias = max(join.LeftAlias, alias)
				}
			}
			join.LeftColumns, join.RightColumns = []string{"id"}, []string{"id"}
			for range 20 { // Look for another pair that fits.
				l, r := pick(r, left.Columns), pick(r, right.Columns)
				if joinable(c, l, r) && !collationsConflict(l, r) {
					join.LeftColumns, join.RightColumns = append(join.LeftColumns, l.Name), append(join.RightColumns, r.Name)
					break
				}
			}
			d.Joins = append(d.Joins, join)
		}
		join := d.Joins[i]
		uses[join.Alias] = findTable(c, join.Schema, join.Table)
	}

	randomField := func() (Field, valueType, Options) {
		alias := aliases[r.IntN(len(d.Joins)+1)]
		column := pick(r, uses[alias].Columns)
		f := Field{Alias: alias, Column: column.Name}
		options := OptionsForColumn(c, column)
		if options.JSONPath && r.IntN(4) > 0 {
			f.JSONType = pick(r, []JSONType{JSONText, JSONNumber, JSONBoolean, JSONDate, JSONTimestamp})
			f.JSONPath = []string{string(f.JSONType)}
			if f.JSONType == JSONNumber && r.IntN(2) == 0 {
				f.JSONPath = []string{"in", "0", "number"}
			}
			if f.JSONLenient = r.IntN(2) == 0; f.JSONLenient && r.IntN(2) == 0 {
				f.JSONPath = []string{pick(r, []string{"number", "text", "boolean", "date", "timestamp", "in"})}
			}
			return f, jsonTypes[f.JSONType], OptionsForJSON(f.JSONType)
		}
		return f, columnType(c, column), options
	}
	// Names of formulas can be those of columns.
	for i := range r.IntN(3) {
		formula := Formula{Name: hostile[i]}
		for at := range 2 + r.IntN(3) {
			operand := FormulaOperand{Number: pick(r, []string{"0.5", "-2", "0", "7"}), EmptyAsZero: r.IntN(2) == 0}
			if at > 0 {
				if operand.Operator = pick(r, []Arithmetic{Plus, Minus, Times, Divide}); operand.Operator == Divide && operand.Number == "0" {
					operand.Number = "1"
				}
			}
			if i > 0 && r.IntN(4) == 0 {
				operand.Number, operand.Formula = "", hostile[i-1]
			} else if r.IntN(3) > 0 {
				for operand.Number != "" {
					if f, t, _ := randomField(); t.category == catalog.CategoryNumber {
						operand.Number, operand.Field = "", f
					}
				}
			}
			formula.Operands = append(formula.Operands, operand)
		}
		d.Formulas = append(d.Formulas, formula)
	}
	randomColumn := randomField
	randomField = func() (Field, valueType, Options) {
		if len(d.Formulas) > 0 && r.IntN(4) == 0 {
			return Field{Formula: pick(r, d.Formulas).Name}, jsonTypes[JSONNumber], OptionsForJSON(JSONNumber)
		}
		return randomColumn()
	}
	aggregated, bucketed, elements := r.IntN(2) == 0, false, false
	if aggregated && r.IntN(2) == 0 {
		for range 1000 { // A question can return no date.
			if bucketed {
				break
			}
			f, _, options := randomField()
			if len(options.TimeBuckets) > 0 {
				d.Columns = append(d.Columns, Column{Field: f, TimeBucket: pick(r, options.TimeBuckets)})
				bucketed = true
			}
		}
	}
	var sortable []int
	for i := len(d.Columns); i < 1+r.IntN(6); i++ {
		f, _, options := randomField()
		column := Column{Field: f}
		canSort := options.Sortable
		switch {
		case aggregated && !elements && options.EachElement && r.IntN(2) == 0:
			column.EachElement, elements = true, true
		case aggregated && (r.IntN(2) == 0 || !options.Sortable):
			aggregates := options.Aggregates
			if r.IntN(4) == 0 {
				column.Field, aggregates = Field{}, OptionsForRows()
			}
			aggregate := pick(r, aggregates)
			column.Aggregate, canSort = aggregate.Aggregate, true
			if len(aggregate.WindowFunctions) > 0 && r.IntN(2) == 0 {
				if window := pick(r, aggregate.WindowFunctions); bucketed && window != PercentOfPeriod || window == PercentOfTotal || window == Rank {
					column.WindowFunction = window
				}
			}
		case !bucketed && len(options.TimeBuckets) > 0 && r.IntN(2) == 0:
			column.TimeBucket = pick(r, options.TimeBuckets)
		}
		if canSort {
			sortable = append(sortable, len(d.Columns))
		}
		d.Columns = append(d.Columns, column)
	}
	if elements && !slices.ContainsFunc(d.Columns, func(c Column) bool { return c.Aggregate != "" }) {
		d.Columns = append(d.Columns, Column{Aggregate: Count})
	}
	d.FillPeriods = bucketed && r.IntN(4) == 0 && slices.ContainsFunc(d.Columns, func(c Column) bool { return c.Aggregate != "" })
	labels := r.Perm(len(hostile))
	for i := range d.Columns {
		if r.IntN(2) == 0 {
			d.Columns[i].Label = hostile[labels[i]]
		}
	}

	values := map[string]string{}
	d.MatchAny = r.IntN(3) == 0
	for range r.IntN(6) {
		f, ct, options := randomField()
		option := pick(r, options.Operators)
		filter := Filter{Field: f, Operator: option.Operator, Group: r.IntN(3)}
		operandType := ct
		if element, ok := ct.elementType(); ok {
			operandType = element
		}
		if option.Operands == OneOperand && r.IntN(2) == 0 {
			parameter := Parameter{Name: fmt.Sprintf("p%d", len(d.Parameters)), Type: pick(r, option.ParameterTypes)}
			filter.Parameter = parameter.Name
			d.Parameters = append(d.Parameters, parameter)
			if r.IntN(5) > 0 {
				if parameter.Type == ParameterDate {
					operandType = jsonTypes[JSONDate]
				}
				values[parameter.Name] = randomValue(r, operandType)
				if parameter.Type == ParameterPeriod {
					values[parameter.Name] = pick(r, randomPeriods)
				}
			}
		} else if option.Operator == InPeriod {
			filter.Operands = []string{pick(r, randomPeriods)}
		} else {
			count := map[OperandCount]int{NoOperand: 0, OneOperand: 1, TwoOperands: 2, AnyOperands: 1 + r.IntN(4)}[option.Operands]
			for range count {
				if operandType.category == catalog.CategoryTimestamp && ct.category != catalog.CategoryRange && r.IntN(2) == 0 {
					filter.Operands = append(filter.Operands, randomValue(r, jsonTypes[JSONDate]))
				} else {
					filter.Operands = append(filter.Operands, randomValue(r, operandType))
				}
			}
		}
		d.Filters = append(d.Filters, filter)
	}
	r.Shuffle(len(sortable), func(i, j int) { sortable[i], sortable[j] = sortable[j], sortable[i] })
	for _, column := range sortable[:r.IntN(len(sortable)+1)] {
		d.Sorts = append(d.Sorts, Sort{Column: column, Descending: r.IntN(2) == 0})
	}
	if r.IntN(3) == 0 {
		d.RowLimit = 1 + r.IntN(10)
	}
	return d, values
}

// randomPeriods have their days, because the words are compared in TestPeriodFilters.
var randomPeriods = []string{"2026-10-24..2026-10-26", "2026-01-01..", "..2026-10-25", "2026-10-25..2026-10-25"}
