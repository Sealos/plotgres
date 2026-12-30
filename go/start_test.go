package plotgres_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	plotgres "github.com/Sealos/plotgres/go"
)

const key = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="

// lines is a log with one JSON object in each line.
type lines struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *lines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func (l *lines) logger() plotgres.Option {
	return plotgres.WithLogger(slog.New(slog.NewJSONHandler(l, nil)))
}

// token returns the newest one for the first administrator.
func (l *lines) token() (token string) {
	for line := range strings.Lines(l.String()) {
		var entry struct {
			Token string `json:"setup_token"`
		}
		if json.Unmarshal([]byte(line), &entry) == nil && entry.Token != "" {
			token = entry.Token
		}
	}
	return token
}

func get(t *testing.T, url string, headers ...string) (status int, body string) {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	response, err := new(http.Client).Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	content, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, string(content)
}

// leftBehind has those whose test closed them while something hung, which Close says each time.
var leftBehind sync.Map

func closeAtEnd(t *testing.T, p *plotgres.Plotgres) {
	t.Helper()
	t.Cleanup(func() {
		if _, expected := leftBehind.Load(p); !expected {
			if err := p.Close(); err != nil {
				t.Error(err)
			}
		}
	})
}

// An application goes on without the database of Plotgres, and learns why there is no Plotgres.
func TestADatabaseThatIsNotThere(t *testing.T) {
	logger := slog.Default()
	before := runtime.NumGoroutine()
	log, failed := &lines{}, make(chan error, 2)
	p, err := plotgres.New(t.Context(), plotgres.WithDatabaseURL("postgres://plotgres:hunter2@127.0.0.1:1/plotgres"), plotgres.WithEncryptionKey(key),
		plotgres.WithPublicURL("http://localhost/analytics"), log.logger(), plotgres.WithOnError(func(err error) { failed <- err }))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle(p.Path()+"/", p)
	mux.HandleFunc("/hello", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "hello") })
	web := httptest.NewServer(mux)

	// This one arrives while it starts, and waits for the end of that.
	if status, body := get(t, web.URL+"/analytics/"); status != http.StatusServiceUnavailable || !strings.Contains(body, `"code":"stopped"`) {
		t.Errorf("%d %s", status, body)
	}
	if status, body := get(t, web.URL+"/analytics/", "Sec-Fetch-Dest", "document"); status != http.StatusServiceUnavailable || !strings.HasPrefix(body, "Plotgres stopped.") {
		t.Errorf("a page: %d %s", status, body)
	}
	if _, body := get(t, web.URL+"/hello"); body != "hello" {
		t.Errorf("the application says %q", body)
	}
	err = p.Ready(t.Context())
	if told := <-failed; err == nil || told.Error() != err.Error() || !strings.Contains(err.Error(), "connect to the metadata database") {
		t.Errorf("Ready says %v, and the application was told %v", err, told)
	}
	if strings.Contains(err.Error()+log.String(), "hunter2") {
		t.Error("the password is in the error or the log")
	}
	if !strings.Contains(log.String(), "Plotgres stopped") {
		t.Errorf("the log is %s", log)
	}
	if err := p.Close(); err != nil {
		t.Error(err)
	}
	web.Close()
	if len(failed) > 0 {
		t.Error("the application was told twice")
	}
	if slog.Default() != logger {
		t.Error("the application has another logger")
	}
	// Nothing stays in the application.
	for deadline := time.Now().Add(5 * time.Second); runtime.NumGoroutine() > before; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			stacks := make([]byte, 1<<20)
			t.Fatalf("goroutines are left:\n%s", stacks[:runtime.Stack(stacks, true)])
		}
	}
}

func TestSignalsBelongToTheApplication(t *testing.T) {
	p, err := plotgres.New(t.Context(), plotgres.WithDatabaseURL("postgres://a:b@127.0.0.1:1/c"), plotgres.WithEncryptionKey(key),
		plotgres.WithPublicURL("http://localhost/"), new(lines).logger())
	if err != nil {
		t.Fatal(err)
	}
	closeAtEnd(t, p)
	if p.Path() != "" {
		t.Errorf("the path is %q", p.Path())
	}
	for _, s := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		if signal.Ignored(s) {
			t.Errorf("%v is ignored", s)
		}
	}
}

func TestAContextThatHasEnded(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := plotgres.New(ctx); err == nil || err != context.Canceled { //nolint:errorlint // It is that one.
		t.Errorf("the error is %v", err)
	}
}
