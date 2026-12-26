// Package dashboards owns arrangements of questions and texts.
package dashboards

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/versions"
)

// Service manages dashboards in the metadata database.
type Service struct {
	db       *pgxpool.Pool
	logger   *slog.Logger
	recheck  access.Recheck
	versions versions.Keeper
}

// New returns a Service.
func New(db *pgxpool.Pool, logger *slog.Logger, recheck access.Recheck, keeper versions.Keeper) *Service {
	return &Service{db, logger, recheck, keeper}
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/dashboards", Access: server.SignedIn, WhileLooking: true, Handler: http.HandlerFunc(s.list)},
		{Method: http.MethodPost, Path: "/api/dashboards", Access: server.Editor, Handler: http.HandlerFunc(s.create)},
		{Method: http.MethodGet, Path: "/api/dashboards/{id}", Access: server.SignedIn, WhileLooking: true, Handler: http.HandlerFunc(s.get)},
		{Method: http.MethodPut, Path: "/api/dashboards/{id}", Access: server.Editor, Handler: http.HandlerFunc(s.update)},
		{Method: http.MethodGet, Path: "/api/dashboards/{id}/versions", Access: server.Editor, Handler: http.HandlerFunc(s.listVersions)},
		{Method: http.MethodPost, Path: "/api/dashboards/{id}/versions/{version}/restore", Access: server.Editor, Handler: http.HandlerFunc(s.restoreVersion)},
		{Method: http.MethodPost, Path: "/api/dashboards/{id}/copy", Access: server.Editor, Handler: http.HandlerFunc(s.copy)},
		{Method: http.MethodGet, Path: "/api/questions/{id}/usage", Access: server.SignedIn, Handler: http.HandlerFunc(s.usageOfQuestion)},
		{Method: http.MethodGet, Path: "/api/dashboards/{id}/usage", Access: server.SignedIn, Handler: http.HandlerFunc(s.usageOfDashboard)},
		{Method: http.MethodGet, Path: "/api/dashboards/{id}/audience", Access: server.Editor, Handler: http.HandlerFunc(s.listBlind)},
		{Method: http.MethodGet, Path: "/api/first-steps", Access: server.Administrator, Handler: http.HandlerFunc(s.firstSteps)},
	}
}

// Summary is a dashboard in the list.
type Summary struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Description    string `json:"description"`
	RefreshSeconds *int   `json:"refresh_seconds"`
	// HideEvents leaves out the events on all of its charts.
	HideEvents bool            `json:"hide_events"`
	Version    int             `json:"version"`
	CreatedBy  questions.Named `json:"created_by"`
	// FolderID is library.Personal if only the owner and administrators may know about the dashboard.
	FolderID  string          `json:"folder_id"`
	Owner     questions.Named `json:"owner"`
	Tags      []string        `json:"tags"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
	// UpdatedBy is who changed it last, or nil if nobody knows.
	UpdatedBy *questions.Named `json:"updated_by"`
	// UpdatedWithToken is whether a program did it, with an access token.
	UpdatedWithToken bool `json:"updated_with_token"`
	// Favourite is whether the user who asks marked it.
	Favourite bool `json:"favourite"`
	// HasQuestions is whether a card shows a question that is not in the archive, for the first steps of a new installation.
	HasQuestions bool `json:"has_questions"`
}

type body struct {
	Summary
	Filters []filterBody `json:"filters"`
	// Tabs are there for everybody who may open the dashboard, as its name is.
	Tabs  []tab      `json:"tabs"`
	Cards []cardBody `json:"cards"` // in reading order
	// Ask has the names of administrators if the person has no access to a card.
	Ask []string `json:"ask,omitempty"`
	// clicksLeftOut is how many clicks a copy does not have.
	clicksLeftOut int
}

// selectSummaries returns the dashboards for which a condition is true, whose alias is d. $1 is the user
// who asks. What is in the archive is never there.
func selectSummaries(ctx context.Context, db access.DB, condition string, args ...any) ([]Summary, error) {
	rows, _ := db.Query(ctx, `
		SELECT d.id, d.name, d.description, d.refresh_seconds, d.hide_events, d.version, u.id, u.name, `+library.FolderOf("d")+`, o.id, o.name, `+library.TagsOf(library.Dashboard, "d.id")+`, d.created_at, d.updated_at, e.id, e.name, d.updated_with_token, `+library.FavouriteOf(library.Dashboard, "d.id", "$1")+`,
			EXISTS (SELECT FROM plotgres.cards c JOIN plotgres.questions q ON q.id = c.question_id WHERE c.dashboard_id = d.id AND q.archived_at IS NULL)
		FROM plotgres.dashboards d JOIN plotgres.users u ON u.id = d.created_by
		JOIN plotgres.users o ON o.id = `+library.OwnerOf("d")+`
		LEFT JOIN plotgres.users e ON e.id = `+library.EditorOf("d")+`
		WHERE d.archived_at IS NULL AND `+condition+`
		ORDER BY lower(d.name), d.id`, args...)
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (d Summary, err error) {
		var editorID, editorName *string
		err = row.Scan(&d.ID, &d.Name, &d.Description, &d.RefreshSeconds, &d.HideEvents, &d.Version, &d.CreatedBy.ID, &d.CreatedBy.Name, &d.FolderID, &d.Owner.ID, &d.Owner.Name, &d.Tags, &d.CreatedAt, &d.UpdatedAt, &editorID, &editorName, &d.UpdatedWithToken, &d.Favourite, &d.HasQuestions)
		d.UpdatedBy = questions.NamedOrNil(editorID, editorName)
		return d, err
	})
	if err != nil {
		return nil, fmt.Errorf("find dashboards: %w", err)
	}
	return found, nil
}

// List returns all dashboards that belong into the lists of a user.
func (s *Service) List(ctx context.Context, user server.User) ([]Summary, error) {
	return selectSummaries(ctx, s.db, library.Listed("d", "$1"), user.ID)
}

// ListOnly returns those of them that have one of the identifiers.
func ListOnly(ctx context.Context, db access.DB, user server.User, ids []string) ([]Summary, error) {
	return selectSummaries(ctx, db, library.Listed("d", "$1")+" AND d.id = ANY ($2)", user.ID, ids)
}

// list answers with the first dashboards, and whether there are more. Those are in the pages of /api/library/items.
func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	// The condition also limits how many there are.
	first := library.Listed("d", "$1") + ` AND d.id IN (SELECT d.id FROM plotgres.dashboards d WHERE ` + library.Listed("d", "$1") + ` ORDER BY lower(d.name), d.id LIMIT $2)`
	found, err := selectSummaries(ctx, s.db, first, user.ID, library.FirstPage+1)
	var rest library.Rest
	if err == nil {
		found, rest, err = library.CutFirstPage(ctx, s.db, user, nil, library.Dashboard, found)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteUnlessKnown(w, r, struct {
		Dashboards []Summary `json:"dashboards"`
		library.Rest
	}{found, rest})
}

// open returns a dashboard as this user may see it. tx must be a snapshot, or have
// locked the dashboard and its questions.
func open(ctx context.Context, tx pgx.Tx, user server.User, id string) (body, error) {
	found, err := selectSummaries(ctx, tx, "d.id = $2", user.ID, id)
	if err != nil {
		return body{}, err
	}
	if len(found) == 0 || !library.MaySee(user, found[0].FolderID, found[0].Owner.ID) {
		return body{}, access.ErrNotFound
	}
	cards, err := findCards(ctx, tx, id)
	if err != nil {
		return body{}, err
	}
	shown, err := show(ctx, tx, user, cards)
	if err != nil {
		return body{}, err
	}
	tabs, err := findTabs(ctx, tx, id)
	if err != nil {
		return body{}, err
	}
	filters, err := showFilters(ctx, tx, user, id, shown)
	if err != nil {
		return body{}, err
	}
	err = showClicks(ctx, tx, user, id, shown, filters)
	b := body{Summary: found[0], Filters: filters, Tabs: tabs, Cards: shown}
	if err == nil && slices.ContainsFunc(shown, func(c cardBody) bool { return c.Status == statusNoAccess }) {
		b.Ask, err = whomToAsk(ctx, tx)
	}
	return b, err
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) {
	id, err := access.PathID(r, "id")
	var dashboard body
	if err == nil {
		err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) {
			dashboard, err = open(r.Context(), tx, server.CurrentUser(r.Context()), id)
			return err
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, dashboard)
}

// input is a dashboard as an editor sends it, with all of its cards.
type input struct {
	Name           string `json:"name"`
	Description    string `json:"description"`
	RefreshSeconds *int   `json:"refresh_seconds"`
	HideEvents     bool   `json:"hide_events"`
	// Filters stay as they are if they are left out.
	Filters *[]filter `json:"filters"`
	// KnownFilters are the IDs of those that the editor had seen. Without it, none is removed.
	KnownFilters []string `json:"known_filters"`
	// Tabs are all of them, in their order. They stay as they are if they are left out.
	Tabs  *[]tab      `json:"tabs"`
	Cards []cardInput `json:"cards"`
	// FolderID is where a new dashboard goes, or empty for the folder at the top. It is ignored for others.
	FolderID string `json:"folder_id"`
	// Tags stay as they are if they are left out.
	Tags *[]string `json:"tags"`
	// KnownTags are those from which the editor began, see library.WriteTags.
	KnownTags []string `json:"known_tags"`
	// Version is the one that was edited. It is ignored for a new dashboard.
	Version int `json:"version"`
	// restores is the earlier version that this is, or nil. Its filters and tabs that are gone then get their identifiers back.
	restores *int
	// after is called at the end, still in the transaction, or nil. With an error, nothing stays.
	after func(ctx context.Context, tx pgx.Tx, saved body) error

	// tabs are those after the change, for programs whose cards get places.
	tabs []tab
	// keepsMappings is for a copy: a filter that stopped to fit its card goes along, so that the card says it there too.
	keepsMappings bool
}

func (in *input) validate() error {
	in.Name = strings.TrimSpace(in.Name)
	if err := errors.Join(
		server.CheckLine("name", in.Name, 1, 200),
		server.CheckText("description", in.Description, 0, 2000),
	); err != nil {
		return err
	}
	if in.RefreshSeconds != nil {
		if err := server.CheckNumber("refresh_seconds", *in.RefreshSeconds, 10, 86400); err != nil {
			return err
		}
	}
	if in.Tags != nil {
		tags, err := library.CleanTags(*in.Tags)
		if err != nil {
			return err
		}
		in.Tags = &tags
	}
	if in.Filters != nil {
		if err := validateFilters(*in.Filters); err != nil {
			return err
		}
	}
	if in.Tabs != nil {
		if err := validateTabs(*in.Tabs); err != nil {
			return err
		}
	}
	return validateCards(in.Cards)
}

// ErrVersionConflict is for a request that was made for another version of a dashboard.
var ErrVersionConflict = &server.APIError{Status: http.StatusConflict, Code: "version_conflict",
	Message: "Someone else changed this dashboard in the meantime. Load it again to see the changes."}

func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	s.save(w, r, http.StatusCreated, "dashboard created", insert)
}

func insert(ctx context.Context, tx pgx.Tx, in *input) (id string, err error) {
	folderID, err := library.Place(ctx, tx, in.FolderID)
	if err != nil {
		return "", err
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO plotgres.dashboards (name, description, refresh_seconds, folder_id, created_by, owner_id, updated_with_token, hide_events) VALUES ($1, $2, $3, $4, $5, $5, $6, $7) RETURNING id`,
		in.Name, in.Description, in.RefreshSeconds, folderID, server.CurrentUser(ctx).ID, server.CurrentToken(ctx) != nil, in.HideEvents).Scan(&id)
	return id, err
}

func (s *Service) update(w http.ResponseWriter, r *http.Request) {
	s.save(w, r, http.StatusOK, "dashboard updated", func(ctx context.Context, tx pgx.Tx, in *input) (string, error) {
		id, err := access.PathID(r, "id")
		if err != nil {
			return "", err
		}
		if err := lockVersion(ctx, tx, id, in.Version); err != nil {
			return "", err
		}
		return id, s.replace(ctx, tx, id, in)
	})
}

// replace changes the row of a dashboard. A service token leaves no name as that of the last editor.
func (s *Service) replace(ctx context.Context, tx pgx.Tx, id string, in *input) error {
	if err := KeepVersion(ctx, tx, s.versions, id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		UPDATE plotgres.dashboards
		SET name = $2, description = $3, refresh_seconds = $4, version = version + 1, updated_at = now(), updated_by = $5, updated_with_token = $6, restored_from = $7, hide_events = $8
		WHERE id = $1`, id, in.Name, in.Description, in.RefreshSeconds, server.CurrentUser(ctx).PersonID(), server.CurrentToken(ctx) != nil, in.restores, in.HideEvents)
	return err
}

// writeRow stores the row of a dashboard, and returns its identifier. It can also decide what the rest of the input is.
type writeRow func(ctx context.Context, tx pgx.Tx, in *input) (id string, err error)

func (s *Service) save(w http.ResponseWriter, r *http.Request, status int, event string, write writeRow) {
	var in input
	if !server.ReadJSON(w, r, &in) {
		return
	}
	var saved body
	err := in.validate()
	if err == nil {
		saved, err = s.store(r, status == http.StatusCreated, in, event, write)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, status, saved)
}

// store writes a dashboard. The input is valid, or becomes so in write.
func (s *Service) store(r *http.Request, isNew bool, given input, event string, write writeRow) (saved body, err error) {
	err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx, err := s.recheck(tx, r)
		if err != nil {
			return err
		}
		saved, _, err = put(ctx, tx, isNew, given, write)
		return err
	})
	if err != nil {
		return body{}, fmt.Errorf("save dashboard: %w", err)
	}
	s.info(r, event, saved.ID)
	return saved, nil
}

// put writes a dashboard in a transaction, after the user was checked. It also returns the identifiers of the cards, in the
// order of the input.
func put(ctx context.Context, tx pgx.Tx, isNew bool, in input, write writeRow) (saved body, ids []string, err error) {
	user := server.CurrentUser(ctx)
	id, err := write(ctx, tx, &in)
	if err != nil {
		return body{}, nil, err
	}
	if in.Tags != nil {
		if err := library.WriteTags(ctx, tx, library.Dashboard, id, isNew, *in.Tags, in.KnownTags); err != nil {
			return body{}, nil, err
		}
	}
	// Also before the first look at the questions, so that they stay the same from then on.
	if err := lockQuestions(ctx, tx, id); err != nil {
		return body{}, nil, err
	}
	// Also if the change removes the card that a link is for.
	shownTo, err := shownOutside(ctx, tx, id)
	if err != nil {
		return body{}, nil, err
	}
	old, err := findFilterState(ctx, tx, user, id)
	if err != nil {
		return body{}, nil, err
	}
	tabs, err := writeTabs(ctx, tx, id, in.Tabs, in.restores != nil)
	if err != nil {
		return body{}, nil, err
	}
	ids, err = writeCards(ctx, tx, user, id, old.cards, in.Cards, tabs)
	if err != nil {
		return body{}, nil, err
	}
	if err := removeTabs(ctx, tx, id, tabs); err != nil {
		return body{}, nil, err
	}
	if err := lockQuestions(ctx, tx, id); err != nil {
		return body{}, nil, err
	}
	if err := writeFilters(ctx, tx, user, id, old, in, ids); err != nil {
		return body{}, nil, err
	}
	clicksLeftOut, err := writeClicks(ctx, tx, user, id, in, ids)
	if err != nil {
		return body{}, nil, err
	}
	if saved, err = open(ctx, tx, user, id); err != nil {
		return body{}, nil, err
	}
	saved.clicksLeftOut = clicksLeftOut
	for _, action := range shownTo {
		if err := audit.Record(ctx, tx, audit.Event{Action: action, Actor: audit.CurrentUser(ctx), Target: audit.Dashboard(id, saved.Name)}); err != nil {
			return body{}, nil, err
		}
	}
	if in.after != nil {
		if err := in.after(ctx, tx, saved); err != nil {
			return body{}, nil, err
		}
	}
	return saved, ids, nil
}

// shownOutside returns how to record a change of a dashboard that has a public link or an embed, and is neither
// private nor in the archive. Its changes are in the audit log, because people without an account see them.
func shownOutside(ctx context.Context, tx pgx.Tx, id string) (actions []audit.Action, err error) {
	var public, embedded bool
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT FROM plotgres.share_links l WHERE l.dashboard_id = d.id), EXISTS (SELECT FROM plotgres.embeds e WHERE e.dashboard_id = d.id)
		FROM plotgres.dashboards d WHERE d.id = $1 AND `+access.Shared("d"), id).Scan(&public, &embedded)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("find who sees a dashboard from outside: %w", err)
	}
	if public {
		actions = append(actions, audit.PublicDashboardChanged)
	}
	if embedded {
		actions = append(actions, audit.EmbeddedDashboardChanged)
	}
	return actions, nil
}

func (s *Service) fail(w http.ResponseWriter, r *http.Request, err error) {
	server.WriteFailure(w, r, s.logger, err)
}

func (s *Service) info(r *http.Request, event, id string) {
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, event, append(server.RequestAttrs(r.Context()),
		slog.String("actor_id", server.CurrentUser(r.Context()).ID), slog.String("dashboard_id", id))...)
}
