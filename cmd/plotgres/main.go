// Command plotgres runs the Plotgres server.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"

	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/web"
)

const usage = `usage: plotgres [healthcheck]

Without arguments, runs the server. It is configured by environment variables.
  healthcheck  exits with 0 if the server on this machine is alive`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// After the first signal, a second one ends the process at once.
	context.AfterFunc(ctx, stop)

	if err := run(ctx, os.Args[1:], os.Getenv, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "plotgres:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, logs io.Writer) error {
	switch {
	case len(args) == 0:
		return serve(ctx, getenv, logs)
	case len(args) == 1 && args[0] == "healthcheck":
		return healthcheck(ctx, getenv)
	default:
		return errors.New(usage)
	}
}

func serve(ctx context.Context, getenv func(string) string, logs io.Writer) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	logger := slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: cfg.LogLevel}))

	metadata, err := store.Open(ctx, string(cfg.DatabaseURL.Reveal()))
	if err != nil {
		return err
	}
	defer metadata.Close()

	authentication := auth.New(metadata.Pool(), logger, cfg.PublicOrigin)
	var started atomic.Bool
	srv, err := server.New(server.Options{
		Logger:         logger,
		TrustedProxies: cfg.TrustedProxies,
		PublicOrigin:   cfg.PublicOrigin,
		Authenticate:   authentication.Authenticate,
		Ready:          metadata.Ping,
		Started:        started.Load,
		WebApp:         web.Files(),
		Routes:         authentication.Routes(),
	})
	if err != nil {
		return err
	}
	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", cfg.ListenAddress)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	logger.Info("listening", "address", listener.Addr().String())
	return serveWhileStarting(ctx, srv, listener, func(ctx context.Context) error {
		if err := metadata.Migrate(ctx, logger); err != nil {
			return err
		}
		if err := authentication.PrepareSetup(ctx); err != nil {
			return err
		}
		started.Store(true)
		return nil
	}, authentication.CleanUp)
}

// serveWhileStarting answers health checks during long migrations, so that an
// orchestrator does not kill the server halfway. A failed start ends it. After a
// successful one, background runs until the server stops.
func serveWhileStarting(ctx context.Context, srv *server.Server, listener net.Listener,
	start func(context.Context) error, background func(context.Context)) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()

	startup := make(chan error, 1)
	go func() {
		err := start(ctx)
		if ctx.Err() != nil {
			// The server is stopping anyway, which is not a failure of the start.
			err = nil
		}
		if err != nil {
			stop()
		}
		startup <- err
		background(ctx)
	}()

	served := srv.Serve(ctx, listener)
	stop()
	return errors.Join(<-startup, served)
}
