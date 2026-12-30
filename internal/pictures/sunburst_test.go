package pictures

import (
	"errors"
	"math"
	"testing"

	"github.com/Sealos/plotgres/internal/testrace"
)

func TestArcsAreAsLargeAsTheirParts(t *testing.T) {
	portions := []Portion{{Size: 0.4}, {Size: 0.2}, {Size: 0.1}, {Size: 0.1}}
	for i, end := range endsOf(portions, 0.2, 0.6) {
		if want := []float64{0.4, 0.5, 0.55, 0.6}[i]; math.Abs(end-want) > 1e-9 {
			t.Errorf("part %d ends at %v, want %v", i, end, want)
		}
	}
}

func TestASunburst(t *testing.T) {
	testrace.SkipDrawing(t)
	two := Sunburst{Total: "€177,100", Portions: treemapExample().Portions, Shares: []string{"63.8%", "23.7%", "9.2%", "3.4%"}}
	if p, _ := drawn(t, "sunburst", two); p.Height > 340 {
		t.Errorf("it is %d high", p.Height)
	}
	four := Sunburst{Total: "123,456,789,012.25"}
	for i, name := range []string{"Europe", "America", "A continent with a long name", "Asia", "Africa", "Oceania", "Antarctica", "Other (3)"} {
		size := 1 / float64(i+1)
		color := (i + 1) % 8
		portion := Portion{Name: name, Text: "1,234", Size: size, Color: color}
		for _, country := range []string{"One", "Two"} {
			inside := Portion{Name: country, Text: "1", Size: size / 2, Color: color}
			for _, channel := range []string{"Mail", "Search"} {
				inside.Parts = append(inside.Parts, Portion{Name: channel, Text: "1", Size: size / 4, Color: color, Parts: []Portion{{Name: "Phone", Text: "1", Size: size / 4, Color: color}}})
			}
			portion.Parts = append(portion.Parts, inside)
		}
		four.Portions, four.Shares = append(four.Portions, portion), append(four.Shares, "12.5%")
	}
	if p, _ := drawn(t, "sunburst-four", four); !p.NamesLeftOut {
		t.Error("every name has room")
	}
	whole := Sunburst{Total: "5", Portions: []Portion{{Name: "All", Text: "5", Size: 1, Color: 1, Parts: []Portion{{Name: "Everything", Text: "5", Size: 1, Color: 1}}}}, Shares: []string{"100%"}}
	drawn(t, "sunburst-whole", whole)
	whole.Portions[0].Parts[0].Name = "東京"
	if _, err := whole.Draw(t.Context()); !errors.Is(err, ErrLetters) {
		t.Errorf("letters that the font lacks: %v", err)
	}
}
