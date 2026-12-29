package afterwards

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func TestWaitsUntilNothingGoesOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var w Work
		w.Wait(t.Context()) // Nothing began.
		w.Begin()
		w.Begin()
		start := time.Now()
		time.AfterFunc(time.Second, w.End)
		time.AfterFunc(2*time.Second, w.End)
		w.Wait(t.Context())
		if waited := time.Since(start); waited != 2*time.Second {
			t.Errorf("waited for %s", waited)
		}
		w.Begin() // Once more, after it was 0.
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		w.Wait(ctx)
		if ctx.Err() == nil {
			t.Error("did not wait")
		}
		w.End()
		w.Wait(t.Context())
	})
}
