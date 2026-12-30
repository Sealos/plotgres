package importing

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/guard"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	requestTimeout = time.Minute
	// readTimeout is for everything that one import reads.
	readTimeout = 10 * time.Minute
	// maxAnswer is for one answer, and maxBytes for all of them.
	maxAnswer = 64 << 20
	maxBytes  = 512 << 20
	// inParallel is how many requests there are at once. The other product has work of its own.
	inParallel = 4
)

// asker gets answers from a product. Tests have one with answers that were recorded.
type asker interface {
	// get decodes the answer to a GET request into target.
	get(ctx context.Context, path string, target any) error
	// compile is the only request that is no GET. It changes nothing.
	compile(ctx context.Context, path string, query, target any) error
}

// source is an installation of the other product.
type source struct {
	product Product
	address string
	key     config.Secret
	client  *http.Client
	left    atomic.Int64 // bytes
}

// dialFunc opens a connection, as a pgdial.Dialer does.
type dialFunc func(ctx context.Context, host string, port uint16) (net.Conn, error)

var errAddress = server.Invalid("invalid_address", "Enter the address as in the browser, for example https://metabase.example.org, without a question mark and what follows.")

// parseAddress returns the address of an installation in its canonical form, and where it is.
func parseAddress(text string) (address, place string, err error) {
	parsed, err := url.Parse(strings.TrimSpace(text))
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || len(text) > 1000 {
		return "", "", errAddress
	}
	port := parsed.Port()
	switch {
	case parsed.Scheme == "https" && port == "":
		port = "443"
	case parsed.Scheme == "http" && port == "":
		port = "80"
	case parsed.Scheme != "https" && parsed.Scheme != "http":
		return "", "", errAddress
	}
	parsed.Host = strings.ToLower(parsed.Host)
	return strings.TrimRight(parsed.Scheme+"://"+parsed.Host+parsed.EscapedPath(), "/"), net.JoinHostPort(strings.ToLower(parsed.Hostname()), port), nil
}

func newSource(product Product, address string, key config.Secret, dial dialFunc) *source {
	s := &source{product: product, address: address, key: key, client: &http.Client{
		Timeout: requestTimeout,
		Transport: &http.Transport{ // Without a proxy, which would get around the policy for addresses.
			DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
				host, service, err := net.SplitHostPort(address)
				if err != nil {
					return nil, err
				}
				port, err := strconv.ParseUint(service, 10, 16)
				if err != nil {
					return nil, err
				}
				return dial(ctx, host, uint16(port))
			},
			ForceAttemptHTTP2:      true,
			TLSHandshakeTimeout:    10 * time.Second,
			MaxResponseHeaderBytes: 64 << 10,
			MaxConnsPerHost:        inParallel,
			MaxIdleConnsPerHost:    inParallel,
			IdleConnTimeout:        10 * time.Second,
		},
		// The key must not go anywhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	s.left.Store(maxBytes)
	return s
}

func (s *source) close() { s.client.CloseIdleConnections() }

func sourceError(code, format string, args ...any) error {
	return &server.APIError{Status: http.StatusBadGateway, Code: code, Message: fmt.Sprintf(format, args...)}
}

// errMissing is for an address that the installation does not have.
var errMissing = errors.New("not found")

func (s *source) get(ctx context.Context, path string, target any) error {
	return s.ask(ctx, http.MethodGet, path, nil, target)
}

func (s *source) compile(ctx context.Context, path string, query, target any) error {
	body, err := json.Marshal(query)
	if err != nil {
		return err
	}
	return s.ask(ctx, http.MethodPost, path, body, target)
}

func (s *source) ask(ctx context.Context, method, path string, body []byte, target any) error {
	request, err := http.NewRequestWithContext(ctx, method, s.address+path, bytes.NewReader(body))
	if err != nil {
		return errAddress
	}
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if s.product == Redash {
		request.Header.Set("Authorization", "Key "+string(s.key.Reveal()))
	} else {
		request.Header.Set("X-Api-Key", string(s.key.Reveal()))
	}
	response, err := s.client.Do(request)
	if err != nil {
		return s.explain(ctx, err)
	}
	defer func() { _ = response.Body.Close() }()
	switch code := response.StatusCode; {
	case code >= 300 && code < 400:
		return sourceError("source_redirects", "%s answers at another address than this one. Enter the one that the browser shows once the page is open, including https:// if it has that.", s.product.name())
	case code == http.StatusUnauthorized, code == http.StatusForbidden:
		return sourceError("source_refused", "%s does not accept this key, or the key is not that of an administrator.", s.product.name())
	case code == http.StatusNotFound:
		return errMissing
	case code != http.StatusOK && code != http.StatusAccepted:
		return &refusal{code}
	}
	limited := &countingReader{next: io.LimitReader(response.Body, maxAnswer+1), left: &s.left}
	if err := json.NewDecoder(limited).Decode(target); err != nil {
		switch {
		case ctx.Err() != nil:
			return s.explain(ctx, err)
		case limited.read > maxAnswer || s.left.Load() < 0:
			return sourceError("source_too_large", "%s has more than one import can read.", s.product.name())
		case errors.As(err, new(net.Error)):
			return s.explain(ctx, err)
		}
		return s.unexpected()
	}
	return nil
}

func (s *source) unexpected() error {
	return sourceError("source_unexpected", "This address does not answer like %s in a version that Plotgres knows.", s.product.name())
}

// refusal is an answer that says no to one request, and nothing about the others.
type refusal struct{ status int }

func (r *refusal) Error() string { return fmt.Sprintf("the status %d", r.status) }

// explain says what went wrong. Only administrators get here, so they learn why an address is refused.
func (s *source) explain(ctx context.Context, err error) error {
	dial := new(pgdial.Error)
	switch {
	case errors.As(err, &dial):
		return sourceError("source_unreachable", "Plotgres cannot reach this address: %s.", dial.Detail())
	case errors.Is(ctx.Err(), context.Canceled):
		return ctx.Err()
	case errors.As(err, new(*tls.CertificateVerificationError)):
		return sourceError("source_certificate", "The certificate of this address is not valid, or comes from an authority that Plotgres does not know.")
	case errors.Is(err, context.DeadlineExceeded), isTimeout(err):
		return s.tooSlow()
	}
	return sourceError("source_unreachable", "Plotgres cannot read from this address. Check whether it begins with http:// or with https://.")
}

func isTimeout(err error) bool {
	var timeout net.Error
	return errors.As(err, &timeout) && timeout.Timeout()
}

type countingReader struct {
	next io.Reader
	read int64
	left *atomic.Int64
}

func (r *countingReader) Read(p []byte) (int, error) {
	n, err := r.next.Read(p)
	r.read += int64(n)
	if r.left.Add(-int64(n)) < 0 {
		return n, errors.New("too many bytes")
	}
	return n, err
}

// each runs f for all numbers below count, some at once. It returns the first error, and starts no more after one.
func each(ctx context.Context, count int, f func(ctx context.Context, i int) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var (
		wg   sync.WaitGroup
		next atomic.Int64
	)
	for range min(inParallel, count) {
		wg.Go(guard.Of(ctx).Wrap(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= count {
					return
				}
				if err := f(ctx, i); err != nil {
					cancel(err)
				}
			}
		}))
	}
	wg.Wait()
	return context.Cause(ctx)
}

// readAll reads and converts everything. Once there is no time left, it says so.
func (s *source) readAll(ctx context.Context) (*found, error) {
	f, err := readFrom(ctx, s.product, s)
	if errors.Is(err, context.DeadlineExceeded) {
		return nil, s.tooSlow()
	}
	return f, err
}

func (s *source) tooSlow() error {
	return sourceError("source_too_slow", "%s did not answer in time.", s.product.name())
}
