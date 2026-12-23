// Package slack sends messages to channels of a Slack workspace. The environment sets it
// up, or an administrator does it in the app.
package slack

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	testsPerMinute = 5
	testTimeout    = 25 * time.Second // Less than a proxy usually waits.
)

var (
	errNotConfigured  = &server.APIError{Status: http.StatusConflict, Code: "slack_not_configured", Message: "Slack is not connected."}
	errSetByServer    = &server.APIError{Status: http.StatusConflict, Code: "slack_set_by_server", Message: "The environment variables of the server set up Slack, so it cannot be changed here."}
	errNoPublicURL    = &server.APIError{Status: http.StatusConflict, Code: "public_url_required", Message: "Set PLOTGRES_PUBLIC_URL on the server first, because the links in the messages start with it."}
	errSecretRequired = server.Invalid("secret_required", "Enter the token or the address of the webhook again.")
	errOtherChannel   = server.Invalid("channel_not_allowed", "This channel is not one of those that may be used.")
	errTooManyTests   = &server.APIError{Status: http.StatusTooManyRequests, Code: "too_many_tests", Message: "Too many test messages. Wait a minute and try again."}

	// It can be corrected while a message waits.
	errUnreadable = &delivery.Error{Reason: "The token or the address of the webhook was encrypted with another key. It has to be entered again in the settings for Slack."}
)

// Service is a delivery.Channel, and shows, changes and tests its settings.
type Service struct {
	db           *pgxpool.Pool
	logger       *slog.Logger
	recheck      access.Recheck
	keys         *secret.Keyring
	publicOrigin string
	// fixed are the settings of the environment. nil means that the app decides.
	fixed  *config.Slack
	client *http.Client

	mu     sync.Mutex
	recent []time.Time // tests of the last minute, oldest first
}

// New returns a Service. fixed is nil if the environment does not set up Slack. The channel
// works before UseRecheck, but the routes do not.
func New(db *pgxpool.Pool, logger *slog.Logger, keys *secret.Keyring, publicOrigin string, fixed *config.Slack) *Service {
	// Nobody can enter another host, so these two count as listed, as the SMTP server does.
	dialer := pgdial.NewDialer([]string{apiHost, webhookHost}, nil)
	return &Service{db: db, logger: logger, keys: keys, publicOrigin: publicOrigin, fixed: fixed, client: newClient(Network{Dial: dialer.Dial})}
}

// UseRecheck sets how changes check the session. Whoever provides it needs the outbox, and
// that needs this channel, so it cannot be an argument of New.
func (s *Service) UseRecheck(recheck access.Recheck) { s.recheck = recheck }

// UseNetwork replaces the way to Slack, for tests.
func (s *Service) UseNetwork(network Network) { s.client = newClient(network) }

// Name implements delivery.Channel.
func (s *Service) Name() string { return delivery.Slack }

// Accepts implements delivery.Channel.
func (s *Service) Accepts(ctx context.Context, recipient string) (bool, error) {
	settings, err := s.current(ctx)
	return settings != nil && s.publicOrigin != "" && slices.Contains(recipients(settings), recipient), err
}

// recipients are the channels that may be used, as messages name them. The first one is
// the default.
func recipients(settings *config.Slack) []string {
	if settings.Method == config.SlackWebhook {
		return []string{delivery.SlackWebhook}
	}
	return settings.Channels
}

// Send implements delivery.Channel. What may be used is decided now, and not when the
// message was added.
func (s *Service) Send(ctx context.Context, recipient string, message delivery.Message) error {
	settings, err := s.withSecret(ctx)
	switch {
	case err != nil:
		return err
	case settings == nil:
		return &delivery.Error{Reason: "Slack is not connected any more.", Permanent: true}
	case s.publicOrigin == "":
		return &delivery.Error{Reason: errNoPublicURL.Message}
	case !slices.Contains(recipients(settings), recipient):
		return &delivery.Error{Reason: "This channel is not one of those that may be used any more.", Permanent: true}
	}
	return post(ctx, s.client, *settings, recipient, message)
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/slack", Access: server.Administrator, Handler: http.HandlerFunc(s.get)},
		{Method: http.MethodPut, Path: "/api/slack", Access: server.Administrator, Handler: http.HandlerFunc(s.put)},
		{Method: http.MethodDelete, Path: "/api/slack", Access: server.Administrator, Handler: http.HandlerFunc(s.disconnect)},
		{Method: http.MethodPost, Path: "/api/slack/test", Access: server.Administrator, Handler: http.HandlerFunc(s.test)},
		{Method: http.MethodGet, Path: "/api/slack/channels", Access: server.SignedIn, Handler: http.HandlerFunc(s.channels)},
	}
}

type settingsBody struct {
	// Source is environment or app.
	Source         string             `json:"source"`
	Method         config.SlackMethod `json:"method"`
	DefaultChannel string             `json:"default_channel"`
	Channels       []string           `json:"channels"`
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) {
	settings, err := s.current(r.Context())
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	s.write(w, settings)
}

func (s *Service) write(w http.ResponseWriter, settings *config.Slack) {
	var body *settingsBody
	if settings != nil {
		body = &settingsBody{"app", settings.Method, settings.DefaultChannel, append([]string{}, settings.Channels...)}
		if s.fixed != nil {
			body.Source = "environment"
		}
	}
	server.WriteJSON(w, http.StatusOK, struct {
		// Settings is null if Slack is not connected. It does not have the secret.
		Settings *settingsBody `json:"settings"`
	}{body})
}

func (s *Service) put(w http.ResponseWriter, r *http.Request) {
	var in input
	if !server.ReadJSON(w, r, &in) {
		return
	}
	settings, err := in.check()
	if err == nil && s.publicOrigin == "" {
		err = errNoPublicURL
	}
	if err == nil {
		err = s.change(r, func(ctx context.Context, tx pgx.Tx) error { return s.save(ctx, tx, settings) })
	}
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	s.log(r, slog.LevelInfo, "Slack settings saved", slog.String("method", string(settings.Method)))
	s.write(w, &settings)
}

func (s *Service) disconnect(w http.ResponseWriter, r *http.Request) {
	if err := s.change(r, remove); err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	s.log(r, slog.LevelInfo, "Slack disconnected")
	w.WriteHeader(http.StatusNoContent)
}

// change runs a change of the settings, unless the server sets them or the user is no
// administrator any more.
func (s *Service) change(r *http.Request, f func(ctx context.Context, tx pgx.Tx) error) error {
	if s.fixed != nil {
		return errSetByServer
	}
	return store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx, err := s.recheck(tx, r)
		if err != nil {
			return err
		}
		if err := access.RequireAdministrator(ctx, tx, server.CurrentUser(ctx)); err != nil {
			return err
		}
		return f(ctx, tx)
	})
}

// channels answers everyone who can choose where a message goes.
func (s *Service) channels(w http.ResponseWriter, r *http.Request) {
	settings, err := s.current(r.Context())
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	body := struct {
		Channels []string `json:"channels"`
		// Default is null if Slack is not connected.
		Default *string `json:"default"`
	}{Channels: []string{}}
	if settings != nil {
		body.Channels = recipients(settings)
		body.Default = &body.Channels[0]
	}
	server.WriteJSON(w, http.StatusOK, body)
}

// test sends to one of the channels, without the outbox, and waits for the answer.
func (s *Service) test(w http.ResponseWriter, r *http.Request) {
	var in struct {
		// Channel is the default one if it is empty.
		Channel string `json:"channel"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	// The body can have arrived long after the session was checked.
	now, err := s.recheck.Again(r, s.db)
	if err == nil {
		err = s.sendTest(now.Context(), in.Channel)
	}
	if failure := new(delivery.Error); errors.As(err, &failure) {
		s.log(r, slog.LevelWarn, "test message to Slack not sent", slog.Any("error", err))
		err = server.Invalid("slack_failed", failure.Reason)
	}
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	s.log(r, slog.LevelInfo, "test message to Slack sent")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) sendTest(ctx context.Context, channel string) error {
	settings, err := s.current(ctx)
	if err != nil {
		return err
	}
	if settings == nil {
		return errNotConfigured
	}
	if s.publicOrigin == "" {
		return errNoPublicURL
	}
	allowed := recipients(settings)
	if channel == "" {
		channel = allowed[0]
	}
	if !slices.Contains(allowed, channel) {
		return errOtherChannel
	}
	if !s.allowTest() {
		return errTooManyTests
	}
	ctx, cancel := context.WithTimeout(ctx, testTimeout)
	defer cancel()
	return s.Send(ctx, channel, delivery.Message{
		Title:      "Plotgres can send messages to Slack",
		Paragraphs: []string{"This is a test. Nothing else is needed: the settings work."},
		Link:       &delivery.Link{Label: "Open Plotgres", URL: s.publicOrigin},
		Note:       server.CurrentUser(ctx).Name + " asked for it.",
	})
}

func (s *Service) allowTest() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for len(s.recent) > 0 && now.Sub(s.recent[0]) >= time.Minute {
		s.recent = s.recent[1:]
	}
	if len(s.recent) >= testsPerMinute {
		return false
	}
	s.recent = append(s.recent, now)
	return true
}

func (s *Service) log(r *http.Request, level slog.Level, event string, attrs ...slog.Attr) {
	attrs = append(attrs, slog.String("actor_id", server.CurrentUser(r.Context()).ID))
	s.logger.LogAttrs(r.Context(), level, event, append(server.RequestAttrs(r.Context()), attrs...)...)
}
