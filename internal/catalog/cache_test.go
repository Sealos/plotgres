package catalog

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	engine "github.com/Sealos/plotgres/internal/query"
)

// result returns a LoadFunc that needs a second of (fake) time and counts its runs.
func result(catalog *Catalog, runs *atomic.Int32) LoadFunc {
	return func(ctx context.Context) (*Catalog, error) {
		runs.Add(1)
		select {
		case <-time.After(time.Second):
			return catalog, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func mustGet(t *testing.T, c *Cache, id string, load LoadFunc, want *Catalog) {
	t.Helper()
	got, err := c.Get(t.Context(), id, load)
	if err != nil || got != want {
		t.Errorf("Get(%q) = %p, %v, want %p", id, got, err, want)
	}
}

func unexpected(t *testing.T) LoadFunc {
	return func(context.Context) (*Catalog, error) {
		t.Error("loaded a catalog that should be cached")
		return nil, errors.New("unexpected load")
	}
}

func TestCacheSharesOneLoad(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c, want, runs := NewCache(), &Catalog{}, atomic.Int32{}
		var wg sync.WaitGroup
		for range 20 {
			wg.Go(func() { mustGet(t, c, "a", result(want, &runs), want) })
		}
		wg.Wait()
		mustGet(t, c, "a", unexpected(t), want)
		if runs.Load() != 1 {
			t.Errorf("%d loads, want 1", runs.Load())
		}
		other := &Catalog{}
		mustGet(t, c, "b", result(other, &runs), other)
	})
}

// Neither people nor background work wait for the places of the other.
func TestCacheKeepsBackgroundLoadsApart(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c, runs := NewCache(), atomic.Int32{}
		older, newer, end := &Catalog{}, &Catalog{}, make(chan struct{})
		var wg sync.WaitGroup
		wg.Go(func() {
			got, err := c.Get(engine.InBackground(t.Context()), "a", func(context.Context) (*Catalog, error) {
				<-end
				return older, nil
			})
			if err != nil || got != older {
				t.Errorf("the job gets %p, %v", got, err)
			}
		})
		synctest.Wait()
		mustGet(t, c, "a", result(newer, &runs), newer)
		close(end)
		wg.Wait()
		mustGet(t, c, "a", unexpected(t), newer)
	})
}

func TestCacheCancellation(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c, want, runs := NewCache(), &Catalog{}, atomic.Int32{}

		// The caller that started the load leaves, and another one still gets it.
		first, leave := context.WithCancel(t.Context())
		var wg sync.WaitGroup
		wg.Go(func() {
			if _, err := c.Get(first, "a", result(want, &runs)); !errors.Is(err, context.Canceled) {
				t.Errorf("error of the cancelled caller = %v", err)
			}
		})
		synctest.Wait()
		wg.Go(func() { mustGet(t, c, "a", unexpected(t), want) })
		synctest.Wait()
		leave()
		wg.Wait()

		// When everybody leaves, the load stops and the next caller starts afresh.
		stopped := make(chan struct{})
		abandoned, leave := context.WithCancel(t.Context())
		wg.Go(func() {
			_, _ = c.Get(abandoned, "b", func(ctx context.Context) (*Catalog, error) {
				<-ctx.Done()
				time.Sleep(time.Minute) // Slow to notice, so it ends after the next load.
				close(stopped)
				return &Catalog{}, nil
			})
		})
		synctest.Wait()
		leave()
		wg.Wait()
		runs.Store(0)
		mustGet(t, c, "b", result(want, &runs), want)
		<-stopped
		synctest.Wait()
		mustGet(t, c, "b", unexpected(t), want)
	})
}

func TestCacheRefresh(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c, stale, fresh, runs := NewCache(), &Catalog{}, &Catalog{}, atomic.Int32{}
		refresh := func(want *Catalog) {
			got, err := c.Refresh(t.Context(), "a", result(want, &runs))
			if err != nil || got != want {
				t.Errorf("Refresh = %p, %v, want %p", got, err, want)
			}
		}
		// The running load can miss changes made before the refreshes, so they
		// wait for a second one, which they share.
		var wg sync.WaitGroup
		wg.Go(func() { mustGet(t, c, "a", result(stale, &runs), stale) })
		synctest.Wait()
		for range 5 {
			wg.Go(func() { refresh(fresh) })
		}
		wg.Wait()
		if runs.Load() != 2 {
			t.Errorf("%d loads, want 2", runs.Load())
		}
		mustGet(t, c, "a", unexpected(t), fresh)

		// During a refresh the previous catalog remains available at once.
		newest := &Catalog{}
		wg.Go(func() { refresh(newest) })
		synctest.Wait()
		mustGet(t, c, "a", unexpected(t), fresh)
		wg.Wait()

		failure := errors.New("server gone")
		_, err := c.Refresh(t.Context(), "a", func(context.Context) (*Catalog, error) { return nil, failure })
		if !errors.Is(err, failure) {
			t.Errorf("error = %v, want %v", err, failure)
		}
		mustGet(t, c, "a", unexpected(t), newest)
	})
}

func TestCacheDoesNotKeepFailures(t *testing.T) {
	t.Parallel()
	c, want := NewCache(), &Catalog{}
	_, err := c.Get(t.Context(), "a", func(context.Context) (*Catalog, error) { panic("broken") })
	if err == nil || !strings.Contains(err.Error(), "broken") {
		t.Errorf("error = %v, want the panic", err)
	}
	mustGet(t, c, "a", func(context.Context) (*Catalog, error) { return want, nil }, want)
}

func TestCacheForget(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c, old, current, runs := NewCache(), &Catalog{}, &Catalog{}, atomic.Int32{}
		mustGet(t, c, "a", result(old, &runs), old)
		c.Forget("a")

		// A load that was running when the connection changed is not kept either.
		var wg sync.WaitGroup
		wg.Go(func() { mustGet(t, c, "a", result(old, &runs), old) })
		synctest.Wait()
		c.Forget("a")
		wg.Wait()
		mustGet(t, c, "a", result(current, &runs), current)
		if runs.Load() != 3 {
			t.Errorf("%d loads, want 3", runs.Load())
		}
	})
}

func TestCacheEvictsLeastRecentlyUsed(t *testing.T) {
	t.Parallel()
	c := NewCache()
	const size = 10 * entryBytes // Without it, all three would fit.
	c.limit = 2 * (entryBytes + size)
	add := func(id string, size int) *Catalog {
		catalog := &Catalog{size: size}
		mustGet(t, c, id, func(context.Context) (*Catalog, error) { return catalog, nil }, catalog)
		return catalog
	}
	a := add("a", size)
	add("b", size)
	mustGet(t, c, "a", unexpected(t), a)
	d := add("d", size)
	mustGet(t, c, "a", unexpected(t), a)
	mustGet(t, c, "d", unexpected(t), d)
	add("b", size) // Loads again, because it was evicted.
	if len(c.entries) != 2 {
		t.Errorf("%d catalogs cached, want 2", len(c.entries))
	}
}

func TestCacheLimitsEmptyCatalogs(t *testing.T) {
	t.Parallel()
	c := NewCache()
	for i := range 5000 {
		empty := &Catalog{}
		mustGet(t, c, strconv.Itoa(i), func(context.Context) (*Catalog, error) { return empty, nil }, empty)
	}
	if len(c.entries) > 1000 {
		t.Errorf("%d empty catalogs cached", len(c.entries))
	}
}
