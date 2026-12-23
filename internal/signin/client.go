package signin

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Sealos/plotgres/internal/config"
)

const (
	requestTimeout = 10 * time.Second
	// MaxResponseSize is how much of an answer is read.
	MaxResponseSize = 1 << 20
)

// DialFunc opens a connection, as a pgdial.Dialer does.
type DialFunc func(ctx context.Context, host string, port uint16) (net.Conn, error)

// forHTTP makes dial fit an http.Transport.
func (dial DialFunc) forHTTP(ctx context.Context, _, address string) (net.Conn, error) {
	host, service, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("address of the provider: %w", err)
	}
	port, err := strconv.ParseUint(service, 10, 16)
	if err != nil {
		return nil, fmt.Errorf("port of the provider: %w", err)
	}
	return dial(ctx, host, uint16(port))
}

// NewClient returns a client for the servers of one provider. dial applies the policy for
// outbound connections, which a proxy would get around. No provider has to redirect
// requests of a server, and following one could send the secret elsewhere.
func NewClient(dial DialFunc, issuer string) *http.Client {
	return &http.Client{
		Timeout: requestTimeout,
		Transport: &limitedTransport{issuer, &http.Transport{
			DialContext:            dial.forHTTP,
			ForceAttemptHTTP2:      true,
			TLSHandshakeTimeout:    requestTimeout / 2,
			MaxResponseHeaderBytes: 64 << 10,
			MaxIdleConns:           2,
			IdleConnTimeout:        30 * time.Second,
		}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type limitedTransport struct {
	issuer string
	next   http.RoundTripper
}

func (t *limitedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := CheckAddress(r.URL.String(), t.issuer); err != nil {
		return nil, err
	}
	response, err := t.next.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	response.Body = http.MaxBytesReader(nil, response.Body, MaxResponseSize)
	return response, nil
}

// CheckAddress refuses addresses without TLS, except on the own machine and only if the
// issuer has none either.
func CheckAddress(address, issuer string) error {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return errors.New("the provider names an address that is not valid")
	}
	if parsed.Scheme == "https" || parsed.Scheme == "http" && config.IsLocalhost(parsed.Hostname()) && strings.HasPrefix(issuer, "http://") {
		return nil
	}
	return fmt.Errorf("the provider names an address at %s that does not start with https://", parsed.Host)
}

// HostOf returns the host of an address, or nothing if it has none.
func HostOf(address string) string {
	parsed, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return parsed.Hostname()
}
