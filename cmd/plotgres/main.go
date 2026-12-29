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
	"strings"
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

// version is set when a release is built, see Dockerfile.
var version = "development"

const usage = `usage: plotgres [version | healthcheck | password-link EMAIL | export DIRECTORY | apply DIRECTORY]

Without arguments, runs the server. It is configured by environment variables.
  version        prints the version of this program
  healthcheck    exits with 0 if the server on this machine is alive
  password-link  prints a link with which an administrator who cannot sign in
                 chooses a new password. The old one stops working, and
                 their sign-in providers are disconnected
  export, apply  keep questions, dashboards and settings in files. They work from any
                 computer. Run plotgres export or plotgres apply alone to read more`

func main() {
	ctx, stop := untilStopped(context.Background())
	// After the first signal, a second one ends the process at once.
	context.AfterFunc(ctx, stop)

	if err := run(ctx, os.Args[1:], config.Getenv, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "plotgres:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, output, logs io.Writer) error {
	switch {
	case len(args) == 0:
		return serve(ctx, getenv, logs, surroundings{listen, whenAnswered})
	case len(args) == 1 && args[0] == inNode:
		return serveInNode(ctx)
	case len(args) == 1 && args[0] == "version":
		_, err := fmt.Fprintln(output, version)
		return err
	case len(args) == 1 && args[0] == "healthcheck":
		return healthcheck(ctx, getenv)
	case len(args) == 2 && args[0] == "password-link":
		return printPasswordLink(ctx, args[1], getenv, output)
	case isFileCommand(args) && args[0] == "export":
		return exportFiles(ctx, args[1:], getenv, output)
	case isFileCommand(args):
		return applyFiles(ctx, args[1:], getenv, os.Stdin, output)
	default:
		return errors.New(usage)
	}
}

// surroundings are what differs between an operating system and a Node process that has started this program.
type surroundings struct {
	open func(ctx context.Context, address string) (net.Listener, error)
	// whenAnswered gets a function that waits until nothing goes on any more that an answer has left behind.
	whenAnswered func(wait func(context.Context))
}

// listen opens a port.
func listen(ctx context.Context, address string) (net.Listener, error) {
	return new(net.ListenConfig).Listen(ctx, "tcp", address)
}

func serve(ctx context.Context, getenv func(string) string, logs io.Writer, around surroundings) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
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
	around.whenAnswered(app.settle)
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
	listener, err := around.open(ctx, cfg.ListenAddress)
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

func printPasswordLink(ctx context.Context, email string, getenv func(string) string, output io.Writer) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	metadata, err := store.Open(ctx, string(cfg.DatabaseURL.Reveal()), cfg.DatabaseSchema)
	if err != nil {
		return err
	}
	defer metadata.Close()
	logger := slog.New(slog.DiscardHandler)
	// It has no channel, because this command sends nothing.
	provider, err := newSAMLProvider(cfg, logger, metadata.Pool(), pgdial.NewDialer(cfg.AllowedHosts, cfg.AllowedNetworks))
	if err != nil {
		return err
	}
	provider.Load(ctx) // Only for its name, so it does not matter if it fails.
	authentication := auth.New(metadata.Pool(), logger, cfg.PublicAddress, delivery.New(metadata.Pool(), logger), auth.Methods{
		PasswordsOff: cfg.SignIn.PasswordsOff, Providers: append(openid.Providers(cfg.SignIn.Providers).Methods(cfg.PublicAddress), provider.Methods()...),
	})
	recovery, err := authentication.RecoverAdministrator(ctx, email)
	if err != nil {
		return err
	}
	if !cfg.PublicAddress.IsKnown() {
		_, err = fmt.Fprintln(output, "Add this to the address where you open Plotgres:")
	}
	if err == nil {
		_, err = fmt.Fprintf(output, "%s\nIt works once, until %s.\n", cfg.PublicAddress.To(recovery.Path), recovery.ExpiresAt.UTC().Format("2006-01-02 15:04 UTC"))
	}
	if err == nil && len(recovery.Disconnected) > 0 {
		_, err = fmt.Fprintf(output, "Disconnected from the account: %s. Connect them again after signing in.\n", strings.Join(recovery.Disconnected, ", "))
	}
	if err == nil && recovery.SecondFactor {
		_, err = fmt.Fprintln(output, "Removed the second factor of the account. Set it up again after signing in.")
	}
	return err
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
