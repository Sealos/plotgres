package events

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

// Outside is where the events are that visitors get: exactly those that somebody chose, one row for each.
type Outside struct{ table, column string }

// Links and Embeds are the two ways to show a dashboard to people without an account.
var (
	Links  = Outside{"plotgres.share_link_events", "link_id"}
	Embeds = Outside{"plotgres.embed_events", "embed_id"}
)

// MaxOutside is how many events a link or an embed can show. Somebody has to read them before.
const MaxOutside = 200

var errChanged = &server.APIError{Status: http.StatusConflict, Code: "events_changed",
	Message: "One of these events was changed, moved or deleted in the meantime. Look at the list again."}

// drawnOutside is SQL for whether the chosen event e can still be shown on the dashboard d: it is private now, or in a
// folder whose events are not drawn there, if not.
var drawnOutside = "e.folder_id IS NOT NULL AND " + library.CoveredBy("e.folder_id", "d.folder_id")

// Read is an event as somebody read it before they chose it.
type Read struct {
	ID string `json:"id"`
	// UpdatedAt is that of the text on the screen. It is not needed for one that visitors see already.
	UpdatedAt *time.Time `json:"updated_at"`
}

// Chosen is an event that visitors see, for whoever shares it.
type Chosen struct {
	ID string `json:"id"`
	Shown
}

// Choose makes these the only events that a link or an embed shows. Each new one has to be one that everybody sees on the
// dashboard, so nobody can publish what is private to somebody, also not what is private to them, and it must still say
// what they read. Those that visitors see already stay. The caller has called library.KeepFolders before.
func (o Outside) Choose(ctx context.Context, tx pgx.Tx, id, dashboardID string, read []Read) error {
	if len(read) > MaxOutside {
		return server.Invalid("too_many_events", fmt.Sprintf("Visitors can see at most %d events.", MaxOutside))
	}
	ids, times := []string{}, []*time.Time{}
	for _, one := range read {
		eventID, err := access.ParseID(one.ID)
		if err != nil {
			return errChanged
		}
		if !slices.Contains(ids, eventID) {
			ids, times = append(ids, eventID), append(times, one.UpdatedAt)
		}
	}
	if _, err := tx.Exec(ctx, "DELETE FROM "+o.table+" WHERE "+o.column+" = $1 AND event_id <> ALL ($2::uuid[])", id, ids); err != nil {
		return fmt.Errorf("forget the events for visitors: %w", err)
	}
	// The lock waits for whoever changes one, and then compares it with what it says now.
	_, err := tx.Exec(ctx, `
		INSERT INTO `+o.table+` (`+o.column+`, event_id)
		SELECT $1::uuid, e.id FROM unnest($3::uuid[], $4::timestamptz[]) AS read (id, updated_at)
		JOIN plotgres.chart_events e ON e.id = read.id JOIN plotgres.dashboards d ON d.id = $2
		WHERE e.updated_at = read.updated_at AND `+drawnOutside+`
			AND NOT EXISTS (SELECT FROM `+o.table+` known WHERE known.`+o.column+` = $1 AND known.event_id = e.id) FOR KEY SHARE OF e`,
		id, dashboardID, ids, times)
	if err != nil {
		return fmt.Errorf("choose the events for visitors: %w", err)
	}
	var count int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+o.table+" WHERE "+o.column+" = $1", id).Scan(&count); err != nil {
		return fmt.Errorf("count the events for visitors: %w", err)
	}
	if count != len(ids) {
		return errChanged
	}
	return nil
}

// owner is the table of the links or embeds.
func (o Outside) owner() string {
	if o == Embeds {
		return "plotgres.embeds"
	}
	return "plotgres.share_links"
}

// Of returns what each of these links or embeds shows now, by its identifier. Those without events are missing.
func (o Outside) Of(ctx context.Context, tx pgx.Tx, ids ...string) (map[string][]Chosen, error) {
	rows, _ := tx.Query(ctx, "SELECT o.id::text, e.id::text, "+shownColumns+" FROM "+o.table+" c JOIN "+o.owner()+" o ON o.id = c."+o.column+`
		JOIN plotgres.dashboards d ON d.id = o.dashboard_id JOIN plotgres.chart_events e ON e.id = c.event_id
		WHERE o.id = ANY ($1::uuid[]) AND `+drawnOutside+latestFirst, ids)
	found := map[string][]Chosen{}
	_, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (struct{}, error) {
		var (
			id  string
			one Chosen
		)
		err := row.Scan(append([]any{&id, &one.ID}, one.fields(&pgDay{&one.Day})...)...)
		found[id] = append(found[id], one)
		return struct{}{}, err
	})
	if err != nil {
		return nil, fmt.Errorf("find the events for visitors: %w", err)
	}
	return found, nil
}

// ForVisitor returns the events that the link, or the embed, of a visitor shows. They have no identifier and no author.
// Events from questions are never there. A moment is what a clock showed in the time zone of the connection whose card
// has the events, because visitors do not learn which time zone that is. If it is not known here, moments are left out:
// they would be at a wrong place.
func ForVisitor(ctx context.Context, tx pgx.Tx, link server.Link) (in func(timeZone string) []Shown, err error) {
	if link.ID == "" { // It is one that somebody only thinks of, to know what a change does to visitors.
		return func(string) []Shown { return nil }, nil
	}
	where := Links
	if link.Signed != nil {
		where = Embeds
	}
	chosen, err := where.Of(ctx, tx, link.ID)
	return func(timeZone string) []Shown {
		zone, err := time.LoadLocation(timeZone)
		var found []Shown
		for _, one := range chosen[link.ID] {
			if one.At != nil {
				if err != nil {
					continue
				}
				local := one.At.In(zone).Format(localFormat)
				one.At, one.Local = nil, &local
			}
			found = append(found, one.Shown)
		}
		return found
	}, err
}
