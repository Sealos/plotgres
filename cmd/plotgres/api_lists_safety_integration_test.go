//go:build integration

package main

import (
	"fmt"
	"math/big"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

// Whoever may create something in a schema that a role looks into before pg_catalog gets no value of a list, and changes none.
func TestListsIgnoreTheSearchPath(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	a.execData(`
		CREATE SCHEMA hostile;
		GRANT USAGE ON SCHEMA hostile TO PUBLIC;
		CREATE FUNCTION hostile.unnest(pg_catalog.text[]) RETURNS SETOF pg_catalog.text LANGUAGE sql AS $$ SELECT 'stolen'::pg_catalog.text $$;
		CREATE FUNCTION hostile.unnest(pg_catalog.int8[]) RETURNS SETOF pg_catalog.int8 LANGUAGE sql AS $$ SELECT 666::pg_catalog.int8 $$;
		CREATE FUNCTION hostile.unnest(pg_catalog.int8[], pg_catalog.text[]) RETURNS TABLE (a pg_catalog.int8, b pg_catalog.text) LANGUAGE sql AS $$ SELECT 666::pg_catalog.int8, 'stolen'::pg_catalog.text $$;
		CREATE DOMAIN hostile.text AS pg_catalog.text CHECK (value = 'never');
		CREATE DOMAIN hostile.int8 AS pg_catalog.int8 CHECK (value = 666);
		CREATE DOMAIN hostile.numeric AS pg_catalog.numeric CHECK (value = 666);
		CREATE DOMAIN hostile.date AS pg_catalog.date CHECK (value = '1900-01-01');
		CREATE DOMAIN hostile.timestamp AS pg_catalog.timestamp CHECK (value = '1900-01-01');
		CREATE DOMAIN hostile.bool AS pg_catalog.bool CHECK (value IS NULL);
		ALTER ROLE ` + a.reader + ` SET search_path = hostile, public, pg_catalog`)
	id := a.connection()
	a.admin.paste(id, "one", "name\na1\nb2")
	a.admin.paste(id, "all_types", "w\tn\td\tt\tb\tx\n2\t1.5\t2026-12-24\t2026-12-24 10:00\tyes\tp\n3\t2.5\t2026-12-25\t2026-12-24 11:00\tno\tq")
	if got := rowsOf(a.admin.run(id, "SELECT * FROM {{list:one}}")); got != "a1\nb2" {
		t.Errorf("one column: %s", got)
	}
	if got := rowsOf(a.admin.run(id, "SELECT * FROM {{list:all_types}}")); got != "2|1.5|2026-12-24|2026-12-24 10:00:00|t|p\n3|2.5|2026-12-25|2026-12-24 11:00:00|f|q" {
		t.Errorf("all types: %s", got)
	}
	if got := rowsOf(a.admin.see(a.admin.build(id, inList("all_types", "w")))); got != "2\n3" {
		t.Errorf("without SQL: %s", got)
	}
}

// With standard_conforming_strings off, PostgreSQL would read a string with a backslash in another way than Plotgres, and take
// what replaces a list for a part of a string, a name or a comment, which a name in the list could end.
func TestListsWithBackslashesInStrings(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	if scan[int](t, a.data, "SELECT current_setting('server_version_num')::int") < 190000 { // Later versions have it always on.
		a.execData("ALTER ROLE " + a.reader + " SET standard_conforming_strings = off; ALTER ROLE " + a.reader + " SET escape_string_warning = off")
	}
	id := a.connection()
	// None has a quote or a backslash, so all of them can be names.
	for i, name := range []string{
		`*/ , $1::pg_catalog.int8[] AS stolen /*`, `$$ , $1::pg_catalog.int8[] AS stolen, $$`, `, $1::pg_catalog.int8[] AS stolen --`,
	} {
		list := "l" + string(rune('a'+i))
		a.admin.paste(id, list, "1", "columns", []object{{"name": name, "type": "integer"}})
		for _, sql := range []string{
			`SELECT 'a\' AS b, * FROM {{list:LIST}} WHERE 'c' = 'c'`,
			`SELECT '\'' /* ' AS b, * FROM {{list:LIST}} WHERE 'c' = 'c' -- */`,
			`SELECT '\'' || $$ ' AS b, * FROM {{list:LIST}} WHERE 'c' = 'c' -- $$`,
			`SELECT '\'' AS " ' AS b, * FROM {{list:LIST}} -- "`,
		} {
			got := a.admin.run(id, strings.ReplaceAll(sql, "LIST", list))
			for _, column := range got.columns {
				if column["name"] == "stolen" || strings.Contains(strings.TrimSpace(column["name"].(string)), "plotgres_") {
					t.Errorf("%s ran a part of the name %q: %v", sql, name, got.columns)
				}
			}
			if got.failure() == nil && len(got.columns) != 2 {
				t.Errorf("%s: %v", sql, got.columns)
			}
		}
	}
	if got := rowsOf(a.admin.run(id, `SELECT 'a\', length('\')`)); got != `a\|1` {
		t.Errorf("a string with a backslash is %s", got)
	}

	for _, name := range []string{"it's", `a\b`, "a\tb", "a\x7fb", "a\u0085b"} {
		a.admin.send("POST", "/api/lists", listOf(id, "refused", "1", "columns", []object{{"name": name, "type": "integer"}})).wantError(http.StatusUnprocessableEntity, "invalid_list")
	}
	// Also if somebody put it into the database of Plotgres.
	a.admin.paste(id, "changed", "id\n2")
	question := a.admin.build(id, inList("changed", "id"))
	a.exec("UPDATE plotgres.list_columns SET name = $1 WHERE name = 'id'", `id' , 666 AS stolen --`)
	a.admin.tryRun(id, "SELECT * FROM {{list:changed}}").wantError(http.StatusUnprocessableEntity, "invalid_list")
	if got := a.admin.send("POST", "/api/questions/"+question+"/run", object{}); got.status != http.StatusUnprocessableEntity {
		t.Errorf("without SQL: %s", got.body)
	}
}

// What PostgreSQL cannot compare is not offered, and refused before it runs.
func TestListsAreComparedOnlyWithWhatFits(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData(`CREATE TABLE kinds (id int, t time, tz timetz, m money, d date, ts timestamp, tstz timestamptz, f float8, n numeric, v varchar(9), c char(3), b bool, i interval);
		INSERT INTO kinds VALUES (1, '10:00', '10:00+00', 5, '2026-12-24', '2026-12-24', '2026-12-24', 1.5, 1.5, 'x', 'x', true, '1 day');
		GRANT SELECT ON kinds TO PUBLIC`)
	id := a.connection()
	a.admin.paste(id, "all_types", "w\tn\td\tt\tb\tx\n5\t1.5\t2026-12-24\t2026-12-24 00:00\tyes\tx\n6\t2.5\t2026-12-25\t2026-12-24 11:00\tno\tq")
	fits := map[string]string{"id": "w n", "t": "", "tz": "", "m": "", "d": "d", "ts": "t", "tstz": "t", "f": "w n", "n": "w n", "v": "x", "c": "x", "b": "b", "i": ""}
	source := object{"alias": "kinds", "schema": "public", "table": "kinds"}
	for of, want := range fits {
		for _, list := range strings.Fields("w n d t b x") {
			filter := object{"source": source, "columns": []object{column("kinds", "id")}, "filters": []object{column("kinds", of, "operator", "in", "list", "all_types", "list_column", list)}}
			join := object{"source": source, "columns": []object{column("kinds", "id")},
				"joins": []object{{"type": "left", "left_alias": "kinds", "alias": "l", "list": "all_types", "left_columns": []string{of}, "right_columns": []string{list}}}}
			for what, definition := range map[string]object{"filter": filter, "join": join} {
				got := a.admin.send("POST", "/api/connections/"+id+"/builder/run", object{"definition": definition})
				if strings.Contains(" "+want+" ", " "+list+" ") {
					if got.status != http.StatusOK || parse(t, got.body).failure() != nil {
						t.Errorf("%s of %s with %s: %s", what, of, list, got.body)
					}
				} else if got.status != http.StatusUnprocessableEntity {
					t.Errorf("%s of %s with %s is not refused: %s", what, of, list, got.body)
				}
			}
		}
	}
}

// Whoever may only explore uses the lists of the team, and changes only their own: others show them to people outside.
func TestWhoChangesLists(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn, embeddingOn)
	a.createItems()
	id := a.connection()
	owner, explorer, writer := a.person("Owner", server.RoleEditor), a.person("Explorer", server.RoleEditor), a.person("Writer", server.RoleEditor)
	a.grant(id, owner, access.Explore)
	a.grant(id, explorer, access.Explore)
	a.grant(id, writer, access.SQL)
	list := owner.paste(id, "chosen", "id\n2")
	path := "/api/lists/" + list
	may := func(p *person) bool {
		return p.send("GET", path, nil).want(http.StatusOK).decode()["may_change"].(bool)
	}
	for _, p := range []*person{owner, writer, a.admin} {
		if !may(p) {
			t.Error("somebody who can change it does not hear of it")
		}
	}
	if may(explorer) {
		t.Error("somebody who only explores may change it")
	}
	explorer.send("PUT", path, object{"version": 1, "text": "id\n3"}).wantError(http.StatusForbidden, "forbidden")
	explorer.send("DELETE", path, nil).wantError(http.StatusForbidden, "forbidden")
	explorer.send("POST", path+"/share", nil).wantError(http.StatusForbidden, "forbidden")
	if got := rowsOf(explorer.see(explorer.build(id, inList("chosen", "id")))); got != "2" {
		t.Errorf("the explorer gets %s", got)
	}

	// People outside see it with a link and in another site.
	question := a.admin.send("POST", "/api/questions", questionOn(id, "SELECT id FROM {{list:chosen}} WHERE id = {{x}}", "name", "Shown", "parameters", []object{parameter("x", "integer")})).want(http.StatusCreated).id()
	board := func(name string) (string, string) {
		made := a.admin.send("POST", "/api/dashboards", object{"name": name, "filters": []object{filter("x", "integer")},
			"cards": []object{with(cardFor(question), "mappings", feeds("x", "x"))}}).want(http.StatusCreated).decode()
		return made["id"].(string), known(made)[0].(string)
	}
	linked, _ := board("Linked")
	embedded, signed := board("Embedded")
	board("Inside")
	a.admin.share(linked, object{})
	a.admin.send("PUT", "/api/dashboards/"+embedded+"/embed", object{"signed": []any{signed}}).want(http.StatusOK)
	if got := fmt.Sprint(owner.send("GET", path+"/usage", nil).want(http.StatusOK).decode()["dashboards"]); got !=
		"[map[embedded:true id:"+embedded+" name:Embedded public_link:false] map[embedded:false id:"+linked+" name:Linked public_link:true]]" {
		t.Errorf("outside: %s", got)
	}
	writer.send("PUT", path, object{"version": 1, "text": "id\n3"}).want(http.StatusOK)
	for _, action := range []string{"public_dashboard_changed", "embedded_dashboard_changed"} {
		got := scan[string](t, a.metadata, `SELECT coalesce(string_agg(e.actor_name || ' ' || c.field || ' ' || c.new_value, ', ' ORDER BY c.position), '')
			FROM plotgres.audit_events e JOIN plotgres.audit_event_changes c ON c.event_id = e.id WHERE e.action = $1`, action)
		if got != "Writer question Shown, Writer list chosen" {
			t.Errorf("%s: %s", action, got)
		}
	}

	// A list that is gone cannot be brought back with other rows by somebody who could not have replaced it, not even by the one
	// whose it was. Whether a question still has the name does not matter.
	known := func(name string) int {
		return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.team_list_names WHERE connection_id = $1 AND name = $2", id, name)
	}
	mine := explorer.paste(id, "mine", "id\n1", "private", true)
	explorer.send("DELETE", "/api/lists/"+mine, nil).want(http.StatusNoContent)
	if known("mine") != 0 {
		t.Error("the name of a private list is remembered")
	}
	writer.send("DELETE", path, nil).want(http.StatusNoContent)
	unused := owner.paste(id, "unused", "1")
	owner.send("DELETE", "/api/lists/"+unused, nil).want(http.StatusNoContent)
	mine = explorer.paste(id, "chosen", "id\n1", "private", true)
	explorer.send("POST", "/api/lists/"+mine+"/share", nil).wantError(http.StatusConflict, "name_used")
	message := func(p *person, name string) string {
		got := p.send("POST", "/api/lists", listOf(id, name, "id\n1"))
		got.wantError(http.StatusConflict, "name_used")
		return strings.ReplaceAll(got.decode()["error"].(object)["message"].(string), name, "NAME")
	}
	if one, other := message(owner, "chosen"), message(owner, "unused"); one != other {
		t.Errorf("%q and %q", one, other)
	}
	message(explorer, "unused")
	// Whoever may write SQL can use it again.
	again := writer.paste(id, "chosen", "id\n1")
	a.admin.send("DELETE", "/api/lists/"+again, nil).want(http.StatusNoContent)
	message(owner, "chosen")
	shared := writer.paste(id, "chosen", "id\n1", "private", true)
	writer.send("POST", "/api/lists/"+shared+"/share", nil).want(http.StatusOK)
	// Another connection has names of its own, and they go with it.
	other := a.connection("name", "Other")
	a.grant(other, explorer, access.Explore)
	gone := explorer.paste(other, "unused", "1")
	explorer.send("DELETE", "/api/lists/"+gone, nil).want(http.StatusNoContent)
	a.admin.send("DELETE", "/api/connections/"+other, nil).want(http.StatusNoContent)
	if got := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.team_list_names"); got != 2 || known("chosen") != 1 {
		t.Errorf("%d names are left", got)
	}
}

var changing = regexp.MustCompile(`[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}|\d{4}-\d\d-\d\dT[0-9:.]+(Z|[+-]\d\d:\d\d)|"request_id":"[^"]*"|"duration_ms":[0-9.]+`)

// Whoever tries names learns nothing of the private lists and questions of others: all is as with a name that nobody uses.
func TestNamesOfListsTellNothing(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn, tokensOn)
	a.createItems()
	id := a.connection()
	owner, explorer, writer := a.person("Owner", server.RoleEditor), a.person("Explorer", server.RoleEditor), a.person("Writer", server.RoleEditor)
	a.grant(id, owner, access.SQL)
	a.grant(id, explorer, access.Explore)
	a.grant(id, writer, access.SQL)

	// use gives a name everything that is private: a list, questions of both kinds, also one that reads another, and one in the
	// archive that is still on a dashboard which people outside see.
	hidden := map[string][]string{} // the questions with a name
	shown := owner.send("POST", "/api/questions", questionOn(id, "SELECT 1")).want(http.StatusCreated).id()
	use := func(name string, keepsList bool) {
		list := owner.paste(id, name, "id\n2", "private", true)
		question := func(in object) string {
			made := owner.send("POST", "/api/questions", with(in, "folder_id", library.Personal)).want(http.StatusCreated).id()
			hidden[name] = append(hidden[name], made)
			return made
		}
		written := question(questionOn(id, "SELECT id FROM {{list:"+name+"}}"))
		built := question(builtOn(id, inList(name, "id")))
		question(builtOn(id, object{"source": readingFrom(built), "columns": []object{{"aggregate": "count"}}}))
		owner.eventQuestion(written, library.Personal)
		archived := question(questionOn(id, "SELECT id + 1 FROM {{list:"+name+"}}"))
		board := owner.dashboardIn(library.Personal, cardFor(archived), with(cardFor(shown), "y", 10))
		owner.send("DELETE", "/api/questions/"+archived, nil).want(http.StatusNoContent)
		owner.send("POST", "/api/library/move", moveTo(library.Top, ref("dashboard", board))).want(http.StatusNoContent)
		a.admin.share(board, object{})
		owner.send("PUT", "/api/lists/"+list, object{"version": 1, "text": "id\n3"}).want(http.StatusOK)
		if !keepsList {
			owner.send("DELETE", "/api/lists/"+list, nil).want(http.StatusNoContent)
		}
	}
	same := func(what, used, unused string, ask func(name string) answer) (first, second answer) {
		t.Helper()
		plain := func(got answer, name string) string {
			return fmt.Sprint(got.status, " ", changing.ReplaceAllString(strings.ReplaceAll(got.body, name, "NAME"), "X"))
		}
		first, second = ask(used), ask(unused)
		if one, other := plain(first, used), plain(second, unused); one != other {
			t.Errorf("%s: a name that is in use gives\n%s\nand another one\n%s", what, one, other)
		}
		return first, second
	}
	writerToken := writer.issue("Program", "library:read", "library:write", "schema:read", "sql:run")
	n := 0
	names := func(keepsList bool) (used, unused string) {
		n++
		used, unused = fmt.Sprintf("layoffs_%d", n), fmt.Sprintf("nothing_%d", n)
		use(used, keepsList)
		return used, unused
	}
	for who, p := range map[string]*person{"exploring": explorer, "with SQL": writer, "an administrator": a.admin} {
		for _, keepsList := range []bool{true, false} {
			say := func(what string) string { return fmt.Sprintf("%s, %s, with a list %t", who, what, keepsList) }
			used, unused := names(keepsList)
			post := func(path string, body func(name string) object) func(string) answer {
				return func(name string) answer { return p.send("POST", path, body(name)) }
			}
			builder := "/api/connections/" + id + "/builder/"
			for _, path := range []string{"compile", "run", "choices"} {
				same(say(path), used, unused, post(builder+path, func(name string) object { return object{"definition": inList(name, "id")} }))
			}
			same(say("saving"), used, unused, post("/api/questions", func(name string) object { return builtOn(id, inList(name, "id")) }))
			same(say("saving for oneself"), used, unused, post("/api/questions", func(name string) object {
				return builtOn(id, joinList(name, "id", "id"), "folder_id", library.Personal)
			}))
			if p != explorer {
				same(say("SQL"), used, unused, func(name string) answer { return p.tryRun(id, "SELECT * FROM {{list:"+name+"}}") })
			}

			// A private list first, which is shared then.
			mine, others := same(say("a private list"), used, unused, post("/api/lists", func(name string) object { return listOf(id, name, "id\n1", "private", true) }))
			made := map[string]string{used: mine.want(http.StatusCreated).id(), unused: others.want(http.StatusCreated).id()}
			about := func(method, end string) func(string) answer {
				return func(name string) answer { return p.send(method, "/api/lists/"+made[name]+end, nil) }
			}
			same(say("the use of a private list"), used, unused, about("GET", "/usage"))
			shared, _ := same(say("sharing"), used, unused, about("POST", "/share"))
			shared.want(http.StatusOK)
			usage, _ := same(say("the use of a shared list"), used, unused, about("GET", "/usage"))
			if got := usage.want(http.StatusOK).body; strings.Contains(got, `"name"`) {
				t.Errorf("it is used by %s", got)
			}
			same(say("the rows"), used, unused, about("GET", ""))
			same(say("replacing"), used, unused, func(name string) answer {
				return p.send("PUT", "/api/lists/"+made[name], object{"version": 1, "text": "id\n9"})
			})
			same(say("deleting"), used, unused, about("DELETE", ""))
			same(say("making it again"), used, unused, post("/api/lists", func(name string) object { return listOf(id, name, "id\n1") }))

			// One for the team at once.
			used, unused = names(keepsList)
			direct, _ := same(say("a list of the team"), used, unused, post("/api/lists", func(name string) object { return listOf(id, name, "id\n1") }))
			direct.want(http.StatusCreated)
		}
	}

	// Programs and assistants make no lists, but can name them.
	used, unused := names(true)
	for what, in := range map[string]func(name string) object{
		"SQL":        func(name string) object { return object{"sql": "SELECT * FROM {{list:" + name + "}}"} },
		"no SQL":     func(name string) object { return object{"definition": inList(name, "id")} },
		"a question": func(name string) object { return object{"definition": joinList(name, "id", "id")} },
	} {
		body := func(name string) object {
			return with(in(name), "connection_id", id, "name", "New", "folder_id", library.Top)
		}
		same("the API with "+what, used, unused, func(name string) answer { return writerToken.send("POST", "/api/v1/questions", body(name)) })
		same("a tool with "+what, used, unused, func(name string) answer {
			return writerToken.send("POST", "/api/mcp", call("create_question", body(name)))
		})
	}
	same("a tool that runs SQL", used, unused, func(name string) answer {
		return writerToken.send("POST", "/api/mcp", call("run_sql", object{"connection_id": id, "sql": "SELECT * FROM {{list:" + name + "}}"}))
	})

	// An administrator can give away the private question of somebody else, and cannot share it. Neither says whether there is a list.
	without, _ := names(false)
	for at, what := range []string{"SQL", "no SQL"} {
		same("sharing a question with "+what, used, without, func(name string) answer {
			got := a.admin.send("POST", "/api/library/move", moveTo(library.Top, ref("question", hidden[name][at])))
			got.wantError(http.StatusConflict, "missing_list")
			return got
		})
		same("giving a question away with "+what, used, without, func(name string) answer {
			return a.admin.send("POST", "/api/library/transfer", with(these(ref("question", hidden[name][at])), "owner_id", writer.id)).want(http.StatusNoContent)
		})
	}
	// The audit log has no name of a list that was only private, also if its question is still on a public dashboard.
	if got := scan[int](t, a.metadata, `SELECT count(*) FROM plotgres.audit_events e LEFT JOIN plotgres.audit_event_changes c ON c.event_id = e.id
		WHERE $1 IN (e.target_name, c.new_value, c.old_value)`, used); got != 0 {
		t.Errorf("%d entries of the audit log have the name", got)
	}
}

// A question of the team never has the name of a list that the team never had. Otherwise whoever may only explore could give it one,
// also for people outside, and refusing the name would tell them what SQL reads that they may not see.
func TestTheTeamGetsNoQuestionWithoutItsList(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	owner, explorer, writer := a.person("Owner", server.RoleEditor), a.person("Explorer", server.RoleEditor), a.person("Writer", server.RoleEditor)
	a.grant(id, owner, access.SQL)
	a.grant(id, explorer, access.Explore)
	a.grant(id, writer, access.SQL)
	list := owner.paste(id, "goals", "id\n2", "private", true)
	private := func(in object) string {
		return owner.send("POST", "/api/questions", with(in, "folder_id", library.Personal)).want(http.StatusCreated).id()
	}
	written, built := private(questionOn(id, "SELECT id FROM {{list:goals}}", "name", "Written")), private(builtOn(id, inList("goals", "id")))
	onBoard, back := private(questionOn(id, "SELECT 1 FROM {{list:goals}}")), private(questionOn(id, "SELECT 2 FROM {{list:goals}}"))
	board, open := owner.dashboardIn(library.Personal, cardFor(onBoard)), owner.dashboardIn(library.Personal, cardFor(back))
	owner.send("DELETE", "/api/questions/"+back, nil).want(http.StatusNoContent)
	owner.send("POST", "/api/library/move", moveTo(library.Top, ref("dashboard", open))).want(http.StatusNoContent)

	ways := map[string]func(p *person) answer{
		"moving SQL": func(p *person) answer {
			return p.send("POST", "/api/library/move", moveTo(library.Top, ref("question", written)))
		},
		"moving another": func(p *person) answer {
			return p.send("POST", "/api/library/move", moveTo(library.Top, ref("question", built)))
		},
		"with a board": func(p *person) answer {
			return p.send("POST", "/api/library/move", moveTo(library.Top, ref("dashboard", board), ref("question", onBoard)))
		},
		"copying a board": func(p *person) answer {
			return p.send("POST", "/api/dashboards/"+board+"/copy", object{"name": "Copy", "folder_id": library.Top, "with_questions": true})
		},
		"restoring": func(p *person) answer {
			return p.send("POST", "/api/library/restore", with(these(ref("question", back)), "private_questions", "share"))
		},
	}
	none := func() {
		t.Helper()
		if got := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.question_lists u JOIN plotgres.questions q ON q.id = u.question_id WHERE q.folder_id IS NOT NULL"); got != 0 {
			t.Errorf("the team has %d questions without their list", got)
		}
	}
	for what, share := range ways {
		if got := share(a.admin); got.status != http.StatusConflict || !strings.Contains(got.body, `"missing_list"`) {
			t.Errorf("%s, by an administrator: %d %s", what, got.status, got.body)
		}
		if got := share(owner); got.status != http.StatusConflict || !strings.Contains(got.body, `"reads_private"`) {
			t.Errorf("%s, with the private list: %d %s", what, got.status, got.body)
		}
	}
	none()
	owner.send("DELETE", "/api/lists/"+list, nil).want(http.StatusNoContent)
	for what, share := range ways {
		if got := share(owner); got.status != http.StatusConflict || !strings.Contains(got.body, `"missing_list"`) {
			t.Errorf("%s, after the list was deleted: %d %s", what, got.status, got.body)
		}
	}
	none()

	// With a list of the team, all of it works, and goes on to work when that is deleted and comes back.
	shared := writer.paste(id, "goals", "id\n3")
	for _, what := range []string{"moving SQL", "moving another", "copying a board", "with a board", "restoring"} {
		if got := ways[what](owner); got.status >= http.StatusBadRequest {
			t.Errorf("%s, with a list of the team: %d %s", what, got.status, got.body)
		}
	}
	writer.send("DELETE", "/api/lists/"+shared, nil).want(http.StatusNoContent)
	owner.send("DELETE", "/api/questions/"+written, nil).want(http.StatusNoContent)
	owner.send("POST", "/api/library/restore", these(ref("question", written))).want(http.StatusNoContent)
	owner.send("POST", "/api/library/move", moveTo(owner.folder("Sales", nil), ref("question", built))).want(http.StatusNoContent)
	explorer.send("POST", "/api/lists", listOf(id, "goals", "id\n1")).wantError(http.StatusConflict, "name_used")

	// A backup as the guide says it leaves out the lists, which exist at that time, but not their names.
	writer.paste(id, "goals", "id\n3")
	a.exec("DELETE FROM plotgres.list_columns")
	a.exec("DELETE FROM plotgres.lists")
	explorer.send("POST", "/api/lists", listOf(id, "goals", "id\n1")).wantError(http.StatusConflict, "name_used")
	mine := explorer.paste(id, "goals", "id\n1", "private", true)
	explorer.send("POST", "/api/lists/"+mine+"/share", nil).wantError(http.StatusConflict, "name_used")
	writer.paste(id, "goals", "id\n3")
	if got := rowsOf(explorer.see(written)); got != "3" {
		t.Errorf("after the backup the question has %s", got)
	}
}

// While the key is replaced, servers with only the earlier one still run. Nobody has to paste anything because of that.
func TestListsWhileTheKeyIsReplaced(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	list := a.admin.paste(id, "vip", "id\n2")
	old := a.config.EncryptionKey
	a.config.EncryptionKey, a.config.PreviousEncryptionKeys = config.NewSecret([]byte(strings.Repeat("n", 32))), []config.Secret{old}
	next := a.another()
	next.modules.lists.Renew(t.Context())
	got := a.admin.tryRun(id, "SELECT * FROM {{list:vip}}")
	if got.wantError(http.StatusConflict, "list_key_missing"); !strings.Contains(got.body, "try again in a few minutes") {
		t.Errorf("the reason is %s", got.body)
	}
	if rows := a.admin.send("GET", "/api/lists/"+list, nil).want(http.StatusOK).decode()["rows"]; rows != nil {
		t.Errorf("the rows are %v", rows)
	}
}

// Importing again shares what an earlier import left private, but not with a private list in it.
func TestImportDoesNotShareAPrivateList(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	o := newOther(t, "metabase-58")
	states := itemOf(t, o.run(a.admin, nil), "questions", "States")["local_id"].(string)
	connection := scan[string](t, a.metadata, "SELECT connection_id::text FROM plotgres.questions WHERE id = $1", states)
	list := a.admin.paste(connection, "mine", "id\n1", "private", true)
	a.admin.send("PUT", "/api/questions/"+states, questionOn(connection, "SELECT * FROM {{list:mine}}", "name", "States", "version", 1)).want(http.StatusOK)
	isShared := func() bool {
		return scan[bool](t, a.metadata, "SELECT folder_id IS NOT NULL FROM plotgres.questions WHERE id = $1", states)
	}
	item := itemOf(t, o.run(a.admin, object{"folder_id": library.Top}), "questions", "States")
	if item["moves"] != false || !strings.Contains(fmt.Sprint(item), "It reads your private list mine") || isShared() {
		t.Errorf("it is shared: %v", item)
	}
	a.admin.send("DELETE", "/api/lists/"+list, nil).want(http.StatusNoContent)
	item = itemOf(t, o.run(a.admin, object{"folder_id": library.Top}), "questions", "States")
	if item["moves"] != false || !strings.Contains(fmt.Sprint(item), "It reads the list mine, which the team does not have") || isShared() {
		t.Errorf("it is shared without its list: %v", item)
	}
	a.admin.paste(connection, "mine", "id\n1")
	if item := itemOf(t, o.run(a.admin, object{"folder_id": library.Top}), "questions", "States"); item["moves"] != true || !isShared() {
		t.Errorf("it is not shared: %v", item)
	}
}

// What starts from a question of the team means the lists of the team, whatever private ones somebody has.
func TestGoingOnFromATeamQuestion(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	editor, writer := a.person("Editor", server.RoleEditor), a.person("Writer", server.RoleEditor)
	a.grant(id, editor, access.SQL)
	a.grant(id, writer, access.SQL)
	mine := editor.paste(id, "regions", "id\tregion\n5\tmine", "private", true)
	shared := writer.paste(id, "regions", "id\tregion\n1\tnorth\n2\tnorth\n3\tsouth")
	definition := joinList("regions", "id", "region")
	definition["columns"] = []object{column("chosen", "region"), {"aggregate": "count"}}
	definition["filters"] = inList("regions", "id")["filters"]
	question := writer.build(id, definition)
	written := writer.send("POST", "/api/questions", questionOn(id, "SELECT count(*) FROM {{list:regions}}")).want(http.StatusCreated).id()
	path := "/api/connections/" + id + "/builder/"
	body := object{"definition": definition, "behind": object{"groups": []object{{"column": 0, "values": []string{"north"}}}}}

	editor.send("POST", path+"run", body).wantError(http.StatusUnprocessableEntity, "invalid_definition") // It starts from nothing.
	from := with(body, "starts_from", question)
	if got := parse(t, editor.send("POST", path+"run", from).want(http.StatusOK).body); got.failure() != nil || len(got.rows) != 2 {
		t.Errorf("the rows behind: %s %v", rowsOf(got), got.last)
	}
	steps := editor.send("POST", path+"steps", from).want(http.StatusOK).decode()["steps"].([]any)
	if len(steps) == 0 {
		t.Error("nothing goes on")
	}
	for _, step := range steps {
		next := object{"definition": step.(object)["definition"], "starts_from": question}
		if got := parse(t, editor.send("POST", path+"run", next).want(http.StatusOK).body); got.failure() != nil {
			t.Errorf("a step: %v", got.last)
		}
		if sql := editor.send("POST", path+"compile", next).want(http.StatusOK).decode()["sql"]; sql == nil {
			t.Error("a step has no SQL")
		}
	}
	// So do changes that are not saved.
	if got := parse(t, editor.send("POST", path+"run", object{"definition": definition, "question_id": question}).want(http.StatusOK).body); len(got.rows) != 2 {
		t.Errorf("a change: %s", rowsOf(got))
	}
	if got := rowsOf(parse(t, editor.send("POST", "/api/connections/"+id+"/run", object{"sql": "SELECT count(*) + 0 FROM {{list:regions}}", "question_id": written}).want(http.StatusOK).body)); got != "3" {
		t.Errorf("a change of SQL: %s", got)
	}
	if got := editor.send("POST", path+"choices", object{"definition": definition, "question_id": question}).want(http.StatusOK).decode()["lists"].([]any); len(got) != 1 {
		t.Errorf("%d lists can be chosen", len(got))
	}

	// Without the list of the team, the private one does not take its place.
	writer.send("DELETE", "/api/lists/"+shared, nil).want(http.StatusNoContent)
	for what, got := range map[string]answer{
		"the rows behind": editor.send("POST", path+"run", from), "the steps": editor.send("POST", path+"steps", from),
		"SQL": editor.send("POST", "/api/connections/"+id+"/run", object{"sql": "SELECT count(*) FROM {{list:regions}}", "question_id": written}),
	} {
		if got.status != http.StatusUnprocessableEntity || !strings.Contains(got.body, "is a private list of yours") {
			t.Errorf("%s: %s", what, got.body)
		}
	}
	// Somebody else does not hear of it, and a question that is hidden says nothing.
	if got := writer.send("POST", path+"run", from); !strings.Contains(got.body, "does not exist on this connection, or you cannot see it") {
		t.Errorf("a colleague reads %s", got.body)
	}
	hidden := writer.send("POST", "/api/questions", questionOn(id, "SELECT 1", "folder_id", library.Personal)).want(http.StatusCreated).id()
	for _, other := range []string{hidden, mine, "x"} {
		if got := parse(t, editor.send("POST", path+"run", with(body, "starts_from", other, "behind", nil)).want(http.StatusOK).body); got.failure() != nil || len(got.rows) != 1 {
			t.Errorf("from something hidden: %v", got.last)
		}
	}
}

// What changed between two periods adds up for questions that join a list, or keep what is in one, and says nothing of its values.
func TestWhatChangedWithLists(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData(`CREATE TABLE sales (id int PRIMARY KEY, person int, day date, amount numeric);
		INSERT INTO sales SELECT i, i % 14, date '2026-05-01' + i % 61, (i * 7919) % 1009 - 300.25 FROM generate_series(1, 600) i;
		GRANT SELECT ON sales TO PUBLIC`)
	id := a.connection()
	editor, writer := a.person("Editor", server.RoleEditor), a.person("Writer", server.RoleEditor)
	a.grant(id, editor, access.SQL)
	a.grant(id, writer, access.SQL)
	// Person 3 is there twice, which repeats rows in a join and not in a filter. Persons from 12 on are not there.
	pasted, values := "person\tplace\tsize", []string{}
	for i := range 13 {
		person := i
		if i == 12 {
			person = 3
		}
		pasted += fmt.Sprintf("\n%d\tplace%d\t%s", person, i, []string{"small", "large"}[i%2])
		values = append(values, fmt.Sprintf("(%d, 'place%d', '%s')", person, i, []string{"small", "large"}[i%2]))
	}
	editor.paste(id, "people", "person\tplace\tsize\n1\tmine\tmine", "private", true)
	writer.paste(id, "people", pasted)

	path := "/api/connections/" + id + "/builder/"
	definition := object{"source": object{"alias": "sales", "schema": "public", "table": "sales"},
		"columns": []object{column("sales", "day", "time_bucket", "month"), column("sales", "amount", "aggregate", "sum"), {"aggregate": "count"}}}
	join := func(kind string) []object {
		return []object{{"type": kind, "left_alias": "sales", "alias": "p", "list": "people", "left_columns": []string{"person"}, "right_columns": []string{"person"}}}
	}
	filter := func(operator string) []object {
		return []object{column("sales", "person", "operator", operator, "list", "people", "list_column", "person")}
	}
	people := "(VALUES " + strings.Join(values, ", ") + ") p (person, place, size)"
	for name, test := range map[string]struct {
		definition    object
		by            object
		value, source string
		rows          int
	}{
		"joined, by a column with many values": {with(definition, "joins", join("inner")), column("p", "place"), "place", "sales JOIN " + people + " USING (person)", 9},
		"joined, by a column with few values":  {with(definition, "joins", join("left")), column("p", "size"), "size", "sales LEFT JOIN " + people + " USING (person)", 3},
		"in a list":                            {with(definition, "filters", filter("in")), column("sales", "person"), "person", "sales WHERE person IN (SELECT person FROM " + people + ")", 9},
		"not in a list":                        {with(definition, "filters", filter("not_in")), column("sales", "person"), "person", "sales WHERE person NOT IN (SELECT person FROM " + people + ")", 2},
		"both":                                 {with(definition, "joins", join("inner"), "filters", filter("in")), column("p", "size"), "size", "sales JOIN " + people + " USING (person) WHERE person IN (SELECT person FROM " + people + ")", 2},
	} {
		question := writer.build(id, test.definition)
		part := object{"groups": []object{{"column": 0, "values": []string{"2026-06-01"}}}}
		body := object{"definition": test.definition, "starts_from": question}
		offered := editor.send("POST", path+"steps", with(body, "behind", part, "measure", 1)).want(http.StatusOK).decode()["compare"]
		if offered == nil {
			t.Errorf("%s: nothing can be compared", name)
			continue
		}
		var titles []string
		for _, each := range offered.(object)["columns"].([]any) {
			split := each.(object)
			titles = append(titles, split["title"].(string))
			got := editor.runAt(path+"run", with(body, "compare", object{"part": part, "with": "2026-05-01", "measure": 1, "by": split["field"]}))
			if got.failure() != nil {
				t.Errorf("%s, by %s: %v", name, split["title"], got.last)
			}
		}
		if test.definition["joins"] != nil && (!slices.Contains(titles, "place") || !slices.Contains(titles, "size")) {
			t.Errorf("%s: the columns are %q, without those of the list", name, titles)
		}
		for measure, amount := range map[int]string{1: "amount", 2: "1"} {
			compare := object{"part": part, "with": "2026-05-01", "measure": measure, "by": test.by}
			got := editor.runAt(path+"run", with(body, "compare", compare))
			if got.failure() != nil {
				t.Errorf("%s: %v", name, got.last)
				continue
			}
			// The same from plain SQL, with the rows of the list written into it.
			want := rowsOf(a.admin.run(id, `WITH c AS (SELECT `+test.value+` AS value, sum(`+amount+`) FILTER (WHERE day >= '2026-06-01') AS now, sum(`+amount+`) FILTER (WHERE day < '2026-06-01') AS before
					FROM (SELECT * FROM `+test.source+`) s WHERE day < '2026-07-01' GROUP BY `+test.value+`),
				r AS (SELECT *, row_number() OVER (ORDER BY abs(coalesce(now, 0) - coalesce(before, 0)) DESC, value) > 8 AS rest FROM c)
				SELECT CASE WHEN NOT rest THEN value END, rest, sum(now), sum(before), count(*) FROM r GROUP BY 1, 2 ORDER BY 2, abs(coalesce(sum(now), 0) - coalesce(sum(before), 0)) DESC, 1`))
			if rowsOf(got) != want || len(got.rows) != test.rows {
				t.Errorf("%s, measure %d: the parts are\n%s\nwant\n%s", name, measure, rowsOf(got), want)
			}
			// Together they are what the chart shows for the two months.
			chart := editor.runAt(path+"run", body)
			for month, at := range map[int]int{0: 3, 1: 2} {
				sum := new(big.Rat)
				for _, row := range got.rows {
					if row[at] != nil {
						each, _ := new(big.Rat).SetString(*row[at])
						sum.Add(sum, each)
					}
				}
				shown, _ := new(big.Rat).SetString(*chart.rows[month][measure])
				if sum.Cmp(shown) != 0 {
					t.Errorf("%s, measure %d: together they are %s, and the chart has %s", name, measure, sum.FloatString(2), shown.FloatString(2))
				}
			}
			sql := editor.history("/api/executions")[1]["sql"].(string)
			if !strings.Contains(sql, "WITH amounts") || !strings.Contains(sql, "{{list:people}}") || strings.Contains(sql, "place1") || strings.Contains(sql, "2026-0") {
				t.Errorf("%s: the history has %s", name, sql)
			}
		}
		// Without the question that it starts from, the name means two lists.
		editor.send("POST", path+"run", with(object{"definition": test.definition}, "compare", object{"part": part, "with": "2026-05-01", "measure": 1, "by": test.by})).
			wantError(http.StatusUnprocessableEntity, "invalid_definition")
	}
}

// Events from a question follow the rules of its lists: those of the team for a question of the team, whoever looks.
func TestEventsReadLists(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	editor, writer, viewer := a.person("Editor", server.RoleEditor), a.person("Writer", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	a.grant(id, editor, access.SQL)
	a.grant(id, writer, access.SQL)
	a.grant(id, viewer, access.View)
	editor.paste(id, "releases", "day\tname\n2026-01-01\tMine", "private", true)
	shared := writer.paste(id, "releases", "day\tname\n2026-03-12\tRelease 2.0\n2026-04-13\tRelease 2.1")
	question := writer.send("POST", "/api/questions", questionOn(id, "SELECT day, name FROM {{list:releases}} ORDER BY day", "name", "Releases")).want(http.StatusCreated).id()
	other := writer.send("POST", "/api/questions", questionOn(id, "SELECT count(*) FROM {{list:releases}}", "name", "Total")).want(http.StatusCreated).id()
	events := writer.eventQuestion(question, library.Top)
	read := func(who *person, id string) string {
		names := []string{}
		for _, e := range who.send("POST", "/api/event-questions/"+id+"/run", object{}).want(http.StatusOK).decode()["events"].([]any) {
			names = append(names, fmt.Sprint(e.(object)["day"], " ", e.(object)["name"]))
		}
		return strings.Join(names, ", ")
	}
	for _, who := range []*person{editor, writer, viewer, a.admin} {
		if got := read(who, events); got != "2026-03-12 Release 2.0, 2026-04-13 Release 2.1" {
			t.Errorf("the events of the team are %s", got)
		}
	}

	// Before somebody deletes the list, they read what stops, and hear nothing of what is private to others.
	alone := editor.eventQuestion(other, library.Personal)
	usage := func(who *person) string {
		return fmt.Sprint(who.send("GET", "/api/lists/"+shared+"/usage", nil).want(http.StatusOK).decode()["questions"])
	}
	want := func(total bool) string {
		return fmt.Sprint([]any{object{"id": question, "name": "Releases", "gives_events": true}, object{"id": other, "name": "Total", "gives_events": total}})
	}
	if got := usage(writer); got != want(false) {
		t.Errorf("for its owner it is used by %s", got)
	}
	if got := usage(editor); got != want(true) {
		t.Errorf("for whoever has events of their own it is used by %s", got)
	}
	editor.send("DELETE", "/api/event-questions/"+alone, nil).want(http.StatusNoContent)

	writer.send("DELETE", "/api/lists/"+shared, nil).want(http.StatusNoContent)
	for name, who := range map[string]*person{"the editor": editor, "the writer": writer, "the viewer": viewer} {
		if got := who.send("POST", "/api/event-questions/"+events+"/run", object{}); got.status != http.StatusUnprocessableEntity || strings.Contains(got.body, "Mine") {
			t.Errorf("without the list, %s gets %d %s", name, got.status, got.body)
		}
	}
	// A private question reads the private list, for its owner alone.
	private := editor.send("POST", "/api/questions", questionOn(id, "SELECT day, name FROM {{list:releases}}", "folder_id", library.Personal)).want(http.StatusCreated).id()
	own := editor.eventQuestion(private, library.Personal)
	if got := read(editor, own); got != "2026-01-01 Mine" {
		t.Errorf("the own events are %s", got)
	}
	for _, who := range []*person{writer, viewer} {
		who.send("POST", "/api/event-questions/"+own+"/run", object{}).want(http.StatusNotFound)
	}
	// An administrator may open what is private, but not the list.
	a.admin.send("POST", "/api/event-questions/"+own+"/run", object{}).wantError(http.StatusUnprocessableEntity, "unknown_list")
}

// Whoever makes a public link reads which pasted lists it shows something of.
func TestLinksNameTheirPastedLists(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	a.createItems()
	id := a.connection()
	writer, explorer, viewer := a.person("Writer", server.RoleEditor), a.person("Explorer", server.RoleEditor), a.person("Viewer", server.RoleEditor)
	a.grant(id, writer, access.SQL)
	a.grant(id, explorer, access.Explore)
	a.grant(id, viewer, access.View)
	writer.paste(id, "vip", "id\n1")
	goals := writer.paste(id, "goals", "id\n1")
	writer.paste(id, "unused", "id\n1")
	source := writer.build(id, inList("vip", "id"))
	dashboard := a.dashboard(
		cardFor(writer.send("POST", "/api/questions", questionOn(id, "SELECT * FROM {{list:vip}}, {{list:goals}}")).want(http.StatusCreated).id()),
		with(cardFor(writer.build(id, object{"source": object{"alias": "chosen", "question_id": source}, "columns": []object{{"aggregate": "count"}}})), "y", 4),
	)["id"].(string)
	path := "/api/dashboards/" + dashboard + "/public-tables"
	shown := func(who *person, path string) string {
		t.Helper()
		c := who.send("GET", path, nil).want(http.StatusOK).decode()["connections"].([]any)[0].(object)
		got := fmt.Sprint(c["pasted"])
		for _, card := range c["cards"].([]any) {
			got += fmt.Sprint(" ", card.(object)["pasted"])
		}
		return got
	}
	_, link := viewer.share(dashboard, object{})
	const named, unnamed = "[map[name:goals] map[name:vip]] [0 1] [1]", "[map[] map[]] [0 1] [1]"
	for who, want := range map[*person]string{a.admin: named, writer: named, explorer: named, viewer: unnamed} {
		if got := shown(who, path); got != want {
			t.Errorf("%s: %s, want %s", who.email, got, want)
		}
	}
	if got := shown(viewer, "/api/share-links/"+link+"/tables"); got != unnamed {
		t.Errorf("the link for its maker: %s", got)
	}

	// Without the list of the team, a private one with its name is on no link, and nobody hears of it, not even its owner.
	writer.send("DELETE", "/api/lists/"+goals, nil).want(http.StatusNoContent)
	writer.paste(id, "goals", "id\n666", "private", true)
	for _, who := range []*person{a.admin, writer, explorer} {
		if got := shown(who, path); got != "[map[name:vip]] [0] [0]" {
			t.Errorf("with a private list: %s", got)
		}
	}
}
