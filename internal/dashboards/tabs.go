package dashboards

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

const maxTabs = 20

// tab is a page of a dashboard with cards of its own. A new one has no ID yet. Cards name it in a request by its name,
// as they name filters.
type tab struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func invalidTab(format string, args ...any) error {
	return server.Invalid("invalid_tab", fmt.Sprintf(format, args...))
}

func validateTabs(tabs []tab) error {
	if len(tabs) > maxTabs {
		return invalidTab("A dashboard can have at most %d tabs.", maxTabs)
	}
	names := map[string]bool{}
	for i := range tabs {
		t := &tabs[i]
		t.Name = strings.TrimSpace(t.Name)
		if err := server.CheckLine("tab", t.Name, 1, 100); err != nil {
			return err
		}
		if names[t.Name] {
			return invalidTab("There are two tabs named %s.", t.Name)
		}
		names[t.Name] = true
	}
	return nil
}

func findTabs(ctx context.Context, db access.DB, dashboardID string) ([]tab, error) {
	rows, _ := db.Query(ctx, "SELECT id::text, name FROM plotgres.dashboard_tabs WHERE dashboard_id = $1 ORDER BY position, id", dashboardID)
	tabs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[tab])
	if err != nil {
		return nil, fmt.Errorf("find tabs: %w", err)
	}
	return tabs, nil
}

// writeTabs makes the tabs of a dashboard the given ones, and returns them. Those that are gone stay until the cards
// have left them, see removeTabs. Without any given, they stay as they are. One whose ID the dashboard does not have is
// made anew, because somebody else removed it meanwhile. With keepIDs, which is for an earlier version, it gets back the
// identifier that it had here.
func writeTabs(ctx context.Context, tx pgx.Tx, dashboardID string, given *[]tab, keepIDs bool) ([]tab, error) {
	current, err := findTabs(ctx, tx, dashboardID)
	if err != nil || given == nil {
		return current, err
	}
	after, seen := slices.Clone(*given), map[string]bool{}
	for i := range after {
		t := &after[i]
		if seen[t.ID] || !keepIDs && !slices.ContainsFunc(current, func(known tab) bool { return known.ID == t.ID }) {
			if err := tx.QueryRow(ctx, "SELECT gen_random_uuid()::text").Scan(&t.ID); err != nil {
				return nil, fmt.Errorf("create a tab: %w", err)
			}
		}
		seen[t.ID] = true
		_, err := tx.Exec(ctx, `
			INSERT INTO plotgres.dashboard_tabs (id, dashboard_id, name, position) VALUES ($1, $2, $3, $4)
			ON CONFLICT (id) DO UPDATE SET name = excluded.name, position = excluded.position`, t.ID, dashboardID, t.Name, i+1)
		if err != nil {
			return nil, fmt.Errorf("write a tab: %w", err)
		}
	}
	return after, nil
}

// removeTabs deletes all tabs but these.
func removeTabs(ctx context.Context, tx pgx.Tx, dashboardID string, kept []tab) error {
	ids := make([]string, len(kept))
	for i, t := range kept {
		ids[i] = t.ID
	}
	if _, err := tx.Exec(ctx, "DELETE FROM plotgres.dashboard_tabs WHERE dashboard_id = $1 AND id <> ALL ($2::uuid[])", dashboardID, ids); err != nil {
		return fmt.Errorf("remove tabs: %w", err)
	}
	return nil
}

// tabOf returns the tab for a card, or nil if there are none. before is where it is now. A card that does not say it
// stays, or goes to the first tab if its own is gone, so that every card is on one.
func tabOf(in cardInput, before *string, tabs []tab) (*string, error) {
	if name := textOf(in.Tab); name != "" {
		i := slices.IndexFunc(tabs, func(t tab) bool { return t.Name == name })
		if i < 0 {
			return nil, invalidTab("A card is on the tab %.100q, which this dashboard does not have.", name)
		}
		return &tabs[i].ID, nil
	}
	if len(tabs) == 0 {
		return nil, nil //nolint:nilnil // This is no error.
	}
	if before != nil && slices.ContainsFunc(tabs, func(t tab) bool { return t.ID == *before }) {
		return before, nil
	}
	return &tabs[0].ID, nil
}

// nameOfTab is empty for a card that is on none.
func nameOfTab(tabs []tab, id *string) string {
	for _, t := range tabs {
		if id != nil && t.ID == *id {
			return t.Name
		}
	}
	return ""
}

// applyTabs renames, adds and removes tabs. A tab that is gone keeps its cards until checkTabs, so that the same change
// can move them.
func (e Edit) applyTabs(in *input, before body) error {
	tabs := slices.Clone(before.Tabs)
	for _, from := range sortedKeys(e.RenameTabs) {
		i := slices.IndexFunc(before.Tabs, func(t tab) bool { return t.Name == from })
		if i < 0 {
			return invalidTab("There is no tab named %.100q.", from)
		}
		tabs[i].Name = strings.TrimSpace(e.RenameTabs[from])
	}
	for i, c := range before.Cards {
		if name := nameOfTab(tabs, c.TabID); name != "" {
			in.Cards[i].Tab = &name
		}
	}
	if e.Tabs != nil {
		next := make([]tab, len(*e.Tabs))
		for i, name := range *e.Tabs {
			next[i].Name = strings.TrimSpace(name)
			if at := slices.IndexFunc(tabs, func(t tab) bool { return t.Name == next[i].Name }); at >= 0 {
				next[i].ID = tabs[at].ID
			}
		}
		switch {
		case len(next) == 0: // The cards of each tab come below those of the one before.
			y := 0
			for _, page := range in.pages() {
				end := bottom(page)
				for _, p := range page {
					p.Y += y
				}
				y += end
			}
			for i := range in.Cards {
				in.Cards[i].Tab = nil
			}
		case len(tabs) == 0:
			for i := range in.Cards {
				in.Cards[i].Tab = &next[0].Name
			}
		}
		tabs = next
	}
	if e.Tabs != nil || len(e.RenameTabs) > 0 {
		in.Tabs = &tabs
	}
	in.tabs = tabs
	return nil
}

// checkTabs refuses to remove a tab that still has cards.
func (in *input) checkTabs() error {
	for _, c := range in.Cards {
		if name := textOf(c.Tab); name != "" && !slices.ContainsFunc(in.tabs, func(t tab) bool { return t.Name == name }) {
			return invalidTab("The tab %.100q would be gone, but has cards. Move them to another tab with change_cards, or remove them.", name)
		}
	}
	return nil
}

// knownTab returns the name of a tab for a card that programs place, the first one if they do not say it.
func (in *input) knownTab(name string) (*string, error) {
	name = strings.TrimSpace(name)
	if name == "" && len(in.tabs) > 0 {
		return &in.tabs[0].Name, nil
	}
	if name == "" {
		return nil, nil //nolint:nilnil // This is no error.
	}
	if !slices.ContainsFunc(in.tabs, func(t tab) bool { return t.Name == name }) {
		return nil, invalidTab("There is no tab named %.100q.", name)
	}
	return &name, nil
}

// pages returns the places of the cards on each tab, in the order in which the tabs come up first. Only cards on the
// same tab can cover each other.
func (in *input) pages() [][]*place {
	var (
		pages [][]*place
		at    = map[string]int{}
	)
	for i := range in.Cards {
		name := textOf(in.Cards[i].Tab)
		if _, known := at[name]; !known {
			at[name] = len(pages)
			pages = append(pages, nil)
		}
		pages[at[name]] = append(pages[at[name]], &in.Cards[i].place)
	}
	return pages
}

// onTab returns the places of the cards on one tab.
func (in *input) onTab(name *string) []*place {
	var places []*place
	for i := range in.Cards {
		if textOf(in.Cards[i].Tab) == textOf(name) {
			places = append(places, &in.Cards[i].place)
		}
	}
	return places
}
