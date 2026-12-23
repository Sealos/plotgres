// Package dashboards owns arrangements of questions and texts.
package dashboards

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// Service manages dashboards in the metadata database.
type Service struct {
	db      *pgxpool.Pool
	logger  *slog.Logger
	recheck access.Recheck
	// deleting is called before a dashboard is deleted, in the transaction of that.
	deleting func(ctx context.Context, tx pgx.Tx, id string) error
}

// New returns a Service. deleting is called before a dashboard is deleted, in the transaction
// of that.
func New(db *pgxpool.Pool, logger *slog.Logger, recheck access.Recheck, deleting func(ctx context.Context, tx pgx.Tx, id string) error) *Service {
	return &Service{db, logger, recheck, deleting}
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/dashboards", Access: server.SignedIn, Handler: http.HandlerFunc(s.list)},
		{Method: http.MethodPost, Path: "/api/dashboards", Access: server.Editor, Handler: http.HandlerFunc(s.create)},
		{Method: http.MethodGet, Path: "/api/dashboards/{id}", Access: server.SignedIn, Handler: http.HandlerFunc(s.get)},
		{Method: http.MethodPut, Path: "/api/dashboards/{id}", Access: server.Editor, Handler: http.HandlerFunc(s.update)},
		{Method: http.MethodDelete, Path: "/api/dashboards/{id}", Access: server.Editor, Handler: http.HandlerFunc(s.delete)},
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
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

type body struct {
	summary
	Filters []filterBody `json:"filters"`
	Cards   []cardBody   `json:"cards"`
}

func selectSummaries(ctx context.Context, db access.DB, only *string) ([]summary, error) {
	rows, _ := db.Query(ctx, `
		SELECT d.id, d.name, d.description, d.refresh_seconds, d.version, u.id, u.name, d.created_at, d.updated_at
		FROM plotgres.dashboards d JOIN plotgres.users u ON u.id = d.created_by
		WHERE $1::uuid IS NULL OR d.id = $1
		ORDER BY lower(d.name), d.id`, only)
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (d summary, err error) {
		return d, row.Scan(&d.ID, &d.Name, &d.Description, &d.RefreshSeconds, &d.Version, &d.CreatedBy.ID, &d.CreatedBy.Name, &d.CreatedAt, &d.UpdatedAt)
	})
	if err != nil {
		return nil, fmt.Errorf("find dashboards: %w", err)
	}
	return found, nil
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	found, err := selectSummaries(r.Context(), s.db, nil)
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
	found, err := selectSummaries(ctx, tx, &id)
	if err != nil {
		return body{}, err
	}
	if len(found) == 0 {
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
	return body{found[0], filters, shown}, err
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
		err = tx.QueryRow(ctx, `
			INSERT INTO plotgres.dashboards (name, description, refresh_seconds, created_by) VALUES ($1, $2, $3, $4) RETURNING id`,
			in.Name, in.Description, in.RefreshSeconds, server.CurrentUser(ctx).ID).Scan(&id)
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
		case version != in.Version:
			return "", ErrVersionConflict
		}
		_, err = tx.Exec(ctx, `
			UPDATE plotgres.dashboards
			SET name = $2, description = $3, refresh_seconds = $4, version = version + 1, updated_at = now()
			WHERE id = $1`, id, in.Name, in.Description, in.RefreshSeconds)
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
			// Also before the first look at the questions, so that they stay the same from then on.
			if err := lockQuestions(ctx, tx, id); err != nil {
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
			saved, err = open(ctx, tx, user, id)
			return err
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("save dashboard: %w", err))
		return
	}
	s.info(r, event, saved.ID)
	server.WriteJSON(w, status, saved)
}

func (s *Service) delete(w http.ResponseWriter, r *http.Request) {
	id, err := access.PathID(r, "id")
	if err == nil {
		err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
			ctx, err := s.recheck(tx, r)
			if err != nil {
				return err
			}
			// Locked first, so that nobody adds what deleting would miss.
			if _, err := tx.Exec(ctx, "SELECT FROM plotgres.dashboards WHERE id = $1 FOR UPDATE", id); err != nil {
				return err
			}
			if err := s.deleting(ctx, tx, id); err != nil {
				return err
			}
			var name string
			err = tx.QueryRow(ctx, "DELETE FROM plotgres.dashboards WHERE id = $1 RETURNING name", id).Scan(&name)
			if errors.Is(err, pgx.ErrNoRows) {
				return access.ErrNotFound
			}
			if err != nil {
				return err
			}
			return audit.Record(ctx, tx, audit.Event{
				Action: audit.DashboardDeleted, Actor: audit.CurrentUser(ctx), Target: audit.Dashboard(id, name),
			})
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("delete dashboard: %w", err))
		return
	}
	s.info(r, "dashboard deleted", id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) fail(w http.ResponseWriter, r *http.Request, err error) {
	server.WriteFailure(w, r, s.logger, err)
}

func (s *Service) info(r *http.Request, event, id string) {
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, event, append(server.RequestAttrs(r.Context()),
		slog.String("actor_id", server.CurrentUser(r.Context()).ID), slog.String("dashboard_id", id))...)
}
