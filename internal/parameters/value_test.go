package parameters

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestValueInJSON(t *testing.T) {
	for encoded, want := range map[string]Value{`null`: nil, `""`: {""}, `"a"`: {"a"}, `[]`: nil, `["a"]`: {"a"}, `["a","b"]`: {"a", "b"}} {
		var got Value
		if err := json.Unmarshal([]byte(encoded), &got); err != nil || !slices.Equal(got, want) || (got == nil) != (want == nil) {
			t.Errorf("%s = %q, %v", encoded, got, err)
		}
	}
	for _, encoded := range []string{`1`, `true`, `{}`, `[1]`, `[null]`, `["a",null]`, `[["a"]]`} {
		if err := json.Unmarshal([]byte(encoded), new(Value)); err == nil {
			t.Errorf("%s was accepted", encoded)
		}
	}
	for want, value := range map[string]Value{`null`: nil, `"a"`: {"a"}, `["a","b"]`: {"a", "b"}} {
		if got, err := json.Marshal(value); err != nil || string(got) != want {
			t.Errorf("%q = %s, %v", value, got, err)
		}
	}
}

func TestSeveralValues(t *testing.T) {
	template, err := Parse("{{a}} [[ {{b}} ]]")
	if err != nil {
		t.Fatal(err)
	}
	declared := []Parameter{{Name: "a", Type: Text, Multiple: true, DefaultValues: []string{"x", "y"}}, {Name: "b", Type: Integer, Multiple: true}}
	if err := template.Check(declared); err != nil {
		t.Fatal(err)
	}
	for want, values := range map[string]Values{
		`$1  |{"x","y"}`:                   {},
		`$1  |{""}`:                        {"a": {""}},
		`$1  |{"NULL","a,b","{","\"\\\""}`: {"a": {"NULL", "a,b", "{", `"\"`}},
		`$1    $2   |{"x"}|{"2","1"}`:      {"a": {"x", "x"}, "b": {"2", "1", "2"}},
	} {
		got, err := template.Bind(declared, values, Calendar{})
		if err != nil {
			t.Fatal(err)
		}
		text := got[0].SQL
		for _, value := range got[0].Values {
			text += "|" + *value
		}
		if text != want {
			t.Errorf("%v: %s, want %s", values, text, want)
		}
	}
	if got, err := template.Bind(declared, Values{"a": {}}, Calendar{}); err != nil || got[0].Values[0] != nil {
		t.Errorf("an empty list: %v, %v", got, err)
	}
	many := make(Value, maxValues+1)
	for i := range many {
		many[i] = strings.Repeat("1", i%5+1)
	}
	for name, values := range map[string]Values{"wrong type": {"b": {"1", "x"}}, "too many": {"b": many}} {
		if _, err := template.Bind(declared, values, Calendar{}); code(err) != "invalid_parameter_value" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := template.Bind([]Parameter{{Name: "a", Type: Text}, {Name: "b", Type: Text}}, Values{"a": {"x", "y"}}, Calendar{}); code(err) != "invalid_parameter_value" {
		t.Errorf("two values of one: %v", err)
	}
	large := Value{}
	for i := range 101 {
		large = append(large, fmt.Sprintf("%03d", i)+strings.Repeat("x", 9990))
	}
	if _, err := template.Bind(declared, Values{"a": large}, Calendar{}); code(err) != "parameter_values_too_large" {
		t.Errorf("too large: %v", err)
	}
}

func TestSeveralValuesAreNotComparedAsOne(t *testing.T) {
	declared := []Parameter{{Name: "a", Type: Text, Multiple: true}}
	for sql, valid := range map[string]bool{
		"x = ANY({{a}})": true, "x <> ALL ( {{a}} )": true, "unnest({{a}}::text[])": true, "x = {{a}}::text[]": true, "within({{a}})": true, "x && {{a}}": true,
		"f(b => {{a}})": true, `"countThem"({{a}}) > 0`: true, "f /* c */ ({{a}}) = 1": true, "x = ({{a}})::text[]": true, "x IN (SELECT id FROM t WHERE y && {{a}})": true, "x IN (cardinality({{a}}))": true, "'x = (' || cardinality({{a}})": true,
		"{{a}} = '{}'::text[]": true, "{{a}} <> ARRAY['a']": true, "{{a}} = array(SELECT 1)": true, "({{a}}) = '{\"it''s\"}' :: character varying(3)[]": true, "{{a}} = other::int[]": true,
		"'{}'::text[] = {{a}}": true, "ARRAY['a]', 'b'] <> {{a}}": true, "x AND ARRAY [[1], [2]] = ({{a}})": true, "'{}'::timestamp with time zone[] = {{a}}": true,
		"{{a}} = '{}'": false, "{{a}} = '{}'::text": false, "{{a}} = array_length(x, 1)": false, "{{a}} = x[1]": false, "x[1] = {{a}}": false, "x['array[1]'] = {{a}}": false, "my_array[1] = {{a}}": false,
		"{{a}} = y::int AND tags[1] = 'x'": false, "x::int IS NOT NULL AND tags[1] = {{a}}": false, "{{a}} = '{}'::pg_catalog.\"text\"[]": true, "'{}'::double precision[] = {{a}}": true,
		"{{a}} = x AND y::text[] = '{}'": false, "x::text[] IS NULL AND y = {{a}}": false, "x IN (ARRAY['a'], {{a}})": false,
		"{{a}} = x": false, "({{a}}) <> x": false, "{{a}} != x": false, "x = ({{a}})": false, "x = ( ({{a}} ) )": false, "x IN ('(', {{a}}, 'b')": false, "x IN /* some */ (lower('b'), {{a}})": false,
		"x <= {{a}}": false, "x > {{a}}": false, "x <@ {{a}}": true, "x = {{a}}": false, "x IN ({{a}})": false, "x not in (\n{{a}} )": false, "x <> {{a}}": false, "x != {{a}}": false,
	} {
		template, err := Parse(sql)
		if err != nil {
			t.Fatal(err)
		}
		if err := template.Check(declared); (err == nil) != valid {
			t.Errorf("%s: %v", sql, err)
		}
		if err := template.Check([]Parameter{{Name: "a", Type: Text}}); err != nil {
			t.Errorf("%s with one value: %v", sql, err)
		}
	}
}
