package connections

import (
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	testsPerWindow = 20
	testWindow     = time.Minute
)

// testLimiter bounds how fast one administrator can probe the network.
type testLimiter struct {
	mu     sync.Mutex
	now    func() time.Time
	recent map[string][]time.Time // by user, oldest first
}

func newTestLimiter() *testLimiter {
	return &testLimiter{now: time.Now, recent: map[string][]time.Time{}}
}

func (l *testLimiter) allow(userID string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	recent := l.recent[userID]
	for len(recent) > 0 && now.Sub(recent[0]) >= testWindow {
		recent = recent[1:]
	}
	allowed := len(recent) < testsPerWindow
	if allowed {
		recent = append(recent, now)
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
	password := ""
	if in.Password != nil {
		password = *in.Password
	}
	s.test(w, r, "", &in, config.NewSecret([]byte(password)))
}

// testSaved tests a saved connection with the changes in the request, if any.
func (s *Service) testSaved(w http.ResponseWriter, r *http.Request) {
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
	var password config.Secret
	if in.Password != nil {
		password = config.NewSecret([]byte(*in.Password))
	} else if err = checkBinding(c, in.settings); err == nil {
		password, err = s.decrypt(c)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.test(w, r, id, &in, password)
}

type warningBody struct {
	Code query.WarningCode `json:"code"`
	Role string            `json:"role"`
}

func (s *Service) test(w http.ResponseWriter, r *http.Request, id string, in *input, password config.Secret) {
	ctx := r.Context()
	if !s.tests.allow(server.CurrentUser(ctx).ID) {
		s.fail(w, r, errTooManyTests)
		return
	}
	if err := s.validateSettings(ctx, in); err != nil {
		s.fail(w, r, err)
		return
	}
	report, err := s.queries.Check(ctx, in.connection(id, password))
	if err != nil {
		if dial := new(pgdial.Error); errors.As(err, &dial) {
			// Only the log says exactly what happened.
			s.info(r, "connection test failed", slog.String("connection_id", id),
				slog.String("category", string(dial.Category)), slog.Any("error", dial.Unwrap()))
		}
		if known := FailureFor(server.CurrentUser(ctx), err); known != nil {
			err = known
		}
		s.fail(w, r, err)
		return
	}
	warnings := make([]warningBody, len(report.Warnings))
	for i, warning := range report.Warnings {
		warnings[i] = warningBody(warning)
	}
	server.WriteJSON(w, http.StatusOK, struct {
		ServerVersion string        `json:"server_version"`
		Warnings      []warningBody `json:"warnings"`
	}{report.ServerVersion, warnings})
}
