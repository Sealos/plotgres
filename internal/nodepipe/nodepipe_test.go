package nodepipe

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// node is what the other half does.
type node struct {
	t    *testing.T
	out  *writer
	in   *bufio.Reader
	gone func()
	host *Host
	ctx  context.Context
}

// connect serves handler to a made-up Node process.
func connect(t *testing.T, handler http.HandlerFunc) *node {
	t.Helper()
	input, toProgram := io.Pipe()
	fromProgram, output := io.Pipe()
	h := newHost(input, output)
	ctx := h.Listen(t.Context())
	server := &http.Server{ReadHeaderTimeout: time.Minute, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/readyz" {
			w.WriteHeader(http.StatusServiceUnavailable) // So that it says nothing between the frames of a test.
			return
		}
		handler(w, r)
	})}
	go func() { _ = server.Serve(h.Listener()) }()
	t.Cleanup(func() {
		_ = server.Close()
		_ = output.Close()
		_ = fromProgram.Close()
	})
	return &node{t, &writer{to: toProgram}, bufio.NewReader(fromProgram), func() { _ = toProgram.Close() }, h, ctx}
}

func (n *node) request(number uint64, r request) {
	n.t.Helper()
	about, err := json.Marshal(r)
	if err != nil {
		n.t.Fatal(err)
	}
	n.send(fromRequest, number, about)
}

func (n *node) send(kind byte, number uint64, content []byte) {
	n.t.Helper()
	if err := n.out.write(kind, number, content); err != nil {
		n.t.Fatal(err)
	}
}

func (n *node) next(kind byte) frame {
	n.t.Helper()
	f, err := readFrame(n.in, mostContent)
	if err != nil {
		n.t.Fatal(err)
	}
	if f.kind != kind {
		n.t.Fatalf("the frame is %q with %q, want %q", f.kind, f.content, kind)
	}
	return f
}

// answer returns the status, the headers and the body of the next answer.
func (n *node) answer() (head answerHead, body string) {
	n.t.Helper()
	for {
		f, err := readFrame(n.in, mostContent)
		switch {
		case err != nil:
			n.t.Fatal(err)
		case f.kind == toMore: // Go looks whether there is more than the length says.
			n.send(fromBodyEnd, f.number, nil)
		case f.kind == toHead:
			if err := json.Unmarshal(f.content, &head); err != nil {
				n.t.Fatal(err)
			}
		case f.kind == toData:
			body += string(f.content)
		case f.kind == toEnd:
			if len(f.content) > 0 {
				n.t.Fatalf("the answer broke off: %s", f.content)
			}
			return head, body
		default:
			n.t.Fatalf("the frame is %q", f.kind)
		}
	}
}

func TestPassesARequestOn(t *testing.T) {
	t.Parallel()
	n := connect(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header()["Set-Cookie"] = []string{"a=1", "b=\xe9"}
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, "%s %s %s %q %q %s", r.Method, r.URL, r.Host, r.Header["X-Text"], r.Header["User-Agent"], body)
		if !strings.HasPrefix(r.RemoteAddr, "192.0.2.1:") {
			t.Errorf("the request comes from %s", r.RemoteAddr)
		}
	})
	// More than four bytes.
	const number = 1 << 40
	n.request(number, request{Method: "POST", URL: "/a?b=%20c", Headers: [][2]string{{"Host", "example.com"}, {"X-Text", "\u00e9"}, {"X-Text", "2"}}, Length: 5})
	n.next(toMore)
	n.send(fromBody, number, []byte("hello"))
	head, body := n.answer()
	if want := `POST /a?b=%20c example.com ["\xe9" "2"] [] hello`; head.Status != http.StatusCreated || body != want {
		t.Errorf("the answer is %d %s, want %s", head.Status, body, want)
	}
	cookies := []string{}
	for _, header := range head.Headers {
		if header[0] == "Set-Cookie" {
			cookies = append(cookies, header[1])
		}
	}
	if got := strings.Join(cookies, "; "); got != "a=1; b=\u00e9" {
		t.Errorf("the cookies are %q", got)
	}

	n.request(2, request{Method: "GET", URL: "/%zz"})
	if head, _ := n.answer(); head.Status != http.StatusBadRequest {
		t.Errorf("an address that is none has the status %d", head.Status)
	}
}

func TestAsksForEachPartOfABody(t *testing.T) {
	t.Parallel()
	n := connect(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.Copy(w, r.Body) })
	n.request(1, request{Method: "POST", URL: "/", Length: -1})
	for _, part := range []string{"one ", "two"} {
		n.next(toMore)
		n.send(fromBody, 1, []byte(part))
	}
	n.next(toMore)
	n.send(fromBodyEnd, 1, nil)
	if _, body := n.answer(); body != "one two" {
		t.Errorf("the server read %q", body)
	}
}

func TestWaitsForASlowClient(t *testing.T) {
	t.Parallel()
	const size = 4 << 20
	n := connect(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, size)) })
	n.request(1, request{Method: "GET", URL: "/"})
	n.next(toHead)
	received, taken := 0, 0
	for received < mostWaiting {
		received += len(n.next(toData).content)
	}
	// Nothing more comes for this one, but others get their answer.
	n.request(2, request{Method: "HEAD", URL: "/"})
	if f := n.next(toHead); f.number != 2 {
		t.Fatalf("the answer is for request %d", f.number)
	}
	n.next(toEnd)
	for {
		n.send(fromTaken, 1, binary.BigEndian.AppendUint32(nil, uint32(received-taken)))
		taken = received
		f, err := readFrame(n.in, mostContent)
		if err != nil {
			t.Fatal(err)
		}
		if f.kind == toEnd {
			break
		}
		received += len(f.content)
	}
	if received != size {
		t.Errorf("%d bytes came, want %d", received, size)
	}
}

func TestCancels(t *testing.T) {
	t.Parallel()
	began, ended := make(chan struct{}, 2), make(chan struct{}, 2)
	n := connect(t, func(_ http.ResponseWriter, r *http.Request) {
		began <- struct{}{}
		<-r.Context().Done()
		ended <- struct{}{}
	})
	n.request(1, request{Method: "GET", URL: "/"})
	<-began
	n.send(fromCancel, 1, nil)
	<-ended
	if f := n.next(toEnd); len(f.content) == 0 {
		t.Error("the end does not say that the answer is not complete")
	}
}

func TestTellsWhenNothingGoesOn(t *testing.T) {
	t.Parallel()
	n := connect(t, func(http.ResponseWriter, *http.Request) {})
	n.send(fromSettle, 1, nil)
	n.next(toSettled) // The server has not begun, so there is nothing.
	working := make(chan struct{})
	n.host.WhenAnswered(func(context.Context) { <-working })
	n.send(fromSettle, 2, nil)
	n.request(3, request{Method: "GET", URL: "/"})
	n.answer() // Others do not wait for it.
	close(working)
	if f := n.next(toSettled); f.number != 2 {
		t.Errorf("the answer is for %d", f.number)
	}
}

func TestStops(t *testing.T) {
	t.Parallel()
	n := connect(t, nil)
	if n.ctx.Err() != nil {
		t.Fatal("it stops at once")
	}
	n.send(fromStop, 0, nil)
	<-n.ctx.Done()
}

func TestSettingsAreOnlyThoseOfPlotgres(t *testing.T) {
	// It changes the environment.
	t.Setenv("PLOTGRES_MADE_UP", "")
	content, err := json.Marshal(settings{Settings: [][2]string{{"PLOTGRES_MADE_UP", "secret"}, {"PGPASSWORD", "secret"}}})
	if err != nil {
		t.Fatal(err)
	}
	err = frame{content: content}.apply()
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("the error is %v", err)
	}
	if os.Getenv("PLOTGRES_MADE_UP") != "secret" || os.Getenv("PGPASSWORD") != "" {
		t.Error("the wrong settings count")
	}
	if err := (frame{content: []byte(`{"settings":[["PLOTGRES_X","sec`)}).apply(); err == nil || strings.Contains(err.Error(), "sec") {
		t.Errorf("the error is %v", err)
	}
}

func TestRefusesALargeFrame(t *testing.T) {
	t.Parallel()
	header := append([]byte{fromBody}, make([]byte, numberSize)...)
	header = binary.BigEndian.AppendUint32(header, mostContent+1)
	// Nothing follows, so it is refused by its size alone.
	if _, err := readFrame(bufio.NewReader(bytes.NewReader(header)), mostContent); err == nil || errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("the error is %v", err)
	}
}

func TestSendsNoFrameThatIsTooLarge(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	w := &writer{to: &output}
	if err := w.write(toHead, 1, make([]byte, mostSettings+1)); err == nil || output.Len() != 0 {
		t.Errorf("the error is %v, and %d bytes were sent", err, output.Len())
	}
}

func TestSaysHelloFirst(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	if _, err := Connect(strings.NewReader(""), &output); !errors.Is(err, io.EOF) {
		t.Errorf("without settings, the error is %v", err)
	}
	if got := output.String(); got != "p"+strings.Repeat("\x00", headerSize-1) {
		t.Errorf("it says %q", got)
	}
}
