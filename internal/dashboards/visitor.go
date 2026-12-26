package dashboards

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/events"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
)

// minVisitorRefresh is how often the page of a visitor may load everything again.
const minVisitorRefresh = 60

// VisitorView is a dashboard, or one card of it, as everyone with a public link sees it. It has
// only what the page needs to draw it: every field here is public.
type VisitorView struct {
	// Name and Description are empty if the link is for one card.
	Name           string          `json:"name"`
	Description    string          `json:"description"`
	RefreshSeconds *int            `json:"refresh_seconds"`
	Version        int             `json:"version"`
	Filters        []visitorFilter `json:"filters"`
	// Tabs are those that show something. There are none if the link is for one card.
	Tabs  []visitorTab  `json:"tabs"`
	Cards []visitorCard `json:"cards"`
}

type visitorTab struct {
	// Key names the tab for this link only, as that of a card.
	Key  string `json:"key"`
	Name string `json:"name"`
}

// visitorFilter is a filter that does something on a card which is shown.
type visitorFilter struct {
	Name         string          `json:"name"`
	Label        string          `json:"label"`
	Type         parameters.Type `json:"type"`
	DefaultValue *string         `json:"default_value"`
	// Multiple and DefaultValues are those of a parameter.
	Multiple      bool     `json:"multiple,omitempty"`
	DefaultValues []string `json:"default_values,omitempty"`
	// Required is whether some card shows nothing without a value.
	Required bool `json:"required"`
	// Fixed is whether every card refuses all other values than the default, see fixed.go.
	Fixed bool `json:"fixed,omitempty"`
	// Choices are there if the link shows lists. It says nothing about where they come from.
	Choices *parameters.Choices `json:"choices,omitempty"`
}

type visitorCard struct {
	// Key names the card for this link only, see visitorKey.
	Key  string   `json:"key"`
	Kind cardKind `json:"kind"`
	// Tab is the key of its tab.
	Tab string `json:"tab,omitempty"`
	place
	Title         string                   `json:"title"`
	Body          string                   `json:"body,omitempty"`
	Format        Format                   `json:"format,omitempty"`
	Visualization *questions.Visualization `json:"visualization,omitempty"`
	// Filters are the names of those that act on it.
	Filters []string `json:"filters"`
	// OutdatedFilters are those of Filters with a mapping that does not fit any more, because the question changed. The card
	// still gets their values, and refuses them rather than show rows that are not filtered, see CardQuery.Values.
	OutdatedFilters []string `json:"outdated_filters,omitempty"`
	// Events are those that whoever made the link chose, if the card can show them.
	Events []events.Shown `json:"events,omitempty"`
	// Click is there if it sets filters that the visitor can change too.
	Click *visitorClick `json:"click,omitempty"`
}

// visitorKey stands for the identifier of a card, which would also be good for the rest of
// the API. Nobody can compute one from the other.
func visitorKey(link server.Link, cardID string) string { return keyFor("card", link, cardID) }

func keyFor(kind string, link server.Link, id string) string {
	hash := sha256.Sum256([]byte("plotgres " + kind + " " + link.ID + " " + id))
	return hex.EncodeToString(hash[:12])
}

// OpenForVisitor returns what the link, or the embed, of the current user shows, which must come from
// server.WithVisitor, or access.ErrLinkGone if that is nothing. Cards that the link cannot show
// are left out without a word. cardID is nil for the whole dashboard. tx must be a snapshot.
func OpenForVisitor(ctx context.Context, tx pgx.Tx, dashboardID string, cardID *string) (VisitorView, error) {
	visitor := server.CurrentUser(ctx)
	dashboard, err := open(ctx, tx, visitor, dashboardID)
	if err != nil {
		return VisitorView{}, err
	}
	view := VisitorView{Version: dashboard.Version, Filters: []visitorFilter{}, Tabs: []visitorTab{}, Cards: []visitorCard{}}
	if dashboard.RefreshSeconds != nil {
		seconds := max(*dashboard.RefreshSeconds, minVisitorRefresh)
		view.RefreshSeconds = &seconds
	}
	if cardID == nil {
		view.Name, view.Description = dashboard.Name, dashboard.Description
	}
	var (
		shown []cardBody
		// Of an embed only.
		unfiltered []Unfiltered
		whole      []filter
	)
	if signed := visitor.Link.Signed; signed != nil {
		if unfiltered, err = FindUnfiltered(ctx, tx, visitor, dashboardID, slices.Collect(maps.Keys(signed.Values))); err != nil {
			return VisitorView{}, err
		}
		if whole, err = findFilters(ctx, tx, dashboardID); err != nil {
			return VisitorView{}, err
		}
	}
	questionCards, shownQuestions := 0, 0
	for _, c := range dashboard.Cards {
		if cardID != nil && c.ID != *cardID {
			continue
		}
		if c.Kind == questionCard {
			questionCards++
		}
		if c.Status != statusReady {
			continue
		}
		if c.Question != nil {
			if slices.ContainsFunc(unfiltered, func(u Unfiltered) bool { return u.CardID == c.ID }) {
				continue
			}
			shownQuestions++
		}
		shown = append(shown, c)
	}
	// Without access to any of the data, the texts around it are not worth a link either.
	if len(shown) == 0 && cardID != nil || questionCards > 0 && shownQuestions == 0 {
		return VisitorView{}, access.ErrLinkGone
	}
	known, err := findLists(ctx, tx, dashboardID, shown)
	if err != nil {
		return VisitorView{}, err
	}
	fixed := known.fixed(*visitor.Link, shown...)
	for _, f := range dashboard.Filters {
		if visitor.Link.Signed != nil && !slices.Contains(visitor.Link.Signed.Open, f.ID) {
			continue
		}
		if acts, required := actsOn(f.filter, shown); acts {
			view.Filters = append(view.Filters, visitorFilter{Name: f.Name, Label: f.Label, Type: f.Type, DefaultValue: f.DefaultValue,
				Multiple: f.Multiple, DefaultValues: f.DefaultValues, Required: required && !fixed[f.Name], Fixed: fixed[f.Name]})
		}
	}
	if visitor.Link.ShowLists || visitor.Link.Signed != nil {
		for i := range view.Filters {
			at := slices.IndexFunc(dashboard.Filters, func(f filterBody) bool { return f.Name == view.Filters[i].Name })
			list := dashboard.Filters[at].Choices
			if list != nil && visitor.Link.Signed != nil {
				if stored, _ := withID(whole, dashboard.Filters[at].ID); stored.Choices == nil || !isNarrowed(stored.Choices, whole, visitor.Link.Signed) {
					continue
				}
			}
			if list != nil && !view.Filters[i].Fixed {
				// The names of other filters are nobody's business.
				view.Filters[i].Choices = list.Without(func(d parameters.Dependency) bool {
					return !slices.ContainsFunc(view.Filters, func(f visitorFilter) bool { return f.Name == d.On })
				})
			}
		}
	}
	closeGaps(shown)
	if cardID != nil {
		shown[0].X, shown[0].Width, shown[0].TabID = 0, gridColumns, nil
	}
	for _, t := range dashboard.Tabs {
		// One that is empty for them would tell that something was left out.
		if slices.ContainsFunc(shown, func(c cardBody) bool { return c.TabID != nil && *c.TabID == t.ID }) {
			view.Tabs = append(view.Tabs, visitorTab{keyFor("tab", *visitor.Link, t.ID), t.Name})
		}
	}
	var filtered []string
	for _, c := range shown {
		if len(c.Mappings) > 0 {
			filtered = append(filtered, c.Question.ID)
		}
	}
	used, err := questions.FindUsedParameters(ctx, tx, filtered...)
	if err != nil {
		return VisitorView{}, err
	}
	for _, c := range shown {
		view.Cards = append(view.Cards, forVisitor(*visitor.Link, c, view.Filters, used))
	}
	if !dashboard.HideEvents && slices.ContainsFunc(shown, showsEvents) {
		chosen, err := events.ForVisitor(ctx, tx, *visitor.Link)
		if err != nil {
			return VisitorView{}, err
		}
		for i, c := range shown {
			if showsEvents(c) {
				view.Cards[i].Events = chosen(c.Question.TimeZone)
			}
		}
	}
	return view, nil
}

// showsEvents reports whether a card can have lines for events. Only its result says whether it is about times.
func showsEvents(c cardBody) bool {
	return c.Question != nil && !c.Question.Visualization.HideEvents && c.Question.Visualization.Type.Kind().Axes
}

// ListForVisitor is FilterWithList for the visitor of the current user, by the name of the filter. It
// has to do something on what the link shows. It also returns the values that narrow the list: those that were given, and for
// an embed those that are signed.
func ListForVisitor(ctx context.Context, tx pgx.Tx, dashboardID string, cardID *string, name string, given FilterValues) (parameters.Parameter, []parameters.Parameter, parameters.Values, error) {
	visitor := server.CurrentUser(ctx)
	view, err := OpenForVisitor(ctx, tx, dashboardID, cardID)
	if err != nil {
		return parameters.Parameter{}, nil, nil, err
	}
	filters, err := findFilters(ctx, tx, dashboardID)
	if err != nil {
		return parameters.Parameter{}, nil, nil, err
	}
	if signed := visitor.Link.Signed; signed != nil {
		i := slices.IndexFunc(filters, func(f filter) bool { return f.Name == name })
		isShown := slices.ContainsFunc(view.Filters, func(f visitorFilter) bool { return f.Name == name })
		if i < 0 || !isShown || filters[i].Choices == nil || !isNarrowed(filters[i].Choices, filters, signed) {
			return parameters.Parameter{}, nil, nil, access.ErrNotFound
		}
		if given, err = signInto(given, filters, signed); err != nil {
			return parameters.Parameter{}, nil, nil, err
		}
		all := declared(filters)
		return all[i], all, given.Given(), nil
	}
	shown := slices.DeleteFunc(filters, func(f filter) bool {
		return !slices.ContainsFunc(view.Filters, func(other visitorFilter) bool { return other.Name == f.Name })
	})
	all := declared(shown)
	i := slices.IndexFunc(all, func(p parameters.Parameter) bool { return p.Name == name })
	if i < 0 || all[i].Choices == nil || !visitor.Link.ShowLists {
		return parameters.Parameter{}, nil, nil, access.ErrNotFound
	}
	return all[i], all, given.Given(), nil
}

// closeGaps moves cards up as far as they go, as the web app does while somebody arranges them.
// Otherwise a gap would tell that a card was left out.
func closeGaps(cards []cardBody) {
	pages := map[string][]*place{}
	for i := range cards {
		tab := textOf(cards[i].TabID)
		pages[tab] = append(pages[tab], &cards[i].place)
	}
	for _, page := range pages {
		compact(page, nil)
	}
}

// actsOn reports whether a filter gives one of these cards a value, and whether one of them
// needs it.
func actsOn(f filter, cards []cardBody) (acts, required bool) {
	for _, c := range cards {
		for _, m := range c.Mappings {
			if m.Filter != f.Name {
				continue
			}
			for _, p := range c.Question.Parameters {
				if p.Name == m.Parameter && f.feedsInto(p) {
					acts = true
					required = required || f.parameter().Default() == nil && p.Required && p.Default() == nil
				}
			}
		}
	}
	return acts, required
}

// forVisitor gets the parameters that the questions of the cards use, by their identifiers.
func forVisitor(link server.Link, c cardBody, filters []visitorFilter, used map[string][]parameters.Parameter) visitorCard {
	v := visitorCard{Key: visitorKey(link, c.ID), Kind: c.Kind, place: c.place, Title: *c.Title, Filters: []string{}}
	if c.Body != nil {
		v.Body = *c.Body
	}
	if c.Format != nil {
		v.Format = *c.Format
	}
	if c.TabID != nil {
		v.Tab = keyFor("tab", link, *c.TabID)
	}
	if c.Question == nil {
		return v
	}
	drawn := c.Question.Visualization.Drawn() // The names of other columns are nobody's business.
	drawn.HideEvents = false                  // Nor is that there are events which it hides. It just gets none.
	v.Visualization = &drawn
	if v.Title == "" {
		v.Title = c.Question.Name
	}
	for _, f := range filters {
		if slices.ContainsFunc(c.Mappings, func(m mapping) bool { return m.Filter == f.Name }) {
			v.Filters = append(v.Filters, f.Name)
			if slices.ContainsFunc(c.Mappings, func(m mapping) bool {
				return m.Filter == f.Name && !filter{Type: f.Type, Multiple: f.Multiple}.fits(m.Parameter, used[c.Question.ID])
			}) {
				v.OutdatedFilters = append(v.OutdatedFilters, f.Name)
			}
		}
	}
	v.Click = clickForVisitor(c, filters)
	return v
}

// CardForVisitor returns the identifier of the card that a link knows by this key, or
// access.ErrLinkGone. only is the card that the link is for, or nil for all of them.
func CardForVisitor(ctx context.Context, db access.DB, link server.Link, dashboardID string, only *string, key string) (string, error) {
	rows, _ := db.Query(ctx, "SELECT id::text FROM plotgres.cards WHERE dashboard_id = $1 AND ($2::uuid IS NULL OR id = $2)", dashboardID, only)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return "", fmt.Errorf("find the card of a public link: %w", err)
	}
	for _, id := range ids {
		if visitorKey(link, id) == key {
			return id, nil
		}
	}
	return "", access.ErrLinkGone
}

// FilterError is an error about what a person entered in the filters. It names nothing else
// than a filter that they see.
type FilterError struct{ *server.APIError }

// Unwrap returns the answer.
func (e FilterError) Unwrap() error { return e.APIError }

// AboutFilters makes an error about a list one that visitors may read too.
func AboutFilters(err error) error {
	if known := new(server.APIError); errors.As(err, &known) && known.Code == "value_not_listed" {
		return FilterError{known}
	}
	return err
}

// ValuesForVisitor is Values, whose errors are a FilterError if a visitor may read them.
func (c CardQuery) ValuesForVisitor(given FilterValues, declared []parameters.Parameter) (parameters.Values, error) {
	values, err := c.Values(given, declared)
	if known, ok := err.(*server.APIError); ok && known.Code != errCodeOutdatedFilter { //nolint:errorlint // Values does not wrap them.
		return nil, FilterError{known}
	}
	return values, err
}
