package alerts

import (
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/results"
)

func text(value string) *string { return &value }

const (
	bigint  = 20
	double  = 701
	numeric = 1700
	words   = 25
)

func asItIs(name string) string { return name }

// look runs rows of one column through a condition.
func look(t *testing.T, c Condition, oid uint32, rows ...*string) finding {
	t.Helper()
	if err := c.validate(); err != nil {
		t.Fatal(err)
	}
	o := observe(&c)
	if err := o.Columns(t.Context(), []query.Column{{Name: "other", TypeOID: words}, {Name: "n", TypeOID: oid}}); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		values := [][]byte{[]byte("x"), nil}
		if row != nil {
			values[1] = []byte(*row)
		}
		if err := o.Row(t.Context(), values); err != nil {
			t.Fatal(err)
		}
		clear(values[0]) // They are valid only during the call.
		clear(values[1])
	}
	return c.judge(o, query.Summary{Rows: int64(len(rows))})
}

func TestNumbersAreComparedExactly(t *testing.T) {
	above := func(n string) Condition { return Condition{Kind: Above, Column: "n", Upper: &n} }
	below := func(n string) Condition { return Condition{Kind: Below, Column: "n", Lower: &n} }
	outside := func(from, to string) Condition {
		return Condition{Kind: Outside, Column: "n", Lower: &from, Upper: &to}
	}
	for _, test := range []struct {
		c     Condition
		oid   uint32
		value string
		want  State
	}{
		{above("100"), bigint, "100", Normal},
		{above("100"), bigint, "101", Triggered},
		{above("100"), numeric, "100.00", Normal},
		{above("100"), numeric, "100.000000000000000000000000000001", Triggered},
		{above("9007199254740992"), bigint, "9007199254740993", Triggered}, // The same as a double.
		{above("0.1"), double, "0.1", Normal},
		{above("0.1"), double, "0.30000000000000004", Triggered},
		{above("1000"), double, "1e+300", Triggered},
		{above("0"), double, "1e-300", Triggered},
		{above("-5"), numeric, "-5.1", Normal},
		{below("0"), numeric, "-0.01", Triggered},
		{below("0"), numeric, "0", Normal},
		{outside("1", "2"), numeric, "0.9", Triggered},
		{outside("1", "2"), numeric, "1", Normal},
		{outside("1", "2"), numeric, "2", Normal},
		{outside("1", "2"), numeric, "2.1", Triggered},
		{above("1"), numeric, "Infinity", Triggered},
		{above("1"), numeric, "-Infinity", Normal},
		{below("1"), double, "-Infinity", Triggered},
		{below("1"), double, "Infinity", Normal},
		{outside("1", "2"), double, "-Infinity", Triggered},
		{above("1"), numeric, "NaN", Failed},
		{below("1"), double, "NaN", Failed},
		{above("1"), numeric, strings.Repeat("9", 131_072) + "." + strings.Repeat("1", 16_383), Triggered},
	} {
		got := look(t, test.c, test.oid, &test.value)
		if got.state != test.want || (got.problem != "") != (test.want == Failed) || (got.value != "") != (test.want != Failed) || len(got.value) > 110 {
			t.Errorf("%s with %.50s: %+v, want %s", test.c.words(asItIs), test.value, got, test.want)
		}
	}
}

// Whatever cannot be compared is never normal.
func TestWhatCannotBeComparedIsAFailedCheck(t *testing.T) {
	c := Condition{Kind: Above, Column: "n", Upper: text("1")}
	missing, twice := Condition{Kind: Above, Column: "N", Upper: text("1")}, &observation{column: "n"}
	_ = twice.Columns(t.Context(), []query.Column{{Name: "n", TypeOID: bigint}, {Name: "n", TypeOID: bigint}})
	_ = twice.Row(t.Context(), [][]byte{[]byte("0"), []byte("0")})
	for want, got := range map[string]finding{
		"is NULL":           look(t, c, bigint, nil, text("5")),
		"has no numbers":    look(t, c, words, text("0")),
		"no row":            look(t, c, bigint),
		"no column":         look(t, missing, bigint, text("0")),
		"has 2 columns":     c.judge(twice, query.Summary{Rows: 1}),
		"larger than this":  c.judge(&observation{column: "n", number: place{matches: 1}, isNumeric: true}, query.Summary{Truncation: query.TruncatedLargeRow}),
		"larger than that ": (&Condition{Kind: NoRows}).judge(&observation{}, query.Summary{Truncation: query.TruncatedLargeRow}),
	} {
		if want == "larger than that " {
			want = "larger than this"
		}
		if got.state != Failed || !strings.Contains(got.problem, want) || got.value != "" {
			t.Errorf("%s: %+v", want, got)
		}
	}
}

func TestRowsAndFailures(t *testing.T) {
	for _, test := range []struct {
		kind    ConditionKind
		summary query.Summary
		want    finding
	}{
		{HasRows, query.Summary{}, finding{state: Normal, value: "0"}},
		{HasRows, query.Summary{Rows: 3}, finding{state: Triggered, value: "3"}},
		{HasRows, query.Summary{Rows: 10, Truncation: query.TruncatedRows}, finding{state: Triggered, value: "at least 10"}},
		{NoRows, query.Summary{}, finding{state: Triggered, value: "0"}},
		{NoRows, query.Summary{Rows: 3}, finding{state: Normal, value: "3"}},
		{Failure, query.Summary{}, finding{state: Normal}},
	} {
		c := Condition{Kind: test.kind}
		if got := c.judge(&observation{}, test.summary); got != test.want {
			t.Errorf("%s, %+v: %+v", test.kind, test.summary, got)
		}
		want := finding{state: Failed, problem: "Why"}
		if got := c.judgeFailure(&results.RunError{Message: "Why"}); got != want {
			t.Errorf("%s fails because of Plotgres: %+v", test.kind, got)
		}
		if test.kind == Failure {
			want.state = Triggered
		}
		if got := c.judgeFailure(&results.RunError{Message: "Why", Database: true}); got != want {
			t.Errorf("%s fails: %+v", test.kind, got)
		}
	}
}

func TestConditionsThatAreRefused(t *testing.T) {
	for _, c := range []Condition{
		{}, {Kind: "equal"}, {Kind: HasRows, Column: "n"}, {Kind: Failure, Upper: text("1")}, {Kind: Above, Column: "n"}, {Kind: Above, Upper: text("1")},
		{Kind: Above, Column: "n", Lower: text("1"), Upper: text("2")}, {Kind: Below, Column: "n", Upper: text("1")},
		{Kind: Outside, Column: "n", Lower: text("1")}, {Kind: Outside, Column: "n", Lower: text("2"), Upper: text("1")},
		{Kind: Above, Column: "n", Upper: text("1/2")}, {Kind: Above, Column: "n", Upper: text("1e9")}, {Kind: Above, Column: "n", Upper: text("NaN")},
		{Kind: Above, Column: "n", Upper: text("")}, {Kind: Above, Column: "n", Upper: text(strings.Repeat("1", 41))}, {Kind: Above, Column: "n", Upper: text("1\n")},
		{Kind: Above, Column: strings.Repeat("n", 201), Upper: text("1")},
	} {
		if err := c.validate(); err == nil {
			t.Errorf("%+v is accepted", c)
		}
	}
}

// clock lets an alert be checked every ten minutes, as tell does.
type clock struct {
	telling
	now time.Time
}

// run returns a letter for each check: capital if recipients are told. A lower case m before
// a check mutes the alert, and u ends that.
func (c *clock) run(checks string) string {
	states := map[rune]State{'n': Normal, 't': Triggered, 'f': Failed}
	var told strings.Builder
	for _, letter := range checks {
		switch letter {
		case 'm', 'u':
			c.muted = letter == 'm'
			continue
		}
		c.now = c.now.Add(10 * time.Minute)
		if !c.due(states[letter], c.now) {
			told.WriteRune(letter)
			continue
		}
		c.told, c.toldFor = states[letter], c.now
		told.WriteString(strings.ToUpper(string(letter)))
	}
	return told.String()
}

func TestWhenRecipientsAreTold(t *testing.T) {
	for _, test := range []struct {
		repeat Repeat
		checks string
		want   string
	}{
		{Once, "nnttttnntt", "nnTtttNnTt"},
		{Once, "ttffttn", "TtFfTtN"}, // Each change is news.
		{Once, "ffn", "FfN"},
		{EveryCheck, "nttttnn", "nTTTTNn"},
		{EveryCheck, "ff", "FF"},
		{AfterPause, "nttttttttn", "nTttTttTtN"}, // 30 minutes.
		{AfterPause, "tntt", "TNTt"},
		// While it is muted nobody is told, and afterwards only what is still so.
		{Once, "mtttutt", "tttTt"},
		{Once, "tmnnun", "TnnN"},
		{Once, "tmntut", "Tntt"},
		{Once, "mtnun", "tnn"},
		{EveryCheck, "tmttut", "TttT"},
		{AfterPause, "tmtttut", "TtttT"},
	} {
		c := &clock{telling{repeat: test.repeat, pause: 30 * time.Minute}, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)}
		if got := c.run(test.checks); got != test.want {
			t.Errorf("%s, %s: %s, want %s", test.repeat, test.checks, got, test.want)
		}
	}
}

// The day on which the clocks go forward has 23 hours. That counts only for checks at a time of
// the day: every other pause is a full one.
func TestAPauseOfDays(t *testing.T) {
	last := time.Date(2026, 3, 28, 7, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		byDay               bool
		pause, since, first time.Duration // first is when the pause is over
	}{
		{true, day, 12 * time.Hour, 23 * time.Hour},
		{true, 7 * day, 6 * day, 7*day - time.Hour},
		{true, 25 * time.Hour, day, 25 * time.Hour},
		{false, day, 23 * time.Hour, day},
		{false, 7 * day, 7*day - time.Hour, 7 * day},
		{false, time.Hour, 59 * time.Minute, time.Hour},
	} {
		told := telling{knowledge: knowledge{told: Triggered, toldFor: last}, repeat: AfterPause, pause: test.pause, byDay: test.byDay}
		if told.due(Triggered, last.Add(test.since)) || !told.due(Triggered, last.Add(test.first)) {
			t.Errorf("a pause of %s, by day %t: %t after %s and %t after %s", test.pause, test.byDay,
				told.due(Triggered, last.Add(test.since)), test.since, told.due(Triggered, last.Add(test.first)), test.first)
		}
	}
}

// Who could not be reached is tried once a day, whatever is found and however often others are told.
func TestAFailingRecipientIsToldOnceADay(t *testing.T) {
	failed := time.Date(2026, 3, 1, 7, 0, 0, 0, time.UTC)
	for _, repeat := range []Repeat{Once, EveryCheck, AfterPause} {
		told := telling{knowledge: knowledge{failedFor: failed}, repeat: repeat, pause: time.Hour}
		for _, found := range []State{Triggered, Failed} {
			if told.due(found, failed.Add(23*time.Hour)) || !told.due(found, failed.Add(day)) {
				t.Errorf("%s, %s: not a day later", repeat, found)
			}
		}
		if told.due(Normal, failed.Add(day)) {
			t.Errorf("%s: someone who knows of nothing hears that all is normal again", repeat)
		}
	}
}

func TestMessagesHaveOnlyWhatWasChosen(t *testing.T) {
	a := &alert{name: "Stock is low", questionID: "q1", questionName: "Zebra stock", condition: Condition{Kind: Below, Column: "pieces", Lower: text("12.5")}}
	at := time.Date(2026, 3, 1, 8, 5, 0, 0, time.UTC)
	again := false
	everything := func(state State) string {
		m := a.message(told{state: state, value: "7", at: at, owner: "Ada Example", answersAgain: again}, address.MustParse("https://plotgres.example.com"))
		lines := append([]string{m.Title}, m.Paragraphs...)
		for _, field := range m.Fields {
			lines = append(lines, field.Name+": "+field.Value)
		}
		return strings.Join(lines, "\n") + "\n" + m.Link.Label + m.Link.URL + "\n" + m.Note
	}
	for _, state := range []State{Normal, Triggered, Failed} {
		got := everything(state)
		for _, secret := range []string{"Zebra", "pieces", "12.5", "7"} {
			if strings.Contains(got, secret) {
				t.Errorf("%s has %q: %s", state, secret, got)
			}
		}
		if !strings.Contains(got, "Stock is low") || !strings.Contains(got, "https://plotgres.example.com/questions/q1") || !strings.Contains(got, "1 March 2026 at 08:05 UTC") ||
			!strings.Contains(got, "Ada Example") {
			t.Errorf("%s: %s", state, got)
		}
	}
	// Without an alarm, none can be over.
	if got := everything(Normal); !strings.Contains(got, "is not met any more") {
		t.Errorf("after an alarm: %s", got)
	}
	again = true
	if got := everything(Normal); !strings.Contains(got, "working again") || strings.Contains(got, "any more") || strings.Contains(got, "Back to normal") {
		t.Errorf("after failures: %s", got)
	}
	a.include = inclusion{Question: true, Condition: true, Value: true}
	for _, want := range []string{"\nQuestion: Zebra stock\n", "\nCondition: pieces is below 12.5\n", "\npieces: 7 in the first row\n"} {
		if got := everything(Triggered); !strings.Contains(got, want) {
			t.Errorf("no %q in %s", want, got)
		}
	}
}
