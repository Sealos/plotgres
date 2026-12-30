//go:build !js

package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/guard"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	// longestStart is how long requests wait for the start. It usually takes less than a second, and nobody should get an
	// error for that. If the tables are changed for longer, the server answers that it is starting.
	longestStart = 10 * time.Second
	// longestStop is how long Close takes at most. Requests have server.GracePeriod of it, and jobs are given back in the rest.
	longestStop = 20 * time.Second
)

// Errors of Ready and Close.
var (
	errClosed  = errors.New("Plotgres is closed")            //nolint:staticcheck // It is a name.
	errNotDone = errors.New("Plotgres did not stop in time") //nolint:staticcheck // It is a name.
)

// Host is what an application gives to Plotgres inside of it.
type Host struct {
	Logger *slog.Logger
	WebApp fs.FS
	// Failed is called once if Plotgres cannot start, or ends by itself. It can be nil.
	Failed func(error)
}

// Embedded is Plotgres inside another Go program: a handler, without a port, signals or anything else that belongs to the whole
// process. See docs/adr/0069-in-a-go-program.md.
type Embedded struct {
	*instance
	host    Host
	path    string
	handler http.Handler
	guard   *guard.Guard

	// opened is closed when requests do not have to wait for the start any more, settled when it is known how that went, and
	// ended when nothing goes on any more.
	opened, settled, ended chan struct{}
	open, settle           func()
	// life ends when Plotgres begins to stop, and requests when those that still run are cut off.
	life, requests       context.Context //nolint:containedctx // Both last longer than any call.
	endLife, cutRequests context.CancelFunc
	noAddress            sync.Once

	mu       sync.Mutex
	stopping bool
	reason   error // why it stopped, or nil if it was closed
	running  sync.WaitGroup
}

// Embed checks the settings and begins to start. The database is only asked after it has returned.
func Embed(cfg config.Config, host Host) (*Embedded, error) {
	e := &Embedded{host: host, path: cfg.PublicAddress.Path(), opened: make(chan struct{}), settled: make(chan struct{}), ended: make(chan struct{})}
	e.open = sync.OnceFunc(func() { close(e.opened) })
	e.settle = sync.OnceFunc(func() { close(e.settled) })
	e.guard = guard.New(func(reason any, stack []byte) {
		host.Logger.Error("panic", "reason", fmt.Sprint(reason), "stack", string(stack))
		e.fail(fmt.Errorf("a panic: %v", reason))
	})
	background := guard.With(context.Background(), e.guard)
	e.life, e.endLife = context.WithCancel(background)
	e.requests, e.cutRequests = context.WithCancel(background)
	var err error
	if e.instance, err = assemble(background, cfg, host.Logger, host.WebApp, e.guard); err != nil {
		e.endLife()
		e.cutRequests()
		return nil, err
	}
	e.handler = e.server.AsGuest()

	drained, finish := context.WithCancel(background)
	worked := make(chan struct{})
	go func() {
		defer close(worked)
		e.guard.Wrap(func() { e.work(drained) })()
	}()
	go func() {
		<-e.life.Done()
		e.guard.Wrap(func() { e.tearDown(finish, worked) })()
		close(e.ended)
	}()
	return e, nil
}

// work starts, and does the work in the background until the end.
func (e *Embedded) work(drained context.Context) {
	wait := time.AfterFunc(longestStart, e.open)
	defer wait.Stop()
	if err := e.start(e.life); err != nil {
		if e.life.Err() == nil {
			e.fail(err)
		}
		return
	}
	e.open()
	e.settle()
	e.modules.background(e.life, drained)
}

// tearDown is what serveWhileStarting does at its end, for requests that come from somebody else's server.
func (e *Embedded) tearDown(finish func(), worked <-chan struct{}) {
	cut := time.AfterFunc(server.GracePeriod, func() {
		e.logger.Warn("requests still running were cut off")
		e.cutRequests()
	})
	e.running.Wait()
	cut.Stop()
	e.cutRequests()
	finish()
	e.modules.close()
	<-worked
	e.metadata.Close()
}

// stop refuses new requests from now on. Only the first reason counts.
func (e *Embedded) stop(reason error) (first bool) {
	e.mu.Lock()
	first = !e.stopping
	if first {
		e.stopping, e.reason = true, reason
	}
	e.mu.Unlock()
	if first {
		e.settle()
		e.open()
		e.endLife()
	}
	return first
}

// fail is for the end that nobody asked for. Plotgres does not start again by itself: a wrong setting would do so for ever, and
// whoever runs the application has something that restarts it.
func (e *Embedded) fail(cause error) {
	err := fmt.Errorf("Plotgres stopped: %w", cause) //nolint:staticcheck // It is a name.
	if !e.stop(err) {
		return
	}
	e.cutRequests()
	e.host.Logger.Error(err.Error())
	if e.host.Failed != nil {
		go e.host.Failed(err)
	}
}

// Ready waits until Plotgres can do its work, and returns why it cannot.
func (e *Embedded) Ready(ctx context.Context) error {
	select {
	case <-e.settled:
	case <-ctx.Done():
		return ctx.Err()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.stopping && e.reason == nil {
		return errClosed
	}
	return e.reason
}

// Close ends Plotgres. Requests that run have some seconds to end, and new ones are refused.
func (e *Embedded) Close() error {
	e.stop(nil)
	select {
	case <-e.ended:
		return nil
	case <-time.After(longestStop):
		e.logger.Error(errNotDone.Error())
		return errNotDone
	}
}

// Path is where Plotgres is, without the slash at the end.
func (e *Embedded) Path() string { return e.path }

func (e *Embedded) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	controller := http.NewResponseController(w)
	// The limit of the application could be over before the start is, and HTTP/2 then ends the request. The server sets its own.
	_ = controller.SetWriteDeadline(time.Time{})
	// Health checks get their answer as soon as there is one.
	if !server.IsHealthCheck(e.path, r) {
		select {
		case <-e.opened:
		case <-r.Context().Done():
			return
		}
	}
	e.mu.Lock()
	if e.stopping {
		failed := e.reason != nil
		e.mu.Unlock()
		refuse(w, r, failed)
		return
	}
	e.running.Add(1)
	e.mu.Unlock()
	defer e.running.Done()
	if !server.HasClientAddress(r) {
		e.noAddress.Do(func() {
			e.logger.Warn("the address of the client is not known, so all clients together share the limits on wrong passwords. Set RemoteAddr of the request to it")
		})
	}

	ctx, cancel := context.WithCancel(guard.With(r.Context(), e.guard))
	defer cancel()
	// Whoever waits for a slow client or body does not look at the context.
	cut := make(chan struct{})
	isCut := context.AfterFunc(e.requests, func() {
		defer close(cut)
		cancel()
		_ = controller.SetReadDeadline(time.Now())
		_ = controller.SetWriteDeadline(time.Now())
	})
	defer func() {
		reason := recover()
		if !isCut() {
			<-cut // Nothing may use the writer once this returns.
		}
		if reason != nil {
			// The server aborts what was sent only in part. Some frameworks catch this panic, and would end the answer as if
			// it were whole. After this, they cannot.
			_ = controller.SetWriteDeadline(time.Unix(1, 0))
			panic(reason)
		}
	}()
	e.handler.ServeHTTP(w, r.WithContext(ctx))
}

func refuse(w http.ResponseWriter, r *http.Request, failed bool) {
	code, message := "stopping", "Plotgres is stopping. Try again in a moment."
	if failed {
		code, message = "stopped", "Plotgres stopped. The log of the application says why. It starts again with the application."
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("Sec-Fetch-Dest") == "document" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, message+"\n")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusServiceUnavailable)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": message}})
}
