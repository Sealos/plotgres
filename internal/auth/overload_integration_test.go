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
	a.addresses = newLimiter(20, time.Second, time.Minute)
	resume := make(chan struct{})
	a.watchHashing(func() { <-resume })

	body := `{"email":"admin@example.com","password":"` + strings.Repeat("x", 1<<20-100) + `"}`
	before := heap()
	var wg sync.WaitGroup
	for i := range 300 {
		wg.Go(func() {
			r := httptest.NewRequest("POST", "/api/session", strings.NewReader(body))
			r.RemoteAddr = fmt.Sprintf("198.51.100.%d:1", i%60)
			r.Header.Set("Content-Type", "application/json")
			a.handler.ServeHTTP(httptest.NewRecorder(), r)
		})
	}
	defer wg.Wait()
	defer close(resume)
	assertHeapStaysSmall(t, before, time.Second)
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
