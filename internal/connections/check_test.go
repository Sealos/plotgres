package connections

import (
	"testing"
	"time"
)

func TestSavingAKnownPlaceIsFree(t *testing.T) {
	now := time.Now()
	l := newTestLimiter()
	l.now = func() time.Time { return now }
	if !l.allowSaving("a", "db:5432") {
		t.Fatal("the first one is refused")
	}
	for i := range testsPerWindow - 1 {
		if !l.allow("a", "db:5432") {
			t.Fatalf("test %d is refused", i+1)
		}
	}
	if l.allow("a", "db:5432") || l.allowSaving("a", "other:5432") {
		t.Error("there is no limit")
	}
	if !l.allowSaving("b", "other:5432") {
		t.Error("the limit is shared")
	}

	// Each time it was saved just before, also when the first time is long ago.
	for range 5 {
		now = now.Add(testWindow * 2 / 3)
		if !l.allowSaving("a", "db:5432") {
			t.Fatal("a place that was saved within the last minute is refused")
		}
	}
	for i := range testsPerWindow {
		if !l.allow("a", "db:5432") {
			t.Fatalf("saving a known place left only %d tests", i)
		}
	}
	now = now.Add(testWindow)
	for i := range testsPerWindow {
		if !l.allow("a", "db:5432") {
			t.Fatalf("a minute later only %d tests are allowed", i)
		}
	}
	if l.allowSaving("a", "other:5432") {
		t.Error("a new place is free")
	}
}
