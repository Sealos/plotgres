//go:build integration

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

const importKey = "zebra-import-key"

// other is Metabase or Redash with the answers that were recorded from a real one, see TestLive in internal/importing.
type other struct {
	*httptest.Server
	t       *testing.T
	product string
	mu      sync.Mutex
	answers map[string]json.RawMessage
	asked   []string
}

func newOther(t *testing.T, name string) *other {
	t.Helper()
	encoded, err := os.ReadFile("../../internal/importing/testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	product, _, _ := strings.Cut(name, "-")
	o := &other{t: t, product: product}
	if err := json.Unmarshal(encoded, &o.answers); err != nil {
		t.Fatal(err)
	}
	o.Server = httptest.NewServer(http.HandlerFunc(o.serve))
	t.Cleanup(o.Close)
	return o
}

func (o *other) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	name := r.URL.RequestURI()
	if r.Method != http.MethodGet {
		sum := sha256.Sum256(body)
		name = r.Method + " " + name + " " + hex.EncodeToString(sum[:6])
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.asked = append(o.asked, r.Method+" "+r.URL.Path)
	answer, ok := o.answers[name]
	switch {
	case r.Header.Get("X-Api-Key") != importKey && r.Header.Get("Authorization") != "Key "+importKey:
		http.Error(w, "zebra is not allowed", http.StatusUnauthorized)
	case !ok:
		http.Error(w, "zebra is missing", http.StatusNotFound)
	default:
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(answer)
	}
}

// replace changes a text in one of the answers.
func (o *other) replace(name, before, after string) {
	o.t.Helper()
	o.mu.Lock()
	defer o.mu.Unlock()
	changed := strings.ReplaceAll(string(o.answers[name]), before, after)
	if changed == string(o.answers[name]) {
		o.t.Fatalf("%s does not have %q", name, before)
	}
	o.answers[name] = json.RawMessage(changed)
}

// edit changes the object in one of the answers.
func (o *other) edit(name string, change func(object)) {
	o.t.Helper()
	o.mu.Lock()
	defer o.mu.Unlock()
	var answer object
	if err := json.Unmarshal(o.answers[name], &answer); err != nil {
		o.t.Fatal(err)
	}
	change(answer)
	encoded, err := json.Marshal(answer)
	if err != nil {
		o.t.Fatal(err)
	}
	o.answers[name] = encoded
}

func (o *other) body(changes object) object {
	body := object{"product": o.product, "address": o.URL, "key": importKey, "folder_id": library.Personal}
	for name, value := range changes {
		body[name] = value
	}
	return body
}

func (o *other) preview(p *person, changes object) object {
	o.t.Helper()
	return p.send("POST", "/api/imports/preview", o.body(changes)).want(http.StatusOK).decode()
}

// run looks and then imports what was seen.
func (o *other) run(p *person, changes object) object {
	o.t.Helper()
	body := o.body(changes)
	body["plan"] = o.preview(p, changes)["plan"]
	return p.send("POST", "/api/imports", body).want(http.StatusOK).decode()
}

// actions has what happens to each item, such as "Total: create".
func actions(report object, list string) map[string]string {
	found := map[string]string{}
	for _, one := range report[list].([]any) {
		item := one.(object)
		found[item["name"].(string)] = item["action"].(string)
	}
	return found
}

func itemOf(t *testing.T, report object, list, name string) object {
	t.Helper()
	for _, one := range report[list].([]any) {
		if item := one.(object); item["name"] == name {
			return item
		}
	}
	t.Fatalf("there is no %q in %v", name, report[list])
	return nil
}

func wantAction(t *testing.T, report object, list, name, want string) {
	t.Helper()
	if got := actions(report, list)[name]; got != want {
		t.Errorf("%s: %q, and not %q", name, got, want)
	}
}

// counts has how much there is of everything that an import could make twice.
func (a *api) counts() string {
	a.t.Helper()
	return scan[string](a.t, a.metadata, `SELECT concat_ws(' ', (SELECT count(*) FROM plotgres.connections), (SELECT count(*) FROM plotgres.questions), (SELECT count(*) FROM plotgres.dashboards),
		(SELECT count(*) FROM plotgres.cards), (SELECT count(*) FROM plotgres.dashboard_filters), (SELECT count(*) FROM plotgres.folders), (SELECT count(*) FROM plotgres.imported_items))`)
}

func TestImportFromMetabase(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	o := newOther(t, "metabase-66")
	before := a.counts()
	report := o.preview(a.admin, nil)
	if after := a.counts(); after != before {
		t.Errorf("the dry run changed %s to %s", before, after)
	}
	connection := report["connections"].([]any)[0].(object)
	if connection["action"] != "create" || !strings.HasSuffix(connection["address"].(string), ":5432") {
		t.Errorf("the connection is %v", connection)
	}

	report = o.run(a.admin, nil)
	id := report["connections"].([]any)[0].(object)["connection_id"].(string)
	made := a.admin.send("GET", "/api/connections/"+id, nil).want(http.StatusOK).decode()
	if made["has_password"] != false || made["default_access"] != "none" || made["username"] != "reader" || made["first_weekday"] != "sunday" {
		t.Errorf("the connection became %v", made)
	}
	for name, action := range actions(report, "questions") {
		if action != "create" {
			t.Errorf("%s: %s", name, action)
		}
	}
	board := a.admin.send("GET", "/api/dashboards/"+itemOf(t, report, "dashboards", "Shop today")["local_id"].(string), nil).want(http.StatusOK).decode()
	if board["folder_id"] != library.Personal || len(board["filters"].([]any)) != 3 {
		t.Errorf("the dashboard became %v", board)
	}
	editor := a.person("Editor", server.RoleEditor)
	if list := editor.send("GET", "/api/dashboards", nil).decode()["dashboards"].([]any); len(list) != 0 {
		t.Errorf("somebody else sees %v", list)
	}

	// Again, and nothing is there twice. The cards and filters are the same ones.
	first := a.counts()
	for _, action := range []map[string]string{actions(o.run(a.admin, nil), "questions"), actions(o.run(a.admin, nil), "dashboards")} {
		for name, got := range action {
			if got != "unchanged" {
				t.Errorf("%s: %s", name, got)
			}
		}
	}
	if again := a.counts(); again != first {
		t.Errorf("the second import made %s of %s", again, first)
	}

	events := a.admin.send("GET", "/api/audit-events?kind=library", nil).want(http.StatusOK).body
	if !strings.Contains(events, "library_imported") || !strings.Contains(events, `"questions_created"`) {
		t.Errorf("the activity log has %s", events)
	}
	for _, asked := range o.asked {
		if !strings.HasPrefix(asked, "GET ") && asked != "POST /api/dataset/native" {
			t.Errorf("it sent %s", asked)
		}
	}
}

func TestImportAgainAfterChanges(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	o := newOther(t, "redash-26")
	report := o.run(a.admin, nil)
	local := func(list, name string) string { return itemOf(t, report, list, name)["local_id"].(string) }
	total, pivot, search, draft := local("questions", "Total"), local("questions", "Pivot"), local("questions", "Customers with a name"), local("questions", "A draft")
	board := local("dashboards", "Shop today")
	parts := func() string {
		return scan[string](t, a.metadata, `SELECT string_agg(id::text, ' ' ORDER BY id) FROM (SELECT id FROM plotgres.cards WHERE dashboard_id = $1 UNION SELECT id FROM plotgres.dashboard_filters WHERE dashboard_id = $1) all_parts`, board)
	}
	partsBefore := parts()

	// It changed only there.
	o.replace("/api/queries/4", "40000 AS goal", "50000 AS goal")
	o.replace("/api/dashboards/1", `"Shop today"`, `"Shop now"`)
	// It changed here, and there too.
	edited := a.admin.send("GET", "/api/questions/"+pivot, nil).decode()
	a.admin.send("PUT", "/api/questions/"+pivot, object{"connection_id": edited["connection"].(object)["id"], "name": "My pivot", "description": "", "kind": "sql", "sql": "SELECT 1 AS mine",
		"parameters": []object{}, "visualization": object{"type": "table", "series": []object{}}, "version": edited["version"]}).want(http.StatusOK)
	o.replace("/api/queries/6", "SELECT c.country", "SELECT upper(c.country) AS country")
	// These are gone here.
	a.admin.send("DELETE", "/api/questions/"+search, nil).want(http.StatusNoContent)
	a.admin.destroy("question", draft)

	report = o.run(a.admin, nil)
	wantAction(t, report, "questions", "Total", "update")
	wantAction(t, report, "questions", "Pivot", "changed_here")
	wantAction(t, report, "questions", "Customers with a name", "archived_here")
	wantAction(t, report, "questions", "A draft", "deleted_here")
	wantAction(t, report, "dashboards", "Shop now", "update")
	if sql := a.admin.send("GET", "/api/questions/"+total, nil).decode()["sql"].(string); !strings.Contains(sql, "50000") {
		t.Errorf("the SQL is still %s", sql)
	}
	if name := a.admin.send("GET", "/api/questions/"+pivot, nil).decode()["name"]; name != "My pivot" {
		t.Errorf("a change here became %v", name)
	}
	if partsAfter := parts(); partsAfter != partsBefore {
		t.Errorf("public links and reports would lose their cards or filters:\n%s\n%s", partsBefore, partsAfter)
	}

	// Only when somebody asks for it.
	overwrite := []object{{"kind": "question", "id": itemOf(t, report, "questions", "Pivot")["id"]}, {"kind": "question", "id": itemOf(t, report, "questions", "A draft")["id"]}}
	report = o.run(a.admin, object{"overwrite": overwrite})
	wantAction(t, report, "questions", "Pivot", "update")
	wantAction(t, report, "questions", "A draft", "create")
	if name := a.admin.send("GET", "/api/questions/"+pivot, nil).decode()["name"]; name != "Pivot" {
		t.Errorf("it is still %v", name)
	}

	// With another address, it is another installation, unless somebody says that it is the same.
	moved := newOther(t, "redash-26")
	wantAction(t, moved.preview(a.admin, nil), "questions", "States", "create")
	source := a.admin.send("GET", "/api/imports/sources", nil).want(http.StatusOK).decode()["sources"].([]any)[0].(object)["id"]
	wantAction(t, moved.preview(a.admin, object{"same_as": source}), "questions", "States", "unchanged")
}

func TestAnImportDoesWhatWasShown(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	o := newOther(t, "redash-26")
	body := o.body(nil)
	body["plan"] = o.preview(a.admin, nil)["plan"]
	before := a.counts()
	refused := func(why string) {
		t.Helper()
		a.admin.send("POST", "/api/imports", body).wantError(http.StatusConflict, "import_changed")
		if after := a.counts(); after != before {
			t.Errorf("%s: %s became %s", why, before, after)
		}
	}
	o.replace("/api/queries/1", "ORDER BY 1", "ORDER BY 2")
	refused("the SQL changed there")
	o.replace("/api/queries/1", "ORDER BY 2", "ORDER BY 1")
	body["folder_id"] = library.Top
	refused("the person did not see that others get it")
	body["folder_id"] = library.Personal
	delete(body, "plan")
	refused("nobody looked")

	left := object{"leave_out": []object{{"kind": "question", "id": "1/1"}}}
	report := o.preview(a.admin, left)
	wantAction(t, report, "questions", "States", "left_out")
	if notes := fmt.Sprint(itemOf(t, report, "questions", "Revenue by day")["notes"]); !strings.Contains(notes, "list of values of State is left out") {
		t.Errorf("the notes are %s", notes)
	}

	// Another connection than the first time is a change too.
	delete(body, "plan")
	o.run(a.admin, nil)
	elsewhere := o.preview(a.admin, object{"connections": []object{{"id": "1", "action": "use", "connection_id": a.connection()}}})
	wantAction(t, elsewhere, "questions", "States", "update")
}

// TestImportShares is about who sees what was imported.
func TestImportShares(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	o := newOther(t, "metabase-66")
	editor := a.person("Editor", server.RoleEditor)
	id := o.run(a.admin, nil)["connections"].([]any)[0].(object)["connection_id"].(string)
	a.grant(id, editor, access.SQL)
	names := func() []string {
		found := []string{}
		for _, list := range []string{"questions", "dashboards"} {
			for _, one := range editor.send("GET", "/api/"+list, nil).decode()[list].([]any) {
				found = append(found, one.(object)["name"].(string))
			}
		}
		return found
	}
	if got := names(); len(got) != 0 {
		t.Errorf("before, somebody else sees %q", got)
	}

	// Once somebody has looked at it, it goes to the team, but not what was hidden there.
	report := o.run(a.admin, object{"folder_id": library.Top})
	got := names()
	for _, name := range []string{"Revenue by day", "Built without SQL", "At the top", "Shop today"} {
		if !slices.Contains(got, name) {
			t.Errorf("%s is not shared", name)
		}
	}
	for _, name := range []string{"For the board", "My own"} {
		if slices.Contains(got, name) || itemOf(t, report, "questions", name)["private"] != true {
			t.Errorf("%s became visible to others", name)
		}
	}
	if paths := a.admin.paths(); !slices.Contains(paths, "Team/Sales/Weekly") && !slices.Contains(paths, "Sales/Weekly") {
		t.Errorf("the folders are %q", paths)
	}

	// Without the connection, everything that is here stays, and so do the cards.
	cards := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.cards")
	left := o.run(a.admin, object{"folder_id": library.Top, "connections": []object{{"id": "1", "action": "left_out"}}})
	wantAction(t, left, "dashboards", "Shop today", "unchanged")
	if now := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.cards"); now != cards {
		t.Errorf("%d cards became %d", cards, now)
	}

	// What the person took back stays private.
	revenue := itemOf(t, report, "questions", "States")["local_id"].(string)
	a.admin.send("POST", "/api/library/move", object{"items": []object{{"kind": "question", "id": revenue}}, "folder_id": library.Personal}).want(http.StatusNoContent)
	report = o.run(a.admin, object{"folder_id": library.Top})
	if item := itemOf(t, report, "questions", "States"); item["moves"] != false || slices.Contains(names(), "States") {
		t.Errorf("it was shared again: %v", item)
	}
}

// TestImportedQuestionsRun runs everything on a database like the one there.
func TestImportedQuestionsRun(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"metabase-58", "metabase-66", "redash-10", "redash-26"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newAPI(t)
			a.execData(`CREATE TABLE customers (id int PRIMARY KEY, name text, country text, created_at timestamptz);
				CREATE TABLE orders (id int PRIMARY KEY, customer_id int, status text, total numeric, created_at timestamptz, shipped_on date);
				INSERT INTO customers VALUES (1, 'Customer 1', 'Italy', '2026-01-02');
				INSERT INTO orders VALUES (1, 1, 'paid', 60, now() - interval '1 day', current_date), (2, 1, 'open', 70, now() - interval '3 years', current_date);
				GRANT SELECT ON customers, orders TO ` + a.reader)
			connection := a.connection()
			report := newOther(t, name).run(a.admin, object{"connections": []object{{"id": "1", "action": "use", "connection_id": connection}}})
			ran := 0
			for _, one := range report["questions"].([]any) {
				if item := one.(object); item["local_id"] != nil {
					if got := a.admin.runAt("/api/questions/"+item["local_id"].(string)+"/run", object{}); got.failure() != nil {
						t.Errorf("%s: %v", item["name"], got.failure())
					}
					ran++
				}
			}
			if ran < 8 {
				t.Errorf("only %d questions ran", ran)
			}
			board := a.admin.send("GET", "/api/dashboards/"+report["dashboards"].([]any)[0].(object)["local_id"].(string), nil).decode()
			for _, one := range board["cards"].([]any) {
				card := one.(object)
				if card["kind"] != "question" {
					continue
				}
				path := fmt.Sprintf("/api/dashboards/%s/cards/%s/run", board["id"], card["id"])
				if got := a.admin.runAt(path, object{"version": board["version"], "filters": object{}}); got.failure() != nil {
					t.Errorf("the card %v: %v", card["question"].(object)["name"], got.failure())
				}
			}
		})
	}
}

// TestImportOpensOnlyWhatItMay is about the address and the key.
func TestImportOpensOnlyWhatItMay(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	o := newOther(t, "metabase-66")
	send := func(changes object) answer { return a.admin.send("POST", "/api/imports/preview", o.body(changes)) }
	refused := send(object{"key": "wrong"}).want(http.StatusBadGateway)
	if !strings.Contains(refused.body, "source_refused") || strings.Contains(refused.body, "zebra") {
		t.Errorf("it says %s", refused.body)
	}
	send(object{"address": "http://169.254.169.254"}).wantError(http.StatusBadGateway, "source_unreachable")
	send(object{"address": "file:///etc/passwd"}).wantError(http.StatusUnprocessableEntity, "invalid_address")
	send(object{"key": "two\nlines"}).wantError(http.StatusUnprocessableEntity, "invalid_key")
	send(object{"product": "excel"}).wantError(http.StatusUnprocessableEntity, "invalid_product")
	redirects := httptest.NewServer(http.RedirectHandler(o.URL, http.StatusFound))
	defer redirects.Close()
	asked := len(o.asked)
	send(object{"address": redirects.URL}).wantError(http.StatusBadGateway, "source_redirects")
	if len(o.asked) != asked {
		t.Error("the key went on to another address")
	}
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "<p>an internal zebra page</p>")
	}))
	defer page.Close()
	if got := send(object{"address": page.URL}).want(http.StatusBadGateway); strings.Contains(got.body, "zebra") {
		t.Errorf("it quotes an internal page: %s", got.body)
	}

	o.run(a.admin, nil)
	for _, table := range []string{"import_sources", "imported_items", "connections", "questions", "audit_events", "audit_event_changes"} {
		if rows := scan[string](t, a.metadata, "SELECT coalesce(string_agg(t::text, ' '), '') FROM plotgres."+table+" t"); strings.Contains(rows, importKey) {
			t.Errorf("the key is stored in %s", table)
		}
	}
	if logs := a.logs.String(); strings.Contains(logs, "zebra") {
		t.Error("the key or an answer is in the log")
	}

	b := newAPI(t, func(c *config.Config) { c.AllowedHosts = []string{"db.example.com"} })
	got := b.admin.send("POST", "/api/imports/preview", o.body(nil)).want(http.StatusBadGateway)
	if !strings.Contains(got.body, "PLOTGRES_ALLOWED_HOSTS") {
		t.Errorf("it does not say what helps: %s", got.body)
	}
}

// TestImportWithOneConnection would wait for ever if something in the transaction asked for another connection.
func TestImportWithOneConnection(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	held := make([]*pgxpool.Conn, a.pool.Config().MaxConns-1)
	for i := range held {
		var err error
		if held[i], err = a.pool.Acquire(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer held[i].Release()
	}
	report := newOther(t, "metabase-66").run(a.admin, object{"folder_id": ""})
	wantAction(t, report, "dashboards", "Shop today", "create")
}

// TestImportMeetsWhatIsPrivate has the cases in which a card would show something private to others. They must not stop the
// whole import.
func TestImportMeetsWhatIsPrivate(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	o := newOther(t, "redash-26")
	first := o.run(a.admin, object{"leave_out": []object{{"kind": "dashboard", "id": "1"}}})
	second := a.person("Second", server.RoleAdministrator)
	report := o.run(second, nil)
	wantAction(t, report, "dashboards", "Shop today", "create")
	if notes := fmt.Sprint(itemOf(t, report, "dashboards", "Shop today")["notes"]); !strings.Contains(notes, "private to someone else") {
		t.Errorf("the notes are %s", notes)
	}

	// Somebody shared it by hand, and took it back later.
	id := itemOf(t, first, "questions", "Pivot")["local_id"].(string)
	for _, folder := range []string{library.Top, library.Personal} {
		a.admin.send("POST", "/api/library/move", object{"items": []object{{"kind": "question", "id": id}}, "folder_id": folder}).want(http.StatusNoContent)
	}
	report = o.run(a.admin, object{"folder_id": library.Top})
	if itemOf(t, report, "questions", "Pivot")["moves"] != false || itemOf(t, report, "questions", "States")["moves"] != true {
		t.Error("the import did not see who shared what")
	}

	// The key of another installation, with the name of the first one.
	m := newOther(t, "metabase-66")
	m.run(a.admin, nil)
	n := newOther(t, "metabase-58")
	for _, one := range a.admin.send("GET", "/api/imports/sources", nil).decode()["sources"].([]any) {
		if source := one.(object); source["product"] == "metabase" {
			a.admin.send("POST", "/api/imports/preview", n.body(object{"same_as": source["id"]})).wantError(http.StatusConflict, "other_installation")
		}
	}
}

// A chart that takes the place of the table of a query stays the question that the table became.
func TestImportKeepsAQuestionThatGetsAChart(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	o := newOther(t, "redash-26")
	const name = "Customers with a name"
	first := itemOf(t, o.run(a.admin, nil), "questions", name)
	before := a.counts()
	o.edit("/api/queries/3", func(q object) {
		q["visualizations"] = append(q["visualizations"].([]any), object{"id": 900, "type": "CHART", "name": "Bars",
			"options": object{"globalSeriesType": "column", "columnMapping": object{"country": "x", "id": "y"}}})
	})
	report := o.run(a.admin, nil)
	second := itemOf(t, report, "questions", name)
	if second["action"] != "update" || second["local_id"] != first["local_id"] || a.counts() != before {
		t.Errorf("it became %v, and %s became %s", second, before, a.counts())
	}
	if kind := a.admin.send("GET", "/api/questions/"+first["local_id"].(string), nil).decode()["visualization"].(object)["type"]; kind != "bar" {
		t.Errorf("it is drawn as %v", kind)
	}
	wantAction(t, o.run(a.admin, nil), "questions", name, "unchanged")

	// Once it has been gone for a while, a new chart is another question.
	o.edit("/api/queries/3", func(q object) { q["is_archived"] = true })
	o.run(a.admin, nil)
	o.edit("/api/queries/3", func(q object) {
		q["is_archived"] = false
		q["visualizations"] = append(q["visualizations"].([]any)[:1], object{"id": 901, "type": "CHART", "name": "New",
			"options": object{"globalSeriesType": "line", "columnMapping": object{"country": "x", "id": "y"}}})
	})
	if third := itemOf(t, o.run(a.admin, nil), "questions", name); third["action"] != "create" || third["local_id"] == first["local_id"] {
		t.Errorf("it took the place of a chart that was gone for long: %v", third)
	}
}

func TestImportWithoutAFolderIsPrivate(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	o := newOther(t, "redash-26")
	body := o.body(nil)
	delete(body, "folder_id")
	body["plan"] = a.admin.send("POST", "/api/imports/preview", body).want(http.StatusOK).decode()["plan"]
	for _, item := range a.admin.send("POST", "/api/imports", body).want(http.StatusOK).decode()["dashboards"].([]any) {
		if item.(object)["private"] != true {
			t.Errorf("others see %v", item.(object)["name"])
		}
	}
}

// What was closed there after the import does not reach those who see it here.
func TestImportBringsNothingPrivateIntoWhatIsShared(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	o := newOther(t, "redash-26")
	team := object{"folder_id": library.Top}
	id := itemOf(t, o.run(a.admin, team), "questions", "Total")["local_id"].(string)
	sql := func() string { return a.admin.send("GET", "/api/questions/"+id, nil).decode()["sql"].(string) }
	o.edit("/api/queries/4", func(q object) { q["is_draft"], q["query"] = true, "SELECT 'secret' AS total" })
	o.edit("/api/dashboards/1", func(d object) { d["is_draft"], d["name"] = true, "Secret plans" })
	report := o.run(a.admin, team)
	wantAction(t, report, "questions", "Total", "closed_there")
	wantAction(t, report, "dashboards", "Secret plans", "closed_there")
	if strings.Contains(sql(), "secret") {
		t.Error("others see what is a draft there")
	}
	if itemOf(t, report, "questions", "Total")["publishes"] != true || itemOf(t, report, "questions", "Pivot")["publishes"] != false {
		t.Error("the report does not say what an update would show to others")
	}
	// The same if somebody changed it here too.
	a.exec("UPDATE plotgres.questions SET version = version + 1 WHERE id = $1", id)
	report = o.preview(a.admin, team)
	if total := itemOf(t, report, "questions", "Total"); total["action"] != "changed_here" || total["publishes"] != true {
		t.Errorf("after a change here, it says %v", total)
	}
	o.run(a.admin, object{"folder_id": library.Top, "overwrite": []object{{"kind": "question", "id": itemOf(t, report, "questions", "Total")["id"]}}})
	if !strings.Contains(sql(), "secret") {
		t.Error("the person chose to update it")
	}
}

func TestImportSharesNothingOfAnotherAdministrator(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	o := newOther(t, "redash-26")
	first := o.run(a.admin, nil)
	second := a.person("Second", server.RoleAdministrator)
	o.run(second, object{"folder_id": library.Top})
	for _, list := range []string{"questions", "dashboards"} {
		for name := range actions(first, list) {
			id := itemOf(t, first, list, name)["local_id"]
			if id == nil {
				continue
			}
			if got := a.admin.send("GET", "/api/"+list+"/"+id.(string), nil).decode(); got["folder_id"] != library.Personal {
				t.Errorf("%s of the first administrator was shared", name)
			}
		}
	}
	if itemOf(t, o.run(a.admin, object{"folder_id": library.Top}), "questions", "Total")["moves"] != true {
		t.Error("the first administrator cannot share it")
	}
}

func TestImportSaysWhatOthersDoNotGet(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	o := newOther(t, "redash-26")
	o.edit("/api/queries/1", func(q object) { q["is_draft"] = true })
	report := o.preview(a.admin, object{"folder_id": library.Top})
	if notes := fmt.Sprint(itemOf(t, report, "questions", "Revenue by day")["notes"]); !strings.Contains(notes, "Others do not get the list of values of State") {
		t.Errorf("the notes are %s", notes)
	}

	m := newOther(t, "metabase-66")
	m.edit("/api/session/properties", func(p object) { p["report-timezone"] = "Europe/Rome" })
	report = m.preview(a.admin, object{"connections": []object{{"id": "1", "action": "use", "connection_id": a.connection()}}})
	if notes := fmt.Sprint(report["connections"]); !strings.Contains(notes, "Europe/Rome") || !strings.Contains(notes, "Weeks begin on sunday") {
		t.Errorf("the connection says %s", notes)
	}
}

// TestImportBringsLooks is about what is stored in tables of its own: tabs, texts, goals, axes, columns and maps.
func TestImportBringsLooks(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	o := newOther(t, "metabase-66")
	looks := map[string]object{
		"Orders by country": {"display": "combo", "visualization_settings": object{"graph.dimensions": []string{"country"}, "graph.metrics": []string{"orders", "rate"},
			"series_settings": object{"orders": object{"display": "bar"}, "rate": object{"display": "line", "axis": "right"}}, "graph.show_goal": true, "graph.goal_value": 5}},
		"States": {"visualization_settings": object{"table.columns": []object{{"name": "status", "enabled": true}, {"name": "id", "enabled": false}},
			"column_settings":         object{`["name","status"]`: object{"column_title": "State", "view_as": "link", "link_url": "https://example.org/{{id}}"}},
			"table.column_formatting": []object{{"columns": []string{"status"}, "type": "single", "operator": "=", "value": "open", "color": "#EF8C8C"}}}},
		"Steps": {"display": "map", "visualization_settings": object{"map.type": "pin", "map.latitude_column": "lat", "map.longitude_column": "lng"}},
	}
	var cards []map[string]json.RawMessage // The queries stay as they were written, because their answers are found by that.
	if err := json.Unmarshal(o.answers["/api/card"], &cards); err != nil {
		t.Fatal(err)
	}
	for _, card := range cards {
		var name string
		if err := json.Unmarshal(card["name"], &name); err != nil {
			t.Fatal(err)
		}
		for field, value := range looks[name] {
			card[field], _ = json.Marshal(value)
		}
	}
	o.answers["/api/card"], _ = json.Marshal(cards)
	report := o.run(a.admin, nil)
	look := func(name string) object {
		t.Helper()
		id := itemOf(t, report, "questions", name)["local_id"].(string)
		return a.admin.send("GET", "/api/questions/"+id, nil).want(http.StatusOK).decode()["visualization"].(object)
	}
	both := look("Orders by country")
	if line := both["series"].([]any)[1].(object); both["type"] != "bar" || line["as_line"] != true || line["right_axis"] != true || both["goals"].([]any)[0].(object)["value"] != 5.0 {
		t.Errorf("the chart is %v", both)
	}
	table := look("States")["columns"].([]any)
	if first := table[0].(object); first["label"] != "State" || first["link"].(object)["url"] != "https://example.org/{{id}}" || first["colors"].([]any)[0].(object)["color"] != "red" || table[1].(object)["hidden"] != true {
		t.Errorf("the columns are %v", table)
	}
	if places := look("Steps"); places["type"] != "map" || places["latitude_column"] != "lat" {
		t.Errorf("the map is %v", places)
	}

	path := "/api/dashboards/" + itemOf(t, report, "dashboards", "Shop today")["local_id"].(string)
	tabs := func() (names []string, ids map[string]string, on map[string]int) {
		board := a.admin.send("GET", path, nil).want(http.StatusOK).decode()
		ids, on = map[string]string{}, map[string]int{}
		for _, one := range board["tabs"].([]any) {
			tab := one.(object)
			names, ids[tab["id"].(string)] = append(names, tab["name"].(string)), tab["name"].(string)
		}
		for _, one := range board["cards"].([]any) {
			card := one.(object)
			if id, ok := card["tab_id"].(string); ok {
				on[ids[id]]++
			}
			if card["kind"] == "text" && card["format"] != "markdown" {
				t.Errorf("the text is %v", card)
			}
		}
		return names, ids, on
	}
	names, before, on := tabs()
	if !slices.Equal(names, []string{"Money", "More"}) || on["Money"] != 3 || on["More"] != 4 {
		t.Errorf("the tabs are %q with %v", names, on)
	}

	// What an import writes is compared in full, so it is the same afterwards.
	again := o.run(a.admin, nil)
	for _, list := range []string{"questions", "dashboards"} {
		for name, action := range actions(again, list) {
			if action != "unchanged" {
				t.Errorf("%s: %s", name, action)
			}
		}
	}

	// A tab is a change too. The other one stays the same, because addresses have it.
	o.edit("/api/dashboard/1", func(d object) { d["tabs"].([]any)[1].(object)["name"] = "Later" })
	wantAction(t, o.run(a.admin, nil), "dashboards", "Shop today", "update")
	names, after, on := tabs()
	if !slices.Equal(names, []string{"Money", "Later"}) || on["Later"] != 4 {
		t.Errorf("the tabs are %q with %v", names, on)
	}
	for id, name := range before {
		if name == "Money" && after[id] != "Money" {
			t.Errorf("the tab got a new identifier: %v became %v", before, after)
		}
	}
	o.edit("/api/dashboard/1", func(d object) {
		d["tabs"] = []object{}
		for i, one := range d["dashcards"].([]any) {
			card := one.(object)
			card["dashboard_tab_id"], card["row"] = nil, i*10
		}
	})
	wantAction(t, o.run(a.admin, nil), "dashboards", "Shop today", "update")
	if names, _, on = tabs(); len(names) != 0 || len(on) != 0 {
		t.Errorf("the tabs are still %q with %v", names, on)
	}
}

// The same address behind an SSH server is another database.
func TestImportKnowsTunnels(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	o := newOther(t, "metabase-66")
	id := a.connection()
	var details object
	o.edit("/api/database", func(answer object) { details = answer["data"].([]any)[0].(object)["details"].(object) })
	a.exec("UPDATE plotgres.connections SET host = $2, port = $3, database = $4, username = $5 WHERE id = $1", id, details["host"], int(details["port"].(float64)), details["dbname"], details["user"])
	chosen := func() any {
		connection := o.preview(a.admin, nil)["connections"].([]any)[0].(object)
		if connection["action"] == "use" {
			return connection["connection_id"]
		}
		return connection["action"]
	}
	if got := chosen(); got != id {
		t.Errorf("without a tunnel, it is %v", got)
	}
	a.exec(`UPDATE plotgres.connections SET ssh_host = 'Bastion.example.org', ssh_port = 2222, ssh_username = 'tunnel', ssh_host_key = 'ssh-ed25519 AAAA',
		ssh_key_ciphertext = '\x00', ssh_key_key_id = 'none' WHERE id = $1`, id)
	if got := chosen(); got != "create" {
		t.Errorf("the one behind a tunnel is taken for another one: %v", got)
	}
	o.edit("/api/database", func(answer object) {
		there := answer["data"].([]any)[0].(object)["details"].(object)
		there["tunnel-enabled"], there["tunnel-host"], there["tunnel-port"] = true, "bastion.example.org", 2222
	})
	if got := chosen(); got != id {
		t.Errorf("with the same tunnel, it is %v", got)
	}
}

// A card that a restored version brings back is the one of the import again, so that links to it go on.
func TestImportKnowsRestoredCards(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	o := newOther(t, "redash-26")
	report := o.run(a.admin, nil)
	path := "/api/dashboards/" + itemOf(t, report, "dashboards", "Shop today")["local_id"].(string)
	known := func() string {
		return scan[string](t, a.metadata, "SELECT string_agg(external_id || ' ' || card_id, ', ' ORDER BY external_id) FROM plotgres.imported_items WHERE kind = 'card'")
	}
	before := known()
	board := a.admin.send("GET", path, nil).want(http.StatusOK).decode()
	first := board["cards"].([]any)[0].(object)
	a.admin.send("PUT", path, object{"name": board["name"], "description": board["description"], "refresh_seconds": nil, "version": board["version"],
		"cards": []object{{"id": first["id"], "x": 0, "y": 0, "width": 6, "height": 3}}}).want(http.StatusOK)
	if strings.Count(known(), ",") != 0 {
		t.Fatalf("the import still knows %s", known())
	}
	now := a.admin.send("GET", path, nil).decode()["version"]
	a.admin.send("POST", fmt.Sprintf("%s/versions/%v/restore", path, board["version"]), object{"version": now}).want(http.StatusOK)
	if known() != before {
		t.Errorf("the import knew\n%s\nand knows\n%s", before, known())
	}
	o.replace("/api/dashboards/1", `"Shop today"`, `"Shop now"`)
	report = o.run(a.admin, object{"overwrite": []object{{"kind": "dashboard", "id": "1"}}})
	wantAction(t, report, "dashboards", "Shop now", "update")
	if known() != before {
		t.Errorf("the import made new cards:\n%s\n%s", before, known())
	}
}

// outsideShop has a dashboard from Metabase in a folder of the team, with everything that people without an account can have
// of it.
type outsideShop struct {
	*api
	*other
	team object
	path string // of the dashboard
}

func newOutsideShop(t *testing.T, first ...func(d object)) *outsideShop {
	t.Helper()
	a := newAPI(t, publicLinksOn, embeddingOn)
	s := &outsideShop{api: a, other: newOther(t, "metabase-66"), team: object{"folder_id": library.Top, "connections": []object{{"id": "1", "action": "use", "connection_id": a.connection()}}}}
	for _, change := range first {
		s.change(change)
	}
	s.path = "/api/dashboards/" + itemOf(t, s.run(a.admin, s.team), "dashboards", "Shop today")["local_id"].(string)
	return s
}

func (s *outsideShop) board() object {
	s.api.t.Helper()
	return s.admin.send("GET", s.path, nil).want(http.StatusOK).decode()
}

func (s *outsideShop) filter(name string) string {
	s.api.t.Helper()
	for _, f := range s.board()["filters"].([]any) {
		if f.(object)["name"] == name {
			return f.(object)["id"].(string)
		}
	}
	return ""
}

// change is what somebody does to the dashboard in Metabase.
func (s *outsideShop) change(change func(d object)) { s.edit("/api/dashboard/1", change) }

func (s *outsideShop) rename(at int, name, slug string) {
	s.change(func(d object) {
		p := d["parameters"].([]any)[at].(object)
		p["name"], p["slug"] = name, slug
	})
}

// says looks at an import, does it, and returns what both say about an item.
func (s *outsideShop) says(list, name string) (ends, outside string) {
	s.api.t.Helper()
	before := s.counts() + scan[string](s.api.t, s.metadata, "SELECT concat_ws(' ', (SELECT sum(version) FROM plotgres.dashboards), (SELECT sum(version) FROM plotgres.questions), (SELECT count(*) FROM plotgres.dashboard_versions), (SELECT count(*) FROM plotgres.audit_events))")
	seen := s.preview(s.admin, s.team)
	if after := s.counts() + scan[string](s.api.t, s.metadata, "SELECT concat_ws(' ', (SELECT sum(version) FROM plotgres.dashboards), (SELECT sum(version) FROM plotgres.questions), (SELECT count(*) FROM plotgres.dashboard_versions), (SELECT count(*) FROM plotgres.audit_events))"); after != before {
		s.api.t.Errorf("the dry run changed %s to %s", before, after)
	}
	body := s.body(s.team)
	body["plan"] = seen["plan"]
	did := s.admin.send("POST", "/api/imports", body).want(http.StatusOK).decode()
	item := itemOf(s.api.t, seen, list, name)
	if item["action"] != "update" {
		s.api.t.Errorf("%s: %v", name, item["action"])
	}
	ends, outside = said(item, "ends"), said(item, "outside")
	if done := itemOf(s.api.t, did, list, name); said(done, "ends") != ends || said(done, "outside") != outside {
		s.api.t.Errorf("the dry run said %q and %q, and the import %v", ends, outside, done)
	}
	return ends, outside
}

const (
	importedPublic   = "This dashboard has a public link. Everybody who has it sees the new version, except what may not be shown to visitors."
	importedEmbedded = "Another site shows this dashboard. Its visitors see the new version, without the cards on which a signed filter does not act."
)

// An embed goes on while a filter only has another name, and the dry run says when it does not.
func TestImportAndEmbeds(t *testing.T) {
	t.Parallel()
	s, visitor := newEmbeddedShop(t)
	country := s.filter("country")
	s.rename(1, "Nation", "nation")
	if ends, outside := s.says("dashboards", "Shop today"); ends != "" || outside != importedEmbedded {
		t.Errorf("it ends %q, and others see %q", ends, outside)
	}
	if s.filter("nation") != country {
		t.Errorf("the filters are others now: %v", s.board()["filters"])
	}
	visitor.open().want(http.StatusOK)

	s.change(func(d object) {
		d["parameters"] = append(d["parameters"].([]any)[:1:1], d["parameters"].([]any)[2:]...)
	})
	const want = "The filter Nation is removed, because the new version does not have it.\n" +
		"Another site shows this dashboard. Its visitors see nothing after this, because a signed filter is removed. That stays so until someone chooses the filters there again, even if the filter comes back."
	if ends, outside := s.says("dashboards", "Shop today"); ends != want || outside != "" {
		t.Errorf("it ends %q, and others see %q", ends, outside)
	}
	if visitor.open().status == http.StatusOK {
		t.Error("the other site still shows the dashboard")
	}
}

// embeddedShop shows only the cards on which the filter for the country acts, because the others would show the rows of
// everybody.
func newEmbeddedShop(t *testing.T) (s *outsideShop, visitor *embedded) {
	t.Helper()
	s = newOutsideShop(t, func(d object) {
		d["dashcards"] = slices.DeleteFunc(d["dashcards"].([]any), func(c any) bool {
			id := c.(object)["id"].(float64)
			return id != 1 && id != 4
		})
	})
	embed := s.admin.send("PUT", s.path+"/embed", object{"signed": []string{s.filter("country")}, "open": []string{}}).want(http.StatusOK).decode()["embed"].(object)["id"].(string)
	visitor = s.site("Portal").visitor(embed, object{"country": "Italy"})
	if cards := cardsOf(visitor.open().want(http.StatusOK).decode()); len(cards) == 0 {
		t.Fatal("the other site shows nothing")
	}
	return s, visitor
}

// A signed filter keeps customers apart, so it goes on only if it acts on the same for certain, however it was recognised.
func TestImportEndsDoubtfulSignatures(t *testing.T) {
	t.Parallel()
	const why = "because the signed filter Country may act on something else now. That stays so until someone chooses the filters there again."
	const board, question = "Another site shows this dashboard. Its visitors see nothing after this, " + why, "Another site shows the dashboard Shop today. Its visitors see nothing after this, " + why
	card := func(d object) object { return d["dashcards"].([]any)[1].(object) }
	column := func(s *outsideShop) { s.replace("/api/card", `"alias": "c.country"`, `"alias": "o.status"`) }
	again := func(d object) { // The same filter, but Metabase made it anew.
		d["parameters"].([]any)[1].(object)["id"] = "new"
		card(d)["parameter_mappings"].([]any)[0].(object)["parameter_id"] = "new"
	}
	for name, c := range map[string]struct {
		change        func(s *outsideShop)
		ofQuestion    bool
		ends, outside string
	}{
		"another name":                  {func(s *outsideShop) { s.rename(1, "Nation", "nation") }, false, "", importedEmbedded},
		"another identifier":            {func(s *outsideShop) { s.change(again); s.change(func(d object) { d["description"] = "x" }) }, false, "", importedEmbedded},
		"another column":                {column, true, question, ""},
		"another identifier and column": {func(s *outsideShop) { column(s); s.change(again); s.change(func(d object) { d["description"] = "x" }) }, false, board, ""},
		"a comment in the SQL": {func(s *outsideShop) {
			s.replace("/api/card", "SELECT c.country, o.status", "SELECT  c.country, /* its state */ o.status")
		}, true, "", "Another site shows the dashboard Shop today. Its visitors see the new version, without the cards on which a signed filter does not act."},
		"the card was made anew": {func(s *outsideShop) { s.change(func(d object) { card(d)["id"] = 99 }) }, false, "This card is removed: Orders by country.\n" + board, ""},
		"another card with the same filter": {func(s *outsideShop) {
			s.change(func(d object) {
				second := with(card(d), "id", 98, "row", 40)
				d["dashcards"] = append(d["dashcards"].([]any), second)
			})
		}, false, "", importedEmbedded + "\nThe signed filter Country acts on 1 new card. Look at what it narrows there, because visitors of the other site see that card."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, visitor := newEmbeddedShop(t)
			c.change(s)
			list, item := "dashboards", "Shop today"
			if c.ofQuestion {
				list, item = "questions", "Orders by country"
			}
			ends, outside := s.says(list, item)
			if ends != c.ends || outside != c.outside && (!c.ofQuestion || !strings.Contains(outside, c.outside)) {
				t.Errorf("it ends %q, and others see %q", ends, outside)
			}
			if shows := visitor.open().status == http.StatusOK; shows != (c.ends == "") {
				t.Errorf("the other site shows it: %t", shows)
			}
		})
	}
}

// What the import itself makes is no reason to look again, and neither is it something that the update can stop.
func TestImportCountsWhatWasThere(t *testing.T) {
	t.Parallel()
	s := newOutsideShop(t)
	s.replace("/api/card", "SELECT DISTINCT status FROM orders", "SELECT DISTINCT upper(status) AS status FROM orders")
	s.edit("/api/dashboard/1", func(d object) {
		second := with(d, "id", 9, "name", "Shop tomorrow")
		cards := []any{}
		for i, c := range d["dashcards"].([]any) {
			cards = append(cards, with(c.(object), "id", 900+i))
		}
		second["dashcards"] = cards
		s.answers["/api/dashboard/9"], _ = json.Marshal(second)
	})
	var list []object
	if err := json.Unmarshal(s.answers["/api/dashboard"], &list); err != nil {
		t.Fatal(err)
	}
	s.answers["/api/dashboard"], _ = json.Marshal(append(list, object{"id": 9, "archived": false}))
	if _, outside := s.says("questions", "States"); outside != "1 list of values comes from the result of this question, and stops if the new version does not have the same columns." {
		t.Errorf("others see %q", outside)
	}
}

// An import can also bring what a schedule cannot run.
func TestImportSaysThatAScheduleStops(t *testing.T) {
	t.Parallel()
	s := newOutsideShop(t)
	id := itemOf(t, s.preview(s.admin, s.team), "questions", "Orders by country")["local_id"].(string)
	s.admin.schedule(id, daily)
	s.replace("/api/card", `"default": "10",`, "")
	const want = "The schedule of this question stops, because the new version has a required parameter without a default value."
	if ends, _ := s.says("questions", "Orders by country"); ends != want {
		t.Errorf("it ends %q", ends)
	}
}

// Nobody makes a public link while an import looks who sees a dashboard.
func TestImportLocksWhatItWatches(t *testing.T) {
	t.Parallel()
	s := newOutsideShop(t)
	s.change(func(d object) { d["description"] = "In the evening" })
	s.replace("/api/card", "sum(total) AS total", "max(total) AS total")
	body := s.body(s.team)
	body["plan"] = s.preview(s.admin, s.team)["plan"]
	imported, release := s.importUntil("Total", body)
	shared := make(chan answer, 1)
	go func() { shared <- s.admin.send("POST", s.path+"/share-links", object{}) }()
	for !s.isWaiting("dashboards WHERE id = $1 FOR NO KEY UPDATE") {
		select {
		case <-shared:
			t.Fatal("there is a public link of which the import does not know")
		case <-time.After(10 * time.Millisecond):
		}
	}
	release()
	(<-imported).want(http.StatusOK)
	(<-shared).want(http.StatusCreated)
}

// A dashboard that takes a list from a question only since the import looked is not watched, so the import cannot say what
// becomes of its signed filter.
func TestImportSeesNewLists(t *testing.T) {
	t.Parallel()
	s := newOutsideShop(t)
	own := s.question(s.connection(), "SELECT 1 AS a WHERE 'x' = {{customer}}", "parameters", textParameters("customer"))
	board := s.admin.send("POST", "/api/dashboards", object{"name": "Portal", "filters": []object{{"name": "customer", "label": "Customer", "type": "text"}},
		"cards": []object{with(cardFor(own), "mappings", []object{{"parameter": "customer", "filter": "customer"}})}}).want(http.StatusCreated).decode()
	path := "/api/dashboards/" + board["id"].(string)
	customer := board["filters"].([]any)[0].(object)
	s.admin.send("PUT", path+"/embed", object{"signed": []any{customer["id"]}, "open": []string{}}).want(http.StatusOK)

	list := itemOf(t, s.preview(s.admin, s.team), "questions", "Orders by country")["local_id"]
	s.replace("/api/card", "sum(total) AS revenue", "max(total) AS revenue")
	s.replace("/api/card", "count(*) AS orders", "count(*) + 0 AS orders")
	body := s.body(s.team)
	body["plan"] = s.preview(s.admin, s.team)["plan"]
	imported, release := s.importUntil("Revenue by day", body)
	card := cardsOf(board)[0]
	s.admin.send("PUT", path, object{"name": "Portal", "description": "", "version": board["version"], "known_filters": []any{customer["id"]},
		"filters": []object{{"id": customer["id"], "name": "customer", "label": "Customer", "type": "text"}, {"name": "state", "label": "State", "type": "text",
			"choices": object{"from": "question", "question_id": list, "value_column": "status", "depends_on": []object{{"on": "customer", "target": "country"}}}}},
		"cards": []object{{"id": card["id"], "x": 0, "y": 0, "width": 6, "height": 4, "mappings": card["mappings"]}}}).want(http.StatusOK)
	release()
	(<-imported).wantError(http.StatusConflict, "version_conflict")
}

// importUntil starts an import that stops at a question, after it looked at who sees what. release lets it go on.
func (s *outsideShop) importUntil(question string, body object) (imported chan answer, release func()) {
	t := s.api.t
	t.Helper()
	held, err := s.pool.Begin(t.Context()) // Not the connection of the test, which would see the activity of its beginning.
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = held.Rollback(context.WithoutCancel(t.Context())) })
	if _, err := held.Exec(t.Context(), "SELECT FROM plotgres.questions WHERE name = $1 FOR UPDATE", question); err != nil {
		t.Fatal(err)
	}
	imported = make(chan answer, 1)
	go func() { imported <- s.admin.send("POST", "/api/imports", body) }()
	for !s.isWaiting("questions WHERE id = $1 FOR UPDATE") {
		select {
		case done := <-imported:
			t.Fatalf("the import did not wait: %s", done.body)
		case <-time.After(10 * time.Millisecond):
		}
	}
	return imported, func() {
		if err := held.Rollback(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}

// isWaiting reports whether a statement waits for a lock. It is named without the schema, which can have another name.
func (s *outsideShop) isWaiting(statement string) bool {
	return scan[bool](s.api.t, s.metadata, "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE '%' || $1 || '%')", statement)
}

// An embed that does not work now can work again later.
func TestImportSpeaksOfNewCardsWhileAnEmbedStandsStill(t *testing.T) {
	t.Parallel()
	s, _ := newEmbeddedShop(t)
	gone := s.person("Gone", server.RoleEditor)
	s.exec("UPDATE plotgres.embeds SET created_by = $1", gone.id)
	s.admin.send("PATCH", "/api/users/"+gone.id, object{"active": false}).want(http.StatusOK)
	s.change(func(d object) {
		cards := d["dashcards"].([]any)
		d["dashcards"] = append(cards, with(cards[1].(object), "id", 98, "row", 40))
	})
	const want = "Another site is set up to show this dashboard, and shows nothing at the moment. The signed filter Country acts on 1 new card. " +
		"Look at what it narrows there, because visitors of the other site see that card once it works again."
	if ends, outside := s.says("dashboards", "Shop today"); ends != "" || outside != want {
		t.Errorf("it ends %q, and others see %q", ends, outside)
	}
}

// A dashboard can show a question, and another one that reads it. It is named once.
func TestImportNamesEachDashboardOnce(t *testing.T) {
	t.Parallel()
	s, _ := newEmbeddedShop(t)
	reader := s.question(s.connection(), "SELECT 1 AS a")
	board, cards := s.board(), []object{}
	for _, c := range cardsOf(board) {
		cards = append(cards, object{"id": c["id"], "x": c["x"], "y": c["y"], "width": c["width"], "height": c["height"]})
	}
	s.admin.send("PUT", s.path, object{"name": board["name"], "description": "", "version": board["version"], "cards": append(cards, with(cardFor(reader), "y", 50))}).want(http.StatusOK)
	// Nobody can make this now, because the one that is read is in SQL.
	s.exec("UPDATE plotgres.questions SET kind = 'builder', sql = NULL WHERE id = $1", reader)
	s.exec("INSERT INTO plotgres.builder_sources (question_id, alias, source_question_id) SELECT $1, 'orders', id FROM plotgres.questions WHERE name = 'Orders by country'", reader)
	s.replace("/api/card", `"alias": "c.country"`, `"alias": "o.status"`)
	if ends, _ := s.says("questions", "Orders by country"); strings.Count(ends, "Another site shows the dashboard Shop today.") != 1 {
		t.Errorf("it ends %q", ends)
	}
}

// A filter that a restored version brings back is the one of the import again, also if it has another name there then.
func TestImportKnowsRestoredFilters(t *testing.T) {
	t.Parallel()
	s := newOutsideShop(t)
	when, board := s.filter("when"), s.board()
	cards := []object{}
	for _, c := range cardsOf(board) {
		next := object{"id": c["id"], "x": c["x"], "y": c["y"], "width": c["width"], "height": c["height"]}
		if c["kind"] == "question" {
			next["mappings"] = []object{}
		}
		cards = append(cards, next)
	}
	known := []any{}
	for _, f := range board["filters"].([]any) {
		known = append(known, f.(object)["id"])
	}
	s.admin.send("PUT", s.path, object{"name": board["name"], "description": "", "version": board["version"], "filters": []object{}, "known_filters": known, "cards": cards}).want(http.StatusOK)
	s.admin.send("POST", fmt.Sprintf("%s/versions/%v/restore", s.path, board["version"]), object{"version": s.board()["version"]}).want(http.StatusOK)
	if s.filter("when") != when {
		t.Fatal("the version did not bring back the filter")
	}
	if n := scan[int](t, s.metadata, "SELECT count(*) FROM plotgres.imported_items WHERE kind = 'filter' AND filter_id = $1", when); n != 1 {
		t.Errorf("the import knows it %d times", n)
	}
}

// A filter keeps its identity by what Metabase calls it, also if questions without SQL have a parameter with its name, and if
// another one takes the old name.
func TestImportKeepsRenamedFilters(t *testing.T) {
	t.Parallel()
	s := newOutsideShop(t)
	when, country, state := s.filter("when"), s.filter("country"), s.filter("state")
	s.rename(0, "Period", "period")
	s.rename(1, "Nation", "nation")
	s.rename(2, "Country", "country")
	if ends, _ := s.says("dashboards", "Shop today"); ends != "" {
		t.Errorf("it ends %q", ends)
	}
	if s.filter("period") != when || s.filter("nation") != country || s.filter("country") != state {
		t.Errorf("the filters are others now: %v", s.board()["filters"])
	}

	// Only on a question without SQL. The parameter of that gets the new name too, so nothing but the identifier says it.
	s = newOutsideShop(t, func(d object) {
		d["dashcards"] = slices.DeleteFunc(d["dashcards"].([]any), func(c any) bool { return c.(object)["id"].(float64) == 2 })
	})
	when = s.filter("when")
	s.rename(0, "Period", "period")
	if ends, _ := s.says("dashboards", "Shop today"); ends != "" || s.filter("period") != when {
		t.Errorf("it ends %q, and the filters are %v", ends, s.board()["filters"])
	}
}

func TestImportAndPublicLinks(t *testing.T) {
	t.Parallel()
	s := newOutsideShop(t)
	id := strings.TrimPrefix(s.path, "/api/dashboards/")
	s.change(func(d object) { d["description"] = "In the evening" })
	if ends, outside := s.says("dashboards", "Shop today"); ends != "" || outside != "" {
		t.Errorf("nobody else sees it, and it says %q and %q", ends, outside)
	}

	// Whoever looked before there was a link has to look again.
	s.change(func(d object) { d["description"] = "In the morning" })
	body := s.body(s.team)
	body["plan"] = s.preview(s.admin, s.team)["plan"]
	s.admin.share(id, object{})
	s.admin.send("POST", "/api/imports", body).wantError(http.StatusConflict, "import_changed")
	if ends, outside := s.says("dashboards", "Shop today"); ends != "" || outside != importedPublic {
		t.Errorf("it ends %q, and others see %q", ends, outside)
	}

	// A question that changes is seen there too.
	s.replace("/api/card", "sum(total) AS total", "max(total) AS total")
	if ends, outside := s.says("questions", "Total"); ends != "" || outside != "The dashboard Shop today has a public link. Everybody who has it sees the new version, except what may not be shown to visitors." {
		t.Errorf("it ends %q, and others see %q", ends, outside)
	}

	// Somebody removes a card there and adds it again.
	var total string
	for _, card := range cardsOf(s.board()) {
		if q, ok := card["question"].(object); ok && q["name"] == "Total" {
			total = card["id"].(string)
		}
	}
	visitor, _ := s.admin.share(id, object{"card_id": total})
	visitor.open().want(http.StatusOK)
	s.change(func(d object) { d["dashcards"].([]any)[2].(object)["id"] = 77 })
	const want = "The public link to the card Total ends, because the new version does not have that card. Its address does not work again, even if the card comes back.\nThis card is removed: Total."
	if ends, outside := s.says("dashboards", "Shop today"); ends != want || outside != importedPublic {
		t.Errorf("it ends %q, and others see %q", ends, outside)
	}
	visitor.open().gone("a link to a card that was replaced")
}
