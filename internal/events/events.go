// Package events has what happened on a day or at a moment, which charts over time show as lines. People write events,
// or name a question whose rows are some. Who sees an event is decided by the folder that it is in, with the rules of
// the package library, and for a question also by the access to it.
package events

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
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	// MaxShown is how many written events a list or a chart gets, the latest first.
	MaxShown = 1000
	// maxFromPrograms is the same for what programs sent. An address keeps fewer, so that a single one cannot hide those of the others.
	maxFromPrograms = 2000
	// maxQuestions is how many questions with events one place draws, because each of them runs.
	maxQuestions = 10
	// maxOwn is how many events one person can write. It counts nothing of others, so that it says nothing about them.
	maxOwn          = 5000
	maxOwnQuestions = 50

	maxName        = 200
	maxDescription = 2000
	dayFormat      = "2006-01-02"
)

var (
	errTime = server.Invalid("invalid_time", "An event needs either a day, such as 2026-03-12, or a time with its offset, such as 2026-03-12T09:30:00+01:00.")
	errMany = &server.APIError{Status: http.StatusConflict, Code: "too_many_events",
		Message: fmt.Sprintf("You have %d events already, which is the limit. Delete some, or let them come from a question.", maxOwn)}
	errManyQuestions = &server.APIError{Status: http.StatusConflict, Code: "too_many_event_questions",
		Message: fmt.Sprintf("You have events from %d questions already, which is the limit. Remove one first.", maxOwnQuestions)}
	errNotOwner = &server.APIError{Status: http.StatusForbidden, Code: "not_owner", Message: "Only its author and administrators can make this private."}
)

// Rows has the beginning of the result of a question.
type Rows struct {
	Names, Types []string
	Values       [][]*string
	// More is whether there are other rows.
	More bool
}

// Service stores events.
type Service struct {
	db      *pgxpool.Pool
	logger  *slog.Logger
	recheck access.Recheck
	// run asks a question for the current user, as if they had opened it, and returns at most so many rows.
	run func(r *http.Request, questionID string, rows int) (Rows, error)
	// senders and places limit what programs send, see receive.
	senders, places *limits
}

// New returns a Service.
func New(db *pgxpool.Pool, logger *slog.Logger, recheck access.Recheck, run func(r *http.Request, questionID string, rows int) (Rows, error)) *Service {
	return &Service{db, logger, recheck, run, newLimits(ofAddress), newLimits(ofPlace)}
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/events", Access: server.SignedIn, WhileLooking: true, Handler: http.HandlerFunc(s.list)},
		{Method: http.MethodPost, Path: "/api/events", Access: server.Editor, Handler: http.HandlerFunc(s.create)},
		{Method: http.MethodPut, Path: "/api/events/{id}", Access: server.Editor, Handler: http.HandlerFunc(s.update)},
		{Method: http.MethodDelete, Path: "/api/events/{id}", Access: server.Editor, Handler: http.HandlerFunc(s.delete)},
		{Method: http.MethodPost, Path: "/api/event-questions", Access: server.Editor, Handler: http.HandlerFunc(s.createQuestion)},
		{Method: http.MethodPut, Path: "/api/event-questions/{id}", Access: server.Editor, Handler: http.HandlerFunc(s.updateQuestion)},
		{Method: http.MethodDelete, Path: "/api/event-questions/{id}", Access: server.Editor, Handler: http.HandlerFunc(s.deleteQuestion)},
		{Method: http.MethodPost, Path: "/api/event-questions/{id}/run", Access: server.SignedIn, OnlyReads: true, WhileLooking: true, Handler: http.HandlerFunc(s.runQuestion)},

		{Method: http.MethodGet, Path: "/api/event-addresses", Access: server.Editor, Handler: server.Answer(s.logger, s.listAddresses)},
		{Method: http.MethodPost, Path: "/api/event-addresses", Access: server.Editor, Handler: http.HandlerFunc(s.createAddress)},
		{Method: http.MethodPost, Path: "/api/event-addresses/{id}/secret", Access: server.Editor, Handler: http.HandlerFunc(s.replaceSecret)},
		{Method: http.MethodDelete, Path: "/api/event-addresses/{id}", Access: server.Editor, Handler: http.HandlerFunc(s.withdrawAddress)},
		{Method: http.MethodPost, Path: "/api/incoming-events", Access: server.Secret, MaxBody: maxIncoming, Handler: http.HandlerFunc(s.receive)},
		{Method: http.MethodPost, Path: "/api/incoming-events/{secret}", Access: server.Secret, MaxBody: maxIncoming, Handler: http.HandlerFunc(s.receive)},
	}
}

// Shown is an event as a chart draws it. Visitors get nothing else of one.
type Shown struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Day is a whole day, such as 2026-03-12, and At a moment. Local is what a clock showed, from a column of a question
	// that has no time zone. One of them is there.
	Day   *string    `json:"day,omitempty"`
	At    *time.Time `json:"at,omitempty"`
	Local *string    `json:"local,omitempty"`
}

type named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type event struct {
	ID string `json:"id"`
	Shown
	// FolderID is library.Personal if only the author and administrators may know about it.
	FolderID string `json:"folder_id"`
	// Author is a person, or the address of the program that sent it.
	Author named `json:"author"`
	// ByProgram is whether it came from an address.
	ByProgram bool `json:"by_program"`
	// ownerID is who decides about it: the author, or who made the address.
	ownerID string
	// Outside is whether a public link or another site can show it. Only editors learn that.
	Outside bool `json:"outside"`
	// UpdatedAt says which text somebody has read, see Read.
	UpdatedAt time.Time `json:"updated_at"`
}

// listed is SQL for whether something with the alias e belongs to a user, whose identifier is $1, in the folder $2, or
// anywhere if that is null. It is library.Listed for what has no archive.
var listed = "((e.folder_id IS NULL AND e.owner_id = $1) OR (e.folder_id IS NOT NULL AND ($2::uuid IS NULL OR " + library.CoveredBy("e.folder_id", "$2") + ")))"

const (
	shownColumns = "e.name, e.description, e.happened_on, e.happened_at"
	// latestFirst takes a day as its beginning in UTC. That is good enough for an order.
	latestFirst = " ORDER BY coalesce(e.happened_at, e.happened_on::timestamp AT TIME ZONE 'UTC') DESC, lower(e.name), e.id"
	// outside is SQL for whether visitors can get an event. Links that ended do not count.
	outside = `(EXISTS (SELECT FROM plotgres.share_link_events se JOIN plotgres.share_links l ON l.id = se.link_id WHERE se.event_id = e.id AND (l.expires_at IS NULL OR l.expires_at > now()))
		OR EXISTS (SELECT FROM plotgres.embed_events ee WHERE ee.event_id = e.id))`
)

func (e *Shown) fields(day *pgDay) []any { return []any{&e.Name, &e.Description, day, &e.At} }

// pgDay reads a date as text.
type pgDay struct{ to **string }

func (d *pgDay) Scan(value any) error {
	if at, ok := value.(time.Time); ok {
		day := at.Format(dayFormat)
		*d.to = &day
	}
	return nil
}

func scanEvent(row pgx.CollectableRow) (e event, err error) {
	return e, row.Scan(append(append([]any{&e.ID}, e.fields(&pgDay{&e.Day})...), &e.FolderID, &e.Author.ID, &e.Author.Name, &e.ByProgram, &e.ownerID, &e.Outside, &e.UpdatedAt)...)
}

const selectEvents = "SELECT e.id::text, " + shownColumns + ", coalesce(e.folder_id::text, '" + library.Personal + "'), coalesce(a.id, u.id)::text, coalesce(a.name, u.name), a.id IS NOT NULL, u.id::text, " + outside + `, e.updated_at
	FROM plotgres.chart_events e JOIN plotgres.users u ON u.id = e.owner_id LEFT JOIN plotgres.event_addresses a ON a.id = e.address_id WHERE `

// latest is SQL for the latest events that somebody wrote, if address is NULL, or that programs sent, if it is NOT NULL. Each
// have their own limit, so that whatever a program sends hides nothing that a person wrote.
func latest(address string, most int) string {
	return "SELECT e.id FROM plotgres.chart_events e WHERE " + listed + " AND e.address_id IS " + address + latestFirst + fmt.Sprintf(" LIMIT %d", most+1)
}

// list answers with all events that the user may see, or with folder=… only with those that are drawn on what is in it.
func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	answer := struct {
		Events []event `json:"events"`
		// More is whether people wrote earlier events, which are left out, and MoreFromPrograms whether programs sent some.
		More             bool            `json:"more"`
		MoreFromPrograms bool            `json:"more_from_programs"`
		Questions        []eventQuestion `json:"questions"`
		// MoreQuestions is the same for questions. It is only for one folder, because the others all have their place.
		MoreQuestions bool `json:"more_questions"`
		// Archived are questions whose events are missing because they are in the archive.
		Archived []archivedQuestion `json:"archived_questions"`
	}{}
	folder, err := folderOf(r)
	if err == nil {
		err = store.InSnapshot(ctx, s.db, func(tx pgx.Tx) error {
			rows, _ := tx.Query(ctx, selectEvents+"e.id IN (("+latest("NULL", MaxShown)+") UNION ALL ("+latest("NOT NULL", maxFromPrograms)+"))"+latestFirst, user.ID, folder)
			found, err := pgx.CollectRows(rows, scanEvent)
			if err != nil {
				return fmt.Errorf("list events: %w", err)
			}
			left := map[bool]int{false: MaxShown, true: maxFromPrograms}
			found = slices.DeleteFunc(found, func(e event) bool {
				left[e.ByProgram]--
				return left[e.ByProgram] < 0
			})
			answer.More, answer.MoreFromPrograms = left[false] < 0, left[true] < 0
			if user.Role == server.RoleViewer {
				for i := range found {
					found[i].Outside = false
				}
			}
			answer.Events = found
			levels, err := access.All(ctx, tx, user)
			if err != nil {
				return err
			}
			if answer.Questions, err = listQuestions(ctx, tx, user, folder, levels); err != nil {
				return err
			}
			if answer.Archived, err = listArchived(ctx, tx, user, folder, levels); err != nil {
				return err
			}
			if folder != nil && len(answer.Questions) > maxQuestions {
				answer.Questions, answer.MoreQuestions = answer.Questions[:maxQuestions], true
			}
			return nil
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, answer)
}

// folderOf reads the folder from the address. What is personal gets the events of the folder at the top, which are
// drawn everywhere.
func folderOf(r *http.Request) (*string, error) {
	folder := r.URL.Query().Get("folder")
	switch folder {
	case "":
		return nil, nil //nolint:nilnil // For all of them.
	case library.Personal:
		folder = library.Top
	}
	id, err := access.ParseID(folder)
	return &id, err
}

// moment is when something happened: a day or a time.
type moment struct {
	Day *string    `json:"day"`
	At  *time.Time `json:"at"`
}

func (m moment) validate() error {
	if (m.Day == nil) == (m.At == nil) {
		return errTime
	}
	if m.Day != nil {
		if at, err := time.Parse(dayFormat, *m.Day); err != nil || at.Year() < 1 {
			return errTime
		}
	} else if utc := m.At.UTC(); utc.Year() < 2 || utc.Year() > 9998 {
		return errTime
	}
	return nil
}

type eventInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	moment
	// FolderID is the place that decides who sees it. Without it, that is the folder at the top.
	FolderID string `json:"folder_id"`
}

func (in *eventInput) validate() error {
	in.Name, in.Description = strings.TrimSpace(in.Name), strings.TrimSpace(in.Description)
	return errors.Join(server.CheckLine("name", in.Name, 1, maxName), server.CheckText("description", in.Description, 0, maxDescription), in.moment.validate())
}

// change runs f in a transaction, as the user may do now.
func (s *Service) change(r *http.Request, f func(ctx context.Context, tx pgx.Tx) error) error {
	return store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx, err := s.recheck(tx, r)
		if err != nil {
			return err
		}
		return f(ctx, tx)
	})
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	s.save(w, r, http.StatusCreated, insert)
}

func insert(ctx context.Context, tx pgx.Tx, in eventInput) (id string, err error) {
	folder, err := library.Place(ctx, tx, in.FolderID)
	if err != nil {
		return "", err
	}
	user := server.CurrentUser(ctx)
	if err := checkOwn(ctx, tx, "plotgres.chart_events WHERE address_id IS NULL", maxOwn, errMany); err != nil {
		return "", err
	}
	return id, tx.QueryRow(ctx, `
			INSERT INTO plotgres.chart_events (folder_id, owner_id, name, description, happened_on, happened_at) VALUES ($1, $2, $3, $4, $5::text::date, $6) RETURNING id::text`,
		folder, user.ID, in.Name, in.Description, in.Day, in.At).Scan(&id)
}

// checkOwn refuses one more row if the user has too many. table can end with a condition. Their requests come one after the other from then on.
func checkOwn(ctx context.Context, tx pgx.Tx, table string, most int, tooMany error) error {
	user := server.CurrentUser(ctx).ID
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('plotgres events of ' || $1::text, 0))", user); err != nil {
		return fmt.Errorf("wait for other events: %w", err)
	}
	var count int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+table+" AND owner_id = $1", user).Scan(&count); err != nil {
		return fmt.Errorf("count events: %w", err)
	}
	if count >= most {
		return tooMany
	}
	return nil
}

func (s *Service) update(w http.ResponseWriter, r *http.Request) {
	s.save(w, r, http.StatusOK, func(ctx context.Context, tx pgx.Tx, in eventInput) (string, error) {
		// Nobody moves a dashboard or chooses events meanwhile, so that a choice cannot stay for what is not drawn.
		if err := library.LockFolders(ctx, tx); err != nil {
			return "", err
		}
		before, err := lockEvent(ctx, tx, r)
		if err != nil {
			return "", err
		}
		return replace(ctx, tx, before, in)
	})
}

// replace writes an event, which is locked, and so are the folders.
func replace(ctx context.Context, tx pgx.Tx, before event, in eventInput) (string, error) {
	folder, err := movedTo(ctx, tx, before.FolderID, before.ownerID, in.FolderID)
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `
			UPDATE plotgres.chart_events SET folder_id = $2, name = $3, description = $4, happened_on = $5::text::date, happened_at = $6, updated_at = now(),
				address_key = CASE WHEN folder_id IS NOT DISTINCT FROM $2 THEN address_key END
			WHERE id = $1`,
		before.ID, folder, in.Name, in.Description, in.Day, in.At)
	if err == nil && before.FolderID != folderID(folder) {
		// Otherwise it would come back to visitors with its folder, and nobody would have read what it says by then.
		err = library.EndChoices(ctx, tx, nil)
	}
	if err == nil && before.Outside {
		name := in.Name
		if folder == nil {
			name = before.Name // The new one is private.
		}
		err = record(ctx, tx, name, before.ID)
	}
	return before.ID, err
}

func folderID(folder *string) string {
	if folder == nil {
		return library.Personal
	}
	return *folder
}

// movedTo returns the folder for something that has one already. As in the library, only the owner and administrators
// can take something away from the team, and it is then private to its owner.
func movedTo(ctx context.Context, tx pgx.Tx, before, ownerID, chosen string) (*string, error) {
	if user := server.CurrentUser(ctx); chosen == library.Personal && before != library.Personal && user.ID != ownerID && user.Role != server.RoleAdministrator {
		return nil, errNotOwner
	}
	return library.Place(ctx, tx, chosen)
}

// record is for a change to what visitors can see. Nobody is signed in if a program made it. As for a dashboard, that is in the audit log.
func record(ctx context.Context, tx pgx.Tx, name, id string, why ...audit.Change) error {
	return audit.Record(ctx, tx, audit.Event{Action: audit.PublicEventChanged, Actor: audit.KnownUser(ctx), Target: audit.ChartEvent(id, name), Changes: why})
}

func (s *Service) save(w http.ResponseWriter, r *http.Request, status int, write func(ctx context.Context, tx pgx.Tx, in eventInput) (id string, err error)) {
	var in eventInput
	if !server.ReadJSON(w, r, &in) {
		return
	}
	var saved event
	err := in.validate()
	if err == nil {
		err = s.change(r, func(ctx context.Context, tx pgx.Tx) error {
			id, err := write(ctx, tx, in)
			if err != nil {
				return err
			}
			rows, _ := tx.Query(ctx, selectEvents+"e.id = $1", id)
			saved, err = pgx.CollectExactlyOneRow(rows, scanEvent)
			return err
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("save an event: %w", err))
		return
	}
	s.info(r, "event saved", saved.ID)
	server.WriteJSON(w, status, saved)
}

// lockEvent returns the event of the path if the user may know about it. Every editor may change what the team sees.
func lockEvent(ctx context.Context, tx pgx.Tx, r *http.Request) (event, error) {
	id, err := access.PathID(r, "id")
	if err != nil {
		return event{}, err
	}
	return lock(ctx, tx, id)
}

func lock(ctx context.Context, tx pgx.Tx, id string) (event, error) {
	// Whether visitors see it is only asked after the lock: somebody could have made a link while this waited.
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.chart_events WHERE id = $1 FOR UPDATE", id); err != nil {
		return event{}, fmt.Errorf("lock an event: %w", err)
	}
	rows, _ := tx.Query(ctx, selectEvents+"e.id = $1", id)
	found, err := pgx.CollectExactlyOneRow(rows, scanEvent)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !library.MaySee(server.CurrentUser(ctx), found.FolderID, found.ownerID) {
		return event{}, access.ErrNotFound
	}
	return found, err
}

func (s *Service) delete(w http.ResponseWriter, r *http.Request) {
	var id string
	err := s.change(r, func(ctx context.Context, tx pgx.Tx) error {
		found, err := lockEvent(ctx, tx, r)
		if err != nil {
			return err
		}
		id = found.ID
		if found.Outside {
			if err := record(ctx, tx, found.Name, id); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, "DELETE FROM plotgres.chart_events WHERE id = $1", id)
		return err
	})
	if err != nil {
		s.fail(w, r, fmt.Errorf("delete an event: %w", err))
		return
	}
	s.info(r, "event deleted", id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) fail(w http.ResponseWriter, r *http.Request, err error) {
	server.WriteFailure(w, r, s.logger, err)
}

func (s *Service) info(r *http.Request, message, id string) {
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, message, append(server.RequestAttrs(r.Context()),
		slog.String("actor_id", server.CurrentUser(r.Context()).ID), slog.String("event_id", id))...)
}
