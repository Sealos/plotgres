// Package paging shows long lists in pages, the newest entries first.
package paging

import (
	"fmt"
	"net/http"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

// Size is how many entries a page has at most.
const Size = 50

// Newest is what a list is sorted by, descending: the time of an entry and, because several can have the same, its
// identifier. Both are SQL.
type Newest struct{ At, ID string }

// Before reads the parameter before, which is the next_before of the previous page. It returns the condition for the
// entries that come after that page, and args with the values for it.
func (n Newest) Before(r *http.Request, args ...any) (condition string, _ []any, err error) {
	value, last, found := server.ParseCursor(r)
	if !found {
		return "true", args, nil
	}
	at, timeErr := time.Parse(time.RFC3339Nano, value)
	id, idErr := access.ParseID(last)
	if timeErr != nil || idErr != nil {
		return "", nil, server.ErrInvalidCursor
	}
	args = append(args, at, id)
	return fmt.Sprintf("(%s, %s) < ($%d, $%d)", n.At, n.ID, len(args)-1, len(args)), args, nil
}

// Order is the end of the statement. It asks for one entry more than a page has, which tells Cut whether there is another page.
func (n Newest) Order() string {
	return fmt.Sprintf(" ORDER BY %s DESC, %s DESC LIMIT %d", n.At, n.ID, Size+1)
}

// Cut returns the entries of the page, and the parameter before of the next one, or nil on the last page. position has the
// values of Newest for an entry.
func Cut[Entry any](found []Entry, position func(Entry) (at time.Time, id string)) (page []Entry, next *string) {
	if len(found) <= Size {
		return found, nil
	}
	at, id := position(found[Size-1])
	cursor := server.Cursor(at.UTC().Format(time.RFC3339Nano), id)
	return found[:Size], &cursor
}
