package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// guests is what an application does with a request for Plotgres.
func guests(s *Server) http.Handler {
	handler := s.AsGuest()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.Visit(w, r).Serve(r, handler, func() {}) })
}

// onlyFlushes is the writer of simple middleware, which hides the deadlines.
type onlyFlushes struct{ http.ResponseWriter }

func (w onlyFlushes) Flush() { w.ResponseWriter.(http.Flusher).Flush() }

// onlyWrites hides everything.
type onlyWrites struct{ http.ResponseWriter }

// Around is what an application can have around Plotgres.
var around = map[string]func(http.ResponseWriter) http.ResponseWriter{
	"nothing":            func(w http.ResponseWriter) http.ResponseWriter { return w },
	"no deadlines":       func(w http.ResponseWriter) http.ResponseWriter { return onlyFlushes{w} },
	"nothing but writes": func(w http.ResponseWriter) http.ResponseWriter { return onlyWrites{w} },
}

func clientOf(version int) *http.Client {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(version == 1)
	protocols.SetUnencryptedHTTP2(version == 2)
	return &http.Client{Transport: &http.Transport{Protocols: protocols}}
}

// startWithBoth starts a server with both protocols and without TLS, whose handshake would count as a part of its limits.
func startWithBoth(web *httptest.Server) {
	web.Config.Protocols = new(http.Protocols)
	web.Config.Protocols.SetHTTP1(true)
	web.Config.Protocols.SetUnencryptedHTTP2(true)
	web.Start()
}

// Both protocols end requests in ways of their own, and middleware can hide the deadlines. The limits of Plotgres count all the
// same, and nothing else ends a request.
func TestTheLimitsOfAVisit(t *testing.T) {
	t.Parallel()
	// A busy machine can take a while for what is quick, so the limit has room for that, and what is longer is clearly so.
	const limit, longer = time.Second, 1500 * time.Millisecond
	rows := strings.Repeat("a row\n", 10_000)
	for name, test := range map[string]struct {
		handler func(http.ResponseWriter, *http.Request) error
		// body is what the client sends, and finishes only if isFinished.
		body       string
		isFinished bool
		// hostWrites is the WriteTimeout of the application.
		hostWrites time.Duration
		unread     bool   // The client does not read the answer.
		want       string // The answer, or empty if it is cut off.
		wantErr    bool   // Whether the handler is told.
	}{
		"a body that is finished": {
			body: "{}", isFinished: true, want: "{}",
			handler: func(w http.ResponseWriter, r *http.Request) error {
				content, err := io.ReadAll(r.Body)
				return errors.Join(err, func() error { _, err := w.Write(content); return err }())
			},
		},
		"a body that never ends": {
			body: "{", want: "too slow", wantErr: true,
			handler: func(w http.ResponseWriter, r *http.Request) error {
				_, err := io.ReadAll(r.Body)
				_, _ = io.WriteString(w, "too slow")
				return err
			},
		},
		"a query that takes longer than any limit": {
			isFinished: true, want: "late", hostWrites: limit,
			handler: func(w http.ResponseWriter, _ *http.Request) error {
				time.Sleep(longer)
				_, err := io.WriteString(w, "late")
				return err
			},
		},
		"long gaps between rows": {
			isFinished: true, want: "firstsecondthird", hostWrites: limit,
			handler: func(w http.ResponseWriter, _ *http.Request) error {
				var problem error
				for _, row := range []string{"first", "second", "third"} {
					_, err := io.WriteString(w, row)
					problem = errors.Join(problem, err, http.NewResponseController(w).Flush())
					time.Sleep(longer)
				}
				return problem
			},
		},
		"a client that does not read": {
			isFinished: true, unread: true, wantErr: true,
			handler: func(w http.ResponseWriter, _ *http.Request) error {
				for range 2000 { // More than what waits on the way.
					if _, err := io.WriteString(w, rows); err != nil {
						return err
					}
				}
				return nil
			},
		},
	} {
		for middleware, wrap := range around {
			for _, version := range []int{1, 2} {
				t.Run(name+"/"+middleware+"/HTTP "+string(rune('0'+version)), func(t *testing.T) {
					t.Parallel()
					ended := make(chan error, 1)
					options := testOptions(Route{Method: "POST", Path: "/api/test", Access: Public, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						ended <- test.handler(w, r)
					})})
					s, err := newServer(options, limit, limit)
					if err != nil {
						t.Fatal(err)
					}
					handler := guests(s)
					web := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(wrap(w), r) }))
					web.Config.WriteTimeout = test.hostWrites
					web.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
					startWithBoth(web)
					defer web.Close()
					defer web.CloseClientConnections()
					if test.hostWrites > 0 && middleware != "nothing" {
						return // Nobody can lift the limit of the application then, see docs/go.md.
					}

					ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
					defer cancel()
					var body io.Reader = strings.NewReader(test.body)
					if !test.isFinished {
						unfinished, more := io.Pipe()
						defer func() { _ = more.Close() }()
						go func() { _, _ = io.WriteString(more, test.body) }()
						body = unfinished
					}
					r, err := http.NewRequestWithContext(ctx, "POST", web.URL+"/api/test", body)
					if err != nil {
						t.Fatal(err)
					}
					r.Header.Set("Content-Type", "application/json")
					response, err := clientOf(version).Do(r)
					if err != nil {
						t.Fatal(err)
					}
					defer func() { _ = response.Body.Close() }()
					if response.ProtoMajor != version {
						t.Errorf("it is %s", response.Proto)
					}
					if !test.unread {
						if content, err := io.ReadAll(response.Body); string(content) != test.want || err != nil {
							t.Errorf("the client got %q, %v", content, err)
						}
					}
					select {
					case err := <-ended:
						if (err != nil) != test.wantErr {
							t.Errorf("the handler was told %v", err)
						}
					case <-ctx.Done():
						t.Fatal("the handler waits for ever")
					}
					if test.unread { // What arrived is not all of it, and the client can tell.
						if _, err := io.ReadAll(response.Body); err == nil && middleware == "nothing" {
							t.Error("a part of the answer looks whole")
						}
					}
				})
			}
		}
	}
}

// The writer belongs to the framework again after a request, and can be that of another one.
func TestNothingTouchesTheWriterAfterAVisit(t *testing.T) {
	t.Parallel()
	s, err := New(testOptions())
	if err != nil {
		t.Fatal(err)
	}
	w := &counting{ResponseWriter: httptest.NewRecorder()}
	r := httptest.NewRequest("GET", "/healthz", nil)
	v := s.Visit(w, r)
	v.Serve(r, s.AsGuest(), func() {})
	before := w.deadlines
	v.Cut()
	_ = http.NewResponseController(v).SetWriteDeadline(time.Now())
	if before == 0 || w.deadlines != before {
		t.Errorf("there were %d deadlines, and now %d", before, w.deadlines)
	}
}

type counting struct {
	http.ResponseWriter
	deadlines int
}

func (c *counting) SetWriteDeadline(time.Time) error { c.deadlines++; return nil }
func (c *counting) SetReadDeadline(time.Time) error  { c.deadlines++; return nil }

// The program answers with HTTP/1.1 only, also behind a proxy that has HTTP/2 for browsers. A gap between two writes was never a
// problem there.
func TestTheProgramHasNoLimitBetweenWrites(t *testing.T) {
	t.Parallel()
	const limit, longer = time.Second, 1500 * time.Millisecond
	s, err := newServer(testOptions(Route{Method: "GET", Path: "/api/test", Access: Public, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		for range 3 {
			_, _ = io.WriteString(w, "row")
			_ = http.NewResponseController(w).Flush()
			time.Sleep(longer)
		}
	})}), limit, limit)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	served := make(chan error, 1)
	go func() { served <- s.Serve(ctx, listener) }()
	address := "http://" + listener.Addr().String()
	response, err := new(http.Client).Get(address + "/api/test")
	if err != nil {
		t.Fatal(err)
	}
	content, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil || string(content) != "rowrowrow" || response.ProtoMajor != 1 {
		t.Errorf("%s: %q, %v", response.Proto, content, err)
	}
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	if response, err := (&http.Client{Transport: &http.Transport{Protocols: protocols}}).Get(address + "/healthz"); err == nil {
		_ = response.Body.Close()
		t.Errorf("it also answers with %s, so the limits have to be tested with that", response.Proto)
	}
	stop()
	if err := <-served; err != nil {
		t.Error(err)
	}
}
