package runs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
)

func TestVisitorsLearnOnlyWhatIsListed(t *testing.T) {
	for code, want := range map[string]*server.APIError{
		"link_not_found": access.ErrLinkGone, "not_found": access.ErrLinkGone, "forbidden": access.ErrLinkGone, "sign_in_required": access.ErrLinkGone,
		"version_conflict": errChanged, "too_many_queries": ErrBusy, "busy": ErrBusy, "shutting_down": ErrBusy, "query_timed_out": errCardSlow, "view_not_filled": errCardEmpty,
		"sql_error": errCardFailed, "refused_reads_metadata": errCardFailed, "data_server_authentication": errCardFailed, "password_unreadable": errCardFailed,
		"parameter_required": errCardFailed, "invalid_definition": errCardFailed, "internal_error": errCardFailed, "": errCardFailed, "a new one": errCardFailed,
	} {
		if got := toVisitor(code); got != want {
			t.Errorf("%q becomes %v", code, got)
		}
	}
}

// drawn returns the visualization with the columns that the page draws of it.
func drawn(kind questions.ChartType, x, group, compare string, series ...string) questions.Visualization {
	return visualizationOf(kind, x, group, compare, series...).Drawn()
}

func visualizationOf(kind questions.ChartType, x, group, compare string, series ...string) questions.Visualization {
	optional := func(name string) *string {
		if name == "" {
			return nil
		}
		return &name
	}
	v := questions.Visualization{Type: kind, XColumn: optional(x), GroupColumn: optional(group), CompareColumn: optional(compare)}
	for _, column := range series {
		v.Series = append(v.Series, questions.Series{Column: column})
	}
	return v
}

func TestVisitorsGetOnlyTheColumnsThatAreDrawn(t *testing.T) {
	columns := []query.Column{{Name: "secret", Type: "text"}, {Name: "n1", Type: "integer"}, {Name: "x", Type: "date"}, {Name: "n2", Type: "numeric"}, {Name: "group", Type: "text"},
		{Name: "twice", Type: "integer"}, {Name: "twice", Type: "integer"}}
	many := []string{}
	for i := range 10 {
		columns = append(columns, query.Column{Name: fmt.Sprint("m", i), Type: "bigint"})
		many = append(many, fmt.Sprint("m", i))
	}
	for name, test := range map[string]struct {
		v    questions.Visualization
		want []int // nil if the chart does not fit
	}{
		"line":                          {drawn(questions.Line, "x", "", "", "n2", "n1"), []int{1, 2, 3}},
		"groups show one series":        {drawn(questions.Bar, "x", "group", "", "n2", "n1"), []int{2, 3, 4}},
		"a chart draws eight series":    {drawn(questions.Area, "x", "", "", many...), []int{2, 7, 8, 9, 10, 11, 12, 13, 14}},
		"a pivot table has all":         {drawn(questions.Pivot, "x", "group", "", many...), []int{2, 4, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}},
		"a pie has one and no groups":   {drawn(questions.Pie, "x", "group", "", "n1", "n2"), []int{1, 2}},
		"cohorts without their columns": {drawn(questions.Cohort, "", "", "", "n1"), nil},
		"a key figure":                  {drawn(questions.KPI, "x", "group", "n2", "n1", "m1"), []int{1, 3}},
		"a column twice":                {drawn(questions.Scatter, "n1", "", "", "n1"), []int{1}},
		"only a key figure compares":    {drawn(questions.Line, "x", "", "secret", "n1"), []int{1, 2}},
		"no axis":                       {drawn(questions.Line, "", "", "", "n1"), nil},
		"no series":                     {drawn(questions.KPI, "", "", ""), nil},
		"a column that is gone":         {drawn(questions.Line, "gone", "", "", "n1"), nil},
		"a group that is gone":          {drawn(questions.Line, "x", "gone", "", "n1"), nil},
		"a series that is gone":         {drawn(questions.Line, "x", "", "", "n1", "gone"), nil},
		"a series of texts":             {drawn(questions.Line, "x", "", "", "secret"), nil},
		"compared with a text":          {drawn(questions.KPI, "", "", "secret", "n1"), nil},
		"a name that two columns have":  {drawn(questions.Line, "x", "", "", "twice"), nil},
	} {
		if got, fits := drawnColumns(test.v, columns); fits != (test.want != nil) || fits && !slices.Equal(got, test.want) {
			t.Errorf("%s: %v, %t", name, got, fits)
		}
	}
}

// Slices, sums and single numbers of cohorts would say something wrong. A visitor gets too few columns to know it.
func TestVisitorsGetNoWrongChartOfCohorts(t *testing.T) {
	var columns []query.Column
	for _, name := range builder.CohortColumns() {
		columns = append(columns, query.Column{Name: name, Type: map[string]string{builder.CohortStart: "date", builder.CohortIsOver: "boolean"}[name]})
		if columns[len(columns)-1].Type == "" {
			columns[len(columns)-1].Type = "numeric"
		}
	}
	later, start, percent := builder.CohortLater, builder.CohortStart, builder.CohortPercent
	stacked, totals := drawn(questions.Bar, later, start, "", percent), drawn(questions.Pivot, start, later, "", percent)
	stacked.Stacked, totals.ShowTotals = true, true
	for name, test := range map[string]struct {
		v    questions.Visualization
		want bool
	}{
		"cohorts": {drawn(questions.Cohort, "", "", "", percent), true}, "lines": {drawn(questions.Line, later, start, "", percent), true}, "bars": {drawn(questions.Bar, later, start, "", percent), true},
		"a pivot table": {drawn(questions.Pivot, start, later, "", percent), true}, "a pivot table with totals": {totals, false}, "stacked bars": {stacked, false},
		"one line": {drawn(questions.Line, later, "", "", percent), false}, "a pie": {drawn(questions.Pie, start, "", "", percent), false}, "a key figure": {drawn(questions.KPI, "", "", "", percent), false},
	} {
		if _, fits := drawnColumns(test.v, columns); fits != test.want {
			t.Errorf("%s: %t", name, fits)
		}
	}
}

// withGoals is before Drawn in the server, so it is done again.
func withGoals(v questions.Visualization, columns []string) questions.Visualization {
	for i := range columns {
		v.Goals = append(v.Goals, questions.Goal{Column: &columns[i]})
	}
	return v.Drawn()
}

// Hiding is about the table. A chart sends what it draws, whatever its table hides, and nothing else.
func TestVisitorsGetTheGoalOfAChartWhoseTableHidesIt(t *testing.T) {
	columns := []query.Column{{Name: "secret", Type: "integer"}, {Name: "day", Type: "date"}, {Name: "orders", Type: "integer"}, {Name: "target", Type: "integer"}}
	v := drawn(questions.Line, "day", "", "", "orders")
	v.Columns = []questions.Column{{Column: "target", Hidden: true}, {Column: "secret", Label: "What they get"}}
	v = withGoals(v, []string{"target"})
	if got, fits := drawnColumns(v, columns); !fits || !slices.Equal(got, []int{1, 2, 3}) || len(v.Columns) != 0 {
		t.Errorf("a chart sends %v, %t, with the settings %v", got, fits, v.Columns)
	}
	v.Type, v.Columns = questions.Table, []questions.Column{{Column: "target", Hidden: true}}
	if got := v.SentToVisitors(namesOf(columns)); !slices.Equal(got, []int{0, 1, 2}) || len(v.Drawn().Goals) != 0 {
		t.Errorf("a table sends %v, with the goals %v", got, v.Drawn().Goals)
	}
}

// The page draws a chart of a visitor from what it gets. web/src/charts/drawnCases.test.tsx has the same
// cases, and tests that prepareChart needs all of it, and nothing else.
func TestVisitorsGetWhatThePageDraws(t *testing.T) {
	content, err := os.ReadFile("../../web/src/charts/drawnCases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name          string `json:"name"`
		Visualization struct {
			Type    questions.ChartType `json:"type"`
			X       string              `json:"x_column"`
			Group   string              `json:"group_column"`
			Levels  []string            `json:"level_columns"`
			Compare string              `json:"compare_column"`
			Series  []string            `json:"series"`
			Goals   []string            `json:"goals"`

			Latitude  *string `json:"latitude_column"`
			Longitude *string `json:"longitude_column"`
			Size      *string `json:"size_column"`
		} `json:"visualization"`
		Columns []string `json:"columns"` // nil if the chart cannot be drawn
		Rows    int      `json:"rows"`
	}
	if err := json.Unmarshal(content, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("%d cases: %v", len(cases), err)
	}
	var columns []query.Column
	var row [][]byte
	for _, name := range strings.Fields("secret day city orders returns target m1 m2 m3 m4 m5 m6 m7 m8 m9 twice twice place north east land cohort people_in_cohort periods_later people percent is_over low q1 median q3 high outliers outlier_count value_count bin_from bin_to") {
		kind := map[string]string{"secret": "text", "day": "date", "city": "text", "place": "geometry", "land": "text"}[name]
		if kind == "" {
			kind = "integer"
		}
		columns, row = append(columns, query.Column{Name: name, Type: kind}), append(row, []byte("of "+name))
	}
	for _, test := range cases {
		w := httptest.NewRecorder()
		v := test.Visualization
		columns, row := slices.Clone(columns), slices.Clone(row)
		if v.Type != questions.Cohort { // Other kinds draw no result that has all columns of cohorts.
			at := slices.IndexFunc(columns, func(c query.Column) bool { return c.Name == "is_over" })
			columns, row = slices.Delete(columns, at, at+1), slices.Delete(row, at, at+1)
		}
		all := drawn(v.Type, v.X, v.Group, v.Compare, v.Series...)
		all.LatitudeColumn, all.LongitudeColumn, all.SizeColumn = v.Latitude, v.Longitude, v.Size
		all.LevelColumns = v.Levels
		out := &forVisitor{ndjson: ndjson{w: w, r: httptest.NewRequest("POST", "/", nil), batches: newBatches(w)}, visualization: withGoals(all, v.Goals)}
		out.begin("")
		err := (&result{described: true, columns: columns, rows: [][][]byte{row, row, row, row}}).sendTo(t.Context(), out)
		out.end(query.Summary{Truncation: query.TruncatedRows}, nil)
		var names []string
		rows, values, last := 0, 0, map[string]any{}
		for line := range strings.Lines(w.Body.String()) {
			var parsed any
			if err := json.Unmarshal([]byte(line), &parsed); err != nil {
				t.Fatalf("%s: %q: %v", test.Name, line, err)
			}
			switch parsed := parsed.(type) {
			case []any:
				rows, values = rows+1, values+len(parsed)
			case map[string]any:
				if described, ok := parsed["columns"].([]any); ok {
					for _, column := range described {
						names = append(names, column.(map[string]any)["name"].(string))
					}
				}
				last = parsed
			}
		}
		if !slices.Equal(names, test.Columns) || rows != test.Rows || values != len(names)*rows || (err == nil) != (test.Columns != nil) {
			t.Errorf("%s: the page gets %v with %d rows and %d values: %v", test.Name, names, rows, values, err)
		}
		if first, ok := last["first_row"].(map[string]any); ok != (test.Columns != nil && (v.Type == questions.KPI || v.Type == questions.Gauge)) || len(first) != 0 {
			t.Errorf("%s: the first row is %v", test.Name, last["first_row"])
		}
		// Of a key figure and a gauge, only first_row says that there are other rows, and not how many.
		if fits := test.Columns != nil; last["row_count"] != float64(test.Rows) || last["truncated"] != (fits && all.DrawnRows() == 0) {
			t.Errorf("%s: the last line is %v", test.Name, last)
		}
	}
	// If not even the first row could be loaded, the page says so.
	w := httptest.NewRecorder()
	out := &forVisitor{ndjson: ndjson{w: w, r: httptest.NewRequest("POST", "/", nil), batches: newBatches(w)}, visualization: drawn(questions.KPI, "", "", "", "orders")}
	out.begin("")
	out.end(query.Summary{Truncation: query.TruncatedBytes}, nil)
	if !strings.Contains(w.Body.String(), `"row_count":0,"truncated":true`) {
		t.Errorf("without a row: %s", w.Body)
	}
	// Visitors do not learn of a limit that left out nothing.
	for summary, want := range map[query.Summary]string{
		{Rows: 1, Limited: true}: `"truncated":false,"limited":true}`, {Rows: 1, Limited: true, SingleRow: true}: `"truncated":false}`,
	} {
		w := httptest.NewRecorder()
		out := &forVisitor{ndjson: ndjson{w: w, r: httptest.NewRequest("POST", "/", nil), batches: newBatches(w)}, visualization: questions.Visualization{Type: questions.Table}}
		out.begin("")
		out.end(summary, nil)
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("%+v: %s", summary, w.Body)
		}
	}
}

// The number of the oldest month looks like that of the latest one, also for somebody with a link. More than that they do not learn.
func TestAVisitorLearnsOnlyThatAKeyFigureHasOthers(t *testing.T) {
	stored := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	figure := drawn(questions.KPI, "", "", "", "orders")
	gauge := drawn(questions.Gauge, "", "", "", "orders")
	rows := func(months ...string) (all [][][]byte) {
		for _, month := range months {
			all = append(all, [][]byte{[]byte(month), []byte("5")})
		}
		return all
	}
	for name, test := range map[string]struct {
		v     questions.Visualization
		rows  [][][]byte
		isCut bool
		want  string // of the last line
	}{
		"the oldest":             {figure, rows("2026-10-01", "2026-11-01", "2026-12-01"), false, `{"row_count":1,"truncated":false,"first_row":{"place":"oldest"}}`},
		"the oldest, in a gauge": {gauge, rows("2026-10-01", "2026-11-01"), false, `{"row_count":1,"truncated":false,"first_row":{"place":"oldest"}}`},
		"of a cut result":        {figure, rows("2026-10-01", "2026-11-01"), true, `{"row_count":1,"truncated":false,"first_row":{"place":"oldest"}}`},
		"in no order":            {figure, rows("2026-11-01", "2026-10-01", "2026-12-01"), false, `{"row_count":1,"truncated":false,"first_row":{}}`},
		"the latest":             {figure, rows("2026-12-01", "2026-11-01"), false, `{"row_count":1,"truncated":false}`},
		"one row":                {figure, rows("2026-12-01"), false, `{"row_count":1,"truncated":false}`},
		"one row of a limit":     {figure, rows("2026-10-01"), false, `{"row_count":1,"truncated":false}`},
		"a line, with all":       {drawn(questions.Line, "month", "", "", "orders"), rows("2026-10-01", "2026-11-01"), false, `{"row_count":2,"truncated":false}`},
	} {
		w := httptest.NewRecorder()
		out := &forVisitor{ndjson: ndjson{w: w, r: httptest.NewRequest("POST", "/", nil), batches: newBatches(w)}, storedAt: &stored, visualization: test.v.Drawn(),
			described: job{visualization: test.v, timeZone: "Europe/Rome"}}
		out.begin("")
		columns := []query.Column{{Name: "month", Type: "date", Period: "month"}, {Name: "orders", Type: "bigint"}}
		if err := (&result{described: true, columns: columns, rows: test.rows}).sendTo(t.Context(), out); err != nil {
			t.Fatal(err)
		}
		summary := query.Summary{}
		if test.isCut {
			summary.Truncation = query.TruncatedRows
		}
		summary.Limited = name == "one row of a limit"
		out.end(summary, nil)
		lines := strings.Split(strings.TrimSpace(w.Body.String()), "\n")
		if got := lines[len(lines)-1]; got != test.want {
			t.Errorf("%s: %s, want %s", name, got, test.want)
		}
		// The only date is when the result was stored.
		if body := w.Body.String(); test.v.Type != questions.Line && (strings.Contains(body, "month") || strings.Count(body, "2026-") != 1) {
			t.Errorf("%s: a visitor gets a date: %s", name, body)
		}
	}
}

// deadlined remembers when a response has to end.
type deadlined struct {
	*httptest.ResponseRecorder
	until time.Time
}

func (w *deadlined) FinishBy(at time.Time) { w.until = at }

// All answers go through it: new ones, recent ones and stored ones.
func TestDeliveryToAVisitorHasALimitInTotal(t *testing.T) {
	w := &deadlined{ResponseRecorder: httptest.NewRecorder()}
	b := newBatches(w)
	out := &forVisitor{ndjson: ndjson{w: w, r: httptest.NewRequest("POST", "/", nil), batches: b}, visualization: questions.Visualization{Type: questions.Table}}
	out.begin("")
	if !w.until.IsZero() {
		t.Fatal("the time runs while the query does")
	}
	kept := result{described: true, columns: []query.Column{{Name: "a", Type: "text"}}, rows: [][][]byte{{[]byte("x")}}}
	if err := kept.sendTo(t.Context(), out); err != nil {
		t.Fatal(err)
	}
	out.end(query.Summary{}, nil)
	if left := time.Until(w.until); left <= 0 || left > replayTime {
		t.Errorf("the delivery can take %s", left)
	}
	if !strings.Contains(w.Body.String(), `["x"]`) {
		t.Errorf("the answer is %s", w.Body)
	}
}

// filled returns an answer that takes this much memory, or nil if there is no room.
func filled(all *answers, link string, size int) *answer {
	a := all.start(link)
	if a.take(size) != nil {
		a.leave()
		return nil
	}
	return a
}

func TestRecentAnswersHaveALimit(t *testing.T) {
	all := newAnswers()
	add := func(key string) {
		a := filled(all, "link", 512<<10)
		all.keep(key, a)
		a.leave()
	}
	for i := range 100 {
		add(fmt.Sprint(i))
		add(fmt.Sprint(i)) // The same again replaces the one before.
	}
	sum := 0
	for _, a := range all.recent {
		sum += a.taken
	}
	if all.kept != sum || all.used != sum || sum > recentBytes || len(all.recent) < 25 {
		t.Errorf("%d answers have %d bytes, counted as %d and %d", len(all.recent), sum, all.kept, all.used)
	}
	newest := all.find("99")
	if newest == nil {
		t.Fatal("the newest answer is gone")
	}
	newest.leave()
}

// An answer that made room for others must not stay in memory until its time is over.
func TestForgottenAnswersAreFreed(t *testing.T) {
	all := newAnswers()
	first := filled(all, "link", 512<<10)
	all.keep("first", first)
	first.leave()
	for i := 0; all.recent["first"] != nil; i++ { // Which one makes room is up to chance.
		a := filled(all, "link", 512<<10)
		all.keep(fmt.Sprint(i), a)
		a.leave()
	}
	if first.expiry.Stop() {
		t.Error("its timer still runs, and keeps it")
	}
}

// Slow visitors keep their answers in memory, so there is a limit for all of them together.
func TestAnswersForVisitorsHaveABudget(t *testing.T) {
	all := newAnswers()
	const size = 4 << 20
	var slow []*answer
	fill := func(link string) (count int) {
		for ; count < 100; count++ {
			a := filled(all, link, size)
			if a == nil {
				return count
			}
			slow = append(slow, a)
		}
		return count
	}
	if got := fill("one"); got != linkBytes/size {
		t.Errorf("one link has %d answers", got)
	}
	if got := fill("two") + fill("three"); got != (answersBytes-linkBytes)/size {
		t.Errorf("the others have %d", got)
	}
	// Several visitors with the same answer count once, and the last one frees it.
	slow[0].use()
	slow[0].leave()
	if filled(all, "three", size) != nil {
		t.Error("an answer that somebody still reads counts as free")
	}
	slow[0].leave()
	again := filled(all, "three", size)
	if again == nil {
		t.Fatal("there is no room after a visitor left")
	}
	all.keep("recent", again)
	again.leave()
	// What nobody reads makes room.
	if last := filled(all, "three", size); last == nil || len(all.recent) != 0 {
		t.Error("a recent answer keeps out a visitor")
	} else {
		last.leave()
	}
	for _, a := range slow[1:] {
		a.leave()
	}
	if all.used != 0 || len(all.byLink) != 0 {
		t.Errorf("%d bytes are left: %v", all.used, all.byLink)
	}
}

// Many visitors come at once when a page is new, and must not need the memory many times.
func TestAnswersAreLoadedOnce(t *testing.T) {
	all := newAnswers()
	started, resume := make(chan struct{}), make(chan struct{})
	var loads atomic.Int32
	read := func(a *answer) error {
		if loads.Add(1) == 1 {
			close(started)
			<-resume
			return errors.New("the first one fails")
		}
		return a.take(linkBytes / 2)
	}
	var wg sync.WaitGroup
	load := func() {
		if a, err := all.load(t.Context(), "key", "link", read); err == nil {
			a.leave()
		}
	}
	wg.Go(load)
	<-started
	for range 20 {
		wg.Go(load)
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := all.load(gone, "key", "link", read); !errors.Is(err, context.Canceled) {
		t.Errorf("a visitor who left waits: %v", err)
	}
	close(resume)
	wg.Wait()
	if got := loads.Load(); got != 2 || all.used != linkBytes/2 {
		t.Errorf("%d loads take %d bytes", got, all.used)
	}
	// Nothing stays behind after a panic.
	func() {
		defer func() { _ = recover() }()
		_, _ = all.load(t.Context(), "other", "link", func(a *answer) error { _ = a.take(1); panic("read") })
	}()
	if all.used != linkBytes/2 || len(all.loading) != 0 {
		t.Errorf("after a panic %d bytes are used, and %d are loading", all.used, len(all.loading))
	}
}

// All rows are kept for visitors, so nobody has to run the query again who comes while they arrive.
func TestVisitorsJoinUntilTheEnd(t *testing.T) {
	all, kept := newFlights(), newAnswers()
	start := func() *answer { return kept.start("link") }
	f, _ := all.joinWith(t.Context(), flightKeys{own: "key"}, &recorder{}, newBatches(httptest.NewRecorder()), newID(), start)
	if err := errors.Join(f.Columns(t.Context(), nil), f.Row(t.Context(), [][]byte{[]byte("a")})); err != nil {
		t.Fatal(err)
	}
	late, first := all.joinWith(t.Context(), flightKeys{own: "key"}, nil, nil, newID(), start)
	if first || late != f {
		t.Fatal("the query runs again")
	}
	if err := f.Row(t.Context(), [][]byte{[]byte("b")}); err != nil {
		t.Fatal(err)
	}
	f.ended()
	f.finish()
	f.answer.leave() // The first one is done.
	out := &recorder{}
	if !late.wait(t.Context(), out, "key", late.id) {
		t.Fatal("it does not end")
	}
	late.deliver(httptest.NewRequest("POST", "/", nil), out)
	if strings.Join(out.rows, "") != "ab" || kept.used == 0 {
		t.Errorf("the late one gets %v, with %d bytes counted", out.rows, kept.used)
	}
	late.answer.leave()
	if kept.used != 0 {
		t.Errorf("%d bytes stay", kept.used)
	}
}

func TestResultsForVisitorsHaveALimit(t *testing.T) {
	long, short := make([]byte, 1<<20), make([][]byte, 1000)
	for i := range short {
		short[i] = []byte{'x'}
	}
	for name, test := range map[string]struct {
		row  [][]byte
		most int
	}{"rows": {[][]byte{{'x'}}, visitorRows}, "bytes": {[][]byte{long}, visitorBytes >> 20}, "many small values": {short, answerBytes / sizeOf(short)}} {
		a := newAnswers().start("link")
		if err := a.Columns(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
		var err error
		for err == nil {
			err = a.Row(t.Context(), test.row)
		}
		if !errors.Is(err, errEnough) || len(a.rows) != test.most {
			t.Errorf("%s: %d rows, then %v", name, len(a.rows), err)
		}
	}
	// If the memory is used up, the visitor hears that they should come again.
	all := newAnswers()
	filled(all, "link", linkBytes)
	err := all.start("link").Columns(t.Context(), nil)
	if known := new(server.APIError); !errors.As(err, &known) || toVisitor(known.Code) != ErrBusy {
		t.Errorf("without memory: %v", err)
	}
}
