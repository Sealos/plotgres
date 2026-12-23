//go:build integration

package main

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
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
