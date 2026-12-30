package delivery

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/store"
)

// reportTime is how long attempts make sense to tell someone about a failure.
const reportTime = 24 * time.Hour

// hold keeps every message of a channel for a while, on all instances, because the channel
// takes none.
func (o *Outbox) hold(ctx context.Context, channel string, wait time.Duration) error {
	return o.update(ctx, `
		INSERT INTO plotgres.delivery_pauses AS p (channel, until) VALUES ($1, now() + $2::interval)
		ON CONFLICT (channel) DO UPDATE SET until = greatest(p.until, excluded.until)`, channel, wait)
}

// holdRecipient is hold for the messages to the recipient of d. None loses its last attempt, see isHeld. It does nothing
// if the recipient is gone or another one since the attempt began. The lock waits for whoever changes that now.
func (o *Outbox) holdRecipient(ctx context.Context, d claimed, wait time.Duration) error {
	return o.update(ctx, `
		INSERT INTO plotgres.recipient_pauses AS p (channel, recipient, until)
			SELECT channel, recipient, now() + $3::interval FROM plotgres.deliveries
			WHERE id = $1 AND attempts = $2 AND status = 'waiting' AND expires_at > clock_timestamp() FOR UPDATE
		ON CONFLICT (channel, recipient) DO UPDATE SET until = greatest(p.until, excluded.until)`, d.id, d.attempt, wait)
}

// isHeld is a condition in SQL for a delivery d that has to wait for the end of a pause. lastChance is the placeholder of
// that duration: the pause of a recipient does not take away the last attempt before a message expires.
func isHeld(lastChance string) string {
	return `(EXISTS (SELECT FROM plotgres.delivery_pauses p WHERE p.channel = d.channel AND p.until > now())
		OR d.expires_at - ` + lastChance + `::interval > now()
			AND EXISTS (SELECT FROM plotgres.recipient_pauses p WHERE p.channel = d.channel AND p.recipient = d.recipient AND p.until > now()))`
}

// EndPause lets messages go again, because the channel is another one now or not there any more.
func EndPause(ctx context.Context, tx pgx.Tx, channel string) error {
	if _, err := tx.Exec(ctx, "DELETE FROM plotgres.delivery_pauses WHERE channel = $1", channel); err != nil {
		return fmt.Errorf("end the pause of a channel: %w", err)
	}
	return nil
}

// Redirect is EndPause for one recipient that has another address now, to which everything that waits can go at once. What
// the old address still answers does not count, unless it took the message: the attempt is over, and the next one is made
// when its claim ends.
func Redirect(ctx context.Context, tx pgx.Tx, to Destination) error {
	_, err := tx.Exec(ctx, `
		UPDATE plotgres.deliveries SET attempts = CASE WHEN sending THEN attempts + 1 ELSE attempts END,
			next_attempt_at = CASE WHEN sending THEN next_attempt_at ELSE now() END
		WHERE channel = $1 AND recipient = $2 AND status = 'waiting'`, to.Channel, to.Recipient)
	if err != nil {
		return fmt.Errorf("end the attempts for a recipient: %w", err)
	}
	return endPauseOf(ctx, tx, to)
}

func endPauseOf(ctx context.Context, tx pgx.Tx, to Destination) error {
	if _, err := tx.Exec(ctx, "DELETE FROM plotgres.recipient_pauses WHERE channel = $1 AND recipient = $2", to.Channel, to.Recipient); err != nil {
		return fmt.Errorf("end the pause of a recipient: %w", err)
	}
	return nil
}

// Abandon ends what waits for a recipient that is gone, so that a later one with the same name does not get it. The
// messages expire now, and fail with this reason when the outbox comes to them, which also tells their owners. One that
// is on its way can still arrive, and otherwise fails for the reason of that attempt.
func Abandon(ctx context.Context, tx pgx.Tx, to Destination, reason string) error {
	_, err := tx.Exec(ctx, `
		UPDATE plotgres.deliveries SET expires_at = least(expires_at, now()), error = $3,
			next_attempt_at = CASE WHEN sending THEN next_attempt_at ELSE now() END
		WHERE channel = $1 AND recipient = $2 AND status = 'waiting'`, to.Channel, to.Recipient, reason)
	if err != nil {
		return fmt.Errorf("end the messages to a recipient: %w", err)
	}
	return endPauseOf(ctx, tx, to)
}

// finish records a failed attempt with sql, which returns the new status. $1 and $2 are the
// message and the attempt. If there is no other attempt, its owner learns of it.
func (o *Outbox) finish(ctx context.Context, d claimed, sql string, args ...any) error {
	ctx, cancel := context.WithTimeout(ctx, stepTimeout)
	defer cancel()
	reported := false
	err := store.InTx(ctx, o.db, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, sql, append([]any{d.id, d.attempt}, args...)...).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // It was cancelled or claimed again meanwhile.
		}
		if err == nil && status == "failed" {
			if reported, err = o.report(ctx, tx, d); err == nil {
				err = o.tellFinished(ctx, tx, d)
			}
		}
		return err
	})
	if err != nil {
		return fmt.Errorf("record a delivery: %w", err)
	}
	if reported {
		o.Wake(Email)
	}
	return nil
}

// report tells the owner of a message to a channel of many people that it was not sent.
// Whoever waits for an email themselves would not get this one either. A channel that is
// gone would cause one for every message, so there is one a day for each recipient.
func (o *Outbox) report(ctx context.Context, tx pgx.Tx, d claimed) (reported bool, err error) {
	if d.To.Channel == Email || !o.Has(Email) {
		return false, nil
	}
	to := Destination{Channel: Email}
	// The lock comes first, in a statement of its own, so that the next one sees what another
	// instance added for the same person meanwhile.
	err = tx.QueryRow(ctx, "SELECT email FROM plotgres.users WHERE id = $1 AND active FOR NO KEY UPDATE", d.UserID).Scan(&to.Recipient)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("find the owner of a message: %w", err)
	}
	var known bool
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT FROM plotgres.deliveries r JOIN plotgres.deliveries failed ON failed.id = r.subject_id
			WHERE r.user_id = $1 AND r.kind = 'delivery_failed' AND r.status <> 'cancelled' AND r.created_at > now() - interval '1 day'
				AND failed.channel = $2 AND failed.recipient = $3)`, d.UserID, d.To.Channel, d.To.Recipient).Scan(&known)
	if err != nil {
		return false, fmt.Errorf("look for an earlier report: %w", err)
	}
	if known {
		return false, nil
	}
	if accepted, err := o.Accepts(ctx, to); err != nil || !accepted {
		return false, err
	}
	return true, o.Add(ctx, tx, Request{To: to, Kind: Failed, UserID: d.UserID, SubjectID: d.id, Within: reportTime})
}

func composeFailed(ctx context.Context, tx pgx.Tx, r Request) (Message, error) {
	var name, channel, recipient, reason string
	err := tx.QueryRow(ctx, `
		SELECT u.name, d.channel, d.recipient, d.error FROM plotgres.users u JOIN plotgres.deliveries d ON d.user_id = u.id
		WHERE u.id = $1 AND u.email = $2 AND u.active AND d.id = $3 AND d.status = 'failed'`, r.UserID, r.To.Recipient, r.SubjectID).
		Scan(&name, &channel, &recipient, &reason)
	if errors.Is(err, pgx.ErrNoRows) {
		return Message{}, ErrObsolete
	}
	if err != nil {
		return Message{}, fmt.Errorf("find a failed delivery: %w", err)
	}
	if channel == Slack && recipient == SlackWebhook {
		recipient = "the channel of the webhook"
	}
	where, field := "Slack", "Channel"
	switch channel {
	case Teams:
		where = "Microsoft Teams"
	case Webhook:
		where, field = "a webhook", "Webhook"
	}
	return Message{
		Title:      "Plotgres could not send a message to " + where,
		Paragraphs: []string{"Hello " + name + ",", "Plotgres could not send your message to " + where + ", and will not try again."},
		Fields:     []Field{{Name: field, Value: recipient}, {Name: "Reason", Value: reason}},
		Note:       "You get this email at most once a day for each channel, even if more messages are not sent.",
	}, nil
}
