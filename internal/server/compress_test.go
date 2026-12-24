package server

import (
	"bufio"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func answering(contentType, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, body)
	})
}

func plain(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	reader, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestWhatIsCompressed(t *testing.T) {
	const long, short = "/api/long", "/api/short"
	body := strings.Repeat(`{"name": "Revenue"}`, 200)
	json := answering("application/json", body)
	handler := testHandler(t, testOptions(
		Route{Method: "GET", Path: long, Access: Public, Handler: json},
		Route{Method: "GET", Path: short, Access: Public, Handler: answering("application/json", "{}")},
		Route{Method: "GET", Path: "/api/page", Access: Public, Handler: answering("text/html", body)},
		Route{Method: "GET", Path: "/api/encoded", Access: Public, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Encoding", "br")
			json.ServeHTTP(w, r)
		})},
		Route{Method: "POST", Path: "/api/change", Access: Public, Handler: json},
		Route{Method: "POST", Path: "/api/run", Access: Public, OnlyReads: true, Handler: json},
	))
	for _, test := range []struct {
		method, target, accept string
		want                   bool
	}{
		{"GET", long, "gzip, deflate, br, zstd", true},
		{"GET", long, "br;q=1.0, GZIP;q=0.5", true},
		{"GET", long, "gzip;q=0", false},
		{"GET", long, "br, *;q=0.1", false},
		{"GET", long, "", false},
		{"HEAD", long, "gzip", false},
		{"GET", short, "gzip", false},
		{"GET", "/api/page", "gzip", false},
		{"GET", "/api/encoded", "gzip", false},
		// It can have a new secret.
		{"POST", "/api/change", "gzip", false},
		{"POST", "/api/run", "gzip", true},
	} {
		w := request(handler, test.method, test.target, "Accept-Encoding", test.accept, "Content-Type", "application/json")
		if got := w.Header().Get("Content-Encoding") == "gzip"; got != test.want || w.Code != http.StatusAccepted {
			t.Errorf("%s %s, accepting %q: compressed %v, status %d", test.method, test.target, test.accept, got, w.Code)
		} else if got && plain(t, w) != body {
			t.Errorf("%s %s: the body is another one", test.method, test.target)
		}
	}
	if w := request(handler, "GET", long, "Accept-Encoding", "gzip"); w.Body.Len() > len(body)/5 || w.Header().Get("Vary") != "Accept-Encoding" {
		t.Errorf("%d of %d bytes, Vary %q", w.Body.Len(), len(body), w.Header().Get("Vary"))
	}
}

// What is short goes into the stream as it is, and what follows is compressed. A client must not notice where.
func TestCompressedStreamOfEverySize(t *testing.T) {
	line := strings.Repeat("1,Ada,paid\n", 10)
	for _, pieces := range [][]string{
		{}, {""}, {"a\n"}, {"a\n", "", "b\n"},
		{strings.Repeat("a", leastCompressed-1)}, {strings.Repeat("a", leastCompressed-1), "b"}, {strings.Repeat("a", leastCompressed)},
		{"a\n", strings.Repeat(line, 3000), "end\n"}, slices.Repeat([]string{line}, 200),
	} {
		handler := testHandler(t, testOptions(Route{Method: "GET", Path: "/api/rows", Access: Public, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/x-ndjson")
			for _, piece := range pieces {
				if n, err := io.WriteString(w, piece); err != nil || n != len(piece) {
					t.Errorf("%d of %d bytes, %v", n, len(piece), err)
				}
				_ = http.NewResponseController(w).Flush()
			}
		})}))
		body := strings.Join(pieces, "")
		w := request(handler, "GET", "/api/rows", "Accept-Encoding", "gzip")
		sent := w.Body.Len()
		if got := plain(t, w); got != body || w.Header().Get("Content-Encoding") != "gzip" {
			t.Errorf("%d pieces with %d bytes: got %d bytes", len(pieces), len(body), len(got))
		}
		if len(body) > 100*leastCompressed && sent > len(body)/10 {
			t.Errorf("%d of %d bytes were sent", sent, len(body))
		}
	}
}

// Most queries wait before they have a row. Meanwhile nothing large may be held for each of them.
func TestShortStreamTakesNoCompressor(t *testing.T) {
	w := &gzipWriter{w: io.Discard}
	if _, err := io.WriteString(w, strings.Repeat("a", leastCompressed-1)); err != nil || w.Flush() != nil || w.compressor != nil {
		t.Errorf("%v, %v", err, w.compressor)
	}
	if _, err := io.WriteString(w, "a"); err != nil || w.compressor == nil {
		t.Errorf("%v, nothing is compressed", err)
	}
	w.release()
}

// The same answer has another size each time, so that a single guess tells little.
func TestSizeOfACompressedAnswerVaries(t *testing.T) {
	handler := testHandler(t, testOptions(Route{Method: "GET", Path: "/api/list", Access: Public, Handler: answering("application/json", strings.Repeat("a", 5000))}))
	sizes := map[int]bool{}
	for range 50 {
		sizes[request(handler, "GET", "/api/list", "Accept-Encoding", "gzip").Body.Len()] = true
	}
	if len(sizes) < 5 {
		t.Errorf("there are only %d sizes", len(sizes))
	}
}

// Rows arrive while the query goes on, also when they are compressed.
func TestCompressedStreamArrivesInPieces(t *testing.T) {
	next := make(chan struct{})
	url := serveOn(t, time.Minute, time.Minute, Route{Method: "GET", Path: "/api/rows", Access: Public, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		controller := http.NewResponseController(w)
		_ = controller.Flush() // Only the headers.
		for range 3 {
			_, _ = io.WriteString(w, "[1]\n")
			_ = controller.Flush()
			<-next
		}
	})})
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/api/rows", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Accept-Encoding", "gzip")
	response, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.Header.Get("Content-Encoding") != "gzip" {
		t.Fatal("it is not compressed")
	}
	unpacked, err := gzip.NewReader(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewReader(unpacked)
	for range 3 {
		if line, err := lines.ReadString('\n'); err != nil || line != "[1]\n" {
			t.Fatalf("%q, %v", line, err)
		}
		next <- struct{}{} // The handler waits until the line was read.
	}
	if rest, err := io.ReadAll(lines); err != nil || len(rest) > 0 {
		t.Errorf("%q, %v at the end", rest, err)
	}
}

// A client must not take a part for the whole.
func TestCompressedAnswerThatIsCutFails(t *testing.T) {
	url := serveOn(t, time.Minute, time.Minute, Route{Method: "GET", Path: "/api/file", Access: Public, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		_, _ = io.WriteString(w, "a,b\n")
		_ = http.NewResponseController(w).Flush()
		panic(http.ErrAbortHandler)
	})})
	response, err := http.Get(url + "/api/file") // It asks for gzip by itself, and unpacks it.
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if body, err := io.ReadAll(response.Body); err == nil || string(body) != "a,b\n" || !response.Uncompressed {
		t.Errorf("%q, %v", body, err)
	}
}

func TestPanicBeforeACompressedAnswer(t *testing.T) {
	handler := testHandler(t, testOptions(Route{Method: "GET", Path: "/api/list", Access: Public, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		panic("oops")
	})}))
	assertError(t, request(handler, "GET", "/api/list", "Accept-Encoding", "gzip"), http.StatusInternalServerError, "internal_error")
}
