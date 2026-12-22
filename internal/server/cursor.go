package server

import (
	"net/http"
	"strings"
)

// Cursor marks the last entry of a page: the value that the list is sorted by, and
// the identifier. It has both, so that the next page can be found after that entry
// was deleted or changed.
func Cursor(value, id string) string { return value + "_" + id }

// ParseCursor reads the parameter before. found is false if there is none. The caller
// validates both parts.
func ParseCursor(r *http.Request) (value, id string, found bool) {
	before := r.URL.Query().Get("before")
	value, id, _ = strings.Cut(before, "_")
	return value, id, before != ""
}

// ErrInvalidCursor is for a parameter before that no page returned.
var ErrInvalidCursor = Invalid("invalid_before", "Use the next_before of the previous page.")
