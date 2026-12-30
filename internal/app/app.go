// Package app puts the server together: it connects the product areas with each other, and gives them the database, the
// settings and a way to be reached. What belongs to a program of its own, such as commands and signals, is in cmd/plotgres.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync/atomic"

	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/openid"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/web"
)

// Surroundings are what differs between an operating system and a Node process that has started the program.
type Surroundings struct {
	// Open opens the listener that the server answers on.
	Open func(ctx context.Context, address string) (net.Listener, error)
	// WhenAnswered gets a function that waits until nothing goes on any more that an answer has left behind.
	WhenAnswered func(wait func(context.Context))
}

// Serve runs the server until ctx ends, and writes its log to logs.
func Serve(ctx context.Context, cfg config.Config, logs io.Writer, around Surroundings) error {
	logger := slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: cfg.LogLevel}))

	metadata, err := store.Open(ctx, string(cfg.DatabaseURL.Reveal()), cfg.DatabaseSchema, store.Options{
		Connections: int32(cfg.DatabaseConnections), CanBeSuspended: cfg.DueWork.Mode != config.DueInBackground, //nolint:gosec // It has a limit.
	})
	if err != nil {
		return err
	}
	defer metadata.Close()

	app, err := newModules(cfg, metadata, logger)
	if err != nil {
		return err
	}
	defer app.close()
	around.WhenAnswered(app.settle)
	var started atomic.Bool
	srv, err := server.New(server.Options{
		Logger:         logger,
		TrustedProxies: cfg.TrustedProxies,
		PublicAddress:  cfg.PublicAddress,
		Authenticate:   app.authentication.Authenticate,
		EnterToken:     app.tokens.Enter,
		Ready:          metadata.Ping,
		Started:        started.Load,
		Began:          app.requests.Begin,
		WebApp:         web.Files(),
		EmbedOrigins:   app.sharing.EmbedOrigins, SignedEmbedOrigins: app.sharing.SignedEmbedOrigins,
		ImageOrigin: cfg.Maps.TilesOrigin,
		Routes:      app.routes(),
	})
	if err != nil {
		return err
	}
	listener, err := around.Open(ctx, cfg.ListenAddress)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	logger.Info("listening", "address", listener.Addr().String())
	return serveWhileStarting(ctx, srv, listener, func(ctx context.Context) error {
		if err := metadata.Migrate(ctx, logger); err != nil {
			return err
		}
		if err := app.authentication.PrepareSetup(ctx); err != nil {
			return err
		}
		app.samlProvider.Load(ctx)
		// It has to know what the providers are called.
		if err := app.authentication.ApplyGroupSettings(ctx); err != nil {
			return err
		}
		app.authentication.WarnIfLockedOut(ctx)
		app.tokens.WarnIfUnwatched(ctx)
		started.Store(true)
		return nil
	}, app.background, app.close)
}

// RecoverAdministrator makes a link for an administrator who cannot sign in, see auth.Service.RecoverAdministrator.
func RecoverAdministrator(ctx context.Context, cfg config.Config, email string) (auth.Recovery, error) {
	metadata, err := store.Open(ctx, string(cfg.DatabaseURL.Reveal()), cfg.DatabaseSchema)
	if err != nil {
		return auth.Recovery{}, err
	}
	defer metadata.Close()
	logger := slog.New(slog.DiscardHandler)
	// It has no channel, because this command sends nothing.
	provider, err := newSAMLProvider(cfg, logger, metadata.Pool(), pgdial.NewDialer(cfg.AllowedHosts, cfg.AllowedNetworks))
	if err != nil {
		return auth.Recovery{}, err
	}
	provider.Load(ctx) // Only for its name, so it does not matter if it fails.
	authentication := auth.New(metadata.Pool(), logger, cfg.PublicAddress, delivery.New(metadata.Pool(), logger), auth.Methods{
		PasswordsOff: cfg.SignIn.PasswordsOff, Providers: append(openid.Providers(cfg.SignIn.Providers).Methods(cfg.PublicAddress), provider.Methods()...),
	})
	return authentication.RecoverAdministrator(ctx, email)
}

// serveWhileStarting answers health checks during long migrations, so that an
// orchestrator does not kill the server halfway. A failed start ends it. After a
// successful one, background gets two contexts: the first ends when the server begins to
// stop, and the second when the last request has ended. close then ends the queries of
// people, before anything waits for the background.
func serveWhileStarting(ctx context.Context, srv *server.Server, listener net.Listener,
	start func(context.Context) error, background func(stopping, drained context.Context), close func()) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	drained, finish := context.WithCancel(context.WithoutCancel(ctx))
	defer finish()

	startup := make(chan error, 1)
	finished, done := context.WithCancel(context.Background())
	go func() {
		defer done()
		err := start(ctx)
		if err == nil {
			defer background(ctx, drained)
		}
		if ctx.Err() != nil {
			// The server is stopping anyway, which is not a failure of the start.
			err = nil
		}
		if err != nil {
			stop()
		}
		startup <- err
	}()

	served := srv.Serve(ctx, listener)
	stop()
	finish()
	close()
	<-finished.Done()
	return errors.Join(<-startup, served)
}
