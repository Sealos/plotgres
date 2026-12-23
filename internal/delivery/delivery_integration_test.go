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
	"github.com/Sealos/plotgres/internal/testdb"
)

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
	metadata, err := store.Open(t.Context(), testdb.WithParameters(t, testdb.New(t), url.Values{"connect_timeout": {"60"}}))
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
	found, err := b.next(b.t.Context(), b.t.Context(), b.channel)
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
	b.want("waiting 1 1 Something went wrong. The server log has the details.")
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
		go func() { _, err := b.next(t.Context(), t.Context(), b.channel); done <- err }()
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
	b.Compose(Alert, func(_ context.Context, _ pgx.Tx, about Request) (Message, error) {
		if about.AlertCheckID == "" && about.Kind == Alert && about.Channel == Email && about.Recipient == recipient && about.UserID == b.user {
			return Message{Title: "Alert"}, nil
		}
		return Message{}, ErrObsolete
	})
	for _, kind := range []Kind{Alert, Alert, Invitation} {
		err := store.InTx(t.Context(), b.pool, func(tx pgx.Tx) error {
			return b.Add(t.Context(), tx, Request{Channel: Email, Kind: kind, UserID: b.user, Recipient: recipient, Within: time.Hour})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if !b.attempt() || b.channel.sent[0].Title != "Hello" {
		t.Errorf("sent first: %v", b.channel.sent)
	}
	// What ends a link leaves alerts alone.
	if err := store.InTx(t.Context(), b.pool, func(tx pgx.Tx) error { return Cancel(t.Context(), tx, b.user) }); err != nil {
		t.Fatal(err)
	}
	if !b.attempt() || !b.attempt() || b.channel.count() != 3 || b.channel.sent[2].Title != "Alert" {
		t.Errorf("sent: %v", b.channel.sent)
	}
	if got := b.Channels(); len(got) != 1 || got[0] != Email {
		t.Errorf("channels = %v", got)
	}
}
