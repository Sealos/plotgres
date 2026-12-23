//go:build integration

package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/config"
)

// The places of a map are GeoJSON for everybody who looks at it, and what PostGIS writes in a file.
func TestPlacesOfPostGIS(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn)
	if scan[int](t, a.metadata, "SELECT count(*) FROM pg_available_extensions WHERE name = 'postgis'") == 0 {
		t.Skip("this PostgreSQL has no PostGIS")
	}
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
}

func TestTheServerForMapsIsKnown(t *testing.T) {
	t.Parallel()
	if got := newAPI(t).nobody().send("GET", "/api/map", nil).want(http.StatusOK).body; got != `{"tiles_url":"","attribution":""}`+"\n" {
		t.Errorf("without a server: %s", got)
	}
	a := newAPI(t, func(c *config.Config) {
		c.Maps = config.Maps{TilesURL: "https://tiles.example.com/{z}/{x}/{y}.png", Attribution: "© Example"}
	})
	if got := a.nobody().send("GET", "/api/map", nil).want(http.StatusOK).body; got != `{"tiles_url":"https://tiles.example.com/{z}/{x}/{y}.png","attribution":"© Example"}`+"\n" {
		t.Errorf("with a server: %s", got)
	}
}
