//go:build integration

package main

import (
	"context"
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
	read := func() string { return a.admin.send("POST", path, nil).want(http.StatusOK).body }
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
	a.sql(connection, "Editor").send("POST", path, nil).wantError(http.StatusForbidden, "forbidden")
	a.admin.send("POST", "/api/connections/"+missingID+"/rights", nil).wantError(http.StatusNotFound, "not_found")

	a.execData("ALTER ROLE " + a.reader + " SUPERUSER")
	refused := read()
	if !strings.Contains(refused, "NOSUPERUSER") || strings.Contains(refused, `"refusal":null`) {
		t.Errorf("a refused connection has %s", refused)
	}
	if r := a.sql(connection, "Other").run(connection, "SELECT 1"); r.failure()["code"] != "connection_refused" {
		t.Errorf("the connection is used: %v", r)
	}
}

// excess is what administrators see beside a connection: the sorts of rights that are too much, with a star if they are
// hidden, or "unknown" if the database never answered.
func (a *api) excess(connection string) string {
	a.t.Helper()
	details := a.admin.send("GET", "/api/connections/"+connection, nil).want(http.StatusOK).decode()
	check, ok := details["rights_check"].(object)
	if !ok {
		a.t.Fatalf("no rights_check in %v", details)
	}
	if check["checked_at"] == nil {
		return "unknown"
	}
	var found []string
	for _, one := range check["excess"].([]any) {
		kind := one.(object)["kind"].(string)
		if one.(object)["hidden"] == true {
			kind += "*"
		}
		found = append(found, kind)
	}
	return strings.Join(found, " ")
}

func (a *api) wantExcess(connection, when, want string) {
	a.t.Helper()
	if got := a.excess(connection); got != want {
		a.t.Errorf("%s: %q, want %q", when, got, want)
	}
}

// rightsAreDue lets a day go by.
func (a *api) rightsAreDue() {
	a.t.Helper()
	if _, err := a.pool.Exec(a.t.Context(), "UPDATE plotgres.connections SET rights_due_at = now() - interval '1 minute'"); err != nil {
		a.t.Fatal(err)
	}
}

func TestRightsAreWatched(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData("CREATE TABLE orders (a int)")
	connection := a.connection()
	check := func() { a.modules.connections.CheckRights(t.Context()) }
	hide := func(kinds ...string) answer {
		return a.admin.send("PUT", "/api/connections/"+connection+"/rights/hidden", object{"kinds": kinds})
	}
	a.wantExcess(connection, "before the first look", "unknown")
	check()
	a.wantExcess(connection, "a user that can only read", "")

	a.execData("GRANT INSERT ON orders TO " + a.reader)
	check()
	a.wantExcess(connection, "before a day is over", "")
	a.rightsAreDue()
	check()
	a.wantExcess(connection, "with a new right", "changes_data")
	list := a.admin.send("GET", "/api/connections", nil).want(http.StatusOK).body
	if !strings.Contains(list, `"excess":[{"kind":"changes_data","hidden":false}]`) {
		t.Errorf("the list has %s", list)
	}
	if theirs := a.sql(connection, "Editor").send("GET", "/api/connections/"+connection, nil).want(http.StatusOK).body; strings.Contains(theirs, "rights_check") {
		t.Errorf("somebody else sees %s", theirs)
	}

	hide("superuser").wantError(http.StatusUnprocessableEntity, "invalid_kinds")
	hide("changes_data").want(http.StatusNoContent)
	a.wantExcess(connection, "hidden", "changes_data*")
	a.rightsAreDue()
	check()
	a.wantExcess(connection, "hidden, after another look", "changes_data*")
	a.execData("GRANT CREATE ON SCHEMA public TO " + a.reader)
	a.rightsAreDue()
	check()
	a.wantExcess(connection, "with one more", "changes_data* creates_objects")
	hide().want(http.StatusNoContent)
	a.wantExcess(connection, "shown again", "changes_data creates_objects")
	if got, want := scan[string](t, a.metadata, `SELECT string_agg(old_value || '>' || new_value, ' ' ORDER BY e.occurred_at)
		FROM plotgres.audit_event_changes c JOIN plotgres.audit_events e ON e.id = c.event_id WHERE field = 'hidden_rights'`), ">changes_data changes_data>"; got != want {
		t.Errorf("the activity has %q, want %q", got, want)
	}

	// The page looks at once.
	a.execData("REVOKE INSERT ON orders FROM " + a.reader)
	a.admin.send("POST", "/api/connections/"+connection+"/rights", nil).want(http.StatusOK)
	a.wantExcess(connection, "after the page looked", "creates_objects")

	// A database that does not answer changes nothing, and nobody hears of it.
	a.execData("ALTER ROLE " + a.reader + " NOLOGIN; REVOKE CREATE ON SCHEMA public FROM " + a.reader)
	a.rightsAreDue()
	a.admin.send("POST", "/api/connections/"+connection+"/rights", nil).want(http.StatusUnprocessableEntity)
	if !scan[bool](t, a.metadata, "SELECT rights_due_at <= now() FROM plotgres.connections WHERE id = $1", connection) {
		t.Error("a look on the page that failed puts off the regular one")
	}
	check()
	a.wantExcess(connection, "without an answer", "creates_objects")
	for line := range strings.Lines(a.logs.String()) {
		if strings.Contains(line, "were not checked") && !strings.Contains(line, `"level":"DEBUG"`) {
			t.Errorf("the log has %s", line)
		}
	}
	if scan[bool](t, a.metadata, "SELECT rights_due_at <= now() + interval '1 hour' FROM plotgres.connections WHERE id = $1", connection) {
		t.Error("it asks again at once")
	}

	// Another user has other rights.
	a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "row_limit", 7)).want(http.StatusOK)
	a.wantExcess(connection, "after another limit", "creates_objects")
	a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "username", "somebody_else")).want(http.StatusOK)
	a.wantExcess(connection, "with another user", "unknown")
}

// holdCheck begins a check that waits in the database until release is called.
func (a *api) holdCheck() (release func()) {
	a.t.Helper()
	a.execData("BEGIN; LOCK pg_inherits IN ACCESS EXCLUSIVE MODE")
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.modules.connections.CheckRights(a.t.Context())
	}()
	a.await("the check to wait", func() bool { return a.waitingChecks() == 1 })
	return func() {
		a.execData("COMMIT")
		<-done
	}
}

func (a *api) waitingChecks() int {
	return scan[int](a.t, a.data, "SELECT count(*)::int FROM pg_locks WHERE NOT granted AND relation = 'pg_inherits'::regclass AND database = (SELECT oid FROM pg_database WHERE datname = current_database())")
}

// What was found about a user must not be stored for the next one.
func TestRightsOfAnEarlierUserAreNotKept(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData("CREATE TABLE orders (a int); GRANT INSERT ON orders TO " + a.reader)
	connection := a.connection()
	release := a.holdCheck()
	// Saving ends the queries of the connection, but this one could already have its result.
	if _, err := a.pool.Exec(t.Context(), "UPDATE plotgres.connections SET username = 'somebody_else', rights_due_at = now()"); err != nil {
		t.Fatal(err)
	}
	release()
	a.wantExcess(connection, "after the change", "unknown")
}

func TestOneInstanceLooksAtRights(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData("GRANT CREATE ON SCHEMA public TO " + a.reader)
	connection := a.connection()
	a.connection("name", "Another on the same database")
	release := a.holdCheck()
	a.modules.connections.CheckRights(t.Context())
	if got := a.waitingChecks(); got != 1 {
		t.Errorf("one instance has %d checks at once", got)
	}
	if _, err := a.pool.Exec(t.Context(), "UPDATE plotgres.connections SET rights_due_at = now() + interval '1 day' WHERE name <> 'Shop'"); err != nil {
		t.Fatal(err)
	}
	a.another().modules.connections.CheckRights(t.Context())
	if got := a.waitingChecks(); got != 1 {
		t.Errorf("%d checks at once", got)
	}
	release()
	a.wantExcess(connection, "afterwards", "creates_objects")

	// An instance that takes the connection at the same moment has its row locked. Nobody waits for that.
	a.rightsAreDue()
	a.execData("REVOKE CREATE ON SCHEMA public FROM " + a.reader)
	tx, err := a.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(t.Context(), "SELECT FROM plotgres.connections FOR NO KEY UPDATE"); err != nil {
		t.Fatal(err)
	}
	soon, cancel := context.WithTimeout(t.Context(), patience)
	defer cancel()
	a.modules.connections.CheckRights(soon)
	if soon.Err() != nil {
		t.Error("it waited for the other instance")
	}
	a.wantExcess(connection, "while another instance has it", "creates_objects")
}

// A call for due work can end in the middle. The next one goes on, and does not wait for hours.
func TestAnInterruptedCheckOfRightsIsDueAgain(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData("GRANT CREATE ON SCHEMA public TO " + a.reader)
	connection := a.connection()
	a.execData("BEGIN; LOCK pg_inherits IN ACCESS EXCLUSIVE MODE")
	ctx, end := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.modules.connections.CheckRights(ctx)
	}()
	a.await("the check to wait", func() bool { return a.waitingChecks() == 1 })
	end()
	<-done
	a.execData("COMMIT")
	a.modules.connections.CheckRights(t.Context())
	a.wantExcess(connection, "after the next call", "creates_objects")
}

// A connection that was saved does not wait for its turn.
func TestRightsAreCheckedAfterSaving(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		a.modules.connections.WatchRights(ctx)
	}()
	a.execData("GRANT CREATE ON SCHEMA public TO " + a.reader)
	connection := a.connection()
	a.await("the first look", func() bool { return a.excess(connection) == "creates_objects" })
	a.execData("REVOKE CREATE ON SCHEMA public FROM " + a.reader)
	a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "row_limit", 7)).want(http.StatusOK)
	a.await("the look after a change", func() bool { return a.excess(connection) == "" })
	stop()
	<-ended
}
