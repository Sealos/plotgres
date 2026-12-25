// Package themes has the colours that people chose for themselves, and the themes that they made. A theme is three
// colours, from which the browser works out all others. Nobody sees those of somebody else.
package themes

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	// maxOwn is how many themes a person can make.
	maxOwn = 20

	normalContrast = "normal"
	highContrast   = "high"
)

// ready are the themes that everybody has. The web app has their colours, in web/src/theme/themes.ts, and the first
// one is the default. The database has the same list.
var ready = []string{"butter", "fjord", "meadow", "lilac", "rose", "ink"}

var (
	errNotFound = &server.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such theme. It may have been deleted already."}
	errTooMany  = &server.APIError{Status: http.StatusConflict, Code: "too_many_themes", Message: fmt.Sprintf("You can have at most %d themes of your own. Delete one first.", maxOwn)}
	errChoice   = server.Invalid("invalid_choice", "Name one of the ready themes, or one of your own by its id.")
)

// Service stores the themes.
type Service struct {
	db           *pgxpool.Pool
	logger       *slog.Logger
	checkSession func(tx pgx.Tx, r *http.Request) error
}

// New returns a Service. checkSession refuses a request whose session ended, in the transaction of its change, which has locked the user.
func New(db *pgxpool.Pool, logger *slog.Logger, checkSession func(tx pgx.Tx, r *http.Request) error) *Service {
	return &Service{db: db, logger: logger, checkSession: checkSession}
}

// Routes returns the endpoints of this package. Everybody has them for themselves only.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/account/themes", Access: server.SignedIn, Handler: http.HandlerFunc(s.list)},
		{Method: http.MethodPost, Path: "/api/account/themes", Access: server.SignedIn, Handler: http.HandlerFunc(s.create)},
		{Method: http.MethodPut, Path: "/api/account/themes/chosen", Access: server.SignedIn, Handler: http.HandlerFunc(s.choose)},
		{Method: http.MethodPut, Path: "/api/account/themes/{id}", Access: server.SignedIn, Handler: http.HandlerFunc(s.update)},
		{Method: http.MethodDelete, Path: "/api/account/themes/{id}", Access: server.SignedIn, Handler: http.HandlerFunc(s.delete)},
	}
}

// Own is a theme that a person made.
type Own struct {
	ID string `json:"id"`
	Theme
}

// Chosen is what a person uses: a ready theme, or one of their own.
type Chosen struct {
	Ready string `json:"ready,omitempty"`
	Own   *Own   `json:"own,omitempty"`
}

// Default is what somebody uses who chose nothing.
func Default() Chosen { return Chosen{Ready: ready[0]} }

// Querier is a pool or a transaction.
type Querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// contrastOf turns the column of t into the word of a document.
const contrastOf = "CASE WHEN t.high_contrast THEN '" + highContrast + "' ELSE '" + normalContrast + "' END"

// ChosenBy returns what a person uses.
func ChosenBy(ctx context.Context, db Querier, userID string) (Chosen, error) {
	var (
		chosen Chosen
		id     *string
		own    Own
	)
	err := db.QueryRow(ctx, `
		SELECT u.ready_theme, t.id::text, coalesce(t.name, ''), coalesce(t.accent, ''), coalesce(t.ground, ''), coalesce(t.rail, ''), `+contrastOf+`
		FROM plotgres.users u LEFT JOIN plotgres.user_themes t ON t.id = u.own_theme_id
		WHERE u.id = $1`, userID).Scan(&chosen.Ready, &id, &own.Name, &own.Accent, &own.Ground, &own.Rail, &own.Contrast)
	if err != nil {
		return Chosen{}, fmt.Errorf("find the theme of a user: %w", err)
	}
	if id != nil {
		own.ID = *id
		return Chosen{Own: &own}, nil
	}
	return chosen, nil
}

// state is the answer to every request, so that the page needs no second one.
type state struct {
	Chosen Chosen `json:"chosen"`
	// Themes are those that the person made, the oldest first.
	Themes []Own `json:"themes"`
	Most   int   `json:"most"`
}

func read(ctx context.Context, tx pgx.Tx, userID string) (state, error) {
	chosen, err := ChosenBy(ctx, tx, userID)
	if err != nil {
		return state{}, err
	}
	rows, _ := tx.Query(ctx, `
		SELECT t.id::text, t.name, t.accent, t.ground, t.rail, `+contrastOf+`
		FROM plotgres.user_themes t WHERE t.user_id = $1 ORDER BY t.created_at, t.id`, userID)
	own, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (o Own, err error) {
		return o, row.Scan(&o.ID, &o.Name, &o.Accent, &o.Ground, &o.Rail, &o.Contrast)
	})
	if err != nil {
		return state{}, fmt.Errorf("list the themes of a user: %w", err)
	}
	return state{chosen, own, maxOwn}, nil
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	var found state
	err := store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) {
		found, err = read(r.Context(), tx, server.CurrentUser(r.Context()).ID)
		return err
	})
	s.answer(w, r, http.StatusOK, found, err)
}

// change runs f for the user of the request, one change of theirs after the other, and answers with what they have then.
func (s *Service) change(w http.ResponseWriter, r *http.Request, status int, f func(ctx context.Context, tx pgx.Tx, userID string) error) {
	ctx, userID := r.Context(), server.CurrentUser(r.Context()).ID
	var after state
	err := store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT FROM plotgres.users WHERE id = $1 FOR UPDATE", userID); err != nil {
			return fmt.Errorf("lock user: %w", err)
		}
		if err := s.checkSession(tx, r); err != nil {
			return err
		}
		if err := f(ctx, tx, userID); err != nil {
			return err
		}
		var err error
		after, err = read(ctx, tx, userID)
		return err
	})
	s.answer(w, r, status, after, err)
}

func (s *Service) answer(w http.ResponseWriter, r *http.Request, status int, body state, err error) {
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	server.WriteJSON(w, status, body)
}

// readTheme reads the body, which is a document as people share it. If it cannot, it answers the request.
func (s *Service) readTheme(w http.ResponseWriter, r *http.Request) (Theme, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxDocument)
	var document json.RawMessage
	if !server.ReadJSON(w, r, &document) {
		return Theme{}, false
	}
	theme, err := parse(document)
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return Theme{}, false
	}
	return theme, true
}

// create stores a theme, and the person uses it from then on.
func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	theme, ok := s.readTheme(w, r)
	if !ok {
		return
	}
	s.change(w, r, http.StatusCreated, func(ctx context.Context, tx pgx.Tx, userID string) error {
		var count int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM plotgres.user_themes WHERE user_id = $1", userID).Scan(&count); err != nil {
			return fmt.Errorf("count the themes of a user: %w", err)
		}
		if count >= maxOwn {
			return errTooMany
		}
		// By the clock and not the start of the transaction, so that the order is the one in which they were made.
		var id string
		err := tx.QueryRow(ctx, `
			INSERT INTO plotgres.user_themes (user_id, name, accent, ground, rail, high_contrast, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, clock_timestamp()) RETURNING id::text`,
			userID, theme.Name, theme.Accent, theme.Ground, theme.Rail, theme.Contrast == highContrast).Scan(&id)
		if err != nil {
			return fmt.Errorf("store a theme: %w", err)
		}
		return chooseOwn(ctx, tx, userID, id)
	})
}

func (s *Service) update(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	theme, ok := s.readTheme(w, r)
	if !ok {
		return
	}
	s.change(w, r, http.StatusOK, func(ctx context.Context, tx pgx.Tx, userID string) error {
		tag, err := tx.Exec(ctx, `
			UPDATE plotgres.user_themes SET name = $3, accent = $4, ground = $5, rail = $6, high_contrast = $7
			WHERE id = $1 AND user_id = $2`, id, userID, theme.Name, theme.Accent, theme.Ground, theme.Rail, theme.Contrast == highContrast)
		return oneOr(tag.RowsAffected(), err)
	})
}

// delete goes back to the default if the person used the theme: the database forgets it there.
func (s *Service) delete(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	s.change(w, r, http.StatusOK, func(ctx context.Context, tx pgx.Tx, userID string) error {
		tag, err := tx.Exec(ctx, "DELETE FROM plotgres.user_themes WHERE id = $1 AND user_id = $2", id, userID)
		return oneOr(tag.RowsAffected(), err)
	})
}

func (s *Service) choose(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Ready string `json:"ready"`
		ID    string `json:"id"`
	}
	if !server.ReadJSON(w, r, &input) {
		return
	}
	id, err := access.ParseID(input.ID)
	switch {
	case input.Ready != "" && input.ID == "" && slices.Contains(ready, input.Ready):
		s.change(w, r, http.StatusOK, func(ctx context.Context, tx pgx.Tx, userID string) error {
			_, err := tx.Exec(ctx, "UPDATE plotgres.users SET ready_theme = $2, own_theme_id = NULL WHERE id = $1", userID, input.Ready)
			return err
		})
	case input.Ready == "" && err == nil:
		s.change(w, r, http.StatusOK, func(ctx context.Context, tx pgx.Tx, userID string) error { return chooseOwn(ctx, tx, userID, id) })
	default:
		server.WriteFailure(w, r, s.logger, errChoice)
	}
}

// chooseOwn also forgets the ready theme, so that the default comes back when this one is deleted.
func chooseOwn(ctx context.Context, tx pgx.Tx, userID, id string) error {
	tag, err := tx.Exec(ctx, `
		UPDATE plotgres.users u SET own_theme_id = t.id, ready_theme = $3
		FROM plotgres.user_themes t WHERE u.id = $1 AND t.id = $2 AND t.user_id = u.id`, userID, id, ready[0])
	return oneOr(tag.RowsAffected(), err)
}

func pathID(r *http.Request) (string, error) {
	id, err := access.PathID(r, "id")
	if err != nil {
		return "", errNotFound
	}
	return id, nil
}

func oneOr(rows int64, err error) error {
	if err != nil {
		return fmt.Errorf("change a theme: %w", err)
	}
	if rows == 0 {
		return errNotFound
	}
	return nil
}
