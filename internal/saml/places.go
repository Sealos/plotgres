package saml

import (
	"slices"
	"sync"

	"github.com/Sealos/plotgres/internal/auth"
)

const (
	// maxArriving is how many large bodies are received at once. Anyone can send one, and as
	// slowly as they like.
	maxArriving = 100
	// maxWorking is how many sign-ins are checked at once. Their bodies have arrived.
	maxWorking = 50
	// maxRenewing is how many of them can wait for new metadata, which anyone can cause with
	// a wrong signature. The others need none.
	maxRenewing = 10
)

// arrivals limits how many large requests wait for their client. It never refuses one: the
// one that takes longest has to go instead. So whoever sends slowly only gets in the way of
// themselves, also if everyone seems to have the same address behind a proxy.
type arrivals struct {
	mu      sync.Mutex
	waiting []*arrival // the oldest first
}

type arrival struct {
	client string
	// stop makes the connection fail at once.
	stop func()
}

// start adds a request. stop is called if it has to make room, and never after end.
func (a *arrivals) start(clientIP string, stop func()) *arrival {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.waiting) >= maxArriving {
		a.makeRoom()
	}
	added := &arrival{auth.AddressKey(clientIP), stop}
	a.waiting = append(a.waiting, added)
	return added
}

// makeRoom ends the oldest request of the client that has the most.
func (a *arrivals) makeRoom() {
	count := map[string]int{}
	most := 0
	for _, one := range a.waiting {
		count[one.client]++
		most = max(most, count[one.client])
	}
	at := slices.IndexFunc(a.waiting, func(one *arrival) bool { return count[one.client] == most })
	a.waiting[at].stop()
	a.waiting = slices.Delete(a.waiting, at, at+1)
}

// has reports whether a request did not have to make room.
func (a *arrivals) has(one *arrival) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Contains(a.waiting, one)
}

// end removes a request, and reports whether it was still there.
func (a *arrivals) end(one *arrival) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	at := slices.Index(a.waiting, one)
	if at < 0 {
		return false
	}
	a.waiting = slices.Delete(a.waiting, at, at+1)
	return true
}
