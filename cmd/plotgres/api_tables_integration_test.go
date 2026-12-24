//go:build integration

package main

import (
	"archive/zip"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

// columnsOf returns the settings of the table of a question.
func columnsOf(question object) []object {
	var columns []object
	for _, column := range question["visualization"].(object)["columns"].([]any) {
		columns = append(columns, column.(object))
	}
	return columns
}

func table(columns ...object) object { return object{"type": "table", "columns": columns} }

// linkTo leads to a dashboard, with a value of the row for each filter.
func linkTo(dashboard any, filters ...any) object {
	set := []object{}
	for i := 0; i < len(filters); i += 2 {
		set = append(set, object{"filter_id": filters[i], "column": filters[i+1]})
	}
	return object{"kind": "dashboard", "dashboard_id": dashboard, "filters": set}
}

func filterOf(dashboard object, position int) string {
	return dashboard["filters"].([]any)[position].(object)["id"].(string)
}

func TestTablesKeepTheirSettings(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	city := filterOf(s.dashboard, 0)
	settings := []object{
		{"column": "total", "label": "Turnover", "width": 200, "number_style": "auto", "decimals": 2, "number_prefix": "€",
			"colors": []object{{"operator": "less", "value": "10", "color": "red"}, {"operator": "is_empty", "color": "gray"}}},
		{"column": "city", "link": linkTo(s.dashboardID, city, "city")},
		{"column": "id", "hidden": true, "link": object{"kind": "url", "url": "https://example.org/{{id}}"}},
	}
	sql := "SELECT 7 AS id, 'Oslo' AS city, 12.5 AS total"
	id := s.api.question(s.orders, sql, "visualization", table(settings...))
	got := s.admin.send("GET", "/api/questions/"+id, nil).want(http.StatusOK).decode()
	columns := columnsOf(got)
	link := columns[1]["link"].(object)
	if len(columns) != 3 || columns[0]["label"] != "Turnover" || columns[0]["width"] != 200.0 || columns[0]["decimals"] != 2.0 || columns[0]["date_style"] != "auto" ||
		fmt.Sprint(columns[0]["colors"]) != "[map[color:red operator:less value:10] map[color:gray operator:is_empty value:]]" || columns[2]["hidden"] != true ||
		link["dashboard_name"] != "Sales" || fmt.Sprint(link["filters"]) != fmt.Sprintf("[map[column:city filter_id:%s name:city type:text]]", city) {
		t.Fatalf("the settings are %v", columns)
	}
	// What is saved can be sent back as it is, also with a chart.
	save := func(changes ...any) answer {
		now := s.admin.send("GET", "/api/questions/"+id, nil).decode()
		return s.admin.send("PUT", "/api/questions/"+id, questionOn(s.orders, sql, append([]any{"version", now["version"], "visualization", now["visualization"]}, changes...)...))
	}
	if again := save().want(http.StatusOK).decode(); fmt.Sprint(again["visualization"]) != fmt.Sprint(got["visualization"]) {
		t.Errorf("after saving again: %v", again["visualization"])
	}
	chart := object{"type": "kpi", "series": []object{{"column": "total"}}, "columns": got["visualization"].(object)["columns"]}
	if again := save("visualization", chart).want(http.StatusOK).decode(); fmt.Sprint(columnsOf(again)) != fmt.Sprint(columns) {
		t.Errorf("beside a chart: %v", columnsOf(again))
	}

	refused := func(link object) {
		t.Helper()
		save("visualization", table(object{"column": "city", "link": link})).wantError(http.StatusUnprocessableEntity, "invalid_visualization")
	}
	refused(object{"kind": "url", "url": "javascript:alert({{city}})"})
	refused(linkTo("00000000-0000-4000-8000-00000000000f"))
	refused(linkTo("zebra"))
	refused(linkTo(s.dashboardID, "00000000-0000-4000-8000-00000000000f", "city"))
	period := s.admin.send("POST", "/api/dashboards", object{"name": "Periods", "cards": []object{}, "filters": []object{{"name": "days", "label": "", "type": "period"}}}).want(http.StatusCreated).decode()
	refused(linkTo(period["id"], filterOf(period, 0), "city"))
	refused(linkTo(s.dashboardID, filterOf(period, 0), "city"))

	// A filter keeps its link when it gets another name, and a dashboard without the filter would show too much.
	dashboard := func(filters ...object) {
		now := s.admin.send("GET", "/api/dashboards/"+s.dashboardID, nil).decode()
		s.admin.send("PUT", "/api/dashboards/"+s.dashboardID, object{"name": "Sales", "version": now["version"], "filters": append([]object{}, filters...), "known_filters": []string{city},
			"cards": []object{{"kind": "text", "body": "x", "x": 0, "y": 0, "width": 6, "height": 4}}}).want(http.StatusOK)
	}
	linkFor := func(p *person) any {
		t.Helper()
		return columnsOf(p.send("GET", "/api/questions/"+id, nil).want(http.StatusOK).decode())[1]["link"]
	}
	dashboard(object{"id": city, "name": "town", "label": "", "type": "text"})
	if got := linkFor(s.editor).(object)["filters"].([]any)[0].(object); got["name"] != "town" {
		t.Errorf("after the filter was renamed: %v", got)
	}
	s.admin.send("POST", "/api/library/archive", object{"items": []object{ref("dashboard", s.dashboardID)}}).want(http.StatusNoContent)
	if got := linkFor(s.admin).(object); got["dashboard_name"] != nil || got["dashboard_id"] != s.dashboardID || strings.Contains(fmt.Sprint(got), "town") || linkFor(s.editor) != nil {
		t.Errorf("to a dashboard in the archive: %v and %v", got, linkFor(s.editor))
	}
	save().want(http.StatusOK) // It can come back.
	s.admin.send("POST", "/api/library/restore", object{"items": []object{ref("dashboard", s.dashboardID)}}).want(http.StatusNoContent)
	if got := linkFor(s.editor); got == nil || got.(object)["dashboard_name"] != "Sales" {
		t.Errorf("after it came back: %v", got)
	}
	dashboard()
	if got := linkFor(s.admin).(object)["filters"].([]any)[0].(object); got["filter_id"] != nil || linkFor(s.editor) != nil {
		t.Errorf("without the filter: %v and %v", got, linkFor(s.editor))
	}
	save().want(http.StatusOK)
	s.admin.send("POST", "/api/library/archive", object{"items": []object{ref("dashboard", s.dashboardID)}}).want(http.StatusNoContent)
	s.admin.send("POST", "/api/library/delete", object{"items": []object{ref("dashboard", s.dashboardID)}}).want(http.StatusNoContent)
	if got := linkFor(s.admin).(object); got["dashboard_id"] != nil || got["kind"] != "dashboard" {
		t.Errorf("after the dashboard was deleted: %v", got)
	}
	save().want(http.StatusOK)
}

// Every way to save a question says what is wrong with the filter of a link.
func TestLinksNeedFiltersOfTheirDashboard(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	connection := a.connection()
	owner := a.sql(connection, "Owner")
	token := owner.issue("Assistant", allScopes...)
	dashboard := func(name string) object {
		return a.admin.send("POST", "/api/dashboards", object{"name": name, "cards": []object{}, "filters": []object{{"name": "city", "label": "", "type": "text"}}}).want(http.StatusCreated).decode()
	}
	own, other := dashboard("Own"), dashboard("Other")
	const notThere, noDashboard = "is not on its dashboard", "must name the dashboard"
	for name, test := range map[string]struct {
		link  object
		words string
	}{
		"no identifier":                   {linkTo(own["id"], "zebra", "n"), notThere},
		"a filter that is missing":        {linkTo(own["id"], missingID, "n"), notThere},
		"a filter of another dashboard":   {linkTo(own["id"], filterOf(other, 0), "n"), notThere},
		"no identifier and no dashboard":  {linkTo(nil, "zebra", "n"), noDashboard},
		"a missing filter, no dashboard":  {linkTo(nil, missingID, "n"), noDashboard},
		"an existing one, no dashboard":   {linkTo(nil, filterOf(own, 0), "n"), noDashboard},
		"a dashboard without an identity": {linkTo("zebra", filterOf(own, 0), "n"), "does not exist"},
	} {
		shown := table(object{"column": "n", "link": test.link})
		draft := object{"connection_id": connection, "name": "New", "sql": "SELECT 1 AS n", "folder_id": library.Personal, "visualization": shown}
		for from, got := range map[string]answer{
			"the app":        owner.send("POST", "/api/questions", questionOn(connection, "SELECT 1 AS n", "folder_id", "personal", "visualization", shown)),
			"the public API": token.send("POST", "/api/v1/questions", draft),
		} {
			if got.status != http.StatusUnprocessableEntity || !strings.Contains(got.body, "invalid_visualization") || !strings.Contains(got.body, test.words) {
				t.Errorf("%s, from %s: %d %s", name, from, got.status, got.body)
			}
		}
		token.refused("create_question", draft, test.words)
	}
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.questions"); n != 0 {
		t.Errorf("%d questions were saved", n)
	}
}

// A link never says that a dashboard exists which its readers cannot open.
func TestAttackLinksDoNotRevealPrivateDashboards(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	author, other := a.person("Ada", server.RoleEditor), a.person("Bob", server.RoleEditor)
	for _, p := range []*person{author, other} {
		a.grant(connection, p, access.SQL)
	}
	private := author.send("POST", "/api/dashboards", object{"name": "Zebra plans", "folder_id": "personal", "cards": []object{}}).want(http.StatusCreated).id()
	settings := table(object{"column": "n", "link": linkTo(private)})
	create := func(p *person, folder string) answer {
		return p.send("POST", "/api/questions", questionOn(connection, "SELECT 1 AS n", "folder_id", folder, "visualization", settings))
	}
	hidden := create(other, "personal").want(http.StatusUnprocessableEntity).decode()["error"].(object)["message"]
	missing := other.send("POST", "/api/questions", questionOn(connection, "SELECT 1 AS n", "visualization", table(object{"column": "n", "link": linkTo("00000000-0000-4000-8000-00000000000f")}))).
		want(http.StatusUnprocessableEntity).decode()["error"].(object)["message"]
	if hidden != missing {
		t.Errorf("a private dashboard is %q, and a missing one %q", hidden, missing)
	}
	create(author, "").wantError(http.StatusUnprocessableEntity, "invalid_visualization") // Others could open the question.
	question := create(author, "personal").want(http.StatusCreated)
	if got := columnsOf(question.decode())[0]["link"].(object); got["dashboard_name"] != "Zebra plans" {
		t.Errorf("for both are private: %v", got)
	}
	author.send("POST", "/api/library/move", object{"items": []object{ref("question", question.id())}, "folder_id": "00000000-0000-4000-8000-000000000001"}).want(http.StatusNoContent)
	if got := other.send("GET", "/api/questions/"+question.id(), nil).want(http.StatusOK).body; strings.Contains(got, "Zebra") {
		t.Errorf("others learn the name: %s", got)
	}
}

func TestVisitorsSeeTheTableAndNothingHidden(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.allowLinks()
	id := s.api.question(s.orders, "SELECT 7 AS id, 'zebra salary' AS salary, 'Oslo' AS city, 12.5 AS total, 'zebra ghost' AS ghost", "visualization", table(
		object{"column": "total", "label": "Turnover", "colors": []object{{"operator": "less", "value": "20", "color": "red"}}},
		object{"column": "city", "link": object{"kind": "url", "url": "https://example.org/{{id}}"}},
		object{"column": "id", "hidden": true, "label": "zebra label"},
		object{"column": "salary", "hidden": true, "link": linkTo(s.dashboardID, filterOf(s.dashboard, 0), "salary")},
		object{"column": "ghost", "hidden": true, "link": object{"kind": "url", "url": "https://zebra.example/{{ghost}}"}},
	))
	link, _ := s.admin.share(s.api.dashboard(cardFor(id))["id"].(string), object{})
	opened := link.open().want(http.StatusOK)
	ran := link.only().want(http.StatusOK)
	if all := opened.body + ran.body; strings.Contains(all, "zebra") || strings.Contains(all, s.dashboardID) {
		t.Errorf("visitors get %s", all)
	}
	want := `{"columns":[{"name":"total","type":"numeric"},{"name":"city","type":"text"},{"name":"id","type":"integer"}]}` + "\n" + `["12.5","Oslo","7"]` + "\n"
	if !strings.Contains(ran.body, want) {
		t.Errorf("the rows are %s", ran.body)
	}
	// The same from memory, and what a table without a column sends.
	if again := link.only().want(http.StatusOK); !strings.Contains(again.body, want) {
		t.Errorf("the second time: %s", again.body)
	}
	inside := s.api.question(s.orders, "SELECT 'Oslo' AS city, 'zebra' AS secret", "visualization", table(
		object{"column": "city", "link": linkTo(s.dashboardID, filterOf(s.dashboard, 0), "secret")}, object{"column": "secret", "hidden": true}))
	link, _ = s.admin.share(s.api.dashboard(cardFor(inside))["id"].(string), object{})
	if all := link.open().want(http.StatusOK).body + link.only().want(http.StatusOK).body; strings.Contains(all, "zebra") || strings.Contains(all, s.dashboardID) || !strings.Contains(all, `"link":null`) {
		t.Errorf("visitors learn of a dashboard: %s", all)
	}
}

// readWorkbook returns the parts of a file of Excel.
func readWorkbook(t *testing.T, got answer) map[string]string {
	t.Helper()
	got.want(http.StatusOK)
	archive, err := zip.NewReader(strings.NewReader(got.body), int64(len(got.body)))
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string]string{}
	for _, file := range archive.File {
		r, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		parts[file.Name] = string(content)
	}
	return parts
}

func TestExcelFilesHaveNumbersDatesAndTheTable(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection("time_zone", "Europe/Rome")
	viewer := a.person("Vera", server.RoleViewer)
	a.grant(connection, viewer, access.View)
	sql := "SELECT 12.50::numeric AS total, '=1+1' AS note, DATE '2026-01-31' AS day, 'secret' AS hidden, 9007199254740993 AS big, true AS paid, NULL AS nothing, TIMESTAMPTZ '2026-01-31 11:00Z' AS at"
	id := a.question(connection, sql, "name", "Umsätze 1/2", "visualization", table(object{"column": "day", "label": "Day & date"}, object{"column": "total", "decimals": 2, "number_prefix": "€"},
		object{"column": "note"}, object{"column": "hidden", "hidden": true}))
	exported := viewer.send("POST", "/api/questions/"+id+"/export", object{"format": "xlsx"})
	if got := exported.header.Get("Content-Disposition"); !strings.Contains(got, "Ums%C3%A4tze%201-2.xlsx") || exported.header.Get("Content-Type") != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
		t.Errorf("the headers are %v", exported.header)
	}
	parts := readWorkbook(t, exported)
	sheet := parts["xl/worksheets/sheet1.xml"]
	for _, want := range []string{">Day &amp; date<", `<c r="A2" s="3"><v>46053</v></c>`, `<c r="B2" s="4"><v>12.50</v></c>`, `<c r="C2" s="2" t="inlineStr"><is><t xml:space="preserve">=1+1</t>`,
		`t="inlineStr"><is><t xml:space="preserve">9007199254740993<`, `t="b"><v>1</v>`, `<v>46053.5</v>`} {
		if !strings.Contains(sheet, want) {
			t.Errorf("the sheet has no %s: %s", want, sheet)
		}
	}
	if strings.Contains(sheet, "secret") || strings.Contains(sheet, "<f>") || !strings.Contains(parts["xl/styles.xml"], `\€#,##0.00`) || !strings.Contains(parts["xl/worksheets/sheet2.xml"], "Europe/Rome") {
		t.Errorf("the file has %v", parts)
	}
	if got := viewer.send("POST", "/api/questions/"+id+"/export", object{}).want(http.StatusOK).body; !strings.HasPrefix(got, "total,note,day,hidden,") {
		t.Errorf("a CSV file has every column with its name: %s", got)
	}

	// What is not saved has the settings of the screen.
	path := "/api/connections/" + connection + "/export"
	parts = readWorkbook(t, a.admin.send("POST", path, object{"sql": "SELECT 1 AS a, 2 AS b", "format": "xlsx", "columns": []object{{"column": "b", "label": "Second"}, {"column": "a"}}}))
	if headings := regexp.MustCompile(`preserve">(\w+)<`).FindAllString(parts["xl/worksheets/sheet1.xml"], -1); fmt.Sprint(headings) != `[preserve">Second< preserve">a<]` {
		t.Errorf("the headings are %v", headings)
	}
	a.admin.send("POST", path, object{"sql": "SELECT 1", "format": "pdf"}).wantError(http.StatusUnprocessableEntity, "invalid_format")
	a.admin.send("POST", path, object{"sql": "SELECT 1", "format": "xlsx", "columns": []object{{"column": "a", "width": 1}}}).wantError(http.StatusUnprocessableEntity, "invalid_visualization")
	a.admin.send("POST", path, object{"sql": "SELECT 1/0", "format": "xlsx"}).want(http.StatusUnprocessableEntity)
	if parts := readWorkbook(t, a.admin.send("POST", path, object{"sql": "DO $$ BEGIN END $$", "format": "xlsx"})); parts["xl/workbook.xml"] == "" {
		t.Error("a statement without columns gives no file")
	}
	// One that stops at the limit, which is 1,000 rows here, says so.
	if parts := readWorkbook(t, a.admin.send("POST", path, object{"sql": "SELECT generate_series(1, 1001)", "format": "xlsx"})); !strings.Contains(parts["xl/worksheets/sheet1.xml"], "INCOMPLETE: the export stopped after 1000 rows") {
		t.Error("the file does not say that rows are missing")
	}
	// A failure after the first rows leaves no file that looks whole.
	failed := a.admin.start(t.Context(), "POST", path, object{"sql": "SELECT 1/(900-n), repeat('x', 900) FROM generate_series(1, 5000) n", "format": "xlsx"})
	if content, err := io.ReadAll(failed.Body); err == nil {
		if _, err := zip.NewReader(strings.NewReader(string(content)), int64(len(content))); err == nil {
			t.Error("a file that was cut off can be opened")
		}
	}
	if !slices.Contains([]int{http.StatusOK, http.StatusUnprocessableEntity}, failed.StatusCode) {
		t.Errorf("status = %d", failed.StatusCode)
	}
}

func TestReportsShowTheTable(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withMail((&testsmtp.Server{}).Start(t)))
	connection := a.connection()
	target := a.admin.send("POST", "/api/dashboards", object{"name": "Orders of a city", "cards": []object{}, "filters": []object{{"name": "city", "label": "", "type": "text"}}}).want(http.StatusCreated).decode()
	id := a.question(connection, "SELECT 'salary' AS secret, city, total, 'javascript:alert(1)' AS site FROM (VALUES ('Oslo & Bergen', 5.5), ('Rome', 1500)) v (city, total)", "visualization", table(
		object{"column": "total", "label": "Turnover", "decimals": 2, "number_prefix": "€", "colors": []object{{"operator": "less", "value": "10", "color": "red"}}},
		object{"column": "city", "link": linkTo(target["id"], filterOf(target, 0), "city")},
		object{"column": "site", "link": object{"kind": "url", "url": ""}},
		object{"column": "secret", "hidden": true}))
	dashboard := a.dashboard(cardFor(id))["id"].(string)
	got := a.admin.send("POST", "/api/dashboards/"+dashboard+"/reports/preview", weekly("include_files", true)).want(http.StatusOK).decode()
	html := got["html"].(string)
	for _, want := range []string{">Turnover<", ">€5.50<", ">€1,500.00<", `class="red"`, "/dashboards/" + target["id"].(string) + `?city=Oslo%20%26%20Bergen">Oslo &amp; Bergen</a>`} {
		if !strings.Contains(html, want) {
			t.Errorf("the report has no %s: %s", want, html)
		}
	}
	if strings.Contains(html, "salary") || strings.Contains(html, `href="javascript`) || strings.Index(html, ">Turnover<") > strings.Index(html, ">city<") {
		t.Errorf("the report is %s", html)
	}
}
