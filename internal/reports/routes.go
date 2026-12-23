package reports

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/jobs"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/recipients"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	// minMinutes is the shortest interval between two runs.
	minMinutes = 60
	pageSize   = 50
)

var errNoRecipients = server.Invalid("recipients_required", "Enter at least one recipient.")

// Routes returns the endpoints of this package. Administrators pause the reports of others and
// give them to somebody else with the routes of the package jobs.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/reports", Access: server.SignedIn, Handler: s.handler(s.listOwn)},
		{Method: http.MethodGet, Path: "/api/reports/all", Access: server.Administrator, Handler: s.handler(s.listAll)},
		{Method: http.MethodGet, Path: "/api/dashboards/{id}/reports", Access: server.SignedIn, Handler: s.handler(s.listForDashboard)},
		{Method: http.MethodPost, Path: "/api/dashboards/{id}/reports", Access: server.SignedIn, Handler: s.saving(s.create)},
		{Method: http.MethodPost, Path: "/api/dashboards/{id}/reports/preview", Access: server.SignedIn, Handler: http.HandlerFunc(s.preview)},
		{Method: http.MethodPost, Path: "/api/dashboards/{id}/reports/test", Access: server.SignedIn, Handler: http.HandlerFunc(s.test)},
		{Method: http.MethodGet, Path: "/api/reports/{id}", Access: server.SignedIn, Handler: s.handler(s.get)},
		{Method: http.MethodPut, Path: "/api/reports/{id}", Access: server.SignedIn, Handler: s.saving(s.update)},
		{Method: http.MethodDelete, Path: "/api/reports/{id}", Access: server.SignedIn, Handler: s.handler(s.delete)},
		{Method: http.MethodPost, Path: "/api/reports/{id}/pause", Access: server.SignedIn, Handler: s.handler(s.pause)},
		{Method: http.MethodPost, Path: "/api/reports/{id}/resume", Access: server.SignedIn, Handler: s.handler(s.resume)},
		{Method: http.MethodGet, Path: "/api/reports/{id}/runs", Access: server.SignedIn, Handler: s.handler(s.listRuns)},
	}
}

func (s *Service) handler(answer func(*http.Request) (any, error)) http.Handler {
	return server.Answer(s.logger, answer)
}

// body is a report as the API shows it to its owner and to administrators.
type body struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Dashboard is nil if the user may not see it any more, or if it is in the archive.
	Dashboard *questions.Named `json:"dashboard"`
	Owner     jobs.Owner       `json:"owner"`
	Schedule  jobs.Schedule    `json:"schedule"`
	// Filters has the values by the names of the filters. LostFilters is how many more there are
	// that the user cannot see on the dashboard. Without a look at the dashboard, both are left
	// out.
	Filters      map[string]parameters.Value `json:"filters,omitzero"`
	LostFilters  int                         `json:"lost_filters,omitempty"`
	IncludeFiles bool                        `json:"include_files"`
	Destinations []recipients.Recipient      `json:"destinations"`
	Paused       *jobs.Pause                 `json:"paused"`
	NextRunAt    time.Time                   `json:"next_run_at"`
	LastRun      *runBody                    `json:"last_run"` // nil before the first one
}

type runBody struct {
	ID    string    `json:"id"`
	RanAt time.Time `json:"ran_at"`
	// Problem is why nothing was sent.
	Problem *string `json:"problem"`
	// Missing is how many cards could not be included.
	Missing int `json:"missing"`
	// Missed is whether the next time came before it was done. RanAt is then when it should have run.
	Missed bool `json:"missed"`
	// Dropped is how many messages were not made, because the owner had as many as allowed.
	Dropped int `json:"dropped"`
}

const runColumns = "k.id::text, k.ran_at, k.problem, (SELECT count(*) FROM plotgres.report_omissions o WHERE o.run_id = k.id), k.missed, k.dropped"

func (b *runBody) fields() []any {
	return []any{&b.ID, &b.RanAt, &b.Problem, &b.Missing, &b.Missed, &b.Dropped}
}

// describe adds the schedules and the last runs to reports. seen is their dashboard, if all are
// on the same one.
func (s *Service) describe(ctx context.Context, db access.DB, reports []*report, seen *dashboards.Shown) ([]body, error) {
	ids := make([]string, len(reports))
	for i, r := range reports {
		ids[i] = r.id
	}
	schedules, err := jobs.FindAll(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	rows, _ := db.Query(ctx, `
		SELECT r.id::text, `+runColumns+` FROM unnest($1::uuid[]) r (id), LATERAL (
			SELECT * FROM plotgres.report_runs WHERE report_id = r.id ORDER BY ran_at DESC, id DESC LIMIT 1) k`, ids)
	var (
		id   string
		last runBody
		runs = map[string]runBody{}
	)
	if _, err := pgx.ForEachRow(rows, append([]any{&id}, last.fields()...), func() error {
		runs[id] = last
		return nil
	}); err != nil {
		return nil, fmt.Errorf("find the last runs of reports: %w", err)
	}
	bodies := make([]body, 0, len(reports))
	for _, r := range reports {
		state, ok := schedules[r.id]
		if !ok {
			continue // Deleted since.
		}
		b := body{ID: r.id, Name: r.name, Owner: state.Owner, Schedule: state.Schedule,
			IncludeFiles: r.files, Destinations: r.destinations, Paused: state.Paused, NextRunAt: state.NextRunAt}
		if r.showsDashboard(server.CurrentUser(ctx)) {
			b.Dashboard = &questions.Named{ID: r.dashboardID, Name: r.dashboardName}
		}
		if seen != nil {
			b.Filters, b.LostFilters = map[string]parameters.Value{}, len(r.values)
			for _, f := range seen.Filters {
				if value, given := r.values[f.ID]; given {
					b.Filters[f.Name] = value
					b.LostFilters--
				}
			}
		}
		if last, ok := runs[r.id]; ok {
			b.LastRun = &last
		}
		bodies = append(bodies, b)
	}
	return bodies, nil
}

type listBody struct {
	Reports []body `json:"reports"`
}

func (s *Service) listWhere(r *http.Request, condition string, args ...any) (any, error) {
	var b listBody
	err := store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) error {
		found, err := list(r.Context(), tx, condition, args...)
		if err != nil {
			return err
		}
		b.Reports, err = s.describe(r.Context(), tx, found, nil)
		return err
	})
	return b, err
}

func (s *Service) listOwn(r *http.Request) (any, error) {
	return s.listWhere(r, "s.owner_id = $1", server.CurrentUser(r.Context()).ID)
}

func (s *Service) listAll(r *http.Request) (any, error) { return s.listWhere(r, "true") }

// dashboardBody has what the form for a new report needs too.
type dashboardBody struct {
	listBody
	// Refusal is why there cannot be a report on this dashboard.
	Refusal *string `json:"refusal"`
	// Channels has email if it is configured. The channels of Slack have a list of their own.
	Channels []string `json:"channels"`
	// MayTest is whether the user can get a test by email.
	MayTest bool `json:"may_test"`
}

// listForDashboard has the reports of the user on a dashboard, and those of everybody for
// administrators. Those of others are not for everyone, because they have addresses.
func (s *Service) listForDashboard(r *http.Request) (any, error) {
	id, err := access.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	user := server.CurrentUser(ctx)
	b := dashboardBody{Channels: []string{}}
	if s.outbox.Has(delivery.Email) {
		b.Channels = append(b.Channels, delivery.Email)
	}
	if b.MayTest, err = s.outbox.Accepts(ctx, delivery.Destination{Channel: delivery.Email, Recipient: user.Email}); err != nil {
		return nil, err
	}
	err = store.InSnapshot(ctx, s.db, func(tx pgx.Tx) error {
		dashboard, err := show(ctx, tx, id)
		if err != nil {
			return err
		}
		why, included, err := refusals(ctx, tx, dashboard)
		if err != nil {
			return err
		}
		if reason := nothingLeft(user, dashboard, why, included); reason != "" {
			b.Refusal = &reason
		}
		found, err := list(ctx, tx, "r.dashboard_id = $1 AND (s.owner_id = $2 OR $3)", id, user.ID, user.Role == server.RoleAdministrator)
		if err != nil {
			return err
		}
		b.Reports, err = s.describe(ctx, tx, found, &dashboard)
		return err
	})
	return b, err
}

// input is a report as its owner sends it.
type input struct {
	Name     string        `json:"name"`
	Schedule jobs.Schedule `json:"schedule"`
	// Filters are by their names, as in the address of the dashboard.
	Filters      map[string]parameters.Value `json:"filters"`
	IncludeFiles bool                        `json:"include_files"`
	Destinations []recipients.Recipient      `json:"destinations"`
}

func (in *input) validateName() error {
	in.Name = strings.TrimSpace(in.Name)
	return server.CheckLine("name", in.Name, 1, 200)
}

// validate checks everything that needs no transaction. The schedule is checked by jobs, except
// for the shortest interval.
func (s *Service) validate(ctx context.Context, in *input) (err error) {
	if err := in.validateName(); err != nil {
		return err
	}
	if in.Schedule.Frequency == jobs.Interval {
		if err := server.CheckNumber("interval_minutes", in.Schedule.IntervalMinutes, minMinutes, 24*60); err != nil {
			return err
		}
	}
	if in.Destinations, err = recipients.Check(ctx, s.outbox, in.Destinations, "A report"); err == nil && len(in.Destinations) == 0 {
		return errNoRecipients
	}
	return err
}

// saving reads and validates a report before save stores it.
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

// valuesOf returns the values of an input by the identifiers of the filters. It makes sure that
// the dashboard can be sent with them.
func valuesOf(ctx context.Context, tx pgx.Tx, dashboard dashboards.Shown, in *input) (map[string]parameters.Value, error) {
	why, included, err := refusals(ctx, tx, dashboard)
	if err != nil {
		return nil, err
	}
	if reason := nothingLeft(server.CurrentUser(ctx), dashboard, why, included); reason != "" {
		return nil, server.Invalid("report_refused", reason)
	}
	values, known := map[string]parameters.Value{}, 0
	for _, f := range dashboard.Filters {
		value, given := in.Filters[f.Name]
		if given {
			known++
		}
		switch value = value.WithoutEmpty(); {
		case len(value) > 0:
			if err := f.Check(value); err != nil {
				return nil, err
			}
			values[f.ID] = value
		case f.Required && f.Default == nil:
			return nil, server.Invalid("filter_required", "Enter a value for the filter "+f.Title+".")
		}
	}
	if known < len(in.Filters) {
		return nil, server.Invalid("unknown_filter", "The dashboard has no filter with one of these names. Load it again to see its filters.")
	}
	return values, nil
}

// see returns the dashboard of a report as the user sees it, and keeps it from being deleted
// until the transaction ends.
func see(ctx context.Context, tx pgx.Tx, id string) (dashboards.Shown, error) {
	if err := lockDashboard(ctx, tx, id); err != nil {
		return dashboards.Shown{}, err
	}
	return show(ctx, tx, id)
}

// lockDashboard keeps a dashboard from being changed or deleted until the transaction ends.
func lockDashboard(ctx context.Context, tx pgx.Tx, id string) error {
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.dashboards WHERE id = $1 FOR SHARE", id); err != nil {
		return fmt.Errorf("lock a dashboard: %w", err)
	}
	return nil
}

// countOf returns how many reports a user has, for the limit. As for alerts, those of a dashboard that is in the
// archive, or that the user cannot see any more, do not count.
func countOf(ctx context.Context, tx pgx.Tx, user server.User) (count int, err error) {
	if err := jobs.LockCount(ctx, tx, kindName, user.ID); err != nil {
		return 0, err
	}
	found, err := list(ctx, tx, "s.owner_id = $1", user.ID)
	for _, r := range found {
		if r.showsDashboard(user) {
			count++
		}
	}
	return count, err
}

func (s *Service) create(r *http.Request, in *input) (any, error) {
	dashboardID, err := access.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	var b body
	err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx, err := s.recheck(tx, r)
		if err != nil {
			return err
		}
		dashboard, err := see(ctx, tx, dashboardID)
		if err != nil {
			return err
		}
		values, err := valuesOf(ctx, tx, dashboard, in)
		if err != nil {
			return err
		}
		user := server.CurrentUser(ctx)
		count, err := countOf(ctx, tx, user)
		if err != nil {
			return err
		}
		if count >= s.perUser {
			return &server.APIError{Status: http.StatusConflict, Code: "too_many_reports",
				Message: fmt.Sprintf("You already have %d reports, which is the limit. Delete one first.", count)}
		}
		id, err := jobs.Create(ctx, tx, kindName, user.ID, in.Schedule)
		if err != nil {
			return err
		}
		if err := write(ctx, tx, id, dashboardID, in, values); err != nil {
			return err
		}
		made, err := find(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := record(ctx, tx, audit.ReportCreated, made, audit.Change{Field: "dashboard", New: &made.dashboardName},
			audit.Changed("recipients", "", recipients.Text(made.destinations))); err != nil {
			return err
		}
		b, err = s.describeOne(ctx, tx, made, &dashboard)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("create a report: %w", err)
	}
	s.info(r, "report created", b.ID)
	return b, nil
}

func (s *Service) describeOne(ctx context.Context, db access.DB, r *report, seen *dashboards.Shown) (body, error) {
	bodies, err := s.describe(ctx, db, []*report{r}, seen)
	if err != nil {
		return body{}, err
	}
	if len(bodies) == 0 {
		return body{}, access.ErrNotFound
	}
	return bodies[0], nil
}

// own returns a report that the user may see: their own, or any for an administrator.
func own(ctx context.Context, db access.DB, id string) (r *report, owner bool, err error) {
	user := server.CurrentUser(ctx)
	found, err := list(ctx, db, "r.schedule_id = $1 AND (s.owner_id = $2 OR $3)", id, user.ID, user.Role == server.RoleAdministrator)
	if err != nil {
		return nil, false, err
	}
	if len(found) == 0 {
		return nil, false, access.ErrNotFound
	}
	state, err := jobs.Find(ctx, db, id)
	return found[0], state.Owner.ID == user.ID, err
}

// errNotOwner is for administrators, because nobody else sees the reports of others. Whoever
// changes a report decides what is sent with the access of its owner.
var errNotOwner = &server.APIError{Status: http.StatusForbidden, Code: "forbidden",
	Message: "Only the owner can change a report. Give it to yourself first."}

func (s *Service) get(r *http.Request) (any, error) {
	id, err := access.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	var b body
	err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) error {
		found, _, err := own(r.Context(), tx, id)
		if err != nil {
			return err
		}
		if !found.showsDashboard(server.CurrentUser(r.Context())) {
			b, err = s.describeOne(r.Context(), tx, found, nil)
			return err
		}
		dashboard, err := show(r.Context(), tx, found.dashboardID)
		if err != nil {
			return err
		}
		b, err = s.describeOne(r.Context(), tx, found, &dashboard)
		return err
	})
	return b, err
}

// change runs f for the report in the path in a transaction, if the user may still change it.
// Nobody else changes it meanwhile, and no run of it is recorded.
func (s *Service) change(r *http.Request, event string, ownerOnly bool, f func(ctx context.Context, tx pgx.Tx, changed *report) error) error {
	id, err := access.PathID(r, "id")
	if err != nil {
		return err
	}
	err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx, err := s.recheck(tx, r)
		if err != nil {
			return err
		}
		seen, _, err := own(ctx, tx, id)
		if err != nil {
			return err
		}
		// First the dashboard, as whoever deletes it with its reports, and so that its filters and
		// cards stay as they are read. A report never moves to another one.
		if err := lockDashboard(ctx, tx, seen.dashboardID); err != nil {
			return err
		}
		// Then the schedule, in the order of a run that is recorded.
		if _, err := tx.Exec(ctx, "SELECT FROM plotgres.schedules WHERE id = $1 FOR UPDATE", id); err != nil {
			return fmt.Errorf("lock a schedule: %w", err)
		}
		if _, err := tx.Exec(ctx, "SELECT FROM plotgres.reports WHERE schedule_id = $1 FOR UPDATE", id); err != nil {
			return fmt.Errorf("lock a report: %w", err)
		}
		found, owner, err := own(ctx, tx, id)
		if err != nil {
			return err
		}
		if ownerOnly && !owner {
			return errNotOwner
		}
		return f(ctx, tx, found)
	})
	if err != nil {
		return fmt.Errorf("%s: %w", event, err)
	}
	s.info(r, event, id)
	return nil
}

func (s *Service) update(r *http.Request, in *input) (any, error) {
	var b body
	err := s.change(r, "report changed", true, func(ctx context.Context, tx pgx.Tx, before *report) error {
		dashboard, err := show(ctx, tx, before.dashboardID)
		if err != nil {
			return err
		}
		values, err := valuesOf(ctx, tx, dashboard, in)
		if err != nil {
			return err
		}
		old, err := jobs.Find(ctx, tx, before.id)
		if err != nil {
			return err
		}
		if err := write(ctx, tx, before.id, before.dashboardID, in, values); err != nil {
			return err
		}
		// An interval counts from when it is saved, so the same one goes on, unless it stands
		// still because the job crashed.
		if !old.Schedule.Same(&in.Schedule) || old.Paused != nil {
			if err := recordOverdue(ctx, tx, &old); err != nil {
				return err
			}
			if err := jobs.Change(ctx, tx, before.id, in.Schedule); err != nil {
				return err
			}
		}
		after, err := find(ctx, tx, before.id)
		if err != nil {
			return err
		}
		// A change that does not concern a message leaves it alone. Those that are not wanted any
		// more, such as one to a recipient who was removed, are cancelled by compose.
		if !before.content().sameValues(after.content()) {
			if err := forget(ctx, tx, before.id); err != nil {
				return err
			}
		}
		if b, err = s.describeOne(ctx, tx, after, &dashboard); err != nil {
			return err
		}
		changes := changesOf(before, after, !old.Schedule.Same(&b.Schedule))
		if len(changes) == 0 {
			return nil
		}
		return record(ctx, tx, audit.ReportChanged, after, changes...)
	})
	if err != nil {
		return nil, err
	}
	return b, nil
}

// recordOverdue keeps the time in the history that a change of the schedule takes from it.
func recordOverdue(ctx context.Context, tx pgx.Tx, old *jobs.State) error {
	var overdue bool
	if err := tx.QueryRow(ctx, "SELECT $1::timestamptz <= now()", old.NextRunAt).Scan(&overdue); err != nil {
		return fmt.Errorf("compare the next time: %w", err)
	}
	if !overdue {
		return nil
	}
	run := &jobs.Run{ScheduleID: old.ID, Owner: server.User{ID: old.Owner.ID}, ScheduledFor: old.NextRunAt}
	return recordFailure(ctx, tx, run, "The report was changed before it could begin. If there were more times until then, they were missed too.", 0, true)
}

// changesOf names what changed. The recipients are there with their values, because
// administrators want to know where data goes.
func changesOf(before, after *report, schedule bool) []audit.Change {
	var changes []audit.Change
	for _, field := range []struct {
		name    string
		changed bool
	}{
		{"name", before.name != after.name}, {"schedule", schedule}, {"include_files", before.files != after.files},
		{"filters", !before.content().sameValues(after.content())},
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
	return nil, s.change(r, "report deleted", false, func(ctx context.Context, tx pgx.Tx, deleted *report) error {
		if err := jobs.Delete(ctx, tx, deleted.id); err != nil {
			return err
		}
		return record(ctx, tx, audit.ReportDeleted, deleted)
	})
}

// pause also drops what waits to be sent.
func (s *Service) pause(r *http.Request) (any, error) {
	return nil, s.change(r, "report paused", true, func(ctx context.Context, tx pgx.Tx, paused *report) error {
		changed, err := jobs.PauseOwn(ctx, tx, paused.id)
		if err != nil || !changed {
			return err
		}
		if err := forget(ctx, tx, paused.id); err != nil {
			return err
		}
		return record(ctx, tx, audit.ReportPaused, paused)
	})
}

// resume sends the report soon if it is overdue.
func (s *Service) resume(r *http.Request) (any, error) {
	return nil, s.change(r, "report resumed", true, func(ctx context.Context, tx pgx.Tx, resumed *report) error {
		changed, err := jobs.ResumeOwn(ctx, tx, resumed.id)
		if err != nil || !changed {
			return err
		}
		return record(ctx, tx, audit.ReportResumed, resumed)
	})
}

// omissionBody is a card that a run could not include.
type omissionBody struct {
	// Title is nil if the user may not see the card.
	Title  *string `json:"title"`
	Reason string  `json:"reason"`
}

// historyBody is a run with the cards that are missing and the messages about it.
type historyBody struct {
	runBody
	Omitted []omissionBody `json:"omitted"`
	// Messages are deleted earlier than the run, after 30 days.
	Messages []recipients.Message `json:"messages"`
}

// listRuns answers with one page, newest first. The parameter before is the next_before of the
// previous page.
func (s *Service) listRuns(r *http.Request) (any, error) {
	id, err := access.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	args, condition := []any{id}, "true"
	if value, last, found := server.ParseCursor(r); found {
		at, timeErr := time.Parse(time.RFC3339Nano, value)
		lastID, idErr := access.ParseID(last)
		if timeErr != nil || idErr != nil {
			return nil, server.ErrInvalidCursor
		}
		args, condition = append(args, at, lastID), "(k.ran_at, k.id) < ($2, $3)"
	}
	answer := struct {
		Runs       []*historyBody `json:"runs"`
		NextBefore *string        `json:"next_before"` // nil on the last page
	}{Runs: []*historyBody{}}
	err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx := r.Context()
		found, _, err := own(ctx, tx, id)
		if err != nil {
			return err
		}
		rows, _ := tx.Query(ctx, "SELECT "+runColumns+" FROM plotgres.report_runs k WHERE k.report_id = $1 AND "+condition+
			" ORDER BY k.ran_at DESC, k.id DESC LIMIT "+fmt.Sprint(pageSize+1), args...)
		answer.Runs, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (*historyBody, error) {
			b := &historyBody{Omitted: []omissionBody{}, Messages: []recipients.Message{}}
			return b, row.Scan(b.fields()...)
		})
		if err != nil {
			return fmt.Errorf("list the runs of a report: %w", err)
		}
		if len(answer.Runs) > pageSize {
			answer.Runs = answer.Runs[:pageSize]
			last := answer.Runs[pageSize-1]
			cursor := server.Cursor(last.RanAt.UTC().Format(time.RFC3339Nano), last.ID)
			answer.NextBefore = &cursor
		}
		return s.addDetails(ctx, tx, found, answer.Runs)
	})
	return answer, err
}

func (s *Service) addDetails(ctx context.Context, tx pgx.Tx, of *report, all []*historyBody) error {
	byID, ids := map[string]*historyBody{}, []string{}
	for _, b := range all {
		byID[b.ID], ids = b, append(ids, b.ID)
	}
	var dashboard dashboards.Shown // Without its cards, nothing has a title.
	shows := of.showsDashboard(server.CurrentUser(ctx))
	if shows {
		var err error
		if dashboard, err = show(ctx, tx, of.dashboardID); err != nil {
			return err
		}
	}
	var runID, cardID, reason string
	rows, _ := tx.Query(ctx, "SELECT run_id::text, card_id::text, reason FROM plotgres.report_omissions WHERE run_id = ANY ($1::uuid[]) ORDER BY run_id, card_id", ids)
	_, err := pgx.ForEachRow(rows, []any{&runID, &cardID, &reason}, func() error {
		o, title := omissionBody{Reason: reason}, deletedTitle
		i := slices.IndexFunc(dashboard.Cards, func(c dashboards.ShownCard) bool { return c.ID == cardID })
		if i >= 0 {
			title = titleOf(dashboard.Cards[i])
		}
		if shows && (i < 0 || !dashboard.Cards[i].Hidden) {
			o.Title = &title
		}
		byID[runID].Omitted = append(byID[runID].Omitted, o)
		return nil
	})
	if err != nil {
		return fmt.Errorf("list the missing cards of reports: %w", err)
	}
	messages, err := recipients.Messages(ctx, tx, delivery.Report, ids)
	for _, b := range all {
		b.Messages = append(b.Messages, messages[b.ID]...)
	}
	return err
}

func record(ctx context.Context, tx pgx.Tx, action audit.Action, r *report, changes ...audit.Change) error {
	return audit.Record(ctx, tx, audit.Event{Action: action, Actor: audit.CurrentUser(ctx), Target: audit.Report(r.id, r.name), Changes: changes})
}

func (s *Service) info(r *http.Request, event, id string) {
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, event, append(server.RequestAttrs(r.Context()),
		slog.String("actor_id", server.CurrentUser(r.Context()).ID), slog.String("report_id", id))...)
}

// asRequested turns the failure of a job into an answer.
func asRequested(err error) error {
	if known := new(jobs.Failure); errors.As(err, &known) && known.Err == nil {
		return server.Invalid("report_refused", known.Message)
	}
	return err
}
