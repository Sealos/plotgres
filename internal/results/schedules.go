package results

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/jobs"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	// minInterval is the shortest one, in minutes.
	minInterval = 5
	// lateAfter is how much later than planned a run can start before its result counts as
	// late. Instances look for schedules once a minute.
	lateAfter = 2 * time.Minute
)

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/questions/{id}/schedule", Access: server.SignedIn, Handler: s.handler(s.show)},
		{Method: http.MethodPut, Path: "/api/questions/{id}/schedule", Access: server.Editor, Handler: http.HandlerFunc(s.put)},
		{Method: http.MethodDelete, Path: "/api/questions/{id}/schedule", Access: server.Editor, Handler: s.handler(s.delete)},
	}
}

func (s *Service) handler(answer func(*http.Request, string) (*body, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := access.PathID(r, "id")
		var b *body
		if err == nil {
			b, err = answer(r, id)
		}
		switch {
		case err != nil:
			server.WriteFailure(w, r, s.logger, err)
		case b == nil:
			w.WriteHeader(http.StatusNoContent)
		default:
			server.WriteJSON(w, http.StatusOK, b)
		}
	})
}

// body is the schedule of a question. Everything is null without one, except for why there
// cannot be one.
type body struct {
	Schedule  *jobs.Schedule `json:"schedule"`
	Owner     *jobs.Owner    `json:"owner"`
	NextRunAt *time.Time     `json:"next_run_at"`
	Paused    *jobs.Pause    `json:"paused"`
	LastRun   *jobs.LastRun  `json:"last_run"`
	Result    *resultBody    `json:"result"`
	// Refusal is for those who may make a schedule.
	Refusal *string `json:"refusal"`
}

type resultBody struct {
	At       time.Time `json:"at"`
	Old      bool      `json:"old"`
	RowCount int64     `json:"row_count"`
}

func (s *Service) show(r *http.Request, id string) (*body, error) {
	var b *body
	err := store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) {
		b, err = s.describe(r.Context(), tx, id)
		return err
	})
	return b, err
}

// describe returns what the current user may know of the schedule of a question.
func (s *Service) describe(ctx context.Context, tx pgx.Tx, id string) (*body, error) {
	user := server.CurrentUser(ctx)
	q, level, err := questions.Open(ctx, tx, user, id)
	if err != nil {
		return nil, err
	}
	mayEdit := user.Role != server.RoleViewer && level.Allows(q.Kind.Editing())
	source, scheduled, refused, err := sourceOf(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	b, allowed := &body{}, refused == nil
	if mayEdit {
		if refused == nil {
			refused = missingValue(q)
		}
		if refused != nil {
			b.Refusal = &refused.Message
		}
	}
	if !scheduled {
		return b, nil
	}
	scheduleID, err := scheduleOf(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	state, err := jobs.Find(ctx, tx, scheduleID)
	if err != nil {
		return nil, err
	}
	b.Schedule, b.Owner, b.NextRunAt, b.Paused, b.LastRun = &state.Schedule, &state.Owner, &state.NextRunAt, state.Paused, state.LastRun
	if b.LastRun != nil && !mayEdit && user.ID != state.Owner.ID {
		b.LastRun.Error = nil
	}
	// Whoever may not see what the question reads does not get its rows, and not their number either.
	if allowed && (q.Definition == nil || builder.CheckSources(*q.Definition) == nil) {
		if periods := q.Periods(); len(periods) > 0 {
			now, err := s.calendars.Of(ctx, tx, q.Connection.ID)
			if err != nil {
				return nil, err
			}
			source = source.AskedOn(now, periods)
		}
		stored, err := s.find(ctx, tx, *source)
		if err != nil {
			return nil, err
		}
		if stored != nil {
			b.Result = &resultBody{stored.At, stored.Old, stored.Summary.Rows}
		}
	}
	return b, nil
}

// missingValue refuses a question that cannot run with its default values.
func missingValue(q questions.Question) *server.APIError {
	refused := new(server.APIError)
	if _, err := parameters.Resolve(q.Parameters, nil); errors.As(err, &refused) {
		return server.Invalid("schedule_needs_defaults", "A schedule uses the default values of the parameters. Give each required parameter one first.")
	}
	return nil
}

// scheduleOf returns the schedule of a question, or "" if it has none.
func scheduleOf(ctx context.Context, db access.DB, questionID string) (string, error) {
	rows, _ := db.Query(ctx, "SELECT schedule_id::text FROM plotgres.question_schedules WHERE question_id = $1", questionID)
	id, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[string])
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("find the schedule of a question: %w", err)
	}
	return id, nil
}

// judge decides whether a result is old, and why.
func judge(ctx context.Context, db access.DB, r *Stored, scheduleID string) error {
	state, err := jobs.Find(ctx, db, scheduleID)
	if errors.Is(err, access.ErrNotFound) {
		return nil // Deleted since.
	}
	if err != nil {
		return err
	}
	r.ownerID = state.Owner.ID
	last := state.LastRun
	if last != nil && last.EndedAt == nil && last.Failures == 0 {
		// It says nothing yet, so what the one before it said still holds.
		if last, err = jobs.LastEnded(ctx, db, scheduleID); err != nil {
			return err
		}
	}
	failed := last != nil && last.Status != "succeeded" && (last.Failures > 0 || last.EndedAt != nil) && r.At.Before(last.ScheduledFor)
	switch {
	case failed && last.Error != nil:
		r.Old, r.Problem = true, *last.Error
	case failed, state.NextRunAt.Add(lateAfter).Before(r.now):
		r.Old, r.Problem = true, "The last run is late, or did not happen."
	default:
		return nil
	}
	switch {
	case state.Paused != nil:
		r.Problem = "The schedule is paused. " + state.Paused.Reason
	case !state.Owner.Active:
		r.Problem = "The owner of the schedule was deactivated. An administrator can give it to someone else."
	}
	return nil
}

// put creates the schedule of a question or changes it. Whoever does it becomes the owner,
// so nobody decides when something runs with the access of someone else.
func (s *Service) put(w http.ResponseWriter, r *http.Request) {
	var schedule jobs.Schedule
	if !server.ReadJSON(w, r, &schedule) {
		return
	}
	s.handler(func(r *http.Request, id string) (*body, error) { return s.save(r, id, schedule) }).ServeHTTP(w, r)
}

// Schedule is what somebody may know of the schedule of a question. Its fields are null without one.
type Schedule = body

// Get returns the schedule of a question. The identifier is canonical, see access.ParseID, here and below.
func (s *Service) Get(r *http.Request, id string) (Schedule, error) {
	b, err := s.show(r, id)
	if err != nil {
		return Schedule{}, err
	}
	return *b, nil
}

// Put creates or changes the schedule of a question for the person who sent the request. A token does not take the
// schedule of somebody else.
func (s *Service) Put(r *http.Request, id string, schedule jobs.Schedule) (Schedule, error) {
	if server.CurrentUser(r.Context()).IsService() {
		return Schedule{}, server.ErrPersonRequired("A schedule")
	}
	b, err := s.save(r, id, schedule)
	if err != nil {
		return Schedule{}, err
	}
	return *b, nil
}

var errOfSomebodyElse = &server.APIError{Status: http.StatusConflict, Code: "schedule_of_other",
	Message: "This question already has a schedule that belongs to someone else, and a token cannot take it over. If you change it in Plotgres, you become its owner."}

func (s *Service) save(r *http.Request, id string, schedule jobs.Schedule) (b *body, err error) {
	if schedule.Frequency == jobs.Interval {
		// The rest is checked by jobs.
		if err := server.CheckNumber("interval_minutes", schedule.IntervalMinutes, minInterval, 24*60); err != nil {
			return nil, err
		}
	}
	event := "schedule changed"
	err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx, err := s.recheck(tx, r)
		if err != nil {
			return err
		}
		user := server.CurrentUser(ctx)
		q, err := lockQuestion(ctx, tx, user, id)
		if err != nil {
			return err
		}
		_, _, refused, err := sourceOf(ctx, tx, id)
		if err != nil {
			return err
		}
		if refused == nil {
			refused = missingValue(q)
		}
		if refused != nil {
			return refused
		}
		// Others would see results as old as the schedule makes them.
		if err := library.KeepInside(ctx, tx, library.Question, id); err != nil {
			return err
		}
		scheduleID, err := scheduleOf(ctx, tx, id)
		if err != nil {
			return err
		}
		action, changes := audit.ScheduleChanged, []audit.Change(nil)
		if scheduleID == "" {
			if err := s.checkCount(ctx, tx, user); err != nil {
				return err
			}
			action, event = audit.ScheduleCreated, "schedule created"
			if scheduleID, err = jobs.Create(ctx, tx, kindName, user.ID, schedule); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, "INSERT INTO plotgres.question_schedules (schedule_id, question_id) VALUES ($1, $2)", scheduleID, id)
		} else {
			changes, err = s.change(ctx, tx, scheduleID, user, schedule)
		}
		if err != nil {
			return err
		}
		if err := s.audit(ctx, tx, action, scheduleID, q, changes...); err != nil {
			return err
		}
		b, err = s.describe(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("save a schedule: %w", err)
	}
	s.info(r, event, id)
	return b, nil
}

func (s *Service) change(ctx context.Context, tx pgx.Tx, id string, user server.User, schedule jobs.Schedule) ([]audit.Change, error) {
	if err := jobs.Change(ctx, tx, id, schedule); err != nil {
		return nil, err
	}
	state, err := jobs.Find(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	changes := []audit.Change{{Field: "schedule"}}
	if state.Owner.ID == user.ID {
		return changes, nil
	}
	if user.Token != nil {
		return nil, errOfSomebodyElse
	}
	if err := s.checkCount(ctx, tx, user); err != nil {
		return nil, err
	}
	return append(changes, audit.Changed("owner", state.Owner.Name, user.Name)), jobs.SetOwner(ctx, tx, id, user.ID)
}

// checkCount refuses one more schedule for someone who has as many as allowed. The lock
// makes other requests of this person wait. It is not that of their row, which recheck
// shares: two requests that both have it could not both get more.
func (s *Service) checkCount(ctx context.Context, tx pgx.Tx, user server.User) error {
	// Not jobs.LockCount, which has another key than the versions that were released.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('plotgres schedules of ' || $1::text, 0))", user.ID); err != nil {
		return fmt.Errorf("lock the schedules of a person: %w", err)
	}
	count, err := library.CountSchedules(ctx, tx, user, "plotgres.question_schedules")
	if err != nil {
		return fmt.Errorf("count the schedules of a person: %w", err)
	}
	if count >= s.limits.Schedules {
		return &server.APIError{Status: http.StatusConflict, Code: "too_many_schedules",
			Message: fmt.Sprintf("You already have %d scheduled questions, which is the limit. Remove a schedule first.", count)}
	}
	return nil
}

// delete also deletes the result: without a schedule, nothing is stored.
func (s *Service) delete(r *http.Request, id string) (*body, error) {
	err := store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx, err := s.recheck(tx, r)
		if err != nil {
			return err
		}
		q, err := lockQuestion(ctx, tx, server.CurrentUser(ctx), id)
		if err != nil {
			return err
		}
		scheduleID, err := scheduleOf(ctx, tx, id)
		if err != nil || scheduleID == "" {
			return err
		}
		if err := jobs.Delete(ctx, tx, scheduleID); err != nil {
			return err
		}
		if err := s.QuestionChanged(ctx, tx, id); err != nil {
			return err
		}
		return s.audit(ctx, tx, audit.ScheduleDeleted, scheduleID, q)
	})
	if err != nil {
		return nil, fmt.Errorf("delete a schedule: %w", err)
	}
	s.info(r, "schedule deleted", id)
	return nil, nil //nolint:nilnil // There is nothing left to show.
}

// QuestionDeleted deletes the schedule with a question. It belongs to the transaction of
// the deletion, before it. The results go with the question.
func (s *Service) QuestionDeleted(ctx context.Context, tx pgx.Tx, questionID string) error {
	scheduleID, err := scheduleOf(ctx, tx, questionID)
	if err != nil || scheduleID == "" {
		return err
	}
	return jobs.Delete(ctx, tx, scheduleID)
}

// QuestionArchived keeps the schedule for when the question comes back, but not its result.
func (s *Service) QuestionArchived(ctx context.Context, tx pgx.Tx, questionID string) error {
	scheduleID, err := scheduleOf(ctx, tx, questionID)
	if err != nil || scheduleID == "" {
		return err
	}
	if err := jobs.Suspend(ctx, tx, []string{scheduleID}); err != nil {
		return err
	}
	return s.QuestionChanged(ctx, tx, questionID)
}

// QuestionRestored starts the schedule again.
func (s *Service) QuestionRestored(ctx context.Context, tx pgx.Tx, questionID string) error {
	scheduleID, err := scheduleOf(ctx, tx, questionID)
	if err != nil || scheduleID == "" {
		return err
	}
	return jobs.Restore(ctx, tx, []string{scheduleID})
}

// lockQuestion returns a question whose schedule the user may change, which needs the same
// level as changing the question. Nobody else changes either until the transaction ends.
func lockQuestion(ctx context.Context, tx pgx.Tx, user server.User, id string) (questions.Question, error) {
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.questions WHERE id = $1 FOR UPDATE", id); err != nil {
		return questions.Question{}, fmt.Errorf("lock a question: %w", err)
	}
	q, level, err := questions.Open(ctx, tx, user, id)
	if err != nil {
		return q, err
	}
	return q, level.Check(q.Kind.Editing())
}

func (s *Service) audit(ctx context.Context, tx pgx.Tx, action audit.Action, scheduleID string, q questions.Question, changes ...audit.Change) error {
	return audit.Record(ctx, tx, audit.Event{
		Action: action, Actor: audit.CurrentUser(ctx), Target: audit.Schedule(scheduleID, q.Name),
		Connection: &audit.Named{ID: q.Connection.ID, Name: q.Connection.Name}, Changes: changes,
	})
}

func (s *Service) info(r *http.Request, event, questionID string) {
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, event, append(server.RequestAttrs(r.Context()),
		slog.String("actor_id", server.CurrentUser(r.Context()).ID), slog.String("question_id", questionID))...)
}
