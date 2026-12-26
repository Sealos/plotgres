package server

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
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

// WriteUnlessKnown is WriteJSON for a list that clients ask for again and again. If it is still what the client has, as it
// says with If-None-Match, the answer is 304 without a body.
func WriteUnlessKnown(w http.ResponseWriter, r *http.Request, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		panic(err) // The tests of each route catch it.
	}
	sum := sha256.Sum256(body)
	// Weak, because the answer can be compressed.
	tag := `W/"` + base64.RawURLEncoding.EncodeToString(sum[:16]) + `"`
	h := w.Header()
	h.Set("ETag", tag)
	h.Set("Cache-Control", "no-store")
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(body, '\n')) // An error means that the client is gone.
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
// code; message is for people and must not contain internal details. A route with an
// ErrorPage gets that instead.
func WriteError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	if page, ok := r.Context().Value(errorPageKey).(func(*APIError, string) string); ok {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, page(&APIError{status, code, message}, RequestID(r.Context())))
		return
	}
	WriteJSON(w, status, errorBody{errorDetail{code, message, RequestID(r.Context())}})
}

// APIError is an expected failure and how to answer it.
type APIError struct {
	Status        int
	Code, Message string
}

func (e *APIError) Error() string { return e.Message }

// WriteFailure answers a request that failed. An APIError says how. The cause of
// any other error goes to the log only.
func WriteFailure(w http.ResponseWriter, r *http.Request, logger *slog.Logger, err error) {
	var expected *APIError
	if errors.As(err, &expected) {
		WriteError(w, r, expected.Status, expected.Code, expected.Message)
		return
	}
	// A client that left does not need an answer, and is not a fault.
	if r.Context().Err() == nil {
		logger.LogAttrs(r.Context(), slog.LevelError, "request failed", append(RequestAttrs(r.Context()), slog.Any("error", err))...)
	}
	writeInternalError(w, r)
}

// Answer returns a handler that answers with what a function returns, or with 204 if that is
// nil. A POST makes something new, so it is answered with 201.
func Answer(logger *slog.Logger, answer func(*http.Request) (any, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := answer(r)
		switch {
		case err != nil:
			WriteFailure(w, r, logger, err)
		case body == nil:
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost:
			WriteJSON(w, http.StatusCreated, body)
		default:
			WriteJSON(w, http.StatusOK, body)
		}
	})
}

func writeInternalError(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, http.StatusInternalServerError, "internal_error", "Something went wrong. An administrator can find the details in the server log.")
}

func methodNotAllowed(w http.ResponseWriter, r *http.Request, allowed ...string) {
	w.Header().Set("Allow", strings.Join(allowed, ", "))
	WriteError(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "This address does not accept that method.")
}

func notFound(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, http.StatusNotFound, "not_found", "There is nothing at this address.")
}
