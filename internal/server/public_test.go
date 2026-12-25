package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// unread counts how much is read of a body without an end.
type unread struct{ bytes int }

func (b *unread) Read(p []byte) (int, error) {
	b.bytes += len(p)
	return copy(p, strings.Repeat("x", len(p))), nil
}

// Someone without a session cannot make the server hold much, whatever the method.
func TestBodiesWithoutASessionAreSmall(t *testing.T) {
	for _, access := range []Access{Public, PublicLink} {
		var err error
		read := func(w http.ResponseWriter, r *http.Request) { _, err = io.ReadAll(r.Body); ok(w, r) }
		refuses := func(w http.ResponseWriter, _ *http.Request) {
			WriteError(w, httptest.NewRequest("GET", "/", nil), 429, "busy", "Later.")
		}
		handler := testHandler(t, testOptions(
			Route{Method: "GET", Path: "/api/x", Access: access, Handler: http.HandlerFunc(read)},
			Route{Method: "POST", Path: "/api/x", Access: access, OnlyReads: true, Handler: http.HandlerFunc(read)},
			Route{Method: "POST", Path: "/api/busy", Access: access, OnlyReads: true, Handler: http.HandlerFunc(refuses)}))
		send := func(method, path string, length int64) (*httptest.ResponseRecorder, int) {
			body := &unread{}
			r := httptest.NewRequest(method, path, body)
			r.ContentLength = length
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			return w, body.bytes
		}
		for _, method := range []string{"GET", "HEAD"} {
			for _, length := range []int64{1, maxPublicBodySize, maxBodySize, -1} {
				if w, bytes := send(method, "/api/x", length); w.Code != http.StatusRequestEntityTooLarge || bytes != 0 {
					t.Errorf("%s with %d bytes: %d after %d bytes", method, length, w.Code, bytes)
				}
			}
			if w, bytes := send(method, "/api/unknown", -1); w.Code != http.StatusRequestEntityTooLarge || bytes != 0 {
				t.Errorf("%s of an unknown address: %d after %d bytes", method, w.Code, bytes)
			}
			if w := request(handler, method, "/api/x"); w.Code != http.StatusOK {
				t.Errorf("%s without a body: %d", method, w.Code)
			}
		}
		if w, bytes := send("POST", "/api/x", maxPublicBodySize+1); w.Code != http.StatusRequestEntityTooLarge || bytes != 0 {
			t.Errorf("a long body: %d after %d bytes", w.Code, bytes)
		}
		// The reader can take more than the limit at once, but not much.
		if _, bytes := send("POST", "/api/x", -1); err == nil || bytes > 2*maxPublicBodySize {
			t.Errorf("a body of unknown length: %v after %d bytes", err, bytes)
		}
		if _, bytes := send("POST", "/api/busy", -1); bytes != 0 {
			t.Errorf("%d bytes were read for a handler that refuses", bytes)
		}
	}
}

// serving starts a server with a real connection, on which the time of bodies is limited.
func serving(t *testing.T, limit time.Duration, routes ...Route) string {
	t.Helper()
	options := testOptions(routes...)
	options.publicBodyTime = limit
	web := httptest.NewServer(testHandler(t, options))
	t.Cleanup(web.Close)
	return web.Listener.Addr().String()
}

func TestSlowBodiesWithoutASessionEnd(t *testing.T) {
	read := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ReadJSON(w, r, &struct{}{}) {
			ok(w, r)
		}
	})
	address := serving(t, 50*time.Millisecond, Route{Method: "POST", Path: "/api/x", Access: Public, Handler: read},
		Route{Method: "GET", Path: "/api/x", Access: PublicLink, OnlyReads: true, Handler: read})
	for request, status := range map[string]string{
		"POST /api/x HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nContent-Length: 100\r\n\r\n{":             "408",
		"POST /api/x HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nTransfer-Encoding: chunked\r\n\r\n1\r\n{": "408",
		"GET /api/x HTTP/1.1\r\nHost: x\r\nContent-Length: 100\r\n\r\n{":                                                "413",
	} {
		conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", address)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(conn, request)
		// Without the limit it takes until the end of the test: this server has no other one.
		_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
		answer, err := io.ReadAll(conn) // Until the server closes the connection.
		if err != nil || !strings.HasPrefix(string(answer), "HTTP/1.1 "+status) {
			t.Errorf("%.20q: %s, %v", request, answer, err)
		}
		_ = conn.Close()
	}
}

// The limit is for the body, and not for what happens afterwards.
func TestALongAnswerSurvivesTheLimitOfTheBody(t *testing.T) {
	const limit = time.Second
	address := serving(t, limit, Route{Method: "POST", Path: "/api/x", Access: Public, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ReadJSON(w, r, &struct{}{}) {
			return
		}
		select {
		case <-time.After(limit + limit/2):
			ok(w, r)
		case <-r.Context().Done():
		}
	})})
	response, err := http.Post("http://"+address+"/api/x", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if body, err := io.ReadAll(response.Body); err != nil || string(body) != "ok" {
		t.Errorf("the answer is %q, %v", body, err)
	}
}

// A client that reads a little all the time never reaches the limit of a single write.
func TestResponsesCanHaveALimitInTotal(t *testing.T) {
	ended := make(chan bool, 1)
	address := serving(t, 0, Route{Method: "GET", Path: "/api/x", Access: Public, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		FinishBy(w, time.Now().Add(100*time.Millisecond))
		for started := time.Now(); time.Since(started) < 20*time.Second; {
			if _, err := io.WriteString(w, strings.Repeat("x", 1000)); err != nil {
				ended <- true
				return
			}
		}
		ended <- false
	})})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, "GET", "http://"+address+"/api/x", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	_, _ = io.Copy(io.Discard, response.Body)
	if !<-ended {
		t.Error("the response went on")
	}
}

// Whoever has a public link is not the person who made it.
func TestVisitorsHaveTheRoleOfAViewer(t *testing.T) {
	maker := User{ID: "1", Role: RoleAdministrator, SessionID: "s"}
	ctx := WithVisitor(t.Context(), maker, Link{ID: "l"})
	if got := CurrentUser(ctx); got.Role != RoleViewer || got.Link == nil || got.SessionID != "" {
		t.Errorf("a visitor is %+v", got)
	}
	// Also after somebody read the maker again.
	maker.Link = &Link{ID: "l"}
	ctx, err := WithCurrentUser(ctx, maker)
	if err != nil {
		t.Fatal(err)
	}
	if got := CurrentUser(ctx).Role; got != RoleViewer {
		t.Errorf("afterwards they are %s", got)
	}
}
