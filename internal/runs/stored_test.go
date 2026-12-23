package runs

import (
	"errors"
	"net/http"
	"testing"

	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/results"
	"github.com/Sealos/plotgres/internal/server"
)

// An alert on a question that fails is about the database, and not about Plotgres.
func TestWhetherTheDatabaseFailed(t *testing.T) {
	for code, want := range map[string]bool{
		"sql_error": true, "query_timed_out": true, "data_server_unreachable": true, "data_server_name_resolution": true, "data_server_timed_out": true,
		"data_server_authentication": true, "data_server_too_many_connections": true, "data_server_unavailable": true, "data_server_connection_lost": true,
		"data_server_not_allowed": false, "data_server_clear_text_password": false, "data_server_access_check_failed": false, "data_server_time_zone": false,
		"refused_superuser": false, "connection_refused": false, "too_many_queries": false, "copy_not_supported": false, "invalid_definition": false,
		"parameter_required": false, "password_unreadable": false,
	} {
		for name, err := range map[string]error{
			"during the query": failedJob(&failure{status: http.StatusUnprocessableEntity, Code: code, SQLState: "42P01"}, errors.New("cause")),
			"before it":        refusedJob(server.Invalid(code, "Why.")),
		} {
			if name == "before it" && (code == "sql_error" || code == "query_timed_out") {
				continue // Only a query has these.
			}
			known := new(results.RunError)
			if !errors.As(err, &known) || known.Database != want {
				t.Errorf("%s %s: %+v, want %t", code, name, err, want)
			}
		}
	}
	for message, canceled := range map[string]bool{
		"canceling statement due to user request": true, "canceling statement due to statement timeout": false, "storniere Anfrage wegen Benutzeraufforderung": false,
	} {
		known := new(results.RunError)
		err := failedJob(&failure{status: http.StatusUnprocessableEntity, Code: "sql_error", SQLState: "57014"}, &query.SQLError{SQLState: "57014", Message: message})
		if !errors.As(err, &known) || known.Canceled != canceled || known.Database == canceled {
			t.Errorf("%s: %+v", message, known)
		}
	}
	if err := failedJob(&failure{status: http.StatusInternalServerError, Code: "internal_error"}, errors.New("cause")); errors.As(err, new(*results.RunError)) {
		t.Errorf("an internal error is %v", err)
	}
	if known := new(results.RunError); !errors.As(failedJob(simple("query_canceled", ""), nil), &known) || !known.Canceled || known.Database {
		t.Errorf("a cancelled query is %+v", known)
	}
}
