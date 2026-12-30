// Command plotgres runs the Plotgres server.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"

	"github.com/Sealos/plotgres/internal/app"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/filecommands"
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
		return serve(ctx, getenv, logs, app.Surroundings{WebApp: web.Files(), Open: listen, WhenAnswered: whenAnswered})
	case len(args) == 1 && args[0] == inNode:
		return serveInNode(ctx)
	case len(args) == 1 && args[0] == "version":
		_, err := fmt.Fprintln(output, version)
		return err
	case len(args) == 1 && args[0] == "healthcheck":
		return healthcheck(ctx, getenv)
	case len(args) == 2 && args[0] == "password-link":
		return printPasswordLink(ctx, args[1], getenv, output)
	case len(args) > 0 && args[0] == "export":
		return filecommands.Export(ctx, args[1:], getenv, output)
	case len(args) > 0 && args[0] == "apply":
		return filecommands.Apply(ctx, args[1:], getenv, os.Stdin, output)
	default:
		return errors.New(usage)
	}
}

// listen opens a port.
func listen(ctx context.Context, address string) (net.Listener, error) {
	return new(net.ListenConfig).Listen(ctx, "tcp", address)
}

func serve(ctx context.Context, getenv func(string) string, logs io.Writer, around app.Surroundings) error {
	cfg, err := configuration(getenv)
	if err != nil {
		return err
	}
	return app.Serve(ctx, cfg, logs, around)
}

func configuration(getenv func(string) string) (config.Config, error) {
	cfg, err := config.Load(getenv)
	if err != nil {
		return cfg, fmt.Errorf("invalid configuration:\n%w", err)
	}
	return cfg, nil
}

func printPasswordLink(ctx context.Context, email string, getenv func(string) string, output io.Writer) error {
	cfg, err := configuration(getenv)
	if err != nil {
		return err
	}
	recovery, err := app.RecoverAdministrator(ctx, cfg, email)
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
