//go:build !js || nodehost

package main

import (
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/connections"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/importing"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/retention"
	"github.com/Sealos/plotgres/internal/saml"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
)

// This file has the areas that the demo in the browser is built without, because they are large and nobody can reach them
// there. heavy_js.go has the same names for it. See docs/adr/0015-demo.md.

type samlProvider = saml.Provider

func newSAMLProvider(cfg config.Config, logger *slog.Logger, db *pgxpool.Pool, dialer *pgdial.Dialer) (*samlProvider, error) {
	return saml.NewProvider(cfg.SignIn.SAML, logger, db, dialer, cfg.PublicAddress)
}

func samlFeature(db *pgxpool.Pool, a *auth.Service, logger *slog.Logger, keys *secret.Keyring, public address.Public, p *samlProvider) feature {
	return feature{routes: saml.New(db, a, logger, keys, public, p).Routes(), records: []retention.Rule{saml.Retention()}, background: works{p.Run}}
}

func importRoutes(db *pgxpool.Pool, logger *slog.Logger, recheck access.Recheck, dialer *pgdial.Dialer,
	c *connections.Service, q *questions.Service, d *dashboards.Service) []server.Route {
	return importing.New(db, logger, recheck, dialer.Dial, c, q, d).Routes()
}
