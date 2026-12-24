package richtext

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The web app reads the same cases, so that a text looks the same in a report.
func TestCasesOfTheWebApp(t *testing.T) {
	content, err := os.ReadFile("../../web/src/richtext/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Text   string
		Blocks []Block
	}
	if err := json.Unmarshal(content, &cases); err != nil || len(cases) == 0 {
		t.Fatal(len(cases), err)
	}
	for _, c := range cases {
		if got := append([]Block{}, Parse(c.Text)...); !reflect.DeepEqual(got, c.Blocks) {
			text, _ := json.Marshal(got)
			t.Errorf("%q is\n%s", c.Text, text)
		}
	}
}

func TestPlain(t *testing.T) {
	got := Plain("# Sales\nSee [the **orders**](/dashboards/1) or [https://example.com](https://example.com), [a@example.com](mailto:a@example.com).\n\n2. *two*\n3. three\n- `x`", "https://bi.example.com")
	want := "Sales\n\nSee the orders (https://bi.example.com/dashboards/1) or https://example.com, a@example.com.\n\n2. two\n3. three\n\n- x"
	if got != want {
		t.Errorf("got\n%s", got)
	}
}

// Everyone who can edit a dashboard can make the server read such a text again and again.
func TestLongTextsAreReadFast(t *testing.T) {
	for _, part := range []string{"*", "**a ", "*a ", "`", "`` ", "[", "[a](", "[a](/", "***a ", "\\", "- ", "**a *b "} {
		began := time.Now()
		Parse(strings.Repeat(part, 10_000/len(part)))
		// Far more than it needs, also on a computer that is busy.
		if took := time.Since(began); took > 5*time.Second {
			t.Errorf("%q took %s", part, took)
		}
	}
}
