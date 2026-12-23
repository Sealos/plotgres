//go:build integration

package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

func (p *person) valuesOf(connection, table, column string) string {
	p.a.t.Helper()
	got := p.send("POST", "/api/connections/"+connection+"/column-values", object{"schema": "public", "table": table, "column": column}).want(http.StatusOK).decode()
	return fmt.Sprint(got["values"], got["source"])
}

// Values of the data are for those who may write SQL. What the schema fixes is for everybody who may see it.
func TestValuesForSuggestions(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData(`CREATE TABLE orders (country text, status text CHECK (status IN ('new', 'paid')));
		INSERT INTO orders SELECT 'ch', 'new' FROM generate_series(1, 100);
		ANALYZE orders; GRANT SELECT ON orders TO ` + a.reader)
	connection := a.connection()
	path := "/api/connections/" + connection
	writer, explorer := a.person("Writer", server.RoleEditor), a.person("Explorer", server.RoleEditor)
	a.grant(connection, writer, access.SQL)
	a.grant(connection, explorer, access.Explore)

	if got := writer.valuesOf(connection, "orders", "country"); got != "[ch]statistics" {
		t.Errorf("the values are %s", got)
	}
	asked := object{"schema": "public", "table": "orders", "column": "country"}
	explorer.send("POST", path+"/column-values", asked).wantError(http.StatusForbidden, "forbidden")
	for _, p := range []*person{writer, explorer} {
		schema := p.send("GET", path+"/schema", nil).want(http.StatusOK).body
		if !strings.Contains(schema, `"allowed":["new","paid"]`) || strings.Contains(schema, `"ch"`) {
			t.Errorf("the schema for %s is %s", p.email, schema)
		}
	}
	for field := range asked {
		writer.send("POST", path+"/column-values", with(asked, field, "")).wantError(http.StatusUnprocessableEntity, "invalid_"+field)
	}

	// An administrator turns it off, also for what is kept in memory.
	a.admin.send("PUT", path, with(a.settings, "forbid_value_suggestions", true)).want(http.StatusOK)
	if got := writer.valuesOf(connection, "orders", "country"); got != "[] <nil>" {
		t.Errorf("although it is forbidden: %s", got)
	}
	// Whoever reads the log has to see whether data can be seen now that could not before.
	if got, want := describe(a.admin.events("?kind=connection")[0]), "forbid_value_suggestions:false>true"; !strings.Contains(got, want) {
		t.Errorf("the log has %q, want %q", got, want)
	}
	if schema := writer.send("GET", path+"/schema", nil).want(http.StatusOK).body; !strings.Contains(schema, `"allowed":["new","paid"]`) {
		t.Errorf("without the values of the check: %s", schema)
	}
}

// Whoever gets a new right does not have to wait until the server forgets that there was none.
func TestValuesAfterARefresh(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData("CREATE TABLE orders (country text); INSERT INTO orders SELECT 'ch' FROM generate_series(1, 100); ANALYZE orders")
	connection := a.connection()
	writer, other := a.person("Writer", server.RoleEditor), a.person("Other", server.RoleEditor)
	for _, p := range []*person{writer, other} {
		a.grant(connection, p, access.SQL)
		if got := p.valuesOf(connection, "orders", "country"); got != "[] <nil>" {
			t.Errorf("without the right: %s", got)
		}
	}
	a.execData("GRANT SELECT ON orders TO " + a.reader)
	writer.send("POST", "/api/connections/"+connection+"/schema/refresh", nil).want(http.StatusOK)
	for _, p := range []*person{writer, other} {
		if got := p.valuesOf(connection, "orders", "country"); got != "[ch]statistics" {
			t.Errorf("after the refresh: %s", got)
		}
	}
}

// With row-level security, everybody gets the values of their own rows, also when somebody else asked before.
func TestValuesAreThoseOfThePerson(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData(`CREATE TABLE own (owner text, country text); ALTER TABLE own ENABLE ROW LEVEL SECURITY;
		CREATE POLICY own ON own USING (owner = current_setting('plotgres.user', true)); GRANT SELECT ON own TO ` + a.reader)
	connection := a.connection("expose_user_identity", true)
	countries := map[*person]string{}
	for _, name := range []string{"Ada", "Bob"} {
		p := a.person(name, server.RoleEditor)
		a.grant(connection, p, access.SQL)
		a.execData(fmt.Sprintf("INSERT INTO own SELECT '%s', 'country of %s' FROM generate_series(1, 10)", p.email, name))
		countries[p] = name
	}
	a.execData("ANALYZE own")
	for range 2 {
		for p, name := range countries {
			if got, want := p.valuesOf(connection, "own", "country"), "[country of "+name+"]rows"; got != want {
				t.Errorf("%s gets %s, want %s", name, got, want)
			}
		}
	}
}
