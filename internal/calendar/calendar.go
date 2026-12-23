// Package calendar says which day it is for a connection, which decides what a period such as
// "last 7 days" means.
package calendar

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/parameters"
)

// Source reads the time from the metadata database, so that all instances have the same one.
type Source struct {
	clock atomic.Pointer[func() time.Time]
}

// SetClock replaces the time of the database, for tests.
func (s *Source) SetClock(now func() time.Time) { s.clock.Store(&now) }

// weekdays are the values stored in the metadata database: those with which a week begins somewhere.
var weekdays = map[string]time.Weekday{"monday": time.Monday, "saturday": time.Saturday, "sunday": time.Sunday}

// Of returns the calendar of a connection, or access.ErrNotFound. In a transaction, the time is
// that of its beginning.
func (s *Source) Of(ctx context.Context, db access.DB, connectionID string) (parameters.Calendar, error) {
	var at *time.Time
	if clock := s.clock.Load(); clock != nil {
		now := (*clock)()
		at = &now
	}
	// PostgreSQL has the rules of the time zones, and accepts names that Go does not know. Each
	// step needs the one before, so they happen in this order. The last one takes the setting back.
	rows, _ := db.Query(ctx, `
		WITH before AS MATERIALIZED (SELECT current_setting('TimeZone') AS zone),
		moved AS MATERIALIZED (
			SELECT zone, first_weekday, set_config('TimeZone', time_zone, true) AS there
			FROM before, plotgres.connections WHERE id = $1),
		today AS MATERIALIZED (
			SELECT zone, first_weekday, CASE WHEN there IS NOT NULL THEN to_char(coalesce($2::timestamptz, now()), 'YYYY-MM-DD') END AS day
			FROM moved)
		SELECT day, first_weekday, set_config('TimeZone', zone, true) FROM today`, connectionID, at)
	var c parameters.Calendar
	_, err := pgx.CollectExactlyOneRow(rows, func(row pgx.CollectableRow) (struct{}, error) {
		var day, first, zone string
		if err := row.Scan(&day, &first, &zone); err != nil {
			return struct{}{}, err
		}
		c.FirstWeekday = weekdays[first]
		var err error
		c.Today, err = time.Parse(time.DateOnly, day)
		return struct{}{}, err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return c, access.ErrNotFound
	}
	if err != nil {
		return c, fmt.Errorf("find the day of a connection: %w", err)
	}
	return c, nil
}
