// Package jobs runs work on schedules that are stored in the metadata database. It
// knows when, as whom and what happened. What a job does is up to its Kind.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/retention"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// Kind is something that can be done on a schedule.
type Kind interface {
	// Name is stored with each schedule, such as question_result. It never changes.
	Name() string
	// Titles tells administrators what schedules are about, such as the name of a
	// question, by the identifier of the schedule.
	Titles(ctx context.Context, db access.DB, scheduleIDs []string) (map[string]string, error)
	// Run does the work once. It checks what the owner may do now, limits its own time,
	// and must return soon after ctx ends. It can be called again for the same run, also
	// after it succeeded if that could not be recorded.
	//
	// A *Failure says what people are told and whether to try again. Any other error is
	// only logged, and tried again.
	Run(ctx context.Context, run *Run) error
}

// Failure is an error that people may see.
type Failure struct {
	// Message must not contain secrets or anything that an administrator may not see.
	Message string
	// Final means that another attempt would fail too.
	Final bool
	// Err is for the log, and can be nil.
	Err error
}

func (f *Failure) Error() string {
	if f.Err == nil {
		return f.Message
	}
	return f.Message + ": " + f.Err.Error()
}

// Unwrap returns the cause.
func (f *Failure) Unwrap() error { return f.Err }

// Run is one attempt to do a job.
type Run struct {
	ID         string
	ScheduleID string
	// Owner is whose access counts, as it was when the attempt started.
	Owner        server.User
	ScheduledFor time.Time
	Attempt      int // from 1

	kind    Kind
	db      *pgxpool.Pool
	claimed time.Time // of this computer, only to measure how long ago it was
}

// Save calls f in a transaction, which must be short because the run cannot be renewed
// meanwhile, unless the run belongs to someone else by now: to
// another instance, because this one seemed to be gone, or to another owner. Whatever
// a job stores goes through it.
func (r *Run) Save(ctx context.Context, f func(pgx.Tx) error) error {
	return store.InTx(ctx, r.db, func(tx pgx.Tx) error {
		if err := r.hold(ctx, tx); err != nil {
			return err
		}
		return f(tx)
	})
}

var (
	errLost     = errors.New("the run was taken over, or its schedule was deleted")
	errOwner    = errors.New("the owner of the schedule is someone else, or may do something else now")
	errStopping = errors.New("the server is stopping")
)

// hold keeps others away from the run until the transaction ends. It returns errLost
// or errOwner if this attempt may not go on.
func (r *Run) hold(ctx context.Context, tx pgx.Tx) error {
	if _, err := lock(ctx, tx, r.ScheduleID); errors.Is(err, access.ErrNotFound) {
		return errLost
	} else if err != nil {
		return err
	}
	var allowed bool
	err := tx.QueryRow(ctx, `
		SELECT u.active AND s.owner_id = r.owner_id AND u.role = $3 AND u.email = $4
		FROM plotgres.schedule_runs r
		JOIN plotgres.schedules s ON s.id = r.schedule_id
		JOIN plotgres.users u ON u.id = s.owner_id
		WHERE r.id = $1 AND r.attempt = $2 AND r.status = 'running'`, r.ID, r.Attempt, r.Owner.Role, r.Owner.Email).Scan(&allowed)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return errLost
	case err != nil:
		return fmt.Errorf("check a run: %w", err)
	case !allowed:
		return errOwner
	}
	return nil
}

// limits are the times and numbers that tests change.
type limits struct {
	// poll is the longest time between two looks at the schedules.
	poll time.Duration
	// lease is how long a run belongs to an instance that gives no sign, and renew how
	// often it gives one.
	lease, renew time.Duration
	workers      int // of each instance
	attempts     int
	delay        time.Duration // before the second attempt. It doubles each time.
	stop         time.Duration // for the jobs to end when the server stops
}

var defaults = limits{
	poll: time.Minute, lease: 2 * time.Minute, renew: 30 * time.Second, workers: 4, attempts: 5, delay: time.Minute, stop: 10 * time.Second,
}

const recordTimeout = 10 * time.Second

// Service runs the jobs, and shows them to administrators.
type Service struct {
	db     *pgxpool.Pool
	logger *slog.Logger
	// checkSession refuses a request whose session ended after it was accepted.
	checkSession func(pgx.Tx, *http.Request) error
	kinds        map[string]Kind
	names        []string
	limits       limits
	// ended wakes the loop, because the schedule of the job can be due again.
	ended chan struct{}
}

// New returns a Service for these kinds of jobs. Every instance can run it.
func New(db *pgxpool.Pool, logger *slog.Logger, checkSession func(pgx.Tx, *http.Request) error, kinds ...Kind) *Service {
	s := &Service{db: db, logger: logger, checkSession: checkSession, kinds: map[string]Kind{}, limits: defaults, ended: make(chan struct{}, 1)}
	for _, kind := range kinds {
		s.kinds[kind.Name()] = kind
		s.names = append(s.names, kind.Name())
	}
	return s
}

// Retention returns how long runs are kept: this many days, and at most this many.
func Retention(days, rows int) retention.Rule {
	return retention.Rule{
		Name: "scheduled runs", Table: "plotgres.schedule_runs", Time: "started_at", Except: "ended_at IS NULL", Days: days, Rows: rows,
	}
}

// Work runs jobs when they are due, until ctx ends. Those in progress are then given
// back, so that another instance or the next start goes on with them. Without a kind
// of job it does nothing.
func (s *Service) Work(ctx context.Context) {
	if len(s.kinds) == 0 {
		return
	}
	var running sync.WaitGroup
	workers := make(chan struct{}, s.limits.workers)
	failing := false
	for ctx.Err() == nil {
		select {
		case workers <- struct{}{}:
		case <-ctx.Done():
			continue
		}
		run, wait, err := s.claim(ctx)
		if run != nil {
			running.Go(func() {
				s.execute(ctx, run)
				<-workers
				select {
				case s.ended <- struct{}{}:
				default:
				}
			})
			continue
		}
		<-workers
		if err != nil {
			wait = s.limits.poll
			if ctx.Err() == nil && !failing { // Once, not every time.
				s.logger.LogAttrs(ctx, slog.LevelError, "schedules could not be read", slog.Any("error", err))
			}
		}
		failing = err != nil
		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
		case <-s.ended:
		case <-ctx.Done():
		}
		timer.Stop()
	}
	done := make(chan struct{})
	go func() {
		running.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(s.limits.stop):
		s.logger.Warn("jobs did not stop in time")
	}
}

// waiting selects the schedules that need an instance at due_at: the owner is active, or
// there is a run to end because the owner is not. $1 is the kinds that this version knows.
const waiting = `
	FROM plotgres.schedules s JOIN plotgres.users u ON u.id = s.owner_id
	WHERE s.kind = ANY ($1) AND (u.active OR EXISTS (SELECT FROM plotgres.schedule_runs r WHERE r.schedule_id = s.id AND r.ended_at IS NULL))`

// claim takes the run that has been due longest. Without one, it returns how long to
// wait. Every time comes from the database, because the clocks of instances differ.
func (s *Service) claim(ctx context.Context) (run *Run, wait time.Duration, err error) {
	ctx, cancel := context.WithTimeout(ctx, recordTimeout)
	defer cancel()
	for run == nil && wait == 0 && err == nil {
		claimed := time.Now()
		err = store.InTx(ctx, s.db, func(tx pgx.Tx) (err error) {
			run, wait, err = s.claimNext(ctx, tx)
			return err
		})
		if run != nil {
			run.claimed = claimed
		}
	}
	if err != nil {
		return nil, 0, err
	}
	return run, wait, nil
}

// claimNext returns neither a run nor a time if it only ended a run that cannot go on.
func (s *Service) claimNext(ctx context.Context, tx pgx.Tx) (*Run, time.Duration, error) {
	var (
		run      = &Run{db: s.db}
		schedule Schedule
		kind     string
		active   bool
		next     time.Time
		now      time.Time
	)
	// Whoever gets a schedule changes due_at. An instance that saw the old one skips the
	// row while it is locked, and sees that it is not due any more afterwards.
	err := tx.QueryRow(ctx, `
		SELECT s.id::text, s.kind, s.next_run_at, now(), u.id::text, u.email, u.name, u.role, u.active, `+scheduleColumns+waiting+`
			AND s.due_at <= now()
		ORDER BY s.due_at, s.id LIMIT 1 FOR UPDATE OF s SKIP LOCKED`, s.names).
		Scan(append([]any{&run.ScheduleID, &kind, &next, &now, &run.Owner.ID, &run.Owner.Email, &run.Owner.Name, &run.Owner.Role, &active},
			schedule.fields()...)...)
	if errors.Is(err, pgx.ErrNoRows) {
		wait, err := s.untilDue(ctx, tx)
		return nil, wait, err
	}
	if err != nil {
		return nil, 0, fmt.Errorf("claim a schedule: %w", err)
	}
	run.kind, run.ScheduledFor = s.kinds[kind], next

	// However many times were missed, this run is for all of them.
	if !next.After(now) {
		if next, err = schedule.next(ctx, tx, next, now); errors.Is(err, errInvalidTimeZone) {
			// It was valid when it was saved. The others must not wait for this one.
			s.logger.LogAttrs(ctx, slog.LevelError, "the time zone of a schedule is unknown, so its next run is in 24 hours",
				slog.String("schedule_id", run.ScheduleID), slog.String("time_zone", schedule.TimeZone))
			next = now.Add(24 * time.Hour)
		} else if err != nil {
			return nil, 0, err
		}
	}

	var status string
	err = tx.QueryRow(ctx, `
		SELECT id::text, status, attempt, scheduled_for FROM plotgres.schedule_runs WHERE schedule_id = $1 AND ended_at IS NULL`,
		run.ScheduleID).Scan(&run.ID, &status, &run.Attempt, &run.ScheduledFor)
	end := func(status, message string) (*Run, time.Duration, error) {
		s.logger.LogAttrs(ctx, slog.LevelWarn, "a job was ended", append(run.attrs(kind), slog.String("reason", message))...)
		return nil, 0, record(ctx, tx, run, status, &message, next, next)
	}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		run.Attempt = 1
		err = tx.QueryRow(ctx, `
			INSERT INTO plotgres.schedule_runs (schedule_id, owner_id, scheduled_for) VALUES ($1, $2, $3) RETURNING id::text`,
			run.ScheduleID, run.Owner.ID, run.ScheduledFor).Scan(&run.ID)
	case err != nil:
	case !active:
		return end("canceled", "The owner was deactivated.")
	case status == "running" && run.Attempt >= s.limits.attempts:
		// Perhaps this job is what stops them.
		return end("failed", "Plotgres stopped while this ran, several times.")
	default:
		run.Attempt++
		_, err = tx.Exec(ctx, "UPDATE plotgres.schedule_runs SET status = 'running', attempt = $2, owner_id = $3, error = NULL WHERE id = $1",
			run.ID, run.Attempt, run.Owner.ID)
	}
	if err == nil {
		_, err = tx.Exec(ctx, "UPDATE plotgres.schedules SET next_run_at = $2, due_at = now() + $3::interval WHERE id = $1",
			run.ScheduleID, next, s.limits.lease)
	}
	if err != nil {
		return nil, 0, fmt.Errorf("claim a run: %w", err)
	}
	return run, 0, nil
}

// untilDue returns how long nothing has to be done.
func (s *Service) untilDue(ctx context.Context, tx pgx.Tx) (time.Duration, error) {
	var seconds *float64
	if err := tx.QueryRow(ctx, "SELECT extract(epoch FROM min(s.due_at) - now())::float8"+waiting, s.names).Scan(&seconds); err != nil {
		return 0, fmt.Errorf("find the next schedule: %w", err)
	}
	if seconds == nil || *seconds > s.limits.poll.Seconds() {
		return s.limits.poll, nil
	}
	// One that is due already is being claimed by another instance.
	return max(time.Duration(*seconds*float64(time.Second)), min(time.Second, s.limits.poll)), nil
}

// record stores the outcome of an attempt. The caller has locked the schedule.
func record(ctx context.Context, tx pgx.Tx, run *Run, status string, message *string, next, due time.Time) error {
	_, err := tx.Exec(ctx, `
		UPDATE plotgres.schedule_runs SET status = $2::text, error = $3, ended_at = CASE WHEN $2::text <> 'waiting' THEN now() END WHERE id = $1`,
		run.ID, status, message)
	if err == nil {
		_, err = tx.Exec(ctx, "UPDATE plotgres.schedules SET next_run_at = $2, due_at = $3 WHERE id = $1", run.ScheduleID, next, due)
	}
	if err != nil {
		return fmt.Errorf("record the outcome of a run: %w", err)
	}
	return nil
}

func (r *Run) attrs(kind string) []slog.Attr {
	return []slog.Attr{slog.String("kind", kind), slog.String("schedule_id", r.ScheduleID), slog.String("run_id", r.ID),
		slog.Int("attempt", r.Attempt)}
}

// execute runs a job, and keeps the run while it does.
func (s *Service) execute(server context.Context, run *Run) {
	// Stopping the server ends the job with a cause of its own.
	ctx, cancel := context.WithCancelCause(context.WithoutCancel(server))
	defer cancel(nil)
	defer context.AfterFunc(server, func() { cancel(errStopping) })()

	var renewing sync.WaitGroup
	renewing.Go(func() { s.renew(ctx, run, cancel) })
	err := call(ctx, run)
	// A run that could not be renewed counts as failed. The job itself can be the reason.
	cause := context.Cause(ctx)
	interrupted := errors.Is(cause, errStopping) || errors.Is(cause, errOwner)
	cancel(nil)
	renewing.Wait()
	s.finish(ctx, run, err, interrupted)
}

// call turns a panic into an error, because one job must not end the server.
func call(ctx context.Context, run *Run) (err error) {
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf("panic: %v\n%s", value, debug.Stack())
		}
	}()
	return run.kind.Run(ctx, run)
}

// renew keeps other instances from taking the run, until ctx ends. If it is lost, or
// may be lost before the next attempt to renew it, it cancels the job.
func (s *Service) renew(ctx context.Context, run *Run, cancel context.CancelCauseFunc) {
	ticker := time.NewTicker(s.limits.renew)
	defer ticker.Stop()
	timeout := min(recordTimeout, s.limits.renew)
	renewed := run.claimed
	for {
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
		started := time.Now()
		err := s.extend(ctx, run, timeout)
		switch {
		case err == nil:
			renewed = started
		case ctx.Err() != nil:
			return
		case errors.Is(err, errLost), errors.Is(err, errOwner):
			cancel(err)
			return
		case time.Since(renewed)+s.limits.renew+timeout > s.limits.lease:
			s.logger.LogAttrs(ctx, slog.LevelError, "a job was stopped because its run could not be renewed",
				append(run.attrs(run.kind.Name()), slog.Any("error", err))...)
			cancel(errLost)
			return
		}
	}
}

func (s *Service) extend(ctx context.Context, run *Run, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return run.Save(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE plotgres.schedules SET due_at = now() + $2::interval WHERE id = $1", run.ScheduleID, s.limits.lease)
		return err
	})
}

// finish records how an attempt ended. interrupted means that the job was told to stop,
// so that its error says nothing about it.
func (s *Service) finish(ctx context.Context, run *Run, failure error, interrupted bool) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	attrs := run.attrs(run.kind.Name())
	var status string
	err := store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		held := run.hold(ctx, tx)
		if held != nil && !errors.Is(held, errOwner) {
			return held
		}
		var next, now time.Time
		if err := tx.QueryRow(ctx, "SELECT next_run_at, now() FROM plotgres.schedules WHERE id = $1", run.ScheduleID).Scan(&next, &now); err != nil {
			return err
		}
		if failure == nil {
			status = "succeeded"
			return record(ctx, tx, run, status, nil, next, next)
		}
		if interrupted || held != nil {
			// Whoever claims it next sees who the owner is by then.
			status = "waiting"
			return record(ctx, tx, run, status, nil, next, now)
		}
		text, due := message(failure), next
		status = "failed"
		// If the next regular time comes first, it is the next attempt.
		if again := now.Add(s.limits.delay << (run.Attempt - 1)); run.Attempt < s.limits.attempts && !final(failure) && again.Before(next) {
			status, due = "waiting", again
		} else if !next.After(now) {
			// The job takes longer than its interval. It fails with pauses all the same.
			due = now.Add(s.limits.delay)
		}
		return record(ctx, tx, run, status, &text, next, due)
	})
	switch {
	case errors.Is(err, errLost):
		s.logger.LogAttrs(ctx, slog.LevelWarn, "a job ended after its run was taken over or deleted", attrs...)
	case err != nil:
		// The run is taken again once it counts as lost.
		s.logger.LogAttrs(ctx, slog.LevelError, "the outcome of a job could not be recorded", append(attrs, slog.Any("error", err))...)
	case failure != nil && !interrupted:
		s.logger.LogAttrs(ctx, slog.LevelWarn, "a job failed", append(attrs, slog.Bool("again", status == "waiting"), slog.Any("error", failure))...)
	default:
		s.logger.LogAttrs(ctx, slog.LevelDebug, "a job ended", append(attrs, slog.String("status", status))...)
	}
}

func final(err error) bool {
	failure := new(Failure)
	return errors.As(err, &failure) && failure.Final
}

// message is what people see of an error.
func message(err error) string {
	const most = 1000 // characters, as the table allows
	text := "Something went wrong. The server log has the details."
	if failure := new(Failure); errors.As(err, &failure) && failure.Message != "" {
		text = failure.Message
	}
	if characters := []rune(text); len(characters) > most {
		text = string(characters[:most-1]) + "…"
	}
	return text
}
