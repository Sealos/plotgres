package reports

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/pictures"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/testrace"
)

type markCase struct {
	At   float64
	Text string
}

type partCase struct {
	Label, Text       string
	Size              float64
	OfWhole, OfParent string
	Color             int
	Rows              []int
	Parts             []partCase
}

func (want partCase) is(got treePart) bool {
	rows := slices.Sorted(slices.Values(got.rows))
	return got.label == want.Label && got.text == want.Text && isClose(got.size, want.Size) && got.ofWhole == want.OfWhole && got.ofParent == want.OfParent &&
		got.color == want.Color && slices.Equal(rows, want.Rows) && slices.EqualFunc(want.Parts, got.parts, partCase.is)
}

// moreKinds is what the web app shows of the kinds of kinds.go.
type moreKinds struct {
	Notes []string
	Steps []struct {
		Label             string
		Value             *string
		Size              float64
		OfFirst, OfBefore string
	}
	Gauge *struct {
		Value     *string
		Low, High float64
		Ranges    []struct {
			Start, End   float64
			Label, Color string
		}
		Current  int
		Goal     *string
		GoalName string
	}
	Ticks []markCase
	Boxes []struct {
		Label                    string
		Marks                    []markCase
		Outliers                 []float64
		OutlierCount, ValueCount float64
	}
	Histogram *struct {
		Names    []string
		Counts   []float64
		From, To float64
	}
	Sankey *struct {
		// Nodes have their name, value, colour, layer, upper edge and height. Flows have the places of both nodes, their value, their share, whether
		// they go back, and their upper edges at both nodes.
		Nodes, Flows [][]any
	}
	Tree *struct {
		Total string
		Parts []partCase
	}
	Waterfall []struct {
		Name, Way     string
		From, To      float64
		Change, After string
	}
	Words   []string
	Shades  [][]any
	Regions [][]any
	// Unplaced are the names that fit no country and are not in the note.
	Unplaced []string
}

func isClose(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func (want moreKinds) check(t *testing.T, table *table) {
	t.Helper()
	var (
		notes []string
		same  bool
	)
	switch p := table.plan; {
	case want.Steps != nil:
		steps, said, _ := p.funnel(table.columns)
		notes, same = said, len(steps) == len(want.Steps)
		for i := range min(len(steps), len(want.Steps)) {
			got, w := steps[i], want.Steps[i]
			same = same && got.label == w.Label && reflect.DeepEqual(got.value, w.Value) && isClose(got.size, w.Size) && got.ofFirst == w.OfFirst && got.ofBefore == w.OfBefore
		}
		if !same {
			t.Errorf("steps\n%+v, want\n%+v", steps, want.Steps)
		}
	case want.Gauge != nil:
		g, said := p.gauge()
		w := want.Gauge
		notes, same = said, reflect.DeepEqual(g.value, w.Value) && g.low == w.Low && g.high == w.High && g.current == w.Current && reflect.DeepEqual(g.goal, w.Goal) && g.goalName == w.GoalName && len(g.ranges) == len(w.Ranges)
		for i := range min(len(g.ranges), len(w.Ranges)) {
			same = same && g.ranges[i] == gaugeRange{w.Ranges[i].Start, w.Ranges[i].End, w.Ranges[i].Label, w.Ranges[i].Color}
		}
		if !same {
			t.Errorf("gauge\n%+v, want\n%+v", g, w)
		}
	case want.Histogram != nil:
		h, said, _ := p.histogram(table.columns)
		w := want.Histogram
		notes, same = said, slices.Equal(h.names, w.Names) && slices.Equal(h.counts, w.Counts) && isClose(h.from, w.From) && isClose(h.to, w.To)
		if !same {
			t.Errorf("histogram\n%+v, want\n%+v", h, w)
		}
	case want.Sankey != nil:
		s, said, _ := p.sankey(table.columns)
		notes = said
		want.checkSankey(t, s)
	case want.Tree != nil:
		whole, said, _ := p.tree(table.columns)
		notes, same = said, whole.total == want.Tree.Total && slices.EqualFunc(want.Tree.Parts, whole.parts, partCase.is)
		if !same {
			t.Errorf("tree\n%+v, want\n%+v", whole, want.Tree)
		}
	case want.Waterfall != nil:
		steps, said, _ := p.waterfall(table.columns, false)
		notes, same = said, len(steps) == len(want.Waterfall)
		for i := range min(len(steps), len(want.Waterfall)) {
			got, w := steps[i], want.Waterfall[i]
			same = same && got.name == w.Name && got.way == w.Way && got.from == w.From && got.to == w.To && got.change == w.Change && got.after == w.After
		}
		if !same {
			t.Errorf("waterfall\n%+v, want\n%+v", steps, want.Waterfall)
		}
	case want.Boxes != nil:
		s, said, _ := p.spreads(table.columns, table.count)
		is := func(got spreadMark, w markCase) bool { return isClose(got.at, w.At) && got.text == w.Text }
		notes, same = said, slices.EqualFunc(s.ticks, want.Ticks, is) && len(s.boxes) == len(want.Boxes)
		for i := range min(len(s.boxes), len(want.Boxes)) {
			got, w := s.boxes[i], want.Boxes[i]
			same = same && got.label == w.Label && slices.EqualFunc([]spreadMark{got.low, got.q1, got.median, got.q3, got.high}, w.Marks, is) &&
				slices.EqualFunc(got.outliers, w.Outliers, isClose) && got.outlierCount == w.OutlierCount && got.valueCount == w.ValueCount
		}
		if !same {
			t.Errorf("boxes\n%+v, want\n%+v", s, want.Boxes)
		}
	default:
		known, err := readCountries()
		if err != nil {
			t.Fatal(err)
		}
		r, said, _ := p.regions(table.columns, known)
		notes = said
		var words, shades, regions []string
		for _, one := range r.ranked {
			words = append(words, one.called+": "+one.text)
		}
		for _, shade := range r.shades {
			shades = append(shades, fmt.Sprint([]any{shade.Shade, shade.Text}))
		}
		for _, one := range r.drawn {
			regions = append(regions, fmt.Sprint([]any{one.name, one.step, one.size < smallestRegion}))
		}
		printed := func(all [][]any) (texts []string) {
			for _, one := range all {
				texts = append(texts, fmt.Sprint(one))
			}
			return texts
		}
		// Of two countries that are as large, any can come first.
		wanted := printed(want.Regions)
		slices.Sort(regions)
		slices.Sort(wanted)
		if !slices.Equal(words, want.Words) || !slices.Equal(shades, printed(want.Shades)) || !slices.Equal(regions, wanted) || !slices.Equal(r.unplaced, want.Unplaced) {
			t.Errorf("%q %q %q, want %q %q %q", words, shades, regions, want.Words, printed(want.Shades), wanted)
		}
	}
	if !slices.Equal(notes, want.Notes) {
		t.Errorf("notes %q, want %q", notes, want.Notes)
	}
}

// checkSankey also checks where everything is, for a drawing that is 300 high.
func (want moreKinds) checkSankey(t *testing.T, s sankey) {
	t.Helper()
	flows := make([]pictures.Flow, len(s.flows))
	for i, f := range s.flows {
		flows[i] = f.Flow
	}
	placed, ends := pictures.PlaceFlows(len(s.nodes), flows, pictures.OrderFlows(len(s.nodes), flows), 300, 4)
	same := func(got, want []any) bool {
		return slices.EqualFunc(got, want, func(a, b any) bool {
			x, isNumber := a.(float64)
			y, _ := b.(float64)
			return isNumber && math.Abs(x-y) < 1e-5 || !isNumber && a == b
		})
	}
	var nodes, drawn [][]any
	for i, n := range s.nodes {
		nodes = append(nodes, []any{n.label, n.text, float64(n.color), float64(placed[i].Layer), placed[i].Top, placed[i].Height})
	}
	for i, f := range s.flows {
		drawn = append(drawn, []any{float64(f.From), float64(f.To), f.text, f.share, f.Back, ends[i].FromTop, ends[i].ToTop})
	}
	if !slices.EqualFunc(nodes, want.Sankey.Nodes, same) || !slices.EqualFunc(drawn, want.Sankey.Flows, same) {
		t.Errorf("sankey\n%v\n%v, want\n%v\n%v", nodes, drawn, want.Sankey.Nodes, want.Sankey.Flows)
	}
}

func TestNumbersAreReadAsInTheWebApp(t *testing.T) {
	for text, want := range map[string]float64{"5": 5, "\u00a05\ufeff": 5, "\u00855": math.NaN(), "0x1f": 31, "1_0": math.NaN(), "inf": math.NaN(), "5.": 5, ".5": 0.5, "1e999": math.Inf(1), "-Infinity": math.Inf(-1), "1e-999": 0, "0.0": 0, "x5": math.NaN(), "": math.NaN(), "text": math.NaN(), "NaN": math.NaN()} {
		if got := numberFrom(&text); got != want && !(math.IsNaN(got) && math.IsNaN(want)) {
			t.Errorf("%q is %v, want %v", text, got, want)
		}
	}
	if !math.IsNaN(numberFrom(nil)) {
		t.Error("NULL is a number")
	}
}

func TestNamesThatAreNoCountryStandBelowTheMap(t *testing.T) {
	rows := [][]string{{"DE", "1"}}
	for i := range 75 {
		rows = append(rows, []string{"Nowhere " + strconv.Itoa(i+1), "1"})
	}
	v := drawn(questions.Regions, "place", "people")
	v.Combine = "sum"
	p := pictureOf(t, chartTable(t, v, []query.Column{{Name: "place", Type: "text"}, {Name: "people", Type: "integer"}}, textRows(rows...)))
	if p == nil || !strings.Contains(p.Note, `"Nowhere 10" and 65 more.`) || !strings.Contains(p.Note, `No country either: "Nowhere 11", `) || !strings.Contains(p.Note, `"Nowhere 70", and 5 more.`) {
		t.Errorf("%+v", p)
	}
}

func TestTheTableOfABoxPlotHasNoListOfOutliers(t *testing.T) {
	table := chartTable(t, boxplot(), boxed, textRows(boxOf("Rome", 0)))
	section := table.section("Prices", query.Summary{Rows: 1})
	var names []string
	for _, column := range section.Table.Columns {
		names = append(names, column.Name)
	}
	if got := strings.Join(names, " "); got != "city low q1 median q3 high outlier_count value_count" || section.Table.Rest(1, 8) != "1 more column is not shown." {
		t.Errorf("%s: %s", got, section.Table.Rest(1, 8))
	}
	if len(table.plan.kept[6]) != 1 {
		t.Error("the picture has no outliers")
	}
}

func TestCountriesHaveTheirShapes(t *testing.T) {
	known, err := readCountries()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range known.all {
		if len(c.areas) == 0 || len(c.main) == 0 || c.size <= 0 || known.find(c.name) != c {
			t.Errorf("%s: %d areas, size %v", c.name, len(c.areas), c.size)
		}
	}
	for text, want := range map[string]string{"DE": "Germany", "deu": "Germany", "276": "Germany", " Deutschland ": "Germany", "40": "Austria", "004": "Afghanistan", "Côte d’Ivoire": "Côte d'Ivoire",
		"USA": "United States", "TÜRKİYE": "Turkey", "Bosnia-and_Herzegovina": "Bosnia and Herzegovina", "Kongo": "", "Korea": "", "America": "", "England": "", "South Korea": "Republic of Korea", "Sudan": "Sudan", "Atlantis": "", "": "", "999": "", "-99": "", "|": ""} {
		found := known.find(text)
		if found == nil && want != "" || found != nil && found.name != want {
			t.Errorf("%q is %+v, want %s", text, found, want)
		}
	}
	// France lies in Europe, though it has land elsewhere.
	if middle := known.find("FR").middle; middle.Longitude < -5 || middle.Longitude > 10 {
		t.Errorf("France is at %v", middle)
	}
}

var boxed = func() []query.Column {
	columns := []query.Column{{Name: "city", Type: "text"}}
	for _, name := range []string{"low", "q1", "median", "q3", "high"} {
		columns = append(columns, query.Column{Name: name, Type: "double precision"})
	}
	return append(columns, query.Column{Name: "outliers", Type: "double precision[]"}, query.Column{Name: "outlier_count", Type: "bigint"}, query.Column{Name: "value_count", Type: "bigint"})
}()

func boxOf(city string, from int) []string {
	text := func(n int) string { return strconv.Itoa(from + n) }
	return []string{city, text(0), text(10), text(16), text(24), text(40), "{" + text(60) + "," + text(66) + "}", "2", "500"}
}

func boxplot() questions.Visualization {
	city := "city"
	return questions.Visualization{Type: questions.Boxplot, XColumn: &city}
}

func TestMoreKindsHaveNoMoreThanTheTable(t *testing.T) {
	for _, hidden := range []string{"city", "low", "outliers", "value_count"} {
		v := boxplot()
		v.Columns = []questions.Column{{Column: hidden, Hidden: true}}
		if pictureOf(t, chartTable(t, v, boxed, textRows(boxOf("Rome", 0)))) != nil {
			t.Errorf("a box plot shows the hidden column %s", hidden)
		}
	}
	for _, kind := range []questions.ChartType{questions.Funnel, questions.Regions, questions.Gauge} {
		for _, hidden := range []string{"orders", "place", "target"} {
			target := "target"
			v := drawn(kind, "place", "orders")
			if v.Combine = "sum"; kind == questions.Gauge {
				v.XColumn, v.Goals = nil, []questions.Goal{{Column: &target}}
			}
			v.Columns = []questions.Column{{Column: hidden, Hidden: true}}
			table := chartTable(t, v, []query.Column{{Name: "place", Type: "text"}, {Name: "orders", Type: "integer"}, {Name: "target", Type: "integer"}}, textRows([]string{"DE", "5", "7"}))
			uses := hidden == "orders" || (hidden == "target") == (kind == questions.Gauge)
			if p := pictureOf(t, table); (p == nil) != uses {
				t.Errorf("a %s with the hidden column %s: %v", kind, hidden, p != nil)
			}
		}
	}
}

func TestMoreKindsHaveLimits(t *testing.T) {
	testrace.SkipDrawing(t)
	var steps, boxes [][]string
	for i := range 60 {
		steps, boxes = append(steps, []string{strconv.Itoa(i), "5"}), append(boxes, boxOf("City "+strconv.Itoa(i), i))
	}
	columns := []query.Column{{Name: "city", Type: "text"}, {Name: "orders", Type: "integer"}}
	if pictureOf(t, chartTable(t, drawn(questions.Funnel, "city", "orders"), columns, textRows(steps...))) != nil {
		t.Error("a funnel with 60 steps has a picture")
	}
	if p := pictureOf(t, chartTable(t, boxplot(), boxed, textRows(boxes...))); p == nil || p.Note != "The picture has the first 40 of 60 boxes." {
		t.Errorf("60 boxes: %+v", p)
	}
	// A gauge draws the first row only, so it does not matter how many are missing.
	gauge := drawn(questions.Gauge, "city", "orders")
	gauge.XColumn = nil
	if p, err := chartTable(t, gauge, columns, textRows(steps...)).picture(t.Context(), "", query.Summary{Truncation: query.TruncatedRows}); p == nil || err != nil {
		t.Errorf("a gauge of a result that was cut: %v", err)
	}
	_, err := chartTable(t, gauge, columns, textRows([]string{"a", strings.Repeat("9", 60)})).picture(t.Context(), "", query.Summary{})
	if !errors.Is(err, pictures.ErrRoom) {
		t.Errorf("a number that does not fit: %v", err)
	}
	gauge.Series[0].Label = "東京"
	if _, err = chartTable(t, gauge, columns, textRows([]string{"a", "1"})).picture(t.Context(), "", query.Summary{}); !errors.Is(err, pictures.ErrLetters) {
		t.Errorf("letters that the font lacks: %v", err)
	}
	// Numbers of any size leave the program running.
	for _, number := range []string{"1e300", "-1e300", "1e-300", "NaN", "Infinity", "-Infinity", "0"} {
		for _, v := range []questions.Visualization{gauge, drawn(questions.Funnel, "city", "orders"), drawn(questions.Regions, "city", "orders")} {
			v.Series = []questions.Series{{Column: "orders"}}
			numeric := []query.Column{{Name: "city", Type: "text"}, {Name: "orders", Type: "double precision"}}
			_, err := safely(func() (*delivery.Picture, error) {
				return chartTable(t, v, numeric, textRows([]string{"DE", number}, []string{"FR", "5"})).picture(t.Context(), "", query.Summary{})
			})
			if err != nil && !errors.Is(err, pictures.ErrRoom) {
				t.Errorf("%s of %s: %v", v.Type, number, err)
			}
		}
		row := boxOf("Rome", 0)
		row[5] = number
		if _, err := safely(func() (*delivery.Picture, error) {
			return chartTable(t, boxplot(), boxed, textRows(row)).picture(t.Context(), "", query.Summary{})
		}); err != nil && !errors.Is(err, pictures.ErrRoom) {
			t.Errorf("a box of %s: %v", number, err)
		}
	}
}

func TestAlternativeTextsOfMoreKinds(t *testing.T) {
	places := []query.Column{{Name: "place", Type: "text"}, {Name: "people", Type: "integer"}}
	low, high, goal := 0.0, 100.0, 75.0
	gauge := questions.Visualization{Type: questions.Gauge, YMin: &low, YMax: &high, Series: []questions.Series{{Column: "people"}}, Goals: []questions.Goal{{Value: &goal}},
		Ranges: []questions.Range{{From: 0, Label: "Low", Color: "red"}, {From: 50, Label: "Good", Color: "green"}}}
	oneRange := gauge
	oneRange.Ranges = []questions.Range{{From: 80, Label: "Good", Color: "green"}}
	regions := drawn(questions.Regions, "place", "people")
	regions.Combine = "sum"
	for want, table := range map[string]*table{
		"Orders. Funnel of people, with 3 steps: Visited 200, Paid 50 (25% of the first step), Back 40 (20% of the first step, 80% of the step before).": chartTable(t, drawn(questions.Funnel, "place", "people"), places,
			textRows([]string{"Visited", "200"}, []string{"Paid", "50"}, []string{"Back", "40"})),
		"Orders. Gauge of people: 72, between 0 and 100. It is in the range Good: 50 to 100. Its ranges are Low: 0 to 50, Good: 50 to 100. Goal: 75.": chartTable(t, gauge, places, textRows([]string{"x", "72"})),
		"Orders. Gauge of people: 72, between 0 and 100. Its only range is Good: 80 to 100. Goal: 75.":                                                chartTable(t, oneRange, places, textRows([]string{"x", "72"})),
		"Orders. Box plot, median by city. Rome: median 16, half from 10 to 24, whiskers from 0 to 40, 2 outliers, 500 values.":                       chartTable(t, boxplot(), boxed, textRows(boxOf("Rome", 0))),
		"Orders. Map of regions, people by place, the largest first. FR: 30, Germany: 10.":                                                            chartTable(t, regions, places, textRows([]string{"Germany", "10"}, []string{"FR", "30"})),
	} {
		if p := pictureOf(t, table); p == nil || p.Alt != want {
			t.Errorf("%+v, want %s", p, want)
		}
	}
}

// BenchmarkRegions is the slowest one, because it reads all shapes.
func BenchmarkRegions(b *testing.B) {
	v := drawn(questions.Regions, "place", "people")
	v.Combine = "sum"
	table := newTable(&questions.Question{Visualization: v}, 20, address.Public{})
	table.draws = true
	if err := table.Columns(b.Context(), []query.Column{{Name: "place", Type: "text"}, {Name: "people", Type: "integer"}}); err != nil {
		b.Fatal(err)
	}
	known, err := readCountries()
	if err != nil {
		b.Fatal(err)
	}
	for i, c := range known.all {
		if err := table.Row(b.Context(), [][]byte{[]byte(c.name), []byte(strconv.Itoa(i * i))}); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		p, err := table.picture(b.Context(), "", query.Summary{})
		if err != nil {
			b.Fatal(err)
		}
		b.ReportMetric(float64(len(p.PNG)), "bytes")
	}
}

// A count comes from a result, and SQL can say anything.
func TestCountsOfAnySizeAreWritten(t *testing.T) {
	for count, want := range map[float64]string{0: "0 values", 1: "1 value", 12345: "12,345 values", 1e19: "10,000,000,000,000,000,000 values"} {
		if got := pluralOf(count, "value", "values"); got != want {
			t.Errorf("%v is %q, want %q", count, got, want)
		}
	}
}
