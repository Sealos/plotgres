package dashboards

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// mostNamed is how many people are named for each connection. All of them are counted.
const mostNamed = 100

// blind is a connection whose data some people with an account do not see on a dashboard, or in the lists of its filters.
type blind struct {
	Connection questions.Named `json:"connection"`
	// Cards are those with its data.
	Cards []string `json:"cards"`
	// Filters are those whose list of values comes from it. These people do not get the list.
	Filters []string `json:"filters"`
	// Count is how many active people do not see them. Only administrators learn who they are,
	// as in the list of users.
	Count  int               `json:"count"`
	People []questions.Named `json:"people,omitempty"`
}

// listBlind says who will not see which cards of a dashboard, and not get which lists of its filters, for whoever shares it. What the editor does not see
// themselves is left out.
func (s *Service) listBlind(w http.ResponseWriter, r *http.Request) {
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	answer := struct {
		Connections []*blind `json:"connections"`
	}{[]*blind{}}
	id, err := access.PathID(r, "id")
	if err == nil {
		err = store.InSnapshot(ctx, s.db, func(tx pgx.Tx) error {
			dashboard, err := open(ctx, tx, user, id)
			if err != nil || dashboard.FolderID == library.Personal {
				return err // Nobody else opens a private one.
			}
			byID, ids := map[string]*blind{}, []string{}
			on := func(connection questions.Named) *blind {
				if byID[connection.ID] == nil {
					byID[connection.ID], ids = &blind{Connection: connection, Cards: []string{}, Filters: []string{}}, append(ids, connection.ID)
				}
				return byID[connection.ID]
			}
			for _, card := range dashboard.Cards {
				if card.Question == nil {
					continue
				}
				from := on(questions.Named{ID: card.Question.Connection.ID, Name: card.Question.Connection.Name})
				from.Cards = append(from.Cards, card.ID)
			}
			for _, f := range dashboard.Filters {
				source, err := sourceOfList(ctx, tx, user, f.Choices)
				if err != nil {
					return err
				}
				if source != nil {
					from := on(*source)
					from.Filters = append(from.Filters, f.ID)
				}
			}
			without, err := access.WithoutView(ctx, tx, ids)
			if err != nil {
				return err
			}
			for _, id := range ids {
				people := without[id]
				if len(people) == 0 {
					continue
				}
				found := byID[id]
				found.Count = len(people)
				if user.Role == server.RoleAdministrator {
					for _, p := range people[:min(len(people), mostNamed)] {
						found.People = append(found.People, questions.Named{ID: p.ID, Name: p.Name})
					}
				}
				answer.Connections = append(answer.Connections, found)
			}
			slices.SortFunc(answer.Connections, func(a, b *blind) int {
				return cmp.Or(strings.Compare(strings.ToLower(a.Connection.Name), strings.ToLower(b.Connection.Name)), strings.Compare(a.Connection.ID, b.Connection.ID))
			})
			return nil
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, answer)
}

// sourceOfList returns the connection that a list reads, or nil if it reads none or the user may not know which one.
func sourceOfList(ctx context.Context, tx pgx.Tx, user server.User, c *parameters.Choices) (*questions.Named, error) {
	switch {
	case c == nil || c.Hidden:
		return nil, nil //nolint:nilnil // This is no error.
	case c.From == parameters.FromQuestion && c.QuestionID != "":
		q, _, err := questions.Open(ctx, tx, user, c.QuestionID)
		if err != nil {
			return nil, err
		}
		return &questions.Named{ID: q.Connection.ID, Name: q.Connection.Name}, nil
	case c.From == parameters.FromColumn && c.ConnectionID != "":
		found := questions.Named{ID: c.ConnectionID}
		if err := tx.QueryRow(ctx, "SELECT name FROM plotgres.connections WHERE id = $1", c.ConnectionID).Scan(&found.Name); err != nil {
			return nil, fmt.Errorf("find the connection of a list: %w", err)
		}
		return &found, nil
	}
	return nil, nil //nolint:nilnil // It is written by hand, or its source is gone.
}

// whomToAsk returns the names of up to three administrators, for somebody who has no access to a
// card.
func whomToAsk(ctx context.Context, tx pgx.Tx) ([]string, error) {
	rows, _ := tx.Query(ctx, "SELECT name FROM plotgres.users WHERE active AND role = 'administrator' ORDER BY created_at, id LIMIT 3")
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("find administrators: %w", err)
	}
	return names, nil
}
