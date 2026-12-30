package runs

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/guard"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/retention"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	renewInterval = 30 * time.Second
	// lease is how long an execution counts as running without a sign of the
	// instance that runs it.
	lease = 2 * time.Minute

	// cancelInterval is how long it can take until a query ends whose user lost the
	// access, or that another instance was asked to cancel.
	cancelInterval = time.Second

	recordTimeout = 10 * time.Second
	pageSize      = 50
	// maxPageSQL is how many bytes of SQL a page can have before it ends early.
	maxPageSQL = 1_000_000

	// The list of what runs now has every entry, however many there are, so it cuts long
	// SQL instead: to the first length, in characters, and once the entries have more than
	// maxRunningSQL bytes together, to the second one.
	runningSQLLength      = 10_000
	shortRunningSQLLength = 200
	maxRunningSQL         = 1_000_000
)

type status string

// The values are the ones stored in the metadata database. An execution starts with
// 'running', the default, and only renew sets 'interrupted'.
const (
	statusRunning     status = "running"
	statusInterrupted status = "interrupted"

	statusSucceeded status = "succeeded"
	statusFailed    status = "failed"
	statusCanceled  status = "canceled"
	statusTimedOut  status = "timed_out"
)

var statuses = []status{statusRunning, statusSucceeded, statusFailed, statusCanceled, statusTimedOut, statusInterrupted}

// outcome is how an execution ended.
type outcome struct {
	status   status
	sqlState *string
	rows     int64
	duration time.Duration
}

func outcomeOf(summary query.Summary, err error) outcome {
	o := outcome{status: statusFailed, rows: summary.Rows, duration: summary.Duration}
	var sql *query.SQLError
	if errors.As(err, &sql) && len(sql.SQLState) == 5 {
		o.sqlState = &sql.SQLState
	}
	switch {
	case err == nil:
		o.status = statusSucceeded
	case errors.Is(err, query.ErrTimedOut):
		o.status = statusTimedOut
	case errors.Is(err, query.ErrCanceled), errors.Is(err, query.ErrClosed), errors.As(err, new(*query.ConsumerError)),
		sql != nil && sql.SQLState == "57014": // query_canceled, by someone at the database
		o.status = statusCanceled
	}
	return o
}

// history records executions. While one runs, its instance keeps renewing it. If
// an instance dies, the others, or the next start, see that nobody does.
type history struct {
	db     *pgxpool.Pool
	logger *slog.Logger

	mu       sync.Mutex
	running  map[string]bool
	readers  map[*reader]bool
	closed   bool
	inFlight sync.WaitGroup

	// For the executions of visitors, see trim.
	visitors  *retention.Job
	trimEvery int64
	visits    atomic.Int64
	trimming  atomic.Bool
}

// reader is a request that waits for a result, from before its query has a place until it
// has the last row. Each one needs its own access, also if several share one query.
type reader struct {
	use access.Use
	end context.CancelCauseFunc
}

func newHistory(db *pgxpool.Pool, logger *slog.Logger, rows int) *history {
	rule := visitorRetention(rows)
	return &history{db: db, logger: logger, running: map[string]bool{}, readers: map[*reader]bool{},
		visitors: retention.New(db, logger, rule), trimEvery: int64(min(max(rule.Rows/10, 1), mostUntrimmed))}
}

// mostUntrimmed is how many executions of visitors an instance adds at most before it deletes the
// oldest ones. It does so earlier if fewer are kept.
const mostUntrimmed = 1000

// trim deletes the executions of visitors that are too many, each time that there are some more.
// The regular clean-up comes only once an hour, and a visitor can cause many until then.
func (h *history) trim(ctx context.Context) {
	if h.visits.Add(1)%h.trimEvery != 0 || !h.trimming.CompareAndSwap(false, true) {
		return
	}
	h.inFlight.Go(guard.Of(ctx).Wrap(func() { // The execution of the caller is still in flight.
		defer h.trimming.Store(false)
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
		defer cancel()
		h.visitors.Once(ctx)
	}))
}

// watchReader calls end if the access ends, until stop is called.
func (h *history) watchReader(use access.Use, end context.CancelCauseFunc) (stop func()) {
	r := &reader{use, end}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.readers[r] = true
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.readers, r)
	}
}

// newID returns a random UUID.
func newID() string {
	id := pgtype.UUID{Valid: true}
	_, _ = rand.Read(id.Bytes[:]) // It never fails.
	id.Bytes[6], id.Bytes[8] = id.Bytes[6]&0x0f|0x40, id.Bytes[8]&0x3f|0x80
	return id.String()
}

// start records an execution that has its place, before it runs. The access of the user was
// checked when it began to wait, and is watched since. Each execution must be finished.
func (h *history) start(ctx context.Context, id string, user server.User, j job) error {
	if ctx.Err() != nil {
		return recordError(ctx.Err())
	}
	// A cancellation does not interrupt it: the entry could be there all the same, and nobody would finish it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return query.ErrClosed
	}
	h.inFlight.Add(1)
	h.running[id] = true
	h.mu.Unlock()
	err := store.InTx(ctx, h.db, func(tx pgx.Tx) error {
		batch := &pgx.Batch{}
		if !j.export { // Who took data out of Plotgres is recorded for good, see recordExport.
			store.Unhurried(batch)
		}
		queueExecution(batch, id, user, j)
		if !j.export {
			return store.SendLast(ctx, tx, batch)
		}
		if err := tx.SendBatch(ctx, batch).Close(); err != nil {
			return err
		}
		return recordExport(ctx, tx, j)
	})
	if err == nil {
		if user.Link != nil {
			h.trim(ctx)
		}
		return nil
	}
	h.mu.Lock()
	delete(h.running, id)
	h.mu.Unlock()
	h.inFlight.Done()
	return recordError(err)
}

func recordError(err error) error {
	if deleted := new(pgconn.PgError); errors.As(err, &deleted) && deleted.Code == "23503" { // foreign_key_violation
		return access.ErrNotFound
	}
	return fmt.Errorf("record execution: %w", err)
}

// queueExecution adds an execution that runs.
func queueExecution(batch *pgx.Batch, id string, user server.User, j job) {
	var link *string
	sql, version := &j.sql, (*int)(nil)
	if user.Link != nil {
		link = &user.Link.ID
	}
	if user.Link != nil || j.refreshed {
		// The question has the SQL. Visitors and dashboards can run it very often, and it can be long.
		sql = nil
		if j.version > 0 { // Without a question, it is a list of values.
			version = &j.version
		}
	}
	var tokenID, tokenName *string
	if user.Token != nil {
		tokenID, tokenName = &user.Token.ID, &user.Token.Name
	}
	ranBy, lookedAs := user.PersonID(), (*string)(nil)
	if user.Look != nil { // It is not a query of the person.
		ranBy, lookedAs = &user.Look.ByID, &user.Look.UserID
	}
	batch.Queue(`
		INSERT INTO plotgres.executions (id, user_id, connection_id, question_id, question_version, kind, sql, scheduled, share_link_id, token_id, token_name, for_list, refreshed, embedded, looked_as_id)
		VALUES ($1, $2, $3, coalesce($4, (SELECT id FROM plotgres.questions WHERE id = $12)), $5, $6, $7, $8, $9, $10, $11, $13, $14, $15, $16)`,
		id, ranBy, j.connectionID, j.questionID, version, j.kind, sql, j.scheduled, link, tokenID, tokenName, j.recordedAs, j.forList, j.refreshed, user.Link != nil && user.Link.Signed != nil, lookedAs)
}

const finishSQL = `UPDATE plotgres.executions SET status = $2, sqlstate = $3, row_count = $4, duration_ms = $5 WHERE id = $1`

// joined records, for somebody who gets the answer of a query that another person ran, the same as if they had run it: the history
// says who saw what. It comes before the rows, as start does. It lasted as long as they waited.
func (h *history) joined(ctx context.Context, id string, user server.User, j job, o outcome) error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return query.ErrClosed
	}
	h.inFlight.Add(1)
	h.mu.Unlock()
	defer h.inFlight.Done()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	err := store.InTx(ctx, h.db, func(tx pgx.Tx) error {
		batch := &pgx.Batch{}
		store.Unhurried(batch)
		queueExecution(batch, id, user, j)
		batch.Queue(finishSQL, id, o.status, o.sqlState, o.rows, milliseconds(o.duration))
		batch.Queue("UPDATE plotgres.executions SET started_at = now() - $2::interval WHERE id = $1", id, o.duration)
		return store.SendLast(ctx, tx, batch)
	})
	if err != nil {
		return recordError(err)
	}
	return nil
}

// recordExport stores the event before any data leaves, so it is also there for an
// export that fails later.
func recordExport(ctx context.Context, tx pgx.Tx, j job) error {
	connection := audit.Named{ID: j.connectionID}
	if err := tx.QueryRow(ctx, "SELECT name FROM plotgres.connections WHERE id = $1", j.connectionID).Scan(&connection.Name); err != nil {
		return err
	}
	event := audit.Event{Action: audit.ResultExported, Actor: audit.CurrentUser(ctx)}
	if j.questionID != nil {
		event.Target, event.Connection = audit.Question(*j.questionID, j.name), &connection
	} else {
		event.Target = audit.Connection(connection.ID, connection.Name)
	}
	return audit.Record(ctx, tx, event)
}

// finish records the outcome. Only the first call for an execution counts.
func (h *history) finish(ctx context.Context, id string, o outcome) {
	h.mu.Lock()
	first := h.running[id]
	h.mu.Unlock()
	if !first {
		return
	}
	// The request may be over, but its outcome is still worth recording.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	err := store.InTx(ctx, h.db, func(tx pgx.Tx) error {
		batch := &pgx.Batch{}
		store.Unhurried(batch) // If it is lost, renew ends the execution as interrupted.
		batch.Queue(finishSQL, id, o.status, o.sqlState, o.rows, milliseconds(o.duration))
		return store.SendLast(ctx, tx, batch)
	})
	if err != nil {
		h.logger.LogAttrs(ctx, slog.LevelError, "the outcome of an execution could not be recorded",
			slog.String("execution_id", id), slog.Any("error", err))
	}
	h.mu.Lock()
	delete(h.running, id)
	h.mu.Unlock()
	h.inFlight.Done()
}

func milliseconds(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

// inBackground runs something small after a request, for which wait waits too. It does not run once the server stops.
func (h *history) inBackground(ctx context.Context, f func(context.Context)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.inFlight.Go(guard.Of(ctx).Wrap(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
		defer cancel()
		f(ctx)
	}))
}

func (h *history) refuseNew() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
}

func (h *history) wait() { h.inFlight.Wait() }

func (h *history) watch(ctx context.Context) {
	ticker := time.NewTicker(renewInterval)
	defer ticker.Stop()
	for {
		if err := h.renew(ctx); err != nil && ctx.Err() == nil {
			h.logger.LogAttrs(ctx, slog.LevelError, "executions could not be renewed", slog.Any("error", err))
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}

// renew keeps this instance's executions alive, and ends those of instances that
// are gone. finish still corrects one that was ended by mistake.
func (h *history) renew(ctx context.Context) error {
	running := h.runningIDs()
	return store.InTx(ctx, h.db, func(tx pgx.Tx) error {
		if len(running) > 0 {
			if _, err := tx.Exec(ctx, "UPDATE plotgres.executions SET last_seen_at = now() WHERE id = ANY ($1)", running); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx, `
			UPDATE plotgres.executions SET status = 'interrupted'
			WHERE status = 'running' AND last_seen_at < now() - $1::interval`, lease)
		if err == nil && tag.RowsAffected() > 0 {
			h.logger.LogAttrs(ctx, slog.LevelWarn, "executions of a stopped instance were ended", slog.Int64("count", tag.RowsAffected()))
		}
		return err
	})
}

// requestCancel asks the instance that runs an execution to cancel it. owner limits it
// to the executions of one user, unless it is nil. It reports whether one is running.
func (h *history) requestCancel(ctx context.Context, id string, owner *string) (found bool, err error) {
	err = store.InTx(ctx, h.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE plotgres.executions SET cancel_requested_at = coalesce(cancel_requested_at, now())
			WHERE id = $1 AND status = 'running' AND last_seen_at > now() - $2::interval AND ($3::uuid IS NULL OR user_id = $3)`,
			id, lease, owner)
		found = tag.RowsAffected() > 0
		return err
	})
	if err != nil {
		return false, fmt.Errorf("request a cancellation: %w", err)
	}
	return found, nil
}

// watchCancellations calls cancel for executions of this instance that must end, and ends
// the readers whose access ended. It asks the database only while there are some.
func (h *history) watchCancellations(ctx context.Context, cancel func(id string) bool) {
	ticker := time.NewTicker(cancelInterval)
	defer ticker.Stop()
	failing := false
	for {
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
		requested, err := h.cancellations(ctx)
		for _, id := range requested {
			cancel(id)
		}
		err = errors.Join(err, h.endReaders(ctx))
		if err != nil && ctx.Err() == nil && !failing { // Once, not every second.
			h.logger.LogAttrs(ctx, slog.LevelError, "it could not be checked which queries must end", slog.Any("error", err))
		}
		failing = err != nil
	}
}

// cancellations returns the executions that someone asked another instance to cancel. Until
// cancel succeeds they are returned again.
func (h *history) cancellations(ctx context.Context) ([]string, error) {
	running := h.runningIDs()
	if len(running) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, recordTimeout)
	defer cancel()
	rows, _ := h.db.Query(ctx, "SELECT id::text FROM plotgres.executions WHERE id = ANY ($1) AND cancel_requested_at IS NOT NULL", running)
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// endReaders ends those that could not ask for their result any more. Everything that takes
// access away changes the database, so nothing has to tell the instances.
func (h *history) endReaders(ctx context.Context) error {
	uses, readers := map[string]access.Use{}, map[string]*reader{}
	h.mu.Lock()
	for r := range h.readers {
		key := strconv.Itoa(len(uses))
		uses[key], readers[key] = r.use, r
	}
	h.mu.Unlock()
	if len(uses) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, recordTimeout)
	defer cancel()
	ended, err := access.Ended(ctx, h.db, uses)
	for _, key := range ended {
		readers[key].end(query.ErrCanceled)
	}
	return err
}

func (h *history) runningIDs() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Collect(maps.Keys(h.running))
}

// storedSQLPerRow is how many bytes the SQL of an execution can have on average. Ordinary
// queries reach the limit of rows first.
const storedSQLPerRow = 2000

// listsInHistory is the part of the history that the lists of values can fill, for the same reason.
const listsInHistory = 5

// refreshesInHistory is the part of the history that dashboards which refresh by themselves can fill. 20 cards that
// refresh every ten seconds are 172,800 queries a day.
const refreshesInHistory = 5

// visitorsInHistory is the part of the history that visitors with public links can fill, as one
// in so many. So nobody can push the queries of people out of it by opening a link again and again.
const visitorsInHistory = 5

// Retention returns how long the history is kept: this many days, at most this many
// executions, and SQL in proportion to them. The last one has a rule of its own, because
// it reads much more and can fail without the others.
func Retention(days, rows int) []retention.Rule {
	rule := retention.Rule{Name: "executions", Table: "plotgres.executions", Time: "started_at", Except: "status = 'running'"}
	bytes := rule
	rule.Days, rule.Rows = days, rows
	bytes.Name, bytes.Bytes, bytes.Size = "long executions", int64(rows)*storedSQLPerRow, "pg_column_size(sql)"
	lists := rule
	lists.Name, lists.Where, lists.Days, lists.Rows = "executions of lists", "for_list", 0, max(1, rows/listsInHistory)
	refreshes := rule
	refreshes.Name, refreshes.Where, refreshes.Days, refreshes.Rows = "executions of refreshes", "refreshed", 0, max(1, rows/refreshesInHistory)
	return []retention.Rule{visitorRetention(rows), lists, refreshes, rule, bytes}
}

// visitorRetention is about the executions of visitors, which have no SQL.
func visitorRetention(rows int) retention.Rule {
	return retention.Rule{Name: "executions of public links", Table: "plotgres.executions", Time: "started_at", Except: "status = 'running'",
		Where: "share_link_id IS NOT NULL", Rows: max(1, rows/visitorsInHistory)}
}

// entry is an execution in the history. The fields that can be nil are hidden
// from a user whose current level on the connection does not allow them.
type entry struct {
	ID string `json:"id"`
	// User is nil if a service token ran it. Token is there if any token did.
	User  *questions.Named `json:"user"`
	Token *questions.Named `json:"token"`
	// LookedAs is there if User is an administrator who saw Plotgres as this person.
	LookedAs   *questions.Named `json:"looked_as"`
	Status     string           `json:"status"`
	SQLState   *string          `json:"sqlstate"`
	StartedAt  time.Time        `json:"started_at"`
	DurationMS *float64         `json:"duration_ms"`
	RowCount   *int64           `json:"row_count"`
	Kind       *questions.Kind  `json:"kind"`
	Connection *questions.Named `json:"connection"`
	Question   *questions.Named `json:"question"`
	// SQL is also nil if a visitor or a refresh ran it. QuestionVersion is there then.
	SQL             *string `json:"sql"`
	QuestionVersion *int    `json:"question_version"`
	// SQLCut is whether SQL is only the beginning.
	SQLCut bool `json:"sql_cut"`
	// Scheduled is whether a schedule of the user ran it.
	Scheduled bool `json:"scheduled"`
	// Public is whether a visitor ran it through a public link of the user.
	Public bool `json:"public"`
	// Embedded is whether that visitor came from another site, see package sharing. Public is true then too.
	Embedded bool `json:"embedded,omitempty"`
	// ForList is whether it read the values that people can choose from, for the list of a parameter or a filter.
	ForList bool `json:"for_list"`
	// Refreshed is whether a dashboard ran it because it refreshes by itself.
	Refreshed bool `json:"refreshed"`
}

// listAll can be filtered by user_id, connection_id and status, and sorted by
// duration with order=slowest. With status=running, order=oldest answers with all of them.
//
// The connection and the status are part of the statement, not parameters. PostgreSQL
// reuses the plan of a prepared statement for every value. That one cannot use the index
// of the running ones, and reads the whole history to find what is rare.
func (s *Service) listAll(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	order, condition, args := newestFirst, "true", []any{}
	fail := func(err error) { server.WriteFailure(w, r, s.logger, err) }
	if value := query.Get("user_id"); value != "" {
		id, err := access.ParseID(value)
		if err != nil {
			fail(err)
			return
		}
		args = append(args, id)
		condition += " AND e.user_id = $1"
	}
	if value := query.Get("connection_id"); value != "" {
		id, err := access.ParseID(value)
		if err != nil {
			fail(err)
			return
		}
		condition += " AND e.connection_id = '" + id + "'" // Only hexadecimal digits and hyphens.
	}
	only := status(query.Get("status"))
	if only != "" {
		if !slices.Contains(statuses, only) {
			fail(server.Invalid("invalid_status", "There is no such status."))
			return
		}
		condition += " AND e.status = '" + string(only) + "'" // One of the constants.
	}
	switch query.Get("order") {
	case "", "newest":
	case "slowest":
		// How long a running or an interrupted one takes is not known.
		order = slowestFirst
		condition += " AND e.duration_ms IS NOT NULL"
	case "oldest":
		if only != statusRunning {
			fail(server.Invalid("invalid_order", "Only running queries can be listed with the oldest first."))
			return
		}
		s.listRunning(w, r, condition, args...)
		return
	default:
		fail(server.Invalid("invalid_order", "The order must be newest, slowest or oldest."))
		return
	}
	s.list(w, r, order, nil, condition, args...)
}

// ordering is what a list is sorted by, descending. The identifier makes it exact.
type ordering struct {
	column string
	// format and parse turn the value of the last entry into a part of the cursor and back.
	format func(entry) string
	parse  func(string) (any, error)
}

var (
	newestFirst = ordering{
		column: "e.started_at",
		format: func(e entry) string { return e.StartedAt.UTC().Format(time.RFC3339Nano) },
		parse:  func(value string) (any, error) { return time.Parse(time.RFC3339Nano, value) },
	}
	slowestFirst = ordering{
		column: "e.duration_ms",
		// Only of a list where every entry has a duration.
		format: func(e entry) string { return strconv.FormatFloat(*e.DurationMS, 'f', -1, 64) },
		parse:  func(value string) (any, error) { return strconv.ParseFloat(value, 64) },
	}
)

// list answers with one page. The parameter before is the next_before of the previous
// page. A page has fewer entries if their SQL is long, or if a search looked at searchDepth of them.
func (s *Service) list(w http.ResponseWriter, r *http.Request, order ordering, search search, condition string, args ...any) {
	var next *string // nil on the last page
	entries, err := func() ([]entry, error) {
		ctx, user := r.Context(), server.CurrentUser(r.Context())
		if value, last, found := server.ParseCursor(r); found {
			at, valueErr := order.parse(value)
			id, idErr := access.ParseID(last)
			if valueErr != nil || idErr != nil {
				return nil, server.ErrInvalidCursor
			}
			args = append(args, at, id)
			condition += fmt.Sprintf(" AND (%s, e.id) < ($%d, $%d)", order.column, len(args)-1, len(args))
		}
		if search != nil {
			last, err := s.lastOfSearch(ctx, condition, args)
			if err != nil {
				return nil, err
			}
			if last != nil {
				cursor := server.Cursor(newestFirst.format(*last), last.ID)
				next = &cursor
				args = append(args, last.StartedAt, last.ID)
				condition += fmt.Sprintf(" AND (e.started_at, e.id) >= ($%d, $%d)", len(args)-1, len(args))
			}
			found := ""
			found, args = search(args)
			condition += " AND " + found
		}
		entries, size := []entry{}, 0
		err := s.each(ctx, user, "e.sql", condition, order.column+" DESC, e.id DESC LIMIT "+fmt.Sprint(pageSize+1), args, func(e entry) bool {
			if e.SQL != nil {
				size += len(*e.SQL)
			}
			if len(entries) == pageSize || size > maxPageSQL && len(entries) > 0 {
				last := entries[len(entries)-1]
				cursor := server.Cursor(order.format(last), last.ID)
				next = &cursor
				return false
			}
			entries = append(entries, e)
			return true
		})
		return entries, err
	}()
	s.writeEntries(w, r, entries, next, err)
}

// listRunning answers with every running execution at once, the oldest first: those are
// the ones that someone looks for to cancel them. condition selects the running ones.
func (s *Service) listRunning(w http.ResponseWriter, r *http.Request, condition string, args ...any) {
	entries, size := []entry{}, 0
	// One character more shows whether there is more.
	sql := fmt.Sprintf("left(e.sql, %d)", runningSQLLength+1)
	err := s.each(r.Context(), server.CurrentUser(r.Context()), sql, condition, "e.started_at, e.id", args, func(e entry) bool {
		if e.SQL != nil {
			length := runningSQLLength
			if size > maxRunningSQL {
				length = shortRunningSQLLength
			}
			*e.SQL, e.SQLCut = cut(*e.SQL, length)
			size += len(*e.SQL)
		}
		entries = append(entries, e)
		return true
	})
	s.writeEntries(w, r, entries, nil, err)
}

// cut returns at most the first length characters, and whether there are more.
func cut(text string, length int) (string, bool) {
	characters := 0
	for i := range text {
		if characters == length {
			return strings.Clone(text[:i]), true // Without keeping the rest in memory.
		}
		characters++
	}
	return text, false
}

func (s *Service) writeEntries(w http.ResponseWriter, r *http.Request, entries []entry, next *string, err error) {
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Executions []entry `json:"executions"`
		NextBefore *string `json:"next_before"`
	}{entries, next})
}

// each calls yield with the executions as user may see them, one after the other, until
// it returns false. sql is the expression for their SQL, and order ends the statement.
func (s *Service) each(ctx context.Context, user server.User, sql, condition, order string, args []any, yield func(entry) bool) error {
	levels, err := access.All(ctx, s.db, user)
	if err != nil {
		return err
	}
	rows, err := s.db.Query(ctx, `
		SELECT e.id, u.id, u.name, e.status, e.sqlstate, e.started_at, e.duration_ms, e.row_count, e.kind, `+sql+`,
			c.id, c.name, q.id, q.name, q.archived_at IS NOT NULL, q.connection_id, `+library.FolderOf("q")+`, `+library.OwnerOf("q")+`::text, e.scheduled, e.share_link_id IS NOT NULL, e.embedded, e.for_list, e.refreshed, e.question_version, e.private_to::text, e.token_id::text, e.token_name, seen.id, seen.name
		FROM plotgres.executions e
		LEFT JOIN plotgres.users u ON u.id = e.user_id
		LEFT JOIN plotgres.users seen ON seen.id = e.looked_as_id
		LEFT JOIN plotgres.connections c ON c.id = e.connection_id
		LEFT JOIN plotgres.questions q ON q.id = e.question_id
		WHERE `+condition+`
		ORDER BY `+order, args...)
	if err != nil {
		return fmt.Errorf("list executions: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		e, err := scanEntry(rows, user, levels)
		if err != nil {
			return fmt.Errorf("read an execution: %w", err)
		}
		if !yield(e) {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("list executions: %w", err)
	}
	return nil
}

func scanEntry(row pgx.Row, user server.User, levels access.Levels) (entry, error) {
	var (
		e                                                                  entry
		kind                                                               questions.Kind
		sql                                                                *string
		version                                                            *int
		rowCount                                                           *int64
		connectionID, connectionName, questionID, questionName, questionOn *string
		questionFolder                                                     string
		questionOwner, privateTo                                           *string
		questionArchived                                                   bool
		userID, userName, tokenID, tokenName, seenID, seenName             *string
	)
	err := row.Scan(&e.ID, &userID, &userName, &e.Status, &e.SQLState, &e.StartedAt, &e.DurationMS, &rowCount, &kind, &sql,
		&connectionID, &connectionName, &questionID, &questionName, &questionArchived, &questionOn, &questionFolder, &questionOwner, &e.Scheduled, &e.Public, &e.Embedded, &e.ForList, &e.Refreshed, &version, &privateTo, &tokenID, &tokenName, &seenID, &seenName)
	if err != nil {
		return entry{}, err
	}
	e.User, e.Token = questions.NamedOrNil(userID, userName), questions.NamedOrNil(tokenID, tokenName)
	e.LookedAs = questions.NamedOrNil(seenID, seenName)
	level := access.None
	if connectionID != nil {
		level = levels.Of(*connectionID)
	} else if user.Role == server.RoleAdministrator {
		// The connection was deleted. Nobody else can have access to it now.
		level = access.SQL
	}
	if level.Allows(access.View) {
		e.Kind, e.RowCount = &kind, rowCount
		if connectionID != nil {
			e.Connection = &questions.Named{ID: *connectionID, Name: *connectionName}
		}
	}
	// The question can have moved to another connection since, or to a personal folder. If it is private to
	// someone else now, so is what it asks. mayFind has the same rules for the search.
	maySeeQuestion := questionID == nil || library.MaySee(user, questionFolder, *questionOwner)
	if privateTo != nil { // It was private when it was deleted.
		maySeeQuestion = library.MaySee(user, library.Personal, *privateTo)
	}
	if questionID != nil && maySeeQuestion && !questionArchived && level.Allows(access.View) && levels.Of(*questionOn).Allows(access.View) {
		e.Question, e.QuestionVersion = &questions.Named{ID: *questionID, Name: *questionName}, version
	}
	if level.Allows(kind.Editing()) && maySeeQuestion {
		e.SQL = sql
	}
	return e, nil
}
