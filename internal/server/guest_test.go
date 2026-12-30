package server

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAPathThatWasTakenOffComesBack(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ asked, prefix, want string }{
		{"/analytics/a%2Fb?q=1", "/analytics", "/analytics/a%2Fb"},
		{"/analytics/a", "/analytics/", "/analytics/a"},
		{"/analytics/", "/analytics", "/analytics/"},
		{"/analytics/", "/analytics/", "/analytics/"},
		{"/analytics", "/analytics", "/analytics"},
		{"/analytics/a", "", "/analytics/a"},
		{"/other/analytics/a", "/other", "/analytics/a"}, // Only what is the path of Plotgres comes back.
		{"/x/a", "/x", "/a"},
	} {
		var got string
		handler := http.StripPrefix(test.prefix, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			got = wholeAddress("/analytics", r).EscapedPath()
		}))
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", test.asked, nil))
		if got != test.want {
			t.Errorf("%s without %q is %s, want %s", test.asked, test.prefix, got, test.want)
		}
	}
}

func TestTheClientOfAGuest(t *testing.T) {
	t.Parallel()
	var got string
	options := testOptions(Route{Method: "POST", Path: "/api/test", Access: Public, Handler: http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = ClientIP(r.Context())
	})})
	options.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}
	s, err := New(options)
	if err != nil {
		t.Fatal(err)
	}
	handler := s.AsGuest()
	for remote, want := range map[string]string{"203.0.113.7:4000": "203.0.113.7", "203.0.113.7": "203.0.113.7", "127.0.0.1:1": "198.51.100.1", "nobody": ""} {
		r := httptest.NewRequest("POST", "/api/test", nil)
		r.Header.Set("Content-Type", "application/json")
		r.RemoteAddr = remote
		r.Header.Set("X-Forwarded-For", "198.51.100.1")
		handler.ServeHTTP(httptest.NewRecorder(), r)
		if got != want || HasClientAddress(r) != (want != "") {
			t.Errorf("from %s it is %q, want %q", remote, got, want)
		}
	}

	// A proxy on the same machine can use a socket, which has no address.
	socket := filepath.Join(t.TempDir(), "s")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	host := &http.Server{ReadHeaderTimeout: time.Minute, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if known := r.Header.Get("X-Real-IP"); known != "" {
			r.RemoteAddr = known // As middleware does.
		}
		handler.ServeHTTP(w, r)
	})}
	go func() { _ = host.Serve(listener) }()
	defer func() { _ = host.Close() }()
	for header, want := range map[string]string{"": "198.51.100.2", "X-Real-IP: 203.0.113.9\r\n": "203.0.113.9"} {
		conn, err := net.Dial("unix", socket)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(conn, "POST /api/test HTTP/1.1\r\nHost: a\r\n"+header+"Content-Type: application/json\r\nX-Forwarded-For: 198.51.100.2\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		if response, err := http.ReadResponse(bufio.NewReader(conn), nil); err != nil {
			t.Error(err)
		} else {
			_ = response.Body.Close()
		}
		_ = conn.Close()
		if got != want {
			t.Errorf("through a socket it is %q, want %q", got, want)
		}
	}
}

// order notes what a response writer is asked for.
type order struct {
	http.ResponseWriter
	calls []string
}

func (o *order) SetWriteDeadline(at time.Time) error {
	if at.IsZero() {
		o.calls = append(o.calls, "no limit")
	} else {
		o.calls = append(o.calls, "limit")
	}
	return nil
}

func (o *order) WriteHeader(status int) {
	o.calls = append(o.calls, "status")
	o.ResponseWriter.WriteHeader(status)
}

// Middleware can send the status at once, and that can wait for the client like any other write.
func TestTheStatusHasATimeLimit(t *testing.T) {
	t.Parallel()
	to := &order{ResponseWriter: httptest.NewRecorder()}
	(&responseWriter{ResponseWriter: to, timeout: time.Minute}).WriteHeader(http.StatusOK)
	if got := strings.Join(to.calls, ", "); got != "limit, status, no limit" {
		t.Errorf("it did: %s", got)
	}
}
