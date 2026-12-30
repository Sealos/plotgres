//go:build integration

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testdb"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

// versions returns a page of what somebody sees of the versions of an item, whose address is given.
func (p *person) versions(path string) (all []object, page object) {
	p.a.t.Helper()
	page = p.send("GET", path, nil).want(http.StatusOK).decode()
	for _, v := range page["versions"].([]any) {
		all = append(all, v.(object))
	}
	return all, page
}

// describeVersions has a line for each version: its number, who saved it, and what it says.
func describeVersions(all []object, fields ...string) string {
	lines := []string{}
	for _, v := range all {
		line := fmt.Sprint(v["version"])
		if who, ok := v["saved_by"].(object); ok {
			line += " " + who["name"].(string)
		}
		if v["saved_with_token"] == true {
			line += " token"
		}
		if v["restored_from"] != nil {
			line += fmt.Sprint(" from ", v["restored_from"])
		}
		for _, field := range fields {
			line += fmt.Sprint(" ", v["content"].(object)[field])
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "; ")
}

func encoded(t *testing.T, value any) string {
	t.Helper()
	text, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// restoreVersion also asks before what would happen. That has to change nothing, and has to be what happens then.
func (p *person) restoreVersion(path string, version, current int) answer {
	p.a.t.Helper()
	address := fmt.Sprintf("%s/versions/%d/restore", path, version)
	preview := p.send("POST", address, object{"version": current, "preview": true})
	restored := p.send("POST", address, object{"version": current})
	if preview.status != restored.status {
		p.a.t.Errorf("the preview answered %d %s, and the restore %d %s", preview.status, preview.body, restored.status, restored.body)
	} else if restored.status == http.StatusOK {
		before, after := preview.decode(), restored.decode()
		if encoded(p.a.t, before) != encoded(p.a.t, object{"left_out": after["left_out"], "ends": after["ends"], "outside": after["outside"]}) {
			p.a.t.Errorf("the preview was %s, and the restore %s", preview.body, encoded(p.a.t, after))
		}
	}
	return restored
}

// said returns the sentences of an answer to a restore, or a preview, one in each line.
func said(answer object, about string) string {
	lines := []string{}
	for _, line := range answer[about].([]any) {
		lines = append(lines, line.(string))
	}
	return strings.Join(lines, "\n")
}

func TestVersionsOfAQuestion(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	connection := a.connection()
	owner, colleague := a.sql(connection, "Owner"), a.sql(connection, "Colleague")
	path := "/api/questions/" + owner.send("POST", "/api/questions", questionOn(connection, "SELECT 1", "name", "First", "tags", []string{"sales"})).want(http.StatusCreated).id()
	owner.schedule(strings.TrimPrefix(path, "/api/questions/"), daily)

	colleague.send("PUT", path, questionOn(connection, "SELECT 2", "name", "Second", "tags", []string{}, "version", 1)).want(http.StatusOK)
	owner.issue("Program", allScopes...).send("PATCH", strings.Replace(path, "/api/", "/api/v1/", 1), object{"version": 2, "name": "Third"}).want(http.StatusOK)
	// What was refused is no version.
	owner.send("PUT", path, questionOn(connection, "SELECT 4", "version", 1)).wantError(http.StatusConflict, "version_conflict")
	all, page := owner.versions(path + "/versions")
	if got := describeVersions(all, "name", "sql"); got != "3 Owner token Third SELECT 2; 2 Colleague Second SELECT 2; 1 Owner First SELECT 1" || page["hidden"] != false || page["next_before"] != nil {
		t.Errorf("versions = %s, page = %v", got, page)
	}

	owner.restoreVersion(path, 1, 2).wantError(http.StatusConflict, "version_conflict")
	owner.restoreVersion(path, 3, 3).wantError(http.StatusNotFound, "not_found") // It is what is there.
	owner.restoreVersion(path, 9, 3).wantError(http.StatusNotFound, "not_found")
	asked := func() int { return scan[int](t, a.metadata, "SELECT query_version FROM plotgres.questions") }
	before := asked()
	restored := colleague.restoreVersion(path, 1, 3).want(http.StatusOK).decode()
	if got := fmt.Sprintf("%v %v %v %v", restored["version"], restored["name"], restored["sql"], restored["tags"]); got != "4 First SELECT 1 [sales]" {
		t.Errorf("restored %s", got)
	}
	if asked() != before+1 {
		t.Error("the stored result of the other SQL is still shown")
	}
	all, _ = owner.versions(path + "/versions")
	if got := describeVersions(all, "name"); got != "4 Colleague from 1 First; 3 Owner token Third; 2 Colleague Second; 1 Owner First" {
		t.Errorf("versions = %s", got)
	}
	// An ordinary change is no restored version any more.
	owner.send("PUT", path, questionOn(connection, "SELECT 1", "name", "Fifth", "version", 4)).want(http.StatusOK)
	if all, _ = owner.versions(path + "/versions"); describeVersions(all[:2]) != "5 Owner; 4 Colleague from 1" {
		t.Errorf("versions = %s", describeVersions(all))
	}
}

func TestVersionsComeInPages(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	path := "/api/questions/" + a.question(connection, "SELECT 1")
	for i := 1; i < 25; i++ {
		a.admin.send("PUT", path, questionOn(connection, "SELECT 1", "name", fmt.Sprint("Name ", i+1), "version", i)).want(http.StatusOK)
	}
	// 20 earlier ones are kept.
	found, next := []string{}, ""
	for range 3 {
		all, page := a.admin.versions(path + "/versions" + next)
		for _, v := range all {
			found = append(found, fmt.Sprint(v["version"]))
		}
		if page["next_before"] == nil {
			break
		}
		next = "?before=" + page["next_before"].(string)
	}
	want := []string{}
	for i := 25; i >= 5; i-- {
		want = append(want, fmt.Sprint(i))
	}
	if !slices.Equal(found, want) {
		t.Errorf("versions = %v", found)
	}
	for _, before := range []string{"x", "1_2", "99999999999"} {
		a.admin.send("GET", path+"/versions?before="+before, nil).wantError(http.StatusUnprocessableEntity, "invalid_before")
	}
}

func TestOldVersionsAreDeleted(t *testing.T) {
	t.Parallel()
	a := newAPI(t, func(c *config.Config) { c.VersionDays, c.VersionCount = 30, 3 })
	connection := a.connection()
	question, board := a.question(connection, "SELECT 1"), a.dashboard()["id"].(string)
	for i := 1; i < 6; i++ {
		a.admin.send("PUT", "/api/questions/"+question, questionOn(connection, "SELECT 1", "version", i)).want(http.StatusOK)
		a.admin.send("PUT", "/api/dashboards/"+board, object{"name": "Board", "cards": []any{}, "version": i}).want(http.StatusOK)
	}
	left := func() string {
		return scan[string](t, a.metadata, `SELECT concat_ws(' ', (SELECT string_agg(version::text, ',' ORDER BY version) FROM plotgres.question_versions),
			(SELECT string_agg(version::text, ',' ORDER BY version) FROM plotgres.dashboard_versions))`)
	}
	if got := left(); got != "3,4,5 3,4,5" {
		t.Errorf("left %s", got)
	}
	for _, kind := range []string{"question", "dashboard"} {
		// The third was right for a long time, until yesterday.
		a.exec("UPDATE plotgres." + kind + "_versions SET saved_at = now() - interval '300 days', replaced_at = now() - CASE version WHEN 3 THEN interval '31 days' ELSE interval '1 day' END")
	}
	a.modules.retention.Once(t.Context())
	if got := left(); got != "4,5 4,5" {
		t.Errorf("left %s", got)
	}
	// What is deleted for good takes its versions along.
	items := these(ref("question", question), ref("dashboard", board))
	a.admin.send("POST", "/api/library/archive", items).want(http.StatusNoContent)
	a.admin.send("GET", "/api/questions/"+question+"/versions", nil).wantError(http.StatusNotFound, "not_found")
	a.admin.send("GET", "/api/dashboards/"+board+"/versions", nil).wantError(http.StatusNotFound, "not_found")
	a.admin.send("POST", "/api/library/delete", items).want(http.StatusNoContent)
	if got := left(); got != "" {
		t.Errorf("left %s", got)
	}
}

func TestVersionsNeedTheAccessForThem(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	shop, secret := a.connection(), a.connection("name", "Secret")
	owner, colleague, reader, viewer := a.sql(shop, "Owner"), a.sql(shop, "Colleague"), a.person("Reader", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	a.grant(secret, owner, access.SQL)
	a.grant(shop, reader, access.Explore)
	a.grant(shop, viewer, access.View)
	path := "/api/questions/" + owner.send("POST", "/api/questions", questionOn(shop, "SELECT 'draft'", "name", "Draft", "folder_id", library.Personal)).want(http.StatusCreated).id()
	change := func(connection, sql string, version int) {
		t.Helper()
		owner.send("PUT", path, questionOn(connection, sql, "name", "Named "+sql, "version", version)).want(http.StatusOK)
	}
	change(shop, "SELECT 'private'", 1)
	owner.send("POST", "/api/library/move", moveTo(library.Top, ref("question", strings.TrimPrefix(path, "/api/questions/")))).want(http.StatusNoContent)
	change(secret, "SELECT 'secret'", 2)
	change(shop, "SELECT 'shared'", 3)

	// Who sees the SQL now sees that of the versions that they could have changed.
	for _, test := range []struct {
		who    *person
		want   string
		hidden bool
	}{
		{owner, "4 3 2 1", false}, {a.admin, "4 3 2 1", false},
		// The first was replaced while it was private. The second was shared before that.
		{colleague, "4 2", true},
	} {
		all, page := test.who.versions(path + "/versions")
		numbers := []string{}
		for _, v := range all {
			numbers = append(numbers, fmt.Sprint(v["version"]))
		}
		if got := strings.Join(numbers, " "); got != test.want || page["hidden"] != test.hidden {
			t.Errorf("versions = %s, hidden = %v; want %s", got, page["hidden"], test.want)
		}
		if body := encoded(t, page); test.hidden && (strings.Contains(body, "'secret'") || strings.Contains(body, "raft") || strings.Contains(body, "Secret")) {
			t.Errorf("it tells of what is hidden: %s", body)
		}
	}
	reader.send("GET", path+"/versions", nil).wantError(http.StatusForbidden, "forbidden")
	viewer.send("GET", path+"/versions", nil).want(http.StatusForbidden)
	for _, hidden := range []int{1, 3} {
		colleague.restoreVersion(path, hidden, 4).wantError(http.StatusNotFound, "not_found")
	}
	reader.restoreVersion(path, 2, 4).wantError(http.StatusForbidden, "forbidden")

	// Nobody knows any more who could see what was on a connection that is gone.
	a.admin.send("DELETE", "/api/connections/"+secret, nil).want(http.StatusNoContent)
	if all, page := a.admin.versions(path + "/versions"); len(all) != 3 || page["hidden"] != true {
		t.Errorf("versions = %s", describeVersions(all))
	}
	a.admin.restoreVersion(path, 3, 4).wantError(http.StatusNotFound, "not_found")
}

func TestVersionsWithListsOfDeletedQuestions(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	cities, hidden := a.question(connection, "SELECT 'Rome' AS city"), a.question(connection, "SELECT 1")
	listOf := func(question string) []object {
		return []object{parameter("city", "text", "choices", object{"from": "question", "question_id": question})}
	}
	path := "/api/questions/" + a.question(connection, "SELECT {{city}}::text", "parameters", listOf(cities))
	a.admin.send("PUT", path, questionOn(connection, "SELECT {{city}}::text", "parameters", listOf(hidden), "version", 1)).want(http.StatusOK)
	a.admin.send("PUT", path, questionOn(connection, "SELECT 1", "version", 2)).want(http.StatusOK)
	a.admin.send("POST", "/api/library/move", moveTo(library.Personal, ref("question", hidden))).want(http.StatusNoContent)
	for _, step := range []string{"archive", "delete"} {
		a.admin.send("POST", "/api/library/"+step, these(ref("question", cities))).want(http.StatusNoContent)
	}
	owner := a.sql(connection, "Owner")
	const lost = "[The list of values of the parameter city, because the question that gave it was deleted or is in the archive, or you cannot see it.]"
	for i, version := range []int{2, 1} { // One that they cannot see, and one that is gone.
		restored := owner.restoreVersion(path, version, 3+i).want(http.StatusOK).decode()
		if got := restored["parameters"].([]any)[0].(object); got["choices"] != nil || fmt.Sprint(restored["left_out"]) != lost || !strings.Contains(restored["sql"].(string), "{{city}}") {
			t.Errorf("version %d came back as %v", version, restored)
		}
	}
	// An administrator can see the hidden one.
	if restored := a.admin.restoreVersion(path, 2, 5).want(http.StatusOK).decode(); restored["parameters"].([]any)[0].(object)["choices"] == nil || fmt.Sprint(restored["left_out"]) != "[]" {
		t.Errorf("an administrator got %v", restored)
	}
}

// What gives a list can come back from the archive, but nobody can choose it until then.
func TestVersionsWithListsFromTheArchive(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	cities := a.question(connection, "SELECT 'Rome' AS city")
	listed := []object{parameter("city", "text", "choices", object{"from": "question", "question_id": cities})}
	path := "/api/questions/" + a.question(connection, "SELECT {{city}}::text", "parameters", listed)
	// While the question has the list, it stays with it.
	a.admin.send("PUT", path, questionOn(connection, "SELECT upper({{city}}::text)", "parameters", listed, "version", 1)).want(http.StatusOK)
	a.admin.send("POST", "/api/library/archive", these(ref("question", cities))).want(http.StatusNoContent)
	if got := a.admin.restoreVersion(path, 1, 2).want(http.StatusOK).decode(); fmt.Sprint(got["left_out"]) != "[]" || got["parameters"].([]any)[0].(object)["choices"] == nil {
		t.Errorf("the same list did not stay: %v", got)
	}
	a.admin.send("PUT", path, questionOn(connection, "SELECT 1", "version", 3)).want(http.StatusOK)
	got := a.admin.restoreVersion(path, 1, 4).want(http.StatusOK).decode()
	if got["sql"] != "SELECT {{city}}::text" || got["parameters"].([]any)[0].(object)["choices"] != nil || len(got["left_out"].([]any)) != 1 {
		t.Errorf("without the list came back %v", got)
	}
}

// A link of a table can lead to what is gone, private or in the archive. The rest of the question comes back anyway.
func TestLinksOfEarlierVersions(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	editor := a.sql(connection, "Editor")
	target := a.admin.send("POST", "/api/dashboards", object{"name": "Zebra", "cards": []any{}, "filters": []object{filter("order", "integer", "label", "Quagga"), filter("land", "text")}}).want(http.StatusCreated).decode()
	id := target["id"].(string)
	tableWith := func(column object) object { return object{"type": "table", "columns": []object{column}} }
	link := object{"kind": "dashboard", "dashboard_id": id, "filters": []object{{"filter_id": known(target)[0], "column": "id"}, {"filter_id": known(target)[1], "column": "land"}}}
	path := "/api/questions/" + a.question(connection, "SELECT 'old'", "visualization", tableWith(object{"column": "id", "label": "Order", "link": link}))
	version := 1
	change := func() {
		t.Helper()
		a.admin.send("PUT", path, questionOn(connection, "SELECT 'new'", "version", version)).want(http.StatusOK)
		version++
	}
	restore := func(who *person) (linked object, left string) {
		t.Helper()
		restored := who.restoreVersion(path, 1, version).want(http.StatusOK).decode()
		version++
		column := restored["visualization"].(object)["columns"].([]any)[0].(object)
		if restored["sql"] != "SELECT 'old'" || column["label"] != "Order" {
			t.Errorf("came back as %v", restored)
		}
		return column["link"].(object), fmt.Sprint(restored["left_out"])
	}
	shown := func(who *person) string {
		t.Helper()
		_, page := who.versions(path + "/versions")
		return encoded(t, page)
	}

	change()
	if linked, left := restore(editor); left != "[]" || linked["dashboard_name"] != "Zebra" {
		t.Errorf("the link is %v, and left out is %s", linked, left)
	}
	change()
	// The names are those of now, for whoever can open it now.
	a.admin.send("PUT", "/api/dashboards/"+id, object{"name": "Okapi", "version": 1, "cards": []any{}, "known_filters": known(target), "filters": []object{sent(filtersOf(target)[0], "label", "New")}}).want(http.StatusOK)
	if page := shown(editor); !strings.Contains(page, "Okapi") || strings.Contains(page, "Zebra") {
		t.Errorf("not the present name: %s", page)
	}
	if linked, left := restore(editor); !strings.Contains(left, "The filter that the link of the column id sets with land") || linked["dashboard_id"] != id || linked["filters"].([]any)[1].(object)["filter_id"] != nil {
		t.Errorf("without a filter the link is %v, and left out is %s", linked, left)
	}
	change()

	const lost = "[Where the link of the column id leads, because the dashboard was deleted, or cannot be opened by you or by everybody who sees this question.]"
	broken := func(what string, who *person) {
		t.Helper()
		linked, left := restore(who)
		if left != lost || linked["dashboard_id"] != nil || linked["dashboard_name"] != nil {
			t.Errorf("%s, the link is %v, and left out is %s", what, linked, left)
		}
		change()
	}
	a.admin.send("POST", "/api/library/move", moveTo(library.Personal, ref("dashboard", id))).want(http.StatusNoContent)
	if stored := scan[string](t, a.metadata, "SELECT string_agg(content::text, '') FROM plotgres.question_versions"); strings.Contains(stored, "Okapi") || strings.Contains(stored, "Zebra") {
		t.Errorf("a version has the name of a dashboard: %s", stored)
	}
	if page := shown(editor); strings.Contains(page, "Okapi") || strings.Contains(page, `"order"`) {
		t.Errorf("it tells of a private dashboard: %s", page)
	}
	broken("private", editor)
	broken("private, for its owner", a.admin) // Others who see the question could not open it.
	a.admin.send("POST", "/api/library/move", moveTo(library.Top, ref("dashboard", id))).want(http.StatusNoContent)
	for _, step := range []string{"archive", "delete"} {
		a.admin.send("POST", "/api/library/"+step, these(ref("dashboard", id))).want(http.StatusNoContent)
		broken(step, a.admin)
	}
}

// A question that is read in place of a table is named only to who can see it now.
func TestSourcesOfEarlierVersions(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	connection := a.connection()
	editor := a.person("Editor", server.RoleEditor)
	a.grant(connection, editor, access.Explore)
	build := func(definition object, changes ...any) string {
		return a.admin.send("POST", "/api/questions", builtOn(connection, definition, changes...)).want(http.StatusCreated).id()
	}
	prices := object{"source": items, "columns": []object{column("items", "price")}}
	source, other := build(prices, "name", "Zebra"), build(prices, "name", "Other")
	reading := func(id string) object {
		return object{"source": object{"alias": "q", "question_id": id}, "columns": []object{column("q", "price")}}
	}
	path := "/api/questions/" + build(reading(source))
	a.admin.send("PUT", path, builtOn(connection, reading(other), "version", 1)).want(http.StatusOK)
	names := func(who *person) string {
		t.Helper()
		all, _ := who.versions(path + "/versions")
		found := []string{}
		for _, v := range all {
			named, _ := v["content"].(object)["source_question"].(object)
			found = append(found, fmt.Sprint(named["name"]))
		}
		return strings.Join(found, ", ")
	}
	if got := names(editor); got != "Other, Zebra" {
		t.Errorf("the sources are %s", got)
	}
	a.admin.send("POST", "/api/library/archive", these(ref("question", source))).want(http.StatusNoContent)
	if got := names(editor); got != "Other, <nil>" {
		t.Errorf("with one in the archive, the sources are %s", got)
	}
	// Without its source there is no question, so nothing is saved.
	refused := editor.restoreVersion(path, 1, 2)
	if refused.status != http.StatusUnprocessableEntity || !strings.Contains(refused.body, "does not exist, or you cannot see it") || strings.Contains(refused.body, "Zebra") {
		t.Errorf("restoring it: %d %s", refused.status, refused.body)
	}
	a.admin.send("POST", "/api/library/delete", these(ref("question", source))).want(http.StatusNoContent)
	if refused = a.admin.restoreVersion(path, 1, 2); refused.status != http.StatusUnprocessableEntity {
		t.Errorf("restoring it from a question that is gone: %d %s", refused.status, refused.body)
	}
	if _, page := editor.versions(path + "/versions"); strings.Contains(encoded(t, page), source) {
		t.Errorf("it names a question that is gone: %s", encoded(t, page))
	}
}

func TestVersionsOfADashboard(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	shop, secret := a.connection(), a.connection("name", "Secret")
	editor := a.sql(shop, "Editor")
	named := func(connection, name string) string {
		return a.question(connection, "SELECT {{city}}::text", "name", name, "parameters", []object{parameter("city", "text")})
	}
	kept, changed, deleted, archived, hidden := named(shop, "Kept"), named(shop, "Changed"), named(shop, "Deleted"), named(shop, "Archived"), named(secret, "Hidden")
	mapped := func(question, title string, y int) object {
		return with(cardFor(question), "title", title, "y", y, "mappings", feeds("city", "city"))
	}
	first := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "description": "All", "refresh_seconds": 60, "tags": []string{"a"},
		"filters": []object{filter("city", "text", "label", "City", "default_value", "Rome"), filter("land", "text")},
		"cards": []object{mapped(kept, "K", 0), mapped(changed, "C", 4), mapped(deleted, "D", 8), mapped(archived, "A", 12), with(cardFor(hidden), "title", "Zebra", "y", 16),
			{"kind": "text", "body": "Words", "x": 6, "y": 0, "width": 6, "height": 2}}}).want(http.StatusCreated).decode()
	path := "/api/dashboards/" + first["id"].(string)
	editor.send("PUT", path, object{"name": "Empty", "version": 1, "filters": []any{}, "known_filters": known(first), "cards": []object{}, "tags": []string{}}).want(http.StatusOK)

	a.admin.send("PUT", "/api/questions/"+changed, questionOn(shop, "SELECT 1", "name", "Changed", "version", 1)).want(http.StatusOK)
	a.admin.send("POST", "/api/library/archive", these(ref("question", archived), ref("question", deleted))).want(http.StatusNoContent)
	a.admin.send("POST", "/api/library/delete", these(ref("question", deleted))).want(http.StatusNoContent)

	all, page := editor.versions(path + "/versions")
	if got := describeVersions(all, "name", "refresh_seconds"); got != "2 Editor Empty <nil>; 1 Admin Board 60" {
		t.Errorf("versions = %s", got)
	}
	states := []string{}
	for _, card := range cardsOf(all[1]["content"].(object)) {
		states = append(states, fmt.Sprint(card["status"], " ", card["title"]))
	}
	if got := strings.Join(states, ", "); got != "ready K, ready , ready C, question_deleted <nil>, question_archived <nil>, no_access <nil>" {
		t.Errorf("cards = %s", got)
	}
	if body := encoded(t, page); strings.Contains(body, "Zebra") || strings.Contains(body, "Hidden") || strings.Contains(body, hidden) || strings.Contains(body, "SELECT") {
		t.Errorf("it tells too much: %s", body)
	}

	restored := editor.restoreVersion(path, 1, 2).want(http.StatusOK).decode()
	if got := fmt.Sprint(restored["left_out"]); got != "[The filter City of the card C, because its question changed. A card whose question was deleted. "+
		"A card whose question is in the archive. Restore the question first. A card that you cannot see.]" {
		t.Errorf("left out %s", got)
	}
	// They are the same cards and filters as before, for whoever compares them later.
	if got, want := fmt.Sprint(known(restored)), fmt.Sprint(known(first)); got != want {
		t.Errorf("filters %s, want %s", got, want)
	}
	cards, before := cardsOf(restored), cardsOf(first)
	if len(cards) != 3 || cards[0]["id"] != before[0]["id"] || cards[1]["id"] != before[1]["id"] || encoded(t, cards[0]["mappings"]) != encoded(t, before[0]["mappings"]) || len(cards[2]["mappings"].([]any)) != 0 {
		t.Errorf("cards = %v", cards)
	}

	// An administrator gets back what the editor could not. Cards that are there are only moved.
	restored = a.admin.restoreVersion(path, 1, 3).want(http.StatusOK).decode()
	if cards = cardsOf(restored); len(cards) != 4 || cards[3]["title"] != "Zebra" || cards[3]["id"] != before[5]["id"] {
		t.Errorf("cards = %v", cards)
	}
	// The editor can move and remove the hidden one, as when they save it.
	if cards = cardsOf(editor.restoreVersion(path, 1, 4).want(http.StatusOK).decode()); len(cards) != 4 || cards[3]["status"] != "no_access" {
		t.Errorf("cards = %v", cards)
	}
	editor.restoreVersion(path, 2, 4).wantError(http.StatusConflict, "version_conflict")
	if cards = cardsOf(editor.restoreVersion(path, 2, 5).want(http.StatusOK).decode()); len(cards) != 0 {
		t.Errorf("cards = %v", cards)
	}
}

func TestPrivateQuestionsOfEarlierVersions(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	owner, colleague := a.sql(connection, "Owner"), a.sql(connection, "Colleague")
	private := owner.questionIn(library.Personal, connection)
	text := object{"kind": "text", "body": "x", "x": 6, "y": 0, "width": 6, "height": 2}
	board := owner.dashboardIn(library.Personal, with(cardFor(private), "title", "Mine"), text)
	path := "/api/dashboards/" + board
	owner.send("PUT", path, object{"name": "Board", "version": 1, "cards": []object{with(cardFor(private), "title", "Still mine")}}).want(http.StatusOK)
	owner.send("PUT", path, object{"name": "Board", "version": 2, "cards": []object{text}}).want(http.StatusOK)
	owner.send("POST", "/api/library/move", moveTo(library.Top, ref("dashboard", board))).want(http.StatusNoContent)
	all, page := colleague.versions(path + "/versions")
	if len(all) != 1 || page["hidden"] != true || strings.Contains(encoded(t, page), "mine") {
		t.Errorf("versions = %v", page)
	}
	colleague.restoreVersion(path, 1, 3).wantError(http.StatusNotFound, "not_found")
	if all, _ = owner.versions(path + "/versions"); len(all) != 3 {
		t.Errorf("the owner sees %s", describeVersions(all))
	}
	// They stay with who had them in private, also if the dashboard gets another owner.
	give := func(to *person) {
		t.Helper()
		a.admin.send("POST", "/api/library/transfer", with(these(ref("dashboard", board)), "owner_id", to.id)).want(http.StatusNoContent)
	}
	give(colleague)
	if all, page = colleague.versions(path + "/versions"); len(all) != 1 || page["hidden"] != true {
		t.Errorf("the new owner sees %s", describeVersions(all))
	}
	give(owner)
	// It would show others a private question, as when it is saved like that.
	owner.restoreVersion(path, 1, 3).wantError(http.StatusConflict, "private_question")
	owner.send("POST", "/api/library/move", moveTo(library.Top, ref("question", private))).want(http.StatusNoContent)
	owner.restoreVersion(path, 1, 3).want(http.StatusOK)
	if all, _ = colleague.versions(path + "/versions"); describeVersions(all) != "4 Owner from 1; 3 Owner" {
		t.Errorf("the colleague sees %s", describeVersions(all))
	}
	// Private again, both are only for the owner.
	owner.send("POST", "/api/library/move", moveTo(library.Personal, ref("dashboard", board))).want(http.StatusNoContent)
	colleague.send("GET", path+"/versions", nil).wantError(http.StatusNotFound, "not_found")
}

func TestARestoredFilterIsLocked(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	shop, secret := a.connection(), a.connection("name", "Secret")
	editor := a.sql(shop, "Editor")
	cards := []object{}
	for i, connection := range []string{shop, secret} {
		question := a.question(connection, "SELECT {{city}}::text", "parameters", []object{parameter("city", "text")})
		cards = append(cards, with(cardFor(question), "y", 4*i, "mappings", feeds("city", "city")))
	}
	first := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "filters": []object{filter("city", "text", "label", "Old")}, "cards": cards}).want(http.StatusCreated).decode()
	path := "/api/dashboards/" + first["id"].(string)
	saved := cardsOf(first)
	next := object{"name": "Board", "version": 1, "filters": []object{sent(filtersOf(first)[0], "label", "New")}, "known_filters": known(first), "cards": []object{keep(saved[0]), keep(saved[1])}}
	a.admin.send("PUT", path, next).want(http.StatusOK)
	editor.restoreVersion(path, 1, 2).wantError(http.StatusForbidden, "filter_locked")
	a.admin.restoreVersion(path, 1, 2).want(http.StatusOK)
}

// The title and the filters of a card can tell what was on the connection that its question had then.
func TestCardsOfEarlierVersionsNeedTheirConnection(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	shop, secret := a.connection(), a.connection("name", "Secret")
	editor := a.sql(shop, "Editor")
	parameters := []object{parameter("person", "text")}
	question := a.question(secret, "SELECT {{person}}::text", "name", "Moves", "parameters", parameters)
	first := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "filters": []object{filter("person", "text", "label", "Quagga")},
		"cards": []object{with(cardFor(question), "title", "Zebra", "mappings", feeds("person", "person"))}}).want(http.StatusCreated).decode()
	path := "/api/dashboards/" + first["id"].(string)
	a.admin.send("PUT", path, object{"name": "Board", "version": 1, "filters": []any{}, "known_filters": known(first),
		"cards": []object{with(keep(cardsOf(first)[0]), "title", "Harmless", "mappings", feeds())}}).want(http.StatusOK)
	a.admin.send("PUT", "/api/questions/"+question, questionOn(shop, "SELECT {{person}}::text", "name", "Moves", "parameters", parameters, "version", 1)).want(http.StatusOK)

	all, page := editor.versions(path + "/versions")
	if body := encoded(t, page); strings.Contains(body, "Zebra") || strings.Contains(body, "Quagga") || !strings.Contains(body, "Harmless") {
		t.Errorf("the editor reads %s", body)
	}
	if card := cardsOf(all[1]["content"].(object))[0]; card["status"] != "no_access" || card["question"] != nil {
		t.Errorf("the card is %v", card)
	}
	restored := editor.restoreVersion(path, 1, 2).want(http.StatusOK).decode()
	if cardsOf(restored)[0]["title"] != "Harmless" || len(restored["left_out"].([]any)) != 1 || strings.Contains(encoded(t, restored), "Quagga") {
		t.Errorf("the editor restored %v", restored)
	}
	// The archive changes nothing about that.
	a.admin.send("POST", "/api/library/archive", these(ref("question", question))).want(http.StatusNoContent)
	if _, page = editor.versions(path + "/versions"); strings.Contains(encoded(t, page), "Quagga") {
		t.Errorf("with the question in the archive, the editor reads %s", encoded(t, page))
	}
	if _, page = a.admin.versions(path + "/versions"); !strings.Contains(encoded(t, page), "Quagga") {
		t.Errorf("with the question in the archive, an administrator reads %s", encoded(t, page))
	}
	a.admin.send("POST", "/api/library/restore", these(ref("question", question))).want(http.StatusNoContent)
	if _, page = a.admin.versions(path + "/versions"); !strings.Contains(encoded(t, page), "Zebra") {
		t.Errorf("an administrator reads %s", encoded(t, page))
	}
	// Nobody knows any more who could read about a connection that is gone.
	a.admin.send("DELETE", "/api/connections/"+secret, nil).want(http.StatusNoContent)
	if _, page = a.admin.versions(path + "/versions"); strings.Contains(encoded(t, page), "Zebra") {
		t.Errorf("it tells about a connection that is gone: %s", encoded(t, page))
	}
}

// Whatever is not restored is said, also about a card that stays and a filter that became a secret.
func TestWhatARestoredCardDoesNotGetBack(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	shop, secret := a.connection(), a.connection("name", "Secret")
	editor := a.sql(shop, "Editor")
	cards := []object{}
	for i, connection := range []string{shop, secret} {
		question := a.question(connection, "SELECT {{city}}::text", "name", "Asks", "parameters", []object{parameter("city", "text")})
		cards = append(cards, with(cardFor(question), "title", "Zebra", "y", 4*i, "mappings", feeds("city", "city")))
	}
	first := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "filters": []object{filter("city", "text", "label", "City")}, "cards": cards}).want(http.StatusCreated).decode()
	path := "/api/dashboards/" + first["id"].(string)
	saved := cardsOf(first)
	// The filter only acts on the hidden card then, whose title is another one.
	a.admin.send("PUT", path, object{"name": "Board", "version": 1, "cards": []object{with(keep(saved[0]), "mappings", feeds()), with(keep(saved[1]), "title", "Okapi")}}).want(http.StatusOK)
	restored := editor.restoreVersion(path, 1, 2).want(http.StatusOK).decode()
	if got := fmt.Sprint(restored["left_out"]); got != "[The title and the filters of a card that you cannot see, or could not see then. The filter City of the card Zebra, because it acts on other cards that you cannot see.]" {
		t.Errorf("left out %s", got)
	}
	if left := a.admin.restoreVersion(path, 1, 3).want(http.StatusOK).decode()["left_out"]; fmt.Sprint(left) != "[]" {
		t.Errorf("an administrator did not get %v", left)
	}
	// Now it is as it was, so an editor misses nothing.
	if left := editor.restoreVersion(path, 1, 4).want(http.StatusOK).decode()["left_out"]; fmt.Sprint(left) != "[]" {
		t.Errorf("the same card did not get %v", left)
	}
}

// A filter that acted only on a card whose question is gone looks as if the version did not have it. It must not be
// removed for that, together with what it does now.
func TestRestoringKeepsAFilterOfDeletedCards(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	asks := func() string {
		return a.question(connection, "SELECT {{city}}::text", "parameters", []object{parameter("city", "text")})
	}
	gone, other := asks(), asks()
	first := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "filters": []object{filter("city", "text", "label", "City")},
		"cards": []object{with(cardFor(gone), "mappings", feeds("city", "city")), with(cardFor(other), "y", 4, "mappings", feeds())}}).want(http.StatusCreated).decode()
	path := "/api/dashboards/" + first["id"].(string)
	cards := cardsOf(first)
	a.admin.send("PUT", path, object{"name": "Board", "version": 1, "cards": []object{keep(cards[0]), with(keep(cards[1]), "mappings", feeds("city", "city"))}}).want(http.StatusOK)
	for _, step := range []string{"archive", "delete"} {
		a.admin.send("POST", "/api/library/"+step, these(ref("question", gone))).want(http.StatusNoContent)
	}
	restored := a.admin.restoreVersion(path, 1, 2).want(http.StatusOK).decode()
	if got := fmt.Sprint(restored["left_out"]); got != "[What the filter City was, because it acted only on cards that you cannot see, or whose question was deleted.]" {
		t.Errorf("left out %s", got)
	}
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.dashboard_filters f JOIN plotgres.filter_mappings m ON m.filter_id = f.id"); n != 1 {
		t.Errorf("%d mappings of the filter are left", n)
	}
}

// Tabs, and cards that are still there, become again what they were.
func TestTabsOfEarlierVersions(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	text := func(tab, format string, y int) object {
		return object{"kind": "text", "tab": tab, "body": "*a*", "format": format, "x": 0, "y": y, "width": 6, "height": 2}
	}
	first := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "tabs": []object{{"name": "One"}, {"name": "Two"}}, "cards": []object{text("One", "plain", 0), text("Two", "markdown", 0)}}).want(http.StatusCreated).decode()
	path := "/api/dashboards/" + first["id"].(string)
	saved, tabs := cardsOf(first), first["tabs"].([]any)
	all, _ := a.admin.versions(path + "/versions")
	before := encoded(t, all[0]["content"])
	a.admin.send("PUT", path, object{"name": "Board", "version": 1, "tabs": []object{{"id": tabs[1].(object)["id"], "name": "One"}, {"id": tabs[0].(object)["id"], "name": "Two"}, {"name": "Three"}},
		"cards": []object{with(keep(saved[0]), "tab", "Three", "format", "markdown"), with(keep(saved[1]), "tab", "Two")}}).want(http.StatusOK)
	a.admin.restoreVersion(path, 1, 2).want(http.StatusOK)
	a.admin.send("PUT", path, object{"name": "Board", "version": 3, "tabs": []any{}, "cards": []object{keep(saved[0]), with(keep(saved[1]), "y", 4)}}).want(http.StatusOK)
	a.admin.restoreVersion(path, 1, 4).want(http.StatusOK)
	all, _ = a.admin.versions(path + "/versions")
	for _, i := range []int{0, 2} {
		if got := encoded(t, all[i]["content"]); got != before {
			t.Errorf("version %v is\n%s, and it was\n%s", all[i]["version"], got, before)
		}
	}
	a.admin.restoreVersion(path, 4, 5).want(http.StatusOK)
	if got := a.admin.send("GET", path, nil).want(http.StatusOK).decode(); len(got["tabs"].([]any)) != 0 || cardsOf(got)[0]["tab_id"] != nil {
		t.Errorf("without tabs it is %v", got)
	}
}

// A list comes back only for whoever may know where it comes from.
func TestListsOfEarlierVersionsOfADashboard(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.places()
	secret := a.connection("name", "Secret")
	editor := a.sql(a.connection(), "Editor")
	listed := func(list any) object { return with(filter("city", "text", "label", "City"), "choices", list) }
	written := object{"from": "values", "values": []object{{"value": "Rome", "label": "Rome"}}}
	first := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "cards": []any{}, "filters": []object{listed(fromColumn("city", "connection_id", secret))}}).want(http.StatusCreated).decode()
	path := "/api/dashboards/" + first["id"].(string)
	change := func(list any, version int) {
		t.Helper()
		a.admin.send("PUT", path, object{"name": "Board", "cards": []any{}, "version": version, "known_filters": known(first), "filters": []object{with(listed(list), "id", filtersOf(first)[0]["id"])}}).want(http.StatusOK)
	}
	const lost = "[The list of values of the filter City, because what it came from was deleted, or you cannot see it.]"
	from := func(answer object) string { return fmt.Sprint(filtersOf(answer)[0]["choices"].(object)["from"]) }
	editor.restoreVersion(path, 1, 1).wantError(http.StatusNotFound, "not_found")
	change(fromColumn("city", "connection_id", secret), 1)
	if got := editor.restoreVersion(path, 1, 2).want(http.StatusOK).decode(); fmt.Sprint(got["left_out"]) != "[]" {
		t.Errorf("the list is the same, and left out is %s", got["left_out"])
	}
	change(written, 3)
	if got := editor.restoreVersion(path, 1, 4).want(http.StatusOK).decode(); fmt.Sprint(got["left_out"]) != lost || from(got) != "values" {
		t.Errorf("left out %s, and the list is from %s", got["left_out"], from(got))
	}
	if got := a.admin.restoreVersion(path, 1, 5).want(http.StatusOK).decode(); fmt.Sprint(got["left_out"]) != "[]" || from(got) != "column" {
		t.Errorf("left out %s, and the list is from %s", got["left_out"], from(got))
	}
	change(written, 6)
	a.admin.send("DELETE", "/api/connections/"+secret, nil).want(http.StatusNoContent)
	for _, who := range []*person{editor, a.admin} {
		if _, page := who.versions(path + "/versions"); strings.Contains(encoded(t, page), "places") {
			t.Errorf("it tells of a table on a connection that is gone: %s", encoded(t, page))
		}
	}
	if got := a.admin.restoreVersion(path, 1, 7).want(http.StatusOK).decode(); fmt.Sprint(got["left_out"]) != lost {
		t.Errorf("left out %s", got["left_out"])
	}
}

func TestARestoredPublicDashboardIsAudited(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	board := a.dashboard()["id"].(string)
	path := "/api/dashboards/" + board
	a.admin.send("PUT", path, object{"name": "Other", "cards": []any{}, "version": 1}).want(http.StatusOK)
	a.admin.share(board, object{})
	a.admin.restoreVersion(path, 1, 2).want(http.StatusOK)
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.audit_events WHERE action = 'public_dashboard_changed'"); n != 1 {
		t.Errorf("%d events", n)
	}
}

// A public link to a card alone goes with the card, for good. Somebody has to know before.
func TestARestoreSaysWhichLinksEnd(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	shop, secret := a.connection(), a.connection("name", "Secret")
	editor := a.sql(shop, "Editor")
	board := a.dashboard()["id"].(string)
	path := "/api/dashboards/" + board
	a.admin.send("PUT", path, object{"name": "Board", "version": 1, "tabs": []object{{"name": "Later"}},
		"cards": []object{with(cardFor(a.question(shop, "SELECT 1")), "title", "Zebra"), with(cardFor(a.question(secret, "SELECT 2")), "title", "Okapi", "y", 4)}}).want(http.StatusOK)
	saved := cardsOf(a.admin.send("GET", path, nil).want(http.StatusOK).decode())
	link, _ := a.admin.share(board, object{"card_id": saved[0]["id"]})
	a.admin.share(board, object{"card_id": saved[1]["id"]})
	a.admin.share(board, object{"card_id": saved[1]["id"]})
	state := func() string {
		return scan[string](t, a.metadata, `SELECT concat_ws(' ', (SELECT count(*) FROM plotgres.share_links), (SELECT count(*) FROM plotgres.cards),
			(SELECT count(*) FROM plotgres.dashboard_versions), (SELECT max(version) FROM plotgres.dashboards), (SELECT count(*) FROM plotgres.audit_events))`)
	}
	before := state()
	preview := editor.send("POST", path+"/versions/1/restore", object{"version": 2, "preview": true}).want(http.StatusOK)
	if state() != before {
		t.Errorf("a preview changed %s to %s", before, state())
	}
	link.open().want(http.StatusOK)
	const want = "The public link to the card Zebra ends, because the version does not have that card. Its address does not work again, even if the card comes back.\n" +
		"2 public links to cards whose questions you cannot see end, because the version does not have those cards. Their addresses do not work again, even if the cards come back.\n" +
		"These cards are removed: Zebra, one whose question you cannot see.\nThe tab Later is removed."
	if got := said(preview.decode(), "ends"); got != want || strings.Contains(preview.body, "Okapi") {
		t.Errorf("the editor reads\n%s", preview.body)
	}
	if restored := editor.restoreVersion(path, 1, 2).want(http.StatusOK).decode(); said(restored, "ends") != want || said(restored, "outside") != "" {
		t.Errorf("the answer is %v", restored)
	}
	link.open().gone("its card went")
	if got := a.admin.restoreVersion(path, 2, 3).want(http.StatusOK).decode(); said(got, "ends") != "" {
		t.Errorf("going forward ends %s", said(got, "ends"))
	}
	link.open().gone("the card came back, and not the link")
}

// A filter that is in use now can go only because all cards on which it acts go.
func TestARestoreSaysWhichFiltersGo(t *testing.T) {
	t.Parallel()
	for _, lost := range []string{"deleted", "hidden"} {
		p := newPortal(t, withMail((&testsmtp.Server{}).Start(t)))
		editor := p.api.sql(p.orders, "Colleague")
		path := "/api/dashboards/" + p.board
		first := p.admin.send("GET", path, nil).want(http.StatusOK).decode()
		put := func(version int, cards ...object) {
			t.Helper()
			p.admin.send("PUT", path, object{"name": "Items", "version": version, "cards": cards}).want(http.StatusOK)
		}
		other := with(cardFor(p.sql(customerRows)), "title", "New", "mappings", p.mappings, "y", 4)
		put(1, keep(cardsOf(first)[0]), other)
		put(2, keep(cardsOf(p.admin.send("GET", path, nil).decode())[1]))
		p.admin.report(p.board, weekly("name", "Weekly", "filters", object{"customer": []string{"ada"}}))
		p.api.question(p.orders, "SELECT 1 AS id", "visualization", object{"type": "table", "columns": []object{
			{"column": "id", "link": object{"kind": "dashboard", "dashboard_id": p.board, "filters": []object{{"filter_id": p.customer, "column": "id"}}}}}})
		if got := p.ada().rows(nil); got != `["a1"] ["a2"]` {
			t.Fatalf("Ada sees %s", got)
		}
		who := p.admin
		if lost == "deleted" {
			for _, step := range []string{"archive", "delete"} {
				p.admin.send("POST", "/api/library/"+step, these(ref("question", p.question))).want(http.StatusNoContent)
			}
		} else {
			p.admin.send("PUT", "/api/questions/"+p.question, questionOn(p.people, customerRows, "name", "Items", "parameters", textParameters("customer", "city"), "version", 1)).want(http.StatusOK)
			who = editor
		}
		restored := who.restoreVersion(path, 1, 3).want(http.StatusOK).decode()
		want := "This card is removed: New.\n" +
			"The filter Customer is removed, because no card is left on which it acts: the cards of the earlier version do not come back, and the present ones are removed.\n" +
			"The filter City is removed, because no card is left on which it acts: the cards of the earlier version do not come back, and the present ones are removed.\n" +
			"The table of 1 question links here and sets the filter Customer. That does not work after this, until someone chooses another filter.\n" +
			// Nobody learns of the report of somebody else.
			map[bool]string{true: "The report Weekly stops, because the filter Customer acts on no card that its owner can see after this.\n"}[who == p.admin] +
			"Another site shows this dashboard. Its visitors see nothing after this, because a signed filter is removed. That stays so until someone chooses the filters there again, even if the filter comes back."
		if got := said(restored, "ends"); got != want {
			t.Errorf("%s: it says\n%s", lost, got)
		}
		if left := said(restored, "left_out"); strings.Contains(left, "What the filter") || said(restored, "outside") != "" {
			t.Errorf("%s: left out %s, outside %s", lost, left, said(restored, "outside"))
		}
		if n := len(filtersOf(p.admin.send("GET", path, nil).decode())); n != 0 {
			t.Errorf("%s: %d filters stayed", lost, n)
		}
		p.ada().open().gone("its signed filter went")
	}
}

// A report runs with the access of its owner, and an embed keeps its filters while it does not work.
func TestARestoreLooksAtReportsAndEmbedsAsTheyWork(t *testing.T) {
	t.Parallel()
	p := newPortal(t, withMail((&testsmtp.Server{}).Start(t)))
	path := "/api/dashboards/" + p.board
	owner := p.api.sql(p.orders, "Reporter")
	saved := cardsOf(p.admin.send("GET", path, nil).want(http.StatusOK).decode())
	secret := p.api.question(p.people, customerRows, "parameters", textParameters("customer", "city"))
	put := func(version int, cards ...object) {
		t.Helper()
		p.admin.send("PUT", path, object{"name": "Items", "version": version, "cards": cards}).want(http.StatusOK)
	}
	hidden := with(cardFor(secret), "title", "Okapi", "y", 4, "mappings", p.mappings)
	put(1, with(keep(saved[0]), "mappings", feeds("city", "city")), hidden)
	stored := cardsOf(p.admin.send("GET", path, nil).decode())
	put(2, with(keep(saved[0]), "mappings", p.mappings), keep(stored[1]))
	// Two values of one filter are one report.
	owner.report(p.board, weekly("name", "Mine", "filters", object{"customer": []string{"ada"}, "city": []string{"Oslo"}}))
	// The filter still acts on the other card, which the owner of the report cannot see.
	const want = "%s stops, because the filter Customer acts on no card that its owner can see after this."
	if got := said(p.admin.restoreVersion(path, 2, 3).want(http.StatusOK).decode(), "ends"); !strings.Contains(got, fmt.Sprintf(want, "The report Mine")) || strings.Count(got, "report") != 1 {
		t.Errorf("about the report it says\n%s", got)
	}
	p.admin.restoreVersion(path, 3, 4).want(http.StatusOK)

	// Without the filters, while the dashboard is private and the embed shows nothing.
	board := p.admin.send("POST", "/api/dashboards", object{"name": "Later", "cards": []any{}}).want(http.StatusCreated).id()
	path = "/api/dashboards/" + board
	made := p.admin.send("PUT", path, object{"name": "Later", "version": 1, "filters": p.filters, "cards": []object{with(cardFor(p.question), "title", "Zebra", "mappings", p.mappings)}}).want(http.StatusOK).decode()
	ids := known(made)
	p.admin.send("PUT", path+"/embed", object{"signed": []any{ids[0]}, "open": []any{ids[1]}}).want(http.StatusOK)
	p.admin.send("POST", "/api/library/archive", these(ref("question", p.question))).want(http.StatusNoContent)
	p.admin.send("POST", "/api/library/move", moveTo(library.Personal, ref("dashboard", board))).want(http.StatusNoContent)
	got := said(p.admin.restoreVersion(path, 1, 2).want(http.StatusOK).decode(), "ends")
	if !strings.Contains(got, "This card is removed: one whose question is in the archive.") || !strings.Contains(got, "It can show nothing after this either, because a signed filter is removed.") {
		t.Errorf("it says\n%s", got)
	}
}

// A schedule runs a question with its default values, as its owner. Whoever may open the question sees that it has one.
func TestARestoreSaysThatAScheduleStops(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	owner, colleague := a.sql(connection, "Quagga"), a.sql(connection, "Colleague")
	least := func(value any) []object {
		return []object{parameter("least", "integer", "required", true, "default_value", value)}
	}
	// save makes a question with these versions, one after the other.
	save := func(all ...object) (id, path string) {
		t.Helper()
		id = a.admin.send("POST", "/api/questions", all[0]).want(http.StatusCreated).id()
		path = "/api/questions/" + id
		for i, next := range all[1:] {
			a.admin.send("PUT", path, with(next, "version", i+1)).want(http.StatusOK)
		}
		return id, path
	}
	const sql, missing = "SELECT {{least}}::integer", "The schedule of this question stops, because the version has a required parameter without a default value."
	needing, plain, filled := questionOn(connection, sql, "parameters", least(nil)), questionOn(connection, "SELECT 1"), questionOn(connection, sql, "parameters", least("3"))

	id, path := save(needing, plain, filled)
	preview := func(version int) string {
		t.Helper()
		return said(colleague.send("POST", fmt.Sprintf("%s/versions/%d/restore", path, version), object{"version": 3, "preview": true}).want(http.StatusOK).decode(), "ends")
	}
	if got := preview(1); got != "" {
		t.Errorf("without a schedule it says %s", got)
	}
	owner.schedule(id, daily)
	if got := preview(2); got != "" {
		t.Errorf("a version that the schedule can run ends %s", got)
	}
	if got := said(colleague.restoreVersion(path, 1, 3).want(http.StatusOK).decode(), "ends"); got != missing {
		t.Errorf("it says %s", got)
	}
	a.due()
	if run := a.awaitRun(id, "failed"); run["error"] != "A required parameter has no default value." {
		t.Errorf("the run says %v", run["error"])
	}
	// It does not work now, so nothing stops.
	a.admin.send("PUT", path, with(needing, "name", "Again", "version", 4)).want(http.StatusOK)
	if got := said(colleague.restoreVersion(path, 1, 5).want(http.StatusOK).decode(), "ends"); got != "" {
		t.Errorf("a schedule that failed before ends %s", got)
	}

	// The other reasons are about the connection of the version.
	for _, other := range []struct{ connection, want string }{
		{a.connection("name", "Secret"), "The schedule of this question stops, because its owner cannot see the version."},
		{a.connection("name", "Strict", "default_access", "view", "forbid_stored_results", true), "The schedule of this question stops, because the connection of the version does not allow stored results."},
	} {
		id, path := save(questionOn(other.connection, "SELECT 1"), plain)
		owner.schedule(id, daily)
		if got := said(a.admin.restoreVersion(path, 1, 2).want(http.StatusOK).decode(), "ends"); got != other.want {
			t.Errorf("it says %s, want %s", got, other.want)
		}
	}
}

// Nobody learns that a private item of somebody else exists, also not from a number.
func TestARestoreKeepsPrivateItemsSecret(t *testing.T) {
	t.Parallel()
	p := newPortal(t, withMail((&testsmtp.Server{}).Start(t)))
	p.createItems()
	owner, colleague := p.api.sql(p.orders, "Quagga"), p.api.sql(p.orders, "Colleague")
	definition := object{"source": items, "columns": []object{column("items", "state")}}
	question := owner.send("POST", "/api/questions", builtOn(p.orders, definition, "name", "Source", "parameters", []object{})).want(http.StatusCreated).id()
	path := "/api/questions/" + question
	owner.send("PUT", path, builtOn(p.orders, definition, "name", "Later", "version", 1)).want(http.StatusOK)
	// All of this is private, or only for its owner.
	private := func(body object) object { return with(body, "folder_id", library.Personal) }
	owner.send("POST", "/api/questions", private(builtOn(p.orders, object{"source": object{"alias": "q", "question_id": question}, "columns": []object{column("q", "state")}}))).want(http.StatusCreated)
	list := object{"from": "question", "question_id": question}
	owner.send("POST", "/api/questions", private(questionOn(p.orders, "SELECT {{state}}::text", "parameters", []object{parameter("state", "text", "choices", list)}))).want(http.StatusCreated)
	owner.send("POST", "/api/dashboards", private(object{"name": "Zebra", "cards": []object{cardFor(question)}, "filters": []object{filter("state", "text", "choices", list)}})).want(http.StatusCreated)
	owner.send("POST", path+"/alerts", returnsRows).want(http.StatusCreated)
	preview := func(who *person, path string, version int) string {
		t.Helper()
		return who.send("POST", path+"/versions/1/restore", object{"version": version, "preview": true}).want(http.StatusOK).body
	}
	const nothing = `{"left_out":[],"ends":[],"outside":[]}`
	if got := strings.TrimSpace(preview(colleague, path, 2)); got != nothing {
		t.Errorf("a colleague reads %s", got)
	}
	for _, who := range []*person{owner, p.admin} {
		if got := preview(who, path, 2); !strings.Contains(got, "1 question reads") || !strings.Contains(got, "1 alert checks") || !strings.Contains(got, "2 lists of values come") {
			t.Errorf("%s reads %s", who.email, got)
		}
	}

	// A table of a private question that links to a dashboard, and a report of somebody else.
	made := owner.send("POST", "/api/dashboards", object{"name": "Target", "cards": []any{}}).want(http.StatusCreated).decode()
	board := "/api/dashboards/" + made["id"].(string)
	made = owner.send("PUT", board, object{"name": "Target", "version": 1, "filters": []object{filter("customer", "text")}, "cards": []object{with(cardFor(p.question), "mappings", feeds("customer", "customer"))}}).want(http.StatusOK).decode()
	owner.send("POST", "/api/questions", private(questionOn(p.orders, "SELECT 1 AS id", "visualization", object{"type": "table", "columns": []object{
		{"column": "id", "link": object{"kind": "dashboard", "dashboard_id": made["id"], "filters": []object{{"filter_id": known(made)[0], "column": "id"}}}}}}))).want(http.StatusCreated)
	owner.report(made["id"], weekly("name", "Okapi", "filters", object{"customer": []string{"ada"}}))
	if got := preview(colleague, board, 2); strings.Contains(got, "report") || strings.Contains(got, "table") || !strings.Contains(got, "The filter customer is removed") {
		t.Errorf("a colleague reads %s", got)
	}
	if got := preview(owner, board, 2); !strings.Contains(got, "The report Okapi stops") || !strings.Contains(got, "The table of 1 question links") {
		t.Errorf("the owner reads %s", got)
	}
}

// A report without values stops too if nothing is left that it can send.
func TestARestoreSaysWhichReportsHaveNothingToSend(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withMail((&testsmtp.Server{}).Start(t)))
	open, closed := a.connection(), a.connection("name", "Closed", "forbid_stored_results", true)
	text := object{"kind": "text", "body": "x", "x": 6, "y": 0, "width": 6, "height": 2}
	for what, test := range map[string]struct {
		before []object
		stops  bool
	}{
		"empty":               {[]object{}, true},
		"only texts":          {[]object{text}, false},
		"what cannot be sent": {[]object{text, cardFor(a.question(closed, "SELECT 1"))}, true},
		"a question":          {[]object{cardFor(a.question(open, "SELECT 1"))}, false},
	} {
		board := a.dashboard(test.before...)["id"].(string)
		path := "/api/dashboards/" + board
		a.admin.send("PUT", path, object{"name": "Now", "version": 1, "cards": []object{cardFor(a.question(open, "SELECT 2"))}}).want(http.StatusOK)
		a.admin.report(board, weekly())
		got := said(a.admin.restoreVersion(path, 1, 2).want(http.StatusOK).decode(), "ends")
		if strings.Contains(got, "The report Weekly numbers stops, because no card is left that it can send.") != test.stops {
			t.Errorf("%s: it says\n%s", what, got)
		}
	}
}

// Behind a public link without its lists, a filter that takes only what is in a list keeps its default.
func TestARestoreSaysWhatVisitorsCanChoose(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	connection := a.connection()
	question := a.question(connection, "SELECT {{city}}::text", "parameters", []object{parameter("city", "text", "required", true)})
	strict := object{"from": "values", "only": true, "values": []object{{"value": "Rome", "label": ""}}}
	made := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "filters": []object{filter("city", "text", "label", "Zebra", "choices", strict)},
		"cards": []object{with(cardFor(question), "mappings", feeds("city", "city"))}}).want(http.StatusCreated).decode()
	path := "/api/dashboards/" + made["id"].(string)
	a.admin.send("PUT", path, object{"name": "Board", "version": 1, "known_filters": known(made), "filters": []object{sent(filtersOf(made)[0])}, "cards": []object{keep(cardsOf(made)[0])}}).want(http.StatusOK)
	a.admin.share(made["id"].(string), object{})
	const public = "This dashboard has a public link. Everybody who has it sees the restored version, except what may not be shown to visitors.\n"
	got := said(a.admin.restoreVersion(path, 1, 2).want(http.StatusOK).decode(), "outside")
	if got != public+"Visitors with a public link to this dashboard cannot change 1 filter after this, because the link does not show which values are allowed.\n"+
		"Visitors with a public link to this dashboard see no data on 1 card after this, because a value is needed that they cannot choose." {
		t.Errorf("it says\n%s", got)
	}
	got = said(a.admin.restoreVersion(path, 2, 3).want(http.StatusOK).decode(), "outside")
	if got != public+"Visitors with a public link to this dashboard can change 1 filter after this that they cannot change now." {
		t.Errorf("going forward it says\n%s", got)
	}
	// Another name changes nothing for them.
	a.admin.restoreVersion(path, 1, 4).want(http.StatusOK)
	a.admin.send("PUT", path, object{"name": "Board", "version": 5, "known_filters": known(made), "filters": []object{sent(filtersOf(made)[0], "name", "town", "choices", strict)}, "cards": []object{with(keep(cardsOf(made)[0]), "mappings", feeds("city", "town"))}}).want(http.StatusOK)
	if got = said(a.admin.restoreVersion(path, 1, 6).want(http.StatusOK).decode(), "outside"); got+"\n" != public {
		t.Errorf("with its old name it says\n%s", got)
	}
}

// Somebody who may not know of a filter still learns that one goes.
func TestARestoreSaysThatAHiddenFilterGoes(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	secret := a.connection("name", "Secret")
	editor := a.sql(a.connection(), "Editor")
	path := "/api/dashboards/" + a.dashboard()["id"].(string)
	question := a.question(secret, "SELECT {{city}}::text", "parameters", []object{parameter("city", "text")})
	a.admin.send("PUT", path, object{"name": "Board", "version": 1, "filters": []object{filter("city", "text", "label", "Quagga")}, "cards": []object{with(cardFor(question), "mappings", feeds("city", "city"))}}).want(http.StatusOK)
	restored := editor.restoreVersion(path, 1, 2).want(http.StatusOK).decode()
	if got := said(restored, "ends"); got != "This card is removed: one whose question you cannot see.\nA filter that you cannot see is removed, because no card is left on which it acts." || strings.Contains(encoded(t, restored), "Quagga") {
		t.Errorf("it says\n%s", got)
	}
}

// What people outside see changes with a question too, and so does what filters of dashboards do.
func TestARestoredQuestionSaysWhoSeesIt(t *testing.T) {
	t.Parallel()
	p := newPortal(t, publicLinksOn, withMail((&testsmtp.Server{}).Start(t)))
	path := "/api/questions/" + p.question
	link, _ := p.editor.share(p.board, object{})
	p.admin.send("PUT", path, questionOn(p.orders, customerRows, "name", "Renamed", "parameters", textParameters("customer", "city"), "version", 1)).want(http.StatusOK)
	const public = "The dashboard Items has a public link. Everybody who has it sees the restored version, except what may not be shown to visitors."
	restored := p.admin.restoreVersion(path, 1, 2).want(http.StatusOK).decode()
	if got := said(restored, "outside"); got != public+"\nAnother site shows the dashboard Items. Its visitors see the restored version, without the cards on which a signed filter does not act." || said(restored, "ends") != "" {
		t.Errorf("it says %s, and ends %s", got, said(restored, "ends"))
	}
	p.admin.send("PUT", path, questionOn(p.orders, "SELECT item FROM embed_orders", "name", "All", "version", 3)).want(http.StatusOK)
	p.admin.send("PUT", path, questionOn(p.orders, customerRows, "name", "Items", "parameters", textParameters("customer", "city"), "version", 4)).want(http.StatusOK)
	restored = p.admin.restoreVersion(path, 4, 5).want(http.StatusOK).decode()
	const stops = "A card on the dashboard Items stops, because a filter there sets the parameter %s, which the version does not have, or has with another type."
	if got := said(restored, "ends"); got != "Another site shows the dashboard Items. Its visitors see nothing after this, because no card is left that may be shown to them and on which the signed filters act.\n"+
		fmt.Sprintf(stops, "city")+"\n"+fmt.Sprintf(stops, "customer") || said(restored, "outside") != public {
		t.Errorf("it ends %s, outside %s", got, said(restored, "outside"))
	}
	p.ada().open().gone("nothing is filtered")
	link.open().want(http.StatusOK)

	// What takes its result by the names of columns can stop, whoever made it.
	p.admin.send("POST", path+"/alerts", returnsRows).want(http.StatusCreated)
	p.api.question(p.orders, "SELECT {{item}}::text", "parameters", []object{parameter("item", "text", "choices", object{"from": "question", "question_id": p.question})})
	if got := said(p.admin.restoreVersion(path, 5, 6).want(http.StatusOK).decode(), "outside"); !strings.Contains(got, "1 alert checks the result of this question, and stops if the version does not have the same columns.\n1 list of values comes from the result") {
		t.Errorf("it says\n%s", got)
	}
}

// Going back changes what visitors of another site see, and never whose rows. They get no versions themselves.
func TestRestoringBehindAnEmbed(t *testing.T) {
	t.Parallel()
	p := newPortal(t, publicLinksOn)
	path, question := "/api/dashboards/"+p.board, "/api/questions/"+p.question
	open := with(cardFor(p.sql("SELECT item FROM embed_orders")), "y", 4, "title", "Everybody")
	first := p.admin.send("GET", path, nil).want(http.StatusOK).decode()
	card := cardsOf(first)[0]
	put := func(version int, cards ...object) {
		t.Helper()
		p.admin.send("PUT", path, object{"name": "Items", "version": version, "cards": cards}).want(http.StatusOK)
	}
	put(1, keep(card), open)
	put(2, keep(card))
	if got := p.ada().rows(nil); got != `["a1"] ["a2"]` {
		t.Fatalf("Ada sees %s", got)
	}
	events := func() int {
		return scan[int](t, p.metadata, "SELECT count(*) FROM plotgres.audit_events WHERE action = 'embedded_dashboard_changed'")
	}
	// The card that the signed filter does not act on comes back for editors, and not for visitors.
	before := events()
	if restored := p.admin.restoreVersion(path, 2, 3).want(http.StatusOK).decode(); len(cardsOf(restored)) != 2 {
		t.Fatalf("restored %v", restored)
	}
	if got := p.ada().rows(nil); got != `["a1"] ["a2"]` || len(p.leftOut()) != 1 {
		t.Errorf("Ada sees %s, and the editor reads %v", got, p.leftOut())
	}
	if events() != before+1 {
		t.Errorf("%d events for the restored dashboard", events()-before)
	}

	// The same for a question that asked for all rows once.
	parameters := textParameters("customer", "city")
	p.admin.send("PUT", question, questionOn(p.orders, "SELECT item FROM embed_orders", "name", "Items", "parameters", parameters, "version", 1)).want(http.StatusOK)
	p.admin.send("PUT", question, questionOn(p.orders, customerRows, "name", "Items", "parameters", parameters, "version", 2)).want(http.StatusOK)
	before = events()
	p.admin.restoreVersion(question, 2, 3).want(http.StatusOK)
	p.ada().open().gone("no card is filtered")
	if events() != before+1 {
		t.Errorf("%d events for the restored question", events()-before)
	}
	p.admin.restoreVersion(question, 1, 4).want(http.StatusOK)
	if got := p.ada().rows(nil); got != `["a1"] ["a2"]` {
		t.Errorf("Ada sees %s after the question came back", got)
	}

	// Once the signed filter was deleted, nothing is shown, also not when it comes back: somebody has to choose it again.
	current := p.admin.send("GET", path, nil).want(http.StatusOK).decode()
	p.admin.send("PUT", path, object{"name": "Items", "version": 4, "filters": []any{}, "known_filters": known(current), "cards": []object{with(keep(card), "mappings", feeds())}}).want(http.StatusOK)
	p.admin.restoreVersion(path, 1, 5).want(http.StatusOK)
	p.ada().open().gone("the signed filter was deleted")

	for _, address := range []string{path + "/versions", question + "/versions"} {
		p.ada().send("GET", address, nil).want(http.StatusUnauthorized)
	}
}

// A question that comes back from the archive can be taken off dashboards, which changes them.
func TestTheLibraryKeepsVersionsToo(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	owner := a.sql(connection, "Owner")
	private := owner.questionIn(library.Personal, connection)
	board := owner.dashboardIn(library.Personal, cardFor(private))
	owner.send("POST", "/api/library/archive", these(ref("question", private))).want(http.StatusNoContent)
	owner.send("POST", "/api/library/move", moveTo(library.Top, ref("dashboard", board))).want(http.StatusNoContent)
	owner.send("POST", "/api/library/restore", with(these(ref("question", private)), "private_questions", "remove")).want(http.StatusNoContent)
	all, _ := owner.versions("/api/dashboards/" + board + "/versions")
	if len(all) != 2 || len(cardsOf(all[0]["content"].(object))) != 0 || len(cardsOf(all[1]["content"].(object))) != 1 {
		t.Errorf("versions = %v", all)
	}
}

// The new owner of a dashboard gets copies of private questions that the old one still needs. That changes the cards.
func TestATransferKeepsAVersion(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	owner, next := a.sql(connection, "Owner"), a.sql(connection, "Next")
	first, second := owner.questionIn(library.Personal, connection), owner.questionIn(library.Personal, connection)
	board := owner.dashboardIn(library.Personal, with(cardFor(first), "title", "Old"), with(cardFor(second), "y", 4))
	owner.dashboardIn(library.Personal, cardFor(first), with(cardFor(second), "y", 4)) // It needs them too.
	path := "/api/dashboards/" + board
	owner.send("PUT", path, object{"name": "Other", "version": 1, "cards": []any{}}).want(http.StatusOK)
	owner.restoreVersion(path, 1, 2).want(http.StatusOK)
	a.admin.send("POST", "/api/library/transfer", with(these(ref("dashboard", board)), "owner_id", next.id, "with_questions", true)).want(http.StatusNoContent)

	all, _ := a.admin.versions(path + "/versions")
	if got := describeVersions(all); got != "4 Admin; 3 Owner from 1; 2 Owner; 1 Owner" {
		t.Errorf("versions = %s", got)
	}
	question := func(v object) string { return cardsOf(v["content"].(object))[0]["question"].(object)["id"].(string) }
	if question(all[1]) != first || question(all[0]) == first {
		t.Errorf("the cards show %s, and showed %s", question(all[0]), question(all[1]))
	}
	// What was private stays with the old owner, also the last version before.
	if all, page := next.versions(path + "/versions"); describeVersions(all) != "4 Admin" || page["hidden"] != true {
		t.Errorf("the new owner sees %s", describeVersions(all))
	}

	// The card has another question now, and it keeps it.
	current := a.admin.send("GET", path, nil).want(http.StatusOK).decode()
	card := cardsOf(current)[0]
	next.send("PUT", path, object{"name": "Other", "version": 4, "cards": []object{with(keep(card), "title", "New"), keep(cardsOf(current)[1])}}).want(http.StatusOK)
	restored := a.admin.restoreVersion(path, 1, 5).want(http.StatusOK).decode()
	if got := cardsOf(restored)[0]; got["title"] != "New" || got["question"].(object)["id"] != question(all[0]) {
		t.Errorf("the card is %v", got)
	}
	if left := fmt.Sprint(restored["left_out"]); strings.Count(left, "because it has another question now") != 2 || !strings.Contains(left, "What the card New showed") {
		t.Errorf("left out %s", left)
	}
}

// An import that updates something keeps what was there, by whoever imports. Going back is a change here, which the next
// import does not overwrite, also if it goes back to what an import wrote.
func TestVersionsOfWhatWasImported(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	importer := a.person("Importer", server.RoleAdministrator)
	o := newOther(t, "redash-26")
	report := o.run(a.admin, nil)
	question := "/api/questions/" + itemOf(t, report, "questions", "Total")["local_id"].(string)
	board := "/api/dashboards/" + itemOf(t, report, "dashboards", "Shop today")["local_id"].(string)
	o.replace("/api/queries/4", "40000 AS goal", "50000 AS goal")
	o.replace("/api/dashboards/1", `"Shop today"`, `"Shop now"`)
	o.run(importer, nil)
	for _, path := range []string{question, board} {
		all, _ := a.admin.versions(path + "/versions")
		if got := describeVersions(all); got != "2 Importer; 1 Admin" {
			t.Fatalf("%s has the versions %s", path, got)
		}
		before := encoded(t, all[1]["content"])
		a.admin.restoreVersion(path, 1, 2).want(http.StatusOK)
		if all, _ = a.admin.versions(path + "/versions"); encoded(t, all[0]["content"]) != before {
			t.Errorf("%s came back as\n%s, and it was\n%s", path, encoded(t, all[0]["content"]), before)
		}
	}
	changedHere := func() {
		t.Helper()
		report := o.run(importer, nil)
		wantAction(t, report, "questions", "Total", "changed_here")
		wantAction(t, report, "dashboards", "Shop now", "changed_here")
	}
	changedHere()
	for _, path := range []string{question, board} {
		a.admin.restoreVersion(path, 2, 3).want(http.StatusOK)
	}
	changedHere()

	// Whoever wants it anyway can say so, and loses nothing.
	overwrite := []object{{"kind": "question", "id": itemOf(t, report, "questions", "Total")["id"]}, {"kind": "dashboard", "id": itemOf(t, report, "dashboards", "Shop today")["id"]}}
	// The other product knows no events, so whether they are hidden stays.
	a.exec("UPDATE plotgres.dashboards SET hide_events = true")
	a.exec("UPDATE plotgres.visualizations SET hide_events = true")
	o.run(importer, object{"overwrite": overwrite})
	if a.admin.send("GET", board, nil).want(http.StatusOK).decode()["hide_events"] != true {
		t.Error("an import shows the events on a dashboard again")
	}
	if a.admin.send("GET", question, nil).want(http.StatusOK).decode()["visualization"].(object)["hide_events"] != true {
		t.Error("an import shows the events of a question again")
	}
	for _, path := range []string{question, board} {
		if all, _ := a.admin.versions(path + "/versions"); describeVersions(all) != "5 Importer; 4 Admin from 2; 3 Admin from 1; 2 Importer; 1 Admin" {
			t.Errorf("%s has the versions %s", path, describeVersions(all))
		}
	}
}

// The live demo has one connection to its metadata. Whatever needs a second one meanwhile waits forever there.
func TestVersionsNeedOneConnection(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	a.places()
	questions, dashboards := a.everySetting(a.connection())
	for range a.pool.Config().MaxConns - 1 {
		conn, err := a.pool.Acquire(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(conn.Release)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	send := func(method, path string, body any) {
		t.Helper()
		response := a.admin.start(ctx, method, path, body)
		if content, err := io.ReadAll(response.Body); err != nil || response.StatusCode != http.StatusOK {
			t.Fatalf("%s %s: %d %s %v", method, path, response.StatusCode, content, err)
		}
	}
	for _, path := range slices.Concat(questions, dashboards) {
		send("PUT", path, emptied(a.admin.send("GET", path, nil).want(http.StatusOK).decode()))
		send("GET", path+"/versions", nil)
		send("POST", path+"/versions/1/restore", object{"version": 2})
	}
}

// everySetting saves questions and dashboards that use every table which belongs to them, and returns their addresses.
func (a *api) everySetting(connection string) (questions, dashboards []string) {
	a.t.Helper()
	list := a.question(connection, "SELECT 'Rome' AS city", "name", "Cities", "parameters", []object{parameter("country", "text")})
	parameters := []object{
		parameter("country", "text", "label", "Country", "default_value", "IT", "choices", object{"from": "values", "only": true, "values": []object{{"value": "IT", "label": "Italy"}, {"value": "DE", "label": "Germany"}}}),
		parameter("city", "text", "multiple", true, "default_values", []string{"Rome"}, "choices", object{"from": "question", "question_id": list, "value_column": "city", "label_column": "city", "depends_on": on("country", "country")}),
		parameter("place", "text", "required", true, "default_value", "x", "choices", fromColumn("city", "label_column", "name", "depends_on", on("country", "country", "region", "name"))),
		parameter("region", "text"),
	}
	chart := object{"type": "bar", "x_column": "a", "group_column": "b", "combine": "sum", "stacked": true, "show_legend": true, "show_labels": true, "show_totals": true,
		"x_title": "X", "y_title": "Y", "y_min": 1, "y_max": 9, "number_style": "compact", "decimals": 2, "number_prefix": "<", "number_suffix": ">", "date_style": "iso",
		"series": []object{{"column": "c", "label": "C", "color": 3}, {"column": "d", "label": "", "color": nil}}}
	written := a.question(connection, "SELECT {{country}}::text, {{city}}::text[], {{place}}::text, {{region}}::text", "description", "Text", "tags", []string{"a", "b"}, "parameters", parameters, "visualization", chart)
	built := a.admin.send("POST", "/api/questions", builtOn(connection, salesByMaker, "parameters", []object{since})).want(http.StatusCreated).id()

	// What a chart, a map and a table have that the one above cannot have.
	axes := a.question(connection, "SELECT 2", "visualization", object{"type": "bar", "x_column": "a",
		"series":      []object{{"column": "c", "label": ""}, {"column": "d", "label": "", "as_line": true, "right_axis": true}},
		"goals":       []object{{"label": "Plan", "value": 5}, {"label": "", "column": "limit", "right_axis": true}},
		"right_title": "R", "right_number_style": "compact", "right_decimals": 1, "right_number_prefix": "$", "right_number_suffix": "k", "hide_events": true})
	shades := a.question(connection, "SELECT 3", "visualization", object{"type": "pivot", "x_column": "a", "group_column": "b", "series": []object{{"column": "c", "label": ""}}, "show_shading": true})
	located := a.question(connection, "SELECT 4", "visualization", object{"type": "map", "latitude_column": "lat", "longitude_column": "lon", "size_column": "n", "series": []object{{"column": "c", "label": ""}}})
	rings := a.question(connection, "SELECT 5", "visualization", object{"type": "sunburst", "x_column": "a", "group_column": "b", "level_columns": []string{"c", "d"}, "series": []object{{"column": "n", "label": ""}}})
	target := a.admin.send("POST", "/api/dashboards", object{"name": "Target", "cards": []any{}, "filters": []object{filter("order", "integer"), filter("land", "text")}}).want(http.StatusCreated).decode()
	table := a.question(connection, "SELECT 5", "visualization", object{"type": "table", "columns": []object{
		{"column": "id", "label": "Order", "width": 90, "number_style": "plain", "decimals": 0, "number_prefix": "#", "number_suffix": "!", "date_style": "iso",
			"colors": []object{{"operator": "less", "value": "5", "color": "red"}, {"operator": "is_empty", "color": "gray"}},
			"link":   object{"kind": "dashboard", "dashboard_id": target["id"], "filters": []object{{"filter_id": known(target)[0], "column": "id"}, {"filter_id": known(target)[1], "column": "land"}}}},
		{"column": "land", "hidden": true},
		{"column": "site", "link": object{"kind": "url", "url": "https://example.org/{{id}}"}},
	}})
	calculated := a.admin.send("POST", "/api/questions", builtOn(connection, object{"source": items, "match_any": true,
		"joins": []object{{"type": "left", "left_alias": "items", "alias": "twins", "schema": "public", "table": "items", "left_columns": []string{"id", "maker_id"}, "right_columns": []string{"id", "maker_id"}}},
		"formulas": []object{
			{"name": "gross", "operands": []object{column("items", "price", "empty_as_zero", true), {"operator": "times", "number": "1.19"}}},
			{"name": "double", "operands": []object{{"formula": "gross"}, {"operator": "plus", "formula": "gross"}, with(column("items", "details", "json_path", []string{"size", "width"}, "json_type", "number", "json_lenient", true), "operator", "minus")}},
		},
		"columns": []object{{"formula": "gross"}, {"formula": "double", "label": "Twice"}},
		"filters": []object{column("items", "state", "operator", "equals", "operands", []string{"new"}, "group", 1), {"formula": "gross", "operator": "greater", "operands": []string{"2"}, "group": 1},
			column("items", "price", "operator", "less", "operands", []string{"9"})},
	})).want(http.StatusCreated).id()
	reader := a.admin.send("POST", "/api/questions", builtOn(connection, object{"source": object{"alias": "q", "question_id": calculated}, "columns": []object{column("q", "gross")}})).want(http.StatusCreated).id()
	a.admin.paste(connection, "chosen", "id\tgoal\n2\t5")
	withList := joinList("chosen", "id", "goal")
	withList["filters"] = inList("chosen", "id")["filters"]
	listed := a.admin.send("POST", "/api/questions", builtOn(connection, withList)).want(http.StatusCreated).id()

	returning := a.admin.send("POST", "/api/questions", builtOn(connection, object{"source": items, "columns": []object{},
		"cohort": object{"who": column("items", "maker_id"), "time": column("items", "made_at"), "period": "week", "periods": 8}},
		"visualization", object{"type": "cohort", "series": []object{{"column": "people", "label": ""}}})).want(http.StatusCreated).id()

	gauge := a.question(connection, "SELECT 6", "visualization", object{"type": "gauge", "series": []object{{"column": "c", "label": ""}},
		"ranges": []object{{"from": 0, "label": "Low", "color": "red"}, {"from": 5, "label": "", "color": "green"}}})
	spread := a.admin.send("POST", "/api/questions", builtOn(connection, object{"source": items, "columns": []object{column("items", "state")},
		"box": column("items", "details", "json_path", []string{"size", "width"}, "json_type", "number", "json_lenient", true)},
		"visualization", object{"type": "boxplot", "x_column": "state", "series": []object{}})).want(http.StatusCreated).id()
	often := a.admin.send("POST", "/api/questions", builtOn(connection, object{"source": items, "columns": []object{},
		"histogram": object{"alias": "items", "column": "details", "json_path": []string{"size", "width"}, "json_type": "number", "json_lenient": true, "groups": 12}},
		"visualization", object{"type": "histogram", "series": []object{}})).want(http.StatusCreated).id()

	changes := a.question(connection, "SELECT 'a' AS a, 1 AS b", "visualization", object{"type": "waterfall", "x_column": "a", "show_totals": true, "series": []object{{"column": "b", "label": "B"}}})

	filters := []object{
		filter("country", "text", "label", "Country", "default_value", "IT", "choices", parameters[0]["choices"]),
		filter("city", "text", "multiple", true, "default_values", []string{"Rome"}, "choices", parameters[1]["choices"]),
		filter("place", "text", "choices", with(parameters[2]["choices"].(object), "connection_id", connection)),
		filter("region", "text"),
		filter("days", "period"),
	}
	board := a.admin.send("POST", "/api/dashboards", object{"name": "Every", "description": "Text", "refresh_seconds": 60, "hide_events": true, "tags": []string{"a", "b"}, "filters": filters,
		"tabs": []object{{"name": "First"}, {"name": "Second"}}, "cards": []object{
			with(cardFor(written), "tab", "Second", "title", "Title", "x", 1, "y", 2, "mappings", feeds("country", "country", "city", "city")),
			{"kind": "text", "tab": "First", "title": "T", "body": "*Words*", "format": "plain", "x": 7, "y": 0, "width": 5, "height": 2},
			{"kind": "text", "tab": "Second", "title": "M", "body": "*Words*", "format": "markdown", "x": 7, "y": 0, "width": 5, "height": 2},
			with(cardFor(built), "tab", "First", "y", 9, "click", object{"kind": "rows"}),
			with(cardFor(axes), "tab", "First", "y", 13, "click", object{"kind": "none"}),
			with(cardFor(table), "tab", "First", "y", 17, "click", object{"kind": "dashboard", "dashboard_id": target["id"],
				"values": []object{{"column": "id", "filter_id": known(target)[0]}, {"column": "land", "filter_id": known(target)[1]}}}),
			with(cardFor(shades), "tab", "First", "y", 21, "click", object{"kind": "question", "question_id": written, "values": []object{{"column": "b", "parameter": "region"}, {"column": "a", "parameter": "country"}}}),
			with(cardFor(located), "tab", "First", "y", 25, "click", object{"kind": "filter", "values": []object{{"column": "c", "filter": "city"}, {"column": "a", "filter": "days", "period": "month"}}}),
		}}).want(http.StatusCreated).id()
	for _, id := range []string{written, built, axes, shades, located, table, calculated, reader, listed, returning, gauge, spread, often, changes, rings} {
		questions = append(questions, "/api/questions/"+id)
	}
	return questions, []string{"/api/dashboards/" + board}
}

// emptied is what somebody sends who takes everything out of a question or a dashboard.
func emptied(saved object) object {
	if saved["cards"] != nil {
		return object{"name": "Empty", "version": saved["version"], "cards": []any{}, "tags": []any{}, "tabs": []any{}, "filters": []any{}, "known_filters": known(saved)}
	}
	connection := saved["connection"].(object)["id"].(string)
	if saved["kind"] == "builder" {
		return builtOn(connection, countItems, "tags", []string{}, "version", saved["version"])
	}
	return questionOn(connection, "SELECT 1", "tags", []string{}, "version", saved["version"])
}

// Restoring gives back all that a question and a dashboard had.
func TestEverythingComesBack(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	a.places()
	questions, dashboards := a.everySetting(a.connection())
	for _, path := range slices.Concat(questions, dashboards) {
		all, _ := a.admin.versions(path + "/versions")
		before := encoded(t, all[0]["content"])
		a.admin.send("PUT", path, emptied(a.admin.send("GET", path, nil).want(http.StatusOK).decode())).want(http.StatusOK)
		if all, _ = a.admin.versions(path + "/versions"); encoded(t, all[0]["content"]) == before || encoded(t, all[1]["content"]) != before {
			t.Errorf("%s: the versions are %s, and it was %s", path, encoded(t, all), before)
		}
		if left := a.admin.restoreVersion(path, 1, 2).want(http.StatusOK).decode()["left_out"]; len(left.([]any)) != 0 {
			t.Errorf("%s came back without %v", path, left)
		}
		if all, _ = a.admin.versions(path + "/versions"); encoded(t, all[0]["content"]) != before {
			t.Errorf("%s came back as\n%s, and it was\n%s", path, encoded(t, all[0]["content"]), before)
		}
	}
}

// notInVersions says why a table, or a column of one, that belongs to a question or a dashboard is not in its versions.
// Whoever adds one that people save adds it to what is read in questions.contentOf or dashboards.contentOf, to
// everySetting above, and to web/src/versions. Everything else belongs here.
var notInVersions = map[string]string{
	"questions.version": "facts", "questions.created_by": "facts", "questions.created_at": "facts", "questions.updated_at": "facts", "questions.updated_by": "facts",
	"questions.updated_with_token": "facts", "questions.restored_from": "facts", "questions.query_version": "It is about stored results.",
	"questions.folder_id": "The library moves it, without a new version.", "questions.owner_id": "The same.", "questions.archived_at": "The same.", "questions.archived_by": "The same.",
	"dashboards.version": "facts", "dashboards.created_by": "facts", "dashboards.created_at": "facts", "dashboards.updated_at": "facts", "dashboards.updated_by": "facts",
	"dashboards.updated_with_token": "facts", "dashboards.restored_from": "facts",
	"dashboards.folder_id": "The library moves it, without a new version.", "dashboards.owner_id": "The same.", "dashboards.archived_at": "The same.", "dashboards.archived_by": "The same.",
	"question_versions": "the versions themselves", "dashboard_versions": "the versions themselves",
	"question_favourites": "of each person", "dashboard_favourites": "of each person",
	"event_questions":  "Events are made apart from the question.",
	"question_results": "data", "question_lists": "They follow from the SQL and the definition.", "question_schedules": "made apart from the question", "alerts": "made apart from the question",
	"share_links": "made apart from the dashboard", "embeds": "made apart from the dashboard", "embed_filters": "of embeds", "executions": "They ran.", "imported_items": "It says from where something was imported.", "reports": "made apart from the dashboard", "report_filters": "of reports",
}

// Whatever is added to a question or a dashboard in the database has to be part of its versions. This changes each column
// of each table that belongs to them, and looks whether the content is another one then.
func TestEveryColumnIsInTheVersions(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	a.places()
	connection := a.connection()
	a.connection("name", "Another")
	questions, dashboards := a.everySetting(connection)
	a.dashboard() // What refers to one needs another one.
	schema := testdb.Schema()

	type key struct {
		Table, Name, Kind, Of string
		OnDelete              string
		Columns               []string
	}
	rows, _ := a.metadata.Query(t.Context(), `
		SELECT t.relname::text, c.conname::text, c.contype::text, coalesce(o.relname::text, ''), c.confdeltype::text,
			ARRAY(SELECT attname::text FROM pg_attribute WHERE attrelid = c.conrelid AND attnum = ANY (c.conkey))
		FROM pg_constraint c JOIN pg_class t ON t.oid = c.conrelid LEFT JOIN pg_class o ON o.oid = c.confrelid
		WHERE t.relnamespace = to_regnamespace($1) AND c.contype IN ('f', 'c', 'u') ORDER BY c.contype = 'u', t.relname, c.conname`, pgx.Identifier{schema}.Sanitize())
	keys, err := pgx.CollectRows(rows, pgx.RowToStructByPos[key])
	if err != nil || len(keys) == 0 {
		t.Fatalf("%d constraints: %v", len(keys), err)
	}
	// What belongs to a question or a dashboard is deleted with it. Whatever else refers to one has to say what it is.
	belonging, all := map[string][]string{}, []string{}
	for _, root := range []string{"questions", "dashboards"} {
		tables := []string{root}
		for i := 0; i < len(tables); i++ {
			for _, k := range keys {
				if k.Kind == "f" && k.Of == tables[i] && k.OnDelete == "c" && notInVersions[k.Table] == "" && !slices.Contains(tables, k.Table) {
					tables = append(tables, k.Table)
				}
			}
		}
		belonging[root], all = tables, append(all, tables...)
	}
	// places are the columns that only say to which row of these tables another one belongs.
	places, refersTo := map[string][]string{}, map[string]string{}
	for _, k := range keys {
		if k.Kind == "f" && slices.Contains(all, k.Of) {
			if !slices.Contains(all, k.Table) && notInVersions[k.Table] == "" {
				t.Errorf("%s refers to %s, but is not deleted with it. Say in notInVersions why it is not in their versions.", k.Table, k.Of)
			}
			if k.OnDelete == "c" {
				places[k.Table] = append(places[k.Table], k.Columns...)
			}
		}
	}
	for _, k := range keys {
		switch {
		case k.Kind == "f" && len(k.Columns) == 1:
			refersTo[k.Table+"."+k.Columns[0]] = k.Of
		}
		// They would refuse most of the values below.
		if _, err := a.metadata.Exec(t.Context(), "ALTER TABLE "+pgx.Identifier{schema, k.Table}.Sanitize()+" DROP CONSTRAINT "+pgx.Identifier{k.Name}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	}
	for root, paths := range map[string][]string{"questions": questions, "dashboards": dashboards} {
		content := func() string {
			var all []string
			for _, path := range paths {
				got := a.admin.send("GET", path+"/versions", nil)
				if got.status != http.StatusOK {
					return "refused: " + got.body
				}
				all = append(all, encoded(t, got.decode()["versions"].([]any)[0].(object)["content"]))
			}
			return strings.Join(all, "\n")
		}
		before := content()
		if strings.Contains(before, "refused: ") {
			t.Fatalf("the versions of %s are not there: %s", root, before)
		}
		tables := belonging[root]
		for _, table := range tables {
			if scan[int](t, a.metadata, "SELECT count(*) FROM "+pgx.Identifier{schema, table}.Sanitize()) == 0 {
				t.Errorf("%s belongs to %s. Use it in everySetting, or say in notInVersions why it is not in their versions.", table, root)
				continue
			}
			a.eachColumn(schema, table, places[table], refersTo, func(column string) {
				if content() == before {
					t.Errorf("%s.%s belongs to %s, but is not in their versions. See notInVersions.", table, column, root)
				}
			})
			if after := content(); after != before {
				t.Fatalf("the test did not put everything back in %s:\n%s\n%s", table, before, after)
			}
		}
	}
}

// eachColumn calls changed while a column of a table has other values in all rows, once for each column that is neither in
// notInVersions nor among the places, which say to what a row belongs. A column of the primary key can be a setting too: a table
// of tags has nothing else. All constraints but the primary keys must be gone, which queries need for their groups.
func (a *api) eachColumn(schema, table string, places []string, refersTo map[string]string, changed func(column string)) {
	a.t.Helper()
	type column struct{ Name, Type string }
	rows, _ := a.metadata.Query(a.t.Context(), `
		SELECT attname::text, format_type(atttypid, NULL) FROM pg_attribute
		WHERE attrelid = to_regclass($1) AND attnum > 0 AND NOT attisdropped AND attgenerated = '' ORDER BY attnum`, pgx.Identifier{schema, table}.Sanitize())
	columns, err := pgx.CollectRows(rows, pgx.RowToStructByPos[column])
	if err != nil || len(columns) == 0 {
		a.t.Fatalf("%d columns of %s: %v", len(columns), table, err)
	}
	full := pgx.Identifier{schema, table}.Sanitize()
	run := func(sql string) {
		a.t.Helper()
		if _, err := a.metadata.Exec(a.t.Context(), sql); err != nil {
			a.t.Fatalf("%s: %v", sql, err)
		}
	}
	run("CREATE TEMPORARY TABLE before AS TABLE " + full)
	defer run("DROP TABLE before")
	names := []string{}
	for _, c := range columns {
		names = append(names, pgx.Identifier{c.Name}.Sanitize())
	}
	list := strings.Join(names, ", ")
	for _, c := range columns {
		if notInVersions[table+"."+c.Name] != "" || c.Name == "id" || slices.Contains(places, c.Name) {
			continue
		}
		other := map[string]string{
			"text": "coalesce(%s, '') || 'x'", "boolean": "NOT %s", "smallint": "coalesce(%s, 0) + 1", "integer": "coalesce(%s, 0) + 1", "double precision": "coalesce(%s, 0) + 1",
			"text[]": "array_append(coalesce(%s, '{}'), 'x')", "uuid": "gen_random_uuid()",
		}[c.Type]
		if of := refersTo[table+"."+c.Name]; of != "" {
			other = "(SELECT id FROM " + pgx.Identifier{schema, of}.Sanitize() + " o WHERE o.id IS DISTINCT FROM t.%s LIMIT 1)"
		}
		if c.Name == "position" { // The order counts, and not the number.
			other = "-%s"
		}
		if other == "" {
			a.t.Fatalf("this test does not know how to change a %s, as in %s.%s", c.Type, table, c.Name)
		}
		run("UPDATE " + full + " t SET " + c.Name + " = " + strings.ReplaceAll(other, "%s", c.Name))
		changed(c.Name)
		run("DELETE FROM " + full)
		run("INSERT INTO " + full + " (" + list + ") SELECT " + list + " FROM before")
	}
}
