package delivery

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

const pageSize = 50

// Routes returns the endpoints of this package.
func (o *Outbox) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/deliveries", Access: server.Administrator, Handler: http.HandlerFunc(o.list)},
	}
}

type deliveryBody struct {
	ID        string    `json:"id"`
	Channel   string    `json:"channel"`
	Kind      Kind      `json:"kind"`
	User      userBody  `json:"user"`
	Recipient string    `json:"recipient"`
	Status    string    `json:"status"`
	Attempts  int       `json:"attempts"`
	CreatedAt time.Time `json:"created_at"`
	// NextAttemptAt is nil unless the message is waiting, and also while it is being sent.
	NextAttemptAt *time.Time `json:"next_attempt_at"`
	FinishedAt    *time.Time `json:"finished_at"`
	// Error is why the last attempt failed.
	Error *string `json:"error"`
}

type userBody struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// list answers with one page, newest first. The parameter before is the next_before of
// the previous page. user_id asks for those about the account of one user.
func (o *Outbox) list(w http.ResponseWriter, r *http.Request) {
	deliveries, err := o.find(r)
	if err != nil {
		server.WriteFailure(w, r, o.logger, err)
		return
	}
	var next *string // nil on the last page
	if len(deliveries) > pageSize {
		deliveries = deliveries[:pageSize]
		last := deliveries[pageSize-1]
		cursor := server.Cursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID)
		next = &cursor
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Deliveries []deliveryBody `json:"deliveries"`
		NextBefore *string        `json:"next_before"`
	}{deliveries, next})
}

func (o *Outbox) find(r *http.Request) ([]deliveryBody, error) {
	where, args := "true", []any{}
	if user := r.URL.Query().Get("user_id"); user != "" {
		id, err := access.ParseID(user)
		if err != nil {
			return nil, err
		}
		where, args = "d.user_id = $1 AND d.kind IN "+ofAccounts, append(args, id)
	}
	if value, last, found := server.ParseCursor(r); found {
		at, timeErr := time.Parse(time.RFC3339Nano, value)
		id, idErr := access.ParseID(last)
		if timeErr != nil || idErr != nil {
			return nil, server.ErrInvalidCursor
		}
		args = append(args, at, id)
		where += fmt.Sprintf(" AND (d.created_at, d.id) < ($%d, $%d)", len(args)-1, len(args))
	}
	return o.query(r.Context(), where, args)
}

func (o *Outbox) query(ctx context.Context, where string, args []any) ([]deliveryBody, error) {
	rows, _ := o.db.Query(ctx, `
		SELECT d.id, d.channel, d.kind, d.user_id, u.name, d.recipient, d.status, d.attempts, d.created_at,
			CASE WHEN d.status = 'waiting' AND NOT d.sending THEN d.next_attempt_at END, d.finished_at, d.error
		FROM plotgres.deliveries d JOIN plotgres.users u ON u.id = d.user_id
		WHERE `+where+`
		ORDER BY d.created_at DESC, d.id DESC LIMIT `+fmt.Sprint(pageSize+1), args...)
	deliveries, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (d deliveryBody, err error) {
		err = row.Scan(&d.ID, &d.Channel, &d.Kind, &d.User.ID, &d.User.Name, &d.Recipient, &d.Status, &d.Attempts, &d.CreatedAt,
			&d.NextAttemptAt, &d.FinishedAt, &d.Error)
		return d, err
	})
	if err != nil {
		return nil, fmt.Errorf("list deliveries: %w", err)
	}
	return deliveries, nil
}
