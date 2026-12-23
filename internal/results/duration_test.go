package results

import (
	"testing"
	"time"
)

func TestDurationsSurviveStoring(t *testing.T) {
	for us := range int64(20_000) {
		if got := fromMilliseconds(float64(us) / 1000).Microseconds(); got != us {
			t.Fatalf("%d µs became %d", us, got)
		}
	}
	if got := fromMilliseconds(1.031); got != 1031*time.Microsecond {
		t.Errorf("got %s", got)
	}
}
