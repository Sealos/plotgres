package results

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/jobs"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// kindName is stored with each schedule.
const kindName = "question_result"

// Runner runs a saved question with its default values for a job, with the access that a
// person has now. It calls record with what the result is about, or nil if none may be
// stored, before the query runs. A *RunError says why it failed.
type Runner interface {
	RunForJob(ctx context.Context, user server.User, questionID string, record func(*Source) (query.Consumer, error)) (query.Summary, error)
}

// RunError is a question that failed, in words that everyone who sees it may read.
type RunError struct {
	Message string
	// Passing is whether another attempt can succeed although nobody changes anything.
	Passing bool
	// Database is whether the question itself failed: PostgreSQL returned an error for the
	// query or ended it after its time, or the data server cannot be reached. Without it,
	// the reason is Plotgres, for example one of its limits.
	Database bool
	// Canceled is whether a person ended it, which says nothing about the question.
	Canceled bool
	// TimedOut is whether the query took longer than its connection allows.
	TimedOut bool
	Err      error // can be nil
}

func (e *RunError) Error() string {
	if e.Err == nil {
		return e.Message
	}
	return e.Message + ": " + e.Err.Error()
}

// Unwrap returns the cause.
func (e *RunError) Unwrap() error { return e.Err }

// job is the kind of job that stores the result of a question.
type job struct {
	*Service
	runner Runner
}

// Job returns the kind of job for schedules of questions.
func (s *Service) Job(runner Runner) jobs.Kind { return job{s, runner} }

func (job) Name() string { return kindName }

func (job) Subjects(ctx context.Context, db access.DB, scheduleIDs []string) (map[string]audit.Target, error) {
	rows, _ := db.Query(ctx, `
		SELECT s.schedule_id::text, q.id::text, q.name
		FROM plotgres.question_schedules s JOIN plotgres.questions q ON q.id = s.question_id
		WHERE s.schedule_id = ANY ($1)`, scheduleIDs)
	subjects := map[string]audit.Target{}
	var id, questionID, name string
	_, err := pgx.ForEachRow(rows, []any{&id, &questionID, &name}, func() error {
		subjects[id] = *audit.Question(questionID, name)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find the questions of schedules: %w", err)
	}
	return subjects, nil
}

func (j job) Run(ctx context.Context, run *jobs.Run) error {
	var questionID string
	err := j.db.QueryRow(ctx, "SELECT question_id::text FROM plotgres.question_schedules WHERE schedule_id = $1", run.ScheduleID).Scan(&questionID)
	if errors.Is(err, pgx.ErrNoRows) {
		// An older version of Plotgres deleted the question, which knows no schedules.
		return store.InTx(ctx, j.db, func(tx pgx.Tx) error { return jobs.Delete(ctx, tx, run.ScheduleID) })
	}
	if err != nil {
		return fmt.Errorf("find the question of a schedule: %w", err)
	}

	var recorder *Recorder
	defer func() {
		if recorder != nil {
			recorder.Discard()
		}
	}()
	summary, err := j.runner.RunForJob(ctx, run.Owner, questionID, func(source *Source) (_ query.Consumer, err error) {
		if source == nil {
			_, _, refused, err := sourceOf(ctx, j.db, questionID)
			if refused != nil {
				err = &RunError{Message: refused.Message}
			}
			return nil, errors.Join(err, errOutdated)
		}
		recorder, err = j.Record(ctx, *source)
		return recorder, err
	})
	if recorder != nil && recorder.err != nil {
		err = recorder.err // The query only says that it was stopped.
	}
	if err == nil {
		err = run.Save(ctx, func(tx pgx.Tx) error {
			// What was read must not be stored for someone who lost the access meanwhile.
			if err := access.Require(ctx, tx, run.Owner, recorder.source.connectionID, access.View); err != nil {
				return err
			}
			if err := library.RequireQuestion(ctx, tx, run.Owner, questionID); err != nil {
				return err
			}
			return recorder.Complete(ctx, tx, summary)
		})
	}
	return j.failure(err)
}

// failure explains why there is no new result.
func (s *Service) failure(err error) error {
	known := new(RunError)
	switch {
	case err == nil:
		return nil
	case errors.As(err, &known):
		return &jobs.Failure{Message: known.Message, Final: !known.Passing, Err: known.Err}
	case errors.Is(err, errTooLarge):
		return &jobs.Failure{Message: fmt.Sprintf("The result needs more than %d MB, so it is not stored. Return fewer rows or columns, for example by summarizing them.",
			s.limits.Bytes/1_000_000), Final: true}
	case errors.Is(err, errOutdated):
		return &jobs.Failure{Message: "The question or its connection changed while the query ran."}
	case errors.Is(err, access.ErrNotFound):
		return &jobs.Failure{Message: "The owner of the schedule has no access to the question any more. Someone who has can save the schedule again.", Final: true}
	}
	return err
}
