package audit

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

const pageSize = 50

// Service shows the events.
type Service struct {
	db     *pgxpool.Pool
	logger *slog.Logger
}

// New returns a Service.
func New(db *pgxpool.Pool, logger *slog.Logger) *Service { return &Service{db, logger} }

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/audit-events", Access: server.Administrator, Handler: http.HandlerFunc(s.list)},
	}
}

type eventBody struct {
	ID         string    `json:"id"`
	OccurredAt time.Time `json:"occurred_at"`
	Action     Action    `json:"action"`
	Actor      *Named    `json:"actor"`
	Target     *Target   `json:"target"`
	Connection *Named    `json:"connection"`
	Changes    []Change  `json:"changes"`
	IPAddress  *string   `json:"ip_address"`
	// Token is there if it was done with one. Without an actor, it is a service token.
	Token *Named `json:"token"`
}

// filter turns the query of the address into conditions.
func filter(r *http.Request) (conditions []string, args []any, err error) {
	query := r.URL.Query()
	add := func(condition string, value any) {
		args = append(args, value)
		conditions = append(conditions, strings.ReplaceAll(condition, "$", fmt.Sprintf("$%d", len(args))))
	}
	if user := query.Get("user_id"); user != "" {
		id, err := access.ParseID(user)
		if err != nil {
			return nil, nil, err
		}
		add("(e.actor_id = $ OR e.target_kind = 'user' AND e.target_id = $)", id)
	}
	if kind := query.Get("kind"); kind != "" {
		actions, ok := kinds[kind]
		if !ok {
			return nil, nil, server.Invalid("invalid_kind", "There is no such kind of event.")
		}
		// Not a parameter: PostgreSQL reuses the plan of a prepared statement for every value,
		// and that one reads all the events to find a rare kind. These are constants.
		quoted := make([]string, len(actions))
		for i, action := range actions {
			quoted[i] = "'" + string(action) + "'"
		}
		conditions = append(conditions, "e.action IN ("+strings.Join(quoted, ", ")+")")
	}
	for name, condition := range map[string]string{"from": "e.occurred_at >= $", "to": "e.occurred_at < $"} {
		if value := query.Get(name); value != "" {
			at, err := time.Parse(time.RFC3339, value)
			if err != nil {
				return nil, nil, server.Invalid("invalid_"+name, "Write the time as 2026-01-31T09:30:00Z.")
			}
			add(condition, at)
		}
	}
	if value, last, found := server.ParseCursor(r); found {
		at, timeErr := time.Parse(time.RFC3339Nano, value)
		id, idErr := access.ParseID(last)
		if timeErr != nil || idErr != nil {
			return nil, nil, server.ErrInvalidCursor
		}
		args = append(args, at, id)
		conditions = append(conditions, fmt.Sprintf("(e.occurred_at, e.id) < ($%d, $%d)", len(args)-1, len(args)))
	}
	return conditions, args, nil
}

// list answers with one page, newest first. The parameter before is the
// next_before of the previous page.
func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	conditions, args, err := filter(r)
	var events []eventBody
	if err == nil {
		events, err = s.find(r.Context(), conditions, args)
	}
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	var next *string // nil on the last page
	if len(events) > pageSize {
		events = events[:pageSize]
		last := events[pageSize-1]
		cursor := server.Cursor(last.OccurredAt.UTC().Format(time.RFC3339Nano), last.ID)
		next = &cursor
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Events     []eventBody `json:"events"`
		NextBefore *string     `json:"next_before"`
	}{events, next})
}

func (s *Service) find(ctx context.Context, conditions []string, args []any) ([]eventBody, error) {
	where := strings.Join(append([]string{"true"}, conditions...), " AND ")
	rows, _ := s.db.Query(ctx, `
		SELECT e.id, e.occurred_at, e.action, e.actor_id, e.actor_name, e.target_kind, e.target_id, e.target_name,
			e.connection_id, e.connection_name, host(e.ip_address), e.token_id, e.token_name, c.fields, c.old_values, c.new_values
		FROM plotgres.audit_events e
		CROSS JOIN LATERAL (
			SELECT array_agg(field ORDER BY position) AS fields, array_agg(old_value ORDER BY position) AS old_values,
				array_agg(new_value ORDER BY position) AS new_values
			FROM plotgres.audit_event_changes WHERE event_id = e.id) c
		WHERE `+where+`
		ORDER BY e.occurred_at DESC, e.id DESC LIMIT `+fmt.Sprint(pageSize+1), args...)
	events, err := pgx.CollectRows(rows, scanEvent)
	if err != nil {
		return nil, fmt.Errorf("list audit events: %w", err)
	}
	return events, nil
}

func scanEvent(row pgx.CollectableRow) (eventBody, error) {
	var (
		e                                                                                                      = eventBody{Changes: []Change{}}
		actorID, actorName, targetKind, targetID, targetName, connectionID, connectionName, tokenID, tokenName *string
		fields                                                                                                 []string
		before, after                                                                                          []*string
	)
	err := row.Scan(&e.ID, &e.OccurredAt, &e.Action, &actorID, &actorName, &targetKind, &targetID, &targetName,
		&connectionID, &connectionName, &e.IPAddress, &tokenID, &tokenName, &fields, &before, &after)
	if err != nil {
		return eventBody{}, err
	}
	if actorID != nil {
		e.Actor = &Named{*actorID, *actorName}
	}
	if targetID != nil {
		e.Target = &Target{*targetKind, Named{*targetID, *targetName}}
	}
	if connectionID != nil {
		e.Connection = &Named{*connectionID, *connectionName}
	}
	if tokenID != nil {
		e.Token = &Named{*tokenID, *tokenName}
	}
	for i, field := range fields {
		e.Changes = append(e.Changes, Change{field, before[i], after[i]})
	}
	return e, nil
}
