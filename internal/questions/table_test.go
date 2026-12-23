package questions

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/readable"
)

// web/src/results/looks.test.ts has the same cases, so that a table looks the same in the app and in a report.
type tableCases struct {
	Orders []struct {
		Name     string   `json:"name"`
		Columns  []string `json:"columns"`
		Settings []Column `json:"settings"`
		Shown    []string `json:"shown"`
	} `json:"orders"`
	Links []struct {
		Name    string  `json:"name"`
		URL     string  `json:"url"`
		Type    string  `json:"type"`
		Value   *string `json:"value"`
		Address string  `json:"address"`
	} `json:"links"`
	Filters []struct {
		Name    string       `json:"name"`
		Filters []LinkFilter `json:"filters"`
		Type    string       `json:"type"`
		Value   *string      `json:"value"`
		Address string       `json:"address"`
	} `json:"filters"`
	Colors []struct {
		Type string    `json:"type"`
		Rule [2]string `json:"rule"`
		Yes  []*string `json:"yes"`
		No   []*string `json:"no"`
	} `json:"colors"`
	Dates []struct {
		Style   string `json:"style"`
		Text    string `json:"text"`
		Written string `json:"written"`
	} `json:"dates"`
}

func readCases(t *testing.T) (cases tableCases) {
	t.Helper()
	content, err := os.ReadFile("../../web/src/results/tableCases.json")
	if err == nil {
		err = json.Unmarshal(content, &cases)
	}
	if err != nil || len(cases.Orders) == 0 || len(cases.Links) == 0 || len(cases.Filters) == 0 || len(cases.Colors) == 0 || len(cases.Dates) == 0 {
		t.Fatalf("read the cases: %v", err)
	}
	return cases
}

func TestTablesArrangeTheirColumns(t *testing.T) {
	for _, test := range readCases(t).Orders {
		shown := []string{}
		for _, c := range (Visualization{Columns: test.Settings}).Arrange(test.Columns) {
			shown = append(shown, test.Columns[c.Position])
			if c.Settings != nil && c.Settings.Column != test.Columns[c.Position] {
				t.Errorf("%s: %s has the settings of %s", test.Name, test.Columns[c.Position], c.Settings.Column)
			}
		}
		if !slices.Equal(shown, test.Shown) {
			t.Errorf("%s: %v", test.Name, shown)
		}
	}
}

func others(name string, own Cell) Cell {
	other := "o 1"
	switch name {
	case "v":
		return own
	case "other":
		return Cell{&other, "text"}
	}
	return Cell{}
}

// A value of a database never becomes a script, and never decides about the host of an address.
func TestAttackLinksOnlyLeadWhereTheirAuthorSaid(t *testing.T) {
	cases := readCases(t)
	for _, test := range cases.Links {
		link := &Link{Kind: LinkURL, URL: test.URL}
		if err := link.validate(); err != nil {
			t.Errorf("%s: %v", test.Name, err)
		}
		own := Cell{test.Value, test.Type}
		if got := link.Address(own, func(name string) Cell { return others(name, own) }); got != test.Address {
			t.Errorf("%s: %q", test.Name, got)
		}
	}
	id, name := "7d", "Orders"
	for _, test := range cases.Filters {
		link := &Link{Kind: LinkDashboard, DashboardID: &id, DashboardName: &name, Filters: test.Filters}
		own := Cell{test.Value, test.Type}
		if got := link.Address(own, func(name string) Cell { return others(name, own) }); got != test.Address {
			t.Errorf("%s: %q", test.Name, got)
		}
	}
	value := "x"
	if got := (&Link{Kind: LinkDashboard, DashboardID: &id}).Address(Cell{Text: &value}, nil); got != "" {
		t.Errorf("a dashboard that nobody can open: %q", got)
	}
	if got := (&Link{Kind: LinkURL, URL: "https://example.org/{{v}}"}).Address(Cell{Text: &value}, func(string) Cell {
		long := strings.Repeat("x", maxAddress)
		return Cell{Text: &long}
	}); got != "" {
		t.Errorf("an address with %d characters", len(got))
	}
}

func TestAttackAddressesNameTheirHostThemselves(t *testing.T) {
	for _, address := range []string{
		"{{v}}", "javascript:alert(1)", "javascript:{{v}}", "JavaScript:alert(1)", "data:text/html,{{v}}", "vbscript:x", "ftp://example.org/", "mailto:{{v}}", "example.org/{{v}}",
		"https:{{v}}", "https://{{v}}", "https://{{v}}/a", "https://{{v}}.example.org/", "https://example.org{{v}}", "https://example.org:{{v}}/", "https://example.org.{{v}}/",
		"https://me@example.org/", "https://example.org@{{v}}/", "https://me:{{v}}@example.org/", "https://example.org\\@evil.example/", "https://", "https:///a", "//evil.example/{{v}}",
		"/\\evil.example", "/a\\b", " https://example.org/", "https://example.org/a b", "https://example.org/\nx", "https://example.org/../{{v}}", "https://example.org/%2e%2E/{{v}}", "/../{{v}}",
		"https://example.org/\"onclick=", "https://example.org/<script>", "https://example.org/\u202e", "https://example.org/" + strings.Repeat("a", 1000),
	} {
		if err := (&Link{Kind: LinkURL, URL: address}).validate(); err == nil {
			t.Errorf("%q is taken", address)
		}
	}
	for _, address := range []string{"", "/", "/dashboards/{{v}}", "http://localhost:8080/{{a column}}", "https://[::1]/x", "https://example.org?q={{v}}", "HTTPS://EXAMPLE.org#{{v}}", "https://example.org/a.b/..c/{{v}}"} {
		if err := (&Link{Kind: LinkURL, URL: address}).validate(); err != nil {
			t.Errorf("%q: %v", address, err)
		}
	}
}

func TestRulesGiveValuesAColour(t *testing.T) {
	for _, test := range readCases(t).Colors {
		column := &Column{Colors: []Rule{{test.Rule[0], test.Rule[1], "red"}, {"is_empty", "", "gray"}}}
		for want, values := range map[bool][]*string{true: test.Yes, false: test.No} {
			for _, value := range values {
				text := "NULL"
				if value != nil {
					text = *value
				}
				if got := column.ColorOf(Cell{value, test.Type}); (got == "red") != want {
					t.Errorf("%s %v: %q is %q", test.Type, test.Rule, text, got)
				}
			}
		}
	}
}

func TestDatesHaveTheirStyle(t *testing.T) {
	for _, test := range readCases(t).Dates {
		if got := readable.Styled(test.Text, test.Style); got != test.Written {
			t.Errorf("%s in the style %s: %q", test.Text, test.Style, got)
		}
	}
}

func TestVisitorsGetNoHiddenColumnsAndNoLinksInside(t *testing.T) {
	id, name := "7d", "Secret plans"
	v := Visualization{Type: Table, Columns: []Column{
		{Column: "name", Link: &Link{Kind: LinkURL, URL: "https://example.org/{{id}}"}},
		{Column: "salary", Hidden: true, Label: "What they get", Link: &Link{Kind: LinkURL, URL: "https://example.org/{{ghost}}"}},
		{Column: "id", Hidden: true, Label: "Secret label"},
		{Column: "city", Link: &Link{Kind: LinkDashboard, DashboardID: &id, DashboardName: &name, Filters: []LinkFilter{{Column: "salary", Name: "s", Type: parameters.Text}}}},
		{Column: "path", Link: &Link{Kind: LinkURL, URL: "/questions/{{salary}}"}},
		{Column: "ghost", Hidden: true},
	}}
	if err := v.validate(); err != nil {
		t.Fatal(err)
	}
	v.Columns[3].Link.DashboardName, v.Columns[3].Link.Filters[0].Name = &name, "s"
	sent, _ := json.Marshal(v.Drawn().Columns)
	for _, secret := range []string{"salary", "What they get", "Secret", "7d", "ghost", "/questions"} {
		if strings.Contains(string(sent), secret) {
			t.Errorf("visitors learn %q: %s", secret, sent)
		}
	}
	names := []string{"id", "salary", "name", "new", "city", "path", "ghost", "salary"}
	if got := v.SentToVisitors(names); !slices.Equal(got, []int{2, 3, 4, 5, 0}) {
		t.Errorf("visitors get the columns %v", got)
	}
	if v.Columns[3].Link == nil || (Visualization{Type: Table}).SentToVisitors(names) != nil {
		t.Error("the question itself changed, or a table without settings is arranged")
	}
	// Without the column that has the link, or with two of them, no link needs the hidden one.
	for _, names := range [][]string{{"id", "city"}, {"id", "name", "name"}} {
		if got := v.SentToVisitors(names); slices.Contains(got, 0) {
			t.Errorf("of %v visitors get %v", names, got)
		}
	}
	broken := Visualization{Type: Table, Columns: []Column{{Column: "name", Link: &Link{Kind: LinkURL, URL: "https://example.org/{{id}}/{{gone}}"}}, {Column: "id", Hidden: true}}}
	if got := broken.SentToVisitors([]string{"name", "id"}); !slices.Equal(got, []int{0}) {
		t.Errorf("for a link that never works, visitors get %v", got)
	}
	v.Type = Line
	if got := v.Drawn().Columns; len(got) != 0 {
		t.Errorf("a chart has the columns %v", got)
	}
}

func TestSettingsOfColumnsAreChecked(t *testing.T) {
	wide, many := 5000, 11
	id := "9d2b1c1e-5a57-4b0f-8a3e-0f1f6d3c2b1a"
	for name, columns := range map[string][]Column{
		"no name":               {{}},
		"twice":                 {{Column: "a"}, {Column: "a"}},
		"a width":               {{Column: "a", Width: &wide}},
		"decimals":              {{Column: "a", Decimals: &many}},
		"a style":               {{Column: "a", NumberStyle: "roman"}},
		"a date style":          {{Column: "a", DateStyle: "roman"}},
		"a label with lines":    {{Column: "a", Label: "a\nb"}},
		"an operator":           {{Column: "a", Colors: []Rule{{"like", "x", "red"}}}},
		"a colour":              {{Column: "a", Colors: []Rule{{"equals", "x", "url(x)"}}}},
		"a rule without value":  {{Column: "a", Colors: []Rule{{"equals", "", "red"}}}},
		"rules":                 {{Column: "a", Colors: slices.Repeat([]Rule{{"equals", "x", "red"}}, 21)}},
		"a kind of link":        {{Column: "a", Link: &Link{Kind: "none"}}},
		"both kinds of link":    {{Column: "a", Link: &Link{Kind: LinkDashboard, URL: "/x"}}},
		"filters of an address": {{Column: "a", Link: &Link{Kind: LinkURL, Filters: []LinkFilter{{Column: "a"}}}}},
		"a filter twice":        {{Column: "a", Link: &Link{Kind: LinkDashboard, Filters: []LinkFilter{{FilterID: &id, Column: "a"}, {FilterID: &id, Column: "b"}}}}},
		"very many":             make([]Column, maxColumns+1),
	} {
		v := Visualization{Type: Table, Columns: columns}
		if v.validate() == nil {
			t.Errorf("%s: it is taken", name)
		}
	}
}
