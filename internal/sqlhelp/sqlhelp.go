// Package sqlhelp lets a language model help people who write SQL. The operator chooses the model, or an administrator does
// it in the app, who also decides for each connection whether its schema may be sent.
//
// Three things must stay true. Only what compose writes leaves the server, which has no field for data. An answer is text
// that a person reads: nothing here runs it. And without a model and a connection that allows it, nothing is sent at all.
package sqlhelp

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/catalog"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/outbound"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// signOfLife is how often somebody who waits hears that it goes on, so that no proxy takes the connection for dead.
const signOfLife = 10 * time.Second

// testTime is less than a proxy usually waits, because the test has no sign of life.
const testTime = 50 * time.Second

var (
	errOff         = &server.APIError{Status: http.StatusConflict, Code: "sql_help_off", Message: "Help with SQL is not set up."}
	errNotAllowed  = &server.APIError{Status: http.StatusConflict, Code: "sql_help_not_allowed", Message: "The schema of this connection may not be sent. An administrator can allow it in the settings of the connection."}
	errSetByServer = &server.APIError{Status: http.StatusConflict, Code: "sql_help_set_by_server", Message: "The environment variables of the server set up the help with SQL, so it cannot be changed here."}
	errReceiver    = &server.APIError{Status: http.StatusConflict, Code: "receiver_changed", Message: "It would go to another model than the page says. Look at what is sent, and to whom, and send it again."}
	errTooManyTest = &server.APIError{Status: http.StatusTooManyRequests, Code: "too_many_tests", Message: "Too many tests. Wait a minute and try again."}
	errKeyRequired = server.Invalid("key_required", "Enter the key again.")
	errUnreadable  = failed("The key for the model was encrypted with another key. An administrator has to enter it again in the settings.")
)

// Service answers people, and shows, changes and tests the settings.
type Service struct {
	db      *pgxpool.Pool
	logger  *slog.Logger
	recheck access.Recheck
	keys    *secret.Keyring
	dialer  *pgdial.Dialer
	catalog *catalog.Service
	// fixed is the model of the environment. nil means that the app decides.
	fixed  *config.SQLHelp
	limits config.SQLHelpLimits
	// keptDays is how long requests are counted, see Retention.
	keptDays int
	// network replaces dialer in tests.
	network *outbound.Network
	tests   delivery.TestLimit
}

// New returns a Service. fixed is nil if the environment does not set a model.
func New(db *pgxpool.Pool, logger *slog.Logger, recheck access.Recheck, keys *secret.Keyring, dialer *pgdial.Dialer, schemas *catalog.Service, fixed *config.SQLHelp, limits config.SQLHelpLimits, keptDays int) *Service {
	return &Service{db: db, logger: logger, recheck: recheck, keys: keys, dialer: dialer, catalog: schemas, fixed: fixed, limits: limits, keptDays: keptDays}
}

// UseNetwork replaces the way to the model, for tests.
func (s *Service) UseNetwork(network outbound.Network) { s.network = &network }

// networkFor applies the policy for addresses. The host of the environment counts as listed, and can do without TLS. One
// that an administrator entered has to follow the policy.
func (s *Service) networkFor(address *url.URL) outbound.Network {
	switch {
	case s.network != nil:
		return *s.network
	case s.fixed != nil:
		return outbound.Network{Dial: s.dialer.Allowing(address.Hostname()).Dial, Plain: true}
	}
	return outbound.Network{Dial: s.dialer.Dial}
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/sql-help", Access: server.Administrator, Handler: http.HandlerFunc(s.get)},
		{Method: http.MethodPut, Path: "/api/sql-help", Access: server.Administrator, Handler: http.HandlerFunc(s.put)},
		{Method: http.MethodDelete, Path: "/api/sql-help", Access: server.Administrator, Handler: http.HandlerFunc(s.disconnect)},
		{Method: http.MethodPost, Path: "/api/sql-help/test", Access: server.Administrator, Handler: http.HandlerFunc(s.test)},
		{Method: http.MethodPost, Path: "/api/connections/{id}/sql-help", Access: server.Editor, Handler: http.HandlerFunc(s.help)},
		{Method: http.MethodPost, Path: "/api/connections/{id}/sql-help/preview", Access: server.Editor, Handler: http.HandlerFunc(s.preview)},
	}
}

// change runs a change of the settings, unless the server sets them or the user is no administrator any more.
func (s *Service) change(r *http.Request, f func(ctx context.Context, tx pgx.Tx) error) error {
	if s.fixed != nil {
		return errSetByServer
	}
	return store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx, err := s.recheck(tx, r)
		if err != nil {
			return err
		}
		if err := access.RequireAdministrator(ctx, tx, server.CurrentUser(ctx)); err != nil {
			return err
		}
		return f(ctx, tx)
	})
}

// sending is what goes to a model, and to which. A preview is the same, so that people read exactly what is sent.
type sending struct {
	Receiver receiver `json:"receiver"`
	prompt
	selection
	to    config.SQLHelp
	names disguise
}

// prepare reads the schema as the role of the connection sees it, which is all that somebody with the access SQL sees too.
func (s *Service) prepare(r *http.Request, connectionID string, in input) (sending, error) {
	// Before the database is asked for anything.
	if err := isAllowed(r.Context(), s.db, connectionID, ""); err != nil {
		return sending{}, err
	}
	if on, err := s.IsOn(r.Context()); err != nil {
		return sending{}, err
	} else if !on {
		return sending{}, errOff
	}
	schema, err := s.catalog.Load(r, connectionID)
	if err != nil {
		return sending{}, err
	}
	var out sending
	out.names = hideLists(&in, schema)
	if out.prompt, out.selection, err = compose(in, schema.ForEveryone(), s.limits.Bytes); err != nil {
		return sending{}, err
	}
	// Loading can take long, so this is as late as it can be.
	if out.to, err = s.withKey(r.Context()); err != nil {
		return sending{}, err
	}
	out.Receiver = receiverOf(out.to)
	return out, nil
}

// asked reads a request and runs answer for a person who may write SQL on the connection. If they lose that, the context of
// the request that answer gets is cancelled.
func (s *Service) asked(w http.ResponseWriter, r *http.Request, answer func(w *lines, r *http.Request, connectionID string, in input) error) {
	var in input
	if !server.ReadJSON(w, r, &in) {
		return
	}
	out := &lines{ResponseWriter: w}
	id, err := access.PathID(r, "id")
	if err == nil {
		err = s.recheck.Read(r, s.db, access.Need{ConnectionID: id, Level: access.SQL}, func(r *http.Request, _ access.Level) error {
			if err := in.check(s.limits.Bytes); err != nil {
				return err
			}
			return answer(out, r, id, in)
		})
	}
	switch {
	case err == nil:
	case out.begun: // It has a status of 200 already.
		s.logFailure(r, err)
		out.fail(r, err)
	default:
		server.WriteFailure(w, r, s.logger, err)
	}
}

func (s *Service) preview(w http.ResponseWriter, r *http.Request) {
	s.asked(w, r, func(w *lines, r *http.Request, id string, in input) error {
		out, err := s.prepare(r, id, in)
		if err == nil {
			server.WriteJSON(w, http.StatusOK, out)
		}
		return err
	})
}

// help answers with lines of JSON: some that say that it goes on, and a last one with the proposal or an error.
func (s *Service) help(w http.ResponseWriter, r *http.Request) {
	s.asked(w, r, func(w *lines, r *http.Request, id string, in input) error {
		if in.Kind == describe && in.Question == "" {
			return server.Invalid("invalid_question", "Describe what you want first.")
		}
		out, err := s.prepare(r, id, in)
		if err != nil {
			return err
		}
		if in.Receiver == nil || *in.Receiver != out.Receiver {
			return errReceiver
		}
		use, err := s.count(r.Context(), id, server.CurrentUser(r.Context()).ID, in.Kind, len(out.Message))
		if err != nil {
			return err
		}
		return s.stream(w, r, use, in.Kind, in.SQL, out)
	})
}

type line struct {
	State  string    `json:"state,omitempty"`
	Answer *proposal `json:"answer,omitempty"`
	// Sent is what the model got.
	Sent  *sending   `json:"sent,omitempty"`
	Error *lineError `json:"error,omitempty"`
}

// lineError is what the body of a refused request has.
type lineError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
}

// lines writes the answer. Nothing was sent to the client yet while it is not begun.
type lines struct {
	http.ResponseWriter
	begun bool
}

func (w *lines) write(l line) {
	if !w.begun {
		w.begun = true
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Accel-Buffering", "no")
	}
	_ = json.NewEncoder(w).Encode(l) // An error means that the client is gone, which also ends the context.
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *lines) fail(r *http.Request, err error) {
	known := &server.APIError{Code: "internal_error", Message: "Something went wrong. The server log has the details."}
	_ = errors.As(err, &known)
	w.write(line{Error: &lineError{known.Code, known.Message, server.RequestID(r.Context())}})
}

func (s *Service) stream(w *lines, r *http.Request, use string, k kind, sql string, out sending) error {
	type outcome struct {
		reply reply
		err   error
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	done := make(chan outcome, 1)
	go func() {
		answer, err := s.ask(ctx, out.to, out.prompt, s.limits.Time)
		done <- outcome{answer, err}
	}()
	w.write(line{State: "waiting"})
	ticker := time.NewTicker(signOfLife)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			w.write(line{State: "waiting"})
			continue
		case o := <-done:
			// The model counted it, also if nobody reads the answer any more.
			if err := s.complete(context.WithoutCancel(r.Context()), use, o.reply); err != nil {
				s.logFailure(r, err)
			}
			if o.err != nil {
				return o.err
			}
			answer := out.names.reveal(read(k, o.reply.text, sql))
			w.write(line{Answer: &answer, Sent: &out})
			return nil
		}
	}
}

func (s *Service) logFailure(r *http.Request, err error) {
	if !errors.Is(err, context.Canceled) {
		s.logger.LogAttrs(r.Context(), slog.LevelWarn, "no help with SQL", append(server.RequestAttrs(r.Context()), slog.Any("error", err))...)
	}
}

func (s *Service) logEvent(r *http.Request, event string) {
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, event, append(server.RequestAttrs(r.Context()), slog.String("actor_id", server.CurrentUser(r.Context()).ID))...)
}

// test asks the model for one word, and sends nothing of any connection.
func (s *Service) test(w http.ResponseWriter, r *http.Request) {
	var in struct{}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	// The body can have arrived long after the session was checked.
	now, err := s.recheck.Again(r, s.db)
	var to config.SQLHelp
	if err == nil {
		to, err = s.withKey(now.Context())
	}
	if err == nil && !s.tests.Allow() {
		err = errTooManyTest
	}
	if err == nil {
		_, err = s.ask(now.Context(), to, prompt{"You are being tested.", "Answer with the word ready."}, min(s.limits.Time, testTime))
	}
	if err != nil {
		if errors.As(err, new(*server.APIError)) {
			s.logFailure(r, err)
		}
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	s.logEvent(r, "test of the help with SQL answered")
	w.WriteHeader(http.StatusNoContent)
}
