package slack

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
)

// maxChannels is more than anyone wants to choose from.
const maxChannels = 100

// stored is the workspace that an administrator connected.
type stored struct {
	config.Slack // Its Secret is empty: see decrypt.
	encrypted    secret.Encrypted
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// find returns nil if no workspace is connected in the app.
func find(ctx context.Context, db querier) (*stored, error) {
	s := &stored{}
	err := db.QueryRow(ctx, `
		SELECT method, ciphertext, key_id,
			ARRAY(SELECT channel FROM plotgres.slack_channels ORDER BY position),
			coalesce((SELECT channel FROM plotgres.slack_channels WHERE is_default), '')
		FROM plotgres.slack_workspace`).
		Scan(&s.Method, &s.encrypted.Ciphertext, &s.encrypted.KeyID, &s.Channels, &s.DefaultChannel)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find the settings for Slack: %w", err)
	}
	return s, nil
}

// binding ties the secret to where it is sent, as for a connection.
func binding(method config.SlackMethod) secret.Binding {
	host := apiHost
	if method == config.SlackWebhook {
		host = webhookHost
	}
	return secret.Binding{ConnectionID: "slack", Host: host, Port: 443, Username: string(method)}
}

// current returns the settings without the secret, or nil if Slack is not set up. Those of
// the server win over what was connected in the app.
func (s *Service) current(ctx context.Context) (*config.Slack, error) {
	if s.fixed != nil {
		return s.fixed, nil
	}
	found, err := find(ctx, s.db)
	if found == nil || err != nil {
		return nil, err
	}
	return &found.Slack, nil
}

// withSecret returns the settings for sending, or nil if Slack is not set up.
func (s *Service) withSecret(ctx context.Context) (*config.Slack, error) {
	if s.fixed != nil {
		return s.fixed, nil
	}
	found, err := find(ctx, s.db)
	if found == nil || err != nil {
		return nil, err
	}
	if found.Secret, err = s.keys.Decrypt(found.encrypted, binding(found.Method)); err != nil {
		return nil, errUnreadable
	}
	return &found.Slack, nil
}

// input is what an administrator enters.
type input struct {
	Method config.SlackMethod `json:"method"`
	// Secret is the address of the webhook or the token. Without it, the stored one stays.
	Secret         *string  `json:"secret"`
	DefaultChannel string   `json:"default_channel"`
	Channels       []string `json:"channels"`
}

// check returns the settings, in which the default channel is one of the channels.
func (in input) check() (c config.Slack, err error) {
	c.Method = in.Method
	switch in.Method {
	case config.SlackWebhook:
		if in.DefaultChannel != "" || len(in.Channels) > 0 {
			return c, server.Invalid("invalid_channels", "A webhook has one channel, which was chosen in Slack.")
		}
		if in.Secret != nil && !config.ValidSlackSecret(in.Method, strings.TrimSpace(*in.Secret)) {
			return c, server.Invalid("invalid_secret", "The address must be one of an incoming webhook, such as https://hooks.slack.com/services/T000/B000/XXXX.")
		}
	case config.SlackBotToken:
		if in.Secret != nil && !config.ValidSlackSecret(in.Method, strings.TrimSpace(*in.Secret)) {
			return c, server.Invalid("invalid_secret", "The token must be the bot token of a Slack app, which starts with xoxb-.")
		}
		var ok bool
		if c.DefaultChannel, ok = config.SlackChannel(in.DefaultChannel); !ok {
			return c, server.Invalid("invalid_default_channel", "Enter the name of a channel, such as #alerts, or its ID, such as C0123456789.")
		}
		c.Channels = []string{c.DefaultChannel}
		for _, value := range in.Channels {
			channel, ok := config.SlackChannel(value)
			if !ok {
				return c, server.Invalid("invalid_channels", "Each channel must be a name, such as #alerts, or an ID, such as C0123456789.")
			}
			if !slices.Contains(c.Channels, channel) {
				c.Channels = append(c.Channels, channel)
			}
		}
		if len(c.Channels) > maxChannels {
			return c, server.Invalid("invalid_channels", fmt.Sprintf("There can be at most %d channels.", maxChannels))
		}
	default:
		return c, server.Invalid("invalid_method", "The method must be webhook or bot_token.")
	}
	if in.Secret != nil {
		c.Secret = config.NewSecret([]byte(strings.TrimSpace(*in.Secret)))
	}
	return c, nil
}

// save stores the settings in the transaction of an administrator.
func (s *Service) save(ctx context.Context, tx pgx.Tx, c config.Slack) error {
	// Two administrators must not mix their channels. Reading goes on.
	if _, err := tx.Exec(ctx, "LOCK TABLE plotgres.slack_workspace IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return fmt.Errorf("lock the settings for Slack: %w", err)
	}
	before, err := find(ctx, tx)
	if err != nil {
		return err
	}
	replaced := c.Secret.Reveal() != nil
	if !replaced {
		if before == nil || before.Method != c.Method {
			return errSecretRequired
		}
		// This also gives it the current key.
		if c.Secret, err = s.keys.Decrypt(before.encrypted, binding(before.Method)); err != nil {
			return errSecretRequired
		}
	}
	encrypted := s.keys.Encrypt(c.Secret, binding(c.Method))
	_, err = tx.Exec(ctx, `
		INSERT INTO plotgres.slack_workspace (method, ciphertext, key_id) VALUES ($1, $2, $3)
		ON CONFLICT (only_one) DO UPDATE SET method = excluded.method, ciphertext = excluded.ciphertext, key_id = excluded.key_id, updated_at = now()`,
		c.Method, encrypted.Ciphertext, encrypted.KeyID)
	if err != nil {
		return fmt.Errorf("save the settings for Slack: %w", err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM plotgres.slack_channels"); err != nil {
		return fmt.Errorf("replace the channels for Slack: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO plotgres.slack_channels (channel, position, is_default)
		SELECT channel, position, channel = $2 FROM unnest($1::text[]) WITH ORDINALITY AS c (channel, position)`, c.Channels, c.DefaultChannel)
	if err != nil {
		return fmt.Errorf("save the channels for Slack: %w", err)
	}
	if replaced {
		if err := delivery.EndPause(ctx, tx, delivery.Slack); err != nil {
			return err
		}
	}
	return record(ctx, tx, before, c, replaced)
}

// record names what changed. The channels decide where data can go, so their names count.
func record(ctx context.Context, tx pgx.Tx, before *stored, after config.Slack, replaced bool) error {
	event := audit.Event{Action: audit.SlackChanged, Actor: audit.CurrentUser(ctx)}
	if before == nil {
		event.Action = audit.SlackConnected
		before = &stored{}
	}
	add := func(field, old, current string) {
		change := audit.Changed(field, old, current)
		if old == "" {
			change.Old = nil
		}
		if current == "" {
			change.New = nil
		}
		if old != current {
			event.Changes = append(event.Changes, change)
		}
	}
	add("slack_method", string(before.Method), string(after.Method))
	add("slack_default_channel", before.DefaultChannel, after.DefaultChannel)
	add("slack_channels", strings.Join(before.Channels, ", "), strings.Join(after.Channels, ", "))
	if replaced {
		event.Changes = append(event.Changes, audit.Change{Field: "slack_secret"})
	}
	if len(event.Changes) == 0 {
		return nil
	}
	return audit.Record(ctx, tx, event)
}

// remove deletes the settings. Nothing happens if there are none.
func remove(ctx context.Context, tx pgx.Tx) error {
	tag, err := tx.Exec(ctx, "DELETE FROM plotgres.slack_workspace")
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM plotgres.slack_channels"); err != nil {
		return err
	}
	if err := delivery.EndPause(ctx, tx, delivery.Slack); err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Event{Action: audit.SlackDisconnected, Actor: audit.CurrentUser(ctx)})
}
