package nodepipe

import (
	"context"
	"net"
	"sync"
)

// listener has connections only from inside the program, so nobody else can reach the server: there is no port, and no
// file of a socket.
type listener struct {
	connections chan net.Conn
	closed      chan struct{}
	close       sync.Once
	peer        net.Addr
}

func newListener(peer net.Addr) *listener {
	return &listener{connections: make(chan net.Conn), closed: make(chan struct{}), peer: peer}
}

// dial waits until the server takes the connection.
func (l *listener) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	here, there := net.Pipe()
	select {
	case l.connections <- connection{there, l.peer}:
		return here, nil
	case <-l.closed:
		return nil, net.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (l *listener) Accept() (net.Conn, error) {
	select {
	case c := <-l.connections:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *listener) Close() error {
	l.close.Do(func() { close(l.closed) })
	return nil
}

func (l *listener) Addr() net.Addr { return nowhere{} }

type connection struct {
	net.Conn
	peer net.Addr
}

func (c connection) RemoteAddr() net.Addr { return c.peer }

// nowhere is for the log.
type nowhere struct{}

func (nowhere) Network() string { return "pipe" }
func (nowhere) String() string  { return "only the Node process that started this program" }
