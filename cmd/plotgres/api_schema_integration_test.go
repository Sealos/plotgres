//go:build integration

package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

func tablesIn(schema object) []string {
	var names []string
	for _, each := range schema["schemas"].([]any) {
		for _, table := range each.(object)["tables"].([]any) {
			names = append(names, table.(object)["name"].(string))
		}
	}
	slices.Sort(names)
	return names
}

func TestSchema(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData("CREATE TABLE orders (id int PRIMARY KEY); CREATE TABLE salaries (id int); GRANT SELECT ON orders TO " + a.reader)
	connection := a.connection()
	editor := a.person("Editor", server.RoleEditor)
	a.grant(connection, editor, access.Explore)
	path := "/api/connections/" + connection + "/schema"
	want := func(method, path string, tables ...string) {
		t.Helper()
		if got := tablesIn(editor.send(method, path, nil).want(http.StatusOK).decode()); !slices.Equal(got, tables) {
			t.Errorf("%s %s = %v, want %v", method, path, got, tables)
		}
	}
	want("GET", path, "orders")
	a.execData("CREATE TABLE products (id int); GRANT SELECT ON products TO " + a.reader)
	want("GET", path, "orders") // From the cache.
	want("POST", path+"/refresh", "orders", "products")
	want("GET", path, "orders", "products")

	// Another role reads other tables, so the catalog of the old one is not used.
	other := a.reader + "_b"
	a.execData("CREATE ROLE " + other + " LOGIN PASSWORD '" + readerPassword + "'; GRANT SELECT ON salaries TO " + other)
	t.Cleanup(func() { a.execData("DROP OWNED BY " + other + " CASCADE; DROP ROLE " + other) })
	a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "username", other)).want(http.StatusOK)
	want("GET", path, "salaries")
}

func TestSchemaFailures(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	editor := a.person("Editor", server.RoleEditor)

	// The limit of the connection counts, not one that the role has.
	a.execData("ALTER ROLE " + a.reader + " SET statement_timeout = '1ms'")
	impatient := a.connection()
	a.grant(impatient, editor, access.Explore)
	// It holds until Plotgres has replaced it, which can take longer on a busy machine.
	a.await("a schema that takes longer than the limit of the role", func() bool {
		return editor.send("GET", "/api/connections/"+impatient+"/schema", nil).status == http.StatusOK
	})
	// Every new session would begin with it, and the rest is not about it.
	a.execData("ALTER ROLE " + a.reader + " RESET statement_timeout")

	unreachable := a.connection("password", "wrong")
	a.grant(unreachable, editor, access.Explore)
	failed := editor.send("GET", "/api/connections/"+unreachable+"/schema", nil).want(http.StatusUnprocessableEntity)
	if code := failed.decode()["error"].(object)["code"].(string); !strings.HasPrefix(code, "data_server_") {
		t.Errorf("error = %s", failed.body)
	}

	// In memory before the connection is refused.
	cached := a.connection()
	cachedPath := "/api/connections/" + cached + "/schema"
	a.admin.send("GET", cachedPath, nil).want(http.StatusOK)

	// A role that bypasses row-level security cannot be used with identities. Only
	// administrators may learn the name of the role.
	a.execData("ALTER ROLE " + a.reader + " BYPASSRLS")
	refused := a.connection("expose_user_identity", true)
	a.grant(refused, editor, access.Explore)
	path := "/api/connections/" + refused + "/schema"
	editor.send("GET", path, nil).wantError(http.StatusUnprocessableEntity, "connection_refused")
	a.admin.send("GET", path, nil).wantError(http.StatusUnprocessableEntity, "refused_bypasses_row_security")

	// Also when the setting changes after the schema was read.
	a.admin.send("PUT", "/api/connections/"+cached, with(a.settings, "expose_user_identity", true)).want(http.StatusOK)
	a.admin.send("GET", cachedPath, nil).wantError(http.StatusUnprocessableEntity, "refused_bypasses_row_security")
}
