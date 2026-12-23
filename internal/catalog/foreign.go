package catalog

import (
	"context"
	"fmt"
	"slices"

	engine "github.com/Sealos/plotgres/internal/query"
)

// foreignSQL says where foreign tables lead. It names each option that it reads, because
// options can hold secrets.
var foreignSQL = `
SELECT f.ftrelid, s.srvname::text, w.fdwname = 'postgres_fdw',
	coalesce(` + engine.TableOption("schema_name") + `, n.nspname::text),
	coalesce(` + engine.TableOption("table_name") + `, c.relname::text),
	coalesce(` + engine.ServerOption("host") + `, ` + engine.ServerOption("hostaddr") + `, ''),
	coalesce(` + engine.ServerOption("port") + `, '5432'),
	coalesce(` + engine.ServerOption("dbname") + `, '')
FROM pg_foreign_table f
JOIN pg_class c ON c.oid = f.ftrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_foreign_server s ON s.oid = f.ftserver
JOIN pg_foreign_data_wrapper w ON w.oid = s.srvfdw
WHERE f.ftrelid = ANY ($1::oid[])
ORDER BY s.srvname, f.ftrelid`

// foreign adds to each foreign table where it leads.
func (l *loader) foreign(ctx context.Context) error {
	var tables []uint32
	for oid, at := range l.locations {
		if l.table(at).Kind == KindForeignTable {
			tables = append(tables, oid)
		}
	}
	if len(tables) == 0 {
		return nil
	}
	var (
		oid        uint32
		isPostgres bool
		source     ForeignSource
		server     ForeignServer
	)
	err := readCatalog(ctx, l.conn, foreignSQL, []any{
		&oid, &server.Name, &isPostgres, &source.Schema, &source.Table, &server.Host, &server.Port, &server.Database,
	}, func() error {
		found := ForeignSource{Server: l.intern(server.Name)}
		if isPostgres {
			found.Schema, found.Table = l.intern(source.Schema), l.intern(source.Table)
		}
		if !l.reserve(tableBytes+len(source.Table), l.limit) {
			return nil
		}
		l.table(l.locations[oid]).Foreign = &found
		known := slices.ContainsFunc(l.catalog.ForeignServers, func(s ForeignServer) bool { return s.Name == server.Name })
		if isPostgres && !known {
			l.catalog.ForeignServers = append(l.catalog.ForeignServers, server)
		}
		return nil
	}, tables)
	if err != nil {
		return fmt.Errorf("read foreign tables: %w", err)
	}
	return nil
}
