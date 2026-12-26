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

// postpone keeps the other messages to a recipient for a while, without giving up the last attempt of any.
func (o *Outbox) postpone(ctx context.Context, d claimed, wait time.Duration) error {
	return o.update(ctx, `
		UPDATE plotgres.deliveries SET next_attempt_at = greatest(next_attempt_at, least(now() + $4::interval, expires_at - $5::interval))
		WHERE channel = $1 AND recipient = $2 AND id <> $3 AND status = 'waiting' AND NOT sending`,
		d.To.Channel, d.To.Recipient, d.id, wait, lastChance)
}

// EndPause lets messages go again, because the channel is another one now or not there any more.
func EndPause(ctx context.Context, tx pgx.Tx, channel string) error {
	if _, err := tx.Exec(ctx, "DELETE FROM plotgres.delivery_pauses WHERE channel = $1", channel); err != nil {
		return fmt.Errorf("end the pause of a channel: %w", err)
	}
	return nil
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
