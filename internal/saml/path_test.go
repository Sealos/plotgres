package saml

import (
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/server"
)

// The browser comes to these pages from the provider, so they have no web app that knows the path.
func TestPagesKnowThePath(t *testing.T) {
	refused := &server.APIError{Message: "No <b>"}
	root, below := &Service{public: address.MustParse("https://example.com")}, &Service{public: address.MustParse("https://example.com/analytics")}
	for page, want := range map[string][]string{
		root.answerPage("a", "{path}"):   {`<html lang="en">`, `<script src="/api/sign-in/saml/continue.js">`, `name="state" value="{path}"`},
		below.answerPage("a", "b"):       {`<html lang="en" data-path="/analytics">`, `<script src="/analytics/api/sign-in/saml/continue.js">`},
		root.refusalPage(refused, "id"):  {`<html lang="en">`, `href="/icon.svg"`, `<a href="/sign-in/saml">`, "No &lt;b&gt;"},
		below.refusalPage(refused, "id"): {`href="/analytics/icon.svg"`, `<a href="/analytics/sign-in/saml">`},
	} {
		for _, text := range want {
			if !strings.Contains(page, text) {
				t.Errorf("no %s in\n%s", text, page)
			}
		}
	}
}
