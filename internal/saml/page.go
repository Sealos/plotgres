package saml

import "html/template"

// page hands an answer to continue.js. The policy for the content of pages allows no script
// inside.
var page = template.Must(template.New("").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width">
<meta name="color-scheme" content="light dark">
<title>Sign in - Plotgres</title>
</head>
<body>
<form name="answer" hidden>
<input type="hidden" name="response" value="{{.Response}}">
<input type="hidden" name="state" value="{{.State}}">
</form>
<noscript>Plotgres needs JavaScript.</noscript>
<script src="` + basePath + `/continue.js"></script>
</body>
</html>
`))
