//go:build integration

package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

func embeddingOn(c *config.Config) { on := true; c.Sharing.SignedEmbedding = &on }

// site is the server of another company, with a key of Plotgres.
type site struct {
	a          *api
	id, secret string
}

func (a *api) site(name string) *site {
	a.t.Helper()
	var made object
	a.admin.withoutPassword(func() {
		made = a.admin.send("POST", "/api/embedding/keys", object{"name": name}).want(http.StatusCreated).decode()
	})
	return &site{a, made["key"].(object)["id"].(string), made["secret"].(string)}
}

// sign makes a token without a library, as the guide does.
func (s *site) sign(header, claims any) string {
	s.a.t.Helper()
	encode := func(value any) string {
		content, err := json.Marshal(value)
		if err != nil {
			s.a.t.Fatal(err)
		}
		return base64.RawURLEncoding.EncodeToString(content)
	}
	content := encode(header) + "." + encode(claims)
	mac := hmac.New(sha256.New, []byte(s.secret))
	mac.Write([]byte(content))
	return content + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *site) header() object { return object{"alg": "HS256", "typ": "JWT", "kid": s.id} }

func claimsFor(embed string, filters object) object {
	now := time.Now().Unix()
	return object{"embed": embed, "filters": filters, "iat": now, "exp": now + 300}
}

func (s *site) visitor(embed string, filters object) *embedded {
	return &embedded{visitor{a: s.a, header: http.Header{"Plotgres-Embed": {s.sign(s.header(), claimsFor(embed, filters))}}}}
}

func (s *site) visitorWith(header, claims any) *embedded {
	return &embedded{visitor{a: s.a, header: http.Header{"Plotgres-Embed": {s.sign(header, claims)}}}}
}

// embedded is a visitor with a token.
type embedded struct{ visitor }

func (v *embedded) open() answer {
	v.a.t.Helper()
	return v.send("GET", "/api/embed/dashboard", nil)
}

func (v *embedded) run(dashboard, card, filters object) answer {
	v.a.t.Helper()
	return v.send("POST", "/api/embed/cards/"+card["key"].(string)+"/run", object{"version": dashboard["version"], "filters": filters})
}

// rows returns those of the only card, one text for each.
func (v *embedded) rows(filters object) string {
	v.a.t.Helper()
	dashboard := v.open().want(http.StatusOK).decode()
	cards := cardsOf(dashboard)
	if len(cards) != 1 {
		v.a.t.Fatalf("the cards are %v", cards)
	}
	return embeddedRows(v.run(dashboard, cards[0], filters).want(http.StatusOK))
}

func embeddedRows(ran answer) string {
	var rows []string
	for _, line := range strings.Split(strings.TrimSpace(ran.body), "\n") {
		if strings.HasPrefix(line, "[") || strings.Contains(line, `"error"`) {
			rows = append(rows, line)
		}
	}
	return strings.Join(rows, " ")
}

// portal has a table with the rows of several customers, and a dashboard with a filter for the customer and one for the city.
type portal struct {
	*shop
	site              *site
	question, board   string
	customer, city    string // filters
	embed             string
	filters, mappings []object
	count             int
}

const customerRows = "SELECT item FROM embed_orders WHERE customer = {{customer}} [[ AND city = {{city}} ]] ORDER BY item"

func newPortal(t *testing.T, change ...func(*config.Config)) *portal {
	t.Helper()
	p := &portal{shop: newShop(t, append([]func(*config.Config){embeddingOn}, change...)...)}
	p.execData(`CREATE TABLE embed_orders (customer text, city text, item text);
		INSERT INTO embed_orders VALUES ('ada', 'Oslo', 'a1'), ('ada', 'Rome', 'a2'), ('bob', 'Oslo', 'b1'), ('bob', 'Paris', 'b2');
		GRANT SELECT ON embed_orders TO PUBLIC`)
	p.filters = []object{{"name": "customer", "label": "Customer", "type": "text"}, {"name": "city", "label": "City", "type": "text"}}
	p.mappings = []object{{"parameter": "customer", "filter": "customer"}, {"parameter": "city", "filter": "city"}}
	p.question = p.sql(customerRows)
	p.site = p.api.site("Portal")
	p.make(with(cardFor(p.question), "mappings", p.mappings))
	return p
}

func textParameters(names ...string) (declared []object) {
	for _, name := range names {
		declared = append(declared, object{"name": name, "label": "", "type": "text", "default_value": nil, "required": false})
	}
	return declared
}

func (p *portal) sql(sql string) string {
	p.t.Helper()
	p.count++
	return p.api.question(p.orders, sql, "name", fmt.Sprintf("Items %d", p.count), "parameters", textParameters("customer", "city"))
}

// make creates a dashboard with these cards, and embeds it with a signed customer and an open city.
func (p *portal) make(cards ...object) {
	p.t.Helper()
	made := p.admin.send("POST", "/api/dashboards", object{"name": "Items", "filters": p.filters, "cards": cards}).want(http.StatusCreated).decode()
	p.board = made["id"].(string)
	for _, f := range made["filters"].([]any) {
		switch f := f.(object); f["name"] {
		case "customer":
			p.customer = f["id"].(string)
		case "city":
			p.city = f["id"].(string)
		}
	}
	p.embed = p.save(p.editor, object{"signed": []string{p.customer}, "open": []string{p.city}}).want(http.StatusOK).decode()["embed"].(object)["id"].(string)
}

func (p *portal) save(who *person, body object) answer {
	p.t.Helper()
	return who.send("PUT", "/api/dashboards/"+p.board+"/embed", body)
}

// edit changes the dashboard as an administrator.
func (p *portal) edit(change func(board object)) {
	p.t.Helper()
	board := p.admin.send("GET", "/api/dashboards/"+p.board, nil).want(http.StatusOK).decode()
	var known []any
	for _, f := range board["filters"].([]any) {
		known = append(known, f.(object)["id"])
		delete(f.(object), "locked")
	}
	cards := []object{}
	for _, c := range cardsOf(board) {
		cards = append(cards, object{"id": c["id"], "x": c["x"], "y": c["y"], "width": c["width"], "height": c["height"], "mappings": c["mappings"]})
	}
	next := object{"name": board["name"], "version": board["version"], "filters": board["filters"], "known_filters": known, "cards": cards}
	change(next)
	p.admin.send("PUT", "/api/dashboards/"+p.board, next).want(http.StatusOK)
}

func (p *portal) ada() *embedded { return p.site.visitor(p.embed, object{"customer": "ada"}) }

func TestEachCustomerSeesOnlyTheirRows(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	ada, bob := p.ada(), p.site.visitor(p.embed, object{"customer": "bob"})
	for range 2 { // The second time, the answers are in memory.
		if got := ada.rows(nil); got != `["a1"] ["a2"]` {
			t.Errorf("Ada sees %s", got)
		}
		if got := bob.rows(nil); got != `["b1"] ["b2"]` {
			t.Errorf("Bob sees %s", got)
		}
		if got := bob.rows(object{"city": "Oslo"}); got != `["b1"]` {
			t.Errorf("in Oslo, Bob sees %s", got)
		}
	}
	dashboard := ada.open().want(http.StatusOK)
	if filters := dashboard.decode()["filters"].([]any); len(filters) != 1 || filters[0].(object)["name"] != "city" {
		t.Errorf("Ada can change %v", filters)
	}
	if strings.Contains(strings.ToLower(dashboard.body), "customer") || strings.Contains(dashboard.body, p.customer) {
		t.Errorf("Ada learns of the signed filter: %s", dashboard.body)
	}
	if got := p.site.visitor(p.embed, object{"customer": []string{"nobody"}}).rows(nil); got != "" {
		t.Errorf("nobody sees %s", got)
	}
}

// Nothing in a request wins over what is signed.
func TestAttackSetASignedFilter(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	ada := p.ada()
	dashboard := ada.open().want(http.StatusOK).decode()
	card := cardsOf(dashboard)[0]
	unknown := ada.run(dashboard, card, object{"zebra": "bob"})
	for _, filters := range []object{{"customer": "bob"}, {"customer": ""}, {"customer": nil}, {"customer": []string{}}, {"customer": []string{"ada", "bob"}}, {"customer": "ada"},
		{p.customer: "bob"}, {"Customer": "bob"}} {
		got := ada.run(dashboard, card, filters)
		if got.status == http.StatusOK || strings.Contains(got.body, "b1") {
			t.Errorf("%v: %d %s", filters, got.status, got.body)
		}
		// Nor does the answer tell that there is such a filter.
		if got.status != unknown.status || got.decode()["error"].(object)["message"] != unknown.decode()["error"].(object)["message"] {
			t.Errorf("%v: %s, and for no filter %s", filters, got.body, unknown.body)
		}
	}
	if got := ada.send("POST", "/api/embed/cards/"+card["key"].(string)+"/run?customer=bob", object{"version": 1, "filters": object{}}); embeddedRows(got) != `["a1"] ["a2"]` {
		t.Errorf("with a value in the address: %s", got.body)
	}
	ada.send("POST", "/api/embed/cards/"+card["key"].(string)+"/run", object{"version": 1, "filters": object{}, "signed": object{"customer": "bob"}}).want(http.StatusBadRequest)
}

// An optional part disappears if one of its parameters has no value, and a condition with it.
func TestAttackEmptyAnOptionalPart(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	for _, sql := range []string{
		"SELECT item FROM embed_orders WHERE true [[ AND customer = {{customer}} AND city = {{city}} ]]",
		"SELECT item FROM embed_orders WHERE customer = {{customer}} UNION ALL SELECT item FROM embed_orders WHERE true [[ AND customer = {{customer}} AND city = {{city}} ]]",
	} {
		card := with(cardFor(p.sql(sql)), "mappings", p.mappings)
		made := p.admin.send("POST", "/api/dashboards", object{"name": "Optional", "filters": p.filters, "cards": []object{card}}).want(http.StatusCreated).decode()
		signed := made["filters"].([]any)[0].(object)["id"]
		got := p.editor.send("PUT", "/api/dashboards/"+made["id"].(string)+"/embed", object{"signed": []any{signed}})
		got.wantError(http.StatusUnprocessableEntity, "cards_not_filtered")
	}
	// The same if the question becomes like that later, also for a page that is open.
	ada := p.ada()
	dashboard := ada.open().want(http.StatusOK).decode()
	p.setSQL(p.question, "SELECT item FROM embed_orders WHERE true [[ AND customer = {{customer}} AND city = {{city}} ]]")
	if got := ada.run(dashboard, cardsOf(dashboard)[0], nil); got.status == http.StatusOK || strings.Contains(got.body, "b1") {
		t.Errorf("without a city: %d %s", got.status, got.body)
	}
	ada.open().gone("the only card is not always filtered")
	if left := p.leftOut(); len(left) != 1 {
		t.Errorf("the editor reads %v", left)
	}
}

func (p *portal) setSQL(question, sql string) {
	p.t.Helper()
	q := p.admin.send("GET", "/api/questions/"+question, nil).want(http.StatusOK).decode()
	p.admin.send("PUT", "/api/questions/"+question, questionOn(p.orders, sql, "name", q["name"], "parameters", textParameters("customer", "city"), "version", q["version"])).want(http.StatusOK)
}

func (p *portal) leftOut() []any {
	p.t.Helper()
	return p.editor.send("GET", "/api/dashboards/"+p.board+"/embed", nil).want(http.StatusOK).decode()["embed"].(object)["left_out"].([]any)
}

// A card that nobody filtered by mistake is never shown.
func TestCardsWithoutASignedFilterAreNotShown(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	everything := p.api.question(p.orders, "SELECT item FROM embed_orders", "name", "Everything")
	refused := func(cards ...object) {
		t.Helper()
		made := p.admin.send("POST", "/api/dashboards", object{"name": "Open", "filters": p.filters, "cards": cards}).want(http.StatusCreated).decode()
		got := p.editor.send("PUT", "/api/dashboards/"+made["id"].(string)+"/embed", object{"signed": []any{made["filters"].([]any)[0].(object)["id"]}})
		got.wantError(http.StatusUnprocessableEntity, "cards_not_filtered")
		if !strings.Contains(got.body, "Everything") && !strings.Contains(got.body, "Items") {
			t.Errorf("the card has no name: %s", got.body)
		}
	}
	good := with(cardFor(p.question), "mappings", p.mappings)
	refused(good, with(cardFor(everything), "y", 4))
	refused(with(cardFor(p.question), "mappings", p.mappings[1:]))

	ada := p.ada()
	only := func(what, want string) {
		t.Helper()
		if got := ada.rows(nil); got != want {
			t.Errorf("%s: %s", what, got)
		}
	}
	p.edit(func(board object) {
		board["cards"] = append(board["cards"].([]object), with(cardFor(everything), "y", 4))
	})
	only("a card was added", `["a1"] ["a2"]`)
	if left := p.leftOut(); len(left) != 1 || fmt.Sprint(left[0].(object)["filters"]) != "["+p.customer+"]" {
		t.Errorf("the editor reads %v", left)
	}
	p.edit(func(board object) { board["cards"] = board["cards"].([]object)[:1] })

	p.edit(func(board object) { board["cards"].([]object)[0]["mappings"] = p.mappings[1:] })
	ada.open().gone("the filter acts on nothing")
	p.edit(func(board object) { board["cards"].([]object)[0]["mappings"] = p.mappings })
	only("it acts again", `["a1"] ["a2"]`)

	// The question does not use the value any more.
	for _, sql := range []string{"SELECT item FROM embed_orders", "SELECT item FROM embed_orders -- {{customer}}"} {
		p.setSQL(p.question, sql)
		got := ada.open()
		if got.status == http.StatusOK {
			for _, card := range cardsOf(got.decode()) {
				if ran := ada.run(got.decode(), card, nil); ran.status == http.StatusOK || strings.Contains(ran.body, "b1") {
					t.Errorf("%s: %s", sql, ran.body)
				}
			}
		}
	}
}

func TestSignedFiltersThatChange(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	ada := p.ada()
	p.edit(func(board object) {
		board["filters"].([]any)[0].(object)["name"] = "client"
		p.rename(board, "customer", "client")
	})
	if got := ada.rows(nil); got != `["a1"] ["a2"]` {
		t.Errorf("with another name: %s", got)
	}
	// Somebody else saves it, and the other site still does not notice.
	p.save(p.admin, object{"signed": []string{p.customer}, "open": []string{p.city}}).want(http.StatusOK)
	if got := ada.rows(nil); got != `["a1"] ["a2"]` {
		t.Errorf("after it was saved again: %s", got)
	}
	// A new filter is not shown, and cannot be set.
	p.edit(func(board object) {
		board["filters"] = append(board["filters"].([]any), object{"name": "extra", "label": "Extra", "type": "text", "default_value": "secret default"})
	})
	if got := ada.open().want(http.StatusOK); strings.Contains(strings.ToLower(got.body), "extra") || strings.Contains(got.body, "secret default") {
		t.Errorf("the new filter can be seen: %s", got.body)
	}
	// Without the filter, the embed stops. It does not go on with one value less.
	p.edit(func(board object) {
		board["filters"] = board["filters"].([]any)[1:]
		board["cards"].([]object)[0]["mappings"] = p.mappings[1:]
	})
	ada.open().gone("the signed filter was deleted")
	p.site.visitor(p.embed, object{}).open().gone("without the deleted filter")
	embed := p.editor.send("GET", "/api/dashboards/"+p.board+"/embed", nil).want(http.StatusOK).decode()["embed"].(object)
	if embed["works"] != false {
		t.Errorf("the editor reads %v", embed)
	}
}

func (p *portal) rename(board object, from, to string) {
	for _, card := range board["cards"].([]object) {
		for _, m := range card["mappings"].([]any) {
			if m := m.(object); m["filter"] == from {
				m["filter"] = to
			}
		}
	}
}

func TestAttackForgeAToken(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	now := time.Now().Unix()
	good := func(changes ...any) object { return with(claimsFor(p.embed, object{"customer": "ada"}), changes...) }
	p.site.visitorWith(p.site.header(), good()).open().want(http.StatusOK)
	p.site.visitorWith(p.site.header(), good("sub", "x", "iss", "x", "jti", "x", "nbf", now)).open().want(http.StatusOK)

	without := func(name string) object { c := good(); delete(c, name); return c }
	for what, claims := range map[string]object{
		"no filters":          without("filters"),
		"no value":            good("filters", object{}),
		"an empty value":      good("filters", object{"customer": ""}),
		"null":                good("filters", object{"customer": nil}),
		"an empty list":       good("filters", object{"customer": []string{}}),
		"an empty text in it": good("filters", object{"customer": []any{"ada", ""}}),
		"null in it":          good("filters", object{"customer": []any{"ada", nil}}),
		"an object":           good("filters", object{"customer": object{"not": "ada"}}),
		"a list in it":        good("filters", object{"customer": []any{[]any{"ada"}}}),
		"an open filter":      good("filters", object{"customer": "ada", "city": "Oslo"}),
		"an unknown filter":   good("filters", object{"customer": "ada", "zebra": "x"}),
		"an ID for a name":    good("filters", object{p.customer: "ada"}),
		"another embed":       good("embed", p.board),
		"no embed":            without("embed"),
		"no end":              without("exp"),
		"no beginning":        without("iat"),
		"a long life":         good("iat", now, "exp", now+601),
		"a beginning later":   good("iat", now+3600, "exp", now+3900),
		"not yet":             good("nbf", now+3600),
		"another audience":    good("aud", "somebody else"),
		"a claim with a typo": good("filter", object{"customer": "ada"}),
		"a very large end":    good("exp", 1e300),
		"a very large pair":   good("iat", 1e300, "exp", 1e300),
		"a text for a time":   good("exp", "tomorrow"),
	} {
		p.site.visitorWith(p.site.header(), claims).open().gone(what)
	}
	p.site.visitorWith(p.site.header(), good("iat", now-600, "exp", now-1)).open().wantError(http.StatusUnauthorized, "embed_expired")
	// Whoever cannot sign does not even learn that it ended.
	stranger := &site{p.api, p.site.id, "plotgres_embed_guess"}
	stranger.visitorWith(p.site.header(), good("iat", now-600, "exp", now-1)).open().gone("an old token with a wrong signature")
	stranger.visitorWith(p.site.header(), good()).open().gone("a wrong signature")

	for what, header := range map[string]object{
		"none":              {"alg": "none", "kid": p.site.id},
		"another algorithm": {"alg": "HS512", "kid": p.site.id},
		"a pair of keys":    {"alg": "RS256", "kid": p.site.id},
		"no key":            {"alg": "HS256"},
		"an unknown key":    {"alg": "HS256", "kid": p.embed},
		"a path for a key":  {"alg": "HS256", "kid": "../../dev/null"},
		"a critical header": {"alg": "HS256", "kid": p.site.id, "crit": []string{"x"}, "x": 1},
		"lower case":        {"alg": "hs256", "kid": p.site.id},
	} {
		p.site.visitorWith(header, good()).open().gone(what)
	}
	token := p.site.sign(p.site.header(), good())
	parts := strings.Split(token, ".")
	other := strings.Split(p.site.sign(p.site.header(), good("filters", object{"customer": "bob"})), ".")
	for what, text := range map[string]string{
		"nothing":             "",
		"no signature":        parts[0] + "." + parts[1] + ".",
		"two parts":           parts[0] + "." + parts[1],
		"the content of Bob":  parts[0] + "." + other[1] + "." + parts[2],
		"a changed signature": parts[0] + "." + parts[1] + "." + other[2],
		"something after it":  token + ".x",
		"a very long one":     token + strings.Repeat("A", 9000),
		"spaces":              " " + parts[0] + " . " + parts[1],
	} {
		(&embedded{visitor{a: p.api, header: http.Header{"Plotgres-Embed": {text}}}}).open().gone(what)
	}
	// The log tells whoever builds the site what is wrong, and never has a token.
	if logs := p.logs.String(); !strings.Contains(logs, "no value for the signed filters") || strings.Contains(logs, parts[2]) || strings.Contains(logs, p.site.secret) {
		t.Error("the log does not say why, or says too much")
	}
}

func TestAttackUseATokenElsewhere(t *testing.T) {
	t.Parallel()
	p := newPortal(t, publicLinksOn)
	first, firstBoard := p.embed, p.board
	ada := p.ada()
	dashboard := ada.open().want(http.StatusOK).decode()
	card := cardsOf(dashboard)[0]
	p.make(with(cardFor(p.sql(customerRows)), "mappings", p.mappings))
	other := p.ada()
	otherBoard := other.open().want(http.StatusOK).decode()
	ada.run(dashboard, cardsOf(otherBoard)[0], nil).gone("a card of another embed")
	if card["key"] == cardsOf(otherBoard)[0]["key"] {
		t.Error("two embeds have the same key for a card")
	}

	token := ada.header.Get("Plotgres-Embed")
	for _, header := range []string{"Plotgres-Link", "Authorization", "Cookie"} {
		v := &visitor{a: p.api, token: token, header: http.Header{header: {token}}}
		v.open().gone("as a public link in " + header)
		(&embedded{*v}).open().gone("an embed in " + header)
	}
	link, _ := p.editor.share(firstBoard, object{})
	(&embedded{visitor{a: p.api, header: http.Header{"Plotgres-Embed": {link.token}}}}).open().gone("a public link as a token")
	for _, path := range []string{"/api/dashboards/" + firstBoard, "/api/dashboards/" + firstBoard + "/embed", "/api/account", "/api/embedding"} {
		if got := ada.send("GET", path, nil); got.status != http.StatusUnauthorized {
			t.Errorf("%s: %d", path, got.status)
		}
	}
	if first == p.embed {
		t.Error("two dashboards have one embed")
	}
}

// Lists have the names of others, unless the signed value narrows them.
func TestListsOfEmbeds(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	ask := func(v *embedded, name string, body object) answer {
		return v.send("POST", "/api/embed/filters/"+name+"/choices", body)
	}
	set := func(choices object) {
		t.Helper()
		p.edit(func(board object) {
			for _, f := range board["filters"].([]any) {
				if f := f.(object); f["name"] == "city" {
					f["choices"] = choices
				}
			}
		})
	}
	column := object{"from": "column", "connection_id": p.orders, "schema": "public", "table": "embed_orders", "value_column": "city", "only": true}
	ada := p.ada()
	hidden := func(what string) {
		t.Helper()
		if got := ada.open().want(http.StatusOK); strings.Contains(got.body, "choices") || strings.Contains(got.body, "fixed") {
			t.Errorf("%s: %s", what, got.body)
		}
		if got := ask(ada, "city", object{}); got.status == http.StatusOK || strings.Contains(got.body, "Paris") {
			t.Errorf("%s: %s", what, got.body)
		}
		// Whether the value is in a list tells nothing either.
		if got := ada.rows(object{"city": "Atlantis"}); got != "" {
			t.Errorf("%s: a value that is in no list gives %s", what, got)
		}
		if got := ada.rows(object{"city": "Paris"}); got != "" {
			t.Errorf("%s: a value of somebody else gives %s", what, got)
		}
	}
	set(column)
	hidden("a list of all")
	set(object{"from": "values", "values": []object{{"value": "Paris", "label": "Bob in Paris"}}})
	hidden("a list by hand")
	set(object{"from": "values", "only": true, "values": []object{{"value": "Oslo", "label": ""}}})
	hidden("a list by hand that takes nothing else")
	if got := ada.rows(object{"city": "Rome"}); got != `["a2"]` {
		t.Errorf("a value that is not in the list gives %s", got)
	}

	set(with(column, "depends_on", []object{{"on": "customer", "target": "customer"}}))
	if got := ask(ada, "city", object{}).want(http.StatusOK); !strings.Contains(got.body, "Oslo") || !strings.Contains(got.body, "Rome") || strings.Contains(got.body, "Paris") {
		t.Errorf("Ada can choose from %s", got.body)
	}
	if got := ask(ada, "city", object{"search": "Par", "selected": []string{"Paris"}}).want(http.StatusOK); strings.Contains(got.body, "Paris") {
		t.Errorf("Ada finds %s", got.body)
	}
	for _, filters := range []object{{"customer": "bob"}, {"customer": ""}} {
		if got := ask(ada, "city", object{"filters": filters}); got.status == http.StatusOK {
			t.Errorf("%v: %s", filters, got.body)
		}
	}
	if got := ask(p.site.visitor(p.embed, object{"customer": "bob"}), "city", object{}).want(http.StatusOK); !strings.Contains(got.body, "Paris") || strings.Contains(got.body, "Rome") {
		t.Errorf("Bob can choose from %s", got.body)
	}
	if got := ada.open().want(http.StatusOK); !strings.Contains(got.body, "choices") || strings.Contains(got.body, "customer") {
		t.Errorf("the page of Ada has %s", got.body)
	}

	// The list of a question loses its condition in the same way as a card.
	source := func(sql string) object {
		return object{"from": "question", "question_id": p.sql(sql), "depends_on": []object{{"on": "customer", "target": "customer"}}}
	}
	set(source("SELECT city FROM embed_orders WHERE customer = {{customer}}"))
	if got := ask(ada, "city", object{}).want(http.StatusOK); !strings.Contains(got.body, "Rome") || strings.Contains(got.body, "Paris") {
		t.Errorf("Ada can choose from %s", got.body)
	}
	// Another filter for the same parameter would win over the signed value.
	twice := source("SELECT city FROM embed_orders WHERE customer = {{customer}}")
	p.edit(func(board object) {
		board["filters"] = append(board["filters"].([]any), object{"name": "other", "label": "", "type": "text"})
	})
	filters := p.admin.send("GET", "/api/dashboards/"+p.board, nil).want(http.StatusOK).decode()["filters"].([]any)
	p.save(p.editor, object{"signed": []string{p.customer}, "open": []any{p.city, filters[2].(object)["id"]}}).want(http.StatusOK)
	twice["depends_on"] = []object{{"on": "customer", "target": "customer"}, {"on": "other", "target": "customer"}}
	set(twice)
	for _, filters := range []object{{"other": "bob"}, {}} {
		if got := ask(ada, "city", object{"filters": filters}); got.status == http.StatusOK || strings.Contains(got.body, "Paris") {
			t.Errorf("with another value for the parameter: %s", got.body)
		}
	}
	set(source("SELECT city FROM embed_orders WHERE true [[ AND customer = {{customer}} AND city <> {{city}} ]]"))
	if got := ask(ada, "city", object{}); got.status == http.StatusOK || strings.Contains(got.body, "Paris") {
		t.Errorf("without the condition: %s", got.body)
	}
	for _, name := range []string{"customer", "zebra"} {
		if got := ask(ada, name, object{}); got.status == http.StatusOK {
			t.Errorf("the list of %s: %s", name, got.body)
		}
	}
}

// A parameter can have a list of its own, and a list can come from a question that reads another one. Visitors learn nothing of
// either, and whoever changes the question behind it learns which filter needs it.
func TestListsBehindAnEmbed(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	cities := object{"source": embedOrders, "columns": []object{column("o", "city")}}
	source := p.admin.build(p.orders, cities, "name", "Source")
	reader := p.admin.build(p.orders, object{"source": readingFrom(source), "columns": []object{column("s", "city")}}, "name", "Reader")
	declared := textParameters("customer", "city")
	declared[1]["choices"] = object{"from": "values", "only": true, "values": []object{{"value": "Oslo", "label": ""}}}
	question := p.api.question(p.orders, customerRows, "name", "Strict", "parameters", declared)
	p.filters[1]["choices"] = object{"from": "question", "question_id": reader, "only": true}
	p.make(with(cardFor(question), "mappings", p.mappings))

	ada := p.ada()
	dashboard := ada.open().want(http.StatusOK)
	if strings.Contains(dashboard.body, "fixed") || strings.Contains(dashboard.body, "choices") {
		t.Errorf("the page has %s", dashboard.body)
	}
	for city, want := range map[string]string{"Oslo": `["a1"]`, "Rome": `["a2"]`, "Paris": "", "Atlantis": ""} {
		if got := ada.rows(object{"city": city}); got != want {
			t.Errorf("%s gives %s", city, got)
		}
	}
	// A public link of the same dashboard keeps the default.
	p.allowLinks()
	link, _ := p.admin.share(p.board, object{})
	shown, cards := link.cards()
	for _, city := range []string{"Oslo", "Atlantis"} {
		link.run(shown, cards[0], object{"city": city}).wantError(http.StatusUnprocessableEntity, "filter_fixed")
	}

	uses := func(who *person, question string) (names []string) {
		for _, one := range who.send("GET", "/api/questions/"+question+"/usage", nil).want(http.StatusOK).decode()["filters"].([]any) {
			names = append(names, fmt.Sprint(one.(object)["name"], " on ", one.(object)["dashboard"].(object)["name"]))
		}
		return names
	}
	colleague := p.api.sql(p.orders, "Colleague")
	for _, id := range []string{source, reader} {
		for _, who := range []*person{p.admin, colleague} {
			if got := uses(who, id); !slices.Equal(got, []string{"City on Items"}) {
				t.Errorf("the list is used by %v", got)
			}
		}
	}
	p.admin.send("PUT", "/api/questions/"+source, builtOn(p.orders, with(cities, "row_limit", 3), "name", "Source", "version", 1)).want(http.StatusOK)
	for _, action := range []string{"embedded_dashboard_changed", "public_dashboard_changed"} {
		if events := p.admin.events("?kind=sharing"); !slices.ContainsFunc(events, func(e object) bool {
			return e["action"] == action && strings.Contains(fmt.Sprint(e["changes"]), "Source")
		}) {
			t.Errorf("%s is not in the audit log: %v", action, events)
		}
	}
	// Whoever may not know the question between them does not learn that there is one.
	p.exec("UPDATE plotgres.questions SET folder_id = NULL, owner_id = created_by WHERE id = $1", reader)
	if got := uses(colleague, source); len(got) > 0 {
		t.Errorf("a colleague learns of %v", got)
	}
}

// What visitors see stops with each thing that it needs, also what is running.
func TestWhatStopsAnEmbed(t *testing.T) {
	t.Parallel()
	for what, stop := range map[string]func(p *portal){
		"the key was deleted": func(p *portal) {
			p.admin.send("DELETE", "/api/embedding/keys/"+p.site.id, nil).want(http.StatusNoContent)
		},
		"it was removed": func(p *portal) {
			p.editor.send("DELETE", "/api/dashboards/"+p.board+"/embed", nil).want(http.StatusNoContent)
		},
		"who saved it left": func(p *portal) {
			p.admin.send("PATCH", "/api/users/"+p.editor.id, object{"active": false}).want(http.StatusOK)
		},
		"they became a viewer": func(p *portal) {
			p.admin.send("PATCH", "/api/users/"+p.editor.id, object{"role": "viewer"}).want(http.StatusOK)
		},
		"they lost the access": func(p *portal) { p.grant(p.orders, p.editor, access.None) },
		"the connection was closed": func(p *portal) {
			p.exec("UPDATE plotgres.connections SET forbid_public_links = true")
		},
		"the connection names the person": func(p *portal) {
			setup := p.admin.send("POST", "/api/connections/identity-setup", object{}).want(http.StatusOK).decode()
			p.execData(setup["sql"].(string))
			p.admin.send("PUT", "/api/connections/"+p.orders, with(p.settings, "name", "Orders", "expose_user_identity", true, "identity_key", setup["identity_key"])).want(http.StatusOK)
		},
		"it went to the archive": func(p *portal) { p.admin.send("DELETE", "/api/dashboards/"+p.board, nil).want(http.StatusNoContent) },
		"it became private": func(p *portal) {
			p.admin.send("POST", "/api/library/move", moveTo(library.Personal, ref("dashboard", p.board))).want(http.StatusNoContent)
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			p := newPortal(t)
			p.setSQL(p.question, "SELECT item, pg_sleep(60) FROM embed_orders WHERE customer = {{customer}} [[ AND city = {{city}} ]]")
			ada := p.ada()
			dashboard := ada.open().want(http.StatusOK).decode()
			ran := make(chan answer, 1)
			go func() { ran <- ada.run(dashboard, cardsOf(dashboard)[0], nil) }()
			p.awaitActive(1)
			stop(p)
			ada.open().gone(what)
			if got := <-ran; !strings.Contains(got.body, "link_not_found") || strings.Contains(got.body, "a1") {
				t.Errorf("what was running: %s", got.body)
			}
			p.awaitActive(0)
		})
	}
}

func TestEmbeddingIsOffUntilAnAdministratorAllowsIt(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	at := func(sharing config.Sharing) (*api, *embedded) {
		b := *p.api
		b.config.Sharing = sharing
		b.serve()
		ada := p.ada()
		ada.a = &b
		return &b, ada
	}
	app, ada := at(config.Sharing{EmbedOrigins: []string{"https://portal.example"}})
	ada.open().gone("at first")
	if got := app.modules.sharing.SignedEmbedOrigins(t.Context()); got != nil {
		t.Errorf("sites = %v", got)
	}
	admin := p.admin.at(app)
	if got := admin.send("GET", "/api/embedding", nil).want(http.StatusOK).decode(); got["enabled"] != false || got["enabled_source"] != "app" || len(got["keys"].([]any)) != 1 {
		t.Errorf("by default: %v", got)
	}
	p.editor.at(app).send("PUT", "/api/dashboards/"+p.board+"/embed", object{"signed": []string{p.customer}}).wantError(http.StatusForbidden, "embedding_off")
	p.editor.at(app).send("PUT", "/api/embedding", object{"enabled": true}).wantError(http.StatusForbidden, "forbidden")
	admin.send("PUT", "/api/embedding", object{"enabled": true}).want(http.StatusOK)
	ada.open().want(http.StatusOK)
	if got := app.modules.sharing.SignedEmbedOrigins(t.Context()); !slices.Equal(got, []string{"https://portal.example"}) {
		t.Errorf("sites = %v", got)
	}
	if got := app.modules.sharing.EmbedOrigins(t.Context()); got != nil {
		t.Errorf("public links have the sites %v", got)
	}
	admin.send("PUT", "/api/embedding", object{"enabled": false}).want(http.StatusOK)
	ada.open().gone("after it was turned off")

	off := false
	forbidding, ada := at(config.Sharing{SignedEmbedding: &off, EmbedOrigins: []string{"https://portal.example"}})
	ada.open().gone("the server forbids it")
	p.admin.at(forbidding).send("PUT", "/api/embedding", object{"enabled": true}).wantError(http.StatusConflict, "set_by_environment")
	if got := forbidding.modules.sharing.SignedEmbedOrigins(t.Context()); got != nil {
		t.Errorf("sites = %v", got)
	}
}

func TestEmbedKeys(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	ada := p.ada()
	ada.open().want(http.StatusOK)
	// Two keys work side by side, so that a site can change to the new one.
	next := p.api.site("Portal, new")
	fresh := next.visitor(p.embed, object{"customer": "ada"})
	fresh.open().want(http.StatusOK)
	keys := p.admin.send("GET", "/api/embedding", nil).want(http.StatusOK)
	for _, key := range keys.decode()["keys"].([]any) {
		if key := key.(object); key["last_used_at"] == nil || key["readable"] != true || key["created_by"].(object)["name"] != "Admin" {
			t.Errorf("a key is %v", key)
		}
	}
	p.admin.send("DELETE", "/api/embedding/keys/"+p.site.id, nil).want(http.StatusNoContent)
	p.admin.send("DELETE", "/api/embedding/keys/"+p.site.id, nil).want(http.StatusNotFound)
	ada.open().gone("the old key was deleted")
	fresh.open().want(http.StatusOK)

	if !strings.HasPrefix(next.secret, "plotgres_embed_") || len(next.secret) != len("plotgres_embed_")+43 {
		t.Errorf("a secret has %d characters", len(next.secret))
	}
	seen := keys.body + p.admin.send("GET", "/api/audit-events", nil).want(http.StatusOK).body + p.logs.String() +
		scan[string](t, p.metadata, "SELECT string_agg(row_to_json(k)::text || encode(k.ciphertext, 'escape'), '') FROM plotgres.embed_keys k") +
		scan[string](t, p.metadata, "SELECT string_agg(row_to_json(c)::text, '') FROM plotgres.audit_event_changes c")
	for _, secret := range []string{p.site.secret, next.secret} {
		if strings.Contains(seen, secret) || strings.Contains(seen, strings.TrimPrefix(secret, "plotgres_embed_")) {
			t.Error("a secret can be read again")
		}
	}
	// It cannot be moved to another row.
	third := p.api.site("Third")
	p.exec("UPDATE plotgres.embed_keys SET ciphertext = (SELECT ciphertext FROM plotgres.embed_keys WHERE id = '" + third.id + "') WHERE id = '" + next.id + "'")
	fresh.open().gone("the secret of another key")
	p.admin.send("POST", "/api/embedding/keys", object{"name": " "}).want(http.StatusUnprocessableEntity)
	p.editor.send("POST", "/api/embedding/keys", object{"name": "Mine"}).want(http.StatusForbidden)
	for range 18 {
		p.api.site("More")
	}
	p.admin.withoutPassword(func() {
		p.admin.send("POST", "/api/embedding/keys", object{"name": "Too many"}).wantError(http.StatusUnprocessableEntity, "too_many_keys")
	})
}

func TestWhoSavesAnEmbed(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	other := p.person("Yak", server.RoleEditor)
	body := object{"signed": []string{p.customer}}
	p.save(other, body).wantError(http.StatusUnprocessableEntity, "share_no_access")
	p.grant(p.orders, other, access.View)
	// Whoever saves it lends it their access.
	if got := p.save(other, body).want(http.StatusOK).decode()["embed"].(object); got["id"] != p.embed || got["saved_by"].(object)["name"] != "Yak" {
		t.Errorf("the embed is %v", got)
	}
	p.grant(p.orders, p.editor, access.None)
	ada := p.ada()
	if got := ada.rows(nil); got != `["a1"] ["a2"]` {
		t.Errorf("Ada sees %s", got)
	}
	ada.run(ada.open().decode(), cardsOf(ada.open().decode())[0], object{"city": "Oslo"}).want(http.StatusUnprocessableEntity) // It is not open now.
	for what, body := range map[string]object{
		"no filter":     {"open": []string{p.city}},
		"both":          {"signed": []string{p.customer}, "open": []string{p.customer}},
		"twice":         {"signed": []string{p.customer, p.customer}},
		"another thing": {"signed": []string{p.board}},
		"no identifier": {"signed": []string{"customer"}},
	} {
		if got := p.save(other, body); got.status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", what, got.status, got.body)
		}
	}
	if events := p.admin.events("?kind=sharing"); events[0]["action"] != "embed_saved" || !strings.Contains(fmt.Sprint(events[0]["changes"]), "customer") {
		t.Errorf("the audit log has %v", events[0])
	}
}

// Everybody who may look at what Plotgres did can tell an embed from a public link.
func TestWhereEmbedsAreSeen(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	p.ada().rows(nil)
	entry := p.admin.history("/api/executions/all")[0]
	if entry["public"] != true || entry["embedded"] != true || entry["sql"] != nil {
		t.Errorf("the history has %v", entry)
	}
	p.grant(p.orders, p.editor, access.Explore)
	tables := func() object {
		t.Helper()
		return p.editor.send("GET", "/api/connections/"+p.orders+"/public-tables", nil).want(http.StatusOK).decode()
	}
	got := tables()
	if places := got["places"].([]any); len(places) != 1 || places[0].(object)["embedded"] != true || places[0].(object)["paused"] != false ||
		!strings.Contains(fmt.Sprint(got["tables"]), "embed_orders") {
		t.Errorf("the marks are %v", got)
	}
	p.admin.send("DELETE", "/api/embedding/keys/"+p.site.id, nil).want(http.StatusNoContent)
	p.setSQL(p.question, customerRows+" LIMIT 5")
	p.edit(func(board object) { board["name"] = "Changed" })
	changes := 0
	for _, event := range p.admin.events("?kind=sharing") {
		if event["action"] == "embedded_dashboard_changed" {
			changes++
		}
		if event["action"] == "public_dashboard_changed" {
			t.Error("an embed counts as a public link")
		}
	}
	if changes != 2 {
		t.Errorf("%d changes are in the audit log", changes)
	}
}

func TestStoredResultsAndEmbeds(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	declared := textParameters("customer", "city")
	declared[0]["default_value"] = "bob"
	question := p.api.question(p.orders, customerRows, "name", "Scheduled", "parameters", declared)
	p.make(with(cardFor(question), "mappings", p.mappings))
	// The stored result has the rows for the default, which is Bob.
	p.admin.schedule(question, daily)
	p.admin.runAt("/api/questions/"+question+"/run", object{})
	run := func(customer string) answer {
		v := p.site.visitor(p.embed, object{"customer": customer})
		dashboard := v.open().want(http.StatusOK).decode()
		return v.run(dashboard, cardsOf(dashboard)[0], nil).want(http.StatusOK)
	}
	if got := run("ada"); embeddedRows(got) != `["a1"] ["a2"]` || strings.Contains(got.body, "stored_at") {
		t.Errorf("Ada gets %s", got.body)
	}
	if got := run("bob"); embeddedRows(got) != `["b1"] ["b2"]` || !strings.Contains(got.body, "stored_at") {
		t.Errorf("Bob gets %s", got.body)
	}
}

func TestSignedValuesOfOtherTypes(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	declared := []object{{"name": "ids", "label": "", "type": "integer", "multiple": true, "default_value": nil, "required": false}}
	question := p.api.question(p.orders, "SELECT x FROM generate_series(1, 5) x WHERE x = ANY ({{ids}})", "name", "Numbers", "parameters", declared)
	made := p.admin.send("POST", "/api/dashboards", object{"name": "Numbers", "filters": []object{{"name": "ids", "label": "", "type": "integer", "multiple": true}},
		"cards": []object{with(cardFor(question), "mappings", []object{{"parameter": "ids", "filter": "ids"}})}}).want(http.StatusCreated).decode()
	p.board = made["id"].(string)
	embed := p.save(p.editor, object{"signed": []any{made["filters"].([]any)[0].(object)["id"]}}).want(http.StatusOK).decode()["embed"].(object)["id"].(string)
	for want, value := range map[string]any{`["2"]`: 2, `["3"]`: "3", `["1"] ["4"]`: []any{1, "4"}} {
		if got := p.site.visitor(embed, object{"ids": value}).rows(nil); got != want {
			t.Errorf("%v: %s", value, got)
		}
	}
	for _, value := range []any{"x", 1.5, true, "1 OR true"} {
		v := p.site.visitor(embed, object{"ids": value})
		got := v.open()
		if got.status != http.StatusOK {
			continue
		}
		ran := v.run(got.decode(), cardsOf(got.decode())[0], nil)
		if ran.status == http.StatusOK || strings.Contains(ran.body, "ids") || strings.Contains(ran.body, fmt.Sprint(value)) {
			t.Errorf("%v: %s", value, ran.body)
		}
	}
}

// Each field that a visitor gets is listed, as for public links.
func TestEmbeddedAnswersContainNothingElse(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	ada := p.ada()
	dashboard := ada.open().want(http.StatusOK).decode()
	if got := strings.Join(slices.Sorted(maps.Keys(dashboard)), " "); got != "cards description embed_origins filters name refresh_seconds tabs version" {
		t.Errorf("a dashboard has %s", got)
	}
	ran := ada.run(dashboard, cardsOf(dashboard)[0], nil).want(http.StatusOK)
	for _, secret := range []string{p.board, p.question, p.orders, p.editor.id, p.embed, "embed_orders", "Zebra"} {
		if strings.Contains(fmt.Sprint(dashboard)+ran.body+fmt.Sprint(ran.header), secret) {
			t.Errorf("an answer has %s", secret)
		}
	}
}

// The dashboard hides a filter that acts only on cards which somebody cannot see. So does its embed.
func TestAnEmbedHidesFilters(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	yak := p.person("Yak", server.RoleEditor) // Without access to the orders.
	path := "/api/dashboards/" + p.board + "/embed"
	p.edit(func(board object) { // One card on which the signed filter does not act.
		board["cards"] = append(board["cards"].([]object), with(cardFor(p.question), "y", 4, "mappings", p.mappings[1:]))
	})
	body := yak.send("GET", path, nil).want(http.StatusOK)
	for _, secret := range []string{"customer", "Customer", "city", p.customer, p.city} {
		if strings.Contains(body.body, secret) {
			t.Errorf("somebody without access reads %s in %s", secret, body.body)
		}
	}
	embed := body.decode()["embed"].(object)
	if fmt.Sprint(embed["filters"]) != "[map[filter_id:<nil> hidden:true signed:false] map[filter_id:<nil> hidden:true signed:true]]" &&
		fmt.Sprint(embed["filters"]) != "[map[filter_id:<nil> hidden:true signed:true] map[filter_id:<nil> hidden:true signed:false]]" {
		t.Errorf("the filters are %v", embed["filters"])
	}
	if left := embed["left_out"].([]any); len(left) != 1 || left[0].(object)["has_hidden"] != true {
		t.Errorf("the cards are %v", left)
	}
	if got := p.editor.send("GET", path, nil).want(http.StatusOK); !strings.Contains(got.body, `"name":"customer"`) || strings.Contains(got.body, "hidden") {
		t.Errorf("who saved it reads %s", got.body)
	}
	// Nobody can tell who knew a filter that is gone.
	p.exec("DELETE FROM plotgres.dashboard_filters WHERE id = $1", p.customer)
	if got := yak.send("GET", path, nil).want(http.StatusOK); strings.Contains(got.body, "customer") {
		t.Errorf("a deleted filter: %s", got.body)
	}
	for _, who := range []*person{p.editor, p.admin} {
		if got := who.send("GET", path, nil).want(http.StatusOK); !strings.Contains(got.body, `"name":"customer"`) {
			t.Errorf("a deleted filter: %s", got.body)
		}
	}
}

func TestWhoStopsAnEmbed(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	yak, ada := p.person("Yak", server.RoleEditor), p.ada()
	path := "/api/dashboards/" + p.board + "/embed"
	stops := func(what string, who *person, allowed bool) {
		t.Helper()
		if got := who.send("GET", path, nil).want(http.StatusOK).decode()["embed"].(object)["removable"]; got != allowed {
			t.Errorf("%s: removable is %v", what, got)
		}
		if !allowed {
			who.send("DELETE", path, nil).wantError(http.StatusForbidden, "embed_of_others")
			ada.open().want(http.StatusOK)
			return
		}
		who.send("DELETE", path, nil).want(http.StatusNoContent)
		who.send("DELETE", path, nil).want(http.StatusNotFound)
		p.embed = p.save(p.editor, object{"signed": []string{p.customer}}).want(http.StatusOK).decode()["embed"].(object)["id"].(string)
		ada = p.ada()
	}
	stops("an editor who has nothing to do with it", yak, false)
	p.grant(p.orders, yak, access.SQL)
	stops("an editor with access to all", yak, false)
	stops("whoever saved it", p.editor, true)
	stops("an administrator", p.admin, true)
	p.exec("UPDATE plotgres.dashboards SET owner_id = $2 WHERE id = $1", p.board, yak.id)
	stops("the owner of the dashboard", yak, true)
}

var embedOrders = object{"alias": "o", "schema": "public", "table": "embed_orders"}

// ordersOf is a built question about the rows of one customer, with more filters.
func ordersOf(source object, more ...object) object {
	alias := source["alias"].(string)
	return object{"source": source, "columns": []object{column(alias, "item")}, "sorts": []object{{"column": 0}},
		"filters": append([]object{column(alias, "customer", "operator", "equals", "parameter", "customer")}, more...)}
}

// A filter that is joined with or lets rows through that belong to others.
func TestAttackJoinASignedFilterWithOr(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	declared := textParameters("customer", "city")
	oslo := column("o", "city", "operator", "equals", "operands", []string{"Oslo"})
	city := column("o", "city", "operator", "equals", "parameter", "city")
	grouped := func(group int, d object) object {
		var filters []object
		for _, f := range d["filters"].([]object) {
			filters = append(filters, with(f, "group", group))
		}
		return with(d, "filters", filters)
	}
	embed := func(definition object) answer {
		t.Helper()
		p.count++
		question := p.admin.build(p.orders, definition, "name", fmt.Sprintf("Built %d", p.count), "parameters", declared)
		made := p.admin.send("POST", "/api/dashboards", object{"name": "Built", "filters": p.filters,
			"cards": []object{with(cardFor(question), "mappings", p.mappings[:1])}}).want(http.StatusCreated).decode()
		p.question, p.board = question, made["id"].(string)
		p.customer = made["filters"].([]any)[0].(object)["id"].(string)
		return p.save(p.editor, object{"signed": []string{p.customer}})
	}
	for what, definition := range map[string]object{
		"any filter":             with(ordersOf(embedOrders, oslo), "match_any", true),
		"a group":                grouped(1, ordersOf(embedOrders, oslo)),
		"a group with a city":    grouped(1, ordersOf(embedOrders, city)),
		"any group":              with(ordersOf(embedOrders, with(oslo, "group", 1), with(city, "group", 1)), "match_any", true),
		"the same filter, twice": with(ordersOf(embedOrders, column("o", "city", "operator", "equals", "parameter", "customer")), "match_any", true),
		"a part of the name":     with(ordersOf(embedOrders), "filters", []object{column("o", "customer", "operator", "contains", "parameter", "customer")}),
		"everybody else":         with(ordersOf(embedOrders), "filters", []object{column("o", "customer", "operator", "not_equals", "parameter", "customer")}),
	} {
		if got := embed(definition); got.status != http.StatusUnprocessableEntity || !strings.Contains(got.body, "cards_not_filtered") {
			t.Errorf("%s: %d %s", what, got.status, got.body)
		}
	}
	for what, definition := range map[string]object{
		"all filters":              ordersOf(embedOrders, oslo),
		"beside a group":           ordersOf(embedOrders, with(oslo, "group", 1), with(city, "group", 1)),
		"all of the only group":    with(grouped(1, ordersOf(embedOrders, oslo)), "match_any", true),
		"any filter, if it is one": with(ordersOf(embedOrders), "match_any", true),
	} {
		id := embed(definition).want(http.StatusOK).decode()["embed"].(object)["id"].(string)
		if got := p.site.visitor(id, object{"customer": "bob"}).rows(nil); !strings.HasPrefix(got, `["b1"]`) || strings.Contains(got, "a1") {
			t.Errorf("%s: Bob sees %s", what, got)
		}
	}
	// Somebody changes it while the page is open.
	id := embed(ordersOf(embedOrders, oslo)).want(http.StatusOK).decode()["embed"].(object)["id"].(string)
	bob := p.site.visitor(id, object{"customer": "bob"})
	dashboard := bob.open().want(http.StatusOK).decode()
	p.admin.send("PUT", "/api/questions/"+p.question, builtOn(p.orders, with(ordersOf(embedOrders, oslo), "match_any", true), "parameters", declared, "version", 1)).want(http.StatusOK)
	if got := bob.run(dashboard, cardsOf(dashboard)[0], nil); got.status == http.StatusOK || strings.Contains(got.body, "a1") {
		t.Errorf("after the change, Bob gets %d %s", got.status, got.body)
	}
	bob.open().gone("the only card is not always filtered")
	if left := p.leftOut(); len(left) != 1 {
		t.Errorf("the editor reads %v", left)
	}
}

// The signed value narrows what the source returns, and the embed follows the source.
func TestAnEmbedOfAQuestionThatReadsAnother(t *testing.T) {
	t.Parallel()
	p := newPortal(t, tokensOn)
	list := object{"source": embedOrders, "columns": []object{column("o", "customer"), column("o", "item")}, "filters": []object{column("o", "item", "operator", "not_equals", "operands", []string{"a2"})}}
	source := p.admin.build(p.orders, list, "name", "Source")
	question := p.admin.build(p.orders, ordersOf(readingFrom(source)), "name", "Reader", "parameters", textParameters("customer"))
	p.make(with(cardFor(question), "mappings", p.mappings[:1]))
	ada, bob := p.ada(), p.site.visitor(p.embed, object{"customer": "bob"})
	if a, b := ada.rows(nil), bob.rows(nil); a != `["a1"]` || b != `["b1"] ["b2"]` {
		t.Errorf("Ada sees %s and Bob %s", a, b)
	}

	// The table of the source is marked, and changes of the source are recorded.
	p.grant(p.orders, p.editor, access.Explore)
	marks := p.editor.send("GET", "/api/connections/"+p.orders+"/public-tables", nil).want(http.StatusOK).decode()
	isMarked := slices.ContainsFunc(marks["tables"].([]any), func(table any) bool {
		return table.(object)["name"] == "embed_orders" && slices.ContainsFunc(table.(object)["places"].([]any), func(at any) bool {
			place := marks["places"].([]any)[int(at.(float64))].(object)
			return place["embedded"] == true && place["paused"] == false && place["question"].(object)["id"] == question
		})
	})
	if !isMarked {
		t.Errorf("the marks are %v", marks)
	}
	list["filters"] = []object{}
	p.admin.send("PUT", "/api/questions/"+source, builtOn(p.orders, list, "name", "Source", "version", 1)).want(http.StatusOK)
	if got := ada.rows(nil); got != `["a1"] ["a2"]` {
		t.Errorf("after the source changed, Ada sees %s", got)
	}
	if events := p.admin.events("?kind=sharing"); !slices.ContainsFunc(events, func(e object) bool { return e["action"] == "embedded_dashboard_changed" }) {
		t.Errorf("the change of the source is not in the audit log: %v", events)
	}
	token := p.admin.issue("Assistant", allScopes...)
	if got := token.send("PATCH", "/api/v1/questions/"+source, object{"version": 2, "name": "All customers"}); !strings.Contains(got.body, "goes_out") {
		t.Errorf("a token changes the source: %d %s", got.status, got.body)
	}

	// Without the source there are no rows, also for a page that is open.
	dashboard := ada.open().want(http.StatusOK).decode()
	fails := func(what string) {
		t.Helper()
		got := ada.run(dashboard, cardsOf(dashboard)[0], nil)
		if got.status == http.StatusOK || strings.Contains(got.body, "a1") || strings.Contains(got.body, "Source") {
			t.Errorf("%s: %d %s", what, got.status, got.body)
		}
	}
	p.admin.send("POST", "/api/library/archive", these(ref("question", source))).want(http.StatusNoContent)
	fails("in the archive")
	p.admin.send("POST", "/api/library/restore", these(ref("question", source))).want(http.StatusNoContent)
	if got := ada.rows(nil); got != `["a1"] ["a2"]` {
		t.Errorf("after the source came back, Ada sees %s", got)
	}
	p.exec("UPDATE plotgres.questions SET folder_id = NULL, owner_id = created_by WHERE id = $1", source)
	fails("private")
}

// What a table hides, and the tabs that show nothing, are not sent. A copy of the dashboard is shown nowhere.
func TestAnEmbedOfARicherDashboard(t *testing.T) {
	t.Parallel()
	p := newPortal(t)
	settings := object{"type": "table", "columns": []object{{"column": "customer", "hidden": true}, {"column": "item", "label": "Thing"}}}
	table := p.api.question(p.orders, "SELECT customer, item FROM embed_orders WHERE customer = {{customer}} ORDER BY item", "name", "Table", "parameters", textParameters("customer"), "visualization", settings)
	open := p.api.question(p.orders, "SELECT item FROM embed_orders", "name", "Everything")
	made := p.admin.send("POST", "/api/dashboards", object{"name": "Tabs", "filters": p.filters, "tabs": []object{{"name": "Mine"}, {"name": "Zebra"}},
		"cards": []object{with(cardFor(table), "mappings", p.mappings[:1], "tab", "Mine")}}).want(http.StatusCreated).decode()
	p.board, p.customer = made["id"].(string), made["filters"].([]any)[0].(object)["id"].(string)
	p.embed = p.save(p.editor, object{"signed": []string{p.customer}}).want(http.StatusOK).decode()["embed"].(object)["id"].(string)
	card := cardsOf(made)[0]
	p.admin.send("PUT", "/api/dashboards/"+p.board, object{"name": "Tabs", "version": 1, "cards": []object{
		{"id": card["id"], "x": 0, "y": 0, "width": 6, "height": 4, "tab": "Mine"}, with(cardFor(open), "tab", "Zebra")}}).want(http.StatusOK)

	ada := p.ada()
	shown := ada.open().want(http.StatusOK)
	dashboard := shown.decode()
	if tabs := dashboard["tabs"].([]any); len(tabs) != 1 || tabs[0].(object)["name"] != "Mine" || strings.Contains(shown.body, "Zebra") {
		t.Errorf("Ada gets %s", shown.body)
	}
	ran := ada.run(dashboard, cardsOf(dashboard)[0], nil).want(http.StatusOK)
	if embeddedRows(ran) != `["a1"] ["a2"]` || strings.Contains(shown.body+ran.body, "customer") {
		t.Errorf("Ada gets %s and %s", shown.body, ran.body)
	}
	if !strings.Contains(shown.body, "Thing") {
		t.Errorf("the settings of the table are missing: %s", shown.body)
	}

	copied := p.admin.send("POST", "/api/dashboards/"+p.board+"/copy", object{"name": "Copy", "folder_id": library.Top, "with_questions": false}).want(http.StatusCreated).id()
	if got := p.admin.send("GET", "/api/dashboards/"+copied+"/embed", nil).want(http.StatusOK).decode()["embed"]; got != nil {
		t.Errorf("the copy has the embed %v", got)
	}
}
