//go:build integration

package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testdb"
)

// releases is a question whose rows are events.
const releases = "SELECT DATE '2026-03-12' AS day, 'Release 2.0' AS name"

func (p *person) event(name, folder string, changes ...any) string {
	p.a.t.Helper()
	return p.send("POST", "/api/events", with(object{"name": name, "day": "2026-03-12", "folder_id": folder}, changes...)).want(http.StatusCreated).id()
}

func (p *person) eventQuestion(question, folder string) string {
	p.a.t.Helper()
	return p.send("POST", "/api/event-questions", object{"question_id": question, "time_column": "day", "name_column": "name", "folder_id": folder}).want(http.StatusCreated).id()
}

// onScreen is an event as somebody has it on the screen.
func (p *person) onScreen(id string) object {
	p.a.t.Helper()
	for _, e := range p.send("GET", "/api/events", nil).want(http.StatusOK).decode()["events"].([]any) {
		if e.(object)["id"] == id {
			return object{"id": id, "updated_at": e.(object)["updated_at"]}
		}
	}
	return object{"id": id, "updated_at": time.Now()}
}

// seesEvents returns the names of the events and of the questions with events that somebody gets, sorted. query is "", or
// "?folder=…" for a chart.
func (p *person) seesEvents(query string) string {
	p.a.t.Helper()
	got := p.send("GET", "/api/events"+query, nil).want(http.StatusOK).decode()
	names := []string{}
	for _, e := range got["events"].([]any) {
		names = append(names, e.(object)["name"].(string))
	}
	for _, q := range got["questions"].([]any) {
		names = append(names, q.(object)["question"].(object)["name"].(string))
	}
	slices.Sort(names)
	return strings.Join(names, ", ")
}

func TestEvents(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	editor, viewer := a.person("Editor", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	id := editor.send("POST", "/api/events", object{"name": " Release 2.0 ", "description": "The new shop", "day": "2026-03-12"}).want(http.StatusCreated).id()
	got := viewer.send("GET", "/api/events", nil).want(http.StatusOK).decode()["events"].([]any)[0].(object)
	if got["name"] != "Release 2.0" || got["description"] != "The new shop" || got["day"] != "2026-03-12" || got["at"] != nil || got["folder_id"] != library.Top || got["author"].(object)["name"] != "Editor" {
		t.Errorf("the event is %v", got)
	}
	// Another editor can change it, as everything of the team.
	changed := a.admin.send("PUT", "/api/events/"+id, object{"name": "Release 2.1", "at": "2026-03-12T09:30:00+01:00"}).want(http.StatusOK).decode()
	if changed["name"] != "Release 2.1" || changed["day"] != nil || !strings.HasPrefix(changed["at"].(string), "2026-03-12T") || changed["author"].(object)["name"] != "Editor" {
		t.Errorf("changed to %v", changed)
	}
	if at, err := time.Parse(time.RFC3339, changed["at"].(string)); err != nil || !at.Equal(time.Date(2026, 3, 12, 8, 30, 0, 0, time.UTC)) {
		t.Errorf("the time is %v", changed["at"])
	}
	for _, body := range []object{{"day": "2026-03-12"}, {"name": "A\nB", "day": "2026-03-12"}, {"name": strings.Repeat("a", 201), "day": "2026-03-12"}} {
		editor.send("POST", "/api/events", body).wantError(http.StatusUnprocessableEntity, "invalid_name")
	}
	for _, body := range []object{{}, {"day": "2026-02-30"}, {"day": "12.3.2026"}, {"day": "0000-01-01"}, {"day": "2026-03-12", "at": "2026-03-12T09:30:00Z"}, {"at": "0001-01-01T00:00:00Z"}} {
		editor.send("POST", "/api/events", with(body, "name", "A")).wantError(http.StatusUnprocessableEntity, "invalid_time")
	}
	editor.send("POST", "/api/events", object{"name": "A", "day": "2026-03-12", "folder_id": missingID}).wantError(http.StatusUnprocessableEntity, "unknown_folder")
	viewer.send("DELETE", "/api/events/"+id, nil).want(http.StatusForbidden)
	editor.send("DELETE", "/api/events/"+id, nil).want(http.StatusNoContent)
	if got := viewer.seesEvents(""); got != "" {
		t.Errorf("after it was deleted: %s", got)
	}
}

// The folder decides who sees an event, and on which charts.
func TestEventsFollowTheirFolder(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	editor, other, viewer := a.person("Editor", server.RoleEditor), a.person("Other", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	sales := editor.folder("Sales", nil)
	italy, finance := editor.folder("Italy", sales), editor.folder("Finance", nil)
	editor.event("everywhere", library.Top)
	inSales := editor.event("in sales", sales)
	editor.event("in italy", italy)
	mine := editor.event("mine", library.Personal)
	for _, test := range []struct {
		who         *person
		query, want string
	}{
		{editor, "", "everywhere, in italy, in sales, mine"},
		{viewer, "", "everywhere, in italy, in sales"},
		{other, "", "everywhere, in italy, in sales"},
		// An administrator may open it, but it is on none of their charts.
		{a.admin, "", "everywhere, in italy, in sales"},
		{editor, "?folder=" + library.Top, "everywhere, mine"},
		{editor, "?folder=" + sales, "everywhere, in sales, mine"},
		{viewer, "?folder=" + italy, "everywhere, in italy, in sales"},
		{viewer, "?folder=" + finance, "everywhere"},
		{editor, "?folder=personal", "everywhere, mine"},
		{a.admin, "?folder=personal", "everywhere"},
	} {
		if got := test.who.seesEvents(test.query); got != test.want {
			t.Errorf("%s with %q sees %s, want %s", test.who.email, test.query, got, test.want)
		}
	}
	other.send("PUT", "/api/events/"+mine, object{"name": "New", "day": "2026-03-12"}).want(http.StatusNotFound)
	// Nobody takes something away from the team that is not theirs.
	other.send("PUT", "/api/events/"+inSales, object{"name": "in sales", "day": "2026-03-12", "folder_id": library.Personal}).wantError(http.StatusForbidden, "not_owner")
	editor.send("PUT", "/api/events/"+inSales, object{"name": "in sales", "day": "2026-03-12", "folder_id": library.Personal}).want(http.StatusOK)
	if got := viewer.seesEvents(""); got != "everywhere, in italy" {
		t.Errorf("after one became private: %s", got)
	}

	// A folder with events is not empty, and they move up with it.
	editor.send("DELETE", "/api/folders/"+italy, nil).wantError(http.StatusConflict, "folder_not_empty")
	editor.send("DELETE", "/api/folders/"+italy+"?contents=move", nil).want(http.StatusNoContent)
	if got := viewer.seesEvents("?folder=" + sales); got != "everywhere, in italy" {
		t.Errorf("after the folder was deleted: %s", got)
	}
	deep := editor.folder("Deep", sales)
	editor.event("deep", deep)
	editor.send("DELETE", "/api/folders/"+sales+"?contents=archive", nil).want(http.StatusNoContent)
	if got := viewer.seesEvents("?folder=" + library.Top); got != "deep, everywhere, in italy" {
		t.Errorf("after its contents were archived: %s", got)
	}
}

func TestEventsFromAQuestion(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection("time_zone", "Europe/Stockholm")
	editor, viewer, stranger := a.person("Editor", server.RoleEditor), a.person("Viewer", server.RoleViewer), a.person("Stranger", server.RoleEditor)
	a.grant(connection, editor, access.SQL)
	a.grant(connection, viewer, access.View)
	run := func(sql string) object {
		t.Helper()
		id := editor.eventQuestion(a.question(connection, sql, "name", "Releases"), library.Top)
		return viewer.send("POST", "/api/event-questions/"+id+"/run", object{}).want(http.StatusOK).decode()
	}
	for _, test := range []struct{ sql, events, rest string }{
		{releases, "[map[day:2026-03-12 description: name:Release 2.0]]", "false 0"},
		// The day on which the clocks change has 23 hours there.
		{"SELECT TIMESTAMPTZ '2026-03-29 01:30:00+00' AS day, 'A' AS name", "[map[at:2026-03-29T03:30:00+02:00 description: name:A]]", "false 0"},
		{"SELECT TIMESTAMP '2026-03-29 14:00:00.5' AS day, E' A\\n  B ' AS name", "[map[description: local:2026-03-29T14:00:00.5 name:A B]]", "false 0"},
		{"SELECT * FROM (VALUES (DATE 'infinity', 'A'), (NULL, 'B'), ('2026-01-01', NULL), ('2026-01-01', ' '), ('10000-01-01', 'C'), ('2026-01-02', 'D')) v (day, name)", "[map[day:2026-01-02 description: name:D]]", "false 5"},
		{"SELECT DATE '2026-01-01' AS day, 'x' AS name FROM generate_series(1, 0)", "[]", "false 0"},
	} {
		got := run(test.sql)
		if events, rest := fmt.Sprint(got["events"]), fmt.Sprint(got["more"], got["skipped"]); events != test.events || rest != test.rest {
			t.Errorf("%s: %s and %s, want %s and %s", test.sql, events, rest, test.events, test.rest)
		}
	}
	many := run("SELECT DATE '2026-01-01' + n AS day, 'Event ' || n AS name FROM generate_series(1, 600) n")
	if len(many["events"].([]any)) != 500 || many["more"] != true {
		t.Errorf("%d of 600 events, more is %v", len(many["events"].([]any)), many["more"])
	}
	if entries := viewer.history("/api/executions"); len(entries) != 6 || entries[0]["question"].(object)["name"] != "Releases" {
		t.Errorf("the history of whoever looked has %v", entries)
	}

	question := a.question(connection, releases, "name", "Private soon")
	id := editor.eventQuestion(question, library.Top)
	editor.eventQuestion(question, library.Personal) // It is still one question.
	path := "/api/event-questions/" + id
	failing := func(sql, code string) {
		t.Helper()
		other := editor.eventQuestion(a.question(connection, sql), library.Top)
		viewer.send("POST", "/api/event-questions/"+other+"/run", object{}).wantError(http.StatusUnprocessableEntity, code)
	}
	failing("SELECT 1 AS other", "missing_column")
	failing("SELECT 'text' AS day, 'A' AS name", "invalid_time_column")
	// Who may not see the SQL learns no more about it than from the question itself.
	broken := editor.eventQuestion(a.question(connection, "SELECT zebra AS day, 1 AS name"), library.Top)
	if got := viewer.send("POST", "/api/event-questions/"+broken+"/run", object{}).want(http.StatusUnprocessableEntity); strings.Contains(got.body, "zebra") {
		t.Errorf("a viewer reads the SQL in %s", got.body)
	}

	// Without access to the connection, nobody learns that there are some.
	if got := stranger.seesEvents(""); got != "" {
		t.Errorf("a stranger sees %s", got)
	}
	for _, body := range []object{{"question_id": question, "time_column": "day", "name_column": "name"}, {"question_id": missingID, "time_column": "day", "name_column": "name"}} {
		stranger.send("POST", "/api/event-questions", body).want(http.StatusNotFound)
	}
	stranger.send("POST", path+"/run", object{}).want(http.StatusNotFound)
	stranger.send("DELETE", path, nil).want(http.StatusNotFound)

	// The same once the question is private, or in the archive.
	for _, hide := range []func(){
		func() {
			a.admin.send("POST", "/api/library/move", moveTo(library.Personal, ref("question", question))).want(http.StatusNoContent)
		},
		func() {
			a.admin.send("POST", "/api/library/move", moveTo(library.Top, ref("question", question))).want(http.StatusNoContent)
			viewer.send("POST", path+"/run", object{}).want(http.StatusOK)
			a.admin.send("DELETE", "/api/questions/"+question, nil).want(http.StatusNoContent)
		},
	} {
		hide()
		if body := viewer.send("GET", "/api/events", nil).want(http.StatusOK).body; strings.Contains(body, "Private soon") {
			t.Errorf("a hidden question is in %s", body)
		}
		viewer.send("POST", path+"/run", object{}).want(http.StatusNotFound)
	}
	// Only of the archive it is said that events are missing. Viewers do not see what is there, and get no name.
	for who, want := range map[*person]string{editor: "[map[name:Private soon]]", viewer: "[map[]]", stranger: "[]"} {
		for _, query := range []string{"", "?folder=" + library.Top} {
			if got := fmt.Sprint(who.send("GET", "/api/events"+query, nil).want(http.StatusOK).decode()["archived_questions"]); got != want {
				t.Errorf("the archive has %s, want %s", got, want)
			}
		}
	}
	a.admin.send("POST", "/api/library/delete", these(ref("question", question))).want(http.StatusNoContent)
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.event_questions WHERE id = $1", id); n != 0 {
		t.Error("it is there without its question")
	}

	// What is private is not for the team.
	own := editor.send("POST", "/api/questions", questionOn(connection, releases, "folder_id", library.Personal)).want(http.StatusCreated).id()
	body := object{"question_id": own, "time_column": "day", "name_column": "name", "folder_id": library.Top}
	editor.send("POST", "/api/event-questions", body).wantError(http.StatusUnprocessableEntity, "private_question")
	editor.send("POST", "/api/event-questions", with(body, "folder_id", library.Personal)).want(http.StatusCreated)
}

// timeChart is how a question is drawn that has days.
var timeChart = object{"type": "line", "x_column": "day", "series": []object{{"column": "n", "label": ""}}}

const perDay = "SELECT DATE '2026-03-01' + n AS day, n FROM generate_series(1, 20) n"

// eventsOf returns the names of the events of a link, or of the first card of what a visitor sees.
func eventsOf(of object) string {
	names := []string{}
	if of["cards"] != nil {
		of = cardsOf(of)[0]
	}
	events, _ := of["events"].([]any)
	for _, e := range events {
		names = append(names, e.(object)["name"].(string))
	}
	return strings.Join(names, ", ")
}

// tellsOfEvents reports whether an answer says that there are events, or could be. That a chart does not hide them is in all.
func tellsOfEvents(body string) bool {
	return strings.Contains(body, `"events"`) || strings.Contains(body, `"hide_events":true`)
}

// Visitors see only what somebody chose for exactly this link.
func TestVisitorsSeeOnlyChosenEvents(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	connection := a.connection("time_zone", "Europe/Stockholm")
	editor := a.person("Editor", server.RoleEditor)
	a.grant(connection, editor, access.SQL)
	sales, finance := editor.folder("Sales", nil), editor.folder("Finance", nil)
	question := a.question(connection, perDay, "visualization", timeChart)
	board := editor.send("POST", "/api/dashboards", object{"name": "Board", "folder_id": sales, "cards": []object{cardFor(question)}}).want(http.StatusCreated).id()
	path := "/api/dashboards/" + board
	release, launch := editor.event("Release", library.Top, "description", "The new shop"), editor.event("Launch", sales, "day", nil, "at", "2026-03-10T08:00:00Z")
	audit, secret, ofOthers := editor.event("Audit", finance), editor.event("Secret", library.Personal), a.admin.event("Of the administrator", library.Personal)
	source := editor.eventQuestion(a.question(connection, "SELECT DATE '2026-03-05' AS day, 'Zebra from a question' AS name"), library.Top)

	plain, _ := editor.share(board, object{})
	if got := plain.open().want(http.StatusOK); tellsOfEvents(got.body) || strings.Contains(got.body, "Release") {
		t.Errorf("without a choice, visitors get %s", got.body)
	}
	// What the page would not draw, what is private and what is no written event cannot be chosen, and all look alike.
	for _, id := range []string{audit, secret, ofOthers, source, missingID, "x"} {
		editor.send("POST", path+"/share-links", object{"events": []object{editor.onScreen(release), {"id": id, "updated_at": time.Now()}}}).wantError(http.StatusConflict, "events_changed")
	}
	link, linkID := editor.share(board, object{"events": []object{editor.onScreen(release), editor.onScreen(launch), editor.onScreen(release)}})
	_, cards := link.cards()
	if want := "[map[day:2026-03-12 description:The new shop name:Release] map[description: local:2026-03-10T09:00:00 name:Launch]]"; fmt.Sprint(cards[0]["events"]) != want {
		t.Errorf("visitors get %v", cards[0]["events"])
	}
	if got := link.open().body; strings.Contains(got, release) || strings.Contains(got, editor.id) || strings.Contains(got, "Editor") || strings.Contains(got, "Stockholm") {
		t.Errorf("visitors get an identifier or an author: %s", got)
	}
	// Whoever shares can read later which ones they are.
	listed := editor.send("GET", path+"/share-links", nil).want(http.StatusOK).decode()["links"].([]any)
	if eventsOf(listed[0].(object)) != "Release, Launch" || eventsOf(listed[1].(object)) != "" {
		t.Errorf("the list has %v", listed)
	}

	see := func(what, want string) {
		t.Helper()
		got := link.open().want(http.StatusOK)
		if names := eventsOf(got.decode()); names != want {
			t.Errorf("%s, visitors see %q, want %q", what, names, want)
		}
		if want == "" && tellsOfEvents(got.body) {
			t.Errorf("%s, visitors learn that there are events: %s", what, got.body)
		}
	}
	editor.event("Later", library.Top)
	see("after another one was written", "Release, Launch")
	change := func(id, name, folder string) {
		t.Helper()
		editor.send("PUT", "/api/events/"+id, object{"name": name, "day": "2026-03-12", "folder_id": folder}).want(http.StatusOK)
	}
	change(launch, "Launch", finance)
	see("after one went to a folder that is not drawn there", "Release")
	change(launch, "Launch", library.Personal)
	see("after it became private", "Release")
	change(launch, "Unread", sales)
	see("after it came back with another name", "Release")
	change(release, "Release 2.0", library.Top)
	see("after it got another name", "Release 2.0")
	if got := a.admin.events("?kind=sharing"); got[0]["action"] != "public_event_changed" || got[0]["target"].(object)["name"] != "Release 2.0" {
		t.Errorf("the audit log has %v", got[0])
	}

	outside := func(who *person) (names []string) {
		for _, e := range who.send("GET", "/api/events", nil).want(http.StatusOK).decode()["events"].([]any) {
			if e.(object)["outside"] == true {
				names = append(names, e.(object)["name"].(string))
			}
		}
		return names
	}
	if got := outside(editor); !slices.Contains(got, "Release 2.0") {
		t.Errorf("an editor is told that visitors see %v", got)
	}
	if got := outside(a.person("Viewer", server.RoleViewer)); got != nil {
		t.Errorf("a viewer learns that visitors see %v", got)
	}

	put := func(address string, changes ...any) {
		t.Helper()
		now := a.admin.send("GET", address, nil).want(http.StatusOK).decode()
		body := object{"name": now["name"], "version": now["version"], "cards": []object{cardFor(question)}}
		if now["cards"] == nil {
			body = questionOn(connection, perDay, "version", now["version"], "visualization", timeChart)
		}
		a.admin.send("PUT", address, with(body, changes...)).want(http.StatusOK)
	}
	put(path, "hide_events", true)
	see("on a dashboard that hides them", "")
	put(path)
	see("after it showed them again", "Release 2.0")
	put("/api/questions/"+question, "visualization", with(timeChart, "hide_events", true))
	see("with a question that hides them", "")
	put("/api/questions/"+question, "visualization", object{"type": "kpi", "series": []object{{"column": "n", "label": ""}}})
	see("without a chart that could show them", "")
	put("/api/questions/" + question)
	editor.send("DELETE", "/api/events/"+release, nil).want(http.StatusNoContent)
	see("after the last one was deleted", "")

	editor.send("DELETE", "/api/share-links/"+linkID, nil).want(http.StatusNoContent)
	link.open().gone("after it was withdrawn")
	// Nor does a visitor reach the events in another way.
	for _, address := range []string{"/api/events", "/api/public/events"} {
		if got := plain.send("GET", address, nil); got.status != http.StatusUnauthorized && got.status != http.StatusNotFound {
			t.Errorf("%s: %d %s", address, got.status, got.body)
		}
	}
	if got := plain.send("POST", "/api/event-questions/"+source+"/run", object{}); got.status != http.StatusUnauthorized {
		t.Errorf("a visitor runs the question: %d %s", got.status, got.body)
	}
}

func TestEmbedsShowOnlyChosenEvents(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	question := p.api.question(p.orders, "SELECT DATE '2026-03-01' AS day, 1 AS n WHERE {{customer}} <> ''", "parameters", textParameters("customer"), "visualization", timeChart)
	p.make(with(cardFor(question), "mappings", p.mappings[:1]))
	release, secret := p.editor.event("Release", library.Top), p.editor.event("Secret", library.Personal)
	see := func(what, want string) {
		t.Helper()
		got := p.ada().open().want(http.StatusOK)
		if names := eventsOf(got.decode()); names != want || want == "" && tellsOfEvents(got.body) {
			t.Errorf("%s, visitors see %q, want %q: %s", what, names, want, got.body)
		}
	}
	see("without a choice", "")
	body := object{"signed": []string{p.customer}, "events": []object{p.editor.onScreen(secret)}}
	p.save(p.editor, body).wantError(http.StatusConflict, "events_changed")
	see("after a private one was refused", "")
	saved := p.save(p.editor, with(body, "events", []object{p.editor.onScreen(release)})).want(http.StatusOK).decode()["embed"].(object)
	if eventsOf(saved) != "Release" {
		t.Errorf("the embed has %v", saved["events"])
	}
	see("after somebody chose one", "Release")
	p.save(p.editor, object{"signed": []string{p.customer}}).want(http.StatusOK)
	see("after it was saved without a word about events", "Release")
	p.save(p.editor, with(body, "events", []object{})).want(http.StatusOK)
	see("after somebody chose none", "")
}

// A name that changed after somebody read it is never published because of them. One that visitors see already is.
func TestOnlyWhatSomebodyReadIsPublished(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	p.allowLinks()
	question := p.api.question(p.orders, "SELECT DATE '2026-03-01' AS day, 1 AS n WHERE {{customer}} <> ''", "parameters", textParameters("customer"), "visualization", timeChart)
	p.make(with(cardFor(question), "mappings", p.mappings[:1]))
	first, second := p.editor.event("First", library.Top), p.editor.event("Second", library.Top)
	rename := func(id, name string) {
		t.Helper()
		p.editor.send("PUT", "/api/events/"+id, object{"name": name, "day": "2026-03-12"}).want(http.StatusOK)
	}
	links, embed := "/api/dashboards/"+p.board+"/share-links", object{"signed": []string{p.customer}}
	read := []object{p.editor.onScreen(first), p.editor.onScreen(second)}
	rename(second, "Acme leaves")
	p.editor.send("POST", links, object{"events": read}).wantError(http.StatusConflict, "events_changed")
	p.save(p.editor, with(embed, "events", read)).wantError(http.StatusConflict, "events_changed")
	// Nor without saying what was read.
	p.editor.send("POST", links, object{"events": []object{{"id": first}}}).wantError(http.StatusConflict, "events_changed")

	saved := p.save(p.editor, with(embed, "events", read[:1])).want(http.StatusOK).decode()["embed"].(object)
	kept := saved["events"].([]any)[0].(object)
	if kept["id"] != first || kept["name"] != "First" {
		t.Errorf("the embed has %v", kept)
	}
	rename(first, "First again")
	// It is public already, so it stays with whoever changes something else, and a new one still has to be read.
	p.save(p.editor, with(embed, "events", []object{{"id": first}})).want(http.StatusOK)
	p.save(p.editor, with(embed, "events", []object{{"id": first}, read[1]})).wantError(http.StatusConflict, "events_changed")
	p.save(p.editor, with(embed, "events", []object{{"id": first}, p.editor.onScreen(second)})).want(http.StatusOK)
	if got := eventsOf(p.ada().open().want(http.StatusOK).decode()); got != "Acme leaves, First again" {
		t.Errorf("visitors see %s", got)
	}
}

// A choice ends with the move after which its event is not drawn, whatever moved. Otherwise it would come back later.
func TestChosenEventsDoNotComeBack(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	connection := a.connection()
	question := a.question(connection, perDay, "visualization", timeChart)
	editor := a.person("Editor", server.RoleEditor)
	a.grant(connection, editor, access.SQL)
	move := func(folder, dashboard string) {
		t.Helper()
		editor.send("POST", "/api/library/move", moveTo(folder, ref("dashboard", dashboard))).want(http.StatusNoContent)
	}
	into := func(folder string, parent any) {
		t.Helper()
		editor.send("PATCH", "/api/folders/"+folder, object{"parent_id": parent}).want(http.StatusOK)
	}
	for _, test := range []struct {
		name string
		// there and back move something, and the event gets another name between them.
		there, back func(board, outer, inner, event string)
		want        string
	}{
		{"the dashboard moves", func(board, _, _, _ string) { move(library.Top, board) }, func(board, _, inner, _ string) { move(inner, board) }, "Everywhere"},
		{"the dashboard becomes private", func(board, _, _, _ string) { move(library.Personal, board) }, func(board, _, inner, _ string) { move(inner, board) }, ""},
		{"the folder moves", func(_, _, inner, _ string) { into(inner, library.Top) }, func(_, outer, inner, _ string) { into(inner, outer) }, "Everywhere"},
		{"the event moves", func(_, _, _, event string) {
			editor.send("PUT", "/api/events/"+event, object{"name": "Chosen", "day": "2026-03-12", "folder_id": library.Personal}).want(http.StatusOK)
		}, func(_, outer, _, event string) {
			editor.send("PUT", "/api/events/"+event, object{"name": "Unread", "day": "2026-03-12", "folder_id": outer}).want(http.StatusOK)
		}, "Everywhere"},
		{"the folder is moved to where it is drawn too", func(_, outer, _, _ string) { into(outer, editor.folder("Above "+outer, nil)) }, func(string, string, string, string) {}, "Everywhere, Unread"},
	} {
		outer := editor.folder("Outer "+test.name, nil)
		inner := editor.folder("Inner "+test.name, outer)
		event, everywhere := editor.event("Chosen", outer), editor.event("Everywhere", library.Top)
		board := editor.send("POST", "/api/dashboards", object{"name": "Board", "folder_id": inner, "cards": []object{cardFor(question)}}).want(http.StatusCreated).id()
		link, _ := editor.share(board, object{"events": []object{editor.onScreen(event), editor.onScreen(everywhere)}})
		if got := eventsOf(link.open().want(http.StatusOK).decode()); got != "Chosen, Everywhere" {
			t.Fatalf("before %s: %s", test.name, got)
		}
		test.there(board, outer, inner, event)
		editor.send("PUT", "/api/events/"+event, object{"name": "Unread", "day": "2026-03-12", "folder_id": outer}).want(http.StatusOK)
		test.back(board, outer, inner, event)
		if got := eventsOf(link.open().want(http.StatusOK).decode()); got != test.want {
			t.Errorf("after %s and back, visitors see %q, want %q", test.name, got, test.want)
		}
		editor.send("DELETE", "/api/events/"+everywhere, nil).want(http.StatusNoContent)
	}
}

// Whoever changes an event while somebody makes it public waits for them, and the audit log has the change then.
func TestChangesToAnEventThatBecomesPublicAreRecorded(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	connection := a.connection()
	board := a.dashboard(cardFor(a.question(connection, perDay, "visualization", timeChart)))["id"].(string)
	_, link := a.admin.share(board, object{})
	for _, method := range []string{"PUT", "DELETE"} {
		event := a.admin.event("Release", library.Top)
		other := testdb.Connect(t, a.metadataURL, a.config.DatabaseSchema)
		tx, err := other.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(t.Context(), "INSERT INTO plotgres.share_link_events (link_id, event_id) VALUES ($1, $2)", link, event); err != nil {
			t.Fatal(err)
		}
		done := make(chan int, 1)
		go func() {
			done <- a.admin.send(method, "/api/events/"+event, object{"name": "Changed", "day": "2026-03-12"}).status
		}()
		a.await("waiting for the event", func() bool {
			return scan[int](t, a.metadata, "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'") > 0
		})
		if err := tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		if status := <-done; status >= 300 {
			t.Fatalf("%s: %d", method, status)
		}
		if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.audit_events WHERE action = 'public_event_changed' AND target_id = $1", event); n != 1 {
			t.Errorf("%s of an event that became public is recorded %d times", method, n)
		}
	}
}

// What a click does and what happened are apart for visitors: one never tells of the other, and neither changes it.
func TestClicksAndEventsForVisitorsAreApart(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	connection := a.connection()
	question := a.question(connection, "SELECT day, n FROM ("+perDay+") d WHERE n >= {{least}}", "visualization", timeChart,
		"parameters", []object{parameter("least", "integer", "default_value", "1")})
	board := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "filters": []object{filter("least", "integer")},
		"cards": []object{with(cardFor(question), "mappings", feeds("least", "least"), "click", clickTo("filter", "values", []object{{"column": "n", "filter": "least"}}))}}).want(http.StatusCreated).id()
	event := a.admin.event("Zebra release", library.Top)
	source := a.admin.eventQuestion(a.question(connection, "SELECT DATE '2026-03-05' AS day, 'Zebra from a question' AS name"), library.Top)
	plain, _ := a.admin.share(board, object{})
	chosen, _ := a.admin.share(board, object{"events": []object{a.admin.onScreen(event)}})

	_, without := plain.cards()
	_, with := chosen.cards()
	if without[0]["click"] == nil || tellsOfEvents(encoded(t, without[0])) {
		t.Errorf("without events, the card is %v", without[0])
	}
	if encoded(t, without[0]["click"]) != encoded(t, with[0]["click"]) || eventsOf(object{"events": with[0]["events"]}) != "Zebra release" {
		t.Errorf("with events, the card is %v", with[0])
	}
	if body := chosen.open().body; strings.Contains(body, event) || strings.Contains(body, source) || strings.Contains(body, "from a question") {
		t.Errorf("visitors read %s", body)
	}
	// An event is no value of a filter, and choosing a part does not change which events there are.
	dashboard, cards := chosen.cards()
	ran := chosen.run(dashboard, cards[0], object{"least": "5"}).want(http.StatusOK)
	if strings.Contains(ran.body, "Zebra") {
		t.Errorf("the rows have the event: %s", ran.body)
	}
}

// Whoever moves or deletes something reads before what visitors see of it.
func TestUsageNamesTheEventsOfVisitors(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	connection := a.connection("default_access", "view")
	editor, viewer := a.person("Editor", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	outer := editor.folder("Outer", nil)
	inner := editor.folder("Inner", outer)
	question := a.question(connection, perDay, "visualization", timeChart)
	board := editor.send("POST", "/api/dashboards", object{"name": "Board", "folder_id": inner, "cards": []object{cardFor(question)}}).want(http.StatusCreated).id()
	event := editor.event("Release", outer)
	editor.event("Not chosen", outer)
	seen := func(who *person, path string) string {
		t.Helper()
		found, _ := who.send("GET", path+"/usage", nil).want(http.StatusOK).decode()["visitor_events"].([]any)
		names := []string{}
		for _, e := range found {
			names = append(names, e.(object)["name"].(string)+" in "+map[any]string{outer: "outer"}[e.(object)["folder_id"]])
		}
		return strings.Join(names, ", ")
	}
	places := []string{"/api/dashboards/" + board, "/api/folders/" + inner, "/api/folders/" + outer, "/api/folders/" + library.Top}
	want := func(what, events string) {
		t.Helper()
		for _, path := range places {
			if got := seen(editor, path); got != events {
				t.Errorf("%s, %s names %q, want %q", what, path, got, events)
			}
		}
	}
	want("without a link", "")
	editor.share(board, object{"events": []object{editor.onScreen(event)}})
	want("with a link", "Release in outer")
	if got := seen(viewer, places[0]); got != "" {
		t.Errorf("a viewer learns that visitors see %s", got)
	}
	if got := seen(editor, "/api/folders/"+editor.folder("Beside", nil)); got != "" {
		t.Errorf("another folder names %s", got)
	}
	// One request for as many as somebody can move, some of them without events.
	items := []object{ref("dashboard", board)}
	for range 30 {
		items = append(items, ref("dashboard", editor.send("POST", "/api/dashboards", object{"name": "Plain", "cards": []object{}}).want(http.StatusCreated).id()))
	}
	preview := editor.send("POST", "/api/library/move/preview", these(items...)).want(http.StatusOK).decode()["visitor_events"].([]any)
	if len(preview) != 1 || preview[0].(object)["name"] != "Release" || preview[0].(object)["folder_id"] != outer {
		t.Errorf("before a move of many, the server names %v", preview)
	}
	a.exec("UPDATE plotgres.share_links SET created_at = now() - interval '2 days', expires_at = now() - interval '1 day'")
	want("after the link ended", "")

	gives := func(who *person) any {
		return who.send("GET", "/api/questions/"+question+"/usage", nil).want(http.StatusOK).decode()["gives_events"]
	}
	if gives(viewer) != false {
		t.Error("a question gives events before somebody chose it")
	}
	a.admin.send("POST", "/api/event-questions", object{"question_id": question, "time_column": "day", "name_column": "n", "folder_id": library.Personal}).want(http.StatusCreated)
	if gives(viewer) != false || gives(a.admin) != true {
		t.Errorf("what is personal: %v for a viewer, %v for whoever chose it", gives(viewer), gives(a.admin))
	}
	editor.send("POST", "/api/event-questions", object{"question_id": question, "time_column": "day", "name_column": "n"}).want(http.StatusCreated)
	if gives(viewer) != true {
		t.Error("nobody is told that a question gives events")
	}
}
