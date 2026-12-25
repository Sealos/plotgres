package dashboards

import (
	"context"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
)

// copyInput says what the copy of a dashboard is called and where it goes.
type copyInput struct {
	Name string `json:"name"`
	// FolderID has to be there, so that nothing is shared by accident. It can be library.Personal.
	FolderID string `json:"folder_id"`
	// WithQuestions makes copies of the questions too, as far as the person may change them.
	WithQuestions bool `json:"with_questions"`
}

// leftOut is what a copy does not have.
type leftOut struct {
	// Cards are those whose question the person cannot see, or that is gone or in the archive.
	Cards int `json:"cards_left_out"`
	// Lists are those of filters and questions whose source the person may not use.
	Lists int `json:"lists_left_out"`
	// Shared is how many questions the copy shares with the original, although copies of them were asked for.
	Shared int `json:"questions_shared"`
	// Clicks are those of cards that lead to what the copy cannot lead to.
	Clicks int `json:"clicks_left_out"`
}

// copy saves a dashboard once more, for the person who asks. The copy has what they see of it. Public links, reports,
// favourites and schedules stay with the original.
func (s *Service) copy(w http.ResponseWriter, r *http.Request) {
	var in copyInput
	if !server.ReadJSON(w, r, &in) {
		return
	}
	var (
		saved body
		left  leftOut
	)
	id, err := access.PathID(r, "id")
	if err == nil {
		saved, err = s.store(r, true, input{}, "dashboard copied", func(ctx context.Context, tx pgx.Tx, next *input) (string, error) {
			left = leftOut{} // Also for another attempt.
			if err := in.fill(ctx, tx, id, next, &left); err != nil {
				return "", err
			}
			if err := next.validate(); err != nil {
				return "", err
			}
			return insert(ctx, tx, next)
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	left.Clicks += saved.clicksLeftOut
	server.WriteJSON(w, http.StatusCreated, struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		leftOut
	}{saved.ID, saved.Name, left})
}

// fill makes the input that the editor of the web app would send for the same dashboard, if somebody made it by hand. So
// everything that is checked for a new dashboard is checked for a copy.
func (in copyInput) fill(ctx context.Context, tx pgx.Tx, id string, next *input, left *leftOut) error {
	if in.FolderID == "" {
		return server.Invalid("unknown_folder", "Choose a folder.")
	}
	// The order of the locks is that of a move: the folder, the dashboard, and its questions.
	folderID, err := library.Place(ctx, tx, in.FolderID)
	if err != nil {
		return err
	}
	if err := lockForCopy(ctx, tx, id); err != nil {
		return err
	}
	user := server.CurrentUser(ctx)
	original, err := open(ctx, tx, user, id)
	if err != nil {
		return err
	}
	c := copying{ctx: ctx, tx: tx, user: user, copyInput: in, folderID: folderID, left: left, copies: map[string]string{}}
	*next = input{Name: in.Name, Description: original.Description, RefreshSeconds: original.RefreshSeconds, HideEvents: original.HideEvents, FolderID: in.FolderID, Tags: &original.Tags, keepsMappings: true}
	next.Tabs = &[]tab{}
	for _, t := range original.Tabs {
		*next.Tabs = append(*next.Tabs, tab{Name: t.Name})
	}
	clicks := []*click{}
	for _, card := range original.Cards {
		if card.Status != statusReady {
			left.Cards++
			continue
		}
		copied, err := c.card(card)
		if err != nil {
			return err
		}
		if name := nameOfTab(original.Tabs, card.TabID); name != "" {
			copied.Tab = &name
		}
		next.Cards = append(next.Cards, copied)
		clicks = append(clicks, card.Click)
	}
	for i, original := range clicks { // Now it is known which questions have copies.
		c.click(&next.Cards[i], original, id)
	}
	if left.Cards > 0 {
		for _, page := range next.pages() {
			compact(page, func(*place) bool { return false })
		}
	}
	next.Filters = &[]filter{}
	for _, f := range original.Filters {
		copied, err := c.filter(f.filter)
		if err != nil {
			return err
		}
		*next.Filters = append(*next.Filters, copied)
	}
	made := c.made()
	next.after = func(ctx context.Context, tx pgx.Tx, saved body) error {
		return made.LeadTo(ctx, tx, original.ID, saved.ID)
	}
	return made.Connect(ctx, tx)
}

// lockForCopy keeps a dashboard, its questions and those that give the lists of its filters as they are.
func lockForCopy(ctx context.Context, tx pgx.Tx, id string) error {
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.dashboards WHERE id = $1 FOR SHARE", id); err != nil {
		return fmt.Errorf("lock a dashboard: %w", err)
	}
	_, err := tx.Exec(ctx, `
		SELECT FROM plotgres.questions WHERE id IN (
			SELECT question_id FROM plotgres.cards WHERE dashboard_id = $1
			UNION ALL
			SELECT l.list_question_id FROM plotgres.choice_lists l JOIN plotgres.dashboard_filters f ON f.id = l.filter_id WHERE f.dashboard_id = $1)
		ORDER BY id FOR SHARE`, id)
	if err != nil {
		return fmt.Errorf("lock questions: %w", err)
	}
	return nil
}

// copying is a copy while it is made.
type copying struct {
	copyInput
	ctx      context.Context //nolint:containedctx // It lives as long as one call of fill.
	tx       pgx.Tx
	user     server.User
	folderID *string
	left     *leftOut
	// copies has the identifier of what stands for a question, which can be the same.
	copies map[string]string
}

// made returns the copies of questions, without those that stand for themselves.
func (c copying) made() questions.Copies {
	made := questions.Copies{}
	for original, id := range c.copies {
		if id != original {
			made[original] = id
		}
	}
	return made
}

// question returns what takes the place of a question that the person can see.
func (c copying) question(q questions.Question) (string, error) {
	if id, ok := c.copies[q.ID]; ok {
		return id, nil
	}
	id := q.ID
	switch {
	case c.WithQuestions && q.Access.Allows(q.Kind.Editing()):
		copied, lists, err := questions.Duplicate(c.ctx, c.tx, q.ID, c.folderID)
		if err != nil {
			return "", err
		}
		id = copied
		c.left.Lists += lists
	case q.FolderID == library.Personal && (c.folderID != nil || q.Owner.ID != c.user.ID):
		advice := "Copy the questions as well, or share it first."
		if c.WithQuestions {
			advice = "You may not change it, so it cannot be copied either. It has to be shared first."
		}
		return "", &server.APIError{Status: http.StatusConflict, Code: "private_question",
			Message: fmt.Sprintf("%s is in a personal folder, and would be on a dashboard that somebody else can see too. %s", q.Name, advice)}
	case c.WithQuestions:
		c.left.Shared++
	}
	c.copies[q.ID] = id
	return id, nil
}

func (c copying) card(card cardBody) (cardInput, error) {
	copied := cardInput{Kind: card.Kind, Title: card.Title, Body: card.Body, Format: card.Format, place: card.place}
	if card.Question == nil {
		return copied, nil
	}
	id, err := c.question(*card.Question)
	if err != nil {
		return copied, err
	}
	if copied.QuestionID = &id; id != card.Question.ID && textOf(card.Title) == "" {
		copied.Title = &card.Question.Name // That of the copy says that it is one.
	}
	copied.Mappings = &card.Mappings // Also those that stopped to fit, see input.keepsMappings.
	return copied, nil
}

// click copies what a click does. One that leads to the original dashboard leads to the copy, and one to a question that was
// copied leads to that copy.
func (c copying) click(copied *cardInput, original *click, dashboardID string) {
	if original == nil {
		return
	}
	if !original.Works && original.Kind != clickNone {
		c.left.Clicks++
		return
	}
	next := original.stored()
	copied.clickIfAllowed = true
	if textOf(next.DashboardID) == dashboardID {
		copied.clickToItself = []string{}
		for _, v := range original.Values {
			copied.clickToItself = append(copied.clickToItself, v.Name)
		}
	}
	for i := range next.Values {
		if next.Kind == clickFilter {
			next.Values[i].FilterID = nil
		}
	}
	if next.QuestionID != nil {
		if id, ok := c.copies[*next.QuestionID]; ok {
			next.QuestionID = &id
		}
	}
	copied.Click = &next
}

// filter copies a filter. Without the right to know where its list comes from, nobody can make another one with it.
func (c copying) filter(f filter) (filter, error) {
	f.ID = ""
	list := f.Choices
	if list == nil {
		return f, nil
	}
	isGone := list.From == parameters.FromColumn && list.ConnectionID == "" || list.From == parameters.FromQuestion && list.QuestionID == ""
	if list.Hidden || isGone {
		f.Choices = nil
		c.left.Lists++
		return f, nil
	}
	if list.From == parameters.FromQuestion {
		q, level, err := questions.Open(c.ctx, c.tx, c.user, list.QuestionID)
		if err != nil {
			return f, err
		}
		next := *list
		if next.QuestionID, err = c.question(q.For(level)); err != nil {
			return f, err
		}
		f.Choices = &next
	}
	return f, nil
}
