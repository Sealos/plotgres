package library

import (
	"context"
	"fmt"
	"math"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	maxSearch = 200 // characters
	maxFound  = 1000

	// Everything is for who goes on with all that Find finds.
	Everything = math.MaxInt32
)

// plain is SQL that makes words of a text: punctuation becomes a space, as in the columns search and sql_search.
func plain(text string) string {
	return "regexp_replace(" + text + ", '[!-/:-@\\[-`{-~]+', ' ', 'g')"
}

func vector(text string) string {
	return "setweight(to_tsvector('simple', " + plain(text) + "), 'B')"
}

// queryFor is SQL for the query of a search: each word has to begin a word of the item, in any of its texts. The argument
// is SQL for the search.
func queryFor(text string) string {
	return `to_tsquery('simple', (
			SELECT string_agg('''' || word || ''':*', ' & ') FROM regexp_split_to_table(` + plain(text+"::text") + `, '\s+') word WHERE word <> ''))`
}

// texts is SQL for the common table expressions of a search. asked has its query, and texts has the words of each item.
// The arguments are SQL for the query, for the user, and for the connections where the user has the levels view and sql.
func texts(query, user, viewed, written string) string {
	return `
		asked AS MATERIALIZED (SELECT ` + query + ` AS query),
		-- Once for each, and not for each item.
		people AS MATERIALIZED (SELECT id, ` + vector("name") + ` AS words FROM plotgres.users),
		places AS MATERIALIZED (SELECT id, ` + vector("name") + ` AS words FROM plotgres.connections),
		texts AS (
			SELECT 'question' AS kind, q.id, q.search || c.words || u.words || o.words
				|| ` + vector("array_to_string("+TagsOf(Question, "q.id")+", ' ')") + `
				|| CASE WHEN q.connection_id = ANY (` + written + `) THEN q.sql_search ELSE '' END AS words
			FROM plotgres.questions q
			JOIN places c ON c.id = q.connection_id
			JOIN people u ON u.id = q.created_by
			JOIN people o ON o.id = ` + OwnerOf("q") + `
			WHERE q.connection_id = ANY (` + viewed + `) AND ` + Listed("q", user) + `
			UNION ALL
			SELECT 'dashboard', d.id, d.search || u.words || o.words || ` + vector("array_to_string("+TagsOf(Dashboard, "d.id")+", ' ')") + `
			FROM plotgres.dashboards d
			JOIN people u ON u.id = d.created_by
			JOIN people o ON o.id = ` + OwnerOf("d") + `
			WHERE ` + Listed("d", user) + `)`
}

// Find returns what has all words of a text: in its name, its description, its tags, the names of its
// author, its owner and its connection, and in its SQL for those who may see that. The best comes first, and at most
// this many.
//
// It reads everything that the user may see. No index could combine these texts, and with 10,000 questions it takes
// about 150 ms, because the words of the items are stored.
func (s *Service) Find(ctx context.Context, user server.User, text string, most int) ([]Reference, error) {
	return s.find(ctx, user, text, most, false)
}

// FindClose is Find for people. If nothing fits, it returns what fits without typing errors, see closeTo.
func (s *Service) FindClose(ctx context.Context, user server.User, text string, most int) ([]Reference, error) {
	return s.find(ctx, user, text, most, true)
}

func (s *Service) find(ctx context.Context, user server.User, text string, most int, orClose bool) (found []Reference, err error) {
	err = server.CheckText("search", text, 0, maxSearch)
	var levels access.Levels
	if err == nil {
		levels, err = access.All(ctx, s.db, user)
	}
	if err == nil {
		fitting := func(query, argument string) ([]Reference, error) {
			rows, _ := s.db.Query(ctx, `
				WITH `+texts(query, "$2", "$3", "$4")+`
				SELECT kind, id::text FROM texts, asked WHERE words @@ query
				ORDER BY ts_rank(words, query) DESC, id LIMIT `+fmt.Sprint(most),
				argument, user.PrivateID(), levels.Allowing(access.View), levels.Allowing(access.SQL))
			return pgx.AppendRows([]Reference{}, rows, pgx.RowToStructByPos[Reference])
		}
		found, err = fitting(queryFor("$1"), text)
		if err == nil && len(found) == 0 && orClose {
			var query string
			if query, err = s.closeTo(ctx, s.db, user, levels, text); err == nil && query != "" {
				found, err = fitting("$1::text::tsquery", query)
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("search the library: %w", err)
	}
	return found, nil
}

func (s *Service) search(w http.ResponseWriter, r *http.Request) {
	found, err := s.FindClose(r.Context(), server.CurrentUser(r.Context()), r.URL.Query().Get("q"), maxFound)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Items []Reference `json:"items"`
	}{found})
}
