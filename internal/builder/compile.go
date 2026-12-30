package builder

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Sealos/plotgres/internal/catalog"
	"github.com/Sealos/plotgres/internal/parameters"
)

// Limits of a definition.
const (
	maxJoins       = 10
	maxJoinColumns = 32 // As many as an index can have.
	maxColumns     = 50
	maxFilters     = 50
	maxOperands    = 1000
	maxParameters  = 50
	maxPathLength  = 10
	maxPathBytes   = 10_000 // Of all paths together: window functions repeat those of other columns.
	maxRowLimit    = 1_000_000_000
	maxNameBytes   = 63 // PostgreSQL cuts longer names.
)

// Error says what is wrong with one part of a definition. Part is the path of a
// field in its JSON form, such as filters[2].operands[0], or parameters.name for a
// value given to Bind.
type Error struct {
	Part    string `json:"part"`
	Message string `json:"message"`
	// missing names a table or a column that the catalog does not have.
	missing string
	// stale is the same for something in the question that it reads.
	stale bool
}

// Errors is every problem found, in the order of the definition.
type Errors []Error

func (e Errors) Error() string {
	messages := make([]string, len(e))
	for i, problem := range e {
		messages[i] = problem.Part + ": " + problem.Message
	}
	return strings.Join(messages, "; ")
}

// Warning is about a part of a definition that works, but may not give what a person
// expects.
type Warning struct {
	Part    string `json:"part"`
	Message string `json:"message"`
}

// Query is a definition that was checked and turned into SQL.
type Query struct {
	// Columns are the names of the result's columns.
	Columns  []string
	Warnings []Warning

	// The SQL is head, source, joined, conditions, tail and end. gaps comes before the end, if it is asked for.
	head, joined, tail, gaps, end string
	// after follows them in a comparison. As conditions, it has texts and operands.
	after []any
	// source is the question that is read, or nil for a table, which is a part of head.
	source *subquery
	// results are the columns as another question sees them.
	results []catalog.Column
	types   map[uint32]catalog.Type
	keys    catalog.Table

	conditions []condition
	matchAny   bool
	// behind is a condition that every row has to match besides, see Behind and Cohort.
	behind []any
	// margin is the start of the lines with conditions, which can be inside of a WITH.
	margin     string
	outer      string // The same for what is outside of that WITH.
	parameters map[string]bool
	// FirstWeekday is with which day a week begins for SQL. Compile makes it a Monday.
	FirstWeekday time.Weekday
}

// Statement is SQL to run. Values belong to $1, $2 and so on, in PostgreSQL's text
// format. PostgreSQL must infer their types.
type Statement struct {
	SQL    string
	Values []string
	// TellsGaps means that there is one more column at the end, which is not a part of the
	// result. It is the same in all rows, and true if periods without rows are missing in it,
	// because there would be too many.
	TellsGaps bool
}

// relation is one use of a table in the definition.
type relation struct {
	table *catalog.Table
	// optional means that a left join can leave the columns empty.
	optional bool
	// The join that added the relation, or nil for the source.
	join *Join
	// explained means that there is already a problem that says why the table is missing.
	explained bool
}

type compiler struct {
	catalog    *catalog.Catalog
	definition Definition
	errors     Errors
	relations  map[string]relation
	parameters map[string]ParameterType
	several    map[string]bool  // the parameters that can have several values
	formulas   map[string]*term // nil for one that is wrong
	isListing  bool             // whether it lists every column of the tables, see lister
	elements   string           // the last line of FROM, if the values of a list come from there, see element
}

// expression is a field as SQL.
type expression struct {
	sql      string
	name     string // to derive a label from
	t        valueType
	nullable bool
}

// Compile checks a definition and prepares its SQL. The error is of type Errors if
// the definition is at fault.
func Compile(c *catalog.Catalog, d Definition) (*Query, error) {
	return compile(c, d, "")
}

// compile is Compile for SQL whose lines begin with margin.
func compile(c *catalog.Catalog, d Definition, margin string) (*Query, error) {
	b := &compiler{catalog: c, definition: d, relations: map[string]relation{}, parameters: map[string]ParameterType{}, several: map[string]bool{},
		formulas: map[string]*term{}}
	if b.checkPaths(); len(b.errors) > 0 {
		return nil, b.errors
	}
	b.checkParameters()
	source := b.nest(margin)
	b.catalog = WithLists(b.catalog, d)
	summary := d
	var chosen Part
	switch {
	case d.Cohort != nil: // It has no parts, and says so itself.
	case (d.Box != nil || d.Histogram != nil) && d.Comparison != nil: // This cannot be, and it says so itself too.
	case summary.Comparison != nil:
		if d, chosen = b.compared(summary); len(b.errors) > 0 {
			return nil, b.errors
		}
		b.definition = d
	case summary.Behind != nil:
		d, chosen = b.lister(summary), summary.Behind.Part
		b.definition, b.isListing = d, true
	}
	from := b.from()
	if len(d.Joins) > maxJoins || len(d.Parameters) > maxParameters {
		return nil, b.errors // What refers to them would seem to be wrong too.
	}
	query := &Query{parameters: map[string]bool{}, FirstWeekday: time.Monday, source: source, margin: margin, outer: margin}
	for name := range b.parameters {
		query.parameters[name] = true
	}
	b.checkFormulas()
	if d.Cohort != nil {
		return b.cohort(query, from)
	}
	if d.Histogram != nil {
		return b.histogram(query, from)
	}
	if d.Box != nil {
		return b.box(query, from)
	}
	list := b.columns(query)
	query.conditions, query.matchAny = b.filters(), d.MatchAny
	// The history has the SQL that people see, and no values that somebody chose, because they can be personal. So it has
	// parameters in their places.
	written := 0
	write := func(value string) operand {
		written++
		return operand{value: value, literal: fmt.Sprintf("{{clicked_%d}}", written)}
	}
	if summary.Comparison != nil {
		b.checkMeasure(summary)
	}
	if summary.Comparison != nil || summary.Behind != nil {
		query.behind = b.behind(summary, chosen, write)
	}
	order := b.sorts(query.Columns, list.nullable)
	if d.RowLimit < 0 || d.RowLimit > maxRowLimit {
		b.fail("row_limit", "must be between 0 and %d", maxRowLimit)
	}
	if len(b.errors) > 0 {
		return nil, b.errors
	}

	query.Warnings = b.warnings()
	if b.isFilling() || summary.Comparison != nil {
		query.margin += "  "
	}
	// Names can have line breaks, so this is not indented afterwards.
	line := "\n" + query.margin
	if b.elements != "" {
		from = append(from, b.elements)
	}
	query.head = query.margin + "SELECT" + line + "  " + strings.Join(list.selected, ","+line+"  ") + line + "FROM "
	if source == nil {
		query.head += strings.Join(from, line)
	} else {
		query.joined = strings.Join(from, line)
	}
	if len(list.groups) > 0 {
		query.tail += line + "GROUP BY " + strings.Join(list.groups, ", ")
	}
	if b.isFilling() {
		query.fillPeriods(list.fill)
		if len(order) == 0 {
			order = []string{list.fill.bucket} // Otherwise the added periods would come last.
		}
	}
	if len(order) > 0 {
		query.end += "\n" + margin + "ORDER BY " + strings.Join(order, ", ")
	}
	if d.RowLimit > 0 {
		query.end += fmt.Sprintf("\n%sLIMIT %d", margin, d.RowLimit)
	}
	b.describe(query, list)
	if summary.Comparison != nil {
		query.compare(write(chosen.Groups[0].Values[0]))
	}
	return query, nil
}

// Preview is a query for the first rows of a table, with every column that the role of the
// connection can read. A question cannot have as many columns as a table. The error is of type
// Errors if there is no such table.
func Preview(c *catalog.Catalog, schema, table string, rows int) (*Query, error) {
	b := &compiler{catalog: c, relations: map[string]relation{}}
	from := b.relation("source", "previewed", schema, table, relation{})
	if len(b.errors) > 0 {
		return nil, b.errors
	}
	query := &Query{}
	selected := []string{}
	for _, column := range b.relations["previewed"].table.Columns {
		query.Columns = append(query.Columns, column.Name)
		selected = append(selected, quoteIdentifier(column.Name))
	}
	query.head = "SELECT " + strings.Join(selected, ", ") + "\nFROM " + from
	query.tail = fmt.Sprintf("\nLIMIT %d", rows)
	return query, nil
}

// Bind gives the statement to run. A parameter that is not in values has no value,
// so its filters are skipped. An empty text is a value. The error is of type Errors.
func (q *Query) Bind(values map[string]string) (Statement, error) {
	lists := make(map[string][]string, len(values))
	for name, value := range values {
		lists[name] = []string{value}
	}
	return q.BindAll(lists, parameters.Calendar{})
}

// BindAll is Bind for parameters that can have several values. The calendar says what periods mean, also
// fixed ones.
func (q *Query) BindAll(values map[string][]string, calendar parameters.Calendar) (Statement, error) {
	var problems Errors
	for name := range values {
		if !q.parameters[name] {
			problems = append(problems, Error{Part: "parameters." + name, Message: "does not exist in the question"})
		}
	}
	for _, c := range q.conditions {
		if c.parameter != "" {
			for _, value := range values[c.parameter] {
				if err := c.valueType.checkParameter(c.parameterType, value); err != nil {
					problem := Error{Part: "parameters." + c.parameter, Message: err.Error()}
					if !slices.Contains(problems, problem) {
						problems = append(problems, problem)
					}
				}
			}
		}
	}
	if len(problems) > 0 {
		slices.SortStableFunc(problems, func(a, b Error) int { return strings.Compare(a.Part, b.Part) })
		return Statement{}, problems
	}

	statement := Statement{Values: []string{}, TellsGaps: q.gaps != ""}
	statement.SQL = q.bind(values, calendar, q.gaps, &statement.Values)
	return statement, nil
}

// active returns the conditions that have a value.
func (q *Query) active(values map[string][]string) []condition {
	return slices.DeleteFunc(slices.Clone(q.conditions), func(c condition) bool { return c.parameter != "" && len(values[c.parameter]) == 0 })
}

// bind writes the SQL that runs, with values that were checked. It adds them to bound.
func (q *Query) bind(values map[string][]string, calendar parameters.Calendar, gaps string, bound *[]string) string {
	return q.write(q.active(values), gaps, func(s *subquery) string { return s.query.bind(s.values, calendar, "", bound) }, func(o operand) string {
		value := o.value
		if o.parameter != "" {
			value = values[o.parameter][0]
		}
		switch {
		case o.several:
			value = parameters.Value(values[o.parameter]).Array()
		case o.period:
			bounds, _ := parameters.PeriodBounds(value, calendar)
			if value = bounds.Start; o.isEnd {
				value = bounds.End
			}
		}
		// Each use has its own number, because one number has only one type.
		*bound = append(*bound, value)
		return fmt.Sprintf("$%d%s", len(*bound), o.boundCast)
	})
}

// SQL gives the text to show, and to convert the question to a SQL question. Fixed
// values are literals and parameters are written as {{name}}.
//
// The SQL question has the same result if every parameter has a value: SQL cannot
// skip a filter. It must bind each {{name}} separately, even if the name repeats,
// and leave alone those inside quotes, also double ones.
func (q *Query) SQL() string {
	return q.write(q.conditions, "", func(s *subquery) string { return s.query.literal(s.values, q.FirstWeekday) }, func(o operand) string {
		switch {
		case o.parameter != "" && o.period && o.isEnd:
			return "{{" + o.parameter + ".end}}"
		case o.parameter != "" && o.period:
			return "{{" + o.parameter + ".start}}"
		case o.parameter != "":
			return "{{" + o.parameter + "}}"
		case o.period:
			return periodSQL(o.value, o.isEnd, q.FirstWeekday)
		}
		return o.literal
	})
}

func (q *Query) write(conditions []condition, gaps string, writeSource func(*subquery) string, writeOperand func(operand) string) string {
	var sql strings.Builder
	sql.WriteString(q.head)
	if q.source != nil {
		sql.WriteString("(\n" + writeSource(q.source) + "\n" + q.margin + ")" + q.joined)
	}
	line := "\n" + q.margin
	var ofRows, ofCohorts []condition
	for _, c := range conditions {
		if c.choosesCohorts {
			ofCohorts = append(ofCohorts, c)
		} else {
			ofRows = append(ofRows, c)
		}
	}
	add := func(parts []any) {
		for _, part := range parts {
			switch part := part.(type) {
			case string:
				sql.WriteString(part)
			case operand:
				sql.WriteString(writeOperand(part))
			}
		}
	}
	parts := where(ofRows, q.matchAny, line)
	if len(q.behind) > 0 {
		if len(parts) > 0 && q.matchAny {
			parts = append(append([]any{"("}, parts...), ")")
		}
		if len(parts) > 0 {
			parts = append(parts, line+"  AND ")
		}
		parts = append(parts, q.behind...)
	}
	if len(parts) > 0 {
		sql.WriteString(line + "WHERE ")
		add(parts)
	}
	sql.WriteString(q.tail)
	if len(ofCohorts) > 0 {
		sql.WriteString(line + "HAVING bool_or(")
		add(where(ofCohorts, q.matchAny, line))
		sql.WriteString(")")
	}
	sql.WriteString(gaps + q.end)
	add(q.after)
	return sql.String()
}

func (b *compiler) fail(part, format string, args ...any) {
	b.errors = append(b.errors, Error{Part: part, Message: fmt.Sprintf(format, args...)})
}

// failMissing is about something that the database no longer has, or never had.
func (b *compiler) failMissing(part, name string) {
	b.errors = append(b.errors, Error{Part: part, Message: "does not exist, or the connection cannot read it", missing: cut(name, 2*maxNameBytes+1)})
}

// tooMany also stops the work on a list that is too long.
func (b *compiler) tooMany(part string, count, limit int) bool {
	if count > limit {
		b.fail(part, "must have at most %d entries", limit)
	}
	return count > limit
}

// CheckSize refuses a definition that is too large, without a catalog. Compile checks the
// same.
func CheckSize(d Definition) Errors {
	b := &compiler{definition: d}
	b.checkPaths()
	b.tooMany("joins", len(d.Joins), maxJoins)
	b.tooMany("formulas", len(d.Formulas), maxFormulas)
	for i, f := range d.Formulas[:min(len(d.Formulas), maxFormulas)] {
		b.tooMany(fmt.Sprintf("formulas[%d].operands", i), len(f.Operands), maxFormulaOperands)
	}
	b.tooMany("columns", len(d.Columns), maxColumns)
	b.tooMany("filters", len(d.Filters), maxFilters)
	b.tooMany("sorts", len(d.Sorts), maxColumns)
	for i, f := range d.Filters[:min(len(d.Filters), maxFilters)] {
		b.tooMany(fmt.Sprintf("filters[%d].operands", i), len(f.Operands), maxOperands)
	}
	return b.errors
}

func (b *compiler) checkPaths() {
	bytes := 0
	count := func(f Field) {
		for _, key := range f.JSONPath {
			bytes += len(key)
		}
	}
	for _, f := range b.definition.Formulas {
		for _, o := range f.Operands {
			count(o.Field)
		}
	}
	for _, c := range b.definition.Columns {
		count(c.Field)
	}
	if b.definition.Box != nil {
		count(b.definition.Box.Field)
	}
	if b.definition.Histogram != nil {
		count(b.definition.Histogram.Field)
	}
	for _, f := range b.definition.Filters {
		count(f.Field)
	}
	if bytes > maxPathBytes {
		b.fail("json_path", "must have at most %d bytes in all columns, filters and formulas together", maxPathBytes)
	}
}

var parameterName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func (b *compiler) checkParameters() {
	if b.tooMany("parameters", len(b.definition.Parameters), maxParameters) {
		return
	}
	for i, p := range b.definition.Parameters {
		part := fmt.Sprintf("parameters[%d]", i)
		if !parameterName.MatchString(p.Name) || len(p.Name) > maxNameBytes {
			b.fail(part+".name", "must have at most %d letters, digits and underscores, and not start with a digit", maxNameBytes)
			continue
		}
		if _, exists := b.parameters[p.Name]; exists {
			b.fail(part+".name", "is already used")
			continue
		}
		switch p.Type {
		case ParameterText, ParameterNumber, ParameterBoolean, ParameterDate, ParameterTimestamp, ParameterPeriod:
		default:
			b.fail(part+".type", "is not a known type")
		}
		b.parameters[p.Name], b.several[p.Name] = p.Type, p.Multiple
	}
}

// checkName accepts what can name something in a result or a query.
func (b *compiler) checkName(part, name string) bool {
	switch {
	case name == "":
		b.fail(part, "is required")
	case len(name) > maxNameBytes:
		b.fail(part, "must be at most %d bytes long", maxNameBytes)
	case !utf8.ValidString(name) || strings.ContainsRune(name, 0):
		b.fail(part, "must be valid text without null characters")
	default:
		return true
	}
	return false
}

// from checks the source and the joins, and returns their lines of SQL. A relation
// that does not exist is known with a nil table, so that it is reported only once.
func (b *compiler) from() []string {
	d := b.definition
	schema, table := d.Source.place()
	lines := []string{b.relation("source", d.Source.Alias, schema, table, relation{explained: b.lacksSource()})}
	if d.Source.QuestionID != "" {
		lines[0] = " AS " + quoteIdentifier(d.Source.Alias) // Before version 16, PostgreSQL needs it.
	}
	if b.tooMany("joins", len(d.Joins), maxJoins) {
		return nil
	}
	for i := range d.Joins {
		join := &d.Joins[i]
		part := fmt.Sprintf("joins[%d]", i)
		left, connected := b.relations[join.LeftAlias]
		if !connected {
			b.fail(part+".left_alias", "must be the source or an earlier join")
		}
		keyword := "JOIN "
		switch join.Type {
		case JoinInner:
		case JoinLeft:
			keyword = "LEFT JOIN "
		default:
			b.fail(part+".type", "must be inner or left")
		}
		schema, table := join.place()
		if join.List != "" && (join.Schema != "" || join.Table != "") {
			b.fail(part+".list", "cannot be combined with a table")
		}
		line := b.relation(part, join.Alias, schema, table,
			relation{optional: left.optional || join.Type == JoinLeft, join: join})
		pairs := b.joinColumns(part, join, left.table, b.relations[join.Alias].table)
		lines = append(lines, keyword+line+" ON "+strings.Join(pairs, " AND "))
	}
	return lines
}

func (b *compiler) relation(part, alias, schema, table string, r relation) string {
	if b.checkName(part+".alias", alias) {
		if _, exists := b.relations[alias]; exists {
			b.fail(part+".alias", "is already used")
		}
	}
	// The catalog does not list these either. This is a second barrier. It does not know the
	// schemas of Plotgres that have another name, but the catalog recognises them.
	if schema == listSchema && part != "source" {
		if b.checkList(part+".list", table) {
			r.table = findTable(b.catalog, schema, table)
		}
	} else if schema == listSchema || strings.HasPrefix(schema, "pg_") || schema == "information_schema" || schema == "plotgres" {
		b.fail(part+".schema", "is not available in the query builder")
	} else if schema == "" && part != "source" { // Only the source can be a question.
		b.failMissing(part+".table", table)
	} else if r.table = findTable(b.catalog, schema, table); r.table == nil && !r.explained {
		b.failMissing(part+".table", schema+"."+table)
	}
	if _, exists := b.relations[alias]; !exists {
		b.relations[alias] = r
	}
	if schema == listSchema {
		return listSQL(table) + " AS " + quoteIdentifier(alias)
	}
	name := quoteIdentifier(schema) + "." + quoteIdentifier(table)
	if len(b.definition.Joins) > 0 && alias != table {
		name += " AS " + quoteIdentifier(alias)
	}
	return name
}

func (b *compiler) joinColumns(part string, join *Join, left, right *catalog.Table) []string {
	switch {
	case len(join.LeftColumns) == 0:
		b.fail(part+".left_columns", "must have at least one column")
		return nil
	case len(join.LeftColumns) != len(join.RightColumns):
		b.fail(part+".right_columns", "must have as many columns as the left side")
		return nil
	case b.tooMany(part+".left_columns", len(join.LeftColumns), maxJoinColumns) || left == nil || right == nil:
		return nil
	}
	var pairs []string
	for i := range join.LeftColumns {
		l, lok := findColumn(left, join.LeftColumns[i])
		if !lok {
			b.failMissing(fmt.Sprintf("%s.left_columns[%d]", part, i), left.Name+"."+join.LeftColumns[i])
		}
		r, rok := findColumn(right, join.RightColumns[i])
		if !rok {
			b.failMissing(fmt.Sprintf("%s.right_columns[%d]", part, i), right.Name+"."+join.RightColumns[i])
		}
		if lok && rok && !joinable(b.catalog, l, r) {
			b.fail(fmt.Sprintf("%s.right_columns[%d]", part, i), "has the type %s, which cannot be compared with %s", r.Type, l.Type)
		} else if lok && rok && collationsConflict(l, r) {
			b.fail(fmt.Sprintf("%s.right_columns[%d]", part, i), "has the collation %s, which cannot be compared with %s", r.Collation, l.Collation)
		}
		pairs = append(pairs, quoteIdentifier(join.LeftAlias)+"."+quoteIdentifier(join.LeftColumns[i])+
			" = "+quoteIdentifier(join.Alias)+"."+quoteIdentifier(join.RightColumns[i]))
	}
	return pairs
}

func findTable(c *catalog.Catalog, schema, table string) *catalog.Table {
	for i := range c.Schemas {
		if c.Schemas[i].Name != schema {
			continue
		}
		for j := range c.Schemas[i].Tables {
			if c.Schemas[i].Tables[j].Name == table {
				return &c.Schemas[i].Tables[j]
			}
		}
	}
	return nil
}

func findColumn(table *catalog.Table, name string) (catalog.Column, bool) {
	i := slices.IndexFunc(table.Columns, func(c catalog.Column) bool { return c.Name == name })
	if i < 0 {
		return catalog.Column{}, false
	}
	return table.Columns[i], true
}

// enforcesNotNull says that no row of the table can break a NOT NULL. PostgreSQL does
// not check foreign tables, which can be partitions unless the partitioned table has a
// unique key, and tables that inherit from this one can be without it.
func enforcesNotNull(table *catalog.Table) bool {
	switch table.Kind { //nolint:exhaustive // PostgreSQL checks the others.
	case catalog.KindForeignTable:
		return false
	case catalog.KindPartitionedTable:
		return len(table.PrimaryKey) > 0 || len(table.Unique) > 0
	default:
		return !table.HasChildren
	}
}

var arrayIndex = regexp.MustCompile(`^-?\d+$`)

// field checks a field and writes it as SQL.
func (b *compiler) field(part string, f Field) (expression, bool) {
	if f.Formula != "" {
		found, exists := b.formulas[f.Formula]
		switch {
		case !exists:
			b.fail(part+".formula", "does not exist in the question")
		case f.Alias != "" || f.Column != "" || len(f.JSONPath) > 0 || f.JSONType != "" || f.JSONLenient:
			b.fail(part+".formula", "cannot be combined with a column")
		case found != nil:
			return found.expression, true
		}
		return expression{}, false
	}
	r, exists := b.relations[f.Alias]
	if !exists {
		b.fail(part+".alias", "is not a table of the question")
	}
	if r.table == nil {
		return expression{}, false
	}
	column, exists := findColumn(r.table, f.Column)
	if !exists {
		b.failMissing(part+".column", r.table.Name+"."+f.Column)
		return expression{}, false
	}
	e := expression{
		sql:      quoteIdentifier(column.Name),
		name:     column.Name,
		t:        columnType(b.catalog, column),
		nullable: column.Nullable || r.optional || !enforcesNotNull(r.table),
	}
	if len(b.definition.Joins) > 0 {
		e.sql = quoteIdentifier(f.Alias) + "." + e.sql
	}
	if len(f.JSONPath) == 0 {
		if f.JSONType != "" {
			b.fail(part+".json_path", "is required to read a value as %s", f.JSONType)
			return expression{}, false
		}
		if f.JSONLenient {
			b.fail(part+".json_type", "is required to leave out what does not fit it")
			return expression{}, false
		}
		return e, true
	}

	if !e.t.hasJSONPath() {
		b.fail(part+".json_path", "needs a json or jsonb column")
		return expression{}, false
	}
	if b.tooMany(part+".json_path", len(f.JSONPath), maxPathLength) {
		return expression{}, false
	}
	for i, key := range f.JSONPath {
		if err := checkText(key); err != nil {
			b.fail(fmt.Sprintf("%s.json_path[%d]", part, i), "%v", err)
			return expression{}, false
		}
	}
	t, known := jsonTypes[f.JSONType]
	if !known {
		b.fail(part+".json_type", "must be text, number, boolean, date or timestamp")
		return expression{}, false
	}
	e.sql += jsonPathSQL(f.JSONPath)
	e.name, e.t, e.nullable = f.JSONPath[len(f.JSONPath)-1], t, true
	if f.JSONType == JSONText {
		return e, true
	}
	cast := t.name
	if f.JSONType == JSONTimestamp {
		cast = "timestamptz"
	}
	if f.JSONLenient {
		e.sql = "substring(" + e.sql + " FROM '" + fitting[f.JSONType] + "')::" + cast
	} else {
		e.sql = "(" + e.sql + ")::" + cast
	}
	return e, true
}

// fitting has a regular expression for each type, whose first group is a text that the
// cast to the type accepts. substring() returns null for everything else, so the cast
// cannot fail. PostgreSQL has functions for this only since version 16.
var fitting = map[JSONType]string{
	JSONNumber:    catalog.NumberPattern,
	JSONBoolean:   catalog.BooleanPattern,
	JSONDate:      catalog.DatePattern,
	JSONTimestamp: catalog.TimestampPattern,
}

// jsonPathSQL uses arrows, which only find keys, unless a number could be an index.
func jsonPathSQL(path []string) string {
	keys := make([]string, len(path))
	for i, key := range path {
		keys[i] = quoteLiteral(key)
	}
	if slices.ContainsFunc(path, arrayIndex.MatchString) {
		return " #>> ARRAY[" + strings.Join(keys, ", ") + "]"
	}
	last := len(keys) - 1
	sql := ""
	for _, key := range keys[:last] {
		sql += " -> " + key
	}
	return sql + " ->> " + keys[last]
}

func (b *compiler) filters() []condition {
	if b.tooMany("filters", len(b.definition.Filters), maxFilters) {
		return nil
	}
	var conditions []condition
	for i, f := range b.definition.Filters {
		part := fmt.Sprintf("filters[%d]", i)
		if f.Group < 0 || f.Group > maxFilters {
			b.fail(part+".group", "must be between 0 and %d", maxFilters)
			continue
		}
		e, ok := b.field(part, f.Field)
		if !ok {
			continue
		}
		if f.List != "" {
			chooses := b.definition.choosesCohorts(f.Field)
			if chooses {
				e.sql = firstTime // As below.
			}
			if parts, fits := b.listFilter(part, f, e); fits {
				conditions = append(conditions, condition{parts: parts, valueType: e.t, group: f.Group, choosesCohorts: chooses})
			}
			continue
		}
		if f.Match != "" {
			if b.checkTexts(part, f) {
				conditions = append(conditions, condition{parts: matchingSQL(e.sql, e.t, f), valueType: e.t, group: f.Group})
			}
			continue
		}
		options := e.t.operators()
		at := slices.IndexFunc(options, func(o OperatorOption) bool { return o.Operator == f.Operator })
		if at < 0 {
			b.fail(part+".operator", "does not fit the type of the column")
			continue
		}
		c := condition{parameter: f.Parameter, valueType: e.t, group: f.Group, choosesCohorts: b.definition.choosesCohorts(f.Field)}
		if c.choosesCohorts {
			e.sql = firstTime
		}
		if element, ok := e.t.elementType(); ok {
			c.valueType = element
		}
		if f.Parameter != "" {
			c.parameterType = b.parameters[f.Parameter]
			ok = b.checkFilterParameter(part, f, options[at])
		} else {
			ok = b.checkOperands(part, f, options[at], e.t, c.valueType)
		}
		if ok {
			c.parts = filterSQL(e.sql, e.t, f, c.parameterType)
			conditions = append(conditions, c)
		}
	}
	return conditions
}

// checkTexts is checkOperands for a filter with a Match.
func (b *compiler) checkTexts(part string, f Filter) bool {
	if len(f.Operands) == 0 || b.tooMany(part+".operands", len(f.Operands), maxOperands) {
		return false
	}
	for i, value := range f.Operands {
		if err := checkText(value); err != nil {
			b.fail(fmt.Sprintf("%s.operands[%d]", part, i), "%s", err)
			return false
		}
	}
	return true
}

func (b *compiler) checkFilterParameter(part string, f Filter, option OperatorOption) bool {
	t, exists := b.parameters[f.Parameter]
	switch {
	case !exists:
		b.fail(part+".parameter", "is not a parameter of the question")
	case len(option.ParameterTypes) == 0:
		b.fail(part+".parameter", "cannot be used with this operator")
	case option.Several && !b.several[f.Parameter]:
		b.fail(part+".parameter", "must be one that can have several values")
	case !option.Several && b.several[f.Parameter]:
		b.fail(part+".parameter", "can have several values, and this operator takes one")
	case !slices.Contains(option.ParameterTypes, t):
		b.fail(part+".parameter", "has the type %s, which does not fit the column", t)
	case len(f.Operands) > 0:
		b.fail(part+".operands", "must be empty when a parameter is used")
	default:
		return true
	}
	return false
}

func (b *compiler) checkOperands(part string, f Filter, option OperatorOption, t, operandType valueType) bool {
	count := len(f.Operands)
	wrong := ""
	switch option.Operands {
	case NoOperand:
		if count != 0 {
			wrong = "must be empty for this operator"
		}
	case OneOperand:
		if count != 1 {
			wrong = "needs one value"
		}
	case TwoOperands:
		if count != 2 {
			wrong = "needs two values"
		}
	case AnyOperands:
		if count == 0 {
			wrong = "needs at least one value"
		}
	}
	if wrong != "" {
		b.fail(part+".operands", "%s", wrong)
		return false
	}
	if b.tooMany(part+".operands", count, maxOperands) {
		return false
	}
	ok := true
	for i, value := range f.Operands {
		if f.Operator == InPeriod {
			if _, valid := parameters.PeriodBounds(value, parameters.Calendar{}); !valid {
				b.fail(fmt.Sprintf("%s.operands[%d]", part, i), "must be a period, such as last-7-days or 2026-01-01..2026-01-31")
				ok = false
			}
			continue
		}
		err := operandType.check(value)
		if err == nil && t.category == catalog.CategoryRange {
			// A range of integers contains no 1.5, and one of times no whole day.
			err = operandType.checkParameter(t.operators()[0].ParameterTypes[0], value)
		}
		if err != nil {
			b.fail(fmt.Sprintf("%s.operands[%d]", part, i), "%v", err)
			ok = false
		}
	}
	return ok
}

// sorts names the columns of the result, which PostgreSQL prefers to those of the
// tables. Names of results are unique.
func (b *compiler) sorts(names []string, nullable []bool) []string {
	if b.tooMany("sorts", len(b.definition.Sorts), maxColumns) {
		return nil
	}
	var order []string
	seen := map[int]bool{}
	for i, s := range b.definition.Sorts {
		part := fmt.Sprintf("sorts[%d].column", i)
		if s.Column < 0 || s.Column >= len(b.definition.Columns) {
			b.fail(part, "is not a column of the question")
			continue
		}
		if seen[s.Column] {
			b.fail(part, "is already sorted")
			continue
		}
		seen[s.Column] = true
		if len(b.errors) > 0 {
			continue // The names may be incomplete.
		}
		c := b.definition.Columns[s.Column]
		if c.Aggregate == "" {
			if e, _ := b.field(part, c.Field); !e.t.groupable() {
				b.fail(part, "cannot be sorted, because its type has no order")
				continue
			}
		}
		sql := quoteIdentifier(names[s.Column])
		if s.Descending {
			sql += " DESC"
			// PostgreSQL would put them first. Only where needed: an index on the column
			// cannot give this order.
			if nullable[s.Column] {
				sql += " NULLS LAST"
			}
		}
		order = append(order, sql)
	}
	return order
}
