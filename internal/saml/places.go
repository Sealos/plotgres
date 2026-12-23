package saml

import (
	"sync"

	"github.com/Sealos/plotgres/internal/auth"
)

const (
	// maxPlaces is how many large requests are held at once, and maxPerAddress how many of
	// one client. Anyone can send one, and as slowly as they like.
	maxPlaces     = 100
	maxPerAddress = 10
)

// places limits how many large requests are held in memory.
type places struct {
	mu     sync.Mutex
	taken  int
	byAddr map[string]int
}

// take returns false if there is no place, also for a client that has too many.
func (p *places) take(clientIP string) (release func(), ok bool) {
	client := auth.AddressKey(clientIP)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.taken == maxPlaces || p.byAddr[client] == maxPerAddress {
		return nil, false
	}
	if p.byAddr == nil {
		p.byAddr = map[string]int{}
	}
	p.taken++
	p.byAddr[client]++
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.taken--
		if p.byAddr[client]--; p.byAddr[client] == 0 {
			delete(p.byAddr, client)
		}
	}, true
}
