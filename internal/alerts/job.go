package alerts

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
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
	read, failure := s.check(ctx, run, a)
	if ctx.Err() != nil {
		return context.Cause(ctx) // It says nothing about the question.
	}
	var (
		channels []string
		found    finding // is what was read, unless it may not be used
	)
	err = run.Save(ctx, func(tx pgx.Tx) (err error) {
		if failure != nil && !failure.Final {
			if retried, err := run.WillRetry(ctx, tx); err != nil {
				return err
			} else if retried {
				return errRetried
			}
		}
		found = read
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
	case found.state != Failed && found.state != Cancelled:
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
	if a.isPrivateToOthers(run.Owner) {
		return failed("%s", errPrivate.Message), nil
	}
	seen := observe(&a.condition)
	summary, err := s.runner.RunForJob(ctx, run.Owner, a.questionID, func(*results.Source) (query.Consumer, error) { return seen, nil })
	if err == nil {
		return a.condition.judge(seen, summary), nil
	}
	known := new(results.RunError)
	switch {
	case errors.Is(err, access.ErrNotFound):
		return failed(noAccess), nil
	case errors.As(err, &known) && known.Canceled:
		return finding{state: Cancelled, problem: known.Message}, nil
	case errors.As(err, &known):
		return a.condition.judgeFailure(known), &jobs.Failure{Message: known.Message, Final: !known.Passing, Err: known.Err}
	}
	const message = "Something went wrong. The server log has the details."
	return failed(message), &jobs.Failure{Message: message, Err: err}
}

// judgeFailure is judge for a question without a result. If the reason is Plotgres, nobody
// knows whether the question itself would fail.
func (c *Condition) judgeFailure(why *results.RunError) finding {
	if c.Kind == Failure && why.Database {
		return finding{state: Triggered, problem: why.Message}
	}
	return failed("%s", why.Message)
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
	err = a.requireQuestion(ctx, tx, run.Owner)
	switch {
	case errors.Is(err, access.ErrNotFound):
		*found, mayTell = failed(noAccess), false
		if a.isPrivateToOthers(run.Owner) {
			*found = failed("%s", errPrivate.Message)
		}
	case err != nil:
		return nil, err
	case a.identity: // Somebody turned it on after the check began, perhaps before the query did.
		*found = failed("%s", errIdentity.Message)
	}
	if a.forbidden {
		found.value, found.date = "", ""
	}

	var (
		channels []string
		dropped  int
	)
	if mayTell && found.state != Cancelled {
		if channels, dropped, err = s.tell(ctx, tx, a, run.Owner.ID, run.ID, found.state, run.ScheduledFor); err != nil {
			return nil, err
		}
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO plotgres.alert_checks (id, alert_id, connection_id, scheduled_for, state, value, row_date, problem, notified, dropped)
		VALUES ($1, $2, $3, $4, $5, $6, $7, nullif($8, ''), $9, $10)`,
		run.ID, run.ScheduleID, a.connectionID, run.ScheduledFor, found.state, s.sealValue(run.ID, found.value), s.sealDate(run.ID, found.date), found.problem, len(channels) > 0, dropped)
	if err == nil && found.state != Cancelled {
		_, err = tx.Exec(ctx, `
			UPDATE plotgres.alerts SET state_since = CASE WHEN state = $2 THEN state_since ELSE now() END, state = $2, oldest_by = nullif($3, '') WHERE schedule_id = $1`,
			run.ScheduleID, found.state, found.oldestBy)
	}
	if err != nil {
		return nil, fmt.Errorf("record a check: %w", err)
	}
	return channels, nil
}
