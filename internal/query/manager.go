// Package query runs people's SQL on the databases they connected, and keeps it
// from harming those databases, Plotgres or each other.
package query

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgproto3"

	"github.com/Sealos/plotgres/internal/guard"
	"github.com/Sealos/plotgres/internal/pgdial"
)

// IdentitySetting is the PostgreSQL setting that holds the user's identity on
// connections that expose it. Row-level security policies read it with
// current_setting('plotgres.user', true).
const IdentitySetting = "plotgres.user"

const (
	// deadlineGrace is how much longer than its statement timeout an execution
	// may take before Plotgres stops waiting for the server.
	deadlineGrace = 10 * time.Second
	// abandonAfter is how long a cancelled execution may keep its socket. A
	// server that is blocked sending rows notices only that.
	abandonAfter = 10 * time.Second
)

// Connection is a database with the limits that its administrator chose.
type Connection struct {
	ID               string
	Target           pgdial.Target
	MaxConnections   int
	StatementTimeout time.Duration // includes the time the consumer takes
	RowLimit         int64
	ByteLimit        int64 // of the result as PostgreSQL sends it
	TimeZone         string
	// ExposeUserIdentity makes IdentitySetting available to the statement.
	ExposeUserIdentity bool
	// IdentityKey signs the identity, if ExposeUserIdentity is set too. SignedIdentitySetting then
	// takes the place of IdentitySetting.
	IdentityKey IdentityKey
	// AllowServerPrograms accepts a role that can run programs or write files on the
	// database server.
	AllowServerPrograms bool
}

func (c Connection) signs() bool { return c.ExposeUserIdentity && c.IdentityKey.id != "" }

// Fingerprint is the same for two connections with the same settings and secrets, however often they were loaded. It
// does not reveal the secrets.
func (c Connection) Fingerprint() string {
	target, key := c.Target.Fingerprint(), c.IdentityKey.ID()
	return fmt.Sprintf("%#v %s %s", c.withoutSecrets(), target, key)
}

// withoutSecrets leaves out what cannot be printed so that it is the same each time. Fingerprint has something in its place.
func (c Connection) withoutSecrets() Connection {
	c.Target, c.IdentityKey = pgdial.Target{}, IdentityKey{}
	return c
}

func (c Connection) validate() error {
	switch {
	case c.ID == "":
		return errors.New("the connection needs an identifier")
	case c.MaxConnections < 1:
		return errors.New("the connection must allow at least one query at a time")
	case c.StatementTimeout < time.Millisecond || c.StatementTimeout > 24*time.Hour:
		// Zero would turn the timeout off.
		return errors.New("the statement timeout must be between 1 millisecond and 24 hours")
	case c.RowLimit < 1 || c.ByteLimit < 1:
		return errors.New("the row and byte limits must be positive")
	case c.TimeZone == "":
		return errors.New("the time zone is required")
	}
	return nil
}

// Request is one execution of one statement.
type Request struct {
	// ID identifies the execution for Cancel, in the query history and in the
	// application_name that database administrators see.
	ID         string
	Connection Connection
	// Principal is the user or share link that is limited and may cancel. The
	// caller must keep the two kinds apart, for example with a prefix.
	Principal string
	Dashboard string // empty if the query does not belong to one
	// Waiting is called when the execution has to wait for a slot, and again whenever it
	// changes whether only the principal's own queries have the slots. It can be nil.
	Waiting func(own bool)
	// Admitted is called when the execution has its slot, before anything is sent to the
	// data server. An error ends it. It can be nil. See Execution.Leave for when it is
	// called again.
	Admitted func() error
	// Began is called with the clock of the data server, in the time zone of the connection, once the
	// statement is ready and before the consumer gets anything. The clock is read in the transaction of the
	// statement, right before it, without another round trip. It can be nil.
	Began func(now time.Time)
	// Background is for work that nobody waits for. It gets a slot only after
	// everyone else who waits, and at most half of those of the connection.
	Background bool
	// Visitor is for someone with a public link. They have the rules of background work, and
	// all visitors together get at most a quarter of the slots of the connection.
	Visitor bool
	SQL     string
	// ConvertPlaces gives the values of PostGIS as GeoJSON in longitude and latitude, see places.go. Other
	// values, and a result without any of PostGIS, stay as they are.
	ConvertPlaces bool
	// Enough is after how much the consumer ends the execution. It then gets that without waiting for more.
	Enough Enough
	// Parameters are the values of $1, $2 and so on in PostgreSQL's text format.
	// PostgreSQL infers their types. nil is NULL.
	Parameters []*string
	// UserIdentity is the value of IdentitySetting, or what SignedIdentitySetting proves.
	UserIdentity string
}

// Enough is how much of a result a consumer takes. What is 0 has no limit.
type Enough struct {
	Rows  int
	Bytes int // of all values together
	Value int // the bytes that count of one value
}

func (r Request) validate() error {
	switch {
	case r.ID == "" || len(r.ID) > 50: // PostgreSQL cuts application_name at 63 bytes.
		return errors.New("the execution needs an identifier of at most 50 bytes")
	case r.Principal == "":
		return errors.New("the execution needs a principal")
	case r.Connection.ExposeUserIdentity && r.UserIdentity == "":
		return ErrNoIdentity
	}
	texts := []string{r.ID, r.SQL, r.UserIdentity, r.Connection.TimeZone}
	for _, parameter := range r.Parameters {
		if parameter != nil {
			texts = append(texts, *parameter)
		}
	}
	for _, text := range texts {
		// A null character would end the statement early inside the message.
		if strings.ContainsRune(text, 0) || !utf8.ValidString(text) {
			return &SQLError{SQLState: "22021", Message: "the SQL and its parameters must be valid UTF-8 without null characters"}
		}
	}
	return r.Connection.validate()
}

// Column describes a column of a result.
type Column struct {
	Name    string // not necessarily unique
	TypeOID uint32
	// Type is as PostgreSQL writes it, for example "timestamp with time zone". Those of PostGIS have no schema.
	Type string

	// postgis is the schema of PostGIS if the type belongs to it.
	postgis string

	// Title and Period are for people. This package leaves them empty, and only built questions
	// have them. See builder.Heading.
	Title, Period string
	// NewestFirst is whether the question sorts by this column before anything else, downwards. A
	// result that was cut then has the latest dates. It is false if that is not certain.
	NewestFirst bool
}

// Heading is what people read above the column.
func (c Column) Heading() string {
	if c.Title != "" {
		return c.Title
	}
	return c.Name
}

// Consumer receives a result while it arrives. An error from either method ends
// the execution.
//
// ctx ends when the execution must end: when the caller leaves, on Cancel, on
// Close and at the deadline. Both methods must then return soon. Until they do,
// the execution keeps its slot, although its query is stopped.
type Consumer interface {
	// Columns is called once, before the first row. It is not called for a query
	// that fails before it has a row.
	Columns(ctx context.Context, columns []Column) error
	// Row receives values in PostgreSQL's text format. nil is NULL. They are valid
	// only during the call. In a database with the encoding SQL_ASCII they may not
	// be valid UTF-8.
	Row(ctx context.Context, values [][]byte) error
}

// Truncation says why a result is incomplete.
type Truncation string

// Reasons for an incomplete result.
const (
	Complete       Truncation = ""
	TruncatedRows  Truncation = "row_limit"
	TruncatedBytes Truncation = "byte_limit"
	// TruncatedLargeRow means that the next row was larger than the byte limit, or
	// than 4 MiB, which no limit can raise. The result ends before that row.
	TruncatedLargeRow Truncation = "row_too_large"
)

// Summary describes an execution. After an error it covers what happened until
// then.
type Summary struct {
	Rows       int64
	Bytes      int64
	Truncation Truncation
	Duration   time.Duration // without the wait for a slot
	// HasGaps means that a built question should show periods without rows, and some are
	// missing because there would be too many. A Manager does not know it: runs sets it.
	HasGaps bool
	// Limited means that the result has as many rows as the question itself returns at most, so
	// others may be left out. It is not Truncation, which is a limit of Plotgres. runs sets it too.
	Limited bool
	// SingleRow means that nothing is missing although Limited is set, as far as the text of the SQL tells. It is for what
	// people read: alerts do not rely on it, because one that is silent is worse than one that cannot decide.
	SingleRow bool
	// Unsorted means that rows are missing or can be, and that the question sorts by nothing, so the database
	// decided which ones are here. runs sets it too.
	Unsorted bool
}

// MayLackRows tells whether the question itself can have left out rows, for what people read.
func (s Summary) MayLackRows() bool { return s.Limited && !s.SingleRow }

// Options configure a Manager. Zero values have defaults for a server with 1 GB
// of memory, except for Dialer and MetadataSystem, which are required.
type Options struct {
	Dialer *pgdial.Dialer
	// MetadataSystem returns system_identifier from pg_control_system() on the
	// server that stores the metadata.
	MetadataSystem func(context.Context) (string, error)
	// Metadata is where that is. Without it, foreign tables that lead there are
	// recognised only by their names and columns.
	Metadata Metadata

	MaxTotal        int           // executions and open connections, 20
	MaxPerPrincipal int           // 8
	MaxPerDashboard int           // of one principal, 6
	Wait            time.Duration // for a slot that others hold, 10 seconds
	OwnWait         time.Duration // for one that queries of the same principal hold, 5 minutes
	MaxWaiting      int           // of one principal, 50
	IdleTimeout     time.Duration // 5 minutes
	MaxLifetime     time.Duration // 30 minutes

	Guard *guard.Guard // for what goes on in the background, or nil
}

// Manager runs queries. It is safe for concurrent use.
type Manager struct {
	options Options
	limits  *limiter
	pools   *pools

	mu         sync.Mutex
	running    map[string]*execution
	closed     bool
	background sync.WaitGroup
	stop       chan struct{}
}

type execution struct {
	principal string
	cancel    context.CancelCauseFunc
}

// NewManager returns a Manager that must be closed.
func NewManager(options Options) (*Manager, error) {
	if options.Dialer == nil || options.MetadataSystem == nil {
		return nil, errors.New("a query manager needs a dialer and the metadata system")
	}
	setDefault(&options.MaxTotal, 20)
	setDefault(&options.MaxPerPrincipal, 8)
	setDefault(&options.MaxPerDashboard, 6)
	setDefault(&options.Wait, 10*time.Second)
	setDefault(&options.OwnWait, 5*time.Minute)
	setDefault(&options.MaxWaiting, 50)
	setDefault(&options.IdleTimeout, 5*time.Minute)
	setDefault(&options.MaxLifetime, 30*time.Minute)

	m := &Manager{
		options: options,
		limits:  newLimiter(),
		pools: &pools{
			dialer:         options.Dialer,
			metadataSystem: options.MetadataSystem,
			metadata:       options.Metadata,
			guard:          options.Guard,
			max:            options.MaxTotal,
			idleTimeout:    options.IdleTimeout,
			maxLifetime:    options.MaxLifetime,
			typeLifetime:   time.Minute,
			byID:           make(map[string]*pool),
			used:           make(map[string]int),
		},
		running: make(map[string]*execution),
		stop:    make(chan struct{}),
	}
	m.background.Go(options.Guard.Wrap(m.closeExpired))
	return m, nil
}

// SSHHostKey is pgdial.Dialer.HostKey, under the policy for connections.
func (m *Manager) SSHHostKey(ctx context.Context, host string, port uint16) (key, fingerprint string, err error) {
	return m.options.Dialer.HostKey(ctx, host, port)
}

func setDefault[T int | time.Duration](value *T, fallback T) {
	if *value <= 0 {
		*value = fallback
	}
}

func (m *Manager) closeExpired() {
	ticker := time.NewTicker(max(m.options.IdleTimeout/4, time.Millisecond))
	defer ticker.Stop()
	for {
		select {
		case now := <-ticker.C:
			m.pools.closeExpired(now)
		case <-m.stop:
			return
		}
	}
}

// Close cancels every execution, waits until they ended and closes every
// connection.
func (m *Manager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	for _, e := range m.running {
		e.cancel(ErrClosed)
	}
	close(m.stop)
	m.mu.Unlock()
	// First those that nobody uses, because an execution can wait long for whoever takes its rows. The others are closed when it
	// gives them back.
	m.pools.closeAll()
	m.background.Wait()
}

// CloseConnection closes the idle connections of a deleted connection record,
// and the others when their executions end. Changed settings do not need it.
func (m *Manager) CloseConnection(id string) { m.pools.closeConnection(id) }

// Cancel stops an execution, also one that is waiting for a slot. It reports
// whether there was one.
func (m *Manager) Cancel(id string) bool {
	return m.cancel(id, ErrCanceled, func(*execution) bool { return true })
}

// CancelOwn is Cancel for someone who may only stop their own executions.
func (m *Manager) CancelOwn(principal, id string) bool {
	return m.cancel(id, ErrCanceledOwn, func(e *execution) bool { return e.principal == principal })
}

func (m *Manager) cancel(id string, cause error, allowed func(*execution) bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.running[id]
	if e == nil || !allowed(e) {
		return false
	}
	e.cancel(cause)
	return true
}

// start registers an execution. The returned function ends it.
func (m *Manager) start(id string, e *execution) (end func(), err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}
	if m.running[id] != nil {
		return nil, fmt.Errorf("execution %s is already running", id)
	}
	m.running[id] = e
	m.background.Add(1)
	return func() {
		m.forget(id, e)
		m.background.Done()
	}, nil
}

// forget makes an execution impossible to cancel. Another one can have its
// identifier from then on.
func (m *Manager) forget(id string, e *execution) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.running[id] == e {
		delete(m.running, id)
	}
}

// Check opens a new session for c and describes the server. It returns a
// *RefusedError if Plotgres would refuse to run queries there, and ErrTimeZone if
// the server does not know the time zone. Of c it uses only the target, the time
// zone, ExposeUserIdentity, IdentityKey, AllowServerPrograms and, if the connection is saved, its ID and
// MaxConnections, within which the session counts.
func (m *Manager) Check(ctx context.Context, c Connection) (Report, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	leave, err := m.enterCheck(ctx, c, cancel)
	if err != nil {
		return Report{}, err
	}
	defer leave()

	session, err := m.pools.connect(ctx, c)
	if err != nil {
		return Report{}, classifySetup(ctx, err)
	}
	defer closeSession(session.pg)
	report := Report{ServerVersion: session.pg.ParameterStatus("server_version")}
	err = inspect(ctx, session.pg, m.options.Metadata, func(ctx context.Context, in inspector) (err error) {
		if report.Warnings, err = in.warnings(ctx, c.ExposeUserIdentity); err != nil {
			return err
		}
		if c.signs() {
			report.ChecksIdentity = true // Connecting tried it.
			if report.IdentityKeys, err = in.identityKeys(ctx); err != nil {
				return err
			}
		}
		return in.checkTimeZone(ctx, c.TimeZone)
	})
	if errors.Is(err, ErrTimeZone) {
		return Report{}, err
	}
	if err != nil {
		return Report{}, classifySetup(ctx, accessError(err))
	}
	return report, nil
}

// enterCheck waits for a place for a session that is only for looking at a connection. leave gives it back. With a context of
// InBackground, everybody else goes first.
func (m *Manager) enterCheck(ctx context.Context, c Connection, cancel context.CancelCauseFunc) (leave func(), err error) {
	end, err := m.start("check "+rand.Text(), &execution{cancel: cancel})
	if err != nil {
		return nil, err
	}
	most := max(c.MaxConnections, 1)
	demands := []demand{{limitKey{limit: LimitTotal}, m.options.MaxTotal}}
	if c.ID != "" {
		demands = append(demands, demand{limitKey{LimitConnection, c.ID}, most})
	}
	background := IsBackground(ctx)
	if background {
		demands = append(demands, m.backgroundDemands(c)...)
	}
	place, err := m.limits.acquire(ctx, m.patience(), claim{demands: demands, background: background}, nil)
	if err != nil {
		end()
		return nil, waitError(ctx, err)
	}
	unreserve, err := m.pools.reserve(c.ID, most)
	if err != nil {
		place.release()
		end()
		return nil, err
	}
	return func() {
		unreserve()
		place.release()
		end()
	}, nil
}

func (m *Manager) patience() patience {
	return patience{m.options.Wait, m.options.OwnWait, m.options.MaxWaiting}
}

// Join counts a request that waits for an execution of the same principal, as one of those
// that can wait. leave must be called when it does not wait any more. The error is a
// *BusyError.
func (m *Manager) Join(principal string) (leave func(), err error) {
	leave, ok := m.limits.join(principal, m.options.MaxWaiting)
	if !ok {
		return nil, &BusyError{Limit: LimitWaiting}
	}
	return leave, nil
}

func principalConnection(principal string, c Connection) limitKey {
	return limitKey{LimitPrincipalConnection, c.ID + " " + principal}
}

// waitError explains why no slot was given.
func waitError(ctx context.Context, err error) error {
	if errors.As(err, new(*BusyError)) {
		return err
	}
	return classify(ctx, err)
}

// Execute runs one statement in a read-only transaction and streams its result
// to consumer. A query that is still running when it returns is being cancelled.
//
// The error is ErrCanceled, ErrTimedOut, ErrClosed, ErrCopy, ErrNoIdentity, a
// *SQLError, *BusyError, *RefusedError, *ConsumerError, *pgdial.Error or
// pgdial.InvalidError, or it
// says what is wrong with the request.
func (m *Manager) Execute(ctx context.Context, r Request, consumer Consumer) (Summary, error) {
	if err := r.validate(); err != nil {
		return Summary{}, err
	}
	ctx, e, err := m.Begin(ctx, r.ID, r.Principal)
	if err != nil {
		return Summary{}, err
	}
	defer e.Close()
	summary, err := e.Run(ctx, r, consumer)
	return summary, e.End(ctx, err)
}

// Execution can be cancelled from Begin until End, also while nothing runs. It is
// for a caller that tells others the identifier first, or that runs more than one
// form of a statement, which then all have the same slot. One goroutine at a time can use it.
type Execution struct {
	manager    *Manager
	id         string
	registered *execution
	close      func()

	place *place // the last one, whose turn stays
	holds bool   // whether it is not given back yet
	// clean is closed when the session of the last Run was reset.
	clean chan struct{}
}

type executionKey struct{}

// Begin registers an execution. Its other methods need the context that this
// returns. It must be closed. The error can be ErrClosed.
func (m *Manager) Begin(ctx context.Context, id, principal string) (context.Context, *Execution, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	registered := &execution{principal, cancel}
	end, err := m.start(id, registered)
	if err != nil {
		cancel(nil)
		return nil, nil, err
	}
	e := &Execution{manager: m, id: id, registered: registered}
	e.close = sync.OnceFunc(func() {
		e.Leave()
		end()
		cancel(nil)
	})
	return context.WithValue(ctx, executionKey{}, e), e, nil
}

// Leave gives the slot back, once the session is reset. The next Run asks for one again,
// and so does Borrow with the context of Begin. Both go before everyone who came later than
// this execution and still waits then. Someone who waits already can get the slot in between.
// Without Leave, it would wait for itself in Borrow.
func (e *Execution) Leave() {
	if !e.holds {
		return
	}
	e.holds = false
	place, clean := e.place, e.clean
	e.manager.background.Go(e.manager.options.Guard.Wrap(func() {
		if clean != nil {
			<-clean
		}
		place.release()
	}))
}

// End makes the execution impossible to cancel and returns how it ended, given
// the error of its last Run. A cancellation can come too late to stop anything.
// Whoever sent it was told that it worked, so it counts all the same.
func (e *Execution) End(ctx context.Context, err error) error {
	e.manager.forget(e.id, e.registered)
	e.Leave()
	if err == nil && ctx.Err() != nil {
		return classify(ctx, ctx.Err())
	}
	return err
}

// Close releases what Begin took. It can be called more than once.
func (e *Execution) Close() { e.close() }

// Run is Manager.Execute for this execution, whose identifier and principal
// replace those of the request.
func (e *Execution) Run(ctx context.Context, r Request, consumer Consumer) (Summary, error) {
	r.ID, r.Principal = e.id, e.registered.principal
	if err := r.validate(); err != nil {
		return Summary{}, err
	}
	if isCopy(r.SQL) {
		return Summary{}, ErrCopy
	}
	if ctx.Err() != nil {
		return Summary{}, classify(ctx, ctx.Err())
	}
	if err := e.enter(ctx, r); err != nil {
		return Summary{}, err
	}
	m := e.manager
	ctx, cancel := context.WithCancelCause(ctx)
	clean := make(chan struct{})
	e.clean = clean
	run := &run{manager: m, request: r, consumer: consumer, cancel: cancel, before: -1}
	// Resetting the session can take a while and nobody has to wait for it. The
	// slot stays taken until then, so there are never more sessions than slots.
	// It is deferred because a consumer can panic, as net/http makes handlers do.
	defer m.background.Go(m.options.Guard.Wrap(func() {
		defer close(clean)
		defer cancel(nil)
		if run.conn != nil {
			run.finish()
		}
	}))
	started := time.Now()
	err := run.execute(ctx)
	run.summary.Duration = time.Since(started)
	return run.summary, err
}

// enter waits for a slot, or for the session of the last Run if there is one already.
func (e *Execution) enter(ctx context.Context, r Request) error {
	if e.holds {
		if e.clean != nil {
			select {
			case <-e.clean:
			case <-ctx.Done():
				return classify(ctx, ctx.Err())
			}
		}
		return nil
	}
	m := e.manager
	share := (r.Connection.MaxConnections + 1) / 2
	if r.Visitor {
		// Half of what all visitors have, so that one link leaves some to the others.
		share = (visitorShare(r.Connection.MaxConnections) + 1) / 2
	}
	demands := []demand{
		// About half, so that nobody can keep all others out. An error names the first limit
		// that is reached, so what the principal can change comes first.
		{principalConnection(r.Principal, r.Connection), share},
		{limitKey{LimitPrincipal, r.Principal}, m.options.MaxPerPrincipal},
		{limitKey{LimitConnection, r.Connection.ID}, r.Connection.MaxConnections},
		{limitKey{LimitTotal, ""}, m.options.MaxTotal},
	}
	if r.Dashboard != "" {
		// Of this principal, so that people with the same dashboard do not wait for each other. The other limits keep all of
		// them together from flooding the database.
		demands = append(demands, demand{limitKey{LimitDashboard, r.Dashboard + " " + r.Principal}, m.options.MaxPerDashboard})
	}
	if r.Background || r.Visitor {
		demands = append(demands, m.backgroundDemands(r.Connection)...)
	}
	if r.Visitor {
		demands = append(demands,
			demand{limitKey{LimitVisitors, r.Connection.ID}, visitorShare(r.Connection.MaxConnections)},
			demand{limitKey{LimitVisitors, ""}, visitorShare(m.options.MaxTotal)})
	}
	place, err := m.limits.acquire(ctx, m.patience(), claim{r.Principal, demands, r.Background || r.Visitor, e.turn()}, r.Waiting)
	if err != nil {
		return waitError(ctx, err)
	}
	e.place, e.holds = place, true
	if r.Admitted != nil {
		return r.Admitted()
	}
	return nil
}

// backgroundDemands keep background work to half of the slots.
func (m *Manager) backgroundDemands(c Connection) []demand {
	return []demand{
		{limitKey{LimitBackground, c.ID}, max(1, c.MaxConnections/2)},
		{limitKey{LimitBackground, ""}, max(1, m.options.MaxTotal/2)},
	}
}

// visitorShare is what all visitors with public links may use of some slots.
func visitorShare(slots int) int { return max(1, slots/4) }

// turn is zero until it had a slot. It can be called without an execution.
func (e *Execution) turn() turn {
	if e == nil || e.place == nil {
		return turn{}
	}
	return turn{arrival: e.place.turn.arrival}
}

// run is the state of an execution that has a slot.
type run struct {
	manager  *Manager
	request  Request
	consumer Consumer
	cancel   context.CancelCauseFunc

	conn    *conn
	reader  *pgconn.ResultReader
	release func()      // of the deadline
	settle  func() bool // see abandonLater
	summary Summary
	// before is how many characters of Plotgres are before the SQL of the request, or -1 if it runs as it is.
	before int
}

func (r *run) execute(ctx context.Context) error {
	left := r.request.Connection.StatementTimeout
	// Connecting and preparing have their own deadlines and take nothing from the
	// time of the statement.
	columns, description, err := r.prepare(ctx)
	if err != nil {
		err = classifySetup(ctx, err)
		if sql := new(SQLError); errors.As(err, &sql) {
			sql.BeforeStart = true
		}
		return err
	}
	for {
		attempt, release := context.WithTimeoutCause(ctx, left+deadlineGrace, errDeadline)
		r.release, r.settle = release, abandonLater(attempt, r.conn.pg)
		started := time.Now()
		to := &holder{to: r.consumer, enough: r.request.Enough, passes: r.before < 0}
		err := r.stream(attempt, to, columns, description)
		if err == nil {
			err = deliver(to.pass(attempt))
		}
		if err == nil {
			return nil
		}
		late := time.Since(started) >= left
		left -= time.Since(started)
		if !to.passes {
			// PostgreSQL takes no timeout of zero for one.
			if left >= time.Millisecond && r.canGoWithoutConverting(attempt, err) {
				r.settle()
				r.release()
				r.settle, r.release = nil, nil
				r.summary = Summary{} // Nobody got the rows.
				if description, err = r.withoutConverting(ctx, left); err != nil {
					err = classifySetup(ctx, err)
					if sql := new(SQLError); errors.As(err, &sql) && sql.SQLState == queryCanceled {
						sql.timedOut = true // What is left was not even enough to prepare it.
					}
					return err
				}
				continue
			}
			// Another error, such as a time limit. People get the rows from before it, as without places.
			if len(to.rows) > 0 && attempt.Err() == nil {
				if failed := deliver(to.pass(attempt)); failed != nil {
					err = failed
				}
			} else {
				r.summary = Summary{}
			}
		}
		return r.explain(attempt, err, late)
	}
}

// explain makes the error of an attempt one of those that Execute returns. late is whether the time of the statement
// was over.
func (r *run) explain(ctx context.Context, err error, late bool) error {
	// The consumer usually fails because the client left, which also ends ctx.
	if failed := new(ConsumerError); errors.As(err, &failed) && ctx.Err() == nil {
		return failed
	}
	if errors.Is(err, ErrCopy) || errors.As(err, new(*SQLError)) {
		return err
	}
	err = r.locate(classify(ctx, err))
	if r.request.Connection.signs() {
		if refused := refusedSignature(err); refused != nil {
			r.conn.refused = true
			return refused
		}
	}
	if sql := new(SQLError); errors.As(err, &sql) && sql.SQLState == queryCanceled {
		// Others can cancel a query too. The message that tells is translated.
		sql.timedOut = sql.Foreign == ForeignTimedOut || late
	}
	return err
}

// classifySetup separates failures of the settings from those of the statement.
func classifySetup(ctx context.Context, err error) error {
	switch refused := new(RefusedError); {
	case errors.As(err, &refused):
		return refused
	case errors.Is(err, ErrClosed):
		return ErrClosed
	}
	if invalid := pgdial.InvalidError(""); errors.As(err, &invalid) {
		return invalid
	}
	setup := new(setupError)
	server := new(pgconn.PgError)
	if ctx.Err() == nil && errors.As(err, &setup) && errors.As(err, &server) && !pgdial.Fatal(server) {
		if server.Code == queryCanceled { // By a timeout of the server.
			return pgdial.NewError(pgdial.TimedOut, err)
		}
		return pgdial.NewError(pgdial.Rejected, err)
	}
	return classify(ctx, err)
}

// prepare gets a session on which the statement is ready to run. Sessions can
// die while idle, for example when the server restarts, so a reused one gets a
// second chance.
func (r *run) prepare(ctx context.Context) ([]Column, *pgconn.StatementDescription, error) {
	for fresh := false; ; fresh = true {
		c, err := r.manager.pools.get(ctx, r.request.Connection, fresh)
		if err != nil {
			return nil, nil, err
		}
		r.conn = c
		description, now, err := c.begin(ctx, r.request)
		if err == nil {
			if r.request.Began != nil {
				r.request.Began(now)
			}
			columns, err := r.manager.pools.columns(ctx, c, description, r.request.SQL)
			if err != nil || !r.request.ConvertPlaces {
				return columns, description, err
			}
			description, err = r.convertPlaces(ctx, columns, description)
			return columns, description, err
		}
		if !c.reused || !c.pg.IsClosed() || ctx.Err() != nil {
			return nil, nil, err
		}
		r.conn = nil
		r.manager.background.Go(r.manager.options.Guard.Wrap(func() { r.manager.pools.put(c, false) }))
	}
}

func (r *run) stream(ctx context.Context, to Consumer, columns []Column, description *pgconn.StatementDescription) error {
	parameters := make([][]byte, len(r.request.Parameters))
	for i, parameter := range r.request.Parameters {
		if parameter != nil {
			parameters[i] = []byte(*parameter)
		}
	}
	r.reader = r.conn.pg.ExecStatement(ctx, description, parameters, nil, nil)

	limits := r.request.Connection
	hasRow := r.reader.NextRow()
	if !hasRow {
		if err := r.end(); err != nil {
			return err
		}
	}
	if err := deliver(to.Columns(ctx, columns)); err != nil || !hasRow {
		return err
	}
	for ; hasRow; hasRow = r.reader.NextRow() {
		values := r.reader.Values()
		if len(values) != len(columns) {
			return errUnwanted
		}
		size := rowSize(values)
		switch {
		case r.summary.Rows == limits.RowLimit:
			r.summary.Truncation = TruncatedRows
			return nil
		case size > min(limits.ByteLimit, maxRowSize):
			r.summary.Truncation = TruncatedLargeRow
			return nil
		case r.summary.Bytes+size > limits.ByteLimit:
			r.summary.Truncation = TruncatedBytes
			return nil
		}
		if err := deliver(to.Row(ctx, values)); err != nil {
			return err
		}
		r.summary.Rows++
		r.summary.Bytes += size
	}
	return r.end()
}

// end reads the outcome after the last row.
func (r *run) end() error {
	tag, err := r.reader.Close()
	if r.conn.input.copying {
		return ErrCopy
	}
	if tooLarge := new(pgproto3.ExceededMaxBodyLenErr); errors.As(err, &tooLarge) {
		// pgconn gave up the session instead of reading the message into memory.
		switch r.conn.input.kind() {
		case 'D':
			r.summary.Truncation = TruncatedLargeRow
			return nil
		default: // An error or a notice.
			return &SQLError{SQLState: r.conn.input.sqlState(), Message: "PostgreSQL sent a message that is too long to show"}
		}
	}
	if err == nil && strings.HasPrefix(tag.String(), "COPY") {
		return ErrCopy
	}
	return err
}

func deliver(err error) error {
	if err != nil {
		return &ConsumerError{err}
	}
	return nil
}

// rowSize is the size of a row in the protocol. It counts NULL and empty values
// and the row itself too, so that a long or wide result of nothing has a size.
func rowSize(values [][]byte) int64 {
	size := int64(messageHeader + 2 + 4*len(values))
	for _, value := range values {
		size += int64(len(value))
	}
	return size
}

// finish stops the query if it still runs, and returns the session.
func (r *run) finish() {
	usable := false
	defer func() {
		r.manager.pools.put(r.conn, usable)
		if r.release != nil {
			r.release()
		}
	}()
	if r.reader != nil {
		// Cancelling comes first, because closing reads the rest of the result.
		r.cancel(ErrCanceled)
		_, _ = r.reader.Close()
	}
	usable = r.conn.reset()
	if r.settle != nil {
		usable = r.settle() && usable
	}
	if r.conn.pg.IsClosed() {
		// The server did not answer as it should, so perhaps it still runs the statement.
		r.manager.end(r.request.Connection, r.conn.backend)
	}
}

// abandonLater closes the socket of an execution that does not end after ctx is
// done, because its consumer or the server is stuck. settle prevents that, and
// reports whether it came in time. Until then, the session cannot be reused.
func abandonLater(ctx context.Context, pg *pgconn.PgConn) (settle func() bool) {
	done := make(chan struct{})
	untouched := make(chan bool, 1)
	go func() {
		select {
		case <-done:
			untouched <- true
			return
		case <-ctx.Done():
		}
		timer := time.NewTimer(abandonAfter)
		defer timer.Stop()
		select {
		case <-done:
			untouched <- true
		case <-timer.C:
			_ = pg.Conn().Close()
			untouched <- false
		}
	}()
	return func() bool {
		close(done)
		return <-untouched
	}
}
