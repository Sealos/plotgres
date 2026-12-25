// Package outbound has what every channel needs that sends messages with HTTP: a client that
// reaches only what it may, and words for its errors that contain no address.
package outbound

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/Sealos/plotgres/internal/pgdial"
)

// maxRetryAfter is the longest pause that a receiver can ask for. Most ask for seconds.
const maxRetryAfter = time.Hour

// Network is how to reach a receiver. Dial applies the policy for outbound connections, as
// that of a pgdial.Dialer does. Tests replace it.
type Network struct {
	Dial func(ctx context.Context, host string, port uint16) (net.Conn, error)
	// Roots are the trusted authorities. nil means those of the system.
	Roots *x509.CertPool
	// Plain also allows addresses without TLS. Only for those that whoever runs the server chose.
	Plain bool
}

// NewClient returns a client that sends requests only with TLS, unless the network is Plain, and only to addresses that
// allowed accepts. A proxy from the environment would get around the policy for addresses,
// so it uses none. A redirect could send a secret elsewhere, so it follows none.
func NewClient(network Network, timeout time.Duration, allowed func(*url.URL) bool) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: restricted{allowed, network.Plain, &http.Transport{
			DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
				host, service, err := net.SplitHostPort(address)
				if err != nil {
					return nil, fmt.Errorf("address of a receiver: %w", err)
				}
				port, err := strconv.ParseUint(service, 10, 16)
				if err != nil {
					return nil, fmt.Errorf("port of a receiver: %w", err)
				}
				return network.Dial(ctx, host, uint16(port))
			},
			TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: network.Roots},
			ForceAttemptHTTP2:      true,
			TLSHandshakeTimeout:    timeout / 2,
			MaxResponseHeaderBytes: 64 << 10,
			MaxIdleConns:           2,
			IdleConnTimeout:        30 * time.Second,
		}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type restricted struct {
	allowed func(*url.URL) bool
	plain   bool
	next    *http.Transport
}

var errOtherAddress = errors.New("the address is not one that may get this request")

func (t restricted) RoundTrip(r *http.Request) (*http.Response, error) {
	isEncrypted, isPlain := r.URL.Scheme == "https", r.URL.Scheme == "http"
	if !isEncrypted && (!isPlain || !t.plain) || !t.allowed(r.URL) {
		return nil, errOtherAddress
	}
	return t.next.RoundTrip(r)
}

// CloseIdleConnections is what http.Client.CloseIdleConnections looks for.
func (t restricted) CloseIdleConnections() { t.next.CloseIdleConnections() }

// Describe says why a request failed, without the address, its host or what the name leads
// to: for a webhook, all of it is secret.
func Describe(err error) string {
	var (
		refused     *pgdial.Error
		network     net.Error
		certificate *tls.CertificateVerificationError
		record      tls.RecordHeaderError
	)
	switch {
	case errors.As(err, &refused) && refused.Category == pgdial.NotAllowed:
		return "its host leads to an address that Plotgres may not contact. Some are always refused, and PLOTGRES_ALLOWED_HOSTS decides about the others"
	case errors.As(err, &refused) && refused.Category == pgdial.NameResolution:
		return "its host name cannot be resolved"
	case errors.As(err, &refused) && refused.Category == pgdial.Unreachable:
		return "its host does not accept connections on this port"
	case errors.As(err, &certificate):
		return "its certificate is not valid for the host, or comes from an authority that is not known"
	case errors.As(err, &record):
		return "it does not use TLS"
	case errors.As(err, &refused) && refused.Category == pgdial.TimedOut, errors.As(err, &network) && network.Timeout():
		return "it did not answer in time"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "it closed the connection"
	}
	return "the connection failed"
}

// RetryAfter returns how long a receiver asks to wait, in seconds, or 0 if it does not say.
func RetryAfter(header http.Header) time.Duration {
	seconds, _ := strconv.Atoi(header.Get("Retry-After"))
	return time.Duration(min(max(seconds, 0), int(maxRetryAfter/time.Second))) * time.Second
}
