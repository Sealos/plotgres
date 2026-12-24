package query

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Every call is one that postgisSQL looks for before.
func TestEveryFunctionForPlacesIsKnown(t *testing.T) {
	sql, _ := convertingSQL("SELECT 1", []Column{{Type: "geometry", postgis: "gis"}, {Type: "geography", postgis: "gis"}}, true)
	called := map[string]bool{}
	for _, match := range regexp.MustCompile(`"gis"\.(\w+)\(`).FindAllStringSubmatch(sql, -1) {
		called[strings.ToLower(match[1])] = true
	}
	known := map[string]bool{}
	for _, signature := range placeFunctions {
		name, _, _ := strings.Cut(signature, "(")
		known[name] = true
		if !called[name] {
			t.Errorf("nothing calls %s", name)
		}
	}
	for name := range called {
		if !known[name] {
			t.Errorf("%s is not in placeFunctions", name)
		}
	}
	if _, rest, _ := strings.Cut(sql, "FROM (SELECT * FROM (\n"); strings.Contains(rest, "ST_") {
		t.Errorf("something is converted behind the statement: %s", rest)
	}
}

type received struct {
	columns int
	rows    []string
	refuses error
}

func (r *received) Columns(context.Context, []Column) error { r.columns++; return nil }
func (r *received) Row(_ context.Context, values [][]byte) error {
	r.rows = append(r.rows, string(values[0]))
	return r.refuses
}

func TestHolderKeepsTheBeginning(t *testing.T) {
	ctx, to := t.Context(), &received{}
	h := &holder{to: to}
	row := func(value string) {
		t.Helper()
		buffer := []byte(value)
		if err := h.Row(ctx, [][]byte{buffer}); err != nil {
			t.Fatal(err)
		}
		clear(buffer) // The values are valid only during the call.
	}
	_ = h.Columns(ctx, []Column{{Name: "a"}})
	row("1")
	row("2")
	if to.columns != 0 || to.rows != nil || h.passes {
		t.Errorf("too early: %+v", to)
	}
	row(strings.Repeat("x", maxHeld))
	row("4")
	if err := h.pass(ctx); err != nil {
		t.Fatal(err)
	}
	if to.columns != 1 || len(to.rows) != 4 || !slices.Equal(to.rows[:2], []string{"1", "2"}) || to.rows[3] != "4" {
		t.Errorf("%d columns and %d rows", to.columns, len(to.rows))
	}

	// Whoever wants only two rows gets them as soon as there is another one.
	few := &received{}
	h = &holder{to: few, enough: 2}
	_ = h.Columns(ctx, nil)
	row("1")
	row("2")
	if few.rows != nil {
		t.Errorf("too early: %v", few.rows)
	}
	if row("3"); len(few.rows) != 3 {
		t.Errorf("after enough rows: %v", few.rows)
	}

	refused := errors.New("enough")
	h = &holder{to: &received{refuses: refused}}
	_ = h.Columns(ctx, nil)
	row("1")
	if err := h.pass(ctx); !errors.Is(err, refused) {
		t.Errorf("got %v", err)
	}
}
