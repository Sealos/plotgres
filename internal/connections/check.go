package connections

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	testsPerWindow = 20
	testWindow     = time.Minute
)

// testLimiter bounds how fast one administrator can probe the network. Saving a
// connection counts too if it leads to a new place, because a query there is a test.
type testLimiter struct {
	mu     sync.Mutex
	now    func() time.Time
	recent map[string][]probe // by user
}

type probe struct {
	place string
	// at is when it counted, and used when the place was last tested or saved.
	at, used time.Time
}

// place is what a test can learn something about.
func (c settings) place() string {
	if c.SSHHost != "" {
		return net.JoinHostPort(strings.ToLower(c.SSHHost), strconv.Itoa(c.SSHPort)) + " " + net.JoinHostPort(strings.ToLower(c.Host), strconv.Itoa(c.Port))
	}
	return net.JoinHostPort(strings.ToLower(c.Host), strconv.Itoa(c.Port))
}

func newTestLimiter() *testLimiter {
	return &testLimiter{now: time.Now, recent: map[string][]probe{}}
}

// allowSaving is allow, but free for a place that the user tested or saved just now.
func (l *testLimiter) allowSaving(userID, place string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now, recent := l.now(), l.recent[userID]
	known := slices.IndexFunc(recent, func(p probe) bool { return p.place == place && now.Sub(p.used) < testWindow })
	if known < 0 {
		return l.count(userID, place)
	}
	recent[known].used = now
	return true
}

func (l *testLimiter) allow(userID, place string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.count(userID, place)
}

// count needs the lock.
func (l *testLimiter) count(userID, place string) bool {
	now := l.now()
	recent := slices.DeleteFunc(l.recent[userID], func(p probe) bool { return now.Sub(p.used) >= testWindow })
	counted := 0
	for _, p := range recent {
		if now.Sub(p.at) < testWindow {
			counted++
		}
	}
	allowed := counted < testsPerWindow
	if allowed {
		recent = append(recent, probe{place, now, now})
	}
	// There are few administrators, so the map stays small.
	l.recent[userID] = recent
	return allowed
}

func (s *Service) testUnsaved(w http.ResponseWriter, r *http.Request) {
	var in input
	if !server.ReadJSON(w, r, &in) {
		return
	}
	in.complete(settings{})
	s.test(w, r, record{}, &in)
}

// testSaved tests a saved connection with the changes in the request, if any.
func (s *Service) testSaved(w http.ResponseWriter, r *http.Request) {
	// The settings are loaded once the whole body is there. Otherwise a slow one would test
	// the connection as it was before someone changed it, with its old password.
	var changes json.RawMessage
	if !server.ReadJSON(w, r, &changes) {
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(changes))
	id, err := access.PathID(r, "id")
	var c record
	if err == nil {
		c, err = find(r.Context(), s.db, id, "")
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	in := input{Name: c.Name, settings: c.settings}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	in.complete(c.settings)
	s.test(w, r, c, &in)
}

type warningBody struct {
	Code query.WarningCode `json:"code"`
	Role string            `json:"role"`
}

// test tries the settings of a request. c is what is stored, or empty.
func (s *Service) test(w http.ResponseWriter, r *http.Request, c record, in *input) {
	ctx := r.Context()
	var found secrets
	err := in.normalize()
	if err == nil {
		err = in.reusable(c)
	}
	if err == nil {
		found, err = s.secretsFor(c, *in)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// The body can have arrived long after the session was checked.
	if err := s.asAdministrator(r, func(pgx.Tx) error { return nil }); err != nil {
		s.fail(w, r, err)
		return
	}
	if !s.tests.allow(server.CurrentUser(ctx).ID, in.place()) {
		s.fail(w, r, errTooManyTests)
		return
	}
	if err := s.validateSettings(ctx, in); err != nil {
		s.fail(w, r, err)
		return
	}
	connection := in.connection(c.ID, found)
	if connection.IdentityKey, err = s.identityKeyFor(c, in); err != nil {
		s.fail(w, r, err)
		return
	}
	report, err := s.queries.Check(ctx, connection)
	if err != nil {
		if dial := new(pgdial.Error); errors.As(err, &dial) {
			// Only the log says exactly what happened.
			s.info(r, "connection test failed", slog.String("connection_id", c.ID),
				slog.String("category", string(dial.Category)), slog.Any("error", dial.Unwrap()))
		}
		if known := FailureFor(server.CurrentUser(ctx), err); known != nil {
			if advice := connection.Target.Advice(err); advice != "" {
				known.Message += " " + advice // Only administrators test connections.
			}
			err = known
		}
		s.fail(w, r, err)
		return
	}
	warnings := make([]warningBody, len(report.Warnings))
	for i, warning := range report.Warnings {
		warnings[i] = warningBody(warning)
	}
	unused, err := s.unusedIdentityKeys(ctx, report.IdentityKeys, connection.IdentityKey.ID())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		ServerVersion string        `json:"server_version"`
		Warnings      []warningBody `json:"warnings"`
		// ChecksIdentity is whether the database checks who runs a query, and it works.
		ChecksIdentity bool `json:"checks_identity"`
		// UnusedIdentityKeys are in the database, but no connection here has them.
		UnusedIdentityKeys []string `json:"unused_identity_keys"`
	}{report.ServerVersion, warnings, report.ChecksIdentity, unused})
}
