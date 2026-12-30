// Package app puts the server together: it connects the product areas with each other, and gives them the database, the
// settings and a way to be reached. What belongs to a program of its own, such as commands and signals, is in cmd/plotgres.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"sync/atomic"

	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/guard"
	"github.com/Sealos/plotgres/internal/openid"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// Surroundings are what the program has and this package does not. Some of it differs between an operating system and a Node
// process that has started the program.
type Surroundings struct {
	// WebApp is the built web app, or nil.
	WebApp fs.FS
	// Open opens the listener that the server answers on.
	Open func(ctx context.Context, address string) (net.Listener, error)
	// WhenAnswered gets a function that waits until nothing goes on any more that an answer has left behind.
	WhenAnswered func(wait func(context.Context))
}

// Serve runs the server until ctx ends, and writes its log to logs.
func Serve(ctx context.Context, cfg config.Config, logs io.Writer, around Surroundings) error {
	logger := slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: cfg.LogLevel}))
	i, err := assemble(ctx, cfg, logger, around.WebApp, nil)
	if err != nil {
		return err
	}
	defer i.metadata.Close()
	defer i.modules.close()
	around.WhenAnswered(i.modules.settle)
	listener, err := around.Open(ctx, cfg.ListenAddress)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	logger.Info("listening", "address", listener.Addr().String())
	return serveWhileStarting(ctx, i.server, listener, i.start, i.modules.background, i.modules.close)
}

// instance is the server with everything that it needs, but nothing that brings it requests.
type instance struct {
	logger   *slog.Logger
	metadata *store.Store
	modules  *modules
	server   *server.Server
	started  atomic.Bool
}

// assemble connects everything, and asks no database yet. Whoever calls it closes the modules, and then the metadata. ctx has
// to last as long as the instance.
func assemble(ctx context.Context, cfg config.Config, logger *slog.Logger, webApp fs.FS, g *guard.Guard) (*instance, error) {
	metadata, err := store.Open(ctx, string(cfg.DatabaseURL.Reveal()), cfg.DatabaseSchema, store.Options{
		Connections: int32(cfg.DatabaseConnections), CanBeSuspended: cfg.DueWork.Mode != config.DueInBackground, //nolint:gosec // It has a limit.
	})
	if err != nil {
		return nil, err
	}
	i := &instance{logger: logger, metadata: metadata}
	if i.modules, err = newModules(cfg, metadata, logger, g); err != nil {
		metadata.Close()
		return nil, err
	}
	i.server, err = server.New(server.Options{
		Logger:         logger,
		TrustedProxies: cfg.TrustedProxies,
		PublicAddress:  cfg.PublicAddress,
		Authenticate:   i.modules.authentication.Authenticate,
		EnterToken:     i.modules.tokens.Enter,
		Ready:          metadata.Ping,
		Started:        i.started.Load,
		Began:          i.modules.requests.Begin,
		WebApp:         webApp,
		EmbedOrigins:   i.modules.sharing.EmbedOrigins, SignedEmbedOrigins: i.modules.sharing.SignedEmbedOrigins,
		ImageOrigin: cfg.Maps.TilesOrigin,
		Routes:      i.modules.routes(),
	})
	if err != nil {
		i.modules.close()
		metadata.Close()
		return nil, err
	}
	return i, nil
}

// start prepares the database and whatever else the first request needs.
func (i *instance) start(ctx context.Context) error {
	if err := i.metadata.Migrate(ctx, i.logger); err != nil {
		return err
	}
	if err := i.modules.authentication.PrepareSetup(ctx); err != nil {
		return err
	}
	i.modules.samlProvider.Load(ctx)
	// It has to know what the providers are called.
	if err := i.modules.authentication.ApplyGroupSettings(ctx); err != nil {
		return err
	}
	i.modules.authentication.WarnIfLockedOut(ctx)
	i.modules.tokens.WarnIfUnwatched(ctx)
	i.started.Store(true)
	return nil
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
