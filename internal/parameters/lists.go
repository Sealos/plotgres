package parameters

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/server"
)

// List is what a person pasted, as SQL reads it. It is written {{list:name}} in the place of a table. PostgreSQL gets each
// column as one bound array, and only the names of the columns are in the SQL, in quotes.
type List struct {
	Name    string
	Columns []ListColumn
	// Values has an array for each column, all of the same length, see ListValues. It is nil if only the columns are known,
	// which is enough to say what SQL means but not to run it.
	Values []string
}

// ListColumn is a column of a list. Its type is Text, Integer, Number, Date, Timestamp or Boolean.
type ListColumn struct {
	Name string `json:"name"`
	Type Type   `json:"type"`
	// Unique is whether no two rows have the same value in it.
	Unique bool `json:"unique"`
}

// PostgreSQL returns what its type is called in PostgreSQL. It is empty for a type that no list can have.
func (c ListColumn) PostgreSQL() string {
	return map[Type]string{Text: "text", Integer: "bigint", Number: "numeric", Date: "date", Timestamp: "timestamp without time zone", Boolean: "boolean"}[c.Type]
}

// bound is what the array of a column is cast to. It has the schema, because somebody else can have a type or a domain with the
// same name in the search path of the role.
func (c ListColumn) bound() string {
	return "pg_catalog." + map[Type]string{Text: "text", Integer: "int8", Number: "numeric", Date: "date", Timestamp: "timestamp", Boolean: "bool"}[c.Type] + "[]"
}

// ValidListColumn reports whether a column of a list can have this name. It is the only part of a list that people choose and
// that is in the text of SQL. In quotes, everything would be fine there. Without what could end a string, a mistake about where
// strings begin does no harm either.
func ValidListColumn(name string) bool {
	return name != "" && len(name) <= maxNameLength && utf8.ValidString(name) &&
		!strings.ContainsFunc(name, func(r rune) bool { return r == '\'' || r == '\\' || unicode.IsControl(r) })
}

// isSafe is for a list from the database of Plotgres, which somebody could have changed.
func (l List) isSafe() bool {
	return validName.MatchString(l.Name) && !slices.ContainsFunc(l.Columns, func(c ListColumn) bool { return !ValidListColumn(c.Name) || c.PostgreSQL() == "" })
}

// ListValues writes the cells of a column as PostgreSQL gets them. nil is NULL.
func ListValues(cells []*string) string {
	var out strings.Builder
	out.WriteByte('{')
	for i, cell := range cells {
		if i > 0 {
			out.WriteByte(',')
		}
		if cell == nil {
			out.WriteString("NULL")
			continue
		}
		out.WriteByte('"') // So that no text is taken for NULL or for a part of the array.
		_, _ = arrayEscaper.WriteString(&out, *cell)
		out.WriteByte('"')
	}
	out.WriteByte('}')
	return out.String()
}

// relation is the list as an item of FROM, whose values begin after so many others.
//
// It is a join in parentheses, because that is the only one that has names for its columns and can have an alias behind it but
// needs none: a subquery without one is an error before version 16. What it joins has one row and no column.
//
// Everything has its schema: the search path belongs to the role, and whoever may create a function there would get the values.
func (l List) relation(before int) string {
	arrays, names := make([]string, len(l.Columns)), make([]string, len(l.Columns))
	for i, c := range l.Columns {
		arrays[i] = fmt.Sprintf("pg_catalog.unnest($%d::%s)", before+i+1, c.bound())
		names[i] = pgx.Identifier{c.Name}.Sanitize()
	}
	return fmt.Sprintf("((SELECT) AS %s CROSS JOIN ROWS FROM (%s) AS %s (%s))",
		pgx.Identifier{"plotgres_" + l.Name}.Sanitize(), strings.Join(arrays, ", "), pgx.Identifier{l.Name}.Sanitize(), strings.Join(names, ", "))
}

func (l List) value(column int) *string {
	if l.Values == nil {
		return nil
	}
	return &l.Values[column]
}

// Lists are those that somebody may use, by their names.
type Lists map[string]List

func (l Lists) bytes(names []string) (sum int) {
	for _, name := range names {
		for _, value := range l[name].Values {
			sum += len(value)
		}
	}
	return sum
}

// check makes sure that these can be read.
func (l Lists) check(names []string) error {
	for _, name := range names {
		list, known := l[name]
		if !known || len(list.Values) != len(list.Columns) {
			return UnknownList(name)
		}
		if !list.isSafe() {
			return server.Invalid("invalid_list", fmt.Sprintf("The list %s has a column whose name cannot be used. Replace the list by pasting it again.", name))
		}
	}
	return nil
}

// UnknownList is the error for a list that does not exist, or that the user may not know about: both look the same.
func UnknownList(name string) error {
	return server.Invalid("unknown_list", fmt.Sprintf("There is no list called %s on this connection, or you cannot see it.", name))
}

// WithLists returns the template with the lists that it can read.
func (t Template) WithLists(lists Lists) Template {
	t.lists = lists
	return t
}

// ReadLists puts lists into SQL that Plotgres made and that reads them as {{list:name}}. Their values come after those
// that the statement has.
func ReadLists(s Statement, lists Lists) (Statement, error) {
	if !strings.Contains(s.SQL, "{{") {
		return s, nil
	}
	t := Template{sql: s.SQL, lists: lists}
	t.read()
	t.places = slices.DeleteFunc(t.places, func(p place) bool { return !p.isList })
	t.parts = nil
	if err := lists.check(t.ListNames); err != nil {
		return Statement{}, err
	}
	size := lists.bytes(t.ListNames)
	for _, value := range s.Values {
		if value != nil {
			size += len(*value)
		}
	}
	if size > maxBoundBytes {
		return Statement{}, errTooLarge(size)
	}
	// The values before have no names, as in every statement that is not from a template.
	return t.write(Statement{Values: s.Values, TellsGaps: s.TellsGaps, names: make([]string, len(s.Values))}, nil, true), nil
}
