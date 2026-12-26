package files

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/events"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
)

// errLater is for a link to a dashboard that this run has not written yet. It is set at the end.
var errLater = errors.New("the target is written later")

func (a *applying) applyLibrary(ctx context.Context) error {
	if err := library.LockFolders(ctx, a.tx); err != nil {
		return err
	}
	var err error
	if a.usable, err = a.connections(ctx); err != nil {
		return err
	}
	if err := a.applyFolders(ctx); err != nil {
		return err
	}
	asked, boards := map[string]*change{}, map[string]*change{}
	for _, kind := range []Kind{Question, Dashboard} {
		for _, w := range a.files.of(kind) {
			c, err := a.compare(ctx, w)
			if err != nil {
				return err
			}
			if c.Action != update || c.Problem != "" {
				continue
			}
			if kind == Question {
				asked[c.local] = c
			} else {
				boards[c.local] = c
			}
		}
	}
	look, err := a.watch(ctx, boards, asked)
	if err != nil {
		return err
	}
	later := []*wanted{}
	for _, w := range append(a.orderOfQuestions(), a.files.of(Dashboard)...) {
		c := a.changes[w]
		if c.Action == stays {
			continue
		}
		isLater := false
		if err := a.try(ctx, c, func() (err error) { isLater, err = a.save(ctx, w, c, false); return err }); err != nil {
			return err
		}
		if c.Problem == "" {
			a.written[string(w.kind)+" "+w.key()] = true
		}
		if isLater && c.Problem == "" {
			later = append(later, w)
		}
	}
	for _, w := range later {
		c := a.changes[w]
		if err := a.try(ctx, c, func() error { _, err := a.save(ctx, w, c, true); return err }); err != nil {
			return err
		}
	}
	if err := a.settle(ctx); err != nil {
		return err
	}
	if err := look(); err != nil {
		return err
	}
	return a.applyEvents(ctx)
}

func (a *applying) applyFolders(ctx context.Context) error {
	all, err := library.AllFolders(ctx, a.tx)
	if err != nil {
		return err
	}
	here := map[string]library.Folder{}
	for _, f := range all {
		here[f.ID] = f
	}
	state := map[string]bool{} // whether it is done, for those that were begun
	var visit func(w *wanted) error
	visit = func(w *wanted) error {
		if _, begun := state[w.key()]; begun {
			return nil
		}
		state[w.key()] = false
		f := w.content.(*folderFile) //nolint:forcetypeassert // The kind says it.
		parentWanted := a.files.items[Folder][f.Parent]
		if parentWanted != nil {
			if err := visit(parentWanted); err != nil {
				return err
			}
		}
		parent, parentErr := library.Top, error(nil)
		if f.Parent != "" {
			if parent, parentErr = a.folder(f.Parent); parentWanted != nil && !state[f.Parent] {
				parentErr = wrongf("the folder %s is inside itself", f.ID)
			}
		}
		c, err := a.begin(w, func(id string) (bool, error) { _, ok := here[id]; return ok && id != library.Top, nil }, func() (string, error) {
			if parentErr != nil {
				return "", nil
			}
			id, err := library.SameFolder(ctx, a.tx, f.Name, parent)
			if _, wasThere := here[id]; !wasThere {
				id = "" // Another file has just made it, so saving this one says that the name is taken.
			}
			return id, err
		})
		if err != nil {
			return err
		}
		if c.local != "" {
			now := a.folderOf(here[c.local])
			now.ID = f.ID
			if c.against(now, f); len(c.Fields) > 0 {
				c.Action = update
			}
		}
		err = a.try(ctx, c, func() error {
			if parentErr != nil {
				return parentErr
			}
			id := c.local
			if c.Action != unchanged {
				lost, err := a.visitorsLose(ctx, func() (err error) { id, err = library.PutFolder(ctx, a.tx, c.local, f.Name, parent); return err })
				if err != nil {
					return err
				}
				c.Outside = append(c.Outside, lost...)
			}
			return a.remember(ctx, w, id, nil)
		})
		state[w.key()] = true
		return err
	}
	for _, w := range a.files.of(Folder) {
		if err := visit(w); err != nil {
			return err
		}
	}
	return nil
}

// visitorsLose runs a change of places, and returns which events people outside do not see after it.
func (a *applying) visitorsLose(ctx context.Context, f func() error) ([]string, error) {
	before, err := library.EventsOf(ctx, a.tx, "true")
	if err != nil {
		return nil, err
	}
	if err := f(); err != nil || len(before) == 0 {
		return nil, err
	}
	after, err := library.EventsOf(ctx, a.tx, "true")
	lost := []string{}
	for _, e := range before {
		if !slices.ContainsFunc(after, func(other library.VisitorEvent) bool { return other.ID == e.ID }) {
			lost = append(lost, fmt.Sprintf("People outside do not see the event %s any more.", e.Name))
		}
	}
	return lost, err
}

// folder returns the identifier here for what a file calls a folder.
func (a *applying) folder(ref string) (string, error) {
	if ref == "" {
		return library.Top, nil
	}
	if w := a.files.items[Folder][ref]; w != nil {
		if id, ok := a.here[Folder][ref]; ok && a.changes[w] != nil && a.changes[w].Problem == "" {
			return id, nil
		}
		return "", wrongf("it needs the folder %s, which could not be saved", ref)
	}
	if k := a.known[Folder][ref]; k.id != nil {
		return *k.id, nil
	}
	if id, err := access.ParseID(ref); err == nil {
		return id, nil // Whoever saves into it says whether there is one.
	}
	return "", wrongf("there is no folder %s in the files or here", ref)
}

// connection returns the identifier here for what a file calls a connection: its id, or the name of one here.
func (a *applying) connection(ref string) (string, error) {
	if id, ok := a.here[Connection][ref]; ok && a.usable[id] != "" {
		return id, nil
	}
	if k := a.known[Connection][ref]; k.id != nil && a.usable[*k.id] != "" {
		return *k.id, nil
	}
	if id, err := access.ParseID(ref); err == nil && a.usable[id] != "" {
		return id, nil
	}
	name := ref
	if w := a.files.items[Connection][ref]; w != nil {
		name = w.title()
	}
	found := []string{}
	for id, usable := range a.usable {
		if strings.EqualFold(usable, name) {
			found = append(found, id)
		}
	}
	switch len(found) {
	case 0:
		return "", wrongf("there is no connection %s that you can use", name)
	case 1:
		return found[0], nil
	}
	return "", wrongf("there are several connections with the name %s. Write the id of one of them", name)
}

// item returns the identifier here for what a file calls a question or a dashboard.
func (a *applying) item(ctx context.Context, kind Kind, ref string) (string, error) {
	if w := a.files.items[kind][ref]; w != nil {
		c := a.changes[w]
		if id, ok := a.here[kind][ref]; ok && c.Problem == "" {
			return id, nil
		}
		if c != nil && c.Problem == "" && kind == Dashboard {
			return "", errLater
		}
		return "", wrongf("it needs the %s %s, which could not be saved", kind, ref)
	}
	id := ""
	if k := a.known[kind][ref]; k.id != nil {
		id = *k.id
	} else if own, err := access.ParseID(ref); err == nil {
		id = own
	}
	if id != "" {
		at, err := a.look(ctx, kind, id)
		if err != nil {
			return "", err
		}
		if at != absent {
			return id, nil
		}
	}
	return "", wrongf("there is no %s %s in the files or here", kind, ref)
}

// compare says what a run does with a question or a dashboard.
func (a *applying) compare(ctx context.Context, w *wanted) (*change, error) {
	at := absent
	c, err := a.begin(w, func(id string) (_ bool, err error) { at, err = a.look(ctx, w.kind, id); return at != absent, err }, nil)
	if err != nil {
		return nil, err
	}
	switch at {
	case absent:
		return c, nil
	case archived:
		c.Action = stays
		c.note("It is in the archive here, and stays there. Restore it in Plotgres, or remove the file.")
	case personal:
		c.Action = stays
		c.note("It is in your personal folder here, and stays there. Move it to a folder of the team in Plotgres, or remove the file.")
	case closed:
		c.Problem = "You may not change this question. That needs more access to its connection."
	case there, sent: // Programs send only events.
	}
	if c.Problem != "" || c.Action == stays {
		return c, nil
	}
	k := a.known[w.kind][w.key()]
	a.outside[w.kind][c.local] = w.key() // Also for what files get now.
	now, version, waiting, err := a.current(ctx, w.kind, c.local)
	if err != nil {
		if said := wrong(""); errors.As(err, &said) {
			c.Problem = sentence(said)
			return c, nil
		}
		return nil, err
	}
	c.version = version
	if f, ok := w.content.(*questionFile); ok {
		if id, err := a.connection(f.Connection); err == nil {
			f.Connection = a.outsideOf(Connection, id) // The file can have its name.
		}
		if (f.SQL != nil) != (now.(*questionFile).SQL != nil) { //nolint:forcetypeassert // Of the same kind.
			c.Problem = "A question written in SQL cannot become one of the query builder, or the other way round. Give the new one another id."
			return c, nil
		}
	}
	// What was written in another form than it is stored is the same as long as neither of them changed.
	if c.Fields = differing(now, w.content); len(c.Fields) > 0 && slices.Equal(k.hash, bothOf(w, now, waiting)) {
		c.Fields = []string{}
	}
	if len(c.Fields) > 0 {
		c.Action = update
		c.ChangedHere = k.version != nil && *k.version != c.version
	}
	return c, nil
}

// bothOf is the fingerprint of a file and of what it became. waiting are the cards that do not follow the file yet.
func bothOf(w *wanted, now content, waiting []string) []byte {
	return hashOf(string(write(w.content)), string(write(now)), waiting)
}

// current returns a question or a dashboard as a file would have it, its version, and the cards whose question is in the archive.
func (a *applying) current(ctx context.Context, kind Kind, id string) (now content, version int, waiting []string, err error) {
	if kind == Question {
		q, err := questions.OpenWhole(ctx, a.tx, a.user, id)
		if err != nil {
			return nil, 0, nil, err
		}
		return a.questionOf(q), q.Version, nil, nil
	}
	d, err := dashboards.OpenWhole(ctx, a.tx, a.user, id)
	if err != nil {
		return nil, 0, nil, err
	}
	if d.Hides {
		return nil, 0, nil, wrong("it has something here that you cannot see, which this would remove. Someone with access to all of it has to apply the files")
	}
	for _, c := range d.Cards {
		if c.KeepsFilters {
			waiting = append(waiting, c.ID)
		}
	}
	slices.Sort(waiting)
	return a.dashboardOf(id, d), d.Version, waiting, nil
}

// settle remembers what the files became, once all of them are written.
func (a *applying) settle(ctx context.Context) error {
	for _, w := range append(a.files.of(Question), a.files.of(Dashboard)...) {
		c := a.changes[w]
		if c.Problem != "" || c.Action != create && c.Action != update {
			continue
		}
		now, _, waiting, err := a.current(ctx, w.kind, a.here[w.kind][w.key()])
		if err != nil {
			return err
		}
		if _, err := a.tx.Exec(ctx, "UPDATE plotgres.imported_items SET content_hash = $4 WHERE source_id = $1 AND kind = $2 AND external_id = $3", a.sourceID, w.kind, w.key(), bothOf(w, now, waiting)); err != nil {
			return fmt.Errorf("remember what a file became: %w", err)
		}
	}
	return nil
}

// orderOfQuestions puts each one after those that it reads, or whose rows are its lists of values.
func (a *applying) orderOfQuestions() []*wanted {
	order, state := []*wanted{}, map[*wanted]int{}
	var visit func(w *wanted)
	visit = func(w *wanted) {
		state[w] = 1
		f := w.content.(*questionFile) //nolint:forcetypeassert // The kind says it.
		needs := []string{}
		if f.Definition != nil {
			needs = append(needs, f.Definition.Source.QuestionID)
		}
		for _, p := range f.Parameters {
			if p.Choices != nil {
				needs = append(needs, p.Choices.QuestionID)
			}
		}
		for _, ref := range needs {
			next := a.files.items[Question][ref]
			switch {
			case next == nil:
			case state[next] == 0:
				visit(next)
			case state[next] == 1 && a.changes[w].Problem == "":
				a.changes[w].Problem = fmt.Sprintf("It needs the question %s, which needs this one.", ref)
			}
		}
		state[w] = 2
		order = append(order, w)
	}
	for _, w := range a.files.of(Question) {
		if state[w] == 0 {
			visit(w)
		}
	}
	return order
}

// save writes a question or a dashboard. isLater is whether something in it leads to a dashboard that is not written yet, so that
// it has to be saved once more at the end. Then isLast is true.
func (a *applying) save(ctx context.Context, w *wanted, c *change, isLast bool) (isLater bool, err error) {
	id, version := c.local, c.version
	if isLast {
		id = a.here[w.kind][w.key()]
		if err := a.tx.QueryRow(ctx, "SELECT version FROM plotgres."+string(w.kind)+"s WHERE id = $1", id).Scan(&version); err != nil {
			return false, fmt.Errorf("find the version of an item: %w", err)
		}
	}
	isOnlyMoved := c.Action != create && !slices.ContainsFunc(c.Fields, func(name string) bool { return name != "folder" && name != "tags" })
	switch {
	case isOnlyMoved:
		if slices.Contains(c.Fields, "tags") {
			if err := library.WriteTags(ctx, a.tx, library.Kind(w.kind), id, false, tagsOf(w), nil); err != nil {
				return false, err
			}
		}
	case w.kind == Question:
		id, version, isLater, err = a.writeQuestion(ctx, w, id, version)
	default:
		id, version, isLater, err = a.writeDashboard(ctx, w, id, version)
	}
	if err != nil {
		return false, err
	}
	if isLater && isLast {
		return false, wrong("it leads to a filter that its dashboard does not have")
	}
	if slices.Contains(c.Fields, "folder") && !isLast {
		folder, err := a.folder(folderOf(w))
		if err != nil {
			return false, err
		}
		lost, err := a.visitorsLose(ctx, func() error { return library.Relocate(ctx, a.tx, library.Kind(w.kind), id, folder) })
		if err != nil {
			return false, err
		}
		c.Outside = append(c.Outside, lost...)
	}
	return isLater, a.remember(ctx, w, id, &version)
}

func tagsOf(w *wanted) []string {
	if f, ok := w.content.(*questionFile); ok {
		return f.Tags
	}
	return w.content.(*dashboardFile).Tags //nolint:forcetypeassert // Only these two have tags.
}

func folderOf(w *wanted) string {
	if f, ok := w.content.(*questionFile); ok {
		return f.Folder
	}
	return w.content.(*dashboardFile).Folder //nolint:forcetypeassert // Only these two are asked.
}

// choices returns a list of values with the identifiers here.
func (a *applying) choices(ctx context.Context, c *parameters.Choices) (*parameters.Choices, error) {
	if c == nil {
		return nil, nil //nolint:nilnil // There is no list.
	}
	next := *c
	var err error
	if next.QuestionID != "" {
		if next.QuestionID, err = a.item(ctx, Question, next.QuestionID); err != nil {
			return nil, err
		}
	}
	if next.ConnectionID != "" {
		if next.ConnectionID, err = a.connection(next.ConnectionID); err != nil {
			return nil, err
		}
	}
	return &next, nil
}

// filterOf returns the identifier here of a filter that a link or a click sets on another dashboard.
func (a *applying) filterOf(ctx context.Context, dashboard, id, name string) (*string, error) {
	found, err := dashboards.FiltersOf(ctx, a.tx, a.user, id)
	if errors.Is(err, access.ErrNotFound) {
		return nil, wrongf("the dashboard %s is in the archive or private", dashboard)
	}
	if err != nil {
		return nil, err
	}
	for _, f := range found {
		if f.Name == name {
			return &f.ID, nil
		}
	}
	if a.files.items[Dashboard][dashboard] != nil && !a.written["dashboard "+dashboard] {
		return nil, errLater
	}
	return nil, wrongf("the dashboard %s has no filter %.63q", dashboard, name)
}

func (a *applying) writeQuestion(ctx context.Context, w *wanted, id string, version int) (saved string, next int, isLater bool, err error) {
	f := w.content.(*questionFile) //nolint:forcetypeassert // The kind says it.
	d := f.draft()
	if d.FolderID, err = a.folder(f.Folder); err != nil {
		return "", 0, false, err
	}
	if d.ConnectionID, err = a.connection(f.Connection); err != nil {
		return "", 0, false, err
	}
	for i, p := range d.Parameters {
		if d.Parameters[i].Choices, err = a.choices(ctx, p.Choices); err != nil {
			return "", 0, false, err
		}
	}
	if d.Definition != nil {
		copied := *d.Definition
		if copied.Source.QuestionID != "" {
			if copied.Source.QuestionID, err = a.item(ctx, Question, copied.Source.QuestionID); err != nil {
				return "", 0, false, err
			}
		}
		d.Definition = &copied
	}
	d.Visualization.Columns = slices.Clone(d.Visualization.Columns)
	for i, column := range d.Visualization.Columns {
		if column.Link == nil || column.Link.Kind != questions.LinkDashboard {
			continue
		}
		link, err := a.link(ctx, *column.Link)
		if errors.Is(err, errLater) {
			d.Visualization.Columns[i].Link, isLater = nil, true
			continue
		}
		if err != nil {
			return "", 0, false, err
		}
		d.Visualization.Columns[i].Link = &link
	}
	if id != "" {
		if err := a.keepLinks(ctx, id, d.Visualization.Columns); err != nil {
			return "", 0, false, err
		}
	}
	q, err := a.service.questions.Put(ctx, a.tx, id, version, d)
	return q.ID, q.Version, isLater, err
}

// keepLinks leaves the links that do not work now as they are, unless the file has another one: an export cannot have them.
func (a *applying) keepLinks(ctx context.Context, id string, columns []questions.Column) error {
	now, err := questions.OpenWhole(ctx, a.tx, a.user, id)
	if err != nil {
		return err
	}
	for _, before := range now.Visualization.Columns {
		for i := range columns {
			if columns[i].Column == before.Column && columns[i].Link == nil && isBroken(before.Link) {
				columns[i].Link = before.Link
			}
		}
	}
	return nil
}

func (a *applying) link(ctx context.Context, link questions.Link) (questions.Link, error) {
	ref := *link.DashboardID
	id, err := a.item(ctx, Dashboard, ref)
	if err != nil {
		return link, err
	}
	link.DashboardID, link.Filters = &id, slices.Clone(link.Filters)
	for i, f := range link.Filters {
		if link.Filters[i].FilterID, err = a.filterOf(ctx, ref, id, f.Name); err != nil {
			return link, err
		}
	}
	return link, nil
}

func (a *applying) writeDashboard(ctx context.Context, w *wanted, id string, version int) (saved string, next int, isLater bool, err error) {
	f := w.content.(*dashboardFile) //nolint:forcetypeassert // The kind says it.
	d, cards := f.draft()
	if d.FolderID, err = a.folder(f.Folder); err != nil {
		return "", 0, false, err
	}
	before := map[string]string{} // the questions of the cards that are there
	kept := map[string]dashboards.PlacedCard{}
	known := map[string]string{} // the filters here, by their names in the file
	if id != "" {
		now, err := dashboards.OpenWhole(ctx, a.tx, a.user, id)
		if err != nil {
			return "", 0, false, err
		}
		for _, c := range now.Cards {
			before[c.ID], kept[c.ID] = "", c
			if c.QuestionID != nil {
				before[c.ID] = *c.QuestionID
			}
		}
	}
	for i, filter := range f.Filters {
		if d.Filters[i].Choices, err = a.choices(ctx, filter.Choices); err != nil {
			return "", 0, false, err
		}
		known[filter.Name] = a.part("filter", f.ID, filter.ID)
	}
	for i, c := range f.Cards {
		if c.Question != "" {
			question, err := a.item(ctx, Question, c.Question)
			if err != nil {
				return "", 0, false, err
			}
			cards[i].QuestionID = &question
		}
		// A card keeps its question. With another one, it is another card.
		if at := a.part("card", f.ID, c.ID); at != "" {
			if question, ok := before[at]; ok && (cards[i].QuestionID == nil && question == "" || cards[i].QuestionID != nil && question == *cards[i].QuestionID) {
				cards[i].ID, cards[i].KeepsFilters, cards[i].KeepsClick = at, kept[at].KeepsFilters, kept[at].KeepsClick && c.Click == nil
			}
		}
		if cards[i].KeepsFilters { // Its question is in the archive, so nobody can say what fits to it.
			if text := fmt.Sprintf("The question of the card %s is in the archive, so its filters and what a click does stay as they are. They follow the file once the question is restored.", c.ID); !slices.Contains(a.changes[w].Notes, text) {
				a.changes[w].note("%s", text)
			}
			continue
		}
		if c.Click == nil {
			continue
		}
		click, err := a.click(ctx, *c.Click)
		if errors.Is(err, errLater) {
			isLater = true
			continue
		}
		if err != nil {
			return "", 0, false, err
		}
		cards[i].Click = &click
	}
	put, err := a.service.dashboards.Put(ctx, a.tx, id, version, d, cards, known)
	if err != nil {
		return "", 0, false, err
	}
	for i, c := range f.Cards {
		if err := a.rememberPart(ctx, "card", f.ID, c.ID, put.Cards[i]); err != nil {
			return "", 0, false, err
		}
	}
	for _, filter := range f.Filters {
		if err := a.rememberPart(ctx, "filter", f.ID, filter.ID, put.Filters[filter.Name]); err != nil {
			return "", 0, false, err
		}
	}
	return put.ID, put.Version, isLater, nil
}

// part returns the identifier here of a card or a filter, or nothing.
func (a *applying) part(kind, dashboard, ref string) string {
	if id := a.cardsAndFilters[kind+" "+dashboard+"/"+ref]; id != "" {
		return id
	}
	if id, err := access.ParseID(ref); err == nil {
		return id // It is ignored if the dashboard does not have it.
	}
	return ""
}

func (a *applying) rememberPart(ctx context.Context, kind, dashboard, ref, id string) error {
	external := dashboard + "/" + ref
	// One that got another id in the file is still the same here.
	if _, err := a.tx.Exec(ctx, "DELETE FROM plotgres.imported_items WHERE source_id = $1 AND kind = $2 AND "+kind+"_id = $3 AND external_id <> $4", a.sourceID, kind, id, external); err != nil {
		return fmt.Errorf("forget an earlier id of a %s: %w", kind, err)
	}
	a.cardsAndFilters[kind+" "+external], a.outsideParts[id] = id, external
	_, err := a.tx.Exec(ctx, `
		INSERT INTO plotgres.imported_items (source_id, kind, external_id, `+kind+`_id) VALUES ($1, $2, $3, $4)
		ON CONFLICT (source_id, kind, external_id) DO UPDATE SET `+kind+`_id = excluded.`+kind+`_id`, a.sourceID, kind, external, id)
	if err != nil {
		return fmt.Errorf("remember a %s of a file: %w", kind, err)
	}
	return nil
}

func (a *applying) click(ctx context.Context, f clickFile) (dashboards.Click, error) {
	c := dashboards.NewClick(f.Kind)
	c.Values = make([]dashboards.ClickValue, len(f.Values))
	for i, v := range f.Values {
		c.Values[i] = dashboards.ClickValue{Column: v.Column, Parameter: v.Parameter, Filter: v.Filter, Period: v.Period}
	}
	switch {
	case f.Dashboard != "":
		id, err := a.item(ctx, Dashboard, f.Dashboard)
		if err != nil {
			return c, err
		}
		c.DashboardID = &id
		for i, v := range f.Values {
			if c.Values[i].FilterID, err = a.filterOf(ctx, f.Dashboard, id, v.Filter); err != nil {
				return c, err
			}
			c.Values[i].Filter = ""
		}
	case f.Question != "":
		id, err := a.item(ctx, Question, f.Question)
		if err != nil {
			return c, err
		}
		c.QuestionID = &id
	}
	return c, nil
}

func (a *applying) applyEvents(ctx context.Context) error {
	all, _, err := events.OfTeam(ctx, a.tx)
	if err != nil {
		return err
	}
	here := map[string]events.Written{}
	for _, e := range all {
		here[e.ID] = e
	}
	for _, w := range a.files.of(Event) {
		f := w.content.(*eventFile) //nolint:forcetypeassert // The kind says it.
		at := absent
		c, err := a.begin(w, func(id string) (_ bool, err error) { at, err = a.look(ctx, Event, id); return at != absent, err }, nil)
		if err != nil {
			return err
		}
		if at == sent {
			c.Action = stays
			c.note("A program sent it to Plotgres, so files do not change it. Remove the file.")
			continue
		}
		if at == personal {
			c.Action = stays
			c.note("It is in your personal folder here, and stays there. Move it to a folder of the team in Plotgres, or remove the file.")
			continue
		}
		if c.local != "" {
			now := a.eventOf(here[c.local])
			if c.against(now, f); len(c.Fields) > 0 {
				c.Action = update
			}
		}
		err = a.try(ctx, c, func() error {
			id := c.local
			if c.Action != unchanged {
				folder, err := a.folder(f.Folder)
				if err != nil {
					return err
				}
				if c.local != "" && here[c.local].Outside {
					c.Outside = append(c.Outside, "People outside see this event as it is in the file now.")
				}
				lost, err := a.visitorsLose(ctx, func() (err error) {
					id, err = events.Put(ctx, a.tx, events.Written{ID: c.local, Name: f.Name, Description: f.Description, Day: f.Day, At: f.At, FolderID: folder})
					return err
				})
				if err != nil {
					return err
				}
				if len(lost) > 0 {
					c.Outside = lost
				}
			}
			return a.remember(ctx, w, id, nil)
		})
		if err != nil {
			return err
		}
	}
	return nil
}
