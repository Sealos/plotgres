package reports

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/testrace"
)

func TestAPictureOfATreemap(t *testing.T) {
	testrace.SkipDrawing(t)
	region, product := "region", "product"
	columns := []query.Column{{Name: region, Type: "text"}, {Name: product, Type: "text"}, {Name: "sales", Type: "numeric"}}
	v := questions.Visualization{Type: questions.Treemap, XColumn: &region, GroupColumn: &product, Series: []questions.Series{{Column: "sales"}}, NumberPrefix: "€"}
	rows := textRows([]string{"North", "Shoes", "1500"}, []string{"North", "Hats", "500"}, []string{"South", "Shoes", "900"}, []string{"South", "Hats", "0"}, []string{"North", "Hats", "100"})
	p := pictureOf(t, chartTable(t, v, columns, rows))
	if p == nil {
		t.Fatal("there is no picture")
	}
	if directory := os.Getenv("PICTURES_DIR"); directory != "" {
		if err := os.WriteFile(filepath.Join(directory, "treemap-report.png"), p.PNG, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if want := "Orders. Treemap of sales, €3,000 in total: North €2,100 (70%) with Shoes €1,500 (50%), Hats €600 (20%); South €900 (30%) with Shoes €900 (30%)."; p.Alt != want {
		t.Errorf("the text is %q", p.Alt)
	}
	if want := "1 row is not shown because it is zero. 1 part adds up several rows."; p.Note != want {
		t.Errorf("the note is %q", p.Note)
	}
	v.Columns = []questions.Column{{Column: product, Hidden: true}}
	if pictureOf(t, chartTable(t, v, columns, rows)) != nil {
		t.Error("the picture shows a hidden column")
	}
}

func TestATreeOfManyRowsIsQuick(t *testing.T) {
	region, product := "region", "product"
	columns := []query.Column{{Name: region, Type: "text"}, {Name: product, Type: "text"}, {Name: "sales", Type: "numeric"}}
	v := questions.Visualization{Type: questions.Treemap, XColumn: &region, GroupColumn: &product, Series: []questions.Series{{Column: "sales"}}}
	rows := make([][]*string, 9000)
	for i := range rows {
		one, two, three := strconv.Itoa(i%40), strconv.Itoa(i), strconv.Itoa(i)+".25"
		rows[i] = []*string{&one, &two, &three}
	}
	table := chartTable(t, v, columns, rows)
	start := time.Now()
	if _, _, ok := table.plan.tree(table.columns); !ok || time.Since(start) > 5*time.Second {
		t.Errorf("there is a tree: %t, after %s", ok, time.Since(start))
	}
}
