package reports

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/timeline"
)

// cases are what the tests of the web app check too, so that a report never shows another
// number than the app.
type cases struct {
	Numbers []struct {
		Style         style
		Text, Written string
	}
	Cells   []struct{ Column, Text, Written string }
	Changes []struct {
		Style       style
		Now, Before *string
		Written     string
	}
	Lines []struct {
		Name, Type string
		Rows       [][]*string
		Points     [][]string
	}
	Bars []struct {
		Name    string
		Rows    [][]*string
		Lengths []float64
	}
	Pies []struct {
		Name   string
		Rows   [][]*string
		Slices [][]string
	}
	Figures []struct {
		Name  string
		Rows  [][]*string
		Value string
	}
	Tables []struct {
		Name  string
		Rows  [][]*string
		Shown []string
		Note  string
	}
}

type style struct {
	Numbers, Prefix, Suffix string
	Decimals                *int
}

func (s style) number() numberStyle {
	return numberStyle{kind: s.Numbers, decimals: s.Decimals, prefix: s.Prefix, suffix: s.Suffix}
}

func readCases(t *testing.T) (c cases) {
	t.Helper()
	content, err := os.ReadFile("../../web/src/charts/reportCases.json")
	if err == nil {
		err = json.Unmarshal(content, &c)
	}
	if err != nil || len(c.Numbers)*len(c.Cells)*len(c.Changes)*len(c.Lines)*len(c.Bars)*len(c.Pies)*len(c.Figures)*len(c.Tables) == 0 {
		t.Fatalf("the cases cannot be read: %v", err)
	}
	return c
}

func TestNumbersAreThoseOfTheApp(t *testing.T) {
	c := readCases(t)
	for _, test := range c.Numbers {
		if got := test.Style.number().write(test.Text); got != test.Written {
			t.Errorf("%+v writes %s as %s, want %s", test.Style, test.Text, got, test.Written)
		}
	}
	for _, test := range c.Cells {
		if got := styleOfColumn(test.Column, true).write(test.Text); got != test.Written {
			t.Errorf("%s in the column %s is %s, want %s", test.Text, test.Column, got, test.Written)
		}
	}
	for _, test := range c.Changes {
		if got := test.Style.number().compare(test.Now, test.Before, "before"); got != test.Written {
			t.Errorf("the change is %q, want %q", got, test.Written)
		}
	}
}

func TestNumbersThatAreTooLongStay(t *testing.T) {
	for _, text := range []string{"1e999999", strings.Repeat("1", maxDigits+1)} {
		if got := (numberStyle{}).write(text); got != text {
			t.Errorf("%s is %s", text, got)
		}
	}
}

func TestReferences(t *testing.T) {
	for name, want := range map[string]bool{"order_id": true, "orderID": true, "year": true, "no": true, "casino": false, "amount_paid": false, "sales_per_year": false, "highestBid": false} {
		if got := timeline.IsReference(name); got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
