package questions

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/catalog"
	"github.com/Sealos/plotgres/internal/lists"
	"github.com/Sealos/plotgres/internal/parameters"
)

// Source is what a question asks its database for, as far as it matters for the tables that it reads. This is the
// only place that knows it: if a question gets another way to read data, such as another question that it starts from, it
// belongs here.
type Source struct {
	query catalog.Query
	// tables are those that a built question names.
	tables []catalog.Relation
	// stored is why it is not known of which tables the stored result has rows.
	stored catalog.Doubt
}

// SourceOf is what reads these tables, and nothing else.
func SourceOf(tables ...catalog.Relation) Source {
	names := make([]string, len(tables))
	for i, t := range tables {
		names[i] = pgx.Identifier{t.Schema, t.Name}.Sanitize()
	}
	return Source{query: catalog.Query{Ways: parameters.Plain("SELECT 1 FROM " + strings.Join(names, ", "))}, tables: tables}
}

// FindSources returns what questions ask. It does not look at who may see them, so the caller does.
func FindSources(ctx context.Context, db access.DB, ids []string) (map[string]Source, error) {
	found := make(map[string]Source, len(ids))
	if len(ids) == 0 {
		return found, nil
	}
	var (
		id   string
		kind Kind
		sql  *string
	)
	// Those of the team are enough: what is private is on no public link.
	shared, err := lists.Shared(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	rows, _ := db.Query(ctx, "SELECT id::text, kind, sql FROM plotgres.questions WHERE id = ANY ($1::uuid[])", ids)
	_, err = pgx.ForEachRow(rows, []any{&id, &kind, &sql}, func() error {
		source := Source{}
		if kind == KindSQL && sql != nil {
			template, err := parameters.Parse(*sql)
			if err != nil { // An older version accepted it. It fails when it runs too.
				source.query.Ways = parameters.Plain(*sql)
			} else {
				source.query.Ways = template.WithLists(shared[id]).Ways()
			}
		}
		found[id] = source
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find what questions ask: %w", err)
	}
	// The builder calls nothing but functions of PostgreSQL, so its tables say it all.
	var table catalog.Relation
	// Those of the questions that they read belong to them.
	rows, _ = db.Query(ctx, `
		WITH RECURSIVE part (question_id, id) AS (
			SELECT id, id FROM unnest($1::uuid[]) AS id
			UNION
			SELECT part.question_id, b.source_question_id FROM part JOIN plotgres.builder_sources b ON b.question_id = part.id WHERE b.source_question_id IS NOT NULL)
		SELECT part.question_id::text, schema_name, table_name FROM part JOIN plotgres.builder_sources b ON b.question_id = part.id WHERE table_name IS NOT NULL
		UNION
		SELECT part.question_id::text, schema_name, table_name FROM part JOIN plotgres.builder_joins j ON j.question_id = part.id WHERE table_name IS NOT NULL
		ORDER BY 1, 2, 3`, ids)
	_, err = pgx.ForEachRow(rows, []any{&id, &table.Schema, &table.Name}, func() error {
		source, ok := found[id]
		if !ok {
			return nil // It was created since.
		}
		source.tables = append(source.tables, table)
		found[id] = source
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find the tables of built questions: %w", err)
	}
	for id, source := range found {
		if len(source.tables) > 0 {
			found[id] = SourceOf(source.tables...)
		}
	}
	return found, addStored(ctx, db, found)
}

// addStored adds what is in the results that are stored: people see that until the next run, whatever the query would read
// now. The conditions are those of results.Service.Find, except that a result from another day counts too.
func addStored(ctx context.Context, db access.DB, found map[string]Source) error {
	var (
		id      string
		doubt   *string
		oids    []uint32
		schemas []string
		names   []string
	)
	rows, _ := db.Query(ctx, `
		SELECT q.id::text, r.tables_doubt, coalesce(t.oids, '{}'), coalesce(t.schemas, '{}'), coalesce(t.names, '{}')
		FROM plotgres.questions q
		JOIN plotgres.connections c ON c.id = q.connection_id
		JOIN plotgres.question_results r ON r.question_id = q.id AND r.completed_at IS NOT NULL
			AND r.query_version = q.query_version AND r.connection_id = c.id AND r.source_version = c.source_version
		CROSS JOIN LATERAL (
			SELECT array_agg(relation_id ORDER BY relation_id) AS oids, array_agg(schema_name ORDER BY relation_id) AS schemas, array_agg(table_name ORDER BY relation_id) AS names
			FROM plotgres.question_result_tables WHERE result_id = r.id
		) t
		WHERE q.id = ANY ($1::uuid[]) AND EXISTS (SELECT FROM plotgres.question_schedules s WHERE s.question_id = q.id)`, slices.Collect(maps.Keys(found)))
	_, err := pgx.ForEachRow(rows, []any{&id, &doubt, &oids, &schemas, &names}, func() error {
		source := found[id]
		switch {
		case doubt == nil:
			source.stored = catalog.DoubtStored
		case catalog.Doubt(*doubt) == catalog.DoubtTooMany:
			source.stored = catalog.DoubtTooMany // The next run finds as many.
		case catalog.Doubt(*doubt) != catalog.NoDoubt:
			source.stored = catalog.DoubtStored
		}
		for i, oid := range oids {
			source.query.Kept = append(source.query.Kept, catalog.KeptRelation{OID: oid, Schema: schemas[i], Name: names[i]})
		}
		found[id] = source
		return nil
	})
	if err != nil {
		return fmt.Errorf("find the tables of stored results: %w", err)
	}
	return nil
}

// TableReader finds out what queries read. It is the Service of the package catalog.
type TableReader interface {
	Reads(r *http.Request, connectionID string, queries []catalog.Query, age time.Duration) ([]catalog.Reads, error)
	Load(r *http.Request, connectionID string) (*catalog.Catalog, error)
}

// ReadsOf tells which tables questions of one connection read, by their identifiers, as the database said within age. The
// caller checks what the user may know of that.
func ReadsOf(r *http.Request, tables TableReader, connectionID string, sources map[string]Source, age time.Duration) (map[string]catalog.Reads, error) {
	ids, queries := slices.Sorted(maps.Keys(sources)), make([]catalog.Query, 0, len(sources))
	for _, id := range ids {
		queries = append(queries, sources[id].query)
	}
	reads, err := tables.Reads(r, connectionID, queries, age)
	if err != nil {
		return nil, err
	}
	found := make(map[string]catalog.Reads, len(ids))
	for i, id := range ids {
		answer := reads[i]
		if answer.Doubt != catalog.NoDoubt {
			for _, table := range sources[id].tables { // Its definition still names them.
				isKnown := slices.ContainsFunc(answer.Relations, func(r catalog.Relation) bool { return r.Schema == table.Schema && r.Name == table.Name })
				if !isKnown {
					answer.Relations = append(slices.Clone(answer.Relations), table)
				}
			}
		}
		if answer.Doubt == catalog.NoDoubt {
			answer.Doubt = sources[id].stored
		}
		found[id] = answer
	}
	return found, nil
}
