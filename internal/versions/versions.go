// Package versions keeps what questions and dashboards were before each change. What a version has is up to the
// packages questions and dashboards: here it is a document that is written and read as a whole.
package versions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/retention"
	"github.com/Sealos/plotgres/internal/server"
)

// pageSize is how many versions are listed at once. Each one comes with its content.
const pageSize = 10

// Keeper stores versions. Most is how many earlier ones of each question and dashboard stay.
type Keeper struct{ Most int }

// Retention deletes what was replaced long ago.
func Retention(days int) []retention.Rule {
	return []retention.Rule{
		{Name: "versions of questions", Table: "plotgres.question_versions", Time: "replaced_at", Days: days},
		{Name: "versions of dashboards", Table: "plotgres.dashboard_versions", Time: "replaced_at", Days: days},
	}
}

func table(kind library.Kind) (items, versions, reference string) {
	return "plotgres." + string(kind) + "s", "plotgres." + string(kind) + "_versions", string(kind) + "_id"
}

// Keep stores what an item is, right before a change gives it another version. The caller has locked it. Who made this
// version, and when, is in its row.
func (k Keeper) Keep(ctx context.Context, tx pgx.Tx, kind library.Kind, id string, content any) error {
	document, err := json.Marshal(content)
	if err != nil {
		return fmt.Errorf("write a version: %w", err)
	}
	items, versions, reference := table(kind)
	column := ""
	if kind == library.Question {
		column = "connection_id, "
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO `+versions+` (`+reference+`, version, content, `+column+`private_to, saved_at, saved_by, saved_with_token, restored_from)
		SELECT i.id, i.version, $2, `+column+`CASE WHEN i.folder_id IS NULL THEN `+library.OwnerOf("i")+` END, i.updated_at, `+library.EditorOf("i")+`, i.updated_with_token, i.restored_from
		FROM `+items+` i WHERE i.id = $1`, id, json.RawMessage(document))
	if err != nil {
		return fmt.Errorf("keep a version: %w", err)
	}
	_, err = tx.Exec(ctx, `
		DELETE FROM `+versions+` WHERE `+reference+` = $1
			AND version <= (SELECT version FROM `+versions+` WHERE `+reference+` = $1 ORDER BY version DESC OFFSET $2 LIMIT 1)`, id, k.Most)
	if err != nil {
		return fmt.Errorf("delete the oldest versions: %w", err)
	}
	return nil
}

// Sight is which versions of an item somebody may see, who may change it as it is now.
type Sight struct {
	// UserID is whose personal folder they may see, and All whether they may see all of them.
	UserID string
	All    bool
	// Connections are those on which they may change such a question, or nil for a dashboard, whose cards say it.
	Connections []string
}

// SightOf is for a version of a dashboard, or of a question on one of these connections.
func SightOf(user server.User, connections []string) Sight {
	return Sight{UserID: user.ID, All: user.Role == server.RoleAdministrator, Connections: connections}
}

// condition is SQL for whether a version is visible. $2, $3 and $4 are its arguments.
func (s Sight) condition(kind library.Kind) string {
	const private = "(v.private_to IS NULL OR v.private_to = $2 OR $3)"
	if kind == library.Question {
		return "(" + private + " AND v.connection_id = ANY ($4::uuid[]))"
	}
	return "(" + private + " AND $4::uuid[] IS NULL)"
}

// Request is what somebody sends to restore a version.
type Request struct {
	// Version is the one that the person saw as the present one.
	Version int `json:"version"`
	// Preview does everything and then takes it back, to say what would happen.
	Preview bool `json:"preview"`
}

// ErrPreview ends the transaction of a preview, so that nothing of it stays.
var ErrPreview = errors.New("this was only a preview")

// Effects are what restoring a version does besides, in sentences for people. A preview answers with the same as the restore.
type Effects struct {
	// LeftOut is what does not come back.
	LeftOut []string `json:"left_out"`
	// Ends is what goes, or stops to work.
	Ends []string `json:"ends"`
	// Outside is who else sees or uses it, such as people without an account.
	Outside []string `json:"outside"`
}

// Wording is what the sentences about a change call the version that it leads to.
type Wording struct {
	// Version is that version, and Shown what others see of it.
	Version, Shown string
	// Unseen is whether it brings what nobody had on the screen here, so that a signed filter goes on only if it is certain that it
	// acts on the same.
	Unseen bool
}

// The changes that say what they end. What a person saves in an editor is on their screen.
var (
	Restoring = Wording{Version: "the version", Shown: "the restored version"}
	Importing = Wording{Version: "the new version", Shown: "the new version", Unseen: true}
)

// Complete makes empty lists of those that are missing, for the answer.
func (e *Effects) Complete() {
	for _, list := range []*[]string{&e.LeftOut, &e.Ends, &e.Outside} {
		if *list == nil {
			*list = []string{}
		}
	}
}

// Watch says what a change did that was made since somebody got it.
type Watch func(ctx context.Context, tx pgx.Tx) (Effects, error)

// Named is a person.
type Named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Facts say who saved a version, and when.
type Facts struct {
	Version int       `json:"version"`
	SavedAt time.Time `json:"saved_at"`
	// SavedBy is nil if nobody knows.
	SavedBy *Named `json:"saved_by"`
	// SavedWithToken is whether a program did it, with an access token.
	SavedWithToken bool `json:"saved_with_token"`
	// RestoredFrom is the version that it repeats, or nil.
	RestoredFrom *int `json:"restored_from"`
}

// Kept is an earlier version.
type Kept struct {
	Facts
	Content json.RawMessage
}

func (f *Facts) scan(row pgx.CollectableRow, more ...any) error {
	var id, name *string
	err := row.Scan(append([]any{&f.Version, &f.SavedAt, &id, &name, &f.SavedWithToken, &f.RestoredFrom}, more...)...)
	if id != nil {
		f.SavedBy = &Named{*id, *name}
	}
	return err
}

// Current returns the facts of what an item is now.
func Current(ctx context.Context, db access.DB, kind library.Kind, id string) (Facts, error) {
	items, _, _ := table(kind)
	rows, _ := db.Query(ctx, `
		SELECT i.version, i.updated_at, u.id::text, u.name, i.updated_with_token, i.restored_from
		FROM `+items+` i LEFT JOIN plotgres.users u ON u.id = `+library.EditorOf("i")+` WHERE i.id = $1`, id)
	facts, err := pgx.CollectExactlyOneRow(rows, func(row pgx.CollectableRow) (f Facts, err error) { return f, f.scan(row) })
	if errors.Is(err, pgx.ErrNoRows) {
		return facts, access.ErrNotFound
	}
	if err != nil {
		return facts, fmt.Errorf("find the present version: %w", err)
	}
	return facts, nil
}

func find(ctx context.Context, db access.DB, kind library.Kind, id string, sight Sight, condition string, number int) ([]Kept, error) {
	_, versions, reference := table(kind)
	rows, _ := db.Query(ctx, `
		SELECT v.version, v.saved_at, u.id::text, u.name, v.saved_with_token, v.restored_from, v.content::text
		FROM `+versions+` v LEFT JOIN plotgres.users u ON u.id = v.saved_by
		WHERE v.`+reference+` = $1 AND `+sight.condition(kind)+` AND `+condition, id, sight.UserID, sight.All, sight.Connections, number)
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (v Kept, err error) {
		var content string
		err = v.scan(row, &content)
		v.Content = json.RawMessage(content)
		return v, err
	})
	if err != nil {
		return nil, fmt.Errorf("find versions: %w", err)
	}
	return found, nil
}

// Find returns an earlier version, or access.ErrNotFound if it is gone or the user may not see it.
func Find(ctx context.Context, db access.DB, kind library.Kind, id string, sight Sight, version int) (Kept, error) {
	found, err := find(ctx, db, kind, id, sight, "v.version = $5", version)
	if err != nil {
		return Kept{}, err
	}
	if len(found) == 0 {
		return Kept{}, access.ErrNotFound
	}
	return found[0], nil
}

// Entry is a version as the API shows it.
type Entry[Content any] struct {
	Facts
	Content Content `json:"content"`
}

// Page is a part of the list of versions, the newest first.
type Page[Content any] struct {
	Versions []Entry[Content] `json:"versions"`
	// Hidden is whether there are others that the user may not see.
	Hidden     bool    `json:"hidden"`
	NextBefore *string `json:"next_before"`
}

// List returns a page of earlier versions. before is a version, and all on the page are older.
func List(ctx context.Context, db access.DB, kind library.Kind, id string, sight Sight, before int) (found []Kept, hidden bool, next *string, err error) {
	found, err = find(ctx, db, kind, id, sight, "v.version < $5 ORDER BY v.version DESC LIMIT "+strconv.Itoa(pageSize+1), before)
	if err != nil {
		return nil, false, nil, err
	}
	if len(found) > pageSize {
		found = found[:pageSize]
		last := strconv.Itoa(found[pageSize-1].Version)
		next = &last
	}
	_, versions, reference := table(kind)
	rows, _ := db.Query(ctx, "SELECT EXISTS (SELECT FROM "+versions+" v WHERE v."+reference+" = $1 AND NOT "+sight.condition(kind)+")", id, sight.UserID, sight.All, sight.Connections)
	if hidden, err = pgx.CollectExactlyOneRow(rows, pgx.RowTo[bool]); err != nil {
		return nil, false, nil, fmt.Errorf("look for hidden versions: %w", err)
	}
	return found, hidden, next, nil
}

// Before reads the parameter for the next page. isFirst is whether there is none, and the page begins with what the item is now.
func Before(r *http.Request) (version int, isFirst bool, err error) {
	given := r.URL.Query().Get("before")
	if given == "" {
		return 0, true, nil
	}
	if version, err = parse(given); err != nil {
		return 0, false, server.ErrInvalidCursor
	}
	return version, false, nil
}

// PathVersion returns the version in the address of a request.
func PathVersion(r *http.Request) (int, error) {
	version, err := parse(r.PathValue("version"))
	if err != nil {
		return 0, access.ErrNotFound
	}
	return version, nil
}

func parse(given string) (int, error) {
	version, err := strconv.ParseInt(given, 10, 32) // The column has as many bits.
	return int(version), err
}

// Existing returns which rows of a table are still there. Versions name what was deleted since. table is a constant of
// the program.
func Existing(ctx context.Context, db access.DB, table string, ids []string) (map[string]bool, error) {
	existing := map[string]bool{}
	if len(ids) == 0 {
		return existing, nil
	}
	rows, _ := db.Query(ctx, "SELECT id::text FROM "+table+" WHERE id = ANY ($1::uuid[])", ids)
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("find what still exists: %w", err)
	}
	for _, id := range found {
		existing[id] = true
	}
	return existing, nil
}
