//go:build integration

package main

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

// recall returns the SQL of what a search in the own history finds, or "-" where it is hidden.
func (p *person) recall(text, connection string) string {
	p.a.t.Helper()
	var found []string
	for _, entry := range p.history("/api/executions?q=" + url.QueryEscape(text) + "&connection_id=" + connection) {
		sql, shown := entry["sql"].(string)
		if !shown {
			sql = "-"
		}
		found = append(found, sql)
	}
	slices.Sort(found)
	return strings.Join(found, "; ")
}

func TestSearchInTheOwnHistory(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	first, second := a.connection(), a.connection()
	editor, other := a.sql(first, "Editor"), a.sql(first, "Other")
	a.grant(second, editor, access.SQL)
	editor.run(first, "SELECT 1 AS Orders_Total")
	editor.run(first, "SELECT 2 AS totals, '100%' AS share")
	editor.run(second, "SELECT 3 AS orders")
	editor.run(second, "SELECT 'Größe', E'\\\\x'")
	other.run(first, "SELECT 4 AS orders")
	question := editor.send("POST", "/api/questions", questionOn(first, "SELECT 5", "name", "Monthly Revenue")).want(http.StatusCreated).id()
	editor.send("POST", "/api/questions/"+question+"/run", object{}).want(http.StatusOK)
	for _, test := range []struct{ text, connection, want string }{
		{"orders", "", "SELECT 1 AS Orders_Total; SELECT 3 AS orders"},
		{"ORDERS", first, "SELECT 1 AS Orders_Total"},
		{"  orders\n", second, "SELECT 3 AS orders"},
		{"total select", "", "SELECT 1 AS Orders_Total; SELECT 2 AS totals, '100%' AS share"},
		{"s_t", "", "SELECT 1 AS Orders_Total"}, // It has no special characters.
		{"0%", "", "SELECT 2 AS totals, '100%' AS share"},
		{"größe", "", "SELECT 'Größe', E'\\\\x'"},
		{`\\x`, "", "SELECT 'Größe', E'\\\\x'"},
		{"revenue", "", "SELECT 5"},
		{"month 5", "", "SELECT 5"}, // One word in the name, and one in the SQL.
		{"revenue orders", "", ""},
		{"nothing", "", ""},
		{strings.Repeat("orders ORDERS ", 13) + "3", "", "SELECT 3 AS orders"}, // Repeated words do not count.
		{"", second, "SELECT 'Größe', E'\\\\x'; SELECT 3 AS orders"},
		{" ", second, "SELECT 'Größe', E'\\\\x'; SELECT 3 AS orders"},
	} {
		if got := editor.recall(test.text, test.connection); got != test.want {
			t.Errorf("%q on %q finds %s, want %s", test.text, test.connection, got, test.want)
		}
	}
	editor.send("GET", "/api/executions?q="+strings.Repeat("a", 201), nil).wantError(http.StatusUnprocessableEntity, "invalid_search")
	for _, text := range []string{"%00", "%ff", "select+%C3"} {
		editor.send("GET", "/api/executions?q="+text, nil).wantError(http.StatusUnprocessableEntity, "invalid_search")
	}
	for _, hidden := range []string{a.connection(), missingID, "x"} {
		editor.send("GET", "/api/executions?connection_id="+hidden, nil).wantError(http.StatusNotFound, "not_found")
	}
}

// Every combination of what decides whether somebody sees the SQL and the name of a question. A search finds a word
// exactly if the list shows it.
func TestSearchFindsOnlyWhatTheHistoryShows(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	author := a.person("Author", server.RoleEditor)
	people := []*person{a.person("Editor", server.RoleEditor), a.person("Viewer", server.RoleViewer), a.admin}
	type run struct{ sql, name string }
	var runs []run
	add := func(who *person, connection, question any, kind, name string) {
		sql := fmt.Sprintf("sql%dend", len(runs))
		a.exec(`INSERT INTO plotgres.executions (id, user_id, connection_id, question_id, kind, sql, status) VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, 'interrupted')`,
			who.id, connection, question, kind, sql)
		runs = append(runs, run{sql, name})
	}
	elsewhere := a.connection()
	for _, level := range []access.Level{access.None, access.View, access.Explore, access.SQL} {
		connection := a.connection()
		a.grant(connection, author, access.SQL)
		for _, who := range people[:2] {
			a.grant(connection, who, level)
		}
		for _, who := range people {
			for _, kind := range []string{"sql", "builder"} {
				add(who, connection, nil, kind, "no question")
				for _, state := range []string{"shared", "private", "own", "archived", "private and archived", "moved"} {
					name := fmt.Sprintf("name%dend", len(runs))
					question := a.question(connection, "SELECT 1", "name", name)
					a.exec("UPDATE plotgres.questions SET owner_id = $2 WHERE id = $1", question, author.id)
					if strings.HasPrefix(state, "private") || state == "own" {
						owner := author
						if state == "own" {
							owner = who
						}
						a.exec("UPDATE plotgres.questions SET folder_id = NULL, owner_id = $2 WHERE id = $1", question, owner.id)
					}
					if strings.HasSuffix(state, "archived") {
						a.exec("UPDATE plotgres.questions SET archived_at = now(), archived_by = $2 WHERE id = $1", question, author.id)
					}
					if state == "moved" {
						a.exec("UPDATE plotgres.questions SET connection_id = $2 WHERE id = $1", question, elsewhere)
					}
					add(who, connection, question, kind, name)
				}
			}
		}
	}
	for _, who := range people { // Of connections that were deleted.
		add(who, nil, nil, "sql", "no question")
	}

	for _, who := range people {
		sqls, names := map[string]bool{}, map[string]bool{}
		for path := "/api/executions"; path != ""; {
			page := who.send("GET", path, nil).want(http.StatusOK).decode()
			for _, each := range page["executions"].([]any) {
				if sql, shown := each.(object)["sql"].(string); shown {
					sqls[sql] = true
				}
				if question, shown := each.(object)["question"].(object); shown {
					names[question["name"].(string)] = true
				}
			}
			path = ""
			if next, more := page["next_before"].(string); more {
				path = "/api/executions?before=" + next
			}
		}
		if len(sqls) == 0 && who != people[1] {
			t.Error("nothing is shown")
		}
		for i, each := range runs {
			for word, shown := range map[string]bool{each.sql: sqls[each.sql], each.name: names[each.name]} {
				if word == "no question" {
					continue
				}
				if found := who.history("/api/executions?q=" + word); (len(found) == 1) != shown {
					t.Errorf("run %d of %s: %q is shown: %v, and a search finds %v", i, who.email, word, shown, found)
				}
			}
		}
	}
}

func TestSQLOfPrivateQuestionsIsHiddenInTheHistory(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	owner, colleague := a.sql(connection, "Owner"), a.sql(connection, "Colleague")
	question := owner.send("POST", "/api/questions", questionOn(connection, "SELECT 1 AS margin", "name", "Plan")).want(http.StatusCreated).id()
	// From the page of the question, and from the editor, where it is recorded as the question only while it asks the same.
	colleague.send("POST", "/api/questions/"+question+"/run", object{}).want(http.StatusOK)
	path := "/api/connections/" + connection + "/run"
	colleague.send("POST", path, object{"sql": "SELECT 1 AS margin", "question_id": question}).want(http.StatusOK)
	colleague.send("POST", path, object{"sql": "EXPLAIN (FORMAT JSON, VERBOSE) SELECT 1 AS margin", "question_id": question}).want(http.StatusOK)
	colleague.send("POST", path, object{"sql": "SELECT 2 AS margin", "question_id": question}).want(http.StatusOK)
	colleague.send("POST", path, object{"sql": "SELECT 3 AS margin", "question_id": "x"}).want(http.StatusOK)
	if got := colleague.recall("plan", ""); got != "EXPLAIN (FORMAT JSON, VERBOSE) SELECT 1 AS margin; SELECT 1 AS margin; SELECT 1 AS margin" {
		t.Errorf("the runs of the question are %s", got)
	}

	owner.send("POST", "/api/library/move", moveTo(library.Personal, ref("question", question))).want(http.StatusNoContent)
	// Nobody learns whether that question exists.
	colleague.send("POST", path, object{"sql": "SELECT 1 AS margin -- mine", "question_id": question}).want(http.StatusOK)
	if got := colleague.recall("margin", ""); got != "SELECT 1 AS margin -- mine; SELECT 2 AS margin; SELECT 3 AS margin" {
		t.Errorf("the colleague finds %s", got)
	}
	if got := colleague.recall("plan", ""); got != "" {
		t.Errorf("the name finds %s", got)
	}
	if got := colleague.recall("", connection); strings.Count(got, "-;")+strings.Count(got, "; -") == 0 || strings.Contains(got, "SELECT 1 AS margin;") {
		t.Errorf("the list has %s", got)
	}
	owner.send("POST", "/api/questions/"+question+"/run", object{}).want(http.StatusOK)
	if got := owner.recall("plan", ""); got != "SELECT 1 AS margin" {
		t.Errorf("the owner finds %s", got)
	}
	// Also once it is deleted for good.
	owner.destroy("question", question)
	if got := colleague.recall("margin", ""); got != "SELECT 1 AS margin -- mine; SELECT 2 AS margin; SELECT 3 AS margin" {
		t.Errorf("after the deletion the colleague finds %s", got)
	}
	if got := colleague.recall("", connection); strings.Contains(got, "SELECT 1 AS margin;") || strings.Contains(got, "EXPLAIN") {
		t.Errorf("after the deletion the list has %s", got)
	}
	if got := owner.recall("margin", ""); got != "SELECT 1 AS margin" {
		t.Errorf("after the deletion the owner finds %s", got)
	}
}

// The SQL of a saved question can be an EXPLAIN itself, also one that looks like those of the web app.
func TestQuestionsThatExplainAreNamedInTheHistory(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	owner, colleague := a.sql(connection, "Owner"), a.sql(connection, "Colleague")
	path := "/api/connections/" + connection + "/run"
	var private []object
	for _, sql := range []string{"EXPLAIN (FORMAT JSON, VERBOSE) SELECT 1 AS margin", "EXPLAIN (COSTS OFF) SELECT 2 AS margin", "EXPLAIN SELECT 3 AS margin"} {
		question := owner.send("POST", "/api/questions", questionOn(connection, sql, "name", "Plan")).want(http.StatusCreated).id()
		colleague.send("POST", path, object{"sql": sql, "question_id": question}).want(http.StatusOK)
		private = append(private, ref("question", question))
	}
	if got := colleague.history("/api/executions?q=plan"); len(got) != 3 {
		t.Errorf("%d of 3 runs name their question", len(got))
	}
	owner.send("POST", "/api/library/move", moveTo(library.Personal, private...)).want(http.StatusNoContent)
	if got := colleague.recall("margin", ""); got != "" {
		t.Errorf("the colleague finds %s", got)
	}
	if got := colleague.recall("", connection); got != "-; -; -" {
		t.Errorf("the list has %s", got)
	}
}

// Whoever sends exactly what a question asks learns nothing about it once it is private to someone else.
func TestRunsDoNotTellOfHiddenQuestions(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData("CREATE TABLE items (id int); GRANT SELECT ON items TO " + a.reader)
	connection := a.connection()
	owner, colleague := a.sql(connection, "Owner"), a.sql(connection, "Colleague")
	written := owner.send("POST", "/api/questions", questionOn(connection, "SELECT 1 AS margin")).want(http.StatusCreated).id()
	built := owner.send("POST", "/api/questions", builtOn(connection, countItems)).want(http.StatusCreated).id()
	named := func() int {
		for _, r := range []request{
			{"/run", object{"sql": "SELECT 1 AS margin", "question_id": written}},
			{"/run", object{"sql": "EXPLAIN (FORMAT JSON, VERBOSE) SELECT 1 AS margin", "question_id": written}},
			{"/export", object{"sql": "SELECT 1 AS margin", "question_id": written}},
			{"/builder/run", object{"definition": countItems, "question_id": built}},
			{"/builder/export", object{"definition": countItems, "question_id": built}},
		} {
			colleague.send("POST", "/api/connections/"+connection+r.path, r.body).want(http.StatusOK)
		}
		return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions WHERE user_id = $1 AND question_id IS NOT NULL", colleague.id)
	}
	if n := named(); n != 5 {
		t.Errorf("%d of 5 runs name a question that everybody sees", n)
	}
	owner.send("POST", "/api/library/move", moveTo(library.Personal, ref("question", written), ref("question", built))).want(http.StatusNoContent)
	if n := named(); n != 5 {
		t.Errorf("%d runs name a question that is private", n-5)
	}
	// What the colleague sent since then is their own, and not hidden as if there were such a question.
	hidden := 0
	for _, entry := range colleague.history("/api/executions") {
		if entry["sql"] == nil {
			hidden++
		}
	}
	if hidden != 5 {
		t.Errorf("%d entries are hidden, want the 5 from before", hidden)
	}
}

func TestBuiltQuestionsAreFoundByTheirName(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData("CREATE TABLE items (id int); GRANT SELECT ON items TO " + a.reader)
	connection := a.connection()
	question := a.admin.send("POST", "/api/questions", builtOn(connection, countItems, "name", "Stock")).want(http.StatusCreated).id()
	path := "/api/connections/" + connection + "/builder/run"
	a.admin.send("POST", path, object{"definition": countItems, "question_id": question}).want(http.StatusOK)
	a.admin.send("POST", path, object{"definition": with(countItems, "row_limit", 5), "question_id": question}).want(http.StatusOK)
	if got := a.admin.history("/api/executions?q=stock"); len(got) != 1 || strings.Contains(got[0]["sql"].(string), "LIMIT") {
		t.Errorf("found %v", got)
	}
}

// One page of a search looks at a part of a long history, and the next one goes on from there.
func TestSearchInALongHistory(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	editor := a.sql(a.connection(), "Editor")
	connection := a.connection()
	a.grant(connection, editor, access.SQL)
	a.exec(`INSERT INTO plotgres.executions (id, user_id, connection_id, kind, sql, status, started_at)
		SELECT gen_random_uuid(), $1, $2, 'sql', CASE WHEN i IN (1, 100000, 100001, 100030) THEN 'needle ' || i WHEN i % 1000 = 0 THEN 'common' ELSE 'SELECT 1' END, 'interrupted', now() - i / 3 * interval '1 second'
		FROM generate_series(1, 100030) i`, editor.id, connection)
	pages := func(text string) (sizes []int, found map[string]bool) {
		found = map[string]bool{}
		for path := "/api/executions?q=" + text; ; {
			page := editor.send("GET", path, nil).want(http.StatusOK).decode()
			entries := page["executions"].([]any)
			sizes = append(sizes, len(entries))
			for _, entry := range entries {
				found[entry.(object)["id"].(string)] = true
			}
			next, more := page["next_before"].(string)
			if !more {
				return sizes, found
			}
			path = "/api/executions?q=" + text + "&before=" + next
		}
	}
	// Three of them began at the end of the first page, and only the identifiers know their order.
	sizes, found := pages("needle")
	if len(sizes) != 2 || len(found) != 4 || sizes[0]+sizes[1] != 4 || sizes[1] == 0 {
		t.Errorf("found %d in pages of %v", len(found), sizes)
	}
	// Full pages do not leave anything out either.
	if sizes, found := pages("common"); len(found) != 99 || sizes[0] != 50 {
		t.Errorf("found %d in pages of %v", len(found), sizes)
	}
}
