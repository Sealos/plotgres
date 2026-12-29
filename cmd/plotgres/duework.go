package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Sealos/plotgres/internal/jobs"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	dueWorkPath = "/api/due-work"
	// timeToEnd is the end of a call in which jobs are given back and messages recorded, see limits.stop in jobs.
	timeToEnd = 7 * time.Second
)

// dueWorkRoutes are for installations where nothing runs by itself, because their host stops the server between requests.
// Something outside, such as cron, calls the route from time to time. It does the same as the background elsewhere, with
// the same code and the same locks, so it can also be called twice at once, or beside an installation with a background.
// See docs/adr/0065-due-work-by-a-route.md.
func (m *modules) dueWorkRoutes(logger *slog.Logger) []server.Route {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { m.serveDueWork(w, r, logger) })
	return []server.Route{
		// Vercel can only send GET. No page of another site can send the secret, so it may change something all the same.
		{Method: http.MethodGet, Path: dueWorkPath, Access: server.Secret, Handler: handler},
		{Method: http.MethodPost, Path: dueWorkPath, Access: server.Secret, Handler: handler},
	}
}

// dueWorkDone has nothing but numbers, because whoever reads the log of a cron job may not know more.
type dueWorkDone struct {
	// Succeeded, Failed and Interrupted are runs of schedules. Those that were interrupted because the time was over go on
	// with the next call.
	Succeeded   int `json:"succeeded"`
	Failed      int `json:"failed"`
	Interrupted int `json:"interrupted"`
	Messages    int `json:"messages_sent"`
	// StillDue is how many schedules and messages wait for the next call.
	StillDue int `json:"still_due"`
}

func (m *modules) serveDueWork(w http.ResponseWriter, r *http.Request, logger *slog.Logger) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		w.Header().Set("Allow", "GET, POST")
		server.WriteError(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "Send GET or POST.")
		return
	}
	scheme, given, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	// Both have the same length then, whatever was sent.
	sent, wanted := sha256.Sum256([]byte(given)), sha256.Sum256(m.dueWork.Secret.Reveal())
	if !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare(sent[:], wanted[:]) != 1 {
		m.authentication.WrongSecret(w, r)
		return
	}
	done, err := m.doDueWork(r.Context())
	if err != nil {
		server.WriteFailure(w, r, logger, err)
		return
	}
	logger.LogAttrs(r.Context(), slog.LevelInfo, "did what was due", append(server.RequestAttrs(r.Context()), slog.Int("succeeded", done.Succeeded),
		slog.Int("failed", done.Failed), slog.Int("interrupted", done.Interrupted), slog.Int("messages_sent", done.Messages), slog.Int("still_due", done.StillDue))...)
	server.WriteJSON(w, http.StatusOK, done)
}

// doDueWork does what is due, until nothing is left or the time is over. Nothing new begins in the last third.
func (m *modules) doDueWork(ctx context.Context) (done dueWorkDone, err error) {
	if err := m.jobs.NoteCall(ctx); err != nil {
		return done, err
	}
	limit := m.dueWork.Time
	begin, cancelBegin := context.WithTimeout(ctx, min(limit*2/3, limit-timeToEnd))
	defer cancelBegin()
	working, cancelWorking := context.WithTimeout(ctx, limit-timeToEnd)
	defer cancelWorking()
	// A message takes less time than a job, and one that a job made at its end should not wait for the next call.
	sending, cancelSending := context.WithTimeout(ctx, limit-timeToEnd-time.Second)
	defer cancelSending()
	// When the server stops, what runs is given back, as in the background.
	defer context.AfterFunc(m.stopping, func() {
		cancelBegin()
		cancelSending()
		cancelWorking()
	})()

	var (
		wg       sync.WaitGroup
		ended    jobs.Ended
		jobsErr  error
		jobsDone = make(chan struct{})
	)
	wg.Go(func() {
		defer close(jobsDone)
		ended, jobsErr = m.jobs.WorkDue(begin, working)
	})
	// Jobs make messages, so this goes on until they are done.
	wg.Go(func() { done.Messages = m.outbox.SendDue(sending, working, jobsDone) })
	for _, f := range m.features {
		for _, work := range f.now {
			wg.Go(func() { work(begin) })
		}
	}
	wg.Wait()
	if jobsErr != nil {
		return done, jobsErr
	}
	done.Succeeded, done.Failed, done.Interrupted = ended.Succeeded, ended.Failed, ended.Interrupted
	counting, cancelCounting := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancelCounting()
	schedules, err := m.jobs.CountDue(counting)
	if err != nil {
		return done, err
	}
	messages, err := m.outbox.CountDue(counting)
	done.StillDue = schedules + messages
	return done, err
}
