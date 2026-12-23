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
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// mostNamed is how many people are named for each connection. All of them are counted.
const mostNamed = 100

// blind is a connection whose data some people with an account do not see on a dashboard.
type blind struct {
	Connection questions.Named `json:"connection"`
	// Cards are those with its data.
	Cards []string `json:"cards"`
	// Count is how many active people do not see them. Only administrators learn who they are,
	// as in the list of users.
	Count  int               `json:"count"`
	People []questions.Named `json:"people,omitempty"`
}

// listBlind says who will not see which cards of a dashboard, for whoever shares it. What the editor does not see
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
			for _, card := range dashboard.Cards {
				if card.Question == nil {
					continue
				}
				on := card.Question.Connection
				if byID[on.ID] == nil {
					byID[on.ID], ids = &blind{Connection: questions.Named{ID: on.ID, Name: on.Name}}, append(ids, on.ID)
				}
				byID[on.ID].Cards = append(byID[on.ID].Cards, card.ID)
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
