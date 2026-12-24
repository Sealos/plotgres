//go:build integration

package main

import (
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testdb"
)

// pages returns the identifiers of everything that the pages for a query have, in their order.
func (p *person) pages(query string, limit int) []string {
	p.a.t.Helper()
	ids, after := []string{}, ""
	for range 1000 {
		page := p.send("GET", fmt.Sprintf("/api/library/items?limit=%d&after=%s&%s", limit, after, query), nil).want(http.StatusOK).decode()
		for _, item := range page["items"].([]any) {
			ids = append(ids, item.(object)["id"].(string))
		}
		next, more := page["next_after"].(string)
		if !more {
			return ids
		}
		if len(page["items"].([]any)) != limit {
			p.a.t.Errorf("a page before the last one has %d items", len(page["items"].([]any)))
		}
		after = next
	}
	p.a.t.Fatal("the pages do not end")
	return nil
}

// bars is a chart that suits any question.
var bars = object{"type": "bar", "x_column": "a", "series": []object{{"column": "b", "label": "", "color": 1}}}

// fill makes many questions and dashboards at once.
func (a *api) fill(connection, owner string, questions, dashboards int) {
	a.exec(`INSERT INTO plotgres.questions (connection_id, name, kind, sql, created_by, owner_id, folder_id)
		SELECT $1, (ARRAY['Revenue', 'revenue', 'Übersicht_', 'orders "a" 100%', 'z'])[1 + n % 5] || n / 10, 'sql', 'SELECT 1', $2, $2, $3 FROM generate_series(1, $4::integer) n`, connection, owner, library.Top, questions)
	a.exec(`INSERT INTO plotgres.visualizations (question_id, type, stacked, show_legend, show_labels)
		SELECT id, 'table', false, true, false FROM plotgres.questions q WHERE NOT EXISTS (SELECT FROM plotgres.visualizations v WHERE v.question_id = q.id)`)
	a.exec(`INSERT INTO plotgres.dashboards (name, created_by, owner_id, folder_id) SELECT 'Revenue' || n / 3, $1, $1, $2 FROM generate_series(1, $3::integer) n`, owner, library.Top, dashboards)
}

func TestPagesOfTheLibrary(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.admin.send("POST", "/api/connections", with(a.settings, "name", "Warehouse")).want(http.StatusCreated).id()
	other := a.connection()
	reader, author := a.sql(connection, "Reader"), a.sql(connection, "Zora")
	sales := a.admin.folder("Sales", nil)
	italy := a.admin.folder("Italy", sales)
	finance := a.admin.folder("Finance", nil)
	a.fill(connection, a.admin.id, 230, 30)

	inItaly := author.send("POST", "/api/questions", questionOn(connection, "SELECT pallet_count", "name", "Olive oil", "description", "By the bottle", "folder_id", italy, "tags", []string{"food", "weekly"},
		"visualization", bars)).want(http.StatusCreated).id()
	board := author.send("POST", "/api/dashboards", object{"name": "Olives", "description": "", "folder_id": sales, "tags": []string{"food"}, "cards": []any{}}).want(http.StatusCreated).id()
	own := reader.send("POST", "/api/questions", questionOn(connection, "SELECT 2", "name", "Olive tree", "folder_id", library.Personal)).want(http.StatusCreated).id()
	private := author.send("POST", "/api/questions", questionOn(connection, "SELECT 2", "name", "Olive stones", "folder_id", library.Personal, "tags", []string{"secret"})).want(http.StatusCreated).id()
	hidden := a.question(other, "SELECT 1", "name", "Olive jar", "tags", []string{"hidden"})
	inFinance := a.question(connection, "SELECT 1", "name", "Zucchini", "folder_id", finance)
	reader.send("POST", "/api/library/favourite", with(ref("question", inItaly), "favourite", true)).want(http.StatusNoContent)
	author.send("POST", "/api/library/favourite", with(ref("dashboard", board), "favourite", true)).want(http.StatusNoContent)

	first := reader.send("GET", "/api/questions", nil).want(http.StatusOK).decode()
	if got := len(first["questions"].([]any)); got != library.FirstPage || first["more"] != true || first["total"] != 233.0 {
		t.Errorf("the list has %d questions, more %v, total %v", got, first["more"], first["total"])
	}
	if all := reader.send("GET", "/api/dashboards", nil).want(http.StatusOK).decode(); len(all["dashboards"].([]any)) != 31 || all["more"] != false || all["total"] != 31.0 {
		t.Errorf("the list has %d dashboards, more %v, total %v", len(all["dashboards"].([]any)), all["more"], all["total"])
	}

	// However large the pages are, everything is there once and in the same order.
	for _, query := range []string{"", "order=folder", "kind=question", "kind=dashboard&order=folder"} {
		whole := reader.pages(query, 200)
		if small := reader.pages(query, 7); !slices.Equal(small, whole) {
			t.Errorf("%q: small pages differ from large ones", query)
		}
		sorted := slices.Clone(whole)
		sort.Strings(sorted)
		if want := map[string]int{"": 264, "order=folder": 264, "kind=question": 233, "kind=dashboard&order=folder": 31}[query]; len(slices.Compact(sorted)) != want || len(whole) != want {
			t.Errorf("%q has %d items, and %d different ones, instead of %d", query, len(whole), len(sorted), want)
		}
		if slices.Contains(whole, private) || slices.Contains(whole, hidden) {
			t.Errorf("%q has what the reader may not see", query)
		}
	}
	// The folders come as the tree shows them, and what is personal comes last.
	var folders []string
	for _, id := range reader.pages("order=folder", 200) {
		if name := map[string]string{inItaly: "italy", board: "sales", inFinance: "finance", own: "personal"}[id]; name != "" {
			folders = append(folders, name)
		}
	}
	if got := strings.Join(folders, " "); got != "finance sales italy personal" {
		t.Errorf("the folders come as %s", got)
	}

	for query, want := range map[string][]string{
		"folder=" + sales:                                   {board},
		"folder=" + sales + "&inside=true":                  {inItaly, board},
		"folder=" + strings.ToUpper(sales) + "&inside=true": {inItaly, board},
		"folder=personal":                                   {own},
		"tag=food":                                          {inItaly, board},
		"tag=food&tag=weekly":                               {inItaly},
		"tag=secret":                                        {},
		"tag=hidden":                                        {},
		"type=bar":                                          {inItaly},
		"author=" + author.id:                               {inItaly, board},
		"connection=" + connection + "&type=bar":            {inItaly},
		"connection=" + other:                               {},
		"favourite=true":                                    {inItaly},
		"own=true":                                          {own},
		"q=olive":                                           {inItaly, own, board},
		"q=OLIVE&kind=question":                             {inItaly, own},
		"q=live+oi":                                         {inItaly}, // Also within words, as the browser finds it.
		"q=warehouse+bottle":                                {inItaly}, // The connection.
		"q=sales+/":                                         {inItaly}, // The folder.
		"q=pallet_count":                                    {inItaly}, // The SQL.
		"q=zora":                                            {inItaly, board},
		"q=100%25+%22a%22+22":                               {},
		"q=nothing":                                         {},
		"q=stones":                                          {},
		"q=jar":                                             {},
		"item=question/" + own + "&item=question/" + private + "&item=question/" + hidden + "&item=question/" + missingID + "&item=dashboard/" + board: {own, board},
		"item=dashboard/" + own: {},
	} {
		if query == "q=100%25+%22a%22+22" {
			if got := reader.pages(query, 200); len(got) != 2 {
				t.Errorf("%q finds %d items", query, len(got))
			}
			continue
		}
		if got := reader.pages(query, 2); !slices.Equal(got, want) {
			t.Errorf("%q finds %v instead of %v", query, got, want)
		}
	}

	// The last item of a page can be gone when the next one is asked for.
	all := reader.pages("kind=dashboard", 200)
	page := reader.send("GET", "/api/library/items?kind=dashboard&limit=3", nil).want(http.StatusOK).decode()
	a.admin.send("DELETE", "/api/dashboards/"+all[2], nil).want(http.StatusNoContent)
	next := reader.send("GET", "/api/library/items?kind=dashboard&limit=3&after="+page["next_after"].(string), nil).want(http.StatusOK).decode()
	if got := next["items"].([]any)[0].(object)["id"]; got != all[3] {
		t.Errorf("after an item that is gone comes %v instead of %s", got, all[3])
	}

	for query, code := range map[string]string{
		"kind=folder": "invalid_kind", "order=size": "invalid_order", "limit=0": "invalid_limit", "limit=201": "invalid_limit", "limit=x": "invalid_limit",
		"after=x": "invalid_after", "after=" + url.QueryEscape("YSBi"): "invalid_after", "item=question": "invalid_item", "item=folder/" + own: "invalid_item",
		"q=" + strings.Repeat("a", 201): "invalid_search", "q=%ff": "invalid_search", "q=%00": "invalid_search",
		"type=%00": "invalid_type", "type=%ff": "invalid_type", "tag=%00": "invalid_tag", "tag=food&tag=%ff": "invalid_tag",
		"kind=%00": "invalid_kind", "order=%00": "invalid_order", "limit=%00": "invalid_limit", "after=%00": "invalid_after", "item=question/%00": "invalid_item",
		"after=" + base64.RawURLEncoding.EncodeToString([]byte(library.Top+" "+own+" a\x00")): "invalid_after",
	} {
		reader.send("GET", "/api/library/items?"+query, nil).wantError(http.StatusUnprocessableEntity, code)
	}
	for _, query := range []string{"folder=x", "folder=%00", "author=%00", "connection=%00"} {
		reader.send("GET", "/api/library/items?"+query, nil).wantError(http.StatusNotFound, "not_found")
	}
	// The folder of a position is only looked up. One that is not there finds everything again.
	reader.send("GET", "/api/library/items?order=folder&after="+base64.RawURLEncoding.EncodeToString([]byte("\x00 "+own+" a")), nil).want(http.StatusOK)
	reader.send("GET", "/api/library/facets?kind=%00", nil).wantError(http.StatusUnprocessableEntity, "invalid_kind")
	reader.send("GET", "/api/library/facets?kind=folder", nil).wantError(http.StatusUnprocessableEntity, "invalid_kind")
}

// "Go to" shows only the first items, so what somebody typed the name of has to be among them.
func TestPagesInTheOrderOfTheFit(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection("default_access", "sql")
	reader := a.person("Reader", server.RoleEditor)
	names := map[string]string{}
	for _, name := range []string{"A sales report", "All sales reports", "B report on sales", "Sales", "Presales reporting", "Sales report", "sales REPORT 2", "Sales reports", "Zebra"} {
		description := ""
		if name == "Zebra" {
			description = "sales report"
		}
		names[a.question(connection, "SELECT 1", "name", name, "description", description)] = name
	}
	for query, want := range map[string]string{
		"order=fit&q=sales+report":     "Sales report, sales REPORT 2, Sales reports, A sales report, All sales reports, B report on sales, Presales reporting, Zebra",
		"order=fit&q=++SALES++report+": "Sales report, sales REPORT 2, Sales reports, A sales report, All sales reports, B report on sales, Presales reporting, Zebra",
		"order=fit&q=zeb":              "Zebra",
		"order=fit":                    "A sales report, All sales reports, B report on sales, Presales reporting, Sales, Sales report, sales REPORT 2, Sales reports, Zebra",
	} {
		for _, limit := range []int{1, 2, 200} {
			got := []string{}
			for _, id := range reader.pages(query, limit) {
				got = append(got, names[id])
			}
			if found := strings.Join(got, ", "); found != want {
				t.Errorf("%q in pages of %d: %s, want %s", query, limit, found, want)
			}
		}
	}
}

func TestFacetsOfTheLibrary(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.admin.send("POST", "/api/connections", with(a.settings, "name", "Warehouse")).want(http.StatusCreated).id()
	other := a.connection()
	reader := a.sql(connection, "Reader")
	reader.send("POST", "/api/questions", questionOn(connection, "SELECT 1", "name", "One", "tags", []string{"food", "weekly"}, "folder_id", library.Personal)).want(http.StatusCreated)
	a.question(connection, "SELECT 1", "name", "Two", "tags", []string{"food"}, "visualization", bars)
	a.question(other, "SELECT 1", "name", "Three", "tags", []string{"hidden"})
	a.admin.send("POST", "/api/dashboards", object{"name": "Board", "tags": []string{"food"}, "cards": []any{}}).want(http.StatusCreated)

	text := func(query string) string {
		facets := reader.send("GET", "/api/library/facets"+query, nil).want(http.StatusOK).decode()
		parts := []string{fmt.Sprint("total ", facets["total"])}
		for _, name := range []string{"folders", "tags", "types", "connections", "authors"} {
			for _, f := range facets[name].([]any) {
				f := f.(object)
				label := f["name"]
				if label == "" {
					label = f["id"]
				}
				parts = append(parts, fmt.Sprint(label, " ", f["count"]))
			}
		}
		return strings.Join(parts, ", ")
	}
	for query, want := range map[string]string{
		"":                "total 3, " + library.Top + " 2, personal 1, food 3, weekly 1, bar 1, table 1, Warehouse 2, Admin 2, Reader 1",
		"?kind=question":  "total 2, " + library.Top + " 1, personal 1, food 2, weekly 1, bar 1, table 1, Warehouse 2, Admin 1, Reader 1",
		"?kind=dashboard": "total 1, " + library.Top + " 1, food 1, Admin 1",
	} {
		if got := text(query); got != want {
			t.Errorf("%q: %s, want %s", query, got, want)
		}
	}
}

// A browser asks for its lists with every page, and gets them only when they changed.
func TestListsAreSentOnce(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection("default_access", "sql")
	reader := a.person("Reader", server.RoleEditor)
	a.fill(connection, a.admin.id, 210, 1)
	last := scan[string](t, a.metadata, "SELECT id::text FROM plotgres.questions ORDER BY lower(name) DESC, id DESC LIMIT 1")
	for path, change := range map[string]func(){
		"/api/questions": func() { // Not on the first page.
			a.admin.send("PUT", "/api/questions/"+last, with(questionOn(connection, "SELECT 1", "name", "ÿ later"), "version", 1)).want(http.StatusOK)
		},
		"/api/dashboards":     func() { a.admin.dashboardIn("") },
		"/api/folders":        func() { a.admin.folder("New", nil) },
		"/api/library/facets": func() { a.question(connection, "SELECT 1", "tags", []string{"new"}) },
	} {
		reader.header = nil
		known := reader.send("GET", path, nil).want(http.StatusOK)
		reader.header = map[string]string{"If-None-Match": known.header.Get("ETag")}
		if got := reader.send("GET", path, nil).want(http.StatusNotModified); got.body != "" {
			t.Errorf("%s: 304 with %q", path, got.body)
		}
		change()
		if got := reader.send("GET", path, nil).want(http.StatusOK); got.body == known.body {
			t.Errorf("%s: nothing changed", path)
		}
	}
}

// counter stands between Plotgres and its database, and counts how often Plotgres waits for an answer.
type counter struct{ trips atomic.Int64 }

func (c *counter) start(t *testing.T, address string) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			db, err := net.Dial("tcp", address)
			if err != nil {
				_ = client.Close()
				continue
			}
			var answered atomic.Bool
			answered.Store(true)
			var both sync.WaitGroup
			relay := func(to, from net.Conn, seen func()) {
				both.Go(func() {
					defer func() { _, _ = to.Close(), from.Close() }()
					buffer := make([]byte, 64<<10)
					for {
						n, err := from.Read(buffer)
						if n > 0 {
							seen()
							if _, err := to.Write(buffer[:n]); err != nil {
								return
							}
						}
						if err != nil {
							return
						}
					}
				})
			}
			relay(db, client, func() {
				if answered.Swap(false) {
					c.trips.Add(1)
				}
			})
			relay(client, db, func() { answered.Store(true) })
		}
	}()
	return listener.Addr().String()
}

// What a card needs from the database of Plotgres decides how long a dashboard takes if that is on another machine.
// The demo has only one connection, so nothing may need two at a time.
func TestCardNeedsFewRoundTrips(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	parsed, err := url.Parse(a.metadataURL)
	if err != nil {
		t.Fatal(err)
	}
	c := &counter{}
	parsed.Host = c.start(t, parsed.Host)
	a.metadataURL = testdb.WithParameters(t, parsed.String(), url.Values{"pool_max_conns": {"1"}})
	b := a.another()

	a.createItems()
	connection := a.connection("default_access", "view")
	viewer := a.person("Viewer", server.RoleViewer).at(b)
	sql := a.question(connection, "SELECT 1 AS n")
	built := a.admin.send("POST", "/api/questions", builtOn(connection, countItems)).want(http.StatusCreated).id()
	dashboard := a.dashboard(cardFor(sql), with(cardFor(built), "y", 4))
	for i, most := range []int64{8, 14} {
		path := fmt.Sprintf("/api/dashboards/%s/cards/%s/run", dashboard["id"], dashboard["cards"].([]any)[i].(object)["id"])
		run := func() (trips int64) {
			before := c.trips.Load()
			if failure := parse(t, viewer.send("POST", path, object{}).want(http.StatusOK).body).failure(); failure != nil {
				t.Fatalf("card %d: %v", i, failure)
			}
			return c.trips.Load() - before
		}
		// The first ones also prepare the statements. While a query runs, others are asked now and then, so the
		// fewest are what a card needs.
		fewest := run()
		for range 5 {
			fewest = min(fewest, run())
		}
		if fewest > most {
			t.Errorf("card %d needs %d round trips, more than %d", i, fewest, most)
		}
	}
}

// A card asks for several checks in one round trip. Each one still counts, also for what is taken away while the first
// one waits for its lock, and nobody hears more than before of what they may not see.
func TestChecksInOneRoundTripAllCount(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	for name, test := range map[string]struct {
		taken  string // $1 is the person, and $2 the question
		status int
		code   string
	}{
		"nothing":     {"SELECT 1 WHERE $1::uuid <> $2::uuid", http.StatusOK, ""},
		"session":     {"DELETE FROM plotgres.sessions WHERE user_id = $1 AND $2::uuid IS NOT NULL", http.StatusUnauthorized, "sign_in_required"},
		"deactivated": {"UPDATE plotgres.users SET active = false WHERE id = $1 AND $2::uuid IS NOT NULL", http.StatusUnauthorized, "sign_in_required"},
		"access":      {"UPDATE plotgres.connection_grants SET access = 'none' WHERE user_id = $1 AND $2::uuid IS NOT NULL", http.StatusNotFound, "not_found"},
		"private":     {"UPDATE plotgres.questions SET folder_id = NULL WHERE id = $2 AND $1::uuid IS NOT NULL", http.StatusNotFound, "not_found"},
		"archived":    {"UPDATE plotgres.questions SET archived_at = now(), archived_by = created_by WHERE id = $2 AND $1::uuid IS NOT NULL", http.StatusNotFound, "not_found"},
	} {
		viewer := a.person("Viewer", server.RoleViewer)
		a.grant(connection, viewer, access.View)
		question := a.question(connection, "SELECT 1 AS n")
		dashboard := a.dashboard(cardFor(question))
		path := fmt.Sprintf("/api/dashboards/%s/cards/%s/run", dashboard["id"], dashboard["cards"].([]any)[0].(object)["id"])

		tx, err := a.metadata.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for sql, args := range map[string][]any{"SELECT FROM plotgres.users WHERE id = $1 FOR UPDATE": {viewer.id}, test.taken: {viewer.id, question}} {
			if _, err := tx.Exec(t.Context(), sql, args...); err != nil {
				t.Fatal(err)
			}
		}
		answered := make(chan answer, 1)
		go func() { answered <- viewer.send("POST", path, object{}) }()
		a.await(name+": the card waits for the lock", func() bool {
			return scan[int](t, a.data, "SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%FOR SHARE%' AND datname = $1", a.metadata.Config().Database) > 0
		})
		if err := tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := <-answered; test.code == "" {
			got.want(test.status)
		} else {
			got.wantError(test.status, test.code)
		}
	}

	// The version of a dashboard is read together with whether the person may see it.
	owner, other := a.sql(connection, "Owner"), a.sql(connection, "Other")
	hidden := owner.send("GET", "/api/dashboards/"+owner.dashboardIn(library.Personal, cardFor(a.question(connection, "SELECT 1"))), nil).want(http.StatusOK).decode()
	path := fmt.Sprintf("/api/dashboards/%s/cards/%s/run", hidden["id"], hidden["cards"].([]any)[0].(object)["id"])
	other.send("POST", path, object{"version": 99}).wantError(http.StatusNotFound, "not_found")
	owner.send("POST", path, object{"version": 99}).wantError(http.StatusConflict, "version_conflict")
}

// Queries of a dashboard that refreshes by itself have a part of the history.
func TestRefreshesDoNotFillTheHistory(t *testing.T) {
	t.Parallel()
	a := newAPI(t, func(c *config.Config) { c.HistoryRows = 20 })
	connection := a.connection("default_access", "sql")
	editor := a.person("Editor", server.RoleEditor)
	dashboard := a.dashboard(cardFor(a.question(connection, "SELECT 'refreshed' AS n")))
	path := fmt.Sprintf("/api/dashboards/%s/cards/%s/run", dashboard["id"], dashboard["cards"].([]any)[0].(object)["id"])
	editor.run(connection, "SELECT 'mine'")
	editor.send("POST", path, object{}).want(http.StatusOK)
	for range 30 {
		editor.send("POST", path, object{"refresh": true}).want(http.StatusOK)
	}
	newest := a.admin.send("GET", "/api/executions/all", nil).want(http.StatusOK).decode()["executions"].([]any)[0].(object)
	if newest["refreshed"] != true || newest["sql"] != nil || newest["question_version"] != 1.0 || newest["question"] == nil || newest["status"] != "succeeded" {
		t.Errorf("the history has %v", newest)
	}
	for _, own := range editor.history("/api/executions") {
		if own["refreshed"] != false || own["sql"] == nil {
			t.Errorf("their own history has %v", own)
		}
	}
	a.modules.retention.Once(t.Context())
	if refreshes, others := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions WHERE refreshed"), scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions WHERE NOT refreshed"); refreshes != 4 || others != 2 {
		t.Errorf("%d refreshes and %d others are left", refreshes, others)
	}
}

// Only what changes nothing is compressed, because the answer to a change can have a new secret.
func TestCompressedRoutes(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	for _, route := range a.modules.routes() {
		last := route.Path[strings.LastIndex(route.Path, "/")+1:]
		if route.OnlyReads && !slices.Contains([]string{"run", "export", "preview", "choices"}, last) {
			t.Errorf("%s %s says that it only reads", route.Method, route.Path)
		}
	}
	a.fill(a.connection(), a.admin.id, 50, 0)
	a.admin.header = map[string]string{"Accept-Encoding": "gzip"}
	for _, r := range []struct {
		method, path string
		body         any
		status       int
		want         string
	}{
		{"GET", "/api/questions", nil, http.StatusOK, "gzip"},
		{"POST", "/api/account/tokens", object{"name": strings.Repeat("a", 100), "scopes": []string{"questions:read"}, "days": 1}, 0, ""},
	} {
		response := a.admin.start(t.Context(), r.method, r.path, r.body)
		_, _ = io.Copy(io.Discard, response.Body)
		if got := response.Header.Get("Content-Encoding"); got != r.want || r.status != 0 && response.StatusCode != r.status {
			t.Errorf("%s %s: %q, status %d", r.method, r.path, got, response.StatusCode)
		}
	}
}
