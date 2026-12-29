package alerts

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/server"
)

// compose writes the message about a check when it is sent. It returns delivery.ErrObsolete
// if nobody should get it any more: the alert was changed, paused or muted, the recipient was
// removed, the owner lost the access, or there is a newer message for the same recipient.
func (s *Service) compose(ctx context.Context, tx pgx.Tx, about delivery.Request) (delivery.Message, error) {
	alertID, err := lockForMessage(ctx, tx, about.SubjectID)
	if errors.Is(err, pgx.ErrNoRows) { // The check was deleted.
		return delivery.Message{}, delivery.ErrObsolete
	}
	if err != nil {
		return delivery.Message{}, fmt.Errorf("lock what a message is about: %w", err)
	}
	var (
		check  told
		sealed []byte
		date   []byte
		from   origin
		owner  server.User
		wanted bool
	)
	// A statement of its own, which sees what others did until the locks were free.
	err = tx.QueryRow(ctx, `
		SELECT k.state, k.value, k.row_date, k.checked_at, k.connection_id::text, read.forbid_stored_results, u.id::text, u.name, u.role,
			`+answersAgain+`,
			u.active AND s.paused_at IS NULL AND (a.muted_until IS NULL OR a.muted_until <= now()) AND k.checked_at >= a.condition_since
				AND EXISTS (SELECT FROM plotgres.alert_destinations d WHERE d.alert_id = k.alert_id AND d.channel = $2 AND d.recipient = $3)
				AND NOT EXISTS (SELECT FROM plotgres.deliveries n JOIN plotgres.alert_checks later ON later.id = n.subject_id
					WHERE n.kind = 'alert' AND later.alert_id = k.alert_id AND later.scheduled_for > k.scheduled_for AND n.channel = $2 AND n.recipient = $3)
		FROM plotgres.alert_checks k
		JOIN plotgres.connections read ON read.id = k.connection_id
		JOIN plotgres.alerts a ON a.schedule_id = k.alert_id
		JOIN plotgres.schedules s ON s.id = k.alert_id
		JOIN plotgres.users u ON u.id = s.owner_id
		WHERE k.id = $1`, about.SubjectID, about.To.Channel, about.To.Recipient).
		Scan(&check.state, &sealed, &date, &check.at, &from.connectionID, &from.forbidden, &owner.ID, &owner.Name, &owner.Role, &check.answersAgain, &wanted)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !wanted {
		return delivery.Message{}, delivery.ErrObsolete
	}
	if err != nil {
		return delivery.Message{}, fmt.Errorf("find what a message is about: %w", err)
	}
	a, err := find(ctx, tx, alertID)
	if err == nil {
		err = a.requireQuestion(ctx, tx, owner)
	}
	if err == nil {
		err = access.Require(ctx, tx, owner, from.connectionID, access.View)
	}
	if errors.Is(err, access.ErrNotFound) {
		return delivery.Message{}, delivery.ErrObsolete
	}
	if err != nil {
		return delivery.Message{}, err
	}
	check.owner = owner.Name
	if !a.forbidden && !from.forbidden {
		check.value, check.date = s.openValue(about.SubjectID, sealed), s.openDate(about.SubjectID, date)
	}
	return a.message(check, s.public), nil
}

// lockForMessage makes whoever changes or pauses the alert of a check, or deactivates its
// owner, wait until the message is written. It returns the alert, or pgx.ErrNoRows. The order
// is that of a check that is recorded.
func lockForMessage(ctx context.Context, tx pgx.Tx, checkID string) (alertID string, err error) {
	if err := tx.QueryRow(ctx, "SELECT alert_id::text FROM plotgres.alert_checks WHERE id = $1", checkID).Scan(&alertID); err != nil {
		return "", err
	}
	var ownerID string
	if err := tx.QueryRow(ctx, "SELECT owner_id::text FROM plotgres.schedules WHERE id = $1 FOR SHARE", alertID).Scan(&ownerID); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.alerts WHERE schedule_id = $1 FOR SHARE", alertID); err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, "SELECT FROM plotgres.users WHERE id = $1 FOR SHARE", ownerID)
	return alertID, err
}

// answersAgain is whether the checks before k failed, and none was triggered since the recipient
// $2, $3 was last told that all is normal. Then they had no alarm that could be over. Messages are
// deleted before checks, so one that is not there counts as sent, unless it was dropped.
const answersAgain = `(
	SELECT coalesce(bool_or(b.state = 'failed') AND NOT bool_or(b.state = 'triggered'), false) FROM plotgres.alert_checks b
	WHERE b.alert_id = k.alert_id AND b.checked_at >= a.condition_since AND b.checked_at < k.checked_at AND b.checked_at > coalesce((
		SELECT max(n.checked_at) FROM plotgres.alert_checks n
		WHERE n.alert_id = k.alert_id AND n.state = 'normal' AND n.notified AND n.checked_at < k.checked_at
			AND NOT EXISTS (SELECT FROM plotgres.deliveries m WHERE m.kind = 'alert' AND m.subject_id = n.id
				AND m.channel = $2 AND m.recipient = $3 AND m.status IN ('cancelled', 'failed'))
			AND (n.dropped = 0 OR EXISTS (SELECT FROM plotgres.deliveries m WHERE m.kind = 'alert' AND m.subject_id = n.id
				AND m.channel = $2 AND m.recipient = $3))), '-infinity'))`

// told is a check as a message has it.
type told struct {
	state State
	value string // empty if there is none, or it may not be sent
	date  string // the one of its row, or empty
	at    time.Time
	// owner is the name of the person whose alert it is.
	owner string
	// answersAgain is for a normal state after nothing but failures.
	answersAgain bool
}

// message has the name of the alert, what happened and a link. Everything else is there only
// if the owner chose it, because the recipient may not be allowed to see it in Plotgres.
func (a *alert) message(check told, public address.Public) delivery.Message {
	m := delivery.Message{
		About: &delivery.About{Kind: delivery.Alert, ID: a.id, Name: a.name, State: string(check.state), Time: check.at},
		Link:  &delivery.Link{Label: "Open the question", URL: public.To("/questions/" + a.questionID)},
		Note:  "This alert belongs to " + check.owner + ", who decides where it is sent. You need a Plotgres account to open the link.",
	}
	var what string
	switch check.state {
	case Normal:
		if check.answersAgain {
			m.Title, what = "Alert is working again: "+a.name, "Plotgres can check this alert again. Its condition is not met."
			break
		}
		m.Title, what = "Back to normal: "+a.name, "The condition of this alert is not met any more."
	case Triggered:
		m.Title, what = "Alert: "+a.name, "The condition of this alert is met."
	case Failed:
		m.Title, what = "Alert could not be checked: "+a.name, "Plotgres could not check this alert, so its condition may be met. The owner can see the reason in Plotgres, under Alerts."
	case Cancelled: // It has no messages.
	}
	m.Paragraphs = []string{what, "Checked on " + check.at.UTC().Format("2 January 2006 at 15:04") + " UTC."}
	if a.include.Question {
		m.Fields = append(m.Fields, delivery.Field{Name: "Question", Value: a.questionName})
	}
	if a.include.Condition {
		m.Fields = append(m.Fields, delivery.Field{Name: "Condition", Value: a.condition.words(a.titleOf)})
	}
	if a.include.Value && check.value != "" {
		m.About.Value = check.value
		label, value := "Rows", check.value
		if a.condition.compares() {
			label = a.titleOf(a.condition.Column)
			// The owner of an older alert chose to send the value, and nothing of a date.
			if a.condition.LatestBy == "" {
				value += " in the first row"
			} else if check.date != "" {
				value += " on " + check.date
			}
		}
		m.Fields = append(m.Fields, delivery.Field{Name: label, Value: value})
	}
	return m
}
