//go:build integration

package main

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"unicode"

	"github.com/Sealos/plotgres/internal/server"
)

func themeDocument(name string, changes ...any) object {
	return with(object{"format": "plotgres-theme", "version": 1, "name": name, "accent": "#a8d1f7", "ground": "#dfe7ee", "rail": "#14263c", "contrast": "normal"}, changes...)
}

// theme makes one and returns its id. The person uses it then.
func (p *person) theme(name string) string {
	p.a.t.Helper()
	made := p.send("POST", "/api/account/themes", themeDocument(name)).want(http.StatusCreated).decode()
	return made["chosen"].(object)["own"].(object)["id"].(string)
}

// usedTheme is what the account says: the name of a ready theme, or that of an own one after a hash.
func (p *person) usedTheme() string {
	p.a.t.Helper()
	theme := p.send("GET", "/api/account", nil).want(http.StatusOK).decode()["theme"].(object)
	if own, ok := theme["own"].(object); ok {
		return "#" + own["name"].(string)
	}
	return theme["ready"].(string)
}

func TestThemesFollowThePerson(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	ada, bo := a.person("Ada", server.RoleViewer), a.person("Bo", server.RoleEditor)
	check := func(p *person, want string) {
		t.Helper()
		if got := p.usedTheme(); got != want {
			t.Errorf("%s uses %q, want %q", p.id, got, want)
		}
	}
	choose := func(p *person, choice object) answer {
		t.Helper()
		return p.send("PUT", "/api/account/themes/chosen", choice)
	}
	check(ada, "butter")
	for _, ready := range []string{"fjord", "meadow", "lilac", "rose", "ink"} {
		choose(ada, object{"ready": ready}).want(http.StatusOK)
		check(ada, ready)
	}
	check(bo, "butter")

	sea := ada.theme("Sea")
	check(ada, "#Sea")
	check(ada.again("elsewhere"), "#Sea")
	changed := ada.send("PUT", "/api/account/themes/"+sea, themeDocument("Lake", "contrast", "high", "accent", "#ABCDEF")).want(http.StatusOK).decode()
	if own := changed["chosen"].(object)["own"].(object); own["name"] != "Lake" || own["contrast"] != "high" || own["accent"] != "#abcdef" {
		t.Errorf("the changed theme is %v", own)
	}
	if renamed := ada.send("PATCH", "/api/account", object{"name": "Ada L."}).want(http.StatusOK).decode(); renamed["theme"] == nil {
		t.Errorf("a new name forgets the theme: %v", renamed)
	}

	// Nobody sees, changes or uses that of somebody else.
	bo.send("PUT", "/api/account/themes/"+sea, themeDocument("Mine")).wantError(http.StatusNotFound, "not_found")
	bo.send("DELETE", "/api/account/themes/"+sea, nil).wantError(http.StatusNotFound, "not_found")
	choose(bo, object{"id": sea}).wantError(http.StatusNotFound, "not_found")
	if body := bo.send("GET", "/api/account/themes", nil).want(http.StatusOK).body; strings.Contains(body, "Lake") {
		t.Errorf("Bo sees %s", body)
	}
	check(bo, "butter")

	// Another theme in use stays when one is deleted. The one in use goes back to the default, and not to the ready one of before.
	land := ada.theme("Land")
	ada.send("DELETE", "/api/account/themes/"+sea, nil).want(http.StatusOK)
	check(ada, "#Land")
	choose(ada, object{"ready": "rose"}).want(http.StatusOK)
	choose(ada, object{"id": land}).want(http.StatusOK)
	after := ada.send("DELETE", "/api/account/themes/"+land, nil).want(http.StatusOK).decode()
	if after["chosen"].(object)["ready"] != "butter" || len(after["themes"].([]any)) != 0 {
		t.Errorf("after deleting all: %v", after)
	}
	check(ada, "butter")

	for _, wrong := range []object{{}, {"ready": "Fjord"}, {"ready": "css"}, {"id": "1"}, {"ready": "ink", "id": land}} {
		choose(ada, wrong).wantError(http.StatusUnprocessableEntity, "invalid_choice")
	}
}

func TestThemesAreRefused(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	ada := a.person("Ada", server.RoleViewer)
	own := ada.theme("Sea")
	for code, document := range map[string]object{
		"invalid_accent":   themeDocument("x", "accent", "red;}</style><script>"),
		"invalid_ground":   themeDocument("x", "ground", 1),
		"invalid_rail":     themeDocument("x", "rail", "#12345"),
		"invalid_name":     themeDocument("a\u0000b"),
		"invalid_contrast": themeDocument("x", "contrast", "higher"),
		"invalid_format":   themeDocument("x", "format", "css"),
		"invalid_version":  themeDocument("x", "version", 2),
		"unknown_field":    themeDocument("x", "css", "body{}"),
	} {
		ada.send("POST", "/api/account/themes", document).wantError(http.StatusUnprocessableEntity, code)
		ada.send("PUT", "/api/account/themes/"+own, document).wantError(http.StatusUnprocessableEntity, code)
	}
	// The database has nothing to add, whatever its locale takes for a space.
	for r := rune(0x80); r <= 0xffff; r++ {
		if unicode.In(r, unicode.Z, unicode.C, unicode.M) || r == 0x2800 || r == 0x3164 {
			if r >= 0xd800 && r < 0xf900 || unicode.Is(unicode.M, r) && r > 0x0400 {
				continue // Halves of characters, private ones, and more marks of the same kind.
			}
			ada.send("POST", "/api/account/themes", themeDocument(string(r))).wantError(http.StatusUnprocessableEntity, "invalid_name")
			if got := ada.send("PUT", "/api/account/themes/"+own, themeDocument(string(r)+"x"+string(r))); got.status != http.StatusOK && got.status != http.StatusUnprocessableEntity {
				t.Errorf("a name with %U: %d, %s", r, got.status, got.body)
			}
		}
	}
	ada.send("POST", "/api/account/themes", themeDocument(strings.Repeat("x", 4<<10))).wantError(http.StatusRequestEntityTooLarge, "body_too_large")
	if themes := ada.send("GET", "/api/account/themes", nil).want(http.StatusOK).decode()["themes"].([]any); len(themes) != 1 {
		t.Errorf("there are %d themes", len(themes))
	}
}

func TestAtMostTwentyThemes(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	ada, bo := a.person("Ada", server.RoleViewer), a.person("Bo", server.RoleViewer)
	for i := range 18 {
		ada.theme(fmt.Sprint(i))
	}
	var (
		wg       sync.WaitGroup
		statuses [6]int
	)
	for i := range statuses {
		wg.Go(func() { statuses[i] = ada.send("POST", "/api/account/themes", themeDocument("At once")).status })
	}
	wg.Wait()
	made := 0
	for _, status := range statuses {
		if status == http.StatusCreated {
			made++
		} else if status != http.StatusConflict {
			t.Errorf("status %d", status)
		}
	}
	if made != 2 {
		t.Errorf("%d themes were made at once, want 2", made)
	}
	ada.send("POST", "/api/account/themes", themeDocument("One more")).wantError(http.StatusConflict, "too_many_themes")
	bo.theme("First")
}
