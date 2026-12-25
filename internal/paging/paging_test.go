package paging

import (
	"errors"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/server"
)

const id = "00000000-0000-4000-8000-000000000001"

type entry struct {
	at time.Time
	id string
}

func position(e entry) (time.Time, string) { return e.at, e.id }

func TestTheNextPageBeginsAfterTheLastEntry(t *testing.T) {
	t.Parallel()
	list := Newest{At: "e.at", ID: "e.id"}
	at := time.Date(2026, 3, 1, 9, 30, 0, 123456000, time.FixedZone("", 3600))
	found := make([]entry, Size+1)
	for i := range found {
		found[i] = entry{at, id}
	}
	if page, next := Cut(found[:Size], position); len(page) != Size || next != nil {
		t.Errorf("%d entries, and then %v", len(page), next)
	}
	page, next := Cut(found, position)
	if len(page) != Size || next == nil {
		t.Fatalf("%d entries, and then %v", len(page), next)
	}
	condition, args, err := list.Before(httptest.NewRequest("GET", "/?before="+url.QueryEscape(*next), nil), "first")
	if want := []any{"first", at.UTC(), id}; err != nil || condition != "(e.at, e.id) < ($2, $3)" || !reflect.DeepEqual(args, want) {
		t.Errorf("%s with %v, %v", condition, args, err)
	}
	if condition, args, err := list.Before(httptest.NewRequest("GET", "/", nil), "first"); err != nil || condition != "true" || len(args) != 1 {
		t.Errorf("the first page: %s with %v, %v", condition, args, err)
	}
	for _, before := range []string{"x", "_", "2026-03-01T09:30:00Z", "2026-03-01T09:30:00Z_x", "x_" + id} {
		if _, _, err := list.Before(httptest.NewRequest("GET", "/?before="+before, nil)); !errors.Is(err, server.ErrInvalidCursor) {
			t.Errorf("%s: %v", before, err)
		}
	}
}
