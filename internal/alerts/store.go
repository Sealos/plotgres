package alerts

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/jobs"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

// repetition is how often recipients are told, as the API has it.
type repetition struct {
	Kind Repeat `json:"kind"`
	// PauseMinutes is only for AfterPause.
	PauseMinutes int `json:"pause_minutes,omitempty"`
}

// inclusion is what a message has besides the name of the alert, a link and what happened.
type inclusion struct {
	Question  bool `json:"question"`
	Condition bool `json:"condition"`
	Value     bool `json:"value"`
}

// destination is who gets the messages, for example an address of the channel email. The
// channel decides what a recipient is.
type destination struct {
	Channel   string `json:"channel"`
	Recipient string `json:"recipient"`
}

// alert is one as it is stored, with only the frequency of its schedule.
type alert struct {
	id           string // also that of its schedule
	name         string
	questionID   string
	questionName string
	// questionFolder and questionOwner decide who may know about the question, see library.MaySee.
	questionFolder string
	questionOwner  string
	// archived is whether the question is in the archive, where it counts as deleted.
	archived       bool
	connectionID   string
	connectionName string
	// identity is whether the connection tells the database who runs a query, and forbidden
	// whether nothing that comes from it may be stored.
	identity, forbidden bool
	condition           Condition
	conditionSince      time.Time
	repeat              repetition
	include             inclusion
	state               *State // nil before the first check
	stateSince          *time.Time
	mutedUntil          *time.Time // nil also if it is over
	schedule            jobs.Schedule
	destinations        []destination
	known               map[destination]knowledge // as it is stored, see correct
}

func (a *alert) telling(d destination) telling {
	return telling{
		knowledge: a.known[d], repeat: a.repeat.Kind, pause: time.Duration(a.repeat.PauseMinutes) * time.Minute,
		byDay: a.schedule.IsByDay(), muted: a.mutedUntil != nil,
	}
}

// requireQuestion returns access.ErrNotFound if the owner of the alert may not see its question any more.
func (a *alert) requireQuestion(ctx context.Context, db access.DB, owner server.User) error {
	if a.archived || !library.MaySee(owner, a.questionFolder, a.questionOwner) {
		return access.ErrNotFound
	}
	return access.Require(ctx, db, owner, a.connectionID, access.View)
}

// find returns an alert, or access.ErrNotFound. The caller checks who asks.
func find(ctx context.Context, db access.DB, id string) (*alert, error) {
	found, err := list(ctx, db, "a.schedule_id = $1", id)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, access.ErrNotFound
	}
	return found[0], nil
}

// list returns the alerts for which a condition is true, by their names. The condition is a
// constant of this package.
func list(ctx context.Context, db access.DB, condition string, args ...any) ([]*alert, error) {
	rows, _ := db.Query(ctx, `
		SELECT a.schedule_id::text, a.name, q.id::text, q.name, `+library.FolderOf("q")+`, `+library.OwnerOf("q")+`::text, q.archived_at IS NOT NULL, c.id::text, c.name, c.expose_user_identity, c.forbid_stored_results,
			a.condition, coalesce(a.column_name, ''), a.lower_bound::text, a.upper_bound::text, a.condition_since,
			a.repeat, coalesce(a.pause_minutes, 0), a.include_question, a.include_condition, a.include_value,
			a.state, a.state_since, CASE WHEN a.muted_until > now() THEN a.muted_until END, s.frequency
		FROM plotgres.alerts a
		JOIN plotgres.schedules s ON s.id = a.schedule_id
		JOIN plotgres.questions q ON q.id = a.question_id
		JOIN plotgres.connections c ON c.id = q.connection_id
		WHERE `+condition+`
		ORDER BY lower(a.name), a.schedule_id`, args...)
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*alert, error) {
		a := &alert{destinations: []destination{}, known: map[destination]knowledge{}}
		err := row.Scan(&a.id, &a.name, &a.questionID, &a.questionName, &a.questionFolder, &a.questionOwner, &a.archived, &a.connectionID, &a.connectionName, &a.identity, &a.forbidden,
			&a.condition.Kind, &a.condition.Column, &a.condition.Lower, &a.condition.Upper, &a.conditionSince,
			&a.repeat.Kind, &a.repeat.PauseMinutes, &a.include.Question, &a.include.Condition, &a.include.Value,
			&a.state, &a.stateSince, &a.mutedUntil, &a.schedule.Frequency)
		return a, err
	})
	if err != nil {
		return nil, fmt.Errorf("find alerts: %w", err)
	}
	byID, ids := make(map[string]*alert, len(found)), make([]string, len(found))
	for i, a := range found {
		byID[a.id], ids[i] = a, a.id
	}
	var (
		id      string
		d       destination
		told    *State
		toldFor *time.Time
	)
	rows, _ = db.Query(ctx, "SELECT alert_id::text, channel, recipient, told_state, told_for FROM plotgres.alert_destinations WHERE alert_id = ANY ($1) ORDER BY alert_id, position", ids)
	_, err = pgx.ForEachRow(rows, []any{&id, &d.Channel, &d.Recipient, &told, &toldFor}, func() error {
		byID[id].destinations = append(byID[id].destinations, d)
		if told != nil {
			byID[id].known[d] = knowledge{told: *told, toldFor: *toldFor}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find the destinations of alerts: %w", err)
	}
	return found, nil
}

// write stores what an owner chose for a new alert or one that exists. A new condition begins
// anew: what was found and told before says nothing about it.
func write(ctx context.Context, tx pgx.Tx, id, questionID string, in *input) error {
	c, i := in.Condition, in.Include
	pause := &in.Repeat.PauseMinutes
	if in.Repeat.Kind != AfterPause {
		pause = nil
	}
	batch := &pgx.Batch{}
	batch.Queue(`
		INSERT INTO plotgres.alerts AS a (schedule_id, question_id, name, condition, column_name, lower_bound, upper_bound, repeat, pause_minutes,
			include_question, include_condition, include_value)
		VALUES ($1, $2, $3, $4, nullif($5, ''), $6::text::numeric, $7::text::numeric, $8, $9, $10, $11, $12)
		ON CONFLICT (schedule_id) DO UPDATE SET name = excluded.name, condition = excluded.condition, column_name = excluded.column_name,
			lower_bound = excluded.lower_bound, upper_bound = excluded.upper_bound, repeat = excluded.repeat, pause_minutes = excluded.pause_minutes,
			include_question = excluded.include_question, include_condition = excluded.include_condition, include_value = excluded.include_value`,
		id, questionID, in.Name, c.Kind, c.Column, c.Lower, c.Upper, in.Repeat.Kind, pause, i.Question, i.Condition, i.Value)
	channels, names := make([]string, len(in.Destinations)), make([]string, len(in.Destinations))
	for i, d := range in.Destinations {
		channels[i], names[i] = d.Channel, d.Recipient
	}
	// Those that stay keep what they were told.
	batch.Queue(`
		DELETE FROM plotgres.alert_destinations
		WHERE alert_id = $1 AND (channel, recipient) NOT IN (SELECT * FROM unnest($2::text[], $3::text[]))`, id, channels, names)
	batch.Queue(`
		INSERT INTO plotgres.alert_destinations (alert_id, position, channel, recipient)
		SELECT $1, position, channel, recipient FROM unnest($2::text[], $3::text[]) WITH ORDINALITY chosen (channel, recipient, position)
		ON CONFLICT (alert_id, channel, recipient) DO UPDATE SET position = excluded.position`, id, channels, names)
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("store an alert: %w", err)
	}
	return nil
}

// restart forgets what was found and told. The time is that of the clock and not of the
// transaction, which can have waited for a check to end.
func restart(ctx context.Context, tx pgx.Tx, id string) error {
	_, err := tx.Exec(ctx, `
		UPDATE plotgres.alerts SET condition_since = clock_timestamp(), state = NULL, state_since = NULL WHERE schedule_id = $1`, id)
	if err == nil {
		_, err = tx.Exec(ctx, "UPDATE plotgres.alert_destinations SET told_state = NULL, told_for = NULL WHERE alert_id = $1", id)
	}
	if err != nil {
		return fmt.Errorf("restart an alert: %w", err)
	}
	return nil
}

// same reports whether two conditions ask the same, also if a number is written differently.
func (c *Condition) same(other *Condition) bool {
	equal := func(a, b *string) bool {
		return a == nil && b == nil || a != nil && b != nil && number(*a).Cmp(number(*b)) == 0
	}
	return c.Kind == other.Kind && c.Column == other.Column && equal(c.Lower, other.Lower) && equal(c.Upper, other.Upper)
}

// recipients is how the audit log has the destinations.
func recipients(destinations []destination) string {
	names := make([]string, len(destinations))
	for i, d := range destinations {
		names[i] = d.Channel + ": " + d.Recipient
	}
	slices.Sort(names)
	return strings.Join(names, ", ")
}
