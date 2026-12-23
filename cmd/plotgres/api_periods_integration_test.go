//go:build integration

package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

// clock lets a test decide what time it is for the periods. Everything else goes on as always.
type clock struct{ now time.Time }

func (a *api) clockAt(at string) *clock {
	a.t.Helper()
	c := &clock{}
	c.set(a, at)
	return c
}

func (c *clock) set(a *api, at string) {
	a.t.Helper()
	now, err := time.Parse(time.RFC3339, at)
	if err != nil {
		a.t.Fatal(err)
	}
	c.now = now
	a.modules.calendars.SetClock(func() time.Time { return now })
}

func periodOf(name string, changes ...any) object { return parameter(name, "period", changes...) }

const boundsOf = "SELECT {{p.start}}::date || ' ' || {{p.end}}::date"

// Whatever the type of a column is, a period has the rows of the days as people in the time zone
// of the connection see them, also where the clocks change.
func TestPeriodsFollowTheTimeZone(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	for _, test := range []struct{ zone, at, value, want string }{
		{"UTC", "2026-12-22T23:30:00Z", "today", "2026-12-22 2026-12-23"},
		{"Europe/Rome", "2026-12-22T22:59:59Z", "today", "2026-12-22 2026-12-23"},
		{"Europe/Rome", "2026-12-22T23:00:00Z", "today", "2026-12-23 2026-12-24"},
		{"Europe/Rome", "2026-07-01T22:00:00Z", "today", "2026-07-02 2026-07-03"},
		{"America/New_York", "2027-01-01T04:59:59Z", "this-year", "2026-01-01 2027-01-01"},
		{"America/New_York", "2027-01-01T05:00:00Z", "this-year", "2027-01-01 2028-01-01"},
		{"Pacific/Kiritimati", "2026-12-31T10:00:00Z", "this-month", "2027-01-01 2027-02-01"},
		// As a time zone, this has a summer. As an abbreviation, it does not.
		{"CET", "2026-07-01T22:30:00Z", "today", "2026-07-02 2026-07-03"},
		{"EST5EDT", "2026-07-02T03:59:00Z", "today", "2026-07-01 2026-07-02"},
		// The clocks went from 00:00 to 01:00 on this day, so it has no midnight.
		{"America/Sao_Paulo", "2018-11-04T03:00:00Z", "today", "2018-11-04 2018-11-05"},
		{"America/Sao_Paulo", "2018-11-04T02:59:00Z", "today", "2018-11-03 2018-11-04"},
		// 30 December 2011 did not happen there.
		{"Pacific/Apia", "2011-12-30T10:00:00Z", "today", "2011-12-31 2012-01-01"},
	} {
		id := a.connection("time_zone", test.zone)
		a.clockAt(test.at)
		r := parse(t, a.admin.send("POST", "/api/connections/"+id+"/run", object{"sql": boundsOf, "parameters": []object{periodOf("p")}, "values": object{"p": test.value}}).want(http.StatusOK).body)
		if r.failure() != nil || texts(r.rows)[0][0] != test.want {
			t.Errorf("%s at %s in %s: %v %v, want %s", test.value, test.at, test.zone, texts(r.rows), r.last, test.want)
		}
	}

	a.execData(`SET timezone = 'Europe/Rome';
		CREATE TABLE events AS SELECT z, z::timestamp AS t, z::date AS d FROM generate_series('2026-03-01'::timestamptz, '2026-04-10', '30 minutes') z;
		GRANT SELECT ON events TO ` + a.reader)
	id := a.connection("time_zone", "Europe/Rome")
	a.clockAt("2026-03-31T22:30:00Z") // It is 1 April in Rome.
	// In March 2026, one hour is missing: 29 March has 46 half hours.
	for value, want := range map[string]int{
		"yesterday": 48, "last-7-days": 7*48 - 2, "last-month": 31*48 - 2, "2026-03-29..2026-03-29": 46, "2026-04-01..": 9*48 + 1, "..2026-03-01": 48, "last-week": 7*48 - 2, "this-week": 7 * 48,
	} {
		sql := "SELECT concat_ws(' ', count(*) FILTER (WHERE z >= {{p.start}} AND z < {{p.end}}), count(*) FILTER (WHERE t >= {{p.start}} AND t < {{p.end}}), count(*) FILTER (WHERE d >= {{p.start}} AND d < {{p.end}})) FROM events"
		r := parse(t, a.admin.send("POST", "/api/connections/"+id+"/run", object{"sql": sql, "parameters": []object{periodOf("p")}, "values": object{"p": value}}).want(http.StatusOK).body)
		if r.failure() != nil || texts(r.rows)[0][0] != fmt.Sprintf("%[1]d %[1]d %[1]d", want) {
			t.Errorf("%s has %v rows, want %d of each: %v", value, texts(r.rows), want, r.last)
		}
	}
}

func TestPeriodsInQuestionsAndCards(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection("default_access", "view", "first_weekday", "sunday")
	a.clockAt("2026-12-23T12:00:00Z")
	question := a.question(id, "SELECT 'all' [[ || {{p.start}} || ' ' || {{p.end}} ]]", "parameters", []object{periodOf("p")})
	dashboard := a.admin.send("POST", "/api/dashboards", object{"name": "Sales", "filters": []object{filter("period", "period", "default_value", "last-week")},
		"cards": []object{with(cardFor(question), "mappings", feeds("p", "period"))}}).want(http.StatusCreated).decode()
	viewer := a.person("Viewer", server.RoleViewer)
	card := runPath(dashboard, cardsOf(dashboard)[0])
	for want, filters := range map[string]object{
		"all2026-12-13 2026-12-20": {}, "all2026-12-16 2026-12-23": {"period": "last-7-days"}, "all2026-01-01 infinity": {"period": "2026-01-01.."},
	} {
		if got := viewer.rowOf(card, filters); got != want {
			t.Errorf("%v: %s, want %s", filters, got, want)
		}
	}
	// The answer says which days the words mean.
	r := viewer.runAt(card, object{"filters": object{"period": "this-month"}})
	if got := fmt.Sprint(r.source["periods"]); got != "map[p:map[end:2027-01-01 start:2026-12-01]]" {
		t.Errorf("the days are %s", got)
	}
	if r := viewer.runAt("/api/questions/"+question+"/run", object{}); rowsOf(r) != "all" || r.source["periods"] != nil {
		t.Errorf("without a value: %v %v", r.rows, r.source)
	}
	viewer.send("POST", card, object{"filters": object{"period": "last-7-dayss"}}).wantError(http.StatusUnprocessableEntity, "invalid_parameter_value")
	if saved := a.admin.send("GET", "/api/dashboards/"+dashboard["id"].(string), nil).decode(); filtersOf(saved)[0]["default_value"] != "last-week" {
		t.Errorf("the word is not what is stored: %v", filtersOf(saved))
	}

	for _, refused := range []object{
		questionOn(id, "SELECT {{p}}", "parameters", []object{periodOf("p")}),
		questionOn(id, "SELECT {{p.start}}", "parameters", []object{parameter("p", "date")}),
	} {
		a.admin.send("POST", "/api/questions", refused).wantError(http.StatusUnprocessableEntity, "invalid_parameters")
	}
	a.admin.send("POST", "/api/connections", with(a.settings, "first_weekday", "friday")).wantError(http.StatusUnprocessableEntity, "invalid_first_weekday")
	// A client that does not know the setting leaves it as it is.
	path := "/api/connections/" + id
	a.admin.send("PUT", path, with(a.settings, "default_access", "view", "row_limit", 500)).want(http.StatusOK)
	if got := a.admin.send("GET", path, nil).decode()["first_weekday"]; got != "sunday" {
		t.Errorf("the week begins on %v", got)
	}
}

// A stored result is an answer only as long as its periods mean the same days.
func TestStoredResultsOfPeriodsEndWithTheDay(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.allowLinks()
	count, next := a.counter()
	connection := a.connection("time_zone", "Europe/Rome")
	viewer := a.person("Viewer", server.RoleViewer)
	a.grant(connection, viewer, access.View)
	scheduled := func(value string) string {
		id := a.question(connection, strings.Replace(count, "n", "{{p.start}} || ' ' || n", 1), "parameters", []object{periodOf("p", "default_value", value)})
		a.admin.schedule(id, daily)
		return id
	}
	c := a.clockAt("2026-12-30T20:00:00Z")
	week, year := scheduled("last-7-days"), scheduled("this-year")
	// see returns the row, and whether it was stored.
	see := func(question string) string {
		t.Helper()
		r := viewer.see(question)
		return fmt.Sprint(rowsOf(r), " ", r.source["stored"] != nil)
	}
	expect := func(what, question, want string) {
		t.Helper()
		if got := see(question); got != want {
			t.Errorf("%s: %s, want %s", what, got, want)
		}
	}
	expect("the first answer", week, "2026-12-23 1 false")
	expect("the first answer of the year", year, "2026-01-01 1 false")
	next()
	c.set(a, "2026-12-30T22:59:59Z")
	expect("the last second of the day", week, "2026-12-23 1 true")

	board := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "cards": []object{cardFor(week)}}).want(http.StatusCreated).decode()
	link, _ := a.admin.share(board["id"].(string), object{})
	shared := func() string {
		t.Helper()
		return link.only().want(http.StatusOK).body
	}
	if body := shared(); !strings.Contains(body, `"stored_at"`) || !strings.Contains(body, "2026-12-23 1") {
		t.Errorf("a visitor gets %s", body)
	}
	if got := a.admin.send("GET", "/api/questions/"+week+"/schedule", nil).decode()["result"]; got == nil {
		t.Error("the schedule knows no result")
	}

	c.set(a, "2026-12-30T23:00:00Z") // Midnight in Rome.
	if got := a.admin.send("GET", "/api/questions/"+week+"/schedule", nil).decode()["result"]; got != nil {
		t.Errorf("the schedule has the result of another day: %v", got)
	}
	if body := shared(); strings.Contains(body, `"stored_at"`) || !strings.Contains(body, "2026-12-24 2") {
		t.Errorf("on the next day, a visitor gets %s", body)
	}
	expect("the first answer of the next day", week, "2026-12-24 2 false")
	next()
	expect("the second one", week, "2026-12-24 2 true")
	expect("the year is still the same", year, "2026-01-01 1 true")
	// The clock can go back a little, for example on another server. What fits is shown.
	c.set(a, "2026-12-30T22:59:00Z")
	expect("a result from the future", week, "2026-12-23 3 false")
	c.set(a, "2026-12-31T23:00:00Z")
	expect("the new year", year, "2027-01-01 3 false")

	// A schedule asks for the day on which it runs.
	next()
	c.set(a, "2027-01-04T06:00:00Z")
	a.runDue(a.nothingDue)
	expect("after the schedule ran", week, "2026-12-28 4 true")
	// Another first day of the week can change what a period means.
	a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "time_zone", "Europe/Rome", "first_weekday", "sunday")).want(http.StatusOK)
	expect("after a change of the connection", week, "2026-12-28 4 false")
}

func TestPeriodsInAlertsAndReports(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail))
	connection := a.connection()
	question := a.question(connection, "SELECT {{p.end}}::date - {{p.start}}::date AS n, {{p.start}}::text AS since", "parameters", []object{periodOf("p", "default_value", "last-month")})
	c := a.clockAt("2026-03-10T12:00:00Z")
	alert := a.admin.alert(question, alertWhen(object{"kind": "above", "column": "n", "upper": "30"}))
	a.check(alert)
	c.set(a, "2026-04-01T00:00:00Z")
	a.check(alert)
	if got := fmt.Sprint(a.admin.checks(alert)); got != "[normal 28 triggered 31]" {
		t.Errorf("the alert found %s", got)
	}

	board := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "filters": []object{filter("period", "period", "label", "Period", "default_value", "last-7-days")},
		"cards": []object{with(cardFor(question), "mappings", feeds("p", "period"))}}).want(http.StatusCreated).decode()
	id := a.admin.report(board["id"], weekly("filters", object{"period": "last-week"}))
	a.post()
	for i, monday := range []struct{ at, since, days string }{
		{"2026-04-06T05:00:00Z", "2026-03-30", "30 Mar 2026 to 5 Apr 2026"}, {"2026-04-13T05:00:00Z", "2026-04-06", "6 Apr 2026 to 12 Apr 2026"},
	} {
		c.set(a, monday.at)
		if run := a.deliver(id); run["problem"] != nil {
			t.Fatalf("the run is %v", run)
		}
		a.awaitSent()
		messages := mail.Messages()
		if len(messages) != i+1 {
			t.Fatalf("%d messages", len(messages))
		}
		wantTexts(t, "the report", readable(t, messages[i]), []string{"Last week (" + monday.days + ")", monday.since, "period=last-week"}, []string{"filters=", "Last 7 days"})
	}
}

// The builder has the same periods and lists in its own filters, fixed or asked for.
func TestPeriodsAndSeveralValuesInTheBuilder(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData(`CREATE TABLE visits AS SELECT day::date AS day, (ARRAY['IT','DE','FR'])[1 + extract(day FROM day)::int % 3] AS country
		FROM generate_series('2026-12-01'::timestamp, '2026-12-31', '1 day') day; GRANT SELECT ON visits TO ` + a.reader)
	id := a.connection("time_zone", "Europe/Rome", "first_weekday", "sunday")
	c := a.clockAt("2026-12-23T12:00:00Z")
	definition := func(filters ...object) object {
		return object{"source": object{"alias": "v", "schema": "public", "table": "visits"}, "filters": filters,
			"columns": []object{column("v", "day", "aggregate", "minimum"), {"aggregate": "count"}}}
	}
	fixed := object{"alias": "v", "column": "day", "operator": "in_period", "operands": []string{"last-week"}}
	question := a.admin.send("POST", "/api/questions", builtOn(id, definition(fixed))).want(http.StatusCreated).id()
	a.admin.schedule(question, daily)
	see := func() string {
		r := a.admin.see(question)
		return fmt.Sprint(rowsOf(r), " ", r.source["stored"] != nil)
	}
	for _, step := range []struct{ at, want string }{
		{"2026-12-23T12:00:00Z", "2026-12-13 7 false"}, {"2026-12-26T22:59:59Z", "2026-12-13 7 true"}, {"2026-12-26T23:00:00Z", "2026-12-20 7 false"}, {"2026-12-28T00:00:00Z", "2026-12-20 7 true"},
	} {
		c.set(a, step.at)
		if got := see(); got != step.want {
			t.Errorf("at %s: %s, want %s", step.at, got, step.want)
		}
	}
	compiled := a.admin.send("POST", "/api/connections/"+id+"/builder/compile", object{"definition": definition(fixed)}).want(http.StatusOK).decode()
	if sql := fmt.Sprint(compiled["sql"]); !strings.Contains(sql, "date_trunc('week', current_date + 1)::date - 8") {
		t.Errorf("the SQL does not follow the first day of the week: %s", sql)
	}
	if got := a.lastExecution()["sql"]; !strings.Contains(fmt.Sprint(got), "current_date") {
		t.Errorf("the history has %v", got)
	}

	c.set(a, "2026-12-23T12:00:00Z")
	asked := a.admin.send("POST", "/api/questions", builtOn(id, definition(
		object{"alias": "v", "column": "day", "operator": "in_period", "parameter": "period"}, object{"alias": "v", "column": "country", "operator": "in", "parameter": "countries"}),
		"parameters", []object{periodOf("period"), several("countries", "text", "choices", object{"from": "column", "schema": "public", "table": "visits", "value_column": "country"})})).want(http.StatusCreated).id()
	board := a.admin.send("POST", "/api/dashboards", object{"name": "Board", "filters": []object{filter("period", "period"), with(filter("country", "text"), "multiple", true)},
		"cards": []object{with(cardFor(asked), "mappings", feeds("countries", "country", "period", "period"))}}).want(http.StatusCreated).decode()
	card := runPath(board, cardsOf(board)[0])
	for want, filters := range map[string]object{
		"2026-12-01 31": {}, "2026-12-16 7": {"period": "last-7-days"}, "2026-12-16 5": {"period": "last-7-days", "country": []string{"IT", "DE"}}, "2026-12-02 10": {"country": "FR"},
	} {
		if got := a.admin.rowOf(card, filters); got != want {
			t.Errorf("%v: %s, want %s", filters, got, want)
		}
	}
	if got := a.admin.send("POST", listPath(asked, "countries"), object{}).listed("choices"); got != "DE FR IT" {
		t.Errorf("the list of a built question is %q", got)
	}
	a.admin.send("POST", "/api/questions", builtOn(id, definition(object{"alias": "v", "column": "day", "operator": "in_period", "operands": []string{"last-weeks"}}))).
		wantError(http.StatusUnprocessableEntity, "invalid_definition")
}
