package server

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
)

func changesState(method string) bool {
	return method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
}

// withOriginCheck stops other sites from sending requests with the user's
// cookies. It covers every address, so no route can forget it.
func withOriginCheck(publicOrigin string, next http.Handler) (http.Handler, error) {
	protection := http.NewCrossOriginProtection()
	if publicOrigin != "" {
		// Needed behind a proxy that changes the Host header.
		if err := protection.AddTrustedOrigin(publicOrigin); err != nil {
			return nil, err
		}
	}
	plainHTTP := strings.HasPrefix(publicOrigin, "http://")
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

// requireJSON applies to every state-changing request, even without a body,
// because an HTML form cannot send this type.
func requireJSON(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/json" {
			WriteError(w, r, http.StatusUnsupportedMediaType, "json_required", "Send the request with the content type application/json.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ReadJSON decodes the request body into target. If it cannot, it answers the
// request and returns false. Unknown fields are errors, so that a misspelled
// one is not silently ignored.
func ReadJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	err := decoder.Decode(target)
	if err == nil {
		if _, err = decoder.Token(); errors.Is(err, io.EOF) {
			return true
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeBodyTooLarge(w, r)
		return false
	}
	WriteError(w, r, http.StatusBadRequest, "invalid_json", "The request body is not the JSON object this address expects.")
	return false
}
