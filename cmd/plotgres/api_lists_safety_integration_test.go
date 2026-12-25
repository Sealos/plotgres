//go:build integration

package main

import (
	"fmt"
	"net/http"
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
	a.execData("ALTER ROLE " + a.reader + " SET standard_conforming_strings = off; ALTER ROLE " + a.reader + " SET escape_string_warning = off")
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

	// A list that is gone cannot be brought back with other rows by somebody who could not have replaced it.
	writer.send("DELETE", path, nil).want(http.StatusNoContent)
	explorer.send("POST", "/api/lists", listOf(id, "chosen", "id\n1")).wantError(http.StatusConflict, "name_used")
	mine := explorer.paste(id, "chosen", "id\n1", "private", true)
	explorer.send("POST", "/api/lists/"+mine+"/share", nil).wantError(http.StatusConflict, "name_used")
	explorer.paste(id, "unused", "1")
	writer.paste(id, "chosen", "id\n1")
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
	a.admin.send("POST", "/api/lists/"+list+"/share", nil).want(http.StatusOK)
	if item := itemOf(t, o.run(a.admin, object{"folder_id": library.Top}), "questions", "States"); item["moves"] != true || !isShared() {
		t.Errorf("it is not shared: %v", item)
	}
}
