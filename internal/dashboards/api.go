package dashboards

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// View is a dashboard for programs, as one user sees it.
type View struct {
	Summary
	Filters []ViewFilter
	Cards   []ViewCard
}

// ViewFilter is a filter that the user may know of.
type ViewFilter = filter

// ViewCard is a card. Without a question and a body, the user may not see it or its question is gone.
type ViewCard struct {
	ID       string
	Kind     string
	Status   string
	Title    string
	Body     string
	Question *questions.Question
	// Filters are the names of those that act on it.
	Filters []string
}

// Get returns a dashboard as the user who sent the request may see it. The identifier is canonical, see
// access.ParseID, here and below.
func (s *Service) Get(r *http.Request, id string) (View, error) {
	var found body
	err := store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) {
		found, err = open(r.Context(), tx, server.CurrentUser(r.Context()), id)
		return err
	})
	return found.view(), err
}

func (b body) view() View {
	v := View{Summary: b.Summary}
	for _, f := range b.Filters {
		v.Filters = append(v.Filters, f.filter)
	}
	for _, c := range b.Cards {
		card := ViewCard{ID: c.ID, Kind: string(c.Kind), Status: string(c.Status), Title: textOf(c.Title), Body: textOf(c.Body), Question: c.Question}
		for _, m := range c.Mappings {
			card.Filters = append(card.Filters, m.Filter)
		}
		v.Cards = append(v.Cards, card)
	}
	return v
}

// Edit is what changes about a dashboard, apart from its cards and filters. What is nil stays.
type Edit struct {
	// Version is the one that was read before.
	Version     int
	Name        *string
	Description *string
	Tags        *[]string
}

func (e *Edit) validate() error {
	if e.Name != nil {
		name := strings.TrimSpace(*e.Name)
		e.Name = &name
		if err := server.CheckLine("name", name, 1, 200); err != nil {
			return err
		}
	}
	if e.Description != nil {
		if err := server.CheckText("description", *e.Description, 0, 2000); err != nil {
			return err
		}
	}
	if e.Tags != nil {
		tags, err := library.CleanTags(*e.Tags)
		if err != nil {
			return err
		}
		e.Tags = &tags
	}
	return nil
}

// Change edits a dashboard.
func (s *Service) Change(r *http.Request, id string, e Edit) (View, error) {
	if err := e.validate(); err != nil {
		return View{}, err
	}
	var saved body
	err := store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx, err := s.recheck(tx, r)
		if err != nil {
			return err
		}
		if err := lockVersion(ctx, tx, id, e.Version); err != nil {
			return err
		}
		user := server.CurrentUser(ctx)
		_, err = tx.Exec(ctx, `
			UPDATE plotgres.dashboards
			SET name = coalesce($2, name), description = coalesce($3, description), version = version + 1, updated_at = now(), updated_by = $4
			WHERE id = $1`, id, e.Name, e.Description, user.PersonID())
		if err != nil {
			return err
		}
		if e.Tags != nil {
			if err := library.WriteTags(ctx, tx, library.Dashboard, id, false, *e.Tags, nil); err != nil {
				return err
			}
		}
		public, err := isPublic(ctx, tx, id)
		if err != nil {
			return err
		}
		if saved, err = open(ctx, tx, user, id); err != nil || !public {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{Action: audit.PublicDashboardChanged, Actor: audit.CurrentUser(ctx), Target: audit.Dashboard(id, saved.Name)})
	})
	if err != nil {
		return View{}, fmt.Errorf("change a dashboard: %w", err)
	}
	s.info(r, "dashboard updated", id)
	return saved.view(), nil
}

// lockVersion locks a dashboard that the user may change. The lock on the row also protects the cards,
// which only change with it.
func lockVersion(ctx context.Context, tx pgx.Tx, id string, expected int) error {
	var version int
	err := tx.QueryRow(ctx, "SELECT version FROM plotgres.dashboards WHERE id = $1 FOR UPDATE", id).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return access.ErrNotFound
	}
	if err == nil {
		err = library.RequireDashboard(ctx, tx, server.CurrentUser(ctx), id)
	}
	if err != nil {
		return err
	}
	if version != expected {
		return ErrVersionConflict
	}
	return nil
}
