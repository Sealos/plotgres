package sqlhelp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
)

// stored is the model that an administrator set up. Its Key is empty: see open.
type stored struct {
	config.SQLHelp
	encrypted *secret.Encrypted
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// find returns nil if no model is set up in the app.
func find(ctx context.Context, db querier) (*stored, error) {
	s := &stored{}
	var (
		ciphertext []byte
		keyID      *string
	)
	err := db.QueryRow(ctx, "SELECT provider, address, model, ciphertext, key_id FROM plotgres.sql_help_settings").
		Scan(&s.Provider, &s.Address, &s.Model, &ciphertext, &keyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find the settings for the help with SQL: %w", err)
	}
	if keyID != nil {
		s.encrypted = &secret.Encrypted{KeyID: *keyID, Ciphertext: ciphertext}
	}
	return s, nil
}

// binding ties the key to where it is sent, as for a connection.
func binding(c config.SQLHelp) secret.Binding {
	return secret.Binding{ConnectionID: "sql help", Host: c.Address, Port: 443, Username: string(c.Provider)}
}

// current returns the settings without the key, or nil if there is no model. Those of the server win over what was set up
// in the app.
func (s *Service) current(ctx context.Context) (*config.SQLHelp, error) {
	if s.fixed != nil {
		return s.fixed, nil
	}
	found, err := find(ctx, s.db)
	if found == nil || err != nil {
		return nil, err
	}
	return &found.SQLHelp, nil
}

// withKey returns the settings for sending, or errOff.
func (s *Service) withKey(ctx context.Context) (config.SQLHelp, error) {
	if s.fixed != nil {
		return *s.fixed, nil
	}
	found, err := find(ctx, s.db)
	if err != nil {
		return config.SQLHelp{}, err
	}
	if found == nil {
		return config.SQLHelp{}, errOff
	}
	return s.open(found)
}

func (s *Service) open(found *stored) (config.SQLHelp, error) {
	open := found.SQLHelp
	if found.encrypted != nil {
		var err error
		if open.Key, err = s.keys.Decrypt(*found.encrypted, binding(open)); err != nil {
			return open, errUnreadable
		}
	}
	return open, nil
}

// IsOn reports whether a model is set up.
func (s *Service) IsOn(ctx context.Context) (bool, error) {
	settings, err := s.current(ctx)
	return settings != nil, err
}

// settingsInput is what an administrator enters.
type settingsInput struct {
	Provider config.SQLHelpProvider `json:"provider"`
	Address  string                 `json:"address"`
	Model    string                 `json:"model"`
	// Key is nil to keep the stored one, and empty for none.
	Key *string `json:"key"`
}

// check returns the settings. If the key is to stay, before has it.
func (s *Service) check(in settingsInput, before *stored) (config.SQLHelp, error) {
	c := config.SQLHelp{Provider: in.Provider, Address: in.Address, Model: in.Model}
	if in.Provider != config.SQLHelpAnthropic && in.Provider != config.SQLHelpChatCompletions {
		return c, server.Invalid("invalid_provider", "The provider must be anthropic or chat_completions.")
	}
	if in.Key != nil {
		c.Key = config.NewSecret([]byte(*in.Key))
	} else {
		// Another address must not get the key of the present one, so the canonical form is compared, with any key.
		wanted := c
		wanted.Key = config.NewSecret([]byte("any"))
		if field, err := wanted.Check(false); err != nil {
			return c, invalidField(field, err)
		}
		switch {
		case before == nil || binding(before.SQLHelp) != binding(wanted):
			if in.Provider == config.SQLHelpAnthropic || before != nil && before.encrypted != nil {
				return c, errKeyRequired
			}
		default:
			open, err := s.open(before)
			if err != nil {
				return c, errKeyRequired
			}
			c.Key = open.Key
		}
	}
	// Without TLS, whoever is on the way reads the key and the schema, so only whoever runs the server can choose that.
	if field, err := c.Check(false); err != nil {
		return c, invalidField(field, err)
	}
	return c, nil
}

func invalidField(field string, err error) error {
	return server.Invalid("invalid_"+field, "The "+field+" "+err.Error()+".")
}

// save stores the settings in the transaction of an administrator.
func (s *Service) save(ctx context.Context, tx pgx.Tx, in settingsInput) (saved config.SQLHelp, err error) {
	// Two administrators must not mix their settings. Reading goes on.
	if _, err := tx.Exec(ctx, "LOCK TABLE plotgres.sql_help_settings IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return saved, fmt.Errorf("lock the settings for the help with SQL: %w", err)
	}
	before, err := find(ctx, tx)
	if err != nil {
		return saved, err
	}
	if saved, err = s.check(in, before); err != nil {
		return saved, err
	}
	var (
		ciphertext []byte
		keyID      *string
	)
	if len(saved.Key.Reveal()) > 0 {
		encrypted := s.keys.Encrypt(saved.Key, binding(saved)) // This also gives a stored one the current key.
		ciphertext, keyID = encrypted.Ciphertext, &encrypted.KeyID
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO plotgres.sql_help_settings (provider, address, model, ciphertext, key_id) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (only_one) DO UPDATE SET provider = excluded.provider, address = excluded.address, model = excluded.model,
			ciphertext = excluded.ciphertext, key_id = excluded.key_id, updated_at = now()`,
		saved.Provider, saved.Address, saved.Model, ciphertext, keyID)
	if err != nil {
		return saved, fmt.Errorf("save the settings for the help with SQL: %w", err)
	}
	return saved, record(ctx, tx, before, saved, in.Key != nil)
}

// record names what changed. The address decides where the schema goes, so it counts. The key is only named.
func record(ctx context.Context, tx pgx.Tx, before *stored, after config.SQLHelp, isNewKey bool) error {
	event := audit.Event{Action: audit.SQLHelpChanged, Actor: audit.CurrentUser(ctx)}
	if before == nil {
		event.Action, before = audit.SQLHelpConnected, &stored{}
	}
	add := func(field, old, current string) {
		if old == current {
			return
		}
		change := audit.Changed(field, old, current)
		if old == "" {
			change.Old = nil
		}
		event.Changes = append(event.Changes, change)
	}
	add("sql_help_provider", string(before.Provider), string(after.Provider))
	add("sql_help_address", before.Address, after.Address)
	add("sql_help_model", before.Model, after.Model)
	if isNewKey && (before.encrypted != nil || len(after.Key.Reveal()) > 0) {
		event.Changes = append(event.Changes, audit.Change{Field: "sql_help_key"})
	}
	if len(event.Changes) == 0 {
		return nil
	}
	return audit.Record(ctx, tx, event)
}

// remove deletes the settings. Nothing happens if there are none.
func remove(ctx context.Context, tx pgx.Tx) error {
	tag, err := tx.Exec(ctx, "DELETE FROM plotgres.sql_help_settings")
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return audit.Record(ctx, tx, audit.Event{Action: audit.SQLHelpDisconnected, Actor: audit.CurrentUser(ctx)})
}

// receiver is who gets what is sent, as people read it.
type receiver struct {
	Host  string `json:"host"`
	Model string `json:"model"`
}

func receiverOf(c config.SQLHelp) receiver {
	parsed, err := url.Parse(c.Address)
	if err != nil {
		return receiver{Model: c.Model}
	}
	return receiver{parsed.Host, c.Model}
}

type settingsBody struct {
	// Source is environment or app.
	Source   string                 `json:"source"`
	Provider config.SQLHelpProvider `json:"provider"`
	Address  string                 `json:"address"`
	Host     string                 `json:"host"`
	Model    string                 `json:"model"`
	HasKey   bool                   `json:"has_key"`
}

type limitsBody struct {
	PerUser   int `json:"per_user"`
	Total     int `json:"total"`
	Kilobytes int `json:"kilobytes"`
	Seconds   int `json:"seconds"`
}

// answerSettings is what administrators see. It does not have the key.
func (s *Service) answerSettings(ctx context.Context) (any, error) {
	var body struct {
		// Settings is null if there is no model.
		Settings *settingsBody `json:"settings"`
		Limits   limitsBody    `json:"limits"`
		// Connections are the names of those whose schema may be sent.
		Connections []string `json:"connections"`
		Usage       usage    `json:"usage"`
	}
	body.Limits = limitsBody{s.limits.PerUser, s.limits.Total, s.limits.Bytes / 1000, int(s.limits.Time.Seconds())}
	if s.fixed != nil {
		body.Settings = &settingsBody{"environment", s.fixed.Provider, s.fixed.Address, receiverOf(*s.fixed).Host, s.fixed.Model, len(s.fixed.Key.Reveal()) > 0}
	} else if found, err := find(ctx, s.db); err != nil {
		return nil, err
	} else if found != nil {
		body.Settings = &settingsBody{"app", found.Provider, found.Address, receiverOf(found.SQLHelp).Host, found.Model, found.encrypted != nil}
	}
	rows, _ := s.db.Query(ctx, "SELECT name FROM plotgres.connections WHERE allow_sql_help ORDER BY lower(name), id")
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("list the connections that allow help with SQL: %w", err)
	}
	body.Connections = append([]string{}, names...)
	body.Usage, err = s.recentUsage(ctx)
	return body, err
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) {
	body, err := s.answerSettings(r.Context())
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, body)
}

func (s *Service) put(w http.ResponseWriter, r *http.Request) {
	var in settingsInput
	if !server.ReadJSON(w, r, &in) {
		return
	}
	err := s.change(r, func(ctx context.Context, tx pgx.Tx) error {
		_, err := s.save(ctx, tx, in)
		return err
	})
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	s.logEvent(r, "settings for the help with SQL saved")
	s.get(w, r)
}

func (s *Service) disconnect(w http.ResponseWriter, r *http.Request) {
	if err := s.change(r, remove); err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	s.logEvent(r, "help with SQL turned off")
	w.WriteHeader(http.StatusNoContent)
}
