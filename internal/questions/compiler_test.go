package questions

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/catalog"
)

// fakeCatalogs has a schema in memory and what is in the database by now.
type fakeCatalogs struct {
	known, now *catalog.Catalog
	renewals   int
}

func (f *fakeCatalogs) Load(*http.Request, string) (*catalog.Catalog, error) { return f.known, nil }
func (f *fakeCatalogs) Renew(*http.Request, string) (*catalog.Catalog, error) {
	f.renewals++
	f.known = f.now
	return f.now, nil
}

func tables(loaded time.Time, names ...string) *catalog.Catalog {
	c := &catalog.Catalog{LoadedAt: loaded, Schemas: []catalog.Schema{{Name: "public"}}}
	for _, name := range names {
		c.Schemas[0].Tables = append(c.Schemas[0].Tables, catalog.Table{Name: name})
	}
	return c
}

func TestMissingTableIsLookedForAgain(t *testing.T) {
	t.Parallel()
	count := builder.Definition{Source: builder.Source{Alias: "new", Schema: "public", Table: "new"}, Columns: []builder.Column{{Aggregate: builder.Count}}}
	long := time.Now().Add(-time.Hour)
	for name, test := range map[string]struct {
		catalogs fakeCatalogs
		works    bool
		renewals int
	}{
		"known":         {fakeCatalogs{known: tables(long, "new")}, true, 0},
		"created since": {fakeCatalogs{known: tables(long), now: tables(time.Now(), "new")}, true, 1},
		"still missing": {fakeCatalogs{known: tables(long), now: tables(time.Now())}, false, 1},
		// Reading it can take longer than the time after which it is read again.
		"slow to read":  {fakeCatalogs{known: tables(long), now: tables(long)}, false, 1},
		"read just now": {fakeCatalogs{known: tables(time.Now()), now: tables(time.Now(), "new")}, false, 0},
	} {
		c := test.catalogs
		_, err := newCompiler(&c).Compile(nil, "", count, nil)
		if (err == nil) != test.works || c.renewals != test.renewals {
			t.Errorf("%s: %v after %d renewals", name, err, c.renewals)
		}
		if test.works {
			continue
		}
		var problems Problems
		if !errors.As(err, &problems) {
			t.Fatalf("%s: %v", name, err)
		}
		if message := problems.APIError(access.Explore).Message; message != `The table "public.new" does not exist, or the connection cannot read it.` {
			t.Errorf("%s: %s", name, message)
		}
		if message := problems.APIError(access.View).Message; strings.Contains(message, "new") {
			t.Errorf("%s: a viewer reads %s", name, message)
		}
	}
}

func TestRefusedStatementRenewsOnce(t *testing.T) {
	t.Parallel()
	c := newCompiler(&fakeCatalogs{})
	// Several can run it at the same time, and each needs the new schema.
	for i := range 3 {
		if !c.MayRebuild("a", "SELECT 1") {
			t.Errorf("attempt %d was held back before one of them failed", i+1)
		}
	}
	c.NotRebuilt("a", "SELECT 1")
	if c.MayRebuild("a", "SELECT 1") {
		t.Error("it is tried again although that did not help")
	}
	if !c.MayRebuild("a", "SELECT 2") || !c.MayRebuild("b", "SELECT 1") {
		t.Error("another statement or connection was held back")
	}
}
