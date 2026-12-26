// Package testrace is for tests that the race detector makes many times slower and in which it can find nothing.
package testrace

import "testing"

// SkipDrawing skips a test that only draws, in one goroutine. The detector looks at each access to the memory, so pictures take
// about fifty times as long with it. CI runs the same tests without it too.
func SkipDrawing(t *testing.T) {
	t.Helper()
	if enabled {
		t.Skip("it only draws, which takes minutes with the race detector")
	}
}
