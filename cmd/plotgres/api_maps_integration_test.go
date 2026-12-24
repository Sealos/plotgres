//go:build integration

package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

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

// The site of an embed asks at its own door, as long as the token and its key work.
func TestEmbedsLearnTheServerForMaps(t *testing.T) {
	t.Parallel()
	p := newPortal(t, publicLinksOn, func(c *config.Config) {
		c.Maps = config.Maps{TilesURL: "https://tiles.example.com/{z}/{x}/{y}.png?key=zebra", Attribution: "© Example"}
	})
	ada := p.ada()
	ask := func(v *visitor, path string) answer { return v.send("GET", path, nil) }
	if got := ask(&ada.visitor, "/api/embed/map").want(http.StatusOK).body; !strings.Contains(got, "key=zebra") {
		t.Errorf("with a token: %s", got)
	}
	old := claimsFor(p.embed, object{"customer": "ada"})
	old["iat"], old["exp"] = time.Now().Unix()-600, time.Now().Unix()-300
	refused := func(what string, got answer, status int) {
		t.Helper()
		if got.status != status || strings.Contains(got.body, "zebra") {
			t.Errorf("%s: %d %s", what, got.status, got.body)
		}
	}
	link, _ := p.admin.share(p.board, object{})
	refused("a token that ended", ask(&p.site.visitorWith(p.site.header(), old).visitor, "/api/embed/map"), http.StatusUnauthorized)
	refused("a token without the signed filter", ask(&p.site.visitor(p.embed, object{}).visitor, "/api/embed/map"), http.StatusNotFound)
	refused("no token", ask(&visitor{a: p.api}, "/api/embed/map"), http.StatusNotFound)
	refused("the door for links", ask(&ada.visitor, "/api/public/map"), http.StatusNotFound)
	refused("a link at the door for tokens", ask(link, "/api/embed/map"), http.StatusNotFound)
	p.admin.send("DELETE", "/api/embedding/keys/"+p.site.id, nil).want(http.StatusNoContent)
	refused("without the key", ask(&ada.visitor, "/api/embed/map"), http.StatusNotFound)
}

// The settings of a table are about places too: a hidden one is not sent, and a file for Excel has the value of PostgreSQL.
func TestPlacesInTables(t *testing.T) {
	t.Parallel()
	testdb.NeedPostGIS(t)
	p := newPortal(t, publicLinksOn)
	p.execData("CREATE SCHEMA gis; CREATE EXTENSION postgis SCHEMA gis; GRANT USAGE ON SCHEMA gis TO PUBLIC")
	const point = "gis.ST_SetSRID(gis.ST_MakePoint(%s), 4326) AS %s"
	sql := "SELECT customer, " + fmt.Sprintf(point, "4.9, 52.37", "place") + ", " + fmt.Sprintf(point, "13.4, 52.52", "home") + " FROM embed_orders WHERE customer = {{customer}} LIMIT 1"
	shown := table(object{"column": "home", "hidden": true}, object{"column": "place", "label": "Where"})
	question := p.api.question(p.orders, sql, "parameters", []object{with(textParameters("customer")[0], "default_value", "ada")}, "visualization", shown)
	p.make(with(cardFor(question), "mappings", p.mappings[:1]))
	link, _ := p.admin.share(p.board, object{})
	ada := p.ada()
	dashboard := ada.open().want(http.StatusOK).decode()
	for what, got := range map[string]string{"an embed": ada.run(dashboard, cardsOf(dashboard)[0], object{}).want(http.StatusOK).body, "a link": link.only().want(http.StatusOK).body} {
		if !strings.Contains(got, `[4.9,52.37]`) || strings.Contains(got, "13.4") || strings.Contains(got, "home") {
			t.Errorf("%s: %s", what, got)
		}
	}
	sheet := readWorkbook(t, p.admin.send("POST", "/api/questions/"+question+"/export", object{"format": "xlsx"}))["xl/worksheets/sheet1.xml"]
	if !strings.Contains(sheet, ">Where<") || strings.Count(sheet, ">0101000020E6100000") != 1 || strings.Contains(sheet, "coordinates") {
		t.Errorf("the sheet: %s", sheet)
	}
}

// A question on another one, with a formula: only what is outside of all of it converts the places.
func TestPlacesOfAQuestionOnAnother(t *testing.T) {
	t.Parallel()
	testdb.NeedPostGIS(t)
	a := newAPI(t, publicLinksOn)
	a.execData(`CREATE SCHEMA gis; CREATE EXTENSION postgis SCHEMA gis; GRANT USAGE ON SCHEMA gis TO PUBLIC;
		CREATE TABLE shops (name text, sales int, visits int, place gis.geometry(Point, 28992));
		INSERT INTO shops VALUES ('Dam', 30, 4, gis.ST_Transform(gis.ST_SetSRID(gis.ST_MakePoint(4.9, 52.37), 4326), 28992)), ('Web', 5, 2, NULL);
		GRANT SELECT ON shops TO PUBLIC`)
	id := a.connection()
	shops := object{"source": object{"alias": "shops", "schema": "public", "table": "shops"},
		"columns": []object{column("shops", "name"), column("shops", "place"), column("shops", "sales"), column("shops", "visits")}}
	source := a.admin.build(id, shops)
	rate := object{"name": "rate", "operands": []object{column("s", "sales"), {"operator": "divide", "alias": "s", "column": "visits"}}}
	definition := object{"source": readingFrom(source), "formulas": []object{rate}, "columns": []object{column("s", "name"), column("s", "place"), {"formula": "rate"}}, "sorts": []object{{"column": 0}}}
	reader := a.admin.build(id, definition, "visualization", object{"type": "map", "x_column": "place", "size_column": "rate", "series": []object{{"column": "name"}}})
	link, _ := a.admin.share(a.dashboard(cardFor(reader))["id"].(string), object{})
	for what, got := range map[string]string{"a run": a.admin.send("POST", "/api/questions/"+reader+"/run", object{}).want(http.StatusOK).body, "a visitor": link.only().want(http.StatusOK).body} {
		if !strings.Contains(got, `["Dam","{\"type\":\"Point\",\"coordinates\":[4.9,52.37]}","7.5`) || !strings.Contains(got, `["Web",null,"2.5`) {
			t.Errorf("%s: %s", what, got)
		}
	}
	// Nothing can be calculated with a place.
	wrong := with(definition, "formulas", []object{with(rate, "operands", []object{column("s", "place"), {"operator": "add", "number": "1"}})})
	a.admin.send("POST", "/api/questions", builtOn(id, wrong)).wantError(http.StatusUnprocessableEntity, "invalid_definition")
}
