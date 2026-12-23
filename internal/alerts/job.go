package alerts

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
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/results"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	// kindName is stored with each schedule.
	kindName = "alert"
	// deliveryTime is how long attempts to send a message go on.
	deliveryTime = 24 * time.Hour

	noAccess = "The owner of the alert has no access to the question any more."
)

var (
	errChanged = &jobs.Failure{Message: "The alert or its question changed while it was checked."}
	// errRetried leaves a failure to the next attempt.
	errRetried = errors.New("there will be another attempt")
)

// Name implements jobs.Kind.
func (*Service) Name() string { return kindName }

// Subjects implements jobs.Kind.
func (*Service) Subjects(ctx context.Context, db access.DB, scheduleIDs []string) (map[string]audit.Target, error) {
	rows, _ := db.Query(ctx, "SELECT schedule_id::text, name FROM plotgres.alerts WHERE schedule_id = ANY ($1)", scheduleIDs)
	subjects := map[string]audit.Target{}
	var id, name string
	_, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error {
		subjects[id] = *audit.Alert(id, name)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find the alerts of schedules: %w", err)
	}
	return subjects, nil
}

// Run implements jobs.Kind. It checks an alert once.
func (s *Service) Run(ctx context.Context, run *jobs.Run) error {
	a, err := find(ctx, s.db, run.ScheduleID)
	if errors.Is(err, access.ErrNotFound) {
		// An older version of Plotgres deleted the question, which knows no alerts.
		return store.InTx(ctx, s.db, func(tx pgx.Tx) error { return jobs.Delete(ctx, tx, run.ScheduleID) })
	}
	if err != nil {
		return err
	}
	found, failure := s.check(ctx, run, a)
	if ctx.Err() != nil {
		return context.Cause(ctx) // It says nothing about the question.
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
		channels, err = s.record(ctx, tx, run, a, &found)
		return err
	})
	for _, channel := range channels {
		s.outbox.Wake(channel)
	}
	switch {
	case errors.Is(err, errRetried):
		return failure
	case err != nil:
		return err
	case found.state != Failed:
		return nil
	}
	// It is recorded, so another attempt would find the same check.
	recorded := &jobs.Failure{Message: found.problem, Final: true}
	if failure != nil {
		recorded.Err = failure.Err
	}
	return recorded
}

// check runs the question. failure is not nil if the question failed, and is then what a job
// says about it. It is not final if another attempt can help.
func (s *Service) check(ctx context.Context, run *jobs.Run, a *alert) (finding, *jobs.Failure) {
	if a.identity {
		return failed("%s", errIdentity.Message), nil
	}
	seen := &observation{column: a.condition.Column}
	summary, err := s.runner.RunForJob(ctx, run.Owner, a.questionID, func(*results.Source) (query.Consumer, error) { return seen, nil })
	if err == nil {
		return a.condition.judge(seen, summary), nil
	}
	known := new(results.RunError)
	switch {
	case errors.Is(err, access.ErrNotFound):
		return failed(noAccess), nil
	case errors.As(err, &known) && known.Canceled:
		return failed("%s", known.Message), nil
	case errors.As(err, &known):
		return a.condition.judgeFailure(known.Message), &jobs.Failure{Message: known.Message, Final: !known.Passing, Err: known.Err}
	}
	const message = "Something went wrong. The server log has the details."
	return a.condition.judgeFailure(message), &jobs.Failure{Message: message, Err: err}
}

// judgeFailure is judge for a question that failed.
func (c *Condition) judgeFailure(problem string) finding {
	if c.Kind == Failure {
		return finding{state: Triggered, problem: problem}
	}
	return finding{state: Failed, problem: problem}
}

// record stores what a check found together with the messages about it, so that there is never
// one without the other. It returns the channels that have a new message.
func (s *Service) record(ctx context.Context, tx pgx.Tx, run *jobs.Run, before *alert, found *finding) ([]string, error) {
	// Whoever forbids stored results deletes the values afterwards, and so either sees this one
	// or has changed the setting. The order is that of saving a question.
	for _, lock := range []struct{ sql, id string }{
		{"SELECT FROM plotgres.connections WHERE id = $1 FOR SHARE", before.connectionID},
		{"SELECT FROM plotgres.questions WHERE id = $1 FOR SHARE", before.questionID},
		{"SELECT FROM plotgres.alerts WHERE schedule_id = $1 FOR UPDATE", run.ScheduleID},
	} {
		if _, err := tx.Exec(ctx, lock.sql, lock.id); err != nil {
			return nil, fmt.Errorf("lock what a check is about: %w", err)
		}
	}
	a, err := find(ctx, tx, run.ScheduleID)
	if err != nil {
		return nil, err
	}
	if !a.conditionSince.Equal(before.conditionSince) || a.connectionID != before.connectionID {
		return nil, errChanged
	}
	var repeated bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM plotgres.alert_checks WHERE id = $1)", run.ID).Scan(&repeated); err != nil {
		return nil, fmt.Errorf("find an earlier check: %w", err)
	}
	if repeated {
		return nil, nil // Only its outcome was not recorded.
	}
	// What was read must not be told for someone who lost the access meanwhile.
	mayTell := true
	if err := access.Require(ctx, tx, run.Owner, a.connectionID, access.View); errors.Is(err, access.ErrNotFound) {
		*found, mayTell = failed(noAccess), false
	} else if err != nil {
		return nil, err
	}
	if a.forbidden {
		found.value = ""
	}

	if err := a.forgetUntold(ctx, tx); err != nil {
		return nil, err
	}
	notify := mayTell && a.telling().due(found.state, run.ScheduledFor)
	var to []destination
	if notify {
		for _, d := range a.destinations {
			if s.outbox.Has(d.Channel) { // Otherwise the message would wait for ever.
				to = append(to, d)
			}
		}
	}
	if len(to) > 0 {
		a.told, a.toldFor = &found.state, &run.ScheduledFor
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO plotgres.alert_checks (id, alert_id, scheduled_for, state, value, problem, notified) VALUES ($1, $2, $3, $4, $5, nullif($6, ''), $7)`,
		run.ID, run.ScheduleID, run.ScheduledFor, found.state, s.sealValue(run.ID, found.value), found.problem, len(to) > 0)
	if err == nil {
		_, err = tx.Exec(ctx, `
			UPDATE plotgres.alerts SET state_since = CASE WHEN state = $2 THEN state_since ELSE now() END, state = $2,
				told_state = $3, told_for = $4
			WHERE schedule_id = $1`, run.ScheduleID, found.state, a.told, a.toldFor)
	}
	if err != nil {
		return nil, fmt.Errorf("record a check: %w", err)
	}
	var channels []string
	for _, d := range to {
		err := s.outbox.Add(ctx, tx, delivery.Request{
			To: delivery.Destination(d), Kind: delivery.Alert, UserID: run.Owner.ID, SubjectID: run.ID, Within: deliveryTime,
		})
		if err != nil {
			return nil, err
		}
		if !slices.Contains(channels, d.Channel) {
			channels = append(channels, d.Channel)
		}
	}
	return channels, nil
}

// forgetUntold corrects what recipients know, if every message about it was cancelled before it
// was sent, for example because the alert was muted or paused meanwhile. They then know what
// the messages before it said.
func (a *alert) forgetUntold(ctx context.Context, tx pgx.Tx) error {
	const cancelled = `EXISTS (SELECT FROM plotgres.deliveries d WHERE d.kind = 'alert' AND d.subject_id = k.id)
		AND NOT EXISTS (SELECT FROM plotgres.deliveries d WHERE d.kind = 'alert' AND d.subject_id = k.id AND d.status <> 'cancelled')`
	if a.told == nil {
		return nil
	}
	var untold bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT FROM plotgres.alert_checks k WHERE k.alert_id = $1 AND k.scheduled_for = $2 AND k.notified AND `+cancelled+`)`,
		a.id, a.toldFor).Scan(&untold)
	if err != nil {
		return fmt.Errorf("find cancelled messages: %w", err)
	}
	if !untold {
		return nil // Also if the check is so old that it was deleted.
	}
	a.told, a.toldFor = nil, nil
	err = tx.QueryRow(ctx, `
		SELECT k.state, k.scheduled_for FROM plotgres.alert_checks k
		WHERE k.alert_id = $1 AND k.notified AND k.checked_at >= $2 AND NOT (`+cancelled+`)
		ORDER BY k.checked_at DESC, k.id DESC LIMIT 1`, a.id, a.conditionSince).Scan(&a.told, &a.toldFor)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("find what recipients know: %w", err)
	}
	return nil
}
