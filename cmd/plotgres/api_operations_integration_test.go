//go:build integration

package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	netmail "net/mail"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/address/addresstest"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testslack"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

// work runs the background jobs of an instance until the test ends.
func (a *api) work() {
	ctx, stop := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Go(func() { a.modules.background(ctx, ctx) })
	a.t.Cleanup(func() {
		stop()
		wg.Wait()
	})
}

func (a *api) exec(sql string, args ...any) {
	a.t.Helper()
	if _, err := a.metadata.Exec(a.t.Context(), sql, args...); err != nil {
		a.t.Fatalf("%s: %v", sql, err)
	}
}

func TestOldRecordsAreDeletedByEitherInstance(t *testing.T) {
	t.Parallel()
	a := newAPI(t, func(c *config.Config) { c.HistoryDays, c.HistoryRows, c.AuditDays = 30, 2000, 60 })
	a.exec(`INSERT INTO plotgres.executions (id, user_id, kind, sql, status, started_at)
		SELECT gen_random_uuid(), $1, 'sql', 'SELECT 1', 'interrupted', now() - i * interval '10 minutes' FROM generate_series(1, 6000) i`, a.admin.id)
	a.exec(`INSERT INTO plotgres.executions (id, user_id, kind, sql, status, started_at)
		VALUES (gen_random_uuid(), $1, 'sql', 'SELECT 1', 'running', now() - interval '300 days')`, a.admin.id)
	a.exec(`INSERT INTO plotgres.audit_events (action, occurred_at) SELECT 'signed_out', now() - i * interval '1 day' FROM generate_series(1, 100) i`)
	a.exec(`INSERT INTO plotgres.audit_event_changes (event_id, position, field) SELECT id, 1, 'name' FROM plotgres.audit_events`)

	b := a.another()
	a.work()
	b.work()
	a.await("the end of the old records", func() bool {
		return scan[string](t, a.metadata, `SELECT concat_ws(' ', (SELECT count(*) FROM plotgres.executions),
			(SELECT count(*) FROM plotgres.audit_events), (SELECT count(*) FROM plotgres.audit_event_changes))`) == "2001 59 59"
	})
	// The one that seems to be running for 300 days still counts as running.
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions WHERE status = 'running'"); n != 1 {
		t.Errorf("%d running executions", n)
	}
	// People go on working meanwhile, and what they do now stays.
	connection := a.connection()
	a.admin.run(connection, "SELECT 1")
	if entry := a.lastExecution(); entry["status"] != "succeeded" {
		t.Errorf("history = %v", entry)
	}
}

func TestCancelAtAnotherInstance(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	b := a.another()
	a.work()
	b.work()
	id := a.connection()
	owner, other := a.person("Owner", server.RoleEditor), a.person("Other", server.RoleEditor)
	a.grant(id, owner, access.SQL)
	a.grant(id, other, access.SQL)
	for _, who := range []*person{owner, a.admin} {
		response := owner.start(t.Context(), "POST", "/api/connections/"+id+"/run", object{"sql": "SELECT pg_sleep(60)"})
		a.awaitActive(1)
		execution := response.Header.Get("Plotgres-Execution-Id")
		path := "/api/executions/" + execution + "/cancel"
		if running := a.admin.at(b).history("/api/executions/all?status=running"); len(running) != 1 || running[0]["id"] != execution {
			t.Errorf("running = %v", running)
		}
		other.at(b).send("POST", path, nil).wantError(http.StatusNotFound, "not_found")
		if scan[bool](t, a.metadata, "SELECT cancel_requested_at IS NOT NULL FROM plotgres.executions WHERE id = $1", execution) {
			t.Error("someone else could ask for it")
		}
		started := time.Now()
		who.at(b).send("POST", path, nil).want(http.StatusNoContent)
		who.at(b).send("POST", path, nil) // Impatient. It may have ended already.
		if r := parse(t, readAll(t, response)); r.failure()["code"] != "query_canceled" {
			t.Errorf("the result ends with %v", r.last)
		}
		if took := time.Since(started); took > 15*time.Second {
			t.Errorf("it took %s", took)
		}
		a.awaitActive(0)
		if entry := owner.history("/api/executions")[0]; entry["status"] != "canceled" {
			t.Errorf("history = %v", entry)
		}
		who.at(b).send("POST", path, nil).wantError(http.StatusNotFound, "not_found")
	}
	// Nobody is left to stop the query of an instance that died.
	dead := scan[string](t, a.metadata, `INSERT INTO plotgres.executions (id, user_id, kind, sql, last_seen_at)
		VALUES (gen_random_uuid(), $1, 'sql', 'SELECT 1', now() - interval '3 minutes') RETURNING id::text`, owner.id)
	a.admin.send("POST", "/api/executions/"+dead+"/cancel", nil).wantError(http.StatusNotFound, "not_found")
}

func TestHistoryFilters(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	first, second := a.connection(), a.connection()
	editor := a.person("Editor", server.RoleEditor)
	insert := func(who *person, connection, status, name string, seconds any) {
		a.exec(`INSERT INTO plotgres.executions (id, user_id, connection_id, kind, sql, status, row_count, duration_ms, started_at)
			VALUES (gen_random_uuid(), $1, $2, 'sql', $3, $4::text, CASE WHEN $5::float8 IS NOT NULL THEN 1 END, $5 * 1000, now() + interval '1 second' * (SELECT count(*) FROM plotgres.executions))`,
			who.id, connection, name, status, seconds)
	}
	insert(a.admin, first, "succeeded", "a", 3.0)
	insert(editor, first, "failed", "b", 1.0)
	insert(editor, second, "succeeded", "c", 2.0)
	insert(editor, second, "running", "d", nil)
	insert(a.admin, second, "timed_out", "e", 9.0)
	for query, want := range map[string]string{
		"":                                    "e d c b a",
		"?status=":                            "e d c b a",
		"?user_id=" + editor.id:               "d c b",
		"?connection_id=" + first:             "b a",
		"?status=succeeded":                   "c a",
		"?status=running":                     "d",
		"?order=slowest":                      "e a c b",
		"?order=slowest&user_id=" + editor.id: "c b",
		"?status=succeeded&connection_id=" + second + "&user_id=" + editor.id: "c",
		"?status=canceled": "",
	} {
		var got []string
		for _, entry := range a.admin.history("/api/executions/all" + query) {
			got = append(got, entry["sql"].(string))
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s gives %v, want %s", query, got, want)
		}
	}
	for query, code := range map[string]string{"status=king": "invalid_status", "order=up": "invalid_order", "order=oldest": "invalid_order", "order=oldest&status=failed": "invalid_order"} {
		a.admin.send("GET", "/api/executions/all?"+query, nil).wantError(http.StatusUnprocessableEntity, code)
	}
	a.admin.send("GET", "/api/executions/all?user_id=x", nil).wantError(http.StatusNotFound, "not_found")

	// Pages of the slowest have every execution once, also if many take equally long.
	a.exec(`INSERT INTO plotgres.executions (id, user_id, kind, sql, status, row_count, duration_ms)
		SELECT gen_random_uuid(), $1, 'sql', 'SELECT 1', 'succeeded', 1, i / 40 FROM generate_series(1, 116) i`, a.admin.id)
	seen, last, pages := map[string]bool{}, 1e9, 0
	for path := "/api/executions/all?order=slowest"; ; pages++ {
		page := a.admin.send("GET", path, nil).want(http.StatusOK).decode()
		for _, entry := range page["executions"].([]any) {
			duration := entry.(object)["duration_ms"].(float64)
			if duration > last {
				t.Errorf("%v comes after %v", duration, last)
			}
			last = duration
			seen[entry.(object)["id"].(string)] = true
		}
		if page["next_before"] == nil {
			break
		}
		path = "/api/executions/all?order=slowest&before=" + page["next_before"].(string)
	}
	if len(seen) != 120 || pages != 2 {
		t.Errorf("%d executions in %d more pages", len(seen), pages)
	}
}

func TestEveryRunningQueryIsListed(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	editor := a.person("Editor", server.RoleEditor)
	insert := func(who *person, count int, sql, before string) {
		a.exec(`INSERT INTO plotgres.executions (id, user_id, connection_id, kind, sql, started_at)
			SELECT gen_random_uuid(), $1, $2, 'sql', i || $3::text, now() - $4::interval - i * interval '1 second' FROM generate_series(1, $5) i`,
			who.id, connection, sql, before, count)
	}
	insert(a.admin, 1, " short", "2 days")
	// 40 MB together, in characters of two bytes.
	insert(editor, 200, " "+strings.Repeat("é", 100_000), "1 day")
	a.exec(`INSERT INTO plotgres.executions (id, user_id, kind, sql, status) VALUES (gen_random_uuid(), $1, 'sql', 'ended', 'interrupted')`, a.admin.id)

	got := a.admin.send("GET", "/api/executions/all?status=running&order=oldest", nil).want(http.StatusOK)
	if len(got.body) > 2_000_000 {
		t.Errorf("the answer has %d bytes", len(got.body))
	}
	page := got.decode()
	entries := page["executions"].([]any)
	if len(entries) != 201 || page["next_before"] != nil {
		t.Fatalf("%d entries, and then %v", len(entries), page["next_before"])
	}
	for i, each := range entries {
		e := each.(object)
		sql, length := []rune(e["sql"].(string)), 10_000
		if i == 0 {
			if string(sql) != "1 short" || e["sql_cut"] != false {
				t.Errorf("the oldest one is %v", e)
			}
			continue
		}
		if i > 51 { // After 1 MB.
			length = 200
		}
		// The higher the number, the older it is.
		if !strings.HasPrefix(string(sql), fmt.Sprintf("%d é", 201-i)) || len(sql) != length || e["sql_cut"] != true {
			t.Fatalf("entry %d has %d characters and starts with %.10s", i, len(sql), string(sql))
		}
	}
	if own := a.admin.history("/api/executions/all?status=running&order=oldest&user_id=" + a.admin.id); len(own) != 1 {
		t.Errorf("%d entries of one person", len(own))
	}
	editor.send("GET", "/api/executions/all?status=running&order=oldest", nil).wantError(http.StatusForbidden, "forbidden")
}

// PostgreSQL may use one plan of a prepared statement for all values. This looks at that
// plan of the statements that were really sent, whichever it would use now.
func TestListsFindWhatIsRareWithAnIndex(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	common, rare := a.connection(), a.connection()
	a.exec(`INSERT INTO plotgres.executions (id, user_id, connection_id, kind, sql, status, started_at)
		SELECT gen_random_uuid(), $1, CASE WHEN i > 19990 THEN $3::uuid ELSE $2 END, 'sql', 'SELECT 1',
			CASE WHEN i % 9000 = 0 THEN 'running' ELSE 'interrupted' END, now() - i * interval '1 minute'
		FROM generate_series(1, 20000) i`, a.admin.id, common, rare)
	a.exec(`INSERT INTO plotgres.audit_events (action, occurred_at)
		SELECT CASE WHEN i > 19990 THEN 'question_deleted' ELSE 'signed_out' END, now() - i * interval '1 minute' FROM generate_series(1, 20000) i`)
	a.exec("ANALYZE plotgres.executions, plotgres.audit_events")

	for _, test := range []struct{ path, table, index string }{
		{"/api/executions/all?status=running&order=oldest", "executions", "executions_running_idx"},
		{"/api/executions/all?status=running&order=oldest&user_id=" + a.admin.id, "executions", "executions_running_idx"},
		{"/api/executions/all?status=running", "executions", "executions_running_idx"},
		{"/api/executions/all?connection_id=" + rare, "executions", "executions_connection_id_idx"},
		{"/api/audit-events?kind=deletion", "audit_events", "audit_events_action_idx"},
	} {
		// So that only the statement of this request is left.
		a.pool.Reset()
		a.admin.send("GET", test.path, nil).want(http.StatusOK)
		plans := a.plans("." + test.table + " e")
		if len(plans) != 1 {
			t.Fatalf("%s: %d statements", test.path, len(plans))
		}
		if !strings.Contains(plans[0], test.index) {
			t.Errorf("%s does not use %s:\n%s", test.path, test.index, plans[0])
		}
	}
}

// plans returns the generic plans of the prepared statements that have this text.
func (a *api) plans(text string) (plans []string) {
	a.t.Helper()
	ctx := a.t.Context()
	for _, conn := range a.pool.AcquireAllIdle(ctx) {
		func() {
			defer conn.Release()
			query := func(sql string, args ...any) []string {
				a.t.Helper()
				rows, _ := conn.Query(ctx, sql, args...)
				lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
				if err != nil {
					a.t.Fatalf("%s: %v", sql, err)
				}
				return lines
			}
			statements := query(`SELECT quote_ident(name) || CASE WHEN cardinality(parameter_types) > 0
					THEN '(' || array_to_string(array_fill('NULL'::text, ARRAY[cardinality(parameter_types)]), ', ') || ')' ELSE '' END
				FROM pg_prepared_statements WHERE strpos(statement, $1) > 0 AND strpos(statement, 'pg_prepared_statements') = 0`, text)
			query("SELECT set_config('plan_cache_mode', 'force_generic_plan', false)")
			for _, statement := range statements {
				plans = append(plans, strings.Join(query("EXPLAIN EXECUTE "+statement), "\n"))
			}
			query("SELECT set_config('plan_cache_mode', 'auto', false)")
		}()
	}
	return plans
}

func (p *person) events(query string) []object {
	p.a.t.Helper()
	var events []object
	for _, event := range p.send("GET", "/api/audit-events"+query, nil).want(http.StatusOK).decode()["events"].([]any) {
		events = append(events, event.(object))
	}
	return events
}

// describe writes an event as "actor action target @connection field:old>new".
func describe(event object) string {
	name := func(key string) string {
		if event[key] == nil {
			return "-"
		}
		return event[key].(object)["name"].(string)
	}
	text := name("actor") + " " + event["action"].(string)
	if event["target"] != nil {
		text += " " + event["target"].(object)["kind"].(string) + "=" + name("target")
	}
	if event["connection"] != nil {
		text += " @" + name("connection")
	}
	for _, change := range event["changes"].([]any) {
		c := change.(object)
		text += " " + c["field"].(string)
		if c["old"] != nil || c["new"] != nil {
			text += strings.ReplaceAll(fmt.Sprintf(":%v>%v", c["old"], c["new"]), "<nil>", "")
		}
	}
	return text
}

// signIn returns someone who signed in with a password at this address.
func (a *api) signIn(email, password, address string) (*person, answer) {
	a.t.Helper()
	p := &person{a: a, address: address}
	got := p.send("POST", "/api/session", object{"email": email, "password": password})
	for _, cookie := range (&http.Response{Header: got.header}).Cookies() {
		p.cookie = cookie.Value
	}
	return p, got
}

func TestAuditEvents(t *testing.T) {
	t.Parallel()
	a := newAPI(t, func(c *config.Config) { c.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")} })
	admin := a.admin
	admin.address = "192.0.2.7"
	var want []string
	// step runs something, and expects these events from it, in any order.
	step := func(events []string, do func()) {
		t.Helper()
		before := len(admin.events(""))
		do()
		all := admin.events("")
		var got []string
		for _, event := range all[:len(all)-before] {
			got = append(got, describe(event))
		}
		slices.Sort(got)
		slices.Sort(events)
		if !slices.Equal(got, events) {
			t.Errorf("events:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(events, "\n"))
		}
		want = append(want, events...)
	}
	do := func(who *person, method, path string, body any, status int) func() {
		return func() {
			t.Helper()
			who.send(method, path, body).want(status)
		}
	}
	const password, email = "first made-up password", "bo@example.com"

	var bo object
	step([]string{"Admin user_created user=Bo role:>viewer", "Admin password_link_created user=Bo"}, func() {
		bo = admin.send("POST", "/api/users", object{"email": email, "name": "Bo", "role": "viewer"}).want(http.StatusCreated).decode()
	})
	id, user := bo["id"].(string), "/api/users/"+bo["id"].(string)
	step([]string{"Bo password_chosen"}, do(&person{a: a}, "POST", "/api/password-link",
		object{"token": bo["password_link"].(object)["token"], "password": password}, http.StatusNoContent))
	step([]string{"- sign_in_failed user=Bo", "- sign_in_failed"}, func() {
		for _, tried := range []string{email, "nobody@example.com"} {
			_, got := a.signIn(tried, "wrong password", "198.51.100.1")
			got.wantError(http.StatusUnauthorized, "invalid_credentials")
		}
	})
	var person *person
	step([]string{"Bo signed_in"}, func() {
		var got answer
		person, got = a.signIn(email, password, "2001:db8::1")
		got.want(http.StatusOK)
	})
	step([]string{"Admin user_changed user=Bo role:viewer>editor"}, do(admin, "PATCH", user, object{"role": "editor", "name": "Bo"}, http.StatusOK))
	step(nil, do(admin, "PATCH", user, object{"role": "editor"}, http.StatusOK))
	step(nil, do(admin, "PATCH", user, object{"email": "x"}, http.StatusUnprocessableEntity))
	step([]string{"Bo user_changed name"}, do(person, "PATCH", "/api/account", object{"name": "Bob"}, http.StatusOK))
	step(nil, do(person, "PATCH", "/api/account", object{"name": "Bob"}, http.StatusOK))

	var connection string
	step([]string{"Admin connection_created connection=Shop default_access:>none"}, func() { connection = a.connection() })
	path := "/api/connections/" + connection
	step([]string{"Admin access_granted user=Bob @Shop access:>view"}, do(admin, "PUT", path+"/grants/"+id, object{"access": "view"}, http.StatusNoContent))
	step([]string{"Admin access_granted user=Bob @Shop access:view>sql"}, do(admin, "PUT", path+"/grants/"+id, object{"access": "sql"}, http.StatusNoContent))
	step(nil, do(admin, "PUT", path+"/grants/"+id, object{"access": "sql"}, http.StatusNoContent))
	step([]string{"Admin connection_changed connection=Shop row_limit"}, do(admin, "PUT", path, with(a.settings, "row_limit", 7, "password", nil), http.StatusOK))
	step(nil, do(admin, "PUT", path, with(a.settings, "row_limit", 7, "password", nil), http.StatusOK))
	step(nil, do(admin, "PUT", path, with(a.settings, "host", "elsewhere", "password", nil), http.StatusUnprocessableEntity))
	step([]string{"Admin connection_changed connection=Store name host row_limit default_access:none>view allow_server_programs:false>true password"},
		do(admin, "PUT", path, with(a.settings, "name", "Store", "host", "elsewhere.example.com", "default_access", "view", "allow_server_programs", true), http.StatusOK))
	step([]string{"Admin connection_changed connection=Shop name host default_access:view>none allow_server_programs:true>false password"}, do(admin, "PUT", path, a.settings, http.StatusOK))

	question := a.question(connection, "SELECT 1", "name", "Orders")
	dashboard := a.dashboard()["id"].(string)
	step(nil, func() { person.run(connection, "SELECT 1") })
	step([]string{"Bob result_exported connection=Shop"}, do(person, "POST", path+"/export", object{"sql": "SELECT 1"}, http.StatusOK))
	step([]string{"Bob result_exported question=Orders @Shop"}, do(person, "POST", "/api/questions/"+question+"/export", object{}, http.StatusOK))
	step([]string{"Bob question_archived question=Orders @Shop"}, do(person, "DELETE", "/api/questions/"+question, nil, http.StatusNoContent))
	step(nil, do(person, "DELETE", "/api/questions/"+question, nil, http.StatusNotFound))
	step([]string{"Bob dashboard_archived dashboard=Dashboard"}, do(person, "DELETE", "/api/dashboards/"+dashboard, nil, http.StatusNoContent))
	step([]string{"Admin question_restored question=Orders @Shop"}, do(admin, "POST", "/api/library/restore", these(ref("question", question)), http.StatusNoContent))
	step([]string{"Admin question_archived question=Orders @Shop"}, do(admin, "POST", "/api/library/archive", these(ref("question", question)), http.StatusNoContent))
	step([]string{"Admin question_deleted question=Orders @Shop"}, do(admin, "POST", "/api/library/delete", these(ref("question", question)), http.StatusNoContent))
	step([]string{"Admin dashboard_deleted dashboard=Dashboard"}, do(admin, "POST", "/api/library/delete", these(ref("dashboard", dashboard)), http.StatusNoContent))
	step([]string{"Admin access_removed user=Bob @Shop access:sql>"}, do(admin, "DELETE", path+"/grants/"+id, nil, http.StatusNoContent))
	step([]string{"Admin connection_deleted connection=Shop"}, do(admin, "DELETE", path, nil, http.StatusNoContent))

	step([]string{"Bob password_changed"}, func() {
		got := person.send("PUT", "/api/account/password", object{"current_password": password, "new_password": "second made-up password"}).want(http.StatusNoContent)
		person.cookie = (&http.Response{Header: got.header}).Cookies()[0].Value
	})
	step([]string{"Bob signed_out"}, do(person, "DELETE", "/api/session", nil, http.StatusNoContent))
	step(nil, do(person, "DELETE", "/api/session", nil, http.StatusNoContent))
	step([]string{"Admin password_set user=Bob"}, do(admin, "PUT", user+"/password", object{"password": password}, http.StatusNoContent))
	step([]string{"Bob signed_in"}, func() {
		_, got := a.signIn(email, password, "2001:db8::1")
		got.want(http.StatusOK)
	})
	step([]string{"Admin sessions_ended user=Bob"}, do(admin, "DELETE", user+"/sessions", nil, http.StatusNoContent))
	step(nil, do(admin, "DELETE", user+"/sessions", nil, http.StatusNoContent))
	// Sessions that had expired before do not end by it.
	for _, expired := range []string{"last_seen_at = now() - interval '8 days'", "created_at = now() - interval '30 days', expires_at = now()"} {
		current := person
		step([]string{"Bob signed_in", "Bob signed_in", "Bob signed_in"}, func() {
			for range 3 {
				current, _ = a.signIn(email, password, "2001:db8::1")
			}
		})
		hash := sha256.Sum256([]byte(current.cookie))
		a.exec("UPDATE plotgres.sessions SET "+expired+" WHERE user_id = $1 AND token_hash <> $2", id, hash[:])
		one := scan[string](t, a.metadata, "SELECT id::text FROM plotgres.sessions WHERE user_id = $1 AND token_hash <> $2 LIMIT 1", id, hash[:])
		step(nil, do(current, "DELETE", "/api/account/sessions/"+one, nil, http.StatusNoContent))
		step(nil, do(current, "DELETE", "/api/account/sessions", nil, http.StatusNoContent))
		if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.sessions WHERE user_id = $1", id); n != 1 {
			t.Errorf("%d sessions are left", n)
		}
		step([]string{"Bob signed_in"}, func() { a.signIn(email, password, "2001:db8::1") })
		step([]string{"Bob sessions_ended"}, do(current, "DELETE", "/api/account/sessions", nil, http.StatusNoContent))
		a.exec("UPDATE plotgres.sessions SET "+expired+" WHERE user_id = $1", id)
		step(nil, func() {
			got := current.send("DELETE", "/api/session", nil).want(http.StatusNoContent)
			if cookies := (&http.Response{Header: got.header}).Cookies(); len(cookies) != 1 || cookies[0].MaxAge >= 0 {
				t.Errorf("signing out sets the cookies %v", cookies)
			}
		})
		step([]string{"Bob signed_in"}, func() { a.signIn(email, password, "2001:db8::1") })
		a.exec("UPDATE plotgres.sessions SET "+expired+" WHERE user_id = $1", id)
		step(nil, do(admin, "DELETE", user+"/sessions", nil, http.StatusNoContent))
	}
	step([]string{"Admin password_reset user=Bob"}, do(admin, "POST", user+"/password-link", object{"has_password": true}, http.StatusCreated))
	step([]string{"Admin user_changed user=Bob email active:true>false"},
		do(admin, "PATCH", user, object{"active": false, "email": "other@example.com"}, http.StatusOK))

	all := admin.events("")
	if len(all) != len(want) {
		t.Fatalf("%d events, want %d", len(all), len(want))
	}
	count := func(query string) int { return len(admin.events(query)) }
	found := map[string]bool{}
	for _, kind := range []string{"sign_in", "user", "access", "connection", "export", "deletion", "library"} {
		for _, event := range admin.events("?kind=" + kind) {
			found[event["id"].(string)] = true
		}
	}
	if len(found) != len(all) {
		t.Errorf("the kinds have %d events together, want %d", len(found), len(all))
	}
	// Nobody has to be signed in to fail, but the event is about Bo.
	for query, want := range map[string]int{
		"?kind=sign_in": 18, "?kind=access": 3, "?kind=export": 2, "?kind=deletion": 6, "?kind=connection": 5,
		"?kind=export&user_id=" + id: 2, "?kind=export&user_id=" + admin.id: 0, "?user_id=" + id: 33,
		"?kind=user&from=" + url.QueryEscape(time.Now().Add(time.Hour).Format(time.RFC3339)): 0,
		"?to=" + url.QueryEscape(time.Now().Add(-time.Hour).Format(time.RFC3339)):            0,
		"?to=" + url.QueryEscape(time.Now().Add(time.Hour).Format(time.RFC3339)):             len(all),
	} {
		if got := count(query); got != want {
			t.Errorf("%s gives %d events, want %d", query, got, want)
		}
	}
	for _, event := range all {
		wantAddress := "192.0.2.7"
		switch event["action"] {
		case "sign_in_failed":
			wantAddress = "198.51.100.1"
		case "signed_in":
			wantAddress = "2001:db8::1"
		case "password_chosen", "user_changed":
			continue
		}
		if actor, ok := event["actor"].(object); ok && actor["name"] == "Bob" {
			wantAddress = "2001:db8::1"
		}
		if event["ip_address"] != wantAddress {
			t.Errorf("%s has the address %v, want %s", describe(event), event["ip_address"], wantAddress)
		}
	}
	for query, code := range map[string]string{"kind=x": "invalid_kind", "from=yesterday": "invalid_from", "to=2026-01-01": "invalid_to"} {
		admin.send("GET", "/api/audit-events?"+query, nil).wantError(http.StatusUnprocessableEntity, code)
	}

	// Pages.
	a.exec("INSERT INTO plotgres.audit_events (action, occurred_at) SELECT 'signed_out', now() - i / 9 * interval '1 day' FROM generate_series(1, $1) i", 120-len(all))
	seen := map[string]bool{}
	for path := "/api/audit-events"; ; {
		page := admin.send("GET", path, nil).want(http.StatusOK).decode()
		for _, event := range page["events"].([]any) {
			seen[event.(object)["id"].(string)] = true
		}
		if page["next_before"] == nil {
			break
		}
		// The last one is deleted before the next page is read.
		events := page["events"].([]any)
		a.exec("DELETE FROM plotgres.audit_events WHERE id = $1", events[len(events)-1].(object)["id"])
		path = "/api/audit-events?before=" + page["next_before"].(string)
	}
	if len(seen) != 120 {
		t.Errorf("the pages have %d events", len(seen))
	}
}

func TestEventsOfOneChangeKeepTheirOrder(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	const people = 40 // Two events each, so there are two pages.
	var want []string
	for i := range people {
		name := fmt.Sprintf("P%d", i)
		a.admin.send("POST", "/api/users", object{"email": name + "@example.com", "name": name, "role": "viewer"}).want(http.StatusCreated)
		want = append(want, "Admin user_created user="+name+" role:>viewer", "Admin password_link_created user="+name)
	}
	slices.Reverse(want)
	var got []string
	for path := "/api/audit-events"; ; {
		page := a.admin.send("GET", path, nil).want(http.StatusOK).decode()
		for _, event := range page["events"].([]any) {
			got = append(got, describe(event.(object)))
		}
		if page["next_before"] == nil {
			break
		}
		path = "/api/audit-events?before=" + page["next_before"].(string)
	}
	if !slices.Equal(got, want) {
		t.Errorf("events:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Whatever people send or read, neither the log nor the events may have it.
func TestSecretsStayOutOfLogsAndEvents(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{Mechanisms: "PLAIN"}).Start(t)
	a := newAPI(t, func(c *config.Config) {
		c.PublicAddress = addresstest.At("https://localhost")
		// Without TLS, a password is only possible to the same machine, and not with config.Load.
		c.SMTP = &config.SMTP{Host: "localhost", Port: mail.Port, TLS: config.SMTPDisable, Username: "plotgres", Password: config.NewSecret([]byte("zebra-smtp")),
			From: netmail.Address{Address: "plotgres@example.com"}}
	})
	b := a.another()
	a.work()
	b.work()
	// Everything below contains this word, except for what the server makes.
	const marker = "zebra"
	secrets := []string{marker, readerPassword, "argon2id"}
	failures := map[string]int{}
	// send checks that every failure can be found in the log.
	send := func(who *person, method, path string, body any) answer {
		t.Helper()
		got := who.send(method, path, body)
		if got.status >= http.StatusBadRequest {
			failures[got.decode()["error"].(object)["request_id"].(string)] = got.status
		}
		return got
	}
	nobody := &person{a: a}
	const password = "a zebra password"
	send(nobody, "POST", "/api/setup?token=zebra", object{"token": "zebra-token", "email": "zebra@example.com", "name": "Zebra", "password": password}).want(http.StatusConflict)
	created := send(a.admin, "POST", "/api/users", object{"email": "zebra@example.com", "name": "Someone", "role": "editor"}).want(http.StatusCreated).decode()
	link := created["password_link"].(object)["token"].(string)
	send(nobody, "POST", "/api/password-link/check", object{"token": "zebra-token"}).want(http.StatusForbidden)
	send(nobody, "POST", "/api/password-link/check", object{"token": link}).want(http.StatusOK)
	send(nobody, "POST", "/api/password-link", object{"token": link, "password": password}).want(http.StatusNoContent)
	for _, email := range []string{"zebra@example.com", "my zebra password", "zebra2@example.com"} {
		_, got := a.signIn(email, "wrong zebra password", "")
		got.want(http.StatusUnauthorized)
	}
	person, got := a.signIn("zebra@example.com", password, "")
	got.want(http.StatusOK)
	secrets = append(secrets, link, person.cookie, a.admin.cookie)

	send(nobody, "POST", "/api/password-reset", object{"email": "zebra@example.com"}).want(http.StatusNoContent)
	send(nobody, "POST", "/api/password-reset", object{"email": "zebra-nobody@example.com"}).want(http.StatusNoContent)
	send(nobody, "POST", "/api/password-reset", object{"email": "my zebra password"}).want(http.StatusUnprocessableEntity)
	send(a.admin, "POST", "/api/users", object{"email": "zebra3@example.com", "name": "Someone", "role": "viewer", "send_email": true}).want(http.StatusCreated)
	send(a.admin, "POST", "/api/users", object{"email": "zebra 4", "name": "Someone", "role": "viewer", "send_email": true}).want(http.StatusUnprocessableEntity)
	a.await("two messages", func() bool { return len(mail.Messages()) == 2 })
	for _, message := range mail.Messages() {
		if message.User != "plotgres" || message.Password != "zebra-smtp" {
			t.Errorf("the server got the user %q", message.User)
		}
		content := strings.ReplaceAll(message.Content, "=\n", "")
		_, rest, found := strings.Cut(content, "/choose-password#")
		if !found {
			t.Fatalf("no link in %s", content)
		}
		secrets = append(secrets, rest[:43])
	}
	settings := send(a.admin, "GET", "/api/email", nil).want(http.StatusOK).body
	workspace := new(testslack.Server).Start(t)
	a.useSlack(workspace)
	send(a.admin, "PUT", "/api/slack", object{"method": "webhook", "secret": "https://zebra.example.com/"}).want(http.StatusUnprocessableEntity)
	for _, connect := range []object{
		{"method": "webhook", "secret": "https://hooks.slack.com/services/T/B/zebra"},
		{"method": "bot_token", "secret": "xoxb-zebra", "default_channel": "alerts"},
	} {
		settings += send(a.admin, "PUT", "/api/slack", connect).want(http.StatusOK).body
		workspace.Say(nil)
		send(a.admin, "POST", "/api/slack/test", object{}).want(http.StatusNoContent)
		workspace.Say(&testslack.Answer{Status: http.StatusNotFound, Body: "T/B/zebra"})
		send(a.admin, "POST", "/api/slack/test", object{}).want(http.StatusUnprocessableEntity)
	}
	workspace.Say(nil)
	settings += send(a.admin, "GET", "/api/slack", nil).want(http.StatusOK).body
	// Nothing is reached: the certificate is for other hosts.
	a.useWebhooks(workspace)
	send(a.admin, "POST", "/api/webhooks", object{"channel": "webhook", "name": "Stock", "address": "ftp://hooks.example.com/B/zebra"}).want(http.StatusUnprocessableEntity)
	hooked := send(a.admin, "POST", "/api/webhooks", object{"channel": "webhook", "name": "Stock", "address": "https://hooks.example.com/B/zebra"}).want(http.StatusCreated).decode()
	send(a.admin, "POST", "/api/webhooks/test", object{"channel": "webhook", "name": "Stock"}).want(http.StatusUnprocessableEntity)
	send(a.admin, "PUT", "/api/webhooks/"+hooked["id"].(string), object{"address": "https://hooks.example.com/B/zebra-2"}).want(http.StatusOK)
	settings += send(a.admin, "GET", "/api/webhooks", nil).want(http.StatusOK).body
	secrets = append([]string{hooked["signing_secret"].(string)}, secrets...)
	list := send(a.admin, "GET", "/api/deliveries", nil).want(http.StatusOK).body
	for _, secret := range append(secrets[len(secrets)-2:], "zebra-smtp", "/B/zebra", "xoxb") {
		if strings.Contains(settings+list, secret) {
			t.Errorf("a secret is in %s %s", settings, list)
		}
	}
	person.cookie += "zebra"
	send(person, "GET", "/api/account?session=zebra", nil).want(http.StatusUnauthorized)
	person.cookie = strings.TrimSuffix(person.cookie, "zebra")

	connection := a.connection()
	path := "/api/connections/" + connection
	send(a.admin, "PUT", path+"/grants/"+created["id"].(string), object{"access": "sql"}).want(http.StatusNoContent)
	for _, broken := range []object{
		with(a.settings, "password", "zebra-password"),
		// The name of the user is no secret, and PostgreSQL says it when it refuses one.
		with(a.settings, "username", "nobody"),
		with(a.settings, "tls_mode", "verify-full", "ca_certificate", "zebra-certificate"),
		with(a.settings, "tls_mode", "require"),
		with(a.settings, "host", "127.0.0.1", "port", 1, "password", "zebra-password"),
		with(a.settings, "time_zone", "zebra"),
	} {
		if got := send(a.admin, "POST", "/api/connections/test", broken); got.status < 400 {
			t.Errorf("a test succeeds with %v", broken)
		}
	}
	send(a.admin, "PUT", path, with(a.settings, "password", "zebra-password")).want(http.StatusOK)
	if r := person.run(connection, "SELECT 'zebra'"); r.failure() == nil || r.failure()["request_id"] == nil {
		t.Errorf("the result ends with %v", r.last)
	}
	send(person, "POST", path+"/export", object{"sql": "SELECT 'zebra'"})
	send(person, "GET", path+"/schema", nil)
	send(a.admin, "PUT", path, a.settings).want(http.StatusOK)
	a.execData(`CREATE TABLE zebras AS SELECT 'zebra' AS kind FROM generate_series(1, 9);
		CREATE FUNCTION zebra() RETURNS text LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'zebra'; END $$;
		CREATE VIEW broken_zebras AS SELECT zebra() AS kind; GRANT SELECT ON zebras, broken_zebras TO ` + a.reader)
	for table, want := range map[string]string{"zebras": "[zebra]rows", "broken_zebras": "[] <nil>"} {
		if got := person.valuesOf(connection, table, "kind"); got != want {
			t.Errorf("the values of %s are %s", table, got)
		}
	}

	parameters := []object{{"name": "zebra", "label": "zebra", "type": "text", "default_value": "zebra", "required": true}}
	values := object{"zebra": "zebra-value"}
	for _, sql := range []string{
		"SELECT 'zebra-sql', {{zebra}}", "SELECT zebra, {{zebra}}", "SELECT ({{zebra}}::text)::int", "SELECT {{other_zebra}}",
		"SELECT 1/0 AS zebra, {{zebra}}", "COPY (SELECT 'zebra') TO STDOUT", "SELECT 'zebra' FROM pg_sleep(0)",
		"DO $$ BEGIN RAISE EXCEPTION 'zebra %', {{zebra}}; END $$",
	} {
		body := object{"sql": sql, "parameters": parameters, "values": values}
		send(person, "POST", path+"/run", body)
		send(person, "POST", path+"/export", body)
	}
	saved := send(person, "POST", "/api/questions", questionOn(connection, "SELECT 'zebra-sql', {{zebra}}", "parameters", parameters)).want(http.StatusCreated).id()
	send(person, "POST", "/api/questions/"+saved+"/run", object{"values": values}).want(http.StatusOK)
	send(person, "POST", "/api/questions/"+saved+"/export", object{"values": values}).want(http.StatusOK)
	// Its result is stored, and then a schedule fails.
	send(person, "PUT", "/api/questions/"+saved+"/schedule", daily).want(http.StatusOK)
	send(person, "POST", "/api/questions/"+saved+"/run", object{"stored": true}).want(http.StatusOK)
	send(person, "POST", "/api/questions/"+saved+"/export", object{"stored": true}).want(http.StatusOK)
	failing := send(person, "POST", "/api/questions", questionOn(connection, "SELECT ('zebra' || n)::int FROM generate_series(1, 2) n")).want(http.StatusCreated).id()
	send(person, "PUT", "/api/questions/"+failing+"/schedule", daily).want(http.StatusOK)
	// Alerts, of which one finds something and one fails. Only the messages may have it.
	mentions := object{"question": true, "condition": true, "value": true}
	zebras := send(person, "POST", "/api/questions", questionOn(connection, "SELECT 7 AS zebra", "name", "zebra")).want(http.StatusCreated).id()
	above := object{"kind": "above", "column": "zebra", "upper": "1"}
	send(person, "POST", "/api/questions/"+zebras+"/alerts/test", object{"condition": above}).want(http.StatusOK)
	send(person, "POST", "/api/questions/"+zebras+"/alerts", alertWhen(above, "include", mentions, "destinations", to("bo@example.com"))).want(http.StatusCreated)
	send(person, "POST", "/api/questions/"+failing+"/alerts", alertWhen(above, "destinations", to("bo@example.com"))).want(http.StatusCreated)
	send(person, "POST", "/api/questions/"+zebras+"/alerts", alertWhen(object{"kind": "zebra"})).want(http.StatusUnprocessableEntity)
	// A report with both, which says why one is missing. Its try and its messages have the rest.
	report := a.dashboard(at0(cardFor(zebras), 0, "title", "zebra"), at0(cardFor(failing), 4))["id"].(string)
	numbers := weekly("name", "zebra", "include_files", true, "destinations", to("dee@example.com"))
	send(person, "POST", "/api/dashboards/"+report+"/reports/preview", numbers).want(http.StatusOK)
	send(person, "POST", "/api/dashboards/"+report+"/reports/test", numbers).want(http.StatusNoContent)
	send(person, "POST", "/api/dashboards/"+report+"/reports", with(numbers, "filters", object{"zebra": "zebra"})).want(http.StatusUnprocessableEntity)
	send(person, "POST", "/api/dashboards/"+report+"/reports", with(numbers, "name", "Report")).want(http.StatusCreated)
	worker := a.due()
	a.awaitRun(failing, "failed")
	a.await("the report", func() bool {
		return slices.ContainsFunc(mail.Messages(), func(m testsmtp.Message) bool {
			return m.To == "TO:<dee@example.com>" && strings.Contains(m.Content, "zebra: 7")
		})
	})
	a.await("the messages of the alerts", func() bool {
		return slices.ContainsFunc(mail.Messages(), func(m testsmtp.Message) bool { return strings.Contains(m.Content, "zebra: 7") })
	})
	send(person, "POST", "/api/questions", questionOn("zebra", "SELECT 'zebra'")).want(http.StatusNotFound)
	board := a.dashboard(cardFor(saved), object{"kind": "text", "body": "zebra", "x": 0, "y": 5, "width": 6, "height": 4})
	filtered := object{"name": "zebra", "version": 1, "filters": []object{{"name": "zebra", "label": "zebra", "type": "text", "default_value": "zebra"}},
		"cards": []object{with(keep(cardsOf(board)[0]), "mappings", []object{{"parameter": "zebra", "filter": "zebra"}})}}
	send(person, "PUT", "/api/dashboards/"+board["id"].(string), with(filtered, "filters", []object{})).want(http.StatusUnprocessableEntity)
	send(person, "PUT", "/api/dashboards/"+board["id"].(string), filtered).want(http.StatusOK)
	run := "/api/dashboards/" + board["id"].(string) + "/cards/" + cardsOf(board)[0]["id"].(string) + "/run"
	send(person, "POST", run, object{"filters": values}).want(http.StatusOK)
	send(person, "POST", run, object{"filters": object{"zebra_other": "zebra"}}).want(http.StatusUnprocessableEntity)
	// A public link, with which people can also enter what is secret.
	send(a.admin, "PUT", "/api/sharing", object{"enabled": true, "embed_origins": []string{"https://zebra@example.com"}}).want(http.StatusUnprocessableEntity)
	send(a.admin, "PUT", "/api/sharing", object{"enabled": true}).want(http.StatusOK)
	// The audit log has the name of the dashboard, so this one has another.
	open := send(a.admin, "POST", "/api/dashboards", object{"name": "Open", "filters": filtered["filters"],
		"cards": []object{with(cardFor(saved), "mappings", []object{{"parameter": "zebra", "filter": "zebra"}})}}).want(http.StatusCreated).id()
	public, _ := a.admin.share(open, object{})
	secrets = append(secrets, public.token)
	shown, cards := public.cards()
	public.run(shown, cards[0], values).want(http.StatusOK)
	public.run(shown, cards[0], object{"zebra_other": "zebra"}).want(http.StatusUnprocessableEntity)
	(&visitor{a: a, token: "zebra"}).open().want(http.StatusNotFound)
	send(person, "GET", "/api/zebra", nil).want(http.StatusNotFound)
	send(person, "GET", "/api/questions/zebra?values=zebra", nil).want(http.StatusNotFound)
	send(a.admin, "GET", "/api/audit-events?kind=zebra", nil).want(http.StatusUnprocessableEntity)

	// A query that another instance cancels, and one whose client leaves.
	running := person.start(t.Context(), "POST", path+"/run", object{"sql": "SELECT 'zebra' FROM pg_sleep(60)"})
	a.awaitActive(1)
	send(a.admin.at(b), "POST", "/api/executions/"+running.Header.Get("Plotgres-Execution-Id")+"/cancel", nil).want(http.StatusNoContent)
	readAll(t, running)
	ctx, leave := context.WithCancel(t.Context())
	person.start(ctx, "POST", path+"/run", object{"sql": "SELECT 'zebra' FROM pg_sleep(60)"})
	a.awaitActive(1)
	leave()
	a.awaitActive(0)

	// Without its tables, Plotgres fails in ways that nobody foresaw.
	a.exec("ALTER TABLE plotgres.executions RENAME COLUMN sql TO statement")
	send(person, "POST", path+"/run", object{"sql": "SELECT 'zebra'"}).want(http.StatusInternalServerError)
	send(person, "POST", path+"/export", object{"sql": "SELECT 'zebra'"}).want(http.StatusInternalServerError)
	a.exec("ALTER TABLE plotgres.executions RENAME COLUMN statement TO sql")
	a.exec("ALTER TABLE plotgres.audit_events RENAME COLUMN action TO act")
	if _, got := a.signIn("zebra@example.com", "wrong zebra password", ""); got.status != http.StatusUnauthorized {
		t.Errorf("a failed sign-in that cannot be recorded gets %d", got.status)
	}
	send(a.admin, "DELETE", "/api/questions/"+saved, nil).want(http.StatusInternalServerError)
	a.exec("ALTER TABLE plotgres.audit_events RENAME COLUMN act TO action")
	send(person, "GET", "/api/questions/"+saved, nil).want(http.StatusOK) // Not deleted, because it was not recorded.
	send(person, "PUT", "/api/account/password", object{"current_password": "wrong zebra password", "new_password": password}).want(http.StatusForbidden)
	send(person, "DELETE", "/api/session", nil).want(http.StatusNoContent)

	log := a.logs.String() + b.logs.String() + worker.logs.String()
	events := scan[string](t, a.metadata, "SELECT coalesce(string_agg(to_jsonb(e)::text, E'\n'), '') FROM plotgres.audit_events e") +
		scan[string](t, a.metadata, "SELECT coalesce(string_agg(to_jsonb(c)::text, E'\n'), '') FROM plotgres.audit_event_changes c") +
		scan[string](t, a.metadata, "SELECT string_agg(to_jsonb(r)::text, E'\n') FROM plotgres.schedule_runs r")
	if !strings.Contains(log, "a job failed") || !strings.Contains(log, "data server failed") || !strings.Contains(log, "request failed") || !strings.Contains(events, "result_exported") {
		t.Fatal("the flows did not leave what this test looks at")
	}
	for name, text := range map[string]string{"log": log, "events": events} {
		for line := range strings.Lines(text) {
			for _, secret := range secrets {
				if strings.Contains(strings.ToLower(line), strings.ToLower(secret)) {
					t.Errorf("the %s has %q: %s", name, secret, line)
				}
			}
		}
	}
	for id, status := range failures {
		if !strings.Contains(log, `"request_id":"`+id+`"`) {
			t.Errorf("the log has nothing about the request %s that got %d", id, status)
		}
	}
}
