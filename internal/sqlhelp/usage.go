package sqlhelp

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/retention"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// Retention keeps the counted requests as long as the history of queries.
func Retention(days int) retention.Rule {
	return retention.Rule{Name: "requests for help with SQL", Table: "plotgres.sql_help_uses", Time: "asked_at", Days: days}
}

// count records a request that is about to be sent, unless there were too many. Whether the connection still allows it is
// decided in the same transaction, so whoever takes that back knows that nothing is sent afterwards.
func (s *Service) count(ctx context.Context, connectionID, userID string, k kind, bytes int) (id string, err error) {
	err = store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		if err := isAllowed(ctx, tx, connectionID, "FOR SHARE"); err != nil {
			return err
		}
		// One after the other, also those of other instances, or many at once would all find room.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('plotgres requests for help with SQL', 0))"); err != nil {
			return fmt.Errorf("wait to count a request for help: %w", err)
		}
		var own, all int
		err := tx.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM plotgres.sql_help_uses WHERE user_id = $1 AND asked_at > now() - interval '1 hour'),
				(SELECT count(*) FROM plotgres.sql_help_uses WHERE asked_at > now() - interval '1 day')`, userID).Scan(&own, &all)
		if err != nil {
			return fmt.Errorf("count the requests for help: %w", err)
		}
		if own >= s.limits.PerUser {
			return tooMany(fmt.Sprintf("You have reached the limit of %d requests in an hour. Try again later.", s.limits.PerUser))
		}
		if all >= s.limits.Total {
			return tooMany(fmt.Sprintf("Everyone together has reached the limit of %d requests in a day. Try again later.", s.limits.Total))
		}
		err = tx.QueryRow(ctx, "INSERT INTO plotgres.sql_help_uses (user_id, kind, sent_bytes) VALUES ($1, $2, $3) RETURNING id::text", userID, k, bytes).Scan(&id)
		if err != nil {
			return fmt.Errorf("record a request for help: %w", err)
		}
		return nil
	})
	return id, err
}

func tooMany(message string) error {
	return &server.APIError{Status: 429, Code: "too_many_requests", Message: message}
}

func isAllowed(ctx context.Context, db querier, connectionID, lock string) error {
	var allowed bool
	rows := db.QueryRow(ctx, "SELECT allow_sql_help FROM plotgres.connections WHERE id = $1 "+lock, connectionID)
	if err := rows.Scan(&allowed); err == pgx.ErrNoRows { //nolint:errorlint // pgx returns it as it is.
		return access.ErrNotFound
	} else if err != nil {
		return fmt.Errorf("find whether a connection allows help with SQL: %w", err)
	}
	if !allowed {
		return errNotAllowed
	}
	return nil
}

// recordTimeout is for what is recorded also after the person has gone.
const recordTimeout = 10 * time.Second

// complete adds what the model counted.
func (s *Service) complete(ctx context.Context, id string, r reply) error {
	if r.input == nil && r.output == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, recordTimeout)
	defer cancel()
	_, err := s.db.Exec(ctx, "UPDATE plotgres.sql_help_uses SET input_tokens = $2, output_tokens = $3 WHERE id = $1", id, tokens(r.input), tokens(r.output))
	if err != nil {
		return fmt.Errorf("record the size of an answer: %w", err)
	}
	return nil
}

// tokens drops a number that makes no sense, because the other side decides it.
func tokens(n *int) *int {
	if n == nil || *n < 0 || *n > 1<<30 {
		return nil
	}
	return n
}

// usage is about the last 30 days, or as many as are kept.
type usage struct {
	Days         int   `json:"days"`
	Requests     int   `json:"requests"`
	People       int   `json:"people"`
	InputTokens  int64 `json:"input_tokens"`
	OutputTokens int64 `json:"output_tokens"`
}

func (s *Service) recentUsage(ctx context.Context) (u usage, err error) {
	u.Days = min(30, s.keptDays)
	err = s.db.QueryRow(ctx, `
		SELECT count(*), count(DISTINCT user_id), coalesce(sum(input_tokens), 0), coalesce(sum(output_tokens), 0)
		FROM plotgres.sql_help_uses WHERE asked_at > now() - make_interval(days => $1)`, u.Days).Scan(&u.Requests, &u.People, &u.InputTokens, &u.OutputTokens)
	if err != nil {
		return u, fmt.Errorf("sum up the requests for help: %w", err)
	}
	return u, nil
}
