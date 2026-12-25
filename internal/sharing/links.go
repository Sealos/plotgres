package sharing

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/events"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/retention"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	// tokenBytes makes guessing hopeless, however many links there are.
	tokenBytes = 32
	// maxLinks is how many links a dashboard can have that did not end yet.
	maxLinks      = 50
	maxExpiryDays = 3650
	pageSize      = 50
	// keptDays is how long a link that has ended stays in the lists.
	keptDays = 7
)

// Retention returns how long links are kept after their end.
func Retention() retention.Rule {
	return retention.Rule{Name: "ended public links", Table: "plotgres.share_links", Time: "expires_at", Days: keptDays}
}

func newToken() string {
	token := make([]byte, tokenBytes)
	_, _ = rand.Read(token) // It never fails.
	return base64.RawURLEncoding.EncodeToString(token)
}

func hashToken(token string) []byte {
	hash := sha256.Sum256([]byte(token))
	return hash[:]
}

type named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// link is a public link as its maker, the owner of the dashboard and administrators see it. Nobody sees its token again.
type link struct {
	ID        string `json:"id"`
	Dashboard named  `json:"dashboard"`
	// CardID is nil for the whole dashboard.
	CardID    *string    `json:"card_id"`
	CreatedBy named      `json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at"`
	// ShowLists is whether visitors see the values of the lists of the filters.
	ShowLists bool `json:"show_lists"`
	// Events are those that visitors see on charts over time.
	Events []events.Chosen `json:"events"`
	// Works is false if it is too old, or its maker may not share any more. It says nothing
	// about whether there are public links at all.
	Works bool `json:"works"`
	// Stopped is why the dashboard is shown to no visitor now, or nil. The link works again after that.
	Stopped *stop `json:"stopped"`
}

// stop is what happened to the dashboard of a link.
type stop string

const (
	stoppedPrivate stop = "private"
	stoppedArchive stop = "archive"
)

const selectLinks = `
	SELECT l.id::text, d.id::text, d.name, l.card_id::text, u.id::text, u.name, l.created_at, l.expires_at, l.show_lists, `

func selectLink() string {
	return selectLinks + access.ValidLink("true") + `,
		CASE WHEN d.archived_at IS NOT NULL THEN '` + string(stoppedArchive) + `' WHEN d.folder_id IS NULL THEN '` + string(stoppedPrivate) + `' END
	FROM plotgres.share_links l
	JOIN plotgres.dashboards d ON d.id = l.dashboard_id
	JOIN plotgres.users u ON u.id = l.created_by `
}

func scanLink(row pgx.CollectableRow) (l link, err error) {
	return l, row.Scan(&l.ID, &l.Dashboard.ID, &l.Dashboard.Name, &l.CardID, &l.CreatedBy.ID, &l.CreatedBy.Name, &l.CreatedAt, &l.ExpiresAt, &l.ShowLists, &l.Works, &l.Stopped)
}

// readLinks also has the events of each. The condition is what follows selectLink.
func readLinks(ctx context.Context, tx pgx.Tx, condition string, args ...any) ([]link, error) {
	rows, _ := tx.Query(ctx, selectLink()+condition, args...)
	links, err := pgx.CollectRows(rows, scanLink)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(links))
	for i, l := range links {
		ids[i] = l.ID
	}
	chosen, err := events.Links.Of(ctx, tx, ids...)
	for i, l := range links {
		if links[i].Events = chosen[l.ID]; links[i].Events == nil {
			links[i].Events = []events.Chosen{}
		}
	}
	return links, err
}

// listAll answers with a page of the links of everybody, the newest first.
func (s *Service) listAll(w http.ResponseWriter, r *http.Request) {
	links, next, err := func() ([]link, *string, error) {
		condition, args := "", []any{}
		if value, last, found := server.ParseCursor(r); found {
			at, timeErr := time.Parse(time.RFC3339Nano, value)
			id, idErr := access.ParseID(last)
			if timeErr != nil || idErr != nil {
				return nil, nil, server.ErrInvalidCursor
			}
			condition, args = "WHERE (l.created_at, l.id) < ($1, $2)", []any{at, id}
		}
		var links []link
		err := store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) {
			links, err = readLinks(r.Context(), tx, condition+fmt.Sprintf(" ORDER BY l.created_at DESC, l.id DESC LIMIT %d", pageSize+1), args...)
			return err
		})
		if err != nil || len(links) <= pageSize {
			return links, nil, err
		}
		links = links[:pageSize]
		last := links[pageSize-1]
		next := server.Cursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID)
		return links, &next, nil
	}()
	if err != nil {
		s.fail(w, r, fmt.Errorf("list public links: %w", err))
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Links      []link  `json:"links"`
		NextBefore *string `json:"next_before"`
	}{links, next})
}

// listOfDashboard answers with what an editor needs to share a dashboard. Everyone who may
// change it learns whether it is public, but only those who may withdraw a link see it, see mayWithdraw.
func (s *Service) listOfDashboard(w http.ResponseWriter, r *http.Request) {
	answer := struct {
		Enabled      bool     `json:"enabled"`
		EmbedOrigins []string `json:"embed_origins"`
		// Public is whether some link works now.
		Public bool `json:"public"`
		// Embedded is whether another site can show it now with signed tokens.
		Embedded bool `json:"embedded"`
		// Private is whether there cannot be one, because the dashboard is in a personal folder.
		Private bool `json:"private"`
		// FixedFilters are those that visitors of a new link could not change.
		FixedFilters []dashboards.FixedFilter `json:"fixed_filters"`
		// BlockedCards are those whose data they would never see.
		BlockedCards []dashboards.BlockedCard `json:"blocked_cards"`
		Links        []link                   `json:"links"`
	}{Links: []link{}}
	id, err := access.PathID(r, "id")
	if err == nil {
		err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) error {
			ctx, user := r.Context(), server.CurrentUser(r.Context())
			if err := library.RequireDashboard(ctx, tx, user, id); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, "SELECT folder_id IS NULL FROM plotgres.dashboards WHERE id = $1", id).Scan(&answer.Private); err != nil {
				return err
			}
			rows, _ := tx.Query(ctx, "SELECT l.id::text FROM plotgres.share_links l JOIN plotgres.dashboards d ON d.id = l.dashboard_id WHERE d.id = $1 AND "+mayWithdraw(user, "$2"), id, user.ID)
			own, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return err
			}
			now, err := s.current(ctx, tx)
			if err != nil {
				return err
			}
			answer.Enabled, answer.EmbedOrigins = now.Enabled, now.EmbedOrigins
			if answer.FixedFilters, answer.BlockedCards, err = dashboards.FixedForVisitors(ctx, tx, user, id); err != nil {
				return err
			}
			signed, err := s.embeddingOn(ctx, tx)
			if err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, "SELECT $2 AND EXISTS (SELECT FROM plotgres.embeds e JOIN plotgres.users u ON u.id = e.created_by WHERE e.dashboard_id = $1 AND "+access.ValidEmbed("true")+")",
				id, signed).Scan(&answer.Embedded); err != nil {
				return err
			}
			links, err := readLinks(ctx, tx, "WHERE l.dashboard_id = $1 ORDER BY l.created_at DESC, l.id DESC", id)
			for _, l := range links {
				answer.Public = answer.Public || now.Enabled && l.Works
				if slices.Contains(own, l.ID) {
					answer.Links = append(answer.Links, l)
				}
			}
			return err
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("list the public links of a dashboard: %w", err))
		return
	}
	server.WriteJSON(w, http.StatusOK, answer)
}

var (
	errOff = &server.APIError{Status: http.StatusForbidden, Code: "public_links_off",
		Message: "Public links are turned off. An administrator can turn them on in the settings."}
	errNoAccess = server.Invalid("share_no_access",
		"You do not have access to every card that this link would show. Only someone who has can make it public.")
	errNothing = server.Invalid("share_nothing",
		"There is nothing that this link could show. The connections of these cards do not allow public links, or their questions are gone.")
	errPrivate = &server.APIError{Status: http.StatusConflict, Code: "private_dashboard",
		Message: "This dashboard is private. Move it to a folder of the team before you make a public link."}
	errUnknownCard = server.Invalid("invalid_card", "Choose a card of this dashboard.")
	errTooMany     = server.Invalid("too_many_links", fmt.Sprintf("A dashboard can have at most %d public links. Withdraw one first.", maxLinks))
	// The other two are for people who do not see all of the links.
	errTooManyOfAll = server.Invalid("too_many_links",
		fmt.Sprintf("A dashboard can have at most %d public links, and other people made some of those of this one. Withdraw one of yours, or ask the owner of the dashboard or an administrator to withdraw one.", maxLinks))
	errTooManyOfOthers = server.Invalid("too_many_links",
		fmt.Sprintf("A dashboard can have at most %d public links, and other people made all of those of this one. Ask the owner of the dashboard or an administrator to withdraw one.", maxLinks))
)

type linkInput struct {
	// CardID is nil for the whole dashboard.
	CardID *string `json:"card_id"`
	// ExpiresInDays is nil for a link without an end.
	ExpiresInDays *int `json:"expires_in_days"`
	// ShowLists lets visitors see all values of the lists of the filters.
	ShowLists bool `json:"show_lists"`
	// Events are those that visitors see: what whoever makes the link has read, and no later ones.
	Events []events.Read `json:"events"`
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	var in linkInput
	if !server.ReadJSON(w, r, &in) {
		return
	}
	token := newToken()
	var made link
	err := func() error {
		dashboardID, err := access.PathID(r, "id")
		if err != nil {
			return err
		}
		if in.ExpiresInDays != nil {
			if err := server.CheckNumber("expires_in_days", *in.ExpiresInDays, 1, maxExpiryDays); err != nil {
				return err
			}
		}
		if in.CardID != nil {
			id, err := access.ParseID(*in.CardID)
			if err != nil {
				return errUnknownCard
			}
			in.CardID = &id
		}
		return store.InTx(r.Context(), s.db, func(tx pgx.Tx) (err error) {
			ctx, err := s.recheck(tx, r)
			if err != nil {
				return err
			}
			made, err = s.insert(ctx, tx, dashboardID, in, hashToken(token))
			return err
		})
	}()
	if err != nil {
		s.fail(w, r, fmt.Errorf("create a public link: %w", err))
		return
	}
	s.info(r, "public link created", made.ID)
	server.WriteJSON(w, http.StatusCreated, struct {
		Link link `json:"link"`
		// Token is what opens it. This is the only time that anyone sees it.
		Token string `json:"token"`
	}{made, token})
}

func (s *Service) insert(ctx context.Context, tx pgx.Tx, dashboardID string, in linkInput, tokenHash []byte) (link, error) {
	now, err := s.current(ctx, tx)
	if err != nil {
		return link{}, err
	}
	if !now.Enabled {
		return link{}, errOff
	}
	if len(in.Events) > 0 { // Otherwise it would wait for whoever changes folders without a reason.
		if err := library.KeepFolders(ctx, tx); err != nil {
			return link{}, err
		}
	}
	// The lock keeps its cards as they are, and others from making links at the same time.
	var isPrivate bool
	err = tx.QueryRow(ctx, "SELECT folder_id IS NULL FROM plotgres.dashboards WHERE id = $1 FOR NO KEY UPDATE", dashboardID).Scan(&isPrivate)
	if isNoRows(err) {
		return link{}, access.ErrNotFound
	}
	if err == nil {
		err = library.RequireDashboard(ctx, tx, server.CurrentUser(ctx), dashboardID)
	}
	if err != nil {
		return link{}, err
	}
	if isPrivate {
		return link{}, errPrivate
	}
	if err := checkCards(ctx, tx, dashboardID, in.CardID); err != nil {
		return link{}, err
	}
	if err := checkCount(ctx, tx, dashboardID); err != nil {
		return link{}, err
	}
	var id string
	err = tx.QueryRow(ctx, `
		INSERT INTO plotgres.share_links (token_hash, dashboard_id, card_id, created_by, expires_at, show_lists)
		VALUES ($1, $2, $3, $4, now() + make_interval(days => $5), $6) RETURNING id::text`,
		tokenHash, dashboardID, in.CardID, server.CurrentUser(ctx).ID, in.ExpiresInDays, in.ShowLists).Scan(&id)
	if err != nil {
		return link{}, err
	}
	if err := events.Links.Choose(ctx, tx, id, dashboardID, in.Events); err != nil {
		return link{}, err
	}
	made, err := readLinks(ctx, tx, "WHERE l.id = $1", id)
	if err != nil {
		return link{}, err
	}
	return made[0], record(ctx, tx, audit.ShareLinkCreated, made[0])
}

// checkCount refuses another link if there are too many that did not end yet. The caller has
// locked the dashboard.
func checkCount(ctx context.Context, tx pgx.Tx, dashboardID string) error {
	user := server.CurrentUser(ctx)
	var count, own int
	err := tx.QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE `+mayWithdraw(user, "$2")+`)
		FROM plotgres.share_links l JOIN plotgres.dashboards d ON d.id = l.dashboard_id
		WHERE d.id = $1 AND (l.expires_at IS NULL OR l.expires_at > now())`, dashboardID, user.ID).Scan(&count, &own)
	switch {
	case err != nil:
		return err
	case count < maxLinks:
		return nil
	case own == count:
		return errTooMany
	case own > 0:
		return errTooManyOfAll
	}
	return errTooManyOfOthers
}

// checkCards makes sure that whoever makes a link can see all that it would show. Cards whose
// connection is closed to visitors are never shown, so they only matter if there is no other.
func checkCards(ctx context.Context, tx pgx.Tx, dashboardID string, cardID *string) error {
	rows, _ := tx.Query(ctx, `
		SELECT c.kind, q.connection_id::text
		FROM plotgres.cards c LEFT JOIN plotgres.questions q ON q.id = c.question_id AND q.archived_at IS NULL
		WHERE c.dashboard_id = $1 AND ($2::uuid IS NULL OR c.id = $2)`, dashboardID, cardID)
	type card struct {
		kind         string
		connectionID *string // nil for a text, and if the question was deleted or is in the archive
	}
	cards, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (c card, err error) { return c, row.Scan(&c.kind, &c.connectionID) })
	if err != nil {
		return err
	}
	if len(cards) == 0 && cardID != nil {
		return errUnknownCard
	}
	user := server.CurrentUser(ctx)
	mine, err := access.All(ctx, tx, user)
	if err != nil {
		return err
	}
	// The link itself is not needed for this, only that there is one.
	user.Link = &server.Link{}
	public, err := access.All(ctx, tx, user)
	if err != nil {
		return err
	}
	questions, shown := 0, 0
	for _, c := range cards {
		if c.kind == "question" {
			questions++
		}
		if c.connectionID == nil {
			continue
		}
		if !mine.Of(*c.connectionID).Allows(access.View) {
			return errNoAccess
		}
		if public.Of(*c.connectionID).Allows(access.View) {
			shown++
		}
	}
	if questions > 0 && shown == 0 {
		return errNothing
	}
	return nil
}

// mayWithdraw is SQL for whether a user may end the link l to the dashboard d. id is the parameter with their identifier.
// That is whoever made the link, and whoever decides who sees the dashboard, as in package library: its owner, while they
// may edit it, and administrators.
func mayWithdraw(user server.User, id string) string {
	switch user.Role {
	case server.RoleAdministrator:
		return "(" + id + "::uuid IS NOT NULL)"
	case server.RoleEditor:
		return "(l.created_by = " + id + " OR " + library.OwnerOf("d") + " = " + id + ")"
	case server.RoleViewer:
	}
	return "(l.created_by = " + id + ")"
}

// findOwn returns a link that the user may withdraw. lock comes at the end of the SQL.
func findOwn(ctx context.Context, tx pgx.Tx, id, lock string) (link, error) {
	user := server.CurrentUser(ctx)
	rows, _ := tx.Query(ctx, selectLink()+"WHERE l.id = $1 AND "+mayWithdraw(user, "$2")+" "+lock, id, user.ID)
	found, err := pgx.CollectExactlyOneRow(rows, scanLink)
	if isNoRows(err) {
		return link{}, access.ErrNotFound
	}
	return found, err
}

// revoke deletes a link. Queries that run through it end within a second.
func (s *Service) revoke(w http.ResponseWriter, r *http.Request) {
	id, err := access.PathID(r, "id")
	if err == nil {
		err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
			ctx, err := s.recheck(tx, r)
			if err != nil {
				return err
			}
			found, err := findOwn(ctx, tx, id, "FOR UPDATE OF l")
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "DELETE FROM plotgres.share_links WHERE id = $1", id); err != nil {
				return err
			}
			return record(ctx, tx, audit.ShareLinkRevoked, found)
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("revoke a public link: %w", err))
		return
	}
	s.info(r, "public link revoked", id)
	w.WriteHeader(http.StatusNoContent)
}

func record(ctx context.Context, tx pgx.Tx, action audit.Action, l link) error {
	event := audit.Event{Action: action, Actor: audit.CurrentUser(ctx), Target: audit.Dashboard(l.Dashboard.ID, l.Dashboard.Name)}
	add := func(field, value string) {
		event.Changes = append(event.Changes, audit.Change{Field: field, New: &value})
	}
	add("share_link", l.ID) // The history of queries has it too.
	if l.CardID != nil {
		add("share_card", *l.CardID)
	}
	if l.ExpiresAt != nil {
		add("expires_at", l.ExpiresAt.UTC().Format(time.RFC3339))
	}
	if l.ShowLists {
		add("share_lists", "true")
	}
	if len(l.Events) > 0 {
		add("share_events", strconv.Itoa(len(l.Events)))
	}
	if action == audit.ShareLinkRevoked && l.CreatedBy.ID != server.CurrentUser(ctx).ID {
		add("share_link_maker", l.CreatedBy.Name)
	}
	return audit.Record(ctx, tx, event)
}

func (s *Service) info(r *http.Request, event, id string) {
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, event, append(server.RequestAttrs(r.Context()),
		slog.String("actor_id", server.CurrentUser(r.Context()).ID), slog.String("share_link_id", id))...)
}
