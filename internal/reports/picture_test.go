package reports

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"log/slog"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/email"
	"github.com/Sealos/plotgres/internal/pictures"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/testrace"
	"github.com/Sealos/plotgres/internal/timeline"
)

// chartTable is a table that wants a picture.
func chartTable(t *testing.T, v questions.Visualization, columns []query.Column, rows [][]*string) *table {
	t.Helper()
	table := newTable(&questions.Question{Visualization: v}, 20, address.MustParse("https://plotgres.example.org"))
	table.draws = true
	if err := table.Columns(t.Context(), columns); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		values := make([][]byte, len(row))
		for i, value := range row {
			if value != nil {
				values[i] = []byte(*value)
			}
		}
		if err := table.Row(t.Context(), values); err != nil {
			t.Fatal(err)
		}
	}
	return table
}

func textRows(rows ...[]string) [][]*string {
	all := make([][]*string, len(rows))
	for i, row := range rows {
		for c := range row {
			all[i] = append(all[i], &row[c])
		}
	}
	return all
}

// shownSeries is what the web app and a report have in common.
type shownSeries struct {
	Label  string     `json:"label"`
	Color  int        `json:"color"`
	Texts  []*string  `json:"texts"`
	Values []*float64 `json:"numbers"`
	Line   bool       `json:"line"`
	Right  bool       `json:"right"`
	Stacks bool       `json:"stacks"`
}

func orNull(numbers []float64) []*float64 {
	all := make([]*float64, len(numbers))
	for i := range numbers {
		if !math.IsNaN(numbers[i]) {
			all[i] = &numbers[i]
		}
	}
	return all
}

func TestPicturesShowWhatTheWebAppShows(t *testing.T) {
	testrace.SkipDrawing(t)
	content, err := os.ReadFile("../../web/src/charts/pictureCases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name          string
		Visualization json.RawMessage
		Columns       []query.Column
		Rows          [][]*string
		Drawn         *struct {
			Form   string
			At     []float64
			Names  []string
			Series []shownSeries
			Goals  []struct {
				Label    string
				Numbers  []*float64
				Constant *string
			}
			Slices []struct {
				Label, Text string
				Value       float64
				Color       int
			}
			moreKinds
		}
	}
	if err := json.Unmarshal(content, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			var v struct {
				questions.Visualization
				Series []json.RawMessage `json:"series"`
			}
			if err := json.Unmarshal(c.Visualization, &v); err != nil {
				t.Fatal(err)
			}
			v.DateStyle, v.Visualization.Series = "iso", nil
			for _, raw := range v.Series {
				var s questions.Series
				if json.Unmarshal(raw, &s.Column) != nil {
					if err := json.Unmarshal(raw, &s); err != nil {
						t.Fatal(err)
					}
				}
				v.Visualization.Series = append(v.Visualization.Series, s)
			}
			table := chartTable(t, v.Visualization, c.Columns, c.Rows)
			picture, err := table.picture(t.Context(), "", query.Summary{Rows: int64(len(c.Rows))})
			if err != nil || (picture == nil) != (c.Drawn == nil) {
				t.Fatalf("picture: %v, %v", picture != nil, err)
			}
			if c.Drawn == nil {
				return
			}
			if c.Drawn.Notes != nil {
				c.Drawn.check(t, table)
				return
			}
			if c.Drawn.Slices != nil {
				parts, _, _ := table.plan.slices(table.columns)
				if len(parts) != len(c.Drawn.Slices) {
					t.Fatalf("%d slices", len(parts))
				}
				for i, want := range c.Drawn.Slices {
					if got := parts[i]; got.label != want.Label || got.text != want.Text || got.value != want.Value || got.color != want.Color {
						t.Errorf("slice %d: %+v, want %+v", i, got, want)
					}
				}
				return
			}
			m, _ := table.plan.chart(table.columns, timeline.Moment{})
			if form := map[pictures.Form]string{pictures.Line: "line", pictures.Area: "area", pictures.Bar: "bar"}[m.form]; form != c.Drawn.Form || !reflect.DeepEqual(m.at, c.Drawn.At) || !slices.Equal(m.names, c.Drawn.Names) {
				t.Errorf("%s at %v with %q, want %s at %v with %q", form, m.at, m.names, c.Drawn.Form, c.Drawn.At, c.Drawn.Names)
			}
			got := make([]shownSeries, len(m.series))
			for i, s := range m.series {
				got[i] = shownSeries{s.label, s.color, s.texts, orNull(s.numbers), s.asLine, s.right, s.stacks}
			}
			if !reflect.DeepEqual(got, c.Drawn.Series) {
				one, _ := json.Marshal(got)
				other, _ := json.Marshal(c.Drawn.Series)
				t.Errorf("series\n%s, want\n%s", one, other)
			}
			if len(m.goals) != len(c.Drawn.Goals) {
				t.Fatalf("%d goals", len(m.goals))
			}
			for i, want := range c.Drawn.Goals {
				if goal := m.goals[i]; goal.label != want.Label || !reflect.DeepEqual(orNull(goal.numbers), want.Numbers) || !reflect.DeepEqual(goal.constant, want.Constant) {
					t.Errorf("goal %d: %+v, want %+v", i, goal, want)
				}
			}
		})
	}
}

var months = []query.Column{{Name: "month", Type: "date", Period: "month"}, {Name: "city", Type: "text"}, {Name: "orders", Type: "integer"}, {Name: "target", Type: "integer"}}

func monthRows() [][]*string {
	var rows [][]string
	for month := 1; month <= 12; month++ {
		for n, city := range []string{"Rome", "Bern", "Paris"} {
			rows = append(rows, []string{fmt.Sprintf("2026-%02d-01", month), city, strconv.Itoa((n + 1) * (month%5*4 + 10)), "40"})
		}
	}
	return textRows(rows...)
}

func grouped(kind questions.ChartType) questions.Visualization {
	v := drawn(kind, "month", "orders")
	city, target := "city", "target"
	v.GroupColumn, v.Goals = &city, []questions.Goal{{Column: &target}}
	return v
}

func pictureOf(t *testing.T, table *table) *delivery.Picture {
	t.Helper()
	p, err := table.picture(t.Context(), "Orders", query.Summary{Rows: int64(table.count)})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPictureOfAChart(t *testing.T) {
	table := chartTable(t, grouped(questions.Line), months, monthRows())
	table.run.Now = timeline.At(time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC))
	p := pictureOf(t, table)
	if p == nil {
		t.Fatal("there is none")
	}
	if size, err := png.DecodeConfig(bytes.NewReader(p.PNG)); err != nil || size.Width != 2*p.Width {
		t.Errorf("%v pixels, %v", size.Width, err)
	}
	for _, want := range []string{"Orders. Line chart of Bern, Paris, Rome by month, with 12 points.", "Rome: from 14 (Jan 2026) to 18 (Dec 2026), lowest 10 (May 2026), highest 26 (Apr 2026).", "target: 40."} {
		if !strings.Contains(p.Alt, want) {
			t.Errorf("%q does not have %q", p.Alt, want)
		}
	}
	if p.Note != "Dec 2026 is not over yet, so its values can still change." {
		t.Error(p.Note)
	}
}

func TestAPictureHasNoMoreThanTheTable(t *testing.T) {
	for _, hidden := range []string{"month", "city", "orders", "target"} {
		v := grouped(questions.Bar)
		v.Columns = []questions.Column{{Column: hidden, Hidden: true}}
		if pictureOf(t, chartTable(t, v, months, monthRows())) != nil {
			t.Errorf("a picture shows the hidden column %s", hidden)
		}
	}
	other := append(slices.Clone(months), query.Column{Name: "secret", Type: "text"})
	v := drawn(questions.Pie, "city", "orders")
	v.Columns = []questions.Column{{Column: "secret", Hidden: true}}
	rows := monthRows()[:3]
	for i := range rows {
		text := "do not tell"
		rows[i] = append(rows[i], &text)
	}
	if p := pictureOf(t, chartTable(t, v, other, rows)); p == nil || strings.Contains(p.Alt, "tell") {
		t.Errorf("a hidden column that the chart does not use: %+v", p)
	}
}

func TestWhatHasNoPicture(t *testing.T) {
	whole := query.Summary{}
	many := make([][]*string, maxPoints+1)
	for i := range many {
		day, value := time.Date(2000, 1, 1+i, 0, 0, 0, 0, time.UTC).Format("2006-01-02"), "1"
		many[i] = []*string{&day, &value}
	}
	long := strings.Repeat("a", maxName+1)
	two := []query.Column{{Name: "day", Type: "date"}, {Name: "orders", Type: "integer"}}
	named := []query.Column{{Name: "city", Type: "text"}, {Name: "orders", Type: "integer"}}
	for name, test := range map[string]struct {
		v       questions.Visualization
		columns []query.Column
		rows    [][]*string
		summary query.Summary
		err     error
	}{
		"a table":                    {questions.Visualization{Type: questions.Table}, two, many[:3], whole, nil},
		"dots":                       {drawn(questions.Scatter, "day", "orders"), two, many[:3], whole, nil},
		"a kind of another version":  {drawn("unknown", "day", "orders"), two, many[:3], whole, nil},
		"nothing":                    {drawn(questions.Line, "day", "orders"), two, nil, whole, nil},
		"rows that are missing":      {drawn(questions.Line, "day", "orders"), two, many[:3], query.Summary{Truncation: query.TruncatedRows}, nil},
		"too many rows":              {drawn(questions.Line, "day", "orders"), two, many, whole, nil},
		"too many bars":              {drawn(questions.Bar, "day", "orders"), two, many[:pictures.MaxBars+1], whole, nil},
		"a name that is too long":    {drawn(questions.Bar, "city", "orders"), named, textRows([]string{long, "1"}), whole, nil},
		"a column that is gone":      {drawn(questions.Line, "gone", "orders"), two, many[:3], whole, nil},
		"letters of another writing": {drawn(questions.Bar, "city", "orders"), named, textRows([]string{"Rome", "2"}, []string{"東京", "1"}), whole, pictures.ErrLetters},
		"more digits than are read":  {drawn(questions.Bar, "city", "orders"), named, textRows([]string{"Rome", "1." + strings.Repeat("0", maxDigits)}), whole, nil},
		"a very long number":         {drawn(questions.Bar, "city", "orders"), named, textRows([]string{"Rome", strings.Repeat("9", 100)}), whole, pictures.ErrRoom},
	} {
		p, err := chartTable(t, test.v, test.columns, test.rows).picture(t.Context(), "", test.summary)
		if p != nil || !errors.Is(err, test.err) {
			t.Errorf("%s: %v, %v", name, p != nil, err)
		}
	}
	if chartTable(t, drawn(questions.Line, "day", "orders"), two, many).plan != nil {
		t.Error("the rows for a picture that there will not be are kept")
	}
}

// collectionFor is one that has only what drawing needs.
func collectionFor(t *testing.T, log *bytes.Buffer) *collection {
	t.Helper()
	return &collection{Service: &Service{drawings: make(chan struct{}, 1), logger: slog.New(slog.NewTextHandler(log, nil))}, r: httptest.NewRequestWithContext(t.Context(), "GET", "/", nil)}
}

func TestOneBadChartDoesNotStopAReport(t *testing.T) {
	var log bytes.Buffer
	c := collectionFor(t, &log)
	table := chartTable(t, drawn(questions.Bar, "city", "orders"), months, monthRows()[:3])
	before := table.section("Orders", query.Summary{Rows: 3})
	section := before
	table.plan.kept[2] = nil // Nothing can do this, and so it stands for a mistake in the code.
	c.draw(&section, table, "Orders", "card", query.Summary{Rows: 3})
	if !reflect.DeepEqual(section, before) || !strings.Contains(log.String(), "drawing failed") || strings.Contains(log.String(), "Rome") {
		t.Errorf("%+v, %s", section, log.String())
	}
	if len(c.drawings) != 0 {
		t.Error("the next chart waits for ever")
	}
	// Another one is drawn.
	table = chartTable(t, drawn(questions.Bar, "city", "orders"), months, monthRows()[:3])
	if c.draw(&section, table, "Orders", "card", query.Summary{Rows: 3}); section.Picture == nil {
		t.Error("no picture")
	}
	// None is added to a message that is full, and nobody has to know.
	log.Reset()
	section, c.pictures = before, maxPictures-1
	if c.draw(&section, table, "Orders", "card", query.Summary{Rows: 3}); section.Picture != nil || log.Len() > 0 {
		t.Errorf("a picture without room, %s", log.String())
	}
	// Nor is one drawn for somebody who has left.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	c.r, c.pictures = c.r.WithContext(ctx), 0
	if c.draw(&section, table, "Orders", "card", query.Summary{Rows: 3}); section.Picture != nil || log.Len() > 0 {
		t.Errorf("a picture for nobody, %s", log.String())
	}
}

func TestMarksOfAnAxis(t *testing.T) {
	for _, test := range []struct {
		style                numberStyle
		value, step, largest float64
		want                 string
	}{
		{numberStyle{}, 0.30000000000000004, 0.1, 0.5, "0.3"},
		{numberStyle{}, 2000, 500, 4000, "2000"},
		{numberStyle{}, 50_000, 25_000, 100_000, "50K"},
		{numberStyle{}, 50_010, 5, 50_020, "50,010"},
		{numberStyle{}, -1_500_000, 500_000, 2_000_000, "-1.5M"},
		{numberStyle{kind: "plain"}, 50_000, 25_000, 100_000, "50000"},
		{numberStyle{kind: "percent"}, 0.07, 0.01, 0.1, "7%"},
		{numberStyle{kind: "compact", prefix: "€"}, -1500, 500, 2000, "-€1.5K"},
		{numberStyle{suffix: " kg"}, 0, 1, 5, "0 kg"},
		{numberStyle{}, 2e15, 1e15, 4e15, "2,000T"},
	} {
		if got := test.style.tick(test.value, test.step, test.largest); got != test.want {
			t.Errorf("%v: %s, want %s", test.value, got, test.want)
		}
	}
}

func TestMarksOfTime(t *testing.T) {
	at := func(texts ...string) []float64 {
		all := make([]*string, len(texts))
		for i := range texts {
			all[i] = &texts[i]
		}
		_, positions := placed(all, true)
		return positions
	}
	for _, test := range []struct {
		at            []float64
		period, style string
		want          string
	}{
		{at("2026-01-01", "2026-12-01"), "month", "auto", "Jan 2026, Mar 2026, May 2026, Jul 2026, Sept 2026, Nov 2026"},
		{at("2026-01-01", "2026-12-01"), "month", "iso", "2026-01-01, 2026-03-01, 2026-05-01, 2026-07-01, 2026-09-01, 2026-11-01"},
		{at("2026-01-01", "2026-12-01"), "month", "long", "1 January 2026, 1 March 2026, 1 May 2026, 1 July 2026, 1 September 2026, 1 November 2026"},
		{at("2025-01-01", "2026-10-01"), "quarter", "auto", "Q1 2025, Q3 2025, Q1 2026, Q3 2026"},
		{at("2019-01-01", "2026-01-01"), "year", "auto", "2020, 2022, 2024, 2026"},
		{at("2026-01-05", "2026-01-26"), "week", "auto", "2026-01-05, 2026-01-12, 2026-01-19, 2026-01-26"},
		{at("2026-01-05", "2026-01-08"), "day", "auto", "2026-01-05, 2026-01-06, 2026-01-07, 2026-01-08"},
		{at("2026-01-05 22:10:00", "2026-01-06 03:00:00"), "", "auto", "2026-01-05 23:00, 2026-01-06, 01:00, 02:00, 03:00"},
		{at("2026-01-05", "2026-01-05"), "", "auto", "2026-01-05"},
		{at("2026-03-05", "2026-03-20"), "", "month", "Mar 2026"},
	} {
		var texts []string
		for _, tick := range timeTicks(test.at, test.period, test.style) {
			texts = append(texts, tick.Text)
		}
		if got := strings.Join(texts, ", "); got != test.want {
			t.Errorf("%s %s: %s, want %s", test.period, test.style, got, test.want)
		}
	}
}

// With PICTURES_DIR, this saves an email with a chart of every kind, to look at it.
func TestAnEmailWithEveryKindOfPicture(t *testing.T) {
	testrace.SkipDrawing(t)
	message := delivery.Message{Title: "Monday numbers", Heading: "Shop", Paragraphs: []string{"Data from 25 December 2026 at 08:00 (UTC)."}, Link: &delivery.Link{Label: "Open the dashboard", URL: "https://plotgres.example.org/dashboards/1"}}
	addOf := func(title string, v questions.Visualization, columns []query.Column, rows [][]*string) {
		table := chartTable(t, v, columns, rows)
		table.most = 6
		table.run.Now = timeline.At(time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC))
		summary := query.Summary{Rows: int64(len(rows))}
		c := collectionFor(t, new(bytes.Buffer))
		section := table.section(title, summary)
		if c.draw(&section, table, title, "", summary); section.Picture == nil {
			t.Errorf("%s has no picture", title)
		}
		message.Sections = append(message.Sections, section)
	}
	add := func(title string, v questions.Visualization, rows [][]*string) { addOf(title, v, months, rows) }
	first := func() (rows [][]*string) {
		for i, row := range monthRows() {
			if i%3 == 0 {
				rows = append(rows, row)
			}
		}
		return rows
	}()
	add("Orders by month", drawn(questions.Line, "month", "orders"), first)
	add("Orders by month and city", grouped(questions.Line), monthRows())
	stacked := grouped(questions.Area)
	stacked.Stacked, stacked.Goals = true, nil
	add("All orders", stacked, monthRows())
	bars := grouped(questions.Bar)
	bars.Stacked, bars.ShowLabels = true, true
	add("Orders and target", bars, monthRows())
	add("Orders by city", drawn(questions.Bar, "city", "orders"), monthRows()[:3])
	add("Share of each city", drawn(questions.Pie, "city", "orders"), monthRows()[:3])
	low, high, goal := 0.0, 100.0, 80.0
	gauge := questions.Visualization{Type: questions.Gauge, YMin: &low, YMax: &high, NumberSuffix: " %", Series: []questions.Series{{Column: "n", Label: "Happy customers"}}, Goals: []questions.Goal{{Label: "Target", Value: &goal}},
		Ranges: []questions.Range{{From: 0, Label: "Too low", Color: "red"}, {From: 50, Label: "Fair", Color: "orange"}, {From: 75, Label: "Good", Color: "green"}}}
	names := []query.Column{{Name: "place", Type: "text"}, {Name: "n", Type: "integer"}}
	addOf("Happy customers", gauge, names, textRows([]string{"x", "72"}))
	addOf("From a visit to an order", drawn(questions.Funnel, "place", "n"), names, textRows([]string{"Visited", "12000"}, []string{"Put something into the basket", "4100"}, []string{"Paid", "1900"}, []string{"Ordered again", "640"}))
	var cities [][]string
	for i, city := range []string{"Rome", "Bern", "Paris", "Vienna", "Oslo"} {
		cities = append(cities, boxOf(city, i*i*3))
	}
	addOf("Order values by city", boxplot(), boxed, textRows(cities...))
	regions := drawn(questions.Regions, "place", "n")
	regions.Combine = "sum"
	addOf("Orders by country in Europe", regions, names, textRows([]string{"DE", "930"}, []string{"France", "610"}, []string{"Italien", "420"}, []string{"ES", "300"}, []string{"Atlantis", "7"}, []string{"PL", "180"}, []string{"SE", "150"}, []string{"MT", "12"}, []string{"CH", "210"}, []string{"AT", "190"}, []string{"NL", "260"}, []string{"PT", "95"}, []string{"NO", "80"}))
	addOf("Orders by country", regions, names, textRows([]string{"US", "2930"}, []string{"Brazil", "610"}, []string{"AU", "420"}, []string{"ZA", "300"}, []string{"IN", "1807"}, []string{"CN", "2150"}, []string{"SG", "120"}, []string{"CA", "210"}, []string{"GB", "890"}, []string{"FR", "860"}, []string{"NG", "95"}, []string{"RU", "80"}, []string{"EG", "50"}))
	treemap, kind := drawn(questions.Treemap, "place", "n"), "kind"
	treemap.GroupColumn = &kind
	addOf("Revenue by department and kind", treemap, append(slices.Clone(names), query.Column{Name: kind, Type: "text"}), textRows([]string{"Bicycles", "48200", "City bikes"}, []string{"Bicycles", "39100", "Racing bikes"}, []string{"Clothing", "21300", "Jackets"}, []string{"Clothing", "9800", "Gloves"}, []string{"Repairs", "11200", "Service"}))
	page, text := email.HTML(message), email.Text(message)
	if strings.Count(page, "<img ") != 12 || strings.Contains(text, "png") || !strings.Contains(text, "From 14 (Jan 2026)") {
		t.Error("the pictures are not where they belong")
	}
	if directory := os.Getenv("PICTURES_DIR"); directory != "" {
		if err := errors.Join(os.WriteFile(filepath.Join(directory, "email.html"), []byte(page), 0o600), os.WriteFile(filepath.Join(directory, "email.txt"), []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWhatIsSaidBelowAPicture(t *testing.T) {
	two := []query.Column{{Name: "day", Type: "date"}, {Name: "orders", Type: "integer"}}
	var noisy [][]string
	for i := range 3000 {
		noisy = append(noisy, []string{time.Date(2000, 1, 1+i, 0, 0, 0, 0, time.UTC).Format("2006-01-02"), strconv.Itoa(i * 7919 % 100)})
	}
	for want, rows := range map[string][][]string{
		"Several rows have the same “day”: 2 rows for “2026-01-01”.":                                                  {{"2026-01-01", "1"}, {"2026-01-01", "5"}, {"2026-01-02", "2"}},
		"3,000 points are too many to be told apart, so the line shows averages of neighbours, without single peaks.": noisy,
	} {
		if p := pictureOf(t, chartTable(t, drawn(questions.Line, "day", "orders"), two, textRows(rows...))); p == nil || p.Note != want {
			t.Errorf("%+v, want %s", p, want)
		}
	}
	// A limit is worth a word only if it can have left out something.
	for summary, want := range map[query.Summary]bool{{Limited: true}: true, {Limited: true, SingleRow: true}: false, {}: false} {
		p, err := chartTable(t, drawn(questions.Bar, "day", "orders"), two, textRows([]string{"2026-01-01", "1"})).picture(t.Context(), "", summary)
		if err != nil || p == nil {
			t.Fatalf("%+v: %v", summary, err)
		}
		if got := strings.Contains(p.Note, "The question has a limit, so other rows can be missing."); got != want {
			t.Errorf("%+v: %q", summary, p.Note)
		}
	}
	rows := monthRows()
	*rows[0][3] = "35" // The groups do not agree on the goal there any more.
	p := pictureOf(t, chartTable(t, grouped(questions.Line), months, append(rows[:5], rows[6:]...)))
	// That a line is interrupted needs no words. That it goes across a month does.
	if strings.Contains(p.Note, "no row") || !strings.Contains(p.Note, "“target” has no single number at 1 place.") || !strings.Contains(p.Alt, "target: from 40 to 40.") {
		t.Errorf("%s\n%s", p.Note, p.Alt)
	}
}

// The web app has the same cases.
func TestPeriodsWithoutRows(t *testing.T) {
	content, err := os.ReadFile("../../web/src/charts/missingCases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Period, Note string
		Type               questions.ChartType
		Limited            bool
		Rows               [][]*string
	}
	if err := json.Unmarshal(content, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("%d cases, %v", len(cases), err)
	}
	for _, test := range cases {
		kind := "date"
		if test.Period == "hour" {
			kind = "timestamp with time zone"
		}
		v, columns := drawn(test.Type, "at", "a"), []query.Column{{Name: "at", Type: kind, Period: test.Period}, {Name: "a", Type: "integer"}}
		if len(test.Rows[0]) > 2 {
			v.Series, columns = append(v.Series, questions.Series{Column: "b"}), append(columns, query.Column{Name: "b", Type: "integer"})
		}
		p, err := chartTable(t, v, columns, test.Rows).picture(t.Context(), "Orders", query.Summary{Rows: int64(len(test.Rows)), Limited: test.Limited})
		if err != nil || p == nil || strings.Contains(p.Note, "no rows") != (test.Note != "") || !strings.Contains(p.Note, test.Note) {
			t.Errorf("%s: %+v, want %s", test.Name, p, test.Note)
		}
	}
}

// More columns than the table has room for are no secret.
func TestAChartWithEightSeries(t *testing.T) {
	v, columns, row := drawn(questions.Bar, "city", "n1"), []query.Column{{Name: "city", Type: "text"}}, []string{"Rome"}
	v.Series = nil
	for i := range 8 {
		name := "n" + strconv.Itoa(i+1)
		v.Series, columns, row = append(v.Series, questions.Series{Column: name}), append(columns, query.Column{Name: name, Type: "integer"}), append(row, strconv.Itoa(i))
	}
	if pictureOf(t, chartTable(t, v, columns, textRows(row))) == nil {
		t.Error("no picture")
	}
}

// Whoever cannot see the picture has no other place for this.
func TestTheAlternativeTextHasEverySeriesAndGoal(t *testing.T) {
	long := strings.Repeat("é", 45)
	v, columns := drawn(questions.Line, "month", ""), []query.Column{{Name: "month", Type: "date", Period: "month"}}
	v.Series = nil
	rows := [][]string{{"2026-01-01"}, {"2026-02-01"}, {"2026-03-01"}}
	for i := range 8 {
		name := "n" + strconv.Itoa(i)
		v.Series, columns = append(v.Series, questions.Series{Column: name, Label: strconv.Itoa(i) + " " + long + long + long}), append(columns, query.Column{Name: name, Type: "numeric"})
		for r := range rows {
			rows[r] = append(rows[r], strconv.Itoa(100*i+r)+".123456789012")
		}
	}
	for i := range 4 {
		value := float64(1000 + i)
		v.Goals = append(v.Goals, questions.Goal{Label: "G" + strconv.Itoa(i) + long, Value: &value})
	}
	p := pictureOf(t, chartTable(t, v, columns, textRows(rows...)))
	if p == nil {
		t.Fatal("no picture")
	}
	for i := range 8 {
		if want := fmt.Sprintf("…: from %d.123456789012 (Jan 2026) to %d.123456789012 (Mar 2026), lowest %d.123456789012 (Jan 2026), highest %d.123456789012 (Mar 2026).", 100*i, 100*i+2, 100*i, 100*i+2); !strings.Contains(p.Alt, want) {
			t.Errorf("series %d is missing in %s", i, p.Alt)
		}
	}
	for i := range 4 {
		if !strings.Contains(p.Alt, " G"+strconv.Itoa(i)) || !strings.Contains(p.Alt, fmt.Sprintf(": 1,00%d.", i)) {
			t.Errorf("goal %d is missing in %s", i, p.Alt)
		}
	}
	if got := listed(slices.Repeat([]string{strings.Repeat("a", 100)}, 60), ", "); !strings.HasSuffix(got, "a, and 11 more") {
		t.Errorf("a long list ends with %q", got[len(got)-20:])
	}
}

// A picture never takes the room of a card, not even in channels that do not show it.
func TestPicturesPushOutNoCard(t *testing.T) {
	c := collectionFor(t, new(bytes.Buffer))
	card := dashboards.ShownCard{ID: "card", Title: "Card"}
	full := delivery.Section{Title: "Card", Text: strings.Repeat("a", maxTexts/2-10)}
	first := full
	first.Picture = &delivery.Picture{PNG: make([]byte, 1000), Alt: strings.Repeat("b", 5000), Note: strings.Repeat("c", 5000)}
	c.include(card, "", first, nil)
	c.include(card, "", full, nil)
	if len(c.omissions) != 0 || len(c.parts) != 2 || c.parts[0].Section.Picture == nil {
		t.Errorf("%d cards are missing", len(c.omissions))
	}
	if c.pictures != 11_000 {
		t.Errorf("the pictures have %d bytes", c.pictures)
	}
	table := chartTable(t, drawn(questions.Bar, "city", "orders"), months, monthRows()[:3])
	section := table.section("Orders", query.Summary{Rows: 3})
	c.pictures = maxPictures - 100 // Too little for the next one, whose card stays.
	c.draw(&section, table, "Orders", "card", query.Summary{Rows: 3})
	if section.Picture != nil || section.Table == nil || len(section.Table.Bars) != 3 {
		t.Errorf("%+v", section)
	}
}
