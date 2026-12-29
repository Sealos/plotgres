package nodepipe

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync"
)

// exchange is a request and its answer.
type exchange struct {
	number uint64
	host   *Host
	ctx    context.Context //nolint:containedctx // It is that of the request.
	cancel context.CancelFunc

	// parts has the next part of the body, and nil at its end. Node sends one only when it was asked.
	parts chan []byte
	rest  []byte
	ended bool

	mu      sync.Mutex
	waiting int // Bytes that Node has and the client does not.
	room    chan struct{}
}

var buffers = sync.Pool{New: func() any { return new([headerSize + partSize]byte) }}

func (e *exchange) run(r request, body []byte) error {
	sent, err := e.request(r, body)
	if err != nil { // The method or the address is not valid, which the server would say too.
		return e.host.out.writeJSON(toHead, e.number, answerHead{http.StatusBadRequest, [][2]string{}})
	}
	response, err := e.host.transport.RoundTrip(sent)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()

	head := answerHead{response.StatusCode, [][2]string{}}
	for name, values := range response.Header {
		for _, value := range values {
			head.Headers = append(head.Headers, [2]string{name, toCharacters(value)})
		}
	}
	if err := e.host.out.writeJSON(toHead, e.number, head); err != nil {
		return err
	}
	buffer := buffers.Get().(*[headerSize + partSize]byte)
	defer buffers.Put(buffer)
	for {
		n, err := response.Body.Read(buffer[headerSize:])
		if n > 0 {
			if err := e.host.out.inPlace(toData, e.number, buffer[:headerSize+n]); err != nil {
				return err
			}
			if err := e.sent(n); err != nil {
				return err
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func (e *exchange) request(from request, body []byte) (*http.Request, error) {
	r, err := http.NewRequestWithContext(e.ctx, toBytes(from.Method), "http://localhost"+toBytes(from.URL), nil)
	if err != nil {
		return nil, err
	}
	for _, header := range from.Headers {
		r.Header.Add(toBytes(header[0]), toBytes(header[1]))
	}
	if host := r.Header.Get("Host"); host != "" {
		r.Host = host
	}
	if r.Header.Get("User-Agent") == "" {
		r.Header["User-Agent"] = []string{""} // Otherwise Go names itself.
	}
	if len(body) > 0 {
		r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	}
	if from.InParts {
		r.ContentLength = -1
		if length, err := strconv.ParseInt(r.Header.Get("Content-Length"), 10, 64); err == nil {
			r.ContentLength = length
		}
		if r.ContentLength != 0 { // Otherwise Go looks whether there is something all the same.
			r.Body = e
		}
	}
	return r, nil
}

// Read asks Node for the next part of the body when the server wants it.
func (e *exchange) Read(b []byte) (int, error) {
	for len(e.rest) == 0 {
		if e.ended {
			return 0, io.EOF
		}
		if err := e.host.out.write(toMore, e.number, nil); err != nil {
			return 0, err
		}
		select {
		case e.rest = <-e.parts:
			e.ended = e.rest == nil
		case <-e.ctx.Done():
			return 0, e.ctx.Err()
		}
	}
	n := copy(b, e.rest)
	e.rest = e.rest[n:]
	return n, nil
}

// Close makes the exchange the body of a request.
func (e *exchange) Close() error { return nil }

func (e *exchange) give(part []byte) {
	select {
	case e.parts <- part:
	default: // Nobody asked for it.
	}
}

// sent waits while the client has too much to take.
func (e *exchange) sent(n int) error {
	e.mu.Lock()
	e.waiting += n
	e.mu.Unlock()
	for {
		e.mu.Lock()
		waiting := e.waiting
		e.mu.Unlock()
		if waiting < mostWaiting {
			return nil
		}
		select {
		case <-e.room:
		case <-e.ctx.Done():
			return e.ctx.Err()
		}
	}
}

func (e *exchange) taken(n int) {
	e.mu.Lock()
	e.waiting -= n
	e.mu.Unlock()
	select {
	case e.room <- struct{}{}:
	default:
	}
}
