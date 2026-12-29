//go:build integration

package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/testdb"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

// Every address that leaves Plotgres has its path, and what comes in is found below it. The other tests can run below a path
// too, see PLOTGRES_TEST_PATH in docs/development.md. This one always does.
func TestBelowAPath(t *testing.T) {
	t.Parallel()
	const where = "https://example.com/team/analytics"
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, publicLinksOn, embeddingOn, tokensOn, withMail(mail), func(c *config.Config) {
		c.PublicAddress = address.MustParse(where)
		c.SignIn.Providers = []config.OpenIDProvider{{ID: config.Google, Name: "Google", ClientID: "a", ClientSecret: config.NewSecret([]byte("b")), AllowedDomains: []string{"example.com"}}}
	})
	host := *a
	host.url = a.hostURL
	connection := a.connection()
	question := a.question(connection, "SELECT 1 AS n")
	board := a.dashboard(cardFor(question))
	id := board["id"].(string)

	// The cookie of a session goes to nothing else on the host, and works.
	a.admin.send("POST", "/api/users", object{"email": "bo@example.com", "name": "Bo", "role": "viewer", "password": "a password of a person"}).want(http.StatusCreated)
	signedIn, got := a.signIn("bo@example.com", "a password of a person", "")
	if cookie := got.want(http.StatusOK).header.Get("Set-Cookie"); !strings.HasPrefix(cookie, "__Secure-plotgres_session=") || !strings.Contains(cookie, "; Path=/team/analytics; ") || !strings.Contains(cookie, "; Secure") {
		t.Errorf("Set-Cookie = %s", cookie)
	}
	signedIn.send("GET", "/api/account", nil).want(http.StatusOK)

	// Nothing is at the root of the host, whoever asks.
	for _, path := range []string{"/api/account", "/api/dashboards/" + id, "/api/v1/questions", "/api/public/dashboard", "/embed", "/shared", "/"} {
		a.admin.at(&host).send("GET", path, nil).wantError(http.StatusNotFound, "not_found")
	}
	host.nobody().send("GET", "/healthz", nil).want(http.StatusOK)

	// Email.
	a.work()
	a.admin.send("POST", "/api/email/test", nil).want(http.StatusNoContent)
	a.nobody().send("POST", "/api/password-reset", object{"email": "bo@example.com"}).want(http.StatusNoContent)
	a.await("two messages", func() bool { return len(mail.Messages()) >= 2 })
	wantTexts(t, "the test", readable(t, mail.Messages()[0]), []string{"This is a test from Plotgres at " + where + "."}, nil)
	wantTexts(t, "the email with a link", readable(t, mail.Messages()[1]), []string{where + "/choose-password#"}, []string{"https://example.com/choose-password"})

	// What has to be registered at a provider.
	settings := a.admin.send("GET", "/api/sign-in/settings", nil).want(http.StatusOK).body
	if !strings.Contains(settings, `"`+where+`/sign-in/google/callback"`) {
		t.Errorf("settings = %s", settings)
	}

	// Public links and embeds.
	visitor, _ := a.admin.share(id, object{})
	dashboard, cards := visitor.cards()
	visitor.run(dashboard, cards[0], object{}).want(http.StatusOK)
	visitor.a = &host
	visitor.open().want(http.StatusNotFound)

	// The API, files and the MCP server.
	token := a.admin.issue("All", append([]string{"files:write", "admin:read"}, allScopes...)...)
	if q := token.send("GET", "/api/v1/questions/"+question, nil).want(http.StatusOK).decode(); q["url"] != where+"/questions/"+question {
		t.Errorf("url = %v", q["url"])
	}
	if about := token.send("GET", "/api/v1/openapi.json", nil).want(http.StatusOK).decode(); about["servers"].([]any)[0].(object)["url"] != "/team/analytics/api/v1" {
		t.Errorf("servers = %v", about["servers"])
	}
	token.header = map[string]string{"Origin": "https://example.com"}
	token.send("GET", "/api/v1/questions", nil).want(http.StatusOK)
	token.header = map[string]string{"Origin": "https://other.example.com"}
	token.send("GET", "/api/v1/questions", nil).wantError(http.StatusForbidden, "cross_origin")
	token.header = nil
	directory := t.TempDir()
	token.must("export", directory)
	if files := contentsOf(t, directory); len(files) < 3 {
		t.Errorf("exported %d files", len(files))
	}
	token.must("apply", "--dry-run", directory)
	if got := token.tool("get_dashboard", object{"id": id}); got.failed || !strings.Contains(got.text, where+"/dashboards/"+id) {
		t.Errorf("the tool answers %+v", got)
	}

	// Programs that send events.
	_, secret := a.admin.eventAddress("Deployments", library.Top)
	a.program(secret).send("POST", "/api/incoming-events", object{"name": "Release"}).want(http.StatusNoContent)
	(&person{a: a}).send("POST", "/api/incoming-events/"+secret, object{"name": "Another"}).want(http.StatusNoContent)
}

func TestCommandsBelowAPath(t *testing.T) {
	usual := environment(t, testdb.New(t))
	getenv := func(name string) string {
		if name == "PLOTGRES_PUBLIC_URL" {
			return "https://example.com/analytics/"
		}
		return usual(name)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	status, stopped := startWith(ctx, t, getenv, io.Discard)
	awaitReady(t, status) // At the root of the host.
	if got := status("/analytics/readyz"); got != http.StatusOK {
		t.Errorf("/analytics/readyz = %d", got)
	}
	if err := healthcheck(t.Context(), getenv); err != nil {
		t.Errorf("healthcheck: %v", err)
	}
	conn := testdb.Connect(t, usual("PLOTGRES_DATABASE_URL"), testdb.Schema())
	if _, err := conn.Exec(t.Context(), `INSERT INTO plotgres.users (email, name, role, password_hash) VALUES ('ada@example.com', 'Ada', 'administrator', '$argon2id$none')`); err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	if err := run(t.Context(), []string{"password-link", "ada@example.com"}, getenv, &output, io.Discard); err != nil || !strings.HasPrefix(output.String(), "https://example.com/analytics/choose-password#") {
		t.Errorf("%q, %v", output.String(), err)
	}
	stop()
	if err := <-stopped; err != nil {
		t.Error(err)
	}
}
