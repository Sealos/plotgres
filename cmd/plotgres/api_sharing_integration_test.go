//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// visitor has a public link and nothing else.
type visitor struct {
	a       *api
	token   string
	header  http.Header
	address string // in a private network, so that the test can choose it
}

func publicLinksOn(c *config.Config) { on := true; c.Sharing.PublicLinks = &on }

func (a *api) allowLinks() {
	a.t.Helper()
	a.admin.send("PUT", "/api/sharing", object{"enabled": true}).want(http.StatusOK)
}

// share makes a link and returns its visitor and its identifier.
func (p *person) share(dashboard string, body object) (*visitor, string) {
	p.a.t.Helper()
	made := p.send("POST", "/api/dashboards/"+dashboard+"/share-links", body).want(http.StatusCreated).decode()
	return &visitor{a: p.a, token: made["token"].(string)}, made["link"].(object)["id"].(string)
}

func (v *visitor) start(ctx context.Context, method, path string, body any) incoming {
	v.a.t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		v.a.t.Fatal(err)
	}
	if method == http.MethodGet {
		encoded = nil // Routes without a session refuse one.
	}
	r, err := http.NewRequestWithContext(ctx, method, v.a.url+path, bytes.NewReader(encoded))
	if err != nil {
		v.a.t.Fatal(err)
	}
	for name, values := range v.header {
		r.Header[name] = values
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Plotgres-Link", v.token)
	if v.address != "" {
		r.Header.Set("X-Forwarded-For", v.address)
	}
	response, err := http.DefaultClient.Do(r)
	if err != nil {
		v.a.t.Fatal(err)
	}
	v.a.t.Cleanup(func() { _ = response.Body.Close() })
	return incoming{response.StatusCode, response.Header, response.Body}
}

func (v *visitor) send(method, path string, body any) answer {
	v.a.t.Helper()
	response := v.start(v.a.t.Context(), method, path, body)
	content, err := io.ReadAll(response.Body)
	if err != nil {
		v.a.t.Fatal(err)
	}
	return answer{v.a.t, response.StatusCode, response.Header, string(content)}
}

func (v *visitor) open() answer { return v.send("GET", "/api/public/dashboard", nil) }

// cards returns the dashboard with its cards.
func (v *visitor) cards() (dashboard object, cards []object) {
	v.a.t.Helper()
	dashboard = v.open().want(http.StatusOK).decode()
	return dashboard, cardsOf(dashboard)
}

func (v *visitor) run(dashboard, card, filters object) answer {
	v.a.t.Helper()
	return v.send("POST", "/api/public/cards/"+card["key"].(string)+"/run", object{"version": dashboard["version"], "filters": filters})
}

// only runs the only card.
func (v *visitor) only() answer {
	v.a.t.Helper()
	dashboard, cards := v.cards()
	return v.run(dashboard, cards[0], nil)
}

// gone checks that the answer is the one for a link that never existed.
func (r answer) gone(what string) {
	r.t.Helper()
	const want = `{"error":{"code":"link_not_found","message":"This link does not work. It can be incomplete, too old or withdrawn. Ask the person who gave it to you.","request_id":"`
	if r.status != http.StatusNotFound || !strings.HasPrefix(r.body, want) || len(r.body) != len(want)+26+len("\"}}\n") {
		r.t.Errorf("%s: %d %s", what, r.status, r.body)
	}
}

// shop has a dashboard whose editor may see its two connections and may share it.
type shop struct {
	*api
	editor                          *person
	orders, people                  string // connections
	question, hiddenQuestion        string
	dashboard                       object
	dashboardID, orderCard, hidCard string
}

func newShop(t *testing.T, change ...func(*config.Config)) *shop {
	a := newAPI(t, change...)
	s := &shop{api: a, editor: a.person("Zebra", server.RoleEditor)}
	s.orders, s.people = a.connection("name", "Zebra orders"), a.connection("name", "Zebra people")
	a.grant(s.orders, s.editor, access.View)
	a.grant(s.people, s.editor, access.View)
	parameters := []object{
		{"name": "city", "label": "", "type": "text", "default_value": "Rome", "required": false},
		{"name": "zebra_secret", "label": "", "type": "text", "default_value": "zebra default", "required": false},
	}
	s.question = a.question(s.orders, "SELECT {{city}} AS city, length({{zebra_secret}}) AS length /* zebra */", "name", "Orders by city", "description", "zebra notes", "parameters", parameters)
	s.hiddenQuestion = a.question(s.people, "SELECT 'salary' AS zebra", "name", "Zebra salaries")
	s.dashboard = a.admin.send("POST", "/api/dashboards", object{"name": "Sales", "description": "For partners", "refresh_seconds": 10,
		"filters": []object{{"name": "city", "label": "City", "type": "text"}},
		"cards": []object{
			with(cardFor(s.question), "mappings", []object{{"parameter": "city", "filter": "city"}}),
			with(cardFor(s.hiddenQuestion), "y", 4),
			{"kind": "text", "title": "Note", "body": "Only paid orders", "x": 6, "y": 0, "width": 6, "height": 4},
		}}).want(http.StatusCreated).decode()
	s.dashboardID = s.dashboard["id"].(string)
	for _, card := range cardsOf(s.dashboard) {
		if question, ok := card["question"].(object); ok && question["id"] == s.question {
			s.orderCard = card["id"].(string)
		} else if ok {
			s.hidCard = card["id"].(string)
		}
	}
	return s
}

func TestPublicLinksAreOffUntilAnAdministratorAllowsThem(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	path := "/api/dashboards/" + s.dashboardID + "/share-links"
	if got := s.admin.send("GET", "/api/sharing", nil).want(http.StatusOK).decode(); got["enabled"] != false || len(got["embed_origins"].([]any)) != 0 || got["enabled_source"] != "app" {
		t.Errorf("by default: %v", got)
	}
	s.editor.send("POST", path, object{}).wantError(http.StatusForbidden, "public_links_off")
	s.editor.send("PUT", "/api/sharing", object{"enabled": true}).wantError(http.StatusForbidden, "forbidden")

	s.allowLinks()
	link, _ := s.editor.share(s.dashboardID, object{})
	link.only().want(http.StatusOK)
	// Every link at once, on every instance.
	other := *link
	other.a = s.another()
	other.open().want(http.StatusOK)
	s.admin.send("PUT", "/api/sharing", object{"enabled": false}).want(http.StatusOK)
	link.open().gone("after it was turned off")
	other.open().gone("on another instance")
	s.allowLinks()
	link.open().want(http.StatusOK)
	s.exec("DELETE FROM plotgres.audit_events WHERE action = 'share_link_created'")
	if got := s.admin.events("?kind=sharing"); len(got) != 3 || fmt.Sprint(got[1]["changes"]) != "[map[field:public_links new:false old:true]]" {
		t.Errorf("the audit log has %v", got)
	}
}

func TestEnvironmentDecidesAboutPublicLinks(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.allowLinks()
	s.admin.send("PUT", "/api/sharing", object{"embed_origins": []string{"https://app.example"}}).want(http.StatusOK)
	link, _ := s.editor.share(s.dashboardID, object{})
	at := func(sharing config.Sharing) (*api, *visitor) {
		b := *s.api
		b.config.Sharing = sharing
		b.serve()
		moved := *link
		moved.a = &b
		return &b, &moved
	}
	on, off := true, false
	forbidding, visitor := at(config.Sharing{PublicLinks: &off, EmbedOrigins: []string{"https://env.example"}})
	visitor.open().gone("where the environment forbids it")
	s.editor.at(forbidding).send("POST", "/api/dashboards/"+s.dashboardID+"/share-links", object{}).wantError(http.StatusForbidden, "public_links_off")
	for _, change := range []object{{"enabled": true}, {"embed_origins": []string{}}} {
		s.admin.at(forbidding).send("PUT", "/api/sharing", change).wantError(http.StatusConflict, "set_by_environment")
	}
	if got := forbidding.modules.sharing.EmbedOrigins(t.Context()); got != nil {
		t.Errorf("sites while it is forbidden: %v", got)
	}

	s.admin.send("PUT", "/api/sharing", object{"enabled": false}).want(http.StatusOK)
	allowing, visitor := at(config.Sharing{PublicLinks: &on, EmbedOrigins: []string{"https://env.example"}})
	visitor.only().want(http.StatusOK)
	if got := allowing.modules.sharing.EmbedOrigins(t.Context()); !slices.Equal(got, []string{"https://env.example"}) {
		t.Errorf("sites = %v", got)
	}
	if got := s.modules.sharing.EmbedOrigins(t.Context()); got != nil {
		t.Errorf("sites while it is off: %v", got)
	}
}

// Whatever ends a link, nobody can tell it from one that never existed.
func TestLinksThatDoNotWorkLookAlike(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.allowLinks()
	link, _ := s.editor.share(s.dashboardID, object{})
	dashboard, cards := link.cards()
	for _, token := range []string{"", "x", strings.Repeat("A", 43), link.token[:42], link.token + "A", link.token + "=", strings.ToLower(link.token), "../" + link.token, "' OR true --"} {
		wrong := &visitor{a: s.api, token: token}
		wrong.open().gone("the token " + token)
		wrong.run(dashboard, cards[0], nil).gone("a run with the token " + token)
	}

	for name, test := range map[string]struct{ end, restore func(id string) }{
		"revoked": {func(id string) {
			s.editor.send("DELETE", "/api/share-links/"+id, nil).want(http.StatusNoContent)
		}, nil},
		"expired": {func(id string) {
			s.exec("UPDATE plotgres.share_links SET created_at = now() - interval '2 days', expires_at = now() - interval '1 second' WHERE id = $1", id)
		}, nil},
		"its maker was deactivated": {func(string) {
			s.admin.send("PATCH", "/api/users/"+s.editor.id, object{"active": false}).want(http.StatusOK)
		}, func(string) {
			s.exec("UPDATE plotgres.users SET active = true WHERE id = $1", s.editor.id)
		}},
		"its maker is a viewer now": {func(string) {
			s.exec("UPDATE plotgres.users SET role = 'viewer' WHERE id = $1", s.editor.id)
		}, func(string) {
			s.exec("UPDATE plotgres.users SET role = 'editor' WHERE id = $1", s.editor.id)
		}},
		"its maker lost all data": {func(string) {
			s.grant(s.orders, s.editor, access.None)
			s.grant(s.people, s.editor, access.None)
		}, func(string) {
			s.grant(s.orders, s.editor, access.View)
			s.grant(s.people, s.editor, access.View)
		}},
		"all connections forbid it": {func(string) {
			s.exec("UPDATE plotgres.connections SET forbid_public_links = true")
		}, func(string) {
			s.exec("UPDATE plotgres.connections SET forbid_public_links = false")
		}},
		"its dashboard is private": {func(string) {
			s.admin.send("POST", "/api/library/move", moveTo(library.Personal, ref("dashboard", s.dashboardID))).want(http.StatusNoContent)
		}, func(string) {
			s.admin.send("POST", "/api/library/move", moveTo(library.Top, ref("dashboard", s.dashboardID))).want(http.StatusNoContent)
		}},
		"its dashboard is in the archive": {func(string) {
			s.admin.send("DELETE", "/api/dashboards/"+s.dashboardID, nil).want(http.StatusNoContent)
		}, func(string) {
			s.admin.send("POST", "/api/library/restore", these(ref("dashboard", s.dashboardID))).want(http.StatusNoContent)
		}},
	} {
		// The session must not matter, so there is another one for what the maker does.
		link, id := s.editor.share(s.dashboardID, object{"expires_in_days": 1})
		dashboard, cards := link.cards()
		link.run(dashboard, cards[0], nil).want(http.StatusOK)
		cookie := s.editor.cookie
		test.end(id)
		link.open().gone(name)
		link.run(dashboard, cards[0], nil).gone("a run when " + name)
		if test.restore != nil {
			test.restore(id)
			if name == "its maker was deactivated" { // That also ended the session.
				s.editor = s.editor.again(cookie)
			}
			link.open().want(http.StatusOK)
		}
	}

	card, _ := s.editor.share(s.dashboardID, object{"card_id": s.orderCard})
	card.open().want(http.StatusOK)
	kept := []object{}
	for _, c := range cardsOf(s.dashboard) {
		if c["id"] != s.orderCard {
			kept = append(kept, object{"id": c["id"], "x": c["x"], "y": c["y"], "width": c["width"], "height": c["height"]})
		}
	}
	s.admin.send("PUT", "/api/dashboards/"+s.dashboardID, object{"name": "Sales", "version": 1, "cards": kept}).want(http.StatusOK)
	card.open().gone("the card was removed")
	link.open().want(http.StatusOK)
	s.admin.send("DELETE", "/api/dashboards/"+s.dashboardID, nil).want(http.StatusNoContent)
	link.open().gone("the dashboard was deleted")
}

func TestPublicTokenIsStoredOnlyAsAHash(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.allowLinks()
	tokens := map[string]bool{}
	for range 3 {
		link, _ := s.editor.share(s.dashboardID, object{})
		tokens[link.token] = true
		link.only().want(http.StatusOK)
		if len(link.token) != 43 {
			t.Errorf("a token has %d characters", len(link.token))
		}
	}
	if len(tokens) != 3 {
		t.Errorf("tokens = %v", tokens)
	}
	lists := s.editor.send("GET", "/api/dashboards/"+s.dashboardID+"/share-links", nil).want(http.StatusOK).body +
		s.admin.send("GET", "/api/share-links", nil).want(http.StatusOK).body + s.admin.send("GET", "/api/audit-events", nil).want(http.StatusOK).body +
		s.admin.send("GET", "/api/executions/all", nil).want(http.StatusOK).body + s.logs.String()
	stored := scan[string](t, s.metadata, `SELECT string_agg(row_to_json(l)::text, '') FROM plotgres.share_links l`)
	stored += scan[string](t, s.metadata, `SELECT string_agg(row_to_json(e)::text, '') FROM plotgres.executions e`)
	stored += scan[string](t, s.metadata, `SELECT string_agg(row_to_json(c)::text, '') FROM plotgres.audit_event_changes c`)
	for token := range tokens {
		if strings.Contains(lists+stored, token) {
			t.Errorf("the token %s can be read again", token)
		}
	}
	if !strings.Contains(s.logs.String(), `"route":"POST /api/public/cards/{key}/run"`) {
		t.Error("the requests are not in the log")
	}
}

// A visitor sees what the page draws, and nothing about where it comes from.
func TestPublicAnswersContainNothingElse(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.allowLinks()
	link, id := s.editor.share(s.dashboardID, object{})
	s.grant(s.people, s.editor, access.None)
	dashboard, cards := link.cards()
	if len(cards) != 2 || dashboard["name"] != "Sales" || dashboard["description"] != "For partners" || dashboard["refresh_seconds"] != 60.0 {
		t.Fatalf("the dashboard is %v", dashboard)
	}
	// The card that is left out was between these two, and its place tells nobody.
	gaps := s.api.dashboard(cardFor(s.question), with(cardFor(s.hiddenQuestion), "y", 4), object{"kind": "text", "body": "x", "x": 3, "y": 8, "width": 6, "height": 2})
	s.grant(s.people, s.editor, access.View)
	beside, _ := s.editor.share(gaps["id"].(string), object{})
	last, _ := s.editor.share(gaps["id"].(string), object{"card_id": cardsOf(gaps)[1]["id"]})
	if _, one := last.cards(); one[0]["y"] != 0.0 || one[0]["x"] != 0.0 || one[0]["width"] != 12.0 {
		t.Errorf("a single card is at %v", one[0])
	}
	s.grant(s.people, s.editor, access.None)
	if _, left := beside.cards(); len(left) != 2 || left[1]["y"] != 4.0 {
		t.Errorf("the gap can be seen: %v", left)
	}
	fields := func(o object) string {
		var names []string
		for name := range o {
			names = append(names, name)
		}
		slices.Sort(names)
		return strings.Join(names, " ")
	}
	// Every field is listed, so that another one needs a decision here too.
	for what, got := range map[string][2]string{
		"dashboard": {fields(dashboard), "cards description embed_origins filters name refresh_seconds tabs version"},
		"card":      {fields(cards[0]), "filters height key kind title visualization width x y"},
		"text":      {fields(cards[1]), "body filters format height key kind title width x y"},
		"filter":    {fields(dashboard["filters"].([]any)[0].(object)), "default_value label name required type"},
	} {
		if got[0] != got[1] {
			t.Errorf("a %s has %s, want %s", what, got[0], got[1])
		}
	}
	ran := link.run(dashboard, cards[0], object{"city": "Oslo"}).want(http.StatusOK)
	want := `{"state":"running"}
{"columns":[{"name":"city","type":"text"},{"name":"length","type":"integer"}]}
["Oslo","13"]
{"row_count":1,"truncated":false}
`
	if ran.body != want {
		t.Errorf("the rows are %s", ran.body)
	}

	// The same for everything that goes wrong.
	answers := link.open().body + ran.body + fmt.Sprint(ran.header)
	version := dashboard["version"]
	run := func(key string, body any) string {
		got := link.send("POST", "/api/public/cards/"+key+"/run", body)
		return got.body + fmt.Sprint(got.header)
	}
	key := cards[0]["key"].(string)
	change := func(sql string) {
		q := s.admin.send("GET", "/api/questions/"+s.question, nil).decode()
		s.admin.send("PUT", "/api/questions/"+s.question, object{"connection_id": s.orders, "name": q["name"], "description": "", "kind": "sql", "sql": sql,
			"parameters": q["parameters"], "visualization": q["visualization"], "version": q["version"]}).want(http.StatusOK)
	}
	for _, sql := range []string{"SELECT zebra, {{city}}::text", "SELECT {{city}}::int", "SELECT 1/0, {{city}}::text /* zebra */", "COPY zebra TO STDOUT",
		"DO $$ BEGIN RAISE EXCEPTION 'zebra' USING HINT = 'zebra', DETAIL = 'zebra'; END $$"} {
		change(sql)
		got := run(key, object{"version": version})
		if !strings.Contains(got, `"code":"card_failed","message":"This card cannot be shown now."`) {
			t.Errorf("%s: %s", sql, got)
		}
		answers += got
	}
	s.execData("CREATE SCHEMA zebra; CREATE TYPE zebra.zebra_state AS ENUM ('open'); GRANT USAGE ON SCHEMA zebra TO " + s.reader)
	change("SELECT 'open'::zebra.zebra_state AS state, {{city}}::text")
	typed := run(key, object{"version": version})
	if !strings.Contains(typed, `{"name":"state","type":"text"}`) || !strings.Contains(typed, `["open",`) {
		t.Errorf("a type of the database: %s", typed)
	}
	answers += typed
	for _, settings := range []object{with(s.settings, "password", "zebra-password"), with(s.settings, "host", "zebra.invalid", "password", "x"), with(s.settings, "host", "127.0.0.1", "port", 1, "password", "x")} {
		s.admin.send("PUT", "/api/connections/"+s.orders, with(settings, "name", "Zebra")).want(http.StatusOK)
		got := run(key, object{"version": version})
		if !strings.Contains(got, `"code":"card_failed"`) {
			t.Errorf("a connection that fails: %s", got)
		}
		answers += got
	}
	answers += run(key, object{"version": 7}) + run(key, object{"version": version, "filters": object{"nothing": "x"}}) + run(key, object{"version": version, "sql": "SELECT 1"}) +
		run(key, "x") + run("nothing", object{"version": version}) + link.send("GET", "/api/public/zebra", nil).body

	for _, secret := range []string{"zebra", "Zebra", "Admin", "@example.com", "hunter2", s.reader, s.settings["database"].(string), "SELECT", "sqlstate", "42703",
		id, s.dashboardID, s.orderCard, s.hidCard, s.question, s.hiddenQuestion, s.orders, s.people, s.editor.id, s.admin.id, "Execution", "execution"} {
		if strings.Contains(answers, secret) {
			t.Errorf("a visitor can read %q in %s", secret, answers)
		}
	}
}

// The link opens only what it is for, whoever tries what.
func TestVisitorsReachOnlyTheirCards(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.allowLinks()
	whole, id := s.editor.share(s.dashboardID, object{})
	dashboard, cards := whole.cards()
	one, _ := s.editor.share(s.dashboardID, object{"card_id": s.orderCard})
	single, only := one.cards()
	if len(only) != 1 || single["name"] != "" || single["description"] != "" || only[0]["title"] != "Orders by city" {
		t.Fatalf("a link for one card shows %v", single)
	}
	if only[0]["key"] == cards[0]["key"] {
		t.Error("two links have the same name for a card")
	}
	other, _ := s.editor.share(s.dashboardID, object{})
	otherDashboard := s.api.dashboard(cardFor(s.hiddenQuestion))
	someone, _ := s.admin.share(otherDashboard["id"].(string), object{})
	_, theirs := someone.cards()

	run := func(v *visitor, key string) answer {
		return v.send("POST", "/api/public/cards/"+key+"/run", object{"version": dashboard["version"]})
	}
	for what, key := range map[string]string{
		"the identifier of the card": s.orderCard, "that of a hidden one": s.hidCard, "that of the question": s.question, "that of the link": id,
		"a card of another dashboard": theirs[0]["key"].(string), "the text": cards[1]["key"].(string), "nothing": "x", "an attempt": "%27%20OR%20true",
	} {
		run(whole, key).gone(what)
	}
	for _, card := range cards {
		run(one, card["key"].(string)).gone("a card of the whole dashboard with the link for one")
		run(other, card["key"].(string)).gone("a card as another link names it")
	}
	// Without access, a card looks as if it was not there.
	hidden := ""
	for _, card := range cards {
		if card["title"] == "Zebra salaries" {
			hidden = card["key"].(string)
		}
	}
	run(whole, hidden).want(http.StatusOK)
	s.grant(s.people, s.editor, access.None)
	run(whole, hidden).gone("a card whose data the maker may not see any more")
	if _, left := whole.cards(); len(left) != 2 {
		t.Errorf("the cards are %v", left)
	}

	// The token is good for nothing else.
	for _, path := range []string{"/api/dashboards", "/api/dashboards/" + s.dashboardID, "/api/questions", "/api/account", "/api/executions", "/api/share-links", "/api/sharing", "/api/connections/" + s.orders + "/schema"} {
		whole.send("GET", path, nil).wantError(http.StatusUnauthorized, "sign_in_required")
	}
	for _, path := range []string{"/api/questions/" + s.question + "/run", "/api/questions/" + s.question + "/export", "/api/dashboards/" + s.dashboardID + "/cards/" + s.orderCard + "/run",
		"/api/connections/" + s.orders + "/run", "/api/dashboards/" + s.dashboardID + "/share-links"} {
		whole.send("POST", path, object{}).wantError(http.StatusUnauthorized, "sign_in_required")
	}
	whole.header = http.Header{"Cookie": {"__Host-plotgres_session=" + whole.token}}
	whole.send("GET", "/api/account", nil).wantError(http.StatusUnauthorized, "sign_in_required")
}

func TestVisitorsSetOnlyTheFiltersOfTheirCard(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.allowLinks()
	link, _ := s.editor.share(s.dashboardID, object{})
	dashboard, cards := link.cards()
	for value, want := range map[string]string{"": `["Rome","13"]`, "Oslo": `["Oslo","13"]`, "x' OR true; DROP TABLE a --": `["x' OR true; DROP TABLE a --","13"]`} {
		if got := link.run(dashboard, cards[0], object{"city": value}).want(http.StatusOK).body; !strings.Contains(got, want) {
			t.Errorf("%q gives %s", value, got)
		}
	}
	for _, name := range []string{"zebra_secret", "City", "stored", "city'"} {
		link.run(dashboard, cards[0], object{name: "x"}).wantError(http.StatusUnprocessableEntity, "unknown_filter")
	}
	link.run(dashboard, cards[0], object{"city": strings.Repeat("x", 10_001)}).wantError(http.StatusUnprocessableEntity, "invalid_parameter_value")
	link.run(dashboard, cards[0], object{"city": strings.Repeat("x", 17<<10)}).want(http.StatusRequestEntityTooLarge)
	link.send("POST", "/api/public/cards/"+cards[0]["key"].(string)+"/run", object{"version": 2}).wantError(http.StatusConflict, "dashboard_changed")

	// A filter of cards that the visitor does not see is not there, and does not differ from none.
	changed := s.admin.send("PUT", "/api/dashboards/"+s.dashboardID, object{"name": "Sales", "version": 1,
		"filters": []object{{"name": "zebra", "label": "", "type": "text", "default_value": "z"}}, "known_filters": []string{}, "cards": []object{}})
	changed.want(http.StatusOK)
}

// The page says on each card which filters do not act on it, so a card has to say if one does not fit any more: exactly when
// it refuses the value.
func TestVisitorsLearnWhichFiltersDoNotFit(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	a.places()
	id := a.connection()
	const both = "SELECT concat({{city}}::text, {{town}}::text)"
	declared := []object{parameter("city", "text"), parameter("town", "text")}
	question := a.question(id, both, "parameters", declared)
	built := a.admin.send("POST", "/api/questions", builtOn(id, object{
		"source": object{"alias": "places", "schema": "public", "table": "places"}, "columns": []object{{"aggregate": "count"}},
		"filters": []object{{"alias": "places", "column": "name", "operator": "equals", "parameter": "name"}},
	}, "parameters", []object{parameter("name", "text")})).want(http.StatusCreated).id()
	dashboard := a.admin.send("POST", "/api/dashboards", object{"name": "D", "filters": []object{filter("city", "text")}, "cards": []object{
		with(cardFor(built), "mappings", feeds("name", "city")), with(cardFor(question), "mappings", feeds("city", "city", "town", "city"), "y", 4),
	}}).want(http.StatusCreated).decode()
	link, _ := a.admin.share(dashboard["id"].(string), object{})
	version := 1
	for _, c := range []struct {
		what     string
		change   []any // of the question of the second card
		outdated string
	}{
		{"both fit", nil, "<nil>"},
		{"one of two is gone", []any{"sql", "SELECT {{city}}::text", "parameters", []object{parameter("city", "text")}}, "[city]"},
		{"one is declared, and only in a comment", []any{"sql", "SELECT {{city}}::text -- {{town}}", "parameters", declared}, "[city]"},
		{"both are back", []any{"sql", both, "parameters", declared}, "<nil>"},
		{"one has another type", []any{"sql", "SELECT concat({{city}}::text, {{town}}::text)", "parameters", []object{parameter("city", "text"), parameter("town", "integer")}}, "[city]"},
		{"both are gone", []any{"sql", "SELECT 'all'", "parameters", []object{}}, "[city]"},
	} {
		if c.change != nil {
			a.admin.send("PUT", "/api/questions/"+question, questionOn(id, "", append(c.change, "version", version)...)).want(http.StatusOK)
			version++
		}
		shown, cards := link.cards()
		if got := fmt.Sprint(cards[0]["filters"], cards[0]["outdated_filters"], cards[1]["filters"], cards[1]["outdated_filters"]); got != "[city] <nil> [city] "+c.outdated {
			t.Errorf("%s: %s", c.what, got)
		}
		got := link.run(shown, cards[1], object{"city": "7"})
		if hasRows := strings.Contains(got.body, `["77"]`); hasRows != (c.outdated == "<nil>") {
			t.Errorf("%s: a run with a value gives %d %s", c.what, got.status, got.body)
		}
	}
}

func TestConnectionsClosedToVisitors(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.allowLinks()
	path := "/api/dashboards/" + s.dashboardID + "/share-links"
	for name, setting := range map[string]string{"names the person": "expose_user_identity", "forbids it": "forbid_public_links"} {
		link, _ := s.editor.share(s.dashboardID, object{})
		card, _ := s.editor.share(s.dashboardID, object{"card_id": s.orderCard})
		dashboard, cards := link.cards()
		s.admin.send("PUT", "/api/connections/"+s.orders, with(s.settings, "name", "Zebra orders", setting, true)).want(http.StatusOK)
		link.run(dashboard, cards[0], nil).gone("a card whose connection " + name)
		card.open().gone("a link for a card whose connection " + name)
		if _, left := link.cards(); len(left) != 2 {
			t.Errorf("%s: the cards are %v", name, left)
		}
		s.editor.send("POST", path, object{"card_id": s.orderCard}).wantError(http.StatusUnprocessableEntity, "share_nothing")
		// Whoever has an account still sees it.
		s.editor.send("POST", "/api/dashboards/"+s.dashboardID+"/cards/"+s.orderCard+"/run", object{}).want(http.StatusOK)
		s.admin.send("PUT", "/api/connections/"+s.orders, with(s.settings, "name", "Zebra orders", setting, false)).want(http.StatusOK)
		card.only().want(http.StatusOK)
	}
	if got := s.admin.events("?kind=connection"); fmt.Sprint(got[0]["changes"]) == "" {
		t.Errorf("the audit log has %v", got[0])
	}
}

// What runs ends with the link, and with everything that it depends on.
func TestVisitorsStopWithTheLink(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(s *shop, link string){
		"revoked": func(s *shop, link string) {
			s.editor.send("DELETE", "/api/share-links/"+link, nil).want(http.StatusNoContent)
		},
		"turned off": func(s *shop, _ string) {
			s.admin.send("PUT", "/api/sharing", object{"enabled": false}).want(http.StatusOK)
		},
		"expired": func(s *shop, link string) {
			s.exec("UPDATE plotgres.share_links SET created_at = now() - interval '2 days', expires_at = now() WHERE id = $1", link)
		},
		"deactivated": func(s *shop, _ string) {
			s.admin.send("PATCH", "/api/users/"+s.editor.id, object{"active": false}).want(http.StatusOK)
		},
		"demoted": func(s *shop, _ string) {
			s.exec("UPDATE plotgres.users SET role = 'viewer' WHERE id = $1", s.editor.id)
		},
		"no access": func(s *shop, _ string) { s.grant(s.orders, s.editor, access.None) },
		"forbidden": func(s *shop, _ string) { s.exec("UPDATE plotgres.connections SET forbid_public_links = true") },
		"identity":  func(s *shop, _ string) { s.exec("UPDATE plotgres.connections SET expose_user_identity = true") },
		"deleted": func(s *shop, _ string) {
			s.admin.destroy("dashboard", s.dashboardID)
		},
		"dashboard in the archive": func(s *shop, _ string) {
			s.admin.send("DELETE", "/api/dashboards/"+s.dashboardID, nil).want(http.StatusNoContent)
		},
		"dashboard private": func(s *shop, _ string) {
			s.admin.send("POST", "/api/library/move", moveTo(library.Personal, ref("dashboard", s.dashboardID))).want(http.StatusNoContent)
		},
		"question in the archive": func(s *shop, _ string) {
			s.admin.send("DELETE", "/api/questions/"+s.question, nil).want(http.StatusNoContent)
		},
		// No request can do this while the dashboard is shared.
		"question private": func(s *shop, _ string) {
			s.exec("UPDATE plotgres.questions SET folder_id = NULL, owner_id = created_by WHERE id = $1", s.question)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newShop(t)
			watched, stop := context.WithCancel(context.Background())
			t.Cleanup(stop)
			go s.modules.runs.Watch(watched)
			s.allowLinks()
			waits, unlock := s.lock(4801)
			defer unlock()
			s.question = s.api.question(s.orders, waits)
			dashboard := s.api.dashboard(cardFor(s.question))
			s.dashboardID = dashboard["id"].(string)
			link, id := s.editor.share(s.dashboardID, object{})
			shown, cards := link.cards()
			running := link.start(t.Context(), "POST", "/api/public/cards/"+cards[0]["key"].(string)+"/run", object{"version": shown["version"]})
			s.awaitActive(1)
			time.Sleep(1500 * time.Millisecond) // More than one round of looking changes nothing.
			s.awaitActive(1)
			end(s, id)
			body := readAll(t, running)
			if !strings.Contains(body, `"error":{"code":"link_not_found"`) || strings.Contains(body, "[") {
				t.Errorf("the answer is %s", body)
			}
			s.awaitActive(0)
		})
	}
}

// Visitors have a small part of the places, and wait behind everyone who has an account.
func TestVisitorsDoNotCrowdOutPeople(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	connection := a.connection("max_connections", 8)
	waits, unlock := a.lock(4802)
	var links []*visitor
	for range 4 {
		question := a.question(connection, waits)
		link, _ := a.admin.share(a.dashboard(cardFor(question))["id"].(string), object{})
		links = append(links, link)
	}
	var running []incoming
	for _, link := range links {
		dashboard, cards := link.cards()
		running = append(running, link.start(t.Context(), "POST", "/api/public/cards/"+cards[0]["key"].(string)+"/run", object{"version": dashboard["version"]}))
	}
	a.awaitActive(2) // A quarter of 8.
	time.Sleep(300 * time.Millisecond)
	a.awaitActive(2)
	// Someone with an account does not even wait.
	if r := a.admin.run(connection, "SELECT 1"); r.failure() != nil || slices.Contains(r.states, "waiting_for_others") {
		t.Errorf("a person gets %v after %v", r.last, r.states)
	}
	unlock()
	for _, r := range running {
		if body := readAll(t, r); !strings.Contains(body, `"row_count":1,`) {
			t.Errorf("a visitor gets %s", body)
		}
	}
}

func TestLimitsOfAnAddress(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn, func(c *config.Config) { c.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")} })
	link, _ := a.admin.share(a.dashboard(cardFor(a.question(a.connection(), "SELECT 1")))["id"].(string), object{})
	guess := &visitor{a: a, token: strings.Repeat("A", 43), address: "192.0.2.1"}
	limited := false
	for range 2000 {
		got := guess.open()
		if got.status == http.StatusTooManyRequests {
			got.wantError(http.StatusTooManyRequests, "busy")
			if got.header.Get("Retry-After") == "" {
				t.Error("it does not say when to come again")
			}
			limited = true
			break
		}
		got.gone("a guess")
	}
	if !limited {
		t.Error("one address can guess without a limit")
	}
	link.address = "192.0.2.2"
	link.only().want(http.StatusOK)
	a.admin.address = "192.0.2.1"
	a.admin.send("GET", "/api/account", nil).want(http.StatusOK)
}

// Visitors share answers for a while, and never get one that they may not have any more.
func TestVisitorsShareAnswers(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	connection := a.connection()
	question := a.question(connection, "SELECT random()::text")
	dashboard := a.dashboard(cardFor(question))["id"].(string)
	link, id := a.admin.share(dashboard, object{})
	first := link.only().want(http.StatusOK).body
	if second := link.only().want(http.StatusOK).body; second[strings.Index(second, `{"columns"`):] != first[strings.Index(first, `{"columns"`):] {
		t.Errorf("%s and %s", first, second)
	}
	other, _ := a.admin.share(dashboard, object{})
	if third := other.only().want(http.StatusOK).body; strings.Contains(third, strings.Split(first, "\n")[2]) {
		t.Errorf("another link gets the same: %s", third)
	}
	if got := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions WHERE share_link_id IS NOT NULL"); got != 2 {
		t.Errorf("%d queries ran", got)
	}
	shown, cards := link.cards()
	a.admin.send("DELETE", "/api/share-links/"+id, nil).want(http.StatusNoContent)
	link.run(shown, cards[0], nil).gone("the answer that is still there")
}

func TestVisitorsGetStoredResults(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	connection := a.connection("row_limit", 20_000)
	question := a.question(connection, "SELECT i, random()::text FROM generate_series(1, 10500) i")
	a.admin.schedule(question, daily)
	link, _ := a.admin.share(a.dashboard(cardFor(question))["id"].(string), object{})

	// A visitor gets fewer rows, so what they cause is not stored for the others.
	if body := link.only().want(http.StatusOK).body; !strings.Contains(body, `"row_count":10000,"truncated":true,"unsorted":true}`) || strings.Contains(body, "stored_at") {
		t.Errorf("the rows end with %s", body[max(0, len(body)-200):])
	}
	if got := a.storedResults(); got != 0 {
		t.Errorf("a visitor stored %d results", got)
	}
	whole := a.admin.runAt("/api/questions/"+question+"/run", object{})
	before := a.executions()
	body := link.only().want(http.StatusOK).body
	if !strings.HasPrefix(body, `{"stored_at":"`) || !strings.Contains(body, *whole.rows[9999][1]) || !strings.HasSuffix(body, `{"row_count":10000,"truncated":true,"unsorted":true}`+"\n") {
		t.Errorf("the stored result is %.200s ... %s", body, body[max(0, len(body)-200):])
	}
	if got := a.executions(); got != before {
		t.Errorf("%d queries ran", got-before)
	}
}

// Whoever is signed in at the browser of a visitor makes no difference.
func TestPublicPagesIgnoreTheSession(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.allowLinks()
	link, _ := s.editor.share(s.dashboardID, object{})
	s.grant(s.people, s.editor, access.None)
	seen := func() string {
		dashboard, cards := link.cards()
		ran := link.run(dashboard, cards[0], nil).want(http.StatusOK)
		for _, header := range []string{"Set-Cookie", "Access-Control-Allow-Origin", "Access-Control-Allow-Credentials"} {
			if ran.header.Get(header) != "" {
				t.Errorf("the answer has %s", header)
			}
		}
		if ran.header.Get("X-Robots-Tag") != "noindex, nofollow" || ran.header.Get("Cache-Control") != "no-store" {
			t.Errorf("the headers are %v", ran.header)
		}
		return fmt.Sprint(dashboard, ran.body[strings.Index(ran.body, `{"columns"`):])
	}
	before := seen()
	last := scan[time.Time](t, s.metadata, "SELECT last_seen_at FROM plotgres.sessions WHERE user_id = $1", s.admin.id)
	s.exec("UPDATE plotgres.sessions SET last_seen_at = $1", last.Add(-time.Hour))
	for _, cookie := range []string{s.admin.cookie, "wrong"} {
		link.header = http.Header{"Cookie": {"__Host-plotgres_session=" + cookie}, "Plotgres-User-Id": {s.admin.id}}
		if got := seen(); got != before {
			t.Errorf("with a session it is %s, without %s", got, before)
		}
	}
	if got := scan[time.Time](t, s.metadata, "SELECT last_seen_at FROM plotgres.sessions WHERE user_id = $1", s.admin.id); !got.Equal(last.Add(-time.Hour)) {
		t.Error("the session was used")
	}

	// Scripts of other sites cannot use a link either, also not of those that may show it.
	s.admin.send("PUT", "/api/sharing", object{"embed_origins": []string{"https://app.example"}}).want(http.StatusOK)
	dashboard, cards := link.cards()
	for _, header := range []http.Header{{"Origin": {"https://app.example"}}, {"Sec-Fetch-Site": {"cross-site"}, "Origin": {"null"}}} {
		link.header = header
		link.run(dashboard, cards[0], nil).wantError(http.StatusForbidden, "cross_origin")
		if got := link.open(); got.header.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("another site can read %v", got.header)
		}
		if got := link.send("OPTIONS", "/api/public/dashboard", nil); got.status != http.StatusMethodNotAllowed || got.header.Get("Access-Control-Allow-Headers") != "" {
			t.Errorf("another site may ask: %d %v", got.status, got.header)
		}
	}
}

func TestWhoMakesAndSeesLinks(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.allowLinks()
	path := "/api/dashboards/" + s.dashboardID + "/share-links"
	viewer, other := s.person("Viewer", server.RoleViewer), s.person("Other", server.RoleEditor)
	s.grant(s.orders, viewer, access.View)
	s.grant(s.people, viewer, access.View)
	s.grant(s.orders, other, access.SQL)
	viewer.send("POST", path, object{}).wantError(http.StatusForbidden, "forbidden")
	viewer.send("GET", path, nil).wantError(http.StatusForbidden, "forbidden")
	// They see one of the two connections.
	other.send("POST", path, object{}).wantError(http.StatusUnprocessableEntity, "share_no_access")
	other.send("POST", path, object{"card_id": s.hidCard}).wantError(http.StatusUnprocessableEntity, "share_no_access")
	theirs, _ := other.share(s.dashboardID, object{"card_id": s.orderCard})
	theirs.only().want(http.StatusOK)

	_, id := s.editor.share(s.dashboardID, object{"expires_in_days": 7})
	for _, body := range []object{{"expires_in_days": 0}, {"expires_in_days": -1}, {"expires_in_days": 100_000}, {"card_id": "x"}, {"card_id": s.question}, {"token": "mine"}} {
		if got := s.editor.send("POST", path, body); got.status != http.StatusUnprocessableEntity && got.status != http.StatusBadRequest {
			t.Errorf("%v: %d %s", body, got.status, got.body)
		}
	}
	s.editor.send("POST", "/api/dashboards/"+s.question+"/share-links", object{}).wantError(http.StatusNotFound, "not_found")

	links := func(p *person) int {
		return len(p.send("GET", path, nil).want(http.StatusOK).decode()["links"].([]any))
	}
	if links(s.editor) != 1 || links(other) != 1 || links(s.admin) != 2 {
		t.Error("someone sees the link of another person")
	}
	if got := other.send("GET", path, nil).decode(); got["public"] != true {
		t.Errorf("an editor does not learn that the dashboard is public: %v", got)
	}
	other.send("GET", "/api/share-links", nil).wantError(http.StatusForbidden, "forbidden")
	other.send("DELETE", "/api/share-links/"+id, nil).wantError(http.StatusNotFound, "not_found")
	if got := s.admin.send("GET", "/api/share-links", nil).want(http.StatusOK).decode()["links"].([]any); len(got) != 2 {
		t.Errorf("an administrator sees %v", got)
	}
	s.admin.send("DELETE", "/api/share-links/"+id, nil).want(http.StatusNoContent)
	s.admin.send("DELETE", "/api/share-links/"+id, nil).wantError(http.StatusNotFound, "not_found")

	// So is a question that the dashboard shows.
	s.admin.send("PUT", "/api/questions/"+s.question, questionOn(s.orders, "SELECT 1", "name", "New", "version", 1)).want(http.StatusOK)
	// What visitors see from now on is a decision that the audit log has.
	s.admin.send("PUT", "/api/dashboards/"+s.dashboardID, object{"name": "Sales", "version": 1, "cards": []object{}}).want(http.StatusOK)
	var actions []string
	for _, event := range s.admin.events("?kind=sharing") {
		actions = append(actions, event["action"].(string))
	}
	if got := strings.Join(actions, " "); got != "public_dashboard_changed public_dashboard_changed share_link_revoked share_link_created share_link_created public_links_changed" {
		t.Errorf("the audit log has %s", got)
	}
}

func TestQueriesOfVisitorsInTheHistory(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.allowLinks()
	link, id := s.editor.share(s.dashboardID, object{})
	link.only().want(http.StatusOK)
	s.editor.send("DELETE", "/api/share-links/"+id, nil).want(http.StatusNoContent)
	if got := s.editor.history("/api/executions"); len(got) != 0 {
		t.Errorf("it looks as if the maker of the link ran %v", got)
	}
	got := s.admin.history("/api/executions/all")
	if len(got) != 1 || got[0]["public"] != true || got[0]["user"].(object)["id"] != s.editor.id {
		t.Errorf("administrators see %v", got)
	}
}

func TestLinksAreListedInPages(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	for range 2 {
		dashboard := a.dashboard(object{"kind": "text", "body": "A text", "x": 0, "y": 0, "width": 1, "height": 1})["id"].(string)
		for range 50 {
			a.admin.share(dashboard, object{})
		}
		a.admin.send("POST", "/api/dashboards/"+dashboard+"/share-links", object{}).wantError(http.StatusUnprocessableEntity, "too_many_links")
	}
	seen, path := map[string]bool{}, "/api/share-links"
	for pages := 1; ; pages++ {
		page := a.admin.send("GET", path, nil).want(http.StatusOK).decode()
		for _, link := range page["links"].([]any) {
			seen[link.(object)["id"].(string)] = true
		}
		next, more := page["next_before"].(string)
		if !more {
			if pages != 2 || len(seen) != 100 {
				t.Errorf("%d links on %d pages", len(seen), pages)
			}
			return
		}
		path = "/api/share-links?before=" + next
	}
}

func TestSitesThatMayShowLinks(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	put := func(origins ...string) answer {
		return a.admin.send("PUT", "/api/sharing", object{"embed_origins": append([]string{}, origins...)})
	}
	put("https://B.example/", "https://a.example", "https://b.example:443").want(http.StatusOK)
	if got := a.modules.sharing.EmbedOrigins(t.Context()); !slices.Equal(got, []string{"https://b.example", "https://a.example"}) {
		t.Errorf("sites = %v", got)
	}
	for _, origin := range []string{"http://[::1]:3000", "https://my_app.example"} {
		got := put(origin)
		got.wantError(http.StatusUnprocessableEntity, "invalid_embed_origins")
		if !strings.Contains(got.body, "underscore") {
			t.Errorf("%s: %s", origin, got.body)
		}
		if _, err := a.metadata.Exec(t.Context(), "INSERT INTO plotgres.embed_origins (origin, position) VALUES ($1, 1)", origin); err == nil {
			t.Errorf("the database accepts %s", origin)
		}
	}
	for _, origin := range []string{"*", "https://*.example", "https://a.example/path", "https://a.example; script-src *", "'self'", ""} {
		put("https://a.example", origin).wantError(http.StatusUnprocessableEntity, "invalid_embed_origins")
	}
	many := make([]string, 51)
	for i := range many {
		many[i] = fmt.Sprintf("https://a%d.example", i)
	}
	put(many...).wantError(http.StatusUnprocessableEntity, "invalid_embed_origins")
	put().want(http.StatusOK)
	if got := a.modules.sharing.EmbedOrigins(t.Context()); len(got) != 0 {
		t.Errorf("sites = %v", got)
	}
}

// unread counts how much is read of a body without an end.
type unread struct{ bytes int }

func (b *unread) Read(p []byte) (int, error) {
	b.bytes += len(p)
	return copy(p, strings.Repeat("x", len(p))), nil
}

// Whoever sends something without a session is within the limits before the server reads it.
func TestNothingIsReadBeforeTheLimits(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	send := func(route server.Route) (status, read int) {
		body := &unread{}
		r := httptest.NewRequestWithContext(t.Context(), route.Method, strings.NewReplacer("{provider}", "x", "{key}", "x", "{id}", "x", "{card_id}", "x").Replace(route.Path), body)
		r.ContentLength = -1
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		a.handler.ServeHTTP(w, r)
		return w.Code, body.bytes
	}
	routes := 0
	for _, route := range a.modules.routes() {
		if route.Access != server.Public && route.Access != server.PublicLink && route.Access != server.Secret && len(route.Scopes) == 0 {
			continue
		}
		routes++
		if len(route.Scopes) > 0 { // Without a token, nothing is read at all.
			if status, read := send(route); status != http.StatusUnauthorized || read > 0 {
				t.Errorf("%s %s: %d after %d bytes", route.Method, route.Path, status, read)
			}
			continue
		}
		// The limit is reached after some attempts, and then holds for a moment.
		status, read := send(route)
		for attempts := 0; read > 0 && attempts < 500; attempts++ {
			if status, read = send(route); read > 32<<10 {
				t.Fatalf("%s %s reads %d bytes", route.Method, route.Path, read)
			}
		}
		if read > 0 || route.Method == "GET" && status != http.StatusRequestEntityTooLarge {
			t.Errorf("%s %s: %d after %d bytes", route.Method, route.Path, status, read)
		}
	}
	if routes < 10 {
		t.Errorf("only %d routes need no session", routes)
	}
}

func chartOf(kind, x string, series ...string) object {
	drawn := []object{}
	for _, column := range series {
		drawn = append(drawn, object{"column": column, "label": ""})
	}
	v := object{"type": kind, "series": drawn}
	if x != "" {
		v["x_column"] = x
	}
	return v
}

// A chart does not show every column of its question, and nobody would think that others can
// read the rest.
func TestVisitorsGetOnlyWhatTheChartDraws(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn, func(c *config.Config) { c.SchedulesPerUser = 10 })
	connection := a.connection()
	const sql = "SELECT 'hidden note' AS zebra_note, 'Jan' AS month, 'Italy' AS country, 5 AS total, 777001 AS zebra_cost"
	columns := func(body string) string {
		var line struct{ Columns []struct{ Name string } }
		for _, text := range strings.Split(body, "\n") {
			if strings.HasPrefix(text, `{"columns"`) {
				if err := json.Unmarshal([]byte(text), &line); err != nil {
					t.Fatal(err)
				}
			}
		}
		var names []string
		for _, column := range line.Columns {
			names = append(names, column.Name)
		}
		return strings.Join(names, " ")
	}
	for name, test := range map[string]struct {
		visualization object
		want          string
	}{
		"line":       {chartOf("line", "month", "total"), "month total"},
		"groups":     {with(chartOf("bar", "month", "total", "zebra_cost"), "group_column", "country"), "month country total"},
		"pie":        {with(chartOf("pie", "month", "total", "zebra_cost"), "group_column", "zebra_note"), "month total"},
		"key figure": {chartOf("kpi", "", "total", "zebra_cost"), "total"},
		"map":        {object{"type": "map", "latitude_column": "total", "longitude_column": "total", "group_column": "country", "series": []object{{"column": "month"}}}, "month country total"},
		"pivot":      {with(chartOf("pivot", "month", "total"), "group_column", "country"), "month country total"},
	} {
		question := a.question(connection, sql, "visualization", test.visualization)
		link, _ := a.admin.share(a.dashboard(cardFor(question))["id"].(string), object{})
		answers := map[string]string{"new": link.only().want(http.StatusOK).body, "recent": link.only().want(http.StatusOK).body}
		a.admin.schedule(question, daily)
		a.admin.runAt("/api/questions/"+question+"/run", object{})
		answers["stored"] = link.only().want(http.StatusOK).body
		if !strings.HasPrefix(answers["stored"], `{"stored_at"`) {
			t.Errorf("%s: the stored result is not used: %s", name, answers["stored"])
		}
		for kind, body := range answers {
			if got := columns(body); got != test.want || !strings.Contains(body, `"5"`) || !strings.Contains(body, `"row_count":1,"truncated":false}`) {
				t.Errorf("%s, %s: %s", name, kind, body)
			}
			for _, secret := range []string{"zebra", "hidden note", "777001"} {
				if strings.Contains(body, secret) {
					t.Errorf("%s, %s: a visitor can read %q in %s", name, kind, secret, body)
				}
			}
		}
		if page := link.open().want(http.StatusOK).body; strings.Contains(page, "zebra") {
			t.Errorf("%s: the page names a column that is not drawn: %s", name, page)
		}
	}
	// Cohorts draw their columns by name, whatever else the result has.
	cohorts := a.question(connection, "SELECT date '2026-01-01' AS cohort, 9 AS people_in_cohort, 0 AS periods_later, 5 AS people, 55.56 AS percent, true AS is_over, 777001 AS zebra_cost",
		"visualization", chartOf("cohort", "", "percent"))
	link, _ := a.admin.share(a.dashboard(cardFor(cohorts))["id"].(string), object{})
	if body := link.only().want(http.StatusOK).body; columns(body) != "cohort people_in_cohort periods_later people percent is_over" || strings.Contains(body, "777001") {
		t.Errorf("cohorts: %s", body)
	}

	table, _ := a.admin.share(a.dashboard(cardFor(a.question(connection, sql)))["id"].(string), object{})
	if got := table.only().want(http.StatusOK).body; columns(got) != "zebra_note month country total zebra_cost" {
		t.Errorf("a table has %s", got)
	}

	// If the chart does not fit the result, nobody can tell what it would draw.
	for name, visualization := range map[string]object{
		"a missing column": chartOf("line", "month", "gone"), "a missing axis": chartOf("line", "gone", "total"), "a text": chartOf("bar", "month", "zebra_note"),
	} {
		link, _ := a.admin.share(a.dashboard(cardFor(a.question(connection, sql, "visualization", visualization)))["id"].(string), object{})
		for range 2 { // The second one is a recent answer.
			body := link.only().want(http.StatusOK).body
			if !strings.HasSuffix(body, `{"row_count":0,"truncated":false,"error":{"code":"card_failed","message":"This card cannot be shown now."}}`+"\n") ||
				strings.Contains(body, "[") || strings.Contains(body, "zebra") {
				t.Errorf("%s: %s", name, body)
			}
		}
	}
}

// Someone who asks and does not read keeps nothing of the database from others.
func TestVisitorsWhoDoNotReadHoldNoPlace(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	connection := a.connection("max_connections", 4, "row_limit", 10_000) // One place for all visitors.
	large := a.dashboard(cardFor(a.question(connection, "SELECT repeat('x', 1000) FROM generate_series(1, 4800)")))["id"].(string)
	slow, _ := a.admin.share(large, object{})
	dashboard, cards := slow.cards()
	conn, err := new(net.Dialer).DialContext(t.Context(), "tcp", strings.TrimPrefix(a.url, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if err := conn.(*net.TCPConn).SetReadBuffer(4096); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"version":%v}`, dashboard["version"])
	_, err = fmt.Fprintf(conn, "POST /api/public/cards/%s/run HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nPlotgres-Link: %s\r\nContent-Length: %d\r\n\r\n%s",
		cards[0]["key"], slow.token, len(body), body)
	if err != nil {
		t.Fatal(err)
	}
	a.await("the end of the query", func() bool {
		return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.executions WHERE status = 'succeeded' AND share_link_id IS NOT NULL") == 1
	})
	other, _ := a.admin.share(a.dashboard(cardFor(a.question(connection, "SELECT 'mine'")))["id"].(string), object{})
	if got := other.only().want(http.StatusOK).body; !strings.Contains(got, `["mine"]`) {
		t.Errorf("another visitor gets %s", got)
	}
	// The same answer is there for those who read it.
	if got := slow.only().want(http.StatusOK).body; !strings.HasSuffix(got, `{"row_count":4800,"truncated":false}`+"\n") {
		t.Errorf("the large answer ends with %s", got[max(0, len(got)-200):])
	}
}

// What visitors cause stays small, however often they come.
func TestVisitorsAddLittleToTheHistory(t *testing.T) {
	t.Parallel()
	s := newShop(t, func(c *config.Config) { c.HistoryRows = 50 }) // 10 of them for visitors.
	s.allowLinks()
	link, _ := s.editor.share(s.dashboardID, object{})
	dashboard, cards := link.cards()
	s.admin.run(s.orders, "SELECT 'by a person'")
	for i := range 40 {
		link.run(dashboard, cards[0], object{"city": fmt.Sprint(i)}).want(http.StatusOK)
	}
	s.await("the deletion of the oldest ones", func() bool {
		return scan[int](t, s.metadata, "SELECT count(*) FROM plotgres.executions WHERE share_link_id IS NOT NULL") <= 11
	})
	if got := scan[int](t, s.metadata, "SELECT count(*) FROM plotgres.executions WHERE share_link_id IS NOT NULL AND sql IS NOT NULL"); got != 0 {
		t.Errorf("%d queries of visitors have their SQL", got)
	}
	entries := s.admin.history("/api/executions/all")
	first, last := entries[0], entries[len(entries)-1]
	if first["sql"] != nil || first["question_version"] != 1.0 || first["question"].(object)["id"] != s.question {
		t.Errorf("a query of a visitor is %v", first)
	}
	if last["sql"] != "SELECT 'by a person'" || last["question_version"] != nil {
		t.Errorf("the query of a person is %v", last)
	}
}

// Links that ended do not keep anyone from making new ones.
func TestTheLimitOfLinks(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.allowLinks()
	path := "/api/dashboards/" + s.dashboardID + "/share-links"
	refused := func(p *person, want string) {
		t.Helper()
		got := p.send("POST", path, object{})
		got.wantError(http.StatusUnprocessableEntity, "too_many_links")
		if !strings.Contains(got.body, want) {
			t.Errorf("the message is %s", got.body)
		}
	}
	other := s.person("Other", server.RoleEditor)
	s.grant(s.orders, other, access.View)
	s.grant(s.people, other, access.View)
	for range 49 {
		s.editor.share(s.dashboardID, object{"expires_in_days": 1})
	}
	_, last := s.editor.share(s.dashboardID, object{})
	refused(s.editor, "Withdraw one first")
	refused(s.admin, "Withdraw one first")
	refused(other, "other people made all")
	s.editor.send("DELETE", "/api/share-links/"+last, nil).want(http.StatusNoContent)
	other.share(s.dashboardID, object{})
	refused(other, "other people made some")
	refused(s.editor, "other people made some")

	expire := func(ago string) {
		s.exec("UPDATE plotgres.share_links SET created_at = now() - interval '30 days', expires_at = now() - $1::text::interval WHERE expires_at IS NOT NULL", ago)
	}
	count := func() int { return scan[int](t, s.metadata, "SELECT count(*) FROM plotgres.share_links") }
	expire("1 day")
	s.editor.share(s.dashboardID, object{})
	s.modules.retention.Once(t.Context())
	if got := count(); got != 51 {
		t.Errorf("%d links are left soon after most of them ended", got)
	}
	expire("8 days")
	s.modules.retention.Once(t.Context())
	if got := count(); got != 2 {
		t.Errorf("%d links are left later", got)
	}
}

// Whoever has a link of an administrator is no administrator, whatever asks for the role.
func TestVisitorsAreNobody(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	connection := a.connection() // Nobody has a grant, so only the role of the maker opens it.
	_, id := a.admin.share(a.dashboard(cardFor(a.question(connection, "SELECT 1")))["id"].(string), object{})
	maker := server.User{ID: a.admin.id, Role: server.RoleAdministrator}
	link := server.Link{ID: id, AlwaysOn: true}
	r := (&http.Request{}).WithContext(server.WithVisitor(t.Context(), maker, link))
	err := store.InTx(t.Context(), a.pool, func(tx pgx.Tx) error {
		now, err := a.modules.authentication.Recheck(tx, r)
		if err != nil {
			return err
		}
		for name, ctx := range map[string]context.Context{"at first": r.Context(), "after a check": now} {
			user := server.CurrentUser(ctx)
			if user.Role != server.RoleViewer {
				t.Errorf("%s: a visitor is %s", name, user.Role)
			}
			if level, err := access.On(ctx, tx, user, connection); err != nil || level != access.View {
				t.Errorf("%s: a visitor has %s, %v", name, level, err)
			}
			for as, user := range map[string]server.User{"as they are": user, "with the role of the maker": {ID: maker.ID, Role: maker.Role, Link: &link}} {
				if err := access.RequireAdministrator(ctx, tx, user); !errors.Is(err, server.ErrRoleTooLow) {
					t.Errorf("%s, %s: RequireAdministrator says %v", name, as, err)
				}
			}
		}
		if err := a.modules.authentication.CheckOwnSession(tx, r); !errors.Is(err, server.ErrSignInRequired) {
			t.Errorf("the session of a visitor: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// The administration of users and connections has checks of its own.
	routes := map[string]object{"PATCH /api/users/" + a.admin.id: {"name": "Visitor"}, "PUT /api/connections/" + connection: a.settings, "PATCH /api/account": {"name": "Visitor"}}
	for _, route := range a.modules.routes() {
		for request, body := range routes {
			method, path, _ := strings.Cut(request, " ")
			mux := http.NewServeMux()
			mux.Handle(route.Method+" "+route.Path, route.Handler)
			encoded, _ := json.Marshal(body)
			r := httptest.NewRequestWithContext(server.WithVisitor(t.Context(), maker, link), method, path, bytes.NewReader(encoded))
			if _, pattern := mux.Handler(r); pattern == "" {
				continue
			}
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			want := http.StatusForbidden
			if strings.HasSuffix(path, "/account") {
				want = http.StatusUnauthorized // It needs a session, and no role.
			}
			if w.Code != want {
				t.Errorf("%s as a visitor: %d %s", request, w.Code, w.Body)
			}
			delete(routes, request)
		}
	}
	if len(routes) != 0 {
		t.Errorf("not tried: %v", routes)
	}
}
