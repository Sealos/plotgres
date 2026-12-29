package reports

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/testrace"
)

func TestAPictureOfAHistogram(t *testing.T) {
	testrace.SkipDrawing(t)
	columns := []query.Column{{Name: "bin_from", Type: "numeric"}, {Name: "bin_to", Type: "numeric"}, {Name: "value_count", Type: "bigint"}}
	v := questions.Visualization{Type: questions.Histogram, NumberPrefix: "€", ShowLabels: true}
	table := func(v questions.Visualization) *table {
		all := textRows([]string{"0", "10", "120"}, []string{"10", "20", "1500"}, []string{"20", "30", "900"}, []string{"40", "50", "60"})
		return chartTable(t, v, columns, append(all, []*string{nil, nil, all[3][2]}))
	}
	p := pictureOf(t, table(v))
	if p == nil {
		t.Fatal("there is no picture")
	}
	if directory := os.Getenv("PICTURES_DIR"); directory != "" {
		if err := os.WriteFile(filepath.Join(directory, "histogram.png"), p.PNG, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if want := "Orders. Histogram with 5 groups: €0 to €10: 120, €10 to €20: 1,500, €20 to €30: 900, €30 to €40: 0, €40 to €50: 60."; p.Alt != want {
		t.Errorf("the text is %q", p.Alt)
	}
	if want := "60 rows have no number, and are in no group."; p.Note != want {
		t.Errorf("the note is %q", p.Note)
	}
	v.Columns = []questions.Column{{Column: "value_count", Hidden: true}}
	if pictureOf(t, table(v)) != nil {
		t.Error("the picture shows a hidden column")
	}
}
