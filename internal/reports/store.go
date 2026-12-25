package reports

import (
	"bytes"
	"compress/flate"
	"context"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/recipients"
	"github.com/Sealos/plotgres/internal/server"
)

// report is one as it is stored, without its schedule.
type report struct {
	id            string // also that of its schedule
	name          string
	dashboardID   string
	dashboardName string
	// dashboardFolder and dashboardOwner decide who may know about the dashboard, see library.MaySee.
	dashboardFolder string
	dashboardOwner  string
	// archived is whether the dashboard is in the archive, where it counts as deleted.
	archived     bool
	timeZone     string                      // of its schedule, empty for an interval
	values       map[string]parameters.Value // of filters, by their identifiers
	files        bool
	destinations []recipients.Recipient
}

// showsDashboard reports whether a user may know about the dashboard.
func (r *report) showsDashboard(user server.User) bool {
	return !r.archived && library.MaySee(user, r.dashboardFolder, r.dashboardOwner)
}

// content is what decides what a run finds.
func (r *report) content() content {
	byEmail := slices.ContainsFunc(r.destinations, func(to recipients.Recipient) bool { return to.Channel == delivery.Email })
	return content{dashboardID: r.dashboardID, values: r.values, timeZone: r.timeZone, files: r.files && byEmail, pictures: byEmail}
}

func (c content) same(other content) bool {
	return c.dashboardID == other.dashboardID && c.files == other.files && c.sameValues(other)
}

func (c content) sameValues(other content) bool {
	return maps.EqualFunc(c.values, other.values, slices.Equal[parameters.Value])
}

// find returns a report, or access.ErrNotFound. The caller checks who asks.
func find(ctx context.Context, db access.DB, id string) (*report, error) {
	found, err := list(ctx, db, "r.schedule_id = $1", id)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, access.ErrNotFound
	}
	return found[0], nil
}

// list returns the reports for which a condition is true, by their names. The condition is a
// constant of this package.
func list(ctx context.Context, db access.DB, condition string, args ...any) ([]*report, error) {
	rows, _ := db.Query(ctx, `
		SELECT r.schedule_id::text, r.name, d.id::text, d.name, `+library.FolderOf("d")+`, `+library.OwnerOf("d")+`::text, d.archived_at IS NOT NULL, coalesce(s.time_zone, ''), r.include_files
		FROM plotgres.reports r
		JOIN plotgres.schedules s ON s.id = r.schedule_id
		JOIN plotgres.dashboards d ON d.id = r.dashboard_id
		WHERE `+condition+`
		ORDER BY lower(r.name), r.schedule_id`, args...)
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*report, error) {
		r := &report{destinations: []recipients.Recipient{}, values: map[string]parameters.Value{}}
		return r, row.Scan(&r.id, &r.name, &r.dashboardID, &r.dashboardName, &r.dashboardFolder, &r.dashboardOwner, &r.archived, &r.timeZone, &r.files)
	})
	if err != nil {
		return nil, fmt.Errorf("find reports: %w", err)
	}
	byID, ids := make(map[string]*report, len(found)), make([]string, len(found))
	for i, r := range found {
		byID[r.id], ids[i] = r, r.id
	}
	var (
		id, filterID, value string
		to                  recipients.Recipient
	)
	rows, _ = db.Query(ctx, "SELECT report_id::text, channel, recipient FROM plotgres.report_destinations WHERE report_id = ANY ($1) ORDER BY report_id, position", ids)
	_, err = pgx.ForEachRow(rows, []any{&id, &to.Channel, &to.Recipient}, func() error {
		byID[id].destinations = append(byID[id].destinations, to)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find the destinations of reports: %w", err)
	}
	rows, _ = db.Query(ctx, "SELECT report_id::text, filter_id::text, value FROM plotgres.report_filters WHERE report_id = ANY ($1) ORDER BY report_id, filter_id, position", ids)
	_, err = pgx.ForEachRow(rows, []any{&id, &filterID, &value}, func() error {
		byID[id].values[filterID] = append(byID[id].values[filterID], value)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find the filters of reports: %w", err)
	}
	return found, nil
}

// write stores what an owner chose for a new report or one that exists. values are by the
// identifiers of the filters.
func write(ctx context.Context, tx pgx.Tx, id, dashboardID string, in *input, values map[string]parameters.Value) error {
	channels, names := make([]string, len(in.Destinations)), make([]string, len(in.Destinations))
	for i, to := range in.Destinations {
		channels[i], names[i] = to.Channel, to.Recipient
	}
	batch := &pgx.Batch{}
	batch.Queue(`
		INSERT INTO plotgres.reports (schedule_id, dashboard_id, name, include_files) VALUES ($1, $2, $3, $4)
		ON CONFLICT (schedule_id) DO UPDATE SET name = excluded.name, include_files = excluded.include_files`,
		id, dashboardID, in.Name, in.IncludeFiles)
	batch.Queue("DELETE FROM plotgres.report_destinations WHERE report_id = $1", id)
	batch.Queue(`
		INSERT INTO plotgres.report_destinations (report_id, position, channel, recipient)
		SELECT $1, position, channel, recipient FROM unnest($2::text[], $3::text[]) WITH ORDINALITY chosen (channel, recipient, position)`,
		id, channels, names)
	batch.Queue("DELETE FROM plotgres.report_filters WHERE report_id = $1", id)
	for filterID, value := range values {
		batch.Queue(`INSERT INTO plotgres.report_filters (report_id, filter_id, position, value)
			SELECT $1, $2, position, value FROM unnest($3::text[]) WITH ORDINALITY chosen (value, position)`, id, filterID, []string(value))
	}
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("store a report: %w", err)
	}
	return nil
}

// part is what a run found of one card, or its beginning.
type part struct {
	// Head is there only in the first one.
	Head    *head
	Section delivery.Section
	File    *delivery.File
}

// maxPart is more than a part can have.
const maxPart = 16 << 20

// purpose binds a part to its place, so that nobody can put a report together in another way.
func purpose(runID string, position, parts int) string {
	return fmt.Sprintf("report %s part %d of %d", runID, position, parts)
}

// seal compresses and encrypts a part, because the key protects everything that is stored of
// the data of connections.
func (s *Service) seal(runID string, position, parts int, p part) ([]byte, error) {
	var out bytes.Buffer
	compressor, _ := flate.NewWriter(&out, flate.BestSpeed) // Its only error is an unknown level.
	if err := errors.Join(gob.NewEncoder(compressor).Encode(p), compressor.Close()); err != nil {
		return nil, fmt.Errorf("write a part of a report: %w", err)
	}
	return s.keys.Seal(purpose(runID, position, parts), out.Bytes()), nil
}

// open is the reverse of seal. It returns false for a part that cannot be read, for example
// because the key is another one now.
func (s *Service) open(runID string, position, parts int, sealed []byte) (p part, ok bool) {
	compressed, ok := s.keys.Open(purpose(runID, position, parts), sealed)
	if !ok {
		return part{}, false
	}
	err := gob.NewDecoder(io.LimitReader(flate.NewReader(bytes.NewReader(compressed)), maxPart)).Decode(&p)
	return p, err == nil
}
