//go:build integration

package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Rows after now are not the latest, by the clock of the connection.
func TestTheLatestRowIsUpToNow(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	const clocks = "SELECT now() AT TIME ZONE 'UTC' + (2 * n - 1) * interval '30 minutes' AS at, n FROM generate_series(-1, 2) n"
	latest := object{"kind": "above", "column": "n", "upper": "100", "latest_by": "at"}
	try := func(zone, sql string) object {
		question := a.question(a.connection("time_zone", zone), sql)
		return a.admin.send("POST", "/api/questions/"+question+"/alerts/test", object{"condition": latest}).want(http.StatusOK).decode()
	}
	for zone, want := range map[string]string{"UTC": "0", "Pacific/Kiritimati": "2"} {
		if got := try(zone, clocks); got["value"] != want || got["state"] != "normal" || got["series_by"] != "at" {
			t.Errorf("in %s: %v, want %s", zone, got, want)
		}
	}
	for sql, want := range map[string]string{
		clocks: "is after now",
		"SELECT at, n FROM (VALUES (date '2026-01-01', 1), ('infinity', 2)) x (at, n)": "still valid",
		clocks + " LIMIT 4":  "by a limit or an offset of its own",
		clocks + " OFFSET 1": "by a limit or an offset of its own",
	} {
		if got := try("Etc/GMT+12", sql); got["state"] != "failed" || !strings.Contains(got["problem"].(string), want) {
			t.Errorf("%s: %v", sql, got)
		}
	}
	if got := try("UTC", "SELECT 0 AS n, max(at) AS at FROM (SELECT now() AS at LIMIT 0) x"); got["state"] != "normal" || got["value"] != "0" || got["series_by"] != nil {
		t.Errorf("a count of nothing: %v", got)
	}
}

// The clock of whoever writes the rows can be ahead of the one of the data server.
func TestRowsOfAClockThatIsAheadCount(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	question := a.question(a.connection("time_zone", "America/Los_Angeles"), "SELECT now() - interval '1 hour' AS at, 5 AS n UNION ALL SELECT now() + interval '20.000001 seconds', 500 UNION ALL SELECT now() + interval '1 hour', 0 ORDER BY at DESC")
	got := a.admin.send("POST", "/api/questions/"+question+"/alerts/test", object{"condition": object{"kind": "above", "column": "n", "upper": "100", "latest_by": "at"}}).want(http.StatusOK).decode()
	if got["state"] != "triggered" || got["value"] != "500" {
		t.Errorf("the latest row is %v", got)
	}
}

// The form learns also of a list that its first row is the oldest, with the columns and with a try.
func TestTheOldestRowOfAList(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	question := a.question(a.connection(), "SELECT day::date, 'a' AS host, 5 AS n FROM generate_series(timestamp '2026-01-01', '2026-01-04', '1 day') day LIMIT 4")
	for _, condition := range []object{{"kind": "rows"}, {"kind": "above", "column": "n", "upper": "1"}, {"kind": "above", "column": "n", "upper": "1", "latest_by": "day"}} {
		got := a.admin.send("POST", "/api/questions/"+question+"/alerts/test", object{"condition": condition}).want(http.StatusOK).decode()
		if got["oldest_by"] != "day" || got["series_by"] != nil || condition["column"] != nil && condition["latest_by"] == nil && got["date"] != "2026-01-01" {
			t.Errorf("%v: %v", condition, got)
		}
	}
}

// What the text of SQL seems to mean is not enough for an alert. A question of the builder has one row for certain.
func TestAlertsAndALimitOfOneRow(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	connection := a.connection()
	latest := object{"condition": object{"kind": "above", "column": "n", "upper": "100", "latest_by": "at"}}
	written := a.question(connection, "SELECT count(*) AS n, max(made_at) AS at FROM items LIMIT 1")
	got := a.admin.send("POST", "/api/questions/"+written+"/alerts/test", latest).want(http.StatusOK).decode()
	if got["state"] != "failed" || !strings.Contains(fmt.Sprint(got["problem"]), "by a limit or an offset of its own") {
		t.Errorf("SQL: %v", got)
	}
	ran := parse(t, a.admin.send("POST", "/api/questions/"+written+"/run", object{}).want(http.StatusOK).body)
	if is := fmt.Sprint(ran.last["limited"], " ", ran.last["single_row"], " ", ran.last["unsorted"]); is != "true true <nil>" {
		t.Errorf("SQL ends with %s", is)
	}
	items := object{"alias": "i", "schema": "public", "table": "items"}
	columns := []object{{"aggregate": "count", "label": "n"}, {"aggregate": "maximum", "alias": "i", "column": "made_at", "label": "at"}}
	built := a.admin.send("POST", "/api/questions", builtOn(connection, object{"source": items, "columns": columns, "row_limit": 1})).want(http.StatusCreated).id()
	got = a.admin.send("POST", "/api/questions/"+built+"/alerts/test", latest).want(http.StatusOK).decode()
	if got["state"] != "normal" {
		t.Errorf("built: %v", got)
	}
}

// The first rows of a table can be sorted on the page, which must not pass for the order of all.
func TestAPreviewTellsItsLimit(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	a.execData("CREATE TABLE many AS SELECT generate_series(1, 101) AS n")
	a.execData("GRANT SELECT ON many TO " + a.reader)
	connection := a.connection()
	for name, want := range map[string]string{"many": "true", "items": "<nil>"} {
		got := parse(t, a.admin.send("POST", "/api/connections/"+connection+"/preview", object{"schema": "public", "table": name}).want(http.StatusOK).body)
		if is := fmt.Sprint(got.last["limited"]); is != want {
			t.Errorf("%s: %s, want %s", name, is, want)
		}
	}
}

// A result says that its question has a limit, and that the latest rows are there all the same.
func TestResultsTellTheOrderAndTheLimit(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	connection := a.connection()
	month := column("items", "made_at", "time_bucket", "month")
	built := func(sorts []object, limit int) string {
		return a.admin.send("POST", "/api/questions", builtOn(connection, object{"source": items, "columns": []object{month, {"aggregate": "count"}}, "sorts": sorts, "row_limit": limit})).want(http.StatusCreated).id()
	}
	for name, test := range map[string]struct {
		question string
		want     string
	}{
		"built, with the newest first": {built([]object{{"column": 0, "descending": true}}, 2), "true true <nil>"},
		"built, with the oldest first": {built([]object{{"column": 0}}, 2), "<nil> true <nil>"},
		"built, below its limit":       {built([]object{{"column": 1, "descending": true}, {"column": 0, "descending": true}}, 1000), "<nil> <nil> <nil>"},
		"SQL":                          {a.question(connection, "SELECT made_at, id FROM items ORDER BY made_at DESC LIMIT 2"), "true true <nil>"},
		"SQL without a limit":          {a.question(connection, "SELECT made_at, id FROM items ORDER BY id"), "<nil> <nil> <nil>"},
	} {
		schedule := func() { a.admin.schedule(test.question, daily) } // Then the second answer is a stored one.
		for _, prepare := range []func(){func() {}, schedule} {
			prepare()
			for range 2 {
				got := parse(t, a.admin.send("POST", "/api/questions/"+test.question+"/run", object{"stored": true}).want(http.StatusOK).body)
				if is := fmt.Sprint(got.columns[0]["newest_first"], " ", got.last["limited"], " ", got.last["unsorted"]); is != test.want {
					t.Errorf("%s: %s, want %s", name, is, test.want)
				}
			}
		}
	}
	// Nobody knows then which rows these are.
	got := parse(t, a.admin.send("POST", "/api/questions/"+built([]object{}, 2)+"/run", object{}).want(http.StatusOK).body)
	if is := fmt.Sprint(got.last["limited"], " ", got.last["unsorted"]); is != "true true" {
		t.Errorf("in no order: %s", is)
	}
}

// The owner says once that the first row is meant, and the alert goes on as before.
func TestAnAlertThatMeansTheFirstRow(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	question := a.question(a.connection(), "SELECT day::date, CASE WHEN day > '2026-01-01' THEN 5 END AS n FROM generate_series(timestamp '2026-01-01', '2026-01-03', '1 day') day")
	first := object{"kind": "above", "column": "n", "upper": "1"}
	id := a.admin.alert(question, alertWhen(first))
	// The first number is NULL, as that of a change is.
	a.check(id)
	if got := a.admin.alertOf(id); got["oldest_by"] != "day" || got["first_row_meant"] != false || got["state"] != "failed" {
		t.Errorf("the alert is %v", got)
	}
	for _, meant := range []bool{true, false} {
		got := a.admin.send("PUT", "/api/alerts/"+id, alertWhen(first, "first_row_meant", meant)).want(http.StatusOK).decode()
		if got["first_row_meant"] != meant || got["oldest_by"] != "day" || got["state"] != "failed" {
			t.Errorf("%t: %v", meant, got)
		}
	}
	latest := with(first, "latest_by", "day")
	if got := a.admin.send("PUT", "/api/alerts/"+id, alertWhen(latest, "first_row_meant", true)).want(http.StatusOK).decode(); got["first_row_meant"] != false {
		t.Errorf("the latest row: %v", got)
	}
}

// The date of a row goes with the value, also where only the date is left.
func TestDatesOfRowsAreForgottenToo(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	id := a.admin.alert(a.question(connection, "SELECT day::date, 1 AS n FROM generate_series(timestamp '2026-01-01', '2026-01-03', '1 day') day"),
		alertWhen(object{"kind": "above", "column": "n", "upper": "1", "latest_by": "day"}))
	a.check(id)
	if got := scan[int](t, a.metadata, "SELECT count(row_date) FROM plotgres.alert_checks"); got != 1 {
		t.Fatalf("%d dates", got)
	}
	a.exec("UPDATE plotgres.alert_checks SET value = NULL")
	a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "forbid_stored_results", true)).want(http.StatusOK)
	if got := scan[int](t, a.metadata, "SELECT count(row_date) FROM plotgres.alert_checks"); got != 0 {
		t.Errorf("%d dates are left", got)
	}
}

// Visitors read what a value is called, and not where it is in a document.
func TestVisitorsDoNotSeePathsOfJSON(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.allowLinks()
	a.execData(`CREATE TABLE bills (id int, metadata jsonb)`)
	a.execData(`INSERT INTO bills VALUES (1, '{"billing": {"amount": 5}}')`)
	a.execData("GRANT SELECT ON bills TO " + a.reader)
	bills := object{"alias": "bills", "schema": "public", "table": "bills"}
	question := a.admin.send("POST", "/api/questions", builtOn(a.connection(), object{"source": bills, "columns": []object{
		column("bills", "metadata", "json_path", []string{"billing", "amount"}, "json_type", "number", "aggregate", "sum")}})).want(http.StatusCreated).id()
	own := parse(t, a.admin.send("POST", "/api/questions/"+question+"/run", object{}).want(http.StatusOK).body)
	if own.columns[0]["title"] != "Sum of metadata › billing › amount" {
		t.Errorf("a person reads %v", own.columns)
	}
	link, _ := a.admin.share(a.dashboard(cardFor(question))["id"].(string), object{})
	dashboard, cards := link.cards()
	if got := link.run(dashboard, cards[0], object{}).want(http.StatusOK).body; !strings.Contains(got, `"title":"Sum of amount"`) || strings.Contains(got, "billing") {
		t.Errorf("a visitor reads %s", got)
	}
}

// Alerts, limits and the latest row work with periods, several values and optional parts as with everything else.
func TestTheLatestRowOfAPeriod(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection("time_zone", "UTC")
	ask := func(sql string, period string, limit any) (string, object) {
		question := a.question(connection, sql, "parameters", []object{parameter("period", "period", "default_value", period),
			several("kinds", "text", "default_values", []string{"a", "b"}), parameter("most", "integer", "default_value", limit)})
		return question, a.admin.send("POST", "/api/questions/"+question+"/alerts/test",
			object{"condition": object{"kind": "above", "column": "n", "upper": "1000000", "latest_by": "day"}}).want(http.StatusOK).decode()
	}
	const days = `SELECT day::date AS day, extract(epoch FROM day)::bigint / 86400 AS n FROM generate_series(date_trunc('day', now(), 'UTC') - interval '20 days', now() + interval '20 days', '1 day') day, unnest(ARRAY['a', 'c']) kind
		WHERE day >= {{period.start}} AND day < {{period.end}} AND kind = ANY({{kinds}}) `
	today := scan[string](t, a.metadata, "SELECT (extract(epoch FROM date_trunc('day', now(), 'UTC'))::bigint / 86400)::text")
	yesterday := scan[string](t, a.metadata, "SELECT (extract(epoch FROM date_trunc('day', now(), 'UTC'))::bigint / 86400 - 1)::text")
	if _, got := ask(days, "last-7-days-including-current", nil); got["value"] != today || !strings.HasSuffix(fmt.Sprint(got["date"]), scan[string](t, a.metadata, "SELECT (now() AT TIME ZONE 'UTC')::date::text")+" (not over yet)") {
		t.Errorf("with today: %v, want %s", got, today)
	}
	if _, got := ask(days, "last-7-days", nil); got["value"] != yesterday {
		t.Errorf("until yesterday: %v, want %s", got, yesterday)
	}
	// A limit in an optional part counts only while the part is there.
	for _, test := range []struct {
		limit any
		state string
		want  string
	}{{nil, "normal", "true <nil>"}, {"2", "failed", "<nil> true"}} {
		sql := days + "[[ ORDER BY day LIMIT {{most}} ]]"
		if test.limit == nil {
			sql = days + "ORDER BY day DESC [[ LIMIT {{most}} ]]"
		}
		question, got := ask(sql, "last-7-days", test.limit)
		if got["state"] != test.state {
			t.Errorf("a limit of %v: %v", test.limit, got)
		}
		ran := parse(t, a.admin.send("POST", "/api/questions/"+question+"/run", object{}).want(http.StatusOK).body)
		if is := fmt.Sprint(ran.columns[0]["newest_first"], " ", ran.last["limited"]); is != test.want {
			t.Errorf("a limit of %v: %s, want %s", test.limit, is, test.want)
		}
	}
}

// A parameter that is only in optional parts is for the case that it has no value, also if somebody made it required.
func TestNothingIsRequiredInOptionalParts(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	required := func(name string) object { return parameter(name, "text", "required", true) }
	question := a.question(connection, "SELECT 1 AS n WHERE true [[ AND 'x' = {{state}} ]]", "parameters", []object{required("state")})
	a.admin.send("POST", "/api/questions/"+question+"/run", object{}).want(http.StatusOK)
	got := a.admin.send("GET", "/api/questions/"+question, nil).want(http.StatusOK).decode()
	if is := got["parameters"].([]any)[0].(object)["required"]; is != false {
		t.Errorf("required: %v", is)
	}
	for _, card := range cardsOf(a.dashboard(cardFor(question))) {
		if is := card["question"].(object)["parameters"].([]any)[0].(object)["required"]; is != false {
			t.Errorf("required on a dashboard: %v", is)
		}
	}
	both := a.question(connection, "SELECT {{state}} AS n WHERE true [[ AND 'x' = {{state}} ]]", "parameters", []object{required("state")})
	a.admin.send("POST", "/api/questions/"+both+"/run", object{}).want(http.StatusUnprocessableEntity)
}
