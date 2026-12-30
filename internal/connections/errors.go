package connections

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/server"
)

var (
	errPasswordRequired = server.Invalid("password_required",
		"Enter the password again, because the host, port, user, TLS settings or SSH tunnel changed.")
	errPasswordUnreadable = &server.APIError{Status: http.StatusConflict, Code: "password_unreadable",
		Message: "The stored password of this connection cannot be read. An administrator has to enter it again."}
	errClientKeyRequired = server.Invalid("client_key_required",
		"Enter the key of the client certificate again, because the certificate, host, port, user, TLS settings or SSH tunnel changed.")
	errClientKeyUnreadable = &server.APIError{Status: http.StatusConflict, Code: "client_key_unreadable",
		Message: "The stored client key of this connection cannot be read. An administrator has to enter it again."}
	errSSHKeyRequired = server.Invalid("ssh_key_required",
		"Enter the SSH key, even if it is the same as before, because the SSH host, port, user or key of the host changed.")
	errSSHKeyUnreadable = &server.APIError{Status: http.StatusConflict, Code: "ssh_key_unreadable",
		Message: "The stored SSH key of this connection cannot be read. An administrator has to enter it again."}
	errHostKeyRequired = server.Invalid("ssh_host_key_required",
		"Enter the public key of the SSH server. Plotgres never accepts one by itself, because someone could pretend to be that server.")
	errClientCertificateNeedsTLS = server.Invalid("invalid_client_certificate", "A client certificate needs a TLS mode that encrypts: require, verify-ca or verify-full.")
	errInvalidFirstWeekday       = server.Invalid("invalid_first_weekday", "A week can begin on monday, saturday or sunday.")
	errInvalidTimeZone           = server.Invalid("invalid_time_zone", "Enter a time zone that PostgreSQL knows, for example UTC or Europe/Rome.")
	errInvalidAccess             = server.Invalid("invalid_access", "The access level must be none, view, explore or sql.")
	errInvalidExcess             = server.Invalid("invalid_kinds", "The kinds of rights must be controls_server, changes_data, creates_objects or other.")
	errTooManyTests              = &server.APIError{Status: http.StatusTooManyRequests, Code: "too_many_tests",
		Message: "Too many connection tests or new hosts. Wait a minute and try again."}
)

func inUse(questions, archived int) error {
	var parts []string
	if questions == 1 {
		parts = append(parts, "1 question uses this connection. Delete it or move it to another connection first.")
	} else if questions > 1 {
		parts = append(parts, fmt.Sprintf("%d questions use this connection. Delete them or move them to another connection first.", questions))
	}
	if archived == 1 {
		parts = append(parts, "1 question in the archive uses this connection. Delete it there permanently, or restore it to move it.")
	} else if archived > 1 {
		parts = append(parts, fmt.Sprintf("%d questions in the archive use this connection. Delete them there permanently, or restore them to move them.", archived))
	}
	message := strings.Join(parts, " ")
	return &server.APIError{Status: http.StatusConflict, Code: "connection_in_use", Message: message}
}

// FailureFor is Failure for the person who asks. Administrators also learn why
// an address is refused, which others must not: it reveals what a name leads to.
func FailureFor(user server.User, err error) *server.APIError {
	known := Failure(err)
	if dial := new(pgdial.Error); known != nil && user.Role == server.RoleAdministrator && errors.As(err, &dial) {
		known.Message = sentence(dial.Detail())
	}
	return known
}

// Refused is Failure of a *query.RefusedError for people who are not administrators. The reason can name the user of the
// database, which they must not know.
func Refused() *server.APIError {
	return server.Invalid("connection_refused", "Plotgres does not use this connection as it is now. An administrator has to check its setup, and can test it to see why.")
}

// Failure explains why a connection could not be used. It returns nil for other
// errors.
func Failure(err error) *server.APIError {
	var (
		dial    *pgdial.Error
		refused *query.RefusedError
		busy    *query.BusyError
		invalid pgdial.InvalidError
	)
	unprocessable := func(code string, err error) *server.APIError { return server.Invalid(code, sentence(err.Error())) }
	switch {
	case errors.As(err, &refused):
		return unprocessable("refused_"+string(refused.Reason), refused)
	case errors.As(err, &dial):
		return unprocessable("data_server_"+string(dial.Category), dial)
	case errors.As(err, &invalid):
		return unprocessable("invalid_connection", invalid)
	case errors.As(err, &busy):
		return &server.APIError{Status: http.StatusTooManyRequests, Code: "too_many_queries", Message: sentence(busy.Error())}
	case errors.Is(err, query.ErrTimeZone):
		return unprocessable("data_server_time_zone", query.ErrTimeZone)
	case errors.Is(err, query.ErrClosed):
		return &server.APIError{Status: http.StatusServiceUnavailable, Code: "shutting_down", Message: sentence(query.ErrClosed.Error())}
	}
	return nil
}

// failure is Failure for errors that go to server.WriteFailure.
func failure(err error) error {
	if known := Failure(err); known != nil {
		return known
	}
	return err
}

// sentence turns the text of a Go error into one for people.
func sentence(text string) string {
	first, size := utf8.DecodeRuneInString(text)
	return string(unicode.ToUpper(first)) + strings.TrimSuffix(text[size:], ".") + "."
}
