//go:build integration

package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

// tablesShop is a database with a view on two tables, and a function that hides what it reads.
const tablesShop = `
	CREATE TABLE customers (id int, name text); CREATE TABLE orders (id int, customer_id int); CREATE TABLE salaries (id int);
	CREATE VIEW sales AS SELECT o.id, c.name FROM orders o JOIN customers c ON c.id = o.customer_id;
	CREATE FUNCTION peek() RETURNS bigint LANGUAGE sql AS 'SELECT count(*) FROM salaries';`

// createTables lets the role of the connections read all of them, also those that come later.
func (a *api) createTables() {
	a.t.Helper()
	a.execData(tablesShop + "GRANT SELECT ON ALL TABLES IN SCHEMA public TO " + a.reader + "; ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT ON TABLES TO " + a.reader)
}

// marks are the tables of a connection as somebody sees them: "customers orders*", where * means that only paused links
// read it. After them come the doubts, as in "?function" or "?function*".
func (p *person) marks(connection string) string {
	p.a.t.Helper()
	answer := p.send("GET", "/api/connections/"+connection+"/public-tables", nil).want(http.StatusOK).decode()
	places := answer["places"].([]any)
	star := func(indexes []any) string {
		for _, i := range indexes {
			if places[int(i.(float64))].(object)["paused"] == false {
				return ""
			}
		}
		return "*"
	}
	found := []string{}
	for _, t := range answer["tables"].([]any) {
		found = append(found, t.(object)["name"].(string)+star(t.(object)["places"].([]any)))
	}
	doubts := []string{}
	for i, p := range places {
		if doubt := p.(object)["doubt"]; doubt != "" {
			doubts = append(doubts, fmt.Sprintf("?%s%s", doubt, star([]any{float64(i)})))
		}
	}
	slices.Sort(doubts)
	return strings.Join(append(found, slices.Compact(doubts)...), " ")
}

func (p *person) wantMarks(what, connection, want string) {
	p.a.t.Helper()
	if got := p.marks(connection); got != want {
		p.a.t.Errorf("%s: the marks are %q, want %q", what, got, want)
	}
}

func leftJoined(connection string, changes ...any) object {
	return with(object{"connection_id": connection, "name": "Built", "description": "", "kind": "builder", "parameters": []object{}, "visualization": object{"type": "table"},
		"definition": object{"source": object{"alias": "o", "schema": "public", "table": "orders"},
			"joins":   []object{{"type": "left", "left_alias": "o", "alias": "c", "schema": "public", "table": "customers", "left_columns": []string{"customer_id"}, "right_columns": []string{"id"}}},
			"columns": []object{{"alias": "o", "column": "id"}}, "filters": []object{}, "sorts": []object{}}}, changes...)
}

func TestTablesAreMarkedWhileALinkWorks(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.allowLinks()
	a.createTables()
	connection, other := a.connection("name", "Shop"), a.connection("name", "Another", "database", "elsewhere")
	joined := a.question(connection, "SELECT o.id FROM orders o LEFT JOIN customers c ON c.id = o.customer_id WHERE o.id = {{id}} OR o.id = {{id}}", "name", "Joined",
		"parameters", []object{{"name": "id", "label": "", "type": "integer", "default_value": nil, "required": true}})
	pay := a.question(connection, "SELECT id FROM salaries", "name", "Pay")
	dashboard := a.dashboard(cardFor(joined), with(cardFor(pay), "y", 4))
	id := dashboard["id"].(string)
	var card string
	for _, c := range cardsOf(dashboard) {
		if c["question"].(object)["id"] == joined {
			card = c["id"].(string)
		}
	}
	a.admin.wantMarks("without a link", connection, "")

	_, one := a.admin.share(id, object{"card_id": card})
	a.admin.wantMarks("a link for one card", connection, "customers orders")
	a.admin.wantMarks("a connection to another database", other, "")
	_, whole := a.admin.share(id, object{})
	a.admin.wantMarks("a link for the dashboard", connection, "customers orders salaries")

	q := a.admin.send("GET", "/api/questions/"+pay, nil).want(http.StatusOK).decode()
	change := func(sql string) {
		t.Helper()
		q = a.admin.send("PUT", "/api/questions/"+pay, questionOn(connection, sql, "name", "Pay", "version", q["version"])).want(http.StatusOK).decode()
	}
	change("SELECT 1")
	a.admin.wantMarks("after a change of the question", connection, "customers orders")
	change("SELECT peek()")
	a.admin.wantMarks("a function", connection, "customers orders ?function")
	change("SELECT * FROM gone")
	a.admin.wantMarks("a question that does not work", connection, "customers orders ?failed")
	change("SELECT id FROM salaries")

	a.admin.send("PUT", "/api/sharing", object{"enabled": false}).want(http.StatusOK)
	a.admin.wantMarks("turned off for all", connection, "customers* orders* salaries*")
	a.allowLinks()
	a.admin.wantMarks("turned on again", connection, "customers orders salaries")

	settings := func(forbid bool) {
		a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "name", "Shop", "forbid_public_links", forbid, "password", nil)).want(http.StatusOK)
	}
	settings(true)
	a.admin.wantMarks("closed connection", connection, "customers* orders* salaries*")
	settings(false)

	a.admin.send("DELETE", "/api/share-links/"+one, nil).want(http.StatusNoContent)
	a.exec("UPDATE plotgres.share_links SET created_at = now() - interval '2 days', expires_at = now() - interval '1 day' WHERE id = $1", whole)
	a.admin.wantMarks("withdrawn and too old", connection, "")
}

func TestMarksFollowTheRightsOfWhoMadeTheLink(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.allowLinks()
	a.createTables()
	connection := a.connection("name", "Shop")
	maker, explorer := a.person("Maker", server.RoleEditor), a.person("Explorer", server.RoleEditor)
	a.grant(connection, maker, access.View)
	a.grant(connection, explorer, access.Explore)
	id := a.dashboard(cardFor(a.question(connection, "SELECT id FROM sales")))["id"].(string)
	maker.share(id, object{})
	explorer.wantMarks("view", connection, "customers orders sales")
	maker.send("GET", "/api/connections/"+connection+"/public-tables", nil).wantError(http.StatusForbidden, "forbidden")

	a.grant(connection, maker, access.None)
	explorer.wantMarks("the maker lost their access", connection, "customers* orders* sales*")
	a.grant(connection, maker, access.View)
	a.admin.send("PATCH", "/api/users/"+maker.id, object{"active": false}).want(http.StatusOK)
	explorer.wantMarks("the maker is not active", connection, "customers* orders* sales*")
}

func TestMarksOfBuiltQuestionsAndChangesOfTheSchema(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.allowLinks()
	a.createTables()
	connection := a.connection("name", "Shop")
	built := a.admin.send("POST", "/api/questions", leftJoined(connection)).want(http.StatusCreated).id()
	id := a.dashboard(cardFor(built))["id"].(string)
	a.admin.share(id, object{})
	a.admin.wantMarks("a join that adds no column", connection, "customers orders")

	a.execData("ALTER TABLE customers RENAME TO people; CREATE VIEW customers AS SELECT id, name FROM people")
	a.admin.send("POST", "/api/connections/"+connection+"/schema/refresh", nil).want(http.StatusOK)
	a.admin.wantMarks("a table that became a view", connection, "customers orders people")

	a.execData("DROP VIEW customers; ALTER TABLE orders RENAME TO purchases")
	a.admin.send("POST", "/api/connections/"+connection+"/schema/refresh", nil).want(http.StatusOK)
	a.admin.wantMarks("tables that are gone", connection, "customers orders ?failed")
}

func TestWhoLearnsWhatIsPublic(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.allowLinks()
	reader := "test_narrow_" + newCode()
	a.execData(tablesShop + fmt.Sprintf("CREATE ROLE %[1]s LOGIN PASSWORD 'made-up'; GRANT SELECT ON sales TO %[1]s", reader))
	t.Cleanup(func() { a.execData("DROP OWNED BY " + reader + "; DROP ROLE " + reader) })
	connection := a.connection("name", "Shop", "username", reader, "password", "made-up")
	writer, explorer, viewer := a.person("Writer", server.RoleEditor), a.person("Explorer", server.RoleEditor), a.person("Viewer", server.RoleEditor)
	a.grant(connection, writer, access.SQL)
	a.grant(connection, explorer, access.Explore)
	a.grant(connection, viewer, access.View)
	question := writer.send("POST", "/api/questions", questionOn(connection, "SELECT id, peek() FROM sales", "name", "Sales")).want(http.StatusCreated).id()
	dashboard := a.dashboard(cardFor(question))
	id := dashboard["id"].(string)

	shown := func(p *person, path string) string {
		t.Helper()
		connections := p.send("GET", path, nil).want(http.StatusOK).decode()["connections"].([]any)
		if len(connections) == 0 {
			return "nothing"
		}
		c := connections[0].(object)
		card := c["cards"].([]any)[0].(object)
		return fmt.Sprint(c["connection"].(object)["name"], " ", c["tables"], " ", card["tables"], card["doubt"], card["functions"])
	}
	path := "/api/dashboards/" + id + "/public-tables"
	const all = "Shop [map[kind:table name:customers schema:public] map[kind:table name:orders schema:public] map[kind:view name:sales schema:public]] [0 1 2]function[peek]"
	for who, want := range map[*person]string{
		a.admin: all, writer: all,
		explorer: "Shop [map[] map[] map[kind:view name:sales schema:public]] [0 1 2]function<nil>",
		viewer:   "Shop [map[] map[] map[]] [0 1 2]function<nil>",
	} {
		if got := shown(who, path); got != want {
			t.Errorf("before a link: %s, want %s", got, want)
		}
	}
	stranger := a.person("Stranger", server.RoleEditor)
	if got := shown(stranger, path); got != "nothing" {
		t.Errorf("without access: %s", got)
	}
	stranger.send("GET", "/api/connections/"+connection+"/public-tables", nil).wantError(http.StatusNotFound, "not_found")
	a.person("Reader", server.RoleViewer).send("GET", path, nil).wantError(http.StatusForbidden, "forbidden")

	visitor, link := viewer.share(id, object{})
	tables := "/api/share-links/" + link + "/tables"
	if got := shown(a.admin, tables); got != all {
		t.Errorf("the link: %s", got)
	}
	if got := shown(viewer, tables); got != "Shop [map[] map[] map[]] [0 1 2]function<nil>" {
		t.Errorf("the link for its maker: %s", got)
	}
	explorer.send("GET", tables, nil).wantError(http.StatusNotFound, "not_found")
	explorer.wantMarks("only what the schema has", connection, "sales ?function")
	if body := explorer.send("GET", "/api/connections/"+connection+"/public-tables", nil).body; strings.Contains(body, "peek") || strings.Contains(body, "customers") || strings.Contains(body, "Viewer") {
		t.Errorf("an explorer learns too much: %s", body)
	}
	for _, path := range []string{path, tables, "/api/connections/" + connection + "/public-tables"} {
		visitor.send("GET", path, nil).wantError(http.StatusUnauthorized, "sign_in_required")
	}
}

// Two connections can lead to one database, and what is public there is so on both.
func TestMarksOfAnotherConnectionToTheSameDatabase(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.allowLinks()
	a.createTables()
	narrow := "test_narrow_" + newCode()
	a.execData(fmt.Sprintf("CREATE ROLE %[1]s LOGIN PASSWORD 'made-up'; GRANT SELECT ON orders, sales TO %[1]s", narrow))
	t.Cleanup(func() { a.execData("DROP OWNED BY " + narrow + "; DROP ROLE " + narrow) })
	wide, second := a.connection("name", "Wide"), a.connection("name", "Narrow", "username", narrow, "password", "made-up")
	explorer := a.person("Explorer", server.RoleEditor)
	a.grant(second, explorer, access.SQL)
	id := a.dashboard(cardFor(a.question(wide, "SELECT sales.id, peek() FROM sales, salaries", "name", "Zebra question")))["id"].(string)
	a.admin.share(id, object{})
	a.admin.wantMarks("the other connection", second, "orders sales ?function")
	explorer.wantMarks("without access to the first", second, "orders sales ?function")
	body := explorer.send("GET", "/api/connections/"+second+"/public-tables", nil).body
	for _, secret := range []string{"salaries", "customers", "peek", "Zebra", "Wide"} {
		if strings.Contains(body, secret) {
			t.Errorf("%s is told: %s", secret, body)
		}
	}
	a.admin.send("PUT", "/api/sharing", object{"enabled": false}).want(http.StatusOK)
	explorer.wantMarks("paused, and about a question that they cannot see", second, "")
}

func TestTablesOfALinkWhoseDashboardBecamePrivate(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.allowLinks()
	a.createTables()
	connection := a.connection("name", "Shop", "default_access", "sql")
	owner, maker := a.person("Owner", server.RoleEditor), a.person("Maker", server.RoleEditor)
	question := owner.send("POST", "/api/questions", questionOn(connection, "SELECT id FROM orders")).want(http.StatusCreated).id()
	id := owner.send("POST", "/api/dashboards", object{"name": "Dashboard", "cards": []object{cardFor(question)}}).want(http.StatusCreated).id()
	_, link := maker.share(id, object{})
	path := "/api/share-links/" + link + "/tables"
	maker.send("GET", path, nil).want(http.StatusOK)
	owner.send("POST", "/api/library/move", moveTo(library.Personal, ref("dashboard", id))).want(http.StatusNoContent)
	maker.send("GET", path, nil).wantError(http.StatusNotFound, "not_found")
	a.admin.send("GET", path, nil).want(http.StatusOK)
}

func TestPrivateAndArchivedPlacesAreNotTold(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.allowLinks()
	a.createTables()
	connection := a.connection("name", "Shop")
	owner, other := a.person("Owner", server.RoleEditor), a.person("Other", server.RoleEditor)
	a.grant(connection, owner, access.SQL)
	a.grant(connection, other, access.SQL)
	question := owner.send("POST", "/api/questions", questionOn(connection, "SELECT id FROM orders")).want(http.StatusCreated).id()
	second := owner.send("POST", "/api/questions", questionOn(connection, "SELECT id FROM customers")).want(http.StatusCreated).id()
	id := owner.send("POST", "/api/dashboards", object{"name": "Dashboard", "cards": []object{cardFor(question), with(cardFor(second), "y", 4)}}).want(http.StatusCreated).id()
	owner.share(id, object{})
	other.wantMarks("shared", connection, "customers orders")

	move := func(kind, id, folder string) {
		t.Helper()
		owner.send("POST", "/api/library/move", object{"items": []object{ref(kind, id)}, "folder_id": folder}).want(http.StatusNoContent)
	}
	// The library refuses this, but an older version did not.
	a.exec("UPDATE plotgres.questions SET folder_id = NULL WHERE id = $1", second)
	owner.wantMarks("private question, for its owner", connection, "customers* orders")
	other.wantMarks("private question, for others", connection, "orders")
	move("question", second, library.Top)
	move("dashboard", id, library.Personal)
	owner.wantMarks("private dashboard, for its owner", connection, "customers* orders*")
	other.wantMarks("private dashboard, for others", connection, "")
	move("dashboard", id, library.Top)
	owner.send("DELETE", "/api/questions/"+question, nil).want(http.StatusNoContent)
	owner.wantMarks("archived question", connection, "customers")
	owner.send("DELETE", "/api/dashboards/"+id, nil).want(http.StatusNoContent)
	owner.wantMarks("archived dashboard", connection, "")
}

func TestPublicTablesWithoutTheDatabase(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	a.createTables()
	connection := a.connection("name", "Shop")
	id := a.dashboard(cardFor(a.question(connection, "SELECT id FROM orders")))["id"].(string)
	a.admin.share(id, object{})
	a.admin.wantMarks("the environment allows links", connection, "orders")
	a.exec("UPDATE plotgres.connections SET database = 'gone_forever' WHERE id = $1", connection)
	a.admin.wantMarks("the database is away", connection, "?unavailable")
}

func TestMarksWhereTheEnvironmentDecides(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	a.createTables()
	connection := a.connection("name", "Shop")
	id := a.dashboard(cardFor(a.question(connection, "SELECT id FROM orders")))["id"].(string)
	a.admin.share(id, object{})
	a.admin.wantMarks("allowed only there", connection, "orders")
	forbidding := *a
	forbidding.config.Sharing = config.Sharing{PublicLinks: new(bool)}
	forbidding.serve()
	a.admin.at(&forbidding).wantMarks("forbidden there", connection, "orders*")
}
