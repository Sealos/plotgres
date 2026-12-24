//go:build integration

package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testdb"
)

// The places of a map are GeoJSON for everybody who looks at it, and what PostGIS writes in a file.
func TestPlacesOfPostGIS(t *testing.T) {
	t.Parallel()
	testdb.NeedPostGIS(t)
	a := newAPI(t, publicLinksOn, tokensOn)
	a.execData("CREATE SCHEMA gis; CREATE EXTENSION postgis SCHEMA gis; GRANT USAGE ON SCHEMA gis TO PUBLIC")
	const (
		sql     = "SELECT 'Shop' AS name, 'hidden note' AS note, gis.ST_Transform(gis.ST_SetSRID(gis.ST_MakePoint(4.9, 52.37), 4326), 28992) AS place"
		geoJSON = `{\"type\":\"Point\",\"coordinates\":[4.9,52.37]}`
	)
	question := a.question(a.connection(), sql, "visualization", object{"type": "map", "x_column": "place", "series": []object{{"column": "name"}}})
	path := "/api/questions/" + question
	isMap := func(what, body string) {
		t.Helper()
		if !strings.Contains(body, geoJSON) || !strings.Contains(body, `{"name":"place","type":"geometry"}`) {
			t.Errorf("%s: %s", what, body)
		}
	}
	isFile := func(what string, body object) {
		t.Helper()
		if got := a.admin.send("POST", path+"/export", body).want(http.StatusOK).body; !strings.Contains(got, "Shop,hidden note,0101000020407100") {
			t.Errorf("%s: %q", what, got)
		}
	}
	isMap("a run", a.admin.send("POST", path+"/run", object{}).want(http.StatusOK).body)
	isFile("an export", object{})

	dashboard := a.dashboard(cardFor(question))["id"].(string)
	link, _ := a.admin.share(dashboard, object{})
	forVisitor := link.only().want(http.StatusOK).body
	isMap("a visitor", forVisitor)
	if strings.Contains(forVisitor, "hidden") || strings.Contains(forVisitor, "note") {
		t.Errorf("a visitor can read what the map does not show: %s", forVisitor)
	}

	a.admin.schedule(question, daily)
	a.admin.runAt(path+"/run", object{})
	stored := a.admin.send("POST", path+"/run", object{"stored": true}).want(http.StatusOK).body
	if !strings.Contains(stored, `"stored":{`) {
		t.Errorf("the stored result is not used: %s", stored)
	}
	isMap("a stored result", stored)
	isFile("an export with a stored result", object{"stored": true})

	// Programs get what PostgreSQL writes. What the screen gets from then on is not that.
	token := a.admin.issue("Script", allScopes...)
	const exact = `"0101000020407100`
	for what, asked := range map[string]object{"a program": {}, "a program that accepts a stored result": {"stored": true}} {
		if got := token.send("POST", "/api/v1/questions/"+question+"/run", asked).want(http.StatusOK).body; !strings.Contains(got, exact) || !strings.Contains(got, `"stored_at":null`) {
			t.Errorf("%s: %s", what, got)
		}
	}
	stored = a.admin.send("POST", path+"/run", object{"stored": true}).want(http.StatusOK).body
	if !strings.Contains(stored, `"stored":{`) {
		t.Errorf("the result for the screen is gone: %s", stored)
	}
	isMap("a stored result after a program ran the question", stored)
	// An application with a model reads the answer itself.
	if got := token.tool("run_question", object{"id": question}); !strings.Contains(fmt.Sprint(got), "Point") || strings.Contains(fmt.Sprint(got), "0101000020") {
		t.Errorf("a tool: %+v", got)
	}
}

func TestTheServerForMapsIsKnown(t *testing.T) {
	t.Parallel()
	if got := newAPI(t).admin.send("GET", "/api/map", nil).want(http.StatusOK).body; got != `{"tiles_url":"","attribution":""}`+"\n" {
		t.Errorf("without a server: %s", got)
	}
	s := newShop(t, func(c *config.Config) {
		c.Maps = config.Maps{TilesURL: "https://tiles.example.com/{z}/{x}/{y}.png?key=zebra", Attribution: "© Example"}
	})
	const known = `{"tiles_url":"https://tiles.example.com/{z}/{x}/{y}.png?key=zebra","attribution":"© Example"}` + "\n"
	if got := s.person("Viewer", server.RoleViewer).send("GET", "/api/map", nil).want(http.StatusOK).body; got != known {
		t.Errorf("with a server: %s", got)
	}

	// The address can have a key, so it is only for people who are signed in and for visitors.
	s.allowLinks()
	link, id := s.editor.share(s.dashboardID, object{})
	if got := link.send("GET", "/api/public/map", nil).want(http.StatusOK).body; got != known {
		t.Errorf("for a visitor: %s", got)
	}
	refused := []answer{s.nobody().send("GET", "/api/map", nil), link.send("GET", "/api/map", nil), (&visitor{a: s.api, token: "x"}).send("GET", "/api/public/map", nil)}
	s.admin.send("PUT", "/api/sharing", object{"enabled": false}).want(http.StatusOK)
	refused = append(refused, link.send("GET", "/api/public/map", nil))
	s.allowLinks()
	s.editor.send("DELETE", "/api/share-links/"+id, nil).want(http.StatusNoContent)
	refused = append(refused, link.send("GET", "/api/public/map", nil))
	for i, got := range refused {
		if want := map[bool]int{true: http.StatusUnauthorized, false: http.StatusNotFound}[i < 2]; got.status != want || strings.Contains(got.body, "zebra") {
			t.Errorf("%d: %d %s", i, got.status, got.body)
		}
	}
}
