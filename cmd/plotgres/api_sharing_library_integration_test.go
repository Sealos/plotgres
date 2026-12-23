//go:build integration

package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

// What an editor files away is gone for visitors at once, and a private dashboard gets no link.
func TestPublicLinksFollowTheLibrary(t *testing.T) {
	t.Parallel()
	s := newShop(t, publicLinksOn)
	path := "/api/dashboards/" + s.dashboardID
	link, id := s.editor.share(s.dashboardID, object{})
	card, _ := s.editor.share(s.dashboardID, object{"card_id": s.orderCard})
	link.only().want(http.StatusOK)

	// The link itself, for its maker, for administrators and where it is used.
	stopped := func() any {
		t.Helper()
		for _, l := range s.admin.send("GET", "/api/share-links", nil).want(http.StatusOK).decode()["links"].([]any) {
			if l.(object)["id"] == id {
				if works := l.(object)["works"].(bool); works != (l.(object)["stopped"] == nil) {
					t.Errorf("the link is %v", l)
				}
				return l.(object)["stopped"]
			}
		}
		t.Fatal("the link is not in the list")
		return nil
	}
	usage := func(p *person) any {
		return p.send("GET", path+"/usage", nil).want(http.StatusOK).decode()["public_links"]
	}
	viewer := s.person("Viewer", server.RoleViewer)
	if stopped() != nil || usage(s.editor) != 2.0 || usage(viewer) != 0.0 {
		t.Errorf("a link that works is stopped by %v, and %v links are counted, for a viewer %v", stopped(), usage(s.editor), usage(viewer))
	}
	s.admin.send("POST", "/api/library/move", moveTo(library.Personal, ref("dashboard", s.dashboardID))).want(http.StatusNoContent)
	var kept []object
	for _, c := range cardsOf(s.dashboard) {
		kept = append(kept, keep(c))
	}
	// Nobody without an account sees what changes there, so it is no change of something public.
	s.admin.send("PUT", path, object{"name": "Sales", "version": 1, "cards": kept}).want(http.StatusOK)
	s.admin.send("PUT", "/api/questions/"+s.hiddenQuestion, questionOn(s.people, "SELECT 'salary' AS zebra", "name", "Zebra salaries", "version", 1)).want(http.StatusOK)
	if n := scan[int](t, s.metadata, "SELECT count(*) FROM plotgres.audit_events WHERE action = 'public_dashboard_changed'"); n != 0 {
		t.Errorf("%d changes of a public dashboard are recorded", n)
	}
	if stopped() != "private" || usage(s.admin) != 0.0 {
		t.Errorf("a link to a private dashboard is stopped by %v, and %v links are counted", stopped(), usage(s.admin))
	}
	s.admin.send("POST", path+"/share-links", object{}).wantError(http.StatusConflict, "private_dashboard")
	if got := s.admin.send("GET", path+"/share-links", nil).want(http.StatusOK).decode(); got["private"] != true || got["public"] != false || len(got["links"].([]any)) != 2 {
		t.Errorf("the dialog gets %v", got)
	}
	s.admin.send("POST", "/api/library/move", moveTo(library.Top, ref("dashboard", s.dashboardID))).want(http.StatusNoContent)
	s.admin.send("DELETE", path, nil).want(http.StatusNoContent)
	if stopped() != "archive" {
		t.Errorf("a link to the archive is stopped by %v", stopped())
	}
	s.editor.send("POST", path+"/share-links", object{}).wantError(http.StatusNotFound, "not_found")
	s.editor.send("GET", path+"/share-links", nil).wantError(http.StatusNotFound, "not_found")
	s.admin.send("POST", "/api/library/restore", these(ref("dashboard", s.dashboardID))).want(http.StatusNoContent)

	// A question in the archive is left out like one without access.
	s.admin.send("DELETE", "/api/questions/"+s.question, nil).want(http.StatusNoContent)
	card.open().gone("the link for a card whose question is in the archive")
	shown, cards := link.cards()
	if len(cards) != 2 || slices.ContainsFunc(cards, func(c object) bool { return c["title"] == "Orders by city" || c["kind"] == "question" && c["y"] != 0.0 }) || len(shown["filters"].([]any)) != 0 {
		t.Errorf("visitors see %v", shown)
	}
	if body := link.open().body; strings.Contains(body, "archive") {
		t.Errorf("visitors read about the archive: %s", body)
	}
	s.editor.send("POST", path+"/share-links", object{"card_id": s.orderCard}).wantError(http.StatusUnprocessableEntity, "share_nothing")
	s.admin.send("POST", "/api/library/restore", these(ref("question", s.question))).want(http.StatusNoContent)
	card.only().want(http.StatusOK)
}

// Administrators open what is private to others, but what they published before is not shown through that.
func TestALinkOfAnAdministratorShowsNothingPrivate(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	connection := a.connection()
	owner := a.sql(connection, "Owner")
	question := owner.questionIn("", connection)
	dashboard := owner.dashboardIn("", cardFor(question))
	link, _ := a.admin.share(dashboard, object{})
	shown, cards := link.cards()
	owner.send("POST", "/api/library/move", moveTo(library.Personal, ref("dashboard", dashboard), ref("question", question))).want(http.StatusNoContent)
	link.open().gone("a private dashboard")
	link.run(shown, cards[0], nil).gone("its card")
	a.admin.send("GET", "/api/dashboards/"+dashboard, nil).want(http.StatusOK)
	a.admin.send("POST", "/api/dashboards/"+dashboard+"/share-links", object{}).wantError(http.StatusConflict, "private_dashboard")
	owner.send("POST", "/api/library/move", moveTo(library.Top, ref("dashboard", dashboard), ref("question", question))).want(http.StatusNoContent)
	link.only().want(http.StatusOK)
}
