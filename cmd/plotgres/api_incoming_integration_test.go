//go:build integration

package main

import (
	"crypto/rand"
	"fmt"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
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

// behindProxy lets the tests come from several places.
func behindProxy(c *config.Config) {
	c.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
}

// eventAddress makes an address for events, and returns its identifier and its secret.
func (p *person) eventAddress(name, folder string) (id, secret string) {
	p.a.t.Helper()
	made := p.send("POST", "/api/event-addresses", object{"name": name, "folder_id": folder}).want(http.StatusCreated).decode()
	return made["address"].(object)["id"].(string), made["secret"].(string)
}

// programs counts them, so that no two come from the same place.
var programs atomic.Uint32

// program sends events with a secret, from a place of its own.
func (a *api) program(secret string) *person {
	n := programs.Add(1)
	return &person{a: a, token: secret, address: fmt.Sprintf("198.18.%d.%d", n/256, n%256)}
}

func (p *person) tell(body object) answer {
	p.a.t.Helper()
	return p.send("POST", "/api/incoming-events", body)
}

func (a *api) folder(name, parent string) string {
	a.t.Helper()
	return a.admin.send("POST", "/api/folders", object{"name": name + " " + rand.Text(), "parent_id": parent}).want(http.StatusCreated).id()
}

// written returns the events of a list, by their names.
func (p *person) written() map[string]object {
	p.a.t.Helper()
	found := map[string]object{}
	for _, e := range p.send("GET", "/api/events", nil).want(http.StatusOK).decode()["events"].([]any) {
		found[e.(object)["name"].(string)] = e.(object)
	}
	return found
}

func TestProgramsSendEvents(t *testing.T) {
	t.Parallel()
	a := newAPI(t, behindProxy)
	editor, viewer := a.person("Editor", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	shop := a.folder("Shop", library.Top)
	id, secret := editor.eventAddress(" Deployments ", shop)
	program := a.program(secret)

	if got := program.tell(object{"name": " Release 2.4 ", "id": "2.4", "description": "Faster"}).want(http.StatusNoContent); got.body != "" {
		t.Errorf("the answer is %s", got.body)
	}
	first := viewer.written()["Release 2.4"]
	if first == nil || first["at"] == nil || first["folder_id"] != shop || first["by_program"] != true || first["author"].(object)["name"] != "Deployments" || first["outside"] != false {
		t.Fatalf("the event is %v", first)
	}
	// Without a header, for a program that can only set an address.
	alone := &person{a: a, address: program.address}
	alone.send("POST", "/api/incoming-events/"+secret, object{"name": "Release 2.4.1", "id": "2.4"}).want(http.StatusNoContent)
	changed := viewer.written()["Release 2.4.1"]
	if changed == nil || changed["id"] != first["id"] || changed["at"] != first["at"] || changed["description"] != "Faster" {
		t.Errorf("sent again, it is %v", changed)
	}
	program.tell(object{"name": "Release 2.4.1", "id": "2.4", "description": "", "day": "2026-03-12"}).want(http.StatusNoContent)
	if changed = viewer.written()["Release 2.4.1"]; changed["day"] != "2026-03-12" || changed["at"] != nil || changed["description"] != "" {
		t.Errorf("with a day, it is %v", changed)
	}
	// Nothing changes if the same comes twice, so whoever reads it can still choose it.
	program.tell(object{"name": "Release 2.4.1", "id": "2.4", "day": "2026-03-12"}).want(http.StatusNoContent)
	if again := viewer.written()["Release 2.4.1"]; again["updated_at"] != changed["updated_at"] {
		t.Error("the same event counts as a change")
	}
	program.tell(object{"name": "Night", "at": "2026-03-12T23:30:00+01:00"}).want(http.StatusNoContent)
	program.tell(object{"name": "Night", "at": "2026-03-12T23:30:00+01:00"}).want(http.StatusNoContent)
	if at := viewer.written()["Night"]["at"]; at != "2026-03-12T22:30:00Z" && at != "2026-03-12T23:30:00+01:00" {
		t.Errorf("the time is %v", at)
	}

	listed := editor.send("GET", "/api/event-addresses", nil).want(http.StatusOK).decode()["addresses"].([]any)[0].(object)
	if listed["id"] != id || listed["state"] != "works" || listed["events"] != 3.0 || listed["last_used_at"] == nil || listed["may_replace"] != true {
		t.Errorf("the list has %v", listed)
	}

	// People go on with it as with any other event.
	editor.send("PUT", "/api/events/"+first["id"].(string), object{"name": "Release", "day": "2026-03-12", "folder_id": shop}).want(http.StatusOK)
	program.tell(object{"name": "Release 2.4.2", "id": "2.4"}).want(http.StatusNoContent)
	if _, ok := viewer.written()["Release 2.4.2"]; !ok {
		t.Error("it is not one of the address any more after somebody corrected it")
	}

	// Several at once make one event.
	var all sync.WaitGroup
	for range 8 {
		all.Go(func() { program.tell(object{"name": "Together", "id": "together"}) })
	}
	all.Wait()
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.chart_events WHERE name = 'Together'"); n != 1 {
		t.Errorf("%d events with one identifier", n)
	}
}

var ofRequest = regexp.MustCompile(`"request_id":"\w+"`)

// Whatever is wrong with a secret, the folder or the person, the answer is the same.
func TestWrongSecretsTellNothing(t *testing.T) {
	t.Parallel()
	a := newAPI(t, behindProxy)
	never := "plotgres_evt_" + rand.Text() + rand.Text()
	secrets := map[string]string{"unknown": never, "empty": "", "malformed": "plotgres_evt_x", "of an API token": "plotgres_pat_" + rand.Text() + rand.Text()}

	gone, demoted := a.person("Gone", server.RoleEditor), a.person("Demoted", server.RoleEditor)
	editor := a.person("Editor", server.RoleEditor)
	_, secrets["of somebody who is deactivated"] = gone.eventAddress("One", library.Top)
	_, secrets["of somebody who is a viewer now"] = demoted.eventAddress("Two", library.Top)
	folder := a.folder("Closed", library.Top)
	_, secrets["for a deleted folder"] = editor.eventAddress("Three", folder)
	withdrawn, secret := editor.eventAddress("Four", library.Top)
	secrets["withdrawn"] = secret
	replaced, before := editor.eventAddress("Five", library.Top)
	secrets["replaced"] = before
	a.program(before).tell(object{"name": "Before"}).want(http.StatusNoContent)
	for _, s := range []string{"of somebody who is deactivated", "of somebody who is a viewer now", "for a deleted folder", "withdrawn"} {
		a.program(secrets[s]).tell(object{"name": "Before " + s}).want(http.StatusNoContent)
	}

	a.admin.send("PATCH", "/api/users/"+gone.id, object{"active": false}).want(http.StatusOK)
	a.admin.send("PATCH", "/api/users/"+demoted.id, object{"role": "viewer"}).want(http.StatusOK)
	a.admin.send("DELETE", "/api/folders/"+folder+"?contents=move", nil).want(http.StatusNoContent)
	editor.send("DELETE", "/api/event-addresses/"+withdrawn, nil).want(http.StatusNoContent)
	now := editor.send("POST", "/api/event-addresses/"+replaced+"/secret", object{}).want(http.StatusOK).decode()["secret"].(string)
	a.program(now).tell(object{"name": "After"}).want(http.StatusNoContent)

	count := func() int { return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.chart_events") }
	events, want := count(), ""
	for name, secret := range secrets {
		// The body is not looked at, and neither is whoever is signed in at this browser.
		for _, body := range []any{object{"name": "In"}, object{"wrong": true}, "x", object{"name": strings.Repeat("x", 100_000)}} {
			for _, way := range []string{"header", "address", "with a session"} {
				if way == "address" && secret == "" {
					continue
				}
				program, path := a.program(secret), "/api/incoming-events"
				switch way {
				case "address":
					program.token, path = "", path+"/"+secret
				case "with a session":
					program.cookie, program.meant = a.admin.cookie, a.admin.id
				}
				got := program.send("POST", path, body)
				if got.status == http.StatusRequestEntityTooLarge { // The size is known before everything else.
					continue
				}
				said := fmt.Sprint(got.want(http.StatusUnauthorized).status, ofRequest.ReplaceAllString(got.body, ""), got.header["Www-Authenticate"], got.header["Retry-After"])
				if want == "" {
					want = said
				}
				if said != want {
					t.Errorf("%s, %s: %s, want %s", name, way, said, want)
				}
			}
		}
	}
	if got := count(); got != events {
		t.Errorf("%d events came with wrong secrets", got-events)
	}
	states := map[string]string{}
	for _, one := range a.admin.send("GET", "/api/event-addresses", nil).want(http.StatusOK).decode()["addresses"].([]any) {
		states[one.(object)["name"].(string)] = one.(object)["state"].(string)
	}
	if got := fmt.Sprint(states); got != "map[Five:works One:person_inactive Three:folder_deleted Two:role_too_low]" {
		t.Errorf("the list says %s", got)
	}
	// It works again with the person, but never with another folder.
	a.admin.send("PATCH", "/api/users/"+gone.id, object{"active": true}).want(http.StatusOK)
	a.program(secrets["of somebody who is deactivated"]).tell(object{"name": "Back"}).want(http.StatusNoContent)
}

// A secret that somebody found adds events to one folder and changes its own.
func TestALeakedSecretIsBoring(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn, behindProxy)
	editor := a.person("Editor", server.RoleEditor)
	shop, stock := a.folder("Shop", library.Top), a.folder("Stock", library.Top)
	_, secret := editor.eventAddress("Shop", shop)
	_, second := editor.eventAddress("Stock", stock)
	program, other := a.program(secret), a.program(second)

	// It opens nothing else. Nothing of what others can do is there.
	for _, route := range a.modules.routes() {
		if route.Access == server.Public || strings.HasPrefix(route.Path, "/api/incoming-events") {
			continue
		}
		path := regexp.MustCompile(`\{\w+\}`).ReplaceAllString(route.Path, missingID)
		if got := program.send(route.Method, path, object{}); got.status != http.StatusUnauthorized && route.Access != server.PublicLink {
			t.Errorf("%s %s answers with %d", route.Method, route.Path, got.status)
		}
	}
	for _, method := range []string{"GET", "PUT", "DELETE", "PATCH"} {
		if got := program.send(method, "/api/incoming-events", object{}); got.status != http.StatusMethodNotAllowed {
			t.Errorf("%s answers with %d", method, got.status)
		}
	}
	// Pages of other sites cannot use one.
	page := a.program(secret)
	page.header = map[string]string{"Origin": "https://evil.example.com", "Sec-Fetch-Site": "cross-site"}
	page.tell(object{"name": "In"}).wantError(http.StatusForbidden, "cross_origin")

	// The identifiers of others mean nothing.
	human := editor.event("Written", shop)
	other.tell(object{"name": "Theirs", "id": "1"}).want(http.StatusNoContent)
	program.tell(object{"name": "Mine", "id": "1"}).want(http.StatusNoContent)
	program.tell(object{"name": "Not yours", "id": human}).want(http.StatusNoContent)
	program.tell(object{"name": "Not yours either", "id": editor.written()["Theirs"]["id"]}).want(http.StatusNoContent)
	for _, body := range []object{{"name": "A", "folder_id": stock}, {"name": "A", "author": "Ada"}, {"name": "A", "outside": true}, {"name": "A", "address_id": missingID}} {
		program.tell(body).wantError(http.StatusBadRequest, "invalid_json")
	}
	now := editor.written()
	if len(now) != 5 || now["Written"] == nil || now["Theirs"]["folder_id"] != stock || now["Mine"]["folder_id"] != shop || now["Not yours"]["folder_id"] != shop {
		t.Errorf("the events are %v", now)
	}

	// What somebody moved away is not its own any more.
	moved := now["Mine"]["id"].(string)
	editor.send("PUT", "/api/events/"+moved, object{"name": "Moved", "day": "2026-03-12", "folder_id": library.Personal}).want(http.StatusOK)
	program.tell(object{"name": "Again", "id": "1"}).want(http.StatusNoContent)
	now = editor.written()
	if now["Moved"]["id"] != moved || now["Moved"]["folder_id"] != "personal" || now["Again"] == nil || now["Again"]["folder_id"] != shop {
		t.Errorf("after somebody moved one: %v", now)
	}
	if a.admin.written()["Moved"] != nil {
		t.Error("a private event is in the list of somebody else")
	}

	// Visitors see what somebody chose, and never what a program makes of it.
	connection := a.connection()
	a.grant(connection, editor, access.View)
	question := a.question(connection, perDay, "visualization", timeChart, "folder_id", shop)
	board := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "folder_id": shop, "cards": []object{cardFor(question)}}).want(http.StatusCreated).id()
	program.tell(object{"name": "Chosen", "id": "chosen", "day": "2026-03-12"}).want(http.StatusNoContent)
	chosen := editor.written()["Chosen"]["id"].(string)
	visitor, _ := editor.share(board, object{"events": []object{editor.onScreen(chosen)}})
	see := func(when, want string) {
		t.Helper()
		if got := eventsOf(visitor.send("GET", "/api/public/dashboard", nil).want(http.StatusOK).decode()); got != want {
			t.Errorf("%s, visitors see %q, want %q", when, got, want)
		}
	}
	see("at first", "Chosen")
	program.tell(object{"name": "New", "day": "2026-03-13"}).want(http.StatusNoContent)
	program.tell(object{"name": "Chosen", "id": "chosen"}).want(http.StatusNoContent)
	see("after others, and the same again", "Chosen")
	program.tell(object{"name": "Buy here", "id": "chosen"}).want(http.StatusNoContent)
	see("after a change", "")
	if n := scan[int](t, a.metadata, `SELECT count(*) FROM plotgres.audit_events e JOIN plotgres.audit_event_changes c ON c.event_id = e.id
		WHERE e.action = 'public_event_changed' AND e.target_name = 'Chosen' AND e.actor_id IS NULL AND c.new_value = 'Shop'`); n != 1 {
		t.Errorf("the log has %d changes to what visitors saw", n)
	}

	// The log also says so if one makes room.
	program.tell(object{"name": "Oldest", "id": "oldest"}).want(http.StatusNoContent)
	if _, err := a.metadata.Exec(t.Context(), "UPDATE plotgres.chart_events SET created_at = now() - interval '9 days' WHERE name = 'Oldest'"); err != nil {
		t.Fatal(err)
	}
	last, _ := editor.share(board, object{"events": []object{editor.onScreen(editor.written()["Oldest"]["id"].(string))}})
	if _, err := a.metadata.Exec(t.Context(), `INSERT INTO plotgres.chart_events (folder_id, owner_id, address_id, name, happened_on, created_at)
		SELECT folder_id, owner_id, id, 'Old', DATE '2026-01-01', now() - interval '2 days' FROM plotgres.event_addresses, generate_series(1, 500) WHERE name = 'Shop'`); err != nil {
		t.Fatal(err)
	}
	program.tell(object{"name": "Pushes"}).want(http.StatusNoContent)
	if got := eventsOf(last.send("GET", "/api/public/dashboard", nil).want(http.StatusOK).decode()); got != "" {
		t.Errorf("visitors still see %q", got)
	}
	if n := scan[int](t, a.metadata, `SELECT count(*) FROM plotgres.audit_events e JOIN plotgres.audit_event_changes c ON c.event_id = e.id
		WHERE e.action = 'public_event_changed' AND e.target_name = 'Oldest' AND e.actor_id IS NULL AND c.field = 'event_address' AND c.new_value = 'Shop'`); n != 1 {
		t.Errorf("the log has %d entries for an event that made room", n)
	}

	// Its events go with it, if somebody wants that, and nothing else.
	id := scan[string](t, a.metadata, "SELECT id::text FROM plotgres.event_addresses WHERE name = 'Shop'")
	editor.send("DELETE", "/api/event-addresses/"+id+"?events=delete", nil).want(http.StatusNoContent)
	if left := editor.written(); len(left) != 2 || left["Written"] == nil || left["Theirs"] == nil {
		t.Errorf("what is left is %v", left)
	}
}

func TestLimitsOfIncomingEvents(t *testing.T) {
	t.Parallel()
	a := newAPI(t, behindProxy)
	editor := a.person("Editor", server.RoleEditor)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := a.metadata.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(id string) int {
		t.Helper()
		return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.chart_events WHERE address_id = $1", id)
	}
	fill := func(id string, events int, age string) {
		t.Helper()
		exec(`INSERT INTO plotgres.chart_events (folder_id, owner_id, address_id, address_key, name, happened_on, created_at)
			SELECT folder_id, owner_id, id, 'old ' || n, 'Old ' || n, DATE '2090-01-01', now() - $3::interval - n * interval '1 second' FROM plotgres.event_addresses, generate_series(1, $2) n WHERE id = $1`, id, events, age)
	}

	// What does not fit.
	_, secret := editor.eventAddress("Texts", library.Top)
	program := a.program(secret)
	for _, test := range []struct {
		body object
		code string
	}{
		{object{}, "invalid_name"},
		{object{"name": " "}, "invalid_name"},
		{object{"name": strings.Repeat("x", 201)}, "invalid_name"},
		{object{"name": "Two\nlines"}, "invalid_name"},
		{object{"name": "\u202etxt.exe"}, "invalid_name"},
		{object{"name": "A\x1b[31m"}, "invalid_name"},
		{object{"name": "Rele\u200base"}, "invalid_name"},
		{object{"name": "Two\u2028lines"}, "invalid_name"},
		{object{"name": "\u3164"}, "invalid_name"},
		{object{"name": "\u200d"}, "invalid_name"},
		{object{"name": "\u00a0\u2003"}, "invalid_name"},
		{object{"name": "A", "description": "\u2066hidden"}, "invalid_description"},
		{object{"name": "A", "description": "a\x00b"}, "invalid_description"},
		{object{"name": "A", "description": strings.Repeat("x", 2001)}, "invalid_description"},
		{object{"name": "A", "id": ""}, "invalid_id"},
		{object{"name": "A", "id": strings.Repeat("x", 201)}, "invalid_id"},
		{object{"name": "A", "day": "2026-13-01"}, "invalid_time"},
		{object{"name": "A", "day": "2026-03-12", "at": "2026-03-12T10:00:00Z"}, "invalid_time"},
		{object{"name": "A", "at": "0001-01-01T00:00:00Z"}, "invalid_time"},
	} {
		program.tell(test.body).wantError(http.StatusUnprocessableEntity, test.code)
	}
	program.tell(object{"name": "A", "at": "soon"}).wantError(http.StatusBadRequest, "invalid_json")
	program.tell(object{"name": "A", "description": strings.Repeat("x", 40_000)}).wantError(http.StatusRequestEntityTooLarge, "body_too_large")
	const scotland = "\U0001f3f4\U000e0067\U000e0062\U000e0073\U000e0063\U000e0074\U000e007f"
	program.tell(object{"name": "Shop for " + scotland + " and 👩‍💻"}).want(http.StatusNoContent)
	program.tell(object{"name": "ℹ\ufe0f Maintenance tonight"}).want(http.StatusNoContent)
	program.tell(object{"name": strings.Repeat("😀", 200), "description": strings.Repeat("😀", 1998) + "\n\t"}).want(http.StatusNoContent)
	program.tell(object{"name": `<img src=x onerror=alert(1)>`, "description": "=HYPERLINK(\"https://example.com\")"}).want(http.StatusNoContent)
	if editor.written()[`<img src=x onerror=alert(1)>`] == nil {
		t.Error("a name does not stay as it was sent")
	}

	// So many new ones in a day. Changes go on, and those that somebody deleted meanwhile are only room for as many.
	daily, secret := editor.eventAddress("Daily", library.Top)
	program = a.program(secret)
	fill(daily, 99, "1 hour")
	program.tell(object{"name": "The last", "id": "last"}).want(http.StatusNoContent)
	got := program.tell(object{"name": "Too many"})
	if got.wantError(http.StatusTooManyRequests, "too_many_events"); got.header.Get("Retry-After") == "" {
		t.Error("it does not say when to come back")
	}
	program.tell(object{"name": "Changed", "id": "last"}).want(http.StatusNoContent)
	if n := count(daily); n != 100 {
		t.Errorf("the address has %d events", n)
	}

	// The oldest make room.
	full, secret := editor.eventAddress("Full", library.Top)
	fill(full, 500, "2 days")
	// What somebody moved elsewhere is not in the way, and stays.
	kept := scan[string](t, a.metadata, "SELECT id::text FROM plotgres.chart_events WHERE address_id = $1 AND address_key = 'old 499'", full)
	editor.send("PUT", "/api/events/"+kept, object{"name": "Kept", "day": "2026-03-12", "folder_id": a.folder("Elsewhere", library.Top)}).want(http.StatusOK)
	program = a.program(secret)
	program.tell(object{"name": "In its place"}).want(http.StatusNoContent)
	program = a.program(secret)
	program.tell(object{"name": "Newest"}).want(http.StatusNoContent)
	program.tell(object{"name": "Changed", "id": "old 1"}).want(http.StatusNoContent)
	if n := count(full); n != 501 {
		t.Errorf("the address keeps %d events", n)
	}
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.chart_events WHERE address_id = $1 AND address_key = 'old 500'", full); n != 0 {
		t.Error("the oldest is still there")
	}
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.chart_events WHERE id = $1 AND name = 'Kept'", kept); n != 1 {
		t.Error("what somebody moved elsewhere is gone")
	}

	// However many there are, they hide nothing that people wrote, and take nothing of what these may write.
	// One address cannot hide what another one sent, whatever days it names.
	_, quiet := editor.eventAddress("Quiet", library.Top)
	a.program(quiet).tell(object{"name": "Release of others", "day": "2026-03-12"}).want(http.StatusNoContent)
	if editor.written()["Release of others"] == nil {
		t.Error("an address hides the events of another one")
	}
	for _, name := range []string{"Flood 1", "Flood 2", "Flood 3"} {
		flood, _ := editor.eventAddress(name, library.Top)
		fill(flood, 500, "2 days")
	}
	exec("INSERT INTO plotgres.chart_events (folder_id, owner_id, name, happened_on) SELECT $1, $2, 'Of people ' || n, DATE '2020-01-01' FROM generate_series(1, 5) n", library.Top, editor.id)
	editor.send("POST", "/api/events", object{"name": "By hand", "day": "1999-01-01"}).want(http.StatusCreated)
	for _, query := range []string{"", "?folder=" + library.Top} {
		got := editor.send("GET", "/api/events"+query, nil).want(http.StatusOK).decode()
		names := []string{}
		for _, e := range got["events"].([]any) {
			names = append(names, e.(object)["name"].(string))
		}
		if len(names) != 2006 || !slices.Contains(names, "By hand") || got["more"] != false || got["more_from_programs"] != true {
			t.Errorf("%q has %d events, more is %v and %v", query, len(names), got["more"], got["more_from_programs"])
		}
	}

	// Requests of one secret, from wherever they come.
	_, secret = editor.eventAddress("Fast", library.Top)
	refused := 0
	for range 80 {
		if got := a.program(secret).tell(object{"name": "Fast", "id": "1"}); got.status == http.StatusTooManyRequests {
			refused++
			if got.header.Get("Retry-After") == "" {
				t.Fatal("it does not say when to come back")
			}
		} else {
			got.want(http.StatusNoContent)
		}
	}
	if refused == 0 || refused > 20 { // A slow machine lets a few more through.
		t.Errorf("%d of 80 requests were refused", refused)
	}
	// Requests from one place, whatever the secret. People there can still sign in.
	place := a.program("plotgres_evt_" + rand.Text() + rand.Text())
	refused = 0
	for range 160 {
		if got := place.tell(object{"name": "A"}); got.status == http.StatusTooManyRequests {
			refused++
		} else {
			got.want(http.StatusUnauthorized)
		}
	}
	if refused == 0 || refused > 40 {
		t.Errorf("%d of 160 requests were refused", refused)
	}
	place.token = secret
	place.tell(object{"name": "A"}).want(http.StatusTooManyRequests)
	(&person{a: a, address: place.address}).send("POST", "/api/session", object{"email": "nobody@example.com", "password": "wrong"}).want(http.StatusUnauthorized)

	for range 20 - 8 {
		editor.eventAddress("Another", library.Top)
	}
	editor.send("POST", "/api/event-addresses", object{"name": "One more"}).wantError(http.StatusConflict, "too_many_event_addresses")
}

// Only a hash of a secret is stored, and it is in no log.
func TestSecretsOfAddressesStaySecret(t *testing.T) {
	t.Parallel()
	a := newAPI(t, behindProxy)
	editor, colleague, viewer := a.person("Editor", server.RoleEditor), a.person("Colleague", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	id, secret := editor.eventAddress("Deployments", library.Top)
	alone := &person{a: a, address: "198.19.7.7"}
	alone.send("POST", "/api/incoming-events/"+secret, object{"name": "Release"}).want(http.StatusNoContent)
	alone.send("POST", "/api/incoming-events/"+secret, object{"name": ""}).want(http.StatusUnprocessableEntity)
	alone.send("GET", "/api/incoming-events/"+secret, nil).want(http.StatusMethodNotAllowed)
	alone.send("POST", "/api/incoming-events/"+secret+"/more", object{}).want(http.StatusNotFound)
	path := "/api/event-addresses/" + id
	next := editor.send("POST", path+"/secret", object{}).want(http.StatusOK).decode()["secret"].(string)
	if next == secret {
		t.Error("the secret is the same as before")
	}
	a.program(next).tell(object{"name": "Release"}).want(http.StatusNoContent)

	all := func(sql string, args ...any) []string {
		t.Helper()
		rows, _ := a.metadata.Query(t.Context(), sql, args...)
		found, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	everywhere := a.logs.String()
	for _, table := range all("SELECT format('%I.%I', schemaname, tablename) FROM pg_tables WHERE schemaname = $1 ORDER BY 1", testdb.Schema()) {
		everywhere += strings.Join(all("SELECT t::text FROM "+table+" t"), "\n")
	}
	if !strings.Contains(everywhere, "Deployments") || !strings.Contains(everywhere, "POST /api/incoming-events/{secret}") {
		t.Fatal("this test looks at the wrong places")
	}
	for _, p := range []*person{a.admin, editor} {
		everywhere += p.send("GET", "/api/event-addresses", nil).want(http.StatusOK).body
	}
	for _, one := range []string{secret, next} {
		if strings.Contains(everywhere, strings.TrimPrefix(one, "plotgres_evt_")) {
			t.Error("a secret is in a log, in the database or in a list")
		}
	}

	// Others learn nothing of it. An administrator sees it and can end it, but not act for its owner.
	if got := colleague.send("GET", "/api/event-addresses", nil).want(http.StatusOK).body; strings.Contains(got, "Deployments") {
		t.Errorf("a colleague sees %s", got)
	}
	colleague.send("DELETE", path, nil).want(http.StatusNotFound)
	colleague.send("POST", path+"/secret", object{}).want(http.StatusNotFound)
	viewer.send("GET", "/api/event-addresses", nil).want(http.StatusForbidden)
	a.admin.send("POST", path+"/secret", object{}).wantError(http.StatusForbidden, "not_owner")
	editor.send("POST", "/api/event-addresses", object{"name": "A", "folder_id": library.Personal}).wantError(http.StatusUnprocessableEntity, "personal_folder")
	editor.send("POST", "/api/event-addresses", object{"name": "A", "folder_id": missingID}).want(http.StatusUnprocessableEntity)
	editor.send("DELETE", path+"?events=some", nil).wantError(http.StatusUnprocessableEntity, "invalid_events")
	a.admin.send("DELETE", path, nil).want(http.StatusNoContent)
	a.program(next).tell(object{"name": "Late"}).want(http.StatusUnauthorized)
	editor.send("DELETE", path, nil).want(http.StatusNotFound)
	// The events stay, and keep the name of the address.
	if got := viewer.written()["Release"]; got == nil || got["author"].(object)["name"] != "Deployments" {
		t.Errorf("after it was withdrawn, the event is %v", got)
	}
	if got := scan[string](t, a.metadata, "SELECT string_agg(action, ' ' ORDER BY occurred_at) FROM plotgres.audit_events WHERE target_id = $1", id); got != "event_address_created event_address_replaced event_address_withdrawn" {
		t.Errorf("the log has %s", got)
	}
}

// Whoever loses the right while a request is on its way adds nothing any more.
func TestLateEventsAreNotTaken(t *testing.T) {
	t.Parallel()
	a := newAPI(t, behindProxy)
	for name, sql := range map[string]string{
		"deactivated": "UPDATE plotgres.users SET active = false WHERE id = $1",
		"a viewer":    "UPDATE plotgres.users SET role = 'viewer' WHERE id = $1",
		"withdrawn":   "UPDATE plotgres.event_addresses SET secret_hash = NULL WHERE owner_id = $1",
		"replaced":    "UPDATE plotgres.event_addresses SET secret_hash = sha256('x') WHERE owner_id = $1",
		"folder gone": "WITH gone AS (DELETE FROM plotgres.folders f USING plotgres.event_addresses a WHERE a.folder_id = f.id AND a.owner_id = $1 RETURNING f.id) SELECT count(*) FROM gone",
	} {
		editor := a.person("Editor", server.RoleEditor)
		_, secret := editor.eventAddress("Late", a.folder("Late", library.Top))
		tx, err := a.metadata.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(t.Context(), sql, editor.id); err != nil {
			t.Fatal(err)
		}
		answered := make(chan answer)
		go func() { answered <- a.program(secret).tell(object{"name": "Late " + name}) }()
		watch := connect(t, a.metadataURL)
		a.await("a request that waits", func() bool {
			return scan[int](t, watch, "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'") > 0
		})
		if err := tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := <-answered; got.status != http.StatusUnauthorized {
			t.Errorf("%s: %d %s", name, got.status, got.body)
		}
	}
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.chart_events"); n != 0 {
		t.Errorf("%d late events", n)
	}
}
