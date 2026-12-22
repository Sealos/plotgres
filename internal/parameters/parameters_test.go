package parameters

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Sealos/plotgres/internal/server"
)

func TestParse(t *testing.T) {
	tests := map[string]struct {
		sql, want string
		names     []string
	}{
		"none":                 {"SELECT 1", "SELECT 1", nil},
		"one":                  {"SELECT {{a}}", "SELECT  $1 ", []string{"a"}},
		"repeated":             {"{{a}}+{{b}}+{{ a }}", " $1 + $2 + $1 ", []string{"a", "b"}},
		"touching":             {"x{{a}}1{{b}}{{a}}", "x $1 1 $2  $1 ", []string{"a", "b"}},
		"string":               {"'{{a}}' {{b}}", "'{{a}}'  $1 ", []string{"b"}},
		"doubled quote":        {"'it''s {{a}}' {{b}}", "'it''s {{a}}'  $1 ", []string{"b"}},
		"backslash is plain":   {`'\' {{a}}`, `'\'  $1 `, []string{"a"}},
		"escape string":        {`E'\' {{a}}' {{b}}`, `E'\' {{a}}'  $1 `, []string{"b"}},
		"continued escape":     {"e'a' -- '\n '\\' {{a}}' {{b}}", "e'a' -- '\n '\\' {{a}}'  $1 ", []string{"b"}},
		"not continued":        {`E'a' '\' {{b}}`, `E'a' '\'  $1 `, []string{"b"}},
		"name ends in e":       {`date'\' {{a}}`, `date'\'  $1 `, []string{"a"}},
		"identifier":           {`"{{a}}" "x""{{a}}" {{b}}`, `"{{a}}" "x""{{a}}"  $1 `, []string{"b"}},
		"dollar":               {"$${{a}}$$ {{b}}", "$${{a}}$$  $1 ", []string{"b"}},
		"tagged dollar":        {"$f$ $$ {{a}} $g$ $f$ {{b}}", "$f$ $$ {{a}} $g$ $f$  $1 ", []string{"b"}},
		"tag outside ASCII":    {"$é$ {{a}} $é$ {{b}}", "$é$ {{a}} $é$  $1 ", []string{"b"}},
		"dollar in a name":     {"a$b$ {{a}} $b$", "a$b$  $1  $b$", []string{"a"}},
		"line comment":         {"-- {{a}} '\n{{b}}", "-- {{a}} '\n $1 ", []string{"b"}},
		"block comment":        {"/* {{a}} /* */ {{a}} */ {{b}}", "/* {{a}} /* */ {{a}} */  $1 ", []string{"b"}},
		"not a comment end":    {"/*/ {{a}} */ {{b}}", "/*/ {{a}} */  $1 ", []string{"b"}},
		"quote in comment":     {"/* ' */ {{b}} '", "/* ' */  $1  '", []string{"b"}},
		"comment in string":    {"'--' {{a}} '/*' {{b}}", "'--'  $1  '/*'  $2 ", []string{"a", "b"}},
		"unterminated string":  {"{{a}} '{{b}}", " $1  '{{b}}", []string{"a"}},
		"unterminated comment": {"{{a}} /*{{b}}", " $1  /*{{b}}", []string{"a"}},
		"unterminated dollar":  {"{{a}} $x${{b}}$$", " $1  $x${{b}}$$", []string{"a"}},
		"unterminated escape":  {`{{a}} E'\`, ` $1  E'\`, []string{"a"}},
		"after another script": {"'日本' {{a}}", "'日本'  $1 ", []string{"a"}},
		"array literal":        {"'{{1,2},{3,4}}'::int[]", "'{{1,2},{3,4}}'::int[]", nil},
		"dollar in an escape":  {`E'$1'`, `E'$1'`, nil},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := Parse(test.sql)
			if err != nil {
				t.Fatal(err)
			}
			if got.SQL != test.want || !slices.Equal(got.Names, test.names) {
				t.Errorf("Parse(%q) = %q %q, want %q %q", test.sql, got.SQL, got.Names, test.want, test.names)
			}
		})
	}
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
		"\n\n{{é}}": "line 3", "{{" + strings.Repeat("a", 64) + "}}": "line 1",
	} {
		if _, err := Parse(sql); code(err) != "invalid_placeholder" || !strings.Contains(err.Error(), line) {
			t.Errorf("Parse(%q): %v, want an error on %s", sql, err, line)
		}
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
	sql := "é {{first}} x {{second}} '日本' y{{first}}z"
	template, err := Parse(sql)
	if err != nil {
		t.Fatal(err)
	}
	characters := []rune(sql)
	for _, part := range []string{"é", "x", "'日本'", "y", "z"} {
		position := 1 + utf8.RuneCountInString(template.SQL[:strings.LastIndex(template.SQL, part)])
		got := template.Position(position)
		if !strings.HasPrefix(string(characters[got-1:]), part) {
			t.Errorf("the position of %q leads to %q", part, string(characters[got-1:]))
		}
	}
	second := 1 + utf8.RuneCountInString(template.SQL[:strings.Index(template.SQL, "$2")])
	if got := template.Position(second); !strings.HasPrefix(string(characters[got-1:]), "{{second}}") {
		t.Errorf("the position of $2 leads to %q", string(characters[got-1:]))
	}
	if got := template.Position(utf8.RuneCountInString(template.SQL) + 1); got != len(characters)+1 {
		t.Errorf("the end = %d, want %d", got, len(characters)+1)
	}
	if got := template.Position(0); got != 0 {
		t.Errorf("unknown = %d", got)
	}
	if got := template.Message("type of $2, not $3 or $1"); got != "type of {{second}}, not $3 or {{first}}" {
		t.Errorf("message = %q", got)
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
		UUID:    {[]string{"2f6b1c1e-0d43-4a4e-9c43-3b5f7f0f7a11"}, []string{"", "2f6b1c1e", "zf6b1c1e-0d43-4a4e-9c43-3b5f7f0f7a11"}},
		"other": {nil, []string{"", "a"}},
	}
	for kind, test := range tests {
		for _, value := range test.valid {
			if err := (Parameter{Name: "p", Type: kind}).checkValue(value); err != nil {
				t.Errorf("%s %q: %v", kind, value, err)
			}
		}
		for _, value := range test.invalid {
			if err := (Parameter{Name: "p", Type: kind}).checkValue(value); code(err) != "invalid_parameter_value" {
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
		"undeclared":    {nil, "undeclared_parameter"},
		"other case":    {[]Parameter{{Name: "A", Type: Text}}, "undeclared_parameter"},
		"twice":         {[]Parameter{a, a}, "invalid_parameters"},
		"bad name":      {[]Parameter{a, {Name: "a-b", Type: Text}}, "invalid_parameters"},
		"no type":       {[]Parameter{{Name: "a"}}, "invalid_parameters"},
		"bad label":     {[]Parameter{{Name: "a", Type: Text, Label: "x\ny"}}, "invalid_parameter_label"},
		"bad default":   {[]Parameter{{Name: "a", Type: Integer, DefaultValue: text("x")}}, "invalid_parameter_value"},
		"far too many":  {make([]Parameter, maxCount+1), "invalid_parameters"},
		"null in label": {[]Parameter{{Name: "a", Type: Text, Label: "\x00"}}, "invalid_parameter_label"},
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
	got, err := template.Bind(declared, Values{"b": text("")})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || *got[0] != "" || *got[1] != "1" || got[2] != nil {
		t.Errorf("Bind = %v", got)
	}
	if got, err := template.Bind(declared, Values{"a": nil, "b": text("x")}); err != nil || got[1] != nil {
		t.Errorf("NULL instead of the default: %v, %v", got, err)
	}
	for name, test := range map[string]struct {
		values Values
		want   string
	}{
		"missing":  {Values{}, "parameter_required"},
		"required": {Values{"b": nil}, "parameter_required"},
		"unknown":  {Values{"b": text("x"), "d": nil}, "unknown_parameter"},
		"invalid":  {Values{"b": text("x"), "a": text("1; DROP")}, "invalid_parameter_value"},
	} {
		if _, err := template.Bind(declared, test.values); code(err) != test.want {
			t.Errorf("%s: %v, want %s", name, err, test.want)
		}
	}
}
