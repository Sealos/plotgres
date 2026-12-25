package runs

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/parameters"
)

// The web app is tested with the same cases, for what people copy.
func TestFormulasBecomeText(t *testing.T) {
	t.Parallel()
	keep := func(b []byte) []byte { return b }
	for _, test := range readCases[struct {
		Value   string
		Formula bool
	}](t, "results/formulaCases.json") {
		got := strings.Trim(string(appendField(nil, []byte(test.Value), false, keep)), `"`)
		want := test.Value
		if test.Formula {
			want = "'" + want
		}
		if got != want {
			t.Errorf("%q became %q, want %q", test.Value, got, want)
		}
	}
}

// The web app is tested with the same cases, for the field of a parameter.
func TestDistance(t *testing.T) {
	t.Parallel()
	for _, test := range readCases[struct {
		Value, Label, Typed string
		Distance            int
	}](t, "sql/distanceCases.json") {
		if got := distance(parameters.Choice{Value: test.Value, Label: test.Label}, test.Typed); got != test.Distance {
			t.Errorf("%+v: %d", test, got)
		}
	}
}

func readCases[Case any](t *testing.T, name string) (cases []Case) {
	t.Helper()
	content, err := os.ReadFile("../../web/src/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(content, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("%d cases: %v", len(cases), err)
	}
	return cases
}
