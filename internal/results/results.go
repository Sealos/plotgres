// Package results runs saved questions on schedules and stores their results, so that
// everyone who may run a question can see its last answer at once.
//
// A result is stored for a question with the default values of its parameters. It is about
// one version of what the question asks and of where its connection leads, and is deleted
// with them. Whoever shows one checks the access of the person, as for a run.
package results

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/calendar"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/retention"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
)

// Limits bound what is stored.
type Limits struct {
	Bytes      int64 // of one result, as it is stored
	TotalBytes int64 // of all results. The oldest are deleted first.
	Schedules  int   // of one person
}

// Service stores the results and manages the schedules of questions.
type Service struct {
	db      *pgxpool.Pool
	logger  *slog.Logger
	recheck access.Recheck
	keys    *secret.Keyring
	limits  Limits
	// calendars say what periods mean, for whoever looks at a schedule.
	calendars *calendar.Source
}

// New returns a Service.
func New(db *pgxpool.Pool, logger *slog.Logger, recheck access.Recheck, keys *secret.Keyring, limits Limits, calendars *calendar.Source) *Service {
	return &Service{db, logger, recheck, keys, limits, calendars}
}

// Retention returns how long results are kept.
func Retention(days int) []retention.Rule {
	return []retention.Rule{
		{Name: "stored results", Table: "plotgres.question_results", Time: "started_at", Days: days},
		// No query takes longer than a day, so these are of instances that are gone.
		{Name: "incomplete results", Table: "plotgres.question_results", Time: "started_at", Where: "completed_at IS NULL", Days: 2},
	}
}

// Source is what a result is about: one version of a question on one version of its
// connection.
type Source struct {
	QuestionID    string
	queryVersion  int
	connectionID  string
	sourceVersion int
	// at is when it was read, and so before the query ran.
	at time.Time
	// periods are those that the question asks for, and calendar is what they mean now. Without a
	// period, the result does not depend on the day.
	periods  []string
	calendar parameters.Calendar
}

// AskedOn adds the day for which the periods of a question are asked, see questions.Question.Periods.
// It must be the calendar with which the question runs.
func (s Source) AskedOn(calendar parameters.Calendar, periods []string) *Source {
	s.periods, s.calendar = periods, calendar
	return &s
}

// askedOn is the day to store with a result, or nil if it does not matter.
func (s Source) askedOn() *time.Time {
	if len(s.periods) == 0 {
		return nil
	}
	return &s.calendar.Today
}

// means reports whether the periods meant the same on another day.
func (s Source) means(day *time.Time) bool {
	if len(s.periods) == 0 {
		return true
	}
	if day == nil {
		return false
	}
	then := parameters.Calendar{Today: *day, FirstWeekday: s.calendar.FirstWeekday}
	return !slices.ContainsFunc(s.periods, func(value string) bool {
		now, _ := parameters.PeriodBounds(value, s.calendar)
		before, _ := parameters.PeriodBounds(value, then)
		return now != before
	})
}

// refusal is why the results of a question cannot be stored.
var (
	errIdentity = server.Invalid("schedule_identity",
		"This connection tells the database who runs a query, so each person can get other rows. A stored result would show everyone the same ones.")
	errForbidden = server.Invalid("stored_results_forbidden", "An administrator does not allow stored results for this connection.")
)

// SourceOf returns what to store a result of this question for, or nil if it has no schedule
// or its connection does not allow it. db must be the snapshot from which the question
// itself is read, so that both are the same version.
func (s *Service) SourceOf(ctx context.Context, db access.DB, questionID string) (*Source, error) {
	batch := &pgx.Batch{}
	source := s.QueueSource(batch, questionID)
	if err := db.SendBatch(ctx, batch).Close(); err != nil {
		return nil, fmt.Errorf("find what a result is about: %w", err)
	}
	return source()
}

// QueueSource is SourceOf in a batch. The function that it returns is for after the batch.
func (s *Service) QueueSource(batch *pgx.Batch, questionID string) func() (*Source, error) {
	of := queueSource(batch, questionID)
	return func() (*Source, error) {
		source, scheduled, refused, err := of()
		if err != nil || !scheduled || refused != nil {
			return nil, err
		}
		return source, nil
	}
}

// sourceOf also tells whether the question has a schedule, and why it may not have one.
func sourceOf(ctx context.Context, db access.DB, questionID string) (source *Source, scheduled bool, refused *server.APIError, err error) {
	batch := &pgx.Batch{}
	of := queueSource(batch, questionID)
	if err := db.SendBatch(ctx, batch).Close(); err != nil {
		return nil, false, nil, fmt.Errorf("find what a result is about: %w", err)
	}
	return of()
}

func queueSource(batch *pgx.Batch, questionID string) func() (source *Source, scheduled bool, refused *server.APIError, err error) {
	var exposed, forbidden, scheduled, found bool
	source := &Source{QuestionID: questionID}
	batch.Queue(`
		SELECT q.query_version, c.id::text, c.source_version, now(), c.expose_user_identity, c.forbid_stored_results,
			EXISTS (SELECT FROM plotgres.question_schedules s WHERE s.question_id = q.id)
		FROM plotgres.questions q JOIN plotgres.connections c ON c.id = q.connection_id
		WHERE q.id = $1 AND q.archived_at IS NULL`, questionID).Query(func(rows pgx.Rows) error {
		_, err := pgx.ForEachRow(rows, []any{&source.queryVersion, &source.connectionID, &source.sourceVersion, &source.at,
			&exposed, &forbidden, &scheduled}, func() error {
			found = true
			return nil
		})
		return err
	})
	return func() (*Source, bool, *server.APIError, error) {
		switch {
		case !found:
			return nil, false, nil, access.ErrNotFound
		case exposed:
			return source, scheduled, errIdentity, nil
		case forbidden:
			return source, scheduled, errForbidden, nil
		}
		return source, scheduled, nil, nil
	}
}

// Stored is a result that can be shown. Read has its rows.
type Stored struct {
	// At is when its query started. The data is not older.
	At      time.Time
	Summary query.Summary
	// Old is whether a newer result should be there by now.
	Old bool
	// Problem is why it is not. Not everyone may see it, see MaySeeProblem.
	Problem string
	ownerID string
	now     time.Time

	id     string
	pieces *secret.Pieces
	db     *pgxpool.Pool
}

// ID names this result, and no other one of the same question.
func (r *Stored) ID() string { return r.id }

// MaySeeProblem reports whether someone may learn why a result is old: the owner of the
// schedule, administrators, and whoever may edit the question.
func (r *Stored) MaySeeProblem(user server.User, mayEdit bool) bool {
	return mayEdit || user.ID == r.ownerID || user.Role == server.RoleAdministrator
}

// Find returns the stored result for a source, or nil if there is none that can be read, or if a
// period means other days now: "last 7 days" of yesterday is no answer today.
func (s *Service) Find(ctx context.Context, source Source) (*Stored, error) {
	return s.find(ctx, s.db, source)
}

func (s *Service) find(ctx context.Context, db access.DB, source Source) (*Stored, error) {
	var (
		r          = &Stored{db: s.db}
		keyID      string
		scheduleID string
		duration   float64
		askedOn    *time.Time
	)
	rows, _ := db.Query(ctx, `
		SELECT r.id::text, r.key_id, r.started_at, now(), r.row_count, r.duration_ms, coalesce(r.truncation, ''), r.has_gaps, s.schedule_id::text, r.asked_on
		FROM plotgres.question_results r JOIN plotgres.question_schedules s ON s.question_id = r.question_id
		WHERE r.question_id = $1 AND r.completed_at IS NOT NULL AND r.query_version = $2 AND r.connection_id = $3 AND r.source_version = $4`,
		source.QuestionID, source.queryVersion, source.connectionID, source.sourceVersion)
	tag, err := pgx.ForEachRow(rows, []any{&r.id, &keyID, &r.At, &r.now, &r.Summary.Rows, &duration, &r.Summary.Truncation, &r.Summary.HasGaps, &scheduleID, &askedOn},
		func() error { return nil }) // There is at most one.
	if err != nil {
		return nil, fmt.Errorf("find a stored result: %w", err)
	}
	if tag.RowsAffected() == 0 || !source.means(askedOn) {
		return nil, nil //nolint:nilnil // There is none, which is not an error.
	}
	r.Summary.Duration = fromMilliseconds(duration)
	r.pieces, err = s.keys.OpenPieces(keyID, source.purpose(r.id))
	if err != nil {
		// The next run replaces it.
		s.logger.LogAttrs(ctx, slog.LevelWarn, "a stored result cannot be read", slog.String("question_id", source.QuestionID), slog.Any("error", err))
		return nil, nil //nolint:nilnil // As above.
	}
	return r, judge(ctx, db, r, scheduleID)
}

// purpose says what a result belongs to, for its key. Everything has a fixed length or no
// spaces.
func (s Source) purpose(resultID string) string {
	return fmt.Sprintf("plotgres stored result 1 %s question %s %d connection %s %d", resultID, s.QuestionID, s.queryVersion, s.connectionID, s.sourceVersion)
}

// QuestionChanged deletes the result of a question that asks something else now. It
// belongs to the transaction of the change.
func (s *Service) QuestionChanged(ctx context.Context, tx pgx.Tx, questionID string) error {
	return deleteResults(ctx, tx, "question_id", questionID)
}

// ConnectionChanged is the same for all questions of a connection that can lead to other
// data now, or whose results may not be stored any more.
func (s *Service) ConnectionChanged(ctx context.Context, tx pgx.Tx, connectionID string) error {
	return deleteResults(ctx, tx, "connection_id", connectionID)
}

// deleteResults also deletes those that still arrive.
func deleteResults(ctx context.Context, tx pgx.Tx, column, id string) error {
	if _, err := tx.Exec(ctx, "DELETE FROM plotgres.question_results WHERE "+column+" = $1", id); err != nil {
		return fmt.Errorf("delete stored results: %w", err)
	}
	return nil
}

// fromMilliseconds rounds to the microseconds that were stored. Most of them have no exact
// form in milliseconds, and would otherwise lose one.
func fromMilliseconds(ms float64) time.Duration {
	return time.Duration(math.Round(ms*1000)) * time.Microsecond
}
