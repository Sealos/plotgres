package reports

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/email"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// maxPreviews is how many an instance makes at the same time, because each can have a few
// megabytes in memory. Others wait.
const maxPreviews = 4

var errOneAtATime = &server.APIError{Status: http.StatusTooManyRequests, Code: "too_many_previews", Message: "Another preview of yours is not ready yet. Wait for it, and try again."}

// previewBody is what a recipient would get.
type previewBody struct {
	Title string `json:"title"`
	// HTML and Text are the two forms of an email.
	HTML  string     `json:"html"`
	Text  string     `json:"text"`
	Files []fileBody `json:"files"`
	// Omitted has the reasons for the owner.
	Omitted []omissionBody `json:"omitted"`
}

type fileBody struct {
	Name  string `json:"name"`
	Bytes int    `json:"bytes"`
}

// preview runs the cards as the user, and answers with the email that recipients would get.
func (s *Service) preview(w http.ResponseWriter, r *http.Request) {
	s.trial(w, r, false, func(_ context.Context, m delivery.Message, omissions []omission) (any, error) {
		b := previewBody{Title: m.Title, HTML: email.HTML(m), Text: email.Text(m), Files: []fileBody{}, Omitted: []omissionBody{}}
		for _, f := range m.Files {
			b.Files = append(b.Files, fileBody{f.Name, len(f.Content)})
		}
		for _, o := range omissions {
			b.Omitted = append(b.Omitted, omissionBody{&o.title, o.detail})
		}
		return b, nil
	})
}

// test sends the same email to the person who asks, and to nobody else.
func (s *Service) test(w http.ResponseWriter, r *http.Request) {
	s.trial(w, r, true, func(ctx context.Context, m delivery.Message, _ []omission) (any, error) {
		to := delivery.Destination{Channel: delivery.Email, Recipient: server.CurrentUser(ctx).Email}
		m.Title = "Test: " + m.Title
		err := s.outbox.SendNow(ctx, to, m)
		if failure := new(delivery.Error); errors.As(err, &failure) {
			s.logger.LogAttrs(ctx, slog.LevelWarn, "test of a report not sent", append(server.RequestAttrs(ctx), slog.Any("error", err))...)
			// Only administrators may know what the mail server said.
			return nil, server.Invalid("email_failed", "The mail server did not take the message. The server log has the details.")
		}
		return nil, err
	})
}

// trial makes the message of a report that need not be saved, for the person who asks. sends is
// whether it leaves Plotgres.
func (s *Service) trial(w http.ResponseWriter, r *http.Request, sends bool,
	use func(ctx context.Context, m delivery.Message, omissions []omission) (any, error)) {
	var in input
	if !server.ReadJSON(w, r, &in) {
		return
	}
	answer, err := func() (any, error) {
		id, err := access.PathID(r, "id")
		if err != nil {
			return nil, err
		}
		if sends && !s.outbox.Has(delivery.Email) {
			return nil, email.ErrNotConfigured
		}
		leave, err := s.enter(r)
		if err != nil {
			return nil, err
		}
		defer leave()
		what := content{dashboardID: id, files: in.IncludeFiles, timeZone: in.Schedule.TimeZone}
		err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) error {
			dashboard, err := dashboards.Show(r.Context(), tx, server.CurrentUser(r.Context()), id)
			if err != nil {
				return err // Before the rest, so that nobody learns anything about a hidden one.
			}
			if err := in.validateName(); err != nil {
				return err
			}
			what.values, err = valuesOf(r.Context(), tx, dashboard, &in)
			return err
		})
		if err != nil {
			return nil, err
		}
		found, err := s.collect(r, false, what, previewTime)
		if err != nil {
			return nil, asRequested(err)
		}
		// The queries can have taken long, so whoever lost the access to any of it gets nothing.
		var ctx context.Context
		err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) (err error) {
			if ctx, err = s.recheck(tx, r); err != nil {
				return err
			}
			levels, err := access.All(ctx, tx, server.CurrentUser(ctx))
			if err != nil {
				return err
			}
			for _, connectionID := range found.connections {
				if connectionID != "" && !levels.Of(connectionID).Allows(access.View) {
					return access.ErrForbidden
				}
			}
			if !sends {
				return nil
			}
			return audit.Record(ctx, tx, audit.Event{Action: audit.ReportTested, Actor: audit.CurrentUser(ctx), Target: audit.Dashboard(id, found.parts[0].Head.Dashboard)})
		})
		if err != nil {
			return nil, err
		}
		return use(ctx, s.message(in.Name, server.CurrentUser(ctx).Name, found.parts), found.omissions)
	}()
	switch {
	case err != nil:
		server.WriteFailure(w, r, s.logger, err)
	case answer == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		server.WriteJSON(w, http.StatusOK, answer)
	}
}

// enter waits for a place. One person has at most one, so that nobody takes those of everybody.
func (s *Service) enter(r *http.Request) (leave func(), err error) {
	id := server.CurrentUser(r.Context()).ID
	if !s.ask(id) {
		return nil, errOneAtATime
	}
	select {
	case s.places <- struct{}{}:
		return func() { <-s.places; s.answered(id) }, nil
	case <-r.Context().Done():
		s.answered(id)
		return nil, r.Context().Err()
	}
}

func (s *Service) ask(userID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.waiting[userID] {
		return false
	}
	s.waiting[userID] = true
	return true
}

func (s *Service) answered(userID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.waiting, userID)
}
