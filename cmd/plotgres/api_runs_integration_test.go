//go:build integration

package main

import (
	"bufio"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
)

func texts(rows [][]*string) [][]string {
	var all [][]string
	for _, row := range rows {
		var values []string
		for _, value := range row {
			if value == nil {
				values = append(values, "NULL")
			} else {
				values = append(values, *value)
			}
		}
		all = append(all, values)
	}
	return all
}

func (a *api) lastExecution() object {
	a.t.Helper()
	return a.admin.history("/api/executions/all")[0]
}

func TestStreamFormat(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	got := a.admin.send("POST", "/api/connections/"+id+"/run", object{"sql": `
		SELECT 9223372036854775807 AS "n", NULL::text AS "n", E'a\n"<é🐘>\\' AS "Ünï", '{1,NULL}'::int[], now()::date = current_date, '' AS e`}).want(http.StatusOK)
	if kind := got.header.Get("Content-Type"); kind != "application/x-ndjson" {
		t.Errorf("content type = %s", kind)
	}
	r := parse(t, got.body)
	if r.id == "" || got.header.Get("Plotgres-Execution-Id") != r.id {
		t.Errorf("execution = %q, header %q", r.id, got.header.Get("Plotgres-Execution-Id"))
	}
	wantColumns := "[map[name:n type:bigint] map[name:n type:text] map[name:Ünï type:text] map[name:int4 type:integer[]] map[name:?column? type:boolean] map[name:e type:text]]"
	if fmt.Sprint(r.columns) != wantColumns {
		t.Errorf("columns = %v", r.columns)
	}
	want := []string{"9223372036854775807", "NULL", "a\n\"<é🐘>\\", "{1,NULL}", "t", ""}
	if len(r.rows) != 1 || !slices.Equal(texts(r.rows)[0], want) {
		t.Errorf("rows = %q", texts(r.rows))
	}
	if r.last["row_count"] != 1.0 || r.last["truncated"] != false || r.last["duration_ms"].(float64) <= 0 || len(r.last) != 3 {
		t.Errorf("last line = %v", r.last)
	}

	empty := a.admin.run(id, "SELECT 1 AS one WHERE false")
	if len(empty.columns) != 1 || len(empty.rows) != 0 || empty.last["row_count"] != 0.0 {
		t.Errorf("empty result = %+v", empty)
	}
}

func TestRowsArriveWhileTheQueryRuns(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	// PostgreSQL itself keeps the last 8 KB, so when the third row arrives depends
	// on its version.
	response := a.admin.start(t.Context(), "POST", "/api/connections/"+id+"/run",
		object{"sql": "SELECT repeat('1', 9000) UNION ALL SELECT repeat('2', 9000) UNION ALL SELECT repeat('3', 9000) UNION ALL SELECT '4' FROM pg_sleep(60)"})
	execution := response.Header.Get("Plotgres-Execution-Id")
	lines := bufio.NewReader(response.Body)
	next := func() string {
		line, err := lines.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		return line
	}
	received := next() + next() + next()
	a.awaitActive(1) // The fourth row is still to come.
	if entry := a.lastExecution(); entry["status"] != "running" || entry["duration_ms"] != nil {
		t.Errorf("history = %v", entry)
	}
	a.admin.send("POST", "/api/executions/"+execution+"/cancel", nil).want(http.StatusNoContent)
	rest, err := io.ReadAll(lines)
	if err != nil {
		t.Fatal(err)
	}
	r := parse(t, received+string(rest))
	if rows := float64(len(r.rows)); r.id != execution || rows < 2 || rows > 3 || r.last["row_count"] != rows || r.failure()["code"] != "query_canceled" {
		t.Errorf("%v rows, last line = %v", rows, r.last)
	}
	a.awaitActive(0)
	if entry := a.lastExecution(); entry["status"] != "canceled" || entry["row_count"] != r.last["row_count"] {
		t.Errorf("history = %v", entry)
	}
}

func TestDisconnectCancels(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	for name, sql := range map[string]string{
		"before the first row": "SELECT pg_sleep(60)",
		"after the first row":  "SELECT repeat('1', 9000) UNION ALL SELECT '2' FROM pg_sleep(60)",
	} {
		ctx, disconnect := context.WithCancel(t.Context())
		response := a.admin.start(ctx, "POST", "/api/connections/"+id+"/run", object{"sql": sql})
		a.awaitActive(1)
		disconnect()
		a.awaitActive(0)
		_ = response.Body.Close()
		a.await("the outcome "+name, func() bool { return a.lastExecution()["status"] == "canceled" })
	}
	ctx, disconnect := context.WithCancel(t.Context())
	request, err := http.NewRequestWithContext(ctx, "POST", a.url+"/api/connections/"+id+"/export", strings.NewReader(`{"sql":"SELECT pg_sleep(60)"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Cookie", "__Host-plotgres_session="+a.admin.cookie)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if response, err := ownClient.Do(request); err == nil {
			_ = response.Body.Close()
		}
	}()
	a.awaitActive(1)
	disconnect()
	a.awaitActive(0)
	<-done
}

// A client that stays but does not read must not keep the query after a cancel.
func TestCancelReachesAStalledClient(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection("row_limit", 500_000, "byte_limit_megabytes", 1000)
	a.admin.header = map[string]string{"Accept-Encoding": "identity"} // All of it can fit into the buffers if it is compressed.
	response := a.admin.start(t.Context(), "POST", "/api/connections/"+id+"/run",
		object{"sql": "SELECT repeat('x', 1000) FROM generate_series(1, 500000)"})
	// PostgreSQL also waits for moments while the buffers fill, because it is quicker than Plotgres.
	var since time.Time
	a.await("a full network buffer", func() bool {
		if !scan[bool](t, a.data, `SELECT EXISTS (SELECT FROM pg_stat_activity
			WHERE usename = $1 AND state = 'active' AND wait_event = 'ClientWrite')`, a.reader) {
			since = time.Time{}
		} else if since.IsZero() {
			since = time.Now()
		}
		return !since.IsZero() && time.Since(since) > time.Second
	})
	started := time.Now()
	a.admin.send("POST", "/api/executions/"+response.Header.Get("Plotgres-Execution-Id")+"/cancel", nil).want(http.StatusNoContent)
	a.awaitActive(0)
	a.await("the outcome", func() bool { return a.lastExecution()["status"] == "canceled" })
	if took := time.Since(started); took > 9*time.Second {
		t.Errorf("it took %s", took)
	}
}

func TestCancel(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	owner, other := a.person("Owner", server.RoleEditor), a.person("Other", server.RoleEditor)
	a.grant(id, owner, access.SQL)
	a.grant(id, other, access.SQL)
	for name, test := range map[string]struct {
		who    *person
		status int
	}{"other": {other, http.StatusNotFound}, "owner": {owner, http.StatusNoContent}, "administrator": {a.admin, http.StatusNoContent}} {
		response := owner.start(t.Context(), "POST", "/api/connections/"+id+"/run", object{"sql": "SELECT pg_sleep(60)"})
		a.awaitActive(1)
		path := "/api/executions/" + response.Header.Get("Plotgres-Execution-Id") + "/cancel"
		if got := test.who.send("POST", path, nil); got.status != test.status {
			t.Errorf("%s: %d %s", name, got.status, got.body)
		}
		if test.status == http.StatusNotFound {
			a.awaitActive(1)
			owner.send("POST", path, nil).want(http.StatusNoContent)
		}
		if r := parse(t, readAll(t, response)); r.failure()["code"] != "query_canceled" {
			t.Errorf("%s: %v", name, r.last)
		}
		a.awaitActive(0)
		owner.send("POST", path, nil).wantError(http.StatusNotFound, "not_found") // It has ended.
	}
}

func TestErrorsInAStream(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection("statement_timeout_seconds", 1)
	r := a.admin.run(id, "SELECT 10 / (5 - i) FROM generate_series(1, 10) i")
	if len(r.rows) != 4 || r.last["row_count"] != 4.0 || r.failure()["sqlstate"] != "22012" || r.failure()["code"] != "sql_error" {
		t.Errorf("rows = %d, last line = %v", len(r.rows), r.last)
	}
	if entry := a.lastExecution(); entry["status"] != "failed" || entry["sqlstate"] != "22012" || entry["row_count"] != 4.0 {
		t.Errorf("history = %v", entry)
	}
	if got := a.admin.run(id, "SELECT pg_sleep(30)").failure(); got["code"] != "query_timed_out" {
		t.Errorf("timeout: %v", got)
	}
	if entry := a.lastExecution(); entry["status"] != "timed_out" || entry["sqlstate"] != "57014" {
		t.Errorf("history = %v", entry)
	}
	if got := a.admin.run(id, "COPY (SELECT 1) TO STDOUT").failure(); got["code"] != "copy_not_supported" {
		t.Errorf("COPY: %v", got)
	}
	if got := a.admin.run(id, "CREATE TABLE x ()").failure(); got["sqlstate"] != "25006" { // read_only_sql_transaction
		t.Errorf("CREATE: %v", got)
	}

	// Positions are those of the text that the user wrote, in characters.
	sql := "SELECT 'é🐘', {{first_parameter}}::text, {{b}}::int,\n nope FROM pg_class"
	body := object{"sql": sql, "parameters": []object{{"name": "first_parameter", "type": "text"}, {"name": "b", "type": "integer"}}}
	failure := parse(t, a.admin.send("POST", "/api/connections/"+id+"/run", body).want(http.StatusOK).body).failure()
	want := float64(1 + len([]rune(sql[:strings.Index(sql, "nope")])))
	if failure["sqlstate"] != "42703" || failure["position"] != want {
		t.Errorf("failure = %v, want position %v", failure, want)
	}

	// Without sql, an error must not reveal the query.
	question := a.question(id, "SELECT * FROM no_such_table")
	viewer := a.person("Viewer", server.RoleViewer)
	a.grant(id, viewer, access.View)
	failure = parse(t, viewer.send("POST", "/api/questions/"+question+"/run", object{}).want(http.StatusOK).body).failure()
	if failure["code"] != "sql_error" || strings.Contains(failure["message"].(string), "no_such_table") || len(failure) != 2 {
		t.Errorf("the viewer gets %v", failure)
	}
}

func TestUnreachableServer(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection("port", 1)
	if got := a.admin.run(id, "SELECT 1").failure(); got["code"] != "data_server_unreachable" {
		t.Errorf("failure = %v", got)
	}
	a.admin.send("POST", "/api/connections/"+id+"/export", object{"sql": "SELECT 1"}).wantError(http.StatusUnprocessableEntity, "data_server_unreachable")
	if entry := a.lastExecution(); entry["status"] != "failed" || entry["sqlstate"] != nil {
		t.Errorf("history = %v", entry)
	}
}

func TestTruncation(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection("row_limit", 3, "byte_limit_megabytes", 1)
	r := a.admin.run(id, "SELECT generate_series(1, 4)")
	if len(r.rows) != 3 || r.last["truncated"] != true || r.last["truncation_reason"] != "row_limit" {
		t.Errorf("%d rows, %v", len(r.rows), r.last)
	}
	if r := a.admin.run(id, "SELECT generate_series(1, 3)"); len(r.rows) != 3 || r.last["truncated"] != false {
		t.Errorf("%d rows, %v", len(r.rows), r.last)
	}
	if r := a.admin.run(id, "SELECT repeat('x', 600000) FROM generate_series(1, 2)"); len(r.rows) != 1 || r.last["truncation_reason"] != "byte_limit" {
		t.Errorf("%d rows, %v", len(r.rows), r.last)
	}
	if entry := a.lastExecution(); entry["status"] != "succeeded" {
		t.Errorf("history = %v", entry)
	}
}

func TestParametersAreBound(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	a.execData("CREATE TABLE secrets (a text); INSERT INTO secrets VALUES ('hidden'); GRANT SELECT ON secrets TO " + a.reader)
	run := func(sql, kind string, value any) answer {
		return a.admin.send("POST", "/api/connections/"+id+"/run", object{"sql": sql,
			"parameters": []object{{"name": "p", "type": kind}}, "values": object{"p": value}})
	}
	for _, test := range []struct{ kind, sql, value, want string }{
		{"integer", "SELECT {{p}}::bigint + 1", "9223372036854775806", "9223372036854775807"},
		{"number", "SELECT {{p}}::numeric * 2", "0.10000000000000000001", "0.20000000000000000002"},
		{"boolean", "SELECT NOT {{p}}", "true", "f"},
		{"date", "SELECT {{p}}::date + 1", "2024-02-28", "2024-02-29"},
		{"timestamp", "SELECT {{p}}::timestamptz", "2026-01-31T09:30+02:00", "2026-01-31 07:30:00+00"},
		{"uuid", "SELECT {{p}}::uuid", "2F6B1C1E-0D43-4A4E-9C43-3B5F7F0F7A11", "2f6b1c1e-0d43-4a4e-9c43-3b5f7f0f7a11"},
		{"text", "SELECT {{p}} || {{ p }}", "é", "éé"},
		// Each place can have its own type.
		{"integer", "SELECT ({{p}}::int + 1) || {{p}}", "4", "54"},
		{"text", "SELECT count(*) FROM pg_class WHERE relname = {{p}} AND relkind = 'r' AND oid::text <> {{p}} AND {{p}} <> 'x'::name", "pg_class", "1"},
		// But the same expression must stay the same.
		{"text", "SELECT date_trunc({{p}}, d) FROM (VALUES (timestamp '2026-05-17')) v (d) GROUP BY date_trunc({{p}}, d)", "month", "2026-05-01 00:00:00"},
		{"text", "SELECT DISTINCT x || {{p}} FROM (VALUES ('a')) v (x) ORDER BY x || {{p}}", "b", "ab"},
	} {
		r := parse(t, run(test.sql, test.kind, test.value).want(http.StatusOK).body)
		if r.failure() != nil || texts(r.rows)[0][0] != test.want {
			t.Errorf("%s with %s: %v %v", test.sql, test.value, texts(r.rows), r.last)
		}
	}
	for _, value := range []string{
		"'; DROP TABLE secrets; --", "' OR '1'='1", `\'; SELECT 1`, "$1", "{{p}}", "$$", "*/ UNION SELECT a FROM secrets", "a\nb\r\t", "%_\\",
	} {
		if r := parse(t, run("SELECT {{p}} AS v UNION ALL SELECT a FROM secrets WHERE a = {{p}}", "text", value).want(http.StatusOK).body); r.failure() != nil ||
			len(r.rows) != 1 || *r.rows[0][0] != value {
			t.Errorf("%q: %q %v", value, texts(r.rows), r.last)
		}
	}
	if r := parse(t, run("SELECT {{p}}::text", "text", nil).want(http.StatusOK).body); r.failure() != nil || r.rows[0][0] != nil {
		t.Errorf("NULL: %q %v", texts(r.rows), r.last)
	}
	run("SELECT {{p}}", "integer", "1 OR 1=1").wantError(http.StatusUnprocessableEntity, "invalid_parameter_value")
	run("SELECT {{p}}", "text", "a\x00").wantError(http.StatusUnprocessableEntity, "invalid_parameter_value")
	run("SELECT {{q}}", "text", "a").wantError(http.StatusUnprocessableEntity, "undeclared_parameter")
	run("SELECT $1", "text", "a").wantError(http.StatusUnprocessableEntity, "invalid_placeholder")
	run(" \n", "text", "a").wantError(http.StatusUnprocessableEntity, "invalid_sql")

	// PostgreSQL agrees about where a placeholder is only text.
	sql := `SELECT '{{p}}', 'it''s \', E'\'{{p}}', E'a'
		'\'{{p}}', "{{p}}", $${{p}}$$, $x$ $$ {{p}} $x$, U&'\0041{{p}}', {{p}} -- {{p}} '
		/* {{p}} /* ' */ {{p}} */ FROM (SELECT 1 AS "{{p}}") s`
	want := []string{"{{p}}", `it's \`, "'{{p}}", "a'{{p}}", "1", "{{p}}", " $$ {{p}} ", "A{{p}}", "value"}
	if r := parse(t, run(sql, "text", "value").want(http.StatusOK).body); r.failure() != nil || !slices.Equal(texts(r.rows)[0], want) {
		t.Errorf("quoted: %q %v", texts(r.rows), r.last)
	}
	for _, value := range []string{"hunter-value"} {
		run("SELECT {{p}}", "text", value).want(http.StatusOK)
		if entry := a.lastExecution(); entry["sql"] != "SELECT {{p}}" || strings.Contains(fmt.Sprint(entry), value) || strings.Contains(a.logs.String(), value) {
			t.Errorf("a value was recorded: %v", entry)
		}
	}
	run("SELECT x{{p}}", "text", "a").wantError(http.StatusUnprocessableEntity, "invalid_placeholder")
	if got := parse(t, run("SELECT {{p}} = ANY (NULL)", "text", "a").want(http.StatusOK).body).failure(); got != nil && strings.Contains(got["message"].(string), "$1") {
		t.Errorf("the message names $1: %v", got)
	}
}

func TestOptionalPartsOfSQL(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection("default_access", "view")
	const from = "SELECT string_agg(n::text, ',' ORDER BY n) FROM generate_series(1, 6) n WHERE true [[ AND n >= {{low}} ]] [[ AND n <= {{high}} ]]"
	low, high := parameter("low", "integer"), parameter("high", "integer", "default_value", "5")
	question := a.question(id, from, "parameters", []object{low, high})
	path := "/api/questions/" + question + "/run"
	viewer := a.person("Viewer", server.RoleViewer)
	first := func(r answer) string {
		t.Helper()
		parsed := parse(t, r.want(http.StatusOK).body)
		if parsed.failure() != nil || len(parsed.rows) != 1 {
			t.Fatalf("%v", parsed.last)
		}
		return texts(parsed.rows)[0][0]
	}
	for want, values := range map[string]object{
		"1,2,3,4,5": {}, "3,4,5": {"low": "3"}, "1,2,3,4,5,6": {"high": nil}, "3,4,5,6": {"low": "3", "high": nil}, "2": {"low": "2", "high": "2"},
	} {
		if got := first(viewer.send("POST", path, object{"values": values})); got != want {
			t.Errorf("%v: %s, want %s", values, got, want)
		}
	}
	dashboard := a.admin.send("POST", "/api/dashboards", object{"name": "Numbers", "filters": []object{filter("from", "integer")},
		"cards": []object{with(cardFor(question), "mappings", feeds("low", "from"))}}).want(http.StatusCreated).decode()
	card := runPath(dashboard, cardsOf(dashboard)[0])
	if all, some := viewer.rowOf(card, object{}), viewer.rowOf(card, object{"from": "4"}); all != "1,2,3,4,5" || some != "4,5" {
		t.Errorf("a card gives %s and %s", all, some)
	}

	run := func(sql string, values object, declared ...object) answer {
		return a.admin.send("POST", "/api/connections/"+id+"/run", object{"sql": sql, "parameters": declared, "values": values})
	}
	// What PostgreSQL knows as brackets stays so.
	arrays := "SELECT (ARRAY[[1,2],[3,{{low}}]])[2][2], a[a[1]], '[[ ' || {{low}} FROM (SELECT ARRAY[2,7] AS a) x"
	if r := parse(t, run(arrays, object{"low": "4"}, low).want(http.StatusOK).body); r.failure() != nil || strings.Join(texts(r.rows)[0], "|") != "4|7|[[ 4" {
		t.Errorf("arrays: %q %v", texts(r.rows), r.last)
	}
	// The place of an error is that in the text of the person, whichever parts are there.
	sql := "SELECT 'é🐘' [[ , {{low}}::int ]]\n[[ , {{high}}::int ]], nope"
	want := float64(1 + len([]rune(sql[:strings.Index(sql, "nope")])))
	for _, values := range []object{{}, {"low": "1"}, {"high": "1"}, {"low": "1", "high": "1"}} {
		if failure := parse(t, run(sql, values, low, parameter("high", "integer")).want(http.StatusOK).body).failure(); failure["position"] != want {
			t.Errorf("%v: %v, want position %v", values, failure, want)
		}
	}
	for _, sql := range []string{"SELECT 1 [[ , 2 ]]", "SELECT 1 [[ , {{low}}", "SELECT 1 [[ , {{low}} [[ , {{low}} ]] ]]"} {
		run(sql, object{}, low).wantError(http.StatusUnprocessableEntity, "invalid_placeholder")
	}
}

func TestRunSavedQuestionAndCard(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	question := a.question(id, "SELECT {{n}}::int * 2", "name", "Doubled", "parameters",
		[]object{{"name": "n", "label": "Number", "type": "integer", "default_value": "21", "required": true}})
	dashboard := a.dashboard(cardFor(question))
	viewer := a.person("Viewer", server.RoleViewer)
	a.grant(id, viewer, access.View)
	card := "/api/dashboards/" + dashboard["id"].(string) + "/cards/" + cardsOf(dashboard)[0]["id"].(string) + "/run"
	path := "/api/questions/" + question + "/run"
	for want, request := range map[string]struct {
		path string
		body object
	}{"42": {path, object{}}, "6": {path, object{"values": object{"n": "3"}}}, "42 ": {card, object{}}} {
		if r := parse(t, viewer.send("POST", request.path, request.body).want(http.StatusOK).body); r.failure() != nil || *r.rows[0][0] != strings.TrimSpace(want) {
			t.Errorf("%v: %q %v", request, texts(r.rows), r.last)
		}
	}
	viewer.send("POST", path, object{"values": object{"n": nil}}).wantError(http.StatusUnprocessableEntity, "parameter_required")
	viewer.send("POST", path, object{"values": object{"x": "1"}}).wantError(http.StatusUnprocessableEntity, "unknown_parameter")
	// Only the filters of the dashboard can set the parameters of a card, see TestFilters.
	viewer.send("POST", card, object{"values": object{"n": "3"}}).wantError(http.StatusBadRequest, "invalid_json")
	if r := a.admin.run(id, "SELECT 1"); r.source != nil {
		t.Errorf("SQL that is not saved has the source %v", r.source)
	}
	entry := viewer.history("/api/executions")[0]
	if entry["question"].(object)["name"] != "Doubled" || entry["connection"].(object)["name"] != "Shop" || entry["sql"] != nil {
		t.Errorf("history = %v", entry)
	}
	// The answer names what ran, whatever the client knew, and also if it failed.
	moved := a.connection()
	a.grant(moved, viewer, access.View)
	for i, sql := range []string{"SELECT 1 FROM generate_series(1, 2)", "SELECT 1 / 0"} {
		a.admin.send("PUT", "/api/questions/"+question, questionOn(moved, sql, "version", i+1)).want(http.StatusOK)
		for _, path := range []string{"/api/questions/" + question + "/run", card} {
			r := parse(t, viewer.send("POST", path, object{}).want(http.StatusOK).body)
			if r.source["connection_id"] != moved || r.source["question_version"] != float64(i+2) {
				t.Errorf("%s: the source of version %d is %v", path, i+2, r.source)
			}
		}
	}
	// A card belongs to its dashboard only.
	other := a.dashboard()
	viewer.send("POST", strings.Replace(card, dashboard["id"].(string), other["id"].(string), 1), object{}).wantError(http.StatusNotFound, "not_found")
	a.admin.send("DELETE", "/api/questions/"+question, nil).want(http.StatusNoContent)
	viewer.send("POST", card, object{}).wantError(http.StatusNotFound, "not_found")
}

func TestExport(t *testing.T) {
	t.Parallel()
	a := newAPI(t, func(c *config.Config) { c.ExportRows = 5 })
	id := a.connection("row_limit", 1)
	export := func(sql string) answer {
		return a.admin.send("POST", "/api/connections/"+id+"/export", object{"sql": sql})
	}
	got := export(`SELECT * FROM (VALUES
		(1, 'plain', -5, NULL), (2, E'a,"b"\nc', 5, ''), (3, '=1+1', -1.5, '-12.5e3'),
		(4, E'\t@x', 0, '+1+1'), (5, ' é ', 7, '-')) v (id, "=t", n, "a,b") ORDER BY id`).want(http.StatusOK)
	want := "id,\"'=t\",n,\"a,b\"\r\n" +
		"1,plain,-5,\r\n" +
		"2,\"a,\"\"b\"\"\nc\",5,\"\"\r\n" +
		"3,\"'=1+1\",-1.5,-12.5e3\r\n" +
		"4,\"'\t@x\",0,\"'+1+1\"\r\n" +
		"5,\" é \",7,\"'-\"\r\n"
	if got.body != want {
		t.Errorf("CSV = %q, want %q", got.body, want)
	}
	if disposition := got.header.Get("Content-Disposition"); disposition != "attachment; filename=result.csv" {
		t.Errorf("Content-Disposition = %s", disposition)
	}

	// Its limit is not the one of the connection, and reaching it is visible.
	got = export("SELECT i, 'x' FROM generate_series(1, 6) i").want(http.StatusOK)
	rows, err := csv.NewReader(strings.NewReader(got.body)).ReadAll()
	if err != nil || len(rows) != 7 || !strings.HasPrefix(rows[6][0], "INCOMPLETE") {
		t.Errorf("truncated export = %q, %v", rows, err)
	}
	if got := export("SELECT NULL FROM generate_series(1, 2)").want(http.StatusOK); got.body != "?column?\r\n\"\"\r\n\"\"\r\n" {
		t.Errorf("a column of NULL = %q", got.body)
	}
	// Dates, times, amounts of money and intervals keep their sign.
	if got := export("SELECT '-1 day'::interval, '-5'::money, '-infinity'::date, '-infinity'::timestamptz, '-3'::text, '-inf'::text").want(http.StatusOK); !strings.HasSuffix(got.body, "\r\n-1 days,-$5.00,-infinity,-infinity,-3,\"'-inf\"\r\n") {
		t.Errorf("signs = %q", got.body)
	}

	// A failure before the first row is an answer like any other.
	export("SELECT nope").wantError(http.StatusUnprocessableEntity, "sql_error")
	// Later it must not look like the end of the file.
	response := a.admin.start(t.Context(), "POST", "/api/connections/"+id+"/export", object{"sql": "SELECT 10 / (4 - i) FROM generate_series(1, 5) i"})
	const incomplete = "?column?\r\n3\r\n5\r\n10\r\nINCOMPLETE: the export failed after 3 rows,\r\n"
	if content, err := io.ReadAll(response.Body); err == nil || string(content) != incomplete {
		t.Errorf("a failed export: %q, %v", content, err)
	}
	if entry := a.lastExecution(); entry["status"] != "failed" || entry["sqlstate"] != "22012" {
		t.Errorf("history = %v", entry)
	}

	question := a.question(id, "SELECT 1", "name", `Säles: "2026"/Q1`)
	viewer := a.person("Viewer", server.RoleViewer)
	a.grant(id, viewer, access.View)
	got = viewer.send("POST", "/api/questions/"+question+"/export", object{}).want(http.StatusOK)
	if disposition := got.header.Get("Content-Disposition"); disposition != "attachment; filename*=utf-8''S%C3%A4les-%20-2026--Q1.csv" {
		t.Errorf("Content-Disposition = %s", disposition)
	}
}

func TestHistory(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	editor, viewer := a.person("Editor", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	a.grant(id, editor, access.SQL)
	a.grant(id, viewer, access.View)
	editor.run(id, "SELECT 1")
	question := a.question(id, "SELECT 2", "name", "Two")
	viewer.send("POST", "/api/questions/"+question+"/run", object{}).want(http.StatusOK)

	if own := editor.history("/api/executions"); len(own) != 1 || own[0]["sql"] != "SELECT 1" || own[0]["user"].(object)["id"] != editor.id || own[0]["question"] != nil {
		t.Errorf("the editor sees %v", own)
	}
	all := a.admin.history("/api/executions/all")
	if len(all) != 2 || all[0]["sql"] != "SELECT 2" || all[0]["user"].(object)["name"] != "Viewer" {
		t.Errorf("the administrator sees %v", all)
	}
	// The question moves to a connection that the viewer cannot use, so its name
	// is hidden although the execution is not.
	hidden := a.connection()
	a.admin.send("PUT", "/api/questions/"+question, questionOn(hidden, "SELECT 2", "name", "Secret", "version", 1)).want(http.StatusOK)
	if own := viewer.history("/api/executions"); own[0]["question"] != nil || own[0]["connection"] == nil {
		t.Errorf("the viewer sees %v", own)
	}

	if _, err := a.metadata.Exec(t.Context(), `INSERT INTO plotgres.executions (id, user_id, kind, sql, started_at)
		SELECT gen_random_uuid(), $1, 'sql', 'SELECT 1', now() - i % 7 * interval '1 hour' FROM generate_series(1, 119) i`, editor.id); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	path, last := "/api/executions", ""
	for pages := 1; ; pages++ {
		page := editor.send("GET", path, nil).want(http.StatusOK).decode()
		for _, entry := range page["executions"].([]any) {
			started := entry.(object)["started_at"].(string)
			seen[entry.(object)["id"].(string)] = true
			if last != "" && started[:19] > last[:19] {
				t.Errorf("%s comes after %s", started, last)
			}
			last = started
		}
		if page["next_before"] == nil {
			if pages != 3 {
				t.Errorf("%d pages", pages)
			}
			break
		}
		path = "/api/executions?before=" + page["next_before"].(string)
	}
	if len(seen) != 120 {
		t.Errorf("the pages have %d executions, want 120", len(seen))
	}
	// A page starts after the time that the cursor has, whoever has an execution then.
	other := scan[string](t, a.metadata, `INSERT INTO plotgres.executions (id, user_id, kind, sql, started_at)
		VALUES (gen_random_uuid(), $1, 'sql', 'SELECT 1', now() - interval '3 hours') RETURNING id::text`, a.admin.id)
	page := editor.send("GET", "/api/executions?before=2100-01-01T00:00:00Z_"+other, nil).want(http.StatusOK).decode()
	for _, found := range page["executions"].([]any) {
		if found.(object)["user"].(object)["id"] != editor.id {
			t.Errorf("the editor sees %v", found)
		}
	}
	for _, cursor := range []string{other, "x_" + other, "2100-01-01T00:00:00Z_x", "_"} {
		editor.send("GET", "/api/executions?before="+cursor, nil).wantError(http.StatusUnprocessableEntity, "invalid_before")
	}
}

func TestExecutionsOfACrashedInstanceEnd(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	response := a.admin.start(t.Context(), "POST", "/api/connections/"+id+"/run", object{"sql": "SELECT pg_sleep(60)"})
	running := response.Header.Get("Plotgres-Execution-Id")
	a.awaitActive(1)
	status := func(execution string) string {
		return scan[string](t, a.metadata, "SELECT status FROM plotgres.executions WHERE id = $1", execution)
	}
	insert := func(age string) string {
		return scan[string](t, a.metadata, `INSERT INTO plotgres.executions (id, user_id, connection_id, kind, sql, last_seen_at)
			VALUES (gen_random_uuid(), $1, $2, 'sql', 'SELECT 1', now() - $3::text::interval) RETURNING id::text`, a.admin.id, id, age)
	}
	crashed, elsewhere := insert("3 minutes"), insert("1 minute")
	// This one is alive, but was not renewed for long.
	if _, err := a.metadata.Exec(t.Context(), "UPDATE plotgres.executions SET last_seen_at = now() - interval '1 hour' WHERE id = $1", running); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go a.modules.background(ctx, ctx)
	a.await("the end of the lost execution", func() bool { return status(crashed) == "interrupted" })
	if status(running) != "running" || status(elsewhere) != "running" {
		t.Errorf("status = %s here, %s in another instance", status(running), status(elsewhere))
	}

	// A shutdown ends queries and records it.
	a.modules.close()
	if r := parse(t, readAll(t, response)); r.failure()["code"] != "shutting_down" {
		t.Errorf("last line = %v", r.last)
	}
	if status(running) != "canceled" {
		t.Errorf("status = %s after the shutdown", status(running))
	}
	a.admin.send("POST", "/api/connections/"+id+"/run", object{"sql": "SELECT 1"}).wantError(http.StatusServiceUnavailable, "shutting_down")
}

// heapAbove returns the size of the heap. If it is above the limit, garbage does not
// count: on a busy machine, more of it arrives before it is collected.
func heapAbove(limit uint64, stats *runtime.MemStats) uint64 {
	runtime.ReadMemStats(stats)
	if stats.HeapAlloc > limit {
		runtime.GC()
		runtime.ReadMemStats(stats)
	}
	return stats.HeapAlloc
}

// It does not run in parallel, because it measures the memory of the process.
func TestLargeResultsDoNotGrowMemory(t *testing.T) {
	a := newAPI(t, func(c *config.Config) { c.ExportRows, c.ExportMegabytes = 500_000, 1000 })
	id := a.connection("row_limit", 500_000, "byte_limit_megabytes", 1000)
	const sql = "SELECT i, repeat('x', 400), now() FROM generate_series(1, 500000) i"
	const limit = 32 << 20
	a.admin.value(id, "SELECT 1")
	for _, path := range []string{"run", "export"} {
		runtime.GC()
		var before, stats runtime.MemStats
		runtime.ReadMemStats(&before)
		response := a.admin.start(t.Context(), "POST", "/api/connections/"+id+"/"+path, object{"sql": sql})
		var received, lines int64
		var peak uint64
		started, buffer := time.Now(), make([]byte, 64<<10)
		for reads := 0; ; reads++ {
			n, err := response.Body.Read(buffer)
			received += int64(n)
			lines += int64(strings.Count(string(buffer[:n]), "\n"))
			if reads%200 == 0 {
				peak = max(peak, heapAbove(before.HeapAlloc+limit, &stats))
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		grown := (int64(peak) - int64(before.HeapAlloc)) >> 20
		t.Logf("%s: %d MB in %s, heap grew by at most %d MB, %d MB from the system", path, received>>20, time.Since(started).Round(time.Millisecond), grown, stats.Sys>>20)
		if lines < 500_000 || received < 200<<20 {
			t.Errorf("%s: %d lines and %d bytes", path, lines, received)
		}
		if grown > limit>>20 {
			t.Errorf("%s: the heap grew by %d MB", path, grown)
		}
	}
}

// Over HTTP/1.0 the end of the connection is the normal end of an answer.
func TestFailedExportOverHTTP10(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	conn, err := net.Dial("tcp", strings.TrimPrefix(a.url, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	const body = `{"sql":"SELECT 10 / (4 - i) AS n, i FROM generate_series(1, 5) i"}`
	fmt.Fprintf(conn, "POST /api/connections/%s/export HTTP/1.0\r\nContent-Type: application/json\r\nCookie: __Host-plotgres_session=%s\r\nContent-Length: %d\r\n\r\n%s",
		id, a.admin.cookie, len(body), body)
	content, err := io.ReadAll(conn)
	if err != nil {
		t.Fatal(err)
	}
	_, file, _ := strings.Cut(string(content), "\r\n\r\n")
	if want := "n,i\r\n3,1\r\n5,2\r\n10,3\r\nINCOMPLETE: the export failed after 3 rows,,\r\n"; file != want {
		t.Errorf("file = %q, want %q", file, want)
	}
	if _, err := csv.NewReader(strings.NewReader(file)).ReadAll(); err == nil {
		t.Error("the last row looks like one of the result")
	}
}

func TestSecondFormOfAStatement(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	a.execData(`CREATE FUNCTION fail_at_3(i integer) RETURNS integer LANGUAGE plpgsql AS
		$$ BEGIN IF i = 3 THEN RAISE 'late' USING ERRCODE = '42803'; END IF; RETURN i; END $$`)
	body := func(sql, value string) object {
		return object{"sql": sql, "parameters": []object{{"name": "p", "type": "text"}}, "values": object{"p": value}}
	}
	run := func(sql, value string) result {
		return parse(t, a.admin.send("POST", "/api/connections/"+id+"/run", body(sql, value)).want(http.StatusOK).body)
	}

	// The error came after rows, so it is not about the parameters.
	const late = "SELECT {{p}}::text, {{p}}::text, fail_at_3(i) FROM generate_series(1, 5) i"
	response := a.admin.send("POST", "/api/connections/"+id+"/run", body(late, "x"))
	if r := parse(t, response.body); len(r.rows) != 2 || r.last["row_count"] != 2.0 || r.failure()["message"] != "late" || strings.Count(response.body, `"columns"`) != 1 {
		t.Errorf("after rows: %s", response.body)
	}

	// Neither form is valid. The first one is what the user wrote.
	r := run("SELECT date_trunc({{p}}, d), 1 + {{p}} FROM (VALUES (timestamp '2026-05-17')) v (d) GROUP BY date_trunc({{p}}, d)", "month")
	if r.failure()["sqlstate"] != "42803" || len(r.columns) != 0 {
		t.Errorf("both refused: %v", r.last)
	}
	if entry := a.lastExecution(); entry["sqlstate"] != "42803" || entry["status"] != "failed" {
		t.Errorf("history = %v", entry)
	}
	// PostgreSQL accepts the second one, so what happens to it counts.
	r = run("SELECT date_trunc({{p}}, d), 1 / (count(*) - 1) FROM (VALUES (timestamp '2026-05-17')) v (d) GROUP BY date_trunc({{p}}, d)", "month")
	if r.failure()["sqlstate"] != "22012" {
		t.Errorf("the second one fails: %v", r.last)
	}
}

// onStatus calls a function when the headers of an answer are sent.
type onStatus struct {
	*httptest.ResponseRecorder
	call func(http.Header)
}

func (w onStatus) WriteHeader(status int) {
	w.call(w.Header())
	w.ResponseRecorder.WriteHeader(status)
}

// The client can cancel as soon as it has the identifier.
func TestCancelAtOnce(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	r := httptest.NewRequestWithContext(t.Context(), "POST", "/api/connections/"+id+"/run", strings.NewReader(`{"sql":"SELECT 1"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", "__Host-plotgres_session="+a.admin.cookie)
	w := onStatus{httptest.NewRecorder(), func(h http.Header) {
		if got := a.admin.send("POST", "/api/executions/"+h.Get("Plotgres-Execution-Id")+"/cancel", nil); got.status != http.StatusNoContent {
			t.Errorf("cancel: %d %s", got.status, got.body)
		}
	}}
	a.handler.ServeHTTP(w, r)
	if got := parse(t, w.Body.String()); got.failure()["code"] != "query_canceled" || len(got.rows) != 0 {
		t.Errorf("rows = %v, last line = %v", texts(got.rows), got.last)
	}
	if entry := a.lastExecution(); entry["status"] != "canceled" {
		t.Errorf("history = %v", entry)
	}
}

func TestHistoryPagesAreSmall(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	if _, err := a.metadata.Exec(t.Context(), `INSERT INTO plotgres.executions (id, user_id, kind, sql, started_at)
		SELECT gen_random_uuid(), $1, 'sql', repeat('x', 100000), now() - i * interval '1 hour' FROM generate_series(1, 25) i`, a.admin.id); err != nil {
		t.Fatal(err)
	}
	seen, sizes := map[any]bool{}, []int{}
	for path := "/api/executions"; ; {
		page := a.admin.send("GET", path, nil).want(http.StatusOK).decode()
		entries := page["executions"].([]any)
		for _, entry := range entries {
			seen[entry.(object)["id"]] = true
		}
		sizes = append(sizes, len(entries))
		if page["next_before"] == nil || len(sizes) > 10 {
			break
		}
		path = "/api/executions?before=" + page["next_before"].(string)
	}
	if len(seen) != 25 || !slices.Equal(sizes, []int{10, 10, 5}) {
		t.Errorf("%d executions in pages of %v", len(seen), sizes)
	}
}

// heapGrowth returns by how many megabytes the heap grew at most during f.
func heapGrowth(f func()) int64 {
	runtime.GC()
	var before, stats runtime.MemStats
	runtime.ReadMemStats(&before)
	done := make(chan struct{})
	var sampler sync.WaitGroup
	peak := before.HeapAlloc
	sampler.Go(func() {
		for {
			runtime.ReadMemStats(&stats)
			peak = max(peak, stats.HeapAlloc)
			select {
			case <-done:
				return
			case <-time.After(2 * time.Millisecond):
			}
		}
	})
	f()
	close(done)
	sampler.Wait()
	return int64(peak-before.HeapAlloc) >> 20
}

// It does not run in parallel, because it measures the memory of the process.
func TestSmallRequestsDoNotGrowMemory(t *testing.T) {
	a := newAPI(t)
	id := a.connection("max_connections", 16, "byte_limit_megabytes", 1000) // One person can use half of them.
	viewer := a.person("Viewer", server.RoleViewer)
	a.grant(id, viewer, access.View)
	places := func(count int) string { return "SELECT '' IN (" + strings.Repeat("{{a}},", count-1) + "{{a}})" }
	declared := []object{{"name": "a", "label": "", "type": "text", "default_value": nil, "required": false}}
	eight := func(path string, value string, check func(answer)) int64 {
		return heapGrowth(func() {
			var all sync.WaitGroup
			for range 8 {
				all.Go(func() { check(viewer.send("POST", path, object{"values": object{"a": value}})) })
			}
			all.Wait()
		})
	}

	// The most that is allowed: 1,000 places with 1 MB together.
	largest := a.question(id, places(1000), "parameters", declared)
	grown := eight("/api/questions/"+largest+"/run", strings.Repeat("x", 1000), func(got answer) {
		if r := parse(t, got.want(http.StatusOK).body); r.failure() != nil || *r.rows[0][0] != "f" {
			t.Errorf("the largest query: %v", r.last)
		}
	})
	t.Logf("1,000 places: the heap grew by %d MB", grown)
	if grown > 64 {
		t.Errorf("1,000 places: the heap grew by %d MB", grown)
	}

	// More is refused when it is saved, and when it runs, however it was saved.
	a.admin.send("POST", "/api/questions", questionOn(id, places(16_000), "parameters", declared)).wantError(http.StatusUnprocessableEntity, "invalid_placeholder")
	if _, err := a.metadata.Exec(t.Context(), "UPDATE plotgres.questions SET sql = $2 WHERE id = $1", largest, places(16_000)); err != nil {
		t.Fatal(err)
	}
	grown = eight("/api/questions/"+largest+"/run", strings.Repeat("x", 10_000), func(got answer) {
		got.wantError(http.StatusUnprocessableEntity, "invalid_placeholder")
	})
	t.Logf("16,000 places: the heap grew by %d MB", grown)
	if grown > 32 {
		t.Errorf("16,000 places: the heap grew by %d MB", grown)
	}

	// Each of these characters takes six bytes in JSON.
	control := a.question(id, `SELECT repeat(E'\x01', 4000000) FROM generate_series(1, 3)`)
	grown = heapGrowth(func() {
		var all sync.WaitGroup
		for range 8 {
			all.Go(func() {
				response := viewer.start(t.Context(), "POST", "/api/questions/"+control+"/run", object{})
				if n, err := io.Copy(io.Discard, response.Body); err != nil || n < 72_000_000 {
					t.Errorf("%d bytes, %v", n, err)
				}
			})
		}
		all.Wait()
	})
	t.Logf("control characters: the heap grew by %d MB", grown)
	if grown > 160 {
		t.Errorf("control characters: the heap grew by %d MB", grown)
	}
}
