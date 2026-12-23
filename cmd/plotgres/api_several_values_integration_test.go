//go:build integration

package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

func several(name, kind string, changes ...any) object {
	return with(parameter(name, kind, "multiple", true), changes...)
}

func TestSeveralValuesAreOneArray(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	a.execData(`CREATE TYPE size AS ENUM ('S', 'M', 'L');
		CREATE TABLE things (t text, v varchar(20), i int, n numeric, d date, z timestamptz, u uuid, e size);
		INSERT INTO things SELECT 't' || g, 'v' || g, g, g + 0.5, date '2026-01-01' + g, timestamptz '2026-01-01 12:00Z' + g * interval '1 day',
			('00000000-0000-0000-0000-00000000000' || g)::uuid, (enum_range(NULL::size))[g] FROM generate_series(1, 3) g;
		GRANT SELECT ON things TO ` + a.reader)
	run := func(sql, kind string, values any) answer {
		return a.admin.send("POST", "/api/connections/"+id+"/run", object{"sql": sql, "parameters": []object{several("p", kind)}, "values": object{"p": values}})
	}
	for _, test := range []struct {
		column, kind string
		values       []string
	}{
		{"t", "text", []string{"t1", "t3", "none"}}, {"v", "text", []string{"v1", "v3"}}, {"i", "integer", []string{"1", "3", "3"}}, {"n", "number", []string{"1.5", "3.50"}},
		{"d", "date", []string{"2026-01-02", "2026-01-04"}}, {"z", "timestamp", []string{"2026-01-02 12:00", "2026-01-04T12:00Z"}},
		{"u", "uuid", []string{"00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000003"}}, {"e", "text", []string{"S", "L"}},
	} {
		sql := fmt.Sprintf("SELECT string_agg(i::text, ',' ORDER BY i) FILTER (WHERE %[1]s = ANY({{p}})) || ' not ' || string_agg(i::text, ',') FILTER (WHERE %[1]s <> ALL({{p}})) FROM things", test.column)
		if r := parse(t, run(sql, test.kind, test.values).want(http.StatusOK).body); r.failure() != nil || texts(r.rows)[0][0] != "1,3 not 2" {
			t.Errorf("%s: %v %v", test.column, texts(r.rows), r.last)
		}
	}
	// Whatever a value looks like, it is one element.
	for _, value := range []string{"NULL", "null", "", "a,b", "{a,b}", "{", "}", `"`, `\`, `\"`, `","x`, "'; DROP TABLE things; --", "é\n\t", "$1", "{{p}}", " space "} {
		sql := "SELECT cardinality({{p}}::text[]) || {{p}}[2]"
		sql = strings.Replace(sql, "{{p}}[2]", "({{p}}::text[])[2]", 1)
		if r := parse(t, run(sql, "text", []string{"first", value}).want(http.StatusOK).body); r.failure() != nil || texts(r.rows)[0][0] != "2"+value {
			t.Errorf("%q: %q %v", value, texts(r.rows), r.last)
		}
	}
	const count = "SELECT count(*) FROM things WHERE true [[ AND i = ANY({{p}}) ]]"
	for want, values := range map[string]any{"3": []string{}, "3 ": nil, "1": "2", "2": []string{"2", "1"}} {
		if r := parse(t, run(count, "integer", values).want(http.StatusOK).body); r.failure() != nil || texts(r.rows)[0][0] != strings.TrimSpace(want) {
			t.Errorf("%v: %v %v", values, texts(r.rows), r.last)
		}
	}
	many := make([]string, 1001)
	for i := range many {
		many[i] = fmt.Sprint(i)
	}
	if r := parse(t, run(count, "integer", many[:1000]).want(http.StatusOK).body); r.failure() != nil {
		t.Errorf("a thousand values: %v", r.last)
	}
	run(count, "integer", many).wantError(http.StatusUnprocessableEntity, "invalid_parameter_value")
	run(count, "integer", []string{"1", "1 OR true"}).wantError(http.StatusUnprocessableEntity, "invalid_parameter_value")
	run(count, "integer", []any{"1", nil}).wantError(http.StatusBadRequest, "invalid_json")
	run("SELECT 1 FROM things WHERE i IN ({{p}})", "integer", "1").wantError(http.StatusUnprocessableEntity, "invalid_parameters")
	run(count, "period", nil).wantError(http.StatusUnprocessableEntity, "invalid_parameters")
	a.admin.send("POST", "/api/connections/"+id+"/run", object{"sql": "SELECT {{p}}::text", "parameters": []object{parameter("p", "text")}, "values": object{"p": []string{"a", "b"}}}).
		wantError(http.StatusUnprocessableEntity, "invalid_parameter_value")
}

func TestSeveralValuesInCardsLinksAndReports(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	a.allowLinks()
	id := a.connection("default_access", "view")
	question := a.question(id, "SELECT string_agg(c, '+') AS chosen FROM unnest(ARRAY['DE','FR','IT']) c WHERE true [[ AND c = ANY({{countries}}) ]]",
		"parameters", []object{several("countries", "text", "default_values", []string{"FR", "IT"})})
	path := "/api/questions/" + question
	saved := a.admin.send("GET", path, nil).want(http.StatusOK).decode()
	if got := fmt.Sprint(saved["parameters"]); got != "[map[default_value:<nil> default_values:[FR IT] label: multiple:true name:countries required:false type:text]]" {
		t.Errorf("the declaration is %s", got)
	}
	card := with(cardFor(question), "mappings", feeds("countries", "country"))
	board := func(f object) answer {
		return a.admin.send("POST", "/api/dashboards", object{"name": "Board", "filters": []object{f}, "cards": []object{card}})
	}
	dashboard := board(with(filter("country", "text"), "multiple", true)).want(http.StatusCreated).decode()
	viewer := a.person("Viewer", server.RoleViewer)
	run := runPath(dashboard, cardsOf(dashboard)[0])
	for want, filters := range map[string]object{"FR+IT": {}, "FR+IT ": {"country": []string{}}, "DE": {"country": "DE"}, "DE+IT": {"country": []string{"IT", "", "DE"}}, "FR+IT  ": {"country": []string{""}}} {
		if got := viewer.rowOf(run, filters); got != strings.TrimSpace(want) {
			t.Errorf("%v: %s, want %s", filters, got, want)
		}
	}
	// A filter with one value can give it to a parameter with several, but not the other way round.
	single := board(filter("country", "text")).want(http.StatusCreated).decode()
	if got := viewer.rowOf(runPath(single, cardsOf(single)[0]), object{"country": "IT"}); got != "IT" {
		t.Errorf("one value gives %s", got)
	}
	viewer.send("POST", runPath(single, cardsOf(single)[0]), object{"filters": object{"country": []string{"IT", "DE"}}}).wantError(http.StatusUnprocessableEntity, "invalid_parameter_value")
	one := a.question(id, "SELECT {{country}}::text", "parameters", []object{parameter("country", "text")})
	a.admin.send("POST", "/api/dashboards", object{"name": "Board", "filters": []object{with(filter("country", "text"), "multiple", true)},
		"cards": []object{with(cardFor(one), "mappings", feeds("country", "country"))}}).wantError(http.StatusUnprocessableEntity, "invalid_filter")

	link, _ := a.admin.share(dashboard["id"].(string), object{})
	shown, cards := link.cards()
	if body := link.run(shown, cards[0], object{"country": []string{"DE", "FR"}}).want(http.StatusOK).body; !strings.Contains(body, "DE+FR") {
		t.Errorf("a visitor gets %s", body)
	}

	// The stored result is for the default values, in this order.
	a.admin.schedule(question, daily)
	viewer.see(question)
	for want, values := range map[string]any{"true": []string{"FR", "IT"}, "false": []string{"FR"}} {
		if r := viewer.runAt(path+"/run", object{"stored": true, "values": object{"countries": values}}); fmt.Sprint(r.source["stored"] != nil) != want {
			t.Errorf("%v: stored = %v", values, r.source["stored"])
		}
	}

	report := a.admin.report(dashboard["id"], weekly("filters", object{"country": []string{"DE", "IT"}}))
	if got := fmt.Sprint(a.admin.send("GET", "/api/reports/"+report, nil).want(http.StatusOK).decode()["filters"]); got != "map[country:[DE IT]]" {
		t.Errorf("the report has %s", got)
	}
	if run := a.deliver(report); run["problem"] != nil {
		t.Fatalf("the run is %v", run)
	}
	a.post()
	a.awaitSent()
	wantTexts(t, "the report", readable(t, mail.Messages()[0]), []string{"DE, IT", "DE+IT", "country=DE&country=IT"}, nil)
	a.admin.send("PUT", "/api/reports/"+report, weekly("filters", object{"country": "FR"})).want(http.StatusOK)
	if got := fmt.Sprint(a.admin.send("GET", "/api/reports/"+report, nil).decode()["filters"]); got != "map[country:FR]" {
		t.Errorf("after a change, the report has %s", got)
	}
}
