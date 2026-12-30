package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/paging"
	"github.com/Sealos/plotgres/internal/server"
)

var newest = paging.Newest{At: "r.started_at", ID: "r.id"}

var (
	statuses = []string{"running", "waiting", "succeeded", "failed", "canceled", "replaced"}

	errInvalidOwner = server.Invalid("invalid_owner", "Choose a user who is active.")
)

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/schedules", Access: server.Administrator, Handler: http.HandlerFunc(s.listSchedules)},
		{Method: http.MethodPut, Path: "/api/schedules/{id}/owner", Access: server.Administrator, Handler: http.HandlerFunc(s.reassign)},
		{Method: http.MethodPost, Path: "/api/schedules/{id}/pause", Access: server.Administrator, Handler: http.HandlerFunc(s.pause)},
		{Method: http.MethodPost, Path: "/api/schedules/{id}/resume", Access: server.Administrator, Handler: http.HandlerFunc(s.resume)},
		{Method: http.MethodGet, Path: "/api/schedule-runs", Access: server.Administrator, Handler: http.HandlerFunc(s.listRuns)},
	}
}

// Owner is the user whose access a job has.
type Owner struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Active is false if the schedule stands still until it has another owner.
	Active bool `json:"active"`
}

// LastRun is one time that a job ran, as the API shows it.
type LastRun struct {
	ID           string     `json:"id"`
	Status       string     `json:"status"`
	Failures     int        `json:"failures"` // attempts that failed or were lost
	ScheduledFor time.Time  `json:"scheduled_for"`
	StartedAt    time.Time  `json:"started_at"`
	EndedAt      *time.Time `json:"ended_at"`
	Error        *string    `json:"error"`
}

// Pause says since when a schedule stands still, and why.
type Pause struct {
	At time.Time `json:"at"`
	// By is who did it. Only an administrator ends the pause of one.
	By     Pauser `json:"by"`
	Reason string `json:"reason"`
}

// Pauser is who paused a schedule.
type Pauser string

// Who can pause a schedule. Plotgres does it if the job crashed.
const (
	ByOwner         Pauser = "owner"
	ByAdministrator Pauser = "administrator"
	ByPlotgres      Pauser = "plotgres"
	// ByArchive ends when somebody restores what the schedule is about.
	ByArchive Pauser = "archive"
)

const (
	crashReason   = "Plotgres stopped several times in a row while this ran. Perhaps it needs too much memory."
	adminReason   = "An administrator paused it."
	ownerReason   = "The owner paused it."
	archiveReason = "Its question is in the archive."
	// dashboardArchiveReason is for a report, which is about a dashboard.
	dashboardArchiveReason = "Its dashboard is in the archive."
)

// State is a schedule with what it did last, as the API shows it.
type State struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
	// Subject is what it is about, or nil for a kind of a newer version.
	Subject   *audit.Target `json:"subject"`
	Owner     Owner         `json:"owner"`
	Schedule  Schedule      `json:"schedule"`
	NextRunAt time.Time     `json:"next_run_at"`
	// Paused is nil unless the schedule waits for someone to act.
	Paused *Pause `json:"paused"`
	// LastRun can still be running. It is nil before the first one.
	LastRun *LastRun `json:"last_run"`
}

// GoesOnWith reports whether saving this schedule changes nothing about when the job runs. An interval counts from when
// it is saved, so the same one goes on, unless it stands still because the job crashed.
func (s *State) GoesOnWith(schedule *Schedule) bool {
	return s.Schedule.Same(schedule) && s.Paused == nil
}

// listSchedules answers with all of them, those that run next first.
func (s *Service) listSchedules(w http.ResponseWriter, r *http.Request) {
	schedules, err := s.schedules(r.Context())
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	due, err := s.calls(r.Context())
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Schedules []State `json:"schedules"`
		// DueWork is there only if nothing runs by itself.
		DueWork *calls `json:"due_work,omitempty"`
	}{schedules, due})
}

// calls tells administrators whether what is due gets done, where nothing runs by itself.
type calls struct {
	Mode config.DueWorkMode `json:"mode"`
	// CalledAt is when the route was called last, or nil if it never was.
	CalledAt *time.Time `json:"called_at"`
	// WaitingSince is since when a schedule is due that nobody ran, or nil if there is none.
	WaitingSince *time.Time `json:"waiting_since"`
}

func (s *Service) calls(ctx context.Context) (*calls, error) {
	if s.DueWork == config.DueInBackground || s.DueWork == "" {
		return nil, nil //nolint:nilnil // There is nothing to tell.
	}
	c := calls{Mode: s.DueWork}
	err := s.db.QueryRow(ctx, "SELECT (SELECT due_work_called_at FROM plotgres.instance_settings), (SELECT min(s.due_at)"+waiting+" AND s.due_at <= now())", s.names).
		Scan(&c.CalledAt, &c.WaitingSince)
	if err != nil {
		return nil, fmt.Errorf("find when somebody last did what is due: %w", err)
	}
	return &c, nil
}

// NoteCall records that somebody called the route for what is due. It returns how long ago the call before was, or 0 if there
// was none.
func (s *Service) NoteCall(ctx context.Context) (time.Duration, error) {
	var seconds float64
	err := s.db.QueryRow(ctx, `
		WITH before AS (SELECT due_work_called_at AS at FROM plotgres.instance_settings FOR UPDATE)
		UPDATE plotgres.instance_settings SET due_work_called_at = now() FROM before
		RETURNING coalesce(extract(epoch FROM now() - before.at), 0)::float8`).Scan(&seconds)
	if err != nil {
		return 0, fmt.Errorf("record a call for what is due: %w", err)
	}
	return time.Duration(seconds * float64(time.Second)), nil
}

func (s *Service) schedules(ctx context.Context) ([]State, error) {
	schedules, err := states(ctx, s.db, true, nil)
	if err != nil {
		return nil, err
	}
	ids := map[string][]string{}
	for _, b := range schedules {
		ids[b.Kind] = append(ids[b.Kind], b.ID)
	}
	subjects, err := s.subjects(ctx, s.db, ids)
	for i := range schedules {
		if subject, known := subjects[schedules[i].ID]; known {
			schedules[i].Title, schedules[i].Subject = subject.Name, &subject
		}
	}
	return schedules, err
}

// Find returns a schedule without its title, or access.ErrNotFound. It is for the feature
// that the schedule belongs to, which decides who may see what of it.
func Find(ctx context.Context, db access.DB, id string) (State, error) {
	found, err := FindAll(ctx, db, []string{id})
	if err != nil {
		return State{}, err
	}
	state, ok := found[id]
	if !ok {
		return State{}, access.ErrNotFound
	}
	return state, nil
}

// FindAll is Find for several schedules, by their identifiers. It leaves out those that do not
// exist.
func FindAll(ctx context.Context, db access.DB, ids []string) (map[string]State, error) {
	list, err := states(ctx, db, false, ids)
	found := make(map[string]State, len(list))
	for _, state := range list {
		found[state.ID] = state
	}
	return found, err
}

// LastEnded returns the latest run of a schedule that is over, or nil if there is none.
func LastEnded(ctx context.Context, db access.DB, id string) (*LastRun, error) {
	rows, _ := db.Query(ctx, `
		SELECT id::text, status, failures, scheduled_for, started_at, ended_at, error FROM plotgres.schedule_runs
		WHERE schedule_id = $1 AND ended_at IS NOT NULL ORDER BY started_at DESC, id DESC LIMIT 1`, id)
	last, err := pgx.CollectExactlyOneRow(rows, pgx.RowToAddrOfStructByPos[LastRun])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // There is none, which is not an error.
	}
	if err != nil {
		return nil, fmt.Errorf("find the last run of a schedule: %w", err)
	}
	return last, nil
}

func states(ctx context.Context, db access.DB, all bool, ids []string) ([]State, error) {
	rows, _ := db.Query(ctx, `
		SELECT s.id::text, s.kind, u.id::text, u.name, u.active, s.next_run_at, s.paused_at, s.paused_by_owner, s.suspended_at, s.losses,
			r.id::text, r.status, r.failures, r.scheduled_for, r.started_at, r.ended_at, r.error, `+scheduleColumns+`
		FROM plotgres.schedules s
		JOIN plotgres.users u ON u.id = s.owner_id
		LEFT JOIN LATERAL (
			SELECT * FROM plotgres.schedule_runs WHERE schedule_id = s.id ORDER BY started_at DESC, id DESC LIMIT 1) r ON true
		WHERE $1 OR s.id = ANY ($2::uuid[])
		ORDER BY s.next_run_at, s.id`, all, ids)
	schedules, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (State, error) {
		var (
			b                       State
			runID, status           *string
			failures                *int
			scheduledFor, startedAt *time.Time
			pausedAt                *time.Time
			byOwner                 bool
			suspendedAt             *time.Time
			losses                  int
			run                     LastRun
		)
		err := row.Scan(append([]any{&b.ID, &b.Kind, &b.Owner.ID, &b.Owner.Name, &b.Owner.Active, &b.NextRunAt, &pausedAt, &byOwner, &suspendedAt, &losses,
			&runID, &status, &failures, &scheduledFor, &startedAt, &run.EndedAt, &run.Error}, b.Schedule.fields()...)...)
		if pausedAt != nil {
			b.Paused = &Pause{*pausedAt, ByPlotgres, crashReason}
			switch {
			case byOwner:
				b.Paused.By, b.Paused.Reason = ByOwner, ownerReason
			case losses == 0:
				b.Paused.By, b.Paused.Reason = ByAdministrator, adminReason
			}
		}
		if suspendedAt != nil {
			b.Paused = &Pause{*suspendedAt, ByArchive, archiveReason}
			if b.Kind == "report" {
				b.Paused.Reason = dashboardArchiveReason
			}
		}
		if err == nil && runID != nil {
			run.ID, run.Status, run.Failures, run.ScheduledFor, run.StartedAt = *runID, *status, *failures, *scheduledFor, *startedAt
			b.LastRun = &run
		}
		return b, err
	})
	if err != nil {
		return nil, fmt.Errorf("list schedules: %w", err)
	}
	return schedules, nil
}

// subjects asks each kind for those of its schedules. A kind of a newer version has none.
func (s *Service) subjects(ctx context.Context, db access.DB, ids map[string][]string) (map[string]audit.Target, error) {
	all := map[string]audit.Target{}
	for name, ids := range ids {
		kind, known := s.kinds[name]
		if !known {
			continue
		}
		subjects, err := kind.Subjects(ctx, db, ids)
		if err != nil {
			return nil, fmt.Errorf("find what the schedules of %s are about: %w", name, err)
		}
		maps.Copy(all, subjects)
	}
	return all, nil
}

type historyBody struct {
	LastRun
	ScheduleID string        `json:"schedule_id"`
	Kind       string        `json:"kind"`
	Title      string        `json:"title"`
	Subject    *audit.Target `json:"subject"`
	Owner      Owner         `json:"owner"` // of the last attempt
}

// listRuns answers with one page, newest first. It can be filtered by schedule_id and
// status. The parameter before is the next_before of the previous page.
func (s *Service) listRuns(w http.ResponseWriter, r *http.Request) {
	runs, err := s.history(r)
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	runs, next := paging.Cut(runs, func(b historyBody) (time.Time, string) { return b.StartedAt, b.ID })
	server.WriteJSON(w, http.StatusOK, struct {
		Runs       []historyBody `json:"runs"`
		NextBefore *string       `json:"next_before"`
	}{runs, next})
}

func (s *Service) history(r *http.Request) ([]historyBody, error) {
	condition, args := "true", []any{}
	if value := r.URL.Query().Get("schedule_id"); value != "" {
		id, err := access.ParseID(value)
		if err != nil {
			return nil, err
		}
		args = append(args, id)
		condition += " AND r.schedule_id = $1"
	}
	if status := r.URL.Query().Get("status"); status != "" {
		if !slices.Contains(statuses, status) {
			return nil, server.Invalid("invalid_status", "There is no such status.")
		}
		// Not a parameter, because then the index of the failed ones could not be used.
		condition += " AND r.status = '" + status + "'"
	}
	before, args, err := newest.Before(r, args...)
	if err != nil {
		return nil, err
	}
	rows, _ := s.db.Query(r.Context(), `
		SELECT r.id::text, r.status, r.failures, r.scheduled_for, r.started_at, r.ended_at, r.error, s.id::text, s.kind, u.id::text, u.name, u.active
		FROM plotgres.schedule_runs r
		JOIN plotgres.schedules s ON s.id = r.schedule_id
		JOIN plotgres.users u ON u.id = r.owner_id
		WHERE `+condition+" AND "+before+newest.Order(), args...)
	runs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (b historyBody, err error) {
		err = row.Scan(&b.ID, &b.Status, &b.Failures, &b.ScheduledFor, &b.StartedAt, &b.EndedAt, &b.Error,
			&b.ScheduleID, &b.Kind, &b.Owner.ID, &b.Owner.Name, &b.Owner.Active)
		return b, err
	})
	if err != nil {
		return nil, fmt.Errorf("list the runs of schedules: %w", err)
	}
	ids := map[string][]string{}
	for _, b := range runs {
		if !slices.Contains(ids[b.Kind], b.ScheduleID) {
			ids[b.Kind] = append(ids[b.Kind], b.ScheduleID)
		}
	}
	subjects, err := s.subjects(r.Context(), s.db, ids)
	for i := range runs {
		if subject, known := subjects[runs[i].ScheduleID]; known {
			runs[i].Title, runs[i].Subject = subject.Name, &subject
		}
	}
	return runs, err
}

// reassign gives a schedule to another owner, whose access counts from then on. If it
// stood still, it runs soon.
func (s *Service) reassign(w http.ResponseWriter, r *http.Request) {
	var in struct {
		OwnerID string `json:"owner_id"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	s.change(w, r, "schedule reassigned", func(ctx context.Context, tx pgx.Tx, id string) error {
		return s.changeOwner(ctx, tx, id, in.OwnerID)
	})
}

// pause keeps a schedule from running until an administrator resumes it. A run in
// progress goes on.
func (s *Service) pause(w http.ResponseWriter, r *http.Request) {
	s.change(w, r, "schedule paused", func(ctx context.Context, tx pgx.Tx, id string) error {
		if _, err := lock(ctx, tx, id); err != nil {
			return err
		}
		var kind string
		// Without losses, it was not a job that crashed: see Change and states.
		err := tx.QueryRow(ctx, `
			UPDATE plotgres.schedules SET losses = 0, paused_at = now(), paused_by_owner = false, updated_at = now()
			WHERE id = $1 AND (paused_at IS NULL OR paused_by_owner) RETURNING kind`, id).Scan(&kind)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // It is already.
		}
		if err != nil {
			return fmt.Errorf("pause a schedule: %w", err)
		}
		return s.audit(ctx, tx, audit.SchedulePaused, id, kind)
	})
}

// resume starts a paused schedule again. If it is overdue, it runs soon.
func (s *Service) resume(w http.ResponseWriter, r *http.Request) {
	s.change(w, r, "schedule resumed", func(ctx context.Context, tx pgx.Tx, id string) error {
		if err := RefuseIfOff(ctx); err != nil {
			return err
		}
		if _, err := lock(ctx, tx, id); err != nil {
			return err
		}
		var kind string
		err := tx.QueryRow(ctx, `
			UPDATE plotgres.schedules SET losses = 0, paused_at = NULL, paused_by_owner = false, updated_at = now()
			WHERE id = $1 AND paused_at IS NOT NULL RETURNING kind`, id).Scan(&kind)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // Someone else was faster.
		}
		if err != nil {
			return fmt.Errorf("resume a schedule: %w", err)
		}
		return s.audit(ctx, tx, audit.ScheduleResumed, id, kind)
	})
}

// change runs f for the schedule in the path, unless the user lost the role or the session
// after the request was accepted. done is for the log.
func (s *Service) change(w http.ResponseWriter, r *http.Request, done string, f func(ctx context.Context, tx pgx.Tx, id string) error) {
	id, err := access.PathID(r, "id")
	if err == nil {
		err = s.checkSession.AsAdministrator(r, s.db, func(tx pgx.Tx) error { return f(r.Context(), tx, id) })
	}
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, done, append(server.RequestAttrs(r.Context()),
		slog.String("actor_id", server.CurrentUser(r.Context()).ID), slog.String("schedule_id", id))...)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) changeOwner(ctx context.Context, tx pgx.Tx, id, ownerID string) error {
	if err := RefuseIfOff(ctx); err != nil { // It would also start one that is paused.
		return err
	}
	previous, err := lock(ctx, tx, id)
	if err != nil {
		return err
	}
	ownerID, err = access.ParseID(ownerID)
	if err != nil {
		return errInvalidOwner
	}
	var before, after, kind string
	err = tx.QueryRow(ctx, "SELECT name FROM plotgres.users WHERE id = $1 AND active FOR SHARE", ownerID).Scan(&after)
	if errors.Is(err, pgx.ErrNoRows) {
		return errInvalidOwner
	}
	if err != nil {
		return fmt.Errorf("find the new owner: %w", err)
	}
	if ownerID == previous {
		return nil
	}
	err = tx.QueryRow(ctx, `
		UPDATE plotgres.schedules s SET owner_id = $2, updated_at = now(), losses = 0, paused_at = NULL, paused_by_owner = false
		FROM plotgres.users u WHERE s.id = $1 AND u.id = $3 RETURNING u.name, s.kind`, id, ownerID, previous).Scan(&before, &kind)
	if err != nil {
		return fmt.Errorf("change the owner of a schedule: %w", err)
	}
	return s.audit(ctx, tx, audit.ScheduleReassigned, id, kind, audit.Changed("owner", before, after))
}

func (s *Service) audit(ctx context.Context, tx pgx.Tx, action audit.Action, id, kind string, changes ...audit.Change) error {
	subjects, err := s.subjects(ctx, tx, map[string][]string{kind: {id}})
	if err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Event{
		Action: action, Actor: audit.CurrentUser(ctx), Target: audit.Schedule(id, subjects[id].Name), Changes: changes,
	})
}
