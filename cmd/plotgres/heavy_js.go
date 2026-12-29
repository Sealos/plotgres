//go:build !nodehost

package main

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/connections"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
)

// samlProvider is none: the demo has no settings for one.
type samlProvider struct{}

func (*samlProvider) Check(context.Context) error { return nil }
func (*samlProvider) Load(context.Context)        {}
func (*samlProvider) Methods() []auth.Provider    { return nil }

func newSAMLProvider(config.Config, *slog.Logger, *pgxpool.Pool, *pgdial.Dialer) (*samlProvider, error) {
	return &samlProvider{}, nil
}

func samlFeature(*pgxpool.Pool, *auth.Service, *slog.Logger, *secret.Keyring, address.Public, *samlProvider) feature {
	return feature{}
}

// importRoutes are none: only administrators import from other products.
func importRoutes(*pgxpool.Pool, *slog.Logger, access.Recheck, *pgdial.Dialer, *connections.Service, *questions.Service, *dashboards.Service) []server.Route {
	return nil
}
