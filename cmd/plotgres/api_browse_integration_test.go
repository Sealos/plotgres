//go:build integration

package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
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

	"github.com/jackc/pgx/v5"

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
		"q=oilve":                                           {inItaly, own, board}, // A typing error, over several pages.
		"q=oilve&kind=question&order=fit":                   {inItaly, own},
		"q=oilve&item=question/" + inItaly:                  {}, // Not for certain items only.
		"q=olive&item=question/" + inItaly:                  {inItaly},
		"q=stnoes":                                          {}, // Nobody learns that others have it.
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
		"kind=folder": "invalid_kind", "question_kind=x": "invalid_question_kind", "order=size": "invalid_order", "limit=0": "invalid_limit", "limit=201": "invalid_limit", "limit=x": "invalid_limit",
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

// Only a built question can be read by another one, so whoever looks for one must not get pages of others.
func TestPagesOfBuiltQuestions(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	connection, other := a.connection("default_access", "sql"), a.connection("default_access", "sql")
	a.fill(connection, a.admin.id, 210, 2)
	built, elsewhere := a.admin.build(connection, countItems, "name", "zz revenue"), a.admin.build(other, countItems, "name", "zz elsewhere")
	for query, want := range map[string][]string{
		"question_kind=builder&connection=" + connection:                     {built},
		"question_kind=builder&order=fit&q=revenue&connection=" + connection: {built},
		"question_kind=builder":                                              {elsewhere, built},
	} {
		if got := a.admin.pages(query, 200); !slices.Equal(got, want) {
			t.Errorf("%q finds %v instead of %v", query, got, want)
		}
	}
	if got := len(a.admin.pages("question_kind=sql", 200)); got != 210 {
		t.Errorf("%d questions are in SQL", got)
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
	// None of these is on the first page, or changes how many there are.
	known := reader.send("GET", "/api/questions", nil).want(http.StatusOK)
	if strings.Contains(known.body, last) {
		t.Fatal("the last question is on the first page")
	}
	folder := a.admin.folder("Elsewhere", nil)
	for _, change := range []struct {
		name string
		make func()
	}{
		{"moved", func() {
			a.admin.send("POST", "/api/library/move", with(these(ref("question", last)), "folder_id", folder)).want(http.StatusNoContent)
		}},
		{"tagged", func() { a.exec("INSERT INTO plotgres.question_tags (question_id, name) VALUES ($1, 'late')", last) }},
		{"given away", func() { a.exec("UPDATE plotgres.questions SET owner_id = $2 WHERE id = $1", last, reader.id) }},
		{"a new name of its owner", func() { a.exec("UPDATE plotgres.users SET name = 'Another' WHERE id = $1", reader.id) }},
		{"a favourite", func() {
			reader.send("POST", "/api/library/favourite", with(ref("question", last), "favourite", true)).want(http.StatusNoContent)
		}},
		{"less access", func() { a.grant(connection, reader, access.View) }},
		{"another one in its place", func() {
			a.exec("UPDATE plotgres.questions SET archived_at = now(), archived_by = created_by WHERE id = $1", last)
			a.question(connection, "SELECT 1", "name", "ÿÿ")
		}},
	} {
		reader.header = nil
		known := reader.send("GET", "/api/questions", nil).want(http.StatusOK)
		reader.header = map[string]string{"If-None-Match": known.header.Get("ETag")}
		change.make()
		if got := reader.send("GET", "/api/questions", nil); got.status != http.StatusOK {
			t.Errorf("%s: %d", change.name, got.status)
		}
	}
	last = scan[string](t, a.metadata, "SELECT id::text FROM plotgres.questions WHERE archived_at IS NULL ORDER BY lower(name) DESC, id DESC LIMIT 1")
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
	// Whoever has the tag of a list learns nothing with it once their access ended.
	known = reader.send("GET", "/api/questions", nil).want(http.StatusOK)
	reader.header = map[string]string{"If-None-Match": known.header.Get("ETag")}
	a.exec("UPDATE plotgres.connections SET default_access = 'none' WHERE id = $1", connection)
	a.exec("DELETE FROM plotgres.connection_grants WHERE user_id = $1", reader.id)
	if got := reader.send("GET", "/api/questions", nil).want(http.StatusOK).decode(); len(got["questions"].([]any)) != 0 || got["total"] != 0.0 || got["state"] != nil {
		t.Errorf("without access, the list is %v", got)
	}
	a.exec("DELETE FROM plotgres.sessions WHERE user_id = $1", reader.id)
	if got := reader.send("GET", "/api/questions", nil).want(http.StatusUnauthorized); got.header.Get("ETag") != "" {
		t.Error("without a session, there is a tag")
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

// counted starts another instance, whose waits for its database are counted. It has only one connection, as the demo, so
// nothing may need two at a time.
func (a *api) counted() (*api, *counter) {
	a.t.Helper()
	parsed, err := url.Parse(a.metadataURL)
	if err != nil {
		a.t.Fatal(err)
	}
	c := &counter{}
	parsed.Host = c.start(a.t, parsed.Host)
	counted := *a
	counted.metadataURL = testdb.WithParameters(a.t, parsed.String(), url.Values{"pool_max_conns": {"1"}})
	return counted.another(), c
}

// fewest is how often it waits at least for what ask does. The first ones also prepare the statements. While a query runs,
// others are asked now and then, so the fewest are what a card needs.
func (c *counter) fewest(ask func()) (fewest int64) {
	for i := range 6 {
		before := c.trips.Load()
		ask()
		if trips := c.trips.Load() - before; i == 0 || trips < fewest {
			fewest = trips
		}
	}
	return fewest
}

// What a card needs from the database of Plotgres decides how long a dashboard takes if that is on another machine.
func TestCardNeedsFewRoundTrips(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	connection := a.connection("default_access", "view")
	signed, _ := a.signedConnection("name", "Signed", "default_access", "view")
	target := a.dashboard()
	rich := object{"type": "bar", "x_column": "n", "series": []object{{"column": "n", "label": "Number", "color": 1}}, "goals": []object{{"label": "Target", "value": 5}},
		"columns": []object{{"column": "n", "label": "Number", "colors": []object{{"operator": "greater", "value": "0", "color": "green"}}, "link": object{"kind": "dashboard", "dashboard_id": target["id"], "filters": []object{}}}}}
	source := a.admin.build(connection, object{"source": items, "columns": []object{column("items", "id"), column("items", "price")}}, "name", "Source")
	middle := a.admin.build(connection, object{"source": readingFrom(source), "columns": []object{column("s", "id"), column("s", "price")}}, "name", "Middle")
	calculated := object{"source": readingFrom(middle), "formulas": []object{{"name": "double", "operands": []object{column("s", "price"), {"operator": "plus", "alias": "s", "column": "price"}}}},
		"columns": []object{{"formula": "double"}}}
	questions := []struct {
		name string
		id   string
		most int64
	}{
		{"SQL", a.question(connection, "SELECT 1 AS n"), 8},
		{"SQL on a connection that signs who runs it", a.question(signed, "SELECT 1 AS n"), 8},
		{"SQL with goals and settings of columns", a.question(connection, "SELECT 1 AS n", "visualization", rich), 8},
		{"a built question", a.admin.build(connection, countItems), 14},
		{"a question that reads others, with a formula", a.admin.build(connection, calculated), 14},
	}
	var cards []object
	for i, q := range questions {
		cards = append(cards, with(cardFor(q.id), "y", 4*i))
	}
	dashboard := a.dashboard(cards...)
	b, c := a.counted()
	viewer := a.person("Viewer", server.RoleViewer).at(b)
	for i, q := range questions {
		path := fmt.Sprintf("/api/dashboards/%s/cards/%s/run", dashboard["id"], cardsOf(dashboard)[i]["id"])
		trips := c.fewest(func() {
			if failure := parse(t, viewer.send("POST", path, object{}).want(http.StatusOK).body).failure(); failure != nil {
				t.Fatalf("%s: %v", q.name, failure)
			}
		})
		t.Logf("%s: %d round trips", q.name, trips)
		if trips > q.most {
			t.Errorf("%s needs %d round trips, more than %d", q.name, trips, q.most)
		}
	}
}

// PostgreSQL has to keep the plans of what it is asked with every card. If it makes them again each time, that takes several
// times as long as the statements themselves. See store.Array for what makes it do so.
func TestCardIsPlannedOnce(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	connection := a.connection("default_access", "view")
	source := a.admin.build(connection, object{"source": items, "columns": []object{column("items", "id"), column("items", "price")}}, "name", "Source")
	dashboard := a.dashboard(cardFor(a.question(connection, "SELECT 1 AS n")),
		with(cardFor(a.admin.build(connection, object{"source": readingFrom(source), "columns": []object{column("s", "id")}}, "name", "Reader")), "y", 4))
	b, _ := a.counted() // It has one connection, so all plans are there.
	viewer := a.person("Viewer", server.RoleViewer).at(b)
	// PostgreSQL plans a statement five times before it thinks about keeping a plan.
	const runs = 20
	for range runs {
		viewer.send("GET", "/api/dashboards/"+dashboard["id"].(string), nil).want(http.StatusOK)
		for _, card := range cardsOf(dashboard) {
			path := fmt.Sprintf("/api/dashboards/%s/cards/%s/run", dashboard["id"], card["id"])
			if failure := parse(t, viewer.send("POST", path, object{}).want(http.StatusOK).body).failure(); failure != nil {
				t.Fatal(failure)
			}
		}
	}
	// To plan the INSERT of the history is nothing, and how often it looks for cancelled queries depends on the time.
	rows, _ := b.pool.Query(t.Context(), `SELECT statement FROM pg_prepared_statements WHERE custom_plans > 5 AND statement !~ '^\s*INSERT' AND statement !~ 'cancel_requested_at IS NOT NULL$'`)
	again, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range again {
		t.Errorf("this is planned each time: %s", statement)
	}
	if kept := 0; b.pool.QueryRow(t.Context(), "SELECT count(*) FROM pg_prepared_statements WHERE generic_plans >= $1", runs-5).Scan(&kept) != nil || kept < 10 {
		t.Errorf("only %d statements have a plan that is kept", kept)
	}
}

// The same for people without an account.
func TestCardOfVisitorNeedsFewRoundTrips(t *testing.T) {
	t.Parallel()
	p := newPortal(t, publicLinksOn)
	shown, _ := p.editor.share(p.board, object{})
	b, c := p.counted()
	ada := p.ada()
	ada.a, shown.a = b, b
	// A link that shows the only values that it accepts, and one that does not, so that its visitors get the default.
	cities := []object{}
	for i := range 10 {
		cities = append(cities, object{"value": fmt.Sprint("Listed ", i), "label": ""})
	}
	listed := p.admin.send("POST", "/api/dashboards", object{"name": "Listed", "cards": []object{with(cardFor(p.question), "mappings", p.mappings)}, "filters": []object{p.filters[0],
		with(p.filters[1], "default_value", "Listed 0", "choices", object{"from": "values", "only": true, "values": cities})}}).want(http.StatusCreated).decode()["id"].(string)
	withList, _ := p.editor.share(listed, object{"show_lists": true})
	fixed, _ := p.editor.share(listed, object{})
	withList.a, fixed.a = b, b
	embedded, public := ada.open().want(http.StatusOK).decode(), shown.open().want(http.StatusOK).decode()
	opened := map[*visitor]object{withList: withList.open().want(http.StatusOK).decode(), fixed: fixed.open().want(http.StatusOK).decode()}
	runListed := func(v *visitor, city any) answer {
		dashboard := opened[v]
		// Another customer each time, for the same reason.
		return v.send("POST", "/api/public/cards/"+cardsOf(dashboard)[0]["key"].(string)+"/run", object{"version": dashboard["version"], "filters": object{"customer": rand.Text(), "city": city}})
	}
	runListed(fixed, "Listed 1").wantError(http.StatusUnprocessableEntity, "filter_fixed")
	n := 0
	for name, visit := range map[string]struct {
		most int64
		ask  func(object) answer
	}{
		// Each time with another value, or the answer would be in memory.
		"another site":         {10, func(filters object) answer { return ada.run(embedded, cardsOf(embedded)[0], filters) }},
		"a list that is shown": {9, func(object) answer { return runListed(withList, "Listed 1") }},
		"a fixed filter":       {9, func(object) answer { return runListed(fixed, nil) }},
		"a public link": {9, func(filters object) answer {
			return shown.send("POST", "/api/public/cards/"+cardsOf(public)[0]["key"].(string)+"/run", object{"version": public["version"], "filters": filters})
		}},
	} {
		trips := c.fewest(func() {
			n++
			visit.ask(object{"city": fmt.Sprint("City ", n)}).want(http.StatusOK)
		})
		t.Logf("%s: %d round trips", name, trips)
		if trips > visit.most {
			t.Errorf("%s needs %d round trips, more than %d", name, trips, visit.most)
		}
	}
}

// whileItWaits lets somebody ask for something that waits for the lock of a person, takes something away meanwhile, and
// returns the answer.
func (a *api) whileItWaits(what, person string, ask func() answer, taken string, args ...any) answer {
	a.t.Helper()
	tx, err := a.metadata.Begin(a.t.Context())
	if err != nil {
		a.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(a.t.Context(), "SELECT FROM plotgres.users WHERE id = $1 FOR UPDATE", person); err != nil {
		a.t.Fatal(err)
	}
	if tag, err := tx.Exec(a.t.Context(), taken, args...); err != nil || tag.RowsAffected() == 0 {
		a.t.Fatalf("%s: %v, %d rows", what, err, tag.RowsAffected())
	}
	answered := make(chan answer, 1)
	go func() { answered <- ask() }()
	a.await(what+": the request waits for the lock", func() bool {
		return scan[int](a.t, a.data, "SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%FOR SHARE%' AND datname = $1", a.metadata.Config().Database) > 0
	})
	if err := tx.Commit(a.t.Context()); err != nil {
		a.t.Fatal(err)
	}
	return <-answered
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

		got := a.whileItWaits(name, viewer.id, func() answer { return viewer.send("POST", path, object{}) }, test.taken, viewer.id, question)
		if test.code == "" {
			got.want(test.status)
		} else {
			got.wantError(test.status, test.code)
		}
	}

	// Access only through a group that was made in Plotgres.
	member := a.person("Member", server.RoleViewer)
	a.inPeopleGroup(connection, member, access.View)
	board := a.dashboard(cardFor(a.question(connection, "SELECT 1 AS n")))
	card := fmt.Sprintf("/api/dashboards/%s/cards/%s/run", board["id"], cardsOf(board)[0]["id"])
	ask := func() answer { return member.send("POST", card, object{}) }
	ask().want(http.StatusOK)
	a.whileItWaits("a group", member.id, ask, leavePeopleGroups, member.id).wantError(http.StatusNotFound, "not_found")

	// What the question reads counts as the question itself.
	a.createItems()
	reader := a.person("Reader", server.RoleViewer)
	a.grant(connection, reader, access.View)
	source := a.admin.build(connection, object{"source": items, "columns": []object{column("items", "id")}}, "name", "Source")
	middle := a.admin.build(connection, object{"source": readingFrom(source), "columns": []object{column("s", "id")}}, "name", "Middle")
	built := a.dashboard(cardFor(a.admin.build(connection, object{"source": readingFrom(middle), "columns": []object{column("s", "id")}})))
	card = fmt.Sprintf("/api/dashboards/%s/cards/%s/run", built["id"], cardsOf(built)[0]["id"])
	ask = func() answer { return reader.send("POST", card, object{}) }
	ask().want(http.StatusOK)
	a.whileItWaits("a source", reader.id, ask, "UPDATE plotgres.questions SET folder_id = NULL WHERE id = $1", source).wantError(http.StatusNotFound, "not_found")

	// The version of a dashboard is read together with whether the person may see it.
	owner, other := a.sql(connection, "Owner"), a.sql(connection, "Other")
	hidden := owner.send("GET", "/api/dashboards/"+owner.dashboardIn(library.Personal, cardFor(a.question(connection, "SELECT 1"))), nil).want(http.StatusOK).decode()
	path := fmt.Sprintf("/api/dashboards/%s/cards/%s/run", hidden["id"], hidden["cards"].([]any)[0].(object)["id"])
	other.send("POST", path, object{"version": 99}).wantError(http.StatusNotFound, "not_found")
	owner.send("POST", path, object{"version": 99}).wantError(http.StatusConflict, "version_conflict")
}

// A connection can lead to another database from the same moment on in which somebody loses it. Nobody gets there with the
// access from before.
func TestNewSettingsOfAConnectionNeedTheNewAccess(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	viewer := a.person("Viewer", server.RoleViewer)
	a.grant(connection, viewer, access.View)
	question := a.question(connection, "SELECT 1")
	ctx := server.WithOwner(t.Context(), server.User{ID: viewer.id, Role: server.RoleViewer})
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "/", nil)
	if err != nil {
		t.Fatal(err)
	}
	recheck := access.Recheck(a.modules.authentication.Recheck)
	for name, need := range map[string]access.Need{
		"a connection": {ConnectionID: connection, Level: access.View},
		"a question":   {ConnectionID: connection, Level: access.View, QuestionID: question},
	} {
		// The batch stops right before the connection is read.
		if _, err := a.metadata.Exec(t.Context(), "SELECT pg_advisory_lock(163)"); err != nil {
			t.Fatal(err)
		}
		var database string
		result := make(chan error, 1)
		go func() {
			_, _, err := recheck.Now(r, a.pool, need, func(batch *pgx.Batch) {
				batch.Queue("SELECT pg_advisory_xact_lock(163)")
				batch.Queue("SELECT database FROM plotgres.connections WHERE id = $1", connection).QueryRow(func(row pgx.Row) error { return row.Scan(&database) })
			})
			result <- err
		}()
		a.await(name+": the batch stops", func() bool {
			return scan[int](t, a.data, "SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND wait_event = 'advisory' AND datname = $1", a.metadata.Config().Database) > 0
		})
		a.exec(`WITH moved AS (UPDATE plotgres.connections SET database = 'secret' WHERE id = $1)
			UPDATE plotgres.connection_grants SET access = 'none' WHERE connection_id = $1 AND user_id = $2`, connection, viewer.id)
		a.exec("SELECT pg_advisory_unlock(163)")
		if err := <-result; !errors.Is(err, access.ErrNotFound) || database != "secret" {
			t.Errorf("%s: with the database %q, the answer is %v", name, database, err)
		}
		a.exec("UPDATE plotgres.connection_grants SET access = 'view' WHERE connection_id = $1 AND user_id = $2", connection, viewer.id)
	}
}

// The same for the application of a person, whose host an administrator can remove at any time.
func TestHostOfAnApplicationCountsAfterTheLock(t *testing.T) {
	t.Parallel()
	a, app := withApplications(t)
	connection := a.connection()
	owner := a.sql(connection, "Owner")
	question := a.question(connection, "SELECT 'zebra' AS n")
	held := app.connect(owner, "library:read")
	ask := func() answer {
		return held.access.send("POST", "/api/mcp", call("run_question", object{"id": question}))
	}
	if got := ask().want(http.StatusOK); !strings.Contains(got.body, "zebra") {
		t.Fatalf("the application gets %s", got.body)
	}
	got := a.whileItWaits("an application", owner.id, ask, "DELETE FROM plotgres.application_hosts WHERE host = $1", app.host)
	if strings.Contains(got.body, "zebra") || !strings.Contains(got.body, "token") {
		t.Errorf("after its host was removed, it gets %d %s", got.status, got.body)
	}
}

// And for visitors, whose link or key can be withdrawn.
func TestVisitsCountAfterTheLock(t *testing.T) {
	t.Parallel()
	p := newPortal(t, publicLinksOn)
	for name, taken := range map[string]struct {
		sql string
		id  func() string
	}{
		"the key":           {"DELETE FROM plotgres.embed_keys WHERE id = $1", func() string { return p.site.id }},
		"the signed filter": {"UPDATE plotgres.embed_filters SET filter_id = NULL WHERE is_signed AND embed_id = $1", func() string { return p.embed }},
		"the embed":         {"DELETE FROM plotgres.embeds WHERE id = $1", func() string { return p.embed }},
	} {
		p.site = p.api.site("For " + name)
		p.make(with(cardFor(p.question), "mappings", p.mappings))
		ada := p.ada()
		// This also notes the use of the key, so that the next request does not wait for that.
		dashboard := ada.open().want(http.StatusOK).decode()
		ask := func() answer { return ada.run(dashboard, cardsOf(dashboard)[0], nil) }
		p.whileItWaits(name, p.editor.id, ask, taken.sql, taken.id()).wantError(http.StatusNotFound, "link_not_found")
	}

	shown, link := p.editor.share(p.board, object{})
	dashboard := shown.open().want(http.StatusOK).decode()
	ask := func() answer {
		return shown.send("POST", "/api/public/cards/"+cardsOf(dashboard)[0]["key"].(string)+"/run", object{"version": dashboard["version"], "filters": object{}})
	}
	p.whileItWaits("a link", p.editor.id, ask, "DELETE FROM plotgres.share_links WHERE id = $1", link).wantError(http.StatusNotFound, "link_not_found")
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

// compressedChanges are the routes with a body whose answers are compressed. Before you add one: it must change nothing, and
// its answer must have nothing secret beside what somebody typed.
var compressedChanges = []string{
	"POST /api/connections/{id}/run", "POST /api/connections/{id}/export", "POST /api/connections/{id}/preview",
	"POST /api/connections/{id}/builder/run", "POST /api/connections/{id}/builder/export",
	"POST /api/questions/{id}/run", "POST /api/questions/{id}/export", "POST /api/questions/{id}/parameters/{name}/choices",
	"POST /api/dashboards/{id}/cards/{card_id}/run", "POST /api/dashboards/{id}/filters/{filter_id}/choices", "POST /api/choices",
	"POST /api/event-questions/{id}/run",
	"POST /api/public/cards/{key}/run", "POST /api/public/filters/{name}/choices",
	"POST /api/embed/cards/{key}/run", "POST /api/embed/filters/{name}/choices",
	"POST /api/files/export",
	"POST /api/v1/connections/{id}/run", "POST /api/v1/questions/{id}/run", "POST /api/v1/dashboards/{id}/cards/{card_id}/run",
}

// secretRoutes answer with a secret that was just made, or take one that somebody typed. Their answers are never compressed.
var secretRoutes = []string{
	"POST /api/connections/identity-setup",
	"POST /api/setup", "POST /api/session", "POST /api/second-factor",
	"POST /api/account/second-factor", "PUT /api/account/second-factor", "DELETE /api/account/second-factor", "PUT /api/account/password",
	"POST /api/password-link", "POST /api/password-link/check", "POST /api/users", "PUT /api/users/{id}/password", "POST /api/users/{id}/password-link", "POST /api/users/{id}/invitation",
	"POST /api/account/tokens", "POST /api/tokens", "POST /api/oauth/check", "POST /api/oauth/agree", "POST /api/oauth/token", "POST /api/mcp",
	"POST /api/dashboards/{id}/share-links", "POST /api/embedding/keys", "PUT /api/embedding", "PUT /api/dashboards/{id}/embed",
	"POST /api/webhooks", "PUT /api/webhooks/{id}", "POST /api/webhooks/test", "PUT /api/slack", "PUT /api/sql-help",
	"POST /api/connections", "PUT /api/connections/{id}", "POST /api/connections/test", "POST /api/connections/{id}/test", "POST /api/connections/ssh-host-key",
	"POST /api/imports/preview", "POST /api/imports",
}

// The size of a compressed answer tells something about a secret in it.
func TestCompressedRoutes(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn, applicationsPossible)
	var compressed, all []string
	for _, route := range a.modules.routes() {
		name := route.Method + " " + route.Path
		all = append(all, name)
		if route.OnlyReads {
			compressed = append(compressed, name)
		}
	}
	slices.Sort(compressed)
	if want := slices.Sorted(slices.Values(compressedChanges)); !slices.Equal(compressed, want) {
		t.Errorf("compressed are\n%s, want\n%s", strings.Join(compressed, "\n"), strings.Join(want, "\n"))
	}
	a.fill(a.connection(), a.admin.id, 50, 0)
	a.admin.header = map[string]string{"Accept-Encoding": "gzip"}
	ask := func(method, path string, body any) http.Header {
		t.Helper()
		response := a.admin.start(t.Context(), method, path, body)
		_, _ = io.Copy(io.Discard, response.Body)
		return response.Header
	}
	if got := ask("GET", "/api/questions", nil); got.Get("Content-Encoding") != "gzip" || !slices.Contains(got.Values("Vary"), "Accept-Encoding") {
		t.Errorf("a list is not compressed: %v", got)
	}
	for _, name := range secretRoutes {
		if !slices.Contains(all, name) {
			t.Errorf("there is no %s", name)
			continue
		}
		method, path, _ := strings.Cut(name, " ")
		// A route that compresses also says so for a small answer, and for an error.
		if got := ask(method, strings.ReplaceAll(path, "{id}", missingID), object{"name": strings.Repeat("a", 5000)}); got.Get("Content-Encoding") != "" || slices.Contains(got.Values("Vary"), "Accept-Encoding") {
			t.Errorf("%s can be compressed: %v", name, got)
		}
	}
}
