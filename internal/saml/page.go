package saml

import (
	"html"
	"strings"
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
