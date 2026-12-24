//go:build integration

package main

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

func (p *person) find(text string) string {
	p.a.t.Helper()
	var ids []string
	for _, item := range p.send("GET", "/api/library/search?q="+url.QueryEscape(text), nil).want(http.StatusOK).decode()["items"].([]any) {
		ids = append(ids, item.(object)["id"].(string))
	}
	return strings.Join(ids, " ")
}

func TestSearch(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.admin.send("POST", "/api/connections", with(a.settings, "name", "Warehouse-EU")).want(http.StatusCreated).id()
	hidden := a.connection()
	author := a.sql(connection, "Zora")
	question := author.send("POST", "/api/questions", questionOn(connection, "SELECT orders.total, 'it''s' FROM order_lines", "name", "Kundenwünsche per month",
		"description", "Without v1.2 returns", "tags", []string{"every day"})).want(http.StatusCreated).id()
	dashboard := author.send("POST", "/api/dashboards", object{"name": "Overview", "description": "All about orders", "tags": []string{"money"}, "cards": []any{}}).want(http.StatusCreated).id()
	secret := a.question(hidden, "SELECT 1", "name", "Hidden orders")
	private := author.send("POST", "/api/questions", questionOn(connection, "SELECT 2", "name", "Private numbers", "folder_id", library.Personal)).want(http.StatusCreated).id()

	reader := a.person("Reader", server.RoleEditor)
	a.grant(connection, reader, access.Explore)
	for text, want := range map[string]string{
		"kundenwünsche": question, "KUNDENW": question, "month kunden": question, "returns": question, "v1.2": question,
		"every day": question, "day every": question, "warehouse": question, "eu": question,
		"overview": dashboard, "money": dashboard, "zora overview": dashboard,
		// Only in the SQL, or not at all.
		"total": "", "lines": "", "nothing": "", "": "", "  ": "", "'": "", "\\": "", ":*": "", "a' | 'b": "", "&!()": "", "private": "", "hidden": "",
	} {
		if got := reader.find(text); got != want {
			t.Errorf("%q finds %s, want %s", text, got, want)
		}
	}
	for text, want := range map[string]string{
		"total": question, "orders.total": question, "order_lines": question, "it's": question, "warehouse lines": question, "private": private,
	} {
		if got := author.find(text); got != want {
			t.Errorf("with SQL, %q finds %s, want %s", text, got, want)
		}
	}
	// Without an exact result, a typing error or the middle of a word is enough.
	for text, want := range map[string]string{
		"ünsche": question, "kundenwnüsche": question, "wahrehouse": question, "overveiw": dashboard, "zoar overview": dashboard, "retruns month": question,
		// Short words and numbers have to be right, and so has at least the most of a long one.
		"mnoey": dashboard, "zor4": "", "ue": "", "undertow": "", "overveiw nothing": "",
		// Nobody learns which words there are elsewhere: these are in SQL, on another connection and private.
		"totla": "", "hiddne": "", "privaet": "", "nubmers": "",
	} {
		if got := reader.find(text); got != want {
			t.Errorf("%q finds %s, want %s", text, got, want)
		}
	}
	if got := author.find("totla") + " " + author.find("privaet"); got != question+" "+private {
		t.Errorf("the author finds %s", got)
	}
	// The name counts more than the SQL.
	if got := a.admin.find("orders"); got != strings.Join([]string{secret, dashboard, question}, " ") {
		t.Errorf("the administrator finds %s", got)
	}
	if got := a.admin.find("private"); got != "" {
		t.Errorf("the administrator finds what is private to others: %s", got)
	}
	author.send("DELETE", "/api/dashboards/"+dashboard, nil).want(http.StatusNoContent)
	if got := reader.find("overview"); got != "" {
		t.Errorf("the archive is found: %s", got)
	}
	reader.send("GET", "/api/library/search?q="+strings.Repeat("a", 201), nil).wantError(http.StatusUnprocessableEntity, "invalid_search")
	reader.send("GET", "/api/library/search?q=%ff", nil).wantError(http.StatusUnprocessableEntity, "invalid_search")
}

// The longest SQL can be saved, whatever its words are.
func TestSearchTakesLongSQL(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	var words strings.Builder
	random := rand.New(rand.NewPCG(1, 2))
	for words.Len() < 390_000 {
		fmt.Fprintf(&words, " %c%c%c", 0x4e00+random.IntN(20000), 0x4e00+random.IntN(20000), 0x4e00+random.IntN(20000))
	}
	for name, sql := range map[string]string{
		"many words": "SELECT 1 --" + string([]rune(words.String())[:99_980]), "one word": "SELECT 1 -- " + strings.Repeat("ü", 99_980), "punctuation": "SELECT 1 -- " + strings.Repeat("'\\", 49_990),
	} {
		question := a.question(connection, sql, "name", name)
		if got := a.admin.find(name); got != question {
			t.Errorf("%s: found %q", name, got)
		}
	}
}
