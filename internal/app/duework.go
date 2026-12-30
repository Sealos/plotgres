package app

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Sealos/plotgres/internal/guard"
	"github.com/Sealos/plotgres/internal/jobs"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	dueWorkPath = "/api/due-work"
	// timeToEnd is the end of a call in which jobs are given back and messages recorded, see limits.stop in jobs.
	timeToEnd = 7 * time.Second
	// timeToRecord is for the end of the last message, which has half of it, and for counting what is left.
	timeToRecord = 3 * time.Second
	// timeToNote is for the time of the call, which somebody else can lock.
	timeToNote = time.Second
	// longestMessage is that of the background too, see sendTimeout in delivery.
	longestMessage = 45 * time.Second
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
	done, err := m.doDueWork(r.Context(), logger)
	if err != nil {
		server.WriteFailure(w, r, logger, err)
		return
	}
	logger.LogAttrs(r.Context(), slog.LevelInfo, "did what was due", append(server.RequestAttrs(r.Context()), slog.Int("succeeded", done.Succeeded),
		slog.Int("failed", done.Failed), slog.Int("interrupted", done.Interrupted), slog.Int("messages_sent", done.Messages), slog.Int("still_due", done.StillDue))...)
	server.WriteJSON(w, http.StatusOK, done)
}

// dueTimes shares out the time of a call. Its end has room for what began before.
type dueTimes struct {
	// beginJobs is until when jobs begin, and endJobs when those that still run are given back.
	beginJobs, endJobs time.Duration
	// beginMessages is until when messages begin, and message how long one can take. So none is cut off at the end of the
	// call, after which it could arrive twice.
	beginMessages, message time.Duration
}

func timesOf(limit time.Duration) dueTimes {
	message := min(limit/5, longestMessage)
	endJobs := limit - timeToEnd - message
	return dueTimes{beginJobs: endJobs * 3 / 4, endJobs: endJobs, beginMessages: limit - timeToRecord - message, message: message}
}

// doDueWork does what is due, until nothing is left or the time is over.
func (m *modules) doDueWork(ctx context.Context, logger *slog.Logger) (done dueWorkDone, err error) {
	times := timesOf(m.dueWork.Time)
	begin, cancelBegin := context.WithTimeout(ctx, times.beginJobs)
	defer cancelBegin()
	working, cancelWorking := context.WithTimeout(ctx, times.endJobs)
	defer cancelWorking()
	beginSending, cancelBeginSending := context.WithTimeout(ctx, times.beginMessages)
	defer cancelBeginSending()
	// Unlike a job, a message goes on if the caller hangs up.
	sending, cancelSending := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelSending()
	// When the server stops, what runs is given back, as in the background.
	defer context.AfterFunc(m.stopping, func() {
		cancelBegin()
		cancelWorking()
		cancelBeginSending()
		cancelSending()
	})()

	called, err := m.jobs.Now(begin) // Before anything else that can take time.
	if err != nil {
		return done, err
	}
	noting, cancelNoting := context.WithTimeout(begin, timeToNote)
	gap, err := m.jobs.NoteCall(noting)
	if err != nil {
		// Administrators then see an older time, which is no reason to do nothing.
		logger.LogAttrs(ctx, slog.LevelWarn, "a call for due work could not be recorded", slog.Any("error", err))
	}
	cancelNoting()

	var (
		wg       sync.WaitGroup
		ended    jobs.Ended
		jobsErr  error
		jobsDone = make(chan struct{})
	)
	wg.Go(guard.Of(ctx).Wrap(func() {
		defer close(jobsDone)
		ended, jobsErr = m.jobs.WorkDue(begin, working, jobs.Call{At: called, Gap: gap})
	}))
	// Jobs make messages, so this goes on until they are done.
	wg.Go(guard.Of(ctx).Wrap(func() {
		done.Messages = m.outbox.SendDue(beginSending, sending, jobsDone, times.message, timeToRecord/2)
	}))
	for _, f := range m.features {
		for _, work := range f.now {
			wg.Go(guard.Of(ctx).Wrap(func() { work(begin) }))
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

const (
	// timeToArrive is what a request that was given up needs at most to reach its handler, inside of one computer.
	timeToArrive = 50 * time.Millisecond
	// settlePatience is a little more than one message can take, with everything around it.
	settlePatience = 100 * time.Second
	// longestSettling is the longest time that hosts for functions usually allow.
	longestSettling = 5 * time.Minute
)

// settle returns when nothing goes on any more that the requests until now have caused: their handlers, which work for a
// moment after the client has gone, and messages about accounts. If there are many, it waits while they move forward.
func (m *modules) settle(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, longestSettling)
	defer cancel()
	select {
	case <-time.After(timeToArrive):
	case <-ctx.Done():
		return
	}
	m.requests.WaitForPresent(ctx)
	m.outbox.Afterwards.Wait(ctx, settlePatience)
}
