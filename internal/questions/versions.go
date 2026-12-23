package questions

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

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

// readContent reads what contentOf wrote, maybe in an older version of Plotgres. A setting that did not exist
// then has the value for whoever leaves it out. testdata/versions has a document of each release that changed them.
func readContent(document []byte) (in input, err error) {
	if err := json.Unmarshal(document, &in); err != nil {
		return in, fmt.Errorf("read a version of a question: %w", err)
	}
	_ = in.Visualization.validate() // This fills in what is left out. Whoever restores it learns what is wrong.
	return in, nil
}

// versionContent is what the API shows of a version.
type versionContent struct {
	input
	Connection Named `json:"connection"`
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

// readContents returns what versions have, without what was deleted since.
func readContents(ctx context.Context, tx pgx.Tx, kept []versions.Kept) ([]input, error) {
	all, ids := make([]input, len(kept)), []string{}
	lists := []*parameters.Choices{}
	for i, v := range kept {
		in, err := readContent(v.Content)
		if err != nil {
			return nil, err
		}
		all[i] = in
		for _, p := range in.Parameters {
			if p.Choices != nil && p.Choices.QuestionID != "" {
				lists, ids = append(lists, p.Choices), append(ids, p.Choices.QuestionID)
			}
		}
	}
	existing, err := versions.Existing(ctx, tx, "plotgres.questions", ids)
	for _, list := range lists {
		if !existing[list.QuestionID] {
			list.QuestionID = ""
		}
	}
	return all, err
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
				page.Versions = append(page.Versions, versions.Entry[versionContent]{Facts: facts, Content: versionContent{contentOf(q), q.Connection}})
				before = facts.Version
			}
			var kept []versions.Kept
			if kept, page.Hidden, page.NextBefore, err = versions.List(ctx, tx, library.Question, id, sight, before); err != nil {
				return err
			}
			contents, err := readContents(ctx, tx, kept)
			if err != nil {
				return err
			}
			names, err := connectionNames(ctx, tx, contents)
			for i, in := range contents {
				page.Versions = append(page.Versions, versions.Entry[versionContent]{Facts: kept[i].Facts, Content: versionContent{in, Named{in.ConnectionID, names[in.ConnectionID]}}})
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

// restoreVersion saves an earlier version once more, as an editor would who sends all of it.
func (s *Service) restoreVersion(w http.ResponseWriter, r *http.Request) {
	var given struct {
		// Version is the one that the person saw as the present one.
		Version int `json:"version"`
	}
	if !server.ReadJSON(w, r, &given) {
		return
	}
	saved, err := func() (saved Question, err error) {
		id, err := access.PathID(r, "id")
		if err != nil {
			return saved, err
		}
		number, err := versions.PathVersion(r)
		if err != nil {
			return saved, err
		}
		read := func(ctx context.Context, tx pgx.Tx) (input, error) {
			_, sight, err := openForVersions(ctx, tx, id)
			if err != nil {
				return input{}, err
			}
			kept, err := versions.Find(ctx, tx, library.Question, id, sight, number)
			if err != nil {
				return input{}, err
			}
			contents, err := readContents(ctx, tx, []versions.Kept{kept})
			if err != nil {
				return input{}, err
			}
			return contents[0], nil
		}
		var in input
		if err := store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) { in, err = read(r.Context(), tx); return err }); err != nil {
			return saved, err
		}
		in.Version, in.restores = given.Version, &number
		return s.store(r, id, in, "version of a question restored", func(ctx context.Context, tx pgx.Tx, in input) (string, error) {
			// With the present rights. What a version has never changes.
			if _, err := read(ctx, tx); err != nil {
				return "", err
			}
			return s.replace(ctx, tx, id, in)
		})
	}()
	if err != nil {
		s.fail(w, r, fmt.Errorf("restore a version: %w", err))
		return
	}
	server.WriteJSON(w, http.StatusOK, saved)
}
