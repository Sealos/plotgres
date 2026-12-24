package questions

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestAxesAndGoalsAreChecked(t *testing.T) {
	x, target, limit := "month", "target", 100.0
	left, right, line := Series{Column: "revenue"}, Series{Column: "rate", RightAxis: true}, Series{Column: "rate", AsLine: true, RightAxis: true}
	number, column := Goal{Value: &limit}, Goal{Column: &target, Label: "Target"}
	chart := func(kind ChartType, series ...Series) Visualization {
		return Visualization{Type: kind, XColumn: &x, Series: series}
	}
	with := func(v Visualization, change func(*Visualization)) Visualization { change(&v); return v }
	goals := func(v Visualization, goals ...Goal) Visualization { v.Goals = goals; return v }
	// The chart draws eight of them.
	nine := func(onLeft int) Visualization {
		v := chart(Line, slices.Repeat([]Series{right}, 9)...)
		v.Series[onLeft].RightAxis = false
		return v
	}
	for name, test := range map[string]struct {
		v     Visualization
		words string // empty if it is valid
	}{
		"two axes for lines":        {chart(Line, left, right), ""},
		"two axes for areas":        {chart(Area, left, right), ""},
		"bars and a line":           {chart(Bar, left, Series{Column: "rate", AsLine: true}), ""},
		"bars and a line on right":  {chart(Bar, left, line), ""},
		"bars on both axes":         {chart(Bar, left, right), "as a line"},
		"a line among lines":        {chart(Line, left, Series{Column: "rate", AsLine: true}), "Only a series of a bar chart"},
		"dots on both axes":         {chart(Scatter, left, right), "second axis"},
		"a pie with an axis":        {chart(Pie, right), "second axis"},
		"nothing on the left":       {chart(Line, right), "left axis"},
		"the eighth on the left":    {nine(7), ""},
		"only the ninth on left":    {nine(8), "drawn"},
		"groups on both axes":       {with(chart(Line, left, right), func(v *Visualization) { v.GroupColumn = &x }), "same way"},
		"goals":                     {goals(chart(Bar, left), number, column), ""},
		"goals among dots":          {goals(chart(Scatter, left), number), ""},
		"goals of a pie":            {goals(chart(Pie, left), number), "with axes"},
		"goals of a table":          {goals(Visualization{Type: Table}, number), "with axes"},
		"a goal without a number":   {goals(chart(Bar, left), Goal{Label: "x"}), "either a value or a column"},
		"a goal with both":          {goals(chart(Bar, left), Goal{Value: &limit, Column: &target}), "either a value or a column"},
		"a goal without its axis":   {goals(chart(Bar, left), Goal{Value: &limit, RightAxis: true}), "right axis"},
		"a goal on the right":       {goals(chart(Bar, left, line), Goal{Value: &limit, RightAxis: true}), ""},
		"five goals":                {goals(chart(Bar, left), number, number, number, number, number), "at most 4"},
		"shades":                    {with(chart(Pivot, left), func(v *Visualization) { v.ShowShading = true }), ""},
		"shades of bars":            {with(chart(Bar, left), func(v *Visualization) { v.ShowShading = true }), "pivot"},
		"too many decimals":         {with(chart(Line, left, right), func(v *Visualization) { eleven := 11; v.RightDecimals = &eleven }), "decimals"},
		"an unknown way of numbers": {with(chart(Line, left, right), func(v *Visualization) { v.RightNumberStyle = "roman" }), "right_number_style"},
	} {
		if err := test.v.validate(); (err == nil) != (test.words == "") || err != nil && !strings.Contains(fmt.Sprint(err), test.words) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if names := goals(chart(Bar, left, line), number, column).UsedColumns(); !slices.Equal(names, []string{"month", "revenue", "rate", "target"}) {
		t.Errorf("the chart uses %v", names)
	}
}

func TestTwoAxesNeedTwoUnits(t *testing.T) {
	v := Visualization{Type: Line, Series: []Series{{Column: "a"}, {Column: "b", RightAxis: true}}}
	if !v.HasSameUnits() {
		t.Error("numbers without a unit have the same one")
	}
	percent, euros := v, v
	percent.RightNumberStyle, euros.NumberPrefix = "percent", "€"
	if percent.HasSameUnits() || euros.HasSameUnits() {
		t.Error("different units count as the same")
	}
	if one := (Visualization{Type: Line, Series: []Series{{Column: "a"}}}); one.HasSameUnits() {
		t.Error("one axis has no other unit")
	}
}
