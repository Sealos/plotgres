package catalog

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
	"unsafe"
)

func TestValuesCache(t *testing.T) {
	t.Parallel()
	now := time.Now()
	c := newValuesCache()
	c.now = func() time.Time { return now }
	reads := 0
	read := func() (*ColumnValues, error) { reads++; return &ColumnValues{Values: []string{"a"}}, nil }
	at := func(reader, place string) valuesKey { return valuesKey{"shop", reader, place} }
	get := func(reader, key string, want int) {
		t.Helper()
		if _, err := c.get(t.Context(), at(reader, key), read); err != nil || reads != want {
			t.Errorf("%s: %d reads, want %d (%v)", key, reads, want, err)
		}
	}
	get("ann", "status", 1)
	get("ann", "status", 1)
	get("bo", "status", 2) // Nothing is kept for somebody else.
	now = now.Add(keptValuesTime)
	get("ann", "status", 3)

	if _, err := c.get(t.Context(), at("ann", "failed"), func() (*ColumnValues, error) { return nil, errors.New("no") }); err == nil {
		t.Error("no error")
	}
	get("ann", "failed", 4) // An error is not kept.
	slow := func() (*ColumnValues, error) { return &ColumnValues{failed: true}, nil }
	if _, err := c.get(t.Context(), at("ann", "slow"), slow); err != nil {
		t.Error(err)
	}
	get("ann", "slow", 4)
	now = now.Add(keptFailureTime)
	get("ann", "slow", 5)
	for i := range 2 * maxKeptValues {
		now = now.Add(time.Millisecond)
		get("ann", fmt.Sprint(i), 6+i)
	}
	if len(c.kept) > maxKeptValues || len(c.reading) > 0 {
		t.Errorf("%d kept, %d reading", len(c.kept), len(c.reading))
	}
}

func TestValuesAreReadOneAfterTheOther(t *testing.T) {
	t.Parallel()
	c := newValuesCache()
	var (
		mu            sync.Mutex
		wait          sync.WaitGroup
		running, most int
		reads         int
	)
	for i := range 20 {
		wait.Go(func() {
			_, err := c.get(t.Context(), valuesKey{"shop", "ann", fmt.Sprint(i % 4)}, func() (*ColumnValues, error) {
				mu.Lock()
				running, reads = running+1, reads+1
				most = max(most, running)
				mu.Unlock()
				defer func() { mu.Lock(); running--; mu.Unlock() }()
				return &ColumnValues{}, nil
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wait.Wait()
	if most != 1 || reads != 4 {
		t.Errorf("%d at once, %d reads", most, reads)
	}

	reading, stop := make(chan struct{}), make(chan struct{})
	wait.Go(func() {
		_, _ = c.get(t.Context(), valuesKey{"shop", "bo", "slow"}, func() (*ColumnValues, error) { close(reading); <-stop; return &ColumnValues{}, nil })
	})
	<-reading
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.get(ctx, valuesKey{"shop", "bo", "other"}, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("who left still waits: %v", err)
	}
	close(stop)
	wait.Wait()
}

// Also what was being read at that moment, because it can be from before a change of the rights.
func TestValuesAreForgotten(t *testing.T) {
	t.Parallel()
	c := newValuesCache()
	reads := 0
	ask := func(connection string, meanwhile func()) {
		t.Helper()
		if _, err := c.get(t.Context(), valuesKey{connection, "ann", "status"}, func() (*ColumnValues, error) {
			reads++
			meanwhile()
			return &ColumnValues{}, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	nothing := func() {}
	ask("shop", nothing)
	ask("stock", nothing)
	c.forget("shop")
	ask("stock", nothing)
	if reads != 2 {
		t.Errorf("another connection was forgotten: %d reads", reads)
	}
	ask("shop", func() { c.forget("shop") })
	ask("shop", nothing)
	ask("shop", nothing)
	if reads != 4 {
		t.Errorf("%d reads, want 4", reads)
	}
}

// A value that is a part of the condition would keep all of its text in memory.
func TestValuesOfChecksAreCopies(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"(x = ANY (ARRAY[1, 22, 2.50]))", "(x = ANY (ARRAY['-3'::integer, 4]))", "(x = ANY (ARRAY['a'::text, 'b'::text]))"} {
		values := readCheck(text, "x").values
		if len(values) < 2 {
			t.Fatalf("%s has %d values", text, len(values))
		}
		start := uintptr(unsafe.Pointer(unsafe.StringData(text)))
		for _, value := range values {
			if at := uintptr(unsafe.Pointer(unsafe.StringData(value.text))); at >= start && at < start+uintptr(len(text)) {
				t.Errorf("%s: %s is a part of it", text, value.text)
			}
		}
	}
}
