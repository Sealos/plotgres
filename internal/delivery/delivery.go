// Package delivery sends messages to people, in the background and with retries. It
// knows neither what they are about nor how they travel: a Composer writes a message at
// the moment when it is sent, and a Channel sends it.
package delivery

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/retention"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	// pollInterval is how soon an instance finds what is due for another attempt, or what
	// another instance left. New messages wake the instance that has the request.
	pollInterval = 30 * time.Second
	// pause limits how fast an instance sends, so that no server takes it for a source of spam.
	pause = time.Second
	// sendTimeout ends before the claim, so that no two instances send the same message.
	sendTimeout = 45 * time.Second
	claimTime   = 2 * time.Minute
	stepTimeout = 15 * time.Second
	// stopTimeout is for everything that is recorded when the server stops, together. It is
	// part of the 8 seconds that requests get at the same time.
	stopTimeout = 5 * time.Second
	// lastChance is how long before a message expires it is tried for the last time. That
	// leaves time for the messages before it.
	lastChance = 2 * time.Minute
	// maxReason is the length of a stored reason, which can come from another server.
	maxReason = 500
	keptDays  = 30
)

// delays between the attempts. The last one repeats until the message expires. None is
// longer than a quarter of the time that somebody waits for the message.
var delays = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour}

// Message is what to say, in a form that each channel can show in its own way. All of it
// is plain text, which the channel escapes.
type Message struct {
	Title      string
	Paragraphs []string
	// Fields are short facts, such as a value and the condition for it.
	Fields []Field
	Link   *Link
	// Note is less important than the rest.
	Note string
}

// Field is a fact with its name.
type Field struct{ Name, Value string }

// Link is something to open.
type Link struct{ Label, URL string }

// Destination is where a message goes: a channel of this package and, for Email, an
// address. For Slack it is a channel there, as the settings of Slack name it.
type Destination struct{ Channel, Recipient string }

// Channel is a way to send messages.
type Channel interface {
	Name() string
	// Accepts reports whether messages may go to this recipient now. It is false if the
	// channel is not set up.
	Accepts(ctx context.Context, recipient string) (bool, error)
	// Send returns an Error if it can say what is wrong.
	Send(ctx context.Context, recipient string, message Message) error
}

// The names of the channels, as they are stored.
const (
	Email = "email"
	Slack = "slack"
)

// SlackWebhook is the recipient for the channel of a webhook, which only Slack knows.
const SlackWebhook = "webhook"

// Error is a failed attempt. Reason is shown to administrators, so it has no secret.
type Error struct {
	Reason string
	// Permanent means that another attempt cannot help.
	Permanent bool
	// RetryAfter is how long the channel takes no message from anyone. It is 0 if the
	// channel did not say.
	RetryAfter time.Duration
}

func (e *Error) Error() string { return e.Reason }

// Kind is the reason for a message.
type Kind string

// The values are stored in the metadata database. Each one also needs a Composer, and
// words in web/src/settings/deliveries.ts.
const (
	Invitation        Kind = "invitation"         // to a user without a password
	PasswordReset     Kind = "password_reset"     // by an administrator
	PasswordForgotten Kind = "password_forgotten" // asked for at the sign-in
	// Failed tells the owner of a message to Slack that it could not be sent.
	Failed Kind = "delivery_failed"
	// Alert is to anybody, about a check of an alert. The user is the owner of the alert.
	Alert Kind = "alert"
)

// ofAccounts are the kinds about the account of a user, for SQL.
const ofAccounts = "('invitation', 'password_reset', 'password_forgotten')"

// Request is a message to be sent.
type Request struct {
	To   Destination
	Kind Kind
	// UserID is whom the message is about: the person who gets it, or the owner of what it
	// reports.
	UserID string
	// SubjectID is what else the message is about, for the Composer. It can be empty.
	SubjectID string
	// Within is how long attempts make sense.
	Within time.Duration
}

// Composer writes a message in a transaction that is committed before the message is
// sent. It returns ErrObsolete if nobody needs it any more. It must first lock whatever
// the callers of Cancel lock, so that a message is either cancelled or written, never both.
type Composer func(ctx context.Context, tx pgx.Tx, r Request) (Message, error)

// ErrObsolete cancels a message.
var ErrObsolete = errors.New("the message is not needed any more")

// Outbox stores messages and sends them.
type Outbox struct {
	db        *pgxpool.Pool
	logger    *slog.Logger
	channels  map[string]Channel
	composers map[Kind]Composer
	wake      map[string]chan struct{}
	pause     time.Duration
	stop      time.Duration
}

// New returns an Outbox for the channels that are configured.
func New(db *pgxpool.Pool, logger *slog.Logger, channels ...Channel) *Outbox {
	o := &Outbox{db: db, logger: logger, channels: map[string]Channel{}, composers: map[Kind]Composer{}, wake: map[string]chan struct{}{}, pause: pause, stop: stopTimeout}
	o.Compose(Failed, composeFailed)
	for _, channel := range channels {
		o.channels[channel.Name()] = channel
		o.wake[channel.Name()] = make(chan struct{}, 1)
	}
	return o
}

// Compose sets who writes the messages of a kind. It must be called before Run.
func (o *Outbox) Compose(kind Kind, composer Composer) { o.composers[kind] = composer }

// Has reports whether a channel is configured. Slack always is, because it can be connected
// at any time: ask Accepts.
func (o *Outbox) Has(channel string) bool { return o.channels[channel] != nil }

// Accepts reports whether a message can go there now. It can read the metadata database, so
// ask before a transaction starts.
func (o *Outbox) Accepts(ctx context.Context, to Destination) (bool, error) {
	c := o.channels[to.Channel]
	if c == nil {
		return false, nil
	}
	return c.Accepts(ctx, to.Recipient)
}

// Add stores a message in the transaction of what it is about. Call Wake after the commit.
func (o *Outbox) Add(ctx context.Context, tx pgx.Tx, r Request) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO plotgres.deliveries (channel, kind, user_id, subject_id, recipient, expires_at) VALUES ($1, $2, $3, nullif($4, '')::uuid, $5, now() + $6::interval)`,
		r.To.Channel, r.Kind, r.UserID, r.SubjectID, r.To.Recipient, r.Within)
	if err != nil {
		return fmt.Errorf("add a delivery: %w", err)
	}
	return nil
}

// Hurry makes a message that waits for another attempt due now, and reports whether there
// is one. Nothing changes if it is being sent or already due. Call Wake after the commit.
func (o *Outbox) Hurry(ctx context.Context, tx pgx.Tx, kind Kind, userID string) (bool, error) {
	tag, err := tx.Exec(ctx, `
		UPDATE plotgres.deliveries SET next_attempt_at = now()
		WHERE user_id = $1 AND kind = $2 AND status = 'waiting' AND NOT sending AND next_attempt_at > now()`, userID, kind)
	if err != nil {
		return false, fmt.Errorf("hurry a delivery: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// Cancel ends the messages about the account of a user that are still waiting. One that is being sent
// can still arrive, and is then recorded as sent.
func Cancel(ctx context.Context, tx pgx.Tx, userID string) error {
	_, err := tx.Exec(ctx, `
		UPDATE plotgres.deliveries SET status = 'cancelled', sending = false, finished_at = now()
		WHERE user_id = $1 AND status = 'waiting' AND kind IN `+ofAccounts, userID)
	if err != nil {
		return fmt.Errorf("cancel deliveries: %w", err)
	}
	return nil
}

// Wake makes this instance look for new messages now.
func (o *Outbox) Wake(channel string) {
	select {
	case o.wake[channel] <- struct{}{}:
	default: // It is awake, or the channel is not configured.
	}
}

// Run sends messages until ctx ends. One that is being sent is then given back, so that
// another instance or the next start sends it. Every instance can run it. Without a channel
// it ends at once.
func (o *Outbox) Run(ctx context.Context) {
	// What must not be cut off by the end of ctx has until this one ends.
	late, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	defer context.AfterFunc(ctx, func() { time.AfterFunc(o.stop, cancel) })()

	var wg sync.WaitGroup
	for name, channel := range o.channels {
		wg.Go(func() { o.serve(ctx, late, channel, o.wake[name]) })
	}
	wg.Wait()
}

func (o *Outbox) serve(ctx, late context.Context, channel Channel, wake <-chan struct{}) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		found, err := o.next(ctx, late, channel)
		if err != nil && ctx.Err() == nil {
			o.logger.LogAttrs(ctx, slog.LevelError, "messages could not be delivered", slog.String("channel", channel.Name()), slog.Any("error", err))
		}
		if found {
			select {
			case <-time.After(o.pause):
			case <-ctx.Done():
				return
			}
			if err == nil {
				continue
			}
		}
		select {
		case <-wake:
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}

// claimed is a message that this instance sends. attempt tells it from later claims, in
// case this one takes too long.
type claimed struct {
	Request
	id      string
	attempt int
	expired bool
}

// next sends the message that is due for the longest time, if there is one. An instance
// that dies meanwhile leaves it to be claimed again, so in rare cases it is sent twice.
// ctx ends when the server begins to stop, and late when nothing can be recorded any more.
func (o *Outbox) next(ctx, late context.Context, channel Channel) (found bool, err error) {
	// Otherwise nobody would know of a claim that is committed just when ctx ends.
	d, err := o.claim(late, channel)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("claim a delivery: %w", err)
	}
	if d.expired {
		return true, o.finish(late, d, `
			UPDATE plotgres.deliveries SET status = 'failed', sending = false, finished_at = now(), error = coalesce(error, 'It could not be sent in time.')
			WHERE id = $1 AND attempts = $2 AND status = 'waiting' RETURNING status`)
	}
	message, err := o.compose(ctx, d)
	if err == nil {
		sending, cancel := context.WithTimeout(ctx, sendTimeout)
		err = channel.Send(sending, d.To.Recipient, message)
		cancel()
	}
	switch {
	case err == nil:
		o.logger.LogAttrs(ctx, slog.LevelInfo, "message sent", d.attrs()...)
		return true, o.sent(late, d)
	case ctx.Err() != nil:
		return true, o.giveBack(late, d)
	case errors.Is(err, ErrObsolete):
		return true, o.obsolete(late, d)
	default:
		return true, o.fail(late, d, err)
	}
}

func (d claimed) attrs() []slog.Attr {
	return []slog.Attr{slog.String("delivery_id", d.id), slog.String("kind", string(d.Kind)), slog.String("user_id", d.UserID), slog.Int("attempt", d.attempt)}
}

func (o *Outbox) claim(ctx context.Context, channel Channel) (d claimed, err error) {
	ctx, cancel := context.WithTimeout(ctx, stepTimeout)
	defer cancel()
	err = store.InTx(ctx, o.db, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			WITH due AS MATERIALIZED (
				SELECT id FROM plotgres.deliveries
				WHERE status = 'waiting' AND channel = $1 AND next_attempt_at <= now()
					AND NOT EXISTS (SELECT FROM plotgres.delivery_pauses WHERE channel = $1 AND until > now())
				-- Somebody waits for the others, and one alert can have many messages.
				ORDER BY kind = 'alert', next_attempt_at LIMIT 1 FOR UPDATE SKIP LOCKED)
			UPDATE plotgres.deliveries d SET attempts = attempts + 1, sending = true, next_attempt_at = now() + $2::interval
			FROM due WHERE d.id = due.id
			RETURNING d.id, d.channel, d.user_id, coalesce(d.subject_id::text, ''), d.recipient, d.kind, d.attempts, d.expires_at <= now()`, channel.Name(), claimTime).
			Scan(&d.id, &d.To.Channel, &d.UserID, &d.SubjectID, &d.To.Recipient, &d.Kind, &d.attempt, &d.expired)
	})
	return d, err
}

func (o *Outbox) compose(ctx context.Context, d claimed) (message Message, err error) {
	composer := o.composers[d.Kind]
	if composer == nil {
		// A newer version made it, and its instances know what to say.
		return Message{}, &Error{Reason: "This version of Plotgres does not know this kind of message."}
	}
	ctx, cancel := context.WithTimeout(ctx, stepTimeout)
	defer cancel()
	err = store.InTx(ctx, o.db, func(tx pgx.Tx) error {
		if message, err = composer(ctx, tx, d.Request); err != nil {
			return err
		}
		// Only now, because the composer waited for whoever was about to cancel it.
		var waiting bool
		err := tx.QueryRow(ctx, "SELECT status = 'waiting' AND attempts = $2 FROM plotgres.deliveries WHERE id = $1", d.id, d.attempt).Scan(&waiting)
		if err == nil && !waiting {
			return ErrObsolete
		}
		return err
	})
	if err != nil {
		return Message{}, err
	}
	return message, nil
}

func (o *Outbox) fail(ctx context.Context, d claimed, cause error) error {
	failure := new(Error)
	level := slog.LevelWarn
	if !errors.As(cause, &failure) {
		failure = &Error{Reason: "Something went wrong. The server log has the details."}
		level = slog.LevelError
	}
	o.logger.LogAttrs(ctx, level, "message not sent", append(d.attrs(), slog.Any("error", cause))...)
	if failure.RetryAfter > 0 {
		if err := o.hold(ctx, d.To.Channel, failure.RetryAfter); err != nil {
			return err
		}
	}
	reason := failure.Reason
	if runes := []rune(reason); len(runes) > maxReason {
		reason = string(runes[:maxReason]) + "…"
	}
	delay := delays[min(d.attempt, len(delays))-1]
	return o.finish(ctx, d, `
		UPDATE plotgres.deliveries SET error = $4, sending = false,
			next_attempt_at = CASE WHEN $7::interval > '0' THEN now() + $7::interval
				ELSE least(now() + $5::interval, now() + (expires_at - created_at) / 4, expires_at - $6::interval) END,
			status = CASE WHEN $3 OR now() >= expires_at - $6::interval THEN 'failed' ELSE 'waiting' END,
			finished_at = CASE WHEN $3 OR now() >= expires_at - $6::interval THEN now() END
		WHERE id = $1 AND attempts = $2 AND status = 'waiting' RETURNING status`,
		failure.Permanent, reason, delay, lastChance, failure.RetryAfter)
}

// sent records what cannot be undone, so it does not matter whether the message was
// cancelled or claimed again meanwhile.
func (o *Outbox) sent(ctx context.Context, d claimed) error {
	return o.update(ctx, `
		UPDATE plotgres.deliveries SET status = 'sent', sending = false, finished_at = now(), error = NULL WHERE id = $1`, d.id)
}

func (o *Outbox) giveBack(ctx context.Context, d claimed) error {
	return o.update(ctx, `
		UPDATE plotgres.deliveries SET sending = false, next_attempt_at = now()
		WHERE id = $1 AND attempts = $2 AND status = 'waiting'`, d.id, d.attempt)
}

func (o *Outbox) obsolete(ctx context.Context, d claimed) error {
	return o.update(ctx, `
		UPDATE plotgres.deliveries SET status = 'cancelled', sending = false, finished_at = now(), error = NULL
		WHERE id = $1 AND attempts = $2 AND status = 'waiting'`, d.id, d.attempt)
}

func (o *Outbox) update(ctx context.Context, sql string, args ...any) error {
	ctx, cancel := context.WithTimeout(ctx, stepTimeout)
	defer cancel()
	err := store.InTx(ctx, o.db, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, sql, args...)
		return err
	})
	if err != nil {
		return fmt.Errorf("record a delivery: %w", err)
	}
	return nil
}

// Retention returns how long messages are listed.
func Retention() retention.Rule {
	return retention.Rule{Name: "deliveries", Table: "plotgres.deliveries", Time: "created_at", Days: keptDays}
}
