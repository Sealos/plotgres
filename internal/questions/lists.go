package questions

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/lists"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/server"
)

// errListForReaders is for people who may not know what a question reads.
var errListForReaders = server.Invalid("invalid_definition", "This question uses a list that does not work any more, that does not exist, or that you cannot see. Someone who can edit it can repair it.")

// listNames returns the lists that a question reads. What cannot be parsed reads none.
func (in input) listNames() []string {
	if in.Definition != nil {
		return in.Definition.ListNames()
	}
	if in.SQL == nil {
		return nil
	}
	template, err := parameters.Parse(*in.SQL)
	if err != nil {
		return nil
	}
	return template.ListNames
}

// newListsOf returns the lists that a question did not read before on this connection. The others can be away, and it can still
// be renamed. id is empty for a new question.
func newListsOf(ctx context.Context, tx pgx.Tx, id string, in input) ([]string, error) {
	names := in.listNames()
	if id == "" || len(names) == 0 {
		return names, nil
	}
	rows, _ := tx.Query(ctx, "SELECT u.name FROM plotgres.question_lists u JOIN plotgres.questions q ON q.id = u.question_id WHERE q.id = $1 AND q.connection_id = $2", id, in.ConnectionID)
	before, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("find the lists of a question: %w", err)
	}
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool { return slices.Contains(before, name) }), nil
}

// checkFound makes sure that a question which was just saved finds these lists.
func checkFound(q Question, names []string) error {
	for _, name := range names {
		known, ok := lists.ByName(q.Lists, name)
		if !ok {
			return parameters.UnknownList(name)
		}
		if problem := known.Problem(); problem != "" {
			return server.Invalid("ambiguous_list", name+" "+problem+".")
		}
	}
	return nil
}

// ListChanged is called when a list has other rows, is there or is gone: whatever is stored for the questions with its name is
// no answer any more, and people without an account can see something else. A private list changes only the private questions of
// its owner, privateTo: anything else would tell others that there is one.
func (s *Service) ListChanged(ctx context.Context, tx pgx.Tx, connectionID, name, privateTo string) error {
	rows, _ := tx.Query(ctx, `
		UPDATE plotgres.questions q SET query_version = query_version + 1
		FROM plotgres.question_lists u WHERE u.question_id = q.id AND q.connection_id = $1 AND u.name = $2
			AND ($3 = '' OR q.folder_id IS NULL AND `+library.OwnerOf("q")+`::text = $3)
		RETURNING q.id::text, q.name`, connectionID, name, privateTo)
	changed, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Named])
	if err != nil {
		return fmt.Errorf("change the questions that read a list: %w", err)
	}
	for _, q := range changed {
		err = errors.Join(err, s.results.QuestionChanged(ctx, tx, q.ID), s.settleReaders(ctx, tx, q.ID))
		if privateTo == "" { // People outside never see what is in a private list, and the audit log does not have its name.
			err = errors.Join(err, recordPublicChange(ctx, tx, q.ID, q.Name, audit.Change{Field: "list", New: &name}))
		}
	}
	return err
}

// FindLists gives SQL that is not saved the lists that it names, with their values, as the user may use them now. The caller has
// checked the access to the connection. questionID is the saved question that it is a change of, or empty.
func (c *Compiler) FindLists(r *http.Request, connectionID string, template parameters.Template, questionID string) (parameters.Template, error) {
	known, err := lists.Find(r.Context(), c.db, server.CurrentUser(r.Context()), connectionID, template.ListNames, questionID)
	if err != nil {
		return template, err
	}
	loaded, err := c.lists.Load(r.Context(), known)
	return template.WithLists(loaded), err
}

// LoadLists is FindLists for the SQL of a question that comes from Open a moment ago.
func (c *Compiler) LoadLists(ctx context.Context, q Question, level access.Level, template parameters.Template) (parameters.Template, error) {
	var used []lists.Known
	for _, name := range template.ListNames {
		known, ok := lists.ByName(q.Lists, name)
		if !level.Allows(q.Kind.Editing()) && (!ok || known.Problem() != "") {
			return template, errListForReaders
		}
		if !ok {
			return template, parameters.UnknownList(name)
		}
		used = append(used, known)
	}
	loaded, err := c.lists.Load(ctx, used)
	return template.WithLists(loaded), err
}
