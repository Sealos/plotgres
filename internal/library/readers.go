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
// stops working. It does not matter whether one of them is in the archive, because both can come back.
func CheckReaders(ctx context.Context, tx pgx.Tx, user server.User, changed ...string) error {
	var (
		sourceID, source, sourceOwner, reader string
		found                                 bool
	)
	rows, _ := tx.Query(ctx, `
		SELECT s.id::text, s.name, `+OwnerOf("s")+`::text, r.name
		FROM plotgres.builder_sources b JOIN plotgres.questions s ON s.id = b.source_question_id JOIN plotgres.questions r ON r.id = b.question_id
		WHERE s.folder_id IS NULL AND (r.id = ANY ($1) AND `+OwnerOf("r")+` <> `+OwnerOf("s")+` OR r.folder_id IS NOT NULL AND (s.id = ANY ($1) OR r.id = ANY ($1)))
		ORDER BY lower(s.name), lower(r.name), r.id LIMIT 1`, changed)
	_, err := pgx.ForEachRow(rows, []any{&sourceID, &source, &sourceOwner, &reader}, func() error { found = true; return nil })
	if err != nil {
		return fmt.Errorf("look for questions that read private ones: %w", err)
	}
	if !found {
		return nil
	}
	message := fmt.Sprintf("%s reads the private question %s. Move both together, or choose another source.", reader, source)
	switch {
	case !MaySee(user, Personal, sourceOwner): // Its name is hidden.
		message = fmt.Sprintf("%s reads a question that is private to somebody else. Choose another source there first.", reader)
	case slices.Contains(changed, sourceID):
		message = fmt.Sprintf("%s reads %s, which would be private. Move both together, or choose another source there.", reader, source)
	}
	return &server.APIError{Status: http.StatusConflict, Code: "reads_private", Message: message}
}
