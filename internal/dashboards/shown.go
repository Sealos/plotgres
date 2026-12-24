package dashboards

import (
	"context"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
)

// Shown is a dashboard as one person may see it, for other packages.
type Shown struct {
	ID, Name string
	Version  int
	// FolderID and OwnerID say who may see it, see package library.
	FolderID, OwnerID string
	// Filters are those that do something for this person.
	Filters []ShownFilter
	Cards   []ShownCard // in reading order
}

// ShownFilter is a filter that acts on at least one card.
type ShownFilter struct {
	ID, Name string
	// Title is what people know it by.
	Title string
	// Default is nil if there is none.
	Default parameters.Value
	// Required is whether a card cannot run without a value.
	Required bool

	filter filter
}

// Check returns an APIError if a value does not fit the type of the filter.
func (f ShownFilter) Check(value parameters.Value) error { return f.filter.check(value) }

// Describe writes a value for people.
func (f ShownFilter) Describe(value parameters.Value) string {
	texts := make([]string, len(value))
	for i, text := range value {
		texts[i] = f.filter.Type.Describe(text)
	}
	return strings.Join(texts, ", ")
}

// IsWord reports whether a value is the word for a period, which means other days each day.
func (f ShownFilter) IsWord(value parameters.Value) bool {
	return len(value) == 1 && f.filter.Type.IsWord(value[0])
}

// ShownCard is a card. One that the person may not see has only its identifier.
type ShownCard struct {
	ID string
	// Hidden is whether the person may not see its question, and Deleted whether that is gone.
	Hidden, Deleted bool
	// Archived is whether its question is in the archive, for someone who could see it before.
	Archived bool
	// Title is that of the card, or else that of its question.
	Title string
	// Tab is the name of its tab, or empty.
	Tab string
	// Text is that of a card without a question, and Format how it is read.
	Text     string
	Format   Format
	Question *questions.Question
	// Filters are the names of those that act on it.
	Filters []string
}

// Show returns a dashboard as a person may see it, or access.ErrNotFound. tx must be a
// snapshot.
func Show(ctx context.Context, tx pgx.Tx, user server.User, id string) (Shown, error) {
	found, err := open(ctx, tx, user, id)
	if err != nil {
		return Shown{}, err
	}
	shown := Shown{ID: found.ID, Name: found.Name, Version: found.Version, FolderID: found.FolderID, OwnerID: found.Owner.ID}
	acting, required := map[string]bool{}, map[string]bool{}
	for _, c := range found.Cards { // They come in reading order.
		card := ShownCard{ID: c.ID, Hidden: c.Status == statusNoAccess, Deleted: c.Status == statusQuestionDeleted, Archived: c.Status == statusQuestionArchived, Text: textOf(c.Body), Question: c.Question}
		card.Tab = nameOfTab(found.Tabs, c.TabID)
		if c.Format != nil {
			card.Format = *c.Format
		}
		if c.Title != nil {
			card.Title = *c.Title
		}
		if c.Question != nil {
			if card.Title == "" {
				card.Title = c.Question.Name
			}
			for _, m := range c.Mappings {
				if !slices.Contains(card.Filters, m.Filter) {
					card.Filters = append(card.Filters, m.Filter)
				}
				acting[m.Filter] = true
				for _, p := range c.Question.Parameters {
					if p.Name == m.Parameter && p.Required && p.Default() == nil {
						required[m.Filter] = true
					}
				}
			}
		}
		shown.Cards = append(shown.Cards, card)
	}
	for _, f := range found.Filters {
		if acting[f.Name] {
			shown.Filters = append(shown.Filters, ShownFilter{f.ID, f.Name, f.title(), f.parameter().Default(), required[f.Name], f.filter})
		}
	}
	return shown, nil
}
