package catalog

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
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
// the type under it.
type Type struct {
	Category Category `json:"category"`
	Base     string   `json:"base,omitempty"`
	Element  Category `json:"element,omitempty"`
	Values   []string `json:"values,omitempty"`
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
// types such as point have a typelem without being arrays.
const typesSQL = `
WITH RECURSIVE used(oid) AS (
	SELECT pg_catalog.unnest($1::pg_catalog.oid[])
	UNION
	SELECT part.oid
	FROM used
	JOIN pg_catalog.pg_type t ON t.oid = used.oid
	LEFT JOIN pg_catalog.pg_range r ON t.oid IN (r.rngtypid, r.rngmultitypid)
	CROSS JOIN LATERAL (VALUES
		(t.typbasetype), (CASE WHEN t.typcategory = 'A' THEN t.typelem END), (r.rngsubtype)
	) part(oid)
	WHERE part.oid <> 0
)
SELECT t.oid, t.typtype::text, t.typcategory::text, t.typnotnull, t.typbasetype,
	CASE WHEN t.typbasetype <> 0 THEN pg_catalog.format_type(t.typbasetype, t.typtypmod) ELSE '' END,
	coalesce(CASE WHEN t.typcategory = 'A' THEN t.typelem ELSE r.rngsubtype END, 0),
	ARRAY(
		SELECT e.enumlabel::text FROM pg_catalog.pg_enum e
		WHERE e.enumtypid = t.oid ORDER BY e.enumsortorder
	)
FROM used
JOIN pg_catalog.pg_type t ON t.oid = used.oid
LEFT JOIN pg_catalog.pg_range r ON t.oid IN (r.rngtypid, r.rngmultitypid)`

// rawType is a row of typesSQL.
type rawType struct {
	oid      uint32
	kind     string
	category string
	notNull  bool
	base     uint32
	baseName string
	element  uint32
	labels   []string
}

type typeSet map[uint32]rawType

func loadTypes(ctx context.Context, conn *pgconn.PgConn, oids []uint32) (typeSet, error) {
	rows, err := query(ctx, conn, typesSQL, oids)
	if err != nil {
		return nil, err
	}
	set := make(typeSet)
	var t rawType
	_, err = pgx.ForEachRow(rows,
		[]any{&t.oid, &t.kind, &t.category, &t.notNull, &t.base, &t.baseName, &t.element, &t.labels},
		func() error {
			set[t.oid] = t
			t.labels = nil // Otherwise the next row could reuse the array.
			return nil
		})
	if err != nil {
		return nil, fmt.Errorf("read types: %w", err)
	}
	return set, nil
}

// resolve describes a type. One that was dropped in the meantime is "other".
func (s typeSet) resolve(oid uint32) Type {
	t := s[oid]
	switch {
	case t.base != 0:
		resolved := s.resolve(t.base)
		resolved.Base = t.baseName
		return resolved
	case t.kind == "e":
		return Type{Category: CategoryEnum, Values: t.labels}
	case t.element != 0:
		element := s.resolve(t.element)
		category := CategoryArray
		if t.kind != "b" {
			category = CategoryRange
		}
		return Type{Category: category, Element: element.Category, Values: element.Values}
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

// notNull reports whether a domain, or one under it, refuses nulls.
func (s typeSet) notNull(oid uint32) bool {
	for oid != 0 {
		t := s[oid]
		if t.notNull {
			return true
		}
		oid = t.base
	}
	return false
}
