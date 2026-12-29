package jobs

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

// Frequency is how a schedule repeats.
type Frequency string

// The values are the ones stored in the metadata database.
const (
	// Interval counts elapsed time from when the schedule was saved, so it does not
	// know days, time zones or daylight saving.
	Interval Frequency = "interval"
	Daily    Frequency = "daily"
	Weekly   Frequency = "weekly"
	Monthly  Frequency = "monthly"
)

const maxIntervalMinutes = 24 * 60

// Schedule says when a job runs. It is also the form in which the API has it.
type Schedule struct {
	Frequency Frequency `json:"frequency"`
	// IntervalMinutes is only for Interval, and everything below for the others.
	IntervalMinutes int `json:"interval_minutes,omitempty"`
	// Time is the time of day in TimeZone, such as 08:30. When the clocks go forward
	// and skip it, the job runs as much later. When they go back and it comes twice,
	// the job runs once.
	Time string `json:"time,omitempty"`
	// Weekdays are for Weekly, from 1 for Monday to 7 for Sunday.
	Weekdays []int `json:"weekdays,omitempty"`
	// MonthDay is for Monthly. A shorter month has the job on its last day.
	MonthDay int    `json:"month_day,omitempty"`
	TimeZone string `json:"time_zone,omitempty"`
}

// IsByDay reports whether the times are a day or more apart by the calendar, where a day can
// have 23 hours.
func (s *Schedule) IsByDay() bool { return s.Frequency != Interval }

// Same reports whether two schedules have the same times. Both must have been stored, or be
// valid.
func (s *Schedule) Same(other *Schedule) bool {
	return s.Frequency == other.Frequency && s.IntervalMinutes == other.IntervalMinutes && s.Time == other.Time &&
		slices.Equal(s.Weekdays, other.Weekdays) && s.MonthDay == other.MonthDay && s.TimeZone == other.TimeZone
}

var (
	timeOfDay = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

	errInvalidTimeZone = server.Invalid("invalid_time_zone", "Enter a time zone that PostgreSQL knows, for example UTC or Europe/Rome.")
)

// normalize validates the schedule, except for the name of the time zone, which only
// PostgreSQL knows.
func (s *Schedule) normalize() error {
	if !slices.Contains([]Frequency{Interval, Daily, Weekly, Monthly}, s.Frequency) {
		return server.Invalid("invalid_frequency", "The frequency must be interval, daily, weekly or monthly.")
	}
	if (s.Frequency != Interval && s.IntervalMinutes != 0) || (s.Frequency == Interval && (s.Time != "" || s.TimeZone != "")) ||
		(s.Frequency != Weekly && len(s.Weekdays) != 0) || (s.Frequency != Monthly && s.MonthDay != 0) {
		return server.Invalid("invalid_schedule", "The schedule has a field that does not belong to its frequency.")
	}
	if len(s.Weekdays) == 0 {
		s.Weekdays = nil // An empty list would not be null in the database.
	}
	if s.Frequency == Interval {
		return server.CheckNumber("interval_minutes", s.IntervalMinutes, 1, maxIntervalMinutes)
	}
	if !timeOfDay.MatchString(s.Time) {
		return server.Invalid("invalid_time", "Write the time as 08:30.")
	}
	if server.CheckLine("time_zone", s.TimeZone, 1, 100) != nil {
		return errInvalidTimeZone
	}
	switch s.Frequency {
	case Weekly:
		s.Weekdays = slices.Clone(s.Weekdays)
		slices.Sort(s.Weekdays)
		s.Weekdays = slices.Compact(s.Weekdays)
		if len(s.Weekdays) == 0 || s.Weekdays[0] < 1 || s.Weekdays[len(s.Weekdays)-1] > 7 {
			return server.Invalid("invalid_weekdays", "Choose at least one day, from 1 for Monday to 7 for Sunday.")
		}
	case Monthly:
		return server.CheckNumber("month_day", s.MonthDay, 1, 31)
	case Interval, Daily:
	}
	return nil
}

// columns are the values of scheduleColumns. Fields of other frequencies are null.
func (s *Schedule) columns() []any {
	return []any{s.Frequency, orNull(s.IntervalMinutes), orNull(s.Time), s.Weekdays, orNull(s.MonthDay), orNull(s.TimeZone)}
}

func orNull[T comparable](value T) *T {
	if value == *new(T) {
		return nil
	}
	return &value
}

// scheduleColumns are read into the targets of fields.
const scheduleColumns = `s.frequency, coalesce(s.interval_minutes, 0), coalesce(to_char(s.time_of_day, 'HH24:MI'), ''), s.weekdays,
	coalesce(s.month_day, 0), coalesce(s.time_zone, '')`

func (s *Schedule) fields() []any {
	return []any{&s.Frequency, &s.IntervalMinutes, &s.Time, &s.Weekdays, &s.MonthDay, &s.TimeZone}
}

// around returns the last time of the schedule until now, the first one after it, and how many
// came before the last one since planned. planned is one of its times that has come, from which an
// interval counts. Of a calendar, at most two months are counted.
//
// PostgreSQL turns the time of day into a point in time, because all instances then
// agree on the rules of the time zones. It takes a time that is skipped as if the
// clocks had not changed, and of a repeated one only the second.
func (s *Schedule) around(ctx context.Context, tx pgx.Tx, planned, now time.Time) (last, next time.Time, missed int, err error) {
	if s.Frequency == Interval {
		step := time.Duration(s.IntervalMinutes) * time.Minute
		missed := max(now.Sub(planned), 0) / step
		last = planned.Add(missed * step)
		return last, last.Add(step), int(missed), nil
	}
	// The setting, unlike AT TIME ZONE, does not take CET for an abbreviation without
	// daylight saving. Rolling back restores it, also after an error.
	savepoint, err := tx.Begin(ctx)
	if err != nil {
		return time.Time{}, time.Time{}, 0, fmt.Errorf("set the time zone: %w", err)
	}
	defer func() {
		if rollback := savepoint.Rollback(ctx); rollback != nil && err == nil {
			err = fmt.Errorf("restore the time zone: %w", rollback)
		}
	}()
	_, err = savepoint.Exec(ctx, "SELECT set_config('TimeZone', $1, true)", s.TimeZone)
	if invalid := new(pgconn.PgError); errors.As(err, &invalid) && invalid.Code == "22023" { // invalid_parameter_value
		return time.Time{}, time.Time{}, 0, errInvalidTimeZone
	}
	if err != nil {
		return time.Time{}, time.Time{}, 0, fmt.Errorf("set the time zone: %w", err)
	}
	// Two months in each direction always have the time, whatever the frequency.
	err = savepoint.QueryRow(ctx, `
		SELECT max(at) FILTER (WHERE at <= $1), min(at) FILTER (WHERE at > $1), greatest(count(*) FILTER (WHERE at >= $5 AND at <= $1) - 1, 0)
		FROM (SELECT day, (day + $2::time)::timestamptz AS at
			FROM (SELECT $1::timestamptz::date + n AS day FROM generate_series(-62, 62) n) days) times
		WHERE ($3::integer[] IS NULL OR extract(isodow FROM day)::integer = ANY ($3))
			AND ($4::integer IS NULL OR extract(day FROM day)::integer =
				least($4, extract(day FROM date_trunc('month', day::timestamp) + interval '1 month - 1 day')::integer))`,
		now, s.Time, s.Weekdays, orNull(s.MonthDay), planned).Scan(&last, &next, &missed)
	if err != nil {
		return time.Time{}, time.Time{}, 0, fmt.Errorf("find the next time: %w", err)
	}
	if last.Before(planned) { // The rules of the time zone changed.
		last = planned
	}
	return last, next, missed, nil
}

// first returns the first time of a schedule that is saved now.
func (s *Schedule) first(ctx context.Context, tx pgx.Tx) (time.Time, error) {
	if err := s.normalize(); err != nil {
		return time.Time{}, err
	}
	var now time.Time
	if err := tx.QueryRow(ctx, "SELECT now()").Scan(&now); err != nil {
		return time.Time{}, fmt.Errorf("read the time: %w", err)
	}
	if s.TimeZone != "" {
		// PostgreSQL also takes UTC+2, which means two hours behind UTC.
		var known bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM pg_timezone_names WHERE name = $1)", s.TimeZone).Scan(&known); err != nil {
			return time.Time{}, fmt.Errorf("check the time zone: %w", err)
		}
		if !known {
			return time.Time{}, errInvalidTimeZone
		}
	}
	_, next, _, err := s.around(ctx, tx, now, now)
	return next, err
}

type offKey struct{}

// WhereNothingRuns is for the requests to an installation that never runs a schedule. None can be made, changed or resumed
// then, because whoever did it would wait for something that never comes. It is in the context, so that every way to a
// schedule is covered: the app, the API, files, the MCP server and the import.
func WhereNothingRuns(ctx context.Context) context.Context {
	return context.WithValue(ctx, offKey{}, true)
}

// RefuseIfOff returns an error for people if ctx is one of WhereNothingRuns. Whoever changes what a schedule is about, but not
// the schedule, has to call it. The functions of this package do so themselves.
func RefuseIfOff(ctx context.Context) error {
	if ctx.Value(offKey{}) != nil {
		return server.Invalid("due_work_off", "This Plotgres does not run anything on a schedule, so there can be no schedules, alerts or reports. "+
			"Whoever runs the server decides that with PLOTGRES_DUE_WORK.")
	}
	return nil
}

// Create stores a schedule for a kind of job, and returns its identifier. The caller
// stores what the job is about in the same transaction, in a table that refers to
// plotgres.schedules with ON DELETE CASCADE, and checks the access of the owner. An
// APIError says what is wrong with the schedule.
//
// Instances look for new schedules once a minute.
func Create(ctx context.Context, tx pgx.Tx, kind, ownerID string, schedule Schedule) (id string, err error) {
	if err := RefuseIfOff(ctx); err != nil {
		return "", err
	}
	next, err := schedule.first(ctx, tx)
	if err != nil {
		return "", err
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO plotgres.schedules (frequency, interval_minutes, time_of_day, weekdays, month_day, time_zone, kind, owner_id, next_run_at, due_at)
		VALUES ($1, $2, $3::text::time, $4, $5, $6, $7, $8, $9, $9) RETURNING id::text`,
		append(schedule.columns(), kind, ownerID, next)...).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("create a schedule: %w", err)
	}
	return id, nil
}

// LockCount is for whoever counts the schedules of a kind that a person has, before adding one. Other requests
// of this person that ask the same wait until the transaction ends. The lock is not that of their row, which
// access.Recheck shares: two requests that both have it could not both get more.
func LockCount(ctx context.Context, tx pgx.Tx, kind, ownerID string) error {
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('plotgres ' || $1::text || 's of ' || $2::text, 0))", kind, ownerID); err != nil {
		return fmt.Errorf("lock the schedules of a person: %w", err)
	}
	return nil
}

// Change replaces when a job runs. A run in progress goes on. A schedule that was paused
// because the job crashed starts again, but not one that an administrator paused.
func Change(ctx context.Context, tx pgx.Tx, id string, schedule Schedule) error {
	if err := RefuseIfOff(ctx); err != nil {
		return err
	}
	// Locked first, so that the end of a run does not come between.
	if _, err := lock(ctx, tx, id); err != nil {
		return err
	}
	next, err := schedule.first(ctx, tx)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE plotgres.schedules s
		SET frequency = $1, interval_minutes = $2, time_of_day = $3::text::time, weekdays = $4, month_day = $5, time_zone = $6,
			next_run_at = $8, updated_at = now(), losses = 0,
			paused_at = CASE WHEN losses = 0 THEN paused_at END,
			due_at = CASE (SELECT status FROM plotgres.schedule_runs r WHERE r.schedule_id = s.id AND r.ended_at IS NULL)
				WHEN 'running' THEN due_at WHEN 'waiting' THEN least(due_at, $8) ELSE $8 END
		WHERE id = $7`, append(schedule.columns(), id, next)...)
	if err != nil {
		return fmt.Errorf("change a schedule: %w", err)
	}
	return nil
}

// SetOwner gives a schedule to someone else, whose access the job has from then on. The
// caller decides who may do that, and makes sure that the new owner is active.
func SetOwner(ctx context.Context, tx pgx.Tx, id, ownerID string) error {
	if _, err := lock(ctx, tx, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE plotgres.schedules SET owner_id = $2, updated_at = now() WHERE id = $1", id, ownerID); err != nil {
		return fmt.Errorf("set the owner of a schedule: %w", err)
	}
	return nil
}

// PauseOwn keeps a schedule from running until its owner or an administrator resumes it. A
// run in progress goes on. The caller has checked that the owner asks. It returns false if the
// schedule is paused already.
func PauseOwn(ctx context.Context, tx pgx.Tx, id string) (bool, error) {
	return pauseOwn(ctx, tx, id, `
		UPDATE plotgres.schedules SET losses = 0, paused_at = now(), paused_by_owner = true, updated_at = now()
		WHERE id = $1 AND paused_at IS NULL`)
}

// ResumeOwn starts a schedule again that its owner paused, or that was paused because the job
// crashed. It returns ErrPausedByAdministrator if an administrator did.
func ResumeOwn(ctx context.Context, tx pgx.Tx, id string) (bool, error) {
	if err := RefuseIfOff(ctx); err != nil {
		return false, err
	}
	changed, err := pauseOwn(ctx, tx, id, `
		UPDATE plotgres.schedules SET losses = 0, paused_at = NULL, paused_by_owner = false, updated_at = now()
		WHERE id = $1 AND paused_at IS NOT NULL AND (paused_by_owner OR losses > 0)`)
	if err != nil || changed {
		return changed, err
	}
	var paused bool
	if err := tx.QueryRow(ctx, "SELECT paused_at IS NOT NULL FROM plotgres.schedules WHERE id = $1", id).Scan(&paused); err != nil {
		return false, fmt.Errorf("find a pause: %w", err)
	}
	if paused {
		return false, ErrPausedByAdministrator
	}
	return false, nil
}

// ErrPausedByAdministrator is for owners who want to start a schedule again.
var ErrPausedByAdministrator = &server.APIError{Status: http.StatusConflict, Code: "paused_by_administrator",
	Message: "An administrator paused this. Only an administrator can start it again."}

func pauseOwn(ctx context.Context, tx pgx.Tx, id, sql string) (bool, error) {
	if _, err := lock(ctx, tx, id); err != nil {
		return false, err
	}
	tag, err := tx.Exec(ctx, sql, id)
	if err != nil {
		return false, fmt.Errorf("pause or resume a schedule: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// Suspend keeps schedules from running while what they are about is in the archive, and Restore ends that.
// A run in progress goes on, and cannot save anything that needs what it is about. Neither changes whether
// a schedule is paused. If it is overdue afterwards, it runs soon.
func Suspend(ctx context.Context, tx pgx.Tx, ids []string) error {
	return suspend(ctx, tx, ids, "now()")
}

// Restore is the opposite of Suspend.
func Restore(ctx context.Context, tx pgx.Tx, ids []string) error {
	return suspend(ctx, tx, ids, "NULL")
}

func suspend(ctx context.Context, tx pgx.Tx, ids []string, at string) error {
	if _, err := tx.Exec(ctx, "UPDATE plotgres.schedules SET suspended_at = "+at+", updated_at = now() WHERE id = ANY ($1)", ids); err != nil {
		return fmt.Errorf("suspend or restore schedules: %w", err)
	}
	return nil
}

// Delete removes schedules with their runs, and what refers to them. A run in progress is
// told to stop within half a minute, and cannot save anything any more.
func Delete(ctx context.Context, tx pgx.Tx, ids ...string) error {
	for _, id := range ids {
		if _, err := tx.Exec(ctx, "DELETE FROM plotgres.schedules WHERE id = $1", id); err != nil {
			return fmt.Errorf("delete a schedule: %w", err)
		}
	}
	return nil
}

// lock makes everyone else who changes a schedule or its runs wait. Everything locks
// the schedule first, so the statements after it see what the others did.
func lock(ctx context.Context, tx pgx.Tx, id string) (ownerID string, err error) {
	err = tx.QueryRow(ctx, "SELECT owner_id::text FROM plotgres.schedules WHERE id = $1 FOR UPDATE", id).Scan(&ownerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", access.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("lock a schedule: %w", err)
	}
	return ownerID, nil
}
