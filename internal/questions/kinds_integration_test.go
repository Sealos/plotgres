//go:build integration

package questions

import (
	"fmt"
	"testing"

	"github.com/Sealos/plotgres/internal/store/storetest"
	"github.com/Sealos/plotgres/internal/testdb"
)

func TestMain(m *testing.M) { storetest.Main(m) }

// The constraints of the tables know the kinds too, and only a migration can change them.
func TestTheDatabaseTakesEveryKind(t *testing.T) {
	t.Parallel()
	db := testdb.Connect(t, storetest.New(t), testdb.Schema())
	// Without foreign keys, so that no question is needed.
	if _, err := db.Exec(t.Context(), "SET session_replication_role = replica"); err != nil {
		t.Fatal(err)
	}
	takes := func(kind ChartType, x any, column string, value any) bool {
		_, err := db.Exec(t.Context(), fmt.Sprintf(`INSERT INTO plotgres.visualizations (question_id, type, x_column, stacked, show_legend, show_labels, %s)
			VALUES (gen_random_uuid(), $1, $2, $3, true, false, $4)`, column), kind, x, false, value)
		return err == nil
	}
	for _, k := range ChartKinds() {
		var x, none any
		if k.Places {
			x = "x"
		} else {
			none = "x"
		}
		if takes(k.Type, x, "combine", "none") == k.Flows { // They need a group as well.
			t.Errorf("the database refuses the kind %s", k.Type)
		}
		if takes(k.Type, none, "combine", "none") != k.Whole || takes(k.Type, none, "group_column", "g") && !k.Whole && !k.Located {
			t.Errorf("the database takes the kind %s with the axis %v", k.Type, none)
		}
		if got := takes(k.Type, x, "group_column", "g"); got != k.Groups && k.Type != Pie { // It ignores them.
			t.Errorf("the database takes the kind %s with groups: %t", k.Type, got)
		}
		if got := takes(k.Type, x, "compare_column", "c"); got != k.Compares {
			t.Errorf("the database takes the kind %s with a comparison: %t", k.Type, got)
		}
		if _, err := db.Exec(t.Context(), `INSERT INTO plotgres.visualizations (question_id, type, x_column, stacked, show_legend, show_labels)
			VALUES (gen_random_uuid(), $1, $2, true, true, false)`, k.Type, x); (err == nil) != k.Stacks {
			t.Errorf("the database takes the kind %s as a stack: %v", k.Type, err)
		}
	}
	if takes("bar", "x", "show_shading", true) || !takes("pivot", "x", "show_shading", true) {
		t.Error("only a pivot table can be shaded")
	}
	levels := func(kind ChartType, group any, columns ...any) bool {
		_, err := db.Exec(t.Context(), `INSERT INTO plotgres.visualizations (question_id, type, x_column, group_column, stacked, show_legend, show_labels, level_columns)
			VALUES (gen_random_uuid(), $1, 'x', $2, false, true, false, $3::text[])`, kind, group, append([]any{}, columns...))
		return err == nil
	}
	if !levels(Sunburst, "g") || !levels(Sunburst, "g", "a", "b") {
		t.Error("the database refuses the rings of a sunburst")
	}
	if levels(Sunburst, "g", "a", "b", "c") || levels(Sunburst, nil, "a") || levels(Sunburst, "g", nil) || levels(Sunburst, "g", "") || levels(Treemap, "g", "a") {
		t.Error("the database takes rings that nobody can draw")
	}
	if takes("unknown", "x", "combine", "none") {
		t.Error("the database takes an unknown kind")
	}
}
