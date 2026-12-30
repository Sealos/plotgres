package webhooks

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	testTimeout = 25 * time.Second // Less than a proxy usually waits.
	// maxPerChannel is more than anyone wants to choose from.
	maxPerChannel = 100
	signingSize   = 32
)

var (
	errSetByServer  = &server.APIError{Status: http.StatusConflict, Code: "webhooks_set_by_server", Message: "The environment variables of the server set these addresses, so they cannot be changed here."}
	errNoPublicURL  = &server.APIError{Status: http.StatusConflict, Code: "public_url_required", Message: "Set PLOTGRES_PUBLIC_URL on the server first, because the links in the messages start with it."}
	errTooMany      = &server.APIError{Status: http.StatusConflict, Code: "too_many_webhooks", Message: fmt.Sprintf("There can be at most %d of them.", maxPerChannel)}
	errNameTaken    = server.Invalid("name_taken", "There is one with this name already.")
	errName         = server.Invalid("invalid_name", "Enter a name of at most 60 characters, without commas and equals signs.")
	errChannel      = server.Invalid("invalid_channel", "The channel must be teams or webhook.")
	errUnknown      = server.Invalid("channel_not_allowed", "There is no address with this name.")
	errNoSignature  = server.Invalid("invalid_secret", "Teams has no signing secret.")
	errEnterAgain   = server.Invalid("address_required", "Enter the address again, because the stored one cannot be read with the present encryption key.")
	errRenew        = server.Invalid("signing_secret_required", "Also make a new signing secret, because the stored one cannot be read with the present encryption key.")
	errTooManyTests = &server.APIError{Status: http.StatusTooManyRequests, Code: "too_many_tests", Message: "Too many test messages. Wait a minute and try again."}
)

func invalidAddress(message string) error { return server.Invalid("invalid_address", message) }

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/webhooks", Access: server.Administrator, Handler: s.answer(http.StatusOK, s.get)},
		{Method: http.MethodPost, Path: "/api/webhooks", Access: server.Administrator, Handler: s.answer(http.StatusCreated, s.create)},
		{Method: http.MethodPut, Path: "/api/webhooks/{id}", Access: server.Administrator, Handler: s.answer(http.StatusOK, s.replace)},
		{Method: http.MethodDelete, Path: "/api/webhooks/{id}", Access: server.Administrator, Handler: s.answer(http.StatusNoContent, s.remove)},
		{Method: http.MethodPost, Path: "/api/webhooks/test", Access: server.Administrator, Handler: s.answer(http.StatusNoContent, s.test)},
		{Method: http.MethodGet, Path: "/api/webhooks/names", Access: server.SignedIn, Handler: s.answer(http.StatusOK, s.names)},
	}
}

// answer writes what f returns. A body that could not be read has its answer already.
func (s *Service) answer(status int, f func(w http.ResponseWriter, r *http.Request) (any, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		result, err := f(w, r)
		switch {
		case errors.Is(err, errAnswered):
		case err != nil:
			server.WriteFailure(w, r, s.logger, err)
		case status == http.StatusNoContent:
			w.WriteHeader(status)
		default:
			server.WriteJSON(w, status, result)
		}
	})
}

var errAnswered = errors.New("the request is answered")

type settingsBody struct {
	// Source is environment or app.
	Source   string  `json:"source"`
	Webhooks []entry `json:"webhooks"`
}

// get has the names. The addresses are never shown.
func (s *Service) get(_ http.ResponseWriter, r *http.Request) (any, error) {
	all := map[string]settingsBody{}
	for _, channel := range []string{delivery.Teams, delivery.Webhook} {
		b := settingsBody{Source: "app"}
		if s.isFixed(channel) {
			b.Source = "environment"
		}
		var err error
		if b.Webhooks, err = s.list(r.Context(), channel); err != nil {
			return nil, err
		}
		all[channel] = b
	}
	return all, nil
}

// names answers everyone who can choose where a message goes.
func (s *Service) names(_ http.ResponseWriter, r *http.Request) (any, error) {
	all := map[string][]string{}
	for _, channel := range []string{delivery.Teams, delivery.Webhook} {
		found, err := s.list(r.Context(), channel)
		if err != nil {
			return nil, err
		}
		all[channel] = []string{}
		for _, e := range found {
			all[channel] = append(all[channel], e.Name)
		}
	}
	return all, nil
}

// savedBody is the answer to a change.
type savedBody struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// SigningSecret is there only if it was just made. Nothing shows it a second time.
	SigningSecret *string `json:"signing_secret"`
}

func newSigningSecret() string {
	key := make([]byte, signingSize)
	_, _ = rand.Read(key) // It never fails.
	return config.NewSigningSecret(key)
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Channel string `json:"channel"`
		Name    string `json:"name"`
		Address string `json:"address"`
	}
	if !server.ReadJSON(w, r, &in) {
		return nil, errAnswered
	}
	if in.Channel != delivery.Teams && in.Channel != delivery.Webhook {
		return nil, errChannel
	}
	name, ok := config.WebhookName(in.Name)
	if !ok {
		return nil, errName
	}
	address, err := checkAddress(in.Channel, in.Address)
	if err != nil {
		return nil, err
	}
	if !s.public.IsKnown() {
		return nil, errNoPublicURL
	}
	saved := &savedBody{Name: name}
	made := config.Webhook{Name: name, Address: address}
	if in.Channel == delivery.Webhook {
		signing := newSigningSecret()
		saved.SigningSecret, made.SigningSecret = &signing, config.NewSecret([]byte(signing))
	}
	err = s.change(r, func(ctx context.Context, tx pgx.Tx) error {
		if s.isFixed(in.Channel) {
			return errSetByServer
		}
		var count int
		var taken bool
		err := tx.QueryRow(ctx, "SELECT gen_random_uuid()::text, count(*), coalesce(bool_or(lower(name) = lower($2)), false) FROM plotgres.webhooks WHERE channel = $1", in.Channel, name).
			Scan(&saved.ID, &count, &taken)
		switch {
		case err != nil:
			return fmt.Errorf("count the webhooks: %w", err)
		case taken:
			return errNameTaken
		case count >= maxPerChannel:
			return errTooMany
		}
		if err := s.store(ctx, tx, saved.ID, in.Channel, made); err != nil {
			return err
		}
		return record(ctx, tx, audit.WebhookCreated, saved.ID, name, audit.Changed("webhook_channel", "", in.Channel))
	})
	if err != nil {
		return nil, err
	}
	s.log(r, slog.LevelInfo, "webhook created", slog.String("channel", in.Channel))
	return saved, nil
}

// replace changes the address or the signing secret. The name stays, because alerts and
// reports have it. What is stored gets the present encryption key in any case.
func (s *Service) replace(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := access.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	var in struct {
		// Address is nil to keep the one that is stored.
		Address          *string `json:"address"`
		NewSigningSecret bool    `json:"new_signing_secret"`
	}
	if !server.ReadJSON(w, r, &in) {
		return nil, errAnswered
	}
	saved := &savedBody{ID: id}
	err = s.change(r, func(ctx context.Context, tx pgx.Tx) error {
		before, err := one(ctx, tx, "id = $1", id)
		switch {
		case err != nil:
			return err
		case before == nil:
			return access.ErrNotFound
		case s.isFixed(before.channel):
			return errSetByServer
		case in.NewSigningSecret && before.channel != delivery.Webhook:
			return errNoSignature
		}
		saved.Name = before.name
		var changes []audit.Change
		after, err := s.decrypt(before)
		if err != nil {
			// With another encryption key, both have to be new.
			if in.Address == nil {
				return errEnterAgain
			}
			if before.channel == delivery.Webhook && !in.NewSigningSecret {
				return errRenew
			}
			after = &config.Webhook{Name: before.name}
		}
		if in.Address != nil {
			old := after.Address
			if after.Address, err = checkAddress(before.channel, *in.Address); err != nil {
				return err
			}
			changes = append(changes, audit.Change{Field: "webhook_address"})
			if !bytes.Equal(old.Reveal(), after.Address.Reveal()) {
				if err := delivery.Redirect(ctx, tx, before.destination()); err != nil {
					return err
				}
			}
		}
		if in.NewSigningSecret {
			signing := newSigningSecret()
			saved.SigningSecret, after.SigningSecret = &signing, config.NewSecret([]byte(signing))
			changes = append(changes, audit.Change{Field: "webhook_secret"})
		}
		if err := s.store(ctx, tx, id, before.channel, *after); err != nil || changes == nil {
			return err
		}
		return record(ctx, tx, audit.WebhookChanged, id, before.name, changes...)
	})
	if err != nil {
		return nil, err
	}
	s.log(r, slog.LevelInfo, "webhook changed")
	return saved, nil
}

// remove also ends what waits to be sent there, because another address can get the same name.
func (s *Service) remove(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := access.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	err = s.change(r, func(ctx context.Context, tx pgx.Tx) error {
		before, err := one(ctx, tx, "id = $1", id)
		switch {
		case err != nil:
			return err
		case before == nil:
			return access.ErrNotFound
		case s.isFixed(before.channel):
			return errSetByServer
		}
		if _, err := tx.Exec(ctx, "DELETE FROM plotgres.webhooks WHERE id = $1", id); err != nil {
			return fmt.Errorf("delete a webhook: %w", err)
		}
		if err := delivery.Abandon(ctx, tx, before.destination(), removedReason); err != nil {
			return err
		}
		return record(ctx, tx, audit.WebhookDeleted, id, before.name, audit.Changed("webhook_channel", before.channel, ""))
	})
	if err == nil {
		s.log(r, slog.LevelInfo, "webhook deleted")
	}
	return nil, err
}

// change runs a change, one at a time, unless the user is no administrator any more.
func (s *Service) change(r *http.Request, f func(ctx context.Context, tx pgx.Tx) error) error {
	return s.recheck.AsAdministrator(r, s.db, func(ctx context.Context, tx pgx.Tx) error {
		// Two administrators must not take the same name. Reading goes on.
		if _, err := tx.Exec(ctx, "LOCK TABLE plotgres.webhooks IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return fmt.Errorf("lock the webhooks: %w", err)
		}
		return f(ctx, tx)
	})
}

// record names where data can go, but never the address.
func record(ctx context.Context, tx pgx.Tx, action audit.Action, id, name string, changes ...audit.Change) error {
	for i := range changes {
		if old := changes[i].Old; old != nil && *old == "" {
			changes[i].Old = nil
		}
		if current := changes[i].New; current != nil && *current == "" {
			changes[i].New = nil
		}
	}
	return audit.Record(ctx, tx, audit.Event{Action: action, Actor: audit.CurrentUser(ctx), Target: audit.Webhook(id, name), Changes: changes})
}

// test sends to one of the addresses, without the outbox, and waits for the answer.
func (s *Service) test(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Channel string `json:"channel"`
		Name    string `json:"name"`
	}
	if !server.ReadJSON(w, r, &in) {
		return nil, errAnswered
	}
	if in.Channel != delivery.Teams && in.Channel != delivery.Webhook {
		return nil, errChannel
	}
	// The body can have arrived long after the session was checked.
	now, err := s.recheck.Again(r, s.db)
	if err != nil {
		return nil, err
	}
	err = s.sendTest(now.Context(), in.Channel, in.Name)
	if failure := new(delivery.Error); errors.As(err, &failure) {
		s.log(r, slog.LevelWarn, "test message not sent", slog.String("channel", in.Channel), slog.Any("error", err))
		return nil, server.Invalid("webhook_failed", failure.Reason)
	}
	if err == nil {
		s.log(r, slog.LevelInfo, "test message sent", slog.String("channel", in.Channel))
	}
	return nil, err
}

func (s *Service) sendTest(ctx context.Context, name, recipient string) error {
	if !s.public.IsKnown() {
		return errNoPublicURL
	}
	found, err := s.find(ctx, name, recipient)
	if err != nil {
		return err
	}
	if found == nil {
		return errUnknown
	}
	if !s.tests.Allow() {
		return errTooManyTests
	}
	ctx, cancel := context.WithTimeout(ctx, testTimeout)
	defer cancel()
	return (&channel{s, name}).Send(ctx, recipient, delivery.Message{
		ID:         rand.Text(),
		Title:      "Plotgres can send messages here",
		Paragraphs: []string{"This is a test. Nothing else is needed: the settings work."},
		Link:       &delivery.Link{Label: "Open Plotgres", URL: s.public.String()},
		Note:       server.CurrentUser(ctx).Name + " asked for it.",
	})
}

func (s *Service) log(r *http.Request, level slog.Level, event string, attrs ...slog.Attr) {
	attrs = append(attrs, slog.String("actor_id", server.CurrentUser(r.Context()).ID))
	s.logger.LogAttrs(r.Context(), level, event, append(server.RequestAttrs(r.Context()), attrs...)...)
}
