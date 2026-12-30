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

func guest(t *testing.T, handler http.HandlerFunc, readTimeout time.Duration, change func(*Options)) http.Handler {
	t.Helper()
	options := testOptions(Route{Method: "POST", Path: "/api/test", Access: Public, Handler: handler})
	if change != nil {
		change(&options)
	}
	s, err := newServer(options, readTimeout, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return s.AsGuest()
}

// The time limits of the application are too short for a query, and its server has none for a body.
func TestAGuestHasItsOwnTimeLimits(t *testing.T) {
	t.Parallel()
	read := make(chan error, 1)
	host := httptest.NewUnstartedServer(guest(t, func(w http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(r.Body)
		read <- err
		if err == nil {
			time.Sleep(300 * time.Millisecond)
			_, _ = io.WriteString(w, "late")
		}
	}, 200*time.Millisecond, nil))
	host.Config.WriteTimeout = 50 * time.Millisecond
	for _, version := range []string{"HTTP/1.1", "HTTP/2.0"} {
		if version == "HTTP/1.1" {
			host.EnableHTTP2 = true
			host.StartTLS()
			defer host.Close()
		}
		client := host.Client()
		if version == "HTTP/1.1" {
			client = &http.Client{Transport: &http.Transport{TLSClientConfig: host.Client().Transport.(*http.Transport).TLSClientConfig.Clone(), TLSNextProto: nil}}
			client.Transport.(*http.Transport).Protocols = new(http.Protocols)
			client.Transport.(*http.Transport).Protocols.SetHTTP1(true)
		}
		response, err := client.Post(host.URL+"/api/test", "application/json", strings.NewReader("{}"))
		if err != nil {
			t.Fatalf("%s: %v", version, err)
		}
		content, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if err := <-read; err != nil {
			t.Error(err)
		}
		if err != nil || string(content) != "late" || response.Proto != version {
			t.Errorf("%s: %q, %v", response.Proto, content, err)
		}

		slow, body := io.Pipe()
		go func() {
			// The answer to a body that never ends says nothing that matters here.
			if response, err := client.Post(host.URL+"/api/test", "application/json", slow); err == nil {
				_ = response.Body.Close()
			}
		}()
		_, _ = body.Write([]byte("{"))
		select {
		case err := <-read:
			if err == nil {
				t.Errorf("%s: a body that does not end was read", version)
			}
		case <-time.After(10 * time.Second):
			t.Errorf("%s: a body that does not end is waited for", version)
		}
		_ = body.Close()
	}
}

func TestTheClientOfAGuest(t *testing.T) {
	t.Parallel()
	var got string
	handler := guest(t, func(_ http.ResponseWriter, r *http.Request) { got = ClientIP(r.Context()) }, time.Second, func(o *Options) {
		o.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}
	})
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
	host := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
