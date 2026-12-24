//go:build integration

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/results"
	"github.com/Sealos/plotgres/internal/server"
)

const noAccess = "The owner of the schedule has no access to the question any more. Someone who has can save the schedule again."

// scheduleOwner has no session, as most owners when their schedules run.
func (a *api) scheduleOwner(connection, question string) *person {
	a.t.Helper()
	owner := a.person("Owner", server.RoleEditor)
	a.grant(connection, owner, access.SQL)
	owner.schedule(question, daily)
	a.exec("DELETE FROM plotgres.sessions WHERE user_id = $1", owner.id)
	return owner
}

// nothing is a consumer of rows that nobody wants.
type nothing struct{}

func (nothing) Columns(context.Context, []query.Column) error { return nil }
func (nothing) Row(context.Context, [][]byte) error           { return nil }

// asJob runs a question as its schedule does, on this instance.
func (p *person) asJob(question string) <-chan error {
	done := make(chan error, 1)
	go func() {
		_, err := p.a.modules.runs.RunForJob(p.a.t.Context(), server.User{ID: p.id, Email: p.email, Role: server.RoleEditor}, question,
			func(*results.Source) (query.Consumer, error) { return nothing{}, nil })
		done <- err
	}()
	return done
}

// A schedule runs with the access of its owner, whether they are signed in or not.
func TestScheduledRunNeedsNoSession(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	connection := a.connection()
	slow, unlock := a.lock(4720)
	question := a.question(connection, slow)
	built := a.admin.send("POST", "/api/questions", builtOn(connection, countItems)).want(http.StatusCreated).id()
	owner := a.scheduleOwner(connection, question)
	b := a.due()
	a.awaitActive(1)
	time.Sleep(2500 * time.Millisecond) // More than two rounds of looking.
	if got := owner.executions(); got != "running" {
		t.Fatalf("the history has %q", got)
	}
	unlock()
	a.awaitRun(question, "succeeded")
	if r := a.admin.see(question); r.source["stored"] == nil || len(r.rows) != 1 {
		t.Errorf("stored: %v %v", r.source, r.rows)
	}
	// This one reads the schema first, for which the access is checked and watched too.
	if err := <-owner.at(b).asJob(built); err != nil {
		t.Errorf("a built question: %v", err)
	}
}

func TestScheduledRunEndsWithTheAccess(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	for name, test := range map[string]struct {
		change  func(connection string, owner *person)
		status  string
		problem any
	}{
		"deactivated": {func(_ string, owner *person) {
			a.admin.send("PATCH", "/api/users/"+owner.id, object{"active": false}).want(http.StatusOK)
		}, "canceled", "The owner was deactivated."},
		"no access": {func(connection string, owner *person) { a.grant(connection, owner, access.None) }, "failed", noAccess},
	} {
		connection := a.connection()
		question := a.question(connection, endless)
		owner := a.scheduleOwner(connection, question)
		a.due()
		a.awaitActive(1)
		test.change(connection, owner)
		started := time.Now()
		a.awaitActive(0)
		if took := time.Since(started); took > 10*time.Second { // The jobs look only every 30 seconds.
			t.Errorf("%s: it ended after %s", name, took)
		}
		if last := a.awaitRun(question, test.status); last["error"] != test.problem {
			t.Errorf("%s: %v", name, last)
		}
		if got := owner.executions(); got != "canceled" {
			t.Errorf("%s: the history has %q", name, got)
		}
		if got := a.storedResults(); got != 0 {
			t.Errorf("%s: %d results", name, got)
		}
		a.admin.send("DELETE", "/api/questions/"+question, nil).want(http.StatusNoContent)
	}
}

// What the owner may do is read before each run, and not when they made the schedule.
func TestScheduledRunHasTheRoleOfNow(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection() // Nobody has access by default.
	question := a.question(connection, "SELECT 1")
	owner := a.person("Owner", server.RoleAdministrator)
	owner.schedule(question, daily)
	a.due()
	a.awaitRun(question, "succeeded")
	a.exec("UPDATE plotgres.users SET role = 'editor' WHERE id = $1", owner.id)
	a.due()
	if last := a.awaitRun(question, "failed"); last["error"] != noAccess {
		t.Errorf("run = %v", last)
	}
	a.exec("UPDATE plotgres.users SET active = false WHERE id = $1", owner.id)
	// The job was claimed before that.
	if err := <-owner.asJob(question); !errors.Is(err, access.ErrNotFound) {
		t.Errorf("after the deactivation: %v", err)
	}
	if got := owner.executions(); got != "succeeded" {
		t.Errorf("the history has %q", got)
	}
}

// People go first, also those who come later. A job does not wait for long, not even for
// queries of its owner.
func TestScheduledRunsWaitBehindPeople(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	connection := a.connection("max_connections", 1)
	owner := a.person("Owner", server.RoleEditor)
	a.grant(connection, owner, access.SQL)
	path := "/api/connections/" + connection + "/run"
	question := a.question(connection, "SELECT 1")
	built := a.admin.send("POST", "/api/questions", builtOn(connection, countItems)).want(http.StatusCreated).id()
	b := a.another() // It has not read the schema yet.

	slow, unlock := a.lock(4721)
	first := owner.start(t.Context(), "POST", path, object{"sql": slow})
	a.awaitActive(1)
	job := owner.asJob(question)
	time.Sleep(200 * time.Millisecond) // It waits before the person comes.
	later := owner.start(t.Context(), "POST", path, object{"sql": "SELECT pg_sleep(0.1)"})
	next, _ := lines(t, later)
	next()
	unlock()
	readAll(t, first)
	readAll(t, later)
	if err := <-job; err != nil {
		t.Fatal(err)
	}
	if got := scan[string](t, a.metadata, "SELECT string_agg(scheduled::text, ',' ORDER BY started_at) FROM plotgres.executions"); got != "false,false,true" {
		t.Errorf("the order is %s", got)
	}

	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	owner.start(ctx, "POST", path, object{"sql": endless})
	owner.at(b).start(ctx, "POST", path, object{"sql": endless})
	a.awaitActive(2) // Each instance counts its own.
	started := time.Now()
	jobs := map[string]<-chan error{"a question": owner.asJob(question), "reading the schema": owner.at(b).asJob(built)}
	// Somebody who needs the same schema later still waits when the job that began to read it
	// gives up. Each of them has 10 seconds, so there is time between the two.
	time.Sleep(5 * time.Second)
	schema := make(chan answer, 1)
	go func() { schema <- a.admin.at(b).send("GET", "/api/connections/"+connection+"/schema", nil) }()
	for name, done := range jobs {
		busy := new(results.RunError)
		select {
		case err := <-done:
			if !errors.As(err, &busy) || !busy.Passing || !strings.Contains(busy.Message, "queries") {
				t.Errorf("%s ends with %v", name, err)
			}
			if took := time.Since(started); took < 9*time.Second {
				t.Errorf("%s gave up after %s", name, took)
			}
		case <-time.After(20 * time.Second):
			t.Errorf("%s still waits", name)
		}
	}
	leave()
	(<-schema).want(http.StatusOK)
}

// The only place is given back while the schema is read again, or the job would wait for itself.
func TestScheduledRunReadsTheSchemaAgain(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	connection := a.connection("max_connections", 1)
	built := a.admin.send("POST", "/api/questions", builtOn(connection, object{"source": items, "columns": []object{column("items", "price", "aggregate", "sum")}})).
		want(http.StatusCreated).id()
	owner := a.scheduleOwner(connection, built)
	if err := <-owner.asJob(built); err != nil {
		t.Fatal(err)
	}
	a.execData("ALTER TABLE items RENAME price TO amount")
	started := time.Now()
	failed := new(results.RunError)
	if err := <-owner.asJob(built); !errors.As(err, &failed) || !strings.Contains(failed.Message, "does not work any more") || failed.Passing {
		t.Errorf("it ends with %v", err)
	}
	if took := time.Since(started); took > 8*time.Second {
		t.Errorf("it took %s", took)
	}
}

// Someone who reads a stored result needs the access until the last row, as for a query.
func TestReadingAStoredResultEndsWithTheAccess(t *testing.T) {
	t.Parallel()
	const rows = 60_000
	a := newAPI(t, func(c *config.Config) { c.ResultMegabytes, c.ExportRows, c.ExportMegabytes = 5, rows, 1000 })
	connection := a.connection("row_limit", rows, "byte_limit_megabytes", 1000)
	// More than what fits between the server and a client that does not read.
	question := a.question(connection, fmt.Sprintf("SELECT repeat('x', 1000) FROM generate_series(1, %d)", rows))
	a.admin.schedule(question, daily)
	a.admin.see(question)
	ran := a.executions()
	for _, route := range []string{"run", "export"} {
		for how, end := range map[string]string{
			"deactivated": "UPDATE plotgres.users SET active = false WHERE id = $1",
			"signed out":  "DELETE FROM plotgres.sessions WHERE user_id = $1",
			"no access":   "UPDATE plotgres.connection_grants SET access = 'none' WHERE user_id = $1",
			"no group":    leaveGroups,
			"taken out":   leavePeopleGroups,
			"private":     "UPDATE plotgres.questions SET folder_id = NULL WHERE $1::uuid IS NOT NULL",
			"archived":    "UPDATE plotgres.questions SET archived_at = now(), archived_by = created_by WHERE $1::uuid IS NOT NULL",
		} {
			viewer := a.person("Viewer", server.RoleViewer)
			switch end {
			case leaveGroups:
				a.inGroup(connection, viewer, access.View)
			case leavePeopleGroups:
				a.inPeopleGroup(connection, viewer, access.View)
			default:
				a.grant(connection, viewer, access.View)
			}
			viewer.header = map[string]string{"Accept-Encoding": "identity"} // All of it would fit if it was compressed.
			response := viewer.start(t.Context(), "POST", "/api/questions/"+question+"/"+route, object{"stored": true})
			reader := bufio.NewReader(response.Body)
			if first, err := reader.ReadString('\n'); err != nil || route == "run" && !strings.Contains(first, `"stored"`) {
				t.Fatalf("%s, %s: it begins with %q, %v", route, how, first, err)
			}
			a.exec(end, viewer.id)
			time.Sleep(1500 * time.Millisecond)
			rest, err := io.ReadAll(reader)
			if got := strings.Count(string(rest), "xxx\""+"]") + strings.Count(string(rest), "xxx\r\n"); got >= rows {
				t.Errorf("%s, %s: all rows arrived", route, how)
			}
			if err == nil && !strings.Contains(string(rest[max(0, len(rest)-300):]), `"error"`) {
				t.Errorf("%s, %s: it looks complete", route, how)
			}
			a.exec("UPDATE plotgres.questions SET folder_id = DEFAULT, archived_at = NULL, archived_by = NULL")
		}
	}
	if got := a.executions(); got != ran {
		t.Errorf("%d queries ran", got-ran)
	}
}

// Only a whole answer replaces what is stored, whatever ends a query early.
func TestAResultThatIsCutShortIsNotStored(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.work()
	connection := a.connection("row_limit", 100_000)
	const lock = 4722
	// Enough rows that some are stored before the last one, which has to wait.
	question := a.question(connection, fmt.Sprintf(`SELECT md5(i::text) || md5((-i)::text), CASE WHEN i = 20000 THEN pg_advisory_xact_lock_shared(%d)::text END
		FROM generate_series(1, 20000) i`, lock))
	owner := a.scheduleOwner(connection, question)
	path := "/api/questions/" + question + "/run"
	a.admin.see(question)
	const state = "SELECT string_agg(id::text || ' ' || coalesce(row_count, -1), ',') FROM plotgres.question_results"
	before := scan[string](t, a.metadata, state)
	if !strings.HasSuffix(before, " 20000") {
		t.Fatalf("stored: %s", before)
	}
	last := func() string {
		return scan[string](t, a.metadata, "SELECT id::text FROM plotgres.executions ORDER BY started_at DESC LIMIT 1")
	}
	cancel := func(*person, func()) {
		a.admin.send("POST", "/api/executions/"+last()+"/cancel", nil).want(http.StatusNoContent)
	}
	for name, test := range map[string]struct {
		scheduled bool
		end       func(p *person, leave func())
	}{
		"access ended":          {false, func(p *person, _ func()) { a.grant(connection, p, access.None) }},
		"signed out":            {false, func(p *person, _ func()) { a.exec("DELETE FROM plotgres.sessions WHERE user_id = $1", p.id) }},
		"cancelled":             {false, cancel},
		"the client left":       {false, func(_ *person, leave func()) { leave() }},
		"job, cancelled":        {true, cancel},
		"job, the access ended": {true, func(_ *person, _ func()) { a.grant(connection, owner, access.None) }},
	} {
		a.execData(fmt.Sprintf("SELECT pg_advisory_lock(%d)", lock))
		person := a.person("Person", server.RoleViewer)
		a.grant(connection, person, access.View)
		a.grant(connection, owner, access.SQL)
		ctx, leave := context.WithCancel(t.Context())
		if test.scheduled {
			a.exec("UPDATE plotgres.schedules SET next_run_at = now() - interval '1 second', due_at = now() - interval '1 second'")
			a.another().work()
		} else {
			response := person.start(ctx, "POST", path, object{})
			go func() { _, _ = io.Copy(io.Discard, response.Body) }()
		}
		a.await("rows that are stored", func() bool { return a.storedResults() == 2 })
		test.end(person, leave)
		a.awaitActive(0)
		a.await("the end", func() bool { return a.storedResults() == 1 })
		a.await("the outcome", func() bool {
			return scan[string](t, a.metadata, "SELECT status FROM plotgres.executions WHERE id = $1", last()) == "canceled"
		})
		a.execData(fmt.Sprintf("SELECT pg_advisory_unlock(%d)", lock))
		leave()
		if after := scan[string](t, a.metadata, state); after != before {
			t.Errorf("%s: %s is stored instead of %s", name, after, before)
		}
	}
	if !slices.Contains(strings.Split(owner.executions(), ","), "canceled") {
		t.Error("no job ran")
	}
}
