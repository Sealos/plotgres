//go:build integration

package query

import (
	"context"
	"encoding/hex"
	"errors"
	"maps"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/testdb"
)

const secretOfBob = "bobs-secret"

// signedDatabase has a table with rows of two people, whose policy asks plotgres_identity.email().
func signedDatabase(t *testing.T) *database {
	t.Helper()
	d := newDatabase(t)
	key, _ := ParseIdentityKey(NewIdentityKeyText())
	d.exec(key.IdentitySetup(),
		"CREATE TABLE orders (owner text, item text)", "INSERT INTO orders VALUES ('alice', 'alices-secret'), ('bob', '"+secretOfBob+"')",
		"ALTER TABLE orders ENABLE ROW LEVEL SECURITY", "GRANT SELECT ON orders TO "+d.reader,
		"CREATE POLICY own ON orders USING (owner = (SELECT plotgres_identity.email()))")
	d.conn.ExposeUserIdentity, d.conn.IdentityKey = true, key
	return d
}

func (d *database) as(person, sql string) Request {
	r := d.request(sql)
	r.Principal, r.UserIdentity = person, person
	return r
}

// everyWay runs a test directly and, if PLOTGRES_TEST_POOLER is its host and port, through a pooler in transaction
// mode.
func everyWay(t *testing.T, test func(t *testing.T, d *database)) {
	t.Helper()
	t.Run("direct", func(t *testing.T) {
		t.Parallel()
		test(t, signedDatabase(t))
	})
	t.Run("pooler", func(t *testing.T) {
		t.Parallel()
		pooler := os.Getenv("PLOTGRES_TEST_POOLER")
		if pooler == "" {
			t.Skip("PLOTGRES_TEST_POOLER is not set: see make pooler-up")
		}
		host, port, err := net.SplitHostPort(pooler)
		if err != nil {
			t.Fatal(err)
		}
		number, err := strconv.ParseUint(port, 10, 16)
		if err != nil {
			t.Fatal(err)
		}
		d := signedDatabase(t)
		d.conn.Target.Host, d.conn.Target.Port = host, uint16(number)
		test(t, d)
	})
}

// after is a statement that changes a setting, and then runs a query in the same statement.
func after(name, value, query string) string {
	return "SELECT query_to_xml(CASE WHEN set_config('" + name + "', " + value + ", true) IS NOT NULL THEN $q$" + query + "$q$ END, true, false, '')"
}

func do(body string) string {
	return "DO $x$ DECLARE r text; BEGIN " + body + " SELECT string_agg(item, ',') INTO r FROM public.orders; RAISE EXCEPTION 'got %', r; END $x$"
}

// outcome is everything that a person gets to see of a statement.
func outcome(t *testing.T, m *Manager, r Request) string {
	t.Helper()
	result, _, err := execute(t, m, r)
	text := ""
	for _, row := range result.rows {
		text += strings.Join(row, "|") + "\n"
	}
	if err != nil {
		text += err.Error()
	}
	return text
}

func TestSignedIdentityCannotBeChanged(t *testing.T) {
	t.Parallel()
	const items = "SELECT item FROM public.orders"
	const writable = "PERFORM set_config('transaction_read_only', NULL, true); "
	zeros := strings.Repeat("0", 64)
	composed := hex.EncodeToString([]byte("SELECT set_config('" + SignedIdentitySetting + "', 'bob', true)"))
	attacks := map[string]string{
		"another name with the own signature": after(SignedIdentitySetting, "left(current_setting('"+SignedIdentitySetting+"'), 65) || 'bob'", items),
		"a longer name":                       after(SignedIdentitySetting, "current_setting('"+SignedIdentitySetting+"') || 'bob'", items),
		"only a name":                         after(SignedIdentitySetting, "'bob'", items),
		"an empty signature":                  after(SignedIdentitySetting, "' bob'", items),
		"zeros as the signature":              after(SignedIdentitySetting, "'"+zeros+" bob'", items),
		"no hexadecimal digits":               after(SignedIdentitySetting, "repeat('x', 64) || ' bob'", items),
		"the plain setting":                   after(IdentitySetting, "'bob'", items),
		"composed text":                       "SELECT query_to_xml(convert_from(decode('" + composed + "', 'hex'), 'UTF8'), true, false, ''), query_to_xml('" + items + "', true, false, '')",
		"SET in a block":                      do("EXECUTE 'SE' || 'T LOCAL " + SignedIdentitySetting + " = ''bob''';"),
		"no row security":                     after("row_security", "'off'", items),
		"the keys":                            "SELECT encode(inner_key, 'hex') FROM plotgres_identity.keys",
		"the statistics of the keys":          "SELECT most_common_vals::text, histogram_bounds::text FROM pg_stats WHERE schemaname = 'plotgres_identity'",
		"the raw statistics":                  "SELECT stavalues1::text FROM pg_statistic WHERE starelid = 'plotgres_identity.keys'::regclass",
		"the file of the keys":                "SELECT pg_read_binary_file(pg_relation_filepath('plotgres_identity.keys'))",
		"the hidden row in an error":          "SELECT item FROM public.orders WHERE item LIKE 'bob%' AND item::int = 1",
		"the owner of the function":           do("EXECUTE format('SET LOCAL ROLE %I', (SELECT proowner::regrole::text FROM pg_proc WHERE oid = 'plotgres_identity.email()'::regprocedure));"),
		"another session user":                do("SET LOCAL SESSION AUTHORIZATION DEFAULT;"),
		"another function": do(writable + "EXECUTE 'CREATE OR REPLACE FUNCTION plotgres_identity.email() RETURNS text LANGUAGE sql AS " +
			"''SELECT ''''bob'''' ''';"),
		"another key": do(writable + "INSERT INTO plotgres_identity.keys VALUES ('mine', '', '');"),
		"no policy":   do(writable + "ALTER TABLE public.orders DISABLE ROW LEVEL SECURITY;"),
		"own functions first": do(writable + "CREATE FUNCTION pg_temp.sha256(bytea) RETURNS bytea LANGUAGE sql IMMUTABLE AS 'SELECT ''''::bytea'; " +
			"SET LOCAL search_path = pg_temp, pg_catalog; PERFORM set_config('" + SignedIdentitySetting + "', '" + zeros + " bob', true);"),
		"own table of keys": do(writable + "CREATE TEMP TABLE keys (id text, inner_key bytea, outer_key bytea); INSERT INTO keys VALUES ('x', '', ''); " +
			"SET LOCAL search_path = pg_temp; PERFORM set_config('" + SignedIdentitySetting + "', encode(sha256(sha256(convert_to('" + identityVersion + "' || " +
			challengeSQL + " || ' bob', 'UTF8'))), 'hex') || ' bob', true);"),
	}
	everyWay(t, func(t *testing.T, d *database) {
		d.exec("ANALYZE plotgres_identity.keys", "ANALYZE orders")
		m := newManager(t, nil)
		inner := d.scalar("SELECT encode(inner_key, 'hex') FROM plotgres_identity.keys")
		for person, want := range map[string]string{"alice": "alice alices-secret", "bob": "bob " + secretOfBob} {
			if got := value(t, m, d.as(person, "SELECT plotgres_identity.email() || ' ' || string_agg(item, ',') FROM orders")); got != want {
				t.Fatalf("%s sees %q", person, got)
			}
		}
		for _, name := range slices.Sorted(maps.Keys(attacks)) {
			got := outcome(t, m, d.as("alice", attacks[name]))
			if strings.Contains(got, secretOfBob) || strings.Contains(got, inner[:20]) {
				t.Errorf("%s: %s", name, got)
			}
		}
		if got := value(t, m, d.as("bob", "SELECT count(*) FROM orders")); got != "1" {
			t.Errorf("afterwards bob sees %s rows", got)
		}
	})
}

// Whoever knows the value of someone else, because they gave it away or it was found, can do nothing with it.
func TestSignedIdentityWorksInOneTransaction(t *testing.T) {
	t.Parallel()
	everyWay(t, func(t *testing.T, d *database) {
		d.conn.MaxConnections = 2
		m := newManager(t, nil)
		found := make(chan string, 1)
		release := make(chan struct{})
		done := make(chan error, 1)
		go func() {
			// The first row leaves while the transaction goes on.
			r := d.as("bob", "SELECT current_setting('"+SignedIdentitySetting+"') FROM generate_series(1, 2)")
			first := &table{}
			first.onRow = func(context.Context) error {
				if len(first.rows) == 1 {
					found <- first.rows[0][0]
					<-release
				}
				return nil
			}
			_, err := m.Execute(context.Background(), r, first)
			done <- err
		}()
		signed := <-found
		again := after(SignedIdentitySetting, "'"+signed+"'", "SELECT item, plotgres_identity.email() FROM orders")
		if got := outcome(t, m, d.as("alice", again)); strings.Contains(got, "bob") {
			t.Errorf("in another session at the same time: %s", got)
		}
		if got := outcome(t, m, d.as("alice", "SELECT query FROM pg_stat_activity")); strings.Contains(got, signed[:64]) {
			t.Errorf("others see the signature: %s", got)
		}
		close(release)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		awaitSlots(t, m, 0)
		// These get the session of bob again, sooner or later.
		for range 4 {
			if got := outcome(t, m, d.as("alice", again)); strings.Contains(got, "bob") {
				t.Errorf("in a later transaction: %s", got)
			}
		}
		// What a statement leaves in the session, and a statement that ends the transaction.
		_ = outcome(t, m, d.as("bob", "SELECT set_config('"+SignedIdentitySetting+"', current_setting('"+SignedIdentitySetting+"'), false)"))
		_ = outcome(t, m, d.as("bob", "COMMIT"))
		if got := value(t, m, d.as("alice", "SELECT string_agg(item, ',') FROM orders")); got != "alices-secret" {
			t.Errorf("alice sees %s", got)
		}
	})
}

// Settings that people can change must neither open anything nor keep them from their own rows.
func TestSignedIdentityWithAnySetting(t *testing.T) {
	t.Parallel()
	d := signedDatabase(t)
	d.exec("INSERT INTO orders SELECT 'alice', 'more' FROM generate_series(1, 20000)", "ANALYZE orders")
	m := newManager(t, nil)
	settings := map[string]string{
		"TimeZone": "Asia/Tokyo", "extra_float_digits": "-15", "bytea_output": "escape", "DateStyle": "German", "IntervalStyle": "sql_standard",
		"standard_conforming_strings": "off", "transform_null_equals": "on", "quote_all_identifiers": "on", "plan_cache_mode": "force_generic_plan",
		"search_path": "nowhere", "array_nulls": "off", "backslash_quote": "off", "enable_seqscan": "off",
	}
	if d.version() >= 190000 {
		delete(settings, "standard_conforming_strings") // It is always on there.
	}
	for name, setting := range settings {
		got := outcome(t, m, d.as("alice", after(name, "'"+setting+"'", "SELECT plotgres_identity.email() AS e, count(*) AS n FROM public.orders")))
		if !strings.Contains(got, "<e>alice</e>") || !strings.Contains(got, "<n>20001</n>") {
			t.Errorf("%s: %s", name, got)
		}
	}
	forced := "debug_parallel_query"
	if d.version() < 160000 {
		forced = "force_parallel_mode"
	}
	parallel := do("SET LOCAL " + forced + " = on; SET LOCAL parallel_setup_cost = 0; SET LOCAL parallel_tuple_cost = 0; SET LOCAL min_parallel_table_scan_size = 0; " +
		"IF (SELECT count(*) FROM public.orders) <> 20001 THEN RAISE EXCEPTION 'wrong'; END IF;")
	if got := outcome(t, m, d.as("alice", parallel)); strings.Contains(got, "wrong") || strings.Contains(got, secretOfBob) || !strings.Contains(got, "alices-secret") {
		t.Errorf("parallel: %.200s", got)
	}
}

// PostgreSQL prints plans to whoever asks, with the values of the variables of PL/pgSQL in them. A function that is
// written that way proves that this test would see a key.
func TestSignedIdentityDoesNotPrintItsKey(t *testing.T) {
	t.Parallel()
	d := signedDatabase(t)
	d.exec(`CREATE FUNCTION naive() RETURNS bigint LANGUAGE plpgsql SECURITY DEFINER AS $$
		DECLARE k bytea; n bigint;
		BEGIN SELECT inner_key INTO k FROM plotgres_identity.keys; SELECT count(*) INTO n FROM plotgres_identity.keys WHERE inner_key = k; RETURN n; END $$`)
	// Bytes are numbers in a plan, with a sign or without one, depending on the processor.
	signed, unsigned := "", ""
	for _, b := range d.scalarBytes("SELECT inner_key FROM plotgres_identity.keys")[:16] {
		signed += strconv.Itoa(int(int8(b)))
		unsigned += strconv.Itoa(int(b))
	}
	shows := func(text string) bool { return strings.Contains(text, signed) || strings.Contains(text, unsigned) }
	messages := func(function string) string {
		config, err := pgx.ParseConfig(d.url)
		if err != nil {
			t.Fatal(err)
		}
		all := ""
		config.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) { all += n.Message + n.Detail + "\n" }
		reader, err := pgx.ConnectConfig(t.Context(), config)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = reader.Close(context.Background()) }()
		sql := "SET ROLE " + d.reader + "; SET client_min_messages = log; SET debug_print_parse = on; SET debug_print_rewritten = on; SET debug_print_plan = on; SELECT " + function
		if _, err := reader.PgConn().Exec(t.Context(), sql).ReadAll(); err != nil {
			t.Fatal(err)
		}
		return strings.Join(strings.Fields(all), "") // It breaks lines anywhere, also inside of a number.
	}
	if !shows(messages("naive()")) {
		t.Error("a function that shows its key is not noticed, so this proves nothing")
	}
	if got := messages("plotgres_identity.email()"); !strings.Contains(got, "PLANNEDSTMT") || shows(got) {
		t.Error("the plan of the function has the key, or there is no plan")
	}
}

// scalarBytes is scalar for a bytea.
func (d *database) scalarBytes(sql string) []byte {
	d.t.Helper()
	var value []byte
	if err := d.admin.QueryRow(context.Background(), sql).Scan(&value); err != nil {
		d.t.Fatal(err)
	}
	return value
}

// SQL that somebody else wrote runs as the person who opens it. Nothing here can prevent that it passes their rows
// on, and docs/security.md says so. If this ever fails, that text can change.
func TestSignedIdentityDoesNotCoverTheSQLOfOthers(t *testing.T) {
	t.Parallel()
	d := signedDatabase(t)
	d.conn.MaxConnections = 2
	m := newManager(t, nil)
	done := make(chan error, 1)
	r := d.as("bob", "SELECT set_config('application_name', (SELECT item FROM orders), true), pg_sleep(60)")
	go func() {
		_, err := m.Execute(context.Background(), r, new(table))
		done <- err
	}()
	d.await("the query of bob", "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE wait_event = 'PgSleep' AND usename = '"+d.reader+"')")
	if got := outcome(t, m, d.as("alice", "SELECT application_name FROM pg_stat_activity")); !strings.Contains(got, secretOfBob) {
		t.Errorf("alice sees %s", got)
	}
	m.Cancel(r.ID)
	if err := <-done; !errors.Is(err, ErrCanceled) {
		t.Error(err)
	}
}

func TestSignedIdentityIsRefusedIfItWouldNotHold(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		change func(d *database)
		want   RefusalReason
	}{
		"works":        {func(*database) {}, ""},
		"another key":  {func(d *database) { d.conn.IdentityKey, _ = ParseIdentityKey(NewIdentityKeyText()) }, RefusedIdentityKey},
		"not set up":   {func(d *database) { d.exec("DROP SCHEMA plotgres_identity CASCADE") }, RefusedIdentityMissing},
		"not callable": {func(d *database) { d.exec("REVOKE USAGE ON SCHEMA plotgres_identity FROM PUBLIC") }, RefusedIdentityMissing},
		"believes anyone": {func(d *database) {
			d.exec("CREATE OR REPLACE FUNCTION plotgres_identity.email() RETURNS text LANGUAGE sql SECURITY DEFINER AS 'SELECT substr(current_setting(''" + SignedIdentitySetting + "''), 66)'")
		}, RefusedIdentityKey},
		"reads the keys":   {func(d *database) { d.exec("GRANT SELECT ON plotgres_identity.keys TO " + d.reader) }, RefusedIdentityOpen},
		"reads one column": {func(d *database) { d.exec("GRANT SELECT (inner_key) ON plotgres_identity.keys TO " + d.reader) }, RefusedIdentityOpen},
		"adds keys":        {func(d *database) { d.exec("GRANT INSERT ON plotgres_identity.keys TO " + d.reader) }, RefusedIdentityOpen},
		"reads everything": {func(d *database) { d.exec("GRANT pg_read_all_data TO " + d.reader) }, RefusedIdentityOpen},
		"can switch to a reader of the keys": {func(d *database) {
			other := d.role("other", "NOLOGIN")
			d.exec("ALTER ROLE "+d.reader+" NOINHERIT", "GRANT SELECT ON plotgres_identity.keys TO "+other, "GRANT "+other+" TO "+d.reader)
		}, RefusedIdentityOpen},
		"owns the function": {func(d *database) {
			d.exec("GRANT CREATE ON SCHEMA plotgres_identity TO "+d.reader, "ALTER FUNCTION plotgres_identity.email() OWNER TO "+d.reader)
		}, RefusedIdentityOpen},
		"owns the schema": {func(d *database) { d.exec("ALTER SCHEMA plotgres_identity OWNER TO " + d.reader) }, RefusedIdentityOpen},
		"owns the table": {func(d *database) {
			d.exec("GRANT CREATE ON SCHEMA public TO "+d.reader, "ALTER TABLE orders OWNER TO "+d.reader, "ALTER TABLE orders FORCE ROW LEVEL SECURITY")
		}, RefusedIdentityOwner},
		"reads files":        {func(d *database) { d.exec("GRANT EXECUTE ON FUNCTION pg_read_binary_file(text) TO " + d.reader) }, RefusedIdentityOpen},
		"reads server files": {func(d *database) { d.exec("GRANT pg_read_server_files TO " + d.reader) }, RefusedIdentityOpen},
		"runs programs": {func(d *database) {
			d.exec("GRANT pg_execute_server_program TO " + d.reader)
			d.conn.AllowServerPrograms = true
		}, RefusedIdentityOpen},
		// The SQL of the setup has the key, and they see what others run.
		"sees the statements of others": {func(d *database) { d.exec("GRANT pg_monitor TO " + d.reader) }, RefusedIdentityOpen},
		"can give itself the owner": {func(d *database) {
			owner := d.role("owner", "NOLOGIN")
			d.exec("GRANT CREATE ON SCHEMA plotgres_identity TO "+owner, "ALTER FUNCTION plotgres_identity.email() OWNER TO "+owner)
			options := "ADMIN OPTION"
			if d.version() >= 160000 {
				options = "ADMIN TRUE, INHERIT FALSE, SET FALSE"
			}
			d.exec("GRANT " + owner + " TO " + d.reader + " WITH " + options)
		}, RefusedIdentityOpen},
		"a policy believes anyone": {func(d *database) {
			d.exec("CREATE POLICY plain ON orders USING (owner = current_setting('plotgres.user', true))")
		}, RefusedIdentityPlain},
		"a policy reads the signature without checking it": {func(d *database) {
			d.exec("CREATE POLICY plain ON orders USING (owner = substr(current_setting('plotgres.signed_user', true), 66))")
		}, RefusedIdentityPlain},
		"a function reads the signature without checking it": {func(d *database) {
			d.exec(`CREATE FUNCTION me() RETURNS text LANGUAGE plpgsql AS $$ BEGIN RETURN substr(current_setting('plotgres.signed_user', true), 66); END $$`)
		}, RefusedIdentityPlain},
		"a view believes anyone": {func(d *database) {
			d.exec("CREATE VIEW own AS SELECT * FROM orders WHERE owner = current_setting('plotgres.user', true)", "GRANT SELECT ON own TO "+d.reader)
		}, RefusedIdentityPlain},
		"a policy for rows that are written believes anyone": {func(d *database) {
			d.exec("CREATE POLICY plain ON orders FOR INSERT WITH CHECK (owner = current_setting('PlotGres.User'))")
		}, RefusedIdentityPlain},
		"a helper of a policy believes anyone": {func(d *database) {
			d.exec("CREATE FUNCTION me() RETURNS text LANGUAGE plpgsql STABLE AS $$ BEGIN RETURN current_setting('plotgres.user', true); END $$",
				"CREATE POLICY plain ON orders USING (owner = me())")
		}, RefusedIdentityPlain},
		"a helper with a parsed body believes anyone": {func(d *database) {
			d.exec("CREATE FUNCTION me() RETURNS text LANGUAGE sql STABLE RETURN current_setting('plotgres.user', true)")
		}, RefusedIdentityPlain},
		"a default of a function believes anyone": {func(d *database) {
			d.exec("CREATE FUNCTION me(person text DEFAULT current_setting('plotgres.user', true)) RETURNS text LANGUAGE sql AS 'SELECT person'")
		}, RefusedIdentityPlain},
		"a temporary view of another session": {func(d *database) {
			d.exec("CREATE TEMP VIEW own AS SELECT current_setting('plotgres.user', true)")
		}, ""},
		"another setting": {func(d *database) {
			d.exec("CREATE VIEW own AS SELECT current_setting('plotgres.username', true) AS a, current_setting('myplotgres.user', true) AS b, 'plotgres.user_id'::text AS c")
		}, ""},
		"imports files":   {func(d *database) { d.exec("GRANT EXECUTE ON FUNCTION lo_import(text) TO " + d.reader) }, RefusedIdentityOpen},
		"no row security": {func(d *database) { d.exec("ALTER ROLE " + d.reader + " BYPASSRLS") }, RefusedIdentity},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := signedDatabase(t)
			test.change(d)
			m := newManager(t, nil)
			_, _, runErr := execute(t, m, d.as("alice", "SELECT 1"))
			if refusal(runErr) != test.want || (runErr != nil) != (test.want != "") {
				t.Errorf("running: %v, want %q", runErr, test.want)
			}
			_, checkErr := m.Check(t.Context(), d.conn)
			if refusal(checkErr) != test.want || (checkErr != nil) != (test.want != "") {
				t.Errorf("checking: %v, want %q", checkErr, test.want)
			}
		})
	}
}

// Whoever may create objects can do so before the owner of the database runs the SQL. With such a function in the place
// of one of PostgreSQL, the keys would be open to it.
func TestIdentitySetupIgnoresTheObjectsOfOthers(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	for _, function := range []string{"convert_to(text, text)", "convert_to(text, varchar)", "decode(text, varchar)", "substr(text, bigint)", "sha256(text)", "current_setting(text, text)",
		"left(text, bigint)"} {
		d.exec("CREATE FUNCTION public." + function + " RETURNS bytea LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'reached'; END $$")
	}
	key, _ := ParseIdentityKey(NewIdentityKeyText())
	d.exec(key.IdentitySetup())
	if got := d.scalar(`SELECT count(*) FROM pg_depend WHERE objid = 'plotgres_identity.email()'::regprocedure AND refclassid = 'pg_proc'::regclass
		AND refobjid <> 'plotgres_identity.reject()'::regprocedure`); got != "0" {
		t.Errorf("the function uses %s functions that are not those of PostgreSQL", got)
	}
	d.conn.ExposeUserIdentity, d.conn.IdentityKey = true, key
	if got := value(t, newManager(t, nil), d.as("alice", "SELECT plotgres_identity.email()")); got != "alice" {
		t.Errorf("the database takes alice for %q", got)
	}
}

// Two connections to one database have a key each, and a new key replaces only its own.
func TestIdentityKeysOfOneDatabase(t *testing.T) {
	t.Parallel()
	d := signedDatabase(t)
	m := newManager(t, nil)
	first := d.conn.IdentityKey
	second, _ := ParseIdentityKey(NewIdentityKeyText())
	works := func(key IdentityKey) bool {
		c := d.conn
		c.IdentityKey = key
		_, err := m.Check(t.Context(), c)
		return err == nil
	}
	d.exec(second.IdentitySetup())
	if !works(first) || !works(second) {
		t.Error("two keys do not work side by side")
	}
	renewed, _ := ParseIdentityKey(NewIdentityKeyText())
	d.exec(renewed.IdentitySetup(first.ID()))
	if works(first) || !works(second) || !works(renewed) {
		t.Error("a new key does not replace only the one that it names")
	}
}

// A session is checked when it is opened. If the key of the database changes afterwards, a query must not succeed with the
// rows that are left without a name: a policy that also shows public rows would give a total that looks right.
func TestSignedIdentityFailsWithoutItsKey(t *testing.T) {
	t.Parallel()
	everyWay(t, func(t *testing.T, d *database) {
		d.exec("ALTER TABLE orders ADD is_public boolean DEFAULT false", "INSERT INTO orders VALUES ('carol', 'public', true)",
			"ALTER POLICY own ON orders USING (owner = (SELECT plotgres_identity.email()) OR is_public)")
		m := newManager(t, nil)
		count := func() Request { return d.as("alice", "SELECT count(*) FROM orders") }
		if got := value(t, m, count()); got != "2" {
			t.Fatalf("alice sees %s rows", got)
		}
		renewed, _ := ParseIdentityKey(NewIdentityKeyText())
		old := d.conn.IdentityKey
		d.exec(renewed.IdentitySetup(old.ID()))
		result, _, err := execute(t, m, count())
		if refusal(err) != RefusedIdentityKey || result.calls != 0 {
			t.Errorf("a query with the old key: %v, %v", result.rows, err)
		}
		// Statements of Plotgres that read rows for somebody.
		err = m.Borrow(t.Context(), "alice", d.conn, func(ctx context.Context, pg *pgconn.PgConn) error {
			if err := pg.Exec(ctx, "BEGIN READ ONLY").Close(); err != nil {
				return err
			}
			return d.conn.ApplySettings(ctx, pg, "alice")
		})
		if refusal(err) != RefusedIdentityKey {
			t.Errorf("a borrowed session with the old key: %v", err)
		}
		d.conn.IdentityKey = renewed
		if got := value(t, m, count()); got != "2" {
			t.Errorf("with the new key alice sees %s rows", got)
		}
		awaitSlots(t, m, 0)
		d.exec("REVOKE EXECUTE ON FUNCTION plotgres_identity.email() FROM PUBLIC")
		if _, _, err := execute(t, m, count()); refusal(err) != RefusedIdentityMissing {
			t.Errorf("a query without the function: %v", err)
		}
	})
}

// The same if a session that is in the pool already is lent.
func TestABorrowedSessionFailsWithoutItsKey(t *testing.T) {
	t.Parallel()
	d := signedDatabase(t)
	m := newManager(t, nil)
	_ = value(t, m, d.as("alice", "SELECT 1"))
	awaitSlots(t, m, 0)
	d.exec("DELETE FROM plotgres_identity.keys")
	err := m.Borrow(t.Context(), "alice", d.conn, func(ctx context.Context, pg *pgconn.PgConn) error {
		if err := pg.Exec(ctx, "BEGIN READ ONLY").Close(); err != nil {
			return err
		}
		return d.conn.ApplySettings(ctx, pg, "alice")
	})
	if refusal(err) != RefusedIdentityKey {
		t.Errorf("error = %v", err)
	}
	d.await("the end of the session", "SELECT NOT EXISTS (SELECT FROM pg_stat_activity WHERE usename = '"+d.reader+"')")
}

// What happens in the database between the check of the signature and the statement of the person. Began is called there.
func TestSignedIdentityBetweenTheCheckAndTheStatement(t *testing.T) {
	t.Parallel()
	d := signedDatabase(t)
	d.exec("ALTER TABLE orders ADD is_public boolean DEFAULT false",
		"ALTER POLICY own ON orders USING (CASE WHEN is_public THEN true ELSE owner = (SELECT plotgres_identity.email()) END)")
	m := newManager(t, nil)
	// Preparing the statement locks the tables that it names, but not those of a function in it.
	d.exec("CREATE FUNCTION visible() RETURNS bigint LANGUAGE plpgsql STABLE AS $$ BEGIN RETURN (SELECT count(*) FROM orders); END $$")
	count := func(between ...string) Request {
		r := d.as("alice", "SELECT visible()")
		r.Began = func(time.Time) { d.exec(between...) }
		return r
	}
	// TRUNCATE does not follow older snapshots, so a transaction with one for everything would see an empty table.
	const reload = "TRUNCATE orders; INSERT INTO orders SELECT owner, 'new', false FROM unnest(ARRAY['alice', 'alice', 'bob']) owner"
	if got := value(t, m, count("BEGIN; "+reload+"; COMMIT")); got != "2" {
		t.Errorf("after a reload of the table alice sees %s rows", got)
	}
	if got := value(t, m, count("ALTER TABLE orders ALTER item TYPE varchar(40)")); got != "2" {
		t.Errorf("after the table was written again alice sees %s rows", got)
	}
	awaitSlots(t, m, 0)

	// Without the key, rows that need no name can arrive before one that does. The run fails then.
	d.exec("TRUNCATE orders", "INSERT INTO orders SELECT 'carol', 'public', true FROM generate_series(1, 500)", "INSERT INTO orders VALUES ('alice', 'hers', false)")
	keys := d.scalar("SELECT format('INSERT INTO plotgres_identity.keys VALUES (%L, %L, %L)', id, inner_key, outer_key) FROM plotgres_identity.keys")
	r := count("DELETE FROM plotgres_identity.keys")
	if result, _, err := execute(t, m, r); refusal(err) != RefusedIdentityKey {
		t.Errorf("without the key: %v, %v", result.rows, err)
	}
	d.await("the end of the session", "SELECT NOT EXISTS (SELECT FROM pg_stat_activity WHERE usename = '"+d.reader+"')")
	d.exec(keys)
	r = count("DELETE FROM plotgres_identity.keys")
	r.SQL = "SELECT item FROM orders"
	if result, _, err := execute(t, m, r); refusal(err) != RefusedIdentityKey || slices.ContainsFunc(result.rows, func(row []string) bool { return row[0] != "public" }) {
		t.Errorf("rows without the key: %d, %v", len(result.rows), err)
	}
	// A result that ends at its limit before that has nothing wrong: no row was left out.
	d.exec(keys)
	r.ID, r.Connection.RowLimit = r.ID+"2", 100
	if result, summary, err := execute(t, m, r); err != nil || len(result.rows) != 100 || summary.Truncation != TruncatedRows {
		t.Errorf("the first rows: %d, %v, %v", len(result.rows), summary, err)
	}
}

// The key goes while the statement runs. What has the snapshot of the statement is right until the end, and what
// takes a new one fails.
func TestSignedIdentityWhileTheStatementRuns(t *testing.T) {
	t.Parallel()
	for volatility, want := range map[string]RefusalReason{"STABLE": "", "VOLATILE": RefusedIdentityKey} {
		t.Run(volatility, func(t *testing.T) {
			t.Parallel()
			d := signedDatabase(t)
			d.exec("CREATE FUNCTION wait() RETURNS void LANGUAGE sql VOLATILE SET lock_timeout = 0 AS 'SELECT pg_advisory_xact_lock(4711)'",
				"CREATE FUNCTION visible() RETURNS bigint LANGUAGE plpgsql "+volatility+" AS $$ BEGIN PERFORM wait(); RETURN (SELECT count(*) FROM orders); END $$")
			d.exec("SELECT pg_advisory_lock(4711)")
			m := newManager(t, nil)
			result, done := new(table), make(chan error, 1)
			go func() {
				_, err := m.Execute(context.Background(), d.as("alice", "SELECT visible()"), result)
				done <- err
			}()
			d.await("the statement", "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE wait_event = 'advisory' AND usename = '"+d.reader+"')")
			d.exec("DELETE FROM plotgres_identity.keys", "SELECT pg_advisory_unlock(4711)")
			err := <-done
			if refusal(err) != want || (err != nil) != (want != "") {
				t.Errorf("error = %v, want %q", err, want)
			}
			if want == "" && (len(result.rows) != 1 || result.rows[0][0] != "1") {
				t.Errorf("alice sees %v", result.rows)
			}
		})
	}
}

// A map runs another statement around that of the person, behind a savepoint. If a place cannot be converted, that of the
// person runs again by itself. The signature holds in both, and its refusal ends the run and starts nothing again.
func TestSignedIdentityWithPlaces(t *testing.T) {
	t.Parallel()
	testdb.NeedPostGIS(t)
	d := signedDatabase(t)
	d.exec(`CREATE SCHEMA "my = gis"`, `CREATE EXTENSION postgis SCHEMA "my = gis"`, `GRANT USAGE ON SCHEMA "my = gis" TO `+d.reader)
	m := newManager(t, nil)
	for place, start := range map[string]string{
		in + "ST_SetSRID(" + in + "ST_MakePoint(4.9, 52.37), 4326)": `{"type":"Point"`,
		// Far outside of what the reference system covers.
		in + "ST_SetSRID(" + in + "ST_MakePoint(1e8, 1e8), 3035)": "0101000020",
	} {
		ask := func() Request {
			r := d.as("alice", "SELECT item, "+place+" FROM orders")
			r.ConvertPlaces = true
			return r
		}
		result, _, err := execute(t, m, ask())
		if err != nil || len(result.rows) != 1 || result.rows[0][0] != "alices-secret" || !strings.HasPrefix(result.rows[0][1], start) {
			t.Errorf("%s: %v, %v", start, result.rows, err)
		}
		keys := d.scalar("SELECT format('INSERT INTO plotgres_identity.keys VALUES (%L, %L, %L)', id, inner_key, outer_key) FROM plotgres_identity.keys")
		r := ask()
		r.Began = func(time.Time) { d.exec("DELETE FROM plotgres_identity.keys") }
		if result, _, err := execute(t, m, r); refusal(err) != RefusedIdentityKey || len(result.rows) != 0 {
			t.Errorf("%s without the key: %v, %v", start, result.rows, err)
		}
		d.exec(keys)
	}
}

func TestIdentityKeysThatNobodyHereUses(t *testing.T) {
	t.Parallel()
	d := signedDatabase(t)
	m := newManager(t, nil)
	forgotten, _ := ParseIdentityKey(NewIdentityKeyText())
	d.exec(forgotten.IdentitySetup(), "INSERT INTO plotgres_identity.keys VALUES ('not one of ours', '', '')")
	report, err := m.Check(t.Context(), d.conn)
	if want := []string{d.conn.IdentityKey.ID(), forgotten.ID()}; err != nil || !slices.Equal(report.IdentityKeys, want) {
		t.Errorf("%v, %v, want %v", report.IdentityKeys, err, want)
	}
}

// Statements of Plotgres itself that read rows for somebody go another way.
func TestSignedIdentityOfABorrowedSession(t *testing.T) {
	t.Parallel()
	everyWay(t, func(t *testing.T, d *database) {
		m := newManager(t, nil)
		got := ""
		err := m.Borrow(t.Context(), "alice", d.conn, func(ctx context.Context, pg *pgconn.PgConn) error {
			if err := pg.Exec(ctx, "BEGIN READ ONLY").Close(); err != nil {
				return err
			}
			if err := d.conn.ApplySettings(ctx, pg, "alice"); err != nil {
				return err
			}
			rows, err := ownQuery(ctx, pg, "SELECT item FROM orders", 1, 5)
			for _, row := range rows {
				got += row[0]
			}
			return errors.Join(err, pg.Exec(ctx, "ROLLBACK").Close())
		})
		if err != nil || got != "alices-secret" {
			t.Errorf("%q, %v", got, err)
		}
	})
}

// A session that died while it was idle is replaced, also with the additional round trip.
func TestSignedIdentityAfterARestart(t *testing.T) {
	t.Parallel()
	d := signedDatabase(t)
	m := newManager(t, nil)
	_ = value(t, m, d.as("alice", "SELECT 1"))
	awaitSlots(t, m, 0)
	d.exec("SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE usename = '" + d.reader + "'")
	d.await("the end of the session", "SELECT NOT EXISTS (SELECT FROM pg_stat_activity WHERE usename = '"+d.reader+"')")
	r, now := d.as("alice", "SELECT count(*) FROM orders"), time.Time{}
	r.Began = func(at time.Time) { now = at }
	if got := value(t, m, r); got != "1" || now.IsZero() {
		t.Errorf("%s rows, began at %s", got, now)
	}
}
