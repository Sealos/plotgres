// Package delivery sends messages to people, in the background and with retries. It
// knows neither what they are about nor how they travel: a Composer writes a message at
// the moment when it is sent, and a Channel sends it.
package delivery

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/afterwards"
	"github.com/Sealos/plotgres/internal/guard"
	"github.com/Sealos/plotgres/internal/retention"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	// pollInterval is how soon an instance finds what is due for another attempt, or what
	// another instance left. New messages wake the instance that has the request.
	pollInterval = 30 * time.Second
	// lookInterval is the same while the jobs of a call go on, which make messages.
	lookInterval = time.Second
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
	// ID is the same at every attempt, so that a receiver can recognise a message that it has
	// already. The Outbox sets it.
	ID string
	// About is for channels that programs read. It is nil if there is nothing to say.
	About *About
	Title string
	// Heading stands above the rest of a long message. It is empty for most.
	Heading    string
	Paragraphs []string
	// Fields are short facts, such as a value and the condition for it.
	Fields   []Field
	Sections []Section
	Link     *Link
	// Note is less important than the rest.
	Note  string
	Files []File
}

// About is what a message is about, for programs.
type About struct {
	Kind     Kind
	ID, Name string
	// State is that of an alert. Value is what its check found, if it may be sent.
	State, Value string
	Time         time.Time
}

// Field is a fact with its name.
type Field struct{ Name, Value string }

// Link is something to open.
type Link struct{ Label, URL string }

// Destination is where a message goes: a channel of this package and, for Email, an
// address. For Slack it is a channel there, as the settings of Slack name it, and for Teams
// and Webhook the name that an administrator gave to the address, which is a secret.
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
	Email   = "email"
	Slack   = "slack"
	Teams   = "teams"
	Webhook = "webhook"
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
	// OnlyRecipient means that RetryAfter is about this recipient and not about the channel, because
	// its recipients have nothing to do with each other. The usual delay is then the least.
	OnlyRecipient bool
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
	// Failed tells the owner of a message that is no email that it could not be sent.
	Failed Kind = "delivery_failed"
	// Alert is to anybody, about a check of an alert. The user is the owner of the alert.
	Alert Kind = "alert"
	// Report is to anybody, about a run of a report. The user is the owner of the report.
	Report Kind = "report"
)

// ofAccounts are the kinds about the account of a user, for SQL.
const ofAccounts = "('invitation', 'password_reset', 'password_forgotten')"

func isOfAccount(kind Kind) bool {
	return kind == Invitation || kind == PasswordReset || kind == PasswordForgotten
}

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
	finished  map[Kind]Finisher
	wake      map[string]chan func()
	lines     map[string]*line
	// Afterwards counts the calls of Wake after which nobody has looked yet, and what others add who end with one.
	Afterwards afterwards.Work
	pause      time.Duration
	stop       time.Duration
}

// New returns an Outbox for the channels that are configured.
func New(db *pgxpool.Pool, logger *slog.Logger, channels ...Channel) *Outbox {
	o := &Outbox{db: db, logger: logger, channels: map[string]Channel{}, composers: map[Kind]Composer{}, finished: map[Kind]Finisher{}, wake: map[string]chan func(){}, lines: map[string]*line{}, pause: pause, stop: stopTimeout}
	o.Compose(Failed, composeFailed)
	for _, channel := range channels {
		o.channels[channel.Name()] = channel
		o.wake[channel.Name()] = make(chan func(), 1)
		o.lines[channel.Name()] = &line{place: make(chan struct{}, 1)}
	}
	return o
}

// Compose sets who writes the messages of a kind. It must be called before Run.
func (o *Outbox) Compose(kind Kind, composer Composer) { o.composers[kind] = composer }

// Finisher is told that no other attempt is made for a message, in the transaction that
// records it.
type Finisher func(ctx context.Context, tx pgx.Tx, r Request) error

// WhenFinished sets who is told about the end of the messages of a kind. It must be called
// before Run.
func (o *Outbox) WhenFinished(kind Kind, finisher Finisher) { o.finished[kind] = finisher }

func (o *Outbox) tellFinished(ctx context.Context, tx pgx.Tx, d claimed) error {
	if finisher := o.finished[d.Kind]; finisher != nil {
		return finisher(ctx, tx, d.Request)
	}
	return nil
}

// SendNow sends a message at once, for somebody who waits for it. There is no other attempt,
// and it is not on the list. It returns an Error if it can say what is wrong.
func (o *Outbox) SendNow(ctx context.Context, to Destination, message Message) error {
	c := o.channels[to.Channel]
	if c == nil {
		return &Error{Reason: "Plotgres is not set up to send messages through this channel.", Permanent: true}
	}
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	message.ID = rand.Text()
	return c.Send(ctx, to.Recipient, message)
}

// messagesPerDay is how many messages of one kind the work of one person makes in a day. It
// keeps one person from filling the queue for everybody, and the inbox of somebody else.
const messagesPerDay = 200

// Room returns how many more messages of a kind may be made for a person now. Others who ask
// for the same wait until the transaction ends. A message that was cancelled reached nobody,
// so it does not count.
func Room(ctx context.Context, tx pgx.Tx, kind Kind, userID string) (int, error) {
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('plotgres messages of ' || $1::text || 's of ' || $2::text, 0))", kind, userID); err != nil {
		return 0, fmt.Errorf("lock the messages of a person: %w", err)
	}
	var made int
	err := tx.QueryRow(ctx, `
		SELECT count(*) FROM plotgres.deliveries
		WHERE user_id = $1 AND kind = $2 AND status <> 'cancelled' AND created_at > now() - interval '1 day'`, userID, kind).Scan(&made)
	if err != nil {
		return 0, fmt.Errorf("count the messages of a person: %w", err)
	}
	return max(0, messagesPerDay-made), nil
}

// Has reports whether a channel is configured. All but Email always are, because they can be
// connected at any time: ask Accepts.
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
	end := o.Afterwards.Begin()
	select {
	case o.wake[channel] <- end: // Whoever takes it calls it once nothing is due.
	default: // Somebody will look anyway, or the channel is not configured.
		end()
	}
}

// Run sends messages until ctx ends. One that is being sent is then given back, so that
// another instance or the next start sends it. Every instance can run it. Without a channel
// it ends at once.
func (o *Outbox) Run(ctx context.Context) { o.run(ctx, everything) }

// RunForPeople is Run for an installation where nothing runs by itself. When somebody calls Wake, it sends the messages about
// accounts, because a person waits for them, and tries again for as long as the process runs. The others stay for SendDue.
func (o *Outbox) RunForPeople(ctx context.Context) { o.run(ctx, onlyPeople) }

// SendDue sends what is due, and what becomes due until noMore is closed. It begins nothing after begin ends. A message that
// is being sent then has the rest of limit, which is for all of it, and some more to be recorded, because it can arrive
// twice if it is cut off. Only the end of ctx does that, which is that of the server. It returns how many messages were sent.
//
// It does not listen to Wake, which others may hear in its place.
func (o *Outbox) SendDue(begin, ctx context.Context, noMore <-chan struct{}, limit, record time.Duration) int {
	late, cancel := o.lateOf(ctx)
	defer cancel()
	how := serving{limit: limit, record: record}
	var sent atomic.Int64
	for begin.Err() == nil {
		var (
			wg    sync.WaitGroup
			found atomic.Bool
		)
		for _, channel := range o.channels {
			wg.Go(guard.Of(ctx).Wrap(func() {
				if o.empty(begin, ctx, late, channel, noMore, how, &sent) {
					found.Store(true)
				}
			}))
		}
		wg.Wait()
		// A message that fails for good makes one for another channel, which may have looked before. So there is another round
		// after everything has ended, until one finds nothing.
		if !found.Load() {
			break
		}
	}
	return int(sent.Load())
}

// empty sends the messages of a channel until noMore is closed and nothing is due after that. It reports whether there were any.
func (o *Outbox) empty(begin, ctx, late context.Context, channel Channel, noMore <-chan struct{}, how serving, sent *atomic.Int64) (any bool) {
	for begin.Err() == nil {
		isComplete := false // Asked before the look, so that nothing is added in between.
		select {
		case <-noMore:
			isComplete = true
		default:
		}
		found, isSent, _ := o.step(begin, ctx, late, channel, how)
		if isSent {
			sent.Add(1)
		}
		if found {
			any = true
			continue
		}
		if isComplete {
			return any
		}
		select {
		case <-noMore:
		case <-time.After(lookInterval):
		case <-begin.Done():
		}
	}
	return any
}

// CountDue returns how many messages could be sent now.
func (o *Outbox) CountDue(ctx context.Context) (count int, err error) {
	names := slices.Collect(maps.Keys(o.channels))
	err = o.db.QueryRow(ctx, `
		SELECT count(*) FROM plotgres.deliveries d WHERE status = 'waiting' AND channel = ANY ($1) AND next_attempt_at <= now()
			AND NOT `+isHeld("$2"), names, lastChance).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count the messages: %w", err)
	}
	return count, nil
}

// serving says which messages are sent, and in what time.
type serving struct {
	// onlyPeople is for those about accounts, which wait for a call of Wake first.
	onlyPeople bool
	// limit is for the claim of one message, and for writing and sending it, together. record is for what is stored after
	// that. With 0, each step has its own time.
	limit, record time.Duration
}

var (
	everything = serving{}
	onlyPeople = serving{onlyPeople: true}
)

// lateOf returns a context for what must not be cut off by the end of ctx.
func (o *Outbox) lateOf(ctx context.Context) (context.Context, context.CancelFunc) {
	late, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, func() { time.AfterFunc(o.stop, cancel) })
	return late, func() {
		stop()
		cancel()
	}
}

func (o *Outbox) run(ctx context.Context, how serving) {
	late, cancel := o.lateOf(ctx)
	defer cancel()
	var wg sync.WaitGroup
	for name, channel := range o.channels {
		wg.Go(guard.Of(ctx).Wrap(func() { o.serve(ctx, late, channel, o.wake[name], how) }))
	}
	wg.Wait()
}

func (o *Outbox) serve(ctx, late context.Context, channel Channel, wake <-chan func(), how serving) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	woken := func() {} // Ends what Wake began.
	defer func() { woken() }()
	for isFirst := true; ctx.Err() == nil; isFirst = false {
		if !isFirst || !how.onlyPeople {
			if found, _, err := o.step(ctx, ctx, late, channel, how); found && err == nil {
				continue
			}
		}
		woken() // Nothing is due.
		select {
		case woken = <-wake:
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}

// line lets messages into a channel one after the other, with a pause between them. Everybody on this instance who sends
// shares it.
type line struct {
	place chan struct{} // has one element while somebody is in it
	last  time.Time     // when the last message ended
}

// enter waits for the place and the pause. It returns false if ctx ends before.
func (l *line) enter(ctx context.Context, pause time.Duration) bool {
	select {
	case l.place <- struct{}{}:
	case <-ctx.Done():
		return false
	}
	if wait := time.Until(l.last.Add(pause)); wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
		}
	}
	if ctx.Err() != nil {
		<-l.place
		return false
	}
	return true
}

func (l *line) leave(hadMessage bool) {
	if hadMessage {
		l.last = time.Now()
	}
	<-l.place
}

// step sends the next message of a channel when it is its turn, unless begin ends before.
func (o *Outbox) step(begin, ctx, late context.Context, channel Channel, how serving) (found, sent bool, err error) {
	l := o.lines[channel.Name()]
	if !l.enter(begin, o.pause) {
		return false, false, nil
	}
	found, sent, err = o.next(ctx, late, channel, how)
	l.leave(found)
	if found {
		o.Afterwards.Moved()
	}
	if err != nil && ctx.Err() == nil {
		o.logger.LogAttrs(ctx, slog.LevelError, "messages could not be delivered", slog.String("channel", channel.Name()), slog.Any("error", err))
	}
	return found, sent, err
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
func (o *Outbox) next(ctx, late context.Context, channel Channel, how serving) (found, sent bool, err error) {
	working, claiming, recording := ctx, late, late
	if how.limit > 0 {
		end := time.Now().Add(how.limit)
		var cancelWorking, cancelClaiming, cancelRecording context.CancelFunc
		working, cancelWorking = context.WithDeadline(ctx, end)
		defer cancelWorking()
		claiming, cancelClaiming = context.WithDeadline(late, end)
		defer cancelClaiming()
		recording, cancelRecording = context.WithDeadline(late, end.Add(how.record))
		defer cancelRecording()
	}
	// Otherwise nobody would know of a claim that is committed just when ctx ends.
	d, err := o.claim(claiming, channel, how)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("claim a delivery: %w", err)
	}
	if d.expired {
		return true, false, o.finish(recording, d, `
			UPDATE plotgres.deliveries SET status = 'failed', sending = false, finished_at = now(), error = coalesce(error, 'It could not be sent in time.')
			WHERE id = $1 AND attempts = $2 AND status = 'waiting' RETURNING status`)
	}
	message, err := o.compose(working, d)
	if err == nil {
		message.ID = d.id
		sending, cancel := context.WithTimeout(working, sendTimeout)
		err = channel.Send(sending, d.To.Recipient, message)
		cancel()
	}
	switch {
	case err == nil:
		o.logger.LogAttrs(ctx, slog.LevelInfo, "message sent", d.attrs()...)
		return true, true, o.sent(recording, d)
	case ctx.Err() != nil:
		return true, false, o.giveBack(recording, d)
	case errors.Is(err, ErrObsolete):
		return true, false, o.obsolete(recording, d)
	default:
		return true, false, o.fail(recording, d, err)
	}
}

func (d claimed) attrs() []slog.Attr {
	return []slog.Attr{slog.String("delivery_id", d.id), slog.String("kind", string(d.Kind)), slog.String("user_id", d.UserID), slog.Int("attempt", d.attempt)}
}

func (o *Outbox) claim(ctx context.Context, channel Channel, how serving) (d claimed, err error) {
	ctx, cancel := context.WithTimeout(ctx, stepTimeout)
	defer cancel()
	err = store.InTx(ctx, o.db, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			WITH due AS MATERIALIZED (
				SELECT id FROM plotgres.deliveries d
				WHERE status = 'waiting' AND channel = $1 AND next_attempt_at <= now() AND (NOT $3 OR kind IN `+ofAccounts+`)
					AND NOT `+isHeld("$4")+`
				-- Somebody waits for the others, and one alert or report can have many messages.
				ORDER BY CASE kind WHEN 'alert' THEN 1 WHEN 'report' THEN 2 ELSE 0 END, next_attempt_at LIMIT 1 FOR UPDATE SKIP LOCKED)
			UPDATE plotgres.deliveries d SET attempts = attempts + 1, sending = true, next_attempt_at = now() + $2::interval
			FROM due WHERE d.id = due.id
			RETURNING d.id, d.channel, d.user_id, coalesce(d.subject_id::text, ''), d.recipient, d.kind, d.attempts, d.expires_at <= now()`, channel.Name(), claimTime, how.onlyPeople, lastChance).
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
		// Only now, because the composer waited for whoever was about to cancel it. now() is the time before that.
		var waiting, expired bool
		var reason string
		err := tx.QueryRow(ctx, "SELECT status = 'waiting' AND attempts = $2, expires_at <= clock_timestamp(), coalesce(error, 'It could not be sent in time.') FROM plotgres.deliveries WHERE id = $1", d.id, d.attempt).
			Scan(&waiting, &expired, &reason)
		switch {
		case err != nil:
			return err
		case !waiting:
			return ErrObsolete
		case expired: // Its recipient is gone, see Abandon.
			return &Error{Reason: reason, Permanent: true}
		}
		return nil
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
		failure = &Error{Reason: "Something went wrong. An administrator can find the details in the server log."}
		level = slog.LevelError
	}
	o.logger.LogAttrs(ctx, level, "message not sent", append(d.attrs(), slog.Any("error", cause))...)
	if failure.RetryAfter > 0 {
		var err error
		if failure.OnlyRecipient {
			err = o.holdRecipient(ctx, d, failure.RetryAfter)
		} else {
			err = o.hold(ctx, d.To.Channel, failure.RetryAfter)
		}
		if err != nil {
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
			next_attempt_at = CASE WHEN $7::interval > '0' AND NOT $8 THEN now() + $7::interval
				-- Many receivers always ask for a second, also when they are away for hours. Some ask for more than is left.
				ELSE least(greatest(now() + $7::interval, least(now() + $5::interval, now() + (expires_at - created_at) / 4)), expires_at - $6::interval) END,
			status = CASE WHEN $3 OR now() >= expires_at - $6::interval THEN 'failed' ELSE 'waiting' END,
			finished_at = CASE WHEN $3 OR now() >= expires_at - $6::interval THEN now() END
		WHERE id = $1 AND attempts = $2 AND status = 'waiting' RETURNING status`,
		failure.Permanent, reason, delay, lastChance, failure.RetryAfter, failure.OnlyRecipient)
}

// sent records what cannot be undone, so it does not matter whether the message was
// cancelled or claimed again meanwhile.
func (o *Outbox) sent(ctx context.Context, d claimed) error {
	return o.end(ctx, d, `
		UPDATE plotgres.deliveries SET status = 'sent', sending = false, finished_at = now(), error = NULL WHERE id = $1`, d.id)
}

func (o *Outbox) giveBack(ctx context.Context, d claimed) error {
	if isOfAccount(d.Kind) {
		// Whoever sends those may have looked already, and found nothing because this one had it.
		defer o.Wake(d.To.Channel)
	}
	return o.update(ctx, `
		UPDATE plotgres.deliveries SET sending = false, next_attempt_at = now()
		WHERE id = $1 AND attempts = $2 AND status = 'waiting'`, d.id, d.attempt)
}

func (o *Outbox) obsolete(ctx context.Context, d claimed) error {
	return o.end(ctx, d, `
		UPDATE plotgres.deliveries SET status = 'cancelled', sending = false, finished_at = now(), error = NULL
		WHERE id = $1 AND attempts = $2 AND status = 'waiting'`, d.id, d.attempt)
}

// end is update for a message that is finished then.
func (o *Outbox) end(ctx context.Context, d claimed, sql string, args ...any) error {
	return o.record(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			return err
		}
		return o.tellFinished(ctx, tx, d)
	})
}

func (o *Outbox) update(ctx context.Context, sql string, args ...any) error {
	return o.record(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, sql, args...)
		return err
	})
}

func (o *Outbox) record(ctx context.Context, f func(context.Context, pgx.Tx) error) error {
	ctx, cancel := context.WithTimeout(ctx, stepTimeout)
	defer cancel()
	if err := store.InTx(ctx, o.db, func(tx pgx.Tx) error { return f(ctx, tx) }); err != nil {
		return fmt.Errorf("record a delivery: %w", err)
	}
	return nil
}

// Retention returns how long messages are listed.
func Retention() retention.Rule {
	return retention.Rule{Name: "deliveries", Table: "plotgres.deliveries", Time: "created_at", Days: keptDays}
}
