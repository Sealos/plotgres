package reports

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/testrace"
)

func TestAPictureOfAWaterfall(t *testing.T) {
	testrace.SkipDrawing(t)
	columns := []query.Column{{Name: "step", Type: "text"}, {Name: "amount", Type: "numeric"}}
	v := drawn(questions.Waterfall, "step", "amount")
	v.ShowTotals, v.ShowLegend, v.NumberPrefix = true, true, "€"
	rows := textRows([]string{"Sales", "1200.50"}, []string{"Refunds", "-1500"}, []string{"Grants", "0"}, []string{"Interest", "700"})
	rows = append(rows, []*string{rows[0][0], nil})
	p := pictureOf(t, chartTable(t, v, columns, rows))
	if p == nil {
		t.Fatal("there is no picture")
	}
	if directory := os.Getenv("PICTURES_DIR"); directory != "" {
		if err := os.WriteFile(filepath.Join(directory, "waterfall.png"), p.PNG, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if want := "Orders. Waterfall chart of amount by step, with 5 steps: Sales +€1,200.50, running total €1,200.50; Refunds -€1,500, running total -€299.50; " +
		"Grants €0, running total -€299.50; Interest +€700, running total €400.50; Sales no value, running total €400.50; Total €400.50."; p.Alt != want {
		t.Errorf("the text is %q", p.Alt)
	}
	if want := "1 step without a value is not shown."; p.Note != want {
		t.Errorf("the note is %q", p.Note)
	}

	limited := chartTable(t, v, columns, rows)
	cut, err := limited.picture(t.Context(), "", query.Summary{Rows: 5, Limited: true})
	if err != nil || cut.Note != "1 step without a value is not shown. The total is left out because some rows may be missing." {
		t.Errorf("%+v, %v", cut, err)
	}
	v.Columns = []questions.Column{{Column: "amount", Hidden: true}}
	if pictureOf(t, chartTable(t, v, columns, rows)) != nil {
		t.Error("the picture shows a hidden column")
	}
}

func TestAWaterfallWritesItsZeros(t *testing.T) {
	testrace.SkipDrawing(t)
	v := drawn(questions.Waterfall, "step", "amount")
	v.ShowTotals, v.ShowLegend = true, true
	columns := []query.Column{{Name: "step", Type: "text"}, {Name: "amount", Type: "integer"}}
	for name, rows := range map[string][][]string{"zero-total": {{"a", "5"}, {"b", "0"}, {"c", "-5"}}, "all-zero": {{"a", "0"}, {"b", "0"}}, "all-down": {{"a", "-4"}, {"b", "-5"}}} {
		v.ShowTotals = name != "all-down"
		p := pictureOf(t, chartTable(t, v, columns, textRows(rows...)))
		if p == nil {
			t.Fatalf("%s has no picture", name)
		}
		if directory := os.Getenv("PICTURES_DIR"); directory != "" {
			if err := os.WriteFile(filepath.Join(directory, "waterfall-"+name+".png"), p.PNG, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestAWaterfallWithManySteps(t *testing.T) {
	testrace.SkipDrawing(t)
	v := drawn(questions.Waterfall, "day", "amount")
	v.ShowTotals, v.ShowLegend = true, true
	for _, days := range []int{120, 499, 500} {
		var rows [][]string
		for day := range days {
			rows = append(rows, []string{time.Date(2026, 1, 1+day, 0, 0, 0, 0, time.UTC).Format(time.DateOnly), []string{"5", "-3", "9"}[day%3]})
		}
		p := pictureOf(t, chartTable(t, v, []query.Column{{Name: "day", Type: "date"}, {Name: "amount", Type: "integer"}}, textRows(rows...)))
		if (p != nil) != (days < 500) {
			t.Errorf("%d days have a picture: %v", days, p != nil)
		}
		if directory := os.Getenv("PICTURES_DIR"); directory != "" && days == 120 && p != nil {
			if err := os.WriteFile(filepath.Join(directory, "waterfall-120.png"), p.PNG, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
