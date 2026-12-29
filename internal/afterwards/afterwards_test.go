package afterwards

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

// waited returns how long f takes.
func waited(f func()) time.Duration {
	start := time.Now()
	f()
	return time.Since(start)
}

func TestWaitsUntilNothingGoesOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var w Work
		wait := func() { w.Wait(t.Context(), time.Minute) }
		if got := waited(wait); got != 0 {
			t.Errorf("waited %s for nothing", got)
		}
		first, second := w.Begin(), w.Begin()
		time.AfterFunc(time.Second, func() {
			first()
			first() // It does not count for the other one.
		})
		time.AfterFunc(2*time.Second, second)
		if got := waited(wait); got != 2*time.Second {
			t.Errorf("waited for %s", got)
		}
		end := w.Begin() // Once more, after there was nothing.
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		w.Wait(ctx, time.Minute)
		if ctx.Err() == nil {
			t.Error("did not wait")
		}
		end()
	})
}

func TestIsPatientWhileSomethingMoves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var w Work
		end := w.Begin()
		go func() {
			for range 10 { // Ten messages, each a little quicker than the patience.
				time.Sleep(50 * time.Second)
				w.Moved()
			}
			end()
		}()
		if got := waited(func() { w.Wait(t.Context(), time.Minute) }); got != 500*time.Second {
			t.Errorf("waited for %s", got)
		}
		defer w.Begin()()
		if got := waited(func() { w.Wait(t.Context(), time.Minute) }); got != time.Minute {
			t.Errorf("waited %s for what does not move", got)
		}
	})
}

func TestWaitsOnlyForWhatIsPresent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var w Work
		present := w.Begin()
		time.AfterFunc(time.Second, func() {
			w.Begin()
			present()
		})
		if got := waited(func() { w.WaitForPresent(t.Context()) }); got != time.Second {
			t.Errorf("waited for %s", got)
		}
	})
}
