//go:build integration

package main

import (
	"net/http"
	"strings"
	"testing"
)

// The page of a connection says what its user may do too much. Plotgres does not run the SQL that it writes.
func TestRightsOfTheDatabaseUser(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData("CREATE TABLE orders (a int); GRANT INSERT ON orders TO " + a.reader + "; GRANT DELETE ON orders TO PUBLIC")
	connection := a.connection()
	path := "/api/connections/" + connection + "/rights"
	read := func() string { return a.admin.send("GET", path, nil).want(http.StatusOK).body }
	given := func() string {
		return scan[string](t, a.data, "SELECT relacl::text || (SELECT string_agg(rolname || rolsuper::text, ',') FROM pg_roles WHERE rolname = $1) FROM pg_class WHERE oid = 'orders'::regclass", a.reader)
	}
	before := given()
	first := read()
	for _, want := range []string{`"role":"` + a.reader + `"`, `REVOKE INSERT ON TABLE public.orders FROM \"` + a.reader + `\"`, "REVOKE DELETE ON TABLE public.orders FROM PUBLIC", `"refusal":null`} {
		if !strings.Contains(first, want) {
			t.Errorf("%s is not in %s", want, first)
		}
	}
	if after := given(); after != before {
		t.Errorf("reading them changed them from %s to %s", before, after)
	}
	if strings.Contains(first, readerPassword) {
		t.Error("it has the password")
	}
	// Whoever may write any SQL is no administrator all the same.
	a.sql(connection, "Editor").send("GET", path, nil).wantError(http.StatusForbidden, "forbidden")
	a.admin.send("GET", "/api/connections/"+missingID+"/rights", nil).wantError(http.StatusNotFound, "not_found")

	a.execData("ALTER ROLE " + a.reader + " SUPERUSER")
	refused := read()
	if !strings.Contains(refused, "NOSUPERUSER") || strings.Contains(refused, `"refusal":null`) {
		t.Errorf("a refused connection has %s", refused)
	}
	if r := a.sql(connection, "Other").run(connection, "SELECT 1"); r.failure()["code"] != "connection_refused" {
		t.Errorf("the connection is used: %v", r)
	}
}
