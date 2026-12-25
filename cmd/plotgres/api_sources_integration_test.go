//go:build integration

package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

// byState counts the items of each state, those from a number on.
var (
	byState = object{
		"source":  items,
		"columns": []object{column("items", "state"), {"aggregate": "count", "label": "pieces"}, column("items", "price", "aggregate", "sum", "label", "value")},
		"filters": []object{column("items", "id", "operator", "greater_or_equal", "parameter", "from")},
	}
	from = object{"name": "from", "label": "", "type": "integer", "default_value": "4", "required": true}
)

const byStateSQL = "SELECT state, count(*) AS pieces, sum(price) AS value FROM items WHERE id >= $from GROUP BY 1"

func readingFrom(question string) object {
	return object{"alias": "s", "question_id": question}
}

// averages calculates with the sums of byState.
func averages(question string) object {
	return object{
		"source":   readingFrom(question),
		"formulas": []object{{"name": "average", "operands": []object{column("s", "value"), {"operator": "divide", "alias": "s", "column": "pieces"}}}},
		"columns":  []object{column("s", "state"), {"formula": "average"}},
		"sorts":    []object{{"column": 0}},
	}
}

func (p *person) build(connection string, definition object, changes ...any) string {
	p.a.t.Helper()
	return p.send("POST", "/api/questions", builtOn(connection, definition, changes...)).want(http.StatusCreated).id()
}

func TestAQuestionReadsAnother(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	editor, viewer := a.person("Editor", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	a.grant(id, editor, access.Explore)
	a.grant(id, viewer, access.View)

	source := editor.build(id, byState, "name", "By state", "parameters", []object{from})
	reader := editor.build(id, averages(source))
	last := editor.build(id, object{"source": readingFrom(reader), "columns": []object{column("s", "average", "aggregate", "maximum")}})
	if got := editor.send("GET", "/api/questions/"+reader, nil).want(http.StatusOK).decode()["definition"].(object)["source"]; fmt.Sprint(got) != fmt.Sprint(readingFrom(source)) {
		t.Errorf("the source is %v", got)
	}
	want := func(from string) string {
		return rowsOf(a.admin.run(id, "SELECT state, value / pieces FROM ("+strings.ReplaceAll(byStateSQL, "$from", from)+") AS s ORDER BY 1"))
	}
	run := "/api/questions/" + reader + "/run"
	if got := rowsOf(viewer.runAt(run, object{})); got != want("4") || got == want("1") {
		t.Errorf("rows:\n%s\nwant\n%s", got, want("4"))
	}
	if got := viewer.runAt("/api/questions/"+last+"/run", object{}); got.failure() != nil || len(got.rows) != 1 {
		t.Errorf("a question on it: %v", got.last)
	}

	// What it asks changes with the source, so nothing that is stored stays its answer.
	for _, question := range []string{source, reader, last} {
		editor.schedule(question, daily)
		viewer.see(question)
	}
	if got := a.storedResults(); got != 3 {
		t.Fatalf("%d results are stored", got)
	}
	changed := builtOn(id, byState, "name", "By state", "parameters", []object{with(from, "default_value", "1")}, "version", 1)
	editor.send("PUT", "/api/questions/"+source, changed).want(http.StatusOK)
	if got := a.storedResults(); got != 0 {
		t.Errorf("%d results are stored after the change", got)
	}
	if got := rowsOf(viewer.see(reader)); got != want("1") {
		t.Errorf("after the change:\n%s\nwant\n%s", got, want("1"))
	}
	editor.send("PUT", "/api/questions/"+source, with(changed, "name", "States", "version", 2)).want(http.StatusOK)
	if got := a.storedResults(); got != 1 {
		t.Errorf("%d results are stored after another name", got)
	}

	// Whoever changes or deletes the source learns who reads it.
	if usage := editor.send("GET", "/api/questions/"+source+"/usage", nil).want(http.StatusOK).decode()["questions"].([]any); len(usage) != 2 {
		t.Errorf("read by %v", usage)
	}

	message := func(p *person, path string) string {
		got := p.send("POST", path, object{"stored": true})
		got.wantError(http.StatusUnprocessableEntity, "invalid_definition")
		return got.decode()["error"].(object)["message"].(string)
	}
	columns := slices.Clone(byState["columns"].([]object))
	columns[1] = with(columns[1], "label", "count")
	editor.send("PUT", "/api/questions/"+source, with(changed, "definition", with(byState, "columns", columns), "version", 3)).want(http.StatusOK)
	if got := message(editor, run); !strings.Contains(got, "pieces") {
		t.Errorf("without a column, the editor reads %q", got)
	}
	if got := message(viewer, run); strings.Contains(got, "pieces") {
		t.Errorf("without a column, the viewer reads %q", got)
	}
	if got := message(editor, "/api/questions/"+last+"/run"); !strings.Contains(got, `"Built" does not work any more`) {
		t.Errorf("two questions further, the editor reads %q", got)
	}
	editor.send("PUT", "/api/questions/"+source, with(changed, "version", 4)).want(http.StatusOK)
	viewer.see(reader)

	editor.send("POST", "/api/library/archive", these(ref("question", source))).want(http.StatusNoContent)
	if got := message(viewer, run); !strings.Contains(got, "that you cannot see") {
		t.Errorf("with the source in the archive, the viewer reads %q", got)
	}
	// It can still be renamed, and works again when the source is back.
	editor.send("PUT", "/api/questions/"+reader, builtOn(id, averages(source), "name", "Renamed", "version", 1)).want(http.StatusOK)
	editor.send("POST", "/api/library/restore", these(ref("question", source))).want(http.StatusNoContent)
	if got := rowsOf(viewer.see(reader)); got != want("1") {
		t.Errorf("after it came back:\n%s", got)
	}
	editor.destroy("question", source)
	if got := message(editor, run); !strings.Contains(got, "does not exist, or you cannot see it") {
		t.Errorf("without the source, the editor reads %q", got)
	}
	gone := editor.send("GET", "/api/questions/"+reader, nil).want(http.StatusOK).decode()["definition"].(object)
	editor.send("PUT", "/api/questions/"+reader, builtOn(id, gone, "name", "Again", "version", 2)).want(http.StatusOK)
}

func TestWhatCannotBeASource(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	editor := a.sql(id, "Editor")
	other := a.connection("name", "Other")
	a.grant(other, editor, access.SQL)
	refused := func(what string, got answer, want string) {
		t.Helper()
		if got.status != http.StatusUnprocessableEntity || !strings.Contains(got.body, want) {
			t.Errorf("%s: %d %s, want %q", what, got.status, got.body, want)
		}
	}
	create := func(connection, question string) answer {
		return editor.send("POST", "/api/questions", builtOn(connection, with(countItems, "source", readingFrom(question))))
	}
	source := editor.build(id, byState, "name", "By state", "parameters", []object{with(from, "default_value", nil)})
	refused("a value that is missing", create(id, source), `asks for \"from\", which has no default value`)
	refused("SQL", create(id, a.question(id, "SELECT 1")), "is written in SQL")
	refused("nothing", create(id, missingID), "does not exist, or you cannot see it")
	refused("no identifier", create(id, "x"), "does not exist, or you cannot see it")
	refused("another connection", create(other, editor.build(id, countItems)), "belongs to another connection")
	refused("both", editor.send("POST", "/api/questions", builtOn(id, with(countItems, "source", with(items, "question_id", source)))), "cannot be combined with a table")

	// A circle, and too many above each other.
	chain := []string{editor.build(id, countItems)}
	for range 5 {
		chain = append(chain, editor.build(id, with(countItems, "source", readingFrom(chain[len(chain)-1]))))
	}
	refused("too many", create(id, chain[5]), "at most 5 questions")
	refused("too many with those above", editor.send("PUT", "/api/questions/"+chain[0],
		builtOn(id, with(countItems, "source", readingFrom(editor.build(id, countItems))), "version", 1)), "at most 5 questions")
	for _, question := range []string{chain[0], chain[2]} {
		circle := with(countItems, "source", readingFrom(question))
		refused("a circle", editor.send("PUT", "/api/questions/"+chain[0], builtOn(id, circle, "version", 1)), "")
		got := editor.send("POST", "/api/connections/"+id+"/builder/compile", object{"definition": circle, "question_id": chain[0]}).want(http.StatusOK)
		if !strings.Contains(got.body, "reads this question") && !strings.Contains(got.body, "does not work any more") {
			t.Errorf("a circle: %s", got.body)
		}
	}
	// What the builder offers for one.
	choices := editor.send("POST", "/api/connections/"+id+"/builder/choices", object{"definition": object{"source": readingFrom(chain[1]), "columns": []any{}}}).want(http.StatusOK).decode()
	if table := choices["source"].(object)["table"].(object); len(table["columns"].([]any)) != 1 || table["columns"].([]any)[0].(object)["type"] != "bigint" {
		t.Errorf("choices = %v", choices)
	}
}

// TestHiddenSources tries every way to name a question as a source, for one that is hidden and one that does not exist.
func TestHiddenSources(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	a.createItems()
	id := a.connection()
	owner, colleague := a.sql(id, "Owner"), a.sql(id, "Colleague")
	hidden := owner.build(id, countItems, "name", "Zebra", "folder_id", library.Personal)
	archived := owner.build(id, countItems, "name", "Zebra")
	mine, version := colleague.build(id, countItems), 1
	owner.send("POST", "/api/library/archive", these(ref("question", archived))).want(http.StatusNoContent)
	token := colleague.issue("Program", allScopes...)
	tokenOfAdministrator := a.admin.issue("Program", allScopes...)

	definition := func(question string) object {
		return with(countItems, "source", readingFrom(question))
	}
	saved := func(question string) object {
		return object{"connection_id": id, "name": "New", "folder_id": library.Personal, "definition": definition(question)}
	}
	for name, ask := range map[string]func(question string) answer{
		"compile": func(q string) answer {
			return colleague.send("POST", "/api/connections/"+id+"/builder/compile", object{"definition": definition(q)})
		},
		"choices": func(q string) answer {
			return colleague.send("POST", "/api/connections/"+id+"/builder/choices", object{"definition": definition(q)})
		},
		"run": func(q string) answer {
			return colleague.send("POST", "/api/connections/"+id+"/builder/run", object{"definition": definition(q)})
		},
		"export": func(q string) answer {
			return colleague.send("POST", "/api/connections/"+id+"/builder/export", object{"definition": definition(q)})
		},
		"create": func(q string) answer { return colleague.send("POST", "/api/questions", builtOn(id, definition(q))) },
		"change": func(q string) answer {
			return colleague.send("PUT", "/api/questions/"+mine, builtOn(id, definition(q), "version", version))
		},
		"run with a token": func(q string) answer {
			return token.send("POST", "/api/v1/connections/"+id+"/run", object{"definition": definition(q)})
		},
		"create with a token": func(q string) answer { return token.send("POST", "/api/v1/questions", saved(q)) },
		"create with that of an administrator": func(q string) answer {
			return tokenOfAdministrator.send("POST", "/api/v1/questions", saved(q))
		},
		"change with a token": func(q string) answer {
			return token.send("PATCH", "/api/v1/questions/"+mine, object{"version": version, "definition": definition(q)})
		},
	} {
		said := func(question string) string {
			got := ask(question)
			if strings.Contains(got.body, "Zebra") {
				t.Errorf("%s names what is hidden: %s", name, got.body)
			}
			if got.status < 400 {
				return got.body
			}
			return got.failure()
		}
		missing := said(missingID)
		for _, question := range []string{hidden, archived} {
			if got := said(question); got != missing {
				t.Errorf("%s says %q for a hidden question, and %q for a missing one", name, got, missing)
			}
		}
	}
}

// Nobody gets something of a private question through one that they can see.
func TestSourcesStayPrivate(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	owner, colleague := a.sql(id, "Owner"), a.sql(id, "Colleague")
	private := owner.build(id, countItems, "name", "Counted", "folder_id", library.Personal)
	on := func(question string) object { return with(countItems, "source", readingFrom(question)) }

	owner.send("POST", "/api/questions", builtOn(id, on(private))).wantError(http.StatusConflict, "reads_private")
	a.admin.send("POST", "/api/questions", builtOn(id, on(private), "folder_id", library.Personal)).wantError(http.StatusConflict, "reads_private")
	reader := owner.build(id, on(private), "folder_id", library.Personal)
	owner.runAt("/api/questions/"+reader+"/run", object{})
	owner.send("POST", "/api/library/move", moveTo(library.Top, ref("question", reader))).wantError(http.StatusConflict, "reads_private")
	owner.send("POST", "/api/library/transfer", with(these(ref("question", reader)), "owner_id", colleague.id)).wantError(http.StatusConflict, "reads_private")
	owner.send("POST", "/api/library/archive", these(ref("question", private))).want(http.StatusNoContent)
	owner.send("POST", "/api/library/move", moveTo(library.Top, ref("question", reader))).wantError(http.StatusConflict, "reads_private")
	owner.send("POST", "/api/library/restore", these(ref("question", private))).want(http.StatusNoContent)

	// A copy of a dashboard brings its questions along, and follows the same rule.
	board := owner.send("POST", "/api/dashboards", object{"name": "Counts", "folder_id": library.Personal, "cards": []object{cardFor(reader)}}).want(http.StatusCreated).id()
	copied := object{"name": "Copy", "folder_id": library.Top, "with_questions": true}
	owner.send("POST", "/api/dashboards/"+board+"/copy", copied).wantError(http.StatusConflict, "reads_private")
	owner.send("POST", "/api/dashboards/"+board+"/copy", with(copied, "folder_id", library.Personal)).want(http.StatusCreated)

	// Both together can go.
	owner.send("POST", "/api/library/move", moveTo(library.Top, ref("question", reader), ref("question", private))).want(http.StatusNoContent)
	colleague.runAt("/api/questions/"+reader+"/run", object{})
	owner.send("POST", "/api/library/move", moveTo(library.Personal, ref("question", private))).wantError(http.StatusConflict, "reads_private")
	owner.send("POST", "/api/library/move", moveTo(library.Personal, ref("question", reader), ref("question", private))).want(http.StatusNoContent)
	colleague.send("POST", "/api/questions/"+reader+"/run", object{}).want(http.StatusNotFound)

	// What a colleague has for themselves is no obstacle, and is not told. It stops.
	shared := owner.build(id, countItems)
	theirs := colleague.build(id, on(shared), "folder_id", library.Personal)
	uses := map[string]access.Use{"": {OwnerID: colleague.id, Need: access.Need{ConnectionID: id, Level: access.View, QuestionID: theirs}}}
	ended := func() int {
		found, err := access.Ended(t.Context(), a.metadata, uses)
		if err != nil {
			t.Fatal(err)
		}
		return len(found)
	}
	if ended() != 0 {
		t.Error("the query of a colleague ended")
	}
	if usage := owner.send("GET", "/api/questions/"+shared+"/usage", nil).want(http.StatusOK); strings.Contains(usage.body, theirs) {
		t.Errorf("the owner learns of %s", usage.body)
	}
	owner.send("POST", "/api/library/move", moveTo(library.Personal, ref("question", shared))).want(http.StatusNoContent)
	if ended() != 1 {
		t.Error("the query of a colleague goes on after the source became private")
	}
	run := "/api/questions/" + theirs + "/run"
	colleague.send("POST", run, object{}).wantError(http.StatusUnprocessableEntity, "invalid_definition")
	// They can still rename and share it, as if the source was deleted: a refusal would say that it is not.
	colleague.send("PUT", "/api/questions/"+theirs, builtOn(id, on(shared), "name", "Renamed", "version", 1)).want(http.StatusOK)
	colleague.send("POST", "/api/library/move", moveTo(library.Top, ref("question", theirs))).want(http.StatusNoContent)
	if got := colleague.send("POST", run, object{}).failure(); !strings.Contains(got, "does not exist, or you cannot see it") {
		t.Errorf("the colleague reads %q", got)
	}
}

// The new owner of a dashboard gets a copy of a question that something else of the old one reads.
func TestSourcesOfTheOldOwnerStay(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	id := a.connection()
	owner, colleague := a.sql(id, "Owner"), a.sql(id, "Colleague")
	source := owner.build(id, countItems, "folder_id", library.Personal)
	reader := owner.build(id, with(countItems, "source", readingFrom(source)), "folder_id", library.Personal)
	board := owner.dashboardIn(library.Personal, cardFor(source))
	owner.send("POST", "/api/library/transfer", with(these(ref("dashboard", board)), "owner_id", colleague.id, "with_questions", true)).want(http.StatusNoContent)
	owner.runAt("/api/questions/"+reader+"/run", object{})
	card := cardsOf(colleague.send("GET", "/api/dashboards/"+board, nil).want(http.StatusOK).decode())[0]
	colleague.runAt("/api/dashboards/"+board+"/cards/"+card["id"].(string)+"/run", object{})
}

func TestSourcesOfWhatIsPublic(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn, tokensOn)
	a.createItems()
	id := a.connection()
	editor := a.sql(id, "Editor")
	source := editor.build(id, byState, "parameters", []object{from})
	reader := editor.build(id, averages(source))
	link, _ := editor.share(a.dashboard(cardFor(reader))["id"].(string), object{})
	if body := link.only().want(http.StatusOK).body; !strings.Contains(body, `["new",`) {
		t.Errorf("the visitor gets %s", body)
	}
	editor.wantMarks("the table of the source", id, "items")

	// A token cannot change what a visitor sees, also not through the source.
	token := editor.issue("Program", allScopes...)
	token.send("PATCH", "/api/v1/questions/"+source, object{"version": 1, "definition": countItems}).wantError(http.StatusConflict, "goes_out")
	// A person can, and it is in the audit log.
	before := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.audit_events WHERE action = 'public_dashboard_changed'")
	editor.send("PUT", "/api/questions/"+source, builtOn(id, byState, "parameters", []object{with(from, "default_value", "2")}, "version", 1)).want(http.StatusOK)
	if after := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.audit_events WHERE action = 'public_dashboard_changed'"); after != before+1 {
		t.Errorf("%d events", after-before)
	}
	editor.send("POST", "/api/library/archive", these(ref("question", source))).want(http.StatusNoContent)
	if body := link.only().body; strings.Contains(body, `["new",`) || strings.Contains(body, "source") || strings.Contains(body, "another") {
		t.Errorf("without the source, the visitor gets %s", body)
	}
}

func TestProgramsUseFormulasAndSources(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	a.createItems()
	id := a.connection()
	token := a.sql(id, "Editor").issue("Program", allScopes...)
	create := func(definition object) object {
		return token.send("POST", "/api/v1/questions", object{"connection_id": id, "name": "Built", "folder_id": library.Top, "definition": definition}).want(http.StatusCreated).decode()
	}
	first := create(object{
		"source": object{"schema": "public", "table": "items"}, "formulas": []object{{"name": "gross", "operands": []object{{"column": "price"}, {"operator": "times", "number": "1.19"}}}},
		"columns": []object{{"column": "state"}, {"formula": "gross", "aggregate": "sum", "label": "gross"}},
		"filters": []object{{"column": "id", "operator": "less", "operands": []string{"3"}}, {"formula": "gross", "operator": "greater", "operands": []string{"15"}}}, "match_any": true,
	})
	second := create(object{"source": object{"question_id": first["id"]}, "columns": []object{{"column": "gross", "aggregate": "sum", "label": "total"}}})
	source := second["definition"].(object)["source"]
	if fmt.Sprint(source) != fmt.Sprint(object{"alias": "source", "question_id": first["id"]}) {
		t.Errorf("source = %v", source)
	}
	got := token.send("POST", "/api/v1/questions/"+second["id"].(string)+"/run", object{}).want(http.StatusOK)
	want := rowsOf(a.admin.run(id, "SELECT sum(price * 1.19) FROM items WHERE id < 3 OR price * 1.19 > 15"))
	if want == "" || !strings.Contains(got.body, want) {
		t.Errorf("got %s, want %s", got.body, want)
	}
}

// The filter of a dashboard can leave a single value of a column, and then a split by it has one group.
func TestNextStepsLeaveOutWhatAFilterHolds(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData("CREATE TABLE sales (id int PRIMARY KEY, day date, country text, channel text); GRANT SELECT ON sales TO PUBLIC")
	path := "/api/connections/" + a.connection() + "/builder/steps"
	body := object{
		"definition": object{"source": object{"alias": "sales", "schema": "public", "table": "sales"},
			"columns": []object{column("sales", "day", "time_bucket", "month"), {"aggregate": "count"}},
			"filters": []object{column("sales", "country", "operator", "in", "parameter", "land")}},
		"parameters": []object{{"name": "land", "label": "", "type": "text", "multiple": true, "default_value": nil, "default_values": []string{"IT"}, "required": false}},
		"behind":     object{"groups": []object{{"column": 0, "values": []string{"2026-06-01"}}}},
	}
	for name, test := range map[string]struct {
		values any
		want   string
	}{
		"one":         {object{"land": "IT"}, "channel; channel"},
		"two":         {object{"land": []string{"IT", "SE"}}, "country channel; country channel"},
		"none":        {object{"land": nil}, "country channel; country channel"},
		"the default": {nil, "channel; channel"},
	} {
		answer := a.admin.send("POST", path, with(body, "values", test.values)).want(http.StatusOK).decode()
		steps, columns := []string{}, []string{}
		for _, s := range answer["steps"].([]any) {
			if step := s.(object); step["kind"] == "split" {
				steps = append(steps, fmt.Sprint(step["split_by"]))
			}
		}
		for _, c := range answer["compare"].(object)["columns"].([]any) {
			if title := fmt.Sprint(c.(object)["title"]); title != "day" {
				columns = append(columns, title)
			}
		}
		if got := strings.Join(steps, " ") + "; " + strings.Join(columns, " "); got != test.want {
			t.Errorf("%s: %s, want %s", name, got, test.want)
		}
	}
}
