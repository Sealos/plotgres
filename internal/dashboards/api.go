package dashboards

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// View is a dashboard for programs, as one user sees it.
type View struct {
	Summary
	Filters []ViewFilter
	// Tabs are the names, in their order.
	Tabs  []string
	Cards []ViewCard
}

// ViewFilter is a filter that the user may know of.
type ViewFilter = filter

// ViewCard is a card. Without a question and a body, the user may not see it or its question is gone.
type ViewCard struct {
	ID       string
	Kind     string
	Status   string
	Title    string
	Body     string
	Format   Format // of a text
	Tab      string // its name, or empty
	Question *questions.Question
	// Parameters has the name of the filter for each parameter that has one.
	Parameters map[string]string
	Place      Place
}

// Get returns a dashboard as the user who sent the request may see it. The identifier is canonical, see
// access.ParseID, here and below.
func (s *Service) Get(r *http.Request, id string) (View, error) {
	var found body
	err := store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) {
		found, err = open(r.Context(), tx, server.CurrentUser(r.Context()), id)
		return err
	})
	return found.view(), err
}

func (b body) view() View {
	v := View{Summary: b.Summary}
	for _, f := range b.Filters {
		v.Filters = append(v.Filters, f.filter)
	}
	for _, t := range b.Tabs {
		v.Tabs = append(v.Tabs, t.Name)
	}
	for _, c := range b.Cards {
		card := ViewCard{Tab: nameOfTab(b.Tabs, c.TabID), ID: c.ID, Kind: string(c.Kind), Status: string(c.Status), Title: textOf(c.Title), Body: textOf(c.Body), Question: c.Question,
			Parameters: map[string]string{}, Place: c.place}
		if c.Format != nil {
			card.Format = *c.Format
		}
		for _, m := range c.Mappings {
			card.Parameters[m.Parameter] = m.Filter
		}
		v.Cards = append(v.Cards, card)
	}
	return v
}

// FilterDraft is a filter that a program adds, or that takes the place of the one with its name. ID is ignored. Without a
// list of values, the one from before stays, see parameters.Choices.Instead.
type FilterDraft = filter

// Size is how large a card is. Place says exactly where it is, in the place of the other two.
type Size struct {
	Width  Width
	Height Height
	Place  *Place
}

func (s Size) check() error {
	if s.Place != nil && (s.Width != "" || s.Height != "") {
		return invalidCard("A card has either a place, or a width and a height.")
	}
	return errors.Join(s.Width.check(), s.Height.check())
}

// apply changes the size of a card. One that would go beyond the edge moves to the left.
func (s Size) apply(p *place) {
	if s.Place != nil {
		*p = *s.Place
		return
	}
	if s.Width != "" {
		p.Width = columnsOf[s.Width]
		p.X = min(p.X, gridColumns-p.Width)
	}
	if s.Height != "" {
		p.Height = rowsOf[s.Height]
	}
}

func (s Size) isSet() bool { return s != Size{} }

// CardDraft is a new card. It shows a question or a text.
type CardDraft struct {
	QuestionID *string
	Text       *string
	Format     *Format // of a text, Markdown if it is nil
	Title      string
	Tab        string // its name, or empty for the first one
	Size       Size
	// Parameters has the name of the filter that gives a parameter of the question its value.
	Parameters map[string]string
}

// CardEdit is what changes about a card. What is nil stays.
type CardEdit struct {
	ID         string
	Title      *string
	Text       *string
	Format     *Format
	Tab        *string // It comes below the other cards there.
	Size       Size
	Parameters *map[string]string
}

// Draft is a new dashboard.
type Draft struct {
	Name           string
	Description    string
	RefreshSeconds *int
	Filters        []FilterDraft
	Tabs           []string
	Cards          []CardDraft
	// FolderID has to be there, and can be library.Personal.
	FolderID string
	Tags     []string
	// Whole is whether it has everything that people save, so that Put takes over also the tags, HideEvents, what clicks do
	// and the exact places. Otherwise HideEvents is ignored.
	Whole      bool
	HideEvents bool
}

// Edit is what changes about a dashboard. What is nil stays.
type Edit struct {
	// Version is the one that was read before.
	Version     int
	Name        *string
	Description *string
	Tags        *[]string
	// RefreshSeconds is 0 for a dashboard that does not refresh itself.
	RefreshSeconds *int

	SetFilters    []FilterDraft
	RemoveFilters []string

	// RenameTabs has the new names by the old ones. Tabs are all of them after that, in their order. One that is gone
	// must have no cards, unless all are gone.
	RenameTabs map[string]string
	Tabs       *[]string

	AddCards    []CardDraft
	ChangeCards []CardEdit
	RemoveCards []string
	// Order has identifiers of cards. All cards get new places then: these come first, and then the others as they were.
	Order []string
}

// onlyTags reports whether nobody who looks at the dashboard notices.
func (e Edit) onlyTags() bool {
	return e.Name == nil && e.Description == nil && e.RefreshSeconds == nil && e.Tabs == nil && len(e.RenameTabs)+len(e.SetFilters)+len(e.RemoveFilters)+len(e.AddCards)+len(e.ChangeCards)+len(e.RemoveCards)+len(e.Order) == 0
}

// checkFilters also makes sure that a token which cannot ask the database anything does not get at the values of a
// column through a list.
func checkFilters(ctx context.Context, filters []FilterDraft) error {
	for _, f := range filters {
		if f.Choices != nil && f.Choices.From == parameters.FromColumn {
			if err := server.RequireScope(ctx, server.ScopeRunSQL); err != nil {
				return err
			}
		}
	}
	return nil
}

func mappingsOf(filters map[string]string) *[]mapping {
	mappings := []mapping{}
	for _, parameter := range slices.Sorted(maps.Keys(filters)) {
		mappings = append(mappings, mapping{parameter, filters[parameter]})
	}
	return &mappings
}

// Create saves a dashboard for the person who sent the request.
func (s *Service) Create(r *http.Request, d Draft) (View, error) {
	if server.CurrentUser(r.Context()).IsService() {
		return View{}, server.ErrPersonRequired("A dashboard")
	}
	if err := checkFilters(r.Context(), d.Filters); err != nil {
		return View{}, err
	}
	if d.FolderID == "" {
		return View{}, library.ErrNoPlace
	}
	filters := slices.Clone(d.Filters)
	for i := range filters {
		filters[i].ID, filters[i].Choices = "", filters[i].Choices.Instead(nil)
	}
	in := input{Name: d.Name, Description: d.Description, RefreshSeconds: d.RefreshSeconds, Filters: &filters, FolderID: d.FolderID, Tags: &d.Tags, tabs: make([]tab, len(d.Tabs))}
	for i, name := range d.Tabs {
		in.tabs[i].Name = strings.TrimSpace(name)
	}
	in.Tabs = &in.tabs
	saved, err := s.store(r, true, in, "dashboard created", func(ctx context.Context, tx pgx.Tx, in *input) (string, error) {
		if err := in.add(ctx, tx, d.Cards); err != nil {
			return "", err
		}
		if err := in.validate(); err != nil {
			return "", err
		}
		return insert(ctx, tx, in)
	})
	return saved.view(), err
}

// Change edits a dashboard. What the person cannot see stays as it is, and is moved at most.
func (s *Service) Change(r *http.Request, id string, e Edit) (View, error) {
	if err := checkFilters(r.Context(), e.SetFilters); err != nil {
		return View{}, err
	}
	saved, err := s.store(r, false, input{}, "dashboard updated", func(ctx context.Context, tx pgx.Tx, in *input) (string, error) {
		if err := lockVersion(ctx, tx, id, e.Version); err != nil {
			return "", err
		}
		before, err := open(ctx, tx, server.CurrentUser(ctx), id)
		if err != nil {
			return "", err
		}
		*in = input{Name: before.Name, Description: before.Description, RefreshSeconds: before.RefreshSeconds, HideEvents: before.HideEvents, Tags: e.Tags}
		if err := e.apply(ctx, tx, in, before); err != nil {
			return "", err
		}
		if err := in.validate(); err != nil {
			return "", err
		}
		if !e.onlyTags() {
			if err := library.KeepInside(ctx, tx, library.Dashboard, id); err != nil {
				return "", err
			}
		}
		return id, s.replace(ctx, tx, id, in)
	})
	return saved.view(), err
}

// apply makes the input that the editor of the web app would send for this change.
func (e Edit) apply(ctx context.Context, tx pgx.Tx, in *input, before body) error {
	if e.Name != nil {
		in.Name = *e.Name
	}
	if e.Description != nil {
		in.Description = *e.Description
	}
	if e.RefreshSeconds != nil {
		in.RefreshSeconds = e.RefreshSeconds
		if *e.RefreshSeconds == 0 {
			in.RefreshSeconds = nil
		}
	}
	for _, c := range before.Cards {
		in.Cards = append(in.Cards, cardInput{ID: &c.ID, place: c.place})
	}
	if err := e.applyTabs(in, before); err != nil {
		return err
	}
	if err := e.applyFilters(in, before); err != nil {
		return err
	}
	if err := e.applyCards(in, before); err != nil {
		return err
	}
	if err := in.checkTabs(); err != nil {
		return err
	}
	return in.add(ctx, tx, e.AddCards)
}

func (e Edit) applyFilters(in *input, before body) error {
	if len(e.SetFilters)+len(e.RemoveFilters) == 0 {
		return nil
	}
	next := []filter{}
	for _, f := range before.Filters {
		in.KnownFilters = append(in.KnownFilters, f.ID)
		next = append(next, f.filter)
	}
	at := func(name string) int { return slices.IndexFunc(next, func(f filter) bool { return f.Name == name }) }
	for _, name := range e.RemoveFilters {
		i := at(name)
		if i < 0 {
			return invalidFilter("There is no filter named %.63q.", name)
		}
		next = slices.Delete(next, i, i+1)
	}
	for _, f := range e.SetFilters {
		var before *parameters.Choices
		f.ID = ""
		i := at(f.Name)
		if i >= 0 {
			f.ID, before = next[i].ID, next[i].Choices
		}
		if f.Choices = f.Choices.Instead(before); i >= 0 {
			next[i] = f
		} else {
			next = append(next, f)
		}
	}
	in.Filters = &next
	return nil
}

func (e Edit) applyCards(in *input, before body) error {
	if len(e.Order) > 0 && slices.ContainsFunc(e.ChangeCards, func(c CardEdit) bool { return c.Size.Place != nil }) {
		return invalidCard("A new order gives all cards new places, so no card can have a place at the same time. Leave out the place or the order.")
	}
	find := func(given string) (int, error) {
		id, err := access.ParseID(given)
		i := slices.IndexFunc(in.Cards, func(c cardInput) bool { return *c.ID == id })
		if err != nil || i < 0 {
			return 0, errUnknownCard
		}
		return i, nil
	}
	resized := map[string]bool{}
	for _, change := range e.ChangeCards {
		i, err := find(change.ID)
		if err != nil {
			return err
		}
		if err := change.Size.check(); err != nil {
			return err
		}
		c := &in.Cards[i]
		if (change.Title != nil || change.Parameters != nil) && slices.ContainsFunc(before.Cards, func(b cardBody) bool { return b.ID == *c.ID && b.Status != statusReady }) {
			return invalidCard("You cannot see what this card has, so you can only move it, change its size or remove it.")
		}
		if change.Tab != nil {
			name, err := in.knownTab(*change.Tab)
			if err != nil {
				return err
			}
			if textOf(name) != textOf(c.Tab) {
				c.Y, c.Tab = bottom(in.onTab(name)), name
				resized[*c.ID] = true
			}
		}
		if change.Size.isSet() {
			resized[*c.ID] = true
			change.Size.apply(&c.place)
		}
		if change.Title != nil {
			c.Title = change.Title
		}
		if change.Text != nil {
			c.Body = change.Text
		}
		c.Format = change.Format
		if change.Parameters != nil {
			c.Mappings = mappingsOf(*change.Parameters)
		}
	}
	for _, id := range e.RemoveCards {
		i, err := find(id)
		if err != nil {
			return err
		}
		in.Cards = slices.Delete(in.Cards, i, i+1)
	}
	if len(e.Order) > 0 {
		ordered := []cardInput{}
		for _, id := range e.Order {
			i, err := find(id) // One that is there twice is gone the second time.
			if err != nil {
				return err
			}
			ordered = append(ordered, in.Cards[i])
			in.Cards = slices.Delete(in.Cards, i, i+1)
		}
		in.Cards = append(ordered, in.Cards...)
		for _, page := range in.pages() {
			flow(page, 0)
		}
		return nil
	}
	if len(resized)+len(e.RemoveCards) > 0 {
		first := map[*place]bool{}
		for i := range in.Cards {
			first[&in.Cards[i].place] = resized[*in.Cards[i].ID]
		}
		for _, page := range in.pages() {
			compact(page, func(p *place) bool { return first[p] })
		}
	}
	return nil
}

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }

// add appends new cards. Those without a place come below everything else on their tab.
func (in *input) add(ctx context.Context, tx pgx.Tx, drafts []CardDraft) error {
	if len(in.Cards)+len(drafts) > maxCards {
		return validateCards(make([]cardInput, maxCards+1))
	}
	types, err := chartTypes(ctx, tx, drafts)
	if err != nil {
		return err
	}
	first, ends := len(in.Cards), map[string]int{}
	for _, d := range drafts {
		if err := d.Size.check(); err != nil {
			return err
		}
		c := cardInput{Kind: textCard, Title: &d.Title, Body: d.Text, Format: d.Format}
		if c.Tab, err = in.knownTab(d.Tab); err != nil {
			return err
		}
		if _, known := ends[textOf(c.Tab)]; !known {
			ends[textOf(c.Tab)] = bottom(in.onTab(c.Tab))
		}
		c.Width, c.Height = sizeOfText(textOf(d.Text))
		if d.QuestionID != nil {
			c.Kind, c.QuestionID = questionCard, d.QuestionID
			c.Width, c.Height = sizeOfQuestion(types[*d.QuestionID])
			c.Mappings = mappingsOf(d.Parameters)
		} else if len(d.Parameters) > 0 {
			return invalidCard("Only a question can have filters.")
		}
		d.Size.apply(&c.place)
		in.Cards = append(in.Cards, c)
	}
	flowing, placed := map[string][]*place{}, map[*place]bool{}
	for i := range drafts {
		c := &in.Cards[first+i]
		name := textOf(c.Tab)
		if drafts[i].Size.Place == nil {
			flowing[name] = append(flowing[name], &c.place)
		} else {
			placed[&c.place] = true
			ends[name] = max(ends[name], c.Y+c.Height)
		}
	}
	for name, cards := range flowing {
		flow(cards, ends[name])
	}
	for _, page := range in.pages() {
		if slices.ContainsFunc(page, func(p *place) bool { return placed[p] }) { // They can cover others.
			compact(page, func(p *place) bool { return placed[p] })
		}
	}
	return nil
}

// chartTypes returns how the questions of new cards are drawn, by the identifiers as they were given. What is wrong
// with one is found when its card is written.
func chartTypes(ctx context.Context, tx pgx.Tx, drafts []CardDraft) (map[string]questions.ChartType, error) {
	ids := map[string]string{}
	for _, d := range drafts {
		if d.QuestionID != nil {
			if id, err := access.ParseID(*d.QuestionID); err == nil {
				ids[*d.QuestionID] = id
			}
		}
	}
	found, err := questions.Find(ctx, tx, slices.Collect(maps.Values(ids))...)
	types := map[string]questions.ChartType{}
	for given, id := range ids {
		types[given] = found[id].Visualization.Type
	}
	return types, err
}

// lockVersion locks a dashboard that the user may change. The lock on the row also protects the cards,
// which only change with it.
func lockVersion(ctx context.Context, tx pgx.Tx, id string, expected int) error {
	var version int
	err := tx.QueryRow(ctx, "SELECT version FROM plotgres.dashboards WHERE id = $1 FOR UPDATE", id).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return access.ErrNotFound
	}
	if err == nil {
		err = library.RequireDashboard(ctx, tx, server.CurrentUser(ctx), id)
	}
	if err != nil {
		return err
	}
	if version != expected {
		return ErrVersionConflict
	}
	return nil
}

// PlacedCard is a card of a dashboard that is described completely. ID is that of the card that it already is, or empty.
type PlacedCard struct {
	ID string
	CardDraft
	// Click is what a click does, or nil for what every card does to begin with. It is only for a draft that is Whole.
	Click *Click
	// KeepsClick leaves what a click does as it is, and KeepsFilters also which filters act on the card.
	KeepsClick, KeepsFilters bool
}

// Click and ClickValue are what a click on a part of a card does.
type (
	Click      = click
	ClickValue = clickValue
)

// Clean gives a draft the form in which it is saved, and says what is wrong with it as far as that can be known without the
// questions.
func (d *Draft) Clean(cards []PlacedCard) error {
	filters, tabs := slices.Clone(d.Filters), make([]tab, len(d.Tabs))
	for i, name := range d.Tabs {
		tabs[i].Name = strings.TrimSpace(name)
	}
	in := input{Name: d.Name, Description: d.Description, RefreshSeconds: d.RefreshSeconds, Filters: &filters, Tabs: &tabs, Tags: &d.Tags, tabs: tabs}
	for i, c := range cards {
		if c.Size.Place == nil {
			return invalidCard("Each card needs a place.")
		}
		if _, err := in.knownTab(c.Tab); err != nil {
			return err
		}
		if c.Text != nil && len(c.Parameters) > 0 {
			return invalidCard("Only a question can have filters.")
		}
		for _, name := range c.Parameters {
			if !slices.ContainsFunc(filters, func(f filter) bool { return f.Name == name }) {
				return invalidCard(fmt.Sprintf("Card %d names the filter %.63q, which this dashboard does not have.", i+1, name))
			}
		}
		in.Cards = append(in.Cards, cardInput{ID: nil, Kind: textCard, Title: &cards[i].Title, Body: new(string), Format: c.Format, place: *c.Size.Place})
		if c.Text != nil {
			in.Cards[i].Body = c.Text
		}
	}
	if err := in.validate(); err != nil {
		return err
	}
	d.Name, d.Tags = in.Name, *in.Tags
	for i, t := range tabs {
		d.Tabs[i] = t.Name
	}
	return nil
}

// Saved is what Put made.
type Saved struct {
	Summary
	// Cards has the identifiers of the cards in their order, and Filters those of the filters by their names.
	Cards   []string
	Filters map[string]string
}

// Put saves a complete dashboard within a larger change, for the person of the request. id is empty for a new one. The one
// with an id must still have this version, and keeps its folder and its owner. Unless the draft is Whole, it also keeps its
// tags, whether it hides events, and what clicks do. A tab that has the name of an earlier
// one stays the same, and so does a filter, see keepIdentity: known has those that are certain, by their names in the draft.
// Every card needs a place.
func (s *Service) Put(ctx context.Context, tx pgx.Tx, id string, version int, d Draft, cards []PlacedCard, known map[string]string) (saved Saved, err error) {
	filters := slices.Clone(d.Filters)
	in := input{Name: d.Name, Description: d.Description, RefreshSeconds: d.RefreshSeconds, Filters: &filters, FolderID: d.FolderID, Tags: &d.Tags, tabs: make([]tab, len(d.Tabs))}
	for i, name := range d.Tabs {
		in.tabs[i].Name = strings.TrimSpace(name)
	}
	in.Tabs = &in.tabs
	for _, c := range cards {
		next := cardInput{Kind: textCard, Title: &c.Title, Body: c.Text, Format: c.Format}
		if next.Tab, err = in.knownTab(c.Tab); err != nil {
			return Saved{}, err
		}
		if c.QuestionID != nil {
			next.Kind, next.QuestionID, next.Mappings = questionCard, c.QuestionID, mappingsOf(c.Parameters)
			if d.Whole {
				next.Click = &click{Kind: clickSteps}
			}
			if d.Whole && c.Click != nil {
				next.Click = c.Click
			} else if c.KeepsClick {
				next.Click = nil
			}
			if c.KeepsFilters {
				next.Mappings, next.Click = nil, nil
			}
		}
		if c.ID != "" {
			next.ID, next.QuestionID = &c.ID, nil // A card keeps its question.
		}
		if c.Size.Place == nil {
			return Saved{}, errors.New("a card has no place")
		}
		next.place = *c.Size.Place
		in.Cards = append(in.Cards, next)
	}
	if d.Whole {
		in.HideEvents = d.HideEvents
	} else {
		for _, page := range in.pages() {
			compact(page, func(*place) bool { return false })
		}
	}
	write := insert
	if id != "" {
		if err := lockVersion(ctx, tx, id, version); err != nil {
			return Saved{}, err
		}
	}
	if id != "" && !d.Whole {
		in.Tags = nil
		if err := tx.QueryRow(ctx, "SELECT hide_events FROM plotgres.dashboards WHERE id = $1", id).Scan(&in.HideEvents); err != nil {
			return Saved{}, fmt.Errorf("find the settings of a dashboard: %w", err)
		}
	}
	if id != "" {
		before, err := findFilters(ctx, tx, id)
		if err != nil {
			return Saved{}, err
		}
		for _, f := range before {
			in.KnownFilters = append(in.KnownFilters, f.ID)
		}
		actBefore, err := findActs(ctx, tx, id)
		if err != nil {
			return Saved{}, err
		}
		actNow := map[string]acts{}
		for _, c := range cards {
			for parameter, name := range c.Parameters {
				if actNow[name] == nil {
					actNow[name] = acts{}
				}
				actNow[name][[2]string{textOf(c.QuestionID), parameter}] = true
			}
		}
		keepIdentity(filters, before, known, actNow, actBefore)
		tabs, err := findTabs(ctx, tx, id)
		if err != nil {
			return Saved{}, err
		}
		for _, before := range tabs {
			if i := slices.IndexFunc(in.tabs, func(next tab) bool { return next.Name == before.Name }); i >= 0 {
				in.tabs[i].ID = before.ID
			}
		}
		write = func(ctx context.Context, tx pgx.Tx, in *input) (string, error) {
			return id, s.replace(ctx, tx, id, in)
		}
	}
	if err := in.validate(); err != nil {
		return Saved{}, err
	}
	b, cardIDs, err := put(ctx, tx, id == "", in, write)
	saved = Saved{b.Summary, cardIDs, map[string]string{}}
	for _, f := range b.Filters {
		saved.Filters[f.Name] = f.ID
	}
	return saved, err
}
