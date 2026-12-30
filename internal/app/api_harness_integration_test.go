//go:build integration

package app

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/store/storetest"
	"github.com/Sealos/plotgres/internal/testdb"
)

func TestMain(m *testing.M) { storetest.Main(m) }

const readerPassword = "hunter2"

type object = map[string]any

// api is the whole program behind a real HTTP server, with one database for its
// metadata and another that people query.
type api struct {
	t       *testing.T
	modules *modules
	pool    *pgxpool.Pool // the one that modules use
	url     string
	// hostURL is url without the path below which Plotgres is.
	hostURL string
	handler http.Handler
	config  config.Config
	// metadataURL is what another instance needs too.
	metadataURL string
	logs        *lockedBuffer
	metadata    *pgx.Conn
	data        *pgx.Conn // a superuser
	reader      string    // the role of the connections
	settings    object    // of a connection to data
	admin       *person
}

func newAPI(t *testing.T, change ...func(*config.Config)) *api {
	t.Helper()
	metadataURL, dataURL := storetest.New(t), testdb.New(t)
	a := &api{t: t, logs: &lockedBuffer{}, data: connect(t, dataURL)}

	cfg := config.Config{Getenv: config.Getenv, EncryptionKey: config.NewSecret(make([]byte, 32)), ExportRows: 1000, ExportMegabytes: 10, HistoryDays: 90, HistoryRows: 1000, AuditDays: 365,
		ResultMegabytes: 1, ResultTotalMegabytes: 10, ResultDays: 30, SchedulesPerUser: 5, AlertsPerUser: 5, ReportsPerUser: 5, VersionDays: 30, VersionCount: 20, DatabaseSchema: testdb.Schema(),
		SQLHelpLimits: config.SQLHelpLimits{PerUser: 1000, Total: 1000, Bytes: 40_000, Time: 20 * time.Second}}
	for _, f := range change {
		f(&cfg)
	}
	a.config, a.metadataURL = cfg, metadataURL
	a.metadata = testdb.Connect(t, metadataURL, cfg.DatabaseSchema)
	a.serve()

	a.reader = "test_reader_" + strings.ToLower(rand.Text())
	a.execData("CREATE ROLE " + a.reader + " LOGIN PASSWORD '" + readerPassword + "'")
	t.Cleanup(func() { a.execData("DROP OWNED BY " + a.reader + " CASCADE; DROP ROLE " + a.reader) })
	parsed, err := url.Parse(dataURL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil {
		t.Fatal(err)
	}
	a.settings = object{
		"name": "Shop", "host": parsed.Hostname(), "port": port, "database": parsed.Path[1:], "username": a.reader, "password": readerPassword,
		"tls_mode": "disable", "ca_certificate": "", "max_connections": 5, "statement_timeout_seconds": 60, "row_limit": 1000,
		"byte_limit_megabytes": 10, "time_zone": "UTC", "default_access": "none", "expose_user_identity": false,
		"allow_server_programs": false,
	}
	a.admin = a.person("Admin", server.RoleAdministrator)
	return a
}

// serve starts an instance on the metadata of a.
func (a *api) serve() {
	t := a.t
	t.Helper()
	metadata, err := store.Open(t.Context(), testdb.WithParameters(t, a.metadataURL, url.Values{"connect_timeout": {"60"}}), a.config.DatabaseSchema)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(metadata.Close)
	if err := metadata.Migrate(t.Context(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	a.pool = metadata.Pool()
	logger := slog.New(slog.NewJSONHandler(a.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	if a.modules, err = newModules(a.config, metadata, logger, nil); err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(server.Options{Logger: logger, PublicAddress: a.config.PublicAddress, TrustedProxies: a.config.TrustedProxies, Authenticate: a.modules.authentication.Authenticate, EnterToken: a.modules.tokens.Enter,
		EmbedOrigins: a.modules.sharing.EmbedOrigins, SignedEmbedOrigins: a.modules.sharing.SignedEmbedOrigins, Began: a.modules.requests.Begin, Routes: a.modules.routes()})
	if err != nil {
		t.Fatal(err)
	}
	a.handler = srv.Handler()
	web := httptest.NewServer(a.handler)
	t.Cleanup(func() {
		a.modules.close()
		web.CloseClientConnections()
		web.Close()
	})
	a.hostURL = web.URL
	a.url = web.URL + a.config.PublicAddress.Path()
}

// another starts a second instance with the same metadata.
func (a *api) another() *api {
	a.t.Helper()
	b := *a
	b.logs = &lockedBuffer{}
	b.serve()
	return &b
}

// at returns the same person at another instance.
func (p *person) at(a *api) *person {
	moved := *p
	moved.a = a
	return &moved
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func connect(t *testing.T, databaseURL string) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

func (a *api) execData(sql string) {
	a.t.Helper()
	if _, err := a.data.PgConn().Exec(context.Background(), sql).ReadAll(); err != nil {
		a.t.Fatalf("%s: %v", sql, err)
	}
}

func scan[T any](t *testing.T, conn *pgx.Conn, sql string, args ...any) (value T) {
	t.Helper()
	if err := conn.QueryRow(t.Context(), sql, args...).Scan(&value); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return value
}

// patience is how long a test waits for something that takes no time.
const patience = 20 * time.Second

func (a *api) await(what string, condition func() bool) {
	a.t.Helper()
	for deadline := time.Now().Add(patience); !condition(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			a.t.Fatalf("%s did not happen", what)
		}
	}
}

// awaitActive waits until the data server has this many queries of the reader that go on until something ends them: they
// sleep, wait for a lock, or wait for somebody to take their rows. Before each query, Plotgres sends short ones of its own.
// Whoever took one of those for the query would cancel before it began, and then no request to cancel has to be sent. With 0,
// nothing of the reader runs.
func (a *api) awaitActive(count int) {
	a.t.Helper()
	a.await(fmt.Sprintf("%d active queries", count), func() bool {
		return scan[int](a.t, a.data, "SELECT count(*) FROM pg_stat_activity WHERE usename = $1 AND state = 'active' AND ($2 = 0 OR wait_event IN ('PgSleep', 'ClientWrite') OR wait_event_type = 'Lock')", a.reader, count) == count
	})
}

// person is a signed-in user, or nobody without an API token.
type person struct {
	a      *api
	id     string
	email  string
	cookie string
	// meant is the user that requests name as their sender, if any.
	meant string
	// address is where the proxy says that they are, if any.
	address string
	// older is true for the web app of a version that does not know the lines about the state.
	older bool
	// token is an access token, which is sent if there is one.
	token string
	// header is what else is sent.
	header map[string]string
}

// person creates a user and a session without the cost of hashing passwords.
func (a *api) person(name string, role server.Role) *person {
	a.t.Helper()
	p := &person{a: a, cookie: rand.Text(), email: strings.ToLower(name+"."+rand.Text()) + "@example.com"}
	p.id = scan[string](a.t, a.metadata, `INSERT INTO plotgres.users (email, name, role, password_hash)
		VALUES ($1, $2, $3, '$argon2id$none') RETURNING id::text`, p.email, name, role)
	hash := sha256.Sum256([]byte(p.cookie))
	if _, err := a.metadata.Exec(a.t.Context(), `INSERT INTO plotgres.sessions (token_hash, user_id, expires_at)
		VALUES ($1, $2, now() + interval '1 day')`, hash[:], p.id); err != nil {
		a.t.Fatal(err)
	}
	return p
}

// sessionCookie is what the browser of a person sends. Without TLS, it has another name.
func (p *person) sessionCookie() string {
	return p.a.config.PublicAddress.CookieName("plotgres_session") + "=" + p.cookie
}

// incoming is an answer that is still arriving. The end of the test closes it.
type incoming struct {
	StatusCode int
	Header     http.Header
	Body       io.ReadCloser
}

// start sends a request and returns when the status arrives.
func (p *person) start(ctx context.Context, method, path string, body any) incoming {
	p.a.t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		p.a.t.Fatal(err)
	}
	if method == http.MethodGet {
		encoded = nil // Routes without a session refuse one.
	}
	r, err := http.NewRequestWithContext(ctx, method, p.a.url+path, bytes.NewReader(encoded))
	if err != nil {
		p.a.t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	if !p.older {
		r.Header.Set("Plotgres-Result-States", "1")
	}
	if p.cookie != "" {
		r.Header.Set("Cookie", p.sessionCookie())
	}
	if p.meant != "" {
		r.Header.Set("Plotgres-User-Id", p.meant)
	}
	if p.token != "" {
		r.Header.Set("Authorization", "Bearer "+p.token)
	}
	for name, value := range p.header {
		r.Header.Set(name, value)
	}
	if p.address != "" {
		r.Header.Set("X-Forwarded-For", p.address)
	}
	response, err := ownClient.Do(r)
	if err != nil {
		p.a.t.Fatal(err)
	}
	p.a.t.Cleanup(func() { _ = response.Body.Close() })
	return incoming{response.StatusCode, response.Header, response.Body}
}

type answer struct {
	t      *testing.T
	status int
	header http.Header
	body   string
}

func (p *person) send(method, path string, body any) answer {
	p.a.t.Helper()
	response := p.start(p.a.t.Context(), method, path, body)
	content, err := io.ReadAll(response.Body)
	if err != nil {
		p.a.t.Fatal(err)
	}
	return answer{p.a.t, response.StatusCode, response.Header, string(content)}
}

func (r answer) want(status int) answer {
	r.t.Helper()
	if r.status != status {
		r.t.Fatalf("status = %d, want %d: %s", r.status, status, r.body)
	}
	return r
}

func (r answer) decode() object {
	r.t.Helper()
	var body object
	if err := json.Unmarshal([]byte(r.body), &body); err != nil {
		r.t.Fatalf("%q: %v", r.body, err)
	}
	return body
}

func (r answer) wantError(status int, code string) {
	r.t.Helper()
	r.want(status)
	if got := r.decode()["error"].(object)["code"]; got != code {
		r.t.Fatalf("error = %s, want %s", r.body, code)
	}
}

func (r answer) id() string {
	r.t.Helper()
	return r.decode()["id"].(string)
}

// with returns a copy of an object with some values changed, as pairs.
func with(base object, changes ...any) object {
	changed := object{}
	for key, value := range base {
		changed[key] = value
	}
	for i := 0; i < len(changes); i += 2 {
		changed[changes[i].(string)] = changes[i+1]
	}
	return changed
}

func (a *api) connection(changes ...any) string {
	a.t.Helper()
	return a.admin.send("POST", "/api/connections", with(a.settings, changes...)).want(http.StatusCreated).id()
}

func (a *api) grant(connection string, p *person, level access.Level) {
	a.t.Helper()
	a.admin.send("PUT", "/api/connections/"+connection+"/grants/"+p.id, object{"access": level}).want(http.StatusNoContent)
}

func questionOn(connection, sql string, changes ...any) object {
	return with(object{"connection_id": connection, "name": "Question", "description": "", "kind": "sql", "sql": sql,
		"parameters": []object{}, "visualization": object{"type": "table"}}, changes...)
}

func (a *api) question(connection, sql string, changes ...any) string {
	a.t.Helper()
	return a.admin.send("POST", "/api/questions", questionOn(connection, sql, changes...)).want(http.StatusCreated).id()
}

func cardFor(question string) object {
	return object{"kind": "question", "question_id": question, "x": 0, "y": 0, "width": 6, "height": 4}
}

// dashboard creates one with these cards, and returns it.
func (a *api) dashboard(cards ...object) object {
	a.t.Helper()
	return a.admin.send("POST", "/api/dashboards", object{"name": "Dashboard", "cards": cards}).want(http.StatusCreated).decode()
}

func cardsOf(dashboard object) []object {
	var cards []object
	for _, card := range dashboard["cards"].([]any) {
		cards = append(cards, card.(object))
	}
	return cards
}

// result is a stream that ended.
type result struct {
	id      string
	source  object // of a saved question
	columns []object
	zone    string // the time zone of the connection
	rows    [][]*string
	states  []string // each once, in their order
	last    object
}

func (r result) failure() object {
	failure, _ := r.last["error"].(object)
	return failure
}

// parse reads a stream as the web app does: every line is one JSON value.
func parse(t *testing.T, body string) (r result) {
	t.Helper()
	if !strings.HasSuffix(body, "\n") {
		t.Fatalf("the last line has no end: %q", body)
	}
	lines := bufio.NewScanner(strings.NewReader(body))
	lines.Buffer(nil, 64<<20)
	for lines.Scan() {
		if r.last != nil {
			t.Fatalf("a line after the last one: %q", lines.Text())
		}
		if strings.HasPrefix(lines.Text(), "[") {
			var row []*string
			if err := json.Unmarshal(lines.Bytes(), &row); err != nil {
				t.Fatalf("%q: %v", lines.Text(), err)
			}
			if len(row) != len(r.columns) {
				t.Fatalf("%d values for %d columns", len(row), len(r.columns))
			}
			r.rows = append(r.rows, row)
			continue
		}
		var line struct {
			ID      string   `json:"execution_id"`
			Columns []object `json:"columns"`
			Zone    string   `json:"time_zone"`
			Version int      `json:"question_version"`
			State   string   `json:"state"`
		}
		if err := json.Unmarshal(lines.Bytes(), &line); err != nil {
			t.Fatalf("%q: %v", lines.Text(), err)
		}
		if line.Version != 0 {
			if r.source != nil || r.columns != nil || r.states != nil {
				t.Fatalf("not the first line: %q", lines.Text())
			}
			if err := json.Unmarshal(lines.Bytes(), &r.source); err != nil {
				t.Fatal(err)
			}
		} else if line.State != "" {
			if len(r.states) == 0 || r.states[len(r.states)-1] != line.State {
				r.states = append(r.states, line.State)
			}
		} else if line.Columns != nil {
			r.id, r.columns, r.zone = line.ID, line.Columns, line.Zone
		} else if err := json.Unmarshal(lines.Bytes(), &r.last); err != nil {
			t.Fatalf("%q: %v", lines.Text(), err)
		}
	}
	if r.last == nil {
		t.Fatalf("the stream has no last line: %q", body)
	}
	return r
}

func (p *person) run(connection, sql string) result {
	p.a.t.Helper()
	return parse(p.a.t, p.send("POST", "/api/connections/"+connection+"/run", object{"sql": sql}).want(http.StatusOK).body)
}

// value runs SQL for its only value.
func (p *person) value(connection, sql string) string {
	p.a.t.Helper()
	r := p.run(connection, sql)
	if r.failure() != nil || len(r.rows) != 1 || len(r.rows[0]) != 1 || r.rows[0][0] == nil {
		p.a.t.Fatalf("%s: %v %v", sql, r.rows, r.last)
	}
	return *r.rows[0][0]
}

func (p *person) history(path string) []object {
	p.a.t.Helper()
	var entries []object
	for _, entry := range p.send("GET", path, nil).want(http.StatusOK).decode()["executions"].([]any) {
		entries = append(entries, entry.(object))
	}
	return entries
}

func readAll(t *testing.T, response incoming) string {
	t.Helper()
	content, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}
