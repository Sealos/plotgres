package files

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/connections"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/events"
	"github.com/Sealos/plotgres/internal/groups"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
)

func editing(questionKind string) access.Level { return questions.Kind(questionKind).Editing() }

// folderRef returns what files call a folder. The one at the top is left out.
func (s *state) folderRef(id string) string {
	if id == library.Top {
		return ""
	}
	return s.outsideOf(Folder, id)
}

func (s *state) choicesOf(c *parameters.Choices) *parameters.Choices {
	if c == nil || c.From == parameters.FromQuestion && c.QuestionID == "" {
		return nil // Its question was deleted.
	}
	next := *c
	if next.QuestionID != "" {
		next.QuestionID = s.outsideOf(Question, next.QuestionID)
	}
	if next.ConnectionID != "" {
		next.ConnectionID = s.outsideOf(Connection, next.ConnectionID)
	}
	return &next
}

// isBroken is whether a link to a dashboard does not work now. It can work again, for example when the dashboard comes back from
// the archive.
func isBroken(link *questions.Link) bool {
	return link != nil && link.Kind == questions.LinkDashboard &&
		(link.DashboardID == nil || link.DashboardName == nil || slices.ContainsFunc(link.Filters, func(l questions.LinkFilter) bool { return l.Name == "" }))
}

// questionOf writes a question that comes from questions.OpenWhole.
func (s *state) questionOf(q questions.Question) *questionFile {
	f := &questionFile{Kind: Question, ID: s.outsideOf(Question, q.ID), Name: q.Name, Description: q.Description, Folder: s.folderRef(q.FolderID), Tags: q.Tags,
		Connection: s.outsideOf(Connection, q.Connection.ID), SQL: q.SQL, Parameters: slices.Clone(q.Parameters), Visualization: q.Visualization}
	for i, p := range f.Parameters {
		f.Parameters[i].Choices = s.choicesOf(p.Choices)
	}
	if q.Definition != nil {
		f.Definition = new(builder.Definition)
		*f.Definition = *q.Definition
		if id := f.Definition.Source.QuestionID; id != "" {
			f.Definition.Source.QuestionID = s.outsideOf(Question, id)
		}
	}
	f.Visualization.Columns = slices.Clone(f.Visualization.Columns)
	for i, c := range f.Visualization.Columns {
		if c.Link == nil {
			continue
		}
		link := *c.Link
		f.Visualization.Columns[i].Link = &link
		if link.Kind != questions.LinkDashboard {
			continue
		}
		if isBroken(c.Link) {
			f.Visualization.Columns[i].Link = nil // See applying.keepLinks.
			continue
		}
		id := s.outsideOf(Dashboard, *link.DashboardID)
		link.DashboardID, link.DashboardName, link.Filters = &id, nil, slices.Clone(link.Filters)
		for n, l := range link.Filters {
			link.Filters[n] = questions.LinkFilter{Column: l.Column, Name: l.Name}
		}
	}
	return f
}

func (s *state) dashboardOf(id string, d dashboards.Whole) *dashboardFile {
	f := &dashboardFile{Kind: Dashboard, ID: s.outsideOf(Dashboard, id), Name: d.Name, Description: d.Description, Folder: s.folderRef(d.FolderID), Tags: d.Tags,
		RefreshSeconds: d.RefreshSeconds, HideEvents: d.HideEvents, Tabs: d.Tabs, Filters: slices.Clone(d.Filters)}
	for i, filter := range f.Filters {
		f.Filters[i].ID, f.Filters[i].Choices = s.partOutside(f.ID, filter.ID), s.choicesOf(filter.Choices)
	}
	for _, c := range d.Cards {
		next := cardFile{ID: s.partOutside(f.ID, c.ID), Title: c.Title, Text: c.Text, Format: c.Format, Tab: c.Tab, Place: *c.Size.Place, Parameters: c.Parameters}
		if c.QuestionID != nil {
			next.Question = s.outsideOf(Question, *c.QuestionID)
		}
		if c.Click != nil {
			next.Click = s.clickOf(*c.Click)
		}
		f.Cards = append(f.Cards, next)
	}
	// Two cards can begin at the same place. Their identifiers here say nothing to a file.
	slices.SortStableFunc(f.Cards, func(a, b cardFile) int {
		return cmp.Or(cmp.Compare(slices.Index(f.Tabs, a.Tab), slices.Index(f.Tabs, b.Tab)), cmp.Compare(a.Y, b.Y), cmp.Compare(a.X, b.X), cmp.Compare(a.ID, b.ID))
	})
	return f
}

func (s *state) clickOf(c dashboards.Click) *clickFile {
	f := &clickFile{Kind: string(c.Kind)}
	if c.DashboardID != nil {
		f.Dashboard = s.outsideOf(Dashboard, *c.DashboardID)
	}
	if c.QuestionID != nil {
		f.Question = s.outsideOf(Question, *c.QuestionID)
	}
	for _, v := range c.Values {
		value := clickValueFile{Column: v.Column, Parameter: v.Parameter, Period: v.Period}
		if v.Parameter == "" {
			value.Filter = cmp.Or(v.Filter, v.Name)
		}
		f.Values = append(f.Values, value)
	}
	return f
}

func (s *state) eventOf(e events.Written) *eventFile {
	f := &eventFile{Kind: Event, ID: s.outsideOf(Event, e.ID), Name: e.Name, Description: e.Description, Folder: s.folderRef(e.FolderID), Day: e.Day}
	if e.At != nil {
		at := e.At.UTC()
		f.At = &at
	}
	return f
}

func (s *state) folderOf(f library.Folder) *folderFile {
	return &folderFile{Kind: Folder, ID: s.outsideOf(Folder, f.ID), Name: f.Name, Parent: s.folderRef(*f.ParentID)}
}

func (s *state) groupOf(g groups.Whole) *groupFile {
	members := append([]string{}, g.Members...)
	return &groupFile{Kind: Group, ID: s.outsideOf(Group, g.ID), Name: g.Name, Members: &members}
}

var notInVariables = regexp.MustCompile(`[^A-Z0-9]+`)

func variableOf(name string) string {
	return strings.Trim(notInVariables.ReplaceAllString(strings.ToUpper(name), "_"), "_")
}

// noteSharedNames finds the names of connections that would give the same variable.
func (s *state) noteSharedNames(all []connections.Whole) {
	seen := map[string]bool{}
	s.sharedNames = map[string]bool{}
	for _, c := range all {
		name := variableOf(c.Name)
		s.sharedNames[name] = seen[name]
		seen[name] = true
	}
}

// connectionOf writes a connection. places has those of its secrets that files named. For another secret, it proposes a variable.
func (s *state) connectionOf(c connections.Whole, places map[string]secretPlace, all []groups.Whole) *connectionFile {
	gives, people := map[string]access.Level{}, map[string]access.Level{}
	for _, g := range all {
		if level, ok := g.Access[c.ID]; ok {
			gives[s.outsideOf(Group, g.ID)] = level
		}
	}
	for email, level := range c.Grants {
		people[email] = level
	}
	f := &connectionFile{Kind: Connection, ID: s.outsideOf(Connection, c.ID), Name: c.Name, Settings: c.Settings, Groups: &gives, People: &people}
	name := variableOf(c.Name)
	if name == "" || s.sharedNames[name] { // Otherwise one password would go to two hosts.
		name = strings.Trim(name+"_"+strings.ToUpper(c.ID[:8]), "_")
	}
	for secret, has := range map[string]bool{"password": c.HasPassword, "client_key": c.HasClientKey, "ssh_key": c.HasSSHKey, "ssh_key_passphrase": places["ssh_key_passphrase"] != secretPlace{}, "identity_key": c.HasIdentityKey} {
		if !has {
			continue
		}
		place, isNamed := places[secret]
		if !isNamed {
			place = secretPlace{Env: secretPrefix + name + "_" + strings.ToUpper(secret)}
		}
		*f.secretsOf()[secret] = &place
	}
	return f
}

func readPlaces(ctx context.Context, tx pgx.Tx) (map[string]map[string]secretPlace, error) {
	all := map[string]map[string]secretPlace{}
	var connection, secret, where, name string
	rows, _ := tx.Query(ctx, "SELECT connection_id::text, secret, place, name FROM plotgres.connection_secret_places")
	if _, err := pgx.ForEachRow(rows, []any{&connection, &secret, &where, &name}, func() error {
		if all[connection] == nil {
			all[connection] = map[string]secretPlace{}
		}
		place := secretPlace{Env: name}
		if where == "file" {
			place = secretPlace{File: name}
		}
		all[connection][secret] = place
		return nil
	}); err != nil {
		return nil, fmt.Errorf("find the places of secrets: %w", err)
	}
	return all, nil
}

// Exported is an item with its file.
type Exported struct {
	Kind Kind   `json:"kind"`
	ID   string `json:"id"`
	File
}

type exported struct {
	Files []Exported `json:"files"`
	// LeftOut says what is not in the files, in sentences.
	LeftOut []string `json:"left_out"`
}

var directories = map[Kind]string{Folder: "folders", User: "users", Group: "groups", Connection: "connections", Question: "questions", Dashboard: "dashboards", Event: "events"}

var notInPaths = regexp.MustCompile(`[^a-z0-9]+`)

// pathFor proposes a file for an item. The name makes it easy to find, and the identifier makes it the only one.
func pathFor(kind Kind, c content) string {
	name := c.key()
	if _, err := access.ParseID(name); err == nil || kind == User {
		name = notInPaths.ReplaceAllString(strings.ToLower(c.title()), "-")
		if len(name) > 50 {
			name = name[:50]
		}
		part := c.key()[:min(8, len(c.key()))]
		if kind == User {
			part = notInPaths.ReplaceAllString(c.key(), "-")
			name = ""
		}
		name = strings.Trim(strings.Trim(name, "-")+"-"+part, "-")
	}
	return directories[kind] + "/" + name + ".yaml"
}

// export writes what the person can see and change. Only what is managed by these files is in it if onlyManaged is true.
func export(ctx context.Context, s *state, from source, parts []Kind, onlyManaged bool) (exported, error) {
	all := exported{Files: []Exported{}, LeftOut: []string{}}
	from.Kind, from.Format = aboutSource, Format
	all.Files = append(all.Files, Exported{aboutSource, "", File{SourceFile, string(write(from))}})
	paths, foreign := map[string]bool{SourceFile: true}, 0
	present, named := map[string]bool{}, map[string][]string{} // Both are for the items of the library.
	add := func(kind Kind, id string, c content) {
		k, isOurs := s.known[kind][c.key()]
		if s.others[kind][id] != "" && !isOurs {
			foreign++
			return
		}
		if onlyManaged && (!isOurs || !k.present) {
			return
		}
		at := cmp.Or(k.path, pathFor(kind, c))
		if paths[at] {
			at = directories[kind] + "/" + notInPaths.ReplaceAllString(strings.ToLower(c.key()), "-") + ".yaml"
		}
		paths[at] = true
		present[string(kind)+" "+c.key()] = true
		if needs := needsOf(c); len(needs) > 0 {
			named[fmt.Sprintf("The %s %s", kind, c.title())] = append(named[fmt.Sprintf("The %s %s", kind, c.title())], needs...)
		}
		all.Files = append(all.Files, Exported{kind, c.key(), File{at, string(write(c))}})
	}
	if isPart(parts, Connection) {
		if err := s.exportAdministration(ctx, add); err != nil {
			return all, err
		}
	}
	if isPart(parts, Question) {
		if err := s.exportLibrary(ctx, add, func(text string) { all.LeftOut = append(all.LeftOut, text) }); err != nil {
			return all, err
		}
	}
	for _, name := range sortedKeys(named) {
		if slices.ContainsFunc(named[name], func(ref string) bool { return !present[ref] }) {
			all.LeftOut = append(all.LeftOut, name+" is in the files, but not everything that it shows or leads to, for example because that is in the archive. So another Plotgres refuses it. Restore that first, or take it out.")
		}
	}
	slices.SortFunc(all.Files, func(a, b Exported) int { return cmp.Compare(a.Path, b.Path) })
	if foreign > 0 {
		all.LeftOut = append(all.LeftOut, fmt.Sprintf("%d that other files manage.", foreign))
	}
	return all, nil
}

func (s *state) exportAdministration(ctx context.Context, add func(Kind, string, content)) error {
	people, err := auth.People(ctx, s.tx)
	if err != nil {
		return err
	}
	for _, p := range people {
		if p.Active {
			add(User, p.ID, &userFile{User, p.Email, p.Name, p.Role})
		}
	}
	teams, err := groups.All(ctx, s.tx)
	if err != nil {
		return err
	}
	for _, g := range teams {
		add(Group, g.ID, s.groupOf(g))
	}
	found, err := connections.All(ctx, s.tx)
	if err != nil {
		return err
	}
	places, err := readPlaces(ctx, s.tx)
	if err != nil {
		return err
	}
	s.noteSharedNames(found)
	for _, c := range found {
		add(Connection, c.ID, s.connectionOf(c, places[c.ID], teams))
	}
	return nil
}

func (s *state) exportLibrary(ctx context.Context, add func(Kind, string, content), leaveOut func(string)) error {
	folders, err := library.AllFolders(ctx, s.tx)
	if err != nil {
		return err
	}
	for _, f := range folders {
		if f.ID != library.Top {
			add(Folder, f.ID, s.folderOf(f))
		}
	}
	levels, err := access.All(ctx, s.tx, s.user)
	if err != nil {
		return err
	}
	listed, err := questions.ListOnly(ctx, s.tx, s.user, levels, nil)
	if err != nil {
		return err
	}
	own := 0
	for _, l := range listed {
		if l.FolderID == library.Personal {
			own++
			continue
		}
		q, err := questions.OpenWhole(ctx, s.tx, s.user, l.ID)
		if known := new(server.APIError); errors.As(err, &known) {
			leaveOut(fmt.Sprintf("The question %s, because you may not see what it asks.", l.Name))
			continue
		}
		if err != nil {
			return err
		}
		for _, column := range q.Visualization.Columns {
			if isBroken(column.Link) {
				leaveOut(fmt.Sprintf("The link of the column %s in the question %s, because it does not lead to a dashboard that everybody can open.", column.Column, l.Name))
			}
		}
		add(Question, l.ID, s.questionOf(q))
	}
	boards, err := dashboards.OfUser(ctx, s.tx, s.user)
	if err != nil {
		return err
	}
	for _, b := range boards {
		if b.FolderID == library.Personal {
			own++
			continue
		}
		d, err := dashboards.OpenWhole(ctx, s.tx, s.user, b.ID)
		if err != nil {
			return err
		}
		if d.Hides {
			leaveOut(fmt.Sprintf("The dashboard %s, because it has something that you cannot see.", b.Name))
			continue
		}
		if d.Broken {
			leaveOut(fmt.Sprintf("A part of the dashboard %s that does not work, because what it needs was deleted or is in the archive.", b.Name))
		}
		add(Dashboard, b.ID, s.dashboardOf(b.ID, d))
	}
	written, sent, err := events.OfTeam(ctx, s.tx)
	if err != nil {
		return err
	}
	for _, e := range written {
		add(Event, e.ID, s.eventOf(e))
	}
	if sent > 0 {
		leaveOut(fmt.Sprintf("Events that programs sent (%d). They come from the programs, not from files.", sent))
	}
	if own > 0 {
		leaveOut(fmt.Sprintf("%d in your personal folder. Move them to a folder of the team first if they belong into the files.", own))
	}
	return nil
}

// needsOf returns the questions and dashboards that a file names.
func needsOf(c content) []string {
	needs := []string{}
	add := func(kind Kind, ref string) {
		if ref != "" {
			needs = append(needs, string(kind)+" "+ref)
		}
	}
	list := func(c *parameters.Choices) {
		if c != nil {
			add(Question, c.QuestionID)
		}
	}
	switch f := c.(type) {
	case *questionFile:
		for _, p := range f.Parameters {
			list(p.Choices)
		}
		if f.Definition != nil {
			add(Question, f.Definition.Source.QuestionID)
		}
		for _, column := range f.Visualization.Columns {
			if column.Link != nil && column.Link.DashboardID != nil {
				add(Dashboard, *column.Link.DashboardID)
			}
		}
	case *dashboardFile:
		for _, filter := range f.Filters {
			list(filter.Choices)
		}
		for _, card := range f.Cards {
			add(Question, card.Question)
			if card.Click != nil {
				add(Question, card.Click.Question)
				add(Dashboard, card.Click.Dashboard)
			}
		}
	}
	return needs
}
