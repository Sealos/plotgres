package builder

import (
	"regexp"
	"slices"

	"github.com/Sealos/plotgres/internal/catalog"
)

// valueType is the type of a field as far as SQL generation depends on it.
type valueType struct {
	category catalog.Category
	// name has no modifiers, for example "character varying". It is that of the type
	// under all domains.
	name string
	// Of what an array or range contains, also under all domains.
	element     catalog.Category
	elementName string
	values      []string
	domain      bool
	// nondeterministic is about the collation of the column.
	nondeterministic bool
}

// Names of types that need special treatment.
const (
	typeReal        = "real"
	typeDouble      = "double precision"
	typeNumeric     = "numeric"
	typeBigint      = "bigint"
	typeText        = "text"
	typeVarchar     = "character varying"
	typeCharacter   = "character"
	typeTimestamptz = "timestamp with time zone"
	typeTimetz      = "time with time zone"
	typeTimestamp   = "timestamp without time zone"
	typeTime        = "time without time zone"
)

var typeModifiers = regexp.MustCompile(`\(-?\d+(,-?\d+)?\)`)

func columnType(c *catalog.Catalog, column catalog.Column) valueType {
	t, ok := c.Types[column.TypeOID]
	if !ok {
		return valueType{category: catalog.CategoryOther}
	}
	name := typeModifiers.ReplaceAllString(column.Type, "")
	if t.Base != "" {
		name = t.Innermost
	}
	if name == "bpchar" {
		name = typeCharacter // PostgreSQL writes it like this without a length.
	}
	return valueType{
		category:    t.Category,
		name:        name,
		element:     t.Element,
		elementName: t.ElementType,
		values:      t.Values,
		domain:      t.Base != "",

		nondeterministic: column.NondeterministicCollation,
	}
}

var jsonTypes = map[JSONType]valueType{
	JSONText:      {category: catalog.CategoryText, name: typeText},
	JSONNumber:    {category: catalog.CategoryNumber, name: typeNumeric},
	JSONBoolean:   {category: catalog.CategoryBoolean, name: "boolean"},
	JSONDate:      {category: catalog.CategoryDate, name: "date"},
	JSONTimestamp: {category: catalog.CategoryTimestamp, name: typeTimestamptz},
}

// rangeElements maps the built-in ranges to the type of their bounds. PostgreSQL
// needs it to tell a value from a range.
var rangeElements = map[string]valueType{
	"int4range":      {category: catalog.CategoryNumber, name: "integer"},
	"int8range":      {category: catalog.CategoryNumber, name: "bigint"},
	"numrange":       {category: catalog.CategoryNumber, name: typeNumeric},
	"daterange":      {category: catalog.CategoryDate, name: "date"},
	"tsrange":        {category: catalog.CategoryTimestamp, name: "timestamp"},
	"tstzrange":      {category: catalog.CategoryTimestamp, name: typeTimestamptz},
	"int4multirange": {category: catalog.CategoryNumber, name: "integer"},
	"int8multirange": {category: catalog.CategoryNumber, name: "bigint"},
	"nummultirange":  {category: catalog.CategoryNumber, name: typeNumeric},
	"datemultirange": {category: catalog.CategoryDate, name: "date"},
	"tsmultirange":   {category: catalog.CategoryTimestamp, name: "timestamp"},
	"tstzmultirange": {category: catalog.CategoryTimestamp, name: typeTimestamptz},
}

// elementType is the type of what an array or range contains, or false if it cannot
// be filtered by one value.
func (t valueType) elementType() (valueType, bool) {
	if t.category == catalog.CategoryRange {
		element, ok := rangeElements[t.name]
		return element, ok
	}
	element := valueType{category: t.element, name: t.elementName, values: t.values}
	switch element.category { //nolint:exhaustive // The default covers the others.
	case catalog.CategoryNumber, catalog.CategoryText, catalog.CategoryBoolean, catalog.CategoryDate,
		catalog.CategoryUUID, catalog.CategoryEnum, catalog.CategoryNetwork, catalog.CategoryTime:
		return element, t.category == catalog.CategoryArray
	default: // The same time can be written in many ways, so an exact match rarely helps.
		return valueType{}, false
	}
}

func (t valueType) isFloat() bool { return t.name == typeReal || t.name == typeDouble }

// groupable reports whether values can be compared for equality and order.
func (t valueType) groupable() bool {
	category := t.category
	if category == catalog.CategoryArray {
		category = t.element
	}
	return category != catalog.CategoryJSON && category != catalog.CategoryOther && category != ""
}

// OperandCount says how many operands an operator takes.
type OperandCount string

// The numbers of operands. An operator with one can use a parameter, and one with many a parameter with several values.
const (
	NoOperand   OperandCount = "none"
	OneOperand  OperandCount = "one"
	TwoOperands OperandCount = "two"
	AnyOperands OperandCount = "many" // At least one.
)

// OperatorOption is an operator that fits a type. ParameterTypes lists the
// parameters that can give its operand.
type OperatorOption struct {
	Operator       Operator        `json:"operator"`
	Operands       OperandCount    `json:"operands"`
	ParameterTypes []ParameterType `json:"parameter_types,omitempty"`
	// Several means that such a parameter needs to have several values.
	Several bool `json:"several,omitempty"`
	// KeepsEmpty means that rows without a value match.
	KeepsEmpty bool `json:"keeps_empty,omitempty"`
}

// AggregateOption is an aggregate that fits a type, with the window functions that
// can follow it.
type AggregateOption struct {
	Aggregate       Aggregate        `json:"aggregate"`
	WindowFunctions []WindowFunction `json:"window_functions,omitempty"`
}

// Options is what can be done with a field. The labels of an enum are in the
// catalog.
type Options struct {
	Operators   []OperatorOption  `json:"operators"`
	Aggregates  []AggregateOption `json:"aggregates"`
	TimeBuckets []TimeBucket      `json:"time_buckets,omitempty"`
	// Sortable also means that the field can form groups.
	Sortable bool `json:"sortable,omitempty"`
	// JSONPath means that a path into the column can be chosen.
	JSONPath bool `json:"json_path,omitempty"`
	// EachElement means that the elements of the arrays can form groups.
	EachElement bool `json:"each_element,omitempty"`
}

// OptionsForColumn lists what can be done with a column of the catalog.
func OptionsForColumn(c *catalog.Catalog, column catalog.Column) Options {
	return columnType(c, column).options()
}

// OptionsForTables lists what can be done with the columns of the tables in a
// definition, by the OID of their type. It leaves out tables that do not exist.
func OptionsForTables(c *catalog.Catalog, d Definition) map[uint32]Options {
	found := map[uint32]Options{}
	add := func(schema, name string) {
		table := findTable(c, schema, name)
		if table == nil {
			return
		}
		for _, column := range table.Columns {
			if _, known := found[column.TypeOID]; !known {
				found[column.TypeOID] = OptionsForColumn(c, column)
			}
		}
	}
	add(d.Source.place())
	for _, join := range d.Joins[:min(len(d.Joins), maxJoins)] {
		add(join.Schema, join.Table)
	}
	return found
}

// OptionsForJSON lists what can be done with a value inside a json or jsonb column.
func OptionsForJSON(t JSONType) Options { return jsonTypes[t].options() }

// JSONTypes lists the types that a value inside a json or jsonb column can be read as.
func JSONTypes() []JSONType {
	return []JSONType{JSONText, JSONNumber, JSONBoolean, JSONDate, JSONTimestamp}
}

// OptionsForRows lists the aggregates that need no field.
func OptionsForRows() []AggregateOption {
	return []AggregateOption{{Count, []WindowFunction{RunningTotal, Change, ChangePercent, PercentOfTotal, PercentOfPeriod, Rank}}}
}

func (t valueType) options() Options {
	return Options{
		Operators:   t.operators(),
		Aggregates:  t.aggregates(),
		TimeBuckets: t.timeBuckets(),
		Sortable:    t.groupable(),
		JSONPath:    t.hasJSONPath(),
		EachElement: t.category == catalog.CategoryArray && t.groupable(),
	}
}

func (t valueType) hasJSONPath() bool {
	return t.category == catalog.CategoryJSON || t.category == catalog.CategoryJSONB
}

func (t valueType) operators() []OperatorOption {
	var operators []Operator
	comparisons := []Operator{Less, LessOrEqual, Greater, GreaterOrEqual, Between}
	operandType := t
	switch t.category {
	case catalog.CategoryNumber, catalog.CategoryTime, catalog.CategoryInterval:
		operators = append([]Operator{Equals, NotEquals, In, NotIn}, comparisons...)
	case catalog.CategoryDate:
		operators = append([]Operator{InPeriod, Equals, NotEquals, In, NotIn}, comparisons...)
	case catalog.CategoryTimestamp:
		operators = append([]Operator{InPeriod, Equals, NotEquals}, comparisons...)
	case catalog.CategoryText:
		operators = []Operator{Equals, NotEquals, In, NotIn, Contains, NotContains, StartsWith, EndsWith}
	case catalog.CategoryUUID, catalog.CategoryEnum, catalog.CategoryNetwork:
		operators = []Operator{Equals, NotEquals, In, NotIn}
	case catalog.CategoryBoolean:
		operators = []Operator{Equals, NotEquals}
	case catalog.CategoryArray, catalog.CategoryRange:
		if element, ok := t.elementType(); ok {
			operators, operandType = []Operator{Includes, NotIncludes}, element
		}
	case catalog.CategoryJSON, catalog.CategoryJSONB, catalog.CategoryBinary, catalog.CategoryOther:
	}

	options := make([]OperatorOption, 0, len(operators)+2)
	for _, operator := range append(operators, IsEmpty, IsNotEmpty) {
		option := OperatorOption{Operator: operator, Operands: OneOperand}
		switch operator { //nolint:exhaustive // The default covers the others.
		case In, NotIn:
			option.Operands, option.Several = AnyOperands, true
			option.ParameterTypes = operandType.parameterTypes(false)
		case InPeriod:
			option.ParameterTypes = []ParameterType{ParameterPeriod}
		case Between:
			option.Operands = TwoOperands
		case IsEmpty, IsNotEmpty:
			option.Operands = NoOperand
		default:
			option.ParameterTypes = operandType.parameterTypes(t.category == catalog.CategoryRange)
		}
		option.KeepsEmpty = slices.Contains([]Operator{NotEquals, NotIn, NotContains, NotIncludes, IsEmpty}, operator)
		options = append(options, option)
	}
	return options
}

// parameterTypes leaves out a date where a point in time is needed.
func (t valueType) parameterTypes(exactTime bool) []ParameterType {
	switch t.category { //nolint:exhaustive // The default covers the others.
	case catalog.CategoryNumber:
		return []ParameterType{ParameterNumber}
	case catalog.CategoryBoolean:
		return []ParameterType{ParameterBoolean}
	case catalog.CategoryDate:
		return []ParameterType{ParameterDate}
	case catalog.CategoryTimestamp:
		if exactTime {
			return []ParameterType{ParameterTimestamp}
		}
		return []ParameterType{ParameterDate, ParameterTimestamp}
	default:
		return []ParameterType{ParameterText}
	}
}

func (t valueType) aggregates() []AggregateOption {
	options := []AggregateOption{{Aggregate: Count}}
	if t.groupable() {
		options = append(options, AggregateOption{Aggregate: CountDistinct})
	}
	summable := t.category == catalog.CategoryNumber || t.category == catalog.CategoryInterval
	if summable {
		options = append(options, AggregateOption{Aggregate: Sum}, AggregateOption{Aggregate: Average})
	}
	switch t.category { //nolint:exhaustive // The others have none in PostgreSQL 14.
	case catalog.CategoryNumber, catalog.CategoryInterval, catalog.CategoryText, catalog.CategoryDate,
		catalog.CategoryTime, catalog.CategoryTimestamp, catalog.CategoryNetwork:
		options = append(options, AggregateOption{Aggregate: Minimum}, AggregateOption{Aggregate: Maximum})
	case catalog.CategoryEnum:
		// PostgreSQL has no min and max for a domain over an enum.
		if !t.domain {
			options = append(options, AggregateOption{Aggregate: Minimum}, AggregateOption{Aggregate: Maximum})
		}
	}

	for i := range options {
		counts := options[i].Aggregate == Count || options[i].Aggregate == CountDistinct
		// Distinct values of two groups can be the same, so they do not add up.
		additive := options[i].Aggregate == Count || options[i].Aggregate == Sum
		if additive {
			options[i].WindowFunctions = append(options[i].WindowFunctions, RunningTotal)
		}
		if counts || summable {
			options[i].WindowFunctions = append(options[i].WindowFunctions, Change)
		}
		isNumber := counts || t.category == catalog.CategoryNumber
		if isNumber {
			options[i].WindowFunctions = append(options[i].WindowFunctions, ChangePercent)
		}
		if additive && isNumber {
			options[i].WindowFunctions = append(options[i].WindowFunctions, PercentOfTotal, PercentOfPeriod)
		}
		if counts || summable {
			options[i].WindowFunctions = append(options[i].WindowFunctions, Rank)
		}
	}
	return options
}

func (t valueType) timeBuckets() []TimeBucket {
	if t.category == catalog.CategoryTimestamp {
		return []TimeBucket{Hour, Day, Week, Month, Quarter, Year}
	}
	if t.category == catalog.CategoryDate {
		return []TimeBucket{Day, Week, Month, Quarter, Year}
	}
	return nil
}
