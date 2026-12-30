// Package builder turns the definition of a visual question into PostgreSQL SQL.
//
// Compile checks a Definition against the catalog of a connection. The result can
// be run, with every value bound as a parameter, or shown and converted to a SQL
// question, with {{name}} for parameters. Both forms come from the same text.
//
// # Meaning of a question
//
//   - A row has to match all filters, or with MatchAny one of them. Filters with the same
//     Group count as one, for which it is the other way round. A filter whose parameter has no
//     value is skipped, and so is a group of which nothing is left.
//   - "Is not", "is none of", "does not contain" and "does not include" keep rows
//     without a value: a customer without a country is not from Italy. SQL alone
//     would drop them. Every other filter except "is empty" drops them.
//   - Text comparison is that of the column, so usually exact. Contains, starts with and
//     ends with ignore case, and have no special characters. They do not ignore more,
//     such as accents, even if the collation of the column does.
//   - A date compared with a column that also has a time means the whole day, in the
//     time zone of the session. "Until 31 January" includes that evening. Where clocks
//     go back at midnight, as in Cuba, the repeated hour before it is filtered as part of
//     the day before, but is in the time bucket of the new day.
//   - If a column has an aggregate, the columns without one form the groups.
//   - The sum of integers never overflows, and their average has decimals. The sum of
//     no values is empty, not zero.
//   - Time buckets of a "timestamp with time zone" begin at midnight in the time zone
//     of the session, also when daylight saving changes. Weeks begin on Monday. When
//     clocks go back, the repeated hour gives two buckets.
//   - Descending sorts put empty values last, as ascending ones do.
//   - A jsonb path yields text, which is cast to the chosen type. Numbers stored as
//     text therefore work. If the field is JSONLenient, a value that does not fit the type,
//     such as "n/a" as a number, is empty. Otherwise it fails the query: that is how
//     questions from before version 0.3.0 work, whose SQL must not change.
//   - EachElement puts a row into the group of every element of its array, as often as the
//     element is there. Rows with an empty array or without one are in no group.
//
// # Formulas
//
// A formula is worked out for each row, from the left to the right: 2 plus 3 times 4 is 20. The SQL has
// parentheses where PostgreSQL would do it differently.
//
//   - Whole numbers and decimal ones give a numeric: nothing overflows, and 1 divided by 2 is 0.5. If one of them is a
//     real or a double precision, the result is a double precision, with its rounding.
//   - Dividing by zero gives an empty value, and does not stop the query.
//   - If one value is empty, the result is, unless EmptyAsZero is set for it.
//   - A formula in an aggregate is worked out first: the sum of price times quantity is the revenue. To calculate with
//     sums, use the question as the source of another one.
//
// # Window functions
//
// They work on the result of an aggregate, before the row limit.
//
//   - A running total and a change are ordered by the time bucket, and separate for
//     each combination of the other groups.
//   - Periods without rows are not in the result. A running total is still right for
//     the periods that are. A change compares only with the period right before: the SQL
//     checks its date. If that one is not in the result, the change is empty, as it is for the
//     first period.
//   - Rows without a time form a group of their own, which comes after the last period.
//     It has no change, because no period comes before it. Its running total is that of
//     all rows, with and without a time: the column ends at the total, and rows that miss
//     a time do not go unnoticed. The running totals of the periods leave them out.
//   - A percent of total is the share of all groups together, also of the one without a
//     time, so the shares add up to 100. It is empty if the total is zero. A percent of
//     period is the same among the rows of one period.
//   - A change in percent is of the size of the earlier value, so that it is positive if
//     the value grew, also from below zero. It is empty if the earlier value is zero.
//   - A rank is 1 for the largest value. Equal values have the same rank, and the next one
//     leaves a gap. With a time bucket and other groups, each period has its own ranks. An
//     empty value has no rank.
//
// # Periods without rows
//
// With FillPeriods, the result also has the periods without rows between two that have some,
// if the second one is at most 1,000 periods after the first, for each combination of the other
// groups. If all periods and groups together are more than a million, none is added. So one
// wrong date changes nothing for the others. Counts and sums are zero in an added period,
// because nothing was added up, and other aggregates are empty. The window functions see
// these periods. If some are missing, Statement.TellsGaps has the result say so, and no
// change goes over them. Without a sort, the result is sorted by the period. FillPeriods
// does nothing unless exactly one column has a time bucket and another one an aggregate.
//
// # Cohorts
//
// A definition with a Cohort has no columns. It counts who comes back, as described there.
//
// # Boxes
//
// A definition with a Box has a row for each group, with the quartiles of a number, as described there.
//
// # Histograms
//
// A definition with a Histogram counts how often numbers occur, in groups of equal width, as described there.
//
// # Questions as a source
//
// The SQL of a source that is a question stands in the place of the table, as a subquery. Its columns have the names and the
// types that it returns, and are used like those of a table. Its parameters have their defaults. Its row limit
// counts, and gives a warning. Without one, its order means nothing here, so it is left out.
//
// # Lists
//
// A list that somebody pasted can be joined like a table, and a filter can keep the rows whose value is in one of its columns,
// or is not. In the SQL it is {{list:name}}, which package parameters replaces with bound values. An empty value in a list is
// equal to nothing.
//
// # Safety
//
// Names are quoted, and values never become part of the SQL that runs. The path in a
// jsonb column is a name, and is written as a quoted literal. A number in a formula is written as
// it is, after a check that it has only digits, a point and a minus: PostgreSQL would take two
// parameters in the same expression for different ones, and could not group by it. Tables are always
// written with their schema. Functions and operators are not, which keeps the SQL
// readable: PostgreSQL finds them through the search_path of the connection's role. A
// citext column therefore compares like text, with case, if the schema of the extension
// is not in that search_path.
package builder

import "github.com/Sealos/plotgres/internal/lists"

// Definition is a visual question. It maps to the builder tables of
// docs/domain-model.md: slices are child tables, and the index is the position.
// Every text field may be empty where that is documented.
type Definition struct {
	Source Source `json:"source"`
	Joins  []Join `json:"joins,omitempty"`
	// Formulas can use those before them.
	Formulas []Formula `json:"formulas,omitempty"`
	Columns  []Column  `json:"columns"`
	Filters  []Filter  `json:"filters,omitempty"`
	// MatchAny keeps the rows that match one of the filters, and not only those that match all.
	MatchAny bool   `json:"match_any,omitempty"`
	Sorts    []Sort `json:"sorts,omitempty"`
	// RowLimit is zero for no limit besides the one of the connection.
	RowLimit int `json:"row_limit,omitempty"`
	// FillPeriods adds the periods of the only time bucket that have no rows, see above.
	FillPeriods bool `json:"fill_periods,omitempty"`
	// Cohort is there in place of columns, sorts and a limit.
	Cohort *Cohort `json:"cohort,omitempty"`
	// Box is there in place of calculations, sorts and a limit. The definition then has the column of the groups, or none.
	Box *Box `json:"box,omitempty"`
	// Histogram is there in place of columns, sorts and a limit.
	Histogram *Histogram `json:"histogram,omitempty"`

	Parameters []Parameter `json:"parameters,omitempty"`

	// Lists are those that joins and filters name, as whoever asks may use them. One that is missing here does not exist for
	// them. A definition from outside cannot have it.
	Lists []lists.Known `json:"-"`

	// Behind asks for the rows behind a part of the result in place of it. It is nil in a question that is saved.
	Behind *Behind `json:"-"`
	// Comparison asks how a part of the result changed, in the same way.
	Comparison *Comparison `json:"-"`
}

// Source is the first table, or another question. An alias names one use of a table in the
// question, so that the same table can be joined again.
type Source struct {
	Alias  string `json:"alias"`
	Schema string `json:"schema,omitempty"`
	Table  string `json:"table,omitempty"`
	// QuestionID is there in place of a table.
	QuestionID string `json:"question_id,omitempty"`
	// Nested is that question, as whoever asks may see it. It is nil if they may not, or if it does not exist: both
	// have to look the same. A definition from outside cannot have it.
	Nested *Nested `json:"-"`
}

// Nested is a question that another one reads like a table. What it returns is what it returns on its own, with the
// defaults of its parameters.
type Nested struct {
	Name       string
	Definition Definition
	// Values are the defaults, for those that have one.
	Values map[string][]string
	// Problem is why it cannot be read, as the end of a sentence that begins with its name.
	Problem string
}

// JoinType is how a table is joined.
type JoinType string

// The join types.
const (
	JoinInner JoinType = "inner"
	JoinLeft  JoinType = "left"
)

// Join adds a table. LeftAlias is the source or an earlier join. LeftColumns and
// RightColumns are pairs, which must all be equal. With the name of a List, there is no table.
type Join struct {
	Type         JoinType `json:"type"`
	LeftAlias    string   `json:"left_alias"`
	Alias        string   `json:"alias"`
	Schema       string   `json:"schema"`
	Table        string   `json:"table"`
	LeftColumns  []string `json:"left_columns"`
	RightColumns []string `json:"right_columns"`
	List         string   `json:"list,omitempty"`
}

// JSONType is the type a value at a JSON path is read as.
type JSONType string

// The JSON types. A timestamp without an offset is in the time zone of the session.
const (
	JSONText      JSONType = "text"
	JSONNumber    JSONType = "number"
	JSONBoolean   JSONType = "boolean"
	JSONDate      JSONType = "date"
	JSONTimestamp JSONType = "timestamp"
)

// Field is a column of a table, or a value inside a json or jsonb column. JSONPath
// holds keys, or indexes of arrays, and goes together with JSONType. JSONLenient makes a
// value that does not fit the type empty. With the name of a Formula, there is nothing else.
type Field struct {
	Alias    string   `json:"alias,omitempty"`
	Column   string   `json:"column,omitempty"`
	JSONPath []string `json:"json_path,omitempty"`
	JSONType JSONType `json:"json_type,omitempty"`

	JSONLenient bool `json:"json_lenient,omitempty"`

	Formula string `json:"formula,omitempty"`
}

// Aggregate summarises the rows of a group.
type Aggregate string

// The aggregates.
const (
	Count         Aggregate = "count"
	CountDistinct Aggregate = "count_distinct"
	Sum           Aggregate = "sum"
	Average       Aggregate = "average"
	Minimum       Aggregate = "minimum"
	Maximum       Aggregate = "maximum"
)

// TimeBucket rounds a time down.
type TimeBucket string

// The time buckets.
const (
	Hour    TimeBucket = "hour"
	Day     TimeBucket = "day"
	Week    TimeBucket = "week"
	Month   TimeBucket = "month"
	Quarter TimeBucket = "quarter"
	Year    TimeBucket = "year"
)

// WindowFunction compares the result of an aggregate with other groups.
type WindowFunction string

// The window functions.
const (
	RunningTotal   WindowFunction = "running_total"
	Change         WindowFunction = "change"
	PercentOfTotal WindowFunction = "percent_of_total"

	ChangePercent   WindowFunction = "change_percent"
	PercentOfPeriod WindowFunction = "percent_of_period"
	Rank            WindowFunction = "rank"
)

// Column is a column of the result. It has at most one of TimeBucket, Aggregate and
// EachElement, which forms a group for each element of an array.
// Count without a field counts rows. An empty Label gives a name made from the rest.
type Column struct {
	Field
	TimeBucket     TimeBucket     `json:"time_bucket,omitempty"`
	EachElement    bool           `json:"each_element,omitempty"`
	Aggregate      Aggregate      `json:"aggregate,omitempty"`
	WindowFunction WindowFunction `json:"window_function,omitempty"`
	Label          string         `json:"label,omitempty"`
}

// Operator is the comparison of a filter.
type Operator string

// The operators. Includes is for the elements of arrays and the values in ranges.
const (
	Equals         Operator = "equals"
	NotEquals      Operator = "not_equals"
	In             Operator = "in"
	NotIn          Operator = "not_in"
	Less           Operator = "less"
	LessOrEqual    Operator = "less_or_equal"
	Greater        Operator = "greater"
	GreaterOrEqual Operator = "greater_or_equal"
	Between        Operator = "between"
	// InPeriod takes one period, such as last-7-days, as package parameters describes them.
	InPeriod    Operator = "in_period"
	Contains    Operator = "contains"
	NotContains Operator = "not_contains"
	StartsWith  Operator = "starts_with"
	EndsWith    Operator = "ends_with"
	Includes    Operator = "includes"
	NotIncludes Operator = "not_includes"
	IsEmpty     Operator = "is_empty"
	IsNotEmpty  Operator = "is_not_empty"
)

// Filter keeps the rows that match. An operator that takes one operand can take it
// from a parameter instead, and In and NotIn from one with several values. IsEmpty means that there is no value, and does not match
// an empty text.
//
// Operands are written the same for every server: true and false, 12.5, 2026-01-31,
// 2026-01-31T08:30:00+01:00, 08:30, 3 days.
type Filter struct {
	Field
	Operator  Operator `json:"operator"`
	Operands  []string `json:"operands,omitempty"`
	Parameter string   `json:"parameter,omitempty"`
	// List and ListColumn are in the place of operands, for In and NotIn: the values of a column of a list.
	List       string `json:"list,omitempty"`
	ListColumn string `json:"list_column,omitempty"`
	// Group is the same number for filters that belong together, or zero.
	Group int `json:"group,omitempty"`
	// Match is only for lists of values, which this server makes itself. A definition from outside cannot have it.
	Match Match `json:"-"`
}

// Match is another way to compare, which takes every text for a column of every type.
type Match string

const (
	// MatchText is for In and Contains. They compare the text that PostgreSQL returns for a value.
	MatchText Match = "text"
	// MatchLoosely is for In. A text that the type can hold is compared as Equals does, and any other one as a text.
	MatchLoosely Match = "loosely"
)

// Sort orders the result by one of its columns. Column is an index of
// Definition.Columns.
type Sort struct {
	Column     int  `json:"column"`
	Descending bool `json:"descending,omitempty"`
}

// ParameterType is the type of a question's parameter.
type ParameterType string

// The parameter types.
const (
	ParameterText      ParameterType = "text"
	ParameterNumber    ParameterType = "number"
	ParameterBoolean   ParameterType = "boolean"
	ParameterDate      ParameterType = "date"
	ParameterTimestamp ParameterType = "timestamp"
	ParameterPeriod    ParameterType = "period"
)

// Parameter is what the builder needs to know of a parameter of the question.
type Parameter struct {
	Name string        `json:"name"`
	Type ParameterType `json:"type"`
	// Multiple is whether it can have several values, for In and NotIn.
	Multiple bool `json:"multiple,omitempty"`
	// Values are those of the answer that somebody goes on from. Only Steps and Compare look at them.
	Values []string `json:"-"`
}
