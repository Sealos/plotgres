//go:build integration

package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

func (p *person) folder(name string, parent any) string {
	p.a.t.Helper()
	return p.send("POST", "/api/folders", object{"name": name, "parent_id": parent}).want(http.StatusCreated).id()
}

func ref(kind, id string) object { return object{"kind": kind, "id": id} }

func moveTo(folder string, items ...object) object {
	return object{"items": items, "folder_id": folder}
}

// paths returns the folders with those that they are in, such as "Team/Sales".
func (p *person) paths() []string {
	p.a.t.Helper()
	folders := map[string]object{}
	for _, f := range p.send("GET", "/api/folders", nil).want(http.StatusOK).decode()["folders"].([]any) {
		folders[f.(object)["id"].(string)] = f.(object)
	}
	var paths []string
	for _, f := range folders {
		path := f["name"].(string)
		for parent := f["parent_id"]; parent != nil; parent = folders[parent.(string)]["parent_id"] {
			path = folders[parent.(string)]["name"].(string) + "/" + path
		}
		paths = append(paths, path)
	}
	slices.Sort(paths)
	return paths
}

// listed returns something in a list, or nil.
func (p *person) listed(kind, id string) object {
	p.a.t.Helper()
	for _, item := range p.send("GET", "/api/"+kind+"s", nil).want(http.StatusOK).decode()[kind+"s"].([]any) {
		if item.(object)["id"] == id {
			return item.(object)
		}
	}
	return nil
}

func TestFolders(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	editor, viewer := a.person("Editor", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	sales := editor.folder(" Sales ", nil)
	italy := editor.folder("Italy", sales)
	milan := editor.folder("Milan", italy)
	shops := editor.folder("Shops", milan)
	if got, want := fmt.Sprint(viewer.paths()), "[Team Team/Sales Team/Sales/Italy Team/Sales/Italy/Milan Team/Sales/Italy/Milan/Shops]"; got != want {
		t.Errorf("folders = %s, want %s", got, want)
	}
	const missing = "00000000-0000-4000-8000-00000000000f"
	for _, test := range []struct {
		method, id string
		body       object
		status     int
		code       string
	}{
		{"POST", "", object{"name": "Fifth", "parent_id": shops}, 422, "folder_too_deep"},
		{"POST", "", object{"name": "sales"}, 409, "folder_name_taken"},
		{"POST", "", object{"name": " "}, 422, "invalid_name"},
		{"POST", "", object{}, 422, "invalid_name"},
		{"POST", "", object{"name": "A\nB"}, 422, "invalid_name"},
		{"POST", "", object{"name": "A", "parent_id": missing}, 422, "unknown_folder"},
		{"POST", "", object{"name": "A", "parent_id": "x"}, 422, "unknown_folder"},
		{"PATCH", "/" + sales, object{"parent_id": milan}, 422, "folder_in_itself"},
		{"PATCH", "/" + sales, object{"parent_id": sales}, 422, "folder_in_itself"},
		{"PATCH", "/" + library.Top, object{"name": "All"}, 422, "top_folder"},
		{"PATCH", "/" + missing, object{"name": "All"}, 404, "not_found"},
		{"DELETE", "/" + library.Top, nil, 422, "top_folder"},
		{"DELETE", "/" + missing, nil, 404, "not_found"},
		{"DELETE", "/" + sales, nil, 409, "folder_not_empty"},
		{"DELETE", "/" + sales + "?contents=burn", nil, 422, "invalid_contents"},
	} {
		editor.send(test.method, "/api/folders"+test.id, test.body).wantError(test.status, test.code)
	}
	// With everything in it, it would be too deep.
	other := editor.folder("Other", nil)
	editor.send("PATCH", "/api/folders/"+sales, object{"parent_id": other}).wantError(http.StatusUnprocessableEntity, "folder_too_deep")
	editor.send("PATCH", "/api/folders/"+milan, object{"parent_id": other, "name": "Milano"}).want(http.StatusOK)
	editor.send("DELETE", "/api/folders/"+italy, nil).want(http.StatusNoContent)
	if got, want := fmt.Sprint(viewer.paths()), "[Team Team/Other Team/Other/Milano Team/Other/Milano/Shops Team/Sales]"; got != want {
		t.Errorf("folders = %s, want %s", got, want)
	}
}

// What is in a folder that is deleted moves up, also what the person may not see.
func TestDeletingAFolderKeepsItsContents(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	editor := a.person("Editor", server.RoleEditor)
	sales := editor.folder("Sales", nil)
	italy := editor.folder("Italy", sales)
	// The same name as the folder that goes, and as one above.
	inner := editor.folder("Italy", italy)
	clash := editor.folder("Rome", italy)
	rome := editor.folder("Rome", sales)
	question := a.question(a.connection(), "SELECT 1", "folder_id", italy)
	dashboard := a.admin.send("POST", "/api/dashboards", object{"name": "D", "cards": []any{}, "folder_id": italy}).want(http.StatusCreated).id()
	editor.send("DELETE", "/api/folders/"+italy+"?contents=move", nil).wantError(http.StatusConflict, "folder_name_taken")
	if got := a.admin.listed("question", question)["folder_id"]; got != italy {
		t.Errorf("after a refusal, the question is in %v", got)
	}
	editor.send("PATCH", "/api/folders/"+clash, object{"name": "Roma"}).want(http.StatusOK)
	editor.send("DELETE", "/api/folders/"+italy+"?contents=move", nil).want(http.StatusNoContent)
	if q, d := a.admin.listed("question", question)["folder_id"], editor.listed("dashboard", dashboard)["folder_id"]; q != sales || d != sales {
		t.Errorf("the question is in %v and the dashboard in %v, want %s", q, d, sales)
	}
	if got, want := fmt.Sprint(editor.paths()), "[Team Team/Sales Team/Sales/Italy Team/Sales/Roma Team/Sales/Rome]"; got != want {
		t.Errorf("folders = %s, want %s", got, want)
	}
	_, _ = inner, rome
	if events := a.admin.send("GET", "/api/audit-events?kind=library", nil).want(http.StatusOK).body; !strings.Contains(events, `"folder_deleted"`) {
		t.Errorf("events = %s", events)
	}
}

// Two moves that are right alone can make a circle, or too many levels, together.
func TestFoldersThatChangeAtTheSameTime(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	for range 5 {
		one, two := a.admin.folder("One", nil), a.admin.folder("Two", nil)
		statuses := at2(
			func() int { return a.admin.send("PATCH", "/api/folders/"+one, object{"parent_id": two}).status },
			func() int { return a.admin.send("PATCH", "/api/folders/"+two, object{"parent_id": one}).status })
		if statuses != [2]int{200, 422} && statuses != [2]int{422, 200} {
			t.Fatalf("two moves into each other: %v", statuses)
		}
		statuses = at2(
			func() int { return a.admin.send("POST", "/api/folders", object{"name": "Same"}).status },
			func() int { return a.admin.send("POST", "/api/folders", object{"name": "SAME"}).status })
		if statuses != [2]int{201, 409} && statuses != [2]int{409, 201} {
			t.Fatalf("two folders with one name: %v", statuses)
		}
		if _, err := a.metadata.Exec(t.Context(), "DELETE FROM plotgres.folders WHERE parent_id IS NOT NULL"); err != nil {
			t.Fatal(err)
		}
		// Either the dashboard is saved first and moves up, or its folder is gone.
		full := a.admin.folder("Full", nil)
		statuses = at2(
			func() int { return a.admin.send("DELETE", "/api/folders/"+full+"?contents=move", nil).status },
			func() int {
				return a.admin.send("POST", "/api/dashboards", object{"name": "D", "cards": []any{}, "folder_id": full}).status
			})
		if statuses != [2]int{204, 201} && statuses != [2]int{204, 422} {
			t.Fatalf("saving into a folder that is deleted: %v", statuses)
		}
	}
}

// at2 does two things at the same time.
func at2(one, two func() int) (statuses [2]int) {
	var wg sync.WaitGroup
	wg.Go(func() { statuses[0] = one() })
	wg.Go(func() { statuses[1] = two() })
	wg.Wait()
	return statuses
}

func TestMovingItems(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection, hidden := a.connection(), a.connection()
	editor := a.person("Editor", server.RoleEditor)
	a.grant(connection, editor, access.SQL)
	folder := editor.folder("Sales", nil)
	question, secret := a.question(connection, "SELECT 1"), a.question(hidden, "SELECT 1")
	dashboard := a.dashboard()["id"].(string)
	for _, item := range []object{editor.listed("question", question), editor.listed("dashboard", dashboard)} {
		if item["folder_id"] != library.Top || fmt.Sprint(item["tags"]) != "[]" {
			t.Errorf("without a choice it is at %v with %v", item["folder_id"], item["tags"])
		}
	}
	both := []object{ref("question", question), ref("dashboard", dashboard)}
	// All of them or none.
	editor.send("POST", "/api/library/move", moveTo(folder, append(both, ref("question", secret))...)).wantError(http.StatusNotFound, "not_found")
	a.grant(hidden, editor, access.View)
	editor.send("POST", "/api/library/move", moveTo(folder, append(both, ref("question", secret))...)).wantError(http.StatusForbidden, "forbidden")
	editor.send("POST", "/api/library/move", moveTo("x", both...)).wantError(http.StatusUnprocessableEntity, "unknown_folder")
	editor.send("POST", "/api/library/move", moveTo("", both...)).wantError(http.StatusUnprocessableEntity, "unknown_folder")
	editor.send("POST", "/api/library/move", moveTo(folder)).wantError(http.StatusUnprocessableEntity, "invalid_items")
	editor.send("POST", "/api/library/move", moveTo(folder, ref("folder", folder))).wantError(http.StatusUnprocessableEntity, "invalid_items")
	if got := editor.listed("dashboard", dashboard)["folder_id"]; got != library.Top {
		t.Errorf("after refusals it is at %v", got)
	}
	editor.send("POST", "/api/library/move", moveTo(folder, append(both, both...)...)).want(http.StatusNoContent)
	q := editor.listed("question", question)
	if d := editor.listed("dashboard", dashboard); q["folder_id"] != folder || d["folder_id"] != folder || d["version"] != 1.0 {
		t.Errorf("moved: %v, %v", q, d)
	}
}

// Work that began before a tag got another name does not bring the old one back.
func TestTagsThatWereRenamedMeanwhile(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	question := a.question(connection, "SELECT 1", "tags", []string{"cash", "daily"})
	dashboard := a.admin.send("POST", "/api/dashboards", object{"name": "D", "cards": []any{}, "tags": []string{"cash"}}).want(http.StatusCreated).id()
	a.admin.send("POST", "/api/tags/rename", object{"from": "cash", "to": "money"}).want(http.StatusNoContent)
	for _, test := range []struct {
		tags, known []string
		want        string
	}{
		{[]string{"cash", "daily", "new"}, []string{"cash", "daily"}, "[daily money new]"},
		{[]string{"cash", "new"}, []string{"cash", "daily"}, "[money new]"},
		{[]string{"cash"}, nil, "[cash]"},
	} {
		version := scan[int](t, a.metadata, "SELECT version FROM plotgres.questions WHERE id = $1", question)
		body := questionOn(connection, "SELECT 1", "version", version, "tags", test.tags)
		if test.known != nil {
			body["known_tags"] = test.known
		}
		if got := fmt.Sprint(a.admin.send("PUT", "/api/questions/"+question, body).want(http.StatusOK).decode()["tags"]); got != test.want {
			t.Errorf("%v from %v: %s", test.tags, test.known, got)
		}
	}
	saved := a.admin.send("PUT", "/api/dashboards/"+dashboard, object{"name": "D", "version": 1, "cards": []any{}, "tags": []string{"cash", "new"}, "known_tags": []string{"cash"}}).want(http.StatusOK).decode()
	if got := fmt.Sprint(saved["tags"]); got != "[money new]" {
		t.Errorf("the dashboard has %s", got)
	}
	// Something new from old work: only what nothing has any more is left out.
	a.admin.send("POST", "/api/tags/rename", object{"from": "cash", "to": "money", "merge": true}).want(http.StatusNoContent)
	copied := a.admin.send("POST", "/api/questions", questionOn(connection, "SELECT 1", "tags", []string{"cash", "new", "own"}, "known_tags", []string{"cash", "new"})).want(http.StatusCreated).decode()
	if got := fmt.Sprint(copied["tags"]); got != "[new own]" {
		t.Errorf("the copy has %s", got)
	}
	// A tag that only hidden items have looks like one that nothing has.
	a.question(connection, "SELECT 1", "tags", []string{"layoffs"}, "folder_id", library.Personal)
	a.question(a.connection(), "SELECT 1", "tags", []string{"mergers"})
	guess := []string{"layoffs", "mergers", "money", "nothing"}
	if got := fmt.Sprint(a.sql(connection, "Editor").send("POST", "/api/questions", questionOn(connection, "SELECT 1", "tags", guess, "known_tags", guess)).want(http.StatusCreated).decode()["tags"]); got != "[money]" {
		t.Errorf("somebody learns of %s", got)
	}
}

func TestTags(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	question := a.question(connection, "SELECT 1", "tags", []string{" Money ", "daily", "money"})
	dashboard := a.admin.send("POST", "/api/dashboards", object{"name": "D", "cards": []any{}, "tags": []string{"cash"}}).want(http.StatusCreated).id()
	tags := func(kind, id string) string { return fmt.Sprint(a.admin.listed(kind, id)["tags"]) }
	if got := tags("question", question); got != "[daily money]" {
		t.Errorf("tags = %s", got)
	}
	// Whoever knows no tags keeps them.
	path := "/api/questions/" + question
	if got := a.admin.send("PUT", path, questionOn(connection, "SELECT 2", "version", 1)).want(http.StatusOK).decode()["tags"]; fmt.Sprint(got) != "[daily money]" {
		t.Errorf("tags = %v", got)
	}
	for _, invalid := range [][]string{{""}, {strings.Repeat("x", 51)}, {"a\nb"}, strings.Split("a b c d e f g h i j k l m n o p q r s t u", " ")} {
		a.admin.send("PUT", path, questionOn(connection, "SELECT 2", "version", 2, "tags", invalid)).wantError(http.StatusUnprocessableEntity, "invalid_tags")
	}
	rename := func(from, to string, merge bool) answer {
		return a.admin.send("POST", "/api/tags/rename", object{"from": from, "to": to, "merge": merge})
	}
	rename("gone", "money", true).wantError(http.StatusNotFound, "not_found")
	rename("cash", "Money", false).wantError(http.StatusConflict, "tag_exists")
	rename("cash", "Money", true).want(http.StatusNoContent)
	rename("daily", "every day", false).want(http.StatusNoContent)
	if q, d := tags("question", question), tags("dashboard", dashboard); q != "[every day money]" || d != "[money]" {
		t.Errorf("tags = %s and %s", q, d)
	}
	rename("every day", "money", true).want(http.StatusNoContent)
	if got := tags("question", question); got != "[money]" {
		t.Errorf("tags = %s", got)
	}
	a.admin.send("PUT", "/api/dashboards/"+dashboard, object{"name": "D", "version": 1, "cards": []any{}, "tags": []string{}}).want(http.StatusOK)
	if got := tags("dashboard", dashboard); got != "[]" {
		t.Errorf("tags = %s", got)
	}
}
