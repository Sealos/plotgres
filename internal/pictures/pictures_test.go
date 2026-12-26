package pictures

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"golang.org/x/image/font/sfnt"

	"github.com/Sealos/plotgres/internal/testrace"
)

func write(value, _, _ float64) string { return strconv.FormatFloat(value, 'g', 12, 64) }

func names(count int) []string {
	all := make([]string, count)
	for i := range all {
		all[i] = "Place " + strconv.Itoa(i+1)
	}
	return all
}

func wave(count int, base, size float64) []float64 {
	values := make([]float64, count)
	for i := range values {
		values[i] = math.Round(base + size*math.Sin(float64(i)/float64(count)*7+base))
	}
	return values
}

func lines(count, places int, form Form, stacks bool) Chart {
	c := Chart{Across: Across{Names: names(places)}, Left: Up{Write: write}, GoingOn: -1, FromZero: form != Line}
	for i := range count {
		c.Series = append(c.Series, Series{Name: "Series " + strconv.Itoa(i+1), Color: i + 1, Form: form, Stacks: stacks, Values: wave(places, float64(30+12*i), 20)})
	}
	return c
}

// drawn returns the picture. With PICTURES_DIR, it is also saved there, to look at it.
func drawn(t *testing.T, name string, what interface {
	Draw(ctx context.Context) (*Picture, error)
}) (*Picture, image.Image) {
	t.Helper()
	p, err := what.Draw(t.Context())
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if directory := os.Getenv("PICTURES_DIR"); directory != "" {
		if err := os.WriteFile(filepath.Join(directory, name+".png"), p.PNG, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read, err := png.Decode(bytes.NewReader(p.PNG))
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if size := read.Bounds().Size(); size.X != p.Width*scale || size.Y < (p.Height-1)*scale || size.Y > p.Height*scale {
		t.Errorf("%s: %v pixels for %d by %d", name, size, p.Width, p.Height)
	}
	return p, read
}

func TestEveryForm(t *testing.T) {
	testrace.SkipDrawing(t)
	for _, form := range []struct {
		name string
		form Form
	}{{"line", Line}, {"area", Area}, {"bar", Bar}} {
		for _, count := range []int{1, 2, 8} {
			drawn(t, form.name+"-"+strconv.Itoa(count), lines(count, 12, form.form, false))
			drawn(t, form.name+"-stacked-"+strconv.Itoa(count), lines(count, 12, form.form, true))
		}
		drawn(t, form.name+"-many", lines(2, 400, form.form, false))
		drawn(t, form.name+"-one-place", lines(2, 1, form.form, false))
	}
	goals := lines(2, 12, Line, false)
	goals.GoingOn, goals.Left.Title, goals.Across.Title = 11, "Orders", "Month"
	goals.Goals = []Goal{{Name: "Target", Number: "45", Values: slices.Repeat([]float64{45}, 12), Constant: true}, {Name: "Plan", Values: wave(12, 50, 5)}, {Name: "Limit", Number: "47", Values: slices.Repeat([]float64{47}, 12), Constant: true}}
	drawn(t, "goals", goals)
	axes := lines(2, 12, Bar, false)
	axes.GoingOn, axes.Series[1].Form, axes.Series[1].Right, axes.Series[1].Values = 11, Line, true, wave(12, 0, 3)
	axes.Left.Title, axes.Right = "Revenue", Up{Title: "Change", Write: write}
	drawn(t, "two-axes", axes)
	both := lines(2, 24, Line, false)
	both.Series[1].Right, both.Right = true, Up{Write: write}
	drawn(t, "two-axes-lines", both)
	gaps := lines(2, 12, Line, false)
	gaps.Series[0].Values[1], gaps.Series[0].Values[3], gaps.Series[1].Values[6] = math.NaN(), math.NaN(), math.NaN()
	drawn(t, "gaps", gaps)
	below := lines(3, 8, Bar, true)
	below.Series[1].Values = wave(8, -20, 10)
	drawn(t, "below-zero", below)
	labels := lines(1, 12, Bar, false)
	for _, v := range labels.Series[0].Values {
		labels.Series[0].Labels = append(labels.Series[0].Labels, write(v, 0, 0))
	}
	drawn(t, "labels", labels)
	long := lines(1, 7, Bar, false)
	for i := range long.Across.Names {
		long.Across.Names[i] = "A rather long name of a thing, number " + strconv.Itoa(i)
	}
	if p, _ := drawn(t, "long-names", long); !p.NamesLeftOut {
		t.Error("nobody is told that names are missing")
	}
	drawn(t, "lying", Lying{Rows: []Row{{"Rome", 1, 1200, "1,200"}, {"Zürich and everything around it, as far as one can walk", 1, 800, "800"}, {"Kraków", 1, 0, "0"}, {"NULL", 1, math.NaN(), "NULL"}}})
	pie := Pie{}
	for i := range 8 {
		pie.Rows = append(pie.Rows, Row{"Slice " + strconv.Itoa(i+1), (i + 1) % 9, float64(100 - 12*i), strconv.Itoa(100 - 12*i)})
		pie.Shares = append(pie.Shares, strconv.Itoa(20-i)+"%")
	}
	drawn(t, "pie", pie)
	drawn(t, "pie-whole", Pie{Rows: []Row{{"Everything", 1, 5, "5"}, {"Nothing", 2, 0, "0"}}, Shares: []string{"100%", "0%"}})
}

func TestNumbersOfAnySize(t *testing.T) {
	testrace.SkipDrawing(t)
	for name, values := range map[string][]float64{
		"zeros":     {0, 0, 0},
		"huge":      {1e300, -1e300, 5e299},
		"tiny":      {1e-300, 2e-300, 3e-300},
		"close":     {1e15 + 1, 1e15 + 2, 1e15 + 3},
		"the same":  {7, 7, 7},
		"below":     {-3, -2, -5},
		"one alone": {math.NaN(), 4, math.NaN()},
	} {
		for _, form := range []Form{Line, Area, Bar} {
			c := lines(1, 3, form, false)
			c.Series[0].Values = values
			drawn(t, "size-"+name, c)
			c.Across = Across{At: []float64{-1e300, 0, 1e300}}
			least, most := -1.0, 1.0
			c.Left.Least, c.Left.Most = &least, &most
			drawn(t, "size-fixed", c)
		}
	}
}

func TestLettersThatTheFontLacks(t *testing.T) {
	for text, known := range map[string]bool{
		"Zürich": true, "Zu\u0308rich": true, "Kraków": true, "Αθήνα": true, "Москва": true, "1\u202f000 €": true, "a\u00a0b": true, "≥ 5": true, "": true,
		"東京": false, "القاهرة": false, "תל אביב": false, "📦": false, "x\u0332": false, "a\u202eb": false, "a\u200db": false, "a\x00b": false, "กรุงเทพ": false, "\ufffd": true,
	} {
		_, err := Lying{Rows: []Row{{text, 1, 1, "1"}}}.Draw(t.Context())
		if known && err != nil || !known && !errors.Is(err, ErrLetters) {
			t.Errorf("%q: %v", text, err)
		}
	}
	// Each letter that counts as known can be seen, and is not the box that a font has for the others.
	p, err := newPen()
	if err != nil {
		t.Fatal(err)
	}
	shapeOf := func(glyph sfnt.GlyphIndex) sfnt.Segments {
		segments, err := p.font.LoadGlyph(&p.buffer, glyph, p.em, nil)
		if err != nil {
			t.Fatal(err)
		}
		return slices.Clone(segments)
	}
	missing, letters := shapeOf(0), 0
	for r := rune(0); r <= unicode.MaxRune; r++ {
		glyph := p.glyphOf(r)
		if glyph == 0 {
			continue
		}
		letters++
		if shape := shapeOf(glyph); len(shape) == 0 && !unicode.IsSpace(r) || slices.Equal(shape, missing) && r != unicode.ReplacementChar {
			t.Errorf("%U counts as known, and nobody can see it", r)
		}
	}
	if letters < 500 {
		t.Errorf("the font has only %d letters", letters)
	}
}

func TestEveryTextHasToBeKnown(t *testing.T) {
	const unknown = "東"
	for name, change := range map[string]func(*Chart){
		"place":  func(c *Chart) { c.Across.Names[0] = unknown },
		"series": func(c *Chart) { c.Series[1].Name = unknown },
		"title":  func(c *Chart) { c.Across.Title = unknown },
		"left":   func(c *Chart) { c.Left.Title = unknown },
		"goal":   func(c *Chart) { c.Goals = []Goal{{Name: unknown, Values: []float64{40, 40, 40}, Constant: true}} },
		"label":  func(c *Chart) { c.Series[0].Labels = []string{unknown, "", ""} },
		"number": func(c *Chart) { c.Left.Write = func(_, _, _ float64) string { return unknown } },
		"end":    func(c *Chart) { c.Across.Names[0] = strings.Repeat("long ", 100) + unknown },
	} {
		c := lines(2, 3, Line, false)
		change(&c)
		if _, err := c.Draw(t.Context()); !errors.Is(err, ErrLetters) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestDrawingStopsWithItsTime(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := lines(8, 10_000, Line, false).Draw(ctx); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	if _, err := (Lying{Rows: []Row{{"a", 1, 1, "1"}}}).Draw(ctx); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

// The ground is part of the picture: it is no hole through which the colour of a dark mail program shows.
func TestThePictureHasAGround(t *testing.T) {
	_, picture := drawn(t, "ground", lines(1, 3, Line, false))
	for _, at := range []image.Point{{}, {picture.Bounds().Dx() - 1, picture.Bounds().Dy() - 1}, {picture.Bounds().Dx() / 2, 4}} {
		if got := color.RGBAModel.Convert(picture.At(at.X, at.Y)); got != (color.RGBA{255, 255, 255, 255}) {
			t.Errorf("%v at %v", got, at)
		}
	}
}

func BenchmarkLargest(b *testing.B) {
	c := lines(8, 10_000, Line, false)
	c.Across.KeepWhole = true
	b.ReportAllocs()
	for b.Loop() {
		p, err := c.Draw(b.Context())
		if err != nil {
			b.Fatal(err)
		}
		b.ReportMetric(float64(len(p.PNG)), "bytes")
	}
}

func BenchmarkUsual(b *testing.B) {
	c := lines(3, 12, Line, false)
	b.ReportAllocs()
	for b.Loop() {
		p, err := c.Draw(b.Context())
		if err != nil {
			b.Fatal(err)
		}
		b.ReportMetric(float64(len(p.PNG)), "bytes")
	}
}

// A dash that ends almost where a line bends once kept a loop going for ever, whatever the time for it.
func TestDashesEnd(t *testing.T) {
	testrace.SkipDrawing(t)
	random := rand.New(rand.NewPCG(1, 2)) // The same each time.
	c := newCanvas(t.Context(), 200, 200)
	for range 2000 {
		points := make([]point, 30)
		for i := range points {
			points[i] = point{float64(i) * 200 / 29, random.Float64() * 200}
		}
		for _, dashes := range [][]float64{{6, 4}, {4, 3}, {2, 4}} {
			// Outside of the picture, so that only the dashes take time.
			c.clip = box{1000, 0, 1001, 200}
			c.line(ink, 1, points, dashes...)
		}
	}
	noisy := lines(8, 10_000, Line, false)
	for i := range noisy.Series {
		noisy.Series[i].Right = i > 0
		for j := range noisy.Series[i].Values {
			noisy.Series[i].Values[j] = random.Float64()
		}
	}
	noisy.Right = Up{Write: write}
	drawn(t, "noisy", noisy)
}

func TestALongNumberStandsBesideItsGauge(t *testing.T) {
	g := Gauge{Text: "0.30000000000000004", At: 0.6, Low: "0", High: "0.5", Current: -1, Goal: math.NaN(), Title: "Share"}
	drawn(t, "gauge-long", g)
	g.Text = strings.Repeat("9", 60)
	if _, err := g.Draw(t.Context()); !errors.Is(err, ErrRoom) {
		t.Error(err)
	}
}

// The number of a goal can have a long unit. The chart is still drawn.
func TestAGoalWithALongUnit(t *testing.T) {
	c := lines(1, 12, Line, false)
	c.Goals = []Goal{{Name: "Goal", Number: "1,234,567,890,123.45 new customers per month", Values: slices.Repeat([]float64{45}, 12), Constant: true}}
	drawn(t, "goal-long-unit", c)
	c.Goals[0].Number = strings.Repeat("9", 100)
	if _, err := c.Draw(t.Context()); !errors.Is(err, ErrRoom) {
		t.Error(err)
	}
}

func TestOnlyTheNameIsCutAndNeverItsNumber(t *testing.T) {
	p, err := newPen()
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("A long name ", 20)
	for _, number := range []string{"5", "1,000,000 to 2,000,000"} {
		if text, ok := p.withNumber(long, number, 240); !ok || !strings.HasSuffix(text, "…: "+number) || p.width(text) > 240 {
			t.Errorf("%q, %v", text, ok)
		}
	}
	if text, ok := p.withNumber(long, strings.Repeat("9", 60), 240); ok {
		t.Errorf("%q has room", text)
	}
	c := lines(1, 12, Line, false)
	c.Goals = []Goal{{Name: long, Number: "45", Values: slices.Repeat([]float64{45}, 12), Constant: true}}
	drawn(t, "goal-long", c)
	drawn(t, "gauge-names", Gauge{Text: "72", At: 0.72, Low: "0", High: "100", Current: 1, Goal: 0.8, GoalName: long, GoalNumber: "80", Title: long, Ranges: []Part{{0, 0.5, long, "0 to 50", "red"}, {0.5, 1, long, "50 to 100", "green"}}})
}

func TestNamesInSequence(t *testing.T) {
	for name, want := range map[string]bool{"2026-01": true, "1\u202f000": true, "1\u00a0000": true, "5 kg": false, "": false, "1\u0085": false} {
		if IsInSequence(name) != want {
			t.Errorf("%q", name)
		}
	}
}

// In grey, no shade looks like another one, and a country without a number has stripes.
func TestShadesCanBeToldApartWithoutColours(t *testing.T) {
	brightness := func(shade int) float64 {
		sum := 0.0
		for x := range 60 {
			for y := range 60 {
				red, green, blue, _ := shadeOf(shade).At(x, y).RGBA()
				sum += 0.2126*float64(red) + 0.7152*float64(green) + 0.0722*float64(blue)
			}
		}
		return sum / 3600 / 0xffff
	}
	for one := range len(steps) {
		for other := range one {
			if math.Abs(brightness(one)-brightness(other)) < 0.08 {
				t.Errorf("the shades %d and %d have %.2f and %.2f", other, one, brightness(other), brightness(one))
			}
		}
	}
	square := func(west float64, shade int) Region {
		corners := []Position{{40, west}, {40, west + 8}, {50, west + 8}, {50, west}}
		slices.Reverse(corners)
		return Region{Rings: []Ring{corners}, Shade: shade, Main: corners, Middle: Position{45, west + 4}, Dot: shade == 0}
	}
	r := Regions{Shades: []Shade{{1, "1"}, {3, "2"}, {5, "3"}, {0, "No number"}}}
	for i, shade := range []int{1, 2, 3, 4, 5, 0} {
		r.Areas = append(r.Areas, square(float64(9*i), shade))
	}
	drawn(t, "shades", r)
}

func TestALineStartsAtZeroIfThatCostsLittle(t *testing.T) {
	end := 20.0
	for _, test := range []struct {
		values []float64
		fixed  limits
		least  float64
	}{
		{[]float64{50, 100}, limits{}, 0},
		{[]float64{51, 100}, limits{}, 50},
		{[]float64{50, 100}, limits{least: &end}, 20},
	} {
		if got := singleAxis(test.values, false, test.fixed, 5).least; got != test.least {
			t.Errorf("The axis of %v starts at %v, want %v", test.values, got, test.least)
		}
	}
}
