package alerts

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/server"
)

// compose writes the message about a check when it is sent. It returns delivery.ErrObsolete
// if nobody should get it any more: the alert was changed, paused or muted, the recipient was
// removed, the owner lost the access, or there is a newer message for the same recipient.
func (s *Service) compose(ctx context.Context, tx pgx.Tx, about delivery.Request) (delivery.Message, error) {
	var (
		alertID   string
		state     State
		sealed    []byte
		checkedAt time.Time
		owner     server.User
		wanted    bool
	)
	// The locks make whoever changes the alert, or deactivates the owner, wait.
	err := tx.QueryRow(ctx, `
		SELECT k.alert_id::text, k.state, k.value, k.checked_at, u.id::text, u.role,
			u.active AND s.paused_at IS NULL AND (a.muted_until IS NULL OR a.muted_until <= now()) AND k.checked_at >= a.condition_since
				AND EXISTS (SELECT FROM plotgres.alert_destinations d WHERE d.alert_id = k.alert_id AND d.channel = $2 AND d.recipient = $3)
				AND NOT EXISTS (SELECT FROM plotgres.deliveries n JOIN plotgres.alert_checks later ON later.id = n.subject_id
					WHERE n.kind = 'alert' AND later.alert_id = k.alert_id AND later.scheduled_for > k.scheduled_for AND n.channel = $2 AND n.recipient = $3)
		FROM plotgres.alert_checks k
		JOIN plotgres.alerts a ON a.schedule_id = k.alert_id
		JOIN plotgres.schedules s ON s.id = k.alert_id
		JOIN plotgres.users u ON u.id = s.owner_id
		WHERE k.id = $1 FOR SHARE OF a, u`, about.SubjectID, about.To.Channel, about.To.Recipient).
		Scan(&alertID, &state, &sealed, &checkedAt, &owner.ID, &owner.Role, &wanted)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !wanted { // Without a row, the check was deleted.
		return delivery.Message{}, delivery.ErrObsolete
	}
	if err != nil {
		return delivery.Message{}, fmt.Errorf("find what a message is about: %w", err)
	}
	a, err := find(ctx, tx, alertID)
	if err == nil {
		err = access.Require(ctx, tx, owner, a.connectionID, access.View)
	}
	if errors.Is(err, access.ErrNotFound) {
		return delivery.Message{}, delivery.ErrObsolete
	}
	if err != nil {
		return delivery.Message{}, err
	}
	value := s.openValue(about.SubjectID, sealed)
	if a.forbidden {
		value = ""
	}
	return a.message(state, value, checkedAt, s.publicOrigin), nil
}

// message has the name of the alert, what happened and a link. Everything else is there only
// if the owner chose it, because the recipient may not be allowed to see it in Plotgres.
func (a *alert) message(state State, value string, at time.Time, origin string) delivery.Message {
	m := delivery.Message{
		Link: &delivery.Link{Label: "Open the question", URL: origin + "/questions/" + a.questionID},
		Note: "Someone set up this alert in Plotgres and chose to send it here. You need an account there to open the link.",
	}
	var what string
	switch state {
	case Normal:
		m.Title, what = "Back to normal: "+a.name, "The condition of this alert is not met any more."
	case Triggered:
		m.Title, what = "Alert: "+a.name, "The condition of this alert is met."
	case Failed:
		m.Title, what = "Alert without an answer: "+a.name, "Plotgres could not check this alert, so nobody knows whether its condition is met."
	}
	m.Paragraphs = []string{what, "Checked on " + at.UTC().Format("2 January 2006 at 15:04") + " UTC."}
	if a.include.Question {
		m.Fields = append(m.Fields, delivery.Field{Name: "Question", Value: a.questionName})
	}
	if a.include.Condition {
		m.Fields = append(m.Fields, delivery.Field{Name: "Condition", Value: a.condition.words()})
	}
	if a.include.Value && value != "" {
		label := "Rows"
		if a.condition.compares() {
			label = a.condition.Column
		}
		m.Fields = append(m.Fields, delivery.Field{Name: label, Value: value})
	}
	return m
}
