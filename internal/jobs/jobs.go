// Package jobs runs work on schedules that are stored in the metadata database. It
// knows when, as whom and what happened. What a job does is up to its Kind.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/guard"
	"github.com/Sealos/plotgres/internal/retention"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// Kind is something that can be done on a schedule.
type Kind interface {
	// Name is stored with each schedule, such as question_result. It never changes.
	Name() string
	// Subjects tells administrators what schedules are about, such as a question, by the
	// identifier of the schedule.
	Subjects(ctx context.Context, db access.DB, scheduleIDs []string) (map[string]audit.Target, error)
	// Run does the work once. It checks what the owner may do now, limits its own time,
	// and must return soon after ctx ends. It can be called again for the same run, also
	// after it succeeded if that could not be recorded.
	//
	// A *Failure says what people are told and whether to try again. Any other error is
	// only logged, and tried again.
	Run(ctx context.Context, run *Run) error
}

// Recorder is a Kind with a history of its own. It hears of every run that ended without success,
// and of the times for which there was no run, so that none of them vanishes.
type Recorder interface {
	// Ended belongs to the transaction in which the run ends. The run can have recorded its end
	// itself. missed means that the next regular time came before it was done. A run without an ID
	// never started. reason is for people.
	Ended(ctx context.Context, tx pgx.Tx, run *Run, reason string, missed bool) error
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
	// Attempt is one more than how often the run failed or was lost before.
	Attempt int

	// claim counts how often an instance took the run, for whatever reason. Whoever has an
	// earlier one lost it.
	claim   int
	kind    Kind
	db      *pgxpool.Pool
	limits  limits
	claimed time.Time // of this computer, only to measure how long ago it was
	// call is what started the run, or nil in the background. failedBefore is whether the run before this one had no
	// success either, which is only known in a call.
	call         *Call
	failedBefore bool
	late         context.Context //nolint:containedctx // See Late.
}

// Late returns a context for what a job records about its own end after its time was over. It lasts a few seconds longer.
func (r *Run) Late() context.Context { return r.late }

// Save calls f in a transaction, unless the run belongs to someone else by now: to
// another instance, because this one seemed to be gone, or to another owner. Whatever a
// job stores goes through it. f must be short, because the run cannot be renewed
// meanwhile.
func (r *Run) Save(ctx context.Context, f func(pgx.Tx) error) error {
	return store.InTx(ctx, r.db, func(tx pgx.Tx) error {
		if err := r.hold(ctx, tx); err != nil {
			return err
		}
		return f(tx)
	})
}

// SaveLast is Save for a job that records its failures, so that it records only one that counts. If the run gets
// another attempt after this failure, which can be nil, it does not call f, and retried is true.
//
// If the time of a call ends meanwhile, it begins again with some more, so f can be called twice. Otherwise what was found in
// time would be lost because somebody held a lock. f must use the context that it gets, because that of the job is over then.
func (r *Run) SaveLast(ctx context.Context, failure *Failure, f func(context.Context, pgx.Tx) error) (retried bool, err error) {
	if retried, err = r.saveLast(ctx, failure, f); err != nil && errors.Is(context.Cause(ctx), ErrOutOfTime) {
		return r.saveLast(r.late, failure, f)
	}
	return retried, err
}

func (r *Run) saveLast(ctx context.Context, failure *Failure, f func(context.Context, pgx.Tx) error) (retried bool, err error) {
	err = r.Save(ctx, func(tx pgx.Tx) error {
		if failure != nil && !failure.Final {
			if again, err := r.willRetry(ctx, tx, failure); err != nil {
				return err
			} else if again {
				return errRetried
			}
		}
		return f(ctx, tx)
	})
	if errors.Is(err, errRetried) {
		return true, nil
	}
	return false, err
}

// willRetry reports whether the run gets another attempt if this one fails now, with an error
// that is not final.
func (r *Run) willRetry(ctx context.Context, tx pgx.Tx, failure error) (bool, error) {
	var next, now time.Time
	if err := tx.QueryRow(ctx, "SELECT next_run_at, now() FROM plotgres.schedules WHERE id = $1", r.ScheduleID).Scan(&next, &now); err != nil {
		return false, fmt.Errorf("find the next attempt: %w", err)
	}
	_, retry := r.nextAttempt(next, now, failure)
	return retry, nil
}

// nextAttempt returns when another attempt would start after a failure, and whether there is one. If the next
// regular time comes first, it is the next attempt.
//
// Between two calls nothing is tried, so the next regular time can always come before the last attempt, and nobody would
// hear of the failure. So in a call there is no other attempt if the run before failed too, or if calls are rare and the next
// one probably comes too late.
func (r *Run) nextAttempt(next, now time.Time, failure error) (time.Time, bool) {
	if r.call != nil {
		gap := r.call.Gap
		if r.failedBefore || gap >= rareCalls && !next.After(now.Add(gap+gap/10)) { // It can come a little later than expected.
			return time.Time{}, false
		}
	}
	again := now
	if !errors.Is(failure, ErrOutOfTime) { // After that, the next call can go on at once.
		again = now.Add(r.limits.delay << (r.Attempt - 1))
	}
	return again, r.Attempt < r.limits.attempts && again.Before(next)
}

var (
	errLost     = errors.New("the run was taken over, or its schedule was deleted")
	errOwner    = errors.New("the owner of the schedule is someone else, or may do something else now")
	errStopping = errors.New("the server is stopping")
	errRetried  = errors.New("there will be another attempt")

	// ErrNotBegun is for a job whose time was over before its work began. The run is then given back, and that is no attempt.
	ErrNotBegun = errors.New("the job had not begun")
	// ErrOutOfTime is why a job ends when the time of a call is over. It counts as a failure, because a job that needs
	// longer would otherwise begin again with each call.
	ErrOutOfTime = &Failure{Message: "It took longer than one call for due work can last. An administrator can set PLOTGRES_CRON_SECONDS higher."}
)

// rareCalls is the time between two calls from which on a failure is told rather than tried again, if the next call comes too
// late. In the background, all attempts together take a quarter of an hour.
const rareCalls = time.Hour

// hold keeps others away from the run until the transaction ends. It returns errLost
// or errOwner if this attempt may not go on.
func (r *Run) hold(ctx context.Context, tx pgx.Tx) error {
	if _, err := lock(ctx, tx, r.ScheduleID); errors.Is(err, access.ErrNotFound) {
		return errLost
	} else if err != nil {
		return err
	}
	// The lock keeps a deactivation from being committed before what is saved.
	var allowed bool
	err := tx.QueryRow(ctx, `
		SELECT u.active AND s.owner_id = r.owner_id AND u.role = $3 AND u.email = $4
		FROM plotgres.schedule_runs r
		JOIN plotgres.schedules s ON s.id = r.schedule_id
		JOIN plotgres.users u ON u.id = s.owner_id
		WHERE r.id = $1 AND r.claims = $2 AND r.status = 'running'
		FOR SHARE OF u`, r.ID, r.claim, r.Owner.Role, r.Owner.Email).Scan(&allowed)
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
	workers      int           // of each instance
	attempts     int           // of each run, and how often in a row a schedule can be lost
	delay        time.Duration // before the second attempt. It doubles each time.
	// stop is for everything together when the server stops: the jobs end, and their runs
	// are given back. It is part of the 8 seconds that requests get at the same time, and
	// Docker ends a container after 10.
	stop time.Duration
}

var defaults = limits{
	poll: time.Minute, lease: 2 * time.Minute, renew: 30 * time.Second, workers: 4, attempts: 5, delay: time.Minute, stop: 5 * time.Second,
}

const recordTimeout = 10 * time.Second

// Service runs the jobs, and shows them to administrators.
type Service struct {
	db           *pgxpool.Pool
	logger       *slog.Logger
	checkSession access.CheckSession
	kinds        map[string]Kind
	names        []string
	// bounded are the kinds that leave workers to the others.
	bounded map[string]*bound
	// inTurn are the kinds whose owners take turns.
	inTurn []string
	limits limits
	// DueWork is who runs what is due. It is set before anything else happens, and only for what administrators are told.
	DueWork config.DueWorkMode
	// ended wakes the loop, because the schedule of the job can be due again.
	ended chan struct{}
	// places has one element for each job that runs on this instance, or is about to, and turn one while somebody claims.
	// Several calls of WorkDue share them, so that the limits are those of the instance.
	places, turn chan struct{}
	makePlaces   sync.Once
}

// New returns a Service for these kinds of jobs. Every instance can run it.
func New(db *pgxpool.Pool, logger *slog.Logger, checkSession access.CheckSession, kinds ...Kind) *Service {
	s := &Service{db: db, logger: logger, checkSession: checkSession, kinds: map[string]Kind{}, bounded: map[string]*bound{}, inTurn: []string{}, limits: defaults, ended: make(chan struct{}, 1), turn: make(chan struct{}, 1)}
	for _, kind := range kinds {
		s.kinds[kind.Name()] = kind
		s.names = append(s.names, kind.Name())
	}
	return s
}

// bound is how many jobs of a kind run on an instance, and how many may.
type bound struct {
	running atomic.Int64
	most    func(workers int) int
}

// KeepToHalf lets jobs of a kind have at most half of the workers of an instance, so that many
// of them cannot hold up the other kinds. It must be called before Work.
func (s *Service) KeepToHalf(kind string) {
	s.bounded[kind] = &bound{most: func(workers int) int { return max(1, workers/2) }}
}

// KeepToOne lets only one job of a kind run on an instance, because each takes long. Their owners
// take turns: whoever had one least recently is next, so nobody waits for all the jobs of someone
// else. It must be called before Work.
func (s *Service) KeepToOne(kind string) {
	s.bounded[kind] = &bound{most: func(int) int { return 1 }}
	s.inTurn = append(s.inTurn, kind)
}

// free returns the kinds of which another job may start.
func (s *Service) free() []string {
	return slices.DeleteFunc(slices.Clone(s.names), func(name string) bool {
		b := s.bounded[name]
		return b != nil && b.running.Load() >= int64(b.most(s.limits.workers))
	})
}

// count changes how many jobs of a kind run.
func (s *Service) count(kind string, change int64) {
	if b := s.bounded[kind]; b != nil {
		b.running.Add(change)
	}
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
func (s *Service) Work(ctx context.Context) { _, _ = s.work(ctx, ctx, nil) }

// Ended counts how runs ended.
type Ended struct{ Succeeded, Failed, Interrupted int }

// Call is somebody's call for what is due.
type Call struct {
	At time.Time
	// Gap is the time since the call before, or 0 if it is not known.
	Gap time.Duration
}

// WorkDue runs what is due until nothing is left. It starts no run after begin ends. Those that still run when ctx ends are
// given back, as when the server stops, and the next call goes on with them. If ctx reached its deadline, that is a failed
// attempt.
//
// Only what was due at the time of the call counts. Otherwise a schedule whose next time comes in the meantime would run twice.
func (s *Service) WorkDue(begin, ctx context.Context, call Call) (Ended, error) {
	return s.work(begin, ctx, &call)
}

// Now returns the time of the database, by which schedules run.
func (s *Service) Now(ctx context.Context) (now time.Time, err error) {
	if err := s.db.QueryRow(ctx, "SELECT now()").Scan(&now); err != nil {
		return now, fmt.Errorf("read the time: %w", err)
	}
	return now, nil
}

// CountDue returns how many schedules could run now.
func (s *Service) CountDue(ctx context.Context) (int, error) { return s.countDue(ctx, nil) }

// countDue counts the schedules that were due at a time, or are now.
func (s *Service) countDue(ctx context.Context, at *time.Time) (count int, err error) {
	if err := s.db.QueryRow(ctx, "SELECT count(*)"+waiting+" AND s.due_at <= coalesce($2, now())", s.names, at).Scan(&count); err != nil {
		return 0, fmt.Errorf("count the schedules that are due: %w", err)
	}
	return count, nil
}

// work runs jobs until begin ends. In a call, it runs only what was due then, and ends when nothing of that is left.
func (s *Service) work(begin, ctx context.Context, call *Call) (ended Ended, err error) {
	if len(s.kinds) == 0 {
		return ended, nil
	}
	s.makePlaces.Do(func() { s.places = make(chan struct{}, s.limits.workers) })
	// What must not be cut off by the end of ctx has until this one ends.
	late, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	defer context.AfterFunc(ctx, func() { time.AfterFunc(s.limits.stop, cancel) })()

	var (
		running sync.WaitGroup
		mu      sync.Mutex // Protects ended.
	)
	var problem error
	failing := false
	for begin.Err() == nil {
		select {
		case s.places <- struct{}{}:
		case <-begin.Done():
			continue
		}
		// One after the other, because a kind can have fewer places, and only the claim tells of which kind the run is.
		select {
		case s.turn <- struct{}{}:
		case <-begin.Done():
			<-s.places
			continue
		}
		kinds := s.free()
		// Otherwise nobody would know of a run whose claim is committed just when ctx ends.
		run, wait, err := s.claimDue(late, call)
		if run != nil {
			s.count(run.kind.Name(), 1)
		}
		<-s.turn
		if run != nil {
			kind := run.kind.Name()
			running.Go(guard.Of(ctx).Wrap(func() {
				status := s.execute(ctx, late, run)
				s.count(kind, -1)
				mu.Lock()
				ended.add(status)
				mu.Unlock()
				<-s.places
				select {
				case s.ended <- struct{}{}:
				default:
				}
			}))
			continue
		}
		<-s.places
		if call != nil {
			// Something can still be due of a kind that has no place now.
			left := 0
			if err == nil && len(kinds) < len(s.names) {
				left, err = s.countDue(late, &call.At)
			}
			if err != nil || left == 0 {
				problem = err
				break
			}
		}
		if err != nil {
			wait = s.limits.poll
			if ctx.Err() == nil && !failing { // Once, not every time.
				s.logger.LogAttrs(ctx, slog.LevelError, "schedules could not be read", slog.Any("error", err))
			}
		}
		failing = err != nil
		if call != nil {
			wait = min(wait, time.Second) // Another call can take the sign that a job ended.
		}
		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
		case <-s.ended:
		case <-begin.Done():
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
	case <-late.Done():
		s.logger.Warn("jobs did not stop in time")
	}
	mu.Lock()
	defer mu.Unlock()
	return ended, problem
}

func (e *Ended) add(status string) {
	switch status {
	case "succeeded":
		e.Succeeded++
	case "interrupted":
		e.Interrupted++
	default:
		e.Failed++
	}
}

// waiting selects the schedules that need an instance at due_at. They are neither paused nor suspended, and
// the owner is active, or there is a run to end because the owner is not. $1 is the kinds that
// this version knows and that have a free worker.
const waiting = `
	FROM plotgres.schedules s JOIN plotgres.users u ON u.id = s.owner_id
	WHERE s.kind = ANY ($1) AND s.paused_at IS NULL AND s.suspended_at IS NULL AND (u.active OR EXISTS (SELECT FROM plotgres.schedule_runs r WHERE r.schedule_id = s.id AND r.ended_at IS NULL))`

// claim takes the run that has been due longest, or that of the owner whose turn it is. Without
// one, it returns how long to wait. Every time comes from the database, because the clocks of
// instances differ.
func (s *Service) claim(ctx context.Context) (run *Run, wait time.Duration, err error) {
	return s.claimDue(ctx, nil)
}

// claimDue is claim for a call, or for the background if that is nil.
func (s *Service) claimDue(ctx context.Context, call *Call) (run *Run, wait time.Duration, err error) {
	ctx, cancel := context.WithTimeout(ctx, recordTimeout)
	defer cancel()
	var at *time.Time
	if call != nil {
		at = &call.At
	}
	for run == nil && wait == 0 && err == nil {
		claimed := time.Now()
		err = store.InTx(ctx, s.db, func(tx pgx.Tx) (err error) {
			if run, wait, err = s.claimNext(ctx, tx, at); err != nil || run == nil || call == nil {
				return err
			}
			run.call = call
			run.failedBefore, err = run.followsFailure(ctx, tx)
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

// followsFailure reports whether the run before this one failed, or was replaced after it had.
func (r *Run) followsFailure(ctx context.Context, tx pgx.Tx) (failed bool, err error) {
	err = tx.QueryRow(ctx, `
		SELECT coalesce((SELECT status IN ('failed', 'replaced') AND failures > 0 FROM plotgres.schedule_runs
			WHERE schedule_id = $1 AND id <> $2 ORDER BY started_at DESC, scheduled_for DESC LIMIT 1), false)`, r.ScheduleID, r.ID).Scan(&failed)
	if err != nil {
		return false, fmt.Errorf("find the run before: %w", err)
	}
	return failed, nil
}

// claimNext returns neither a run nor a time if it only ended a run. The schedule is
// then due again at its next regular time, which can be now.
func (s *Service) claimNext(ctx context.Context, tx pgx.Tx, at *time.Time) (*Run, time.Duration, error) {
	kinds := s.free()
	var (
		run       = &Run{db: s.db, limits: s.limits}
		schedule  Schedule
		kind      string
		active    bool
		next, now time.Time
		stood     bool // still, when it should have run
	)
	// Whoever gets a schedule changes due_at. An instance that saw the old one skips the
	// row while it is locked, and sees that it is not due any more afterwards.
	//
	// Kinds whose owners take turns come first. They have one worker at most, so the others wait
	// for them no longer than otherwise.
	err := tx.QueryRow(ctx, `
		SELECT s.id::text, s.kind, s.next_run_at, now(), s.updated_at > s.next_run_at, u.id::text, u.email, u.name, u.role, u.active, `+scheduleColumns+waiting+`
			AND s.due_at <= coalesce($3, now())
		ORDER BY s.kind = ANY ($2) DESC,
			CASE WHEN s.kind = ANY ($2) THEN (SELECT max(o.claimed_at) FROM plotgres.schedules o WHERE o.owner_id = s.owner_id AND o.kind = s.kind) END NULLS FIRST,
			s.due_at, s.id LIMIT 1 FOR UPDATE OF s SKIP LOCKED`, kinds, s.inTurn, at).
		Scan(append([]any{&run.ScheduleID, &kind, &next, &now, &stood, &run.Owner.ID, &run.Owner.Email, &run.Owner.Name, &run.Owner.Role, &active},
			schedule.fields()...)...)
	if errors.Is(err, pgx.ErrNoRows) {
		wait, err := s.untilDue(ctx, tx, kinds)
		return nil, wait, err
	}
	if err != nil {
		return nil, 0, fmt.Errorf("claim a schedule: %w", err)
	}
	run.kind = s.kinds[kind]

	var (
		status   string
		failures int
		problem  *string
	)
	err = tx.QueryRow(ctx, `
		SELECT id::text, status, failures, scheduled_for, error FROM plotgres.schedule_runs WHERE schedule_id = $1 AND ended_at IS NULL`,
		run.ScheduleID).Scan(&run.ID, &status, &failures, &run.ScheduledFor, &problem)
	if errors.Is(err, pgx.ErrNoRows) {
		if next, err = s.begin(ctx, tx, run, &schedule, next, now, stood); err == nil {
			err = s.lease(ctx, tx, run, next)
		}
		return run, 0, err
	}
	if err != nil {
		return nil, 0, fmt.Errorf("find the open run: %w", err)
	}

	paused := false
	if status == "running" { // Its instance is gone.
		failures++
		// Counted for the schedule, because each regular time starts a new run.
		err = tx.QueryRow(ctx, `
			UPDATE plotgres.schedules SET losses = losses + 1, paused_at = CASE WHEN losses + 1 >= $2 THEN now() END
			WHERE id = $1 RETURNING paused_at IS NOT NULL`, run.ScheduleID, s.limits.attempts).Scan(&paused)
		if err != nil {
			return nil, 0, fmt.Errorf("count a lost run: %w", err)
		}
		if paused {
			s.logger.LogAttrs(ctx, slog.LevelError, "a schedule was paused because Plotgres stopped each time while it ran", run.attrs(kind)...)
		}
		text := "Plotgres lost track of this run, because it stopped or could not reach its own database."
		problem = &text
	}
	run.Attempt = failures + 1
	end := func(status, reason string) (*Run, time.Duration, error) {
		whole := reason
		if problem == nil {
			problem = &reason
		} else {
			whole = *problem + " " + reason
		}
		if err := run.ended(ctx, tx, whole, status == "replaced"); err != nil {
			return nil, 0, err
		}
		s.logger.LogAttrs(ctx, slog.LevelWarn, "a run was ended", append(run.attrs(kind), slog.String("status", status), slog.String("reason", reason))...)
		return nil, 0, record(ctx, tx, run, outcome{status, failures, problem, false}, next)
	}
	switch {
	case !active:
		problem = nil
		return end("canceled", "The owner was deactivated.")
	case paused, failures >= s.limits.attempts:
		return end("failed", "It is not tried again.")
	case !next.After(now):
		return end("replaced", "The next regular time came first.")
	}
	err = tx.QueryRow(ctx, `
		UPDATE plotgres.schedule_runs SET status = 'running', claims = claims + 1, failures = $2, owner_id = $3, error = NULL
		WHERE id = $1 RETURNING claims`, run.ID, failures, run.Owner.ID).Scan(&run.claim)
	if err != nil {
		return nil, 0, fmt.Errorf("claim a run: %w", err)
	}
	return run, 0, s.lease(ctx, tx, run, next)
}

// ended tells a kind with a history of its own about the end of a run.
func (r *Run) ended(ctx context.Context, tx pgx.Tx, reason string, missed bool) error {
	recorder, ok := r.kind.(Recorder)
	if !ok {
		return nil
	}
	if err := recorder.Ended(ctx, tx, r, reason, missed); err != nil {
		return fmt.Errorf("record the end of a run: %w", err)
	}
	return nil
}

// begin starts a new run, for the latest regular time that has come. Those before it are
// missed. stood is whether the schedule was paused or changed after the first of them. It returns
// the next one.
func (s *Service) begin(ctx context.Context, tx pgx.Tx, run *Run, schedule *Schedule, planned, now time.Time, stood bool) (next time.Time, err error) {
	latest, next, missed, err := schedule.around(ctx, tx, planned, now)
	if errors.Is(err, errInvalidTimeZone) {
		// It was valid when it was saved. The others must not wait for this one.
		s.logger.LogAttrs(ctx, slog.LevelError, "the time zone of a schedule is unknown, so its next run is in 24 hours",
			slog.String("schedule_id", run.ScheduleID), slog.String("time_zone", schedule.TimeZone))
		latest, next, missed = planned, now.Add(24*time.Hour), 0
	} else if err != nil {
		return time.Time{}, err
	}
	if missed > 0 {
		reason := "The next time came before it could start. Plotgres was busy or had stopped, or the owner was deactivated."
		if stood {
			reason = "It was paused at that time, or had another owner, or what it is about was in the archive."
		}
		if missed > 1 {
			reason = fmt.Sprintf("%d times in a row were missed. ", missed) + reason
			if schedule.IsByDay() && now.Sub(planned) > 60*24*time.Hour { // See around.
				reason = "At least " + reason
			}
		}
		if err := (&Run{ScheduleID: run.ScheduleID, Owner: run.Owner, ScheduledFor: planned, kind: run.kind}).ended(ctx, tx, reason, true); err != nil {
			return time.Time{}, err
		}
	}
	run.ScheduledFor, run.Attempt, run.claim = latest, 1, 1
	err = tx.QueryRow(ctx, `
		INSERT INTO plotgres.schedule_runs (schedule_id, owner_id, scheduled_for) VALUES ($1, $2, $3) RETURNING id::text`,
		run.ScheduleID, run.Owner.ID, latest).Scan(&run.ID)
	if err != nil {
		return time.Time{}, fmt.Errorf("start a run: %w", err)
	}
	return next, nil
}

// lease keeps the other instances away from the schedule for a while.
func (s *Service) lease(ctx context.Context, tx pgx.Tx, run *Run, next time.Time) error {
	_, err := tx.Exec(ctx, "UPDATE plotgres.schedules SET next_run_at = $2, due_at = now() + $3::interval, claimed_at = now() WHERE id = $1",
		run.ScheduleID, next, s.limits.lease)
	if err != nil {
		return fmt.Errorf("lease a schedule: %w", err)
	}
	return nil
}

// untilDue returns how long nothing has to be done for these kinds. The end of a job wakes the
// loop, so the others are not forgotten.
func (s *Service) untilDue(ctx context.Context, tx pgx.Tx, kinds []string) (time.Duration, error) {
	var seconds *float64
	if err := tx.QueryRow(ctx, "SELECT extract(epoch FROM min(s.due_at) - now())::float8"+waiting, kinds).Scan(&seconds); err != nil {
		return 0, fmt.Errorf("find the next schedule: %w", err)
	}
	if seconds == nil || *seconds > s.limits.poll.Seconds() {
		return s.limits.poll, nil
	}
	// One that is due already is being claimed by another instance.
	return max(time.Duration(*seconds*float64(time.Second)), min(time.Second, s.limits.poll)), nil
}

// outcome is how an attempt ended.
type outcome struct {
	status   string
	failures int
	// problem is what people see, or nil.
	problem *string
	// survived is whether the attempt ended by itself, so the job did not stop Plotgres.
	survived bool
}

// record stores an outcome, and when an instance has to look at the schedule again. The
// caller has locked the schedule.
func record(ctx context.Context, tx pgx.Tx, run *Run, o outcome, due time.Time) error {
	_, err := tx.Exec(ctx, `
		UPDATE plotgres.schedule_runs
		SET status = $2::text, failures = $3, error = $4, ended_at = CASE WHEN $2::text <> 'waiting' THEN now() END WHERE id = $1`,
		run.ID, o.status, o.failures, o.problem)
	if err == nil {
		_, err = tx.Exec(ctx, "UPDATE plotgres.schedules SET due_at = $2, losses = CASE WHEN $3 THEN 0 ELSE losses END WHERE id = $1",
			run.ScheduleID, due, o.survived)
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

// execute runs a job until server ends, and keeps the run while it does. It has until
// late to record the outcome. It returns succeeded, failed or interrupted.
func (s *Service) execute(server, late context.Context, run *Run) string {
	// Stopping the server ends the job with a cause of its own.
	ctx, cancel := context.WithCancelCause(late)
	defer cancel(nil)
	stop := func() {
		if run.isOutOfTime(server) {
			cancel(ErrOutOfTime)
			return
		}
		cancel(errStopping)
	}
	defer context.AfterFunc(server, stop)()
	if server.Err() != nil {
		stop()
	}
	run.late = late

	var renewing sync.WaitGroup
	renewing.Go(guard.Of(ctx).Wrap(func() { s.renew(ctx, run, cancel) }))
	// Once more, because the instance may have slept since the claim.
	err := s.extend(ctx, run, recordTimeout)
	began := err == nil && ctx.Err() == nil
	if began {
		err = call(ctx, run)
	} else if err == nil {
		err = context.Cause(ctx)
	}
	// A run that could not be renewed counts as failed. The job itself can be the reason.
	cause := context.Cause(ctx)
	interrupted := server.Err() != nil || errors.Is(cause, errStopping) || errors.Is(cause, errOwner)
	cancel(nil)
	renewing.Wait()
	// The claim can end after the time of the call. That says nothing about the job.
	outOfTime := began && err != nil && !errors.Is(err, ErrNotBegun) && run.isOutOfTime(server) && !errors.Is(cause, errOwner)
	if outOfTime && !errors.As(err, new(*Failure)) {
		err = ErrOutOfTime
	}
	s.finish(late, run, err, interrupted && !outOfTime)
	switch {
	case err == nil:
		return "succeeded"
	case interrupted:
		return "interrupted"
	}
	return "failed"
}

// isOutOfTime reports whether the job had to end because the time of a call was over. Then neither the server stops nor
// did the caller hang up.
func (r *Run) isOutOfTime(server context.Context) bool {
	return r.call != nil && errors.Is(server.Err(), context.DeadlineExceeded)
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
	ctx, cancel := context.WithTimeout(ctx, recordTimeout)
	defer cancel()
	attrs := run.attrs(run.kind.Name())
	var status string
	err := store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		failures := run.Attempt - 1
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
			return record(ctx, tx, run, outcome{status, failures, nil, true}, next)
		}
		if interrupted || held != nil {
			// Whoever claims it next sees who the owner is by then.
			status = "waiting"
			return record(ctx, tx, run, outcome{status, failures, nil, false}, now)
		}
		text, due := message(failure), next
		status = "failed"
		if again, retry := run.nextAttempt(next, now, failure); retry && !final(failure) {
			status, due = "waiting", again
		} else if !next.After(now) {
			// The job takes longer than its interval. It fails with pauses all the same.
			due = now.Add(s.limits.delay)
		}
		if status == "failed" {
			if err := run.ended(ctx, tx, text, false); err != nil {
				return err
			}
		}
		return record(ctx, tx, run, outcome{status, run.Attempt, &text, true}, due)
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
	text := "Something went wrong. An administrator can find the details in the server log."
	if failure := new(Failure); errors.As(err, &failure) && failure.Message != "" {
		text = failure.Message
	}
	if characters := []rune(text); len(characters) > most {
		text = string(characters[:most-1]) + "…"
	}
	return text
}
