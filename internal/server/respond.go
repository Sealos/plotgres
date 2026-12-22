package server

import (
	"encoding/json"
	"net/http"
	"strings"
)

// WriteJSON sends value as JSON. API responses describe live state, so they are
// never cached.
func WriteJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	// An error here means the client is gone, or value cannot be encoded, which
	// the tests of each route catch.
	_ = json.NewEncoder(w).Encode(value)
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
}

// WriteError sends the error shape shared by every endpoint. Clients match on
// code; message is for people and must not contain internal details.
func WriteError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	WriteJSON(w, status, errorBody{errorDetail{code, message, requestID(r.Context())}})
}

func methodNotAllowed(w http.ResponseWriter, r *http.Request, allowed ...string) {
	w.Header().Set("Allow", strings.Join(allowed, ", "))
	WriteError(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "This address does not accept that method.")
}

func notFound(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, http.StatusNotFound, "not_found", "There is nothing at this address.")
}
