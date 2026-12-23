// Package dashboards owns arrangements of questions and texts.
package dashboards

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
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// Service manages dashboards in the metadata database.
type Service struct {
	db      *pgxpool.Pool
	logger  *slog.Logger
	recheck access.Recheck
}

// New returns a Service.
func New(db *pgxpool.Pool, logger *slog.Logger, recheck access.Recheck) *Service {
	return &Service{db, logger, recheck}
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/dashboards", Access: server.SignedIn, Handler: http.HandlerFunc(s.list)},
		{Method: http.MethodPost, Path: "/api/dashboards", Access: server.Editor, Handler: http.HandlerFunc(s.create)},
		{Method: http.MethodGet, Path: "/api/dashboards/{id}", Access: server.SignedIn, Handler: http.HandlerFunc(s.get)},
		{Method: http.MethodPut, Path: "/api/dashboards/{id}", Access: server.Editor, Handler: http.HandlerFunc(s.update)},
		{Method: http.MethodGet, Path: "/api/questions/{id}/usage", Access: server.SignedIn, Handler: http.HandlerFunc(s.usageOfQuestion)},
		{Method: http.MethodGet, Path: "/api/dashboards/{id}/usage", Access: server.SignedIn, Handler: http.HandlerFunc(s.usageOfDashboard)},
		{Method: http.MethodGet, Path: "/api/dashboards/{id}/audience", Access: server.Editor, Handler: http.HandlerFunc(s.listBlind)},
	}
}

// summary is a dashboard in the list.
type summary struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	Description    string          `json:"description"`
	RefreshSeconds *int            `json:"refresh_seconds"`
	Version        int             `json:"version"`
	CreatedBy      questions.Named `json:"created_by"`
	// FolderID is library.Personal if only the owner and administrators may know about the dashboard.
	FolderID  string          `json:"folder_id"`
	Owner     questions.Named `json:"owner"`
	Tags      []string        `json:"tags"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
	// UpdatedBy is who changed it last, or nil if nobody knows.
	UpdatedBy *questions.Named `json:"updated_by"`
	// Favourite is whether the user who asks marked it.
	Favourite bool `json:"favourite"`
}

type body struct {
	summary
	Filters []filterBody `json:"filters"`
	Cards   []cardBody   `json:"cards"`
	// Ask has the names of administrators if the person has no access to a card.
	Ask []string `json:"ask,omitempty"`
}

// selectSummaries returns the dashboards for which a condition is true, whose alias is d. $1 is the user
// who asks. What is in the archive is never there.
func selectSummaries(ctx context.Context, db access.DB, condition string, args ...any) ([]summary, error) {
	rows, _ := db.Query(ctx, `
		SELECT d.id, d.name, d.description, d.refresh_seconds, d.version, u.id, u.name, `+library.FolderOf("d")+`, o.id, o.name, `+library.TagsOf(library.Dashboard, "d.id")+`, d.created_at, d.updated_at, e.id, e.name, `+library.FavouriteOf(library.Dashboard, "d.id", "$1")+`
		FROM plotgres.dashboards d JOIN plotgres.users u ON u.id = d.created_by
		JOIN plotgres.users o ON o.id = `+library.OwnerOf("d")+`
		LEFT JOIN plotgres.users e ON e.id = `+library.EditorOf("d")+`
		WHERE d.archived_at IS NULL AND `+condition+`
		ORDER BY lower(d.name), d.id`, args...)
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (d summary, err error) {
		var editorID, editorName *string
		err = row.Scan(&d.ID, &d.Name, &d.Description, &d.RefreshSeconds, &d.Version, &d.CreatedBy.ID, &d.CreatedBy.Name, &d.FolderID, &d.Owner.ID, &d.Owner.Name, &d.Tags, &d.CreatedAt, &d.UpdatedAt, &editorID, &editorName, &d.Favourite)
		d.UpdatedBy = questions.NamedOrNil(editorID, editorName)
		return d, err
	})
	if err != nil {
		return nil, fmt.Errorf("find dashboards: %w", err)
	}
	return found, nil
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	found, err := selectSummaries(r.Context(), s.db, library.Listed("d", "$1"), server.CurrentUser(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Dashboards []summary `json:"dashboards"`
	}{found})
}

// open returns a dashboard as this user may see it. tx must be a snapshot, or have
// locked the dashboard and its questions.
func open(ctx context.Context, tx pgx.Tx, user server.User, id string) (body, error) {
	found, err := selectSummaries(ctx, tx, "d.id = $2", user.ID, id)
	if err != nil {
		return body{}, err
	}
	if len(found) == 0 || !library.MaySee(user, found[0].FolderID, found[0].Owner.ID) {
		return body{}, access.ErrNotFound
	}
	cards, err := findCards(ctx, tx, id)
	if err != nil {
		return body{}, err
	}
	shown, err := show(ctx, tx, user, cards)
	if err != nil {
		return body{}, err
	}
	filters, err := showFilters(ctx, tx, id, shown)
	b := body{summary: found[0], Filters: filters, Cards: shown}
	if err == nil && slices.ContainsFunc(shown, func(c cardBody) bool { return c.Status == statusNoAccess }) {
		b.Ask, err = whomToAsk(ctx, tx)
	}
	return b, err
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) {
	id, err := access.PathID(r, "id")
	var dashboard body
	if err == nil {
		err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) {
			dashboard, err = open(r.Context(), tx, server.CurrentUser(r.Context()), id)
			return err
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, dashboard)
}

// input is a dashboard as an editor sends it, with all of its cards.
type input struct {
	Name           string `json:"name"`
	Description    string `json:"description"`
	RefreshSeconds *int   `json:"refresh_seconds"`
	// Filters stay as they are if they are left out.
	Filters *[]filter `json:"filters"`
	// KnownFilters are the IDs of those that the editor had seen. Without it, none is removed.
	KnownFilters []string    `json:"known_filters"`
	Cards        []cardInput `json:"cards"`
	// FolderID is where a new dashboard goes, or empty for the folder at the top. It is ignored for others.
	FolderID string `json:"folder_id"`
	// Tags stay as they are if they are left out.
	Tags *[]string `json:"tags"`
	// KnownTags are those from which the editor began, see library.WriteTags.
	KnownTags []string `json:"known_tags"`
	// Version is the one that was edited. It is ignored for a new dashboard.
	Version int `json:"version"`
}

func (in *input) validate() error {
	in.Name = strings.TrimSpace(in.Name)
	if err := errors.Join(
		server.CheckLine("name", in.Name, 1, 200),
		server.CheckText("description", in.Description, 0, 2000),
	); err != nil {
		return err
	}
	if in.RefreshSeconds != nil {
		if err := server.CheckNumber("refresh_seconds", *in.RefreshSeconds, 10, 86400); err != nil {
			return err
		}
	}
	if in.Tags != nil {
		tags, err := library.CleanTags(*in.Tags)
		if err != nil {
			return err
		}
		in.Tags = &tags
	}
	if in.Filters != nil {
		if err := validateFilters(*in.Filters); err != nil {
			return err
		}
	}
	return validateCards(in.Cards)
}

// ErrVersionConflict is for a request that was made for another version of a dashboard.
var ErrVersionConflict = &server.APIError{Status: http.StatusConflict, Code: "version_conflict",
	Message: "Someone else changed this dashboard in the meantime. Load it again to see the changes."}

func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	s.save(w, r, http.StatusCreated, "dashboard created", func(ctx context.Context, tx pgx.Tx, in input) (id string, err error) {
		folderID, err := library.Place(ctx, tx, in.FolderID)
		if err != nil {
			return "", err
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO plotgres.dashboards (name, description, refresh_seconds, folder_id, created_by, owner_id) VALUES ($1, $2, $3, $4, $5, $5) RETURNING id`,
			in.Name, in.Description, in.RefreshSeconds, folderID, server.CurrentUser(ctx).ID).Scan(&id)
		return id, err
	})
}

func (s *Service) update(w http.ResponseWriter, r *http.Request) {
	s.save(w, r, http.StatusOK, "dashboard updated", func(ctx context.Context, tx pgx.Tx, in input) (string, error) {
		id, err := access.PathID(r, "id")
		if err != nil {
			return "", err
		}
		// The lock on the row also protects the cards, which only change with it.
		var version int
		err = tx.QueryRow(ctx, "SELECT version FROM plotgres.dashboards WHERE id = $1 FOR UPDATE", id).Scan(&version)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return "", access.ErrNotFound
		case err != nil:
			return "", err
		}
		if err := library.RequireDashboard(ctx, tx, server.CurrentUser(ctx), id); err != nil {
			return "", err
		}
		if version != in.Version {
			return "", ErrVersionConflict
		}
		_, err = tx.Exec(ctx, `
			UPDATE plotgres.dashboards
			SET name = $2, description = $3, refresh_seconds = $4, version = version + 1, updated_at = now(), updated_by = $5
			WHERE id = $1`, id, in.Name, in.Description, in.RefreshSeconds, server.CurrentUser(ctx).ID)
		return id, err
	})
}

// save writes a dashboard. write stores its own row.
func (s *Service) save(w http.ResponseWriter, r *http.Request, status int, event string,
	write func(ctx context.Context, tx pgx.Tx, in input) (id string, err error)) {
	var in input
	if !server.ReadJSON(w, r, &in) {
		return
	}
	var saved body
	err := in.validate()
	if err == nil {
		err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
			ctx, err := s.recheck(tx, r)
			if err != nil {
				return err
			}
			user := server.CurrentUser(ctx)
			id, err := write(ctx, tx, in)
			if err != nil {
				return err
			}
			if in.Tags != nil {
				if err := library.WriteTags(ctx, tx, library.Dashboard, id, r.Method == http.MethodPost, *in.Tags, in.KnownTags); err != nil {
					return err
				}
			}
			// Also before the first look at the questions, so that they stay the same from then on.
			if err := lockQuestions(ctx, tx, id); err != nil {
				return err
			}
			// Also if the change removes the card that a link is for.
			public, err := isPublic(ctx, tx, id)
			if err != nil {
				return err
			}
			old, err := findFilterState(ctx, tx, user, id)
			if err != nil {
				return err
			}
			ids, err := writeCards(ctx, tx, user, id, in.Cards)
			if err != nil {
				return err
			}
			if err := lockQuestions(ctx, tx, id); err != nil {
				return err
			}
			if err := writeFilters(ctx, tx, user, id, old, in, ids); err != nil {
				return err
			}
			if saved, err = open(ctx, tx, user, id); err != nil || !public {
				return err
			}
			return audit.Record(ctx, tx, audit.Event{
				Action: audit.PublicDashboardChanged, Actor: audit.CurrentUser(ctx), Target: audit.Dashboard(id, saved.Name),
			})
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("save dashboard: %w", err))
		return
	}
	s.info(r, event, saved.ID)
	server.WriteJSON(w, status, saved)
}

// isPublic reports whether a dashboard has a public link, and is neither private nor in the
// archive. Its changes are then in the audit log, because people without an account see them.
func isPublic(ctx context.Context, tx pgx.Tx, id string) (public bool, err error) {
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT FROM plotgres.share_links l JOIN plotgres.dashboards d ON d.id = l.dashboard_id
		WHERE d.id = $1 AND d.folder_id IS NOT NULL AND d.archived_at IS NULL)`, id).Scan(&public); err != nil {
		return false, fmt.Errorf("find the public links of a dashboard: %w", err)
	}
	return public, nil
}

func (s *Service) fail(w http.ResponseWriter, r *http.Request, err error) {
	server.WriteFailure(w, r, s.logger, err)
}

func (s *Service) info(r *http.Request, event, id string) {
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, event, append(server.RequestAttrs(r.Context()),
		slog.String("actor_id", server.CurrentUser(r.Context()).ID), slog.String("dashboard_id", id))...)
}
