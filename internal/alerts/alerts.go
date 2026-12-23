// Package alerts tells people when the result of a question meets a condition. An alert
// belongs to a question and to an owner, and runs on a schedule of the package jobs, with the
// access that the owner has at that time.
package alerts

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/jobs"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/results"
	"github.com/Sealos/plotgres/internal/retention"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
)

// Runner runs a saved question with its default values, and with the access that a person has
// now. It is the Service of the package runs.
type Runner interface {
	results.Runner
	// RunForPerson is for the person who sent a request, while they wait.
	RunForPerson(r *http.Request, questionID string, to query.Consumer) (query.Summary, error)
}

// Service manages the alerts, and is the kind of job that checks them.
type Service struct {
	db      *pgxpool.Pool
	logger  *slog.Logger
	recheck access.Recheck
	keys    *secret.Keyring
	outbox  *delivery.Outbox
	runner  Runner
	// publicOrigin is where people open Plotgres. It is not empty if messages can be sent.
	publicOrigin string
	// perUser is how many alerts one person can have.
	perUser int
}

// New returns a Service. It writes the messages about alerts of the outbox.
func New(db *pgxpool.Pool, logger *slog.Logger, recheck access.Recheck, keys *secret.Keyring, outbox *delivery.Outbox, runner Runner,
	publicOrigin string, perUser int) *Service {
	s := &Service{db, logger, recheck, keys, outbox, runner, publicOrigin, perUser}
	outbox.Compose(delivery.Alert, s.compose)
	return s
}

// Retention returns how long checks are listed: this many days, and at most this many of all
// alerts together.
func Retention(days, rows int) retention.Rule {
	return retention.Rule{Name: "checks of alerts", Table: "plotgres.alert_checks", Time: "checked_at", Days: days, Rows: rows}
}

// QuestionDeleted deletes the alerts of a question. It belongs to the transaction of the
// deletion, before it.
func QuestionDeleted(ctx context.Context, tx pgx.Tx, questionID string) error {
	ids, err := schedulesOf(ctx, tx, questionID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := jobs.Delete(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

func schedulesOf(ctx context.Context, tx pgx.Tx, questionID string) ([]string, error) {
	rows, _ := tx.Query(ctx, "SELECT schedule_id::text FROM plotgres.alerts WHERE question_id = $1 ORDER BY 1", questionID)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("find the alerts of a question: %w", err)
	}
	return ids, nil
}

// QuestionArchived stops the alerts of a question until it comes back.
func QuestionArchived(ctx context.Context, tx pgx.Tx, questionID string) error {
	ids, err := schedulesOf(ctx, tx, questionID)
	if err != nil {
		return err
	}
	return jobs.Suspend(ctx, tx, ids)
}

// QuestionRestored starts them again.
func QuestionRestored(ctx context.Context, tx pgx.Tx, questionID string) error {
	ids, err := schedulesOf(ctx, tx, questionID)
	if err != nil {
		return err
	}
	return jobs.Restore(ctx, tx, ids)
}

// ConnectionChanged deletes the values in the history of checks if nothing from this
// connection may be stored any more: those that came from it, and those of the questions that
// are on it now.
func ConnectionChanged(ctx context.Context, tx pgx.Tx, connectionID string) error {
	return forgetValues(ctx, tx, "(k.connection_id = $1 OR q.connection_id = $1)", connectionID)
}

// QuestionChanged deletes them if the question moved to a connection where nothing may be
// stored.
func QuestionChanged(ctx context.Context, tx pgx.Tx, questionID string) error {
	return forgetValues(ctx, tx, "q.id = $1", questionID)
}

func forgetValues(ctx context.Context, tx pgx.Tx, which, id string) error {
	_, err := tx.Exec(ctx, `
		UPDATE plotgres.alert_checks k SET value = NULL, row_date = NULL
		FROM plotgres.alerts a
		JOIN plotgres.questions q ON q.id = a.question_id
		JOIN plotgres.connections present ON present.id = q.connection_id, plotgres.connections read
		WHERE k.alert_id = a.schedule_id AND read.id = k.connection_id AND (k.value IS NOT NULL OR k.row_date IS NOT NULL)
			AND (read.forbid_stored_results OR present.forbid_stored_results) AND `+which, id)
	if err != nil {
		return fmt.Errorf("delete the values of checks: %w", err)
	}
	return nil
}

// origin is the connection that a check read. Its rules hold for the value, and also those of
// the connection where the question is now.
type origin struct {
	connectionID string
	// forbidden is whether nothing that comes from it may be stored.
	forbidden bool
}

// showsQuestion reports whether a user with these levels may know about the question.
func (a *alert) showsQuestion(user server.User, levels access.Levels) bool {
	return !a.archived && levels.Of(a.connectionID).Allows(access.View) && library.MaySee(user, a.questionFolder, a.questionOwner)
}

// showsValue reports whether a user with these levels may see the value of a check.
func (a *alert) showsValue(user server.User, levels access.Levels, from origin) bool {
	return !a.forbidden && !from.forbidden && a.showsQuestion(user, levels) && levels.Of(from.connectionID).Allows(access.View)
}

// sealValue encrypts what a check found, because the key protects everything that is stored of
// the data of connections.
func (s *Service) sealValue(checkID, value string) []byte {
	if value == "" {
		return nil
	}
	return s.keys.Seal(purpose(checkID), []byte(value))
}

// openValue returns an empty text if there is no value, or none that can be read.
func (s *Service) openValue(checkID string, sealed []byte) string {
	value, _ := s.keys.Open(purpose(checkID), sealed)
	return string(value)
}

// sealDate and openDate do the same for the date of the row.
func (s *Service) sealDate(checkID, date string) []byte {
	if date == "" {
		return nil
	}
	return s.keys.Seal(purpose(checkID)+" date", []byte(date))
}

func (s *Service) openDate(checkID string, sealed []byte) string {
	date, _ := s.keys.Open(purpose(checkID)+" date", sealed)
	return string(date)
}

func purpose(checkID string) string { return "alert check " + checkID }
