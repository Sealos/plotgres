package dashboards

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	gridColumns = 12
	maxCards    = 100
	maxRow      = 10_000
	maxHeight   = 100
)

type cardKind string

const (
	questionCard cardKind = "question"
	textCard     cardKind = "text"
)

// Format is how the body of a text is read.
type Format string

const (
	// Markdown is the part of it that package richtext knows.
	Markdown Format = "markdown"
	// PlainText is for what was written before there was any formatting.
	PlainText Format = "plain"
)

// place is where a card is on the grid, counted from the top left.
type place struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// card is a row of the table. As JSON it is part of the earlier versions of a dashboard.
type card struct {
	ID         string   `json:"id"`
	Kind       cardKind `json:"kind"`
	QuestionID *string  `json:"question_id"`
	Title      string   `json:"title"`
	Body       *string  `json:"body"`
	Format     *Format  `json:"format,omitempty"` // of a text
	TabID      *string  `json:"tab_id,omitempty"` // nil if the dashboard has no tabs
	// Click is nil if it does what every card does to begin with.
	Click *click `json:"click,omitempty"`
	place
}

// findCards returns the cards in reading order, one tab after the other.
func findCards(ctx context.Context, db access.DB, dashboardID string) ([]card, error) {
	rows, _ := db.Query(ctx, `
		SELECT c.id, c.kind, c.question_id, c.title, c.body, c.format, c.tab_id::text, c.x, c.y, c.width, c.height, `+clickColumns+`
		FROM plotgres.cards c LEFT JOIN plotgres.dashboard_tabs t ON t.id = c.tab_id
		WHERE c.dashboard_id = $1 ORDER BY t.position, c.y, c.x, c.id`, dashboardID)
	cards, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (c card, err error) {
		var clicked clickRow
		err = row.Scan(append([]any{&c.ID, &c.Kind, &c.QuestionID, &c.Title, &c.Body, &c.Format, &c.TabID, &c.X, &c.Y, &c.Width, &c.Height}, clicked.fields()...)...)
		c.Click = clicked.read()
		return c, err
	})
	if err != nil {
		return nil, fmt.Errorf("find cards: %w", err)
	}
	return cards, nil
}

type cardStatus string

const (
	statusReady           cardStatus = "ready"
	statusNoAccess        cardStatus = "no_access"
	statusQuestionDeleted cardStatus = "question_deleted"
	// statusQuestionArchived is only for who could see the question before.
	statusQuestionArchived cardStatus = "question_archived"
)

// cardBody is a card as a user sees it. Unless it is ready, it has only an
// identifier and a place, because even its title could reveal something.
type cardBody struct {
	ID     string     `json:"id"`
	Kind   cardKind   `json:"kind"`
	Status cardStatus `json:"status"`
	TabID  *string    `json:"tab_id"`
	place
	Title    *string             `json:"title,omitempty"`
	Body     *string             `json:"body,omitempty"`
	Format   *Format             `json:"format,omitempty"`
	Question *questions.Question `json:"question,omitempty"`
	// Mappings are there if Question is.
	Mappings []mapping `json:"mappings,omitzero"`
	// Click is there if it does something else than to offer next steps. See showClicks.
	Click *click `json:"click,omitempty"`
}

// show applies the user's access to each card.
func show(ctx context.Context, tx pgx.Tx, user server.User, cards []card) ([]cardBody, error) {
	levels, err := access.All(ctx, tx, user)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, c := range cards {
		if c.QuestionID != nil {
			ids = append(ids, *c.QuestionID)
		}
	}
	found, err := questions.Find(ctx, tx, ids...)
	if err != nil {
		return nil, err
	}
	shown := make([]cardBody, len(cards))
	for i, c := range cards {
		b := cardBody{ID: c.ID, Kind: c.Kind, Status: statusReady, TabID: c.TabID, place: c.place}
		if c.Kind == questionCard {
			b.Status = statusQuestionDeleted
			if c.QuestionID != nil {
				b.Status = statusNoAccess
				q, ok := found[*c.QuestionID]
				archived := q.Archived
				q.Archived = false
				switch {
				case !ok || !q.MaySee(user, levels.Of(q.Connection.ID)):
				case archived:
					b.Status = statusQuestionArchived
				default:
					q = q.For(levels.Of(q.Connection.ID))
					b.Status, b.Question = statusReady, &q
				}
			}
		}
		if b.Status == statusReady {
			b.Title, b.Body, b.Format, b.Click = &c.Title, c.Body, c.Format, c.Click
		}
		shown[i] = b
	}
	return shown, nil
}

// cardInput is a new card, or an existing one if it has an ID. What an existing
// one leaves out stays as it is, because an editor can move and remove cards
// that they cannot see.
type cardInput struct {
	ID         *string  `json:"id"`
	Kind       cardKind `json:"kind"`
	QuestionID *string  `json:"question_id"`
	Title      *string  `json:"title"`
	Body       *string  `json:"body"`
	// Format is that of a text. A new one is Markdown if it is left out.
	Format *Format `json:"format"`
	// Tab is the name that its tab has in the same request.
	Tab *string `json:"tab"`
	// Mappings are the filters of the parameters of its question.
	Mappings *[]mapping `json:"mappings"`
	// Click stays as it is if it is left out.
	Click *click `json:"click"`
	place
	// clickToItself is for a copy whose original leads to itself: the click leads to the copy then, whose filters have these
	// names. It is nil for every other card.
	clickToItself []string
	// clickIfAllowed is whether a click that cannot be saved is left out.
	clickIfAllowed bool
	// keptID is the identifier that a new card had before it was removed, see restoring.
	keptID *string
}

func invalidCard(message string) error { return server.Invalid("invalid_card", message) }

func validateCards(cards []cardInput) error {
	if len(cards) > maxCards {
		return invalidCard(fmt.Sprintf("A dashboard can have at most %d cards.", maxCards))
	}
	seen := map[string]bool{}
	for i := range cards {
		c := &cards[i]
		if err := errors.Join(
			server.CheckNumber("x", c.X, 0, gridColumns-1),
			server.CheckNumber("y", c.Y, 0, maxRow),
			server.CheckNumber("width", c.Width, 1, gridColumns),
			server.CheckNumber("height", c.Height, 1, maxHeight),
			checkOptional(server.CheckLine, "title", c.Title, 200),
			checkOptional(server.CheckText, "body", c.Body, 10_000),
			c.Click.validate(),
		); err != nil {
			return err
		}
		if c.Format != nil && *c.Format != Markdown && *c.Format != PlainText {
			return invalidCard("The format of a text must be markdown or plain.")
		}
		if c.X+c.Width > gridColumns {
			return invalidCard(fmt.Sprintf("A card goes beyond the %d columns of the dashboard.", gridColumns))
		}
		if c.ID != nil {
			id, err := access.ParseID(*c.ID)
			if err != nil || seen[id] {
				return errUnknownCard
			}
			seen[id], c.ID = true, &id
			continue
		}
		switch {
		case c.Kind == questionCard && c.QuestionID != nil && c.Body == nil && c.Format == nil:
		case c.Kind == textCard && c.QuestionID == nil && c.Body != nil:
		default:
			return invalidCard("A new card must be a question with a question_id, or a text with a body.")
		}
	}
	return nil
}

func checkOptional(check func(string, string, int, int) error, field string, value *string, most int) error {
	if value == nil {
		return nil
	}
	return check(field, *value, 0, most)
}

var errUnknownCard = invalidCard("A card with an id must be on this dashboard, and only once.")

// writeCards makes the cards of a dashboard the given ones, and returns their identifiers. shown
// are the present ones as the user sees them.
func writeCards(ctx context.Context, tx pgx.Tx, user server.User, dashboardID string, shown []cardBody, cards []cardInput, tabs []tab) (ids []string, err error) {
	current, err := findCards(ctx, tx, dashboardID)
	if err != nil {
		return nil, err
	}
	ids = make([]string, len(cards))
	removed := make(map[string]card, len(current))
	for _, c := range current {
		removed[c.ID] = c
	}
	batch := &pgx.Batch{}
	for i, in := range cards {
		if in.ID == nil {
			tabID, err := tabOf(in, nil, tabs)
			if err != nil {
				return nil, err
			}
			if in.QuestionID != nil {
				// Only someone who can see a question may show it to others.
				id, err := access.ParseID(*in.QuestionID)
				if err != nil {
					return nil, err
				}
				if _, err := tx.Exec(ctx, "SELECT FROM plotgres.questions WHERE id = $1 FOR KEY SHARE", id); err != nil {
					return nil, fmt.Errorf("lock question: %w", err)
				}
				q, _, err := questions.Open(ctx, tx, user, id)
				if err != nil {
					return nil, err
				}
				if err := checkPrivate(ctx, tx, q, dashboardID); err != nil {
					return nil, err
				}
				in.QuestionID = &id
			}
			title := ""
			if in.Title != nil {
				title = *in.Title
			}
			if in.Kind == textCard && in.Format == nil {
				format := Markdown
				in.Format = &format
			}
			batch.Queue(`INSERT INTO plotgres.cards (id, dashboard_id, kind, question_id, title, body, format, tab_id, x, y, width, height)
				VALUES (coalesce($12, gen_random_uuid()), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING id`,
				dashboardID, in.Kind, in.QuestionID, title, in.Body, in.Format, tabID, in.X, in.Y, in.Width, in.Height, in.keptID).
				QueryRow(func(row pgx.Row) error { return row.Scan(&ids[i]) })
			continue
		}
		existing, ok := removed[*in.ID]
		if !ok {
			return nil, errUnknownCard
		}
		delete(removed, *in.ID)
		ids[i] = existing.ID
		if err := in.checkUnchanged(existing); err != nil {
			return nil, err
		}
		// The title stays. This is no error, because somebody can lose the access while they edit the dashboard.
		if slices.ContainsFunc(shown, func(b cardBody) bool { return b.ID == existing.ID && b.Status == statusNoAccess }) {
			in.Title = nil
		}
		tabID, err := tabOf(in, existing.TabID, tabs)
		if err != nil {
			return nil, err
		}
		batch.Queue(`UPDATE plotgres.cards
			SET title = coalesce($2, title), body = coalesce($3, body), format = coalesce($4, format), tab_id = $5, x = $6, y = $7, width = $8, height = $9
			WHERE id = $1`, existing.ID, in.Title, in.Body, in.Format, tabID, in.X, in.Y, in.Width, in.Height)
	}
	for id := range removed {
		batch.Queue("DELETE FROM plotgres.cards WHERE id = $1", id)
	}
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return nil, fmt.Errorf("write cards: %w", err)
	}
	return ids, nil
}

// checkPrivate refuses a private question on a dashboard that others see. On one that is private to
// the same person it is fine.
func checkPrivate(ctx context.Context, tx pgx.Tx, q questions.Question, dashboardID string) error {
	if q.FolderID != library.Personal {
		return nil
	}
	var same bool
	err := tx.QueryRow(ctx, "SELECT folder_id IS NULL AND owner_id = $2 FROM plotgres.dashboards WHERE id = $1", dashboardID, q.Owner.ID).Scan(&same)
	if err != nil {
		return fmt.Errorf("find who sees a dashboard: %w", err)
	}
	if !same {
		return &server.APIError{Status: http.StatusConflict, Code: "private_question",
			Message: fmt.Sprintf("%s is in a personal folder, and others can see this dashboard. Move the question to a folder of the team first.", q.Name)}
	}
	return nil
}

// lockQuestions keeps the questions of a dashboard as they are until the end of
// the transaction. Each statement sees what was committed before it, so without
// this the parts of a question could come from different versions.
func lockQuestions(ctx context.Context, tx pgx.Tx, dashboardID string) error {
	_, err := tx.Exec(ctx, `
		SELECT FROM plotgres.questions
		WHERE id IN (SELECT question_id FROM plotgres.cards WHERE dashboard_id = $1)
		ORDER BY id FOR SHARE`, dashboardID)
	if err != nil {
		return fmt.Errorf("lock questions: %w", err)
	}
	return nil
}

// checkUnchanged refuses to turn a card into another one.
func (in cardInput) checkUnchanged(existing card) error {
	if in.Kind != "" && in.Kind != existing.Kind || (in.Body != nil || in.Format != nil) && existing.Kind != textCard {
		return invalidCard("A card keeps its kind. Add another card instead.")
	}
	// Always, because comparing would tell which question a hidden card has.
	if in.QuestionID != nil {
		return invalidCard("A card keeps its question. Leave out question_id for a card that has an id, or add another card.")
	}
	return nil
}
