package saml

import (
	"html"
	"strings"

	"github.com/Sealos/plotgres/internal/server"
)

// page hands an answer to continue.js. The policy for the content of pages allows no script
// inside. It uses no template: that would make the program 2 MB larger.
const page = `<!DOCTYPE html>
<html lang="en"{below}>
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width">
<meta name="color-scheme" content="light dark">
<title>Sign in - Plotgres</title>
</head>
<body>
<form name="answer" hidden>
<input type="hidden" name="response" value="{response}">
<input type="hidden" name="state" value="{state}">
</form>
<noscript>Plotgres needs JavaScript.</noscript>
<script src="{path}` + basePath + `/continue.js"></script>
</body>
</html>
`

// answerPage returns the page with an answer, which can be from anyone.
func (s *Service) answerPage(response, state string) string {
	return s.fill(page, "{response}", html.EscapeString(response), "{state}", html.EscapeString(state))
}

// refusal is for someone whose browser came from the provider, so there is no web app that
// could show an error.
const refusal = `<!DOCTYPE html>
<html lang="en"{below}>
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width">
<meta name="color-scheme" content="light dark">
<title>Sign in - Plotgres</title>
<link rel="icon" href="{path}/icon.svg" type="image/svg+xml">
<style>body { max-width: 32rem; margin: 15vh auto; padding: 0 1rem; font: 1rem/1.5 system-ui, sans-serif }</style>
</head>
<body>
<main>
<h1>That did not work</h1>
<p>{message}</p>
<p><a href="{path}/sign-in/saml">Back to the sign-in</a></p>
<p>Request {request}</p>
</main>
</body>
</html>
`

func (s *Service) refusalPage(refused *server.APIError, requestID string) string {
	if refused.Code == errTooLarge.Code {
		refused = errTooLarge // The server can find that before the handler.
	}
	return s.fill(refusal, "{message}", html.EscapeString(refused.Message), "{request}", html.EscapeString(requestID))
}

// fill replaces names in a page, and says where Plotgres is. A path has nothing that needs escaping, see package address.
func (s *Service) fill(page string, values ...string) string {
	path, below := s.public.Path(), ""
	if path != "" {
		below = ` data-path="` + path + `"`
	}
	return strings.NewReplacer(append(values, "{path}", path, "{below}", below)...).Replace(page)
}
