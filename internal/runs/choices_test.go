package runs

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/server"
)

func TestListsAreKeptForAShortTimeAndWithinALimit(t *testing.T) {
	now := time.Now()
	cache := newListCache()
	cache.now = func() time.Time { return now }
	cache.keep("a", &loadedList{bytes: 10})
	if cache.find("a") == nil || cache.find("b") != nil {
		t.Error("the list is not where it was put")
	}
	now = now.Add(listTime)
	if cache.find("a") != nil {
		t.Error("the list was kept for too long")
	}
	for i := range 40 {
		now = now.Add(time.Second)
		cache.keep(strconv.Itoa(i), &loadedList{bytes: loadedBytes})
	}
	if cache.bytes > maxListBytes || cache.find("0") != nil || cache.find("39") == nil {
		t.Errorf("%d lists have %d bytes", len(cache.byKey), cache.bytes)
	}
	cache.keep("39", &loadedList{bytes: 1})
	sum := 0
	for _, kept := range cache.byKey {
		sum += kept.list.bytes + listOverhead
	}
	if sum != cache.bytes {
		t.Errorf("the lists have %d bytes, and not %d", sum, cache.bytes)
	}
}

// Two people never have the same key, and neither have two values of another parameter.
func TestListKeyHasEverythingThatMatters(t *testing.T) {
	value := func(text string) job {
		return job{statements: []parameters.Statement{{SQL: "SELECT $1", Values: []*string{&text}}}}
	}
	p := parameters.Parameter{Name: "p", Type: parameters.Text}
	base := listKey(server.User{ID: "1"}, query.Connection{ID: "c"}, value("x"), &loadedList{}, p)
	for name, key := range map[string]string{
		"another person":     listKey(server.User{ID: "2"}, query.Connection{ID: "c"}, value("x"), &loadedList{}, p),
		"a visitor":          listKey(server.User{ID: "1", Link: &server.Link{ID: "l"}}, query.Connection{ID: "c"}, value("x"), &loadedList{}, p),
		"another connection": listKey(server.User{ID: "1"}, query.Connection{ID: "d"}, value("x"), &loadedList{}, p),
		"another role":       listKey(server.User{ID: "1"}, query.Connection{ID: "c", ExposeUserIdentity: true}, value("x"), &loadedList{}, p),
		"another value":      listKey(server.User{ID: "1"}, query.Connection{ID: "c"}, value("y"), &loadedList{}, p),
		"another column":     listKey(server.User{ID: "1"}, query.Connection{ID: "c"}, value("x"), &loadedList{value: "v"}, p),
	} {
		if key == base {
			t.Errorf("%s has the same key", name)
		}
	}
}

func TestLoadedList(t *testing.T) {
	bytes := func(texts ...string) (row [][]byte) {
		for _, text := range texts {
			if text == "NULL" {
				row = append(row, nil)
			} else {
				row = append(row, []byte(text))
			}
		}
		return row
	}
	l := &loadedList{limit: 3, byPlace: true, fits: func(value string) bool { return value != "bad" }}
	if err := l.Columns(t.Context(), []query.Column{{Name: "id"}, {Name: "name"}, {Name: "id"}}); err != nil {
		t.Fatal(err)
	}
	for _, row := range [][][]byte{bytes("1", "One", ""), bytes("NULL", "x", ""), bytes("1", "Again", ""), bytes("bad", "x", ""), bytes("2", "NULL", ""), bytes("3", "", "")} {
		if err := l.Row(t.Context(), row); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Row(t.Context(), bytes("4", "x", "")); err == nil || !l.cut {
		t.Error("the limit does not hold")
	}
	var all []string
	for _, c := range l.choices {
		all = append(all, c.Value+"="+c.Label)
	}
	if got := strings.Join(all, " "); got != "1=One 2=2 3=3" {
		t.Errorf("the list is %s", got)
	}
	if err := (&loadedList{value: "gone", byPlace: true}).Columns(t.Context(), []query.Column{{Name: "id"}}); err == nil {
		t.Error("a column that is gone was found")
	}
}
