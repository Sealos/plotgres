package library

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/server"
)

// Folder is a folder of the team. Everybody may know all of them.
type Folder = folder

// Folders returns all folders, the one at the top first.
func (s *Service) Folders(ctx context.Context) ([]Folder, error) {
	_, folders, err := readTree(ctx, s.db)
	return folders, err
}

// CreateFolder makes a folder. parentID is nil for one at the top.
func (s *Service) CreateFolder(r *http.Request, name string, parentID *string) (Folder, error) {
	return s.addFolder(r, folderInput{Name: &name, ParentID: parentID})
}

// Move puts items into a folder, which can be Personal. withQuestions takes the private questions on private
// dashboards along. The log has what was moved, because nothing else has it for a move between two folders of the team.
func (s *Service) Move(r *http.Request, items []Reference, folderID string, withQuestions bool) error {
	moved, err := s.moveItems(r, together{Items: items, WithQuestions: withQuestions}, folderID)
	if err != nil {
		return err
	}
	names := make([]string, len(moved))
	for i, item := range moved {
		names[i] = string(item.Kind) + " " + item.ID
	}
	s.info(r.Context(), "items moved", slog.String("folder_id", folderID), slog.Any("items", names))
	return nil
}

// ErrNoPlace is for something new that a program saves without a folder. In the web app, people see where it goes. A
// program could share something by accident.
var ErrNoPlace = server.Invalid("folder_required",
	"Say where to save it with folder_id: personal for the personal folder, or the identifier of a folder, where others see it too. The folders are at GET /folders, or in the tool list_folders.")

// ErrGoesOut is for a change by a token that others would get without opening Plotgres. It is the same for every reason,
// because the person may not know of all of them, such as the alert of a colleague.
var ErrGoesOut = &server.APIError{Status: http.StatusConflict, Code: "goes_out",
	Message: "What is here also leaves Plotgres by itself, or can do so again: through a public link, inside another site, or through a report or an alert that is not only for you. " +
		"A token cannot change that, because nobody would look at it before. This does not say what it is, because it can belong to someone else. " +
		"Make a new question or a new dashboard, or ask the person to change this one in Plotgres."}

// ErrOthersDepend is for a token that takes something away from others. It does not say from whom either.
var ErrOthersDepend = &server.APIError{Status: http.StatusConflict, Code: "others_depend",
	Message: "Others depend on what you want to move into the personal folder, and would lose it: through a public link, inside another site, through a report, an alert or a schedule that is not only for you, " +
		"or because a shared dashboard or question, or one that belongs to someone else, uses it. A token cannot take it away from them. The person can do it in Plotgres."}

// KeepInside returns ErrGoesOut if a token changes something that others get without opening Plotgres. A model can be
// led by what it reads, and must not be able to publish data in that way. People can: they see that something is
// public. A link or a report that stands still counts too, because it goes on when the dashboard is shared or restored,
// and nobody would know what changed meanwhile. Only what the person of the token gets from themselves does not count:
// a colleague did not ask this person for a message, also if it is their own report. The item is locked, or was written by
// the transaction.
func KeepInside(ctx context.Context, tx pgx.Tx, kind Kind, ids ...string) error {
	out, err := goesOut(ctx, tx, kind, ids)
	if err == nil && out {
		return ErrGoesOut
	}
	return err
}

// goesOut is false for whoever has no token.
func goesOut(ctx context.Context, tx pgx.Tx, kind Kind, ids []string) (out bool, err error) {
	if server.CurrentToken(ctx) == nil || len(ids) == 0 {
		return false, nil
	}
	boards, alerts := "d.id = ANY ($1)", "false"
	if kind == Question {
		if ids, err = withReaders(ctx, tx, ids); err != nil {
			return false, err
		}
		// It is on a dashboard, or gives the values for a filter there.
		boards = `d.id IN (
			SELECT c.dashboard_id FROM plotgres.cards c WHERE c.question_id = ANY ($1)
			UNION ALL
			SELECT f.dashboard_id FROM plotgres.choice_lists l JOIN plotgres.dashboard_filters f ON f.id = l.filter_id WHERE l.list_question_id = ANY ($1))`
		alerts = `EXISTS (SELECT FROM plotgres.alerts a JOIN plotgres.schedules s ON s.id = a.schedule_id
			WHERE a.question_id = ANY ($1) AND ` + notOnlyFor("plotgres.alert_destinations", "alert_id") + `)`
	}
	err = tx.QueryRow(ctx, `
		SELECT `+alerts+` OR EXISTS (SELECT FROM plotgres.dashboards d WHERE `+boards+` AND (
			EXISTS (SELECT FROM plotgres.share_links l WHERE l.dashboard_id = d.id AND (l.expires_at IS NULL OR l.expires_at > now()))
			OR EXISTS (SELECT FROM plotgres.embeds e WHERE e.dashboard_id = d.id)
			OR EXISTS (SELECT FROM plotgres.reports r JOIN plotgres.schedules s ON s.id = r.schedule_id
				WHERE r.dashboard_id = d.id AND `+notOnlyFor("plotgres.report_destinations", "report_id")+`)))`,
		ids, server.CurrentUser(ctx).ID).Scan(&out)
	if err != nil {
		return false, fmt.Errorf("find whether something leaves Plotgres: %w", err)
	}
	return out, nil
}

// notOnlyFor is SQL for whether the schedule s of a report or an alert belongs to somebody else than the user $2, or also
// tells others. Without a destination, it is only shown to its owner. A service token is nobody, so everything is of others.
func notOnlyFor(destinations, reference string) string {
	return `(s.owner_id <> $2 OR EXISTS (SELECT FROM ` + destinations + ` t JOIN plotgres.users u ON u.id = s.owner_id
		WHERE t.` + reference + ` = s.id AND NOT (t.channel = 'email' AND lower(t.recipient) = lower(u.email))))`
}

// keepForOthers returns ErrOthersDepend if a token has just made something private that others need. Cards on shared
// dashboards are refused for everybody, see checkPrivacy.
func keepForOthers(ctx context.Context, tx pgx.Tx, ids selection) error {
	if server.CurrentToken(ctx) == nil {
		return nil
	}
	for _, kind := range []Kind{Dashboard, Question} {
		if out, err := goesOut(ctx, tx, kind, ids[kind]); err != nil {
			return err
		} else if out {
			return ErrOthersDepend
		}
	}
	const byOthers = "(i.folder_id IS NOT NULL OR i.owner_id <> $2)"
	var needed bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT FROM plotgres.cards c JOIN plotgres.dashboards i ON i.id = c.dashboard_id WHERE c.question_id = ANY ($1) AND `+byOthers+`)
			OR EXISTS (SELECT FROM plotgres.choice_lists l JOIN plotgres.dashboard_filters f ON f.id = l.filter_id JOIN plotgres.dashboards i ON i.id = f.dashboard_id
				WHERE l.list_question_id = ANY ($1) AND `+byOthers+`)
			OR EXISTS (SELECT FROM plotgres.choice_lists l JOIN plotgres.questions i ON i.id = l.question_id WHERE l.list_question_id = ANY ($1) AND `+byOthers+`)
			OR EXISTS (SELECT FROM plotgres.builder_sources b JOIN plotgres.questions i ON i.id = b.question_id WHERE b.source_question_id = ANY ($1) AND `+byOthers+`)
			OR EXISTS (SELECT FROM plotgres.question_schedules t JOIN plotgres.schedules s ON s.id = t.schedule_id WHERE t.question_id = ANY ($1) AND s.owner_id <> $2)`,
		ids[Question], server.CurrentUser(ctx).ID).Scan(&needed)
	if err != nil {
		return fmt.Errorf("find who depends on something: %w", err)
	}
	if needed {
		return ErrOthersDepend
	}
	return nil
}

// FolderPath returns the folder with this path of names below another one, and makes what is missing. What is too deep for
// Plotgres stays in the last folder that fits. The request is that of an editor.
func FolderPath(ctx context.Context, tx pgx.Tx, parent string, path []string) (string, error) {
	folders, err := lockTree(ctx, tx)
	if err != nil {
		return "", err
	}
	at, err := folders.find(&parent)
	if err != nil {
		return "", err
	}
	for _, name := range path[:min(len(path), max(maxLevels-folders.level(at), 0))] {
		// In the way of PostgreSQL, which decides what is the same name.
		rows, _ := tx.Query(ctx, "SELECT id::text FROM plotgres.folders WHERE parent_id = $1 AND lower(name) = lower($2)", at, name)
		found, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return "", fmt.Errorf("find a folder: %w", err)
		}
		if len(found) > 0 {
			at = found[0]
			continue
		}
		if len(folders) > maxFolders {
			return "", errManyFolder
		}
		parent := at
		if err := tx.QueryRow(ctx, "INSERT INTO plotgres.folders (name, parent_id) VALUES ($1, $2) RETURNING id::text", name, parent).Scan(&at); err != nil {
			return "", fmt.Errorf("create a folder: %w", err)
		}
		folders[at] = folder{ID: at, Name: name, ParentID: &parent}
	}
	return at, nil
}

// Share moves private items into a folder of the team within a larger change. The person of the request administers
// Plotgres.
func Share(ctx context.Context, tx pgx.Tx, kind Kind, id, folderID string) error {
	table, _ := kind.table()
	i := item{Reference: Reference{kind, id}}
	err := tx.QueryRow(ctx, "UPDATE "+table+" SET folder_id = $2 WHERE id = $1 AND folder_id IS NULL RETURNING name", id, folderID).Scan(&i.name)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // It is shared already.
	}
	if err != nil {
		return fmt.Errorf("share an item: %w", err)
	}
	return record(ctx, tx, audit.LibraryShared, i)
}
