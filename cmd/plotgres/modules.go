package main

import (
	"context"
	"log/slog"
	"slices"
	"sync"

	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/catalog"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/connections"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/jobs"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/results"
	"github.com/Sealos/plotgres/internal/retention"
	"github.com/Sealos/plotgres/internal/runs"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const bytesPerMegabyte = 1_000_000

// modules are the product areas, connected to each other.
type modules struct {
	authentication *auth.Service
	connections    *connections.Service
	questions      *questions.Service
	dashboards     *dashboards.Service
	runs           *runs.Service
	catalog        *catalog.Service
	audit          *audit.Service
	retention      *retention.Job
	results        *results.Service
	jobs           *jobs.Service
}

func newModules(cfg config.Config, metadata *store.Store, logger *slog.Logger) (*modules, error) {
	keys, err := secret.NewKeyring(cfg.EncryptionKey, cfg.PreviousEncryptionKeys...)
	if err != nil {
		return nil, err
	}
	queries, err := query.NewManager(query.Options{
		Dialer:         pgdial.NewDialer(cfg.AllowedHosts, cfg.AllowedNetworks),
		MetadataSystem: metadata.SystemIdentifier,
	})
	if err != nil {
		return nil, err
	}
	db := metadata.Pool()
	authentication := auth.New(db, logger, cfg.PublicOrigin)
	stored := results.New(db, logger, keys, results.Limits{
		Bytes: int64(cfg.ResultMegabytes) * bytesPerMegabyte, TotalBytes: int64(cfg.ResultTotalMegabytes) * bytesPerMegabyte,
		Schedules: cfg.SchedulesPerUser,
	})
	m := &modules{
		authentication: authentication,
		connections:    connections.New(db, logger, keys, queries, authentication.CheckOwnSession, stored),
		results:        stored,
		dashboards:     dashboards.New(db, logger),
		audit:          audit.New(db, logger),
		retention: retention.New(db, logger,
			append(slices.Concat(audit.Retention(cfg.AuditDays), results.Retention(cfg.ResultDays)),
				runs.Retention(cfg.HistoryDays, cfg.HistoryRows), jobs.Retention(cfg.HistoryDays, cfg.HistoryRows))...),
	}
	m.catalog = catalog.New(db, logger, m.connections, queries)
	m.questions = questions.New(db, logger, m.catalog, stored)
	m.runs = runs.New(db, logger, m.connections, queries, m.questions.Compiler(), stored, runs.ExportLimits{
		Rows: int64(cfg.ExportRows), Bytes: int64(cfg.ExportMegabytes) * bytesPerMegabyte,
	})
	// The kinds of jobs go here.
	m.jobs = jobs.New(db, logger, authentication.CheckOwnSession, stored.Job(m.runs))
	return m, nil
}

func (m *modules) routes() []server.Route {
	return slices.Concat(m.authentication.Routes(), m.connections.Routes(), m.questions.Routes(), m.dashboards.Routes(), m.runs.Routes(),
		m.catalog.Routes(), m.audit.Routes(), m.jobs.Routes(), m.results.Routes())
}

// background does the regular work of the modules until ctx ends.
func (m *modules) background(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Go(func() { m.authentication.CleanUp(ctx) })
	wg.Go(func() { m.runs.Watch(ctx) })
	wg.Go(func() { m.retention.Run(ctx) })
	wg.Go(func() { m.jobs.Work(ctx) })
	wg.Wait()
}

// close ends every query. The metadata database must still be open.
func (m *modules) close() { m.runs.Close() }
