// Package snippets has the parts of docs/go.md that are in no example. A test compares them.
package snippets

import (
	"context"
	"log/slog"
	"net/http"
)

import plotgres "github.com/Sealos/plotgres/go"

func first(ctx context.Context) error {
	analytics, err := plotgres.New(ctx)
	if err != nil {
		return err
	}
	defer analytics.Close()

	mux := http.NewServeMux()
	mux.Handle("/analytics/", analytics)
	return ready(ctx, analytics)
}

func ready(ctx context.Context, analytics *plotgres.Plotgres) error {
	if err := analytics.Ready(ctx); err != nil {
		return err
	}
	return nil
}

func addresses(mux *http.ServeMux, analytics *plotgres.Plotgres, requireEmployee func(http.Handler) http.Handler) {
	mux.Handle("/analytics/", requireEmployee(analytics))
	mux.Handle("/.well-known/oauth-protected-resource/analytics/", analytics)
	mux.Handle("/.well-known/oauth-authorization-server/analytics", analytics)
}

func options(ctx context.Context, databaseURL string, logger *slog.Logger) (*plotgres.Plotgres, error) {
	analytics, err := plotgres.New(ctx,
		plotgres.WithDatabaseURL(databaseURL),
		plotgres.WithPublicURL("https://example.com/analytics"),
		plotgres.WithLogger(logger),
		plotgres.WithSettings(map[string]string{"PLOTGRES_SMTP_HOST": "smtp.example.com"}),
	)
	return analytics, err
}

var _, _, _ = first, addresses, options
