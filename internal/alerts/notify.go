package alerts

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/delivery"
)

// Repeat is how often recipients are told the same again.
type Repeat string

// The values are the ones stored in the metadata database.
const (
	Once       Repeat = "once"
	EveryCheck Repeat = "every_check"
	AfterPause Repeat = "after_pause"
)

const (
	day = 24 * time.Hour
	// messagesPerDay is how many messages the alerts of one person make in a day, together. It
	// keeps one person from filling the queue for everybody, and the inbox of somebody else.
	messagesPerDay = 200
)

// knowledge is what one recipient was told.
type knowledge struct {
	// told is what the last message said, and toldFor the regular time of its check. told is
	// empty if there was none.
	told    State
	toldFor time.Time
	// failedFor is the regular time of the last message if it could not be sent, or zero.
	failedFor time.Time
}

// telling is what decides whether a check sends a message to a recipient.
type telling struct {
	knowledge
	repeat Repeat
	pause  time.Duration
	// byDay is whether the checks are a day or more apart.
	byDay bool
	muted bool
}

// due reports whether a recipient is told of what a check at a regular time found. It compares
// with what they know, not with the check before. So what changes while an alert is muted is
// told afterwards, if it is still so, and a change is told once even if a run is repeated.
//
// Regular times are compared, because the checks themselves start a little earlier or later
// each time: an hourly check with a pause of an hour would otherwise skip every other one.
func (t telling) due(found State, at time.Time) bool {
	switch {
	case t.muted, !t.failedFor.IsZero() && !t.isOver(day, t.failedFor, at):
		return false
	case found == Normal:
		return t.told == Triggered || t.told == Failed
	case found != t.told:
		return true
	case t.repeat == EveryCheck:
		return true
	case t.repeat == AfterPause:
		return t.isOver(t.pause, t.toldFor, at)
	}
	return false
}

// isOver reports whether a pause since a check is over at another one. Between checks at the
// same time of the day, a day has 23 hours when the clocks go forward.
func (t telling) isOver(pause time.Duration, since, at time.Time) bool {
	if t.byDay && pause%day == 0 {
		pause -= time.Hour
	}
	return at.Sub(since) >= pause
}

// correct finds out what a recipient really knows. A message that was cancelled before it was
// sent, for example because the alert was muted, or that failed for good, told nothing. They
// then know what the one before it said.
func (a *alert) correct(ctx context.Context, tx pgx.Tx, d destination) error {
	const messages = `
		FROM plotgres.deliveries m JOIN plotgres.alert_checks k ON k.id = m.subject_id
		WHERE m.kind = 'alert' AND m.channel = $1 AND m.recipient = $2 AND k.alert_id = $3 `
	var (
		known     = a.known[d]
		untold    bool
		failedFor *time.Time
	)
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT `+messages+` AND k.scheduled_for = $4 AND m.status IN ('cancelled', 'failed')),
			(SELECT CASE WHEN m.status = 'failed' THEN k.scheduled_for END `+messages+` AND m.status <> 'cancelled' ORDER BY k.scheduled_for DESC LIMIT 1)`,
		d.Channel, d.Recipient, a.id, known.toldFor).Scan(&untold, &failedFor)
	if err != nil {
		return fmt.Errorf("find what became of a message: %w", err)
	}
	known.failedFor = time.Time{}
	if failedFor != nil {
		known.failedFor = *failedFor
	}
	if known.told != "" && untold {
		known.told, known.toldFor = "", time.Time{}
		err = tx.QueryRow(ctx, "SELECT k.state, k.scheduled_for "+messages+`
			AND m.status IN ('waiting', 'sent') AND k.checked_at >= $4 ORDER BY k.scheduled_for DESC LIMIT 1`,
			d.Channel, d.Recipient, a.id, a.conditionSince).Scan(&known.told, &known.toldFor)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("find what a recipient knows: %w", err)
		}
	}
	a.known[d] = known
	return nil
}

// remember stores what a recipient knows.
func (a *alert) remember(ctx context.Context, tx pgx.Tx, d destination) error {
	known := a.known[d]
	var toldFor *time.Time
	if known.told != "" {
		toldFor = &known.toldFor
	}
	_, err := tx.Exec(ctx, `
		UPDATE plotgres.alert_destinations SET told_state = nullif($4, ''), told_for = $5 WHERE alert_id = $1 AND channel = $2 AND recipient = $3`,
		a.id, d.Channel, d.Recipient, string(known.told), toldFor)
	if err != nil {
		return fmt.Errorf("remember what a recipient was told: %w", err)
	}
	return nil
}

// room returns how many more messages the alerts of a person may make now. Their other checks
// wait until the transaction ends. A message that was cancelled reached nobody, so it does not
// count.
func room(ctx context.Context, tx pgx.Tx, ownerID string) (int, error) {
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('plotgres messages of alerts of ' || $1::text, 0))", ownerID); err != nil {
		return 0, fmt.Errorf("lock the messages of a person: %w", err)
	}
	var made int
	err := tx.QueryRow(ctx, `
		SELECT count(*) FROM plotgres.deliveries
		WHERE user_id = $1 AND kind = 'alert' AND status <> 'cancelled' AND created_at > now() - interval '1 day'`, ownerID).Scan(&made)
	if err != nil {
		return 0, fmt.Errorf("count the messages of a person: %w", err)
	}
	return max(0, messagesPerDay-made), nil
}

// tell makes the messages about a check, and changes what the recipients know. It returns the
// channels that have a new message, and how many messages were dropped because the owner has
// as many as allowed. Whoever would have got one of those is told at a later check.
func (s *Service) tell(ctx context.Context, tx pgx.Tx, a *alert, ownerID, checkID string, found State, at time.Time) (channels []string, dropped int, err error) {
	var to []destination
	for _, d := range a.destinations {
		if err := a.correct(ctx, tx, d); err != nil {
			return nil, 0, err
		}
		// Without its channel, a message would wait for ever.
		if s.outbox.Has(d.Channel) && a.telling(d).due(found, at) {
			to = append(to, d)
		}
	}
	if len(to) > 0 {
		left, err := room(ctx, tx, ownerID)
		if err != nil {
			return nil, 0, err
		}
		if len(to) > left {
			to, dropped = to[:left], len(to)-left
		}
	}
	for _, d := range to {
		err := s.outbox.Add(ctx, tx, delivery.Request{
			To: delivery.Destination(d), Kind: delivery.Alert, UserID: ownerID, SubjectID: checkID, Within: deliveryTime,
		})
		if err != nil {
			return nil, 0, err
		}
		a.known[d] = knowledge{told: found, toldFor: at}
		channels = append(channels, d.Channel)
	}
	for _, d := range a.destinations {
		if err := a.remember(ctx, tx, d); err != nil {
			return nil, 0, err
		}
	}
	return channels, dropped, nil
}
