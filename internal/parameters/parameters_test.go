package parameters

import (
	"encoding/json"
	"errors"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Sealos/plotgres/internal/server"
)

// The web app is tested with the same cases.
func TestSharedCases(t *testing.T) {
	content, err := os.ReadFile("../../web/src/sql/parameter-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []struct {
			Name, SQL  string
			Bound      *string
			Parameters []string
			Lists      []string
			Optional   [][2]int
			Without    []struct {
				Names      []string
				Bound      string
				Parameters []string
			}
			Malformed []int
		}
	}
	if err := json.Unmarshal(content, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Cases) < 50 {
		t.Fatalf("only %d cases", len(file.Cases))
	}
	for _, test := range file.Cases {
		t.Run(test.Name, func(t *testing.T) {
			template := Template{sql: test.SQL}
			offsets, _ := template.read()
			var malformed []int
			for _, found := range offsets {
				malformed = append(malformed, utf8.RuneCountInString(test.SQL[:found.at]))
			}
			if !slices.Equal(malformed, test.Malformed) {
				t.Errorf("malformed = %v, want %v", malformed, test.Malformed)
			}
			if _, err := Parse(test.SQL); (err != nil) != (test.Bound == nil) {
				t.Errorf("Parse: %v", err)
			}
			if test.Bound == nil {
				return
			}
			var parts [][2]int
			for _, part := range template.parts {
				parts = append(parts, [2]int{utf8.RuneCountInString(test.SQL[:part.start]), utf8.RuneCountInString(test.SQL[:part.end])})
			}
			if !slices.Equal(parts, test.Optional) {
				t.Errorf("optional = %v, want %v", parts, test.Optional)
			}
			if got := template.statement(given(template), true); got.SQL != *test.Bound || !slices.Equal(got.names, test.Parameters) {
				t.Errorf("bound = %q %q, want %q %q", got.SQL, got.names, *test.Bound, test.Parameters)
			}
			if !slices.Equal(template.ListNames, test.Lists) {
				t.Errorf("lists = %q, want %q", template.ListNames, test.Lists)
			}
			for _, without := range test.Without {
				if got := template.statement(given(template, without.Names...), true); got.SQL != without.Bound || !slices.Equal(got.names, without.Parameters) {
					t.Errorf("without %q: %q %q, want %q %q", without.Names, got.SQL, got.names, without.Bound, without.Parameters)
				}
			}
		})
	}
}

// given has a value for every parameter of a template, except for these.
func given(template Template, except ...string) bound {
	values := bound{}
	for _, place := range template.places {
		if !slices.Contains(except, place.name) {
			values[place.name], values[place.key()] = text("x"), text("x")
		}
	}
	return values
}

func code(err error) string {
	if expected := new(server.APIError); errors.As(err, &expected) {
		return expected.Code
	}
	return ""
}

func TestParseRejects(t *testing.T) {
	for sql, line := range map[string]string{
		"SELECT $1": "line 1", "SELECT 1,\n{{}}": "line 2", "{{1a}}": "line 1", "{{a b}}": "line 1", "{{a}": "line 1",
		"\n\n{{é}}": "line 3", "a\n[[ b ]]": "line 2", "\n[[ {{a}}\n": "line 2", "[[ {{a}}\n[[ {{b}} ]] ]]": "line 2", "{{" + strings.Repeat("a", 64) + "}}": "line 1",
	} {
		if _, err := Parse(sql); code(err) != "invalid_placeholder" || !strings.Contains(err.Error(), line) {
			t.Errorf("Parse(%q): %v, want an error on %s", sql, err, line)
		}
	}
	if _, err := Parse("a$1 '$1' /* $1 */"); err != nil {
		t.Errorf("$1 inside of other text: %v", err)
	}
	var many strings.Builder
	for i := range maxCount + 1 {
		many.WriteString("{{a" + strings.Repeat("a", i%60) + strings.Repeat("b", i/60) + "}} ")
	}
	if _, err := Parse(many.String()); code(err) != "invalid_placeholder" {
		t.Errorf("too many parameters: %v", err)
	}
}

func TestPosition(t *testing.T) {
	sql := "é {{first}} x {{ second }} '日本' y {{first}} z"
	template, err := Parse(sql)
	if err != nil {
		t.Fatal(err)
	}
	characters := []rune(sql)
	for _, shared := range []bool{false, true} {
		statement := template.statement(nil, shared)
		position := func(part string) int {
			return 1 + utf8.RuneCountInString(statement.SQL[:strings.LastIndex(statement.SQL, part)])
		}
		for _, part := range []string{"é", "x", "'日本'", "y", "z"} {
			if got := statement.Position(position(part)); !strings.HasPrefix(string(characters[got-1:]), part) {
				t.Errorf("the position of %q leads to %q", part, string(characters[got-1:]))
			}
		}
		if got := statement.Position(position("$2") + 1); !strings.HasPrefix(string(characters[got-1:]), "{{ second }}") {
			t.Errorf("the position of $2 leads to %q", string(characters[got-1:]))
		}
		if got := statement.Position(utf8.RuneCountInString(statement.SQL) + 1); got != len(characters)+1 {
			t.Errorf("the end = %d, want %d", got, len(characters)+1)
		}
		if got := statement.Position(0); got != 0 {
			t.Errorf("unknown = %d", got)
		}
		if got := statement.Message("type of $2, not $4 or $1"); got != "type of {{second}}, not $4 or {{first}}" {
			t.Errorf("message = %q", got)
		}
	}
	// SQL from elsewhere has nothing to convert.
	other := Statement{SQL: "SELECT $1"}
	if other.Position(8) != 8 || other.Message("$1") != "$1" {
		t.Error("a statement without a template was converted")
	}
}

func TestPositionWithOptionalParts(t *testing.T) {
	sql := "é [[ x {{a}} é ]] y [[ , {{ b }} 😀 , b[1]]] z\n[[ {{a}} ]] {{c}} end"
	template, err := Parse(sql)
	if err != nil {
		t.Fatal(err)
	}
	characters := []rune(sql)
	for _, without := range [][]string{nil, {"a"}, {"b"}, {"a", "b"}, {"c"}} {
		for _, shared := range []bool{false, true} {
			statement := template.statement(given(template, without...), shared)
			for _, part := range []string{"x", "é", "y", "😀", "b[1]", "z", "end"} {
				at := strings.LastIndex(statement.SQL, part)
				if at < 0 {
					continue // In a part that is left out.
				}
				if got := statement.Position(1 + utf8.RuneCountInString(statement.SQL[:at])); !strings.HasPrefix(string(characters[got-1:]), part) {
					t.Errorf("without %q, the position of %q leads to %q", without, part, string(characters[got-1:]))
				}
			}
			if got := statement.Position(utf8.RuneCountInString(statement.SQL) + 1); got != len(characters)+1 {
				t.Errorf("without %q, the end = %d, want %d", without, got, len(characters)+1)
			}
		}
	}
}

func text(s string) *string { return &s }

func TestTypes(t *testing.T) {
	tests := map[Type]struct{ valid, invalid []string }{
		Text:    {[]string{"", "'; DROP TABLE x; --", "a\nb"}, []string{"a\x00b", strings.Repeat("a", maxValueLength+1)}},
		Integer: {[]string{"0", "-12", "+7", "9223372036854775808"}, []string{"", "1.0", "1e3", " 1", "1\n", "0x10", "١"}},
		Number:  {[]string{"1", "-1.50", ".5", "1.", "1e-9"}, []string{"", ".", "NaN", "Infinity", "1,5", "1 OR 1=1"}},
		Boolean: {[]string{"true", "false"}, []string{"", "t", "1", "TRUE"}},
		Date:    {[]string{"2026-02-28", "2024-02-29"}, []string{"", "2026-02-29", "0000-01-01", "28/02/2026", "today", "2026-2-1"}},
		Timestamp: {
			[]string{"2026-01-31 09:30", "2026-01-31T09:30:15.123456Z", "2026-01-31 23:59:59+05:30", "2026-01-31 00:00-08"},
			[]string{"", "2026-01-31", "2026-02-30 10:00", "2026-01-31 24:00", "2026-01-31 10:60", "now", "2026-01-31 10:00 CET"},
		},
		UUID:    {[]string{"2f6b1c1e-0d43-4a4e-9c43-3b5f7f0f7a11"}, []string{"", "2f6b1c1e", "zf6b1c1e-0d43-4a4e-9c43-3b5f7f0f7a11", "2f6b1c1e_0d43_4a4e_9c43_3b5f7f0f7a11"}},
		Period:  {[]string{"today", "last-7-days", "2026-01-01..", "..2026-02-28"}, []string{"", "2026-01-01", "last week", "..", "2026-02-02..2026-02-01"}},
		"other": {nil, []string{"", "a"}},
	}
	for kind, test := range tests {
		for _, value := range test.valid {
			if err := (Parameter{Name: "p", Type: kind}).CheckValue(One(value)); err != nil {
				t.Errorf("%s %q: %v", kind, value, err)
			}
		}
		for _, value := range test.invalid {
			if err := (Parameter{Name: "p", Type: kind}).CheckValue(One(value)); code(err) != "invalid_parameter_value" {
				t.Errorf("%s %q: %v, want an error", kind, value, err)
			}
		}
	}
}

func TestCheckRejects(t *testing.T) {
	template, err := Parse("{{a}}")
	if err != nil {
		t.Fatal(err)
	}
	a := Parameter{Name: "a", Type: Text}
	if err := template.Check([]Parameter{a, {Name: "unused", Type: Date}}); err != nil {
		t.Errorf("valid declarations: %v", err)
	}
	for name, test := range map[string]struct {
		declared []Parameter
		want     string
	}{
		"undeclared":      {nil, "undeclared_parameter"},
		"other case":      {[]Parameter{{Name: "A", Type: Text}}, "undeclared_parameter"},
		"twice":           {[]Parameter{a, a}, "invalid_parameters"},
		"bad name":        {[]Parameter{a, {Name: "a-b", Type: Text}}, "invalid_parameters"},
		"no type":         {[]Parameter{{Name: "a"}}, "invalid_parameters"},
		"bad label":       {[]Parameter{{Name: "a", Type: Text, Label: "x\ny"}}, "invalid_parameter_label"},
		"bad default":     {[]Parameter{{Name: "a", Type: Integer, DefaultValue: text("x")}}, "invalid_parameter_value"},
		"far too many":    {make([]Parameter, maxCount+1), "invalid_parameters"},
		"null in label":   {[]Parameter{{Name: "a", Type: Text, Label: "\x00"}}, "invalid_parameter_label"},
		"several periods": {[]Parameter{{Name: "a", Type: Period, Multiple: true}}, "invalid_parameters"},
		"two of one":      {[]Parameter{{Name: "a", Type: Text, DefaultValues: []string{"x"}}}, "invalid_parameters"},
		"one of several":  {[]Parameter{{Name: "a", Type: Text, Multiple: true, DefaultValue: text("x")}}, "invalid_parameters"},
		"bad in a list":   {[]Parameter{{Name: "a", Type: Integer, Multiple: true, DefaultValues: []string{"1", "x"}}}, "invalid_parameter_value"},
		"whole period":    {[]Parameter{{Name: "a", Type: Period}}, "invalid_parameters"},
	} {
		if err := template.Check(test.declared); code(err) != test.want {
			t.Errorf("%s: %v, want %s", name, err, test.want)
		}
	}
}

func TestBind(t *testing.T) {
	template, err := Parse("{{b}} {{a}} {{b}} {{c}}")
	if err != nil {
		t.Fatal(err)
	}
	declared := []Parameter{
		{Name: "a", Type: Integer, DefaultValue: text("1")},
		{Name: "b", Type: Text, Required: true},
		{Name: "c", Type: Text},
	}
	got, err := template.Bind(declared, Values{"b": One("")}, Calendar{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].SQL != "$1 $2 $3 $4" || got[1].SQL != "$1 $2 $1 $3" {
		t.Fatalf("Bind = %v", got)
	}
	if each := got[0].Values; len(each) != 4 || *each[0] != "" || *each[1] != "1" || *each[2] != "" || each[3] != nil {
		t.Errorf("separate values = %v", each)
	}
	if shared := got[1].Values; len(shared) != 3 || *shared[0] != "" || *shared[1] != "1" || shared[2] != nil {
		t.Errorf("shared values = %v", shared)
	}
	// What is left out takes its values with it, and an empty text is a value.
	optional, err := Parse("{{b}} [[ {{c}} {{b}} ]]")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := optional.Bind(declared, Values{"b": One("x")}, Calendar{}); err != nil || len(got) != 1 || got[0].SQL != "$1  " || len(got[0].Values) != 1 {
		t.Errorf("without a value: %v, %v", got, err)
	}
	if got, err := optional.Bind(declared, Values{"b": One("x"), "c": One("")}, Calendar{}); err != nil || len(got) != 2 || got[0].SQL != "$1    $2 $3   " {
		t.Errorf("with an empty text: %v, %v", got, err)
	}
	if _, err := optional.Bind(declared, Values{}, Calendar{}); code(err) != "parameter_required" {
		t.Errorf("without a required value: %v", err)
	}
	if got, err := template.Bind(declared, Values{"a": nil, "b": One("x")}, Calendar{}); err != nil || got[0].Values[1] != nil {
		t.Errorf("NULL instead of the default: %v, %v", got, err)
	}
	for name, test := range map[string]struct {
		values Values
		want   string
	}{
		"missing":  {Values{}, "parameter_required"},
		"required": {Values{"b": nil}, "parameter_required"},
		"unknown":  {Values{"b": One("x"), "d": nil}, "unknown_parameter"},
		"invalid":  {Values{"b": One("x"), "a": One("1; DROP")}, "invalid_parameter_value"},
	} {
		if _, err := template.Bind(declared, test.values, Calendar{}); code(err) != test.want {
			t.Errorf("%s: %v, want %s", name, err, test.want)
		}
	}
}

// One value can be used in many places, and is sent once for each of them.
func TestSizeIsLimited(t *testing.T) {
	places := func(count int) string { return "SELECT '' IN (" + strings.Repeat("{{a}},", count-1) + "{{a}})" }
	allocated := func(f func()) uint64 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		f()
		runtime.ReadMemStats(&after)
		return after.TotalAlloc - before.TotalAlloc
	}
	refuse := func(sql string) uint64 {
		return allocated(func() {
			if _, err := Parse(sql); code(err) != "invalid_placeholder" || !strings.Contains(err.Error(), "1000 places") {
				t.Errorf("too many places: %v", err)
			}
		})
	}
	// Compared and not absolute, because the race detector makes Go use more memory.
	if few, many := refuse(places(maxPlaces+1)), refuse(places(16_000)); many > 3*few {
		t.Errorf("refusing 16000 places took %d bytes, and %d places %d", many, maxPlaces+1, few)
	}

	template, err := Parse(places(maxPlaces))
	if err != nil {
		t.Fatal(err)
	}
	fits, tooLong := strings.Repeat("x", maxBoundBytes/maxPlaces), strings.Repeat("x", maxBoundBytes/maxPlaces+1)
	declared := []Parameter{{Name: "a", Type: Text}}
	if _, err := template.Bind(declared, Values{"a": One(fits)}, Calendar{}); err != nil {
		t.Errorf("the largest value: %v", err)
	}
	used := allocated(func() {
		if _, err := template.Bind(declared, Values{"a": One(tooLong)}, Calendar{}); code(err) != "parameter_values_too_large" || !strings.Contains(err.Error(), "1000000 bytes") {
			t.Errorf("too large a value: %v", err)
		}
	})
	if used > 64<<10 {
		t.Errorf("refusing the value took %d bytes", used)
	}

	// A question that cannot run with its own defaults is not saved.
	declared[0].DefaultValue = &fits
	if err := template.Check(declared); err != nil {
		t.Errorf("the largest default: %v", err)
	}
	declared[0].DefaultValue = &tooLong
	if err := template.Check(declared); code(err) != "parameter_values_too_large" {
		t.Errorf("too large a default: %v", err)
	}
	long := strings.Repeat("x", maxValueLength)
	declared = nil
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		declared = append(declared, Parameter{Name: name, Type: Text, DefaultValue: &long})
	}
	if err := (Template{}).Check(declared); err != nil {
		t.Errorf("the largest defaults: %v", err)
	}
	declared = append(declared, Parameter{Name: "f", Type: Text, DefaultValue: text("x")})
	if err := (Template{}).Check(declared); code(err) != "invalid_parameters" || !strings.Contains(err.Error(), "50000 bytes") {
		t.Errorf("too many defaults: %v", err)
	}
}

func TestWords(t *testing.T) {
	const sql = "SELECT a.\"b c\", 'x)' /* (LIMIT 1 */ FROM (SELECT 1 LIMIT 2) t -- LIMIT 3\nWHERE x = $$)$$ LIMIT {{ n }} OFFSET 10"
	want := []string{"SELECT", "a", ".", "\"b c\"", ",", "'", "FROM", "()", "t", "WHERE", "x", "=", "'", "LIMIT", "{{ n }}", "OFFSET", "10"}
	if got := Words(sql); !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if got := Groups(sql).Groups; len(got) != 1 || !slices.Equal(got[0].Words, []string{"SELECT", "1", "LIMIT", "2"}) {
		t.Errorf("the groups are %+v", got)
	}
	if got := Groups("f(a, (b)) ) (c").Groups; len(got) != 2 || !slices.Equal(got[0].Words, []string{"a", ",", "()"}) || !slices.Equal(got[0].Groups[0].Words, []string{"b"}) || !slices.Equal(got[1].Words, []string{"c"}) {
		t.Errorf("the groups are %+v", got)
	}
}

// A condition that decides whose rows somebody sees must not disappear with an optional part.
func TestDrops(t *testing.T) {
	for _, test := range []struct {
		sql   string
		given []string
		want  bool
	}{
		{"SELECT 1 WHERE a = {{a}}", []string{"a"}, false},
		{"SELECT 1 WHERE a = {{a}} [[ AND b = {{b}} ]]", []string{"a"}, false},
		{"SELECT 1 WHERE true [[ AND a = {{a}} ]]", []string{"a"}, false},
		{"SELECT 1 WHERE true [[ AND a = {{a}} AND b = {{b}} ]]", []string{"a"}, true},
		{"SELECT 1 WHERE true [[ AND a = {{a}} AND b = {{b}} ]]", []string{"a", "b"}, false},
		// It is there once more, but not in each place.
		{"SELECT 1 WHERE a = {{a}} UNION ALL SELECT 2 WHERE true [[ AND a = {{a}} AND b = {{b}} ]]", []string{"a"}, true},
		{"SELECT 1 WHERE true [[ AND d >= {{a.start}} AND d < {{a.end}} AND b = {{b}} ]]", []string{"a"}, true},
		{"SELECT 1 WHERE a = {{a}} /* [[ {{a}} {{b}} ]] */", []string{"a"}, false},
	} {
		template, err := Parse(test.sql)
		if err != nil {
			t.Fatal(err)
		}
		if got := template.Drops("a", func(name string) bool { return slices.Contains(test.given, name) }); got != test.want {
			t.Errorf("%s with %v: %t", test.sql, test.given, got)
		}
	}
}

// The web app is tested with the same cases.
func TestRelax(t *testing.T) {
	content, err := os.ReadFile("../../web/src/sql/requiredCases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		SQL      string
		Required []string
	}
	if err := json.Unmarshal(content, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("%d cases: %v", len(cases), err)
	}
	for _, test := range cases {
		template, err := Parse(test.SQL)
		if err != nil {
			t.Fatalf("%s: %v", test.SQL, err)
		}
		declared := []Parameter{{Name: "a", Type: Text, Required: true}, {Name: "b", Type: Text, Required: true}}
		template.Relax(declared)
		required := []string{}
		for _, p := range template.Used(declared) {
			if p.Required {
				required = append(required, p.Name)
			}
		}
		if !slices.Equal(required, test.Required) {
			t.Errorf("%s: %v", test.SQL, required)
		}
	}
}
