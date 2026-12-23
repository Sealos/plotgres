package catalog

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestValuesCache(t *testing.T) {
	t.Parallel()
	now := time.Now()
	c := newValuesCache()
	c.now = func() time.Time { return now }
	reads := 0
	read := func() (*ColumnValues, error) { reads++; return &ColumnValues{Values: []string{"a"}}, nil }
	get := func(reader, key string, want int) {
		t.Helper()
		if _, err := c.get(t.Context(), reader, key, read); err != nil || reads != want {
			t.Errorf("%s: %d reads, want %d (%v)", key, reads, want, err)
		}
	}
	get("ann", "ann status", 1)
	get("ann", "ann status", 1)
	get("bo", "bo status", 2) // Nothing is kept for somebody else.
	now = now.Add(keptValuesTime)
	get("ann", "ann status", 3)

	if _, err := c.get(t.Context(), "ann", "failed", func() (*ColumnValues, error) { return nil, errors.New("no") }); err == nil {
		t.Error("no error")
	}
	get("ann", "failed", 4) // An error is not kept.
	slow := func() (*ColumnValues, error) { return &ColumnValues{failed: true}, nil }
	if _, err := c.get(t.Context(), "ann", "slow", slow); err != nil {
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
			_, err := c.get(t.Context(), "ann", fmt.Sprint(i%4), func() (*ColumnValues, error) {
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
		_, _ = c.get(t.Context(), "bo", "slow", func() (*ColumnValues, error) { close(reading); <-stop; return &ColumnValues{}, nil })
	})
	<-reading
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.get(ctx, "bo", "other", nil); !errors.Is(err, context.Canceled) {
		t.Errorf("who left still waits: %v", err)
	}
	close(stop)
	wait.Wait()
}
