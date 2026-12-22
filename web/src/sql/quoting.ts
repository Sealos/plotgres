const set = (words: string) => new Set(words.split(" "));

// The keywords of PostgreSQL 18 that need quotes as a name, at least in some places.
const reserved = set(
  "all analyse analyze and any array as asc asymmetric both case cast check collate column constraint create current_catalog current_date current_role current_time current_timestamp current_user default deferrable desc distinct do else end except false fetch for foreign from grant group having in initially intersect into lateral leading limit localtime localtimestamp not null offset on only or order placing primary references returning select session_user some symmetric system_user table then to trailing true union unique user using variadic when where window with",
);
const joinsAndOperators = set(
  "authorization binary collation concurrently cross current_schema freeze full ilike inner is isnull join left like natural notnull outer overlaps right similar tablesample verbose",
);
const typesAndFunctions = set(
  "between bigint bit boolean char character coalesce dec decimal exists extract float greatest grouping inout int integer interval json json_array json_arrayagg json_exists json_object json_objectagg json_query json_scalar json_serialize json_table json_value least merge_action national nchar none normalize nullif numeric out overlay position precision real row setof smallint substring time timestamp treat trim values varchar xmlattributes xmlconcat xmlelement xmlexists xmlforest xmlnamespaces xmlparse xmlpi xmlroot xmlserialize xmltable",
);

/** A word that cannot be the alias of a table, so that it ends what comes before it. */
export function isReserved(word: string): boolean {
  return reserved.has(word) || joinsAndOperators.has(word);
}

export function quoteAlways(name: string): string {
  return `"${name.replaceAll('"', '""')}"`;
}

/** Quotes a name only if PostgreSQL would otherwise read it differently, as its quote_ident does. */
export function quoteName(name: string): string {
  return /^[a-z_][a-z0-9_$]*$/.test(name) && !isReserved(name) && !typesAndFunctions.has(name)
    ? name
    : quoteAlways(name);
}

/** How to write a table in a query. The schema "public" is found without its name. */
export function quoteTable(schema: string, table: string): string {
  return schema === "public" ? quoteName(table) : `${quoteName(schema)}.${quoteName(table)}`;
}
