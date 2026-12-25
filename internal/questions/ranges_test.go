package questions

import (
	"math"
	"testing"
)

func TestRangesOfGauges(t *testing.T) {
	number := func(n float64) *float64 { return &n }
	column, x := "target", "day"
	gauge := func(change func(*Visualization)) error {
		v := Visualization{Type: Gauge, Series: []Series{{Column: "score"}}, YMin: number(0), YMax: number(100), Ranges: []Range{{From: 0, Color: "red"}, {From: 50, Label: "Good", Color: "green"}}}
		change(&v)
		return v.validate()
	}
	for name, change := range map[string]func(*Visualization){
		"whole":              func(*Visualization) {},
		"without ends":       func(v *Visualization) { v.YMin, v.YMax = nil, nil },
		"a fixed goal":       func(v *Visualization) { v.Goals = []Goal{{Value: number(80)}} },
		"a goal of a column": func(v *Visualization) { v.Goals = []Goal{{Column: &column}} },
	} {
		if err := gauge(change); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, change := range map[string]func(*Visualization){
		"no series":             func(v *Visualization) { v.Series = nil },
		"an axis":               func(v *Visualization) { v.XColumn = &x },
		"groups":                func(v *Visualization) { v.GroupColumn = &x },
		"two goals":             func(v *Visualization) { v.Goals = []Goal{{Value: number(8)}, {Value: number(9)}} },
		"the ends reversed":     func(v *Visualization) { v.YMin = number(200) },
		"the same start twice":  func(v *Visualization) { v.Ranges[1].From = 0 },
		"a start above the end": func(v *Visualization) { v.Ranges[1].From = 100 },
		"no number":             func(v *Visualization) { v.Ranges[1].From = math.NaN() },
		"another colour":        func(v *Visualization) { v.Ranges[1].Color = "pink" },
		"a name with a break":   func(v *Visualization) { v.Ranges[1].Label = "a\nb" },
		"nine ranges":           func(v *Visualization) { v.Ranges, v.YMax = make([]Range, 9), nil },
		"another kind":          func(v *Visualization) { v.Type = KPI },
	} {
		if gauge(change) == nil {
			t.Errorf("%s is taken", name)
		}
	}
}
