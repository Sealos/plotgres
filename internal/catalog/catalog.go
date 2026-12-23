// Package catalog describes what a PostgreSQL role can read: schemas, tables,
// columns, types and the keys that connect them.
//
// Load reads the whole description from pg_catalog in three statements and one
// snapshot. It never counts, samples or locks tables. LoadMaterializedView and LoadJSONKeys answer
// about one object and run on request. Cache keeps one Catalog per connection.
//
// A Catalog encodes to the JSON the API returns. Fields marked optional are left
// out when they are empty, false or unknown:
//
//	{
//	  "loaded_at": "2026-01-31T12:00:00Z",
//	  "truncated": true,                      optional: too large, so incomplete
//	  "schemas": [{
//	    "name": "public",
//	    "comment": "...",                     optional
//	    "tables": [{
//	      "name": "orders",
//	      "kind": "table",                    see Kind
//	      "comment": "...",                   optional
//	      "estimated_rows": 1200,             optional: unknown until analyzed
//	      "columns": [{
//	        "name": "total",
//	        "position": 3,                    has gaps where columns were dropped
//	        "type": "numeric(10,2)",          with its schema, unless built in
//	        "type_oid": 1700,                 key in "types"
//	        "nullable": true,                 optional
//	        "collation": "\"C\"",             optional: unless it is that of the database
//	        "nondeterministic_collation": true, optional: see Column
//	        "comment": "...",                 optional
//	        "allowed": ["new", "paid"]        optional: what the conditions of the table list, see Column
//	      }],
//	      "foreign": {                        optional: see ForeignSource
//	        "server": "warehouse", "schema": "public", "table": "stock"
//	      },
//	      "has_children": true,               optional: see Table
//	      "some_columns": true,               optional: see Table
//	      "primary_key": ["id"],              optional
//	      "unique": [["code", "region"]],     optional; nulls can repeat
//	      "foreign_keys": [{                  optional
//	        "name": "orders_customer_fkey",
//	        "columns": ["customer_id"],
//	        "references": {"schema": "public", "table": "customers", "columns": ["id"]}
//	      }]
//	    }]
//	  }],
//	  "foreign_servers": [{                   optional: only for administrators
//	    "name": "warehouse", "host": "db.example.com", "port": "5432", "database": "stock"
//	  }],
//	  "types": {
//	    "1700": {
//	      "category": "number",               see Category
//	      "base": "public.age",               optional: what a domain is made of
//	      "innermost": "integer",             optional: type under all domains, see Type
//	      "element": "text",                  optional: category inside an array or range
//	      "element_type": "character varying", optional: type of these, see Type
//	      "values": ["new", "paid"],          optional: labels of an enum
//	      "allowed": ["new", "paid"]          optional: what the conditions of a domain list
//	    }
//	  }
//	}
//
// Names and comments come from the database and can contain anything, including
// markup. A key is listed only when the role can read all of its columns, on both
// sides of a foreign key. Partitions are left out when a table they belong to is
// listed. So are system schemas, the schema of Plotgres itself, and tables and
// views that belong to an extension: pg_stat_statements, for example, would show
// other people's SQL.
package catalog

import (
	"errors"
	"time"
)

// ErrNotFound means that an object does not exist, or that the role cannot read it.
var ErrNotFound = errors.New("not found in the database, or not readable by its role")

// Kind says what a Table is.
type Kind string

// The kinds of Table.
const (
	KindTable            Kind = "table"
	KindPartitionedTable Kind = "partitioned_table"
	KindView             Kind = "view"
	KindMaterializedView Kind = "materialized_view"
	KindForeignTable     Kind = "foreign_table"
)

// Catalog is everything the role of a connection can read. It is shared between
// callers of a Cache, so it must not be changed.
type Catalog struct {
	LoadedAt  time.Time       `json:"loaded_at"`
	Truncated bool            `json:"truncated,omitempty"`
	Schemas   []Schema        `json:"schemas"`
	Types     map[uint32]Type `json:"types"`
	// ForeignServers are those of the foreign tables, by name. An address is a detail of a
	// connection, so see ForEveryone.
	ForeignServers []ForeignServer `json:"foreign_servers,omitempty"`

	// size is the approximate memory use in bytes.
	size int
}

// ForEveryone returns the catalog without what only administrators may know.
func (c *Catalog) ForEveryone() *Catalog {
	public := *c
	public.ForeignServers = nil
	return &public
}

// ForeignServer is another database that postgres_fdw reads. A server can have more options,
// also secret ones, which are never read.
type ForeignServer struct {
	Name     string `json:"name"`
	Host     string `json:"host,omitempty"`
	Port     string `json:"port,omitempty"`
	Database string `json:"database,omitempty"`
}

// ForeignSource is what a foreign table shows. Schema and Table are its names in the other
// database, and empty if another wrapper than postgres_fdw reads it.
type ForeignSource struct {
	Server string `json:"server"`
	Schema string `json:"schema,omitempty"`
	Table  string `json:"table,omitempty"`
}

// Schema is a schema the role can use, even if it can read nothing inside.
type Schema struct {
	Name    string  `json:"name"`
	Comment string  `json:"comment,omitempty"`
	Tables  []Table `json:"tables"`
}

// Table is anything that can be selected from. EstimatedRows is the planner's
// estimate, or nil when PostgreSQL has none.
//
// HasChildren means that other tables inherit from this one. Selecting from it also
// returns their rows, for which its keys do not hold: a value of the primary key can
// appear more than once, and a join along a foreign key to it can multiply rows.
//
// SomeColumns means that the role may not read the table as a whole, so Columns can miss some.
type Table struct {
	Name          string         `json:"name"`
	Kind          Kind           `json:"kind"`
	Comment       string         `json:"comment,omitempty"`
	EstimatedRows *int64         `json:"estimated_rows,omitempty"`
	HasChildren   bool           `json:"has_children,omitempty"`
	SomeColumns   bool           `json:"some_columns,omitempty"`
	Foreign       *ForeignSource `json:"foreign,omitempty"`
	Columns       []Column       `json:"columns"`
	PrimaryKey    []string       `json:"primary_key,omitempty"`
	Unique        [][]string     `json:"unique,omitempty"`
	ForeignKeys   []ForeignKey   `json:"foreign_keys,omitempty"`

	// PartOf are the tables above it, whose rows include its own. The role cannot read them if it is a partition.
	PartOf []TableName `json:"-"`
}

// TableName names a table with its schema.
type TableName struct{ Schema, Name string }

// Column is a readable column. TypeOID is its key in Catalog.Types.
//
// Collation is quoted as in SQL, with its schema unless it is built in. It is empty for
// the default of the database, and for types without one. In a nondeterministic
// collation, different texts can be equal: a unique column can have only one of "a" and
// "A", while a unique column with another collation can have both.
//
// Allowed has all values that the column can have besides null, if a CHECK of the table lists them, as in
// status IN ('new', 'paid'). It is empty if there is the least doubt. Neither are there any for columns behind
// the 80th, or if they do not fit into a catalog. A list of the type is not repeated here.
type Column struct {
	Name                      string   `json:"name"`
	Position                  int16    `json:"position"`
	Type                      string   `json:"type"`
	TypeOID                   uint32   `json:"type_oid"`
	Nullable                  bool     `json:"nullable,omitempty"`
	Collation                 string   `json:"collation,omitempty"`
	NondeterministicCollation bool     `json:"nondeterministic_collation,omitempty"`
	Comment                   string   `json:"comment,omitempty"`
	Allowed                   []string `json:"allowed,omitempty"`
}

// ForeignKey pairs Columns with References.Columns, in order.
type ForeignKey struct {
	Name       string    `json:"name"`
	Columns    []string  `json:"columns"`
	References Reference `json:"references"`
}

// Reference is the target of a foreign key.
type Reference struct {
	Schema  string   `json:"schema"`
	Table   string   `json:"table"`
	Columns []string `json:"columns"`
}
