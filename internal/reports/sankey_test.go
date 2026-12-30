package reports

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/testrace"
)

func TestAPictureOfASankeyDiagram(t *testing.T) {
	testrace.SkipDrawing(t)
	columns := []query.Column{{Name: "page", Type: "text"}, {Name: "next", Type: "text"}, {Name: "visits", Type: "integer"}}
	next := "next"
	v := drawn(questions.Sankey, "page", "visits")
	v.GroupColumn = &next
	save := func(name string, content []byte) {
		if directory := os.Getenv("PICTURES_DIR"); directory != "" {
			if err := os.WriteFile(filepath.Join(directory, name), content, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	rows := textRows([]string{"Home", "Shop", "1200"}, []string{"Home", "Left", "800"}, []string{"Shop", "Paid", "300"}, []string{"Paid", "Home", "20"}, []string{"Shop", "Shop", "7"})
	p := pictureOf(t, chartTable(t, v, columns, rows))
	if p == nil {
		t.Fatal("there is no picture")
	}
	save("sankey-report.png", p.PNG)
	if want := "Orders. Sankey diagram of visits, from page to next, with 4 names and 4 flows: Home to Shop 1,200, Home to Left 800, Shop to Paid 300, Paid to Home 20."; p.Alt != want {
		t.Errorf("the text is %q", p.Alt)
	}
	if want := "Not shown: 1 row that starts and ends at the same name. 1 flow goes back to an earlier name, so it is dashed."; p.Note != want {
		t.Errorf("the note is %q", p.Note)
	}

	var chain [][]string
	for i := range 40 {
		chain = append(chain, []string{"Step " + strconv.Itoa(i+1), "Step " + strconv.Itoa(i+2), strconv.Itoa(1000 - i)})
	}
	chain = append(chain, []string{"Step 3", "Step 1", "1"})
	if p = pictureOf(t, chartTable(t, v, columns, textRows(chain...))); p == nil || p.Note != "1 flow goes back to an earlier name. The picture has the largest 25 of 41 flows." {
		t.Fatalf("a long chain: %+v", p)
	}
	save("sankey-chain.png", p.PNG)

	hidden := v
	hidden.Columns = []questions.Column{{Column: "next", Hidden: true}}
	if pictureOf(t, chartTable(t, hidden, columns, rows)) != nil {
		t.Error("the picture shows a hidden column")
	}
	v.GroupColumn = nil
	if pictureOf(t, chartTable(t, v, columns, rows)) != nil {
		t.Error("there is a picture without the names where the flows end")
	}
}
