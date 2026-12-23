//go:build integration

package query

import (
	"context"
	"crypto/rand"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/testdb"
)

// database is an empty database with a role that can only read.
type database struct {
	t      *testing.T
	admin  *pgx.Conn // a superuser
	url    string
	name   string
	reader string
	conn   Connection
}

func newDatabase(t *testing.T) *database {
	t.Helper()
	databaseURL := testdb.New(t)
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.ParseUint(parsed.Port(), 10, 16)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgx.Connect(t.Context(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })

	d := &database{t: t, admin: admin, url: databaseURL, name: parsed.Path[1:]}
	d.reader = d.role("reader", "LOGIN PASSWORD 'hunter2'")
	d.conn = Connection{
		ID: rand.Text(),
		Target: pgdial.Target{
			Host: parsed.Hostname(), Port: uint16(port), Database: d.name, Username: d.reader,
			Password: config.NewSecret([]byte("hunter2")), TLSMode: pgdial.TLSDisable,
		},
		MaxConnections:   1,
		StatementTimeout: 20 * time.Second,
		RowLimit:         1000,
		ByteLimit:        1 << 20,
		TimeZone:         "UTC",
	}
	return d
}

func (d *database) exec(statements ...string) {
	d.t.Helper()
	for _, sql := range statements {
		// The simple protocol allows several statements.
		if _, err := d.admin.PgConn().Exec(context.Background(), sql).ReadAll(); err != nil {
			d.t.Fatalf("%s: %v", sql, err)
		}
	}
}

func (d *database) scalar(sql string) string {
	d.t.Helper()
	result := d.admin.PgConn().ExecParams(context.Background(), sql, nil, nil, nil, nil).Read()
	if result.Err != nil || len(result.Rows) == 0 {
		d.t.Fatalf("%s: %d rows, %v", sql, len(result.Rows), result.Err)
	}
	return string(result.Rows[0][0])
}

func (d *database) version() int {
	version, err := strconv.Atoi(d.scalar("SELECT current_setting('server_version_num')"))
	if err != nil {
		d.t.Fatal(err)
	}
	return version
}

// role creates a role with a unique name, because roles belong to the server.
func (d *database) role(name, options string) string {
	d.t.Helper()
	role := "test_" + name + "_" + strings.ToLower(rand.Text())
	d.exec("CREATE ROLE " + role + " " + options)
	d.t.Cleanup(func() { d.exec("DROP OWNED BY "+role+" CASCADE", "DROP ROLE "+role) })
	return role
}

// await waits until sql, which must yield a boolean, is true.
func (d *database) await(what, sql string) {
	d.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for d.scalar(sql) != "t" {
		if time.Now().After(deadline) {
			d.t.Fatalf("%s did not happen", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// awaitActive waits until an execution of pg_sleep() is asleep. Its session is
// active earlier, while the statement is still being prepared.
func (d *database) awaitActive(id string) {
	d.t.Helper()
	d.await("the query "+id, "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE wait_event = 'PgSleep' AND application_name = 'plotgres "+id+"')")
}

func (d *database) awaitNoneActive() {
	d.t.Helper()
	d.await("the end of every query", "SELECT NOT EXISTS (SELECT FROM pg_stat_activity WHERE state <> 'idle' AND usename = '"+d.reader+"')")
}

func (d *database) sessions() string {
	return d.scalar("SELECT count(*) FROM pg_stat_activity WHERE usename = '" + d.reader + "'")
}

func newManager(t *testing.T, change func(*Options)) *Manager {
	t.Helper()
	options := Options{
		Dialer:         pgdial.NewDialer(nil, nil),
		MetadataSystem: func(context.Context) (string, error) { return "another server", nil },
	}
	if change != nil {
		change(&options)
	}
	m, err := NewManager(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m
}

// awaitSlots waits until exactly this many executions hold a slot. They keep it
// until their session is reset, which is after Execute returned and after the
// server was idle for a moment.
func awaitSlots(t *testing.T, m *Manager, want int) {
	t.Helper()
	used := func() int {
		m.limits.mu.Lock()
		defer m.limits.mu.Unlock()
		return m.limits.used[limitKey{limit: LimitTotal}]
	}
	for deadline := time.Now().Add(20 * time.Second); used() != want; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d executions hold a slot, want %d", used(), want)
		}
	}
}

// awaitWaiting waits until exactly this many executions wait for a slot.
func awaitWaiting(t *testing.T, m *Manager, want int) {
	t.Helper()
	waiting := func() int {
		m.limits.mu.Lock()
		defer m.limits.mu.Unlock()
		return len(m.limits.waiting)
	}
	for deadline := time.Now().Add(20 * time.Second); waiting() != want; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d executions wait for a slot, want %d", waiting(), want)
		}
	}
}

func (d *database) request(sql string, parameters ...string) Request {
	r := Request{ID: rand.Text(), Connection: d.conn, Principal: "user", SQL: sql}
	for _, parameter := range parameters {
		r.Parameters = append(r.Parameters, &parameter)
	}
	return r
}

// table collects a result. NULL becomes "NULL".
type table struct {
	columns []Column
	rows    [][]string
	calls   int
	onRow   func(context.Context) error
}

func (c *table) Columns(_ context.Context, columns []Column) error {
	c.calls++
	c.columns = columns
	return nil
}

func (c *table) Row(ctx context.Context, values [][]byte) error {
	row := make([]string, len(values))
	for i, value := range values {
		row[i] = "NULL"
		if value != nil {
			row[i] = string(value)
		}
	}
	c.rows = append(c.rows, row)
	if c.onRow != nil {
		return c.onRow(ctx)
	}
	return nil
}

func execute(t *testing.T, m *Manager, r Request) (*table, Summary, error) {
	t.Helper()
	result := new(table)
	summary, err := m.Execute(t.Context(), r, result)
	return result, summary, err
}

// value runs a query for its only value.
func value(t *testing.T, m *Manager, r Request) string {
	t.Helper()
	result, _, err := execute(t, m, r)
	if err != nil {
		t.Fatalf("%s: %v (%v)", r.SQL, err, errors.Unwrap(err))
	}
	if len(result.rows) != 1 || len(result.rows[0]) != 1 {
		t.Fatalf("%s: got %v", r.SQL, result.rows)
	}
	return result.rows[0][0]
}

func sqlState(err error) string {
	if sql := new(SQLError); errors.As(err, &sql) {
		return sql.SQLState
	}
	return ""
}

func category(err error) pgdial.Category {
	if failure := new(pgdial.Error); errors.As(err, &failure) {
		return failure.Category
	}
	return ""
}

func refusal(err error) RefusalReason {
	if refused := new(RefusedError); errors.As(err, &refused) {
		return refused.Reason
	}
	return ""
}

// check examines the reader as a connection that was not saved yet.
func (d *database) check(m *Manager, exposesIdentity bool) (Report, error) {
	return m.Check(d.t.Context(), Connection{
		Target: d.conn.Target, ExposeUserIdentity: exposesIdentity, AllowServerPrograms: d.conn.AllowServerPrograms,
	})
}

func codes(report Report) []WarningCode {
	var all []WarningCode
	for _, warning := range report.Warnings {
		all = append(all, warning.Code)
	}
	slices.Sort(all)
	return all
}
