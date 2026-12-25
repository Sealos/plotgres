package themes

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/server"
)

// The web app reads the same cases, so that it says before what the server would refuse.
func TestCasesOfTheWebApp(t *testing.T) {
	content, err := os.ReadFile("../../web/src/theme/documentCases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Text, Code string
		Theme            Theme
	}
	if err := json.Unmarshal(content, &cases); err != nil || len(cases) == 0 {
		t.Fatal(len(cases), err)
	}
	for _, c := range cases {
		got, err := parse([]byte(c.Text))
		var refused server.APIError
		if known := new(server.APIError); errors.As(err, &known) {
			refused = *known
		} else if err != nil {
			t.Errorf("%s: %v", c.Name, err)
		}
		if got != c.Theme || refused.Code != c.Code {
			t.Errorf("%s: got %+v, %q, want %+v, %q", c.Name, got, refused.Code, c.Theme, c.Code)
		}
		// Which one it is about is in the answer.
		if field, isField := strings.CutPrefix(c.Code, "invalid_"); isField && field != "theme" && !strings.Contains(refused.Message, field) {
			t.Errorf("%s: %q does not name %s", c.Name, refused.Message, field)
		}
	}
}

func TestLongNamesOfFieldsAreShortened(t *testing.T) {
	_, err := parse([]byte(`{"` + strings.Repeat("ä", 1000) + `": 1}`))
	if known := new(server.APIError); !errors.As(err, &known) || len(known.Message) > 200 {
		t.Errorf("got %v", err)
	}
}
