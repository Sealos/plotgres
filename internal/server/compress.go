package server

import (
	"compress/gzip"
	"crypto/rand"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

const (
	// leastCompressed is the size of an answer from which compressing it saves a packet.
	leastCompressed = 1400
	// mostPadding is how many random bytes an answer has more, see compressed.
	mostPadding = 255
)

var compressors = sync.Pool{New: func() any {
	w, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed) // The level is valid.
	return w
}}

// compresses reports whether the answers of a route may be compressed.
//
// The size of a compressed answer tells how much of it repeats. Somebody who can see the size on its way, and can put
// a text of their own into the same answer again and again, can guess a secret in it piece by piece. Plotgres shows a
// secret, such as a new access token, a public link or a link for a password, only once: in the answer to the request
// that made it. So the answers to changes are never compressed, unless the route says that it changes nothing.
func (r Route) compresses() bool {
	return isAPI(r.Path) && (r.Method == http.MethodGet || r.OnlyReads)
}

// withCompression sends the answers of a handler with gzip to clients that accept it.
func withCompression(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Accept-Encoding")
		if r.Method == http.MethodHead || !acceptsGzip(r.Header) {
			next.ServeHTTP(w, r)
			return
		}
		c := &compressedWriter{ResponseWriter: w}
		returned := false
		defer func() { c.finish(returned) }()
		next.ServeHTTP(c, r)
		returned = true
	})
}

func acceptsGzip(h http.Header) bool {
	for _, header := range h.Values("Accept-Encoding") {
		for item := range strings.SplitSeq(header, ",") {
			name, parameters, err := mime.ParseMediaType(strings.TrimSpace(item))
			if err != nil || name != "gzip" {
				continue
			}
			weight, err := strconv.ParseFloat(parameters["q"], 64)
			return parameters["q"] == "" || err == nil && weight > 0
		}
	}
	return false
}

// compressedWriter decides with the first piece of an answer whether to compress it. A stream always is, because its
// size is not known, and each piece that is flushed arrives at once.
type compressedWriter struct {
	http.ResponseWriter
	status  int // 0 until the handler chooses one
	decided bool
	gzip    *gzip.Writer // nil if the answer is sent as it is
}

// WriteHeader keeps the status until it is known what follows, because it sends the headers.
func (w *compressedWriter) WriteHeader(status int) {
	if status < http.StatusOK {
		w.ResponseWriter.WriteHeader(status)
	} else if w.status == 0 {
		w.status = status
	}
}

func (w *compressedWriter) Write(p []byte) (int, error) {
	w.decide(len(p))
	if w.gzip == nil {
		return w.ResponseWriter.Write(p)
	}
	return w.gzip.Write(p)
}

// FlushError is what http.ResponseController calls.
func (w *compressedWriter) FlushError() error {
	w.decide(0)
	if w.gzip != nil {
		if err := w.gzip.Flush(); err != nil {
			return err
		}
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController reach the connection.
func (w *compressedWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *compressedWriter) decide(size int) {
	if w.decided {
		return
	}
	w.decided = true
	h := w.Header()
	mediaType, _, _ := mime.ParseMediaType(h.Get("Content-Type"))
	isStream := mediaType == "application/x-ndjson" || mediaType == "text/csv"
	if h.Get("Content-Encoding") == "" && (isStream || mediaType == "application/json" && size >= leastCompressed) {
		h.Set("Content-Encoding", "gzip")
		h.Del("Content-Length") // It is that of the plain answer.
		w.gzip = compressors.Get().(*gzip.Writer)
		w.gzip.Reset(w.ResponseWriter)
		w.gzip.Extra = padding()
	}
	if w.status != 0 {
		w.ResponseWriter.WriteHeader(w.status)
	}
}

// padding is a part of the gzip header that clients skip. Its length is random, so that whoever compares the sizes of
// answers needs many more of them.
func padding() []byte {
	random := make([]byte, 1+mostPadding)
	_, _ = rand.Read(random) // It never fails.
	length := random[0]
	return append([]byte{'P', 'G', length, 0}, random[1:][:length]...) // The form of a field, by RFC 1952.
}

// finish sends the rest. After a panic, the answer must not look complete.
func (w *compressedWriter) finish(returned bool) {
	if returned {
		w.decide(0)
	}
	if w.gzip == nil {
		return
	}
	if returned {
		_ = w.gzip.Close() // An error means that the client is gone.
	}
	w.gzip.Reset(nil)
	compressors.Put(w.gzip)
}
