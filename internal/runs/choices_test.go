package runs

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/results"
	"github.com/Sealos/plotgres/internal/server"
)

func TestListsAreKeptForAShortTimeAndWithinALimit(t *testing.T) {
	now := time.Now()
	cache := newListCache()
	cache.now = func() time.Time { return now }
	find := func(key string) *loadedList {
		l, _ := cache.load(t.Context(), key, false, func() (*loadedList, error) { return nil, errReaderGone })
		return l
	}
	cache.keep("a", &loadedList{bytes: 10})
	if find("a") == nil || find("b") != nil {
		t.Error("the list is not where it was put")
	}
	now = now.Add(listTime)
	if find("a") != nil {
		t.Error("the list was kept for too long")
	}
	for i := range 40 {
		now = now.Add(time.Second)
		cache.keep(strconv.Itoa(i), &loadedList{bytes: loadedBytes})
	}
	if cache.bytes > maxListBytes || find("0") != nil || find("39") == nil {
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
	signing := func(text string) query.Connection {
		key, _ := query.ParseIdentityKey(text)
		return query.Connection{ID: "c", ExposeUserIdentity: true, IdentityKey: key}
	}
	one, two := query.NewIdentityKeyText(), query.NewIdentityKeyText()
	question := "q"
	asked := job{questionID: &question}
	for name, keyOf := range map[string]func(query.Connection) string{
		"a list": func(c query.Connection) string { return listKey(server.User{ID: "1"}, c, value("x"), &loadedList{}, p) },
		"a run":  func(c query.Connection) string { return flightKey("user", "a@example.com", c, asked) },
	} {
		first, again, other := keyOf(signing(one)), keyOf(signing(one)), keyOf(signing(two))
		if first != again || first == other {
			t.Errorf("%s on a connection that signs is not shared, or shared with another key", name)
		}
	}
	for name, key := range map[string]string{
		"another person":     listKey(server.User{ID: "2"}, query.Connection{ID: "c"}, value("x"), &loadedList{}, p),
		"a visitor":          listKey(server.User{ID: "1", Link: &server.Link{ID: "l"}}, query.Connection{ID: "c"}, value("x"), &loadedList{}, p),
		"another connection": listKey(server.User{ID: "1"}, query.Connection{ID: "d"}, value("x"), &loadedList{}, p),
		"another role":       listKey(server.User{ID: "1"}, query.Connection{ID: "c", ExposeUserIdentity: true}, value("x"), &loadedList{}, p),
		"another value":      listKey(server.User{ID: "1"}, query.Connection{ID: "c"}, value("y"), &loadedList{}, p),
		"looked up":          listKey(server.User{ID: "1"}, query.Connection{ID: "c"}, value("x"), &loadedList{wanted: []string{"1"}}, p),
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

// A value with several labels has several rows, and the query ends after limit+1 of them.
func TestALoadedListKnowsThatRowsAreMissing(t *testing.T) {
	l := &loadedList{limit: 3, value: "value", label: "label", fits: func(string) bool { return true }}
	if err := l.Columns(t.Context(), []query.Column{{Name: "value"}, {Name: "label"}}); err != nil {
		t.Fatal(err)
	}
	for i, label := range []string{"a", "b", "c", "d"} {
		if l.cut {
			t.Error("it is cut too early")
		}
		if err := l.Row(t.Context(), [][]byte{[]byte("1"), []byte(label)}); (err != nil) != (i == 3) {
			t.Errorf("row %d: %v", i, err)
		}
	}
	if !l.cut || len(l.choices) != 1 {
		t.Errorf("the list has %v, and is cut: %t", l.choices, l.cut)
	}
}

// All cards of a dashboard ask for the same list at once.
func TestAListIsReadOnceAtATime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache, reads, wait := newListCache(), 0, make(chan error)
		read := func() (*loadedList, error) {
			reads++
			time.Sleep(time.Second)
			if err := <-wait; err != nil {
				return nil, err
			}
			return &loadedList{bytes: 1}, nil
		}
		ask := func(count int) chan error {
			answers := make(chan error, count)
			for range count {
				go func() {
					l, err := cache.load(t.Context(), "a", false, read)
					if err == nil && l == nil {
						t.Error("there is neither a list nor an error")
					}
					answers <- err
				}()
			}
			synctest.Wait()
			return answers
		}
		answers := ask(5)
		wait <- context.Canceled // The first one left, so another one reads it.
		wait <- nil
		failures := 0
		for range 5 {
			if <-answers != nil {
				failures++
			}
		}
		if reads != 2 || failures != 1 {
			t.Errorf("%d reads and %d failures", reads, failures)
		}

		// One that took too long is not tried again for a while, and any other error is.
		time.Sleep(listTime)
		for _, test := range []struct {
			err   error
			reads int
		}{{&results.RunError{Message: "slow", TimedOut: true}, 1}, {&results.RunError{Message: "broken"}, 2}} {
			reads = 0
			answers = ask(3)
			wait <- test.err
			for range 3 {
				if err := <-answers; !errors.Is(err, test.err) {
					t.Errorf("got %v, want %v", err, test.err)
				}
			}
			answers = ask(1)
			if test.reads == 2 {
				wait <- test.err
			}
			if err := <-answers; !errors.Is(err, test.err) || reads != test.reads {
				t.Errorf("%v: %v after %d reads", test.err, err, reads)
			}
			time.Sleep(failedListTime)
		}
		if _, err := cache.load(t.Context(), "b", false, func() (*loadedList, error) { return &loadedList{}, nil }); err != nil {
			t.Error(err)
		}
	})
}

func TestWhatASearchFindsFirst(t *testing.T) {
	all := []parameters.Choice{{Value: "15", Label: "15"}, {Value: "x", Label: "5"}, {Value: "25", Label: "25"}, {Value: "5", Label: "Five"}, {Value: "7", Label: "An"}, {Value: "8", Label: "Japan"}, {Value: "9", Label: "AN"}}
	for search, want := range map[string]string{"5": "5 x 15 25", "AN": "9 7 8", "": "15 x 25 5 7 8 9"} {
		found, more, err := (&list{loadedList: &loadedList{choices: all}}).find(search)
		values := []string{}
		for _, c := range found {
			values = append(values, c.Value)
		}
		if got := strings.Join(values, " "); got != want || more || err != nil {
			t.Errorf("%q finds %q, %t, %v", search, got, more, err)
		}
	}
}

// Looking up many values takes no longer for each row, and ends with the last one, also if one of them is there twice.
func TestWantedValues(t *testing.T) {
	l := &loadedList{byPlace: true, wanted: []string{"2", "2", "4"}, fits: func(string) bool { return true }}
	if err := l.Columns(t.Context(), []query.Column{{Name: "id"}}); err != nil {
		t.Fatal(err)
	}
	ended := 0
	for i := 1; i <= 9 && ended == 0; i++ {
		if err := l.Row(t.Context(), [][]byte{[]byte(strconv.Itoa(i))}); err != nil {
			ended = i
		}
	}
	if ended != 4 || len(l.choices) != 2 || l.cut {
		t.Errorf("it ended at row %d with %v", ended, l.choices)
	}
	found, unchecked, err := (&list{loadedList: l}).lookUp([]string{"4", "5", "2"})
	if err != nil || len(unchecked) != 0 || len(found) != 2 || found[0].Value != "4" || found[1].Value != "2" {
		t.Errorf("found %v, %v, %v", found, unchecked, err)
	}
}
