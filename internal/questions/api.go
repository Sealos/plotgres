package questions

import (
	"context"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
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

// Draft is a new question that is written in SQL. It is shown as a table.
type Draft struct {
	ConnectionID string
	Name         string
	Description  string
	SQL          string
	Parameters   []parameters.Parameter
	// FolderID is empty for the folder at the top.
	FolderID string
	Tags     []string
}

var errNobodyToOwn = &server.APIError{Status: http.StatusForbidden, Code: "person_required",
	Message: "A question belongs to a person, and a service token is nobody. Use a personal token to create one."}

var errNobodyToName = server.Invalid("person_required",
	"This connection tells the database who runs a query, and a service token is nobody. Use a personal token to change what the question asks.")

// Create saves a draft for the person who sent the request.
func (s *Service) Create(r *http.Request, d Draft) (Question, error) {
	if server.CurrentUser(r.Context()).IsService() {
		return Question{}, errNobodyToOwn
	}
	return s.store(r, "", input{
		ConnectionID: d.ConnectionID, Name: d.Name, Description: d.Description, Kind: KindSQL, SQL: &d.SQL, Parameters: d.Parameters,
		Visualization: Visualization{Type: Table}, FolderID: d.FolderID, Tags: &d.Tags,
	}, "question created", insert)
}

// Edit is what changes about a question. What is nil stays.
type Edit struct {
	// Version is the one that was read before.
	Version     int
	Name        *string
	Description *string
	Tags        *[]string
	SQL         *string
	// Parameters have no lists of values. Those that keep their name keep theirs.
	Parameters *[]parameters.Parameter
}

// Change edits a question.
func (s *Service) Change(r *http.Request, id string, e Edit) (Question, error) {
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
	if e.Parameters != nil {
		in.Parameters = slices.Clone(*e.Parameters)
		for i := range in.Parameters {
			p := &in.Parameters[i]
			if at := slices.IndexFunc(q.Parameters, func(before parameters.Parameter) bool { return before.Name == p.Name }); at >= 0 {
				p.Choices = q.Parameters[at].Choices
			}
		}
	}
	return s.store(r, id, in, "question updated", func(ctx context.Context, tx pgx.Tx, in input) (string, error) {
		return s.replace(ctx, tx, id, in)
	})
}
