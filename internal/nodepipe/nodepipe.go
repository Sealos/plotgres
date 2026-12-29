// Package nodepipe lets the server run as a child of a Node process, for the npm packages: see
// docs/adr/0064-in-a-node-process.md. Node passes the settings and all requests on through the standard input, and gets
// the answers from the standard output. The log goes to the standard error output as always. So no port is open, no
// secret is in the arguments or the environment, and the program ends when Node does. The other half is in
// node/packages/core/src/program.ts.
package nodepipe

import (
	"bufio"
	"context"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	// partSize is the most that is read of an answer at once.
	partSize = 64 << 10
	// mostWaiting is how much of an answer can wait for a client. Then the server waits, as it does for a full socket.
	mostWaiting = 256 << 10
	// timeAlone is how long the program can take to end after Node is gone.
	timeAlone = 5 * time.Second
	// timeToFinish is how long a slow client can take for the end of its answer after the server has ended.
	timeToFinish = 8 * time.Second
)

// peer is the address from which every request seems to come. Node adds the address of the client to X-Forwarded-For and
// names this one as a proxy, see node/packages/core/src/options.ts.
var peer = &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 1}

// Host is the Node process.
type Host struct {
	in        *bufio.Reader
	out       *writer
	listener  *listener
	transport *http.Transport

	mu      sync.Mutex
	running map[uint64]*exchange
	settled func(context.Context)
	all     sync.WaitGroup
}

// Connect says hello and waits for the settings, which it puts into the environment of this process. Before the hello,
// nothing has happened. So if it does not come, Node can take the WebAssembly without starting anything twice.
func Connect(in io.Reader, out io.Writer) (*Host, error) {
	h := newHost(in, out)
	if err := h.out.write(toHello, 0, nil); err != nil {
		return nil, err
	}
	first, err := readFrame(h.in, mostSettings)
	if err != nil {
		return nil, err
	}
	if first.kind != fromSettings {
		return nil, errors.New("the settings have to come first")
	}
	return h, first.apply()
}

func newHost(in io.Reader, out io.Writer) *Host {
	l := newListener(peer)
	return &Host{
		in: bufio.NewReaderSize(in, partSize), out: &writer{to: out}, listener: l, running: map[uint64]*exchange{},
		transport: &http.Transport{
			DialContext:         l.dial,
			DisableCompression:  true,
			MaxIdleConnsPerHost: 64,
			ReadBufferSize:      partSize,
			IdleConnTimeout:     time.Minute, // Before the server closes them, so that no request meets a closed one.
		},
	}
}

// apply makes the settings those of this process. The operating system shows others only the environment from its start.
func (f frame) apply() error {
	var s settings
	if err := json.Unmarshal(f.content, &s); err != nil {
		return errors.New("the settings cannot be read") // The error could quote them.
	}
	for _, setting := range s.Settings {
		// Others could mean something to the PostgreSQL driver or to Go.
		if !strings.HasPrefix(setting[0], "PLOTGRES_") {
			return errors.New("there is a setting that is not of Plotgres")
		}
		if err := os.Setenv(setting[0], setting[1]); err != nil {
			return fmt.Errorf("the setting %s cannot be used: %w", setting[0], err)
		}
	}
	authorities := x509.NewCertPool()
	if !authorities.AppendCertsFromPEM([]byte(s.Certificates)) {
		return errors.New("there are no authorities for TLS")
	}
	// They replace those of the system, which Node has put among them, so that both versions trust the same.
	if err := os.Setenv("GODEBUG", "x509usefallbackroots=1"); err != nil {
		return err
	}
	x509.SetFallbackRoots(authorities)
	return nil
}

// WhenAnswered takes a function that waits until nothing goes on any more that an answer has left behind. No address of the
// server tells that, because the time that it takes can show whether an account exists.
func (h *Host) WhenAnswered(wait func(context.Context)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.settled = wait
}

func (h *Host) settle(number uint64) {
	h.mu.Lock()
	wait := h.settled
	h.mu.Unlock()
	if wait != nil {
		wait(context.Background())
	}
	_ = h.out.write(toSettled, number, nil)
}

// Listener has the requests of Node.
func (h *Host) Listener() net.Listener { return h.listener }

// Listen passes requests on until Node is gone. The context that it returns ends when the server has to stop.
func (h *Host) Listen(parent context.Context) context.Context {
	ctx, stop := context.WithCancel(parent)
	go func() {
		defer stop()
		_ = h.receive(stop) // Whatever is wrong with the pipe, nobody is there any more.
		time.AfterFunc(timeAlone, func() { os.Exit(1) })
		// Nobody waits for an answer. The queries that still run end with their requests.
		h.cancelAll()
	}()
	go h.tellWhenReady(ctx)
	return ctx
}

func (h *Host) receive(stop func()) error {
	for {
		f, err := readFrame(h.in, mostContent)
		if err != nil {
			return err
		}
		switch f.kind {
		case fromStop:
			stop()
		case fromSettle:
			go h.settle(f.number)
		case fromRequest:
			var r request
			if err := json.Unmarshal(f.content, &r); err != nil {
				return fmt.Errorf("read a request: %w", err)
			}
			h.start(f.number, r)
		default:
			h.mu.Lock()
			e := h.running[f.number]
			h.mu.Unlock()
			if e == nil {
				continue // It ended in the meantime.
			}
			if err := e.receive(f); err != nil {
				return err
			}
		}
	}
}

func (h *Host) start(number uint64, r request) {
	ctx, cancel := context.WithCancel(context.Background())
	e := &exchange{number: number, host: h, ctx: ctx, cancel: cancel, parts: make(chan []byte, 1), room: make(chan struct{}, 1)}
	h.mu.Lock()
	h.running[number] = e
	h.mu.Unlock()
	h.all.Go(func() {
		defer cancel()
		problem := ""
		if err := e.run(r); err != nil {
			problem = err.Error()
		}
		h.mu.Lock()
		delete(h.running, number)
		h.mu.Unlock()
		_ = h.out.write(toEnd, number, []byte(problem))
	})
}

func (h *Host) cancelAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, e := range h.running {
		e.cancel()
	}
}

// Finish waits until what the server has answered is on its way. Call it when the server has ended.
func (h *Host) Finish() {
	timer := time.AfterFunc(timeToFinish, h.cancelAll)
	defer timer.Stop()
	h.all.Wait()
}

// tellWhenReady asks the server itself, as an orchestrator does.
func (h *Host) tellWhenReady(ctx context.Context) {
	for pause := 5 * time.Millisecond; ; pause = min(2*pause, 100*time.Millisecond) {
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost/readyz", nil)
		if err != nil {
			return
		}
		if response, err := h.transport.RoundTrip(r); err == nil {
			_, _ = io.Copy(io.Discard, response.Body)
			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK {
				_ = h.out.write(toReady, 0, nil)
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
	}
}

// receive takes a frame about a request that runs.
func (e *exchange) receive(f frame) error {
	switch f.kind {
	case fromBody:
		e.give(f.content)
	case fromBodyEnd:
		e.give(nil)
	case fromTaken:
		if len(f.content) != 4 {
			return io.ErrUnexpectedEOF
		}
		e.taken(int(binary.BigEndian.Uint32(f.content)))
	case fromCancel:
		e.cancel()
	default:
		return fmt.Errorf("there is no frame %q", f.kind)
	}
	return nil
}
