//go:build integration

package query

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// The role may write here, so only the engine stands in the way.
func TestNothingIsWritten(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	d.exec("CREATE TABLE visits (id integer)", "INSERT INTO visits VALUES (1), (2)",
		"GRANT ALL ON visits TO "+d.reader, "GRANT ALL ON SCHEMA public TO "+d.reader,
		"CREATE SEQUENCE numbers", "GRANT ALL ON SEQUENCE numbers TO "+d.reader,
		"CREATE PROCEDURE commits() LANGUAGE plpgsql AS $$ BEGIN COMMIT; DELETE FROM visits; COMMIT; END $$",
		"ALTER ROLE "+d.reader+" SET default_transaction_read_only = off")
	m := newManager(t, nil)
	for sql, want := range map[string]string{
		"COMMIT; DELETE FROM visits":                         "42601",
		"SELECT 1; SELECT 2":                                 "42601",
		"SELECT 1; COMMIT; DELETE FROM visits":               "42601",
		"DELETE FROM visits":                                 "25006",
		"WITH d AS (DELETE FROM visits RETURNING *) TABLE d": "25006",
		"INSERT INTO visits VALUES (3)":                      "25006",
		"TRUNCATE visits":                                    "25006",
		"CREATE TABLE more (id integer)":                     "25006",
		"EXPLAIN ANALYZE DELETE FROM visits":                 "25006",
		"SELECT * FROM visits FOR UPDATE":                    "25006",
		"SELECT nextval('numbers')":                          "25006",
		"DO $$ BEGIN DELETE FROM visits; END $$":             "25006",
		// Turning the transaction writable from inside.
		"SET TRANSACTION READ WRITE":                                                                       "25001",
		"SELECT set_config('transaction_read_only', 'off', true)":                                          "25001",
		"SELECT set_config('transaction_read_only', 'off', false)":                                         "25001",
		"DO $$ BEGIN SET TRANSACTION READ WRITE; DELETE FROM visits; END $$":                               "25001",
		"DO $$ BEGIN PERFORM set_config('transaction_read_only', 'off', true); DELETE FROM visits; END $$": "25001",
		"DO $$ BEGIN COMMIT; DELETE FROM visits; COMMIT; END $$":                                           "2D000",
		"DO $$ BEGIN ROLLBACK; DELETE FROM visits; COMMIT; END $$":                                         "2D000",
		"CALL commits()": "2D000",
		"SELECT query_to_xml('DELETE FROM visits', true, true, '')": "0A000",
		"DISCARD ALL": "25001",
	} {
		if _, _, err := execute(t, m, d.request(sql)); sqlState(err) != want {
			t.Errorf("%s: %v, want %s", sql, err, want)
		}
	}
	// These succeed, but must not give the next statement a writable transaction.
	for _, sql := range []string{
		"COMMIT", "ROLLBACK", "END", "COMMIT AND CHAIN", "BEGIN",
		"SET default_transaction_read_only = off", "SELECT set_config('default_transaction_read_only', 'off', false)",
		"SET SESSION CHARACTERISTICS AS TRANSACTION READ WRITE",
	} {
		if _, _, err := execute(t, m, d.request(sql)); err != nil {
			t.Errorf("%s: %v", sql, err)
		}
		if _, _, err := execute(t, m, d.request("DELETE FROM visits")); sqlState(err) != "25006" {
			t.Errorf("DELETE after %s: %v", sql, err)
		}
	}
	if got := d.scalar("SELECT count(*) FROM visits"); got != "2" {
		t.Errorf("%s rows are left", got)
	}
}

// COPY can run a program although the answer would be an error, so it must not reach
// the server at all.
func TestCopyIsNotSent(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	d.exec("GRANT pg_execute_server_program TO " + d.reader)
	d.conn.AllowServerPrograms = true
	m := newManager(t, nil)
	file := "plotgres_test_" + d.reader
	program := " (SELECT 1) TO PROGRAM 'cat > " + file + "'"
	exists := "SELECT (pg_stat_file('" + file + "', true)).size IS NOT NULL"
	for _, sql := range []string{
		"COPY" + program, "copy" + program, "CoPy" + program, " \t\r\n\f\vCOPY" + program, ";; COPY" + program, "COPY(SELECT 1) TO STDOUT",
		"-- note\nCOPY" + program, "--\rCOPY" + program, "/* a */COPY" + program, "/* /* a */ b */ -- c\n ; /**/ COPY/**/" + program,
		"/*/*/ */*/COPY" + program, "/***/COPY" + program, "COPY visits FROM STDIN", "COPY",
	} {
		if result, _, err := execute(t, m, d.request(sql)); !errors.Is(err, ErrCopy) || result.calls != 0 {
			t.Errorf("%q: %v", sql, err)
		}
		if d.scalar(exists) != "f" {
			t.Fatalf("%q ran the program", sql)
		}
	}
	// PostgreSQL does not take these for COPY either.
	for _, sql := range []string{
		"/* /* a */ COPY" + program, "-- COPY" + program, "EXPLAIN COPY" + program, "COPY_" + program, "COPYé" + program, "COPY$" + program, "\u00a0COPY" + program,
		"\ufeffCOPY" + program, "PREPARE p AS COPY" + program, "SELECT 1; COPY" + program, "\"COPY\"" + program, "WITH a AS (COPY" + program + ") SELECT 1",
	} {
		if _, _, err := execute(t, m, d.request(sql)); errors.Is(err, ErrCopy) {
			t.Errorf("%q was taken for COPY", sql)
		}
		if d.scalar(exists) != "f" {
			t.Fatalf("%q ran the program", sql)
		}
	}
	// Shows that the program would have run, so that the above proves something. It also
	// shows why the role has to be refused: a block can contain COPY.
	if _, _, err := execute(t, m, d.request("DO $$ BEGIN COPY"+program+"; END $$")); err != nil || d.scalar(exists) != "t" {
		t.Errorf("COPY in a block: %v", err)
	}
	d.exec("COPY (SELECT 1) TO PROGRAM 'cat > /dev/null; rm " + file + "'")
}

func TestRandomNumbersAreNotPredictable(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	pid := value(t, m, d.request("SELECT pg_backend_pid()"))
	// Two rows, because the seed set while reading the first decides the second.
	seeded := "SELECT setseed(0.5) UNION ALL SELECT NULL"
	d.exec("SELECT setseed(0.5)")
	predicted := d.scalar("SELECT random()")
	if _, _, err := execute(t, m, d.request(seeded)); err != nil {
		t.Fatal(err)
	}
	result, _, err := execute(t, m, d.request("SELECT random(), pg_backend_pid()"))
	if err != nil || result.rows[0][0] == predicted {
		t.Errorf("another user's seed gives %v, %v", result.rows, err)
	}
	if result.rows[0][1] != pid {
		t.Error("the session was not reused, so this proves nothing")
	}
}

func TestSessionStateDoesNotLeak(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	d.exec("CREATE ROLE "+d.reader+"_other", "GRANT "+d.reader+"_other TO "+d.reader)
	t.Cleanup(func() { d.exec("DROP ROLE " + d.reader + "_other") })
	d.exec("CREATE FUNCTION remember() RETURNS text LANGUAGE plpgsql AS $$ BEGIN CREATE TEMP TABLE secret AS SELECT 1 AS a; RETURN 'x'; END $$")
	m := newManager(t, nil)
	pid := value(t, m, d.request("SELECT pg_backend_pid()"))

	for name, test := range map[string]struct{ leave, look, want string }{
		"custom setting":      {"SELECT set_config('app.user', 'alice', false)", "SELECT coalesce(current_setting('app.user', true), '')", ""},
		"setting":             {"SELECT set_config('work_mem', '123MB', false)", "SELECT current_setting('work_mem') = '123MB'", "f"},
		"committed setting":   {"SET SESSION statement_timeout = 0", "SELECT current_setting('statement_timeout')", "20s"},
		"role":                {"SELECT set_config('role', '" + d.reader + "_other', false)", "SELECT current_user = session_user", "t"},
		"set role":            {"SET ROLE " + d.reader + "_other", "SELECT current_user = session_user", "t"},
		"search path":         {"SET search_path = pg_catalog", "SELECT current_setting('search_path') LIKE '%public%'", "t"},
		"advisory lock":       {"SELECT pg_advisory_lock(42)", "SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND pid = pg_backend_pid()", "0"},
		"prepared statement":  {"PREPARE secret AS SELECT 1", "SELECT count(*) FROM pg_prepared_statements WHERE name <> ''", "0"},
		"cursor":              {"DECLARE secret CURSOR WITH HOLD FOR SELECT 1", "SELECT count(*) FROM pg_cursors WHERE name <> ''", "0"},
		"listen":              {"LISTEN secret", "SELECT count(*) FROM pg_listening_channels()", "0"},
		"temporary table":     {"CREATE TEMP TABLE secret AS SELECT 1 AS a", "SELECT to_regclass('pg_temp.secret') IS NULL", "t"},
		"table in a function": {"SELECT remember()", "SELECT to_regclass('pg_temp.secret') IS NULL", "t"},
	} {
		if _, _, err := execute(t, m, d.request(test.leave)); err != nil {
			t.Logf("%s: %v", name, err) // Some versions refuse this in a read-only transaction.
		}
		result, _, err := execute(t, m, d.request(test.look))
		if err != nil || result.rows[0][0] != test.want {
			t.Errorf("%s leaks: %v, %v", name, result.rows, err)
		}
		if got := value(t, m, d.request("SELECT pg_backend_pid()")); got != pid {
			t.Fatalf("%s: the session was not reused, so this proves nothing", name)
		}
	}
}

// The rollback alone would undo most of the state above. A statement that ends
// the transaction shows that the rest is removed too.
func TestSessionStateDoesNotLeakAfterCommit(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	c, err := m.pools.get(t.Context(), d.conn, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"SET app.name = 'alice'", "SET work_mem = '123MB'", "CREATE TEMP TABLE secret (a integer)",
		"PREPARE secret AS SELECT 1", "LISTEN secret", "SELECT pg_advisory_lock(42)", "DECLARE secret CURSOR WITH HOLD FOR SELECT 1",
	} {
		if err := c.pg.Exec(t.Context(), sql).Close(); err != nil {
			t.Fatal(err)
		}
	}
	m.pools.put(c, c.reset())
	r := d.request(`SELECT concat_ws(',', current_setting('app.name', true), current_setting('work_mem') = '123MB',
		to_regclass('pg_temp.secret'), (SELECT count(*) FROM pg_prepared_statements WHERE name <> ''),
		(SELECT count(*) FROM pg_listening_channels()), (SELECT count(*) FROM pg_cursors WHERE name <> ''),
		(SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND pid = pg_backend_pid()))`)
	if got := strings.TrimPrefix(value(t, m, r), ","); got != "f,0,0,0,0" {
		t.Errorf("state left: %s", got)
	}
	if d.sessions() != "1" {
		t.Error("the session was not reused, so this proves nothing")
	}
}

// DISCARD ALL leaves connections of dblink open, with the rights of whoever
// opened them.
func TestSessionsWithHiddenStateAreNotShared(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	pid := value(t, m, d.request("SELECT pg_backend_pid()"))
	d.exec("CREATE EXTENSION dblink")
	connect := "SELECT dblink_connect('secret', 'host=127.0.0.1 dbname=" + d.name + " user=" + d.reader + " password=hunter2')"
	if _, _, err := execute(t, m, d.request(connect)); err != nil {
		t.Logf("dblink: %v", err) // Some servers trust local connections, which dblink refuses.
	}
	if got := value(t, m, d.request("SELECT coalesce(array_to_string(dblink_get_connections(), ','), '')")); got != "" {
		t.Errorf("connections left: %s", got)
	}
	if got := value(t, m, d.request("SELECT pg_backend_pid()")); got == pid {
		t.Error("the session was reused")
	}
}

func TestSettingsDuringAQuery(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	r := d.request("SELECT current_setting('application_name') || '|' || current_setting('lock_timeout') || '|' || current_setting('idle_in_transaction_session_timeout')")
	if got := value(t, m, r); got != "plotgres "+r.ID+"|5s|30s" {
		t.Errorf("settings: %s", got)
	}
	d.awaitNoneActive()
	d.await("the reset of the name", "SELECT bool_and(application_name = 'plotgres') FROM pg_stat_activity WHERE usename = '"+d.reader+"'")
}

func TestStatementTimeout(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	// It also applies to each statement that prepares the execution, so it must be
	// long enough for those on a busy machine.
	const timeout = time.Second
	for _, sql := range []string{
		"SELECT pg_sleep(60)",
		// The timer of the running statement must not be affected.
		"SELECT set_config('statement_timeout', '0', false), pg_sleep(60)",
		"DO $$ BEGIN SET statement_timeout = 0; PERFORM pg_sleep(60); END $$",
	} {
		r := d.request(sql)
		r.Connection.StatementTimeout = timeout
		_, summary, err := execute(t, m, r)
		// Later than this, Plotgres would have stopped the statement, not PostgreSQL.
		if !errors.Is(err, ErrTimedOut) || sqlState(err) != "57014" || summary.Duration >= timeout+deadlineGrace {
			t.Errorf("%s: %v after %s", sql, err, summary.Duration)
		}
		d.awaitNoneActive()
	}

	r := d.request("SELECT pg_sleep(60)")
	done := make(chan error, 1)
	go func() {
		_, _, err := execute(t, m, r)
		done <- err
	}()
	d.awaitActive(r.ID)
	d.exec("SELECT pg_cancel_backend(pid) FROM pg_stat_activity WHERE application_name = 'plotgres " + r.ID + "'")
	if err := <-done; errors.Is(err, ErrTimedOut) || errors.Is(err, ErrCanceled) || sqlState(err) != "57014" {
		t.Errorf("cancelled by a database administrator: %v", err)
	}
}

func TestRowSecurityIdentity(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	d.exec("CREATE TABLE orders (owner text)", "INSERT INTO orders VALUES ('alice'), ('bob'), ('bob')",
		"ALTER TABLE orders ENABLE ROW LEVEL SECURITY", "GRANT SELECT ON orders TO "+d.reader,
		"CREATE POLICY own ON orders USING (owner = current_setting('"+IdentitySetting+"', true))")
	m := newManager(t, nil)
	r := d.request("SELECT count(*) FROM orders")
	if got := value(t, m, r); got != "0" {
		t.Errorf("%s rows without an identity", got)
	}
	r.Connection.ExposeUserIdentity = true
	if _, _, err := execute(t, m, r); !errors.Is(err, ErrNoIdentity) {
		t.Errorf("missing identity: %v", err)
	}
	for user, want := range map[string]string{"alice": "1", "bob": "2", "' OR true --": "0"} {
		r.ID, r.UserIdentity = "as "+user, user
		if got := value(t, m, r); got != want {
			t.Errorf("%s sees %s rows, want %s", user, got, want)
		}
	}
	r.Connection.ExposeUserIdentity = false
	if got := value(t, m, r); got != "0" {
		t.Errorf("%s rows after the identity was turned off", got)
	}
}

// stubborn ignores every request to cancel it.
const stubborn = "DO $$ BEGIN LOOP BEGIN PERFORM pg_sleep(60); EXCEPTION WHEN query_canceled THEN NULL; END; END LOOP; END $$"

func (d *database) active() string {
	d.t.Helper()
	return d.scalar("SELECT count(*) FROM pg_stat_activity WHERE state <> 'idle' AND usename = '" + d.reader + "'")
}

// The slot of a query is free only when PostgreSQL does not run it any more, also if it ignores that it is cancelled.
func TestStubbornQueriesEnd(t *testing.T) {
	t.Parallel()
	for name, stop := range map[string]func(*Manager, string){
		"time limit": nil,
		"cancelled":  func(m *Manager, id string) { m.Cancel(id) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := newDatabase(t)
			d.conn.MaxConnections = 2
			m := newManager(t, nil)
			// Somebody else's query of the same role has to go on.
			other := d.request("SELECT pg_sleep(120)")
			other.Principal, other.Connection.StatementTimeout = "other", 3*time.Minute
			ended := background(t.Context(), m, other, new(table))
			d.awaitActive(other.ID)

			r := d.request(stubborn)
			if stop == nil {
				r.Connection.StatementTimeout = time.Second
			}
			done := background(t.Context(), m, r, new(table))
			want := ErrTimedOut
			if stop != nil {
				d.awaitActive(r.ID)
				stop(m, r.ID)
				want = ErrCanceled
			}
			if err := wait(t, done); !errors.Is(err, want) {
				t.Errorf("ended with %v, want %v", err, want)
			}
			awaitSlots(t, m, 1)
			if got := d.active(); got != "1" {
				t.Errorf("%s queries are active once the slot is free, want the other one", got)
			}
			select {
			case err := <-ended:
				t.Errorf("the query of somebody else ended: %v", err)
			default:
			}
		})
	}
}

// Behind a pooler, the server has another process than the one that the session was told.
func TestStubbornSignedQueriesEnd(t *testing.T) {
	t.Parallel()
	everyWay(t, func(t *testing.T, d *database) {
		m := newManager(t, nil)
		r := d.as("alice", stubborn)
		done := background(t.Context(), m, r, new(table))
		d.awaitActive(r.ID)
		m.Cancel(r.ID)
		if err := wait(t, done); !errors.Is(err, ErrCanceled) {
			t.Errorf("ended with %v, want %v", err, ErrCanceled)
		}
		awaitSlots(t, m, 0)
		if got := d.scalar("SELECT count(*) FROM pg_stat_activity WHERE wait_event = 'PgSleep' AND application_name = 'plotgres " + r.ID + "'"); got != "0" {
			t.Errorf("%s queries still run", got)
		}
	})
}

// A process can have the identifier of one that ended. Only the transaction tells them apart.
func TestEndingLeavesOtherTransactions(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	d.conn.MaxConnections = 2
	m := newManager(t, nil)
	r := d.request("SELECT pg_sleep(60)")
	done := background(t.Context(), m, r, new(table))
	d.awaitActive(r.ID)
	of := " FROM pg_stat_activity WHERE application_name = 'plotgres " + r.ID + "'"
	pid := d.scalar("SELECT pid" + of)
	// Not every process of the role: once this one is gone, its execution opens a session to make sure of that too.
	runs := func() string { return d.scalar("SELECT count(*) FROM pg_stat_activity WHERE pid = " + pid) }
	m.end(d.conn, backend{pid: pid, transaction: "1.000000"})
	if got := runs(); got != "1" {
		t.Fatalf("%s processes %s, want 1", got, pid)
	}
	m.end(d.conn, backend{pid: pid, transaction: d.scalar("SELECT extract(epoch FROM xact_start)" + of)})
	if got := runs(); got != "0" {
		t.Errorf("the process %s is still there", pid)
	}
	if err := wait(t, done); err == nil {
		t.Error("the query succeeded")
	}
}

// Whatever one person leaves in a session is gone before the next one gets it, also what proves who they are, and also with a
// pooler between. All of it was committed, so the rollback alone removes nothing.
func TestTheIdentityOfAPersonDoesNotStay(t *testing.T) {
	t.Parallel()
	everyWay(t, func(t *testing.T, d *database) {
		other := d.reader + "_other"
		d.exec("CREATE ROLE "+other, "GRANT "+other+" TO "+d.reader)
		t.Cleanup(func() { d.exec("DROP ROLE " + other) })
		m := newManager(t, func(o *Options) { o.MaxTotal = 1 }) // Everybody gets the same session.
		if got := outcome(t, m, d.as("alice", "SELECT item FROM orders")); got != "alices-secret\n" {
			t.Fatalf("alice sees %q", got)
		}
		c, err := m.pools.get(t.Context(), d.conn, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, sql := range []string{
			"SELECT set_config('" + IdentitySetting + "', 'alice', false), set_config('plotgres.signed_user', 'alice', false)", "SET ROLE " + other,
			"RESET ROLE", "CREATE TEMP TABLE kept (a text)", "INSERT INTO kept VALUES ('alices-secret')",
			"PREPARE kept AS SELECT 'alices-secret'", "SELECT pg_advisory_lock(42)", "SET ROLE " + other,
			// And a transaction that is still open, and failed.
			"BEGIN",
		} {
			if err := c.pg.Exec(t.Context(), sql).Close(); err != nil {
				t.Fatalf("%s: %v", sql, err)
			}
		}
		_ = c.pg.Exec(t.Context(), "SELECT 1 / 0").Close()
		usable := c.reset()
		if usable {
			left := c.pg.ExecParams(t.Context(), `SELECT concat_ws(',', coalesce(current_setting('`+IdentitySetting+`', true), ''),
				coalesce(current_setting('plotgres.signed_user', true), ''), current_user = session_user, to_regclass('pg_temp.kept') IS NULL,
				(SELECT count(*) FROM pg_prepared_statements WHERE name <> ''),
				(SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND pid = pg_backend_pid()))`, nil, nil, nil, nil).Read()
			if left.Err != nil || string(left.Rows[0][0]) != ",,t,t,0,0" {
				t.Errorf("a session that counts as clean has %q, %v", left.Rows, left.Err)
			}
		} else {
			t.Error("the session was not cleaned, so this proves nothing")
		}
		m.pools.put(c, usable)
		if got := outcome(t, m, d.as("bob", "SELECT item FROM orders")); got != secretOfBob+"\n" {
			t.Errorf("bob sees %q", got)
		}
	})
}
