// Package library organises questions and dashboards: folders, tags and what is done with
// several of them at once. Folders never grant or restrict access to data. That stays with
// the connections, see the package access.
package library

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

// Top is the identifier of the team folder in which all others are. It always exists.
const Top = "00000000-0000-4000-8000-000000000001"

// Personal stands for the personal folder of the owner of an item. It has no row of its own: such
// an item has no folder. Only its owner and administrators may know that it exists.
const Personal = "personal"

// FolderOf is SQL for the folder of an item as the API has it, and OwnerOf for its owner. The
// argument is the alias of its table.
func FolderOf(alias string) string {
	return "coalesce(" + alias + ".folder_id::text, '" + Personal + "')"
}

// OwnerOf is the identifier of the owner in SQL.
func OwnerOf(alias string) string {
	return "coalesce(" + alias + ".owner_id, " + alias + ".created_by)"
}

// MaySeeSQL is MaySee in SQL, for everybody but visitors with a public link: those see what access.Shared says. The
// arguments are SQL too: the alias of the table, the identifier of the user, and whether they are an administrator. What is
// private always has an owner_id.
func MaySeeSQL(alias, user, administrator string) string {
	return "(" + alias + ".folder_id IS NOT NULL OR " + alias + ".owner_id = " + user + " OR " + administrator + ")"
}

// Listed is SQL for whether an item belongs into the lists of a user, whose identifier is the
// second argument. Administrators find what is private to others with a list of its own.
func Listed(alias, user string) string {
	return "(" + alias + ".archived_at IS NULL AND " + MaySeeSQL(alias, user, "false") + ")"
}

// EditorOf is the identifier of who changed an item last, in SQL. It is null if nobody knows: older versions
// did not record it.
func EditorOf(alias string) string {
	return "coalesce(" + alias + ".updated_by, CASE WHEN " + alias + ".version = 1 THEN " + alias + ".created_by END)"
}

// MaySee reports whether a user may know about an item with this folder and owner. For a question,
// they also need access to its connection. A visitor with a public link sees nothing that is private, also if
// the person who made the link does. An administrator who looks as the owner has the ID of nobody.
func MaySee(user server.User, folder, ownerID string) bool {
	if user.Link != nil {
		return folder != Personal
	}
	return folder != Personal || ownerID == user.ID || user.Role == server.RoleAdministrator // Which no token has.
}

// RequireQuestion returns access.ErrNotFound if a user may not know about a question any more, or if it is in
// the archive. It does
// not look at the connection. It is for work that began when they still could.
func RequireQuestion(ctx context.Context, db access.DB, user server.User, id string) error {
	return require(ctx, db, user, Question, id)
}

// RequireDashboard is the same for a dashboard.
func RequireDashboard(ctx context.Context, db access.DB, user server.User, id string) error {
	return require(ctx, db, user, Dashboard, id)
}

func require(ctx context.Context, db access.DB, user server.User, kind Kind, id string) error {
	return requireAs(ctx, db, kind, id, func(folder, owner string) bool { return MaySee(user, folder, owner) })
}

func requireAs(ctx context.Context, db access.DB, kind Kind, id string, allows func(folder, owner string) bool) error {
	batch := &pgx.Batch{}
	check := queueRequired(batch, kind, id, allows)
	if err := db.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("find who may see a %s: %w", kind, err)
	}
	return check()
}

// QueueRequireDashboard is RequireDashboard in a batch. The function that it returns is for after the batch.
func QueueRequireDashboard(batch *pgx.Batch, user server.User, id string) (check func() error) {
	return queueRequired(batch, Dashboard, id, func(folder, owner string) bool { return MaySee(user, folder, owner) })
}

func queueRequired(batch *pgx.Batch, kind Kind, id string, allows func(folder, owner string) bool) (check func() error) {
	table, _ := kind.table()
	allowed := false
	batch.Queue("SELECT "+FolderOf("i")+", "+OwnerOf("i")+"::text FROM "+table+" i WHERE i.id = $1 AND i.archived_at IS NULL", id).Query(func(rows pgx.Rows) error {
		var folder, owner string
		_, err := pgx.ForEachRow(rows, []any{&folder, &owner}, func() error {
			allowed = allows(folder, owner)
			return nil
		})
		return err
	})
	return func() error {
		if !allowed {
			return access.ErrNotFound
		}
		return nil
	}
}

// MaySend reports whether what somebody sees of an item may go to other people because of them. It is
// stricter than MaySee: what is private is only for its owner to send, also if an administrator can open it.
func MaySend(userID, folder, ownerID string) bool { return folder != Personal || ownerID == userID }

// RequireToSend is RequireDashboard with the rule of MaySend.
func RequireToSend(ctx context.Context, db access.DB, user server.User, dashboardID string) error {
	return requireAs(ctx, db, Dashboard, dashboardID, func(folder, owner string) bool { return MaySend(user.ID, folder, owner) })
}

// CountSchedules returns how many schedules of questions a user has, for a limit. table has their schedule_id and
// question_id. Those that stand still because the question is in the archive, or whose question the user cannot
// see any more, do not count: the user could not find them to remove one.
func CountSchedules(ctx context.Context, db access.DB, user server.User, table string) (int, error) {
	levels, err := access.All(ctx, db, user)
	if err != nil {
		return 0, err
	}
	rows, _ := db.Query(ctx, `
		SELECT count(*) FROM `+table+` t
		JOIN plotgres.schedules s ON s.id = t.schedule_id
		JOIN plotgres.questions q ON q.id = t.question_id
		WHERE s.owner_id = $1 AND q.connection_id = ANY ($2) AND q.archived_at IS NULL AND `+MaySeeSQL("q", "$1", "$3"),
		user.ID, levels.Allowing(access.View), user.Role == server.RoleAdministrator)
	return pgx.CollectExactlyOneRow(rows, pgx.RowTo[int])
}

// Kind is what an item of the library is.
type Kind string

// The kinds, as the API has them.
const (
	Question  Kind = "question"
	Dashboard Kind = "dashboard"
)

// table returns the names of the table of a kind and of the column that refers to it.
func (k Kind) table() (table, reference string) {
	return "plotgres." + string(k) + "s", string(k) + "_id"
}

// Service manages folders and tags.
type Service struct {
	db      *pgxpool.Pool
	logger  *slog.Logger
	recheck access.Recheck
	editing func(questionKind string) access.Level
	content Content
}

// Content is told in the transaction of a change what happens to an item, because more belongs to it than this
// package knows: to a question a schedule with its result, alerts, and what it asks, and to a dashboard its reports.
type Content interface {
	QuestionArchived(ctx context.Context, tx pgx.Tx, questionID string) error
	QuestionRestored(ctx context.Context, tx pgx.Tx, questionID string) error
	// QuestionDeleted is called before a question is deleted for good.
	QuestionDeleted(ctx context.Context, tx pgx.Tx, questionID string) error
	// The same for dashboards.
	DashboardArchived(ctx context.Context, tx pgx.Tx, dashboardID string) error
	DashboardRestored(ctx context.Context, tx pgx.Tx, dashboardID string) error
	DashboardDeleted(ctx context.Context, tx pgx.Tx, dashboardID string) error
	// DashboardChanging is called before a dashboard gets another version. It is locked.
	DashboardChanging(ctx context.Context, tx pgx.Tx, dashboardID string) error
	// CopyQuestion makes a private copy for somebody else, without a schedule and alerts, and returns its identifier.
	CopyQuestion(ctx context.Context, tx pgx.Tx, questionID, ownerID string) (string, error)
}

// New returns a Service. editing is the level that is needed to change a question of a kind,
// which the package questions knows. That one is built on this one.
func New(db *pgxpool.Pool, logger *slog.Logger, recheck access.Recheck, editing func(questionKind string) access.Level, content Content) *Service {
	return &Service{db, logger, recheck, editing, content}
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/folders", Access: server.SignedIn, WhileLooking: true, Handler: http.HandlerFunc(s.listFolders)},
		{Method: http.MethodPost, Path: "/api/folders", Access: server.Editor, Handler: http.HandlerFunc(s.createFolder)},
		{Method: http.MethodPatch, Path: "/api/folders/{id}", Access: server.Editor, Handler: http.HandlerFunc(s.changeFolder)},
		{Method: http.MethodGet, Path: "/api/folders/{id}/usage", Access: server.Editor, Handler: http.HandlerFunc(s.usageOfFolder)},
		{Method: http.MethodDelete, Path: "/api/folders/{id}", Access: server.Editor, Handler: http.HandlerFunc(s.deleteFolder)},
		{Method: http.MethodPost, Path: "/api/library/move", Access: server.Editor, Handler: http.HandlerFunc(s.move)},
		{Method: http.MethodPost, Path: "/api/library/move/preview", Access: server.Editor, Handler: http.HandlerFunc(s.previewMove)},
		{Method: http.MethodPost, Path: "/api/library/transfer", Access: server.Editor, Handler: http.HandlerFunc(s.transfer)},
		{Method: http.MethodPost, Path: "/api/library/transfer/preview", Access: server.Editor, Handler: http.HandlerFunc(s.previewTransfer)},
		{Method: http.MethodGet, Path: "/api/library/owners", Access: server.Editor, Handler: http.HandlerFunc(s.listOwners)},
		{Method: http.MethodGet, Path: "/api/library/private", Access: server.Administrator, Handler: http.HandlerFunc(s.listPrivate)},
		{Method: http.MethodDelete, Path: "/api/questions/{id}", Access: server.Editor, Handler: s.archiveOne(Question)},
		{Method: http.MethodDelete, Path: "/api/dashboards/{id}", Access: server.Editor, Handler: s.archiveOne(Dashboard)},
		{Method: http.MethodPost, Path: "/api/library/archive", Access: server.Editor, Handler: http.HandlerFunc(s.archive)},
		{Method: http.MethodGet, Path: "/api/library/archive", Access: server.Editor, Handler: http.HandlerFunc(s.listArchive)},
		{Method: http.MethodPost, Path: "/api/library/restore", Access: server.Editor, Handler: http.HandlerFunc(s.restore)},
		{Method: http.MethodPost, Path: "/api/library/delete", Access: server.Editor, Handler: http.HandlerFunc(s.deleteForGood)},
		{Method: http.MethodPost, Path: "/api/library/favourite", Access: server.SignedIn, Handler: http.HandlerFunc(s.favourite)},
		{Method: http.MethodGet, Path: "/api/library/search", Access: server.SignedIn, WhileLooking: true, Handler: http.HandlerFunc(s.search)},
		{Method: http.MethodPost, Path: "/api/tags/rename", Access: server.Administrator, Handler: http.HandlerFunc(s.renameTag)},
	}
}

func (s *Service) fail(w http.ResponseWriter, r *http.Request, err error) {
	server.WriteFailure(w, r, s.logger, err)
}

func (s *Service) info(ctx context.Context, event string, attrs ...slog.Attr) {
	s.logger.LogAttrs(ctx, slog.LevelInfo, event, append(append(server.RequestAttrs(ctx),
		slog.String("actor_id", server.CurrentUser(ctx).ID)), attrs...)...)
}
