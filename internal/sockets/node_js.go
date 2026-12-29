//go:build nodehost

// Package sockets opens the connections of the server to everything outside. Go's net package connects only within the
// program when it runs in JavaScript, so here Node.js opens them. node/packages/core/src/sockets.ts is the other half.
package sockets

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"sync"
	"syscall"
	"syscall/js"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/jshost"
)

const (
	// Node stops reading from the network when this much waits for Go, and goes on when less than resumeBelow is left.
	pauseAbove  = 256 << 10
	resumeBelow = 64 << 10
	// writeSize is the most that is passed to Node at once.
	writeSize = 64 << 10
)

// node has the functions of node/packages/core/src/sockets.ts. There is one callback for each kind of event and not for each connection,
// because a js.Func has to be released, and is easy to forget.
var (
	node    js.Value
	mu      sync.Mutex // Protects what is below. JavaScript calls back from one goroutine, which must not wait for long.
	last    int
	conns   = map[int]*conn{}
	lookups = map[int]chan<- found{}
)

type found struct {
	addresses []netip.Addr
	err       error
}

// Connect must be called before anything connects. sockets is what node/packages/core/src/sockets.ts exports, and gets the callbacks.
func Connect(sockets js.Value) {
	node = sockets
	on := func(name string, f func(c *conn, arguments []js.Value)) {
		node.Set(name, js.FuncOf(func(_ js.Value, arguments []js.Value) any {
			mu.Lock()
			c := conns[arguments[0].Int()]
			mu.Unlock()
			if c != nil { // Otherwise Go closed it in the meantime.
				c.mu.Lock()
				defer c.mu.Unlock()
				f(c, arguments[1:])
				c.changed.Broadcast()
			}
			return nil
		}))
	}
	on("opened", func(c *conn, _ []js.Value) { c.opened, c.writable = true, true })
	on("received", func(c *conn, arguments []js.Value) {
		data := jshost.ToBytes(arguments[0])
		c.received = append(c.received, data)
		c.waiting += len(data)
		if c.waiting > pauseAbove && !c.paused {
			c.paused = true
			node.Call("pause", c.id)
		}
	})
	on("drained", func(c *conn, _ []js.Value) { c.writable = true })
	on("ended", func(c *conn, _ []js.Value) { c.ended = true })
	on("failed", func(c *conn, arguments []js.Value) { c.failure = failure(arguments[0].String(), arguments[1].String()) })
	node.Set("found", js.FuncOf(func(_ js.Value, arguments []js.Value) any {
		id := arguments[0].Int()
		mu.Lock()
		answer := lookups[id]
		delete(lookups, id)
		mu.Unlock()
		if answer == nil {
			return nil
		}
		if code := arguments[1]; !code.IsNull() {
			answer <- found{err: &net.DNSError{
				Err: code.String(), IsNotFound: code.String() == "ENOTFOUND" || code.String() == "ENODATA", IsTemporary: code.String() == "EAI_AGAIN",
			}}
			return nil
		}
		var addresses []netip.Addr
		for i := range arguments[2].Length() {
			if address, err := netip.ParseAddr(arguments[2].Index(i).String()); err == nil {
				addresses = append(addresses, address)
			}
		}
		answer <- found{addresses: addresses}
		return nil
	}))
}

// errnos are the errors that the rest of the server looks for, or that explain something. Node names them like C does.
var errnos = map[string]syscall.Errno{
	"EACCES": syscall.EACCES, "EADDRNOTAVAIL": syscall.EADDRNOTAVAIL, "ECONNABORTED": syscall.ECONNABORTED, "ECONNREFUSED": syscall.ECONNREFUSED,
	"ECONNRESET": syscall.ECONNRESET, "EHOSTDOWN": syscall.EHOSTDOWN, "EHOSTUNREACH": syscall.EHOSTUNREACH, "EMFILE": syscall.EMFILE,
	"ENETDOWN": syscall.ENETDOWN, "ENETUNREACH": syscall.ENETUNREACH, "ENOENT": syscall.ENOENT, "EPERM": syscall.EPERM, "EPIPE": syscall.EPIPE,
	"ETIMEDOUT": syscall.ETIMEDOUT,
}

func failure(code, message string) error {
	if errno, ok := errnos[code]; ok {
		return errno
	}
	return errors.New(message)
}

// Dial connects to an address. It refuses a name, because then Node would look it up, and nobody would check where it leads.
func Dial(ctx context.Context, network, address string) (net.Conn, error) {
	var (
		remote     net.Addr
		host, port = address, 0
	)
	if network == "unix" {
		remote = &net.UnixAddr{Name: address, Net: network}
	} else {
		parsed, err := netip.ParseAddrPort(address)
		if err != nil || parsed.Port() == 0 { // Without a port, JavaScript would take it for the path of a Unix socket.
			return nil, &net.OpError{Op: "dial", Net: network, Err: errors.New("only an address with a port can be dialled, not a name")}
		}
		remote, host, port = net.TCPAddrFromAddrPort(parsed), parsed.Addr().String(), int(parsed.Port())
	}
	fail := func(err error) (net.Conn, error) {
		if errno, ok := errors.AsType[syscall.Errno](err); ok {
			err = os.NewSyscallError("connect", errno)
		}
		return nil, &net.OpError{Op: "dial", Net: network, Addr: remote, Err: err}
	}
	if ctx.Err() != nil {
		return fail(ctx.Err())
	}

	c := &conn{remote: remote, network: network}
	c.changed.L = &c.mu
	mu.Lock()
	last++
	c.id = last
	conns[c.id] = c
	mu.Unlock()
	node.Call("open", c.id, host, port)
	defer context.AfterFunc(ctx, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.changed.Broadcast()
	})()
	c.mu.Lock()
	for !c.opened && c.failure == nil && ctx.Err() == nil {
		c.changed.Wait()
	}
	opened, err := c.opened && ctx.Err() == nil, c.failure
	c.mu.Unlock()
	if opened {
		return c, nil
	}
	_ = c.Close()
	if err == nil {
		err = ctx.Err()
	}
	return fail(err)
}

// Lookup returns the addresses of a name.
func Lookup(ctx context.Context, name string) ([]netip.Addr, error) {
	answer := make(chan found, 1)
	mu.Lock()
	last++
	id := last
	lookups[id] = answer
	mu.Unlock()
	node.Call("lookup", id, name)
	select {
	case f := <-answer:
		if failed, ok := errors.AsType[*net.DNSError](f.err); ok {
			failed.Name = name
		}
		return f.addresses, f.err
	case <-ctx.Done():
		mu.Lock()
		delete(lookups, id)
		mu.Unlock()
		return nil, &net.DNSError{Err: ctx.Err().Error(), Name: name, IsTimeout: errors.Is(ctx.Err(), context.DeadlineExceeded)}
	}
}

// Use makes pgconn connect like this package.
func Use(config *pgconn.Config) {
	config.DialFunc = Dial
	config.LookupFunc = func(ctx context.Context, host string) ([]string, error) {
		if _, err := netip.ParseAddr(host); err == nil {
			return []string{host}, nil
		}
		addresses, err := Lookup(ctx, host)
		names := make([]string, len(addresses))
		for i, address := range addresses {
			names[i] = address.String()
		}
		return names, err
	}
}

// conn is a connection of Node.
type conn struct {
	id      int
	network string
	remote  net.Addr

	mu      sync.Mutex
	changed sync.Cond // After every change of what is below.

	opened, paused, ended, writable, closed bool

	received    [][]byte
	waiting     int // Bytes in received.
	failure     error
	read, write deadline
}

type deadline struct {
	timer   *time.Timer
	expired bool
}

func (c *conn) fail(operation string, err error) error {
	if errno, ok := errors.AsType[syscall.Errno](err); ok {
		err = os.NewSyscallError(operation, errno)
	}
	return &net.OpError{Op: operation, Net: c.network, Addr: c.remote, Err: err}
}

func (c *conn) Read(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for {
		switch {
		case c.closed:
			return 0, c.fail("read", net.ErrClosed)
		case c.read.expired:
			return 0, c.fail("read", os.ErrDeadlineExceeded)
		case len(p) == 0:
			return 0, nil
		case c.waiting > 0:
			n := 0
			for n < len(p) && len(c.received) > 0 {
				copied := copy(p[n:], c.received[0])
				n += copied
				if c.received[0] = c.received[0][copied:]; len(c.received[0]) == 0 {
					c.received[0] = nil
					c.received = c.received[1:]
				}
			}
			if c.waiting -= n; c.paused && c.waiting < resumeBelow {
				c.paused = false
				node.Call("resume", c.id)
			}
			return n, nil
		case c.failure != nil:
			return 0, c.fail("read", c.failure)
		case c.ended:
			return 0, io.EOF
		}
		c.changed.Wait()
	}
}

func (c *conn) Write(p []byte) (written int, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for {
		switch {
		case c.closed:
			return written, c.fail("write", net.ErrClosed)
		case c.write.expired:
			return written, c.fail("write", os.ErrDeadlineExceeded)
		case c.failure != nil:
			return written, c.fail("write", c.failure)
		case written == len(p):
			return written, nil
		case c.writable:
			part := p[written:min(written+writeSize, len(p))]
			c.writable = node.Call("write", c.id, jshost.FromBytes(part)).Bool()
			written += len(part)
		default:
			c.changed.Wait()
		}
	}
}

// CloseWrite tells the other side that nothing more comes. It can still answer.
func (c *conn) CloseWrite() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return c.fail("close", net.ErrClosed)
	}
	node.Call("end", c.id)
	return nil
}

// Close lets Node send what was written before, as an operating system does.
func (c *conn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return c.fail("close", net.ErrClosed)
	}
	c.closed = true
	c.received, c.waiting = nil, 0
	c.read.stop()
	c.write.stop()
	c.changed.Broadcast()
	mu.Lock()
	delete(conns, c.id)
	mu.Unlock()
	node.Call("close", c.id)
	return nil
}

func (c *conn) LocalAddr() net.Addr  { return &net.TCPAddr{} } // Nobody asks for it.
func (c *conn) RemoteAddr() net.Addr { return c.remote }

func (c *conn) SetDeadline(t time.Time) error {
	return errors.Join(c.SetReadDeadline(t), c.SetWriteDeadline(t))
}
func (c *conn) SetReadDeadline(t time.Time) error  { return c.set(&c.read, t) }
func (c *conn) SetWriteDeadline(t time.Time) error { return c.set(&c.write, t) }

func (d *deadline) stop() {
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
}

func (c *conn) set(d *deadline, t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return c.fail("set", net.ErrClosed)
	}
	d.stop()
	left := time.Until(t)
	d.expired = !t.IsZero() && left <= 0
	if !t.IsZero() && left > 0 {
		var timer *time.Timer
		timer = time.AfterFunc(left, func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			if d.timer == timer { // Otherwise there is another deadline by now.
				d.expired = true
				c.changed.Broadcast()
			}
		})
		d.timer = timer
	}
	c.changed.Broadcast()
	return nil
}
