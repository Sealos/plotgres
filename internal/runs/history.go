package runs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/connections"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	renewInterval = 30 * time.Second
	// lease is how long an execution counts as running without a sign of the
	// instance that runs it.
	lease = 2 * time.Minute

	recordTimeout = 10 * time.Second
	pageSize      = 50
	// maxPageSQL is how many bytes of SQL a page can have before it ends early.
	maxPageSQL = 1_000_000
)

type status string

// The values are the ones stored in the metadata database. The others are
// 'running', the default, and 'interrupted', which only watch sets.
const (
	statusSucceeded status = "succeeded"
	statusFailed    status = "failed"
	statusCanceled  status = "canceled"
	statusTimedOut  status = "timed_out"
)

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
	closed   bool
	inFlight sync.WaitGroup
}

func newHistory(db *pgxpool.Pool, logger *slog.Logger) *history {
	return &history{db: db, logger: logger, running: map[string]bool{}}
}

// start records an execution before it runs. Each one must be finished.
func (h *history) start(ctx context.Context, userID string, j job) (id string, err error) {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return "", connections.Failure(query.ErrClosed)
	}
	h.inFlight.Add(1)
	h.mu.Unlock()

	err = store.InTx(ctx, h.db, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO plotgres.executions (id, user_id, connection_id, question_id, kind, sql)
			VALUES (gen_random_uuid(), $1, $2, $3, $4, $5) RETURNING id`,
			userID, j.connectionID, j.questionID, j.kind, j.sql).Scan(&id)
	})
	if err != nil {
		h.inFlight.Done()
		if deleted := new(pgconn.PgError); errors.As(err, &deleted) && deleted.Code == "23503" { // foreign_key_violation
			return "", access.ErrNotFound
		}
		return "", fmt.Errorf("record execution: %w", err)
	}
	h.mu.Lock()
	h.running[id] = true
	h.mu.Unlock()
	return id, nil
}

// finish records the outcome. Only the first call for an execution counts.
func (h *history) finish(id string, o outcome) {
	h.mu.Lock()
	first := h.running[id]
	h.mu.Unlock()
	if !first {
		return
	}
	// The request may be over, but its outcome is still worth recording.
	ctx, cancel := context.WithTimeout(context.Background(), recordTimeout)
	defer cancel()
	err := store.InTx(ctx, h.db, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE plotgres.executions SET status = $2, sqlstate = $3, row_count = $4, duration_ms = $5 WHERE id = $1`,
			id, o.status, o.sqlState, o.rows, milliseconds(o.duration))
		return err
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
	h.mu.Lock()
	running := slices.Collect(maps.Keys(h.running))
	h.mu.Unlock()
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

// entry is an execution in the history. The fields that can be nil are hidden
// from a user whose current level on the connection does not allow them.
type entry struct {
	ID         string           `json:"id"`
	User       questions.Named  `json:"user"`
	Status     string           `json:"status"`
	SQLState   *string          `json:"sqlstate"`
	StartedAt  time.Time        `json:"started_at"`
	DurationMS *float64         `json:"duration_ms"`
	RowCount   *int64           `json:"row_count"`
	Kind       *questions.Kind  `json:"kind"`
	Connection *questions.Named `json:"connection"`
	Question   *questions.Named `json:"question"`
	SQL        *string          `json:"sql"`
}

func (s *Service) listOwn(w http.ResponseWriter, r *http.Request) {
	s.list(w, r, "e.user_id = $1", server.CurrentUser(r.Context()).ID)
}

func (s *Service) listAll(w http.ResponseWriter, r *http.Request) { s.list(w, r, "true") }

// list answers with one page, newest first. The parameter before is the last
// execution of the previous page. A page has fewer entries if their SQL is long.
func (s *Service) list(w http.ResponseWriter, r *http.Request, condition string, args ...any) {
	var next *string // nil on the last page
	entries, err := func() ([]entry, error) {
		ctx, user := r.Context(), server.CurrentUser(r.Context())
		if before := r.URL.Query().Get("before"); before != "" {
			id, err := access.ParseID(before)
			if err != nil {
				return nil, err
			}
			args = append(args, id)
			// Only one that this list has, so that nobody learns of the others.
			condition += fmt.Sprintf(" AND (e.started_at, e.id) < (SELECT e.started_at, e.id FROM plotgres.executions e WHERE e.id = $%d AND %s)",
				len(args), condition)
		}
		levels, err := access.All(ctx, s.db, user)
		if err != nil {
			return nil, err
		}
		rows, err := s.db.Query(ctx, `
			SELECT e.id, u.id, u.name, e.status, e.sqlstate, e.started_at, e.duration_ms, e.row_count, e.kind, e.sql,
				c.id, c.name, q.id, q.name, q.connection_id
			FROM plotgres.executions e
			JOIN plotgres.users u ON u.id = e.user_id
			LEFT JOIN plotgres.connections c ON c.id = e.connection_id
			LEFT JOIN plotgres.questions q ON q.id = e.question_id
			WHERE `+condition+`
			ORDER BY e.started_at DESC, e.id DESC LIMIT `+fmt.Sprint(pageSize+1), args...)
		if err != nil {
			return nil, fmt.Errorf("list executions: %w", err)
		}
		defer rows.Close()
		entries, size := []entry{}, 0
		for rows.Next() {
			e, err := scanEntry(rows, user, levels)
			if err != nil {
				return nil, fmt.Errorf("read an execution: %w", err)
			}
			if e.SQL != nil {
				size += len(*e.SQL)
			}
			if len(entries) == pageSize || size > maxPageSQL && len(entries) > 0 {
				next = &entries[len(entries)-1].ID
				return entries, nil
			}
			entries = append(entries, e)
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("list executions: %w", err)
		}
		return entries, nil
	}()
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Executions []entry `json:"executions"`
		NextBefore *string `json:"next_before"`
	}{entries, next})
}

func scanEntry(row pgx.Row, user server.User, levels access.Levels) (entry, error) {
	var (
		e                                                                  entry
		kind                                                               questions.Kind
		sql                                                                string
		rowCount                                                           *int64
		connectionID, connectionName, questionID, questionName, questionOn *string
	)
	err := row.Scan(&e.ID, &e.User.ID, &e.User.Name, &e.Status, &e.SQLState, &e.StartedAt, &e.DurationMS, &rowCount, &kind, &sql,
		&connectionID, &connectionName, &questionID, &questionName, &questionOn)
	if err != nil {
		return entry{}, err
	}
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
	// The question can have moved to another connection since.
	if questionID != nil && level.Allows(access.View) && levels.Of(*questionOn).Allows(access.View) {
		e.Question = &questions.Named{ID: *questionID, Name: *questionName}
	}
	if level.Allows(kind.Editing()) {
		e.SQL = &sql
	}
	return e, nil
}
