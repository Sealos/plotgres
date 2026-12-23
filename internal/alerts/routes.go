package alerts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/jobs"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/recipients"
	"github.com/Sealos/plotgres/internal/results"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	// minMinutes is the shortest interval between checks, and the shortest pause between messages.
	minMinutes = 5
	maxPause   = 30 * 24 * 60 // minutes
	maxMute    = 366 * 24 * time.Hour
	pageSize   = 50
)

var (
	errIdentity = server.Invalid("alert_identity",
		"This connection tells the database who runs a query, so each person can get other rows. An alert would tell others what only its owner may see.")
	errPrivate = server.Invalid("alert_question_private",
		"This question is private to someone else, and only they can have alerts on it.")
	errDefaults = server.Invalid("alert_needs_defaults",
		"An alert uses the default values of the parameters. Give each required parameter one first.")
	errValue = server.Invalid("alert_value_forbidden",
		"An administrator does not allow stored results for this connection, so messages cannot have the value.")
)

// Routes returns the endpoints of this package. Administrators pause the alerts of others and
// give them to somebody else with the routes of the package jobs.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/alerts", Access: server.SignedIn, Handler: s.handler(s.listOwn)},
		{Method: http.MethodGet, Path: "/api/alerts/all", Access: server.Administrator, Handler: s.handler(s.listAll)},
		{Method: http.MethodGet, Path: "/api/questions/{id}/alerts", Access: server.SignedIn, Handler: s.handler(s.listForQuestion)},
		{Method: http.MethodPost, Path: "/api/questions/{id}/alerts", Access: server.SignedIn, Handler: s.saving(s.createAt)},
		{Method: http.MethodPost, Path: "/api/questions/{id}/alerts/test", Access: server.SignedIn, Handler: http.HandlerFunc(s.try)},
		{Method: http.MethodGet, Path: "/api/alerts/{id}", Access: server.SignedIn, Handler: s.handler(s.get)},
		{Method: http.MethodPut, Path: "/api/alerts/{id}", Access: server.SignedIn, Handler: s.saving(s.update)},
		{Method: http.MethodDelete, Path: "/api/alerts/{id}", Access: server.SignedIn, Handler: s.handler(s.delete)},
		{Method: http.MethodPost, Path: "/api/alerts/{id}/mute", Access: server.SignedIn, Handler: http.HandlerFunc(s.mute)},
		{Method: http.MethodPost, Path: "/api/alerts/{id}/pause", Access: server.SignedIn, Handler: s.handler(s.pause)},
		{Method: http.MethodPost, Path: "/api/alerts/{id}/resume", Access: server.SignedIn, Handler: s.handler(s.resume)},
		{Method: http.MethodGet, Path: "/api/alerts/{id}/checks", Access: server.SignedIn, Handler: s.handler(s.listChecks)},
	}
}

func (s *Service) handler(answer func(*http.Request) (any, error)) http.Handler {
	return server.Answer(s.logger, answer)
}

// body is an alert as the API shows it to its owner and to administrators.
type body struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Question is nil if the user may not see it any more.
	Question     *questions.Named `json:"question"`
	Owner        jobs.Owner       `json:"owner"`
	Condition    Condition        `json:"condition"`
	Schedule     jobs.Schedule    `json:"schedule"`
	Repeat       repetition       `json:"repeat"`
	Include      inclusion        `json:"include"`
	Destinations []destination    `json:"destinations"`
	// Titles are what people read in place of the names of columns that are here, if they differ.
	Titles map[string]string `json:"titles"`
	// OldestBy is a column by which the first row was the oldest at the last check, or nil. Then
	// the latest one by it is probably meant.
	OldestBy *string `json:"oldest_by"`
	// FirstRowMeant is whether the owner wants the first row all the same.
	FirstRowMeant bool `json:"first_row_meant"`
	// State is nil before the first check of this condition.
	State      *State      `json:"state"`
	StateSince *time.Time  `json:"state_since"`
	MutedUntil *time.Time  `json:"muted_until"`
	Paused     *jobs.Pause `json:"paused"`
	NextRunAt  time.Time   `json:"next_run_at"`
	// LastCheck is that of this condition, or nil.
	LastCheck *checkBody `json:"last_check"`
}

type checkBody struct {
	ID        string    `json:"id"`
	CheckedAt time.Time `json:"checked_at"`
	State     State     `json:"state"`
	// Value is nil if there is none, or the user may not see it any more.
	Value *string `json:"value"`
	// Date is the one of the row with the value, for people. It is nil if the row has none.
	Date *string `json:"date"`
	// Problem is why there is no answer, or why the question failed.
	Problem  *string `json:"problem"`
	Notified bool    `json:"notified"`
	// Dropped is how many messages were not made, because the owner had as many as allowed.
	Dropped int `json:"dropped"`
}

// describe adds the schedules and the last checks to alerts, for the current user.
func (s *Service) describe(ctx context.Context, db access.DB, alerts []*alert) ([]body, error) {
	ids := make([]string, len(alerts))
	for i, a := range alerts {
		ids[i] = a.id
	}
	schedules, err := jobs.FindAll(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	levels, err := access.All(ctx, db, server.CurrentUser(ctx))
	if err != nil {
		return nil, err
	}
	rows, _ := db.Query(ctx, `
		SELECT a.id, k.id::text, k.checked_at, k.state, k.value, k.row_date, k.problem, k.notified, k.dropped, k.connection_id::text, c.forbid_stored_results
		FROM (SELECT schedule_id::text AS id, condition_since FROM plotgres.alerts WHERE schedule_id = ANY ($1::uuid[])) a, LATERAL (
			SELECT * FROM plotgres.alert_checks k WHERE k.alert_id = a.id::uuid AND k.checked_at >= a.condition_since ORDER BY checked_at DESC, id DESC LIMIT 1) k
		JOIN plotgres.connections c ON c.id = k.connection_id`, ids)
	var (
		id     string
		last   checkBody
		sealed []byte
		date   []byte
		from   origin
		checks = map[string]checkBody{}
	)
	byID := map[string]*alert{}
	for _, a := range alerts {
		byID[a.id] = a
	}
	_, err = pgx.ForEachRow(rows, []any{&id, &last.ID, &last.CheckedAt, &last.State, &sealed, &date, &last.Problem, &last.Notified, &last.Dropped, &from.connectionID, &from.forbidden}, func() error {
		check := last
		if byID[id].showsValue(server.CurrentUser(ctx), levels, from) {
			check.Value, check.Date = s.shown(check.ID, sealed), textOrNil(s.openDate(check.ID, date))
		}
		checks[id] = check
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find the last checks: %w", err)
	}
	bodies := make([]body, 0, len(alerts))
	for _, a := range alerts {
		state, ok := schedules[a.id]
		if !ok {
			continue // Deleted since.
		}
		b := body{ID: a.id, Name: a.name, Owner: state.Owner, Condition: a.condition, Schedule: state.Schedule, Repeat: a.repeat, Include: a.include,
			Destinations: a.destinations, Titles: map[string]string{}, OldestBy: textOrNil(a.oldestBy), FirstRowMeant: a.firstRowMeant, State: a.state, StateSince: a.stateSince, MutedUntil: a.mutedUntil, Paused: state.Paused, NextRunAt: state.NextRunAt}
		for _, name := range []string{a.condition.Column, a.condition.LatestBy, a.oldestBy} {
			if title := a.titles[name]; title != "" {
				b.Titles[name] = title
			}
		}
		if a.showsQuestion(server.CurrentUser(ctx), levels) {
			b.Question = &questions.Named{ID: a.questionID, Name: a.questionName}
		}
		if last, ok := checks[a.id]; ok {
			b.LastCheck = &last
		}
		bodies = append(bodies, b)
	}
	return bodies, nil
}

// shown returns nil if there is no value.
func (s *Service) shown(checkID string, sealed []byte) *string {
	return textOrNil(s.openValue(checkID, sealed))
}

func textOrNil(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

type listBody struct {
	Alerts []body `json:"alerts"`
}

func (s *Service) listWhere(r *http.Request, condition string, args ...any) (any, error) {
	var b listBody
	err := store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) error {
		found, err := list(r.Context(), tx, condition, args...)
		if err != nil {
			return err
		}
		b.Alerts, err = s.describe(r.Context(), tx, found)
		return err
	})
	return b, err
}

func (s *Service) listOwn(r *http.Request) (any, error) {
	return s.listWhere(r, "s.owner_id = $1", server.CurrentUser(r.Context()).ID)
}

func (s *Service) listAll(r *http.Request) (any, error) { return s.listWhere(r, "true") }

// questionBody has what the form for a new alert needs too.
type questionBody struct {
	listBody
	// Refusal is why there cannot be an alert on this question.
	Refusal *string `json:"refusal"`
	// Channels has email if it is configured. The channels of Slack have a list of their own.
	Channels []string `json:"channels"`
	// MayIncludeValue is false if messages cannot have the value.
	MayIncludeValue bool `json:"may_include_value"`
}

// listForQuestion has the alerts of the user on a question, and those of everybody for
// administrators. Those of others are not for everyone who may open the question, because
// they have addresses.
func (s *Service) listForQuestion(r *http.Request) (any, error) {
	id, err := access.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	return s.onQuestion(r, id)
}

func (s *Service) onQuestion(r *http.Request, id string) (b questionBody, err error) {
	ctx := r.Context()
	b.Channels = []string{}
	if s.outbox.Has(delivery.Email) {
		b.Channels = append(b.Channels, delivery.Email)
	}
	err = store.InSnapshot(ctx, s.db, func(tx pgx.Tx) error {
		user := server.CurrentUser(ctx)
		q, _, err := questions.Open(ctx, tx, user, id)
		if err != nil {
			return err
		}
		identity, forbidden, err := settingsOf(ctx, tx, q.Connection.ID)
		if err != nil {
			return err
		}
		b.MayIncludeValue = !forbidden
		if refused := refusal(server.CurrentUser(ctx), q, identity); refused != nil {
			b.Refusal = &refused.Message
		}
		found, err := list(ctx, tx, "a.question_id = $1 AND (s.owner_id = $2 OR $3)", id, user.ID, user.Role == server.RoleAdministrator)
		if err != nil {
			return err
		}
		b.Alerts, err = s.describe(ctx, tx, found)
		return err
	})
	return b, err
}

// settingsOf returns what a connection allows for alerts.
func settingsOf(ctx context.Context, tx pgx.Tx, connectionID string) (identity, forbidden bool, err error) {
	err = tx.QueryRow(ctx, "SELECT expose_user_identity, forbid_stored_results FROM plotgres.connections WHERE id = $1", connectionID).Scan(&identity, &forbidden)
	if err != nil {
		return false, false, fmt.Errorf("find what a connection allows: %w", err)
	}
	return identity, forbidden, nil
}

// refusal is why a question cannot have alerts, or nil.
func refusal(user server.User, q questions.Question, identity bool) *server.APIError {
	if !library.MaySend(user.ID, q.FolderID, q.Owner.ID) { // An administrator can open it.
		return errPrivate
	}
	if identity {
		return errIdentity
	}
	if _, err := parameters.Resolve(q.Parameters, nil); errors.As(err, new(*server.APIError)) {
		return errDefaults
	}
	return nil
}

// input is an alert as its owner sends it.
type input struct {
	Name         string        `json:"name"`
	Condition    Condition     `json:"condition"`
	Schedule     jobs.Schedule `json:"schedule"`
	Repeat       repetition    `json:"repeat"`
	Include      inclusion     `json:"include"`
	Destinations []destination `json:"destinations"`
	// FirstRowMeant says that the first row is meant, also if it is the oldest one.
	FirstRowMeant bool `json:"first_row_meant"`
}

// validate checks everything that needs no database. The schedule is checked by jobs, except
// for the shortest interval.
func (s *Service) validate(ctx context.Context, in *input) error {
	in.Name = strings.TrimSpace(in.Name)
	if err := server.CheckLine("name", in.Name, 1, 200); err != nil {
		return err
	}
	if err := in.Condition.validate(); err != nil {
		return err
	}
	if in.Schedule.Frequency == jobs.Interval {
		if err := server.CheckNumber("interval_minutes", in.Schedule.IntervalMinutes, minMinutes, 24*60); err != nil {
			return err
		}
	}
	switch in.Repeat.Kind {
	case Once, EveryCheck:
		if in.Repeat.PauseMinutes != 0 {
			return server.Invalid("invalid_repeat", "Only after_pause has a pause.")
		}
	case AfterPause:
		if err := server.CheckNumber("pause_minutes", in.Repeat.PauseMinutes, minMinutes, maxPause); err != nil {
			return err
		}
	default:
		return server.Invalid("invalid_repeat", "The repeat must be once, every_check or after_pause.")
	}
	var err error
	in.Destinations, err = recipients.Check(ctx, s.outbox, in.Destinations, "An alert")
	return err
}

// saving reads and validates an alert before save stores it.
func (s *Service) saving(save func(*http.Request, *input) (any, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in input
		if !server.ReadJSON(w, r, &in) {
			return
		}
		s.handler(func(r *http.Request) (any, error) {
			if err := s.validate(r.Context(), &in); err != nil {
				return nil, err
			}
			return save(r, &in)
		}).ServeHTTP(w, r)
	})
}

func (s *Service) createAt(r *http.Request, in *input) (any, error) {
	questionID, err := access.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	b, err := s.create(r, questionID, in)
	if err != nil {
		return nil, err
	}
	return b, nil
}

func (s *Service) create(r *http.Request, questionID string, in *input) (b body, err error) {
	err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx, err := s.recheck(tx, r)
		if err != nil {
			return err
		}
		if err := s.checkQuestion(ctx, tx, questionID, in); err != nil {
			return err
		}
		user := server.CurrentUser(ctx)
		if err := s.checkCount(ctx, tx, user); err != nil {
			return err
		}
		id, err := jobs.Create(ctx, tx, kindName, user.ID, in.Schedule)
		if err != nil {
			return err
		}
		if err := write(ctx, tx, id, questionID, in); err != nil {
			return err
		}
		a, err := find(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := record(ctx, tx, audit.AlertCreated, a, audit.Changed("recipients", "", recipients.Text(a.destinations))); err != nil {
			return err
		}
		b, err = s.describeOne(ctx, tx, a)
		return err
	})
	if err != nil {
		return body{}, fmt.Errorf("create an alert: %w", err)
	}
	s.info(r, "alert created", b.ID)
	return b, nil
}

func (s *Service) describeOne(ctx context.Context, db access.DB, a *alert) (body, error) {
	bodies, err := s.describe(ctx, db, []*alert{a})
	if err != nil {
		return body{}, err
	}
	if len(bodies) == 0 {
		return body{}, access.ErrNotFound
	}
	return bodies[0], nil
}

// checkQuestion makes sure that the user may see the question, and that it can have this
// alert. It keeps the question from being deleted until the transaction ends.
func (s *Service) checkQuestion(ctx context.Context, tx pgx.Tx, id string, in *input) error {
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.questions WHERE id = $1 FOR SHARE", id); err != nil {
		return fmt.Errorf("lock a question: %w", err)
	}
	q, _, err := questions.Open(ctx, tx, server.CurrentUser(ctx), id)
	if err != nil {
		return err
	}
	identity, forbidden, err := settingsOf(ctx, tx, q.Connection.ID)
	if err != nil {
		return err
	}
	if refused := refusal(server.CurrentUser(ctx), q, identity); refused != nil {
		return refused
	}
	if forbidden && in.Include.Value {
		return errValue
	}
	return nil
}

// checkCount refuses one more alert for someone who has as many as allowed.
func (s *Service) checkCount(ctx context.Context, tx pgx.Tx, user server.User) error {
	if err := jobs.LockCount(ctx, tx, kindName, user.ID); err != nil {
		return err
	}
	count, err := library.CountSchedules(ctx, tx, user, "plotgres.alerts")
	if err != nil {
		return err
	}
	if count >= s.perUser {
		return &server.APIError{Status: http.StatusConflict, Code: "too_many_alerts",
			Message: fmt.Sprintf("You already have %d alerts, which is the limit. Delete one first.", count)}
	}
	return nil
}

// open returns an alert that the user may see: their own, or any for an administrator.
func open(ctx context.Context, db access.DB, id string) (a *alert, owner bool, err error) {
	user := server.CurrentUser(ctx)
	found, err := list(ctx, db, "a.schedule_id = $1 AND (s.owner_id = $2 OR $3)", id, user.ID, user.Role == server.RoleAdministrator)
	if err != nil {
		return nil, false, err
	}
	if len(found) == 0 {
		return nil, false, access.ErrNotFound
	}
	state, err := jobs.Find(ctx, db, id)
	return found[0], state.Owner.ID == user.ID, err
}

// errNotOwner is for administrators, because nobody else sees the alerts of others. Whoever
// changes an alert decides what is sent with the access of its owner.
var errNotOwner = &server.APIError{Status: http.StatusForbidden, Code: "forbidden",
	Message: "Only the owner can change an alert. Give it to yourself first."}

func (s *Service) get(r *http.Request) (any, error) {
	id, err := access.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	var b body
	err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) error {
		a, _, err := open(r.Context(), tx, id)
		if err != nil {
			return err
		}
		b, err = s.describeOne(r.Context(), tx, a)
		return err
	})
	return b, err
}

// change runs f for the alert in the path in a transaction, if the user may still change it.
// Nobody else changes it meanwhile, and no check of it is recorded.
func (s *Service) change(r *http.Request, event string, ownerOnly bool, f func(ctx context.Context, tx pgx.Tx, a *alert) error) error {
	id, err := access.PathID(r, "id")
	if err != nil {
		return err
	}
	err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx, err := s.recheck(tx, r)
		if err != nil {
			return err
		}
		if _, _, err := open(ctx, tx, id); err != nil {
			return err
		}
		// First the schedule, in the order of a check that is recorded.
		if _, err := tx.Exec(ctx, "SELECT FROM plotgres.schedules WHERE id = $1 FOR UPDATE", id); err != nil {
			return fmt.Errorf("lock a schedule: %w", err)
		}
		if _, err := tx.Exec(ctx, "SELECT FROM plotgres.alerts WHERE schedule_id = $1 FOR UPDATE", id); err != nil {
			return fmt.Errorf("lock an alert: %w", err)
		}
		a, owner, err := open(ctx, tx, id)
		if err != nil {
			return err
		}
		if ownerOnly && !owner {
			return errNotOwner
		}
		return f(ctx, tx, a)
	})
	if err != nil {
		return fmt.Errorf("%s: %w", event, err)
	}
	s.info(r, event, id)
	return nil
}

func (s *Service) update(r *http.Request, in *input) (any, error) {
	var b body
	err := s.change(r, "alert changed", true, func(ctx context.Context, tx pgx.Tx, before *alert) error {
		if err := s.checkQuestion(ctx, tx, before.questionID, in); err != nil {
			return err
		}
		old, err := jobs.Find(ctx, tx, before.id)
		if err != nil {
			return err
		}
		if err := write(ctx, tx, before.id, before.questionID, in); err != nil {
			return err
		}
		// An interval counts from when it is saved, so the same one goes on, unless it stands
		// still because the job crashed.
		if !old.Schedule.Same(&in.Schedule) || old.Paused != nil {
			if err := jobs.Change(ctx, tx, before.id, in.Schedule); err != nil {
				return err
			}
		}
		if !before.condition.same(&in.Condition) {
			if err := restart(ctx, tx, before.id); err != nil {
				return err
			}
		}
		after, err := find(ctx, tx, before.id)
		if err != nil {
			return err
		}
		if b, err = s.describeOne(ctx, tx, after); err != nil {
			return err
		}
		changes := changesOf(before, after, !old.Schedule.Same(&b.Schedule))
		if len(changes) == 0 {
			return nil
		}
		return record(ctx, tx, audit.AlertChanged, after, changes...)
	})
	if err != nil {
		return nil, err
	}
	return b, nil
}

// changesOf names what changed. The recipients are there with their values, because
// administrators want to know where data goes.
func changesOf(before, after *alert, schedule bool) []audit.Change {
	var changes []audit.Change
	for _, field := range []struct {
		name    string
		changed bool
	}{
		{"name", before.name != after.name}, {"condition", !before.condition.same(&after.condition)}, {"schedule", schedule},
		{"first_row", before.firstRowMeant != after.firstRowMeant && before.condition.same(&after.condition)}, {"repeat", before.repeat != after.repeat}, {"include", before.include != after.include},
	} {
		if field.changed {
			changes = append(changes, audit.Change{Field: field.name})
		}
	}
	if old, now := recipients.Text(before.destinations), recipients.Text(after.destinations); old != now {
		changes = append(changes, audit.Changed("recipients", old, now))
	}
	return changes
}

func (s *Service) delete(r *http.Request) (any, error) {
	return nil, s.change(r, "alert deleted", false, func(ctx context.Context, tx pgx.Tx, a *alert) error {
		if err := jobs.Delete(ctx, tx, a.id); err != nil {
			return err
		}
		return record(ctx, tx, audit.AlertDeleted, a)
	})
}

// mute keeps an alert from sending messages until a time, or ends that if it is null.
func (s *Service) mute(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Until *time.Time `json:"until"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	s.handler(func(r *http.Request) (any, error) {
		if in.Until != nil && (time.Until(*in.Until) <= 0 || time.Until(*in.Until) > maxMute) {
			return nil, server.Invalid("invalid_until", "Choose a time within the next year.")
		}
		action, event := audit.AlertMuted, "alert muted"
		if in.Until == nil {
			action, event = audit.AlertUnmuted, "alert unmuted"
		}
		return nil, s.change(r, event, true, func(ctx context.Context, tx pgx.Tx, a *alert) error {
			if in.Until == nil && a.mutedUntil == nil {
				return nil
			}
			if _, err := tx.Exec(ctx, "UPDATE plotgres.alerts SET muted_until = $2 WHERE schedule_id = $1", a.id, in.Until); err != nil {
				return fmt.Errorf("mute an alert: %w", err)
			}
			return record(ctx, tx, action, a)
		})
	}).ServeHTTP(w, r)
}

func (s *Service) pause(r *http.Request) (any, error) {
	return nil, s.change(r, "alert paused", true, func(ctx context.Context, tx pgx.Tx, a *alert) error {
		changed, err := jobs.PauseOwn(ctx, tx, a.id)
		if err != nil || !changed {
			return err
		}
		return record(ctx, tx, audit.AlertPaused, a)
	})
}

// resume checks soon if the alert is overdue.
func (s *Service) resume(r *http.Request) (any, error) {
	return nil, s.change(r, "alert resumed", true, func(ctx context.Context, tx pgx.Tx, a *alert) error {
		changed, err := jobs.ResumeOwn(ctx, tx, a.id)
		if err != nil || !changed {
			return err
		}
		return record(ctx, tx, audit.AlertResumed, a)
	})
}

// tryBody is what a condition gives now.
type tryBody struct {
	State   State   `json:"state"`
	Value   *string `json:"value"`
	Date    *string `json:"date"`
	Problem *string `json:"problem"`
	// Columns are the names of those that the result has, if there was one, and Fields the same
	// columns with their types.
	Columns []string `json:"columns"`
	Fields  []field  `json:"fields"`
	// OldestBy is that of an alert that reads the first row, whatever the condition is.
	OldestBy *string `json:"oldest_by"`
	// SeriesBy is the column of dates by which the result is a time series, or nil. Then a new alert
	// reads the latest row by it, unless somebody chooses another one.
	SeriesBy *string `json:"series_by"`
}

type field struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Title string `json:"title,omitempty"`
	// Period is what its dates were cut to.
	Period string `json:"period,omitempty"`
}

// try runs the question as the user and compares the result with a condition. It neither
// stores nor sends anything, except that the query is in the history.
func (s *Service) try(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Condition Condition `json:"condition"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	seen := observe(&in.Condition)
	found, err := func() (finding, error) {
		id, err := access.PathID(r, "id")
		if err != nil {
			return finding{}, err
		}
		// Before the condition, so that nobody learns whether a hidden question exists.
		err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) error {
			q, _, err := questions.Open(r.Context(), tx, server.CurrentUser(r.Context()), id)
			if err != nil {
				return err
			}
			identity, _, err := settingsOf(r.Context(), tx, q.Connection.ID)
			if err != nil {
				return err
			}
			if refused := refusal(server.CurrentUser(r.Context()), q, identity); refused != nil {
				return refused
			}
			return nil
		})
		if err != nil {
			return finding{}, err
		}
		if err := in.Condition.validate(); err != nil {
			return finding{}, err
		}
		summary, err := s.runner.RunForPerson(r, id, seen)
		if known := new(results.RunError); errors.As(err, &known) {
			if known.Canceled {
				return failed("%s", known.Message), nil
			}
			return in.Condition.judgeFailure(known), nil
		}
		if err != nil {
			return finding{}, err
		}
		return in.Condition.judge(seen, summary), nil
	}()
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	b := tryBody{State: found.state, Value: textOrNil(found.value), Date: textOrNil(found.date), Problem: textOrNil(found.problem),
		Columns: []string{}, Fields: []field{}, OldestBy: textOrNil(found.oldestBy), SeriesBy: textOrNil(seen.seriesBy())}
	if oldest := seen.oldest(); oldest != nil {
		b.OldestBy = &oldest.column.Name // For the form, where the row can still be chosen.
	}
	for _, column := range seen.columns {
		b.Columns, b.Fields = append(b.Columns, column.Name), append(b.Fields, field{column.Name, column.Type, column.Title, column.Period})
	}
	server.WriteJSON(w, http.StatusOK, b)
}

// historyBody is a check with the messages about it.
type historyBody struct {
	checkBody
	// Messages are deleted earlier than the check, after 30 days.
	Messages []recipients.Message `json:"messages"`
}

// listChecks answers with one page, newest first. The parameter before is the next_before
// of the previous page.
func (s *Service) listChecks(r *http.Request) (any, error) {
	id, err := access.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	args := []any{id}
	condition := "true"
	if value, last, found := server.ParseCursor(r); found {
		at, timeErr := time.Parse(time.RFC3339Nano, value)
		lastID, idErr := access.ParseID(last)
		if timeErr != nil || idErr != nil {
			return nil, server.ErrInvalidCursor
		}
		args, condition = append(args, at, lastID), "(k.checked_at, k.id) < ($2, $3)"
	}
	answer := struct {
		Checks     []*historyBody `json:"checks"`
		NextBefore *string        `json:"next_before"` // nil on the last page
	}{Checks: []*historyBody{}}
	err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx := r.Context()
		a, _, err := open(ctx, tx, id)
		if err != nil {
			return err
		}
		levels, err := access.All(ctx, tx, server.CurrentUser(ctx))
		if err != nil {
			return err
		}
		rows, _ := tx.Query(ctx, `
			SELECT k.id::text, k.checked_at, k.state, k.value, k.row_date, k.problem, k.notified, k.dropped, c.id::text, c.forbid_stored_results
			FROM plotgres.alert_checks k JOIN plotgres.connections c ON c.id = k.connection_id
			WHERE k.alert_id = $1 AND `+condition+` ORDER BY k.checked_at DESC, k.id DESC LIMIT `+fmt.Sprint(pageSize+1), args...)
		answer.Checks, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (*historyBody, error) {
			b, sealed, date, from := &historyBody{Messages: []recipients.Message{}}, []byte(nil), []byte(nil), origin{}
			err := row.Scan(&b.ID, &b.CheckedAt, &b.State, &sealed, &date, &b.Problem, &b.Notified, &b.Dropped, &from.connectionID, &from.forbidden)
			if a.showsValue(server.CurrentUser(ctx), levels, from) {
				b.Value, b.Date = s.shown(b.ID, sealed), textOrNil(s.openDate(b.ID, date))
			}
			return b, err
		})
		if err != nil {
			return fmt.Errorf("list checks: %w", err)
		}
		if len(answer.Checks) > pageSize {
			answer.Checks = answer.Checks[:pageSize]
			last := answer.Checks[pageSize-1]
			cursor := server.Cursor(last.CheckedAt.UTC().Format(time.RFC3339Nano), last.ID)
			answer.NextBefore = &cursor
		}
		return addMessages(ctx, tx, answer.Checks)
	})
	return answer, err
}

func addMessages(ctx context.Context, tx pgx.Tx, checks []*historyBody) error {
	ids := make([]string, len(checks))
	for i, b := range checks {
		ids[i] = b.ID
	}
	messages, err := recipients.Messages(ctx, tx, delivery.Alert, ids)
	for _, b := range checks {
		b.Messages = append(b.Messages, messages[b.ID]...)
	}
	return err
}

func record(ctx context.Context, tx pgx.Tx, action audit.Action, a *alert, changes ...audit.Change) error {
	return audit.Record(ctx, tx, audit.Event{
		Action: action, Actor: audit.CurrentUser(ctx), Target: audit.Alert(a.id, a.name),
		Connection: &audit.Named{ID: a.connectionID, Name: a.connectionName}, Changes: changes,
	})
}

func (s *Service) info(r *http.Request, event, id string) {
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, event, append(server.RequestAttrs(r.Context()),
		slog.String("actor_id", server.CurrentUser(r.Context()).ID), slog.String("alert_id", id))...)
}
