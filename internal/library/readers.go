package library

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

// A built question can read another one in the place of a table. Who may see what is decided here: a question that others
// see never reads one that is private, so that nothing of it gets to them.

// ReadersOf returns the questions that read one of these, also through others, without these themselves.
func ReadersOf(ctx context.Context, db access.DB, ids ...string) ([]string, error) {
	rows, _ := db.Query(ctx, `
		WITH RECURSIVE reader (id) AS (
			SELECT question_id FROM plotgres.builder_sources WHERE source_question_id = ANY ($1::uuid[])
			UNION
			SELECT b.question_id FROM reader JOIN plotgres.builder_sources b ON b.source_question_id = reader.id)
		SELECT id::text FROM reader WHERE id <> ALL ($1::uuid[]) ORDER BY id`, ids)
	readers, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("find the questions that read others: %w", err)
	}
	return readers, nil
}

// withReaders adds the questions that read one of these.
func withReaders(ctx context.Context, db access.DB, ids []string) ([]string, error) {
	readers, err := ReadersOf(ctx, db, ids...)
	return append(slices.Clone(ids), readers...), err
}

// CheckReaders refuses a change after which a question would read a private one that not everybody can see who sees it. A
// private question of somebody else that reads a changed one is no reason: nobody may learn that it exists, and it only
// stops working. Neither is a source that the user cannot see: the question that reads it stopped already, and whoever
// may not see something must not learn that it is private and not deleted. It does not matter whether one of them is in the archive, because both can come back.
//
// It also refuses that the team gets a question with the name of a list that the team never had, see checkMissing.
func CheckReaders(ctx context.Context, tx pgx.Tx, user server.User, changed ...string) error {
	if err := CheckPrivate(ctx, tx, user, changed...); err != nil {
		return err
	}
	return checkMissing(ctx, tx, changed)
}

// CheckPrivate is CheckReaders for a question that somebody saves: which of its new lists do not exist is said there.
func CheckPrivate(ctx context.Context, tx pgx.Tx, user server.User, changed ...string) error {
	var (
		sourceID, source, reader string
		found                    bool
	)
	rows, _ := tx.Query(ctx, `
		SELECT s.id::text, s.name, r.name
		FROM plotgres.builder_sources b JOIN plotgres.questions s ON s.id = b.source_question_id JOIN plotgres.questions r ON r.id = b.question_id
		WHERE s.folder_id IS NULL AND (r.id = ANY ($1) AND `+OwnerOf("r")+` <> `+OwnerOf("s")+` OR r.folder_id IS NOT NULL AND (s.id = ANY ($1) OR r.id = ANY ($1)))
			AND ($2 OR `+OwnerOf("s")+` = $3)
		ORDER BY lower(s.name), lower(r.name), r.id LIMIT 1`, changed, user.Role == server.RoleAdministrator && user.Link == nil, user.PersonID())
	_, err := pgx.ForEachRow(rows, []any{&sourceID, &source, &reader}, func() error { found = true; return nil })
	if err != nil {
		return fmt.Errorf("look for questions that read private ones: %w", err)
	}
	if !found {
		return checkLists(ctx, tx, user, changed)
	}
	message := fmt.Sprintf("%s reads the private question %s. Move both together, or choose another source.", reader, source)
	if slices.Contains(changed, sourceID) {
		message = fmt.Sprintf("%s reads %s, which would be private. Move both together, or choose another source there.", reader, source)
	}
	return &server.APIError{Status: http.StatusConflict, Code: "reads_private", Message: message}
}

// losesList is SQL for whether the private list l is no list any more of the question q that reads its name, because
// others can see the question now, or because it belongs to somebody else.
var losesList = "l.is_private AND (q.folder_id IS NOT NULL OR " + OwnerOf("q") + ` <> l.owner_id)
	AND NOT EXISTS (SELECT FROM plotgres.lists o WHERE o.connection_id = l.connection_id AND o.name = l.name AND NOT o.is_private)`

// checkLists refuses that others get a question which reads a private list of the user, see the package lists. If the list is
// private to somebody else, nobody may learn that: the question then has no such list, and what was stored with it is not
// shown any more.
func checkLists(ctx context.Context, tx pgx.Tx, user server.User, changed []string) error {
	var question, list string
	rows, _ := tx.Query(ctx, `
		SELECT q.name, l.name
		FROM plotgres.question_lists u JOIN plotgres.questions q ON q.id = u.question_id JOIN plotgres.lists l ON l.connection_id = q.connection_id AND l.name = u.name
		WHERE q.id = ANY ($1) AND l.owner_id = $2 AND `+losesList+`
		ORDER BY lower(q.name), q.id, l.name LIMIT 1`, changed, user.PersonID())
	found := false
	if _, err := pgx.ForEachRow(rows, []any{&question, &list}, func() error { found = true; return nil }); err != nil {
		return fmt.Errorf("look for questions that read private lists: %w", err)
	}
	if !found {
		_, err := tx.Exec(ctx, `
			WITH RECURSIVE changed (id) AS (
				SELECT q.id FROM plotgres.question_lists u JOIN plotgres.questions q ON q.id = u.question_id JOIN plotgres.lists l ON l.connection_id = q.connection_id AND l.name = u.name
				WHERE q.id = ANY ($1) AND `+losesList+`
				UNION
				SELECT b.question_id FROM changed JOIN plotgres.builder_sources b ON b.source_question_id = changed.id)
			UPDATE plotgres.questions SET query_version = query_version + 1 WHERE id IN (SELECT id FROM changed)`, changed)
		if err != nil {
			return fmt.Errorf("forget the results of questions that lost a list: %w", err)
		}
		return nil
	}
	return &server.APIError{Status: http.StatusConflict, Code: "reads_private",
		Message: fmt.Sprintf("%s reads your private list %s. Share the list with the team first, or keep the question to yourself.", question, list)}
}

// NeverTeams is SQL for whether the team never had a list with a name on a connection. Both arguments are SQL too.
func NeverTeams(connectionID, name string) string {
	return "NOT EXISTS (SELECT FROM plotgres.team_list_names had WHERE had.connection_id = " + connectionID + " AND had.name = " + name + ")"
}

// checkMissing refuses that the team gets a question with the name of a list that the team never had. Whoever may only explore the
// connection could give it one: nobody can tell them that the name is in use, because they do not see what SQL reads. With a name
// that the team had, they cannot, see the package lists. The answer is the same whether somebody has a private list with the name or
// nobody has one.
func checkMissing(ctx context.Context, tx pgx.Tx, changed []string) error {
	var question, list string
	rows, _ := tx.Query(ctx, `
		SELECT q.name, u.name FROM plotgres.question_lists u JOIN plotgres.questions q ON q.id = u.question_id
		WHERE q.id = ANY ($1) AND q.folder_id IS NOT NULL AND `+NeverTeams("q.connection_id", "u.name")+`
		ORDER BY lower(q.name), q.id, u.name LIMIT 1`, changed)
	found := false
	if _, err := pgx.ForEachRow(rows, []any{&question, &list}, func() error { found = true; return nil }); err != nil {
		return fmt.Errorf("look for questions without their lists: %w", err)
	}
	if !found {
		return nil
	}
	return &server.APIError{Status: http.StatusConflict, Code: "missing_list",
		Message: fmt.Sprintf("%s reads the list %s, which the team does not have. Make a list of the team with this name first, or change the question.", question, list)}
}
