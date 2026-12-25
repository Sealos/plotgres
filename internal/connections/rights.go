package connections

import (
	"net/http"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/server"
)

// shownObjects is how many names the page of a right gets. Its SQL has all of them.
const shownObjects = 20

type rightBody struct {
	Kind query.RightKind `json:"kind"`
	// Can are the privileges or what else it is, see query.Right.
	Can     []string `json:"can"`
	Objects []string `json:"objects"`
	// Count is that of all objects.
	Count  int          `json:"count"`
	Source query.Source `json:"source"`
	// Group is null unless it comes from one.
	Group *string `json:"group"`
	// RunAs is the role that can take it away, besides a superuser. It is null if only a superuser can.
	RunAs *string `json:"run_as"`
	SQL   string  `json:"sql"`
	// GroupSQL takes it from everybody in the group instead. It is null without one.
	GroupSQL *string `json:"group_sql"`
}

func orNil(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

// listRights answers with what the user of a connection may do besides reading. The SQL is for whoever administers the
// database: nothing here runs it.
func (s *Service) listRights(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := access.PathID(r, "id")
	var report query.RightsReport
	if err == nil {
		var connection query.Connection
		if connection, err = s.Load(ctx, id); err == nil {
			report, err = s.queries.Rights(ctx, connection)
			if known := FailureFor(server.CurrentUser(ctx), err); known != nil {
				err = known
			}
		}
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	body := struct {
		Role   string      `json:"role"`
		Rights []rightBody `json:"rights"`
		// Cut is whether there are more than these.
		Cut bool `json:"cut"`
		// Refusal is why Plotgres does not use the connection, or null.
		Refusal  *string       `json:"refusal"`
		Warnings []warningBody `json:"warnings"`
	}{Role: report.Role, Rights: make([]rightBody, len(report.Rights)), Cut: report.Cut, Warnings: make([]warningBody, len(report.Warnings))}
	for i, right := range report.Rights {
		body.Rights[i] = rightBody{Kind: right.Kind, Can: right.Can, Objects: append([]string{}, right.Objects[:min(len(right.Objects), shownObjects)]...), Count: len(right.Objects),
			Source: right.Source, Group: orNil(right.Group), RunAs: orNil(right.RunAs), SQL: right.SQL, GroupSQL: orNil(right.GroupSQL)}
	}
	for i, warning := range report.Warnings {
		body.Warnings[i] = warningBody(warning)
	}
	if refusal := Failure(report.Refusal); refusal != nil {
		body.Refusal = &refusal.Message
	}
	server.WriteJSON(w, http.StatusOK, body)
}
