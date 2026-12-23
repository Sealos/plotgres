package mcp

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/catalog"
)

func decodeAnswer(t *testing.T, a answer, asked piece) object {
	t.Helper()
	text, err := a.encode("a_tool", asked)
	if err != nil {
		t.Fatal(err)
	}
	if len(text) > maxAnswer {
		t.Errorf("the answer has %d bytes", len(text))
	}
	var body object
	if err := json.Unmarshal([]byte(text), &body); err != nil {
		t.Fatalf("%v in %.200s", err, text)
	}
	if body["notice"] != asData || !strings.HasPrefix(text, `{"notice":`) {
		t.Errorf("the answer does not begin with the notice: %.200s", text)
	}
	return body
}

// Whatever a tool finds, its answer has a limit in bytes, stays JSON and says what is missing. Who does as it says
// gets all of it.
func TestLongAnswersCanBeReadInPieces(t *testing.T) {
	t.Parallel()
	for name, unit := range map[string]string{"letters": "x", "bytes": "é", "wide": "🙂", "quotes": `"\`, "controls": "\x01", "end": ellipsis} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			items := make([]string, 700)
			for i := range items {
				items[i] = fmt.Sprint(i, strings.Repeat(unit, 300))
			}
			sql := strings.Repeat(unit+"y", 60_000) + "end"
			a := answer{parts: []part{short("id", "7"), long("description", strings.Repeat(unit, 2000)), list("items", items), long("sql", sql)}}
			first := decodeAnswer(t, a, piece{})
			if note, _ := first["cut"].(string); !strings.Contains(note, `"part": "items" and "skip": `) || !strings.Contains(note, `"part": "sql" and "skip": `) || first["id"] != "7" {
				t.Errorf("note = %q", note)
			}
			var got []string
			for pieces := 0; len(got) < len(items); pieces++ {
				next := decodeAnswer(t, a, piece{"items", len(got)})
				for _, item := range next["items"].([]any) {
					got = append(got, item.(string))
				}
				if next["sql"] != nil || pieces > 100 {
					t.Fatalf("piece %d has %d items", pieces, len(got))
				}
			}
			if !slices.Equal(got, items) {
				t.Error("the pieces of the list are not the list")
			}
			text := ""
			for pieces := 0; ; pieces++ {
				skip := len([]rune(text))
				next := decodeAnswer(t, a, piece{"sql", skip})
				note, _ := next["cut"].(string)
				if !strings.Contains(note, "For the rest") {
					text += next["sql"].(string)
					break
				}
				text += strings.TrimSuffix(next["sql"].(string), ellipsis)
				if !strings.Contains(note, fmt.Sprintf(`"skip": %d.`, len([]rune(text)))) || pieces > 100 {
					t.Fatalf("note = %q after %d characters", note, len([]rune(text)))
				}
			}
			if text != sql {
				t.Error("the pieces of the text are not the text")
			}
		})
	}
}

func TestNothingIsLongerThanTheLimit(t *testing.T) {
	t.Parallel()
	columns := make([]string, 1664)
	row := make([]*string, len(columns))
	for i := range columns {
		value := strings.Repeat("\x01", 24)
		columns[i], row[i] = strings.Repeat("ü", 63)+" (character varying)", &value
	}
	wide := list("columns", columns)
	rows := list("rows", [][]*string{row, row})
	wide.rest, rows.rest, rows.count, rows.more = "Ask for less.", "Ask for less.", "row_count", true
	got := decodeAnswer(t, answer{parts: []part{wide, rows}}, piece{})
	if note := got["cut"].(string); !strings.Contains(note, `Of "columns", only 1 to `) || strings.Contains(note, "skip") || !strings.Contains(note, "Ask for less.") {
		t.Errorf("note = %q", note)
	}
	// One row alone is too long: its beginning is there.
	got = decodeAnswer(t, answer{parts: []part{rows}}, piece{})
	if text, _ := got["rows"].([]any)[0].(string); !strings.HasSuffix(text, ellipsis) || !strings.Contains(got["cut"].(string), "too long") {
		t.Errorf("%d rows, note %q", len(got["rows"].([]any)), got["cut"])
	}
	// Long notes, and many parts for which nothing is left.
	a := answer{notes: []string{strings.Repeat("\x01", 50_000)}}
	for i := range 8 {
		a.parts = append(a.parts, long(fmt.Sprint("part", i), strings.Repeat("x", 100_000)))
	}
	if note := decodeAnswer(t, a, piece{})["cut"].(string); !strings.Contains(note, `"part": "part7" and "skip": `) {
		t.Errorf("long notes hide how to go on: %.300s", note)
	}

	if got := encodeError(strings.Repeat("\x01", 1_000_000)); len(got) > maxAnswer || !json.Valid([]byte(got)) || !strings.Contains(got, asData) {
		t.Errorf("an error has %d bytes", len(got))
	}
	whole := decodeAnswer(t, answer{parts: []part{list("items", []int{1, 2}), long("text", "all "+ellipsis)}}, piece{})
	if whole["cut"] != nil || whole["text"] != "all "+ellipsis {
		t.Errorf("a whole answer says that it is cut: %v", whole)
	}
	most := list("items", []int{1, 2, 3})
	most.most = 2
	if got := decodeAnswer(t, answer{parts: []part{most}}, piece{}); len(got["items"].([]any)) != 2 || got["cut"] == nil {
		t.Errorf("got %v", got)
	}
	for _, wrong := range []piece{{"items", 4}, {"other", 0}} {
		if text, err := (answer{parts: []part{most}}).encode("a_tool", wrong); err == nil {
			t.Errorf("%v: %s", wrong, text)
		}
	}
}

// Plotgres does not read all of a very large database, and the model has to know.
func TestAPartOfASchemaSaysSo(t *testing.T) {
	t.Parallel()
	known := &catalog.Catalog{Truncated: true, Schemas: []catalog.Schema{{Name: "public", Tables: []catalog.Table{{Name: "orders"}}}}}
	for _, wanted := range [][]string{nil, {"public.orders"}, {"public.beyond"}} {
		a, err := describe(known, wanted)
		if err != nil {
			t.Fatal(err)
		}
		if note, _ := decodeAnswer(t, a, piece{})["cut"].(string); !strings.Contains(note, "more tables and columns than Plotgres reads") {
			t.Errorf("%v: note = %q", wanted, note)
		} else if strings.Contains(note, "not there") {
			t.Errorf("%v: nobody knows whether it is there: %q", wanted, note)
		}
	}
}
