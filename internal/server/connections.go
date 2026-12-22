package server

import (
	"container/list"
	"net"
	"net/http"
	"sync"
)

const (
	// maxConnections bounds the memory that strangers can take by opening
	// connections: each can hold a header, a small body and its buffers.
	maxConnections = 2000

	// requestStart is how much net/http reads of a request on a kept connection
	// before it limits the time for the rest. A client that sends less is idle.
	requestStart = 4
)

// limitedListener keeps at most limit connections open. When there are more, it
// closes the one that has been idle longest. It never closes one with a request
// in progress, which the timeouts of the server bound: if all have one, new
// connections wait.
type limitedListener struct {
	net.Listener
	limit int

	mu   sync.Mutex
	open int
	idle *list.List // of *limitedConn, idle longest first

	// room signals that a connection closed or became idle.
	room   chan struct{}
	closed chan struct{}
	close  sync.Once
}

func limitConnections(listener net.Listener, limit int) net.Listener {
	return &limitedListener{
		Listener: listener, limit: limit, idle: list.New(),
		room: make(chan struct{}, 1), closed: make(chan struct{}),
	}
}

// Accept is called by one goroutine only.
func (l *limitedListener) Accept() (net.Conn, error) {
	accepted, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	for {
		conn, longestIdle := l.admit(accepted)
		if conn != nil {
			return conn, nil
		}
		if longestIdle != nil {
			_ = longestIdle.Close()
			continue
		}
		select {
		case <-l.room:
		case <-l.closed:
			_ = accepted.Close()
			return nil, net.ErrClosed
		}
	}
}

// admit returns the connection to serve if there is room for it. Otherwise it
// returns the one to close first, if any is idle.
func (l *limitedListener) admit(accepted net.Conn) (conn, longestIdle *limitedConn) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.open < l.limit {
		l.open++
		conn = &limitedConn{Conn: accepted, listener: l}
		// A new connection is idle until its first request arrives.
		conn.place = l.idle.PushBack(conn)
		return conn, nil
	}
	if front := l.idle.Front(); front != nil {
		longestIdle = front.Value.(*limitedConn)
		longestIdle.leaveIdle()
	}
	return nil, longestIdle
}

func (l *limitedListener) signalRoom() {
	select {
	case l.room <- struct{}{}:
	default:
	}
}

func (l *limitedListener) Close() error {
	l.close.Do(func() { close(l.closed) })
	return l.Listener.Close()
}

type limitedConn struct {
	net.Conn
	listener *limitedListener

	// The mutex of the listener protects these.
	place    *list.Element // In the idle list, or nil.
	received int           // Since it became idle.
	closed   bool
}

func (c *limitedConn) leaveIdle() {
	if c.place != nil {
		c.listener.idle.Remove(c.place)
		c.place = nil
	}
}

func (c *limitedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.listener.mu.Lock()
	defer c.listener.mu.Unlock()
	// net/http reports a request as active only once it has the whole header.
	if c.received += n; c.received >= requestStart {
		c.leaveIdle()
	}
	return n, err
}

func (c *limitedConn) Close() error {
	c.listener.mu.Lock()
	if !c.closed {
		c.closed = true
		c.leaveIdle()
		c.listener.open--
		c.listener.signalRoom()
	}
	c.listener.mu.Unlock()
	return c.Conn.Close()
}

// CloseWrite lets net/http finish a refused request without a reset, which could
// destroy the answer before the client reads it.
func (c *limitedConn) CloseWrite() error {
	if conn, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return conn.CloseWrite()
	}
	return nil
}

// trackIdle is the http.Server.ConnState hook of the connections above.
func trackIdle(conn net.Conn, state http.ConnState) {
	c, ok := conn.(*limitedConn)
	if !ok || (state != http.StateIdle && state != http.StateActive) {
		return
	}
	l := c.listener
	l.mu.Lock()
	defer l.mu.Unlock()
	c.leaveIdle()
	if state == http.StateIdle && !c.closed {
		c.received = 0
		c.place = l.idle.PushBack(c)
		l.signalRoom()
	}
}
