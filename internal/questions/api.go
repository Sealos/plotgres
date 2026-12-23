package questions

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// Get returns a question as the user who sent the request may see it. The identifier is canonical, see
// access.ParseID, here and below.
func (s *Service) Get(r *http.Request, id string) (q Question, err error) {
	err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) error {
		found, level, err := Open(r.Context(), tx, server.CurrentUser(r.Context()), id)
		q = found.For(level)
		return err
	})
	return q, err
}

// Draft is a new question. It is written in SQL, or has a definition.
type Draft struct {
	ConnectionID  string
	Name          string
	Description   string
	SQL           *string
	Definition    *builder.Definition
	Parameters    []parameters.Parameter
	Visualization Visualization
	// FolderID has to be there to save it, and can be library.Personal.
	FolderID string
	Tags     []string
}

func (d Draft) input() (input, error) {
	in := input{
		ConnectionID: d.ConnectionID, Name: d.Name, Description: d.Description, Kind: KindSQL, SQL: d.SQL, Definition: d.Definition,
		Parameters: slices.Clone(d.Parameters), Visualization: d.Visualization, FolderID: d.FolderID, Tags: &d.Tags,
	}
	if (d.SQL == nil) == (d.Definition == nil) {
		return in, server.Invalid("invalid_kind", "A question has either sql or a definition.")
	}
	if d.Definition != nil {
		in.Kind = KindBuilder
	}
	for i, p := range in.Parameters {
		in.Parameters[i].Choices = p.Choices.Instead(nil)
	}
	return in, nil
}

var errNobodyToName = server.Invalid("person_required",
	"This connection tells the database who runs a query, and a service token is nobody. Use a personal token to change what the question asks.")

// Check reports what is wrong with a draft, as far as that can be known without the database. The name can be missing.
func (d Draft) Check() error {
	if d.Name == "" {
		d.Name = "Draft"
	}
	in, err := d.input()
	if err != nil {
		return err
	}
	return in.validate()
}

// Create saves a draft for the person who sent the request. Whoever may save a question that asks something new, and
// run it, can read everything that the connection can. So this needs the scope for that, also without SQL.
func (s *Service) Create(r *http.Request, d Draft) (Question, error) {
	if server.CurrentUser(r.Context()).IsService() {
		return Question{}, server.ErrPersonRequired("A question")
	}
	if err := server.RequireScope(r.Context(), server.ScopeRunSQL); err != nil {
		return Question{}, err
	}
	if d.FolderID == "" {
		return Question{}, library.ErrNoPlace
	}
	in, err := d.input()
	if err != nil {
		return Question{}, err
	}
	return s.store(r, "", in, "question created", insert)
}

// Edit is what changes about a question. What is nil stays.
type Edit struct {
	// Version is the one that was read before.
	Version       int
	Name          *string
	Description   *string
	Tags          *[]string
	SQL           *string
	Definition    *builder.Definition
	Visualization *Visualization
	// Parameters without a list of values keep the one that a parameter with the same name has, see
	// parameters.Choices.Instead.
	Parameters *[]parameters.Parameter
}

// asks reports whether it can change what the question asks.
func (e Edit) asks() bool { return e.SQL != nil || e.Definition != nil || e.Parameters != nil }

// onlyTags reports whether nobody who gets the results of the question notices.
func (e Edit) onlyTags() bool {
	return !e.asks() && e.Name == nil && e.Description == nil && e.Visualization == nil
}

// Change edits a question.
func (s *Service) Change(r *http.Request, id string, e Edit) (Question, error) {
	if e.asks() {
		if err := server.RequireScope(r.Context(), server.ScopeRunSQL); err != nil {
			return Question{}, err
		}
	}
	var q Question
	err := store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) {
		var level access.Level
		if q, level, err = Open(r.Context(), tx, server.CurrentUser(r.Context()), id); err != nil {
			return err
		}
		return level.Check(q.Kind.Editing())
	})
	if err != nil {
		return Question{}, err
	}
	if q.Version != e.Version { // What follows is made of this version.
		return Question{}, errVersionConflict
	}
	in := input{
		ConnectionID: q.Connection.ID, Name: q.Name, Description: q.Description, Kind: q.Kind, SQL: q.SQL, Definition: q.Definition,
		Parameters: q.Parameters, Visualization: q.Visualization, Tags: e.Tags, Version: e.Version,
	}
	if e.Name != nil {
		in.Name = *e.Name
	}
	if e.Description != nil {
		in.Description = *e.Description
	}
	if e.SQL != nil {
		in.SQL = e.SQL
	}
	if e.Definition != nil {
		in.Definition = e.Definition
	}
	if e.Visualization != nil {
		in.Visualization = *e.Visualization
	}
	if e.Parameters != nil {
		in.Parameters = slices.Clone(*e.Parameters)
		for i := range in.Parameters {
			p := &in.Parameters[i]
			var before *parameters.Choices
			if at := slices.IndexFunc(q.Parameters, func(before parameters.Parameter) bool { return before.Name == p.Name }); at >= 0 {
				before = q.Parameters[at].Choices
			}
			p.Choices = p.Choices.Instead(before)
		}
	}
	return s.store(r, id, in, "question updated", func(ctx context.Context, tx pgx.Tx, in input) (string, error) {
		id, err := s.replace(ctx, tx, id, in)
		if err == nil && !e.onlyTags() {
			err = library.KeepInside(ctx, tx, library.Question, id)
		}
		return id, err
	})
}

// Put saves a draft in SQL within a larger change, for the person of the request. id is empty for a new question. The one
// with an id keeps its folder, its owner and its tags. It returns the question as it is then.
func (s *Service) Put(ctx context.Context, tx pgx.Tx, id string, d Draft) (Question, error) {
	in, err := d.input()
	if err != nil {
		return Question{}, err
	}
	if in.Kind != KindSQL {
		return Question{}, errors.New("only questions in SQL can be saved within a larger change")
	}
	if err := in.validate(); err != nil {
		return Question{}, err
	}
	write := insert
	if id != "" {
		in.Tags = nil
		write = func(ctx context.Context, tx pgx.Tx, in input) (string, error) {
			err := tx.QueryRow(ctx, "SELECT version FROM plotgres.questions WHERE id = $1 FOR UPDATE", id).Scan(&in.Version)
			if errors.Is(err, pgx.ErrNoRows) {
				return "", access.ErrNotFound
			}
			if err != nil {
				return "", fmt.Errorf("lock a question: %w", err)
			}
			return s.replace(ctx, tx, id, in)
		}
	}
	saved, _, err := put(ctx, tx, id, in, write)
	return saved, err
}
