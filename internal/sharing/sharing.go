// Package sharing shows dashboards to people without an account: the settings that allow it,
// the public links and the embeds, and what their visitors can ask for.
package sharing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/runs"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// Runner runs a card for a visitor. It is the Service of the package runs.
type Runner interface {
	RunForVisitor(w http.ResponseWriter, r *http.Request, visit runs.Visit)
	// ListForVisitor does the same for the values that a filter offers.
	ListForVisitor(w http.ResponseWriter, r *http.Request, visited runs.VisitedList)
}

// Service manages public links and answers their visitors.
type Service struct {
	db      *pgxpool.Pool
	logger  *slog.Logger
	recheck access.Recheck
	runner  Runner
	tables  questions.TableReader
	// fixed is what the environment decides.
	fixed  config.Sharing
	limits *limits
	embed  embedders
	keys   *secret.Keyring
	proof  access.Proof // for a new key
	used   usedKeys
}

// embedders are the sites that may show something in a frame, as they were a moment ago. Strangers can
// ask for the page as often as they want, and the database must not hear of each time.
type embedders struct {
	mu      sync.Mutex // held while the database is asked, so that only one request does
	until   time.Time
	origins []string
	// links and signed are whether there are public links, and embeds.
	links, signed bool
}

const (
	embedTime    = time.Second
	embedTimeout = 5 * time.Second
)

// forget is for after a change.
func (e *embedders) forget() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.until = time.Time{}
}

// New returns a Service.
func New(db *pgxpool.Pool, logger *slog.Logger, recheck access.Recheck, runner Runner, tables questions.TableReader, keys *secret.Keyring, proof access.Proof, fixed config.Sharing) *Service {
	return &Service{db: db, logger: logger, recheck: recheck, runner: runner, tables: tables, keys: keys, proof: proof, fixed: fixed, limits: newLimits()}
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/sharing", Access: server.Administrator, Handler: http.HandlerFunc(s.getSettings)},
		{Method: http.MethodPut, Path: "/api/sharing", Access: server.Administrator, Handler: http.HandlerFunc(s.putSettings)},
		{Method: http.MethodGet, Path: "/api/share-links", Access: server.Administrator, Handler: http.HandlerFunc(s.listAll)},
		{Method: http.MethodDelete, Path: "/api/share-links/{id}", Access: server.SignedIn, Handler: http.HandlerFunc(s.revoke)},
		{Method: http.MethodGet, Path: "/api/dashboards/{id}/share-links", Access: server.Editor, Handler: http.HandlerFunc(s.listOfDashboard)},
		{Method: http.MethodPost, Path: "/api/dashboards/{id}/share-links", Access: server.Editor, Handler: http.HandlerFunc(s.create)},
		{Method: http.MethodGet, Path: "/api/share-links/{id}/tables", Access: server.Editor, Handler: http.HandlerFunc(s.tablesOfLink)},
		{Method: http.MethodGet, Path: "/api/dashboards/{id}/public-tables", Access: server.Editor, Handler: http.HandlerFunc(s.tablesOfDashboard)},
		{Method: http.MethodGet, Path: "/api/connections/{id}/public-tables", Access: server.Editor, Handler: http.HandlerFunc(s.tablesOfConnection)},

		{Method: http.MethodGet, Path: "/api/public/dashboard", Access: server.PublicLink, Handler: s.forVisitor(s.show)},
		{Method: http.MethodPost, Path: "/api/public/cards/{key}/run", Access: server.PublicLink, OnlyReads: true, Handler: s.forVisitor(s.run)},
		{Method: http.MethodPost, Path: "/api/public/filters/{name}/choices", Access: server.PublicLink, OnlyReads: true, Handler: s.forVisitor(s.list)},

		{Method: http.MethodGet, Path: "/api/embedding", Access: server.Administrator, Handler: http.HandlerFunc(s.getEmbedding)},
		{Method: http.MethodPut, Path: "/api/embedding", Access: server.Administrator, Handler: http.HandlerFunc(s.putEmbedding)},
		{Method: http.MethodPost, Path: "/api/embedding/keys", Access: server.Administrator, Handler: http.HandlerFunc(s.createKey)},
		{Method: http.MethodDelete, Path: "/api/embedding/keys/{id}", Access: server.Administrator, Handler: http.HandlerFunc(s.deleteKey)},
		{Method: http.MethodGet, Path: "/api/dashboards/{id}/embed", Access: server.Editor, Handler: http.HandlerFunc(s.getEmbed)},
		{Method: http.MethodPut, Path: "/api/dashboards/{id}/embed", Access: server.Editor, Handler: http.HandlerFunc(s.putEmbed)},
		{Method: http.MethodDelete, Path: "/api/dashboards/{id}/embed", Access: server.Editor, Handler: http.HandlerFunc(s.deleteEmbed)},

		{Method: http.MethodGet, Path: "/api/embed/dashboard", Access: server.PublicLink, Handler: s.forEmbedded(s.show)},
		{Method: http.MethodPost, Path: "/api/embed/cards/{key}/run", Access: server.PublicLink, OnlyReads: true, Handler: s.forEmbedded(s.run)},
		{Method: http.MethodPost, Path: "/api/embed/filters/{name}/choices", Access: server.PublicLink, OnlyReads: true, Handler: s.forEmbedded(s.list)},
	}
}

func (s *Service) fail(w http.ResponseWriter, r *http.Request, err error) {
	server.WriteFailure(w, r, s.logger, err)
}

// source says who decided a setting.
type source string

const (
	fromEnvironment source = "environment"
	fromApp         source = "app"
)

func sourceOf(fixed bool) source {
	if fixed {
		return fromEnvironment
	}
	return fromApp
}

// settings are whether there are public links, and which sites may show them in a frame.
type settings struct {
	Enabled            bool     `json:"enabled"`
	EnabledSource      source   `json:"enabled_source"`
	EmbedOrigins       []string `json:"embed_origins"`
	EmbedOriginsSource source   `json:"embed_origins_source"`
}

// chosen returns what an administrator entered in Plotgres, whatever the environment says.
func chosen(ctx context.Context, db access.DB) (enabled bool, origins []string, err error) {
	rows, _ := db.Query(ctx, `
		SELECT public_links_enabled, ARRAY(SELECT origin FROM plotgres.embed_origins ORDER BY position)
		FROM plotgres.instance_settings`)
	_, err = pgx.ForEachRow(rows, []any{&enabled, &origins}, func() error { return nil })
	if err != nil {
		return false, nil, fmt.Errorf("find the settings for public links: %w", err)
	}
	return enabled, origins, nil
}

// current returns the settings that count.
func (s *Service) current(ctx context.Context, db access.DB) (settings, error) {
	now := settings{EnabledSource: sourceOf(s.fixed.PublicLinks != nil), EmbedOriginsSource: sourceOf(s.fixed.EmbedOrigins != nil)}
	var err error
	if now.Enabled, now.EmbedOrigins, err = chosen(ctx, db); err != nil {
		return now, err
	}
	if s.fixed.PublicLinks != nil {
		now.Enabled = *s.fixed.PublicLinks
	}
	if s.fixed.EmbedOrigins != nil {
		now.EmbedOrigins = s.fixed.EmbedOrigins
	}
	return now, nil
}

// EmbedOrigins returns the sites that may show public links in a frame now. There are none
// while there are no public links, or if that cannot be known.
func (s *Service) EmbedOrigins(ctx context.Context) []string {
	if s.isForbidden() {
		return nil
	}
	if origins, links, _ := s.embedders(ctx); links {
		return origins
	}
	return nil
}

// SignedEmbedOrigins returns the same for embeds.
func (s *Service) SignedEmbedOrigins(ctx context.Context) []string {
	if isFixed(s.fixed.SignedEmbedding, false) {
		return nil
	}
	if origins, _, signed := s.embedders(ctx); signed {
		return origins
	}
	return nil
}

func (s *Service) embedders(ctx context.Context) (origins []string, links, signed bool) {
	s.embed.mu.Lock()
	defer s.embed.mu.Unlock()
	if time.Now().Before(s.embed.until) {
		return s.embed.origins, s.embed.links, s.embed.signed
	}
	// The answer is for others too, so it does not matter whether this client leaves.
	ctx, cancel := context.WithTimeout(store.ForVisitor(context.WithoutCancel(ctx)), embedTimeout)
	defer cancel()
	now, err := s.current(ctx, s.db)
	if err == nil {
		signed, err = s.embeddingOn(ctx, s.db)
	}
	if err != nil {
		s.logger.LogAttrs(ctx, slog.LevelError, "no site can show dashboards", append(server.RequestAttrs(ctx), slog.Any("error", err))...)
	}
	s.embed.origins, s.embed.links, s.embed.signed = nil, false, false
	if err == nil {
		s.embed.origins, s.embed.links, s.embed.signed = now.EmbedOrigins, now.Enabled, signed
	}
	s.embed.until = time.Now().Add(embedTime)
	return s.embed.origins, s.embed.links, s.embed.signed
}

// isForbidden reports whether the environment turns public links off.
func (s *Service) isForbidden() bool { return isFixed(s.fixed.PublicLinks, false) }

// isFixed reports whether the environment decided something, and like this.
func isFixed(choice *bool, value bool) bool { return choice != nil && *choice == value }

// alwaysOn reports whether the environment turns them on.
func (s *Service) alwaysOn() bool { return isFixed(s.fixed.PublicLinks, true) }

func (s *Service) getSettings(w http.ResponseWriter, r *http.Request) {
	now, err := s.current(r.Context(), s.db)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, now)
}

var errFixed = &server.APIError{Status: http.StatusConflict, Code: "set_by_environment",
	Message: "The environment variables of the server set this, so it cannot be changed here."}

// settingsInput has only what should change.
type settingsInput struct {
	Enabled      *bool     `json:"enabled"`
	EmbedOrigins *[]string `json:"embed_origins"`
}

func (in *settingsInput) validate(fixed config.Sharing) error {
	if in.Enabled != nil && fixed.PublicLinks != nil || in.EmbedOrigins != nil && fixed.EmbedOrigins != nil {
		return errFixed
	}
	if in.EmbedOrigins == nil {
		return nil
	}
	origins := []string{}
	for _, value := range *in.EmbedOrigins {
		origin, err := config.Origin(value)
		if err != nil {
			reason := err.Error()
			return server.Invalid("invalid_embed_origins", strings.ToUpper(reason[:1])+reason[1:]+".")
		}
		if !slices.Contains(origins, origin) {
			origins = append(origins, origin)
		}
	}
	if len(origins) > config.MaxEmbedOrigins {
		return server.Invalid("invalid_embed_origins", fmt.Sprintf("There can be at most %d sites.", config.MaxEmbedOrigins))
	}
	in.EmbedOrigins = &origins
	return nil
}

func (s *Service) putSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsInput
	if !server.ReadJSON(w, r, &in) {
		return
	}
	var now settings
	err := in.validate(s.fixed)
	if err == nil {
		err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) (err error) {
			ctx, err := s.recheck(tx, r)
			if err != nil {
				return err
			}
			if err := s.save(ctx, tx, in); err != nil {
				return err
			}
			now, err = s.current(ctx, tx)
			return err
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("save the settings for public links: %w", err))
		return
	}
	s.embed.forget()
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, "public links configured", append(server.RequestAttrs(r.Context()),
		slog.String("actor_id", server.CurrentUser(r.Context()).ID), slog.Bool("enabled", now.Enabled), slog.Int("sites", len(now.EmbedOrigins)))...)
	server.WriteJSON(w, http.StatusOK, now)
}

func (s *Service) save(ctx context.Context, tx pgx.Tx, in settingsInput) error {
	// The lock keeps two administrators from mixing their lists.
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.instance_settings FOR UPDATE"); err != nil {
		return err
	}
	enabled, origins, err := chosen(ctx, tx)
	if err != nil {
		return err
	}
	event := audit.Event{Action: audit.PublicLinksChanged, Actor: audit.CurrentUser(ctx)}
	if in.Enabled != nil && *in.Enabled != enabled {
		if _, err := tx.Exec(ctx, "UPDATE plotgres.instance_settings SET public_links_enabled = $1", *in.Enabled); err != nil {
			return err
		}
		event.Changes = append(event.Changes, audit.Changed("public_links", strconv.FormatBool(enabled), strconv.FormatBool(*in.Enabled)))
	}
	if in.EmbedOrigins != nil && !slices.Equal(*in.EmbedOrigins, origins) {
		if _, err := tx.Exec(ctx, "DELETE FROM plotgres.embed_origins"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO plotgres.embed_origins (origin, position)
			SELECT origin, position FROM unnest($1::text[]) WITH ORDINALITY AS o (origin, position)`, *in.EmbedOrigins)
		if err != nil {
			return err
		}
		event.Changes = append(event.Changes, audit.Changed("embed_origins", strings.Join(origins, ", "), strings.Join(*in.EmbedOrigins, ", ")))
	}
	if len(event.Changes) == 0 {
		return nil
	}
	return audit.Record(ctx, tx, event)
}

// isNoRows is for statements that find or delete at most one row.
func isNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }
