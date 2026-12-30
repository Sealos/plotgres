package pictures

import (
	"encoding/json"
	"math"
	"os"
	"testing"

	"github.com/Sealos/plotgres/internal/testrace"
)

// The web app divides a treemap in the same way, and its tests read the same file.
func TestSquarifyIsThatOfTheWebApp(t *testing.T) {
	content, err := os.ReadFile("../../web/src/charts/squarifyCases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name  string
		Sizes []float64
		Box   [4]float64
		Boxes [][4]float64
	}
	if err := json.Unmarshal(content, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		boxes := squarify(c.Sizes, box{c.Box[0], c.Box[1], c.Box[0] + c.Box[2], c.Box[1] + c.Box[3]})
		if len(boxes) != len(c.Boxes) {
			t.Fatalf("%s: %d boxes", c.Name, len(boxes))
		}
		for i, b := range boxes {
			got := [4]float64{b.left, b.top, b.width(), b.height()}
			for side := range got {
				if math.Abs(got[side]-c.Boxes[i][side]) > 1e-6 {
					t.Errorf("%s: box %d is %v, want %v", c.Name, i, got, c.Boxes[i])
				}
			}
		}
	}
}

func treemapExample() Treemap {
	return Treemap{Portions: []Portion{
		{Name: "Bicycles", Text: "€112,900", Size: 0.56, Color: 3, Parts: []Portion{
			{Name: "City bikes", Text: "€48,200", Size: 0.25, Color: 3}, {Name: "Racing bikes", Text: "€39,100", Size: 0.19, Color: 3}, {Name: "Kids' bikes", Text: "€17,400", Size: 0.12, Color: 3},
		}},
		{Name: "Clothing", Text: "€41,900", Size: 0.28, Color: 6, Parts: []Portion{{Name: "Jackets", Text: "€21,300", Size: 0.2, Color: 6}, {Name: "Gloves", Text: "€9,800", Size: 0.08, Color: 6}}},
		{Name: "Repairs", Text: "€16,300", Size: 0.12, Color: 1, Parts: []Portion{{Name: "Service once a year", Text: "€16,300", Size: 0.12, Color: 1}}},
		{Name: "Other (12)", Text: "€6,000", Size: 0.04, Color: Other},
	}}
}

func TestSmallAreasStayInside(t *testing.T) {
	for _, b := range []box{{16, 16, 416, 216}, {16, 16, 216, 416}} {
		small := divided([]Portion{{Size: 0.999}, {Size: 0.001}}, b, areaGap)[1]
		if small.left < b.left || small.top < b.top || small.right > b.right || small.bottom > b.bottom || small.width() < 1 || small.height() < 1 {
			t.Errorf("%v is not in %v", small, b)
		}
	}
}

func TestATreemap(t *testing.T) {
	testrace.SkipDrawing(t)
	if p, _ := drawn(t, "treemap", treemapExample()); p.NamesLeftOut {
		t.Error("a name is missing")
	}
	flat := Treemap{}
	for i := range 30 {
		flat.Portions = append(flat.Portions, Portion{Name: "City of " + string(rune('A'+i)), Text: "1,234", Size: 1 / float64(i+2), Color: max(8-i, 0)})
	}
	if p, _ := drawn(t, "treemap-flat", flat); !p.NamesLeftOut {
		t.Error("every name has room")
	}
	long := treemapExample()
	long.Portions[2].Name = "Repairs, inspections and everything else in the workshop"
	if p, _ := drawn(t, "treemap-long-heading", long); !p.NamesLeftOut {
		t.Error("a heading is cut, and nobody hears of it")
	}
	hidden := treemapExample()
	hidden.Portions[3] = Portion{Name: "東京", Text: "1", Size: 0.0001}
	if _, err := hidden.Draw(t.Context()); err == nil { // Also where it has no room anyway.
		t.Error("letters are missing, and nobody hears of it")
	}
}
