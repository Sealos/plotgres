package auth

import (
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/server"
)

// maxPeople is how many people are offered. Any other address can still be typed.
const maxPeople = 1000

type addressee struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// listPeople answers with the people to whom an alert or a report can go by email, for choosing them. Only editors and
// administrators learn the addresses of others. Nobody is there if this Plotgres cannot send them email.
func (s *Service) listPeople(w http.ResponseWriter, r *http.Request) {
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	people := []addressee{}
	if s.outbox.Has(delivery.Email) {
		rows, _ := s.db.Query(ctx, `
			SELECT name, email FROM plotgres.users WHERE active AND (id = $1 OR $2)
			ORDER BY id <> $1, lower(name), id LIMIT $3`, user.ID, user.Role != server.RoleViewer, maxPeople)
		all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[addressee])
		if err != nil {
			s.fail(w, r, fmt.Errorf("list people: %w", err))
			return
		}
		for _, person := range all {
			accepted, err := s.outbox.Accepts(ctx, delivery.Destination{Channel: delivery.Email, Recipient: person.Email})
			if err != nil {
				s.fail(w, r, err)
				return
			}
			if accepted {
				people = append(people, person)
			}
		}
	}
	server.WriteJSON(w, http.StatusOK, struct {
		// People begin with the one who asks.
		People []addressee `json:"people"`
	}{people})
}
