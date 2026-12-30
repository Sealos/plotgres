//go:build integration

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

// quiet says how a route keeps quiet about what is private to others. It has one of the first three.
type quiet struct {
	// not is why the route cannot tell anything.
	not string
	// hidden are requests that name something of someone else. It must look like something that does not exist.
	hidden []naming
	// lists are addresses that name nothing. Their answers are the same whether private things exist or not. What does
	// not begin with a slash is a tool of the MCP server with its arguments.
	lists []string
	// own are addresses of what a colleague made about something, before that became private.
	own []string
}

// naming is a request with ID in the place of an identifier.
type naming struct {
	// kind is that of the identifier, in the secrets.
	kind, path string
	body       any
}

func one(kind, path string, body any) []naming { return []naming{{kind, path, body}} }

// both are requests about a question and a dashboard, as one of several items.
func both(path string, body object) []naming {
	return []naming{
		{"question", path, with(body, "items", []object{ref("question", "ID")})},
		{"dashboard", path, with(body, "items", []object{ref("dashboard", "ID")})},
	}
}

const (
	oneself        = "It is about the account of whoever asks, and names no question or dashboard."
	onlyConnection = "It is about a connection and what its database has. Whoever has the access to it sees the same, whatever is saved."
	onlyRecorded   = onlyConnection + " That a question_id of something hidden changes nothing is in TestRunsDoNotTellOfHiddenQuestions."
	onlySources    = "A question that is read looks the same whether it is hidden or missing: see TestHiddenSources."
	onlyFolders    = "Everybody sees all folders of the team. What is private is in none of them."
)

// quietRoutes has every route that people use who are no administrators.
var quietRoutes = map[string]quiet{
	"GET /api/account":                        {not: oneself},
	"PATCH /api/account":                      {not: oneself},
	"DELETE /api/look":                        {not: "It is only about the session of whoever asks."},
	"PUT /api/account/password":               {not: oneself},
	"GET /api/account/sessions":               {not: oneself},
	"DELETE /api/account/sessions":            {not: oneself},
	"DELETE /api/account/sessions/{id}":       {not: oneself},
	"POST /api/account/second-factor":         {not: oneself},
	"PUT /api/account/second-factor":          {not: oneself},
	"DELETE /api/account/second-factor":       {not: oneself},
	"GET /api/account/identities":             {not: oneself},
	"DELETE /api/account/identities/{id}":     {not: oneself},
	"POST /api/account/identities/{provider}": {not: oneself},
	"POST /api/account/identities/saml":       {not: oneself},
	"GET /api/map":                            {not: "It has only what an administrator configured for everybody."},

	"POST /api/connections/{id}/run":               {not: onlyRecorded},
	"POST /api/connections/{id}/export":            {not: onlyRecorded},
	"POST /api/connections/{id}/preview":           {not: onlyConnection},
	"GET /api/connections/{id}/schema":             {not: onlyConnection},
	"GET /api/connections/{id}/materialized-view":  {not: onlyConnection},
	"POST /api/connections/{id}/schema/refresh":    {not: onlyConnection},
	"GET /api/connections/{id}/public-tables":      {lists: []string{"/api/connections/{connection}/public-tables"}},
	"POST /api/connections/{id}/builder/compile":   {not: onlySources},
	"POST /api/connections/{id}/builder/steps":     {not: onlySources},
	"POST /api/connections/{id}/builder/choices":   {not: onlySources},
	"POST /api/connections/{id}/builder/run":       {not: onlyRecorded + " " + onlySources},
	"POST /api/connections/{id}/builder/export":    {not: onlyRecorded + " " + onlySources},
	"POST /api/connections/{id}/builder/json-keys": {not: onlyConnection},
	"POST /api/connections/{id}/column-values":     {not: onlyConnection},
	"POST /api/connections/{id}/sql-help":          {not: onlyConnection},
	"POST /api/connections/{id}/sql-help/preview":  {not: onlyConnection},
	"GET /api/lists":             {lists: []string{"/api/lists"}},
	"POST /api/lists":            {not: "Whether a colleague has a private list with the name changes nothing: see TestPrivateLists."},
	"POST /api/lists/read":       {not: "It says what a text means, and stores nothing."},
	"GET /api/lists/{id}":        {hidden: one("list", "/api/lists/ID", nil)},
	"PUT /api/lists/{id}":        {hidden: one("list", "/api/lists/ID", object{"version": 1, "text": "1"})},
	"DELETE /api/lists/{id}":     {hidden: one("list", "/api/lists/ID", nil)},
	"POST /api/lists/{id}/share": {hidden: one("list", "/api/lists/ID/share", nil)},
	"GET /api/lists/{id}/usage":  {hidden: one("list", "/api/lists/ID/usage", nil)},
	"GET /api/connections":       {lists: []string{"/api/connections"}},
	"GET /api/connections/{id}":  {lists: []string{"/api/connections/{connection}"}},

	"POST /api/folders":           {not: onlyFolders},
	"PATCH /api/folders/{id}":     {not: onlyFolders},
	"DELETE /api/folders/{id}":    {not: onlyFolders},
	"GET /api/folders/{id}/usage": {lists: []string{"/api/folders/" + library.Top + "/usage"}},
	"GET /api/folders":            {lists: []string{"/api/folders"}},

	"POST /api/files/export":                {not: "TestFilesTellNothingOfPrivateThings looks for each kind in it."},
	"POST /api/files/apply":                 {not: "Its answer has a fingerprint of the files. TestFilesTellNothingOfPrivateThings compares the rest."},
	"GET /api/files/managed/{kind}/{id}":    {hidden: append(one("question", "/api/files/managed/question/ID", nil), one("dashboard", "/api/files/managed/dashboard/ID", nil)...)},
	"GET /api/events":                       {lists: []string{"/api/events", "/api/events?folder=" + library.Top, "/api/events?folder=personal"}, own: []string{"/api/events"}},
	"POST /api/events":                      {not: "It answers with what was sent."},
	"PUT /api/events/{id}":                  {hidden: one("event", "/api/events/ID", object{"name": "New", "day": "2026-03-12"})},
	"DELETE /api/events/{id}":               {hidden: one("event", "/api/events/ID", nil)},
	"GET /api/event-addresses":              {not: "It has one's own, see TestSecretsOfAddressesStaySecret."},
	"POST /api/event-addresses":             {not: "It answers with what was sent."},
	"POST /api/event-addresses/{id}/secret": {not: "Those of others are not there, see TestSecretsOfAddressesStaySecret."},
	"DELETE /api/event-addresses/{id}":      {not: "Those of others are not there, see TestSecretsOfAddressesStaySecret."},
	"POST /api/event-questions": {hidden: []naming{
		{"question", "/api/event-questions", object{"question_id": "ID", "time_column": "a", "name_column": "b"}},
		{"question", "/api/event-questions", object{"question_id": "ID", "time_column": "a", "name_column": "b", "folder_id": library.Personal}},
	}},
	"PUT /api/event-questions/{id}":      {hidden: one("eventQuestion", "/api/event-questions/ID", object{"question_id": "{shared}", "time_column": "a", "name_column": "b"})},
	"DELETE /api/event-questions/{id}":   {hidden: one("eventQuestion", "/api/event-questions/ID", nil)},
	"POST /api/event-questions/{id}/run": {hidden: one("eventQuestion", "/api/event-questions/ID/run", object{})},

	"GET /api/questions":         {lists: []string{"/api/questions"}},
	"POST /api/questions":        {not: "It answers with what was sent. A question that it reads is in TestHiddenSources. That it says nothing about tags that only hidden items have is in TestTagsThatWereRenamedMeanwhile."},
	"GET /api/questions/{id}":    {hidden: one("question", "/api/questions/ID", nil)},
	"PUT /api/questions/{id}":    {hidden: one("question", "/api/questions/ID", questionOn("{connection}", "SELECT 1", "version", 1))},
	"DELETE /api/questions/{id}": {hidden: one("question", "/api/questions/ID", nil)},
	"POST /api/questions/{id}/run": {hidden: []naming{
		{"question", "/api/questions/ID/run", object{}},
		{"question", "/api/questions/ID/run", object{"stored": true}},
	}},
	"POST /api/questions/{id}/export":                     {hidden: one("question", "/api/questions/ID/export", object{})},
	"GET /api/questions/{id}/schedule":                    {hidden: one("question", "/api/questions/ID/schedule", nil)},
	"PUT /api/questions/{id}/schedule":                    {hidden: one("question", "/api/questions/ID/schedule", daily)},
	"DELETE /api/questions/{id}/schedule":                 {hidden: one("question", "/api/questions/ID/schedule", nil)},
	"GET /api/questions/{id}/usage":                       {hidden: one("question", "/api/questions/ID/usage", nil), own: []string{"/api/questions/{shared}/usage"}},
	"GET /api/questions/{id}/versions":                    {hidden: one("question", "/api/questions/ID/versions", nil), own: []string{"/api/questions/{shared}/versions"}},
	"POST /api/questions/{id}/versions/{version}/restore": {hidden: one("question", "/api/questions/ID/versions/1/restore", object{"version": 1})},
	"GET /api/questions/{id}/alerts":                      {hidden: one("question", "/api/questions/ID/alerts", nil)},
	"POST /api/questions/{id}/alerts":                     {hidden: one("question", "/api/questions/ID/alerts", returnsRows)},
	"POST /api/questions/{id}/alerts/test":                {hidden: one("question", "/api/questions/ID/alerts/test", object{"condition": object{"kind": "rows"}})},
	"POST /api/questions/{id}/parameters/{name}/choices":  {hidden: one("question", "/api/questions/ID/parameters/city/choices", object{})},

	"GET /api/dashboards":            {lists: []string{"/api/dashboards"}},
	"POST /api/dashboards":           {hidden: one("question", "/api/dashboards", object{"name": "New", "cards": []object{cardFor("ID")}})},
	"GET /api/dashboards/{id}":       {hidden: one("dashboard", "/api/dashboards/ID", nil), own: []string{"/api/dashboards/{dashboard}"}},
	"PUT /api/dashboards/{id}":       {hidden: one("dashboard", "/api/dashboards/ID", object{"name": "New", "version": 7, "cards": []any{}})},
	"POST /api/dashboards/{id}/copy": {hidden: one("dashboard", "/api/dashboards/ID/copy", object{"name": "New", "folder_id": library.Personal})},
	"DELETE /api/dashboards/{id}":    {hidden: one("dashboard", "/api/dashboards/ID", nil)},
	"POST /api/dashboards/{id}/cards/{card_id}/run": {hidden: []naming{
		{"dashboard", "/api/dashboards/ID/cards/{card}/run", object{}},
		{"card", "/api/dashboards/{dashboard}/cards/ID/run", object{}},
	}},
	"POST /api/dashboards/{id}/filters/{filter_id}/choices": {hidden: []naming{
		{"dashboard", "/api/dashboards/ID/filters/{filter}/choices", object{}},
		{"filter", "/api/dashboards/{dashboard}/filters/ID/choices", object{}},
	}},
	"POST /api/choices":                                    {not: "A question that gives a list looks the same whether it is hidden or missing: see TestListsAreChecked."},
	"GET /api/dashboards/{id}/usage":                       {hidden: one("dashboard", "/api/dashboards/ID/usage", nil), own: []string{"/api/dashboards/{dashboard}/usage"}},
	"GET /api/dashboards/{id}/versions":                    {hidden: one("dashboard", "/api/dashboards/ID/versions", nil), own: []string{"/api/dashboards/{dashboard}/versions"}},
	"POST /api/dashboards/{id}/versions/{version}/restore": {hidden: one("dashboard", "/api/dashboards/ID/versions/1/restore", object{"version": 2})},
	"GET /api/dashboards/{id}/audience":                    {hidden: one("dashboard", "/api/dashboards/ID/audience", nil), own: []string{"/api/dashboards/{dashboard}/audience"}},
	"GET /api/dashboards/{id}/share-links":                 {hidden: one("dashboard", "/api/dashboards/ID/share-links", nil), own: []string{"/api/dashboards/{dashboard}/share-links"}},
	"POST /api/dashboards/{id}/share-links":                {hidden: one("dashboard", "/api/dashboards/ID/share-links", object{})},
	"GET /api/dashboards/{id}/embed":                       {hidden: one("dashboard", "/api/dashboards/ID/embed", nil), own: []string{"/api/dashboards/{dashboard}/embed"}},
	"PUT /api/dashboards/{id}/embed":                       {hidden: one("dashboard", "/api/dashboards/ID/embed", object{"signed": []string{"00000000-0000-0000-0000-000000000000"}})},
	"DELETE /api/dashboards/{id}/embed":                    {hidden: one("dashboard", "/api/dashboards/ID/embed", nil)},
	"DELETE /api/share-links/{id}":                         {hidden: one("link", "/api/share-links/ID", nil)},
	"GET /api/share-links/{id}/tables":                     {hidden: one("link", "/api/share-links/ID/tables", nil)},
	"GET /api/dashboards/{id}/public-tables":               {hidden: one("dashboard", "/api/dashboards/ID/public-tables", nil), own: []string{"/api/dashboards/{dashboard}/public-tables"}},
	"GET /api/dashboards/{id}/reports":                     {hidden: one("dashboard", "/api/dashboards/ID/reports", nil), own: []string{"/api/dashboards/{dashboard}/reports"}},
	"POST /api/dashboards/{id}/reports":                    {hidden: one("dashboard", "/api/dashboards/ID/reports", weekly())},
	"POST /api/dashboards/{id}/reports/test":               {hidden: one("dashboard", "/api/dashboards/ID/reports/test", weekly())},
	"POST /api/dashboards/{id}/reports/preview":            {hidden: one("dashboard", "/api/dashboards/ID/reports/preview", weekly())},

	"GET /api/alerts":               {lists: []string{"/api/alerts"}},
	"GET /api/alerts/{id}":          {hidden: one("alert", "/api/alerts/ID", nil), own: []string{"/api/alerts/{alert}"}},
	"GET /api/alerts/{id}/checks":   {hidden: one("alert", "/api/alerts/ID/checks", nil), own: []string{"/api/alerts/{alert}/checks"}},
	"PUT /api/alerts/{id}":          {hidden: one("alert", "/api/alerts/ID", returnsRows)},
	"DELETE /api/alerts/{id}":       {hidden: one("alert", "/api/alerts/ID", nil)},
	"POST /api/alerts/{id}/mute":    {hidden: one("alert", "/api/alerts/ID/mute", object{"until": nil})},
	"POST /api/alerts/{id}/pause":   {hidden: one("alert", "/api/alerts/ID/pause", nil)},
	"POST /api/alerts/{id}/resume":  {hidden: one("alert", "/api/alerts/ID/resume", nil)},
	"GET /api/reports":              {lists: []string{"/api/reports"}},
	"GET /api/reports/{id}":         {hidden: one("report", "/api/reports/ID", nil), own: []string{"/api/reports/{report}"}},
	"GET /api/reports/{id}/runs":    {hidden: one("report", "/api/reports/ID/runs", nil), own: []string{"/api/reports/{report}/runs"}},
	"PUT /api/reports/{id}":         {hidden: one("report", "/api/reports/ID", weekly())},
	"DELETE /api/reports/{id}":      {hidden: one("report", "/api/reports/ID", nil)},
	"POST /api/reports/{id}/pause":  {hidden: one("report", "/api/reports/ID/pause", nil)},
	"POST /api/reports/{id}/resume": {hidden: one("report", "/api/reports/ID/resume", nil)},
	"GET /api/slack/channels":       {not: "It has the names of channels, which administrators choose."},
	"GET /api/webhooks/names":       {not: "It has the names of webhooks, which administrators choose."},

	"POST /api/library/move": {hidden: append(both("/api/library/move", object{"folder_id": library.Top}),
		naming{"dashboard", "/api/library/move", object{"items": []object{ref("dashboard", "ID")}, "folder_id": library.Top, "with_questions": true}})},
	"POST /api/library/archive":          {hidden: both("/api/library/archive", object{})},
	"POST /api/library/restore":          {hidden: both("/api/library/restore", object{})},
	"POST /api/library/delete":           {hidden: both("/api/library/delete", object{})},
	"POST /api/library/transfer":         {hidden: both("/api/library/transfer", object{"owner_id": "{colleague}"})},
	"POST /api/library/move/preview":     {hidden: both("/api/library/move/preview", object{})},
	"POST /api/library/transfer/preview": {hidden: both("/api/library/transfer/preview", object{})},
	"POST /api/library/favourite": {hidden: []naming{
		{"question", "/api/library/favourite", with(ref("question", "ID"), "favourite", true)},
		{"dashboard", "/api/library/favourite", with(ref("dashboard", "ID"), "favourite", true)},
	}},
	"GET /api/people":          {lists: []string{"/api/people"}},
	"GET /api/library/owners":  {lists: []string{"/api/library/owners"}},
	"GET /api/library/archive": {lists: []string{"/api/library/archive"}},
	"GET /api/library/search":  {lists: []string{"/api/library/search?q=zebra", "/api/library/search?q=stripes", "/api/library/search?q=savanna", "/api/library/search?q=owner"}},
	"GET /api/library/items": {lists: []string{"/api/library/items", "/api/library/items?order=folder", "/api/library/items?q=zebra", "/api/library/items?q=stripes", "/api/library/items?q=savanna",
		"/api/library/items?folder=personal", "/api/library/items?tag=stripes", "/api/library/items?tag=savanna"}},
	"GET /api/library/facets": {lists: []string{"/api/library/facets", "/api/library/facets?kind=question", "/api/library/facets?kind=dashboard"}},

	"GET /api/account/themes":         {not: oneself},
	"POST /api/account/themes":        {not: oneself},
	"PUT /api/account/themes/chosen":  {not: oneself},
	"PUT /api/account/themes/{id}":    {not: oneself},
	"DELETE /api/account/themes/{id}": {not: oneself},
	"GET /api/account/tokens":         {not: oneself},
	"POST /api/account/tokens":        {not: oneself},
	"DELETE /api/account/tokens/{id}": {not: oneself},
	"POST /api/oauth/check":           {not: oneself},
	"POST /api/oauth/agree":           {not: oneself},

	"GET /api/v1/connections":             {lists: []string{"/api/v1/connections"}},
	"GET /api/v1/connections/{id}/schema": {not: onlyConnection},
	"POST /api/v1/connections/{id}/run":   {not: onlySources},
	"GET /api/v1/questions":               {lists: []string{"/api/v1/questions", "/api/v1/questions?q=zebra", "/api/v1/questions?q=savanna", "/api/v1/questions?q=owner"}},
	"POST /api/v1/questions":              {not: "It answers with what was sent. " + onlySources},
	"GET /api/v1/questions/{id}":          {hidden: one("question", "/api/v1/questions/ID", nil)},
	"PATCH /api/v1/questions/{id}":        {hidden: one("question", "/api/v1/questions/ID", object{"version": 1, "name": "New"})},
	"POST /api/v1/questions/{id}/run": {hidden: []naming{
		{"question", "/api/v1/questions/ID/run", object{}},
		{"question", "/api/v1/questions/ID/run", object{"stored": true}},
	}},
	"GET /api/v1/questions/{id}/schedule": {hidden: one("question", "/api/v1/questions/ID/schedule", nil)},
	"PUT /api/v1/questions/{id}/schedule": {hidden: one("question", "/api/v1/questions/ID/schedule", daily)},
	"GET /api/v1/questions/{id}/alerts":   {hidden: one("question", "/api/v1/questions/ID/alerts", nil)},
	"POST /api/v1/questions/{id}/alerts":  {hidden: one("question", "/api/v1/questions/ID/alerts", quietAlert)},
	"POST /api/v1/dashboards": {hidden: []naming{
		{"question", "/api/v1/dashboards", object{"name": "New", "folder_id": library.Personal, "cards": []object{{"question_id": "ID"}}}},
	}},
	"GET /api/v1/folders":           {lists: []string{"/api/v1/folders"}},
	"POST /api/v1/folders":          {not: onlyFolders},
	"POST /api/v1/library/move":     {hidden: both("/api/v1/library/move", object{"folder_id": library.Top})},
	"GET /api/v1/dashboards":        {lists: []string{"/api/v1/dashboards", "/api/v1/dashboards?q=zebra"}},
	"GET /api/v1/dashboards/{id}":   {hidden: one("dashboard", "/api/v1/dashboards/ID", nil), own: []string{"/api/v1/dashboards/{dashboard}"}},
	"PATCH /api/v1/dashboards/{id}": {hidden: one("dashboard", "/api/v1/dashboards/ID", object{"version": 1, "name": "New"})},
	"POST /api/v1/dashboards/{id}/cards/{card_id}/run": {hidden: []naming{
		{"dashboard", "/api/v1/dashboards/ID/cards/{card}/run", object{}},
		{"card", "/api/v1/dashboards/{dashboard}/cards/ID/run", object{}},
	}},
	"GET /api/v1/executions":              {lists: []string{"/api/v1/executions"}},
	"POST /api/v1/executions/{id}/cancel": {hidden: one("execution", "/api/v1/executions/ID/cancel", nil)},
	"GET /api/v1/openapi.json":            {not: "It is the same for everybody."},
	"POST /api/mcp": {
		hidden: []naming{
			{"question", "/api/mcp", call("get_question", object{"id": "ID"})},
			{"question", "/api/mcp", call("run_question", object{"id": "ID"})},
			{"dashboard", "/api/mcp", call("get_dashboard", object{"id": "ID"})},
			{"question", "/api/mcp", call("change_question", object{"id": "ID", "version": 1, "name": "New"})},
			{"dashboard", "/api/mcp", call("change_dashboard", object{"id": "ID", "version": 1, "name": "New"})},
			{"question", "/api/mcp", call("create_dashboard", object{"name": "New", "folder_id": "personal", "cards": []object{{"question_id": "ID"}}})},
			{"question", "/api/mcp", call("move_items", object{"folder_id": library.Top, "items": []object{ref("question", "ID")}})},
			{"dashboard", "/api/mcp", call("move_items", object{"folder_id": library.Top, "items": []object{ref("dashboard", "ID")}})},
			{"question", "/api/mcp", call("schedule_question", with(daily, "question_id", "ID"))},
			{"question", "/api/mcp", call("create_alert", with(quietAlert, "question_id", "ID"))},
		},
		lists: []string{"search {}", `search {"query":"zebra"}`, "list_connections {}", "list_folders {}"},
		own:   []string{`get_dashboard {"id":"{dashboard}"}`},
	},

	"GET /api/executions":              {lists: []string{"/api/executions", "/api/executions?q=zebra", "/api/executions?q=stripes", "/api/executions?connection_id={connection}"}},
	"POST /api/executions/{id}/cancel": {hidden: one("execution", "/api/executions/ID/cancel", nil)},
}

// The alerts, reports, links and queries of others are hidden because of whose they are. What somebody made about
// something that became private later is in whatBecomesPrivateIsQuiet.

// secrets is what the owner has in private, by its kind. All of it has zebra in its name, and nothing else has.
type secrets map[string][]string

// makeSecrets creates everything that can be private, some of it in the archive.
func (p *person) makeSecrets(connection string) secrets {
	p.a.t.Helper()
	made := secrets{"event": {p.event("Zebra event", library.Personal), p.event("Zebra day", library.Personal)}}
	list := object{"from": "values", "values": []object{{"value": "zebra"}}}
	for _, archived := range []bool{false, true} {
		question := p.send("POST", "/api/questions", questionOn(connection, "SELECT 1 AS stripes [[ WHERE {{city}} <> '' ]]", "name", "Zebra question", "description", "About a zebra",
			"tags", []string{"savanna"}, "folder_id", library.Personal, "parameters", []object{parameter("city", "text", "choices", list)})).want(http.StatusCreated).id()
		dashboard := p.send("POST", "/api/dashboards", object{"name": "Zebra board", "description": "Zebra", "tags": []string{"savanna"}, "folder_id": library.Top}).want(http.StatusCreated).id()
		// Only a shared dashboard can have a link.
		_, link := p.share(dashboard, object{})
		p.send("POST", "/api/library/move", moveTo(library.Personal, ref("dashboard", dashboard))).want(http.StatusNoContent)
		saved := p.send("PUT", "/api/dashboards/"+dashboard, object{"name": "Zebra board", "version": 1,
			"cards": []object{with(cardFor(question), "mappings", feeds("city", "city"))}, "filters": []object{with(filter("city", "text"), "choices", list)}}).want(http.StatusOK).decode()
		p.schedule(question, daily)
		p.send("POST", "/api/questions/"+question+"/run", object{}).want(http.StatusOK)
		for kind, id := range map[string]string{"list": p.paste(connection, fmt.Sprintf("zebra_%t", archived), "zebra", "private", true), "question": question, "dashboard": dashboard, "link": link, "card": cardsOf(saved)[0]["id"].(string),
			"filter": filtersOf(saved)[0]["id"].(string),
			"alert":  p.alert(question, with(returnsRows, "name", "Zebra alert", "destinations", to("owner@example.com"))),
			// Everybody could see it, if they could see its question.
			"eventQuestion": scan[string](p.a.t, p.a.metadata, `INSERT INTO plotgres.event_questions (question_id, folder_id, owner_id, time_column, name_column)
				VALUES ($1, $2, $3, 'stripes', 'stripes') RETURNING id::text`, question, library.Top, p.id),
			"report": p.report(dashboard, weekly("name", "Zebra report", "destinations", to("owner@example.com"))),
			"execution": scan[string](p.a.t, p.a.metadata, `INSERT INTO plotgres.executions (id, user_id, connection_id, question_id, kind, sql, status)
				VALUES (gen_random_uuid(), $1, $2, $3, 'sql', 'SELECT 1', 'running') RETURNING id::text`, p.id, connection, question),
		} {
			made[kind] = append(made[kind], id)
		}
		if archived {
			p.send("POST", "/api/library/archive", these(ref("question", question), ref("dashboard", dashboard))).want(http.StatusNoContent)
		}
	}
	return made
}

// read answers with one of quiet.lists or quiet.own.
func (p *person) read(path string) string {
	p.a.t.Helper()
	if strings.HasPrefix(path, "/") {
		return p.send("GET", path, nil).want(http.StatusOK).body
	}
	name, arguments, _ := strings.Cut(path, " ")
	var decoded object
	if err := json.Unmarshal([]byte(arguments), &decoded); err != nil {
		p.a.t.Fatal(err)
	}
	got := p.tool(name, decoded)
	if got.failed {
		p.a.t.Fatalf("%s: %s", path, got.text)
	}
	return got.text
}

var zebra = regexp.MustCompile(`(?i)zebra|savanna|stripes`)

// messageID is the header with random letters, which can spell any word.
var messageID = regexp.MustCompile(`(?im)^message-id:.*$`)

// named reports whether a text says something about secrets.
func (s secrets) named(text string) bool {
	for _, ids := range s {
		for _, id := range ids {
			if strings.Contains(text, id) {
				return true
			}
		}
	}
	return zebra.MatchString(text)
}

// Nobody but the owner and administrators can tell that something private exists. Every route that
// others use is here, or says why it cannot tell.
func TestPrivateItemsAreHidden(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail), publicLinksOn, embeddingOn, tokensOn)
	known := map[string]bool{}
	for _, route := range a.modules.routes() {
		if route.Access != server.SignedIn && route.Access != server.Editor {
			// Administrators may know of everything, and are in their own test below. Without a session, there
			// are only public links: see TestPublicLinksFollowTheLibrary.
			continue
		}
		name := route.Method + " " + route.Path
		known[name] = true
		if q, ok := quietRoutes[name]; !ok {
			t.Errorf("%s is not in the table of this test", name)
		} else if (q.not == "") == (q.hidden == nil && q.lists == nil) {
			t.Errorf("%s needs either requests or a reason", name)
		}
	}
	for name := range quietRoutes {
		if !known[name] {
			t.Errorf("%s does not exist, or is only for administrators", name)
		}
	}

	connection := a.connection()
	owner, colleague := a.sql(connection, "Owner"), a.sql(connection, "Colleague")
	// The colleague has something of each kind too, about what is shared.
	shared := colleague.questionIn("", connection)
	board := colleague.dashboardIn("", cardFor(shared))
	colleague.alert(shared, returnsRows)
	colleague.report(board, weekly())
	colleague.send("POST", "/api/questions/"+shared+"/run", object{}).want(http.StatusOK)
	fill := strings.NewReplacer("{connection}", connection, "{colleague}", colleague.id)
	// What is for tokens is tried with that of a colleague, of an administrator and of nobody.
	issue := func() map[string]*person {
		return map[string]*person{"a colleague": colleague.issue("Program", allScopes...), "an administrator": a.admin.issue("Program", allScopes...),
			"nobody": a.service("Service", "editor", allScopes, connection, "sql")}
	}
	tokens := issue()
	senders := func(name string) map[string]*person {
		if _, isForTokens := tokenPolicies[name]; isForTokens {
			return tokens
		}
		return map[string]*person{"a session": colleague}
	}
	lists := func() map[string]string {
		answers := map[string]string{}
		for name, q := range quietRoutes {
			for of, who := range senders(name) {
				for _, path := range q.lists {
					answers[path+" of "+of] = who.read(fill.Replace(path))
				}
			}
		}
		return answers
	}
	before := lists()
	private := owner.makeSecrets(connection)
	for path, now := range lists() {
		if now != before[path] {
			t.Errorf("%s changed from %s to %s", path, before[path], now)
		}
		if private.named(now) {
			t.Errorf("%s names what is private: %s", path, now)
		}
	}

	tokens = issue() // One can send only so many requests in a short time.
	for name, q := range quietRoutes {
		method, _, _ := strings.Cut(name, " ")
		for _, r := range q.hidden {
			encoded, err := json.Marshal(r.body)
			if err != nil {
				t.Fatal(err)
			}
			for of, who := range senders(name) {
				for i, id := range private[r.kind] {
					send := func(id string) string {
						fill := strings.NewReplacer("{connection}", connection, "{colleague}", colleague.id, "{shared}", shared, "{dashboard}", private["dashboard"][i], "{card}", private["card"][i], "{filter}", private["filter"][i], "ID", id)
						got := who.send(method, fill.Replace(r.path), json.RawMessage(fill.Replace(string(encoded))))
						if zebra.MatchString(got.body) {
							t.Errorf("%s names what is private: %s", name, got.body)
						}
						if strings.Contains(got.body, `"isError":true`) {
							return "404 as a tool says it: " + got.body
						}
						if got.status < 400 {
							return fmt.Sprint(got.status, got.body)
						}
						if strings.Contains(got.body, "a service token is nobody") {
							return "404 for a person, and for a service token always " + got.failure()
						}
						return got.failure()
					}
					if hidden, missing := send(id), send(missingID); hidden != missing || !strings.HasPrefix(hidden, "404") {
						t.Errorf("%s %s of %s: hidden %q, missing %q", name, encoded, of, hidden, missing)
					}
				}
			}
		}
	}
	// None of these did anything.
	if n := scan[int](t, a.metadata, `SELECT count(*) FROM plotgres.questions WHERE owner_id = $1 AND folder_id IS NULL`, owner.id); n != 2 {
		t.Errorf("the owner has %d private questions", n)
	}
	owner.send("GET", "/api/alerts/"+private["alert"][0], nil).want(http.StatusOK)

	a.whatBecomesPrivateIsQuiet(mail, connection, owner, colleague)
}

// whatBecomesPrivateIsQuiet is for what a colleague made about something while they could see it.
func (a *api) whatBecomesPrivateIsQuiet(mail *testsmtp.Server, connection string, owner, colleague *person) {
	t := a.t
	t.Helper()
	question := owner.send("POST", "/api/questions", questionOn(connection, "SELECT 1 AS n", "name", "Zebra numbers")).want(http.StatusCreated).id()
	board := owner.send("POST", "/api/dashboards", object{"name": "Zebra numbers", "cards": []object{cardFor(question)}}).want(http.StatusCreated).id()
	other := colleague.questionIn("", connection)
	// Its name is on a dashboard of the owner, which others do not see any more.
	owner.dashboardIn(library.Personal, cardFor(other))
	a.exec("UPDATE plotgres.dashboards SET name = 'Zebra plans' WHERE owner_id = $1 AND name = 'Private plans'", owner.id)
	mine := colleague.dashboardIn(library.Personal, cardFor(question), with(cardFor(other), "y", 4))
	fill := strings.NewReplacer("{shared}", other, "{dashboard}", mine,
		"{alert}", colleague.alert(question, returnsRows), "{report}", colleague.report(board, weekly()))
	colleague.report(mine, weekly())
	for _, item := range []object{ref("question", question), ref("dashboard", board)} {
		colleague.send("POST", "/api/library/favourite", with(item, "favourite", true)).want(http.StatusNoContent)
	}
	colleague.send("POST", "/api/questions/"+question+"/run", object{}).want(http.StatusOK)
	owner.send("POST", "/api/library/move", moveTo(library.Personal, ref("question", question), ref("dashboard", board))).want(http.StatusNoContent)
	a.runDue(func() bool { // What is about something in the archive stands still.
		return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.schedules WHERE suspended_at IS NULL AND due_at < now() + interval '3 minutes'") == 0
	})
	a.post()
	a.awaitSent()

	private := secrets{"question": {question}, "dashboard": {board}}
	token := colleague.issue("Program", allScopes...)
	for name, q := range quietRoutes {
		who := colleague
		if _, isForTokens := tokenPolicies[name]; isForTokens {
			who = token
		}
		for _, path := range append(q.own, q.lists...) {
			path = strings.NewReplacer("{connection}", connection).Replace(fill.Replace(path))
			if got := who.read(path); private.named(got) {
				t.Errorf("%s names what became private: %s", path, got)
			}
		}
	}
	// Whoever made an alert or a report can still change it, as far as that says nothing.
	for name, q := range quietRoutes {
		method, _, _ := strings.Cut(name, " ")
		for _, r := range q.hidden {
			own := map[string]string{"alert": fill.Replace("{alert}"), "report": fill.Replace("{report}")}[r.kind]
			if own == "" || method == http.MethodGet || method == http.MethodDelete {
				continue
			}
			got := colleague.send(method, strings.Replace(r.path, "ID", own, 1), r.body)
			if private.named(got.body) {
				t.Errorf("%s names what became private: %s", name, got.body)
			}
			if method == http.MethodPut && got.status != http.StatusNotFound {
				t.Errorf("%s: %d %s", name, got.status, got.body)
			}
		}
	}
	for _, message := range mail.Messages() {
		text := messageID.ReplaceAllString(readable(t, message), "")
		if !strings.Contains(message.To, "owner@") && private.named(text) {
			t.Errorf("a message names what became private: %s", text)
		}
	}
}

// Administrators open what is private to others, but it is only in a list of its own.
func TestAdministratorsFindWhatIsPrivate(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	owner := a.sql(connection, "Owner")
	question := owner.questionIn(library.Personal, connection)
	dashboard := owner.dashboardIn(library.Personal, cardFor(question))
	if a.admin.listed("question", question) != nil || a.admin.listed("dashboard", dashboard) != nil || a.admin.find("private") != "" {
		t.Error("a private item is in an ordinary list of an administrator")
	}
	if q := owner.listed("question", question); q["folder_id"] != "personal" || q["owner"].(object)["id"] != owner.id || owner.listed("dashboard", dashboard) == nil {
		t.Errorf("the owner has %v", q)
	}
	a.admin.send("GET", "/api/questions/"+question, nil).want(http.StatusOK)
	a.admin.send("GET", "/api/dashboards/"+dashboard, nil).want(http.StatusOK)
	private := a.admin.send("GET", "/api/library/private", nil).want(http.StatusOK)
	if items := private.decode()["items"].([]any); len(items) != 2 || items[0].(object)["owner"].(object)["name"] != "Owner" {
		t.Errorf("private items = %s", private.body)
	}
	if answer := owner.send("POST", "/api/questions/"+question+"/run", object{}); parse(t, answer.want(http.StatusOK).body).failure() != nil {
		t.Errorf("the owner gets %s", answer.body)
	}
}
