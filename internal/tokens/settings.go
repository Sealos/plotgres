package tokens

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// source says who decided a setting.
type source string

const (
	fromEnvironment source = "environment"
	fromApp         source = "app"
)

func sourceOf[T any](fixed *T) source {
	if fixed != nil {
		return fromEnvironment
	}
	return fromApp
}

// settings are what counts now.
type settings struct {
	Enabled       bool   `json:"enabled"`
	EnabledSource source `json:"enabled_source"`
	MaxDays       int    `json:"max_days"`
	MaxDaysSource source `json:"max_days_source"`
	// MCP is whether the MCP server is on. It answers only while Enabled is true too.
	MCP       bool   `json:"mcp"`
	MCPSource source `json:"mcp_source"`
	// SignInDays is for how many days after a sign-in the tokens of somebody without a password, or with something
	// from groups, work, see
	// access.TokenPausesAt. 0 is for ever.
	SignInDays       int    `json:"sign_in_days"`
	SignInDaysSource source `json:"sign_in_days_source"`
	// ApplicationHosts are the hosts whose applications people can connect to the MCP server by signing in. That
	// needs Enabled, MCP and CanSignIn too.
	ApplicationHosts       []string `json:"application_hosts"`
	ApplicationHostsSource source   `json:"application_hosts_source"`
	// CanSignIn is whether the public address of the server allows it.
	CanSignIn bool `json:"can_sign_in"`
}

// signsIn reports whether applications can send people here to sign in.
func (now settings) signsIn() bool {
	return now.Enabled && now.MCP && now.CanSignIn && len(now.ApplicationHosts) > 0
}

// chosen returns what an administrator entered in Plotgres, whatever the environment says.
func chosen(ctx context.Context, db access.DB) (now settings, err error) {
	rows, _ := db.Query(ctx, "SELECT api_tokens_enabled, api_token_max_days, mcp_enabled, api_token_sign_in_days, ARRAY(SELECT host FROM plotgres.application_hosts ORDER BY position) FROM plotgres.instance_settings")
	_, err = pgx.ForEachRow(rows, []any{&now.Enabled, &now.MaxDays, &now.MCP, &now.SignInDays, &now.ApplicationHosts}, func() error { return nil })
	if err != nil {
		return now, fmt.Errorf("find the settings for the API: %w", err)
	}
	return now, nil
}

// current returns the settings that count.
func (s *Service) current(ctx context.Context, db access.DB) (settings, error) {
	now, err := chosen(ctx, db)
	now.EnabledSource, now.MaxDaysSource, now.MCPSource = sourceOf(s.fixed.Tokens), sourceOf(s.fixed.TokenMaxDays), sourceOf(s.fixed.MCP)
	now.SignInDaysSource = sourceOf(s.fixed.TokenSignInDays)
	now.CanSignIn, now.ApplicationHostsSource = config.CanSignInApplications(s.site.Origin), fromApp
	if s.fixed.ApplicationHosts != nil {
		now.ApplicationHosts, now.ApplicationHostsSource = s.fixed.ApplicationHosts, fromEnvironment
	}
	if s.fixed.Tokens != nil {
		now.Enabled = *s.fixed.Tokens
	}
	if s.fixed.TokenMaxDays != nil {
		now.MaxDays = *s.fixed.TokenMaxDays
	}
	if s.fixed.MCP != nil {
		now.MCP = *s.fixed.MCP
	}
	if s.fixed.TokenSignInDays != nil {
		now.SignInDays = *s.fixed.TokenSignInDays
	}
	return now, err
}

// ErrMCPOff is for a request to the MCP server while an administrator has not allowed it.
var ErrMCPOff = &server.APIError{Status: http.StatusForbidden, Code: "mcp_off", Message: "The MCP server is turned off. An administrator can allow it in the settings."}

// ForMCP returns the context for what a token does through the MCP server, or ErrMCPOff. If an administrator
// turns it off, whatever has this context ends, as if the token was revoked.
func (s *Service) ForMCP(ctx context.Context) (context.Context, error) {
	if s.fixed.MCP != nil {
		if !*s.fixed.MCP {
			return nil, ErrMCPOff
		}
		return server.ThroughMCP(ctx, true), nil
	}
	now, err := chosen(ctx, s.db)
	if err != nil {
		return nil, err
	}
	if !now.MCP {
		return nil, ErrMCPOff
	}
	return server.ThroughMCP(ctx, false), nil
}

// settingsBody also says what the administrator who asks needs for a service token.
type settingsBody struct {
	settings
	NeedsPassword bool `json:"needs_password"`
}

func (s *Service) describe(r *http.Request, now settings) (settingsBody, error) {
	password, err := s.passwordOf(r.Context(), s.db, server.CurrentUser(r.Context()).ID)
	return settingsBody{now, password != nil}, err
}

func (s *Service) getSettings(r *http.Request) (any, error) {
	now, err := s.current(r.Context(), s.db)
	if err != nil {
		return nil, err
	}
	return s.describe(r, now)
}

var errFixed = &server.APIError{Status: http.StatusConflict, Code: "set_by_environment",
	Message: "The environment variables of the server set this, so it cannot be changed here."}

// settingsInput has only what should change.
type settingsInput struct {
	Enabled *bool `json:"enabled"`
	MaxDays *int  `json:"max_days"`
	MCP     *bool `json:"mcp"`

	SignInDays *int `json:"sign_in_days"`

	ApplicationHosts *[]string `json:"application_hosts"`
}

func (in *settingsInput) validate(fixed config.API, canSignIn bool) error {
	if in.Enabled != nil && fixed.Tokens != nil || in.MaxDays != nil && fixed.TokenMaxDays != nil || in.MCP != nil && fixed.MCP != nil ||
		in.SignInDays != nil && fixed.TokenSignInDays != nil || in.ApplicationHosts != nil && fixed.ApplicationHosts != nil {
		return errFixed
	}
	if in.ApplicationHosts != nil {
		hosts, err := config.ApplicationHosts(*in.ApplicationHosts)
		if err != nil {
			reason := err.Error()
			return server.Invalid("invalid_application_hosts", strings.ToUpper(reason[:1])+reason[1:]+".")
		}
		if len(hosts) > 0 && !canSignIn {
			return server.Invalid("invalid_application_hosts", "This needs the public address of Plotgres. Set PLOTGRES_PUBLIC_URL of the server to it, with https://.")
		}
		in.ApplicationHosts = &hosts
	}
	if in.MaxDays != nil {
		if err := server.CheckNumber("max_days", *in.MaxDays, 1, config.MaxTokenDays); err != nil {
			return err
		}
	}
	if in.SignInDays != nil {
		return server.CheckNumber("sign_in_days", *in.SignInDays, 0, config.MaxTokenDays)
	}
	return nil
}

func (s *Service) putSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsInput
	if !server.ReadJSON(w, r, &in) {
		return
	}
	var now settings
	err := in.validate(s.fixed, config.CanSignInApplications(s.site.Origin))
	if err == nil {
		err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) (err error) {
			ctx, err := s.recheck(tx, r)
			if err != nil {
				return err
			}
			if err := save(ctx, tx, in); err != nil {
				return err
			}
			now, err = s.current(ctx, tx)
			return err
		})
	}
	if err != nil {
		server.WriteFailure(w, r, s.logger, fmt.Errorf("save the settings for the API: %w", err))
		return
	}
	s.info(r, "API configured", slog.Bool("enabled", now.Enabled), slog.Bool("mcp", now.MCP), slog.Int("max_days", now.MaxDays), slog.Int("sign_in_days", now.SignInDays), slog.Int("application_hosts", len(now.ApplicationHosts)))
	body, err := s.describe(r, now)
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, body)
}

func save(ctx context.Context, tx pgx.Tx, in settingsInput) error {
	// The lock keeps two administrators from recording the same change twice.
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.instance_settings FOR UPDATE"); err != nil {
		return err
	}
	before, err := chosen(ctx, tx)
	if err != nil {
		return err
	}
	event := audit.Event{Action: audit.APISettingsChanged, Actor: audit.CurrentUser(ctx)}
	next := before
	if in.Enabled != nil && *in.Enabled != before.Enabled {
		next.Enabled = *in.Enabled
		event.Changes = append(event.Changes, audit.Changed("api_tokens", strconv.FormatBool(before.Enabled), strconv.FormatBool(next.Enabled)))
	}
	if in.MaxDays != nil && *in.MaxDays != before.MaxDays {
		next.MaxDays = *in.MaxDays
		event.Changes = append(event.Changes, audit.Changed("token_max_days", strconv.Itoa(before.MaxDays), strconv.Itoa(next.MaxDays)))
	}
	if in.MCP != nil && *in.MCP != before.MCP {
		next.MCP = *in.MCP
		event.Changes = append(event.Changes, audit.Changed("mcp", strconv.FormatBool(before.MCP), strconv.FormatBool(next.MCP)))
	}
	if in.SignInDays != nil && *in.SignInDays != before.SignInDays {
		next.SignInDays = *in.SignInDays
		event.Changes = append(event.Changes, audit.Changed("token_sign_in_days", strconv.Itoa(before.SignInDays), strconv.Itoa(next.SignInDays)))
	}
	if in.ApplicationHosts != nil && !slices.Equal(*in.ApplicationHosts, before.ApplicationHosts) {
		if _, err := tx.Exec(ctx, "DELETE FROM plotgres.application_hosts"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO plotgres.application_hosts (host, position)
			SELECT host, position FROM unnest($1::text[]) WITH ORDINALITY AS h (host, position)`, *in.ApplicationHosts)
		if err != nil {
			return err
		}
		event.Changes = append(event.Changes, audit.Changed("application_hosts", strings.Join(before.ApplicationHosts, ", "), strings.Join(*in.ApplicationHosts, ", ")))
	}
	if len(event.Changes) == 0 {
		return nil
	}
	_, err = tx.Exec(ctx, "UPDATE plotgres.instance_settings SET api_tokens_enabled = $1, api_token_max_days = $2, mcp_enabled = $3, api_token_sign_in_days = $4",
		next.Enabled, next.MaxDays, next.MCP, next.SignInDays)
	if err != nil {
		return err
	}
	return audit.Record(ctx, tx, event)
}

// WarnIfUnwatched logs a warning if tokens go on for ever after somebody stopped signing in.
func (s *Service) WarnIfUnwatched(ctx context.Context) {
	now, err := s.current(ctx, s.db)
	if err == nil && now.Enabled && now.SignInDays == 0 {
		s.logger.LogAttrs(ctx, slog.LevelWarn, "access tokens of people without a password, or with access from groups, do not pause when they stop signing in, except when a time for groups is over: "+
			"deactivate everyone who leaves in Plotgres too, or set PLOTGRES_API_TOKEN_SIGN_IN_DAYS")
	}
}

func (s *Service) info(r *http.Request, event string, attrs ...slog.Attr) {
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, event, append(append(server.RequestAttrs(r.Context()),
		slog.String("actor_id", server.CurrentUser(r.Context()).ID)), attrs...)...)
}
