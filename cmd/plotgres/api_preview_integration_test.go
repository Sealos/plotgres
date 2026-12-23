//go:build integration

package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

func TestPreviewOfTables(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	parsed, err := url.Parse(a.data.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	a.execData(`
		CREATE SCHEMA "My ""Data""";
		CREATE TABLE "My ""Data"""."Größe; DROP" ("select" int, "a""b" text, hidden text);
		INSERT INTO "My ""Data"""."Größe; DROP" SELECT i, 'x', 'secret' FROM generate_series(1, 250) i;
		GRANT USAGE ON SCHEMA "My ""Data""" TO ` + a.reader + `;
		GRANT SELECT ("select", "a""b") ON "My ""Data"""."Größe; DROP" TO ` + a.reader + `;
		CREATE VIEW "some" AS SELECT 1 AS n UNION ALL SELECT 2;
		CREATE TABLE parts (n int) PARTITION BY RANGE (n);
		CREATE TABLE parts_1 PARTITION OF parts FOR VALUES FROM (0) TO (10);
		CREATE TABLE parts_2 PARTITION OF parts FOR VALUES FROM (10) TO (20);
		INSERT INTO parts VALUES (1), (11);
		CREATE MATERIALIZED VIEW filled AS SELECT 7 AS n;
		CREATE MATERIALIZED VIEW unfilled AS SELECT 7 AS n WITH NO DATA;
		CREATE TABLE nothing (n int);
		CREATE TABLE secrets (n int);
		GRANT SELECT ON "some", parts, filled, unfilled, nothing TO ` + a.reader)
	// A table on another server, which is this one.
	a.execData(`
		CREATE EXTENSION postgres_fdw;
		CREATE SERVER far FOREIGN DATA WRAPPER postgres_fdw OPTIONS (dbname '` + strings.TrimPrefix(parsed.Path, "/") + `');
		CREATE USER MAPPING FOR ` + a.reader + ` SERVER far OPTIONS (user '` + a.reader + `', password_required 'false');
		CREATE FOREIGN TABLE foreign_parts (n int) SERVER far OPTIONS (table_name 'parts');
		GRANT SELECT ON foreign_parts TO ` + a.reader)
	connection := a.connection()
	editor := a.person("Editor", server.RoleEditor)
	a.grant(connection, editor, access.Explore) // Without the right to write SQL.
	preview := func(schema, table string) result {
		t.Helper()
		return parse(t, editor.send("POST", "/api/connections/"+connection+"/preview", object{"schema": schema, "table": table}).want(http.StatusOK).body)
	}
	names := func(r result) string {
		var names []string
		for _, column := range r.columns {
			names = append(names, column["name"].(string))
		}
		return strings.Join(names, ",")
	}

	got := preview(`My "Data"`, "Größe; DROP")
	if names(got) != `select,a"b` || len(got.rows) != 100 || got.failure() != nil {
		t.Errorf("columns %s, %d rows, then %v", names(got), len(got.rows), got.last)
	}
	entry := editor.history("/api/executions")[0]
	if entry["kind"] != "builder" || entry["status"] != "succeeded" || entry["row_count"] != 100.0 ||
		entry["sql"] != "SELECT \"select\", \"a\"\"b\"\nFROM \"My \"\"Data\"\"\".\"Größe; DROP\"\nLIMIT 100" {
		t.Errorf("the history has %v", entry)
	}
	for table, rows := range map[string]int{"some": 2, "parts": 2, "filled": 1, "nothing": 0, "foreign_parts": 2} {
		if got := preview("public", table); len(got.rows) != rows || names(got) != "n" || got.failure() != nil {
			t.Errorf("%s: columns %s, %d rows, then %v", table, names(got), len(got.rows), got.last)
		}
	}
	if failure := preview("public", "unfilled").failure(); failure["code"] != "view_not_filled" {
		t.Errorf("a materialized view without data gives %v", failure)
	}

	path := "/api/connections/" + connection + "/preview"
	for _, missing := range []object{{"schema": "public", "table": "secrets"}, {"schema": "public", "table": "no"}, {"schema": "pg_catalog", "table": "pg_authid"}, {}} {
		editor.send("POST", path, missing).wantError(http.StatusUnprocessableEntity, "invalid_definition")
	}
	// The schema in memory is older than this table, and then newer than what is there.
	a.execData("DROP TABLE nothing; CREATE TABLE nothing (other int); GRANT SELECT ON nothing TO " + a.reader)
	if got := preview("public", "nothing"); names(got) != "other" {
		t.Errorf("after a change the columns are %s, then %v", names(got), got.last)
	}
	// The limits of the connection count.
	a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "row_limit", 10)).want(http.StatusOK)
	if got := preview(`My "Data"`, "Größe; DROP"); len(got.rows) != 10 || got.last["truncated"] != true {
		t.Errorf("%d rows, then %v", len(got.rows), got.last)
	}
	a.grant(connection, editor, access.View)
	editor.send("POST", path, object{"schema": "public", "table": "some"}).wantError(http.StatusForbidden, "forbidden")
}

func TestPreviewEndsWithItsRequest(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData("CREATE VIEW slow AS SELECT pg_sleep(60)::text AS n; GRANT SELECT ON slow TO " + a.reader)
	connection := a.connection()
	response := a.admin.start(t.Context(), "POST", "/api/connections/"+connection+"/preview", object{"schema": "public", "table": "slow"})
	a.awaitActive(1)
	started := time.Now()
	_ = response.Body.Close()
	a.awaitActive(0)
	if took := time.Since(started); took > 20*time.Second {
		t.Errorf("it took %s", took)
	}
	a.await("the end in the history", func() bool { return a.lastExecution()["status"] == "canceled" })
}
