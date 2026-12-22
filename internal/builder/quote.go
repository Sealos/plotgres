package builder

import (
	"regexp"
	"slices"
	"strings"
)

var plainIdentifier = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// keywords are those of PostgreSQL 14 to 18 that cannot name everything without
// quotes. A test compares them with the server.
var keywords = strings.Fields(`
	all analyse analyze and any array as asc asymmetric authorization between bigint
	binary bit boolean both case cast char character check coalesce collate collation
	column concurrently constraint create cross current_catalog current_date current_role
	current_schema current_time current_timestamp current_user dec decimal default
	deferrable desc distinct do else end except exists extract false fetch float for
	foreign freeze from full grant greatest group grouping having ilike in initially inner
	inout int integer intersect interval into is isnull join json json_array json_arrayagg
	json_exists json_object json_objectagg json_query json_scalar json_serialize json_table
	json_value lateral leading least left like limit localtime localtimestamp merge_action
	national natural nchar none normalize not notnull null nullif numeric offset on only or
	order out outer overlaps overlay placing position precision primary real references
	returning right row select session_user setof similar smallint some substring symmetric
	system_user table tablesample then time timestamp to trailing treat trim true union
	unique user using values varchar variadic verbose when where window with xmlattributes
	xmlconcat xmlelement xmlexists xmlforest xmlnamespaces xmlparse xmlpi xmlroot
	xmlserialize xmltable`)

// quoteIdentifier quotes a name only if it needs it, as PostgreSQL's quote_ident does.
func quoteIdentifier(name string) string {
	if plainIdentifier.MatchString(name) {
		if _, found := slices.BinarySearch(keywords, name); !found {
			return name
		}
	}
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// quoteLiteral quotes a text. A backslash needs the E form, which means the same
// whatever standard_conforming_strings is set to.
func quoteLiteral(value string) string {
	quoted := "'" + strings.ReplaceAll(value, "'", "''") + "'"
	if strings.Contains(value, `\`) {
		return "E" + strings.ReplaceAll(quoted, `\`, `\\`)
	}
	return quoted
}
