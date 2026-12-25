package questions

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/lists"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// maxNested is how many questions can stand on each other below one. Each makes the SQL longer.
const maxNested = 5

// family is a question together with those that it reads, also through others, and what a user may do with them. One batch
// reads all of it, however many they are.
type family struct {
	user        server.User
	questions   map[string]Question
	definitions definitions
	lists       map[string][]lists.Known
	levels      access.Levels
}

func queueFamily(batch *pgx.Batch, user server.User, withSQL bool, id string) family {
	// What decides who may see them comes last, see access.Recheck.Now.
	read := family{user: user, definitions: queueDefinitions(batch, withSources, id)}
	read.lists = lists.QueueOfQuestions(batch, user, string(withSources), []string{id})
	read.questions = queueFind(batch, withSources, withSQL, id)
	read.levels = access.QueueOfQuestion(batch, user, id)
	return read
}

// visible returns one of them, or access.ErrNotFound if the user may not see it.
func (f family) visible(id string) (Question, access.Level, error) {
	q, ok := f.questions[id]
	level := f.levels.Of(q.Connection.ID)
	if !ok || !q.MaySee(f.user, level) {
		return Question{}, access.None, access.ErrNotFound
	}
	return q, level, nil
}

// findNested adds the question that a definition reads, as the user may see it, and those below. above has the questions
// that lead here, to find a circle. For db, see Open.
func findNested(ctx context.Context, db access.DB, user server.User, connectionID string, d *builder.Definition, above ...string) error {
	d.Source.Nested = nil
	if d.Source.QuestionID == "" {
		return nil
	}
	id, err := access.ParseID(d.Source.QuestionID)
	if err != nil {
		return nil //nolint:nilerr // There is no such question.
	}
	d.Source.QuestionID = id
	batch := &pgx.Batch{}
	read := queueFamily(batch, user, false, id)
	if err := db.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("find what a question reads: %w", err)
	}
	return read.nest(connectionID, d, above...)
}

// nest is findNested for a definition whose source belongs to the family. Whoever may not see one of them gets the same
// as if it did not exist.
func (f family) nest(connectionID string, d *builder.Definition, above ...string) error {
	d.Source.Nested = nil
	id := d.Source.QuestionID
	if id == "" {
		return nil
	}
	q, _, err := f.visible(id)
	if err != nil {
		return nil //nolint:nilerr // For this user, there is no such question.
	}
	nested := &builder.Nested{Name: q.Name, Values: map[string][]string{}}
	d.Source.Nested = nested
	switch {
	case slices.Contains(above, id):
		nested.Problem = "reads this question, so this one cannot read it"
	case len(above) > maxNested:
		nested.Problem = fmt.Sprintf("is one too many: at most %d questions can stand on each other", maxNested)
	case q.Kind != KindBuilder:
		nested.Problem = "is written in SQL. Only a question that was built can be read here"
	case q.Connection.ID != connectionID:
		nested.Problem = "belongs to another connection"
	}
	if nested.Problem != "" {
		return nil
	}
	definition, err := f.definitions.of(id)
	if err != nil {
		return err
	}
	nested.Definition = *definition
	nested.Definition.Lists = f.lists[id]
	nested.Definition.Parameters = builderParameters(q.Parameters)
	for _, p := range q.Parameters {
		switch value := p.Default(); {
		case value != nil:
			nested.Values[p.Name] = value
		case p.Required && uses(nested.Definition, p.Name):
			nested.Problem = "asks for " + strconv.Quote(p.Name) + ", which has no default value"
		}
	}
	return f.nest(connectionID, &nested.Definition, append(above, id)...)
}

func uses(d builder.Definition, parameter string) bool {
	return slices.ContainsFunc(d.Filters, func(f builder.Filter) bool { return f.Parameter == parameter })
}

// Nest adds to a definition that is not saved the lists and the question that it reads. questionID is the question that it is a
// change of, and startsFrom the one from whose answer somebody goes on, or empty. The caller has checked the access to the
// connection.
func (c *Compiler) Nest(r *http.Request, connectionID string, d *builder.Definition, questionID, startsFrom string) error {
	names := d.ListNames()
	if d.Source.QuestionID == "" && len(names) == 0 {
		return nil
	}
	return store.InSnapshot(r.Context(), c.db, func(tx pgx.Tx) (err error) {
		if d.Lists, err = lists.Find(r.Context(), tx, server.CurrentUser(r.Context()), connectionID, names, questionID, startsFrom); err != nil {
			return err
		}
		return findNested(r.Context(), tx, server.CurrentUser(r.Context()), connectionID, d, above(questionID)...)
	})
}

// above is where findNested begins. A question that is not saved yet counts too.
func above(questionID string) []string {
	id, err := access.ParseID(questionID)
	if err != nil {
		id = ""
	}
	return []string{id}
}

// checkNested makes sure, in the transaction that saves a question, that the one it reads may be read, and that they make no
// circle. Changes of what reads what wait for each other, because two together could make one. id is empty for a new
// question. It locks before the question itself is locked. isNew is whether the question did not read that one before.
func checkNested(ctx context.Context, tx pgx.Tx, id string, in input) (isNew bool, err error) {
	if in.Definition == nil || in.Definition.Source.QuestionID == "" {
		return false, nil
	}
	before := above(id)
	if id != "" {
		var same bool
		err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT FROM plotgres.builder_sources b JOIN plotgres.questions q ON q.id = b.question_id
				WHERE q.id = $1 AND q.connection_id = $2 AND b.source_question_id = $3)`, id, in.ConnectionID, in.Definition.Source.QuestionID).Scan(&same)
		if err != nil {
			return false, fmt.Errorf("find what a question reads: %w", err)
		}
		if same { // It can be renamed also while what it reads is away.
			return false, nil
		}
	}
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('plotgres questions that read others', 0))"); err != nil {
		return false, fmt.Errorf("lock what questions read: %w", err)
	}
	if id != "" {
		// Those that read this one stand on it, and count too.
		var readers int
		err := tx.QueryRow(ctx, `
			WITH RECURSIVE reader (id, height) AS (
				SELECT question_id, 1 FROM plotgres.builder_sources WHERE source_question_id = $1
				UNION
				SELECT b.question_id, height + 1 FROM reader JOIN plotgres.builder_sources b ON b.source_question_id = reader.id)
			SELECT coalesce(max(height), 0) FROM reader`, id).Scan(&readers)
		if err != nil {
			return false, fmt.Errorf("count the questions that read another one: %w", err)
		}
		before = append(make([]string, readers), before...)
	}
	// So that it does not become private, or go to the archive, at the same time.
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.questions WHERE id = $1 FOR SHARE", in.Definition.Source.QuestionID); err != nil {
		return false, fmt.Errorf("lock the question that another one reads: %w", err)
	}
	checked := *in.Definition
	if err := findNested(ctx, tx, server.CurrentUser(ctx), in.ConnectionID, &checked, before...); err != nil {
		return false, err
	}
	if problems := builder.CheckSources(checked); problems != nil {
		return false, Problems{problems}.APIError(KindBuilder.Editing())
	}
	return true, nil
}

// settleReaders is called after a question asks something else: whatever reads it does too, so what is stored for
// them is no answer any more.
func (s *Service) settleReaders(ctx context.Context, tx pgx.Tx, id string) error {
	readers, err := library.ReadersOf(ctx, tx, id)
	if err != nil || len(readers) == 0 {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE plotgres.questions SET query_version = query_version + 1 WHERE id = ANY ($1)", readers); err != nil {
		return fmt.Errorf("change the questions that read another one: %w", err)
	}
	for _, reader := range readers {
		err = errors.Join(err, s.results.QuestionChanged(ctx, tx, reader))
	}
	return err
}
