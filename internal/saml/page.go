package saml

import (
	"html"
	"strings"

	"github.com/Sealos/plotgres/internal/server"
)

// page hands an answer to continue.js. The policy for the content of pages allows no script
// inside. It uses no template: that would make the program 2 MB larger.
const page = `<!DOCTYPE html>
<html lang="en">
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
<script src="` + basePath + `/continue.js"></script>
</body>
</html>
`

// answerPage returns the page with an answer, which can be from anyone.
func answerPage(response, state string) string {
	return strings.NewReplacer("{response}", html.EscapeString(response), "{state}", html.EscapeString(state)).Replace(page)
}

// refusal is for someone whose browser came from the provider, so there is no web app that
// could show an error.
const refusal = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width">
<meta name="color-scheme" content="light dark">
<title>Sign in - Plotgres</title>
<link rel="icon" href="/icon.svg" type="image/svg+xml">
<style>body { max-width: 32rem; margin: 15vh auto; padding: 0 1rem; font: 1rem/1.5 system-ui, sans-serif }</style>
</head>
<body>
<main>
<h1>That did not work</h1>
<p>{message}</p>
<p><a href="/sign-in/saml">Back to the sign-in</a></p>
<p>Request {request}</p>
</main>
</body>
</html>
`

func refusalPage(refused *server.APIError, requestID string) string {
	if refused.Code == errTooLarge.Code {
		refused = errTooLarge // The server can find that before the handler.
	}
	return strings.NewReplacer("{message}", html.EscapeString(refused.Message), "{request}", html.EscapeString(requestID)).Replace(refusal)
}
