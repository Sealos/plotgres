//go:build integration

package auth

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/server"
)

// These tests measure the heap of the whole process, so they do not run in
// parallel with others.
const allowedGrowth = 64 << 20

func heap() uint64 {
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats.HeapAlloc
}

func assertHeapStaysSmall(t *testing.T, before uint64, during time.Duration) {
	t.Helper()
	for end := time.Now().Add(during); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if now := heap(); now > before+allowedGrowth {
			t.Fatalf("the heap grew by %d MiB", (now-before)>>20)
		}
	}
}

// Strangers can open many connections and stop just before the end of a body.
func TestStalledBodiesUseLittleMemory(t *testing.T) {
	a := newApp(t)
	testServer := httptest.NewServer(a.handler)
	defer testServer.Close()
	address := strings.TrimPrefix(testServer.URL, "http://")

	const connections, size = 200, 1 << 20
	almost := `{"password":"` + strings.Repeat("x", size-100)
	before := heap()
	var wg sync.WaitGroup
	for i := range connections {
		conn, err := new(net.Dialer).DialContext(t.Context(), "tcp", address)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close() }()
		path := []string{"/api/session", "/api/setup"}[i%2]
		// Half of them do not announce the size.
		headers, body := fmt.Sprintf("Content-Length: %d", size), almost
		if i%4 < 2 {
			headers, body = "Transfer-Encoding: chunked", fmt.Sprintf("%x\r\n%s", size, almost)
		}
		wg.Go(func() {
			_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
			// It fails when the server refuses the body.
			_, _ = io.WriteString(conn, "POST "+path+" HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\n"+headers+"\r\n\r\n"+body)
		})
	}
	assertHeapStaysSmall(t, before, 2500*time.Millisecond)
	wg.Wait()
}

// Attempts wait in the account delay and for hashing, with their password.
func TestWaitingAttemptsUseLittleMemory(t *testing.T) {
	a := newApp(t)
	a.hasher.timeout = time.Minute
	resume := make(chan struct{})
	a.watchHashing(func() { <-resume })

	const refused = 200
	// The longest password, in the longest encoding.
	body := `{"email":"nobody@example.com","password":"` + strings.Repeat(`\ud83d\ude00`, maxPasswordLength) + `"}`
	if len(body) > 16<<10 {
		t.Fatalf("the body has %d bytes, so it would be refused earlier", len(body))
	}
	before := heap()
	codes := make(chan int, parallelAttempts+refused)
	var wg sync.WaitGroup
	for i := range parallelAttempts + refused {
		wg.Go(func() {
			r := httptest.NewRequest("POST", "/api/session", strings.NewReader(body))
			r.RemoteAddr = fmt.Sprintf("198.51.100.%d:1", i%60)
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			a.handler.ServeHTTP(w, r)
			codes <- w.Code
		})
	}
	defer wg.Wait()
	resumeOnce := sync.OnceFunc(func() { close(resume) })
	defer resumeOnce()

	eventually(t, "the attempts beyond the limit are refused", func() bool { return len(codes) == refused })
	if waiting := len(a.attempts); waiting != parallelAttempts {
		t.Errorf("%d attempts wait, want %d", waiting, parallelAttempts)
	}
	assertHeapStaysSmall(t, before, 300*time.Millisecond)
	for range refused {
		if code := <-codes; code != http.StatusServiceUnavailable {
			t.Errorf("status = %d beyond the limit", code)
		}
	}
	resumeOnce()
	for range parallelAttempts {
		if code := <-codes; code != http.StatusUnauthorized {
			t.Errorf("status = %d", code)
		}
	}
}

func TestPanicsReleaseTheirPlace(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.administrator()
	a.attempts = make(chan struct{}, 1)
	a.watchHashing(func() { panic("hash") })
	a.client().signIn(adminEmail, adminPassword).want(http.StatusInternalServerError)
	a.watchHashing(nil)
	a.client().signIn(adminEmail, adminPassword).want(http.StatusOK)
}

func TestParallelLimitIsNotReportedAsFailures(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.administrator()
	resume := make(chan struct{})
	a.watchHashing(func() { <-resume })
	var wg sync.WaitGroup
	for range parallelPerAddress {
		wg.Go(func() {
			if code := a.client().signIn(adminEmail, adminPassword).Code; code != http.StatusOK {
				t.Errorf("status = %d", code)
			}
		})
	}
	eventually(t, "the attempts are in progress", func() bool { return a.running(a.client().address) == parallelPerAddress })
	w := a.client().signIn(adminEmail, adminPassword)
	w.wantError(http.StatusTooManyRequests, "too_many_parallel_attempts")
	if strings.Contains(w.Body.String(), "failed") {
		t.Errorf("the message speaks of failures: %s", w.Body)
	}
	close(resume)
	wg.Wait()
}

func TestTooLongPasswordsAreRefusedAtOnce(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	token := a.setupToken()
	long := strings.Repeat("x", maxPasswordLength+1)
	stranger := a.client()
	stranger.send("POST", "/api/setup", object{"token": token, "email": adminEmail, "name": "A", "password": long}).
		wantError(http.StatusUnprocessableEntity, "invalid_password")

	admin := a.administrator()
	id := admin.create("user@example.com", server.RoleViewer)
	hashes := a.watchHashing(nil)
	a.addresses = newLimiter(1, time.Hour, time.Hour)
	for range 3 {
		stranger.signIn(adminEmail, long).wantError(http.StatusUnprocessableEntity, "invalid_password")
		stranger.signIn("nobody@example.com", long).wantError(http.StatusUnprocessableEntity, "invalid_password")
		for _, body := range []object{
			{"current_password": long, "new_password": adminPassword},
			{"current_password": adminPassword, "new_password": long},
		} {
			admin.send("PUT", "/api/account/password", body).wantError(http.StatusUnprocessableEntity, "invalid_password")
		}
		admin.send("PUT", "/api/users/"+id+"/password", object{"password": long}).wantError(http.StatusUnprocessableEntity, "invalid_password")
	}
	if len(hashes.params) != 0 {
		t.Errorf("%d hashes", len(hashes.params))
	}
	stranger.signIn(adminEmail, adminPassword).want(http.StatusOK)
}

// Whoever sends slowly keeps no place from those who have sent all of it.
func TestSlowBodiesLeaveThePlacesOfAttempts(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.administrator()
	a.attempts, a.bodies = make(chan struct{}, 1), make(chan struct{}, 2)
	body, sender := io.Pipe()
	r := httptest.NewRequest("POST", "/api/session", body)
	r.Header.Set("Content-Type", "application/json")
	var wg sync.WaitGroup
	wg.Go(func() { a.handler.ServeHTTP(httptest.NewRecorder(), r) })
	if _, err := io.WriteString(sender, "{"); err != nil { // It returns when the server reads.
		t.Fatal(err)
	}
	a.client().signIn(adminEmail, adminPassword).want(http.StatusOK)
	_ = sender.Close()
	wg.Wait()
}
