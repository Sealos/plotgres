package builder

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Sealos/plotgres/internal/catalog"
	"github.com/Sealos/plotgres/internal/parameters"
)

// subquery is a question in the place of a table.
type subquery struct {
	query  *Query
	values map[string][]string
}

// place is where a source is in a catalog. A question is in a schema without a name, which no database has, and
// only after nest or WithSource put it there.
func (s Source) place() (schema, table string) {
	if s.QuestionID != "" {
		return "", s.QuestionID
	}
	return s.Schema, s.Table
}

// lacksSource reports whether nest already said that the source is missing.
func (b *compiler) lacksSource() bool {
	return b.definition.Source.QuestionID != "" || b.definition.Source.Table == ""
}

const sourceQuestion = "source.question_id"

// CheckSource says why the question that a source names cannot be read. It is nil if it can, and for a table.
func CheckSource(source Source) Errors {
	message := ""
	switch {
	case source.QuestionID == "" && source.Table == "", source.QuestionID != "" && source.Table == "" && source.Schema == "" && source.Nested == nil:
		message = "that is read here does not exist, or you cannot see it" // The same for one that was deleted for good.
	case source.QuestionID == "":
	case source.Table != "" || source.Schema != "":
		message = "cannot be combined with a table"
	case source.Nested.Problem != "":
		message = strconv.Quote(source.Nested.Name) + " " + source.Nested.Problem
	}
	if message == "" {
		return nil
	}
	return Errors{{Part: sourceQuestion, Message: message}}
}

// CheckSources is CheckSource for all questions below a definition.
func CheckSources(d Definition) Errors {
	if problems := CheckSource(d.Source); problems != nil || d.Source.Nested == nil {
		return problems
	}
	if problems := CheckSources(d.Source.Nested.Definition); problems != nil {
		return Errors{stopped(d.Source.Nested.Name, problems)}
	}
	return nil
}

// stopped is the problem of whatever reads a question that has problems.
func stopped(name string, problems Errors) Error {
	why := strings.TrimSuffix(problems.Explain(), ".") // The sentence gets its own end.
	return Error{Part: sourceQuestion, Message: strconv.Quote(name) + " does not work any more. " + why, stale: problems.Missing()}
}

// nest compiles the question that the definition reads, and adds its result to the catalog as if it was a table. It is
// nil if there is none, or if it does not work.
func (b *compiler) nest(margin string) *subquery {
	source := b.definition.Source
	if problems := CheckSource(source); problems != nil {
		b.errors = append(b.errors, problems...)
		return nil
	}
	if source.QuestionID == "" {
		return nil
	}
	query, err := nestedQuery(b.catalog, *source.Nested, margin+"    ")
	if err != nil {
		b.errors = append(b.errors, stopped(source.Nested.Name, err))
		return nil
	}
	b.catalog = withResult(b.catalog, source.QuestionID, query)
	return &subquery{query, source.Nested.Values}
}

func nestedQuery(c *catalog.Catalog, nested Nested, margin string) (*Query, Errors) {
	d := nested.Definition
	if d.RowLimit == 0 {
		d.Sorts = nil // Nobody would see the order, and it takes time.
	}
	query, err := compile(c, d, margin)
	if problems, ok := err.(Errors); ok { //nolint:errorlint // It promises this type.
		return nil, problems
	}
	_, err = query.BindAll(nested.Values, parameters.Calendar{}) // The type of a column can be another one by now.
	if problems, ok := err.(Errors); ok {                        //nolint:errorlint // As above.
		for i, p := range problems {
			problems[i] = Error{Part: "parameter", Message: strconv.Quote(strings.TrimPrefix(p.Part, "parameters.")) + " " + p.Message}
		}
		return nil, problems
	}
	return query, nil
}

// withResult returns the catalog with the result of a question as a view.
func withResult(c *catalog.Catalog, id string, query *Query) *catalog.Catalog {
	next := *c
	next.Types = maps.Clone(c.Types)
	maps.Copy(next.Types, query.types)
	table := query.keys
	table.Name, table.Kind, table.Columns = id, catalog.KindView, query.results
	next.Schemas = append(slices.Clone(c.Schemas), catalog.Schema{Tables: []catalog.Table{table}})
	return &next
}

// WithSource returns the catalog with the question that a definition reads, and that question as a table with the types of
// its columns. The table is nil if it reads none, or one that does not work, which Compile explains.
func WithSource(c *catalog.Catalog, d Definition) (*catalog.Catalog, *catalog.Table, map[uint32]catalog.Type) {
	if d.Source.QuestionID == "" || d.Source.Nested == nil || d.Source.Nested.Problem != "" {
		return c, nil, nil
	}
	query, err := nestedQuery(c, *d.Source.Nested, "")
	if err != nil {
		return c, nil, nil
	}
	next := withResult(c, d.Source.QuestionID, query)
	table := findTable(next, "", d.Source.QuestionID)
	types := map[uint32]catalog.Type{}
	for _, column := range table.Columns {
		types[column.TypeOID] = next.Types[column.TypeOID]
	}
	return next, table, types
}

// literal writes the SQL that people see, with the values in it.
func (q *Query) literal(values map[string][]string, first time.Weekday) string {
	return q.write(q.active(values), "", func(s *subquery) string { return s.query.literal(s.values, first) }, func(o operand) string {
		if o.parameter == "" {
			if o.period {
				return periodSQL(o.value, o.isEnd, first)
			}
			return o.literal
		}
		value := values[o.parameter]
		switch {
		case o.several:
			return quoteLiteral(parameters.Value(value).Array())
		case o.period:
			return periodSQL(value[0], o.isEnd, first)
		}
		return quoteLiteral(value[0])
	})
}

// builtin are the types that calculations return, by the names that this package has for them. Their OIDs are the same in
// every database.
var builtin = map[string]struct {
	oid      uint32
	category catalog.Category
}{
	"smallint": {21, catalog.CategoryNumber}, "integer": {23, catalog.CategoryNumber}, typeBigint: {20, catalog.CategoryNumber},
	typeNumeric: {1700, catalog.CategoryNumber}, typeReal: {700, catalog.CategoryNumber}, typeDouble: {701, catalog.CategoryNumber},
	typeText: {25, catalog.CategoryText}, typeVarchar: {1043, catalog.CategoryText}, typeCharacter: {1042, catalog.CategoryText}, "name": {19, catalog.CategoryText},
	"boolean": {16, catalog.CategoryBoolean}, "date": {1082, catalog.CategoryDate}, "interval": {1186, catalog.CategoryInterval},
	typeTimestamp: {1114, catalog.CategoryTimestamp}, typeTimestamptz: {1184, catalog.CategoryTimestamp},
	typeTime: {1083, catalog.CategoryTime}, typeTimetz: {1266, catalog.CategoryTime}, "uuid": {2950, catalog.CategoryUUID},
	"inet": {869, catalog.CategoryNetwork}, "cidr": {650, catalog.CategoryNetwork},
}

// firstMadeUp is where the OIDs begin that are given to types whose own is not known. PostgreSQL gets there after four
// billion objects.
const firstMadeUp = 4_294_000_000

// describe notes what the columns of the result are for a question that reads them.
func (b *compiler) describe(query *Query, list selection) {
	query.types = map[uint32]catalog.Type{}
	columns := b.definition.Columns
	aggregated := b.isAggregated()
	// The name of each column that is shown as it is, by its table and its own name.
	shown := map[[2]string]string{}
	var groups []string
	for i, c := range columns {
		name := query.Columns[i]
		column := b.resultColumn(c, list.expressions[i], query.types)
		column.Name, column.Position, column.Nullable = name, int16(i+1), list.nullable[i]
		query.results = append(query.results, column)
		if isPlain(c) {
			if _, exists := shown[[2]string{c.Alias, c.Column}]; !exists {
				shown[[2]string{c.Alias, c.Column}] = name
			}
		}
		if c.Aggregate == "" {
			groups = append(groups, name)
		}
	}
	names := func(alias string, columns []string) []string {
		var all []string
		for _, column := range columns {
			name, exists := shown[[2]string{alias, column}]
			if !exists {
				return nil
			}
			all = append(all, name)
		}
		return all
	}
	for alias, r := range b.relations {
		for _, key := range r.table.ForeignKeys {
			if from := names(alias, key.Columns); from != nil {
				key.Columns = from
				query.keys.ForeignKeys = append(query.keys.ForeignKeys, key)
			}
		}
	}
	// The relations have no order.
	slices.SortFunc(query.keys.ForeignKeys, func(a, b catalog.ForeignKey) int {
		return slices.Compare(append([]string{a.Name}, a.Columns...), append([]string{b.Name}, b.Columns...))
	})
	if aggregated {
		if len(groups) > 0 {
			query.keys.Unique = [][]string{groups}
		}
		return
	}
	if source := b.relations[b.definition.Source.Alias].table; len(b.definition.Joins) == 0 && !source.HasChildren {
		for _, key := range append([][]string{source.PrimaryKey}, source.Unique...) {
			if unique := names(b.definition.Source.Alias, key); unique != nil {
				query.keys.Unique = append(query.keys.Unique, unique)
			}
		}
	}
}

// resultColumn has the type of a column of the result, which PostgreSQL would say too if it was asked.
func (b *compiler) resultColumn(c Column, e expression, types map[uint32]catalog.Type) catalog.Column {
	var column catalog.Column
	if r := b.relations[c.Alias]; c.Column != "" && r.table != nil {
		column, _ = findColumn(r.table, c.Column)
	}
	if isPlain(c) {
		types[column.TypeOID] = b.catalog.Types[column.TypeOID]
		return column
	}
	result := catalog.Column{}
	if c.EachElement || c.Aggregate == Minimum || c.Aggregate == Maximum {
		result.Collation, result.NondeterministicCollation = column.Collation, column.NondeterministicCollation
	}
	name := resultType(c, e.t)
	if known, ok := builtin[name]; ok {
		result.Type, result.TypeOID = name, known.oid
		types[known.oid] = catalog.Type{Category: known.category}
		return result
	}
	result.Type = name
	if c.EachElement {
		// The catalog does not have the OID of what an array contains. As a domain, it can do only what any type of its
		// category can, because it can be one.
		id := uint32(firstMadeUp)
		for { // The question below, and the columns before this one, can have some too.
			_, isBelow := b.catalog.Types[id]
			if _, isHere := types[id]; !isBelow && !isHere {
				break
			}
			id++
		}
		result.TypeOID, types[id] = id, catalog.Type{Category: e.t.element, Values: e.t.values, Base: name, Innermost: name}
		return result
	}
	// Only the smallest and the largest value have a type of their own left, that of the column.
	t := b.catalog.Types[column.TypeOID]
	result.TypeOID, types[column.TypeOID] = column.TypeOID, t
	return result
}

// resultType names the type of a column that is not one of a table as it is.
func resultType(c Column, t valueType) string {
	name := t.name
	isWhole := integerBits[name] != 0
	switch {
	case c.EachElement:
		return t.elementName
	case c.Aggregate == "":
		return name
	}
	switch c.Aggregate {
	case Count, CountDistinct:
		name, isWhole = typeBigint, true
	case Sum:
		switch name {
		case "smallint", "integer":
			name = typeBigint
		case typeBigint:
			name, isWhole = typeNumeric, false
		case typeReal:
			name = typeDouble
		}
	case Average:
		switch {
		case isWhole:
			name, isWhole = typeNumeric, false
		case name == typeReal:
			name = typeDouble
		}
	case Minimum, Maximum:
		switch name {
		case typeVarchar, "name":
			name = typeText
		case "cidr":
			name = "inet"
		}
		if isWhole && (c.WindowFunction == Change || c.WindowFunction == ChangePercent) {
			name = typeNumeric
		}
	}
	isFloat := name == typeReal || name == typeDouble
	switch c.WindowFunction {
	case RunningTotal:
		if isWhole {
			name = typeNumeric // The sum of a bigint.
		}
	case ChangePercent, PercentOfTotal, PercentOfPeriod:
		if name = typeNumeric; isFloat {
			name = typeDouble
		}
	case Rank:
		name = typeBigint
	case Change:
	}
	return name
}
