//go:build !js

package main

import (
	"context"
	"errors"
	"net"
	"os"
	"os/signal"
	"syscall"
	_ "time/tzdata" // Windows has no files with time zones, and small images have none either. Those of the system count first.

	"github.com/Sealos/plotgres/internal/app"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/nodepipe"
	"github.com/Sealos/plotgres/web"
)

// inNode is the command with which the npm packages start this program. It is not in the usage, because it is of no use to
// anyone else: it needs a Node process at the other end of its input and output.
const inNode = "in-node"

func serveInNode(ctx context.Context) error {
	// Someone typed it, or nothing is there.
	if about, err := os.Stdin.Stat(); err != nil || about.Mode()&os.ModeCharDevice != 0 {
		return errors.New(usage)
	}
	// A terminal and some supervisors send signals to every process of an application. The application decides what they
	// mean, and says so through the pipe. signal.Ignore would not do on Windows, where Go then ends the program.
	signal.Notify(make(chan os.Signal, 1), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGPIPE)
	output := os.Stdout
	os.Stdout = os.Stderr // Anything else there would damage the answers.

	host, err := nodepipe.Connect(os.Stdin, output)
	if err != nil {
		return err
	}
	err = serve(host.Listen(context.WithoutCancel(ctx)), config.Getenv, os.Stderr, app.Surroundings{
		WebApp:       web.Files(),
		Open:         func(context.Context, string) (net.Listener, error) { return host.Listener(), nil },
		WhenAnswered: host.WhenAnswered,
	})
	if err == nil { // Otherwise the end of this program is the answer to every request.
		host.Finish()
	}
	return err
}
