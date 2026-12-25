package dashboards

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

// Whole is a dashboard with all that people save of it, for Put.
type Whole struct {
	Draft

	Version int
	Cards   []PlacedCard
	// Hides is whether there is something on it that the user may not know, so that it cannot be written again.
	Hides bool
	// Broken is whether it has something that does not work any more, such as a card whose question was deleted. That is
	// left out.
	Broken bool
}

// OpenWhole returns a dashboard for whoever may see it. tx is as for open.
func OpenWhole(ctx context.Context, tx pgx.Tx, user server.User, id string) (w Whole, err error) {
	b, err := open(ctx, tx, user, id)
	if err != nil {
		return w, err
	}
	stored, err := contentOf(ctx, tx, id)
	if err != nil {
		return w, err
	}
	w = Whole{Version: b.Version, Draft: Draft{Whole: true, Name: b.Name, Description: b.Description, RefreshSeconds: b.RefreshSeconds, HideEvents: b.HideEvents, FolderID: b.FolderID, Tags: b.Tags}}
	// If no card is hidden, a filter is missing only because the questions of all its cards were deleted.
	w.Broken = len(b.Filters) != len(stored.Filters)
	for _, f := range b.Filters {
		w.Hides = w.Hides || f.Locked || f.Choices != nil && f.Choices.Hidden
		w.Filters = append(w.Filters, f.filter)
	}
	for _, t := range b.Tabs {
		w.Tabs = append(w.Tabs, t.Name)
	}
	for i, c := range b.Cards {
		at := c.place
		next := PlacedCard{ID: c.ID, CardDraft: CardDraft{Text: c.Body, Format: c.Format, Title: textOf(c.Title), Tab: nameOfTab(b.Tabs, c.TabID), Size: Size{Place: &at}}}
		switch c.Status {
		case statusReady:
		case statusNoAccess:
			w.Hides = true
			continue
		case statusQuestionDeleted, statusQuestionArchived:
			w.Broken = true
			if c.Status == statusQuestionDeleted {
				continue
			}
			// It can come back from the archive, with what the card had. Whoever sees this could see it before.
			kept := stored.Cards[i]
			next.Title, next.QuestionID, next.Parameters = kept.Title, kept.QuestionID, map[string]string{}
			for parameter, filterID := range kept.Feeds {
				if f, ok := withID(stored.Filters, filterID); ok {
					next.Parameters[parameter] = f.Name
				}
			}
			next.KeepsFilters = true
			w.Cards = append(w.Cards, next)
			continue
		}
		if c.Question != nil {
			next.QuestionID = &c.Question.ID
			next.Parameters = map[string]string{}
			for _, m := range c.Mappings {
				next.Parameters[m.Parameter] = m.Filter
			}
		}
		if c.Click != nil {
			switch clicked := *c.Click; {
			case clicked.Hidden:
				w.Hides = true
			case clicked.Works || clicked.Archived || clicked.Kind == clickNone || clicked.Kind == clickRows:
				next.Click = &clicked
			default:
				w.Broken, next.KeepsClick = true, true
			}
		}
		w.Cards = append(w.Cards, next)
	}
	return w, nil
}

// FiltersOf returns the filters of a dashboard that the user may know, for a link or a click that sets them.
func FiltersOf(ctx context.Context, tx pgx.Tx, user server.User, id string) ([]ViewFilter, error) {
	b, err := open(ctx, tx, user, id)
	found := make([]ViewFilter, len(b.Filters))
	for i, f := range b.Filters {
		found[i] = f.filter
	}
	return found, err
}

// OfUser returns the dashboards that belong into the lists of a user.
func OfUser(ctx context.Context, tx pgx.Tx, user server.User) ([]Summary, error) {
	return selectSummaries(ctx, tx, library.Listed("d", "$1"), user.ID)
}

// NewClick returns a click of a kind, such as filter, without what it sets. An unknown kind is refused when it is saved.
func NewClick(kind string) Click { return click{Kind: clickKind(kind)} }
