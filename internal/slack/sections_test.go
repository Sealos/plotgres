package slack

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/delivery"
)

func TestSectionsAreTextOnly(t *testing.T) {
	const hostile = "<!channel> ``` *bold* <https://example.com|here> &"
	var rows [][]string
	for i := range 12 {
		rows = append(rows, []string{hostile, fmt.Sprint(i)})
	}
	p := compose("#a", delivery.Message{Title: "Report", Heading: hostile, Sections: []delivery.Section{
		{Title: hostile, Text: hostile},
		{Title: "Figures", Figures: []delivery.Figure{{Name: "Orders", Value: "12", Detail: "+2 from 10"}}, FileNote: "All rows are in a.csv."},
		{Title: "Table", Table: &delivery.Table{Columns: []delivery.Column{{Name: "`" + hostile}, {Name: "n", Right: true}}, Rows: rows, Total: 12}},
	}})
	encoded, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, refused := range []string{"<!", `\u003c!`, "a.csv"} {
		if strings.Contains(string(encoded), refused) {
			t.Errorf("the message has %q: %s", refused, encoded)
		}
	}
	formatted := 0
	for _, b := range p.Blocks {
		if b.Text == nil || b.Text.Type != "mrkdwn" {
			continue
		}
		formatted++
		if text := b.Text.Text; !strings.HasPrefix(text, "```") || !strings.HasSuffix(text, "```") || strings.Count(text, "`") != 6 || strings.Count(text, "\n") != 11 {
			t.Errorf("the table is %s", text)
		}
	}
	if formatted != 1 || !strings.Contains(string(encoded), "The first 10 of 12 rows.") || !strings.Contains(string(encoded), `Orders\n12\n+2 from 10`) {
		t.Errorf("the message is %s", encoded)
	}
}

func TestLongMessagesFit(t *testing.T) {
	many := make([]delivery.Section, 60)
	for i := range many {
		many[i] = delivery.Section{Title: fmt.Sprint("Card ", i), Table: &delivery.Table{Columns: []delivery.Column{{Name: "n"}}, Rows: [][]string{{"1"}}, Total: 1}}
	}
	fields := make([]delivery.Field, 20)
	for name, sections := range map[string][]delivery.Section{"many": many, "long": {{Text: strings.Repeat("x", 3000)}, {Text: strings.Repeat("x", 3000)}, {Text: strings.Repeat("x", 3000)},
		{Text: strings.Repeat("x", 3000)}, {Text: strings.Repeat("x", 3000)}}} {
		p := compose("", delivery.Message{Title: "x", Heading: "y", Paragraphs: []string{"a", "b"}, Fields: fields, Sections: sections, Link: &delivery.Link{Label: "l", URL: "u"}, Note: "n"})
		encoded, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Blocks) > 50 || len(encoded) > 25_000 {
			t.Errorf("%s: %d blocks, %d bytes", name, len(p.Blocks), len(encoded))
		}
		if !strings.Contains(string(encoded), "here. The dashboard has") {
			t.Errorf("%s: nothing says that cards are missing", name)
		}
	}
}
