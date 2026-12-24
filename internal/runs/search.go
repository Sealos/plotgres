package runs

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	maxHistorySearch = 200 // characters
	// maxSearchWords is how many different words count, because each is looked for in every execution. People who
	// search for more paste SQL, and its first words find it.
	maxSearchWords = 20
	// searchDepth is how many executions one page of a search looks at. The next page goes on from there. So a
	// request takes about as long however much somebody ran, and there is no index that every query of a
	// dashboard would have to write to. Only few people ever have as many.
	searchDepth = 100_000
)

// search adds a condition, whose parameters follow those that there are.
type search func(args []any) (condition string, all []any)

// listOwn leaves out what schedules and visitors ran, and the lists of values: people look for what they wrote. The parameter q finds the
// executions that have all of its words in their SQL or in the name of their question, and connection_id those on
// one connection. Nothing is found that the person cannot see in the list.
func (s *Service) listOwn(w http.ResponseWriter, r *http.Request) {
	user := server.CurrentUser(r.Context())
	condition, args := "e.user_id = $1 AND NOT e.scheduled AND e.share_link_id IS NULL AND NOT e.for_list AND NOT e.refreshed", []any{user.ID}
	connection, search, err := s.readSearch(r)
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	if connection != "" {
		args = append(args, connection)
		condition += " AND e.connection_id = $2"
	}
	s.list(w, r, newestFirst, search, condition, args...)
}

// readSearch reads what somebody looks for in their own history. Both are empty if it is nothing.
func (s *Service) readSearch(r *http.Request) (connection string, find search, err error) {
	ctx, user, asked := r.Context(), server.CurrentUser(r.Context()), r.URL.Query()
	text := asked.Get("q")
	if err := server.CheckText("search", text, 0, maxHistorySearch); err != nil {
		return "", nil, err
	}
	levels, err := access.All(ctx, s.db, user)
	if err != nil {
		return "", nil, err
	}
	if value := asked.Get("connection_id"); value != "" {
		if connection, err = access.ParseID(value); err != nil {
			return "", nil, err
		}
		if err := levels.Of(connection).Check(access.View); err != nil {
			return "", nil, err
		}
	}
	if words := searchWords(text); len(words) > 0 {
		find = func(args []any) (string, []any) { return mayFind(user, levels, words, args) }
	}
	return connection, find, nil
}

// searchWords returns the first different words of a text. Upper and lower case make no difference, but the words stay
// as they were written, because PostgreSQL may change the case of fewer letters.
func searchWords(text string) []string {
	var words []string
	for word := range strings.FieldsSeq(text) {
		if len(words) == maxSearchWords {
			break
		}
		if !slices.ContainsFunc(words, func(other string) bool { return strings.EqualFold(other, word) }) {
			words = append(words, word)
		}
	}
	return words
}

// mayFind is the condition that an execution e of its user, with its question q, has all the words in what scanEntry
// shows of it. What is hidden counts as empty.
func mayFind(user server.User, levels access.Levels, words []string, args []any) (string, []any) {
	add := func(value any) string {
		args = append(args, value)
		return fmt.Sprintf("$%d", len(args))
	}
	isAdministrator := add(user.Role == server.RoleAdministrator) + "::boolean"
	// Of a connection that was deleted, only administrators see something.
	on := func(level access.Level) string {
		return "(e.connection_id = ANY (" + add(levels.Allowing(level)) + "::uuid[]) OR e.connection_id IS NULL AND " + isAdministrator + ")"
	}
	mayView := on(access.View)
	mayEdit := fmt.Sprintf("CASE e.kind WHEN '%s' THEN %s WHEN '%s' THEN %s END",
		questions.KindSQL, on(questions.KindSQL.Editing()), questions.KindBuilder, on(questions.KindBuilder.Editing()))
	maySeeQuestion := "(q.id IS NULL OR q.folder_id IS NOT NULL OR " + library.OwnerOf("q") + " = e.user_id OR " + isAdministrator + ")" +
		" AND (e.private_to IS NULL OR e.private_to = e.user_id OR " + isAdministrator + ")"
	mayName := maySeeQuestion + " AND q.archived_at IS NULL AND " + mayView + " AND q.connection_id = ANY (" + add(levels.Allowing(access.View)) + "::uuid[])"
	// OFFSET 0 keeps PostgreSQL from changing the case of the SQL again for each word.
	return `NOT EXISTS (
		SELECT FROM (SELECT CASE WHEN ` + mayEdit + ` AND ` + maySeeQuestion + ` THEN lower(e.sql) ELSE '' END AS sql,
			CASE WHEN ` + mayName + ` THEN lower(q.name) ELSE '' END AS name OFFSET 0) shown,
			unnest(` + add(words) + `::text[]) word
		WHERE strpos(shown.sql, lower(word)) = 0 AND strpos(shown.name, lower(word)) = 0)`, args
}

// lastOfSearch is the last execution that one page of a search looks at. It is nil if the page gets to the end.
func (s *Service) lastOfSearch(ctx context.Context, condition string, args []any) (*entry, error) {
	last := new(entry)
	err := s.db.QueryRow(ctx, "SELECT e.started_at, e.id FROM plotgres.executions e WHERE "+condition+
		" ORDER BY e.started_at DESC, e.id DESC LIMIT 1 OFFSET "+strconv.Itoa(searchDepth-1), args...).Scan(&last.StartedAt, &last.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // There is none, and this is no error.
	}
	if err != nil {
		return nil, fmt.Errorf("find how far a search goes: %w", err)
	}
	return last, nil
}
