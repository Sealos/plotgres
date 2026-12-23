package reports

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/jobs"
	"github.com/Sealos/plotgres/internal/recipients"
	"github.com/Sealos/plotgres/internal/runs"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	// kindName is stored with each schedule.
	kindName = "report"
	// deliveryTime is how long attempts to send a message go on, and so how long what a run
	// found is kept at most.
	deliveryTime = 24 * time.Hour
)

// errRetried leaves a failure to the next attempt.
var errRetried = errors.New("there will be another attempt")

// Name implements jobs.Kind.
func (*Service) Name() string { return kindName }

// Subjects implements jobs.Kind.
func (*Service) Subjects(ctx context.Context, db access.DB, scheduleIDs []string) (map[string]audit.Target, error) {
	rows, _ := db.Query(ctx, "SELECT schedule_id::text, name FROM plotgres.reports WHERE schedule_id = ANY ($1)", scheduleIDs)
	subjects := map[string]audit.Target{}
	var id, name string
	_, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error {
		subjects[id] = *audit.Report(id, name)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find the reports of schedules: %w", err)
	}
	return subjects, nil
}

// Run implements jobs.Kind. It runs the cards of a report once, and makes the messages.
func (s *Service) Run(ctx context.Context, run *jobs.Run) error {
	r, err := find(ctx, s.db, run.ScheduleID)
	if errors.Is(err, access.ErrNotFound) {
		// An older version of Plotgres deleted the dashboard, which knows no reports.
		return store.InTx(ctx, s.db, func(tx pgx.Tx) error { return jobs.Delete(ctx, tx, run.ScheduleID) })
	}
	if err != nil {
		return err
	}
	found, err := s.collect(runs.AsOwner(ctx, run.Owner), true, r.content(), maxTime)
	if ctx.Err() != nil {
		return context.Cause(ctx) // It says nothing about the report.
	}
	var failure *jobs.Failure
	switch {
	case err == nil && found.passing != "":
		failure = &jobs.Failure{Message: found.passing}
	case err != nil && !errors.As(err, &failure):
		failure = &jobs.Failure{Message: "Something went wrong. The server log has the details.", Err: err}
	}
	var channels []string
	err = run.Save(ctx, func(tx pgx.Tx) (err error) {
		if failure != nil && !failure.Final {
			if retried, err := run.WillRetry(ctx, tx); err != nil {
				return err
			} else if retried {
				return errRetried
			}
		}
		if found == nil {
			return s.recordFailure(ctx, tx, run, failure.Message, 0)
		}
		var problem string
		if channels, problem, err = s.record(ctx, tx, run, r, found); err == nil {
			// The report without its last cards is sent, so the run is only over if nothing is.
			failure = nil
			if problem != "" {
				failure = &jobs.Failure{Message: problem}
			}
		}
		return err
	})
	for _, channel := range channels {
		s.outbox.Wake(channel)
	}
	switch {
	case errors.Is(err, errRetried):
		return failure
	case errors.Is(err, errChanged):
		return errors.Join(err, s.recordLast(ctx, run, errChanged.Message))
	case err != nil:
		return err
	case failure == nil:
		return nil
	}
	// It is recorded, so another attempt would find the same.
	return &jobs.Failure{Message: failure.Message, Final: true, Err: failure.Err}
}

// recordLast records why a run failed, unless there is another attempt.
func (s *Service) recordLast(ctx context.Context, run *jobs.Run, problem string) error {
	return run.Save(ctx, func(tx pgx.Tx) error {
		if retried, err := run.WillRetry(ctx, tx); err != nil || retried {
			return err
		}
		return s.recordFailure(ctx, tx, run, problem, 0)
	})
}

// record stores what a run found together with the messages, so that there is never one without
// the other. It returns the channels that have a new message, or why there is none.
func (s *Service) record(ctx context.Context, tx pgx.Tx, run *jobs.Run, before *report, found *collected) (channels []string, problem string, err error) {
	// Whoever changes what a connection allows deletes the contents afterwards, and so either
	// sees this one or has changed the setting.
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.connections WHERE id = ANY ($1::uuid[]) ORDER BY id FOR SHARE", found.connections()); err != nil {
		return nil, "", fmt.Errorf("lock the connections of a report: %w", err)
	}
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.reports WHERE schedule_id = $1 FOR UPDATE", run.ScheduleID); err != nil {
		return nil, "", fmt.Errorf("lock a report: %w", err)
	}
	r, err := find(ctx, tx, run.ScheduleID)
	if err != nil {
		return nil, "", err
	}
	if !r.content().same(before.content()) {
		return nil, "", errChanged
	}
	// What was read must not be sent for someone who lost the access meanwhile, or from a
	// connection that does not allow it any more. The next attempt leaves it out.
	if err := found.check(ctx, tx, run.Owner); err != nil {
		return nil, "", err
	}
	if repeated, err := isRecorded(ctx, tx, run.ID); err != nil || repeated {
		return nil, "", err
	}

	// Without its channel, a message would wait for ever.
	to := slices.DeleteFunc(slices.Clone(r.destinations), func(to recipients.Recipient) bool { return !s.outbox.Has(to.Channel) })
	if len(to) == 0 {
		problem = "This Plotgres cannot send messages to any of the recipients any more."
		return nil, problem, s.recordFailure(ctx, tx, run, problem, 0)
	}
	left, err := delivery.Room(ctx, tx, delivery.Report, run.Owner.ID)
	if err != nil {
		return nil, "", err
	}
	dropped := max(0, len(to)-left)
	if to = to[:len(to)-dropped]; len(to) == 0 {
		problem = "Nothing was sent, because all reports of a person together send at most 200 messages a day."
		return nil, problem, s.recordFailure(ctx, tx, run, problem, dropped)
	}
	if err := s.store(ctx, tx, run, found, dropped); err != nil {
		return nil, "", err
	}
	for _, d := range to {
		err := s.outbox.Add(ctx, tx, delivery.Request{To: delivery.Destination(d), Kind: delivery.Report, UserID: run.Owner.ID, SubjectID: run.ID, Within: deliveryTime})
		if err != nil {
			return nil, "", err
		}
		channels = append(channels, d.Channel)
	}
	return channels, "", nil
}

func isRecorded(ctx context.Context, tx pgx.Tx, runID string) (recorded bool, err error) {
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM plotgres.report_runs WHERE id = $1)", runID).Scan(&recorded); err != nil {
		return false, fmt.Errorf("find an earlier run of a report: %w", err)
	}
	return recorded, nil
}

func (s *Service) store(ctx context.Context, tx pgx.Tx, run *jobs.Run, found *collected, dropped int) error {
	batch := &pgx.Batch{}
	batch.Queue("INSERT INTO plotgres.report_runs (id, report_id, owner_id, scheduled_for, parts, dropped) VALUES ($1, $2, $3, $4, $5, $6)",
		run.ID, run.ScheduleID, run.Owner.ID, run.ScheduledFor, len(found.parts), dropped)
	for _, o := range found.omissions {
		batch.Queue("INSERT INTO plotgres.report_omissions (run_id, card_id, reason) VALUES ($1, $2, $3)", run.ID, o.cardID, delivery.Shorten(o.detail, 1000))
	}
	for i, p := range found.parts {
		sealed, err := s.seal(run.ID, i, len(found.parts), p)
		if err != nil {
			return err
		}
		batch.Queue("INSERT INTO plotgres.report_contents (run_id, position, connection_id, question_id, only_name, data) VALUES ($1, $2, nullif($3, '')::uuid, nullif($4, '')::uuid, $5, $6)",
			run.ID, i, found.origins[i].connectionID, found.origins[i].questionID, found.origins[i].onlyName, sealed)
	}
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("store what a report found: %w", err)
	}
	return nil
}

func (s *Service) recordFailure(ctx context.Context, tx pgx.Tx, run *jobs.Run, problem string, dropped int) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO plotgres.report_runs (id, report_id, owner_id, scheduled_for, problem, parts, dropped) VALUES ($1, $2, $3, $4, $5, 0, $6)
		ON CONFLICT (id) DO NOTHING`, run.ID, run.ScheduleID, run.Owner.ID, run.ScheduledFor, delivery.Shorten(problem, 1000), dropped)
	if err != nil {
		return fmt.Errorf("record why a report was not sent: %w", err)
	}
	return nil
}
