// Package plotgres runs Plotgres, a tool for questions and dashboards on PostgreSQL, inside your application. It is an
// [http.Handler] with the complete server and web app:
//
//	p, err := plotgres.New(ctx)
//	if err != nil {
//		return err
//	}
//	defer p.Close()
//	mux.Handle("/analytics/", p)
//
// The settings come from the environment, and from the options. Three of them are required: the database where Plotgres keeps its
// data, a key for encryption, and the address where people open Plotgres, such as https://example.com/analytics. The path of
// that address has to be the one where the handler is.
//
// The guide is at https://plotgres.com/go/.
package plotgres

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	_ "time/tzdata" // Small images and Windows have no files with time zones. Those of the system count first.

	"github.com/Sealos/plotgres/internal/app"
)

// The commit of a release has the built web app here, see scripts/go-package.sh. All others have a page that says so.
//
//go:embed all:webapp
var webApp embed.FS

// Plotgres answers the requests for one installation. It can be used by many goroutines at the same time.
type Plotgres struct{ embedded *app.Embedded }

// New checks the settings and starts Plotgres. It returns an error if a setting is missing or wrong.
//
// It does not wait for the database. Requests that arrive in the meantime wait for up to 10 seconds, and [Plotgres.Ready] tells how
// the start went. If it fails, your application goes on, and requests to Plotgres get the status 503.
//
// ctx is only for the call itself. Use [Plotgres.Close] to stop Plotgres.
func New(ctx context.Context, options ...Option) (*Plotgres, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s := settings{given: map[string]string{}}
	for _, option := range options {
		option(&s)
	}
	cfg, err := s.load()
	if err != nil {
		return nil, fmt.Errorf("plotgres: invalid settings:\n%w", err)
	}
	logger := s.logger
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))
	}
	files, err := fs.Sub(webApp, "webapp")
	if err != nil {
		return nil, fmt.Errorf("plotgres: %w", err)
	}
	embedded, err := app.Embed(cfg, app.Host{Logger: logger, WebApp: files, Failed: s.onError})
	if err != nil {
		return nil, fmt.Errorf("plotgres: %w", err)
	}
	return &Plotgres{embedded}, nil
}

// ServeHTTP answers a request below the path of Plotgres. The request needs its whole path, but it does no harm if
// [http.StripPrefix] has taken off exactly the path of Plotgres.
func (p *Plotgres) ServeHTTP(w http.ResponseWriter, r *http.Request) { p.embedded.ServeHTTP(w, r) }

// Ready waits until Plotgres can answer requests. It returns the reason if Plotgres cannot start or has stopped, and the error of
// ctx if that ends first.
func (p *Plotgres) Ready(ctx context.Context) error { return p.embedded.Ready(ctx) }

// Close stops Plotgres. Requests that are running have 8 seconds to finish, then their queries are cancelled. New ones get the
// status 503. Close returns after 20 seconds in any case. By then, the connections to the database are closed. The error says that
// something had to be left behind, such as a request that still waits for its client. It can be called again.
//
// Call it after [http.Server.Shutdown], which waits for the requests of the whole application.
func (p *Plotgres) Close() error { return p.embedded.Close() }

// Path returns the path of the public URL without a slash at its end, such as /analytics, or an empty string.
func (p *Plotgres) Path() string { return p.embedded.Path() }
