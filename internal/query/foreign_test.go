package query

import (
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestForeignFailure(t *testing.T) {
	connect := func(detail string) *pgconn.PgError {
		return &pgconn.PgError{Code: "08001", File: "connection.c", Routine: "connect_pg_server", Detail: detail}
	}
	remote := func(code string) *pgconn.PgError {
		return &pgconn.PgError{Code: code, File: "connection.c", Routine: "pgfdw_report_error"}
	}
	for want, errors := range map[ForeignFailure][]*pgconn.PgError{
		ForeignUnreachable: {connect("Connection refused"), connect(`could not translate host name "x" to address`), connect("timeout expired"), connect("Verbindungsaufbau abgelehnt")},
		ForeignAuthentication: {connect(`FATAL:  password authentication failed for user "x"`), connect(`no pg_hba.conf entry for host "x", user "y", database "z", SSL off`),
			connect(`FATAL:  role "x" is not permitted to log in`)},
		ForeignTLS:        {connect("server does not support SSL, but SSL was required"), connect(`root certificate file "x" does not exist`), connect("SSL error: certificate verify failed")},
		ForeignNoDatabase: {connect(`FATAL:  database "x" does not exist`), connect(`FATAL:  permission denied for database "x"`)},
		ForeignTooMany:    {connect(`FATAL:  too many connections for role "x"`), connect("FATAL:  sorry, too many clients already")},
		ForeignLost:       {remote("08006"), remote("57P01")},
		ForeignNoMapping:  {{Code: "42704", File: "foreign.c", Routine: "GetUserMapping"}, {Code: "42704", File: "foreign.c", Routine: "GetUserMappingExtended"}},
		ForeignNoPassword: {{Code: "2F003", File: "connection.c", Routine: "check_conn_params"}, {Code: "2F003", File: "connection.c", Routine: "pgfdw_security_check"}},
		ForeignChanged:    {remote("42703"), remote("42P01"), remote("3F000"), {Code: "22P02", File: "numutils.c", Where: `column "n" of foreign table "t"`}},
		ForeignForbidden:  {remote("42501")},
		ForeignTimedOut:   {remote("57014"), {Code: "57014", File: "connection.c", Routine: "pgfdw_report_error", Message: "canceling statement due to statement timeout"}},
		ForeignCanceled:   {{Code: "57014", File: "connection.c", Routine: "pgfdw_report_error", Message: "canceling statement due to user request"}},
		ForeignFailed:     {remote("55P03"), remote("25006")},
		"":                {{Code: "42703", File: "parse_relation.c", Routine: "errorMissingColumn"}, {Code: "57014", File: "postgres.c", Routine: "ProcessInterrupts"}, remote("22012"), {}},
	} {
		for _, err := range errors {
			if got := foreignFailure(err); got != want {
				t.Errorf("%+v is %q, want %q", err, got, want)
			}
		}
		if want != "" && want.Message() == "" {
			t.Errorf("%s has no message", want)
		}
	}
}
