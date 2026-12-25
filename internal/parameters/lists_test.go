package parameters

import (
	"strings"
	"testing"
)

func cells(values ...string) []*string {
	found := make([]*string, len(values))
	for i := range values {
		if values[i] != "-" {
			found[i] = &values[i]
		}
	}
	return found
}

var vip = List{
	Name: "vip", Columns: []ListColumn{{Name: "id", Type: Integer}, {Name: `na"me) --`, Type: Text}},
	Values: []string{ListValues(cells("1", "2")), ListValues(cells(`a"b\c`, "-"))},
}

func TestListIsReadLikeATable(t *testing.T) {
	template, err := Parse("SELECT {{x}} FROM {{list:vip}} v, {{list:vip}} WHERE nothing = {{x}}")
	if err != nil {
		t.Fatal(err)
	}
	declared := []Parameter{{Name: "x", Type: Text}}
	statements, err := template.WithLists(Lists{"vip": vip}).Bind(declared, Values{"x": {"y"}}, Calendar{})
	if err != nil {
		t.Fatal(err)
	}
	const list = `((SELECT) AS "plotgres_vip" CROSS JOIN ROWS FROM (pg_catalog.unnest($2::pg_catalog.int8[]), pg_catalog.unnest($3::pg_catalog.text[])) AS "vip" ("id", "na""me) --"))`
	if want := "SELECT $1 FROM " + list + " v, " + list + " WHERE nothing = $4"; statements[0].SQL != want {
		t.Errorf("got  %s\nwant %s", statements[0].SQL, want)
	}
	if got := *statements[0].Values[2]; got != `{"a\"b\\c",NULL}` {
		t.Errorf("the names are %s", got)
	}
	at := strings.Index(statements[0].SQL, "nothing") + 1
	if got := statements[0].Position(at); got != strings.Index("SELECT {{x}} FROM {{list:vip}} v, {{list:vip}} WHERE nothing", "nothing")+1 {
		t.Errorf("the error is at %d", got)
	}
	if got := statements[0].Position(strings.Index(statements[0].SQL, "int8") + 1); got != strings.Index("SELECT {{x}} FROM {{list", "{{list")+1 {
		t.Errorf("an error inside of the list is at %d", got)
	}
	if got := statements[0].Message("the type of parameter $3"); got != "the type of parameter {{list:vip}}" {
		t.Error(got)
	}
	if len(statements) != 2 { // For x. The list has one number each time.
		t.Errorf("there are %d statements", len(statements))
	}
}

func TestListThatIsNotThere(t *testing.T) {
	template, err := Parse("SELECT FROM {{list:gone}}")
	if err != nil {
		t.Fatal(err)
	}
	for _, lists := range []Lists{nil, {"gone": {Name: "gone", Columns: vip.Columns}}} { // Without its values, it must not seem to be empty.
		if _, err := template.WithLists(lists).Bind(nil, nil, Calendar{}); code(err) != "unknown_list" {
			t.Errorf("Bind: %v", err)
		}
		if _, err := ReadLists(Statement{SQL: "SELECT FROM {{list:gone}}"}, lists); code(err) != "unknown_list" {
			t.Errorf("ReadLists: %v", err)
		}
	}
	if got := template.Ways().All[0].SQL[0]; got != "SELECT FROM {{list:gone}}" {
		t.Errorf("way: %s", got)
	}
	if _, err := Parse("SELECT 1 WHERE 1 IN ({{list:vip}})"); code(err) != "invalid_placeholder" {
		t.Errorf("a list as a value: %v", err)
	}
}

func TestReadLists(t *testing.T) {
	first := "x"
	got, err := ReadLists(Statement{SQL: `SELECT '{{list:vip}}', "{{x}}" FROM {{list:vip}} WHERE a = $1`, Values: []*string{&first}, TellsGaps: true}, Lists{"vip": vip})
	if err != nil {
		t.Fatal(err)
	}
	const want = `SELECT '{{list:vip}}', "{{x}}" FROM ((SELECT) AS "plotgres_vip" CROSS JOIN ROWS FROM (pg_catalog.unnest($2::pg_catalog.int8[]), pg_catalog.unnest($3::pg_catalog.text[])) AS "vip" ("id", "na""me) --")) WHERE a = $1`
	if got.SQL != want || len(got.Values) != 3 || got.Values[0] != &first || !got.TellsGaps {
		t.Errorf("got %q %v", got.SQL, got.Values)
	}
	if message := got.Message("$1 and $2"); message != "$1 and {{list:vip}}" {
		t.Error(message)
	}
}

func TestListsCountForTheLimit(t *testing.T) {
	large := vip
	large.Values = []string{strings.Repeat("1", maxBoundBytes/2), strings.Repeat("1", maxBoundBytes/2)}
	template, _ := Parse("SELECT {{x}} FROM {{list:vip}}, {{list:vip}} b")
	declared := []Parameter{{Name: "x", Type: Text}}
	if _, err := template.WithLists(Lists{"vip": large}).Bind(declared, nil, Calendar{}); err != nil {
		t.Errorf("a list counts once: %v", err)
	}
	if _, err := template.WithLists(Lists{"vip": large}).Bind(declared, Values{"x": {"1"}}, Calendar{}); code(err) != "parameter_values_too_large" {
		t.Errorf("too much: %v", err)
	}
}

func TestNamesThatNoListCanHave(t *testing.T) {
	for name, want := range map[string]bool{"id": true, `a"b`: true, "Größe (€)": true, "": false, "it's": false, `a\b`: false, "a\nb": false, "a\u0085b": false, "a\xffb": false, strings.Repeat("a", 64): false} {
		if got := ValidListColumn(name); got != want {
			t.Errorf("%q: %t", name, got)
		}
	}
	unsafe := List{Name: "vip", Columns: []ListColumn{{Name: "it's", Type: Text}}, Values: []string{"{}"}}
	template, _ := Parse("SELECT FROM {{list:vip}}")
	template = template.WithLists(Lists{"vip": unsafe})
	if _, err := template.Bind(nil, nil, Calendar{}); code(err) != "invalid_list" {
		t.Errorf("Bind: %v", err)
	}
	if got := template.Ways().All[0].SQL[0]; strings.Contains(got, "it's") {
		t.Errorf("a way has %s", got)
	}
	if _, err := ReadLists(Statement{SQL: "SELECT FROM {{list:vip}}"}, Lists{"vip": unsafe}); code(err) != "invalid_list" {
		t.Errorf("ReadLists: %v", err)
	}
}
