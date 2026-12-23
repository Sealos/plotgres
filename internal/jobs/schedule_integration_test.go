//go:build integration

package jobs

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

func TestNextTimes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	daily := func(at, zone string) Schedule { return Schedule{Frequency: Daily, Time: at, TimeZone: zone} }
	for name, test := range map[string]struct {
		schedule Schedule
		after    string
		want     string // the times that follow, in UTC
	}{
		"interval":                               {Schedule{Frequency: Interval, IntervalMinutes: 90}, "2026-01-01T23:00:00Z", "2026-01-02T00:30 2026-01-02T02:00"},
		"daily":                                  {daily("08:00", "UTC"), "2026-01-01T07:59:59Z", "2026-01-01T08:00 2026-01-02T08:00"},
		"exactly at the time it is the next one": {daily("08:00", "UTC"), "2026-01-01T08:00:00Z", "2026-01-02T08:00"},
		"the day is the one of the zone":         {daily("08:00", "Asia/Tokyo"), "2026-01-01T22:00:00Z", "2026-01-01T23:00 2026-01-02T23:00"},
		"the same time in summer and winter":     {daily("08:00", "Europe/Rome"), "2026-03-27T12:00:00Z", "2026-03-28T07:00 2026-03-29T06:00 2026-03-30T06:00"},
		// CET is also an abbreviation, which would have no summer.
		"a zone that looks like an abbreviation": {daily("08:00", "CET"), "2026-06-01T00:00:00Z", "2026-06-01T06:00"},
		// 02:30 does not exist on March 29, and becomes 03:30.
		"skipped hour": {daily("02:30", "Europe/Rome"), "2026-03-28T00:00:00Z", "2026-03-28T01:30 2026-03-29T01:30 2026-03-30T00:30"},
		// 02:30 comes twice on October 25, at 00:30 and at 01:30 UTC.
		"repeated hour":                       {daily("02:30", "Europe/Rome"), "2026-10-24T00:00:00Z", "2026-10-24T00:30 2026-10-25T01:30 2026-10-26T01:30"},
		"between the two":                     {daily("02:30", "Europe/Rome"), "2026-10-25T00:45:00Z", "2026-10-25T01:30 2026-10-26T01:30"},
		"skipped hour in America":             {daily("02:30", "America/New_York"), "2026-03-07T12:00:00Z", "2026-03-08T07:30 2026-03-09T06:30"},
		"repeated hour in America":            {daily("01:30", "America/New_York"), "2026-10-31T12:00:00Z", "2026-11-01T06:30 2026-11-02T06:30"},
		"half an hour, in the south":          {daily("02:15", "Australia/Lord_Howe"), "2026-10-03T00:00:00Z", "2026-10-03T15:45 2026-10-04T15:15"},
		"skipped midnight":                    {daily("00:00", "America/Santiago"), "2026-09-05T12:00:00Z", "2026-09-06T04:00 2026-09-07T03:00"},
		"a day that did not exist":            {daily("09:00", "Pacific/Apia"), "2011-12-29T00:00:00Z", "2011-12-29T19:00 2011-12-30T19:00 2011-12-31T19:00"},
		"weekly":                              {Schedule{Frequency: Weekly, Weekdays: []int{7, 1, 1}, Time: "09:00", TimeZone: "UTC"}, "2026-01-01T00:00:00Z", "2026-01-04T09:00 2026-01-05T09:00 2026-01-11T09:00"},
		"weekly, by the day of the zone":      {Schedule{Frequency: Weekly, Weekdays: []int{1}, Time: "01:00", TimeZone: "Asia/Tokyo"}, "2026-01-01T00:00:00Z", "2026-01-04T16:00 2026-01-11T16:00"},
		"monthly":                             {Schedule{Frequency: Monthly, MonthDay: 15, Time: "09:00", TimeZone: "UTC"}, "2026-01-15T09:00:00Z", "2026-02-15T09:00 2026-03-15T09:00"},
		"the last day of shorter months":      {Schedule{Frequency: Monthly, MonthDay: 31, Time: "09:00", TimeZone: "UTC"}, "2028-01-31T09:00:00Z", "2028-02-29T09:00 2028-03-31T09:00 2028-04-30T09:00"},
		"monthly, over the end of the winter": {Schedule{Frequency: Monthly, MonthDay: 29, Time: "02:30", TimeZone: "Europe/Rome"}, "2026-03-01T00:00:00Z", "2026-03-29T01:30 2026-04-29T00:30"},
	} {
		if err := test.schedule.normalize(); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		after, err := time.Parse(time.RFC3339, test.after)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		err = store.InTx(t.Context(), w.db, func(tx pgx.Tx) error {
			for range strings.Fields(test.want) {
				before := after
				last, next, _, err := test.schedule.around(t.Context(), tx, time.Time{}, after)
				if test.schedule.Frequency == Interval {
					last, next, _, err = test.schedule.around(t.Context(), tx, after, after)
				}
				if err != nil {
					return err
				}
				if after = next; last.After(before) || len(got) > 0 && !last.Equal(before) {
					t.Errorf("%s: the last time until %s is %s", name, before, last)
				}
				got = append(got, after.UTC().Format("2006-01-02T15:04"))
			}
			// The transaction of a feature keeps its own time zone.
			var zone string
			if err := tx.QueryRow(t.Context(), "SELECT current_setting('TimeZone')").Scan(&zone); err != nil || zone == "Pacific/Apia" {
				t.Errorf("%s: the time zone is %s afterwards, %v", name, zone, err)
			}
			return nil
		})
		if joined := strings.Join(got, " "); err != nil || joined != test.want {
			t.Errorf("%s: %s, %v; want %s", name, joined, err, test.want)
		}
	}
}

// The next time is always later, and a day never has two or none, all year round.
func TestEveryDayHasOneTime(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for _, zone := range []string{"Europe/Dublin", "America/New_York", "Africa/Casablanca", "Australia/Lord_Howe"} {
		schedule := Schedule{Frequency: Daily, Time: "02:00", TimeZone: zone}
		err := store.InTx(t.Context(), w.db, func(tx pgx.Tx) error {
			at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
			for range 365 {
				_, next, _, err := schedule.around(t.Context(), tx, at, at)
				if err != nil {
					return err
				}
				if gap := next.Sub(at); gap <= 0 || gap > 26*time.Hour {
					t.Errorf("%s: %s comes after %s", zone, next, at)
				}
				at = next
			}
			if days := at.Sub(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)).Hours() / 24; days < 364 || days > 366 {
				t.Errorf("%s: 365 times take %.1f days", zone, days)
			}
			return nil
		})
		if err != nil {
			t.Error(err)
		}
	}
}

func TestInvalidSchedules(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	valid := w.schedule(hourly)
	for _, test := range []struct {
		schedule Schedule
		code     string
	}{
		{Schedule{}, "invalid_frequency"},
		{Schedule{Frequency: "yearly"}, "invalid_frequency"},
		{Schedule{Frequency: Interval}, "invalid_interval_minutes"},
		{Schedule{Frequency: Interval, IntervalMinutes: -5}, "invalid_interval_minutes"},
		{Schedule{Frequency: Interval, IntervalMinutes: 1441}, "invalid_interval_minutes"},
		{Schedule{Frequency: Interval, IntervalMinutes: 5, TimeZone: "UTC"}, "invalid_schedule"},
		{Schedule{Frequency: Daily, Time: "24:00", TimeZone: "UTC"}, "invalid_time"},
		{Schedule{Frequency: Daily, Time: "8:00", TimeZone: "UTC"}, "invalid_time"},
		{Schedule{Frequency: Daily, Time: "08:00"}, "invalid_time_zone"},
		{Schedule{Frequency: Daily, Time: "08:00", TimeZone: "Europe/Atlantis"}, "invalid_time_zone"},
		{Schedule{Frequency: Daily, Time: "08:00", TimeZone: "UTC+2"}, "invalid_time_zone"},
		{Schedule{Frequency: Daily, Time: "08:00", TimeZone: "CEST-2"}, "invalid_time_zone"},
		{Schedule{Frequency: Daily, Time: "08:00", TimeZone: "UTC\x00"}, "invalid_time_zone"},
		{Schedule{Frequency: Daily, Time: "08:00", TimeZone: "UTC", Weekdays: []int{1}}, "invalid_schedule"},
		{Schedule{Frequency: Weekly, Time: "08:00", TimeZone: "UTC"}, "invalid_weekdays"},
		{Schedule{Frequency: Weekly, Time: "08:00", TimeZone: "UTC", Weekdays: []int{0, 1}}, "invalid_weekdays"},
		{Schedule{Frequency: Weekly, Time: "08:00", TimeZone: "UTC", Weekdays: []int{8}}, "invalid_weekdays"},
		{Schedule{Frequency: Monthly, Time: "08:00", TimeZone: "UTC"}, "invalid_month_day"},
		{Schedule{Frequency: Monthly, Time: "08:00", TimeZone: "UTC", MonthDay: 32}, "invalid_month_day"},
	} {
		err := store.InTx(t.Context(), w.db, func(tx pgx.Tx) error {
			_, err := Create(t.Context(), tx, "chore", w.owner, test.schedule)
			changed := Change(t.Context(), tx, valid, test.schedule)
			if err == nil || changed == nil || err.Error() != changed.Error() {
				t.Errorf("%+v: create says %v, change %v", test.schedule, err, changed)
			}
			return err
		})
		if invalid := new(server.APIError); !errors.As(err, &invalid) || invalid.Code != test.code {
			t.Errorf("%+v: %v, want %s", test.schedule, err, test.code)
		}
	}
}

func TestSchedulesAreStoredAsTheyWere(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	service := w.instance(nil)
	weekly := Schedule{Frequency: Weekly, Time: "08:05", Weekdays: []int{1, 5}, TimeZone: "Europe/Rome"}
	monthly := Schedule{Frequency: Monthly, Time: "23:59", MonthDay: 31, TimeZone: "UTC"}
	id := w.schedule(weekly)
	stored := func() Schedule {
		all, err := service.schedules(t.Context())
		if err != nil || len(all) != 1 {
			t.Fatalf("%v, %v", all, err)
		}
		return all[0].Schedule
	}
	if got := stored(); got.Time != weekly.Time || len(got.Weekdays) != 2 || got.Weekdays[1] != 5 || got.TimeZone != weekly.TimeZone || got.MonthDay != 0 {
		t.Errorf("stored %+v", got)
	}
	// A client can send an empty list for no days.
	monthly.Weekdays = []int{}
	for _, next := range []Schedule{monthly, {Frequency: Interval, IntervalMinutes: 60, Weekdays: []int{}}} {
		if err := store.InTx(t.Context(), w.db, func(tx pgx.Tx) error { return Change(t.Context(), tx, id, next) }); err != nil {
			t.Fatal(err)
		}
		if got := stored(); got.Frequency != next.Frequency || got.MonthDay != next.MonthDay || got.IntervalMinutes != next.IntervalMinutes || got.Weekdays != nil {
			t.Errorf("stored %+v, want %+v", got, next)
		}
		if !get[bool](w, "SELECT due_at = next_run_at AND due_at > now() FROM plotgres.schedules") {
			t.Error("the change does not count for the next run")
		}
	}
}
