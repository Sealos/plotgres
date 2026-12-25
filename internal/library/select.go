package library

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

// Order is how a selection is sorted.
type Order string

// Within each of them, the names decide.
const (
	ByName   Order = "name"
	ByFolder Order = "folder" // as the tree of folders shows them, and then what is personal
	ByFit    Order = "fit"    // how well the name fits the search, see fitOf
)

// Filter narrows a selection. What is empty narrows nothing.
type Filter struct {
	Kind Kind
	// Only are the items to look at, if it is not nil.
	Only []Reference
	// Folder is the identifier of one, or Personal. With Inside, what is in the folders inside of it counts too.
	Folder string
	Inside bool
	// Author and Connection are identifiers, and Type is how a question is drawn. Dashboards have the first one only.
	Author, Connection, Type string
	// QuestionKind is how a question was made, one of questions.Kind. Dashboards have none.
	QuestionKind string
	// Tags have to be there all.
	Tags []string
	// Own is for what belongs to the user, and Favourite for what they marked.
	Own, Favourite bool
	// Search finds what FindClose does, and what has each word somewhere in its name, its description, its tags, or the
	// names of its connection and its folder.
	Search string
}

// validate also puts the identifiers into their canonical form.
func (f *Filter) validate() (err error) {
	for _, id := range []*string{&f.Author, &f.Connection, &f.Folder} {
		if *id == "" || id == &f.Folder && *id == Personal {
			continue
		}
		if *id, err = access.ParseID(*id); err != nil {
			return err
		}
	}
	// Others than there are find nothing, but PostgreSQL has to be able to read them.
	if err := server.CheckText("type", f.Type, 0, math.MaxInt32); err != nil {
		return err
	}
	for _, tag := range f.Tags {
		if err := server.CheckText("tag", tag, 0, math.MaxInt32); err != nil {
			return err
		}
	}
	return server.CheckText("search", f.Search, 0, maxSearch)
}

// fitOf is SQL for how well a name fits a search, the best first: it is the text, begins with it, has words that begin
// with each of its words, or anything else. The arguments are SQL for the name, for the text and for its words. The
// function fit in web/src/app/search.ts does the same.
func fitOf(name, text, words string) string {
	return `CASE WHEN lower(` + name + `) = lower(` + text + `) THEN 0 WHEN starts_with(lower(` + name + `), lower(` + text + `)) THEN 1
		WHEN NOT EXISTS (SELECT FROM unnest(` + words + `) word WHERE position(' ' || lower(word) IN ' ' || lower(` + name + `)) = 0) THEN 2 ELSE 3 END`
}

// position is where an item is in a selection. It names the item by what it is sorted by, so that the next page is
// found after the item was deleted.
type position struct{ folder, name, id string }

func (p position) cursor() string {
	return base64.RawURLEncoding.EncodeToString([]byte(p.folder + " " + p.id + " " + p.name))
}

func parsePosition(cursor string) (p position, err error) {
	text, err := base64.RawURLEncoding.DecodeString(cursor)
	parts := strings.SplitN(string(text), " ", 3)
	if err != nil || len(parts) != 3 || server.CheckText("after", parts[2], 0, math.MaxInt32) != nil {
		return p, errInvalidAfter
	}
	p = position{parts[0], parts[2], parts[1]}
	if _, err := access.ParseID(p.id); err != nil {
		return p, errInvalidAfter
	}
	return p, nil
}

var errInvalidAfter = server.Invalid("invalid_after", "Use the next_after of the previous page.")

// arguments collects those of a statement, and says what each one is called in it.
type arguments []any

func (a *arguments) add(value any) string {
	*a = append(*a, value)
	return fmt.Sprintf("$%d", len(*a))
}

// Select returns the items that belong into the lists of a user and fit the filter: at most this many of them, after
// the position that the cursor names. next is empty if there are no more. db must be a snapshot. levels are those of
// the user in it.
func (s *Service) Select(ctx context.Context, db access.DB, user server.User, levels access.Levels, f Filter, order Order, after string, most int) (found []Reference, next string, err error) {
	if err := f.validate(); err != nil {
		return nil, "", err
	}
	found, next, err = s.selectWith(ctx, db, user, levels, f, "", order, after, most)
	// Whoever asks only for certain items has them already, so there is no reason to read the words of all others.
	if err != nil || len(found) > 0 || strings.TrimSpace(f.Search) == "" || f.Only != nil {
		return found, next, err
	}
	query, err := s.closeTo(ctx, db, user, levels, f.Search)
	if err != nil || query == "" {
		return found, "", err
	}
	return s.selectWith(ctx, db, user, levels, f, query, order, after, most)
}

// selectWith is Select. If query is not empty, it takes the place of the search in the filter, see closeTo.
func (s *Service) selectWith(ctx context.Context, db access.DB, user server.User, levels access.Levels, f Filter, query string, order Order, after string, most int) (found []Reference, next string, err error) {
	t, folders, err := readTree(ctx, db)
	if err != nil {
		return nil, "", err
	}
	ids, names := t.inOrder(folders)

	args := arguments{}
	me, viewed := args.add(user.PrivateID()), args.add(levels.Allowing(access.View))
	conditions := []string{"true"}
	is := func(expression, value string) {
		if value != "" {
			conditions = append(conditions, expression+" = "+args.add(value))
		}
	}
	is("i.kind", string(f.Kind))
	is("i.author", f.Author)
	is("i.connection", f.Connection)
	is("i.type", f.Type)
	is("i.made", f.QuestionKind)
	if f.Only != nil {
		only := make([]string, len(f.Only))
		for i, reference := range f.Only {
			only[i] = string(reference.Kind) + " " + reference.ID
		}
		conditions = append(conditions, "i.kind || ' ' || i.id = ANY ("+args.add(only)+")")
	}
	switch {
	case f.Folder == Personal:
		conditions = append(conditions, "i.folder_id IS NULL")
	case f.Folder != "":
		inside := []string{f.Folder}
		if f.Inside {
			inside = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !t.contains(f.Folder, id) })
		}
		conditions = append(conditions, "i.folder_id = ANY ("+args.add(inside)+")")
	}
	if len(f.Tags) > 0 {
		conditions = append(conditions, "i.tags @> "+args.add(f.Tags)+"::text[]")
	}
	if f.Own {
		conditions = append(conditions, "i.owner = "+args.add(user.ID))
	}
	if f.Favourite {
		conditions = append(conditions, "i.favourite")
	}
	with, words := "", strings.Fields(f.Search)
	if len(words) > 0 {
		written := args.add(levels.Allowing(access.SQL))
		const listed = "(i.kind, i.id) IN (SELECT t.kind, t.id FROM texts t, asked WHERE t.words @@ asked.query)"
		if query != "" {
			with = "WITH " + texts(args.add(query)+"::text::tsquery", me, viewed, written) + " "
			conditions = append(conditions, listed)
		} else {
			with = "WITH " + texts(queryFor(args.add(f.Search)), me, viewed, written) + " "
			conditions = append(conditions, `(
				NOT EXISTS (SELECT FROM unnest(`+args.add(words)+`::text[]) word
					WHERE position(lower(word) IN lower(concat_ws(E'\n', i.name, i.description, i.place, array_to_string(i.tags, E'\n'), p.name))) = 0)
				OR `+listed+`)`)
		}
	}
	// The folders have their places in the tree, and what is personal comes after them.
	place := ""
	fit := func(string) string { return "" }
	switch {
	case order == ByFolder:
		place = "coalesce(p.place, 1000000), "
	case order == ByFit && len(words) > 0:
		text, each := args.add(strings.Join(words, " "))+"::text", args.add(words)+"::text[]"
		fit = func(name string) string { return fitOf(name, text, each) + ", " }
		place = fit("i.name")
	}
	allFolders, allNames := args.add(ids), args.add(names)
	if after != "" {
		last, err := parsePosition(after)
		if err != nil {
			return nil, "", err
		}
		name := args.add(last.name) + "::text"
		at := fit(name)
		if order == ByFolder {
			// One that was deleted meanwhile is as if it was before all others: something comes twice then, and nothing is left out.
			position := slices.Index(ids, last.folder) + 1
			if last.folder == Personal {
				position = 1_000_000
			}
			at = args.add(position) + "::bigint, "
		}
		conditions = append(conditions, fmt.Sprintf("(%slower(i.name), i.id) > (%slower(%s), %s)", place, at, name, args.add(last.id)))
	}
	rows, _ := db.Query(ctx, with+`
		SELECT i.kind, i.id::text, i.name, coalesce(i.folder_id::text, '`+Personal+`')
		FROM (
			SELECT 'question' AS kind, q.id, q.name, q.description, q.folder_id, q.created_by AS author, `+OwnerOf("q")+` AS owner, q.connection_id AS connection, c.name AS place, v.type, q.kind AS made,
				`+TagsOf(Question, "q.id")+` AS tags, `+FavouriteOf(Question, "q.id", me)+` AS favourite
			FROM plotgres.questions q
			JOIN plotgres.connections c ON c.id = q.connection_id
			JOIN plotgres.visualizations v ON v.question_id = q.id
			WHERE q.connection_id = ANY (`+viewed+`) AND `+Listed("q", me)+`
			UNION ALL
			SELECT 'dashboard', d.id, d.name, d.description, d.folder_id, d.created_by, `+OwnerOf("d")+`, NULL, NULL, NULL, NULL,
				`+TagsOf(Dashboard, "d.id")+`, `+FavouriteOf(Dashboard, "d.id", me)+`
			FROM plotgres.dashboards d
			WHERE `+Listed("d", me)+`) i
		LEFT JOIN unnest(`+allFolders+`::uuid[], `+allNames+`::text[]) WITH ORDINALITY p (id, name, place) ON p.id = i.folder_id
		WHERE `+strings.Join(conditions, " AND ")+`
		ORDER BY `+place+`lower(i.name), i.id LIMIT `+args.add(most+1), args...)
	found = []Reference{}
	var (
		reference Reference
		at, last  position
	)
	_, err = pgx.ForEachRow(rows, []any{&reference.Kind, &reference.ID, &at.name, &at.folder}, func() error {
		if len(found) == most { // There is one more than was asked for.
			next = last.cursor()
			return nil
		}
		found, last = append(found, reference), position{at.folder, at.name, reference.ID}
		return nil
	})
	if err != nil {
		return nil, "", fmt.Errorf("select from the library: %w", err)
	}
	return found, next, nil
}

// inOrder returns the identifiers of all folders as a tree shows them, each one below the one that it is in, and
// their names with those of the folders above, such as "Sales / Italy".
func (t tree) inOrder(folders []folder) (ids, names []string) {
	inside := map[string][]folder{}
	for _, f := range folders { // They come in the order of their names.
		if f.ParentID != nil {
			inside[*f.ParentID] = append(inside[*f.ParentID], f)
		}
	}
	var add func(f folder, above string)
	add = func(f folder, above string) {
		name := f.Name
		if above != "" {
			name = above + " / " + name
		}
		ids, names = append(ids, f.ID), append(names, name)
		if f.ID == Top {
			name = "" // It is only named by itself.
		}
		for _, next := range inside[f.ID] {
			add(next, name)
		}
	}
	if top, ok := t[Top]; ok {
		add(top, "")
	}
	return ids, names
}

// Facet is a value that items have in common, and how many have it.
type Facet struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Facets are the values by which a list can be narrowed, the most frequent first. Those of folders do not count what is
// in the folders inside. The client knows the names of folders and types.
type Facets struct {
	Total       int     `json:"total"`
	Folders     []Facet `json:"folders"`
	Tags        []Facet `json:"tags"`
	Types       []Facet `json:"types"`
	Connections []Facet `json:"connections"`
	Authors     []Facet `json:"authors"`
}

// Facets returns those of everything that belongs into the lists of a user, or of one kind.
func (s *Service) Facets(ctx context.Context, user server.User, kind Kind) (Facets, error) {
	levels, err := access.All(ctx, s.db, user)
	if err != nil {
		return Facets{}, err
	}
	rows, _ := s.db.Query(ctx, `
		WITH items AS MATERIALIZED (
			SELECT 'question' AS kind, q.id, `+FolderOf("q")+` AS folder, q.created_by, q.connection_id, v.type
			FROM plotgres.questions q JOIN plotgres.visualizations v ON v.question_id = q.id
			WHERE $3 IN ('', 'question') AND q.connection_id = ANY ($2) AND `+Listed("q", "$1")+`
			UNION ALL
			SELECT 'dashboard', d.id, `+FolderOf("d")+`, d.created_by, NULL, NULL
			FROM plotgres.dashboards d WHERE $3 IN ('', 'dashboard') AND `+Listed("d", "$1")+`)
		SELECT 'folder', folder, '', count(*) FROM items GROUP BY folder
		UNION ALL SELECT 'type', type, '', count(*) FROM items WHERE type IS NOT NULL GROUP BY type
		UNION ALL SELECT 'author', u.id::text, u.name, count(*) FROM items i JOIN plotgres.users u ON u.id = i.created_by GROUP BY u.id
		UNION ALL SELECT 'connection', c.id::text, c.name, count(*) FROM items i JOIN plotgres.connections c ON c.id = i.connection_id GROUP BY c.id
		UNION ALL SELECT 'tag', t.name, t.name, count(*) FROM (
				SELECT t.name FROM items i JOIN plotgres.question_tags t ON i.kind = 'question' AND t.question_id = i.id
				UNION ALL SELECT t.name FROM items i JOIN plotgres.dashboard_tags t ON i.kind = 'dashboard' AND t.dashboard_id = i.id) t GROUP BY t.name`,
		user.PrivateID(), levels.Allowing(access.View), string(kind))
	facets := Facets{Folders: []Facet{}, Tags: []Facet{}, Types: []Facet{}, Connections: []Facet{}, Authors: []Facet{}}
	into := map[string]*[]Facet{"folder": &facets.Folders, "type": &facets.Types, "author": &facets.Authors, "connection": &facets.Connections, "tag": &facets.Tags}
	var (
		of string
		f  Facet
	)
	if _, err := pgx.ForEachRow(rows, []any{&of, &f.ID, &f.Name, &f.Count}, func() error {
		*into[of] = append(*into[of], f)
		return nil
	}); err != nil {
		return Facets{}, fmt.Errorf("count what the library has: %w", err)
	}
	for _, list := range into {
		slices.SortFunc(*list, func(a, b Facet) int {
			return cmp.Or(b.Count-a.Count, strings.Compare(a.Name, b.Name), strings.Compare(a.ID, b.ID))
		})
	}
	for _, f := range facets.Folders { // Everything is in one, or personal.
		facets.Total += f.Count
	}
	return facets, nil
}

// FirstPage is how many questions or dashboards their own lists have. A library that is not larger is complete with
// them, and the browser searches and filters it without asking again.
const FirstPage = 200

// Rest says what is not on the first page of a list.
type Rest struct {
	// More is whether there are others.
	More bool `json:"more"`
	// Total is how many there are together.
	Total int `json:"total"`
	// State is another one after every change of what a list shows of them, so that the answer is another one too when
	// something changed that is not on the page: where an item is, whose it is, its tags, whether it is a favourite,
	// the names around it, and what the user may do. It is only there with More, and nothing can be read in it.
	State string `json:"state,omitempty"`
}

// CutFirstPage takes a list that was read with one item more than the first page has. levels are for questions only.
func CutFirstPage[T any](ctx context.Context, db access.DB, user server.User, levels access.Levels, kind Kind, items []T) ([]T, Rest, error) {
	rest := Rest{Total: len(items)}
	if len(items) <= FirstPage {
		return items, rest, nil
	}
	table, reference := kind.table()
	condition, args := Listed("i", "$1"), []any{user.PrivateID()}
	connection := "''"
	digest := sha256.New()
	if kind == Question {
		viewed := levels.Allowing(access.View)
		slices.Sort(viewed)
		for _, id := range viewed {
			_, _ = fmt.Fprintln(digest, id, levels[id]) // It never fails.
		}
		condition, args = condition+" AND i.connection_id = ANY ($2)", append(args, viewed)
		connection = "(SELECT c.name FROM plotgres.connections c WHERE c.id = i.connection_id)"
	}
	rest.More = true
	var shown, tags, favourites string
	rows, _ := db.Query(ctx, `
		WITH items AS MATERIALIZED (
			SELECT i.id, concat_ws(E'\n', i.id, i.updated_at, i.folder_id, o.id, o.name, u.name, e.name, `+connection+`) AS shown
			FROM `+table+` i JOIN plotgres.users u ON u.id = i.created_by JOIN plotgres.users o ON o.id = `+OwnerOf("i")+` LEFT JOIN plotgres.users e ON e.id = `+EditorOf("i")+`
			WHERE `+condition+`)
		SELECT count(*), coalesce(sum(hashtextextended(shown, 0)), 0)::text,
			(SELECT coalesce(sum(hashtextextended(concat_ws(E'\n', i.id, t.name), 0)), 0)::text FROM items i JOIN plotgres.`+string(kind)+`_tags t ON t.`+reference+` = i.id),
			(SELECT coalesce(sum(hashtextextended(i.id::text, 0)), 0)::text FROM items i WHERE `+FavouriteOf(kind, "i.id", "$1")+`)
		FROM items`, args...)
	if _, err := pgx.ForEachRow(rows, []any{&rest.Total, &shown, &tags, &favourites}, func() error { return nil }); err != nil {
		return nil, rest, fmt.Errorf("count the %ss: %w", kind, err)
	}
	_, _ = fmt.Fprintln(digest, shown, tags, favourites)
	rest.State = base64.RawURLEncoding.EncodeToString(digest.Sum(nil)[:16])
	return items[:FirstPage], rest, nil
}
