package library

import (
	"context"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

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
// dashboards along.
func (s *Service) Move(r *http.Request, items []Reference, folderID string, withQuestions bool) error {
	return s.moveItems(r, together{Items: items, WithQuestions: withQuestions}, folderID)
}

// ErrGoesOut is for a change by a token that people outside of Plotgres would see at once.
var ErrGoesOut = &server.APIError{Status: http.StatusConflict, Code: "goes_out",
	Message: "What is here also leaves Plotgres by itself: through a public link, a report or an alert to others. A token cannot change that, because nobody would look at it before. " +
		"Make a new question or a new dashboard, or ask the person to change this one in Plotgres."}

// KeepInside returns ErrGoesOut if a token changes something that others get without opening Plotgres. A model can be
// led by what it reads, and must not be able to publish data in that way. People can: they see that something is
// public. A link or a report that stands still counts too, because it goes on when the dashboard is shared or restored,
// and nobody would know what changed meanwhile. What goes only to its own person does not count. The item is locked, or
// was written by the transaction.
func KeepInside(ctx context.Context, tx pgx.Tx, kind Kind, ids ...string) error {
	if server.CurrentToken(ctx) == nil {
		return nil
	}
	boards, alerts := "d.id = ANY ($1)", "false"
	if kind == Question {
		// It is on a dashboard, or gives the values for a filter there.
		boards = `d.id IN (
			SELECT c.dashboard_id FROM plotgres.cards c WHERE c.question_id = ANY ($1)
			UNION ALL
			SELECT f.dashboard_id FROM plotgres.choice_lists l JOIN plotgres.dashboard_filters f ON f.id = l.filter_id WHERE l.list_question_id = ANY ($1))`
		alerts = `EXISTS (SELECT FROM plotgres.alerts a JOIN plotgres.alert_destinations t ON t.alert_id = a.schedule_id
			JOIN plotgres.schedules s ON s.id = a.schedule_id JOIN plotgres.users u ON u.id = s.owner_id
			WHERE a.question_id = ANY ($1) AND ` + toOthers + `)`
	}
	var goesOut bool
	err := tx.QueryRow(ctx, `
		SELECT `+alerts+` OR EXISTS (SELECT FROM plotgres.dashboards d WHERE `+boards+` AND (
			EXISTS (SELECT FROM plotgres.share_links l WHERE l.dashboard_id = d.id AND (l.expires_at IS NULL OR l.expires_at > now()))
			OR EXISTS (SELECT FROM plotgres.reports r JOIN plotgres.report_destinations t ON t.report_id = r.schedule_id
				JOIN plotgres.schedules s ON s.id = r.schedule_id JOIN plotgres.users u ON u.id = s.owner_id
				WHERE r.dashboard_id = d.id AND `+toOthers+`)))`, ids).Scan(&goesOut)
	if err != nil {
		return fmt.Errorf("find whether something leaves Plotgres: %w", err)
	}
	if goesOut {
		return ErrGoesOut
	}
	return nil
}

// toOthers is SQL for whether a message to the destination t goes to somebody else than the user u, who sends it.
const toOthers = "NOT (t.channel = 'email' AND lower(t.recipient) = lower(u.email))"
