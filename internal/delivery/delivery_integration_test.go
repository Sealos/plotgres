//go:build integration

package delivery

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/store/storetest"
	"github.com/Sealos/plotgres/internal/testdb"
)

func TestMain(m *testing.M) { storetest.Main(m) }

const recipient = "bo@example.com"

// channel records messages, or answers with an error.
type channel struct {
	mu   sync.Mutex
	sent []Message
	send func(ctx context.Context) error
}

func (c *channel) Name() string                                  { return Email }
func (c *channel) Accepts(context.Context, string) (bool, error) { return true, nil }
func (c *channel) Send(ctx context.Context, _ string, m Message) error {
	if c.send != nil {
		if err := c.send(ctx); err != nil {
			return err
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sent = append(c.sent, m)
	return nil
}

func (c *channel) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.sent)
}

type box struct {
	*Outbox
	t       *testing.T
	pool    *pgxpool.Pool
	channel *channel
	user    string
	logs    *strings.Builder
	logger  *slog.Logger
}

func newBox(t *testing.T) *box {
	t.Helper()
	metadata, err := store.Open(t.Context(), testdb.WithParameters(t, storetest.New(t), url.Values{"connect_timeout": {"60"}}), testdb.Schema())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(metadata.Close)
	if err := metadata.Migrate(t.Context(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	b := &box{t: t, pool: metadata.Pool(), channel: &channel{}, logs: &strings.Builder{}}
	b.logger = slog.New(slog.NewTextHandler(b.logs, nil)) // One for all, because it has the lock.
	b.Outbox = b.another()
	if err := b.pool.QueryRow(t.Context(), "INSERT INTO plotgres.users (email, name, role) VALUES ($1, 'Bo', 'viewer') RETURNING id::text", recipient).Scan(&b.user); err != nil {
		t.Fatal(err)
	}
	return b
}

// another is an instance with the same database.
func (b *box) another() *Outbox {
	o := New(b.pool, b.logger, b.channel)
	o.pause = 0
	o.Compose(Invitation, func(ctx context.Context, tx pgx.Tx, r Request) (Message, error) {
		_, err := tx.Exec(ctx, "SELECT FROM plotgres.users WHERE id = $1 FOR UPDATE", r.UserID)
		return Message{Title: "Hello"}, err
	})
	return o
}

func (b *box) add(within time.Duration) {
	b.t.Helper()
	err := store.InTx(b.t.Context(), b.pool, func(tx pgx.Tx) error {
		return b.Add(b.t.Context(), tx, Request{To: Destination{Email, recipient}, Kind: Invitation, UserID: b.user, Within: within})
	})
	if err != nil {
		b.t.Fatal(err)
	}
}

func (b *box) attempt() (found bool) {
	b.t.Helper()
	found, _, err := b.next(b.t.Context(), b.t.Context(), b.channel, everything)
	if err != nil {
		b.t.Fatal(err)
	}
	return found
}

func (b *box) exec(sql string) {
	b.t.Helper()
	if _, err := b.pool.Exec(b.t.Context(), sql); err != nil {
		b.t.Fatalf("%s: %v", sql, err)
	}
}

// state is "status attempts minutes-to-the-next-attempt error" of the only message.
func (b *box) state() (state string) {
	b.t.Helper()
	err := b.pool.QueryRow(b.t.Context(), `SELECT concat_ws(' ', status, attempts, CASE WHEN status = 'waiting' THEN round(extract(epoch FROM next_attempt_at - now()) / 60) END, error)
		FROM plotgres.deliveries`).Scan(&state)
	if err != nil {
		b.t.Fatal(err)
	}
	return state
}

func (b *box) want(state string) {
	b.t.Helper()
	if got := b.state(); got != state {
		b.t.Errorf("the message is %q, want %q", got, state)
	}
}

const due = "UPDATE plotgres.deliveries SET next_attempt_at = now()"

func TestAMessageIsSentOnce(t *testing.T) {
	t.Parallel()
	b := newBox(t)
	if b.attempt() {
		t.Error("something was sent")
	}
	b.add(time.Hour)
	b.want("waiting 0 0")
	if !b.attempt() || b.attempt() {
		t.Error("not sent once")
	}
	b.want("sent 1")
}

func TestAttemptsUntilItExpires(t *testing.T) {
	t.Parallel()
	b := newBox(t)
	b.channel.send = func(context.Context) error { return &Error{Reason: "Refused."} }
	b.add(time.Hour)
	b.attempt()
	b.want("waiting 1 1 Refused.")
	if b.attempt() {
		t.Error("it was tried again at once")
	}
	// The delays grow, but not beyond a quarter of the time that somebody waits.
	for _, state := range []string{"waiting 2 5 Refused.", "waiting 3 15 Refused.", "waiting 4 15 Refused."} {
		b.exec(due)
		b.attempt()
		b.want(state)
	}
	// 10 minutes are left, so the last attempt is in 8.
	later := func(minutes string) {
		b.exec("UPDATE plotgres.deliveries SET next_attempt_at = now(), created_at = created_at - interval '" + minutes + " minutes', expires_at = expires_at - interval '" + minutes + " minutes'")
	}
	later("50")
	b.attempt()
	b.want("waiting 5 8 Refused.")
	later("8")
	b.attempt()
	b.want("failed 6 Refused.")

	b.exec("DELETE FROM plotgres.deliveries")
	b.add(24 * time.Hour)
	b.exec("UPDATE plotgres.deliveries SET attempts = 8")
	b.attempt()
	b.want("waiting 9 180 Refused.")

	b.exec("DELETE FROM plotgres.deliveries")
	b.add(time.Hour)
	b.attempt()
	b.exec(due)
	b.channel.send = nil
	b.attempt()
	b.want("sent 2")

	// Nobody was there to send it in time.
	b.exec("DELETE FROM plotgres.deliveries")
	b.add(time.Hour)
	b.exec("UPDATE plotgres.deliveries SET expires_at = now()")
	b.attempt()
	b.want("failed 1 It could not be sent in time.")
	if b.channel.count() != 1 {
		t.Errorf("%d messages", b.channel.count())
	}
}

func TestFailuresThatAreFinalOrUnknown(t *testing.T) {
	t.Parallel()
	b := newBox(t)
	b.channel.send = func(context.Context) error { return &Error{Reason: strings.Repeat("é", 600), Permanent: true} }
	b.add(time.Hour)
	b.attempt()
	b.want("failed 1 " + strings.Repeat("é", 500) + "…")

	b.exec("DELETE FROM plotgres.deliveries")
	b.channel.send = func(context.Context) error { return errors.New("a detail for the log") }
	b.add(time.Hour)
	b.attempt()
	b.want("waiting 1 1 Something went wrong. An administrator can find the details in the server log.")
	if !strings.Contains(b.logs.String(), "a detail for the log") {
		t.Error("the log does not have the cause")
	}
}

func TestInstancesShareTheWork(t *testing.T) {
	t.Parallel()
	b := newBox(t)
	const messages = 40
	for range messages {
		b.add(time.Hour)
	}
	ctx, stop := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	for _, o := range []*Outbox{b.Outbox, b.another(), b.another()} {
		wg.Go(func() { o.Run(ctx) })
	}
	for deadline := time.Now().Add(30 * time.Second); b.channel.count() < messages && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	// One that comes later is noticed at once.
	b.add(time.Hour)
	b.Wake(Email)
	for deadline := time.Now().Add(20 * time.Second); b.channel.count() < messages+1 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	stop()
	wg.Wait()
	if n := b.channel.count(); n != messages+1 {
		t.Errorf("%d messages, want %d", n, messages+1)
	}
}

// An instance that died, or that takes too long, does not decide about a later attempt.
func TestAClaimEnds(t *testing.T) {
	t.Parallel()
	b := newBox(t)
	b.add(time.Hour)
	b.channel.send = func(context.Context) error {
		b.channel.send = nil
		if b.attempt() {
			t.Error("two instances send at once")
		}
		b.exec(due)
		b.attempt()
		return &Error{Reason: "Too late.", Permanent: true}
	}
	b.attempt()
	b.want("sent 2")
}

func TestACancelledMessageIsNotSent(t *testing.T) {
	t.Parallel()
	b := newBox(t)
	b.add(time.Hour)
	cancel := func(tx pgx.Tx) error { return Cancel(t.Context(), tx, b.user) }
	if err := store.InTx(t.Context(), b.pool, cancel); err != nil {
		t.Fatal(err)
	}
	if b.attempt() {
		t.Error("a cancelled message was found")
	}
	b.want("cancelled 0")

	// One about something else than the account stays, and its composer knows what it is about.
	b.exec("DELETE FROM plotgres.deliveries")
	const subject = "7d5f0c53-1f3a-4d6c-9f0e-0a4a2f1f7a11"
	var composed Request
	b.Compose(Failed, func(_ context.Context, _ pgx.Tx, r Request) (Message, error) {
		composed = r
		return Message{}, ErrObsolete
	})
	err := store.InTx(t.Context(), b.pool, func(tx pgx.Tx) error {
		r := Request{To: Destination{Email, recipient}, Kind: Failed, UserID: b.user, SubjectID: subject, Within: time.Hour}
		return errors.Join(b.Add(t.Context(), tx, r), cancel(tx))
	})
	if err != nil {
		t.Fatal(err)
	}
	b.want("waiting 0 0")
	b.attempt()
	b.want("cancelled 1")
	if composed.SubjectID != subject || composed.UserID != b.user || composed.To != (Destination{Email, recipient}) || composed.Kind != Failed {
		t.Errorf("composed %+v", composed)
	}

	// It is cancelled while its text is about to be written.
	b.exec("DELETE FROM plotgres.deliveries")
	b.add(time.Hour)
	done := make(chan error, 1)
	err = store.InTx(t.Context(), b.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SELECT FROM plotgres.users FOR UPDATE"); err != nil {
			return err
		}
		go func() { _, _, err := b.next(t.Context(), t.Context(), b.channel, everything); done <- err }()
		for waiting := false; !waiting; time.Sleep(5 * time.Millisecond) {
			if err := b.pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM pg_stat_activity
				WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting); err != nil {
				return err
			}
		}
		return cancel(tx)
	})
	if err := errors.Join(err, <-done); err != nil {
		t.Fatal(err)
	}
	b.want("cancelled 1")
	if b.channel.count() != 0 {
		t.Error("it was sent")
	}
}

// The mail server has it, whatever happened meanwhile.
func TestAMessageThatIsCancelledWhileItIsSent(t *testing.T) {
	t.Parallel()
	b := newBox(t)
	for want, answer := range map[string]error{"sent 1": nil, "cancelled 1": &Error{Reason: "Refused."}} {
		b.exec("DELETE FROM plotgres.deliveries")
		b.add(time.Hour)
		b.channel.send = func(ctx context.Context) error {
			if err := store.InTx(ctx, b.pool, func(tx pgx.Tx) error { return Cancel(ctx, tx, b.user) }); err != nil {
				t.Error(err)
			}
			return answer
		}
		b.attempt()
		b.want(want)
		if b.attempt() {
			t.Error("it was tried again")
		}
	}
}

func TestHurry(t *testing.T) {
	t.Parallel()
	b := newBox(t)
	hurry := func(want bool) {
		t.Helper()
		err := store.InTx(t.Context(), b.pool, func(tx pgx.Tx) error {
			hurried, err := b.Hurry(t.Context(), tx, Invitation, b.user)
			if hurried != want {
				t.Errorf("hurried = %v, want %v", hurried, want)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	hurry(false)
	b.add(time.Hour)
	hurry(false) // It is due.
	b.channel.send = func(context.Context) error {
		hurry(false)
		if b.attempt() {
			t.Error("two instances send at once")
		}
		return &Error{Reason: "Refused."}
	}
	b.attempt()
	b.want("waiting 1 1 Refused.")
	hurry(true)
	b.want("waiting 1 0 Refused.")
	b.channel.send = nil
	b.attempt()
	b.want("sent 2")
	hurry(false)
}

// Another instance or the next start sends it.
func TestAMessageIsGivenBackWhenTheServerStops(t *testing.T) {
	t.Parallel()
	b := newBox(t)
	b.stop = 20 * time.Second // The computer can be slow.
	b.add(time.Hour)
	ctx, stop := context.WithCancel(t.Context())
	b.channel.send = func(ctx context.Context) error { stop(); <-ctx.Done(); return ctx.Err() }
	b.Run(ctx)
	b.want("waiting 1 0")
	b.channel.send = nil
	b.attempt()
	b.want("sent 2")

	// It was sent when the server began to stop.
	b.exec("DELETE FROM plotgres.deliveries")
	b.add(time.Hour)
	ctx, stop = context.WithCancel(t.Context())
	b.channel.send = func(context.Context) error { stop(); return nil }
	b.Run(ctx)
	b.want("sent 1")
}

// Everything after the signal fits into the time that a container has.
func TestStoppingHasOneLimit(t *testing.T) {
	t.Parallel()
	b := newBox(t)
	if b.stop > 6*time.Second {
		t.Errorf("messages have %s to stop", b.stop)
	}
	b.stop = 500 * time.Millisecond
	b.add(time.Hour)
	ctx, stop := context.WithCancel(t.Context())
	var began time.Time
	err := store.InTx(t.Context(), b.pool, func(tx pgx.Tx) error {
		b.channel.send = func(ctx context.Context) error {
			// Now the outcome cannot be recorded.
			_, err := tx.Exec(ctx, "LOCK TABLE plotgres.deliveries IN ACCESS EXCLUSIVE MODE")
			began = time.Now()
			stop()
			return err
		}
		b.Run(ctx)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("it took %s", took)
	}
	b.want("waiting 1 2") // Until the claim ends.
}

// Somebody waits for a link to sign in, and an alert can have many messages before it.
func TestAlertsLetOtherMessagesGoFirst(t *testing.T) {
	t.Parallel()
	b := newBox(t)
	b.Compose(Alert, func(context.Context, pgx.Tx, Request) (Message, error) { return Message{Title: "Alert"}, nil })
	for _, kind := range []Kind{Alert, Alert, Invitation} {
		r := Request{To: Destination{Email, recipient}, Kind: kind, UserID: b.user, Within: time.Hour}
		if kind == Alert {
			r.SubjectID = b.user // Any identifier does here.
		}
		if err := store.InTx(t.Context(), b.pool, func(tx pgx.Tx) error { return b.Add(t.Context(), tx, r) }); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 {
		b.attempt()
	}
	if sent := b.channel.sent; len(sent) != 3 || sent[0].Title != "Hello" || sent[2].Title != "Alert" {
		t.Errorf("sent: %v", sent)
	}
}

// other is a second channel, such as Slack.
type other struct{ channel }

func (o *other) Name() string { return Slack }

func newSlackBox(t *testing.T) (*box, *other) {
	t.Helper()
	b, slack := newBox(t), &other{}
	b.Outbox = New(b.pool, b.logger, b.channel, slack)
	b.Compose(Invitation, func(context.Context, pgx.Tx, Request) (Message, error) { return Message{Title: "Hello"}, nil })
	return b, slack
}

func (b *box) addTo(recipient string) {
	b.t.Helper()
	err := store.InTx(b.t.Context(), b.pool, func(tx pgx.Tx) error {
		return b.Add(b.t.Context(), tx, Request{To: Destination{Slack, recipient}, Kind: Invitation, UserID: b.user, Within: time.Hour})
	})
	if err != nil {
		b.t.Fatal(err)
	}
}

func (b *box) attemptAt(channel Channel) (found bool) {
	b.t.Helper()
	found, _, err := b.next(b.t.Context(), b.t.Context(), channel, everything)
	if err != nil {
		b.t.Fatal(err)
	}
	return found
}

func (b *box) count(where string) (n int) {
	b.t.Helper()
	if err := b.pool.QueryRow(b.t.Context(), "SELECT count(*) FROM plotgres.deliveries WHERE "+where).Scan(&n); err != nil {
		b.t.Fatal(err)
	}
	return n
}

// Everything for the channel waits exactly as long as it says, and nothing else does.
func TestAChannelSaysHowLongToWait(t *testing.T) {
	t.Parallel()
	b, slack := newSlackBox(t)
	b.addTo("#first")
	b.addTo("#second")
	b.add(time.Hour)
	b.exec("UPDATE plotgres.deliveries SET attempts = 3 WHERE recipient = '#first'") // The usual delay would be an hour.
	b.exec("UPDATE plotgres.deliveries SET next_attempt_at = now() - interval '1 minute' WHERE recipient = '#first'")
	slack.send = func(context.Context) error { return &Error{Reason: "Too many.", RetryAfter: 90 * time.Second} }
	b.attemptAt(slack)
	if n := b.count("recipient = '#first' AND status = 'waiting' AND NOT sending AND next_attempt_at BETWEEN now() + interval '60 seconds' AND now() + interval '90 seconds'"); n != 1 {
		t.Error("it does not wait as long as the channel said")
	}
	b.addTo("#third") // One that is added meanwhile waits too, on every instance.
	if b.attemptAt(slack) {
		t.Error("it did not wait")
	}
	// A shorter pause does not end a longer one.
	if err := b.hold(t.Context(), Slack, time.Second); err != nil {
		t.Fatal(err)
	}
	b.exec("UPDATE plotgres.delivery_pauses SET until = until - interval '30 seconds'")
	if b.attemptAt(slack) {
		t.Error("the pause became shorter")
	}
	if !b.attempt() || b.channel.count() != 1 {
		t.Error("the other channel waits too")
	}
	b.exec("UPDATE plotgres.delivery_pauses SET until = now()")
	b.exec(due + " WHERE channel = 'slack'")
	slack.send = nil
	for b.attemptAt(slack) {
	}
	if slack.count() != 3 {
		t.Error("they were not sent afterwards")
	}
}

// A recipient that is busy gets none of its other messages meanwhile, also none that is added later, and the others get theirs.
func TestARecipientSaysHowLongToWait(t *testing.T) {
	t.Parallel()
	b, slack := newSlackBox(t)
	b.addTo("busy")
	b.addTo("busy")
	b.addTo("other")
	b.exec("UPDATE plotgres.deliveries SET next_attempt_at = now() - interval '1 minute' WHERE recipient = 'busy'")
	busy := func(context.Context) error {
		return &Error{Reason: "Too many.", RetryAfter: 40 * time.Minute, OnlyRecipient: true}
	}
	slack.send = busy
	b.attemptAt(slack)
	b.addTo("busy")
	listed, err := b.query(t.Context(), "d.recipient = 'busy'", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range listed {
		if wait := time.Until(*d.NextAttemptAt); wait < 39*time.Minute || wait > 41*time.Minute {
			t.Errorf("a message is listed for %s from now, want as long as the recipient said", wait)
		}
	}
	slack.send = nil
	for b.attemptAt(slack) {
	}
	if n := b.count("status = 'sent'"); len(listed) != 3 || n != 1 || slack.count() != 1 {
		t.Errorf("%d messages were sent, want only that to the other recipient", n)
	}
	if n := b.count("attempts = 0 AND recipient = 'busy'"); n != 2 {
		t.Errorf("%d messages have all their attempts, want the 2 that waited", n)
	}
	if n, err := b.CountDue(t.Context()); n != 0 || err != nil {
		t.Errorf("%d messages are due, %v", n, err)
	}
	// It never takes the last attempt away.
	b.exec("UPDATE plotgres.deliveries SET expires_at = now() + interval '1 minute' WHERE id = (SELECT id FROM plotgres.deliveries WHERE attempts = 0 AND status = 'waiting' LIMIT 1)")
	if n, err := b.CountDue(t.Context()); n != 1 || err != nil {
		t.Errorf("%d messages are due, %v, want the one that is about to expire", n, err)
	}
	if !b.attemptAt(slack) || b.attemptAt(slack) || slack.count() != 2 {
		t.Error("the last attempt was not made, or another message did not wait")
	}
	// A shorter pause does not end a longer one, and all go once it is over.
	b.exec("INSERT INTO plotgres.deliveries (channel, kind, user_id, recipient, expires_at, next_attempt_at) SELECT channel, kind, user_id, recipient, now() + interval '1 minute', now() FROM plotgres.deliveries WHERE recipient = 'busy' LIMIT 1")
	slack.send = func(context.Context) error {
		return &Error{Reason: "Too many.", RetryAfter: time.Second, OnlyRecipient: true}
	}
	b.attemptAt(slack)
	slack.send = nil
	if n := b.count("EXISTS (SELECT FROM plotgres.recipient_pauses WHERE until > now() + interval '39 minutes')"); n == 0 {
		t.Error("the pause became shorter")
	}
	b.exec("UPDATE plotgres.recipient_pauses SET until = now()")
	b.exec(due + " WHERE status = 'waiting'")
	for b.attemptAt(slack) {
	}
	if n := b.count("status = 'sent'"); n != 4 {
		t.Errorf("%d messages were sent in the end, want 4", n)
	}
}

// A recipient that asks for more time than a message has gets it once more before it expires.
func TestARecipientAsksForMoreThanIsLeft(t *testing.T) {
	t.Parallel()
	b, slack := newSlackBox(t)
	b.addTo("busy")
	b.exec("UPDATE plotgres.deliveries SET expires_at = now() + interval '20 minutes'")
	slack.send = func(context.Context) error {
		return &Error{Reason: "Too many.", RetryAfter: 40 * time.Minute, OnlyRecipient: true}
	}
	b.attemptAt(slack)
	if n := b.count("status = 'waiting' AND next_attempt_at BETWEEN now() + interval '17 minutes' AND now() + interval '18 minutes'"); n != 1 {
		t.Error("the last attempt would come too late")
	}
	b.exec("UPDATE plotgres.deliveries SET expires_at = now() + interval '110 seconds', next_attempt_at = now()")
	slack.send = nil
	if !b.attemptAt(slack) || slack.count() != 1 {
		t.Error("the pause held the last attempt")
	}
}

// What waits for a recipient that is gone fails, and nobody who has the same name later gets it.
func TestARecipientIsGone(t *testing.T) {
	t.Parallel()
	b, slack := newSlackBox(t)
	b.addTo("Stock")
	b.addTo("Stock")
	b.addTo("other")
	b.exec("UPDATE plotgres.deliveries SET next_attempt_at = now() + interval '1 hour'")
	b.exec("INSERT INTO plotgres.recipient_pauses VALUES ('slack', 'Stock', now() + interval '1 hour')")
	// One is being sent, and its receiver does not take it.
	b.exec("UPDATE plotgres.deliveries SET next_attempt_at = now(), expires_at = now() + interval '1 minute' WHERE id = (SELECT id FROM plotgres.deliveries WHERE recipient = 'Stock' LIMIT 1)")
	slack.send = func(ctx context.Context) error {
		err := store.InTx(ctx, b.pool, func(tx pgx.Tx) error { return Abandon(ctx, tx, Destination{Slack, "Stock"}, "It is gone.") })
		if err != nil {
			t.Error(err)
		}
		if n := b.count("sending AND next_attempt_at > now()"); n != 1 {
			t.Error("another instance would send it too")
		}
		return &Error{Reason: "Not now.", RetryAfter: time.Hour, OnlyRecipient: true} // Too late to hold the new one.
	}
	b.attemptAt(slack)
	slack.send = nil
	b.addTo("Stock") // for the new one with this name
	for b.attemptAt(slack) {
	}
	if n := b.count("recipient = 'Stock' AND status = 'failed'"); n != 2 {
		t.Errorf("%d messages to the old one failed, want 2", n)
	}
	if n := b.count("status = 'failed' AND attempts = 1 AND error = 'It is gone.'"); n != 1 {
		t.Error("the one that waited does not say why")
	}
	if n := b.count("kind = 'delivery_failed'"); n != 1 {
		t.Errorf("the owner got %d reports, want 1", n)
	}
	if n := b.count("recipient = 'Stock' AND status = 'sent'"); n != 1 || slack.count() != 1 {
		t.Errorf("%d messages reached the new one, want 1", slack.count())
	}
	if n := b.count("recipient = 'other' AND status = 'waiting'"); n != 1 {
		t.Error("another recipient lost its message")
	}
}

// A message whose recipient goes while it is written reaches nobody.
func TestARecipientGoesWhileAMessageIsWritten(t *testing.T) {
	t.Parallel()
	b, slack := newSlackBox(t)
	b.Compose(Invitation, func(ctx context.Context, tx pgx.Tx, _ Request) (Message, error) {
		if _, err := tx.Exec(ctx, "SELECT now()"); err != nil { // As others do, which look for what they write about.
			return Message{}, err
		}
		return Message{}, store.InTx(ctx, b.pool, func(tx pgx.Tx) error { return Abandon(ctx, tx, Destination{Slack, "Stock"}, "It is gone.") })
	})
	b.addTo("Stock")
	b.attemptAt(slack)
	if n := b.count("status = 'failed' AND error = 'It is gone.'"); n != 1 || slack.count() != 0 {
		t.Errorf("%d messages failed and %d were sent, want one that failed", n, slack.count())
	}
}

// The old address answers after there is another one. That neither holds messages for the new one nor uses the last word.
func TestARecipientGetsAnotherAddress(t *testing.T) {
	t.Parallel()
	b, slack := newSlackBox(t)
	b.addTo("Stock")
	slack.send = func(ctx context.Context) error {
		if err := store.InTx(ctx, b.pool, func(tx pgx.Tx) error { return Redirect(ctx, tx, Destination{Slack, "Stock"}) }); err != nil {
			t.Error(err)
		}
		return &Error{Reason: "It does not exist.", RetryAfter: time.Hour, OnlyRecipient: true, Permanent: true}
	}
	b.attemptAt(slack)
	slack.send = nil
	b.addTo("Stock")
	b.attemptAt(slack)
	if slack.count() != 1 {
		t.Error("the pause of the old address holds the new one")
	}
	// One that waits for another attempt goes there at once.
	b.addTo("Stock")
	b.exec("UPDATE plotgres.deliveries SET next_attempt_at = now() + interval '3 hours' WHERE attempts = 0")
	if err := store.InTx(t.Context(), b.pool, func(tx pgx.Tx) error { return Redirect(t.Context(), tx, Destination{Slack, "Stock"}) }); err != nil {
		t.Fatal(err)
	}
	b.attemptAt(slack)
	b.exec(due + " WHERE status = 'waiting'") // The claim ended.
	b.attemptAt(slack)
	if n := b.count("status = 'sent'"); n != 3 || slack.count() != 3 {
		t.Errorf("%d messages reached the new address, want 3", n)
	}
}

func TestTheOwnerLearnsOfAFailure(t *testing.T) {
	t.Parallel()
	b, slack := newSlackBox(t)
	slack.send = func(context.Context) error { return &Error{Reason: "The channel is archived.", Permanent: true} }
	b.addTo("#alerts")
	b.attemptAt(slack)
	b.addTo("#alerts") // It is not told again.
	b.attemptAt(slack)
	if n := b.count("kind = 'delivery_failed' AND channel = 'email' AND recipient = '" + recipient + "'"); n != 1 {
		t.Fatalf("%d reports", n)
	}
	b.attempt()
	if b.channel.count() != 1 {
		t.Fatal("the report was not sent")
	}
	if m := b.channel.sent[0]; m.Title != "Plotgres could not send a message to Slack" || m.Paragraphs[0] != "Hello Bo," ||
		m.Fields[0] != (Field{"Channel", "#alerts"}) || m.Fields[1] != (Field{"Reason", "The channel is archived."}) {
		t.Errorf("the report is %+v", m)
	}
	// Another channel, and one that was not sent in time.
	b.addTo("#other")
	b.exec("UPDATE plotgres.deliveries SET expires_at = now() WHERE recipient = '#other'")
	b.attemptAt(slack)
	if n := b.count("kind = 'delivery_failed'"); n != 2 {
		t.Errorf("%d reports", n)
	}
	// One that is tried again is no reason to write, and neither is a report that fails.
	slack.send = func(context.Context) error { return &Error{Reason: "Not now."} }
	b.addTo("#third")
	b.attemptAt(slack)
	b.channel.send = func(context.Context) error { return &Error{Reason: "No.", Permanent: true} }
	b.attempt()
	if n := b.count("kind = 'delivery_failed'"); n != 2 {
		t.Errorf("%d reports", n)
	}
	// The address changed, or the person left.
	b.channel.send = nil
	b.exec("UPDATE plotgres.deliveries SET created_at = created_at - interval '2 days'")
	slack.send = func(context.Context) error { return &Error{Reason: "The channel is archived.", Permanent: true} }
	b.addTo("#alerts")
	b.attemptAt(slack)
	b.exec("UPDATE plotgres.users SET email = 'new@example.com'")
	b.attempt()
	if n := b.count("kind = 'delivery_failed' AND status = 'cancelled'"); n != 1 {
		t.Errorf("%d cancelled reports", n)
	}
	b.exec("UPDATE plotgres.users SET active = false")
	b.addTo("#alerts")
	b.attemptAt(slack)
	if n := b.count("kind = 'delivery_failed'"); n != 3 {
		t.Errorf("%d reports", n)
	}
}

// Two instances that fail at the same time write once.
func TestTheOwnerLearnsOnceFromTwoInstances(t *testing.T) {
	t.Parallel()
	b, slack := newSlackBox(t)
	var both sync.WaitGroup
	both.Add(2)
	slack.send = func(context.Context) error {
		both.Done()
		both.Wait()
		return &Error{Reason: "The channel is archived.", Permanent: true}
	}
	b.addTo("#alerts")
	b.addTo("#alerts")
	done := make(chan error, 2)
	err := store.InTx(t.Context(), b.pool, func(tx pgx.Tx) error {
		// Both wait for the person, so the second one began before the first one reported.
		if _, err := tx.Exec(t.Context(), "SELECT FROM plotgres.users FOR UPDATE"); err != nil {
			return err
		}
		for range 2 {
			go func() { _, _, err := b.next(t.Context(), t.Context(), slack, everything); done <- err }()
		}
		for waiting := 0; waiting < 2; time.Sleep(5 * time.Millisecond) {
			if err := b.pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
				WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
				return err
			}
		}
		return nil
	})
	if err := errors.Join(err, <-done, <-done); err != nil {
		t.Fatal(err)
	}
	if failed, reports := b.count("channel = 'slack' AND status = 'failed'"), b.count("kind = 'delivery_failed'"); failed != 2 || reports != 1 {
		t.Errorf("%d failures and %d reports", failed, reports)
	}
}
