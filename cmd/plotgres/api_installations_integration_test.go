//go:build integration

package main

import (
	"log/slog"
	"net/http"
	"slices"
	"testing"

	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/testdb"
)

// Two installations in one database know nothing of each other.
func TestInstallationsInOneDatabase(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	b := *a
	b.logs = &lockedBuffer{}
	b.config.DatabaseSchema = "reports"
	b.metadata = testdb.Connect(t, a.metadataURL, b.config.DatabaseSchema)
	b.serve()
	b.admin = b.person("Other", server.RoleAdministrator)

	a.admin.send("GET", "/api/users", nil).want(http.StatusOK)
	a.admin.at(&b).send("GET", "/api/users", nil).want(http.StatusUnauthorized)
	a.connection()
	if got := b.admin.send("GET", "/api/connections", nil).want(http.StatusOK).decode()["connections"].([]any); len(got) != 0 {
		t.Errorf("the other installation has the connections %v", got)
	}
	for name, one := range map[string]*api{"first": a, "second": &b} {
		if got := scan[int](t, one.metadata, "SELECT count(*) FROM plotgres.users"); got != 1 {
			t.Errorf("the %s has %d users", name, got)
		}
	}
}

// The data of any Plotgres in a connected database is hidden, and a role that can read it
// is refused, whatever the name of its schema.
func TestOtherInstallationsAreOutOfReach(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	const quoted = `"The ""other"" one"`
	metadata, err := store.Open(t.Context(), a.data.Config().ConnString(), `The "other" one`)
	if err != nil {
		t.Fatal(err)
	}
	defer metadata.Close()
	if err := metadata.Migrate(t.Context(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	a.execData("GRANT USAGE ON SCHEMA " + quoted + " TO " + a.reader)
	id := a.connection()

	schema := a.admin.send("GET", "/api/connections/"+id+"/schema", nil).want(http.StatusOK).decode()
	if got := tablesIn(schema); !slices.Equal(got, []string{"items", "makers", "parts", "stock"}) || len(schema["schemas"].([]any)) != 1 {
		t.Errorf("the schema browser shows %v", schema["schemas"])
	}
	users := object{"source": object{"alias": "users", "schema": `The "other" one`, "table": "users"}, "columns": []object{{"aggregate": "count"}}}
	a.admin.send("POST", "/api/questions", builtOn(id, users)).want(http.StatusUnprocessableEntity)

	a.execData("GRANT SELECT (name) ON " + quoted + ".users TO " + a.reader)
	a.admin.send("POST", "/api/connections/test", a.settings).wantError(http.StatusUnprocessableEntity, "refused_reads_metadata")
}
