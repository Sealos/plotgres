package email

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	testsPerMinute = 5
	testTimeout    = 25 * time.Second // Less than a proxy usually waits.
)

// ErrNotConfigured is for what needs email.
var ErrNotConfigured = &server.APIError{Status: http.StatusConflict, Code: "email_not_configured", Message: "Plotgres is not set up to send email."}

var errTooManyTests = &server.APIError{Status: http.StatusTooManyRequests, Code: "too_many_tests", Message: "Too many test messages. Wait a minute and try again."}

// Service shows the settings to administrators and sends test messages.
type Service struct {
	db      *pgxpool.Pool
	sender  *Sender // nil if email is not configured
	public  address.Public
	logger  *slog.Logger
	recheck access.Recheck

	mu     sync.Mutex
	recent []time.Time // tests of the last minute, oldest first
}

// New returns a Service. sender is nil if email is not configured.
func New(db *pgxpool.Pool, sender *Sender, public address.Public, logger *slog.Logger, recheck access.Recheck) *Service {
	return &Service{db: db, sender: sender, public: public, logger: logger, recheck: recheck}
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/email", Access: server.Administrator, Handler: http.HandlerFunc(s.get)},
		{Method: http.MethodPost, Path: "/api/email/test", Access: server.Administrator, Handler: http.HandlerFunc(s.test)},
	}
}

type settingsBody struct {
	Host           string   `json:"host"`
	Port           uint16   `json:"port"`
	TLS            string   `json:"tls"`
	Username       string   `json:"username"`
	From           string   `json:"from"`
	AllowedDomains []string `json:"allowed_domains"`
}

func (s *Service) get(w http.ResponseWriter, _ *http.Request) {
	var settings *settingsBody
	if s.sender != nil {
		c := s.sender.config
		from := c.From.Address
		if c.From.Name != "" {
			from = c.From.Name + " <" + from + ">"
		}
		settings = &settingsBody{c.Host, c.Port, string(c.TLS), c.Username, from, append([]string{}, c.AllowedDomains...)}
	}
	server.WriteJSON(w, http.StatusOK, struct {
		// Settings is null if email is not configured. It does not have the password.
		Settings *settingsBody `json:"settings"`
	}{settings})
}

// test sends to the administrator who asks, so that nobody can write to strangers with it.
func (s *Service) test(w http.ResponseWriter, r *http.Request) {
	user := server.CurrentUser(r.Context())
	err := func() error {
		if s.sender == nil {
			return ErrNotConfigured
		}
		now, err := s.recheck.Again(r, s.db)
		if err != nil {
			return err
		}
		user = server.CurrentUser(now.Context()) // The address can be another one now.
		if !s.allowTest() {
			return errTooManyTests
		}
		ctx, cancel := context.WithTimeout(r.Context(), testTimeout)
		defer cancel()
		return s.sender.Send(ctx, user.Email, delivery.Message{
			Title:      "Plotgres can send email",
			Paragraphs: []string{"This is a test from Plotgres at " + s.public.String() + ".", "Nothing else is needed: the settings work."},
			Note:       user.Name + " asked for it.",
		})
	}()
	attrs := append(server.RequestAttrs(r.Context()), slog.String("actor_id", user.ID))
	if failure := new(delivery.Error); errors.As(err, &failure) {
		s.logger.LogAttrs(r.Context(), slog.LevelWarn, "test email not sent", append(attrs, slog.Any("error", err))...)
		err = server.Invalid("email_failed", failure.Reason)
	}
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, "test email sent", attrs...)
	w.WriteHeader(http.StatusNoContent)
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
