package jshost

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"syscall/js"
)

const bufferSize = 64 << 10

// NewRequest returns a function that sends a request to the server. Its arguments are the method, the URL, the
// headers as an array of pairs, the body, and the callbacks
//
//	onHead(status, headers), onData(bytes), onEnd(error or null)
//
// The body is null, a Uint8Array, or a function that returns a promise of the next Uint8Array, and of null at the end.
// If onData returns a promise, nothing more is read until it settles. The function returns another one that gives the
// request up.
//
// from is the address that the server sees as that of the client. With nil it is 127.0.0.1.
func NewRequest(from net.Addr) js.Func {
	// With a dialer of its own, the transport does not use the fetch function of JavaScript.
	transport := &http.Transport{
		DialContext:         (&net.Dialer{LocalAddr: from}).DialContext,
		DisableCompression:  true,
		MaxIdleConnsPerHost: 64,
		ReadBufferSize:      bufferSize,
	}
	return js.FuncOf(func(_ js.Value, arguments []js.Value) any {
		onHead, onData, onEnd := arguments[4], arguments[5], arguments[6]
		ctx, cancel := context.WithCancel(context.Background())
		r, err := newRequest(ctx, latin1(arguments[0]), latin1(arguments[1]), arguments[2], arguments[3])
		release := js.FuncOf(func(js.Value, []js.Value) any {
			cancel()
			return nil
		})
		go func() {
			defer release.Release()
			defer cancel()
			if err != nil { // The method or the URL is not valid, which the server would say too.
				onHead.Invoke(http.StatusBadRequest, js.Global().Get("Array").New())
				err = nil
			} else {
				err = send(transport, r, onHead, onData)
			}
			if err != nil {
				onEnd.Invoke(err.Error())
				return
			}
			onEnd.Invoke(js.Null())
		}()
		return release
	})
}

func newRequest(ctx context.Context, method, url string, headers, body js.Value) (*http.Request, error) {
	r, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return nil, err
	}
	for i := range headers.Length() {
		r.Header.Add(latin1(headers.Index(i).Index(0)), latin1(headers.Index(i).Index(1)))
	}
	if host := r.Header.Get("Host"); host != "" {
		r.Host = host
	}
	if r.Header.Get("User-Agent") == "" {
		r.Header["User-Agent"] = []string{""} // Otherwise Go names itself.
	}
	if body.Type() == js.TypeFunction {
		r.Body, r.ContentLength = &pulled{next: body}, -1
		if length, err := strconv.ParseInt(r.Header.Get("Content-Length"), 10, 64); err == nil {
			r.ContentLength = length
		}
	} else if !body.IsNull() {
		data := ToBytes(body)
		r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(data)), int64(len(data))
	}
	if r.ContentLength == 0 {
		r.Body = nil // Otherwise Go looks whether there is something all the same.
	}
	return r, nil
}

func send(transport *http.Transport, r *http.Request, onHead, onData js.Value) error {
	response, err := transport.RoundTrip(r)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()

	pairs := js.Global().Get("Array").New()
	for name, values := range response.Header {
		for _, value := range values {
			pairs.Call("push", js.ValueOf([]any{name, fromLatin1(value)}))
		}
	}
	onHead.Invoke(response.StatusCode, pairs)
	buffer := make([]byte, bufferSize)
	for {
		n, err := response.Body.Read(buffer)
		if n > 0 {
			if taken := onData.Invoke(FromBytes(buffer[:n])); taken.Type() == js.TypeObject {
				if _, err := Await(taken); err != nil {
					return err
				}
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

// pulled is a body that JavaScript gives in parts, each when it is needed.
type pulled struct {
	next js.Value
	rest []byte
	err  error
}

func (p *pulled) Read(b []byte) (int, error) {
	for len(p.rest) == 0 && p.err == nil {
		part, err := Await(p.next.Invoke())
		switch {
		case err != nil:
			p.err = err
		case part.IsNull():
			p.err = io.EOF
		default:
			p.rest = ToBytes(part)
		}
	}
	if len(p.rest) == 0 {
		return 0, p.err
	}
	n := copy(b, p.rest)
	p.rest = p.rest[n:]
	return n, nil
}

func (p *pulled) Close() error { return nil }

// latin1 returns the bytes of a header or an address. JavaScript has a character for each of them.
func latin1(value js.Value) string {
	text := value.String()
	if isASCII(text) {
		return text
	}
	data := make([]byte, 0, len(text))
	for _, character := range text {
		data = append(data, byte(character)) //nolint:gosec // Node has no others there.
	}
	return string(data)
}

func fromLatin1(text string) string {
	if isASCII(text) {
		return text
	}
	characters := make([]rune, len(text))
	for i := range len(text) {
		characters[i] = rune(text[i])
	}
	return string(characters)
}

func isASCII(text string) bool {
	for i := range len(text) {
		if text[i] >= 0x80 {
			return false
		}
	}
	return true
}
