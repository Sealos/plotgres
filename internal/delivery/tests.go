package delivery

import (
	"sync"
	"time"
)

// testsPerMinute is enough to try settings, and too little to bother anybody.
const testsPerMinute = 5

// TestLimit bounds the test messages of a channel, for each instance.
type TestLimit struct {
	mu     sync.Mutex
	recent []time.Time // those of the last minute, oldest first
}

// Allow counts a test message, and reports whether it may be sent.
func (l *TestLimit) Allow() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	for len(l.recent) > 0 && now.Sub(l.recent[0]) >= time.Minute {
		l.recent = l.recent[1:]
	}
	if len(l.recent) >= testsPerMinute {
		return false
	}
	l.recent = append(l.recent, now)
	return true
}
