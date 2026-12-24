//go:build integration

package main

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

func TestQuestionRoundTrip(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	author := a.person("Author", server.RoleEditor)
	a.grant(id, author, access.SQL)
	parameters := []any{
		object{"name": "since", "label": "Since", "type": "date", "default_value": "2026-01-01", "required": true},
		object{"name": "city", "label": "", "type": "text", "default_value": nil, "required": false},
	}
	visualization := object{"type": "bar", "x_column": "month", "group_column": "channel", "compare_column": nil, "latitude_column": nil, "longitude_column": nil, "size_column": nil, "combine": "sum",
		"stacked": true, "show_legend": true, "show_labels": false, "show_totals": false, "x_title": "Month", "y_title": "Euros", "y_min": -1.5, "y_max": 1e9,
		"number_style": "compact", "decimals": 1, "number_prefix": "€ ", "number_suffix": "/day", "date_style": "month",
		"columns":     []object{},
		"series":      []any{object{"column": "total", "label": "Total", "color": 3, "as_line": false, "right_axis": false}, object{"column": "tax", "label": "", "color": nil, "as_line": false, "right_axis": false}},
		"goals":       []any{object{"label": "Limit", "value": 0.5, "column": nil, "right_axis": false}, object{"label": "", "value": nil, "column": "target", "right_axis": false}},
		"right_title": "", "right_number_style": "auto", "right_decimals": nil, "right_number_prefix": "", "right_number_suffix": "", "show_shading": false}
	in := questionOn(id, "SELECT {{since}}, {{city}}", "name", " Sales ", "description", "By month\n", "parameters", parameters, "visualization", visualization)
	created := author.send("POST", "/api/questions", in).want(http.StatusCreated).decode()
	path := "/api/questions/" + created["id"].(string)
	got := author.send("GET", path, nil).want(http.StatusOK).decode()
	if fmt.Sprint(got) != fmt.Sprint(created) {
		t.Errorf("read %v, created %v", got, created)
	}
	for key, want := range map[string]any{
		"name": "Sales", "description": "By month\n", "kind": "sql", "sql": "SELECT {{since}}, {{city}}", "version": 1, "access": "sql",
		"parameters": parameters, "visualization": visualization,
		"connection": object{"id": id, "name": "Shop"}, "created_by": object{"id": author.id, "name": "Author"},
	} {
		if fmt.Sprint(got[key]) != fmt.Sprint(want) {
			t.Errorf("%s = %v, want %v", key, got[key], want)
		}
	}
	updated := author.send("PUT", path, questionOn(id, "SELECT 1", "name", "Other", "version", 1)).want(http.StatusOK).decode()
	if updated["version"] != 2.0 || len(updated["parameters"].([]any)) != 0 || updated["visualization"].(object)["type"] != "table" {
		t.Errorf("updated = %v", updated)
	}

	// Others see everything but the SQL.
	for _, level := range []access.Level{access.View, access.Explore} {
		reader := a.person("Reader", server.RoleEditor)
		a.grant(id, reader, level)
		shown := reader.send("GET", path, nil).want(http.StatusOK)
		if _, ok := shown.decode()["sql"]; ok || strings.Contains(shown.body, "SELECT") || shown.decode()["name"] != "Other" {
			t.Errorf("with %s: %s", level, shown.body)
		}
		if list := reader.send("GET", "/api/questions", nil).want(http.StatusOK); strings.Contains(list.body, "SELECT") || !strings.Contains(list.body, "Other") {
			t.Errorf("with %s, the list is %s", level, list.body)
		}
	}
}

func TestQuestionVersions(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	path := "/api/questions/" + a.question(id, "SELECT 1")
	var wg sync.WaitGroup
	statuses := make([]int, 8)
	for i := range statuses {
		wg.Go(func() {
			statuses[i] = a.admin.send("PUT", path, questionOn(id, "SELECT 1", "version", 1, "name", fmt.Sprint(i))).status
		})
	}
	wg.Wait()
	saved := 0
	for _, status := range statuses {
		if status == http.StatusOK {
			saved++
		} else if status != http.StatusConflict {
			t.Errorf("status = %d", status)
		}
	}
	if saved != 1 {
		t.Errorf("%d of the concurrent changes were saved", saved)
	}
	a.admin.send("PUT", path, questionOn(id, "SELECT 1", "version", 1)).wantError(http.StatusConflict, "version_conflict")
	a.admin.send("PUT", path, questionOn(id, "SELECT 1")).wantError(http.StatusConflict, "version_conflict")
	a.admin.send("PUT", path, questionOn(id, "SELECT 1", "version", 2)).want(http.StatusOK)
}

// Moving a question needs access to where it is and to where it goes.
func TestMovingAQuestionNeedsBothConnections(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	from, to := a.connection(), a.connection()
	question := a.question(from, "SELECT 1")
	for _, test := range []struct {
		from, to access.Level
		want     int
	}{
		{access.SQL, access.None, http.StatusNotFound}, {access.SQL, access.Explore, http.StatusForbidden},
		{access.None, access.SQL, http.StatusNotFound}, {access.View, access.SQL, http.StatusForbidden},
		{access.SQL, access.SQL, http.StatusOK},
	} {
		editor := a.person("Editor", server.RoleEditor)
		a.grant(from, editor, test.from)
		a.grant(to, editor, test.to)
		if got := editor.send("PUT", "/api/questions/"+question, questionOn(to, "SELECT 1", "version", 1)); got.status != test.want {
			t.Errorf("from %s to %s: %d %s", test.from, test.to, got.status, got.body)
		}
	}
}

func TestInvalidQuestions(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	chart := func(changes ...any) object {
		return with(object{"type": "line", "x_column": "x", "series": []object{{"column": "y"}}}, changes...)
	}
	a.question(id, "SELECT 1", "visualization", chart())
	a.question(id, "SELECT 1", "visualization", chart("type", "pivot", "group_column", "g", "combine", "average", "show_totals", true))
	a.question(id, "SELECT 1", "visualization", object{"type": "map", "x_column": "place", "group_column": "g", "size_column": "s"})
	places := a.question(id, "SELECT 1", "visualization", object{"type": "map", "latitude_column": "lat", "longitude_column": "lng", "series": []object{{"column": "name"}}})
	if v := a.admin.send("GET", "/api/questions/"+places, nil).want(http.StatusOK).decode()["visualization"].(object); v["latitude_column"] != "lat" || v["longitude_column"] != "lng" || v["x_column"] != nil {
		t.Errorf("a map is saved as %v", v)
	}
	card := a.question(id, "SELECT 1", "visualization", chart("type", "kpi", "x_column", nil, "compare_column", "before"))
	// What is left out has its default.
	saved := a.admin.send("GET", "/api/questions/"+card, nil).want(http.StatusOK).decode()["visualization"].(object)
	for key, want := range (object{"combine": "none", "number_style": "auto", "date_style": "auto", "decimals": nil, "y_min": nil, "compare_column": "before"}) {
		if saved[key] != want {
			t.Errorf("%s = %v, want %v", key, saved[key], want)
		}
	}
	for code, changes := range map[string][][]any{
		"invalid_name":         {{"name", ""}, {"name", strings.Repeat("é", 201)}},
		"invalid_description":  {{"description", strings.Repeat("a", 2001)}, {"description", "\x00"}},
		"invalid_kind":         {{"kind", ""}, {"kind", "builder"}, {"kind", "map"}, {"definition", countItems}},
		"invalid_sql":          {{"sql", ""}, {"sql", strings.Repeat("a", 100_001)}, {"sql", "SELECT '\x00'"}},
		"undeclared_parameter": {{"sql", "SELECT {{a}}"}},
		"invalid_visualization": {{"visualization", object{}}, {"visualization", chart("type", "globe")}, {"visualization", chart("type", "map", "x_column", nil)}, {"visualization", chart("type", "map", "latitude_column", "a", "longitude_column", "b")},
			{"visualization", chart("type", "map", "x_column", nil, "latitude_column", "a")}, {"visualization", chart("size_column", "a")}, {"visualization", chart("x_column", nil)}, {"visualization", chart("series", []object{})}, {"visualization", chart("stacked", true)}, {"visualization", chart("type", "table")}, {"visualization", chart("series", []object{{"column": "y", "color": 9}})},
			{"visualization", chart("type", "kpi")}, {"visualization", chart("type", "pivot", "x_column", nil)}, {"visualization", chart("compare_column", "z")},
			{"visualization", chart("combine", "median")}, {"visualization", chart("number_style", "roman")}, {"visualization", chart("date_style", "%Y")},
			{"visualization", chart("decimals", 11)}, {"visualization", chart("decimals", -1)}, {"visualization", chart("y_min", 5, "y_max", 5)}},
		"invalid_axis_title":   {{"visualization", chart("x_title", strings.Repeat("a", 101))}, {"visualization", chart("y_title", "a\nb")}},
		"invalid_number_unit":  {{"visualization", chart("number_prefix", strings.Repeat("€", 21))}, {"visualization", chart("number_suffix", "\x00")}},
		"invalid_column":       {{"visualization", chart("x_column", "")}, {"visualization", chart("series", []object{{"column": "\x00"}})}},
		"invalid_series_label": {{"visualization", chart("series", []object{{"column": "y", "label": "a\nb"}})}},
		"not_found":            {{"connection_id", ""}, {"connection_id", "00000000-0000-4000-8000-000000000000"}},
	} {
		for _, change := range changes {
			got := a.admin.send("POST", "/api/questions", questionOn(id, "SELECT 1", change...))
			if got.status < 400 || got.status >= 500 || got.decode()["error"].(object)["code"] != code {
				t.Errorf("%.80q: %d %s, want %s", change, got.status, got.body, code)
			}
		}
	}
}

func TestDashboardShowsOnlyAllowedCards(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	open, closed := a.connection("default_access", "view"), a.connection()
	shown := a.question(open, "SELECT 'visible sql'", "name", "Shown")
	hidden := a.question(closed, "SELECT 1", "name", "Secret name")
	deleted := a.question(open, "SELECT 1", "name", "Deleted name")
	dashboard := a.dashboard(
		with(cardFor(shown), "title", "First"),
		with(cardFor(hidden), "title", "Secret title", "x", 6),
		with(cardFor(deleted), "title", "Old title", "y", 4),
		object{"kind": "text", "body": "# Hello", "title": "Text", "x": 0, "y": 8, "width": 12, "height": 1},
	)
	path := "/api/dashboards/" + dashboard["id"].(string)
	a.admin.destroy("question", deleted)

	viewer := a.person("Viewer", server.RoleViewer)
	got := viewer.send("GET", path, nil).want(http.StatusOK)
	for _, secret := range []string{"Secret", "Old title", "Deleted name", "visible sql", hidden, closed} {
		if strings.Contains(got.body, secret) {
			t.Errorf("the viewer sees %q in %s", secret, got.body)
		}
	}
	cards := cardsOf(got.decode())
	var statuses []any
	for _, card := range cards {
		statuses = append(statuses, card["status"])
	}
	if fmt.Sprint(statuses) != "[ready no_access question_deleted ready]" {
		t.Fatalf("statuses = %v", statuses)
	}
	if cards[0]["title"] != "First" || cards[0]["question"].(object)["name"] != "Shown" || cards[3]["body"] != "# Hello" || cards[1]["x"] != 6.0 {
		t.Errorf("cards = %v", cards)
	}

	// An editor can move and remove cards that they cannot see, without changing
	// them, but cannot add one.
	editor := a.person("Editor", server.RoleEditor)
	keep := func(card object, y int) object {
		return object{"id": card["id"], "x": card["x"], "y": y, "width": card["width"], "height": card["height"]}
	}
	change := func(cards ...object) object {
		return object{"name": "Changed", "version": 1, "refresh_seconds": 60, "cards": cards}
	}
	editor.send("PUT", path, change(cardFor(hidden))).wantError(http.StatusNotFound, "not_found")
	// Not even to the title that it has, because the answer would tell.
	for _, title := range []string{"Chosen by the editor", "Secret title"} {
		editor.send("PUT", path, change(with(keep(cards[1], 20), "title", title), keep(cards[2], 0))).wantError(http.StatusUnprocessableEntity, "invalid_card")
	}
	moved := editor.send("PUT", path, change(keep(cards[1], 20), keep(cards[2], 0))).want(http.StatusOK)
	if strings.Contains(moved.body, "Secret") {
		t.Errorf("the editor sees %s", moved.body)
	}
	seen := a.admin.send("GET", path, nil).want(http.StatusOK).decode()
	cards = cardsOf(seen)
	if len(cards) != 2 || cards[1]["title"] != "Secret title" || cards[1]["y"] != 20.0 || seen["version"] != 2.0 || seen["refresh_seconds"] != 60.0 {
		t.Errorf("afterwards: %v", seen)
	}
	editor.send("PUT", path, change()).wantError(http.StatusConflict, "version_conflict")
}

func TestInvalidDashboards(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	question := a.question(a.connection(), "SELECT 1")
	other := cardsOf(a.dashboard(cardFor(question)))[0]
	dashboard := a.dashboard(cardFor(question))
	card := cardsOf(dashboard)[0]
	place := object{"x": 0, "y": 0, "width": 1, "height": 1}
	existing := with(place, "id", card["id"])
	many := make([]object, 101)
	for i := range many {
		many[i] = cardFor(question)
	}
	for code, changes := range map[string][][]any{
		"invalid_name":            {{"name", ""}},
		"invalid_refresh_seconds": {{"refresh_seconds", 1}, {"refresh_seconds", 90000}},
		"invalid_x":               {{"cards", []object{with(cardFor(question), "x", -1)}}, {"cards", []object{with(cardFor(question), "x", 12)}}},
		"invalid_y":               {{"cards", []object{with(cardFor(question), "y", -1)}}, {"cards", []object{with(cardFor(question), "y", 10001)}}},
		"invalid_width":           {{"cards", []object{with(cardFor(question), "width", 0)}}, {"cards", []object{with(cardFor(question), "width", 13)}}},
		"invalid_height":          {{"cards", []object{with(cardFor(question), "height", 0)}}, {"cards", []object{with(cardFor(question), "height", 101)}}},
		"invalid_card": {
			{"cards", []object{with(cardFor(question), "x", 7)}}, {"cards", []object{place}}, {"cards", many},
			{"cards", []object{with(cardFor(question), "body", "x")}}, {"cards", []object{with(place, "kind", "text")}},
			{"cards", []object{existing, existing}}, {"cards", []object{with(place, "id", other["id"])}},
			{"cards", []object{with(existing, "kind", "text")}}, {"cards", []object{with(existing, "body", "x")}},
			{"cards", []object{with(existing, "question_id", other["id"])}}, {"cards", []object{with(existing, "question_id", question)}},
		},
		"not_found": {{"cards", []object{cardFor("00000000-0000-4000-8000-000000000000")}}, {"cards", []object{cardFor("x")}}, {"cards", []object{cardFor(strings.ReplaceAll(question, "-", "_"))}}},
	} {
		for _, change := range changes {
			got := a.admin.send("PUT", "/api/dashboards/"+dashboard["id"].(string), with(object{"name": "Dashboard", "version": 1}, change...))
			if got.status < 400 || got.status >= 500 || got.decode()["error"].(object)["code"] != code {
				t.Errorf("%.120v: %d %s, want %s", change, got.status, got.body, code)
			}
		}
	}
	// Nothing of a refused change is kept.
	if got := a.admin.send("GET", "/api/dashboards/"+dashboard["id"].(string), nil).decode(); got["version"] != 1.0 || len(cardsOf(got)) != 1 {
		t.Errorf("afterwards: %v", got)
	}
}

// The answer to a saved dashboard has each question as it was at one moment.
func TestSavedDashboardShowsOneVersion(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	parameter := func(label string) []object {
		return []object{{"name": "p", "label": label, "type": "text", "default_value": nil, "required": false}}
	}
	question := a.question(a.connection(), "SELECT 1", "name", "Old", "parameters", parameter("Old"))
	dashboard := a.dashboard(cardFor(question))
	card := cardsOf(dashboard)[0]
	change := object{"name": "Dashboard", "version": 1, "cards": []object{{"id": card["id"], "x": 0, "y": 0, "width": 1, "height": 1}}}

	// Reading the parameters has to wait, after the question itself was read.
	tx, err := a.metadata.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) error { _, err := tx.Exec(t.Context(), sql, args...); return err }
	if err := exec("LOCK TABLE plotgres.question_parameters IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	saved := make(chan answer)
	go func() {
		saved <- a.admin.send("PUT", "/api/dashboards/"+dashboard["id"].(string), change)
	}()
	a.await("the wait for the parameters", func() bool {
		return scan[bool](t, a.data, `SELECT EXISTS (SELECT FROM pg_stat_activity
			WHERE datname = $1 AND wait_event_type = 'Lock' AND query LIKE '%question_parameters%')`, a.metadata.Config().Database)
	})
	// Someone saves the question now. It must have to wait.
	err = exec("SET LOCAL lock_timeout = '300ms'")
	if err == nil {
		err = exec("UPDATE plotgres.questions SET name = 'New', version = 2 WHERE id = $1", question)
	}
	if err == nil {
		err = exec("UPDATE plotgres.question_parameters SET label = 'New' WHERE question_id = $1", question)
	}
	if err == nil {
		err = tx.Commit(t.Context())
	} else {
		_ = tx.Rollback(t.Context())
	}
	t.Logf("the other change: %v", err)
	shown := cardsOf((<-saved).want(http.StatusOK).decode())[0]["question"].(object)
	if label := shown["parameters"].([]any)[0].(object)["label"]; shown["name"] != label {
		t.Errorf("the question is %q and its parameter %q", shown["name"], label)
	}
}
