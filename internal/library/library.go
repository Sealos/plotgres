// Package library organises questions and dashboards: folders, tags and what is done with
// several of them at once. Folders never grant or restrict access to data. That stays with
// the connections, see the package access.
package library

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

// Top is the identifier of the team folder in which all others are. It always exists.
const Top = "00000000-0000-4000-8000-000000000001"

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
}

// New returns a Service. editing is the level that is needed to change a question of a kind,
// which the package questions knows. That one is built on this one.
func New(db *pgxpool.Pool, logger *slog.Logger, recheck access.Recheck, editing func(questionKind string) access.Level) *Service {
	return &Service{db, logger, recheck, editing}
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/folders", Access: server.SignedIn, Handler: http.HandlerFunc(s.listFolders)},
		{Method: http.MethodPost, Path: "/api/folders", Access: server.Editor, Handler: http.HandlerFunc(s.createFolder)},
		{Method: http.MethodPatch, Path: "/api/folders/{id}", Access: server.Editor, Handler: http.HandlerFunc(s.changeFolder)},
		{Method: http.MethodDelete, Path: "/api/folders/{id}", Access: server.Editor, Handler: http.HandlerFunc(s.deleteFolder)},
		{Method: http.MethodPost, Path: "/api/library/move", Access: server.Editor, Handler: http.HandlerFunc(s.move)},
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
