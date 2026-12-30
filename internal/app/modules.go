package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/afterwards"
	"github.com/Sealos/plotgres/internal/alerts"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/browse"
	"github.com/Sealos/plotgres/internal/calendar"
	"github.com/Sealos/plotgres/internal/catalog"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/connections"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/email"
	"github.com/Sealos/plotgres/internal/events"
	"github.com/Sealos/plotgres/internal/files"
	"github.com/Sealos/plotgres/internal/foreign"
	"github.com/Sealos/plotgres/internal/groups"
	"github.com/Sealos/plotgres/internal/guard"
	"github.com/Sealos/plotgres/internal/jobs"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/lists"
	"github.com/Sealos/plotgres/internal/mcp"
	"github.com/Sealos/plotgres/internal/oauth"
	"github.com/Sealos/plotgres/internal/openid"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/publicapi"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/reports"
	"github.com/Sealos/plotgres/internal/results"
	"github.com/Sealos/plotgres/internal/retention"
	"github.com/Sealos/plotgres/internal/runs"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/sharing"
	"github.com/Sealos/plotgres/internal/slack"
	"github.com/Sealos/plotgres/internal/sqlhelp"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/themes"
	"github.com/Sealos/plotgres/internal/tokens"
	"github.com/Sealos/plotgres/internal/versions"
	"github.com/Sealos/plotgres/internal/webhooks"
)

const bytesPerMegabyte = 1_000_000

// feature has the routes, the job, the work in the background and the rules for old records of a product area. newModules
// registers them where it makes the area, and nothing else lists them.
type feature struct {
	routes []server.Route
	// records says how long its old records are kept.
	records []retention.Rule
	// job is what it does on schedules, or nil.
	job jobs.Kind
	// background is its regular work until the server begins to stop. now does all of the same once, and is called where
	// nothing runs by itself, see dueWork. Schedules and messages have a way of their own there.
	background, now works
	// own is what this instance does for itself, wherever it runs: until the server begins to stop, and untilDrained until
	// the last request has ended.
	own, untilDrained works
}

// works are functions that work until their context ends.
type works []func(context.Context)

// modules are the product areas, connected to each other. Those that something else asks for have a name.
type modules struct {
	features       []feature
	authentication *auth.Service
	samlProvider   *samlProvider
	connections    *connections.Service
	lists          *lists.Service
	runs           *runs.Service
	retention      *retention.Job
	calendars      *calendar.Source
	slack          *slack.Service
	webhooks       *webhooks.Service
	outbox         *delivery.Outbox
	jobs           *jobs.Service
	sharing        *sharing.Service
	tokens         *tokens.Service
	sqlHelp        *sqlhelp.Service
	dueWork        config.DueWork
	// requests counts those whose handler works, also after the client has gone. See settle.
	requests afterwards.Work
	// stopping ends when the server begins to stop, and stop ends it.
	stopping context.Context //nolint:containedctx // The requests that need it have another one.
	stop     context.CancelFunc
}

func (m *modules) add(f feature) { m.features = append(m.features, f) }

// kept is told when a question, a dashboard or a connection changes. It has the stored results, and passes
// on what concerns the alerts and reports too.
type kept struct {
	*results.Service
	versions versions.Keeper
}

func (k kept) QuestionDeleted(ctx context.Context, tx pgx.Tx, questionID string) error {
	return errors.Join(k.Service.QuestionDeleted(ctx, tx, questionID), alerts.QuestionDeleted(ctx, tx, questionID))
}

func (k kept) QuestionArchived(ctx context.Context, tx pgx.Tx, questionID string) error {
	return errors.Join(k.Service.QuestionArchived(ctx, tx, questionID), alerts.QuestionArchived(ctx, tx, questionID))
}

func (k kept) QuestionRestored(ctx context.Context, tx pgx.Tx, questionID string) error {
	return errors.Join(k.Service.QuestionRestored(ctx, tx, questionID), alerts.QuestionRestored(ctx, tx, questionID))
}

func (kept) DashboardArchived(ctx context.Context, tx pgx.Tx, dashboardID string) error {
	return reports.DashboardArchived(ctx, tx, dashboardID)
}

func (kept) DashboardRestored(ctx context.Context, tx pgx.Tx, dashboardID string) error {
	return reports.DashboardRestored(ctx, tx, dashboardID)
}

func (kept) DashboardDeleted(ctx context.Context, tx pgx.Tx, dashboardID string) error {
	return reports.DashboardDeleted(ctx, tx, dashboardID)
}

func (k kept) DashboardChanging(ctx context.Context, tx pgx.Tx, dashboardID string) error {
	return dashboards.KeepVersion(ctx, tx, k.versions, dashboardID)
}

func (kept) CopyQuestion(ctx context.Context, tx pgx.Tx, questionID, ownerID string) (string, error) {
	return questions.Copy(ctx, tx, questionID, ownerID)
}

func (k kept) QuestionChanged(ctx context.Context, tx pgx.Tx, questionID string) error {
	return errors.Join(k.Service.QuestionChanged(ctx, tx, questionID), alerts.QuestionChanged(ctx, tx, questionID))
}

func (kept) WatchQuestion(ctx context.Context, tx pgx.Tx, user server.User, questionID string) (versions.Watch, error) {
	return dashboards.WatchQuestion(ctx, tx, user, questionID)
}

func (k kept) ConnectionChanged(ctx context.Context, tx pgx.Tx, connectionID string) error {
	return errors.Join(k.Service.ConnectionChanged(ctx, tx, connectionID), alerts.ConnectionChanged(ctx, tx, connectionID), reports.ConnectionChanged(ctx, tx, connectionID))
}

// eventRows runs a question whose rows are events, as somebody who looks at a chart.
func eventRows(s *runs.Service) func(*http.Request, string, int) (events.Rows, error) {
	return func(r *http.Request, questionID string, most int) (events.Rows, error) {
		// A name is cut later, so this only keeps the memory small.
		c, err := s.Collect(r, runs.Ask{QuestionID: questionID}, runs.CollectLimits{Rows: most, Bytes: bytesPerMegabyte, Value: 4000})
		if failed := new(runs.CollectError); errors.As(err, &failed) {
			return events.Rows{}, &server.APIError{Status: http.StatusUnprocessableEntity, Code: failed.Code, Message: failed.Message}
		}
		if err != nil {
			return events.Rows{}, err
		}
		return events.Rows{Names: c.Names, Types: c.Types, Values: c.Rows, More: c.CutRows}, nil
	}
}

// newModules makes the areas. What they do outside of a request has g, which can be nil.
func newModules(cfg config.Config, metadata *store.Store, logger *slog.Logger, g *guard.Guard) (*modules, error) {
	keys, err := secret.NewKeyring(cfg.EncryptionKey, cfg.PreviousEncryptionKeys...)
	if err != nil {
		return nil, err
	}
	dialer := pgdial.NewDialer(cfg.AllowedHosts, cfg.AllowedNetworks)
	dialer.UseGuard(g)
	at := metadata.Pool().Config().ConnConfig
	place := query.Metadata{Host: at.Host, Port: strconv.Itoa(int(at.Port)), Database: at.Database, Schema: cfg.DatabaseSchema}
	var idle time.Duration // The default.
	if cfg.DueWork.Mode == config.DueByRoute || cfg.DueWork.Mode == config.DueNever {
		// A host that stops the program between requests does so in several places at once, and each has connections. Those
		// that were idle for longer may be gone without a word.
		idle = 10 * time.Second
	}
	queries, err := query.NewManager(query.Options{
		IdleTimeout:    idle,
		Dialer:         dialer,
		MetadataSystem: metadata.SystemIdentifier,
		Metadata:       place,
		Guard:          g,
	})
	if err != nil {
		return nil, err
	}
	db := metadata.Pool()
	providers := openid.Providers(cfg.SignIn.Providers)
	provider, err := newSAMLProvider(cfg, logger, db, dialer)
	if err != nil {
		queries.Close()
		return nil, err
	}
	if err := provider.Check(context.Background()); err != nil {
		queries.Close()
		return nil, fmt.Errorf("invalid configuration:\n%w", err)
	}
	m := &modules{samlProvider: provider, calendars: &calendar.Source{}}
	m.slack = slack.New(db, logger, keys, cfg.PublicAddress, cfg.Slack)
	m.webhooks = webhooks.New(db, logger, keys, cfg.PublicAddress, dialer, cfg.TeamsWebhooks, cfg.Webhooks)
	channels := append([]delivery.Channel{m.slack}, m.webhooks.Channels()...)
	var sender *email.Sender
	if cfg.SMTP != nil {
		sender = email.NewSender(*cfg.SMTP, cfg.PublicAddress)
		channels = append(channels, sender)
	}
	m.outbox = delivery.New(db, logger, channels...)
	m.add(feature{routes: m.outbox.Routes(), records: []retention.Rule{delivery.Retention()}, background: works{m.outbox.Run}})
	if cfg.DueWork.Mode == config.DueByRoute || cfg.DueWork.Mode == config.DueNever {
		m.add(feature{own: works{m.outbox.RunForPeople}})
	}

	m.authentication = auth.New(db, logger, cfg.PublicAddress, m.outbox, auth.Methods{
		Keys: keys, RequireSecondFactor: cfg.SignIn.RequireSecondFactor,
		DueWork: cfg.DueWork.Mode, PasswordsOff: cfg.SignIn.PasswordsOff, Providers: append(providers.Methods(cfg.PublicAddress), provider.Methods()...),
	})
	recheck, checkSession := m.authentication.Recheck, m.authentication.CheckOwnSession
	m.add(feature{routes: m.authentication.Routes(), background: works{m.authentication.CleanUp, m.authentication.WatchLooks},
		now:          works{m.authentication.CleanUpNow, m.authentication.EndLooks},
		untilDrained: works{m.authentication.SendResetLinks}})
	m.add(feature{routes: openid.New(m.authentication, logger, keys, dialer, cfg.PublicAddress, providers).Routes()})
	m.add(samlFeature(db, m.authentication, logger, keys, cfg.PublicAddress, provider))
	m.add(feature{routes: groups.New(db, logger, checkSession).Routes()})
	m.add(feature{routes: themes.New(db, logger, checkSession).Routes()})

	m.slack.UseRecheck(recheck)
	m.webhooks.UseRecheck(recheck)
	m.add(feature{routes: m.slack.Routes()})
	m.add(feature{routes: m.webhooks.Routes()})
	m.add(feature{routes: email.New(db, sender, cfg.PublicAddress, logger, recheck).Routes()})
	m.add(feature{routes: audit.New(db, logger).Routes(), records: audit.Retention(cfg.AuditDays)})

	stored := results.New(db, logger, recheck, keys, results.Limits{
		Bytes: int64(cfg.ResultMegabytes) * bytesPerMegabyte, TotalBytes: int64(cfg.ResultTotalMegabytes) * bytesPerMegabyte,
		Schedules: cfg.SchedulesPerUser,
	}, m.calendars)
	keeper := versions.Keeper{Most: cfg.VersionCount}
	content := kept{stored, keeper}
	connected := connections.New(db, logger, keys, queries, checkSession, content)
	m.connections = connected
	m.add(feature{routes: connected.Routes(), background: works{connected.WatchRights}, now: works{connected.CheckRights}})
	boards := dashboards.New(db, logger, recheck, keeper)
	m.add(feature{routes: boards.Routes(), records: versions.Retention(cfg.VersionDays)}) // Of questions too.
	folders := library.New(db, logger, recheck, func(kind string) access.Level { return questions.Kind(kind).Editing() }, content)
	m.add(feature{routes: folders.Routes()})
	m.add(feature{routes: browse.New(db, logger, folders).Routes()})
	schemas := catalog.New(db, logger, connected, queries, recheck)
	m.add(feature{routes: schemas.Routes()})
	m.add(feature{routes: foreign.New(db, logger, connected, queries, schemas, recheck, place).Routes()})
	pasted := lists.NewStore(db, keys)
	asked := questions.New(db, logger, recheck, schemas, pasted, content, m.calendars, keeper)
	m.add(feature{routes: asked.Routes()})
	m.lists = lists.New(logger, recheck, pasted, asked)
	m.add(feature{routes: m.lists.Routes(), background: works{m.lists.Renew}, now: works{m.lists.Renew}})

	m.runs = runs.New(db, logger, connected, queries, recheck, asked.Compiler(), m.calendars, stored, schemas, runs.ExportLimits{
		Rows: int64(cfg.ExportRows), Bytes: int64(cfg.ExportMegabytes) * bytesPerMegabyte,
	}, cfg.HistoryRows)
	m.add(feature{routes: m.runs.Routes(), records: runs.Retention(cfg.HistoryDays, cfg.HistoryRows), untilDrained: works{m.runs.Watch}})
	m.add(feature{routes: stored.Routes(), records: results.Retention(cfg.ResultDays), job: stored.Job(m.runs)})
	m.add(feature{routes: events.New(db, logger, recheck, eventRows(m.runs)).Routes()})
	alerting := alerts.New(db, logger, recheck, keys, m.outbox, m.runs, cfg.PublicAddress, cfg.AlertsPerUser)
	m.add(feature{routes: alerting.Routes(), records: []retention.Rule{alerts.Retention(cfg.HistoryDays, cfg.HistoryRows)}, job: alerting})
	reporting := reports.New(db, logger, recheck, keys, m.outbox, m.runs, m.calendars, cfg.PublicAddress, cfg.ReportsPerUser)
	m.add(feature{routes: reporting.Routes(), records: reports.Retention(cfg.HistoryDays, cfg.HistoryRows), job: reporting})

	proof := access.NewProof(m.authentication.ConfirmPassword, !cfg.SignIn.PasswordsOff)
	m.sharing = sharing.New(db, logger, recheck, m.runs, schemas, keys, proof, cfg.Sharing)
	m.add(feature{routes: m.sharing.Routes(), records: []retention.Rule{sharing.Retention()}})
	m.add(feature{routes: server.MapRoutes(cfg.Maps.TilesURL, cfg.Maps.Attribution, m.sharing.ForVisitors, m.sharing.ForEmbedded)})
	m.tokens = tokens.New(db, logger, recheck, proof, !cfg.SignIn.PasswordsOff, cfg.API,
		oauth.Site{Public: cfg.PublicAddress, MCPPath: mcp.Path}, m.authentication.ReadPublicForm)
	m.add(feature{routes: m.tokens.Routes(), records: []retention.Rule{tokens.Retention()}})
	public := publicapi.New(logger, cfg.PublicAddress, connected, asked, boards, folders, schemas, m.runs, stored, alerting)
	m.add(feature{routes: public.Routes()})
	m.add(feature{routes: mcp.New(logger, m.tokens.ForMCP, m.tokens.ResourceMetadata, public, connected, asked, boards, folders, schemas, m.runs).Routes()})
	m.add(feature{routes: importRoutes(db, logger, recheck, dialer, connected, asked, boards)})
	m.add(feature{routes: files.New(db, logger, recheck, files.Secrets{Getenv: cfg.Getenv, Directory: cfg.SecretsDirectory}, m.authentication, connected, asked, boards, folders).Routes()})
	m.sqlHelp = sqlhelp.New(db, logger, recheck, keys, dialer, schemas, cfg.SQLHelp, cfg.SQLHelpLimits, cfg.HistoryDays)
	connected.UseSQLHelp(m.sqlHelp.IsOn)
	m.add(feature{routes: m.sqlHelp.Routes(), records: []retention.Rule{sqlhelp.Retention(cfg.HistoryDays)}})

	// These two work for all others, so they come last.
	var kinds []jobs.Kind
	for _, f := range m.features {
		if f.job != nil {
			kinds = append(kinds, f.job)
		}
	}
	m.jobs = jobs.New(db, logger, checkSession, kinds...)
	m.jobs.KeepToHalf(alerting.Name())
	m.jobs.KeepToOne(reporting.Name())
	m.add(feature{routes: m.jobs.Routes(), records: []retention.Rule{jobs.Retention(cfg.HistoryDays, cfg.HistoryRows)}, background: works{m.jobs.Work}})
	var rules []retention.Rule
	for _, f := range m.features {
		rules = append(rules, f.records...)
	}
	m.retention = retention.New(db, logger, rules...)
	m.add(feature{background: works{m.retention.Run}, now: works{m.retention.Once}})
	m.stopping, m.stop = context.WithCancel(context.Background()) //nolint:gosec // background calls stop.
	m.jobs.DueWork, m.dueWork = cfg.DueWork.Mode, cfg.DueWork
	if cfg.DueWork.Mode == config.DueByRoute {
		m.add(feature{routes: m.dueWorkRoutes(logger)})
	}
	return m, nil
}

func (m *modules) routes() (routes []server.Route) {
	for _, f := range m.features {
		routes = append(routes, f.routes...)
	}
	if m.dueWork.Mode == config.DueNever {
		for i := range routes {
			next := routes[i].Handler
			routes[i].Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r.WithContext(jobs.WhereNothingRuns(r.Context())))
			})
		}
	}
	return routes
}

// background does the regular work of the modules until ctx ends, if this installation has some. Queries are watched, and
// requests for a new password worked on, until the last request has ended.
func (m *modules) background(ctx, drained context.Context) {
	context.AfterFunc(ctx, m.stop)
	var wg sync.WaitGroup
	for _, f := range m.features {
		for _, work := range f.own {
			wg.Go(guard.Of(ctx).Wrap(func() { work(ctx) }))
		}
		switch m.dueWork.Mode {
		case config.DueByRoute:
		case config.DueNever:
			// Otherwise the history and the sessions would grow for ever.
			for _, work := range f.now {
				wg.Go(guard.Of(ctx).Wrap(func() { work(ctx) }))
			}
		case config.DueInBackground, "": // Tests leave it out.
			for _, work := range f.background {
				wg.Go(guard.Of(ctx).Wrap(func() { work(ctx) }))
			}
		}
		for _, work := range f.untilDrained {
			wg.Go(guard.Of(ctx).Wrap(func() { work(drained) }))
		}
	}
	wg.Wait()
}

// close ends every query. The metadata database must still be open.
func (m *modules) close() { m.runs.Close() }
