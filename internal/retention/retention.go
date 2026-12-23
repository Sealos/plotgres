// Package retention deletes old records of the metadata database in the background.
package retention

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/store"
)

const (
	interval = time.Hour
	// batchSize keeps each transaction short, and pause leaves most of the capacity of
	// the database to everyone else, also while a large backlog is deleted.
	batchSize   = 1000
	pause       = 100 * time.Millisecond
	stepTimeout = time.Minute
)

// Rule says which records of a table are kept. Its texts become part of statements,
// so they are constants of the program.
type Rule struct {
	// Name is for the log, and for the lock that instances share.
	Name  string
	Table string // with a primary key called id
	Time  string // the column that says how old a record is, with an index
	// Where limits the rule to some records. Empty means all.
	Where string
	// Except is what stays however old it is. It still counts within Rows.
	Except string
	// Days is how long records are kept, Rows how many of the newest, and Bytes how much
	// the newest can have together. The strictest one counts, and 0 is no limit.
	Days, Rows int
	Bytes      int64
	// Size is an expression for the bytes of a record. It is needed only for Bytes.
	Size string
}

// Job applies rules, once an hour.
type Job struct {
	db        *pgxpool.Pool
	logger    *slog.Logger
	rules     []Rule
	batchSize int
	pause     time.Duration
}

// New returns a Job. Every instance can run it.
func New(db *pgxpool.Pool, logger *slog.Logger, rules ...Rule) *Job {
	return &Job{db, logger, rules, batchSize, pause}
}

// Run works until ctx ends. It starts at once, so it also catches up with the time
// when no instance was running.
func (j *Job) Run(ctx context.Context) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		j.Once(ctx)
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}

// Once applies the rules now.
func (j *Job) Once(ctx context.Context) {
	for _, rule := range j.rules {
		deleted, err := j.apply(ctx, rule)
		if err != nil && ctx.Err() == nil {
			j.logger.LogAttrs(ctx, slog.LevelError, "old records could not be deleted",
				slog.String("records", rule.Name), slog.Int64("deleted", deleted), slog.Any("error", err))
		} else if deleted > 0 {
			j.logger.LogAttrs(ctx, slog.LevelInfo, "old records deleted",
				slog.String("records", rule.Name), slog.Int64("deleted", deleted))
		}
	}
}

// apply deletes everything that is too old now, the oldest first. It leaves the rest
// to another instance that applies the same rule.
func (j *Job) apply(ctx context.Context, rule Rule) (total int64, err error) {
	until, err := j.limit(ctx, rule)
	if err != nil || until == nil {
		return 0, err
	}
	// Each batch starts where the last one ended. Otherwise it would read again past
	// everything that was deleted but not yet vacuumed.
	var from *time.Time
	for {
		deleted, last, err := j.deleteBatch(ctx, rule, from, *until)
		total += deleted
		if err != nil || deleted < int64(j.batchSize) {
			return total, err
		}
		from = last
		select {
		case <-time.After(j.pause):
		case <-ctx.Done():
			return total, ctx.Err()
		}
	}
}

// limit returns the time of the newest record that is too old, or nil if there is no
// limit yet.
func (j *Job) limit(ctx context.Context, rule Rule) (until *time.Time, err error) {
	ctx, cancel := context.WithTimeout(ctx, stepTimeout)
	defer cancel()
	// The first subquery reads only the index. The second one has to look at every record,
	// but not at long texts, which PostgreSQL stores elsewhere. They find nothing if there
	// is less.
	err = j.db.QueryRow(ctx, fmt.Sprintf(`
		SELECT greatest(
			CASE WHEN $1 > 0 THEN now() - make_interval(days => $1) END,
			CASE WHEN $2 > 0 THEN (SELECT %[1]s FROM %[2]s WHERE %[3]s ORDER BY %[1]s DESC OFFSET $2 LIMIT 1) END,
			CASE WHEN $3::bigint > 0 THEN (SELECT max(time) FROM (
				SELECT %[1]s AS time, sum(%[4]s) OVER (ORDER BY %[1]s DESC) AS total FROM %[2]s WHERE %[3]s) sizes WHERE total > $3) END)`,
		rule.Time, rule.Table, or(rule.Where, "true"), or(rule.Size, "0")), rule.Days, rule.Rows, rule.Bytes).Scan(&until)
	if err != nil {
		return nil, fmt.Errorf("find the limit: %w", err)
	}
	return until, nil
}

func or(condition, fallback string) string {
	if condition == "" {
		return fallback
	}
	return condition
}

func (j *Job) deleteBatch(ctx context.Context, rule Rule, from *time.Time, until time.Time) (deleted int64, last *time.Time, err error) {
	ctx, cancel := context.WithTimeout(ctx, stepTimeout)
	defer cancel()
	err = store.InTx(ctx, j.db, func(tx pgx.Tx) error {
		deleted, last = 0, nil
		// The lock ends with the transaction, so it works through a connection pooler
		// and an instance that dies cannot keep it. Whoever has it goes on.
		var locked bool
		err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended('plotgres retention: ' || $1, 0))", rule.Name).Scan(&locked)
		if err != nil || !locked {
			return err
		}
		// Records that someone changes right now are left for the next time, so nobody
		// waits for anybody.
		return tx.QueryRow(ctx, fmt.Sprintf(`
			WITH old AS MATERIALIZED (
				SELECT id, %[1]s AS time FROM %[2]s
				WHERE %[1]s >= coalesce($1, '-infinity'::timestamptz) AND %[1]s <= $2 AND %[3]s AND NOT (%[4]s)
				ORDER BY %[1]s LIMIT $3 FOR UPDATE SKIP LOCKED),
			deleted AS (DELETE FROM %[2]s WHERE id IN (SELECT id FROM old))
			SELECT count(*), max(time) FROM old`,
			rule.Time, rule.Table, or(rule.Where, "true"), or(rule.Except, "false")), from, until, j.batchSize).Scan(&deleted, &last)
	})
	if err != nil {
		return 0, nil, fmt.Errorf("delete a batch: %w", err)
	}
	return deleted, last, nil
}
