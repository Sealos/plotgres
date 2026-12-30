//go:build integration

package plotgres_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	plotgres "github.com/Sealos/plotgres/go"
	"github.com/Sealos/plotgres/internal/store/schema"
	"github.com/Sealos/plotgres/internal/testdb"
)

const password = "a made-up password"

// start runs Plotgres on a server of an application, at the address that its public URL says.
func start(t *testing.T, path, databaseURL string, mount func(*http.ServeMux, *plotgres.Plotgres), options ...plotgres.Option) (p *plotgres.Plotgres, address string, log *lines) {
	t.Helper()
	log = &lines{}
	mux := http.NewServeMux()
	web := httptest.NewUnstartedServer(mux)
	address = "http://" + web.Listener.Addr().String() + path
	p, err := plotgres.New(t.Context(), append([]plotgres.Option{
		plotgres.WithDatabaseURL(databaseURL), plotgres.WithEncryptionKey(key), plotgres.WithPublicURL(address), log.logger(),
		plotgres.WithSettings(map[string]string{"PLOTGRES_DATABASE_SCHEMA": testdb.Schema()}),
	}, options...)...)
	if err != nil {
		t.Fatal(err)
	}
	if mount == nil {
		mux.Handle(p.Path()+"/", p)
	} else {
		mount(mux, p)
	}
	web.Start()
	t.Cleanup(web.Close)
	closeAtEnd(t, p)
	return p, address, log
}

func ready(t *testing.T, p *plotgres.Plotgres) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if err := p.Ready(ctx); err != nil {
		t.Fatal(err)
	}
}

type object = map[string]any

type person struct {
	t       *testing.T
	client  *http.Client
	address string
}

func (p person) send(method, path string, body any) (*http.Response, error) {
	content, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	if body == nil {
		content = nil
	}
	r, err := http.NewRequestWithContext(p.t.Context(), method, p.address+path, bytes.NewReader(content))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	return p.client.Do(r)
}

func (p person) must(method, path string, body any) (answer object) {
	p.t.Helper()
	response, err := p.send(method, path, body)
	if err != nil {
		p.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	content, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode >= 300 {
		p.t.Fatalf("%s %s: %d %s %v", method, path, response.StatusCode, content, err)
	}
	_ = json.Unmarshal(content, &answer) // Some answers are empty, or have several lines.
	return answer
}

// signIn creates the first administrator, and signs them in.
func signIn(t *testing.T, address string, log *lines) person {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	ada := person{t, &http.Client{Jar: jar}, address}
	ada.must("POST", "/api/setup", object{"token": log.token(), "name": "Ada", "email": "ada@example.com", "password": password})
	ada.must("POST", "/api/session", object{"email": "ada@example.com", "password": password})
	return ada
}

func (p person) connect(databaseURL string) (id string) {
	p.t.Helper()
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		p.t.Fatal(err)
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil {
		p.t.Fatal(err)
	}
	reader := "go_reader_" + parsed.Path[len(parsed.Path)-8:]
	admin := testdb.Connect(p.t, databaseURL, testdb.Schema())
	if _, err := admin.Exec(p.t.Context(), "CREATE ROLE "+reader+" LOGIN PASSWORD 'reader'"); err != nil {
		p.t.Fatal(err)
	}
	p.t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP ROLE "+reader) })
	return p.must("POST", "/api/connections", object{"name": "Shop", "host": parsed.Hostname(), "port": port, "database": parsed.Path[1:], "username": reader,
		"password": "reader", "tls_mode": "disable", "ca_certificate": "", "max_connections": 5, "statement_timeout_seconds": 60, "row_limit": 100_000, "byte_limit_megabytes": 200,
		"time_zone": "UTC", "default_access": "sql", "expose_user_identity": false})["id"].(string)
}

func TestAnApplicationWithPlotgres(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		path  string
		mount func(*http.ServeMux, *plotgres.Plotgres)
	}{
		"at the root":  {"", nil},
		"below a path": {"/team/analytics", nil},
		"with the path taken off": {"/analytics", func(mux *http.ServeMux, p *plotgres.Plotgres) {
			mux.Handle("/analytics/", http.StripPrefix("/analytics", p))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p, address, log := start(t, test.path, testdb.New(t), test.mount)
			if status, body := get(t, address+"/", "Accept", "text/html"); status != http.StatusOK || !strings.Contains(body, "<html") {
				t.Errorf("the page: %d %s", status, body)
			}
			if test.path != "" {
				if status, _ := get(t, address); status != http.StatusOK { // The mux of the application redirects it.
					t.Errorf("without the slash: %d", status)
				}
			}
			ready(t, p)
			if status, body := get(t, address+"/readyz"); status != http.StatusOK {
				t.Errorf("/readyz: %d %s", status, body)
			}
			ada := signIn(t, address, log)
			if me := fmt.Sprint(ada.must("GET", "/api/account", nil)); !strings.Contains(me, "ada@example.com") {
				t.Errorf("signed in as %s", me)
			}
		})
	}
}

func TestRequestsWaitForTheStart(t *testing.T) {
	t.Parallel()
	databaseURL := testdb.New(t)
	// Another instance that changes the tables.
	other := testdb.Connect(t, databaseURL, testdb.Schema())
	if _, err := other.Exec(t.Context(), "SELECT pg_advisory_lock($1)", schema.LockKey(testdb.Schema())); err != nil {
		t.Fatal(err)
	}
	p, address, _ := start(t, "/analytics", databaseURL, nil)
	if status, _ := get(t, address+"/healthz"); status != http.StatusOK {
		t.Errorf("/healthz is %d while it starts", status)
	}
	if status, _ := get(t, address+"/readyz"); status != http.StatusServiceUnavailable {
		t.Errorf("/readyz is %d while it starts", status)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := p.Ready(ctx); err != context.DeadlineExceeded { //nolint:errorlint // It is that one.
		t.Errorf("Ready says %v", err)
	}
	answered := make(chan int, 1)
	go func() {
		status, _ := get(t, address+"/api/account")
		answered <- status
	}()
	select {
	case status := <-answered:
		t.Errorf("it answers %d before it has started", status)
	case <-time.After(300 * time.Millisecond):
	}
	if _, err := other.Exec(t.Context(), "SELECT pg_advisory_unlock_all()"); err != nil {
		t.Fatal(err)
	}
	if status := <-answered; status != http.StatusUnauthorized {
		t.Errorf("after the start it answers %d", status)
	}
}

func TestClosingWhileItStarts(t *testing.T) {
	t.Parallel()
	databaseURL := testdb.New(t)
	other := testdb.Connect(t, databaseURL, testdb.Schema())
	if _, err := other.Exec(t.Context(), "SELECT pg_advisory_lock($1)", schema.LockKey(testdb.Schema())); err != nil {
		t.Fatal(err)
	}
	p, address, log := start(t, "/analytics", databaseURL, nil, plotgres.WithOnError(func(err error) { t.Errorf("the application is told of %v", err) }))
	began := time.Now()
	if err := p.Close(); err != nil || time.Since(began) > 5*time.Second {
		t.Errorf("%v after %s", err, time.Since(began))
	}
	if err := p.Ready(t.Context()); err == nil || strings.Contains(log.String(), `"level":"ERROR"`) {
		t.Errorf("Ready says %v, and the log %s", err, log)
	}
	if status, body := get(t, address+"/"); status != http.StatusServiceUnavailable || !strings.Contains(body, `"stopping"`) {
		t.Errorf("%d %s", status, body)
	}
}

func TestClosingDuringAQuery(t *testing.T) {
	t.Parallel()
	p, address, log := start(t, "/analytics", testdb.New(t), nil)
	ready(t, p)
	ada := signIn(t, address, log)
	data := testdb.New(t)
	connection := ada.connect(data)
	watch := testdb.Connect(t, data, testdb.Schema())
	running := func() (count int) {
		t.Helper()
		if err := watch.QueryRow(t.Context(), "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event = 'PgSleep'").Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	ended := make(chan string, 2)
	for _, seconds := range []string{"3", "55"} {
		go func() {
			response, err := ada.send("POST", "/api/connections/"+connection+"/run", object{"sql": "SELECT 'slept', pg_sleep(" + seconds + ")"})
			if err != nil {
				ended <- err.Error()
				return
			}
			defer func() { _ = response.Body.Close() }()
			body, err := io.ReadAll(response.Body)
			ended <- fmt.Sprint(string(body), err)
		}()
	}
	for deadline := time.Now().Add(20 * time.Second); running() < 2; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the queries do not run")
		}
	}
	began := time.Now()
	closed := make(chan error, 1)
	go func() { closed <- p.Close() }()
	if first := <-ended; !strings.Contains(first, `["slept",`) {
		t.Errorf("the short query ended with %s", first)
	}
	if err := <-closed; err != nil {
		t.Error(err)
	}
	if took := time.Since(began); took < 7*time.Second || took > 15*time.Second {
		t.Errorf("closing took %s", took)
	}
	if last := <-ended; strings.Contains(last, `["slept",`) {
		t.Errorf("the long query ended with %s", last)
	}
	if count := running(); count != 0 {
		t.Errorf("%d queries still run", count)
	}
}

// Two installations in one application, and two instances of one of them.
func TestSeveralInstances(t *testing.T) {
	t.Parallel()
	shared := testdb.New(t)
	first, one, log := start(t, "/one", shared, nil)
	ready(t, first)
	signIn(t, one, log)
	second, two, _ := start(t, "/two", testdb.New(t), nil)
	ready(t, second)
	third, three, _ := start(t, "/one", shared, nil)
	ready(t, third)
	body := object{"email": "ada@example.com", "password": password}
	for address, want := range map[string]int{two: http.StatusUnauthorized, three: http.StatusOK} {
		response, err := person{t, new(http.Client), address}.send("POST", "/api/session", body)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != want {
			t.Errorf("%s answers %d, want %d", address, response.StatusCode, want)
		}
	}
	if err := first.Close(); err != nil {
		t.Error(err)
	}
	if status, _ := get(t, three+"/readyz"); status != http.StatusOK {
		t.Errorf("without the first, the third answers %d", status)
	}
}

func TestDueWorkByARoute(t *testing.T) {
	t.Parallel()
	const secret = "a made-up secret of a cron job"
	p, address, _ := start(t, "/analytics", testdb.New(t), nil, plotgres.WithDueWork(plotgres.DueByRoute),
		plotgres.WithCronSecret(strings.ReplaceAll(secret, " ", "-")), plotgres.WithCronSeconds(20))
	ready(t, p)
	if status, body := get(t, address+"/api/due-work", "Authorization", "Bearer "+strings.ReplaceAll(secret, " ", "-")); status != http.StatusOK || !strings.Contains(body, `"still_due":0`) {
		t.Errorf("%d %s", status, body)
	}
	if status, _ := get(t, address+"/api/due-work"); status != http.StatusUnauthorized {
		t.Errorf("without the secret: %d", status)
	}
}

// hiding is the writer of simple middleware, without a method Unwrap.
type hiding struct{ http.ResponseWriter }

func (w hiding) Flush() { w.ResponseWriter.(http.Flusher).Flush() }

// Nothing can end the request then, and the query waits for the client too. Close leaves both behind, without their connections.
func TestClosingWhileAClientHoldsAResult(t *testing.T) {
	t.Parallel()
	own := testdb.New(t)
	p, address, log := start(t, "/analytics", own, func(mux *http.ServeMux, p *plotgres.Plotgres) {
		mux.HandleFunc("/analytics/", func(w http.ResponseWriter, r *http.Request) { p.ServeHTTP(hiding{w}, r) })
	})
	ready(t, p)
	ada := signIn(t, address, log)
	data := testdb.New(t)
	connection := ada.connect(data)
	watch := testdb.Connect(t, data, testdb.Schema())
	watchOwn := testdb.Connect(t, own, testdb.Schema())

	ada.client.Transport = &http.Transport{DisableCompression: true} // So that it is large on its way.
	response, err := ada.send("POST", "/api/connections/"+connection+"/run", object{"sql": "SELECT repeat(md5(n::text), 30) FROM generate_series(1, 100000) n"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var waits bool
		if err := watch.QueryRow(t.Context(), "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event = 'ClientWrite')").Scan(&waits); err != nil {
			t.Fatal(err)
		}
		if waits {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the result does not wait for its client")
		}
	}
	began := time.Now()
	if err := p.Close(); err == nil || time.Since(began) > 20*time.Second {
		t.Errorf("Close: %v after %s", err, time.Since(began))
	}
	leftBehind.Store(p, true)
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var ofPlotgres, ofConnection int
		const sessions = "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND backend_type = 'client backend' AND "
		if err := errors.Join(watchOwn.QueryRow(t.Context(), sessions+"pid <> pg_backend_pid()").Scan(&ofPlotgres),
			watch.QueryRow(t.Context(), sessions+"usename LIKE 'go_reader_%'").Scan(&ofConnection)); err != nil {
			t.Fatal(err)
		}
		if ofPlotgres+ofConnection == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d sessions of Plotgres are left, and %d of the connection", ofPlotgres, ofConnection)
		}
	}
}
