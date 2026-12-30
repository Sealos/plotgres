// Package server is the HTTP boundary: routing, access policies, middleware and
// the lifecycle of the listener.
package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"time"

	"github.com/Sealos/plotgres/internal/address"
)

const (
	headerTimeout = 10 * time.Second
	readTimeout   = 30 * time.Second
	writeTimeout  = 30 * time.Second
	idleTimeout   = 2 * time.Minute
	maxHeaderSize = 32 << 10
	// GracePeriod is how long requests can go on when the server stops. It is below the 10 seconds Docker waits before killing.
	GracePeriod = 8 * time.Second
)

// Options are what the server needs from the rest of the program.
type Options struct {
	Logger         *slog.Logger
	TrustedProxies []netip.Prefix
	// PublicAddress is where people open Plotgres. If it is not known, it is assumed to use HTTPS.
	PublicAddress address.Public
	// Authenticate identifies who sent a request, or returns ErrNotSignedIn. If
	// nil, nobody is ever signed in.
	Authenticate func(*http.Request) (User, error)
	// EnterToken finds the token of a request, and counts the request within its limits until
	// leave is called. It returns ErrNotSignedIn if there is none that works, or ErrTokenPaused. inspects is
	// Route.InspectsToken. If nil, there are no tokens.
	EnterToken func(w http.ResponseWriter, r *http.Request, inspects bool) (user User, leave func(), err error)
	// Ready reports whether the server can do useful work.
	Ready func(context.Context) error
	// Started reports whether the modules can be used. Until then their routes
	// answer 503. Nil means from the beginning.
	Started func() bool
	// WebApp is the built web app, or nil if the binary does not contain it.
	WebApp fs.FS
	// EmbedOrigins returns the sites that may show public links in a frame now, as
	// config.Origin writes them. Nil means none, ever.
	EmbedOrigins func(context.Context) []string
	// ImageOrigin is another origin from which pages may load images, as config.Origin writes it, or empty.
	ImageOrigin string
	// SignedEmbedOrigins returns the same for dashboards with signed tokens.
	SignedEmbedOrigins func(context.Context) []string
	// Began is called when a request arrives, and what it returns when its handler has ended, which can be after the client
	// has gone. Nil means that nobody has to know.
	Began func() (ended func())
	// Routes are the endpoints of the other modules.
	Routes []Route

	// publicBodyTime is the constant of this name if it is not set. Tests need a shorter one.
	publicBodyTime time.Duration
}

// Server serves the API and the web app.
type Server struct {
	http        *http.Server
	logger      *slog.Logger
	gracePeriod time.Duration
	connections int
	path        string
}

// New builds the server. It fails if any route is incomplete, in particular if
// it does not declare an access policy.
func New(options Options) (*Server, error) {
	return newServer(options, readTimeout, writeTimeout)
}

func newServer(options Options, readTimeout, writeTimeout time.Duration) (*Server, error) {
	options.publicBodyTime = min(publicBodyTime, readTimeout)
	handler, err := newHandler(options, writeTimeout)
	if err != nil {
		return nil, err
	}
	return &Server{
		logger:      options.Logger,
		gracePeriod: GracePeriod,
		connections: maxConnections,
		path:        options.PublicAddress.Path(),
		http: &http.Server{
			Handler:           handler,
			ReadHeaderTimeout: headerTimeout,
			// It covers receiving the request, not the response that follows.
			ReadTimeout: readTimeout,
			// WriteTimeout is left out because it would cut long streams. withLogging
			// installs a writer that limits each write instead.
			IdleTimeout:    idleTimeout,
			MaxHeaderBytes: maxHeaderSize,
			ConnState:      trackIdle,
			ErrorLog:       slog.NewLogLogger(options.Logger.Handler(), slog.LevelWarn),
		},
	}, nil
}

func newHandler(options Options, writeTimeout time.Duration) (http.Handler, error) {
	webApp, shared, err := newWebApp(options)
	if err != nil {
		return nil, err
	}
	unknown, err := unknownAPI(options.Routes)
	if err != nil {
		return nil, err
	}
	routes := slices.Concat(options.Routes, shared, []Route{
		{Method: http.MethodGet, Path: healthPath, Access: Public, WhileLooking: true, Handler: http.HandlerFunc(health)},
		{Method: http.MethodGet, Path: readyPath, Access: Public, WhileLooking: true, Handler: ready(options.Ready, options.Logger)},
	})
	mux, err := newMux(options, routes, []Route{
		// Without these, unknown API paths would get the web app.
		{Path: "/api", Access: Public, WhileLooking: true, Handler: unknown},
		{Path: "/api/", Access: Public, WhileLooking: true, Handler: unknown},
		{Path: "/", Access: Public, WhileLooking: true, Handler: webApp},
	})
	if err != nil {
		return nil, err
	}

	handler, err := withOriginCheck(options.PublicAddress, routes, mux)
	if err != nil {
		return nil, err
	}
	handler = withStartup(options.Started, handler)
	handler = withBodyLimits(routes, handler)
	// What every answer needs, also one to a request outside of the path of Plotgres.
	always := func(next http.Handler) http.Handler {
		next = withSecurityHeaders(options.PublicAddress, allowImages(contentSecurityPolicy, options.ImageOrigin), next)
		next = withRecovery(options.Logger, next)
		return withLogging(options.Logger, options.TrustedProxies, writeTimeout, next)
	}
	path := options.PublicAddress.Path()
	inside, outside := withErrorPages(routes, always(handler)), always(outsideOf(path))
	handler = withRequestID(belowPath(path, inside, outside))
	if options.Began == nil {
		return handler, nil
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer options.Began()()
		handler.ServeHTTP(w, r)
	}), nil
}

// Handler returns what the server does with a request, for tests.
func (s *Server) Handler() http.Handler { return s.http.Handler }

// Serve accepts connections until ctx ends, then lets requests in progress
// finish for a short time before cancelling their contexts.
func (s *Server) Serve(ctx context.Context, listener net.Listener) error {
	requests, cancelRequests := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelRequests()
	s.http.BaseContext = func(net.Listener) context.Context { return requests }

	failed := make(chan error, 1)
	go func() { failed <- s.http.Serve(limitConnections(listener, s.connections)) }()

	select {
	case err := <-failed:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	s.logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.gracePeriod)
	defer cancel()
	if err := s.http.Shutdown(shutdownCtx); err != nil {
		if !errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("shut down: %w", err)
		}
		s.logger.Warn("requests still running were cut off")
		// Closing the connection cancels a request only if its body was read.
		cancelRequests()
		_ = s.http.Close()
	}
	return nil
}
