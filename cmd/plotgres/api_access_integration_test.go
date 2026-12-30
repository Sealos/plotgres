//go:build integration

package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

// scene is what a request can refer to. Each request gets its own.
type scene struct {
	connection, question, dashboard, card string
	other                                 *person
	execution, session, schedule          string // of the other person
}

type request struct {
	path string
	body any
}

// policy says who may use a route, independently of the code.
type policy struct {
	role  server.Access
	level access.Level // needed on the connection, or empty if none is involved
	// allowed is the status for whoever is allowed. The bodies are chosen so that
	// it differs from a refusal.
	allowed int
	request func(*api, scene) request
}

func at(path string, body any) func(*api, scene) request {
	return func(_ *api, s scene) request {
		return request{strings.NewReplacer("{connection}", s.connection, "{question}", s.question, "{dashboard}", s.dashboard,
			"{card}", s.card, "{user}", s.other.id, "{execution}", s.execution, "{session}", s.session, "{schedule}", s.schedule).Replace(path), body}
	}
}

// onList is a request about a list of the team.
func onList(path string, body any) func(*api, scene) request {
	return func(a *api, s scene) request {
		return request{"/api/lists/" + a.admin.paste(s.connection, newName(), "1") + path, body}
	}
}

// signInAsAnyone names another account each time. Attempts on the same one have to wait
// longer and longer.
func signInAsAnyone(*api, scene) request {
	return request{"/api/session", object{"email": strings.ToLower(rand.Text()) + "@example.com"}}
}

// withQuestion is a request about several items, here the question.
func withQuestion(path string, body object) func(*api, scene) request {
	return func(_ *api, s scene) request {
		return request{path, with(body, "items", []object{ref("question", s.question)})}
	}
}

// restored is a request for the first version of the question, which this changes before.
func restored(question func(connection, sql string, changes ...any) object) func(*api, scene) request {
	return func(a *api, s scene) request {
		path := "/api/questions/" + s.question
		a.admin.send("PUT", path, question(s.connection, "SELECT 1", "name", "New", "version", 1)).want(http.StatusOK)
		return request{path + "/versions/1/restore", object{"version": 2}}
	}
}

func countOn(connection, _ string, changes ...any) object {
	return builtOn(connection, countItems, changes...)
}

var policies = map[string]policy{
	"GET /api/sharing":                        {server.Administrator, "", 200, at("/api/sharing", nil)},
	"PUT /api/sharing":                        {server.Administrator, "", 200, at("/api/sharing", object{"enabled": false})},
	"GET /api/share-links":                    {server.Administrator, "", 200, at("/api/share-links", nil)},
	"DELETE /api/share-links/{id}":            {server.SignedIn, "", 404, at("/api/share-links/{session}", nil)},
	"GET /api/dashboards/{id}/share-links":    {server.Editor, "", 200, at("/api/dashboards/{dashboard}/share-links", nil)},
	"POST /api/dashboards/{id}/share-links":   {server.Editor, "", 422, at("/api/dashboards/{dashboard}/share-links", object{"expires_in_days": 0})},
	"GET /api/share-links/{id}/tables":        {server.Editor, "", 404, at("/api/share-links/{session}/tables", nil)},
	"GET /api/dashboards/{id}/public-tables":  {server.Editor, "", 200, at("/api/dashboards/{dashboard}/public-tables", nil)},
	"GET /api/connections/{id}/public-tables": {server.Editor, access.Explore, 200, at("/api/connections/{connection}/public-tables", nil)},
	"GET /api/embedding":                      {server.Administrator, "", 200, at("/api/embedding", nil)},
	"PUT /api/embedding":                      {server.Administrator, "", 200, at("/api/embedding", object{"enabled": false})},
	"POST /api/embedding/keys":                {server.Administrator, "", 422, at("/api/embedding/keys", object{"name": ""})},
	"DELETE /api/embedding/keys/{id}":         {server.Administrator, "", 404, at("/api/embedding/keys/{session}", nil)},
	"GET /api/dashboards/{id}/embed":          {server.Editor, "", 200, at("/api/dashboards/{dashboard}/embed", nil)},
	"PUT /api/dashboards/{id}/embed":          {server.Editor, "", 422, at("/api/dashboards/{dashboard}/embed", object{})},
	"DELETE /api/dashboards/{id}/embed":       {server.Editor, "", 404, at("/api/dashboards/{dashboard}/embed", nil)},
	// Nor a token of another site.
	"GET /api/embed/map":                     {server.PublicLink, "", 404, at("/api/embed/map", nil)},
	"GET /api/embed/dashboard":               {server.PublicLink, "", 404, at("/api/embed/dashboard", nil)},
	"POST /api/embed/cards/{key}/run":        {server.PublicLink, "", 404, at("/api/embed/cards/{card}/run", object{})},
	"POST /api/embed/filters/{name}/choices": {server.PublicLink, "", 404, at("/api/embed/filters/x/choices", object{})},
	// None of these people has a link. The tests of public links have some.
	// Whether the secret works is in api_incoming_integration_test.go.
	"POST /api/incoming-events":             {server.Secret, "", 401, at("/api/incoming-events", object{})},
	"POST /api/incoming-events/{secret}":    {server.Secret, "", 401, at("/api/incoming-events/x", object{})},
	"GET /api/event-addresses":              {server.Editor, "", 200, at("/api/event-addresses", nil)},
	"POST /api/event-addresses":             {server.Editor, "", 422, at("/api/event-addresses", object{})},
	"POST /api/event-addresses/{id}/secret": {server.Editor, "", 404, at("/api/event-addresses/{session}/secret", object{})},
	"DELETE /api/event-addresses/{id}":      {server.Editor, "", 404, at("/api/event-addresses/{session}", nil)},

	"GET /api/public/dashboard":               {server.PublicLink, "", 404, at("/api/public/dashboard", nil)},
	"GET /api/public/map":                     {server.PublicLink, "", 404, at("/api/public/map", nil)},
	"POST /api/public/cards/{key}/run":        {server.PublicLink, "", 404, at("/api/public/cards/{card}/run", object{})},
	"POST /api/public/filters/{name}/choices": {server.PublicLink, "", 404, at("/api/public/filters/x/choices", object{})},
	// Nothing there has a list. Those that do are in TestListsNeedTheAccessOfWhoAsks.
	"POST /api/questions/{id}/parameters/{name}/choices":    {server.SignedIn, "", 404, at("/api/questions/{question}/parameters/x/choices", object{})},
	"POST /api/dashboards/{id}/filters/{filter_id}/choices": {server.SignedIn, "", 404, at("/api/dashboards/{dashboard}/filters/{card}/choices", object{})},
	"POST /api/choices":         {server.Editor, "", 404, at("/api/choices", object{})},
	"GET /api/map":              {server.SignedIn, "", 200, at("/api/map", nil)},
	"GET /api/setup":            {server.Public, "", 200, at("/api/setup", nil)},
	"POST /api/setup":           {server.Public, "", 409, at("/api/setup", object{})},
	"POST /api/session":         {server.Public, "", 401, signInAsAnyone},
	"DELETE /api/session":       {server.Public, "", 204, at("/api/session", nil)},
	"GET /api/sign-in":          {server.Public, "", 200, at("/api/sign-in", nil)},
	"GET /api/sign-in/settings": {server.Administrator, "", 200, at("/api/sign-in/settings", nil)},
	"PUT /api/sign-in/settings": {server.Administrator, "", 422, at("/api/sign-in/settings", object{})},
	// The package auth has the tests of second factors.
	"POST /api/second-factor":              {server.Public, "", 400, at("/api/second-factor", object{"email": 1})},
	"POST /api/account/second-factor":      {server.SignedIn, "", 400, at("/api/account/second-factor", object{"password": 1})},
	"PUT /api/account/second-factor":       {server.SignedIn, "", 409, at("/api/account/second-factor", object{})},
	"DELETE /api/account/second-factor":    {server.SignedIn, "", 400, at("/api/account/second-factor", object{"password": 1})},
	"DELETE /api/users/{id}/second-factor": {server.Administrator, "", 409, at("/api/users/{user}/second-factor", nil)},
	// None is configured. The tests of the package openid have some.
	"POST /api/sign-in/{provider}":            {server.Public, "", 404, at("/api/sign-in/google", object{})},
	"POST /api/sign-in/{provider}/complete":   {server.Public, "", 404, at("/api/sign-in/google/complete", object{})},
	"POST /api/account/identities/{provider}": {server.SignedIn, "", 404, at("/api/account/identities/google", object{})},
	// The same for SAML, with the package saml.
	"POST /api/sign-in/saml":                                     {server.Public, "", 404, at("/api/sign-in/saml", object{})},
	"POST /api/sign-in/saml/acs":                                 {server.Public, "", 415, at("/api/sign-in/saml/acs", object{})}, // It takes only a form.
	"POST /api/sign-in/saml/complete":                            {server.Public, "", 404, at("/api/sign-in/saml/complete", object{})},
	"GET /api/sign-in/saml/continue.js":                          {server.Public, "", 404, at("/api/sign-in/saml/continue.js", nil)},
	"GET /api/sign-in/saml/metadata":                             {server.Public, "", 404, at("/api/sign-in/saml/metadata", nil)},
	"POST /api/account/identities/saml":                          {server.SignedIn, "", 404, at("/api/account/identities/saml", object{})},
	"GET /api/groups":                                            {server.Administrator, "", 200, at("/api/groups", nil)},
	"POST /api/groups":                                           {server.Administrator, "", 422, at("/api/groups", object{"provider": "oidc", "group": "a", "role": "viewer"})},
	"GET /api/groups/{id}":                                       {server.Administrator, "", 404, at("/api/groups/{session}", nil)},
	"PUT /api/groups/{id}":                                       {server.Administrator, "", 404, at("/api/groups/{session}", object{"role": "viewer"})},
	"DELETE /api/groups/{id}":                                    {server.Administrator, "", 404, at("/api/groups/{session}", nil)},
	"GET /api/people-groups":                                     {server.Administrator, "", 200, at("/api/people-groups", nil)},
	"POST /api/people-groups":                                    {server.Administrator, "", 422, at("/api/people-groups", object{"name": ""})},
	"GET /api/people-groups/{id}":                                {server.Administrator, "", 404, at("/api/people-groups/{session}", nil)},
	"PATCH /api/people-groups/{id}":                              {server.Administrator, "", 404, at("/api/people-groups/{session}", object{"name": "New"})},
	"DELETE /api/people-groups/{id}":                             {server.Administrator, "", 404, at("/api/people-groups/{session}", nil)},
	"POST /api/people-groups/{id}/members":                       {server.Administrator, "", 422, at("/api/people-groups/{session}/members", object{"user_ids": []string{}})},
	"DELETE /api/people-groups/{id}/members/{user_id}":           {server.Administrator, "", 404, at("/api/people-groups/{session}/members/{user}", nil)},
	"PUT /api/people-groups/{id}/connections/{connection_id}":    {server.Administrator, "", 404, at("/api/people-groups/{session}/connections/{connection}", object{"access": "view"})},
	"DELETE /api/people-groups/{id}/connections/{connection_id}": {server.Administrator, "", 404, at("/api/people-groups/{session}/connections/{connection}", nil)},
	"GET /api/users/{id}/groups":                                 {server.Administrator, "", 200, at("/api/users/{user}/groups", nil)},
	"PUT /api/group-settings":                                    {server.Administrator, "", 422, at("/api/group-settings", object{"session_hours": 0})},
	"GET /api/account/identities":                                {server.SignedIn, "", 200, at("/api/account/identities", nil)},
	"DELETE /api/account/identities/{id}":                        {server.SignedIn, "", 404, at("/api/account/identities/{session}", nil)},
	"GET /api/users/{id}/identities":                             {server.Administrator, "", 200, at("/api/users/{user}/identities", nil)},
	"DELETE /api/users/{id}/identities/{identity_id}":            {server.Administrator, "", 404, at("/api/users/{user}/identities/{session}", nil)},
	"GET /api/account":                                           {server.SignedIn, "", 200, at("/api/account", nil)},
	"PATCH /api/account":                                         {server.SignedIn, "", 422, at("/api/account", object{})},
	"GET /api/account/sessions":                                  {server.SignedIn, "", 200, at("/api/account/sessions", nil)},
	"DELETE /api/account/sessions":                               {server.SignedIn, "", 204, at("/api/account/sessions", nil)},
	// Someone else's.
	"DELETE /api/account/sessions/{id}":  {server.SignedIn, "", 404, at("/api/account/sessions/{session}", nil)},
	"POST /api/password-link/check":      {server.Public, "", 400, at("/api/password-link/check", object{"token": 1})},
	"POST /api/password-link":            {server.Public, "", 422, at("/api/password-link", object{})},
	"POST /api/password-reset":           {server.Public, "", 409, at("/api/password-reset", object{"email": "a@example.com"})},
	"PUT /api/account/password":          {server.SignedIn, "", 422, at("/api/account/password", object{})},
	"POST /api/look":                     {server.Administrator, "", 404, at("/api/look", object{"user_id": missingID})},
	"DELETE /api/look":                   {server.SignedIn, "", 204, at("/api/look", nil)},
	"GET /api/people":                    {server.SignedIn, "", 200, at("/api/people", nil)},
	"GET /api/users":                     {server.Administrator, "", 200, at("/api/users", nil)},
	"POST /api/users":                    {server.Administrator, "", 422, at("/api/users", object{})},
	"PATCH /api/users/{id}":              {server.Administrator, "", 422, at("/api/users/{user}", object{"role": "king"})},
	"PUT /api/users/{id}/password":       {server.Administrator, "", 422, at("/api/users/{user}/password", object{})},
	"POST /api/users/{id}/password-link": {server.Administrator, "", 201, at("/api/users/{user}/password-link", object{"has_password": true})},
	// While passwords work, a link is sent instead.
	"POST /api/users/{id}/invitation": {server.Administrator, "", 409, at("/api/users/{user}/invitation", nil)},
	"DELETE /api/users/{id}/sessions": {server.Administrator, "", 204, at("/api/users/{user}/sessions", nil)},
	"GET /api/users/{id}/connections": {server.Administrator, "", 200, at("/api/users/{user}/connections", nil)},
	"GET /api/connections":            {server.SignedIn, "", 200, at("/api/connections", nil)},
	"GET /api/connections/{id}":       {server.SignedIn, access.View, 200, at("/api/connections/{connection}", nil)},
	"POST /api/connections":           {server.Administrator, "", 201, func(a *api, _ scene) request { return request{"/api/connections", a.settings} }},
	"POST /api/connections/identity-setup": {server.Administrator, "", 200, func(*api, scene) request {
		return request{"/api/connections/identity-setup", object{}}
	}},
	"POST /api/connections/test":              {server.Administrator, "", 200, func(a *api, _ scene) request { return request{"/api/connections/test", a.settings} }},
	"POST /api/connections/ssh-host-key":      {server.Administrator, "", 422, at("/api/connections/ssh-host-key", object{"host": "127.0.0.1", "port": 1})},
	"DELETE /api/connections/{id}":            {server.Administrator, "", 409, at("/api/connections/{connection}", nil)},
	"POST /api/connections/{id}/rights":       {server.Administrator, "", 200, at("/api/connections/{connection}/rights", nil)},
	"PUT /api/connections/{id}/rights/hidden": {server.Administrator, "", 204, at("/api/connections/{connection}/rights/hidden", object{"kinds": []string{"other"}})},
	"GET /api/connections/{id}/grants":        {server.Administrator, "", 200, at("/api/connections/{connection}/grants", nil)},
	"PUT /api/connections/{id}": {server.Administrator, "", 200, func(a *api, s scene) request {
		return request{"/api/connections/" + s.connection, a.settings}
	}},
	"POST /api/connections/{id}/test":                  {server.Administrator, "", 200, at("/api/connections/{connection}/test", object{})},
	"PUT /api/connections/{id}/grants/{user_id}":       {server.Administrator, "", 204, at("/api/connections/{connection}/grants/{user}", object{"access": "view"})},
	"DELETE /api/connections/{id}/grants/{user_id}":    {server.Administrator, "", 204, at("/api/connections/{connection}/grants/{user}", nil)},
	"POST /api/connections/{id}/run":                   {server.Editor, access.SQL, 200, at("/api/connections/{connection}/run", object{"sql": "SELECT 1"})},
	"POST /api/connections/{id}/preview":               {server.Editor, access.Explore, 200, at("/api/connections/{connection}/preview", object{"schema": "public", "table": "items"})},
	"POST /api/connections/{id}/export":                {server.Editor, access.SQL, 200, at("/api/connections/{connection}/export", object{"sql": "SELECT 1"})},
	"GET /api/connections/{id}/schema":                 {server.Editor, access.Explore, 200, at("/api/connections/{connection}/schema", nil)},
	"GET /api/connections/{id}/materialized-view":      {server.Editor, access.Explore, 200, at("/api/connections/{connection}/materialized-view?schema=public&name=stock", nil)},
	"POST /api/connections/{id}/schema/refresh":        {server.Editor, access.Explore, 200, at("/api/connections/{connection}/schema/refresh", nil)},
	"GET /api/connections/{id}/foreign-servers":        {server.Administrator, "", 200, at("/api/connections/{connection}/foreign-servers", nil)},
	"POST /api/connections/{id}/foreign-servers/sql":   {server.Administrator, "", 422, at("/api/connections/{connection}/foreign-servers/sql", object{})},
	"POST /api/connections/{id}/foreign-servers/check": {server.Administrator, "", 200, at("/api/connections/{connection}/foreign-servers/check", object{"server": "x"})},
	"GET /api/files/managed/{kind}/{id}":               {server.Editor, access.SQL, 200, at("/api/files/managed/question/{question}", nil)},
	"GET /api/imports/sources":                         {server.Administrator, "", 200, at("/api/imports/sources", nil)},
	"POST /api/imports/preview":                        {server.Administrator, "", 422, at("/api/imports/preview", object{})},
	"POST /api/imports":                                {server.Administrator, "", 422, at("/api/imports", object{})},
	"POST /api/connections/{id}/builder/compile":       {server.Editor, access.Explore, 200, at("/api/connections/{connection}/builder/compile", object{"definition": countItems})},
	"POST /api/connections/{id}/builder/steps":         {server.Editor, access.Explore, 200, at("/api/connections/{connection}/builder/steps", object{"definition": countItems})},
	"POST /api/connections/{id}/builder/choices":       {server.Editor, access.Explore, 200, at("/api/connections/{connection}/builder/choices", object{"definition": countItems})},
	"POST /api/connections/{id}/builder/run":           {server.Editor, access.Explore, 200, at("/api/connections/{connection}/builder/run", object{"definition": countItems})},
	"POST /api/connections/{id}/builder/export":        {server.Editor, access.Explore, 200, at("/api/connections/{connection}/builder/export", object{"definition": countItems})},
	"POST /api/connections/{id}/sql-help":              {server.Editor, access.SQL, 409, at("/api/connections/{connection}/sql-help", askedForHelp)},
	"POST /api/connections/{id}/sql-help/preview":      {server.Editor, access.SQL, 409, at("/api/connections/{connection}/sql-help/preview", askedForHelp)},
	"POST /api/connections/{id}/column-values":         {server.Editor, access.SQL, 200, at("/api/connections/{connection}/column-values", object{"schema": "public", "table": "items", "column": "details"})},
	"POST /api/connections/{id}/builder/json-keys":     {server.Editor, access.Explore, 200, at("/api/connections/{connection}/builder/json-keys", object{"schema": "public", "table": "items", "column": "details"})},
	"GET /api/lists":                                   {server.Editor, "", 200, at("/api/lists", nil)},
	"POST /api/lists":                                  {server.Editor, access.Explore, 201, func(_ *api, s scene) request { return request{"/api/lists", listOf(s.connection, newName(), "1")} }},
	"POST /api/lists/read":                             {server.Editor, "", 200, at("/api/lists/read", object{"text": "1"})},
	"GET /api/lists/{id}":                              {server.Editor, access.Explore, 200, onList("", nil)},
	"PUT /api/lists/{id}":                              {server.Editor, access.SQL, 200, onList("", object{"version": 1, "text": "2"})},
	"DELETE /api/lists/{id}":                           {server.Editor, access.SQL, 204, onList("", nil)},
	"POST /api/lists/{id}/share":                       {server.Editor, access.SQL, 200, onList("/share", nil)},
	"GET /api/lists/{id}/usage":                        {server.Editor, access.Explore, 200, onList("/usage", nil)},
	"GET /api/questions":                               {server.SignedIn, "", 200, at("/api/questions", nil)},
	"GET /api/questions/{id}":                          {server.SignedIn, access.View, 200, at("/api/questions/{question}", nil)},
	"DELETE /api/questions/{id}":                       {server.Editor, access.SQL, 204, at("/api/questions/{question}", nil)},
	"POST /api/questions/{id}/run":                     {server.SignedIn, access.View, 200, at("/api/questions/{question}/run", object{})},
	"POST /api/questions/{id}/export":                  {server.SignedIn, access.View, 200, at("/api/questions/{question}/export", object{})},
	"POST /api/questions":                              {server.Editor, access.SQL, 201, func(_ *api, s scene) request { return request{"/api/questions", questionOn(s.connection, "SELECT 1")} }},
	"PUT /api/questions/{id}": {server.Editor, access.SQL, 200, func(_ *api, s scene) request {
		return request{"/api/questions/" + s.question, questionOn(s.connection, "SELECT 1", "version", 1)}
	}},
	"GET /api/dashboards":      {server.SignedIn, "", 200, at("/api/dashboards", nil)},
	"GET /api/dashboards/{id}": {server.SignedIn, "", 200, at("/api/dashboards/{dashboard}", nil)},
	// Adding a question needs access to its data.
	"POST /api/dashboards": {server.Editor, access.View, 201, func(_ *api, s scene) request {
		return request{"/api/dashboards", object{"name": "New", "cards": []object{cardFor(s.question)}}}
	}},
	"PUT /api/dashboards/{id}": {server.Editor, access.View, 200, func(_ *api, s scene) request {
		return request{"/api/dashboards/" + s.dashboard, object{"name": "New", "version": 1, "cards": []object{cardFor(s.question)}}}
	}},
	"POST /api/dashboards/{id}/copy":                {server.Editor, "", 201, at("/api/dashboards/{dashboard}/copy", object{"name": "Copy", "folder_id": library.Personal})},
	"DELETE /api/dashboards/{id}":                   {server.Editor, "", 204, at("/api/dashboards/{dashboard}", nil)},
	"POST /api/dashboards/{id}/cards/{card_id}/run": {server.SignedIn, access.View, 200, at("/api/dashboards/{dashboard}/cards/{card}/run", object{})},
	"GET /api/events":                               {server.SignedIn, "", 200, at("/api/events", nil)},
	"POST /api/events":                              {server.Editor, "", 422, at("/api/events", object{"name": ""})},
	"PUT /api/events/{id}":                          {server.Editor, "", 404, at("/api/events/{session}", object{"name": "New", "day": "2026-03-12"})},
	"DELETE /api/events/{id}":                       {server.Editor, "", 404, at("/api/events/{session}", nil)},
	"POST /api/event-questions":                     {server.Editor, "", 422, at("/api/event-questions", object{})},
	"PUT /api/event-questions/{id}":                 {server.Editor, "", 422, at("/api/event-questions/{session}", object{})},
	"DELETE /api/event-questions/{id}":              {server.Editor, "", 404, at("/api/event-questions/{session}", nil)},
	"POST /api/event-questions/{id}/run":            {server.SignedIn, "", 404, at("/api/event-questions/{session}/run", object{})},
	"GET /api/folders":                              {server.SignedIn, "", 200, at("/api/folders", nil)},
	"POST /api/folders":                             {server.Editor, "", 422, at("/api/folders", object{"name": ""})},
	"PATCH /api/folders/{id}":                       {server.Editor, "", 404, at("/api/folders/{session}", object{})},
	"GET /api/folders/{id}/usage":                   {server.Editor, "", 404, at("/api/folders/{session}/usage", nil)},
	"DELETE /api/folders/{id}":                      {server.Editor, "", 404, at("/api/folders/{session}", nil)},
	"POST /api/library/move":                        {server.Editor, access.SQL, 204, withQuestion("/api/library/move", object{"folder_id": library.Top})},
	// Whose it is counts too: see TestTakingOver.
	"POST /api/library/transfer":                          {server.Editor, "", 422, withQuestion("/api/library/transfer", object{"owner_id": "x"})},
	"GET /api/library/owners":                             {server.Editor, "", 200, at("/api/library/owners", nil)},
	"GET /api/library/private":                            {server.Administrator, "", 200, at("/api/library/private", nil)},
	"GET /api/questions/{id}/versions":                    {server.Editor, access.SQL, 200, at("/api/questions/{question}/versions", nil)},
	"POST /api/questions/{id}/versions/{version}/restore": {server.Editor, access.SQL, 200, restored(questionOn)},
	"GET /api/dashboards/{id}/versions":                   {server.Editor, "", 200, at("/api/dashboards/{dashboard}/versions", nil)},
	"POST /api/dashboards/{id}/versions/{version}/restore": {server.Editor, "", 200, func(a *api, s scene) request {
		path := "/api/dashboards/" + s.dashboard
		a.admin.send("PUT", path, object{"name": "New", "version": 1, "cards": []object{}}).want(http.StatusOK)
		return request{path + "/versions/1/restore", object{"version": 2}}
	}},
	"GET /api/questions/{id}/usage":      {server.SignedIn, access.View, 200, at("/api/questions/{question}/usage", nil)},
	"GET /api/dashboards/{id}/audience":  {server.Editor, "", 200, at("/api/dashboards/{dashboard}/audience", nil)},
	"GET /api/dashboards/{id}/usage":     {server.SignedIn, "", 200, at("/api/dashboards/{dashboard}/usage", nil)},
	"GET /api/library/archive":           {server.Editor, "", 200, at("/api/library/archive", nil)},
	"POST /api/library/archive":          {server.Editor, access.SQL, 204, withQuestion("/api/library/archive", object{})},
	"POST /api/library/move/preview":     {server.Editor, "", 422, at("/api/library/move/preview", object{"items": []object{}})},
	"POST /api/library/transfer/preview": {server.Editor, "", 422, at("/api/library/transfer/preview", object{"items": []object{}})},
	// It is not in the archive.
	"POST /api/library/restore": {server.Editor, "", 404, withQuestion("/api/library/restore", object{})},
	"POST /api/library/delete":  {server.Editor, "", 404, withQuestion("/api/library/delete", object{})},
	"POST /api/library/favourite": {server.SignedIn, access.View, 204, func(_ *api, s scene) request {
		return request{"/api/library/favourite", with(ref("question", s.question), "favourite", true)}
	}},
	"GET /api/library/search":              {server.SignedIn, "", 200, at("/api/library/search?q=a", nil)},
	"GET /api/library/items":               {server.SignedIn, "", 200, at("/api/library/items?q=a", nil)},
	"GET /api/library/facets":              {server.SignedIn, "", 200, at("/api/library/facets", nil)},
	"POST /api/tags/rename":                {server.Administrator, "", 404, at("/api/tags/rename", object{"from": "a", "to": "b"})},
	"GET /api/executions":                  {server.SignedIn, "", 200, at("/api/executions", nil)},
	"GET /api/executions/all":              {server.Administrator, "", 200, at("/api/executions/all", nil)},
	"GET /api/audit-events":                {server.Administrator, "", 200, at("/api/audit-events", nil)},
	"GET /api/first-steps":                 {server.Administrator, "", 200, at("/api/first-steps", nil)},
	"GET /api/deliveries":                  {server.Administrator, "", 200, at("/api/deliveries", nil)},
	"GET /api/email":                       {server.Administrator, "", 200, at("/api/email", nil)},
	"POST /api/email/test":                 {server.Administrator, "", 409, at("/api/email/test", nil)},
	"GET /api/sql-help":                    {server.Administrator, "", 200, at("/api/sql-help", nil)},
	"PUT /api/sql-help":                    {server.Administrator, "", 422, at("/api/sql-help", object{})},
	"DELETE /api/sql-help":                 {server.Administrator, "", 204, at("/api/sql-help", nil)},
	"POST /api/sql-help/test":              {server.Administrator, "", 409, at("/api/sql-help/test", object{})},
	"GET /api/slack":                       {server.Administrator, "", 200, at("/api/slack", nil)},
	"PUT /api/slack":                       {server.Administrator, "", 409, at("/api/slack", object{"method": "webhook", "secret": slackWebhook})},
	"DELETE /api/slack":                    {server.Administrator, "", 204, at("/api/slack", nil)},
	"POST /api/slack/test":                 {server.Administrator, "", 409, at("/api/slack/test", object{})},
	"GET /api/slack/channels":              {server.SignedIn, "", 200, at("/api/slack/channels", nil)},
	"GET /api/webhooks":                    {server.Administrator, "", 200, at("/api/webhooks", nil)},
	"POST /api/webhooks":                   {server.Administrator, "", 409, at("/api/webhooks", hook("Stock"))},
	"PUT /api/webhooks/{id}":               {server.Administrator, "", 404, at("/api/webhooks/00000000-0000-0000-0000-000000000000", object{})},
	"DELETE /api/webhooks/{id}":            {server.Administrator, "", 404, at("/api/webhooks/00000000-0000-0000-0000-000000000000", nil)},
	"POST /api/webhooks/test":              {server.Administrator, "", 409, at("/api/webhooks/test", object{"channel": "webhook", "name": "Stock"})},
	"GET /api/webhooks/names":              {server.SignedIn, "", 200, at("/api/webhooks/names", nil)},
	"GET /api/schedules":                   {server.Administrator, "", 200, at("/api/schedules", nil)},
	"GET /api/schedule-runs":               {server.Administrator, "", 200, at("/api/schedule-runs", nil)},
	"POST /api/schedules/{id}/pause":       {server.Administrator, "", 204, at("/api/schedules/{schedule}/pause", nil)},
	"GET /api/questions/{id}/schedule":     {server.SignedIn, access.View, 200, at("/api/questions/{question}/schedule", nil)},
	"PUT /api/questions/{id}/schedule":     {server.Editor, access.SQL, 200, at("/api/questions/{question}/schedule", daily)},
	"DELETE /api/questions/{id}/schedule":  {server.Editor, access.SQL, 204, at("/api/questions/{question}/schedule", nil)},
	"POST /api/schedules/{id}/resume":      {server.Administrator, "", 204, at("/api/schedules/{schedule}/resume", nil)},
	"PUT /api/schedules/{id}/owner":        {server.Administrator, "", 422, at("/api/schedules/{schedule}/owner", object{})},
	"GET /api/alerts":                      {server.SignedIn, "", 200, at("/api/alerts", nil)},
	"GET /api/alerts/all":                  {server.Administrator, "", 200, at("/api/alerts/all", nil)},
	"GET /api/questions/{id}/alerts":       {server.SignedIn, access.View, 200, at("/api/questions/{question}/alerts", nil)},
	"POST /api/questions/{id}/alerts":      {server.SignedIn, access.View, 201, at("/api/questions/{question}/alerts", returnsRows)},
	"POST /api/questions/{id}/alerts/test": {server.SignedIn, access.View, 200, at("/api/questions/{question}/alerts/test", object{"condition": object{"kind": "rows"}})},
	// Someone else's, which only administrators see: see TestAlertsBelongToTheirOwner.
	"GET /api/alerts/{id}":             {server.SignedIn, "", 404, at("/api/alerts/{session}", nil)},
	"GET /api/alerts/{id}/checks":      {server.SignedIn, "", 404, at("/api/alerts/{session}/checks", nil)},
	"PUT /api/alerts/{id}":             {server.SignedIn, "", 404, at("/api/alerts/{session}", returnsRows)},
	"DELETE /api/alerts/{id}":          {server.SignedIn, "", 404, at("/api/alerts/{session}", nil)},
	"POST /api/alerts/{id}/mute":       {server.SignedIn, "", 404, at("/api/alerts/{session}/mute", object{"until": nil})},
	"POST /api/alerts/{id}/pause":      {server.SignedIn, "", 404, at("/api/alerts/{session}/pause", nil)},
	"POST /api/alerts/{id}/resume":     {server.SignedIn, "", 404, at("/api/alerts/{session}/resume", nil)},
	"GET /api/reports":                 {server.SignedIn, "", 200, at("/api/reports", nil)},
	"GET /api/reports/all":             {server.Administrator, "", 200, at("/api/reports/all", nil)},
	"GET /api/dashboards/{id}/reports": {server.SignedIn, "", 200, at("/api/dashboards/{dashboard}/reports", nil)},
	// There is no email here. What a dashboard may not send is in TestReportsAreRefused.
	"POST /api/dashboards/{id}/reports":      {server.SignedIn, "", 409, at("/api/dashboards/{dashboard}/reports", weekly())},
	"POST /api/dashboards/{id}/reports/test": {server.SignedIn, "", 409, at("/api/dashboards/{dashboard}/reports/test", weekly())},
	"POST /api/dashboards/{id}/reports/preview": {server.SignedIn, "", 200, func(a *api, _ scene) request {
		board := a.dashboard(object{"kind": "text", "body": "Text", "x": 0, "y": 0, "width": 6, "height": 4})
		return request{"/api/dashboards/" + board["id"].(string) + "/reports/preview", weekly()}
	}},
	"GET /api/reports/{id}":           {server.SignedIn, "", 404, at("/api/reports/{session}", nil)},
	"GET /api/reports/{id}/runs":      {server.SignedIn, "", 404, at("/api/reports/{session}/runs", nil)},
	"PUT /api/reports/{id}":           {server.SignedIn, "", 409, at("/api/reports/{session}", weekly())},
	"DELETE /api/reports/{id}":        {server.SignedIn, "", 404, at("/api/reports/{session}", nil)},
	"POST /api/reports/{id}/pause":    {server.SignedIn, "", 404, at("/api/reports/{session}/pause", nil)},
	"POST /api/reports/{id}/resume":   {server.SignedIn, "", 404, at("/api/reports/{session}/resume", nil)},
	"GET /api/account/themes":         {server.SignedIn, "", 200, at("/api/account/themes", nil)},
	"POST /api/account/themes":        {server.SignedIn, "", 422, at("/api/account/themes", object{})},
	"PUT /api/account/themes/chosen":  {server.SignedIn, "", 422, at("/api/account/themes/chosen", object{})},
	"PUT /api/account/themes/{id}":    {server.SignedIn, "", 404, at("/api/account/themes/{session}", themeDocument("Sea"))},
	"DELETE /api/account/themes/{id}": {server.SignedIn, "", 404, at("/api/account/themes/{session}", nil)},
	"GET /api/account/tokens":         {server.SignedIn, "", 200, at("/api/account/tokens", nil)},
	"POST /api/account/tokens":        {server.SignedIn, "", 422, at("/api/account/tokens", object{})},
	"DELETE /api/account/tokens/{id}": {server.SignedIn, "", 404, at("/api/account/tokens/{session}", nil)},
	"GET /api/tokens":                 {server.Administrator, "", 200, at("/api/tokens", nil)},
	"POST /api/tokens":                {server.Administrator, "", 422, at("/api/tokens", object{})},
	"DELETE /api/tokens/{id}":         {server.Administrator, "", 404, at("/api/tokens/{session}", nil)},
	"GET /api/api-settings":           {server.Administrator, "", 200, at("/api/api-settings", nil)},
	"PUT /api/api-settings":           {server.Administrator, "", 200, at("/api/api-settings", object{"mcp": false})},
	// Nobody can connect an application here. What happens if somebody can is in api_applications_integration_test.go.
	"GET /.well-known/oauth-protected-resource/api/mcp": {server.Public, "", 404, at("/.well-known/oauth-protected-resource/api/mcp", nil)},
	"GET /.well-known/oauth-authorization-server":       {server.Public, "", 404, at("/.well-known/oauth-authorization-server", nil)},
	"POST /api/oauth/check":                             {server.SignedIn, "", 403, at("/api/oauth/check", object{"query": "a=b"})},
	"POST /api/oauth/agree":                             {server.SignedIn, "", 403, at("/api/oauth/agree", object{"query": "a=b"})},
	"POST /api/oauth/token":                             {server.Public, "", 415, at("/api/oauth/token", object{})},
	// One that has ended, because who may cancel depends on whose it is: see TestCancel.
	"POST /api/executions/{id}/cancel": {server.SignedIn, "", 404, at("/api/executions/{execution}/cancel", nil)},
}

// builderPolicies are for the same routes when the question was built and not written.
// Those that are not here do not depend on that.
var builderPolicies = map[string]policy{
	"GET /api/questions/{id}":             policies["GET /api/questions/{id}"],
	"POST /api/questions/{id}/run":        policies["POST /api/questions/{id}/run"],
	"POST /api/questions/{id}/export":     policies["POST /api/questions/{id}/export"],
	"GET /api/questions/{id}/schedule":    policies["GET /api/questions/{id}/schedule"],
	"PUT /api/questions/{id}/schedule":    {server.Editor, access.Explore, 200, at("/api/questions/{question}/schedule", daily)},
	"DELETE /api/questions/{id}/schedule": {server.Editor, access.Explore, 204, at("/api/questions/{question}/schedule", nil)},
	"DELETE /api/questions/{id}":          {server.Editor, access.Explore, 204, at("/api/questions/{question}", nil)},
	"POST /api/questions":                 {server.Editor, access.Explore, 201, func(_ *api, s scene) request { return request{"/api/questions", builtOn(s.connection, countItems)} }},
	"PUT /api/questions/{id}": {server.Editor, access.Explore, 200, func(_ *api, s scene) request {
		return request{"/api/questions/" + s.question, builtOn(s.connection, countItems, "version", 1)}
	}},
	"GET /api/questions/{id}/versions":                    {server.Editor, access.Explore, 200, at("/api/questions/{question}/versions", nil)},
	"POST /api/questions/{id}/versions/{version}/restore": {server.Editor, access.Explore, 200, restored(countOn)},
	"POST /api/library/archive":                           {server.Editor, access.Explore, 204, withQuestion("/api/library/archive", object{})},
	"POST /api/library/move":                              {server.Editor, access.Explore, 204, withQuestion("/api/library/move", object{"folder_id": library.Top})},
	"POST /api/dashboards":                                policies["POST /api/dashboards"],
	"POST /api/dashboards/{id}/cards/{card_id}/run":       policies["POST /api/dashboards/{id}/cards/{card_id}/run"],
}

// want is the status that a person must get.
func (p policy) want(role server.Role, level access.Level) int {
	rank := map[server.Role]server.Access{"": server.Public, server.RoleViewer: server.SignedIn, server.RoleEditor: server.Editor, server.RoleAdministrator: server.Administrator}
	switch {
	case p.role == server.Public || p.role == server.PublicLink || p.role == server.Secret:
		return p.allowed
	case role == "":
		return http.StatusUnauthorized
	case rank[role] < p.role:
		return http.StatusForbidden
	case p.level == "" || level.Allows(p.level):
		return p.allowed
	case level == access.None:
		return http.StatusNotFound
	}
	return http.StatusForbidden
}

func TestEveryRouteForEveryone(t *testing.T) {
	t.Parallel()
	routes := map[string]bool{}
	for _, route := range newAPI(t).modules.routes() {
		name := route.Method + " " + route.Path
		if len(route.Scopes) > 0 {
			continue // For tokens only: see TestEveryRouteForTokens.
		}
		routes[name] = true
		if p, ok := policies[name]; !ok {
			t.Errorf("%s is not in the table of this test", name)
		} else if p.role != route.Access {
			t.Errorf("%s declares access %d, want %d", name, route.Access, p.role)
		}
	}
	people := []struct {
		name string
		role server.Role
		// grant is empty for the default of the connection, which is none.
		grant, level access.Level
	}{
		{"nobody", "", "", access.None},
		{"administrator", server.RoleAdministrator, "", access.SQL},
		{"administrator with a grant of none", server.RoleAdministrator, access.None, access.SQL},
		{"editor", server.RoleEditor, "", access.None},
		{"editor with view", server.RoleEditor, access.View, access.View},
		{"editor with explore", server.RoleEditor, access.Explore, access.Explore},
		{"editor with sql", server.RoleEditor, access.SQL, access.SQL},
		{"viewer", server.RoleViewer, "", access.None},
		{"viewer with view", server.RoleViewer, access.View, access.View},
		{"viewer with sql", server.RoleViewer, access.SQL, access.View},
	}
	type variant struct {
		name  string
		p     policy
		scene func(*api) scene
	}
	var variants []variant
	for name, p := range policies {
		if !routes[name] {
			t.Errorf("%s does not exist", name)
			continue
		}
		variants = append(variants, variant{name, p, (*api).scene})
	}
	for name, p := range builderPolicies {
		variants = append(variants, variant{name + " of a built question", p, (*api).builderScene})
	}
	slices.SortFunc(variants, func(a, b variant) int { return strings.Compare(a.name, b.name) }) // Each part always has the same ones.
	// One after the other, they take longer than any other test, and each has to look at what those before it left. So there
	// are several servers, each with a database of its own.
	const parts = 4
	check := func(t *testing.T, a *api, v variant) {
		p := v.p
		method, _, _ := strings.Cut(v.name, " ")
		t.Run(v.name, func(t *testing.T) {
			for _, person := range people {
				s := v.scene(a)
				who := a.nobody()
				if person.role != "" {
					who = a.person("Someone", person.role)
				}
				if person.grant != "" {
					a.grant(s.connection, who, person.grant)
				}
				request := p.request(a, s)
				got := who.send(method, request.path, request.body)
				if want := p.want(person.role, person.level); got.status != want {
					t.Errorf("%s gets %d, want %d: %s", person.name, got.status, want, got.body)
				}
				// A stream reports failures after its status.
				if got.status == http.StatusOK && strings.HasSuffix(request.path, "/run") && !strings.Contains(got.body, `"row_count":1,`) {
					t.Errorf("%s: %s", person.name, got.body)
				}
			}

			if p.role == server.PublicLink || p.role == server.Secret {
				return // Nobody looks at who is signed in.
			}
			// A request that names its user is done for nobody else, also where nobody is identified.
			s := v.scene(a)
			who, request := a.person("Someone", server.RoleAdministrator), p.request(a, s)
			who.meant = s.other.id
			if refused := who.send(method, request.path, request.body); strings.HasSuffix(request.path, "/saml/acs") {
				refused.want(http.StatusConflict) // Its refusals are pages.
			} else {
				refused.wantError(http.StatusConflict, "other_user")
			}
			who.meant = who.id
			if got := who.send(method, request.path, request.body); got.status != p.allowed {
				t.Errorf("the named user gets %d, want %d: %s", got.status, p.allowed, got.body)
			}
			who = a.nobody()
			who.meant = s.other.id
			if got, want := who.send(method, request.path, request.body), p.want("", access.None); got.status != want {
				t.Errorf("without a session the named user gets %d, want %d: %s", got.status, want, got.body)
			}
		})
	}
	for part := range parts {
		t.Run(fmt.Sprintf("part %d", part+1), func(t *testing.T) {
			t.Parallel()
			a := newAPI(t)
			a.createItems()
			for i := part; i < len(variants); i += parts {
				check(t, a, variants[i])
			}
		})
	}
}

func (a *api) nobody() *person { return &person{a: a} }

func (a *api) scene() scene {
	a.t.Helper()
	return a.sceneWith(func(connection string) object { return questionOn(connection, "SELECT 1") })
}

func (a *api) builderScene() scene {
	a.t.Helper()
	return a.sceneWith(func(connection string) object { return builtOn(connection, countItems) })
}

func (a *api) sceneWith(question func(connection string) object) scene {
	a.t.Helper()
	s := scene{connection: a.connection(), other: a.person("Other", server.RoleEditor)}
	a.grant(s.connection, s.other, access.SQL)
	s.question = a.admin.send("POST", "/api/questions", question(s.connection)).want(http.StatusCreated).id()
	dashboard := a.dashboard(cardFor(s.question))
	s.dashboard, s.card = dashboard["id"].(string), cardsOf(dashboard)[0]["id"].(string)
	s.execution = scan[string](a.t, a.metadata, `INSERT INTO plotgres.executions (id, user_id, connection_id, kind, sql, status)
		VALUES (gen_random_uuid(), $1, $2, 'sql', 'SELECT 1', 'interrupted') RETURNING id::text`, s.other.id, s.connection)
	s.schedule = scan[string](a.t, a.metadata, `INSERT INTO plotgres.schedules (kind, owner_id, frequency, interval_minutes, next_run_at, due_at)
		VALUES ('test', $1, 'interval', 60, now(), now()) RETURNING id::text`, s.other.id)
	s.session = scan[string](a.t, a.metadata, "SELECT id::text FROM plotgres.sessions WHERE user_id = $1", s.other.id)
	return s
}

// What is missing and what is hidden must not be distinguishable.
func TestHiddenLooksMissing(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	s := a.scene()
	editor := a.person("Editor", server.RoleEditor)
	const missing = "00000000-0000-4000-8000-000000000000"
	strip := func(r answer) string {
		failure := r.decode()["error"].(object)
		delete(failure, "request_id")
		return http.StatusText(r.status) + failure["code"].(string) + failure["message"].(string)
	}
	for _, test := range []struct{ method, path, hidden string }{
		{"GET", "/api/connections/ID", s.connection},
		{"POST", "/api/connections/ID/run", s.connection},
		{"GET", "/api/connections/ID/schema", s.connection},
		{"POST", "/api/connections/ID/preview", s.connection},
		{"POST", "/api/connections/ID/builder/compile", s.connection},
		{"GET", "/api/questions/ID", s.question},
		{"PUT", "/api/questions/ID", s.question},
		{"DELETE", "/api/questions/ID", s.question},
		{"POST", "/api/questions/ID/run", s.question},
		{"GET", "/api/questions/ID/alerts", s.question},
		{"POST", "/api/questions/ID/alerts/test", s.question},
		{"POST", "/api/dashboards/" + s.dashboard + "/cards/ID/run", s.card},
	} {
		send := func(id string) answer {
			var body any = object{}
			if strings.HasSuffix(test.path, "ID/run") && strings.Contains(test.path, "connections") {
				body = object{"sql": "SELECT 1"}
			} else if strings.HasSuffix(test.path, "/builder/compile") {
				body = object{"definition": countItems}
			} else if test.method == "PUT" {
				body = questionOn(s.connection, "SELECT 1", "version", 1)
			}
			return editor.send(test.method, strings.Replace(test.path, "ID", id, 1), body).want(http.StatusNotFound)
		}
		if hidden, missing := strip(send(test.hidden)), strip(send(missing)); hidden != missing {
			t.Errorf("%s %s: hidden %q, missing %q", test.method, test.path, hidden, missing)
		}
		if malformed := strip(send("x")); malformed != strip(send(missing)) {
			t.Errorf("%s %s: malformed %q", test.method, test.path, malformed)
		}
	}
	// Without a level the lists do not contain it either.
	for path, key := range map[string]string{"/api/connections": "connections", "/api/questions": "questions"} {
		if got := editor.send("GET", path, nil).decode()[key].([]any); len(got) != 0 {
			t.Errorf("%s = %v", path, got)
		}
	}
}

func TestGrantsApplyToTheNextRequest(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	editor := a.person("Editor", server.RoleEditor)
	a.grant(connection, editor, access.SQL)

	running := editor.start(t.Context(), "POST", "/api/connections/"+connection+"/run", object{"sql": "SELECT pg_sleep(1.5)"})
	a.awaitActive(1)
	a.grant(connection, editor, access.View)
	editor.send("POST", "/api/connections/"+connection+"/run", object{"sql": "SELECT 1"}).wantError(http.StatusForbidden, "forbidden")
	a.admin.send("DELETE", "/api/connections/"+connection+"/grants/"+editor.id, nil).want(http.StatusNoContent)
	editor.send("POST", "/api/connections/"+connection+"/run", object{"sql": "SELECT 1"}).wantError(http.StatusNotFound, "not_found")
	// What was allowed when it started still ends normally, but is not shown again.
	if r := parse(t, readAll(t, running)); r.failure() != nil || len(r.rows) != 1 {
		t.Errorf("the running query: %v", r.last)
	}
	entry := editor.history("/api/executions")[0]
	if entry["status"] != "succeeded" || entry["sql"] != nil || entry["connection"] != nil || entry["row_count"] != nil || entry["duration_ms"] == nil {
		t.Errorf("history = %v", entry)
	}

	a.admin.send("PUT", "/api/connections/"+connection, with(a.settings, "default_access", "sql")).want(http.StatusOK)
	editor.run(connection, "SELECT 1")
	if entry := editor.history("/api/executions")[1]; entry["sql"] != "SELECT pg_sleep(1.5)" {
		t.Errorf("history = %v", entry)
	}
	if _, err := a.metadata.Exec(t.Context(), "UPDATE plotgres.users SET role = 'viewer' WHERE id = $1", editor.id); err != nil {
		t.Fatal(err)
	}
	editor.send("POST", "/api/connections/"+connection+"/run", object{"sql": "SELECT 1"}).wantError(http.StatusForbidden, "forbidden")
}

func TestConnectionsOfAUser(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	byDefault := map[string]string{}
	for _, level := range []string{"none", "sql", "view"} {
		created := a.admin.send("POST", "/api/connections", with(with(a.settings, "name", "Default "+level), "default_access", level)).want(http.StatusCreated)
		byDefault[level] = created.decode()["id"].(string)
	}
	viewer, editor := a.person("Viewer", server.RoleViewer), a.person("Editor", server.RoleEditor)
	a.grant(byDefault["none"], editor, access.SQL)
	a.grant(byDefault["view"], editor, access.None)

	for _, test := range []struct {
		who  *person
		want string
	}{
		// In the order of their names: the grant, and what follows from all of it.
		{editor, "Default none: sql sql, Default sql: <nil> sql, Default view: none none"},
		{viewer, "Default none: <nil> none, Default sql: <nil> view, Default view: <nil> view"},
		{a.admin, "Default none: <nil> sql, Default sql: <nil> sql, Default view: <nil> sql"},
	} {
		var got []string
		for _, item := range a.admin.send("GET", "/api/users/"+test.who.id+"/connections", nil).want(http.StatusOK).decode()["connections"].([]any) {
			c := item.(object)
			if c["id"] != byDefault[c["default_access"].(string)] || len(c) != 6 || len(c["groups"].([]any)) != 0 {
				t.Errorf("connection = %v", c)
			}
			got = append(got, fmt.Sprintf("%v: %v %v", c["name"], c["grant"], c["access"]))
		}
		if got := strings.Join(got, ", "); got != test.want {
			t.Errorf("%s: %s, want %s", test.who.email, got, test.want)
		}
	}
	for _, id := range []string{"00000000-0000-4000-8000-000000000000", "x"} {
		a.admin.send("GET", "/api/users/"+id+"/connections", nil).wantError(http.StatusNotFound, "not_found")
	}
}

// Someone who signs in through a provider has no password.
func TestAnAdministratorNeedsNoPassword(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	admin, user := a.person("NoPassword", server.RoleAdministrator), a.person("User", server.RoleEditor)
	if _, err := a.metadata.Exec(t.Context(), "UPDATE plotgres.users SET password_hash = NULL WHERE id = $1", admin.id); err != nil {
		t.Fatal(err)
	}
	id := admin.send("POST", "/api/connections", with(a.settings, "name", "Mine")).want(http.StatusCreated).id()
	if got := admin.send("PUT", "/api/connections/"+id+"/grants/"+user.id, object{"access": "view"}); got.status >= 300 {
		t.Errorf("a grant: %d", got.status)
	}
}

// A request that was accepted before its administrator lost the role or the session
// must not change a connection, or who may use it, afterwards.
func TestConnectionChangesOfAFormerAdministrator(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	other := connectLike(t, a.metadata)
	const state = `SELECT coalesce(string_agg(concat_ws(' ', c.id, c.name, g.access), ', ' ORDER BY c.id), '')
		FROM plotgres.connections c LEFT JOIN plotgres.connection_grants g ON g.connection_id = c.id`
	changed := with(a.settings, "name", "Changed")
	for _, end := range []struct {
		sql    string
		status int
		code   string
	}{
		{"UPDATE plotgres.users SET role = 'viewer' WHERE id = $1", http.StatusForbidden, "forbidden"},
		// As whoever ends sessions does, with the user locked first.
		{`WITH locked AS MATERIALIZED (SELECT id FROM plotgres.users WHERE id = $1 FOR UPDATE)
			DELETE FROM plotgres.sessions WHERE user_id IN (SELECT id FROM locked)`, http.StatusUnauthorized, "sign_in_required"},
	} {
		for _, change := range []struct {
			method, path string
			body         any
		}{
			{http.MethodPost, "/api/connections", changed},
			{http.MethodPut, "/api/connections/{connection}", changed},
			{http.MethodDelete, "/api/connections/{connection}", nil},
			{http.MethodPut, "/api/connections/{connection}/grants/{user}", object{"access": "sql"}},
			{http.MethodDelete, "/api/connections/{connection}/grants/{user}", nil},
		} {
			connection, former, user := a.connection(), a.person("Former", server.RoleAdministrator), a.person("User", server.RoleEditor)
			a.grant(connection, user, access.View)
			before := scan[string](t, a.metadata, state)
			tx, err := other.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(t.Context(), end.sql, former.id); err != nil {
				t.Fatal(err)
			}
			path := strings.NewReplacer("{connection}", connection, "{user}", user.id).Replace(change.path)
			done := make(chan answer, 1)
			go func() { done <- former.send(change.method, path, change.body) }()
			a.await("an answer or a wait for the lock", func() bool {
				return len(done) > 0 || scan[bool](t, a.metadata, `SELECT EXISTS (SELECT FROM pg_stat_activity
					WHERE datname = current_database() AND wait_event_type = 'Lock')`)
			})
			if err := tx.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}
			(<-done).wantError(end.status, end.code)
			if after := scan[string](t, a.metadata, state); after != before {
				t.Errorf("%s %s after %q changed %s to %s", change.method, change.path, end.code, before, after)
			}
		}
	}
}

func connectLike(t *testing.T, conn *pgx.Conn) *pgx.Conn {
	t.Helper()
	// With the name of the schema, unlike the address alone.
	another, err := pgx.ConnectConfig(t.Context(), conn.Config())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = another.Close(context.Background()) })
	return another
}
