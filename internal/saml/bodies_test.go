package saml

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/server"
)

// patience is below the general time limit of the server for a request, which is 30 seconds,
// and far above those of the tests.
const patience = 20 * time.Second

// listen serves on a real port, because only connections have time limits.
func listen(t *testing.T, s *Service) (address string) {
	t.Helper()
	srv, err := server.New(server.Options{Logger: slog.New(slog.DiscardHandler), PublicAddress: home, Routes: s.Routes()})
	if err != nil {
		t.Fatal(err)
	}
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ctx, listener) }()
	t.Cleanup(func() {
		stop()
		if err := <-served; err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	return listener.Addr().String()
}

type client struct {
	net.Conn
	t      *testing.T
	reader *bufio.Reader
}

func dial(t *testing.T, address string) *client {
	t.Helper()
	conn, err := new(net.Dialer).DialContext(t.Context(), "tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return &client{conn, t, bufio.NewReader(conn)}
}

// post sends a request with this header for its length, and as much of its body as given.
func (c *client) post(path, length, body string) {
	c.t.Helper()
	kind := "application/x-www-form-urlencoded"
	if strings.HasSuffix(path, "/complete") {
		kind = "application/json"
	}
	if _, err := fmt.Fprintf(c, "POST %s%s%s HTTP/1.1\r\nHost: plotgres.test\r\nContent-Type: %s\r\n%s\r\n\r\n%s", home.Path(), basePath, path, kind, length, body); err != nil {
		c.t.Fatal(err)
	}
}

func (c *client) wantStatus(status int) {
	c.t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(patience))
	response, err := http.ReadResponse(c.reader, nil)
	if err != nil {
		c.t.Fatalf("no answer: %v", err)
	}
	_, _ = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()
	if response.StatusCode != status {
		c.t.Errorf("status = %d, want %d", response.StatusCode, status)
	}
}

func (c *client) wantClosed() {
	c.t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(patience))
	if _, err := c.reader.ReadByte(); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		c.t.Errorf("the connection is still open: %v", err)
	}
}

func TestBodiesThatEndTheConnection(t *testing.T) {
	t.Parallel()
	s := newService(t, newIDP(t), nil)
	s.bodyTimeout = 2 * time.Second
	address := listen(t, s)
	const chunked = "Transfer-Encoding: chunked"
	tooMuch := fmt.Sprintf("%x\r\n%s\r\n", maxBody+1, strings.Repeat("a", maxBody+1))
	for name, test := range map[string]struct {
		length, body string
		status       int
	}{
		"nothing":            {"Content-Length: 1000", "", http.StatusBadRequest},
		"nothing, but large": {fmt.Sprintf("Content-Length: %d", maxBody), "", http.StatusBadRequest},
		"a part":             {"Content-Length: 1000", "SAMLResponse=PHg", http.StatusBadRequest},
		"a part of a chunk":  {chunked, "ff\r\nSAML", http.StatusBadRequest},
		"no last chunk":      {chunked, "4\r\nSAML\r\n", http.StatusBadRequest},
		"too much, no end":   {chunked, tooMuch, http.StatusRequestEntityTooLarge},
		"a wrong chunk":      {chunked, "x\r\n", http.StatusBadRequest},
		"wrong content":      {"Content-Length: 3", "%zz", http.StatusBadRequest},
	} {
		for _, path := range []string{"/acs", "/complete"} {
			t.Run(name+" to "+path, func(t *testing.T) {
				t.Parallel()
				c := dial(t, address)
				c.post(path, test.length, test.body)
				c.wantStatus(test.status)
				c.wantClosed()
			})
		}
	}
}

// A good body ends the time limit, also for the next request. After a form, which can have to
// make room until its page is sent, the connection ends.
func TestGoodBodiesKeepTheConnection(t *testing.T) {
	t.Parallel()
	s := newService(t, newIDP(t), nil)
	c := dial(t, listen(t, s))
	for range 2 {
		c.post("/complete", "Content-Length: 27", `{"response":"","state":"x"}`)
		c.wantStatus(http.StatusForbidden)
	}
	c.post("/acs", "Content-Length: 19", "SAMLResponse=PHg%2B")
	c.wantStatus(http.StatusOK)
	c.wantClosed()
}

// TestSlowStrangersStopNobody has everyone at one address, as behind a proxy that is not in
// PLOTGRES_TRUSTED_PROXIES.
func TestSlowStrangersStopNobody(t *testing.T) {
	t.Parallel()
	s := newService(t, newIDP(t), nil)
	s.bodyTimeout = time.Hour // So nobody leaves by themselves.
	address := listen(t, s)
	arriving := func(want int) {
		t.Helper()
		for deadline := time.Now().Add(patience); ; time.Sleep(time.Millisecond) {
			s.arrivals.mu.Lock()
			n := len(s.arrivals.waiting)
			s.arrivals.mu.Unlock()
			if n == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%d requests arrive, want %d", n, want)
			}
		}
	}
	var strangers []*client
	for n := range maxArriving {
		c := dial(t, address)
		c.post([]string{"/acs", "/complete"}[n%2], "Content-Length: 1000", "a")
		strangers = append(strangers, c)
		arriving(n + 1)
	}
	person := dial(t, address)
	person.post("/acs", "Content-Length: 19", "SAMLResponse=PHg%2B")
	person.wantStatus(http.StatusOK)
	person = dial(t, address)
	person.post("/complete", "Content-Length: 27", `{"response":"","state":"x"}`)
	person.wantStatus(http.StatusForbidden)
	// The one that took longest had to go, and is told why.
	strangers[0].wantStatus(http.StatusServiceUnavailable)
	strangers[0].wantClosed()
	arriving(maxArriving - 1)
	for _, c := range strangers {
		_ = c.Close()
	}
	arriving(0)
}

func TestWhoHasToMakeRoom(t *testing.T) {
	var (
		a       arrivals
		stopped []string
	)
	start := func(name, address string) *arrival {
		return a.start(address, func() { stopped = append(stopped, name) })
	}
	person := start("person", "192.0.2.1")
	start("first", "2001:db8::1")
	for n := range maxArriving - 2 {
		start("another", fmt.Sprintf("2001:db8::%x", n+2)) // One network.
	}
	if len(stopped) != 0 {
		t.Fatalf("%v had to go with room", stopped)
	}
	start("new", "198.51.100.1")
	if len(stopped) != 1 || stopped[0] != "first" || !a.has(person) {
		t.Errorf("%v had to go, want the first of the network that has the most", stopped)
	}
	if !a.end(person) || a.end(person) || a.has(person) {
		t.Error("the person is still there")
	}
	start("next", "198.51.100.1")
	if len(stopped) != 1 {
		t.Errorf("%v had to go with room", stopped)
	}
}

// TestTheSameBase64InBothPlaces sends each text to one, and what that hands on to the other.
func TestTheSameBase64InBothPlaces(t *testing.T) {
	i := newIDP(t)
	s := newService(t, i, nil)
	f := newFlow()
	good := encode(i.respond(i.good(s.provider, requestID(f))))
	lines := strings.Join([]string{good[:76], good[76:90], good[90:]}, "\r\n")
	for name, test := range map[string]struct {
		response string
		accepted bool
	}{
		"plain":                  {good, true},
		"lines":                  {lines + "\n", true},
		"spaces and tabs":        {" " + good[:5] + "\t " + good[5:] + " ", true},
		"nothing":                {"", false},
		"only space":             {" \n", false},
		"no padding":             {"PHg", false},
		"padding in the middle":  {"PA==PA==", false},
		"the alphabet of a URL":  {"PHg_", false},
		"something else":         {"<x>", false},
		"a space of another set": {good[:5] + "\u200b" + good[5:], false},
	} {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(url.Values{"SAMLResponse": {test.response}}.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()
			s.receive(w, r)
			if accepted := w.Code == http.StatusOK; accepted != test.accepted {
				t.Fatalf("the form gets %d: %s", w.Code, w.Body)
			}
			if test.accepted {
				if !strings.Contains(w.Body.String(), `name="response" value="`+good+`"`) {
					t.Errorf("the page hands on something else: %s", w.Body)
				}
				return
			}
			if _, err := s.identify(t.Context(), newFlow(), test.response); err == nil || test.response != "" && !strings.Contains(err.Error(), "base64") {
				t.Errorf("the second place says %v", err)
			}
		})
	}
	if _, err := s.identify(t.Context(), f, lines); err == nil || !strings.Contains(err.Error(), "base64") {
		t.Errorf("line breaks are accepted a second time: %v", err)
	}
	if _, err := s.identify(t.Context(), f, good); err != nil {
		t.Error(err)
	}
}
