package questions

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/catalog"
	"github.com/Sealos/plotgres/internal/parameters"
)

// Source is what a question asks its database for, as far as it matters for the tables that it reads. This is the
// only place that knows it: if a question gets another way to read data, such as another question that it starts from, it
// belongs here.
type Source struct {
	// ways is the query as catalog.LoadReads takes it.
	ways []string
	// tables are those that a built question names.
	tables []catalog.Relation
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
	rows, _ := db.Query(ctx, "SELECT id::text, kind, sql FROM plotgres.questions WHERE id = ANY ($1::uuid[])", ids)
	_, err := pgx.ForEachRow(rows, []any{&id, &kind, &sql}, func() error {
		source := Source{}
		if kind == KindSQL && sql != nil {
			template, err := parameters.Parse(*sql)
			if err != nil { // An older version accepted it. It fails when it runs too.
				source.ways = []string{*sql}
			} else {
				source.ways = template.Ways()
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
	rows, _ = db.Query(ctx, `
		SELECT question_id::text, schema_name, table_name FROM plotgres.builder_sources WHERE question_id = ANY ($1::uuid[])
		UNION
		SELECT question_id::text, schema_name, table_name FROM plotgres.builder_joins WHERE question_id = ANY ($1::uuid[])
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
			names := make([]string, len(source.tables))
			for i, t := range source.tables {
				names[i] = pgx.Identifier{t.Schema, t.Name}.Sanitize()
			}
			source.ways = []string{"SELECT 1 FROM " + strings.Join(names, ", ")}
			found[id] = source
		}
	}
	return found, nil
}

// TableReader finds out what queries read. It is the Service of the package catalog.
type TableReader interface {
	Reads(r *http.Request, connectionID string, queries [][]string) ([]catalog.Reads, error)
	Load(r *http.Request, connectionID string) (*catalog.Catalog, error)
}

// ReadsOf tells which tables questions of one connection read, by their identifiers. The caller checks what the user
// may know of that.
func ReadsOf(r *http.Request, tables TableReader, connectionID string, sources map[string]Source) (map[string]catalog.Reads, error) {
	ids, queries := make([]string, 0, len(sources)), make([][]string, 0, len(sources))
	for id, source := range sources {
		ids, queries = append(ids, id), append(queries, source.ways)
	}
	reads, err := tables.Reads(r, connectionID, queries)
	if err != nil {
		return nil, err
	}
	found := make(map[string]catalog.Reads, len(ids))
	for i, id := range ids {
		answer := reads[i]
		if len(answer.Relations) == 0 && answer.Doubt != catalog.NoDoubt {
			answer.Relations = sources[id].tables // Its definition still names them.
		}
		found[id] = answer
	}
	return found, nil
}
