package catalog

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// Category groups types that accept the same filters and aggregates.
type Category string

// The categories. CategoryOther promises nothing, not even equality.
const (
	CategoryNumber    Category = "number"
	CategoryText      Category = "text"
	CategoryBoolean   Category = "boolean"
	CategoryDate      Category = "date"
	CategoryTime      Category = "time"
	CategoryTimestamp Category = "timestamp"
	CategoryInterval  Category = "interval"
	CategoryUUID      Category = "uuid"
	CategoryJSON      Category = "json"
	CategoryJSONB     Category = "jsonb"
	CategoryBinary    Category = "binary"
	CategoryNetwork   Category = "network"
	CategoryEnum      Category = "enum"
	CategoryArray     Category = "array"
	CategoryRange     Category = "range"
	CategoryOther     Category = "other"
)

// Type describes a column type. A domain has the category, element and values of
// the type under it, which is Base. That can be a domain too: Innermost is the first type
// below that is none. ElementType is the same for what an array or range contains. Both
// are written like Column.Type, but without modifiers such as a length. A NOT NULL of the domain is not reported anywhere, because its
// columns can still contain nulls, for example in a view with an outer join.
type Type struct {
	Category    Category `json:"category"`
	Base        string   `json:"base,omitempty"`
	Innermost   string   `json:"innermost,omitempty"`
	Element     Category `json:"element,omitempty"`
	ElementType string   `json:"element_type,omitempty"`
	Values      []string `json:"values,omitempty"`
}

var builtinCategories = map[uint32]Category{
	pgtype.Int2OID:        CategoryNumber,
	pgtype.Int4OID:        CategoryNumber,
	pgtype.Int8OID:        CategoryNumber,
	pgtype.Float4OID:      CategoryNumber,
	pgtype.Float8OID:      CategoryNumber,
	pgtype.NumericOID:     CategoryNumber,
	pgtype.TextOID:        CategoryText,
	pgtype.VarcharOID:     CategoryText,
	pgtype.BPCharOID:      CategoryText,
	pgtype.NameOID:        CategoryText,
	pgtype.BoolOID:        CategoryBoolean,
	pgtype.DateOID:        CategoryDate,
	pgtype.TimeOID:        CategoryTime,
	pgtype.TimetzOID:      CategoryTime,
	pgtype.TimestampOID:   CategoryTimestamp,
	pgtype.TimestamptzOID: CategoryTimestamp,
	pgtype.IntervalOID:    CategoryInterval,
	pgtype.UUIDOID:        CategoryUUID,
	pgtype.JSONOID:        CategoryJSON,
	pgtype.JSONBOID:       CategoryJSONB,
	pgtype.ByteaOID:       CategoryBinary,
	pgtype.InetOID:        CategoryNetwork,
	pgtype.CIDROID:        CategoryNetwork,
}

// firstUserOID is the first OID PostgreSQL gives to objects created after initdb.
const firstUserOID = 16384

// typesSQL also returns the types that the requested ones are made of. Fixed-size
// types such as point have a typelem without being arrays. An enum has one row per
// label, so that a huge one need not fit in memory.
const typesSQL = `
WITH RECURSIVE used(oid) AS (
	SELECT unnest($1::oid[])
	UNION
	SELECT part.oid
	FROM used
	JOIN pg_type t ON t.oid = used.oid
	LEFT JOIN pg_range r ON t.oid IN (r.rngtypid, r.rngmultitypid)
	CROSS JOIN LATERAL (VALUES
		(t.typbasetype), (CASE WHEN t.typcategory = 'A' THEN t.typelem END), (r.rngsubtype)
	) part(oid)
	WHERE part.oid <> 0
)
SELECT t.oid, format_type(t.oid, NULL), t.typtype::text, t.typcategory::text, t.typbasetype,
	CASE WHEN t.typbasetype <> 0 THEN format_type(t.typbasetype, t.typtypmod) ELSE '' END,
	coalesce(CASE WHEN t.typcategory = 'A' THEN t.typelem ELSE r.rngsubtype END, 0),
	e.enumlabel::text
FROM used
JOIN pg_type t ON t.oid = used.oid
LEFT JOIN pg_range r ON t.oid IN (r.rngtypid, r.rngmultitypid)
LEFT JOIN pg_enum e ON e.enumtypid = t.oid
ORDER BY t.oid, e.enumsortorder`

// rawType is a type as typesSQL reads it.
type rawType struct {
	oid      uint32
	name     string // without modifiers
	kind     string
	category string
	base     uint32
	baseName string
	element  uint32
	labels   []string
}

type typeSet struct {
	types      map[uint32]rawType
	labelBytes int
	truncated  bool
}

// loadTypes keeps labels of enums up to a total size. An enum that does not fit,
// and those after it, have none, because a part would look like all of them.
func loadTypes(ctx context.Context, conn *pgconn.PgConn, oids []uint32, maxLabelBytes int) (*typeSet, error) {
	set := &typeSet{types: map[uint32]rawType{}}
	var row rawType
	var label *string
	var enumBytes int
	err := readCatalog(ctx, conn, typesSQL,
		[]any{&row.oid, &row.name, &row.kind, &row.category, &row.base, &row.baseName, &row.element, &label},
		func() error {
			t, known := set.types[row.oid]
			if !known {
				t, enumBytes = row, 0
			}
			if label != nil && !set.truncated {
				bytes := stringBytes + len(*label)
				if set.labelBytes+bytes > maxLabelBytes {
					set.truncated = true
					set.labelBytes -= enumBytes
					t.labels = nil
				} else {
					set.labelBytes += bytes
					enumBytes += bytes
					t.labels = append(t.labels, *label)
				}
			}
			set.types[row.oid] = t
			return nil
		}, oids)
	if err != nil {
		return nil, fmt.Errorf("read types: %w", err)
	}
	return set, nil
}

// resolve describes a type. One that was dropped in the meantime is "other".
func (s *typeSet) resolve(oid uint32) Type {
	t := s.types[oid]
	switch {
	case t.base != 0:
		resolved := s.resolve(t.base)
		resolved.Base, resolved.Innermost = t.baseName, s.innermost(oid)
		return resolved
	case t.kind == "e":
		return Type{Category: CategoryEnum, Values: t.labels}
	case t.element != 0:
		element := s.resolve(t.element)
		category := CategoryArray
		if t.kind != "b" {
			category = CategoryRange
		}
		return Type{Category: category, Element: element.Category, ElementType: s.innermost(t.element), Values: element.Values}
	}
	if category, ok := builtinCategories[oid]; ok {
		return Type{Category: category}
	}
	// Such as citext.
	if t.kind == "b" && t.category == "S" && oid >= firstUserOID {
		return Type{Category: CategoryText}
	}
	return Type{Category: CategoryOther}
}

// innermost names the type under all domains, or the type itself if it is not one.
func (s *typeSet) innermost(oid uint32) string {
	for s.types[oid].base != 0 {
		oid = s.types[oid].base
	}
	return s.types[oid].name
}
