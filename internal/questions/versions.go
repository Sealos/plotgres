package questions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/versions"
)

// contentOf returns what an editor would send to save the question as it is. This is also what a version has. The
// question must come from Open, with its SQL and definition.
func contentOf(q Question) input {
	return input{
		ConnectionID: q.Connection.ID, Name: q.Name, Description: q.Description, Kind: q.Kind, SQL: q.SQL, Definition: q.Definition,
		Parameters: q.Parameters, Visualization: q.Visualization, Tags: &q.Tags,
	}
}

// withoutNames leaves out what the dashboards of links and their filters are called. nameLinks adds the names that they
// have when somebody looks.
func (in input) withoutNames() input {
	in.Visualization.Columns = slices.Clone(in.Visualization.Columns)
	for i, c := range in.Visualization.Columns {
		if c.Link == nil {
			continue
		}
		link := *c.Link
		link.DashboardName, link.Filters = nil, slices.Clone(link.Filters)
		for n := range link.Filters {
			link.Filters[n].Name, link.Filters[n].Type = "", ""
		}
		in.Visualization.Columns[i].Link = &link
	}
	return in
}

// readContent reads what contentOf wrote, maybe in an older version of Plotgres. A setting that did not exist
// then has the value for whoever leaves it out. testdata/versions has a document of each release that changed them.
func readContent(document []byte) (in input, err error) {
	if err := json.Unmarshal(document, &in); err != nil {
		return in, fmt.Errorf("read a version of a question: %w", err)
	}
	if in.Visualization.Goals == nil {
		in.Visualization.Goals = []Goal{}
	}
	_ = in.Visualization.validate() // This fills in what is left out. Whoever restores it learns what is wrong.
	return in, nil
}

// versionContent is what the API shows of a version.
type versionContent struct {
	input
	Connection Named `json:"connection"`
	// SourceQuestion is the one that it reads in place of a table, with its present name. It is nil if there is none, or
	// if this person cannot see it.
	SourceQuestion *Named `json:"source_question,omitempty"`
}

// openForVersions returns a question that the user may change, and which of its versions they may see.
func openForVersions(ctx context.Context, tx pgx.Tx, id string) (Question, versions.Sight, error) {
	user := server.CurrentUser(ctx)
	q, _, err := findWith(ctx, tx, user, id, func(q Question) access.Level { return q.Kind.Editing() })
	if err != nil {
		return q, versions.Sight{}, err
	}
	levels, err := access.All(ctx, tx, user)
	return q, versions.SightOf(user, levels.Allowing(q.Kind.Editing())), err
}

// readContents returns what versions of a question have, without what was deleted since: as if the foreign keys had
// forgotten it there too.
func readContents(ctx context.Context, tx pgx.Tx, id string, kept []versions.Kept) ([]input, error) {
	all, asked := make([]input, len(kept)), []string{}
	refersTo := []*string{}
	for i, v := range kept {
		in, err := readContent(v.Content)
		if err != nil {
			return nil, err
		}
		all[i] = in
		for _, p := range in.Parameters {
			if p.Choices != nil && p.Choices.QuestionID != "" {
				refersTo = append(refersTo, &p.Choices.QuestionID)
			}
		}
		if in.Definition != nil && in.Definition.Source.QuestionID != "" {
			refersTo = append(refersTo, &in.Definition.Source.QuestionID)
		}
	}
	for _, question := range refersTo {
		asked = append(asked, *question)
	}
	existing, err := versions.Existing(ctx, tx, "plotgres.questions", asked)
	if err != nil {
		return nil, err
	}
	for _, question := range refersTo {
		if !existing[*question] {
			*question = ""
		}
	}
	return all, nameLinks(ctx, tx, id, all)
}

// nameLinks gives the links to dashboards the names of now, by the rule for the question as it is, and forgets the
// dashboards and filters that are gone.
func nameLinks(ctx context.Context, tx pgx.Tx, id string, all []input) error {
	links, dashboards, filters := []*Link{}, []string{}, []string{}
	for _, in := range all {
		for _, c := range in.Visualization.Columns {
			if c.Link == nil || c.Link.Kind != LinkDashboard {
				continue
			}
			links = append(links, c.Link)
			if c.Link.DashboardID != nil {
				dashboards = append(dashboards, *c.Link.DashboardID)
			}
			for _, f := range c.Link.Filters {
				if f.FilterID != nil {
					filters = append(filters, *f.FilterID)
				}
			}
		}
	}
	if len(links) == 0 {
		return nil
	}
	found := map[string]*string{} // Without a name if whoever sees the question cannot open the dashboard.
	var (
		foundID string
		name    *string
		filter  LinkFilter
	)
	rows, _ := tx.Query(ctx, "SELECT d.id::text, CASE WHEN "+usableDashboard+" THEN d.name END FROM plotgres.questions q, plotgres.dashboards d WHERE q.id = $1 AND d.id = ANY ($2::uuid[])", id, dashboards)
	if _, err := pgx.ForEachRow(rows, []any{&foundID, &name}, func() error { found[foundID] = name; return nil }); err != nil {
		return fmt.Errorf("find the dashboards of links in versions: %w", err)
	}
	known := map[string]LinkFilter{}
	rows, _ = tx.Query(ctx, "SELECT id::text, name, type FROM plotgres.dashboard_filters WHERE id = ANY ($1::uuid[])", filters)
	if _, err := pgx.ForEachRow(rows, []any{&foundID, &filter.Name, &filter.Type}, func() error { known[foundID] = filter; return nil }); err != nil {
		return fmt.Errorf("find the filters of links in versions: %w", err)
	}
	for _, link := range links {
		link.DashboardName = nil
		if link.DashboardID != nil {
			var exists bool
			if link.DashboardName, exists = found[*link.DashboardID]; !exists {
				link.DashboardID = nil
			}
		}
		for i := range link.Filters {
			f := &link.Filters[i]
			f.Name, f.Type = "", ""
			if f.FilterID == nil {
				continue
			}
			now, exists := known[*f.FilterID]
			switch {
			case !exists || link.DashboardID == nil:
				f.FilterID = nil
			case link.DashboardName != nil:
				f.Name, f.Type = now.Name, now.Type
			}
		}
	}
	return nil
}

// show adds the names of what versions refer to, as far as the user may see it now.
func show(ctx context.Context, tx pgx.Tx, user server.User, contents []input) ([]versionContent, error) {
	names, err := connectionNames(ctx, tx, contents)
	if err != nil {
		return nil, err
	}
	sources := []string{}
	for _, in := range contents {
		if in.Definition != nil && in.Definition.Source.QuestionID != "" {
			sources = append(sources, in.Definition.Source.QuestionID)
		}
	}
	found := map[string]Question{}
	var levels access.Levels
	if len(sources) > 0 {
		if found, err = Find(ctx, tx, sources...); err != nil {
			return nil, err
		}
		if levels, err = access.All(ctx, tx, user); err != nil {
			return nil, err
		}
	}
	shown := make([]versionContent, len(contents))
	for i, in := range contents {
		shown[i] = versionContent{input: in, Connection: Named{in.ConnectionID, names[in.ConnectionID]}}
		if in.Definition == nil {
			continue
		}
		if q, ok := found[in.Definition.Source.QuestionID]; ok && q.MaySee(user, levels.Of(q.Connection.ID)) {
			shown[i].SourceQuestion = &Named{q.ID, q.Name}
		}
	}
	return shown, nil
}

// leaveOut takes out of a version what the user cannot save in it now, and says what that is, in words for people. now is
// the question as it is: what it has can stay, whoever chose it. A link that leads nowhere any more stays as one that
// does not work, as it does when its dashboard is deleted.
func (in *input) leaveOut(ctx context.Context, tx pgx.Tx, now Question) ([]string, error) {
	user, left := server.CurrentUser(ctx), []string{}
	for i := range in.Parameters {
		p := &in.Parameters[i]
		if p.Choices == nil || p.Choices.From != parameters.FromQuestion {
			continue
		}
		isKept := slices.ContainsFunc(now.Parameters, func(other parameters.Parameter) bool {
			return other.Name == p.Name && other.Choices != nil && other.Choices.From == p.Choices.From && other.Choices.QuestionID == p.Choices.QuestionID
		})
		if isKept {
			continue
		}
		if p.Choices.QuestionID != "" {
			_, _, err := Open(ctx, tx, user, p.Choices.QuestionID)
			if err == nil {
				continue
			}
			if !errors.Is(err, access.ErrNotFound) {
				return nil, err
			}
		}
		p.Choices = nil
		left = append(left, fmt.Sprintf("The list of values of the parameter %s, because the question that gave it was deleted or is in the archive, or you cannot see it.", p.Name))
	}
	for _, c := range in.Visualization.Columns {
		link := c.Link
		if link == nil || link.Kind != LinkDashboard {
			continue
		}
		isKept := link.DashboardID != nil && slices.ContainsFunc(now.Visualization.Columns, func(other Column) bool {
			return other.Link != nil && other.Link.DashboardID != nil && *other.Link.DashboardID == *link.DashboardID
		})
		if link.DashboardID != nil && !isKept {
			err := library.RequireDashboard(ctx, tx, user, *link.DashboardID)
			if err != nil && !errors.Is(err, access.ErrNotFound) {
				return nil, err
			}
			if err != nil || link.DashboardName == nil {
				link.DashboardID = nil
			}
		}
		if link.DashboardID == nil {
			for i := range link.Filters {
				link.Filters[i].FilterID = nil
			}
			left = append(left, fmt.Sprintf("Where the link of the column %s leads, because the dashboard was deleted, or cannot be opened by you or by everybody who sees this question.", c.Column))
			continue
		}
		for i := range link.Filters {
			f := &link.Filters[i]
			if f.FilterID != nil && f.Type == parameters.Period && !isKept {
				f.FilterID = nil
			}
			if f.FilterID == nil {
				left = append(left, fmt.Sprintf("The filter that the link of the column %s sets with %s, because the dashboard does not have it any more, or it is for a period now. The link does not work until you choose another one.", c.Column, f.Column))
			}
		}
	}
	return left, nil
}

// listVersions answers with what the question is and was, the newest first.
func (s *Service) listVersions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	page := versions.Page[versionContent]{Versions: []versions.Entry[versionContent]{}}
	id, err := access.PathID(r, "id")
	before, isFirst := 0, false
	if err == nil {
		before, isFirst, err = versions.Before(r)
	}
	if err == nil {
		err = store.InSnapshot(ctx, s.db, func(tx pgx.Tx) error {
			q, sight, err := openForVersions(ctx, tx, id)
			if err != nil {
				return err
			}
			if isFirst {
				facts, err := versions.Current(ctx, tx, library.Question, id)
				if err != nil {
					return err
				}
				present := versionContent{input: contentOf(q), Connection: q.Connection}
				if q.Definition != nil && q.Definition.Source.Nested != nil {
					present.SourceQuestion = &Named{q.Definition.Source.QuestionID, q.Definition.Source.Nested.Name}
				}
				page.Versions = append(page.Versions, versions.Entry[versionContent]{Facts: facts, Content: present})
				before = facts.Version
			}
			var kept []versions.Kept
			if kept, page.Hidden, page.NextBefore, err = versions.List(ctx, tx, library.Question, id, sight, before); err != nil {
				return err
			}
			contents, err := readContents(ctx, tx, id, kept)
			if err != nil {
				return err
			}
			shown, err := show(ctx, tx, server.CurrentUser(ctx), contents)
			for i, content := range shown {
				page.Versions = append(page.Versions, versions.Entry[versionContent]{Facts: kept[i].Facts, Content: content})
			}
			return err
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("list the versions of a question: %w", err))
		return
	}
	server.WriteJSON(w, http.StatusOK, page)
}

func connectionNames(ctx context.Context, tx pgx.Tx, contents []input) (map[string]string, error) {
	ids, names := make([]string, len(contents)), map[string]string{}
	for i, in := range contents {
		ids[i] = in.ConnectionID
	}
	var id, name string
	rows, _ := tx.Query(ctx, "SELECT id::text, name FROM plotgres.connections WHERE id = ANY ($1::uuid[])", ids)
	if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { names[id] = name; return nil }); err != nil {
		return nil, fmt.Errorf("find the connections of versions: %w", err)
	}
	return names, nil
}

// restoreVersion saves an earlier version once more, as an editor would who sends all of it. What they could not choose
// now does not come back, and the answer says so.
func (s *Service) restoreVersion(w http.ResponseWriter, r *http.Request) {
	var given versions.Request
	if !server.ReadJSON(w, r, &given) {
		return
	}
	var (
		leftOut []string
		effects versions.Effects
	)
	saved, err := func() (saved Question, err error) {
		id, err := access.PathID(r, "id")
		if err != nil {
			return saved, err
		}
		number, err := versions.PathVersion(r)
		if err != nil {
			return saved, err
		}
		read := func(ctx context.Context, tx pgx.Tx) (input, []string, error) {
			now, sight, err := openForVersions(ctx, tx, id)
			if err != nil {
				return input{}, nil, err
			}
			kept, err := versions.Find(ctx, tx, library.Question, id, sight, number)
			if err != nil {
				return input{}, nil, err
			}
			contents, err := readContents(ctx, tx, id, []versions.Kept{kept})
			if err != nil {
				return input{}, nil, err
			}
			left, err := contents[0].leaveOut(ctx, tx, now)
			return contents[0], left, err
		}
		var in input
		if err := store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) { in, leftOut, err = read(r.Context(), tx); return err }); err != nil {
			return saved, err
		}
		in.Version, in.restores = given.Version, &number
		var watch versions.Watch
		in.after = func(ctx context.Context, tx pgx.Tx) (err error) {
			if effects, err = watch(ctx, tx); err == nil && given.Preview {
				err = versions.ErrPreview
			}
			return err
		}
		return s.store(r, id, in, "version of a question restored", func(ctx context.Context, tx pgx.Tx, in input) (string, error) {
			// With the present rights. What a version has never changes.
			_, _, err := read(ctx, tx)
			if err == nil {
				watch, err = s.results.WatchQuestion(ctx, tx, server.CurrentUser(ctx), id)
			}
			if err != nil {
				return "", err
			}
			return s.replace(ctx, tx, id, in)
		})
	}()
	effects.LeftOut = leftOut
	effects.Complete()
	if errors.Is(err, versions.ErrPreview) {
		server.WriteJSON(w, http.StatusOK, effects)
		return
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("restore a version: %w", err))
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Question
		versions.Effects
	}{saved, effects})
}
