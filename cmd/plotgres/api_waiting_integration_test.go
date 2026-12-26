//go:build integration

package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

// lock makes queries wait that ask for it with waitsFor, until the test calls unlock.
func (a *api) lock(number int) (waitsFor string, unlock func()) {
	a.t.Helper()
	a.execData(fmt.Sprintf("SELECT pg_advisory_lock(%d)", number))
	return fmt.Sprintf("SELECT 'done', pg_advisory_xact_lock_shared(%d)::text", number),
		func() { a.execData(fmt.Sprintf("SELECT pg_advisory_unlock(%d)", number)) }
}

// lines reads an answer as it arrives.
func lines(t *testing.T, r incoming) (next, rest func() string) {
	t.Helper()
	reader := bufio.NewReader(r.Body)
	next = func() string {
		t.Helper()
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		return line
	}
	return next, func() string {
		t.Helper()
		content, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}
}

// Whoever waits for a place gets an answer at once, which says what it waits for.
func TestWaitingIsTold(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection("max_connections", 1)
	person, other := a.person("Person", server.RoleEditor), a.person("Other", server.RoleEditor)
	a.grant(connection, person, access.SQL)
	a.grant(connection, other, access.SQL)
	adHoc := "/api/connections/" + connection + "/run"
	question := "/api/questions/" + a.question(connection, "SELECT 'second'") + "/run"

	slow, unlock := a.lock(4714)
	first := person.start(t.Context(), "POST", adHoc, object{"sql": slow})
	a.awaitActive(1)
	next, rest := lines(t, first)
	if got := next(); !strings.Contains(got, `"state":"running"`) {
		t.Errorf("the slow query begins with %s", got)
	}

	second := person.start(t.Context(), "POST", question, object{})
	id := second.Header.Get("Plotgres-Execution-Id")
	secondNext, secondRest := lines(t, second)
	source, waiting := secondNext(), secondNext()
	if !strings.Contains(source, `"question_version":1`) || waiting != `{"execution_id":"`+id+`","state":"waiting_for_own"}`+"\n" {
		t.Errorf("the second one begins with %s%s", source, waiting)
	}
	// The same once more waits for the same execution, and says the same.
	joined := person.start(t.Context(), "POST", question, object{})
	joinedNext, joinedRest := lines(t, joined)
	if got := joinedNext() + joinedNext(); got != source+waiting {
		t.Errorf("the one that joins begins with %s", got)
	}
	canceled := person.start(t.Context(), "POST", adHoc, object{"sql": "SELECT 'canceled'"})
	person.send("POST", "/api/executions/"+canceled.Header.Get("Plotgres-Execution-Id")+"/cancel", nil).want(http.StatusNoContent)
	if r := parse(t, readAll(t, canceled)); r.failure()["code"] != "query_canceled" || !slices.Equal(r.states, []string{"waiting_for_own"}) {
		t.Errorf("cancelled while it waits: %v %v", r.states, r.last)
	}
	theirs := other.start(t.Context(), "POST", adHoc, object{"sql": "SELECT 1"})
	theirsNext, theirsRest := lines(t, theirs)
	if got := theirsNext(); !strings.Contains(got, `"state":"waiting_for_others"`) {
		t.Errorf("someone else begins with %s", got)
	}
	if got := person.executions() + other.executions(); got != "running" {
		t.Errorf("the history has %q", got)
	}

	unlock()
	if r := parse(t, rest()); r.failure() != nil || len(r.rows) != 1 {
		t.Errorf("the slow query ends with %v", r.last)
	}
	for name, content := range map[string]string{"second": secondRest(), "joined": joinedRest(), "theirs": theirsRest()} {
		r := parse(t, content)
		if r.failure() != nil || len(r.rows) != 1 || r.states[len(r.states)-1] != "running" || name != "theirs" && r.id != id {
			t.Errorf("%s: %v, then %v", name, r.states, r.last)
		}
	}
	if got := person.executions(); got != "succeeded,succeeded" {
		t.Errorf("the history has %q", got)
	}
}

// Requests that ask for the same count like all others that wait.
func TestManyIdenticalRequests(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection("max_connections", 1)
	person := a.person("Person", server.RoleEditor)
	a.grant(connection, person, access.SQL)
	slow, unlock := a.lock(4715)
	first := person.start(t.Context(), "POST", "/api/connections/"+connection+"/run", object{"sql": slow})
	a.awaitActive(1)
	path := "/api/questions/" + a.question(connection, "SELECT 1") + "/run"
	const most = 50
	var waiting []incoming
	for range most {
		waiting = append(waiting, person.start(t.Context(), "POST", path, object{}))
	}
	for _, response := range waiting {
		next, _ := lines(t, response)
		if response.StatusCode != http.StatusOK || !strings.Contains(next(), "question_version") {
			t.Fatalf("status = %d", response.StatusCode)
		}
	}
	person.send("POST", path, object{}).wantError(http.StatusTooManyRequests, "too_many_queries")
	person.send("POST", "/api/connections/"+connection+"/run", object{"sql": "SELECT 1"}).wantError(http.StatusTooManyRequests, "too_many_queries")
	unlock()
	readAll(t, first)
	for _, response := range waiting {
		if got := readAll(t, response); !strings.Contains(got, `"row_count":1`) {
			t.Fatalf("one ends with %s", got)
		}
	}
	if got := person.executions(); got != "succeeded,succeeded" {
		t.Errorf("the history has %q", got)
	}
}

// A run that needs another attempt does not start to wait again behind everyone.
func TestAnotherAttemptKeepsThePlace(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	connection := a.connection("max_connections", 1)
	path := "/api/connections/" + connection + "/run"
	first, unlockFirst := a.lock(4716)
	last, unlockLast := a.lock(4717)
	a.admin.start(t.Context(), "POST", path, object{"sql": first})
	a.awaitActive(1)
	// PostgreSQL accepts only the second form.
	twice := a.admin.start(t.Context(), "POST", path, object{
		"sql":        "SELECT date_trunc({{p}}, d), count(*) FROM (VALUES (timestamp '2026-05-17')) v (d) GROUP BY date_trunc({{p}}, d)",
		"parameters": []object{{"name": "p", "type": "text"}}, "values": object{"p": "month"}})
	behind := a.admin.start(t.Context(), "POST", path, object{"sql": last})
	unlockFirst()
	if r := parse(t, readAll(t, twice)); r.failure() != nil || !slices.Equal(r.states, []string{"waiting_for_own", "running"}) {
		t.Errorf("two forms: %v, then %v", r.states, r.last)
	}
	unlockLast()
	readAll(t, behind)
	a.awaitActive(0)

	// The schema that is read again needs the only place too, and as many wait as may.
	definition := object{"source": items, "columns": []object{column("items", "price", "aggregate", "sum")}}
	price := "/api/questions/" + a.admin.send("POST", "/api/questions", builtOn(connection, definition)).want(http.StatusCreated).id() + "/run"
	a.admin.runAt(price, object{})
	a.execData("ALTER TABLE items RENAME price TO amount")
	first, unlockFirst = a.lock(4716)
	a.admin.start(t.Context(), "POST", path, object{"sql": first})
	a.awaitActive(1)
	rebuilt := a.admin.start(t.Context(), "POST", price, object{})
	var others []incoming
	for range 49 {
		others = append(others, a.admin.start(t.Context(), "POST", path, object{"sql": "SELECT 1"}))
	}
	unlockFirst()
	if r := parse(t, readAll(t, rebuilt)); r.failure()["code"] != "invalid_definition" {
		t.Errorf("after the schema was read again: %v", r.last)
	}
	for _, response := range others {
		if r := parse(t, readAll(t, response)); r.failure() != nil {
			t.Fatalf("another one: %v", r.last)
		}
	}
}

// A page that is open during an update still has the web app of the version before. That of
// 0.1.0 takes every object that it does not know for the end, and would show no rows.
func TestAnOlderWebAppGetsOnlyWhatItKnows(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection("max_connections", 1)
	question := a.question(connection, "SELECT generate_series(1, 3)")
	card := a.dashboard(cardFor(question))
	slow, unlock := a.lock(4722)
	first := a.admin.start(t.Context(), "POST", "/api/connections/"+connection+"/run", object{"sql": slow})
	a.awaitActive(1)

	older := *a.admin
	older.older = true
	answers := map[string]chan string{}
	for _, path := range []string{
		"/api/questions/" + question + "/run",
		"/api/dashboards/" + card["id"].(string) + "/cards/" + cardsOf(card)[0]["id"].(string) + "/run",
	} {
		answer := make(chan string, 1)
		answers[path] = answer
		response := older.start(t.Context(), "POST", path, object{}) // It waits, and says only what it runs.
		go func() { answer <- readAll(t, response) }()
	}
	// SQL that is not saved has no first line, but the status arrives while it waits.
	sql := older.start(t.Context(), "POST", "/api/connections/"+connection+"/run", object{"sql": "SELECT 1"})
	if sql.StatusCode != http.StatusOK || sql.Header.Get("Plotgres-Execution-Id") == "" {
		t.Errorf("while it waits: %d %v", sql.StatusCode, sql.Header)
	}
	unlock()
	readAll(t, first)
	if r := parse(t, readAll(t, sql)); len(r.rows) != 1 || r.states != nil {
		t.Errorf("SQL: %v %v", r.rows, r.last)
	}
	for path, answer := range answers {
		content := <-answer
		ends := 0
		for line := range strings.Lines(content) {
			if !strings.HasPrefix(line, "[") && !strings.Contains(line, `"question_version"`) && !strings.Contains(line, `"columns"`) {
				ends++
			}
		}
		if r := parse(t, content); ends != 1 || len(r.rows) != 3 || r.states != nil {
			t.Errorf("%s: %s", path, content)
		}
	}
}

// runningNow is how many queries run. Whoever joins one has an entry only at the end.
func (a *api) runningNow() int {
	a.t.Helper()
	return scan[int](a.t, a.metadata, "SELECT count(*) FROM plotgres.executions WHERE status = 'running'")
}

// People who ask the same at the same time share one query, unless its rows can depend on who asks.
func TestPeopleShareAQuery(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		lock    int
		exposes bool
		active  int
	}{"rows for everybody": {4716, false, 1}, "row-level security": {4717, true, 2}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newAPI(t)
			connection := a.connection("default_access", "view", "expose_user_identity", test.exposes)
			slow, unlock := a.lock(test.lock)
			path := "/api/questions/" + a.question(connection, slow) + "/run"
			first := a.person("First", server.RoleViewer).start(t.Context(), "POST", path, object{})
			a.awaitActive(1)
			next, rest := lines(t, first)
			for line := next(); !strings.Contains(line, `"state":"running"`); line = next() {
				if line == "" {
					t.Fatal("the first query does not run")
				}
			}
			second := a.person("Second", server.RoleViewer).start(t.Context(), "POST", path, object{})
			secondNext, secondRest := lines(t, second)
			for line := secondNext(); !strings.Contains(line, `"state":"running"`); line = secondNext() {
				if line == "" {
					t.Fatal("the second query does not run")
				}
			}
			a.awaitActive(test.active)
			if got := a.runningNow(); got != test.active {
				t.Errorf("%d queries run, want %d", got, test.active)
			}
			unlock()
			for _, end := range []func() string{rest, secondRest} {
				if got := end(); !strings.Contains(got, `"row_count":1`) {
					t.Errorf("one ends with %s", got)
				}
			}
			// Everybody who got the rows is in the history, with how many and the SQL.
			if got := scan[int](t, a.metadata, `SELECT count(DISTINCT user_id) FROM plotgres.executions
				WHERE status = 'succeeded' AND row_count = 1 AND sql = $1 AND started_at < now() AND duration_ms > 0`, slow); got != 2 {
				t.Errorf("the history names %d people", got)
			}
		})
	}
}

// Whoever stops their query stops it for nobody else.
func TestStoppingASharedQuery(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection("default_access", "view")
	slow, unlock := a.lock(4718)
	path := "/api/questions/" + a.question(connection, slow) + "/run"
	one, other := a.person("One", server.RoleViewer), a.person("Other", server.RoleViewer)
	first := one.start(t.Context(), "POST", path, object{})
	id := first.Header.Get("Plotgres-Execution-Id")
	next, rest := lines(t, first)
	for line := next(); !strings.Contains(line, `"state":"running"`); line = next() {
		if line == "" {
			t.Fatal("the query does not run")
		}
	}
	a.awaitActive(1)
	joins := func(p *person) (cancel string, response incoming, rest func() string) {
		response = p.start(t.Context(), "POST", path, object{})
		next, rest := lines(t, response)
		for line := next(); !strings.Contains(line, `"state":"running"`); line = next() {
			if line == "" {
				t.Fatal("nobody can join the query")
			}
		}
		return "/api/executions/" + response.Header.Get("Plotgres-Execution-Id") + "/cancel", response, rest
	}
	_, _, secondRest := joins(other)
	fourth := a.person("Fourth", server.RoleViewer)
	_, _, fourthRest := joins(fourth)
	third := a.person("Third", server.RoleViewer)
	cancel, _, thirdRest := joins(third)
	if got := a.runningNow(); got != 1 {
		t.Fatalf("%d queries run for four people", got)
	}
	// Everybody can cancel what they asked for, by the identifier that they got.
	one.send("POST", cancel, nil).want(http.StatusNotFound)
	third.send("POST", cancel, nil).want(http.StatusNoContent)
	if r := parse(t, thirdRest()); r.failure()["code"] != "query_canceled" {
		t.Errorf("the third one ends with %v", r.last)
	}
	if got := third.executions(); got != "canceled" {
		t.Errorf("the history of the third one has %q", got)
	}
	a.awaitActive(1)
	other.send("POST", "/api/executions/"+id+"/cancel", nil).want(http.StatusNotFound)
	one.send("POST", "/api/executions/"+id+"/cancel", nil).want(http.StatusNoContent)
	if r := parse(t, rest()); r.failure()["code"] != "query_canceled" {
		t.Errorf("the first one ends with %v", r.last)
	}
	unlock()
	if got := secondRest(); !strings.Contains(got, `"row_count":1`) {
		t.Errorf("the second one ends with %s", got)
	}
	if got := other.executions(); got != "succeeded" {
		t.Errorf("the history of the second one has %q", got)
	}
	if got := fourthRest(); !strings.Contains(got, `"row_count":1`) || fourth.executions() != "succeeded" {
		t.Errorf("the fourth one ends with %s", got)
	}
}

// runs starts a query and returns once it runs.
func (p *person) runs(ctx context.Context, path string) (id string, rest func() string) {
	p.a.t.Helper()
	response := p.start(ctx, "POST", path, object{})
	next, rest := lines(p.a.t, response)
	for line := next(); !strings.Contains(line, `"state":"running"`); line = next() {
		if line == "" {
			p.a.t.Fatal("the query does not run")
		}
	}
	return response.Header.Get("Plotgres-Execution-Id"), rest
}

// Whoever has to run a query after all, because the first person stopped it, keeps the identifier that they got. Their other tabs can
// join, and do not depend on the one that began it.
func TestTakingOverASharedQuery(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection("default_access", "view")
	slow, unlock := a.lock(4760)
	path := "/api/questions/" + a.question(connection, slow) + "/run"
	one, other := a.person("One", server.RoleViewer), a.person("Other", server.RoleViewer)
	has := func(id, status string) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions WHERE id = $1 AND status = $2", id, status) != 1; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("the query %s is not %s", id, status)
			}
		}
	}
	takeOver := func(ctx context.Context) (id string) {
		t.Helper()
		first, _ := one.runs(t.Context(), path)
		a.awaitActive(1)
		id, _ = other.runs(ctx, path)
		one.send("POST", "/api/executions/"+first+"/cancel", nil).want(http.StatusNoContent)
		has(id, "running")
		a.awaitActive(1)
		return id
	}

	id := takeOver(t.Context())
	other.send("POST", "/api/executions/"+id+"/cancel", nil).want(http.StatusNoContent)
	has(id, "canceled")
	a.awaitActive(0)

	tab, closeTab := context.WithCancel(t.Context())
	defer closeTab()
	id = takeOver(tab)
	same, rest := other.runs(t.Context(), path)
	if same != id {
		t.Errorf("the second tab runs %s and not %s", same, id)
	}
	closeTab()
	time.Sleep(200 * time.Millisecond) // Long enough to end the query, if that were wrong.
	a.awaitActive(1)
	unlock()
	if got := rest(); !strings.Contains(got, `"row_count":1`) {
		t.Errorf("the second tab ends with %s", got)
	}
}

// A cancellation can come at any moment. Whoever hears that it worked gets no rows, the history says the same, and the next one who
// asks gets an answer.
func TestCancellingASharedQueryAtAnyMoment(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection("default_access", "view")
	path := "/api/questions/" + a.question(connection, "SELECT pg_sleep(0.15)::text, repeat('x', 1000) FROM generate_series(1, 1)") + "/run"
	one, other := a.person("One", server.RoleViewer), a.person("Other", server.RoleViewer)
	canceled := 0
	for round := range 40 {
		first, restOfFirst := one.runs(t.Context(), path)
		id, rest := other.runs(t.Context(), path)
		var stopping sync.WaitGroup
		if round%2 == 0 { // They then run it themselves.
			stopping.Go(func() { one.send("POST", "/api/executions/"+first+"/cancel", nil) })
			time.Sleep(time.Duration(round) * 200 * time.Microsecond)
		} else { // About when it ends.
			time.Sleep(130*time.Millisecond + time.Duration(round)*time.Millisecond)
		}
		worked := other.send("POST", "/api/executions/"+id+"/cancel", nil).status == http.StatusNoContent
		stopping.Wait()
		got := rest()
		if worked {
			canceled++
		}
		if failed := strings.Contains(got, "query_canceled"); failed != worked || strings.Contains(got, "xxx") == worked {
			t.Fatalf("round %d: cancelled %t, and the answer is %.300s", round, worked, got)
		}
		var status string
		if err := a.metadata.QueryRow(t.Context(), "SELECT coalesce((SELECT status::text FROM plotgres.executions WHERE id = $1), '')", id).Scan(&status); err != nil {
			t.Fatal(err)
		}
		// One that is cancelled while it waits for its own place has no entry, as always.
		if ok := map[bool][]string{true: {"canceled", ""}, false: {"succeeded"}}[worked]; !slices.Contains(ok, status) {
			t.Fatalf("round %d: cancelled %t, and the history has %q", round, worked, status)
		}
		restOfFirst()
		ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
		_, again := other.runs(ctx, path)
		if got := again(); !strings.Contains(got, `"row_count":1`) {
			t.Fatalf("round %d: the next one ends with %.300s", round, got)
		}
		stop()
	}
	t.Logf("%d of 40 cancelled", canceled)
}

// Whoever may not see an answer any more while they wait for the query of somebody else gets a refusal and no rows. The others get
// theirs.
func TestLosingTheAccessToASharedQuery(t *testing.T) {
	t.Parallel()
	none := func(a *api, connection, _ string, _, p *person) { a.grant(connection, p, access.None) }
	lock := 4719
	for name, test := range map[string]struct {
		loses int
		take  func(a *api, connection, question string, owner, p *person)
	}{
		"who asked first loses the access": {0, none},
		"who joined loses the access":      {1, none},
		"who joined signs out": {1, func(_ *api, _, _ string, _, p *person) {
			p.send("DELETE", "/api/session", nil).want(http.StatusNoContent)
		}},
		"who joined is deactivated": {1, func(a *api, _, _ string, _, p *person) {
			a.exec("UPDATE plotgres.users SET active = false WHERE id = $1", p.id)
		}},
		"the question becomes private": {1, func(_ *api, _, question string, owner, _ *person) {
			owner.send("POST", "/api/library/move", moveTo(library.Personal, ref("question", question))).want(http.StatusNoContent)
		}},
	} {
		number := lock
		lock += 2
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newAPI(t)
			a.work() // It looks for access that ended.
			connection := a.connection("default_access", "view")
			slow, unlock := a.lock(number)
			// Two people with the same access, or they would not share: whoever may see the SQL gets other errors. The first one owns the
			// question, and so still sees it when it is private.
			people := []*person{a.person("First", server.RoleEditor), a.person("Second", server.RoleEditor)}
			for _, p := range people {
				a.grant(connection, p, access.SQL)
			}
			question := people[0].send("POST", "/api/questions", questionOn(connection, slow)).want(http.StatusCreated).id()
			var ends []func() string
			for _, p := range people {
				response := p.start(t.Context(), "POST", "/api/questions/"+question+"/run", object{})
				next, rest := lines(t, response)
				for line := next(); !strings.Contains(line, `"state":"running"`); line = next() {
					if line == "" {
						t.Fatal("the query does not run")
					}
				}
				ends = append(ends, rest)
			}
			a.awaitActive(1)
			if got := a.runningNow(); got != 1 {
				t.Fatalf("%d queries run for both", got)
			}
			loses, stays := people[test.loses], people[1-test.loses]
			var refusal string
			if test.loses == 1 {
				test.take(a, connection, question, people[0], loses)
				refusal = ends[1]() // While the query still runs, so nothing else can be the reason.
			} else {
				// Whoever asked first runs the query for the others, so their own request stays until it ends. Another query of the
				// same person ends as soon as the lost access is noticed, which is for all of their requests at once.
				other, _ := a.lock(number + 1)
				signal := loses.start(t.Context(), "POST", "/api/questions/"+a.question(connection, other)+"/run", object{})
				a.awaitActive(2)
				test.take(a, connection, question, people[0], loses)
				readAll(t, signal)
			}
			a.awaitActive(1)
			unlock()
			if test.loses == 0 {
				refusal = ends[0]()
			}
			if r := parse(t, refusal); r.failure() == nil || len(r.rows) != 0 {
				t.Errorf("without access: %d rows, then %v", len(r.rows), r.last)
			}
			if r := parse(t, ends[1-test.loses]()); r.failure() != nil || len(r.rows) != 1 {
				t.Errorf("with access: %d rows, then %v", len(r.rows), r.last)
			}
			if got := stays.executions(); got != "succeeded" {
				t.Errorf("the history of who got the rows has %q", got)
			}
			if got := loses.executions(); test.loses == 1 && got != "canceled" {
				t.Errorf("the history of who got none has %q", got)
			}
		})
	}
}

// An administrator who sees Plotgres as somebody else shares no query with that person, nor they with them.
func TestALookSharesNoQuery(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection("default_access", "view")
	slow, unlock := a.lock(4740)
	path := "/api/questions/" + a.question(connection, slow) + "/run"
	viewer := a.person("Viewer", server.RoleViewer)
	var responses []incoming
	for i, p := range []*person{viewer, a.second().lookAs(viewer), a.person("Third", server.RoleViewer)} {
		response := p.start(t.Context(), "POST", path, object{})
		responses = append(responses, response)
		a.awaitActive(min(i+1, 2)) // The third one joins the first.
	}
	var ends []func() string
	for _, response := range responses {
		next, rest := lines(t, response)
		ends = append(ends, rest)
		for line := next(); !strings.Contains(line, `"state":"running"`); line = next() {
			if line == "" {
				t.Fatal("one does not run")
			}
		}
	}
	if got := a.runningNow(); got != 2 {
		t.Errorf("%d queries run, want that of the viewer and that of the administrator", got)
	}
	unlock()
	for _, end := range ends {
		if got := end(); !strings.Contains(got, `"row_count":1`) {
			t.Errorf("one ends with %s", got)
		}
	}
}
