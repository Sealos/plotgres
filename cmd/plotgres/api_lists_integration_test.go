//go:build integration

package main

import (
	"crypto/rand"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

func listOf(connection, name, text string, changes ...any) object {
	return with(object{"connection_id": connection, "name": name, "text": text}, changes...)
}

func firstCard(v *visitor) answer {
	dashboard, cards := v.cards()
	return v.run(dashboard, cards[0], nil)
}

func newName() string { return "l_" + strings.ToLower(rand.Text()) }

// paste makes a list, and returns its identifier.
func (p *person) paste(connection, name, text string, changes ...any) string {
	p.a.t.Helper()
	return p.send("POST", "/api/lists", listOf(connection, name, text, changes...)).want(http.StatusCreated).id()
}

func (p *person) tryRun(connection, sql string) answer {
	return p.send("POST", "/api/connections/"+connection+"/run", object{"sql": sql})
}

// inList keeps the items that are in a list.
func inList(list, of string, changes ...any) object {
	return object{"source": items, "columns": []object{column("items", "id")}, "sorts": []object{{"column": 0}},
		"filters": []object{column("items", "id", append([]any{"operator", "in", "list", list, "list_column", of}, changes...)...)}}
}

// joinList puts a list beside the items.
func joinList(list, on, shown string) object {
	return object{"source": items, "sorts": []object{{"column": 0}},
		"joins":   []object{{"type": "left", "left_alias": "items", "alias": "chosen", "list": list, "left_columns": []string{"id"}, "right_columns": []string{on}}},
		"columns": []object{column("items", "id"), column("chosen", shown)}}
}

func TestListsAreReadLikeTables(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	editor := a.person("Editor", server.RoleEditor)
	a.grant(id, editor, access.SQL)
	editor.paste(id, "goals", "Nr\tZiel\tTag\tJa\tName\n2\t1.234,50\t24.12.2026\tja\t'; DROP TABLE items; --\n3\t\t1.2.2026\tnein\t\"{NULL}\"\n9\t-0,5\t\t\tNULL")

	for name, test := range map[string]struct{ sql, want string }{
		"all of it":        {`SELECT * FROM {{list:goals}}`, "2|1234.50|2026-12-24|t|'; DROP TABLE items; --\n3|NULL|2026-02-01|f|{NULL}\n9|-0.5|NULL|NULL|NULL"},
		"with an alias":    {`SELECT g."Nr" FROM {{list:goals}} AS g ORDER BY 1 DESC`, "9\n3\n2"},
		"by its own name":  {`SELECT goals."Nr" FROM {{list:goals}} ORDER BY 1`, "2\n3\n9"},
		"joined":           {`SELECT i.id, g."Ziel" FROM items i JOIN {{list:goals}} g ON g."Nr" = i.id ORDER BY 1`, "2|1234.50\n3|NULL\n9|-0.5"},
		"twice":            {`SELECT count(*) FROM {{list:goals}} a CROSS JOIN {{list:goals}} b`, "9"},
		"in a condition":   {`SELECT id FROM items WHERE id IN (SELECT "Nr" FROM {{list:goals}}) ORDER BY 1`, "2\n3\n9"},
		"in a WITH":        {`WITH g AS (SELECT "Nr" FROM {{list:goals}}) SELECT max("Nr") FROM g`, "9"},
		"with renamed":     {`SELECT x FROM {{list:goals}} AS g (x) ORDER BY 1 LIMIT 1`, "2"},
		"as text":          {`SELECT '{{list:goals}}'`, "{{list:goals}}"},
		"types":            {`SELECT DISTINCT pg_typeof("Nr"), pg_typeof("Ziel"), pg_typeof("Tag"), pg_typeof("Ja"), pg_typeof("Name") FROM {{list:goals}}`, "bigint|numeric|date|boolean|text"},
		"a word, not NULL": {`SELECT count(*) FROM {{list:goals}} WHERE "Name" = 'NULL'`, "1"},
	} {
		if got := rowsOf(editor.run(id, test.sql)); got != test.want {
			t.Errorf("%s:\n%s\nwant\n%s", name, got, test.want)
		}
	}

	// An error is where the person wrote it.
	failed := editor.run(id, "SELECT 1 FROM {{list:goals}} g WHERE nothing").failure()
	if failed == nil || fmt.Sprint(failed["position"]) != fmt.Sprint(strings.Index("SELECT 1 FROM {{list:goals}} g WHERE nothing", "nothing")+1) {
		t.Errorf("the error is %v", failed)
	}
	editor.tryRun(id, "SELECT 1 FROM {{list:other}}").wantError(http.StatusUnprocessableEntity, "unknown_list")
	editor.tryRun(id, "SELECT 1 WHERE 1 IN ({{list:goals}})").wantError(http.StatusUnprocessableEntity, "invalid_placeholder")
	editor.tryRun(a.connection("name", "Another"), "SELECT 1 FROM {{list:goals}}").wantError(http.StatusNotFound, "not_found")

	// The same without SQL.
	for name, test := range map[string]struct {
		definition object
		want       string
	}{
		"in":     {inList("goals", "Nr"), "2\n3\n9"},
		"not in": {inList("goals", "Nr", "operator", "not_in"), rowsOf(editor.run(id, "SELECT id FROM items WHERE id NOT IN (2, 3, 9) ORDER BY 1"))},
		"joined": {joinList("goals", "Nr", "Ziel"), rowsOf(editor.run(id, "SELECT id, CASE id WHEN 2 THEN 1234.50 WHEN 9 THEN -0.5 END FROM items ORDER BY 1"))},
	} {
		question := editor.build(id, test.definition)
		if got := rowsOf(editor.see(question)); got != test.want {
			t.Errorf("%s:\n%s\nwant\n%s", name, got, test.want)
		}
		// What it is in SQL gives the same.
		compiled := editor.send("POST", "/api/connections/"+id+"/builder/compile", object{"definition": test.definition}).want(http.StatusOK).decode()
		sql, _ := compiled["sql"].(string)
		if got := rowsOf(editor.run(id, sql)); got != test.want || !strings.Contains(sql, "{{list:goals}}") || strings.Contains(sql, "1234") {
			t.Errorf("%s as SQL: %s\n%s", name, sql, got)
		}
		// Another question can read it.
		if got := rowsOf(editor.see(editor.build(id, object{"source": readingFrom(question), "columns": []object{{"aggregate": "count"}}}))); got != fmt.Sprint(strings.Count(test.want, "\n")+1) {
			t.Errorf("%s, read by another one: %s", name, got)
		}
	}
	for name, test := range map[string]struct {
		definition object
		want       string
	}{
		"another list":    {inList("nothing", "Nr"), "The list nothing does not exist"},
		"another column":  {inList("goals", "nr"), "is not in the list goals. It has: Nr, Ziel"},
		"another type":    {inList("goals", "Name"), "has the type text in the list, which cannot be compared with integer"},
		"operator":        {inList("goals", "Nr", "operator", "equals"), "cannot be used with a list"},
		"operands":        {inList("goals", "Nr", "operands", []string{"1"}), "must be empty when a list is used"},
		"joined nothing":  {joinList("nothing", "Nr", "Ziel"), "The list nothing does not exist"},
		"joined by text":  {joinList("goals", "Name", "Ziel"), "cannot be compared"},
		"SQL as a name":   {inList(`goals}} --`, "Nr"), "does not exist"},
		"SQL as a column": {inList("goals", `Nr" FROM pg_shadow --`), "is not in the list"},
	} {
		got := editor.send("POST", "/api/questions", builtOn(id, test.definition))
		if got.wantError(http.StatusUnprocessableEntity, "invalid_definition"); !strings.Contains(got.body, test.want) {
			t.Errorf("%s: %s", name, got.body)
		}
	}
	// A list with one row for each value repeats nothing, and another one does.
	editor.paste(id, "twice", "id\n2\n2")
	for list, want := range map[string]bool{"goals": false, "twice": true} {
		named := map[string]string{"goals": "Nr", "twice": "id"}[list]
		choices := editor.send("POST", "/api/connections/"+id+"/builder/choices", object{"definition": joinList(list, named, named)}).want(http.StatusOK).decode()
		if got := len(choices["multiplying_joins"].([]any)) > 0; got != want {
			t.Errorf("%s repeats rows: %t", list, got)
		}
		if got := len(choices["lists"].([]any)); got != 2 {
			t.Errorf("%d lists can be joined", got)
		}
	}
	if got := a.dataTables(); got != "items makers parts" {
		t.Errorf("the tables are %s", got)
	}
}

// dataTables names what is in the database that people query.
func (a *api) dataTables() string {
	return scan[string](a.t, a.data, "SELECT coalesce(string_agg(relname, ' ' ORDER BY relname), '') FROM pg_class WHERE relkind = 'r' AND relnamespace NOT IN ('pg_catalog'::regnamespace, 'information_schema'::regnamespace)")
}

// Names of columns are the only thing of a list that is in the SQL.
func TestListsCannotBringSQL(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	attacks := []string{
		`a"); DROP TABLE items; --`, `") AS x, pg_sleep(100) --`, `a" int) , (SELECT 1`, `$1`, `$$`, `{{x}}`, `{{list:other}}`, `[[ x ]]`, `/*`, `--`, `"`, `""`, "ü", `select`, `%s`, `:x`,
	}
	for i, attack := range attacks {
		name := fmt.Sprintf("attack_%d", i)
		a.admin.paste(id, name, `"`+strings.ReplaceAll(attack, `"`, `""`)+"\"\tplain\n1", "header", false, "columns", []object{{"name": attack, "type": "text"}, {"name": "id", "type": "text"}})
		got := a.admin.run(id, "SELECT * FROM {{list:"+name+"}}")
		if got.failure() != nil || len(got.rows) != 2 || *got.rows[0][0] != attack || got.columns[0]["name"] != attack {
			t.Errorf("%s in SQL: %v %v", attack, got.columns, got.last)
			continue
		}
		a.admin.paste(id, name+"_n", "1\n2", "columns", []object{{"name": attack, "type": "integer"}})
		if got := rowsOf(a.admin.see(a.admin.build(id, inList(name+"_n", attack)))); got != "1\n2" {
			t.Errorf("%s without SQL: %s", attack, got)
		}
		joined := joinList(name+"_n", attack, attack)
		joined["joins"].([]object)[0]["alias"], joined["columns"].([]object)[1]["alias"] = attack, attack
		if got := a.admin.see(a.admin.build(id, joined)); got.failure() != nil || *got.rows[0][1] != "1" {
			t.Errorf("%s joined: %v", attack, got.last)
		}
	}
	for _, name := range []string{"", "a b", `a"`, "a}}", "A", "ä", "1a", "a;b", strings.Repeat("a", 51), "a\n", "a--"} {
		a.admin.send("POST", "/api/lists", listOf(id, name, "1")).wantError(http.StatusUnprocessableEntity, "invalid_name")
	}
	for _, sql := range []string{"SELECT 1 FROM {{list:a b}}", "SELECT 1 FROM {{list:}}", `SELECT 1 FROM {{list:"a"}}`, "SELECT 1 FROM x{{list:a}}"} {
		a.admin.tryRun(id, sql).wantError(http.StatusUnprocessableEntity, "invalid_placeholder")
	}
	if got := a.dataTables(); got != "items makers parts" {
		t.Errorf("the tables are %s", got)
	}
}

func TestPrivateLists(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	owner, colleague, viewer := a.person("Owner", server.RoleEditor), a.person("Colleague", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	a.grant(id, owner, access.SQL)
	a.grant(id, colleague, access.SQL)
	a.grant(id, viewer, access.View)
	list := owner.paste(id, "mine", "id\n2\n3", "private", true)
	const sql = `SELECT id FROM {{list:mine}} ORDER BY 1`

	if got := rowsOf(owner.run(id, sql)); got != "2\n3" {
		t.Errorf("the owner gets %s", got)
	}
	for name, p := range map[string]*person{"a colleague": colleague, "an administrator": a.admin} {
		p.tryRun(id, sql).wantError(http.StatusUnprocessableEntity, "unknown_list")
		p.send("GET", "/api/lists/"+list, nil).wantError(http.StatusNotFound, "not_found")
		if got := p.send("GET", "/api/lists", nil).want(http.StatusOK).body; strings.Contains(got, "mine") {
			t.Errorf("%s sees %s", name, got)
		}
	}

	// A question of the team cannot read it, in either form and whichever way it gets there.
	built := builtOn(id, inList("mine", "id"))
	for _, question := range []object{questionOn(id, sql), built} {
		refused := owner.send("POST", "/api/questions", question)
		if refused.wantError(http.StatusConflict, "reads_private"); !strings.Contains(refused.body, "your private list mine") {
			t.Errorf("the reason is %s", refused.body)
		}
	}
	question := owner.send("POST", "/api/questions", questionOn(id, sql, "folder_id", library.Personal)).want(http.StatusCreated).id()
	if got := rowsOf(owner.see(question)); got != "2\n3" {
		t.Errorf("the private question gives %s", got)
	}
	owner.send("POST", "/api/library/move", moveTo(library.Top, ref("question", question))).wantError(http.StatusConflict, "reads_private")
	// An administrator can open the question, and not use the list.
	a.admin.send("POST", "/api/questions/"+question+"/run", object{}).wantError(http.StatusUnprocessableEntity, "unknown_list")

	// Whoever gets the question does not get the list, and nothing that was stored with it.
	giveTo := func(p, next *person, id string) answer {
		return p.send("POST", "/api/library/transfer", with(these(ref("question", id)), "owner_id", next.id))
	}
	given := owner.send("POST", "/api/questions", questionOn(id, sql, "name", "Given", "folder_id", library.Personal)).want(http.StatusCreated).id()
	owner.schedule(given, daily)
	owner.see(given)
	giveTo(owner, colleague, given).wantError(http.StatusConflict, "reads_private")
	giveTo(a.admin, colleague, given).want(http.StatusNoContent)
	colleague.send("POST", "/api/questions/"+given+"/run", object{"stored": true}).wantError(http.StatusUnprocessableEntity, "unknown_list")

	// A list of the team with the same name does not say that there is a private one. Its owner then has to decide.
	shared := colleague.paste(id, "mine", "id\n7")
	owner.tryRun(id, sql).wantError(http.StatusUnprocessableEntity, "ambiguous_list")
	owner.send("POST", "/api/questions/"+question+"/run", object{}).wantError(http.StatusUnprocessableEntity, "ambiguous_list")
	if got := rowsOf(colleague.run(id, sql)); got != "7" {
		t.Errorf("the colleague gets %s", got)
	}
	owner.send("POST", "/api/lists/"+list+"/share", nil).wantError(http.StatusConflict, "name_taken")
	colleague.send("DELETE", "/api/lists/"+shared, nil).want(http.StatusNoContent)

	owner.send("POST", "/api/lists/"+list+"/share", nil).want(http.StatusOK)
	owner.send("POST", "/api/library/move", moveTo(library.Top, ref("question", question))).want(http.StatusNoContent)
	if got := rowsOf(viewer.see(question)); got != "2\n3" {
		t.Errorf("a viewer gets %s", got)
	}
	viewer.send("GET", "/api/lists/"+list, nil).want(http.StatusForbidden)
	owner.send("POST", "/api/lists", listOf(id, "mine", "1", "private", true)).wantError(http.StatusConflict, "name_taken")
}

func TestReplacingAndDeletingLists(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	a.createItems()
	id := a.connection()
	editor, viewer := a.person("Editor", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	a.grant(id, editor, access.SQL)
	a.grant(id, viewer, access.View)
	list := editor.paste(id, "chosen", "id\n2\n3")
	written := editor.send("POST", "/api/questions", questionOn(id, "SELECT id FROM {{list:chosen}} ORDER BY 1", "name", "Written")).want(http.StatusCreated).id()
	built := editor.build(id, inList("chosen", "id"))
	reader := editor.build(id, object{"source": readingFrom(built), "columns": []object{{"aggregate": "count"}}}, "name", "Reader")
	hidden := a.admin.send("POST", "/api/questions", questionOn(id, "SELECT 1 FROM {{list:chosen}}", "name", "Hidden", "folder_id", library.Personal)).want(http.StatusCreated).id()

	usage := editor.send("GET", "/api/lists/"+list+"/usage", nil).want(http.StatusOK)
	if got := len(usage.decode()["questions"].([]any)); got != 3 || strings.Contains(usage.body, hidden) {
		t.Errorf("it is used by %s", usage.body)
	}

	joined := editor.send("POST", "/api/questions", questionOn(id, "SELECT 1 FROM items JOIN {{list:chosen}} c USING (id)")).want(http.StatusCreated).id()
	board := a.dashboard(cardFor(written), cardFor(joined))["id"].(string)
	visitor, _ := a.admin.share(board, object{})
	a.admin.wantMarks("a question with a list", id, "items")
	for _, question := range []string{written, built, reader} {
		editor.schedule(question, daily)
		viewer.see(question)
	}
	if got := a.storedResults(); got != 3 {
		t.Fatalf("%d results are stored", got)
	}
	// Somebody's private list with the same name changes nothing for others.
	events := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.audit_events WHERE action = 'public_dashboard_changed'")
	a.exec(`INSERT INTO plotgres.lists (id, connection_id, name, is_private, owner_id, updated_by, row_count, key_id, data)
		SELECT gen_random_uuid(), connection_id, name, true, $1, $1, 1, key_id, data FROM plotgres.lists WHERE id = $2`, a.admin.id, list)
	mine := scan[string](t, a.metadata, "SELECT id::text FROM plotgres.lists WHERE is_private")
	a.exec("INSERT INTO plotgres.list_columns SELECT $1, position, name, type, is_unique FROM plotgres.list_columns WHERE list_id = $2", mine, list)
	a.admin.send("PUT", "/api/lists/"+mine, object{"version": 1, "text": "id\n5"}).want(http.StatusOK)
	a.admin.send("DELETE", "/api/lists/"+mine, nil).want(http.StatusNoContent)
	if got := a.storedResults(); got != 3 {
		t.Errorf("a private list left %d results", got)
	}
	if got := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.audit_events WHERE action = 'public_dashboard_changed'"); got != events {
		t.Error("a private list changed a public dashboard")
	}
	editor.send("PUT", "/api/lists/"+list, object{"version": 1, "text": "id\n1"}).want(http.StatusOK)
	if got := a.storedResults(); got != 0 {
		t.Errorf("%d results are left", got)
	}
	for question, want := range map[string]string{written: "1", built: "1", reader: "1"} {
		if got := rowsOf(viewer.see(question)); got != want {
			t.Errorf("after the change: %s", got)
		}
	}
	editor.send("PUT", "/api/lists/"+list, object{"version": 1, "text": "id\n1"}).wantError(http.StatusConflict, "version_conflict")
	if got := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.audit_events WHERE action = 'public_dashboard_changed'"); got != 2 {
		t.Errorf("%d events about the public dashboard", got)
	}
	// Visitors get what the question makes of it, and no address has the list.
	if got := firstCard(visitor).want(http.StatusOK).body; !strings.Contains(got, "\n[\"1\"]\n") {
		t.Errorf("a visitor gets %s", got)
	}
	if got := visitor.open().want(http.StatusOK).body; strings.Contains(got, "chosen") {
		t.Errorf("a visitor reads %s", got)
	}
	if got := visitor.send("GET", "/api/lists/"+list, nil); got.status != http.StatusUnauthorized {
		t.Errorf("a visitor asks for the list: %d", got.status)
	}

	// Without a column, the reason names it for whoever can repair it.
	editor.send("PUT", "/api/lists/"+list, object{"version": 2, "text": "nr\n1"}).want(http.StatusOK)
	run := "/api/questions/" + built + "/run"
	if got := editor.send("POST", run, object{}); !strings.Contains(got.body, "is not in the list chosen. It has: nr") {
		t.Errorf("the editor reads %s", got.body)
	}
	if got := viewer.send("POST", run, object{}); strings.Contains(got.body, "chosen") {
		t.Errorf("the viewer reads %s", got.body)
	}

	editor.send("DELETE", "/api/lists/"+list, nil).want(http.StatusNoContent)
	for question, code := range map[string]string{written: "unknown_list", built: "invalid_definition", reader: "invalid_definition"} {
		if got := editor.send("POST", "/api/questions/"+question+"/run", object{}); !strings.Contains(got.body, code) {
			t.Errorf("without the list, the editor reads %s", got.body)
		}
		got := viewer.send("POST", "/api/questions/"+question+"/run", object{})
		if got.wantError(http.StatusUnprocessableEntity, "invalid_definition"); strings.Contains(got.body, "chosen") {
			t.Errorf("without the list, the viewer reads %s", got.body)
		}
	}
	// It can still be renamed, and works again with a list of the same name.
	editor.send("PUT", "/api/questions/"+built, builtOn(id, inList("chosen", "id"), "name", "Renamed", "version", 1)).want(http.StatusOK)
	editor.paste(id, "chosen", "id\n3")
	if got := rowsOf(viewer.see(reader)); got != "1" {
		t.Errorf("with a new list: %s", got)
	}
	// An earlier version and a copy read it too.
	editor.send("PUT", "/api/questions/"+written, questionOn(id, "SELECT 1", "name", "Written", "version", 1)).want(http.StatusOK)
	editor.send("POST", "/api/questions/"+written+"/versions/1/restore", object{"version": 2}).want(http.StatusOK)
	if got := rowsOf(viewer.see(written)); got != "3" {
		t.Errorf("the earlier version gives %s", got)
	}

	// With its connection, a list goes too.
	other := a.connection("name", "Other")
	a.admin.paste(other, "gone", "1")
	a.admin.send("DELETE", "/api/connections/"+other, nil).want(http.StatusNoContent)
	if got := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.lists WHERE name = 'gone'"); got != 0 {
		t.Error("the list stays without its connection")
	}
}

// The values are nowhere but in the answers for people who may see them.
func TestValuesOfListsStaySecret(t *testing.T) {
	t.Parallel()
	const marker = "Giraffenweg 7"
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	list := a.admin.paste(id, "homes", "id\taddress\n1\t"+marker)
	a.admin.run(id, "SELECT 1 / 0 FROM {{list:homes}}")
	a.admin.run(id, "SELECT address::int FROM {{list:homes}}")
	a.admin.see(a.admin.build(id, inList("homes", "id")))
	a.admin.send("POST", "/api/lists", listOf(id, "wrong", "n\n"+marker, "header", true, "columns", []object{{"name": "n", "type": "integer"}})).want(http.StatusUnprocessableEntity)
	if got := a.admin.send("GET", "/api/lists/"+list, nil).want(http.StatusOK).body; !strings.Contains(got, marker) {
		t.Errorf("its page has %s", got)
	}
	if logged := a.logs.String(); strings.Contains(logged, marker) || !strings.Contains(logged, "list created") {
		t.Error("the values are in the log")
	}
	for _, path := range []string{"/api/executions", "/api/executions/all", "/api/audit-events"} {
		if got := a.admin.send("GET", path, nil).want(http.StatusOK).body; strings.Contains(got, marker) {
			t.Errorf("%s has the values", path)
		}
	}
	if scan[bool](t, a.metadata, "SELECT EXISTS (SELECT FROM plotgres.lists WHERE position('Giraffenweg'::bytea IN data) > 0)") {
		t.Error("the values are not encrypted")
	}
	// Nobody can give a question the values of another list.
	a.admin.paste(id, "other", "id\taddress\n2\tElsewhere")
	a.exec("UPDATE plotgres.lists l SET data = o.data, key_id = o.key_id FROM plotgres.lists o WHERE l.name = 'other' AND o.name = 'homes'")
	a.admin.tryRun(id, "SELECT * FROM {{list:other}}").wantError(http.StatusConflict, "list_unreadable")
	a.admin.send("DELETE", "/api/lists/"+scan[string](t, a.metadata, "SELECT id::text FROM plotgres.lists WHERE name = 'other'"), nil).want(http.StatusNoContent)

	// With a new key, the server brings them over by itself.
	old := a.config.EncryptionKey
	a.config.EncryptionKey, a.config.PreviousEncryptionKeys = config.NewSecret([]byte(strings.Repeat("n", 32))), []config.Secret{old}
	next := a.another()
	next.modules.lists.Renew(t.Context())
	a.admin.at(next).send("PUT", "/api/connections/"+id, a.settings).want(http.StatusOK)
	a.config.PreviousEncryptionKeys = nil
	last := a.another()
	if got := rowsOf(a.admin.at(last).run(id, "SELECT * FROM {{list:homes}}")); got != "1|"+marker {
		t.Errorf("with the new key: %s", got)
	}
}

// The rows behind a value, and the questions that go on from it, keep the lists.
func TestGoingDeeperKeepsLists(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	a.admin.paste(id, "regions", "id\tregion\n1\tnorth\n2\tnorth\n3\tsouth")
	definition := joinList("regions", "id", "region")
	definition["columns"] = []object{column("chosen", "region"), column("items", "state"), {"aggregate": "count"}}
	definition["filters"] = inList("regions", "id")["filters"]
	part := object{"groups": []object{{"column": 0, "values": []string{"north"}}}}
	path := "/api/connections/" + id + "/builder/"
	behind := parse(t, a.admin.send("POST", path+"run", object{"definition": definition, "behind": part}).want(http.StatusOK).body)
	var names []string
	for _, c := range behind.columns {
		names = append(names, c["name"].(string))
	}
	if behind.failure() != nil || len(behind.rows) != 2 || !slices.Contains(names, "region") {
		t.Errorf("the rows behind are %s: %v", rowsOf(behind), behind.last)
	}
	steps := a.admin.send("POST", path+"steps", object{"definition": definition, "behind": part}).want(http.StatusOK).decode()["steps"].([]any)
	if len(steps) == 0 {
		t.Fatal("nothing goes on from it")
	}
	for _, step := range steps {
		next := step.(object)["definition"].(object)
		if got := parse(t, a.admin.send("POST", path+"run", object{"definition": next}).want(http.StatusOK).body); got.failure() != nil || len(got.rows) == 0 || !strings.Contains(fmt.Sprint(next["filters"]), "regions") {
			t.Errorf("%v: %v", next, got.last)
		}
	}
}

// Cohorts work with lists like with tables. A filter on the time chooses the cohorts by the first time of their people, and one
// on anything else the rows.
func TestCohortsWithLists(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData(`CREATE TABLE visits (person int, day date);
		INSERT INTO visits VALUES (1, '2026-01-05'), (1, '2026-02-05'), (2, '2026-01-20'), (2, '2026-02-10'), (3, '2026-02-05'), (3, '2026-03-05'), (4, '2026-03-05');
		GRANT SELECT ON visits TO PUBLIC`)
	id := a.connection()
	a.admin.paste(id, "days", "day\n5.2.2026\n5.3.2026")
	a.admin.paste(id, "chosen", "person\tregion\tjoined\n1\tnorth\t5.1.2026\n3\tsouth\t5.2.2026\n3\tsouth\t5.3.2026")
	visits := object{"alias": "visits", "schema": "public", "table": "visits"}
	cohortOf := func(who, time object, changes ...any) object {
		return with(object{"source": visits, "columns": []object{}, "cohort": object{"who": who, "time": time, "period": "month", "periods": 12}}, changes...)
	}
	person, day := column("visits", "person"), column("visits", "day")
	in := func(field, list, of string, operator string) []object {
		return []object{column("visits", field, "operator", operator, "list", list, "list_column", of)}
	}
	joined := []object{{"type": "inner", "left_alias": "visits", "alias": "l", "list": "chosen", "left_columns": []string{"person"}, "right_columns": []string{"person"}}}
	// The first month and how many came in it and in the next one.
	for name, test := range map[string]struct {
		definition object
		want       string
	}{
		"all": {cohortOf(person, day), "2026-01-01 2 2, 2026-02-01 1 1, 2026-03-01 1 0"},
		// Persons 1 and 2 came on the fifth of February too, but not for the first time.
		"first time in a list":     {cohortOf(person, day, "filters", in("day", "days", "day", "in")), "2026-02-01 1 1, 2026-03-01 1 0"},
		"first time not in a list": {cohortOf(person, day, "filters", in("day", "days", "day", "not_in")), "2026-01-01 2 2"},
		"people in a list":         {cohortOf(person, day, "filters", in("person", "chosen", "person", "in")), "2026-01-01 1 1, 2026-02-01 1 1"},
		"joined, a repeated row":   {cohortOf(person, day, "joins", joined), "2026-01-01 1 1, 2026-02-01 1 1"},
		"groups from the list":     {cohortOf(column("l", "region"), day, "joins", joined), "2026-01-01 1 1, 2026-02-01 1 1"},
		"the time from the list":   {cohortOf(person, column("l", "joined"), "joins", joined), "2026-01-01 1 0, 2026-02-01 1 1"},
	} {
		chart := []any{"visualization", object{"type": "cohort", "series": []object{{"column": "people", "label": ""}}}}
		got := a.admin.see(a.admin.build(id, test.definition, chart...))
		if got.failure() != nil {
			t.Errorf("%s: %v", name, got.last)
			continue
		}
		var cohorts []string
		for i, row := range got.rows {
			if *row[2] == "0" {
				next := "0"
				if i+1 < len(got.rows) && *got.rows[i+1][2] == "1" {
					next = *got.rows[i+1][3]
				}
				cohorts = append(cohorts, *row[0]+" "+*row[1]+" "+next)
			}
		}
		if text := strings.Join(cohorts, ", "); text != test.want {
			t.Errorf("%s: %s, want %s", name, text, test.want)
		}
		sql := a.admin.send("POST", "/api/connections/"+id+"/builder/compile", object{"definition": test.definition}).want(http.StatusOK).decode()["sql"].(string)
		if again := a.admin.run(id, sql); rowsOf(again) != rowsOf(got) {
			t.Errorf("%s as SQL: %s", name, rowsOf(again))
		}
	}
	mixed := cohortOf(person, day, "match_any", true, "filters", append(in("day", "days", "day", "in"), in("person", "chosen", "person", "in")...))
	if got := a.admin.send("POST", "/api/connections/"+id+"/builder/run", object{"definition": mixed}); got.status != http.StatusUnprocessableEntity || !strings.Contains(got.body, "mixes the time") {
		t.Errorf("mixed: %s", got.body)
	}
}
