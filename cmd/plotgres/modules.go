package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"sync"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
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
	"github.com/Sealos/plotgres/internal/importing"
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
	"github.com/Sealos/plotgres/internal/saml"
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

// modules are the product areas, connected to each other.
type modules struct {
	authentication *auth.Service
	providers      *openid.Service
	saml           *saml.Service
	samlProvider   *saml.Provider
	connections    *connections.Service
	groups         *groups.Service
	questions      *questions.Service
	lists          *lists.Service
	dashboards     *dashboards.Service
	library        *library.Service
	browse         *browse.Service
	runs           *runs.Service
	catalog        *catalog.Service
	foreign        *foreign.Service
	audit          *audit.Service
	retention      *retention.Job
	results        *results.Service
	calendars      *calendar.Source
	email          *email.Service
	slack          *slack.Service
	webhooks       *webhooks.Service
	outbox         *delivery.Outbox
	jobs           *jobs.Service
	alerts         *alerts.Service
	events         *events.Service
	reports        *reports.Service
	sharing        *sharing.Service
	tokens         *tokens.Service
	publicAPI      *publicapi.Service
	mcp            *mcp.Service
	importing      *importing.Service
	files          *files.Service
	themes         *themes.Service
	sqlHelp        *sqlhelp.Service
	maps           config.Maps
}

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

func newModules(cfg config.Config, metadata *store.Store, logger *slog.Logger) (*modules, error) {
	keys, err := secret.NewKeyring(cfg.EncryptionKey, cfg.PreviousEncryptionKeys...)
	if err != nil {
		return nil, err
	}
	dialer := pgdial.NewDialer(cfg.AllowedHosts, cfg.AllowedNetworks)
	at := metadata.Pool().Config().ConnConfig
	place := query.Metadata{Host: at.Host, Port: strconv.Itoa(int(at.Port)), Database: at.Database, Schema: cfg.DatabaseSchema}
	queries, err := query.NewManager(query.Options{
		Dialer:         dialer,
		MetadataSystem: metadata.SystemIdentifier,
		Metadata:       place,
	})
	if err != nil {
		return nil, err
	}
	db := metadata.Pool()
	providers := openid.Providers(cfg.SignIn.Providers)
	samlProvider, err := saml.NewProvider(cfg.SignIn.SAML, logger, db, dialer, cfg.PublicOrigin)
	if err != nil {
		return nil, err
	}
	if err := samlProvider.Check(context.Background()); err != nil {
		return nil, fmt.Errorf("invalid configuration:\n%w", err)
	}
	var sender *email.Sender
	workspace := slack.New(db, logger, keys, cfg.PublicOrigin, cfg.Slack)
	addresses := webhooks.New(db, logger, keys, cfg.PublicOrigin, dialer, cfg.TeamsWebhooks, cfg.Webhooks)
	channels := append([]delivery.Channel{workspace}, addresses.Channels()...)
	if cfg.SMTP != nil {
		sender = email.NewSender(*cfg.SMTP, cfg.PublicOrigin)
		channels = append(channels, sender)
	}
	outbox := delivery.New(db, logger, channels...)
	authentication := auth.New(db, logger, cfg.PublicOrigin, outbox, auth.Methods{
		Keys: keys, RequireSecondFactor: cfg.SignIn.RequireSecondFactor,
		PasswordsOff: cfg.SignIn.PasswordsOff, Providers: append(providers.Methods(cfg.PublicOrigin), samlProvider.Methods()...),
	})
	workspace.UseRecheck(authentication.Recheck)
	addresses.UseRecheck(authentication.Recheck)
	calendars := &calendar.Source{}
	stored := results.New(db, logger, authentication.Recheck, keys, results.Limits{
		Bytes: int64(cfg.ResultMegabytes) * bytesPerMegabyte, TotalBytes: int64(cfg.ResultTotalMegabytes) * bytesPerMegabyte,
		Schedules: cfg.SchedulesPerUser,
	}, calendars)
	keeper := versions.Keeper{Most: cfg.VersionCount}
	content := kept{stored, keeper}
	m := &modules{
		maps:           cfg.Maps,
		authentication: authentication,
		providers:      openid.New(authentication, logger, keys, dialer, cfg.PublicOrigin, providers),
		saml:           saml.New(db, authentication, logger, keys, cfg.PublicOrigin, samlProvider),
		samlProvider:   samlProvider,
		connections:    connections.New(db, logger, keys, queries, authentication.CheckOwnSession, content),
		groups:         groups.New(db, logger, authentication.CheckOwnSession),
		results:        stored,
		calendars:      calendars,
		dashboards:     dashboards.New(db, logger, authentication.Recheck, keeper),
		audit:          audit.New(db, logger),
		retention: retention.New(db, logger,
			slices.Concat(audit.Retention(cfg.AuditDays), runs.Retention(cfg.HistoryDays, cfg.HistoryRows), results.Retention(cfg.ResultDays), reports.Retention(cfg.HistoryDays, cfg.HistoryRows), versions.Retention(cfg.VersionDays),
				[]retention.Rule{jobs.Retention(cfg.HistoryDays, cfg.HistoryRows), alerts.Retention(cfg.HistoryDays, cfg.HistoryRows), delivery.Retention(), saml.Retention(), sharing.Retention(), tokens.Retention(), sqlhelp.Retention(cfg.HistoryDays)})...),
		email:    email.New(db, sender, cfg.PublicOrigin, logger, authentication.Recheck),
		slack:    workspace,
		webhooks: addresses,
		outbox:   outbox,
	}
	m.library = library.New(db, logger, authentication.Recheck, func(kind string) access.Level { return questions.Kind(kind).Editing() }, content)
	m.browse = browse.New(db, logger, m.library)
	m.catalog = catalog.New(db, logger, m.connections, queries, authentication.Recheck)
	m.foreign = foreign.New(db, logger, m.connections, queries, m.catalog, authentication.Recheck, place)
	pasted := lists.NewStore(db, keys)
	m.questions = questions.New(db, logger, authentication.Recheck, m.catalog, pasted, content, calendars, keeper)
	m.lists = lists.New(logger, authentication.Recheck, pasted, m.questions)
	m.runs = runs.New(db, logger, m.connections, queries, authentication.Recheck, m.questions.Compiler(), calendars, stored, m.catalog, runs.ExportLimits{
		Rows: int64(cfg.ExportRows), Bytes: int64(cfg.ExportMegabytes) * bytesPerMegabyte,
	}, cfg.HistoryRows)
	m.events = events.New(db, logger, authentication.Recheck, eventRows(m.runs))
	m.alerts = alerts.New(db, logger, authentication.Recheck, keys, outbox, m.runs, cfg.PublicOrigin, cfg.AlertsPerUser)
	m.reports = reports.New(db, logger, authentication.Recheck, keys, outbox, m.runs, calendars, cfg.PublicOrigin, cfg.ReportsPerUser)
	proof := access.NewProof(authentication.ConfirmPassword, !cfg.SignIn.PasswordsOff)
	m.sharing = sharing.New(db, logger, authentication.Recheck, m.runs, m.catalog, keys, proof, cfg.Sharing)
	m.tokens = tokens.New(db, logger, authentication.Recheck, proof, !cfg.SignIn.PasswordsOff, cfg.API,
		oauth.Site{Origin: cfg.PublicOrigin, MCPPath: mcp.Path}, authentication.ReadPublicForm)
	m.publicAPI = publicapi.New(logger, cfg.PublicOrigin, m.connections, m.questions, m.dashboards, m.library, m.catalog, m.runs, m.results, m.alerts)
	m.mcp = mcp.New(logger, m.tokens.ForMCP, m.tokens.ResourceMetadata, m.publicAPI, m.connections, m.questions, m.dashboards, m.library, m.catalog, m.runs)
	m.importing = importing.New(db, logger, authentication.Recheck, dialer.Dial, m.connections, m.questions, m.dashboards)
	m.files = files.New(db, logger, authentication.Recheck, files.Secrets{Getenv: config.Getenv, Directory: cfg.SecretsDirectory}, authentication, m.connections, m.questions, m.dashboards, m.library)
	m.themes = themes.New(db, logger, authentication.CheckOwnSession)
	m.sqlHelp = sqlhelp.New(db, logger, authentication.Recheck, keys, dialer, m.catalog, cfg.SQLHelp, cfg.SQLHelpLimits, cfg.HistoryDays)
	m.connections.UseSQLHelp(m.sqlHelp.IsOn)
	// The kinds of jobs go here.
	m.jobs = jobs.New(db, logger, authentication.CheckOwnSession, stored.Job(m.runs), m.alerts, m.reports)
	m.jobs.KeepToHalf(m.alerts.Name())
	m.jobs.KeepToOne(m.reports.Name())
	return m, nil
}

func (m *modules) routes() []server.Route {
	return slices.Concat(m.authentication.Routes(), m.providers.Routes(), m.saml.Routes(), m.connections.Routes(), m.groups.Routes(), m.questions.Routes(), m.lists.Routes(), m.dashboards.Routes(), m.library.Routes(), m.browse.Routes(), m.runs.Routes(), m.events.Routes(),
		m.catalog.Routes(), m.foreign.Routes(), m.audit.Routes(), m.jobs.Routes(), m.results.Routes(), m.alerts.Routes(), m.reports.Routes(), m.email.Routes(), m.slack.Routes(), m.webhooks.Routes(), m.outbox.Routes(), m.sharing.Routes(),
		m.tokens.Routes(), m.publicAPI.Routes(), m.mcp.Routes(), m.importing.Routes(), m.files.Routes(), m.themes.Routes(), m.sqlHelp.Routes(), server.MapRoutes(m.maps.TilesURL, m.maps.Attribution, m.sharing.ForVisitors, m.sharing.ForEmbedded))
}

// background does the regular work of the modules until ctx ends. Queries are watched, and
// requests for a new password worked on, until the last request has ended.
func (m *modules) background(ctx, drained context.Context) {
	var wg sync.WaitGroup
	wg.Go(func() { m.authentication.CleanUp(ctx) })
	wg.Go(func() { m.authentication.WatchLooks(ctx) })
	wg.Go(func() { m.authentication.SendResetLinks(drained) })
	wg.Go(func() { m.outbox.Run(ctx) })
	wg.Go(func() { m.lists.Renew(ctx) })
	wg.Go(func() { m.samlProvider.Run(ctx) })
	wg.Go(func() { m.runs.Watch(drained) })
	wg.Go(func() { m.retention.Run(ctx) })
	wg.Go(func() { m.jobs.Work(ctx) })
	wg.Wait()
}

// close ends every query. The metadata database must still be open.
func (m *modules) close() { m.runs.Close() }
