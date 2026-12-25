// Package reports sends dashboards to people, by email and to other channels. A report belongs to a
// dashboard and to an owner, and runs on a schedule of the package jobs, with the access that
// the owner has at that time.
package reports

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/calendar"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/jobs"
	"github.com/Sealos/plotgres/internal/retention"
	"github.com/Sealos/plotgres/internal/runs"
	"github.com/Sealos/plotgres/internal/secret"
)

// Service manages the reports, and is the kind of job that sends them.
type Service struct {
	db      *pgxpool.Pool
	logger  *slog.Logger
	recheck access.Recheck
	keys    *secret.Keyring
	outbox  *delivery.Outbox
	runner  *runs.Service
	// calendars say which days the words of periods mean.
	calendars *calendar.Source
	// publicOrigin is where people open Plotgres. It is not empty if messages can be sent.
	publicOrigin string
	// perUser is how many reports one person can have.
	perUser int

	// places bounds the previews that this instance makes at the same time.
	places chan struct{}
	// drawings has a place for the one picture that is drawn at a time.
	drawings chan struct{}
	mu       sync.Mutex
	// waiting are the people who have asked for a preview that is not ready.
	waiting map[string]bool
}

// New returns a Service. It writes the messages with reports of the outbox.
func New(db *pgxpool.Pool, logger *slog.Logger, recheck access.Recheck, keys *secret.Keyring, outbox *delivery.Outbox, runner *runs.Service, calendars *calendar.Source,
	publicOrigin string, perUser int) *Service {
	s := &Service{db: db, logger: logger, recheck: recheck, keys: keys, outbox: outbox, runner: runner, calendars: calendars, publicOrigin: publicOrigin, perUser: perUser,
		places: make(chan struct{}, maxPreviews), drawings: make(chan struct{}, 1), waiting: map[string]bool{}}
	outbox.Compose(delivery.Report, s.compose)
	outbox.WhenFinished(delivery.Report, forgetSent)
	return s
}

// Retention returns how long runs are listed: this many days, and at most this many of all
// reports together. What they found is deleted with their last message. The second rule is
// for what an instance left behind.
func Retention(days, rows int) []retention.Rule {
	return []retention.Rule{
		{Name: "runs of reports", Table: "plotgres.report_runs", Time: "ran_at", Days: days, Rows: rows},
		{Name: "contents of reports", Table: "plotgres.report_contents", Time: "created_at", Days: 2},
	}
}

// DashboardDeleted deletes the reports of a dashboard. It belongs to the transaction of the
// deletion, before it.
func DashboardDeleted(ctx context.Context, tx pgx.Tx, dashboardID string) error {
	ids, err := schedulesOf(ctx, tx, dashboardID)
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

// DashboardArchived stops the reports of a dashboard until it comes back, and drops what waits to be sent.
func DashboardArchived(ctx context.Context, tx pgx.Tx, dashboardID string) error {
	ids, err := schedulesOf(ctx, tx, dashboardID)
	if err != nil {
		return err
	}
	// First the schedules: a run that is recorded has the lock of its own, so its content is there afterwards.
	if err := jobs.Suspend(ctx, tx, ids); err != nil {
		return err
	}
	for _, id := range ids {
		if err := forget(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// DashboardRestored starts them again.
func DashboardRestored(ctx context.Context, tx pgx.Tx, dashboardID string) error {
	ids, err := schedulesOf(ctx, tx, dashboardID)
	if err != nil {
		return err
	}
	return jobs.Restore(ctx, tx, ids)
}

func schedulesOf(ctx context.Context, tx pgx.Tx, dashboardID string) ([]string, error) {
	rows, _ := tx.Query(ctx, "SELECT schedule_id::text FROM plotgres.reports WHERE dashboard_id = $1 ORDER BY 1", dashboardID)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("find the reports of a dashboard: %w", err)
	}
	return ids, nil
}

// ConnectionChanged deletes what waits to be sent if nothing from this connection may be in a
// report any more.
func ConnectionChanged(ctx context.Context, tx pgx.Tx, connectionID string) error {
	_, err := tx.Exec(ctx, `
		DELETE FROM plotgres.report_contents WHERE run_id IN (
			SELECT p.run_id FROM plotgres.report_contents p JOIN plotgres.connections c ON c.id = p.connection_id
			WHERE c.id = $1 AND NOT p.only_name AND (c.expose_user_identity OR c.forbid_stored_results))`, connectionID)
	if err != nil {
		return fmt.Errorf("delete the contents of reports: %w", err)
	}
	return nil
}

// forget deletes what waits to be sent of a report. Its messages are then cancelled.
func forget(ctx context.Context, tx pgx.Tx, reportID string) error {
	_, err := tx.Exec(ctx, "DELETE FROM plotgres.report_contents WHERE run_id IN (SELECT id FROM plotgres.report_runs WHERE report_id = $1)", reportID)
	if err != nil {
		return fmt.Errorf("delete the contents of a report: %w", err)
	}
	return nil
}

// forgetSent deletes what a run found once none of its messages waits any more. It is a
// delivery.Finisher.
func forgetSent(ctx context.Context, tx pgx.Tx, about delivery.Request) error {
	// Two messages can end at the same time. The second one waits here, and its next statement
	// sees that the first one ended.
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.report_runs WHERE id = $1 FOR UPDATE", about.SubjectID); err != nil {
		return fmt.Errorf("lock a run of a report: %w", err)
	}
	_, err := tx.Exec(ctx, `
		DELETE FROM plotgres.report_contents WHERE run_id = $1
			AND NOT EXISTS (SELECT FROM plotgres.deliveries WHERE kind = 'report' AND subject_id = $1 AND status = 'waiting')`, about.SubjectID)
	if err != nil {
		return fmt.Errorf("delete the contents of a report: %w", err)
	}
	return nil
}
