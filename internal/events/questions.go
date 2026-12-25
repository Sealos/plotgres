package events

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

// maxRows is how many events a question can give.
const maxRows = 500

// eventQuestion is a question whose rows are events. Only those who may see the question learn that there is one.
type eventQuestion struct {
	ID         string `json:"id"`
	Question   named  `json:"question"`
	TimeColumn string `json:"time_column"`
	NameColumn string `json:"name_column"`
	FolderID   string `json:"folder_id"`
	Author     named  `json:"author"`
}

const selectQuestions = `
	SELECT e.id::text, q.id::text, q.name, e.time_column, e.name_column, coalesce(e.folder_id::text, '` + library.Personal + `'), u.id::text, u.name
	FROM plotgres.event_questions e JOIN plotgres.questions q ON q.id = e.question_id JOIN plotgres.users u ON u.id = e.owner_id WHERE `

func scanQuestion(row pgx.CollectableRow) (q eventQuestion, err error) {
	return q, row.Scan(&q.ID, &q.Question.ID, &q.Question.Name, &q.TimeColumn, &q.NameColumn, &q.FolderID, &q.Author.ID, &q.Author.Name)
}

func listQuestions(ctx context.Context, tx pgx.Tx, user server.User, folder *string, levels access.Levels) ([]eventQuestion, error) {
	rows, _ := tx.Query(ctx, selectQuestions+listed+" AND "+library.Listed("q", "$1")+" AND q.connection_id = ANY ($3::uuid[]) ORDER BY lower(q.name), e.id",
		user.ID, folder, levels.Allowing(access.View))
	found, err := pgx.CollectRows(rows, scanQuestion)
	if err != nil {
		return nil, fmt.Errorf("list the questions with events: %w", err)
	}
	return found, nil
}

// archivedQuestion is one whose events are missing until somebody restores it.
type archivedQuestion struct {
	// Name is empty for viewers, who do not see the archive.
	Name string `json:"name,omitempty"`
}

// listArchived returns the questions that listQuestions leaves out only because they are in the archive.
func listArchived(ctx context.Context, tx pgx.Tx, user server.User, folder *string, levels access.Levels) ([]archivedQuestion, error) {
	// One can give events in several folders.
	rows, _ := tx.Query(ctx, `SELECT CASE WHEN $4 THEN q.name ELSE '' END FROM plotgres.event_questions e JOIN plotgres.questions q ON q.id = e.question_id
		WHERE `+listed+` AND q.archived_at IS NOT NULL AND (q.folder_id IS NOT NULL OR `+library.OwnerOf("q")+` = $1) AND q.connection_id = ANY ($3::uuid[]) GROUP BY q.id ORDER BY lower(q.name), q.id`,
		user.ID, folder, levels.Allowing(access.View), user.Role != server.RoleViewer)
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[archivedQuestion])
	if err != nil {
		return nil, fmt.Errorf("list the archived questions with events: %w", err)
	}
	return found, nil
}

// openQuestion returns the one of the path if the user may know about it and about its question. lock comes at the end
// of the SQL.
func openQuestion(ctx context.Context, tx pgx.Tx, r *http.Request, lock string) (eventQuestion, error) {
	id, err := access.PathID(r, "id")
	if err != nil {
		return eventQuestion{}, err
	}
	rows, _ := tx.Query(ctx, selectQuestions+"e.id = $1 "+lock, id)
	found, err := pgx.CollectExactlyOneRow(rows, scanQuestion)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !library.MaySee(server.CurrentUser(ctx), found.FolderID, found.Author.ID) {
		return eventQuestion{}, access.ErrNotFound
	}
	if err != nil {
		return eventQuestion{}, fmt.Errorf("find a question with events: %w", err)
	}
	return found, requireQuestion(ctx, tx, found.Question.ID)
}

// requireQuestion returns access.ErrNotFound unless the user may see the question and its rows.
func requireQuestion(ctx context.Context, tx pgx.Tx, id string) error {
	user := server.CurrentUser(ctx)
	if err := library.RequireQuestion(ctx, tx, user, id); err != nil {
		return err
	}
	var connectionID string
	if err := tx.QueryRow(ctx, "SELECT connection_id::text FROM plotgres.questions WHERE id = $1", id).Scan(&connectionID); err != nil {
		return fmt.Errorf("find the connection of a question: %w", err)
	}
	return access.Require(ctx, tx, user, connectionID, access.View)
}

type questionInput struct {
	QuestionID string `json:"question_id"`
	TimeColumn string `json:"time_column"`
	NameColumn string `json:"name_column"`
	FolderID   string `json:"folder_id"`
}

var errPrivateQuestion = server.Invalid("private_question", "This question is private, so nobody else would see its events. Move it to a folder of the team first, or keep the events to yourself.")

func (in *questionInput) validate() error {
	id, err := access.ParseID(in.QuestionID)
	if err != nil {
		return server.Invalid("invalid_question", "Choose a question.")
	}
	in.QuestionID = id
	const longest = 63 // As for the columns of a chart.
	return errors.Join(server.CheckText("time_column", in.TimeColumn, 1, longest), server.CheckText("name_column", in.NameColumn, 1, longest))
}

// check looks at the question, which somebody could have made private or taken away meanwhile.
func (in *questionInput) check(ctx context.Context, tx pgx.Tx) error {
	if err := requireQuestion(ctx, tx, in.QuestionID); err != nil {
		return err
	}
	var isPrivate bool
	if err := tx.QueryRow(ctx, "SELECT folder_id IS NULL FROM plotgres.questions WHERE id = $1 FOR KEY SHARE", in.QuestionID).Scan(&isPrivate); err != nil {
		return fmt.Errorf("find a question for events: %w", err)
	}
	if isPrivate && in.FolderID != library.Personal {
		return errPrivateQuestion
	}
	return nil
}

func (s *Service) createQuestion(w http.ResponseWriter, r *http.Request) {
	s.saveQuestion(w, r, http.StatusCreated, func(ctx context.Context, tx pgx.Tx, in questionInput) (id string, err error) {
		folder, err := library.Place(ctx, tx, in.FolderID)
		if err != nil {
			return "", err
		}
		if err := checkOwn(ctx, tx, "plotgres.event_questions WHERE true", maxOwnQuestions, errManyQuestions); err != nil {
			return "", err
		}
		return id, tx.QueryRow(ctx, `
			INSERT INTO plotgres.event_questions (question_id, folder_id, owner_id, time_column, name_column) VALUES ($1, $2, $3, $4, $5) RETURNING id::text`,
			in.QuestionID, folder, server.CurrentUser(ctx).ID, in.TimeColumn, in.NameColumn).Scan(&id)
	})
}

func (s *Service) updateQuestion(w http.ResponseWriter, r *http.Request) {
	s.saveQuestion(w, r, http.StatusOK, func(ctx context.Context, tx pgx.Tx, in questionInput) (string, error) {
		before, err := openQuestion(ctx, tx, r, "FOR UPDATE OF e")
		if err != nil {
			return "", err
		}
		folder, err := movedTo(ctx, tx, before.FolderID, before.Author.ID, in.FolderID)
		if err != nil {
			return "", err
		}
		_, err = tx.Exec(ctx, "UPDATE plotgres.event_questions SET question_id = $2, folder_id = $3, time_column = $4, name_column = $5 WHERE id = $1",
			before.ID, in.QuestionID, folder, in.TimeColumn, in.NameColumn)
		return before.ID, err
	})
}

func (s *Service) saveQuestion(w http.ResponseWriter, r *http.Request, status int, write func(ctx context.Context, tx pgx.Tx, in questionInput) (id string, err error)) {
	var in questionInput
	if !server.ReadJSON(w, r, &in) {
		return
	}
	var saved eventQuestion
	err := in.validate()
	if err == nil {
		err = s.change(r, func(ctx context.Context, tx pgx.Tx) error {
			if err := in.check(ctx, tx); err != nil {
				return err
			}
			id, err := write(ctx, tx, in)
			if err != nil {
				return err
			}
			rows, _ := tx.Query(ctx, selectQuestions+"e.id = $1", id)
			saved, err = pgx.CollectExactlyOneRow(rows, scanQuestion)
			return err
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("save a question with events: %w", err))
		return
	}
	s.info(r, "question with events saved", saved.ID)
	server.WriteJSON(w, status, saved)
}

func (s *Service) deleteQuestion(w http.ResponseWriter, r *http.Request) {
	var id string
	err := s.change(r, func(ctx context.Context, tx pgx.Tx) error {
		found, err := openQuestion(ctx, tx, r, "FOR UPDATE OF e")
		if err != nil {
			return err
		}
		id = found.ID
		_, err = tx.Exec(ctx, "DELETE FROM plotgres.event_questions WHERE id = $1", id)
		return err
	})
	if err != nil {
		s.fail(w, r, fmt.Errorf("remove a question with events: %w", err))
		return
	}
	s.info(r, "question with events removed", id)
	w.WriteHeader(http.StatusNoContent)
}

// runQuestion answers with the events of a question, which runs as if the user had opened it.
func (s *Service) runQuestion(w http.ResponseWriter, r *http.Request) {
	answer := struct {
		Events []Shown `json:"events"`
		// More is whether the question has other rows, which are left out.
		More bool `json:"more"`
		// Skipped is how many rows are no events, because they have no name or no time that a chart could show.
		Skipped int `json:"skipped"`
	}{Events: []Shown{}}
	if !server.ReadJSON(w, r, &struct{}{}) { // The parameters of the question keep their defaults.
		return
	}
	now, err := s.recheck.Again(r, s.db)
	if err == nil {
		r = now
		var from eventQuestion
		err = s.change(r, func(ctx context.Context, tx pgx.Tx) (err error) {
			from, err = openQuestion(ctx, tx, r, "")
			return err
		})
		if err == nil {
			var rows Rows
			if rows, err = s.run(r, from.Question.ID, maxRows); err == nil {
				answer.More = rows.More
				answer.Events, answer.Skipped, err = eventsIn(rows, from.TimeColumn, from.NameColumn)
			}
		}
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, answer)
}

// eventsIn reads the events in the rows of a question.
func eventsIn(rows Rows, timeColumn, nameColumn string) (found []Shown, skipped int, err error) {
	at, name := slices.Index(rows.Names, timeColumn), slices.Index(rows.Names, nameColumn)
	for column, place := range map[string]int{timeColumn: at, nameColumn: name} {
		if place < 0 {
			return nil, 0, server.Invalid("missing_column", fmt.Sprintf("The question has no column %s any more. Choose another one under Events.", column))
		}
	}
	read, ok := readers[rows.Types[at]]
	if !ok {
		return nil, 0, server.Invalid("invalid_time_column", fmt.Sprintf("The column %s has no dates or times.", timeColumn))
	}
	found = []Shown{}
	for _, row := range rows.Values {
		one := Shown{}
		if row[at] != nil && row[name] != nil {
			one.Name = shortened(*row[name])
			read(*row[at], &one)
		}
		if one.Name == "" || one.Day == nil && one.At == nil && one.Local == nil {
			skipped++
			continue
		}
		found = append(found, one)
	}
	return found, skipped, nil
}

// shortened makes a name of one line out of a value.
func shortened(value string) string {
	name := []rune(strings.Join(strings.Fields(value), " "))
	if len(name) > maxName {
		name = append(name[:maxName-1], '…')
	}
	return string(name)
}

const localFormat = "2006-01-02T15:04:05.999999"

// readers read the text of PostgreSQL for each type with a time. Infinity and years with more than four digits are no
// place on an axis, and are left out.
var readers = map[string]func(text string, one *Shown){
	"date": func(text string, one *Shown) {
		if _, err := time.Parse(dayFormat, text); err == nil {
			one.Day = &text
		}
	},
	"timestamp without time zone": func(text string, one *Shown) {
		if at, err := time.Parse("2006-01-02 15:04:05", text); err == nil {
			local := at.Format(localFormat)
			one.Local = &local
		}
	},
	"timestamp with time zone": func(text string, one *Shown) {
		for _, layout := range []string{"2006-01-02 15:04:05-07", "2006-01-02 15:04:05-07:00", "2006-01-02 15:04:05-07:00:00"} {
			if at, err := time.Parse(layout, text); err == nil {
				one.At = &at
				return
			}
		}
	},
}
