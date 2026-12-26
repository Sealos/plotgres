package query

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

var testPatience = patience{others: 10 * time.Second, own: 5 * time.Minute, most: 3}

// on is what somebody asks for on a connection, as Execution.Run does.
func on(principal, connection string, most int, background bool) claim {
	c := Connection{ID: connection}
	demands := []demand{
		{principalConnection(principal, c), (most + 1) / 2},
		{limitKey{LimitPrincipal, principal}, 8},
		{limitKey{LimitConnection, connection}, most},
	}
	if background {
		demands = append(demands, demand{limitKey{LimitBackground, connection}, max(1, most/2)})
	}
	return claim{principal: principal, demands: demands, background: background}
}

type attempt struct {
	*place
	err  error
	took time.Duration
}

func try(ctx context.Context, l *limiter, c claim) <-chan attempt {
	done, started := make(chan attempt, 1), time.Now()
	go func() {
		p, err := l.acquire(ctx, testPatience, c, nil)
		done <- attempt{p, err, time.Since(started)}
	}()
	synctest.Wait()
	return done
}

func taken(t *testing.T, l *limiter, c claim) (release func()) {
	t.Helper()
	select {
	case a := <-try(t.Context(), l, c):
		if a.err != nil {
			t.Fatal(a.err)
		}
		return a.release
	default:
		t.Fatal("it has to wait")
		return nil
	}
}

func TestWaitingForOwnQueries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter()
		release := taken(t, l, on("a", "c", 2, false))
		first, second := try(t.Context(), l, on("a", "c", 2, false)), try(t.Context(), l, on("a", "c", 2, false))
		time.Sleep(4 * time.Minute)
		release()
		synctest.Wait()
		got := <-first // In the order in which they came.
		if got.err != nil || got.took != 4*time.Minute || len(second) > 0 {
			t.Fatalf("the first one: %v after %s", got.err, got.took)
		}
		// Nobody waits forever.
		if got := <-second; !errors.As(got.err, new(*BusyError)) || got.took != 5*time.Minute {
			t.Errorf("the second one: %v after %s", got.err, got.took)
		}
		got.release()
		if len(l.used) != 0 || len(l.waiting) != 0 {
			t.Errorf("%v are left, and %d wait", l.used, len(l.waiting))
		}
	})
}

func TestWaitingForOthersIsShort(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter()
		own, other := taken(t, l, on("a", "c", 2, false)), taken(t, l, on("b", "c", 2, false))
		// A third person is only held back by others.
		if got := <-try(t.Context(), l, on("x", "c", 2, false)); !errors.As(got.err, new(*BusyError)) || got.took != 10*time.Second {
			t.Errorf("%v after %s", got.err, got.took)
		}
		// Who waits for their own query can lose the place to someone who came before. From
		// then on others are in the way.
		before := try(t.Context(), l, on("x", "c", 2, false))
		done := try(t.Context(), l, on("a", "c", 2, false))
		time.Sleep(9 * time.Second)
		own()
		if got := <-before; got.err != nil {
			t.Fatal(got.err)
		}
		if got := <-done; !errors.As(got.err, new(*BusyError)) || got.took != 19*time.Second {
			t.Errorf("%v after %s", got.err, got.took)
		}
		other()
	})
}

func TestWaitingIsBoundedAndEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter()
		release := taken(t, l, on("a", "c", 2, false))
		ctx, cancel := context.WithCancel(t.Context())
		var waiting []<-chan attempt
		for range testPatience.most {
			waiting = append(waiting, try(ctx, l, on("a", "c", 2, false)))
		}
		if got := <-try(t.Context(), l, on("a", "c", 2, false)); !errors.As(got.err, new(*BusyError)) || got.took != 0 {
			t.Errorf("one more: %v after %s", got.err, got.took)
		}
		taken(t, l, on("b", "c", 2, false))()
		cancel()
		for _, done := range waiting {
			if got := <-done; !errors.Is(got.err, context.Canceled) {
				t.Errorf("error = %v", got.err)
			}
		}
		release()
		if len(l.used) != 0 || len(l.waiting) != 0 {
			t.Errorf("%v are left, and %d wait", l.used, len(l.waiting))
		}
	})
}

// The share of a person and that of jobs hold together. The jobs of a person count as theirs.
func TestSharesOfPeopleAndJobs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter()
		job := taken(t, l, on("a", "c", 5, true))
		taken(t, l, on("a", "c", 5, true))
		thirdJob := try(t.Context(), l, on("b", "c", 5, true)) // Half of five are two.
		taken(t, l, on("a", "c", 5, false))
		person := try(t.Context(), l, on("a", "c", 5, false)) // Half of five are three.
		taken(t, l, on("b", "c", 5, false))
		taken(t, l, on("b", "c", 5, false))
		// The connection is full now. A job does not wait as long as a person does.
		if got := <-thirdJob; !errors.As(got.err, new(*BusyError)) || got.took != 10*time.Second {
			t.Errorf("the third job: %v after %s", got.err, got.took)
		}
		lateJob := try(t.Context(), l, on("b", "c", 5, true))
		time.Sleep(time.Second)
		job()
		synctest.Wait()
		if len(person) != 1 || len(lateJob) != 0 {
			t.Error("the place did not go to the person")
		}
		if got := <-lateJob; got.err == nil {
			t.Error("there was no place for the job")
		}
	})
}

// What Plotgres reads for somebody waits for the only place if their own query has it.
func TestBorrowingWaitsForOwnQueries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter()
		borrow := claim{principal: "a", demands: []demand{
			{principalConnection("a", Connection{ID: "c"}), 1000}, {limitKey{LimitConnection, "c"}, 1},
		}}
		release := taken(t, l, on("a", "c", 1, false))
		done := try(t.Context(), l, borrow)
		time.Sleep(time.Minute)
		release()
		if got := <-done; got.err != nil {
			t.Error(got.err)
		} else {
			got.release()
		}
		defer taken(t, l, on("b", "c", 1, false))()
		if got := <-try(t.Context(), l, borrow); got.err == nil || got.took != 10*time.Second {
			t.Errorf("behind someone else: %v after %s", got.err, got.took)
		}
	})
}

// beside is a claim with one more limit, which several people share. The connection has room.
func beside(principal, shared string) claim {
	c := on(principal, "large", 100, false)
	c.demands = append(c.demands, demand{limitKey{LimitVisitors, shared}, 2})
	return c
}

// Whose queries are in the way decides, whatever the limit is.
func TestWhoseQueriesAreInTheWay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter()
		first := taken(t, l, beside("a", "d"))
		second := taken(t, l, beside("a", "d"))
		var told []bool
		done := make(chan attempt, 1)
		started := time.Now()
		go func() {
			p, err := l.acquire(t.Context(), testPatience, beside("a", "d"), func(own bool) { told = append(told, own) })
			done <- attempt{p, err, time.Since(started)}
		}()
		time.Sleep(time.Minute)
		if len(done) > 0 {
			t.Fatal("it did not wait for the person's own queries")
		}
		// Someone else was there before and gets the place, so from then on others are in the way.
		other := beside("b", "d")
		other.turn = turn{arrival: 1}
		before := try(t.Context(), l, other)
		first()
		theirs := <-before
		if theirs.err != nil {
			t.Fatal(theirs.err)
		}
		synctest.Wait()
		theirs.release()
		if got := <-done; got.err != nil {
			t.Fatal(got.err)
		} else {
			got.release()
		}
		if !slices.Equal(told, []bool{true, false}) {
			t.Errorf("it was told %v", told)
		}
		second()
	})
}

// Somebody new waits for at most one query of each of the others, however many those asked for.
func TestEveryoneHasATurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter()
		// Two connections, because what happens on one must not change the turns on the other.
		one := taken(t, l, on("busy", "c", 1, false))
		for range 5 {
			taken(t, l, on("fast", "other", 1, false))()
		}
		waiting := map[string][]<-chan attempt{}
		ask := func(who string, times int) {
			for range times {
				waiting[who] = append(waiting[who], try(t.Context(), l, on(who, "c", 1, false)))
			}
		}
		ask("busy", 3)
		ask("other", 2)
		ask("new", 1)
		order, release := []string{}, one
		for {
			release()
			synctest.Wait()
			next := ""
			for who, all := range waiting {
				if len(all) > 0 && len(all[0]) == 1 {
					next, waiting[who] = who, all[1:]
					release = (<-all[0]).release
				}
			}
			if next == "" {
				break
			}
			order = append(order, next)
		}
		if want := []string{"busy", "other", "new", "busy", "other", "busy"}; !slices.Equal(order, want) {
			t.Errorf("the order was %v instead of %v", order, want)
		}
	})
}

// Somebody who waits for their own queries has many in the queue, while others come and go beside them.
func TestSomebodyNewIsNotBehindAWholeQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter()
		busy := []func(){taken(t, l, on("busy", "c", 4, false)), taken(t, l, on("busy", "c", 4, false))}
		var waiting []<-chan attempt
		for range testPatience.most {
			waiting = append(waiting, try(t.Context(), l, on("busy", "c", 4, false)))
		}
		for range 8 {
			taken(t, l, on("quick", "c", 4, false))()
		}
		others := []func(){taken(t, l, on("b", "c", 4, false)), taken(t, l, on("c", "c", 4, false))}
		newcomer := try(t.Context(), l, on("new", "c", 4, false))
		busy[0]()
		(<-waiting[0]).release()
		synctest.Wait()
		if len(newcomer) != 1 {
			t.Error("somebody new waits behind more than one query of the same person")
		}
		busy[1]()
		others[0]()
		others[1]()
		(<-newcomer).release()
		for _, w := range waiting[1:] {
			(<-w).release()
		}
	})
}

// What somebody gave up does not count: they ask again for a dashboard without going behind everybody.
func TestGivingUpCostsNoTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter()
		release := taken(t, l, on("x", "c", 1, false))
		ctx, cancel := context.WithCancel(t.Context())
		for range 3 {
			try(ctx, l, on("a", "c", 1, false))
		}
		cancel()
		synctest.Wait()
		b := []<-chan attempt{try(t.Context(), l, on("b", "c", 1, false)), try(t.Context(), l, on("b", "c", 1, false))}
		a := try(t.Context(), l, on("a", "c", 1, false))
		release()
		(<-b[0]).release()
		synctest.Wait()
		if len(a) != 1 || len(b[1]) != 0 {
			t.Error("the queries that were given up still count")
		}
		(<-a).release()
		(<-b[1]).release()
	})
}

// Whoever had a place comes back before those who came later, however many wait.
func TestAnotherAttemptKeepsItsTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter()
		p, err := l.acquire(t.Context(), testPatience, on("a", "c", 1, false), nil)
		if err != nil {
			t.Fatal(err)
		}
		var later []<-chan attempt
		for range testPatience.most {
			later = append(later, try(t.Context(), l, on("a", "c", 1, false)))
		}
		p.release()
		had := p.claim
		had.turn = turn{arrival: had.turn.arrival} // As Execution.turn does.
		again := try(t.Context(), l, had)
		running := <-later[0]
		if running.err != nil || len(again) > 0 {
			t.Fatal("the place went to nobody")
		}
		running.release()
		synctest.Wait()
		if len(again) != 1 || len(later[1]) != 0 {
			t.Fatal("the second attempt went to the back")
		}
		(<-again).release()
		for _, done := range later[1:] {
			(<-done).release()
		}
		if len(l.used)+len(l.own)+len(l.waiting) != 0 {
			t.Errorf("%v and %v are left, and %d wait", l.used, l.own, len(l.waiting))
		}
	})
}

// Those who wait for the query of another request count like those who wait for a place.
func TestJoinedRequestsCount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter()
		release := taken(t, l, on("a", "c", 1, false))
		leave, ok := l.join("a", testPatience.most)
		_, second := l.join("a", testPatience.most)
		if !ok || !second {
			t.Fatal("it did not count from zero")
		}
		waiting := try(t.Context(), l, on("a", "c", 1, false))
		if _, ok := l.join("a", testPatience.most); ok {
			t.Error("one more could join")
		}
		busy := new(BusyError)
		if got := <-try(t.Context(), l, on("a", "c", 1, false)); !errors.As(got.err, &busy) || busy.Limit != LimitWaiting {
			t.Errorf("one more could wait: %v", got.err)
		}
		if _, ok := l.join("b", testPatience.most); !ok {
			t.Error("somebody else cannot join")
		}
		leave()
		if _, ok := l.join("a", testPatience.most); !ok {
			t.Error("the place of one that left is lost")
		}
		release()
		(<-waiting).release()
	})
}
