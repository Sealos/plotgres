package server

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/Sealos/plotgres/internal/address"
)

func changesState(method string) bool {
	return method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
}

// withOriginCheck stops other sites from sending requests with the user's
// cookies. It covers every address, so no route can forget it. Only one with
// FormFromAnySite is left out.
func withOriginCheck(public address.Public, routes []Route, next http.Handler) (http.Handler, error) {
	protection := http.NewCrossOriginProtection()
	if public.IsKnown() {
		// Needed behind a proxy that changes the Host header.
		if err := protection.AddTrustedOrigin(string(public.Origin())); err != nil {
			return nil, err
		}
	}
	for _, route := range routes {
		if route.FormFromAnySite {
			protection.AddInsecureBypassPattern(route.pattern())
		}
	}
	plainHTTP := public.IsPlainHTTP()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := protection.Check(r); err != nil {
			WriteError(w, r, http.StatusForbidden, "cross_origin", "This request came from another site.")
			return
		}
		// The browser would drop the Secure session cookie without a word. This
		// also refuses a page that a network attacker serves from the http://
		// address of an https:// instance, which the check above lets through.
		if !plainHTTP && changesState(r.Method) && strings.HasPrefix(r.Header.Get("Origin"), "http://") {
			WriteError(w, r, http.StatusForbidden, "https_required",
				"Plotgres is configured for HTTPS, but this page was opened over plain HTTP. "+
					"Open it at its https:// address. To use plain HTTP, set PLOTGRES_PUBLIC_URL to its http:// address and restart Plotgres.")
			return
		}
		next.ServeHTTP(w, r)
	}), nil
}

// requireType applies to every state-changing request, even without a body. The type is
// JSON, because an HTML form cannot send it, except for a route with FormFromAnySite or Form.
func requireType(expected string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != expected {
			code := "json_required"
			if expected != "application/json" {
				code = "form_required"
			}
			WriteError(w, r, http.StatusUnsupportedMediaType, code, "Send the request with the content type "+expected+".")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// maxTokens is the most names, values and brackets in a request body. An empty
// object takes two bytes there but can take a hundred in memory. The largest
// request, a dashboard with 100 cards, has about 2,000.
const maxTokens = 20_000

func tooManyTokens(body []byte, most int) bool {
	decoder := jsontext.NewDecoder(bytes.NewBuffer(body), jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	for range most {
		if _, err := decoder.ReadToken(); err != nil {
			return false // It is the end, or decoding reports the error.
		}
	}
	return true
}

// ReadForm is ReadJSON for a route with Form. Like the standards that have such forms, it refuses a name that is
// there twice.
func ReadForm(w http.ResponseWriter, r *http.Request) (url.Values, bool) {
	body, ok := readBody(w, r)
	if !ok {
		return nil, false
	}
	values, err := url.ParseQuery(string(body))
	for _, all := range values {
		if len(all) > 1 {
			err = errors.New("a name is there twice")
		}
	}
	if err != nil {
		WriteError(w, r, http.StatusBadRequest, "invalid_form", "The request body is not a form in which each name is there once.")
		return nil, false
	}
	return values, true
}

// readBody returns the whole body. If it cannot, it answers the request.
func readBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	body, err := io.ReadAll(r.Body)
	switch {
	case err == nil:
		return body, true
	case errors.As(err, new(*http.MaxBytesError)):
		writeBodyTooLarge(w, r)
	case errors.Is(err, os.ErrDeadlineExceeded):
		closeAfter(w)
		WriteError(w, r, http.StatusRequestTimeout, "body_too_slow", "The request took too long to arrive.")
	default:
		WriteError(w, r, http.StatusBadRequest, "invalid_json", "The request body is not the JSON object this address expects.")
	}
	return nil, false
}

// ReadJSON decodes the request body into target. If it cannot, it answers the
// request and returns false. Unknown fields are errors, so that a misspelled
// one is not silently ignored.
func ReadJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	return ReadLargeJSON(w, r, maxTokens, target)
}

// ReadLargeJSON is ReadJSON for a body that can have more names, values and brackets, see maxTokens. The handler limits how many
// such bodies are read at once.
func ReadLargeJSON(w http.ResponseWriter, r *http.Request, tokens int, target any) bool {
	body, ok := readBody(w, r)
	if !ok {
		return false
	}
	if tooManyTokens(body, tokens) {
		writeBodyTooLarge(w, r)
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if decoder.Decode(target) == nil {
		if _, err := decoder.Token(); errors.Is(err, io.EOF) {
			return true
		}
	}
	WriteError(w, r, http.StatusBadRequest, "invalid_json", "The request body is not the JSON object this address expects.")
	return false
}
