package builder

import (
	"maps"
	"slices"

	"github.com/Sealos/plotgres/internal/catalog"
	"github.com/Sealos/plotgres/internal/lists"
)

// A list that somebody pasted is joined like a table, and a filter can keep what is in one of its columns. The SQL has
// {{list:name}} there, also what runs: whoever runs it puts the list in with parameters.ReadLists.

// listSchema is where the lists of a definition are in a catalog. No schema of a database can have this name.
const listSchema = "\x00lists"

// place is where a join finds its table in a catalog.
func (j Join) place() (schema, table string) {
	if j.List != "" {
		return listSchema, j.List
	}
	return j.Schema, j.Table
}

// ListNames returns the lists that a definition names, without those of the question that it reads.
func (d Definition) ListNames() []string {
	var names []string
	for _, j := range d.Joins {
		names = append(names, j.List)
	}
	for _, f := range d.Filters {
		names = append(names, f.List)
	}
	slices.Sort(names)
	return slices.DeleteFunc(slices.Compact(names), func(name string) bool { return name == "" })
}

// UsedLists returns the lists that a definition reads, also those of the questions that it reads.
func (d Definition) UsedLists() []lists.Known {
	var used []lists.Known
	for {
		for _, name := range d.ListNames() {
			known, ok := lists.ByName(d.Lists, name)
			// The same name is the same list everywhere: a private one is only used while the team has none with its name.
			if ok && !slices.ContainsFunc(used, func(other lists.Known) bool { return other.ID == known.ID }) {
				used = append(used, known)
			}
		}
		if d.Source.Nested == nil {
			return used
		}
		d = d.Source.Nested.Definition
	}
}

// ListTable returns a list like a table of a catalog, with the types of its columns.
func ListTable(list lists.Known) (catalog.Table, map[uint32]catalog.Type) {
	table, types := catalog.Table{Name: list.Name, Kind: catalog.KindView}, map[uint32]catalog.Type{}
	for i, c := range list.Columns {
		t := builtin[c.PostgreSQL()]
		types[t.oid] = catalog.Type{Category: t.category}
		table.Columns = append(table.Columns, catalog.Column{Name: c.Name, Position: int16(i + 1), Type: c.PostgreSQL(), TypeOID: t.oid, Nullable: true})
		if c.Unique {
			table.Unique = append(table.Unique, []string{c.Name})
		}
	}
	return table, types
}

// WithLists returns the catalog with the lists of a definition.
func WithLists(c *catalog.Catalog, d Definition) *catalog.Catalog {
	if len(d.Lists) == 0 {
		return c
	}
	next, schema := *c, catalog.Schema{Name: listSchema}
	next.Types = maps.Clone(c.Types)
	if next.Types == nil {
		next.Types = map[uint32]catalog.Type{}
	}
	for _, list := range d.Lists {
		table, types := ListTable(list)
		maps.Copy(next.Types, types)
		schema.Tables = append(schema.Tables, table)
	}
	next.Schemas = append(slices.Clone(c.Schemas), schema)
	return &next
}

// checkList says what is wrong with a list that is used at a part.
func (b *compiler) checkList(part, name string) bool {
	known, ok := lists.ByName(b.definition.Lists, name)
	switch {
	case !ok:
		b.fail(part, "%s does not exist on this connection, or you cannot see it", cut(name, maxNameBytes))
	case known.Problem() != "":
		b.fail(part, "%s %s", name, known.Problem())
	default:
		return true
	}
	return false
}

// listFilter checks a filter that compares a field with a column of a list, and writes it.
func (b *compiler) listFilter(part string, f Filter, e expression) (parts []any, ok bool) {
	switch {
	case f.Operator != In && f.Operator != NotIn:
		b.fail(part+".operator", "cannot be used with a list")
		return nil, false
	case len(f.Operands) > 0 || f.Parameter != "":
		b.fail(part+".operands", "must be empty when a list is used")
		return nil, false
	case !b.checkList(part+".list", f.List):
		return nil, false
	}
	column, exists := findColumn(findTable(b.catalog, listSchema, f.List), f.ListColumn)
	if !exists {
		b.fail(part+".list_column", "is not in the list %s. It has: %s", f.List, columnNames(b.definition.Lists, f.List))
		return nil, false
	}
	if !comparable(e.t, columnType(b.catalog, column)) {
		b.fail(part+".list_column", "has the type %s in the list, which cannot be compared with %s", column.Type, e.t.name)
		return nil, false
	}
	alias := quoteIdentifier(f.List)
	value := alias + "." + quoteIdentifier(column.Name)
	query := "(SELECT " + value + " FROM " + listSQL(f.List) + " AS " + alias
	if f.Operator == In {
		return []any{e.sql, " IN " + query + ")"}, true
	}
	// With an empty value in the list, NOT IN would match nothing.
	return []any{"(" + e.sql + " NOT IN " + query + " WHERE " + value + " IS NOT NULL) OR " + e.sql + " IS NULL)"}, true
}

func listSQL(name string) string { return "{{list:" + name + "}}" }

func columnNames(known []lists.Known, name string) string {
	list, _ := lists.ByName(known, name)
	names := ""
	for i, c := range list.Columns {
		if i > 0 {
			names += ", "
		}
		names += c.Name
	}
	return names
}

// comparable reports whether PostgreSQL can compare a value with one of a list, whose types are all built in.
func comparable(l, list valueType) bool {
	return l.category == list.category && l.groupable()
}

// IsAboutList reports whether a list is the problem.
func (e Error) IsAboutList() bool {
	names := partPattern.FindStringSubmatch(e.Part)
	return names != nil && (names[1] == "list" || names[1] == "list_column")
}
