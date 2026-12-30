// Package webhooks sends messages to Microsoft Teams and to webhooks that any program can
// receive. They have their addresses, rules and routes in common, and differ in what a
// request contains. The environment sets the addresses, or an administrator enters them.
package webhooks

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/outbound"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/secret"
)

const requestTimeout = 15 * time.Second

// errUnreadable can be corrected while a message waits.
var errUnreadable = &delivery.Error{Reason: "The address was encrypted with another key. It has to be entered again in the settings."}

// removedReason is what the owner of a message reads if the address was deleted before it was sent.
const removedReason = "An administrator removed this address."

// Service stores, shows, changes and tests the addresses, and sends to them.
type Service struct {
	db      *pgxpool.Pool
	logger  *slog.Logger
	recheck access.Recheck
	keys    *secret.Keyring
	public  address.Public
	dialer  *pgdial.Dialer
	// network replaces dialer in tests.
	network *outbound.Network
	// fixed are the addresses of the environment. A channel without any is set up in the app.
	fixed map[string][]config.Webhook
	tests delivery.TestLimit
}

// New returns a Service. The channels work before UseRecheck, but the routes do not.
func New(db *pgxpool.Pool, logger *slog.Logger, keys *secret.Keyring, public address.Public, dialer *pgdial.Dialer, teams, others []config.Webhook) *Service {
	return &Service{db: db, logger: logger, keys: keys, public: public, dialer: dialer,
		fixed: map[string][]config.Webhook{delivery.Teams: teams, delivery.Webhook: others}}
}

// UseRecheck sets how changes check the session. Whoever provides it needs the outbox, and
// that needs the channels, so it cannot be an argument of New.
func (s *Service) UseRecheck(recheck access.Recheck) { s.recheck = recheck }

// UseNetwork replaces the way to the receivers, for tests.
func (s *Service) UseNetwork(network outbound.Network) { s.network = &network }

// Channels returns what the outbox sends with.
func (s *Service) Channels() []delivery.Channel {
	return []delivery.Channel{&channel{s, delivery.Teams}, &channel{s, delivery.Webhook}}
}

// channel is a delivery.Channel. Its recipients are the names of the addresses.
type channel struct {
	*Service
	name string
}

func (c *channel) Name() string { return c.name }

func (c *channel) Accepts(ctx context.Context, recipient string) (bool, error) {
	if !c.public.IsKnown() {
		return false, nil
	}
	found, err := c.find(ctx, c.name, recipient)
	return found != nil, err
}

// Send implements delivery.Channel. What may be used is decided now, and not when the
// message was added.
func (c *channel) Send(ctx context.Context, recipient string, message delivery.Message) error {
	to, err := c.withSecrets(ctx, c.name, recipient)
	switch {
	case err != nil:
		return err
	case to == nil:
		return &delivery.Error{Reason: removedReason, Permanent: true}
	case !c.public.IsKnown():
		return &delivery.Error{Reason: errNoPublicURL.Message}
	}
	address := string(to.Address.Reveal())
	if c.name == delivery.Teams && config.CheckTeamsAddress(address) != "" || !config.ValidWebhookAddress(address) {
		return &delivery.Error{Reason: "The address is not valid. It has to be entered again in the settings.", Permanent: true}
	}
	body, header, err := write(c.name, message, *to, time.Now())
	if err != nil {
		return err
	}
	return c.post(ctx, address, c.name == delivery.Teams || c.isFixed(c.name), body, header)
}

func (s *Service) isFixed(channel string) bool { return len(s.fixed[channel]) > 0 }

// post sends one request. trusted is for a host that nobody could choose in the app: it
// counts as listed, as that of the SMTP server does. Every error is a delivery.Error, and
// has neither the address nor anything that the receiver said.
func (s *Service) post(ctx context.Context, address string, trusted bool, body []byte, header http.Header) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return &delivery.Error{Reason: "The address is not valid. It has to be entered again in the settings.", Permanent: true}
	}
	request.Header = header
	request.Header.Set("Content-Type", "application/json; charset=utf-8")
	request.Header.Set("User-Agent", "Plotgres")
	network := outbound.Network{Dial: s.dialer.Dial}
	if trusted {
		network.Dial = s.dialer.Allowing(request.URL.Hostname()).Dial
	}
	if s.network != nil {
		network = *s.network
	}
	// Each message has a connection of its own, so that the address is checked each time.
	client := outbound.NewClient(network, requestTimeout, func(to *url.URL) bool { return to.String() == request.URL.String() })
	defer client.CloseIdleConnections()
	response, err := client.Do(request)
	if err != nil {
		return &delivery.Error{Reason: "Plotgres cannot reach the address: " + outbound.Describe(err) + "."}
	}
	// A little of it, so that the connection ends in good order. Nobody sees it.
	_, _ = io.CopyN(io.Discard, response.Body, 4<<10)
	_ = response.Body.Close()
	return judge(response)
}

// judge reads only the status. The body could contain anything.
func judge(response *http.Response) error {
	status := response.StatusCode
	said := "The receiver answered with the HTTP status " + strconv.Itoa(status)
	switch {
	case status >= 200 && status < 300:
		return nil
	case status >= 300 && status < 400:
		return &delivery.Error{Reason: said + ", a redirect, which Plotgres does not follow.", Permanent: true}
	case status == http.StatusTooManyRequests, status == http.StatusServiceUnavailable:
		return &delivery.Error{Reason: said + ", so it is not accepting messages for a moment.", RetryAfter: outbound.RetryAfter(response.Header), OnlyRecipient: true}
	case status == http.StatusRequestTimeout, status == http.StatusTooEarly, status >= 500:
		return &delivery.Error{Reason: said + "."}
	case status == http.StatusUnauthorized, status == http.StatusForbidden, status == http.StatusNotFound, status == http.StatusGone:
		return &delivery.Error{Reason: said + ". The address does not work any more, or the receiver does not accept messages from Plotgres.", Permanent: true}
	}
	return &delivery.Error{Reason: said + ", so it did not take the message.", Permanent: true}
}
