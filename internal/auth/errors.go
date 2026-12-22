package auth

import (
	"errors"
	"net/http"

	"github.com/Sealos/plotgres/internal/server"
)

// apiError is an expected failure and how to answer it.
type apiError struct {
	status        int
	code, message string
}

func (e *apiError) Error() string { return e.message }

var (
	errInvalidCredentials = &apiError{http.StatusUnauthorized, "invalid_credentials", "The email or the password is wrong."}
	errInvalidSetupToken  = &apiError{http.StatusForbidden, "invalid_setup_token", "The setup token is wrong. The newest one is in the server log."}
	errWrongPassword      = &apiError{http.StatusForbidden, "wrong_password", "The current password is wrong."}
	errTooManyAttempts    = &apiError{http.StatusTooManyRequests, "too_many_attempts", "Too many failed attempts. Wait a moment and try again."}
	errBusy               = &apiError{http.StatusServiceUnavailable, "busy", "The server is busy. Try again in a moment."}

	errSetupComplete     = &apiError{http.StatusConflict, "setup_complete", "Plotgres is already set up. Sign in instead."}
	errEmailTaken        = &apiError{http.StatusConflict, "email_taken", "Another user has this email."}
	errLastAdministrator = &apiError{http.StatusConflict, "last_administrator", "This is the last active administrator. Make someone else an administrator first."}
	errNotAdministrator  = &apiError{http.StatusForbidden, "forbidden", "Your role does not allow this."}
	errUserNotFound      = &apiError{http.StatusNotFound, "not_found", "There is no such user."}

	errInvalidEmail    = &apiError{http.StatusUnprocessableEntity, "invalid_email", "Enter a valid email address."}
	errInvalidName     = &apiError{http.StatusUnprocessableEntity, "invalid_name", "The name must have 1 to 100 characters."}
	errInvalidRole     = &apiError{http.StatusUnprocessableEntity, "invalid_role", "The role must be administrator, editor or viewer."}
	errInvalidPassword = &apiError{http.StatusUnprocessableEntity, "invalid_password", "The password must have 12 to 1000 characters."}
)

// isRejection reports whether err means that a wrong secret was given.
func isRejection(err error) bool {
	return errors.Is(err, errInvalidCredentials) || errors.Is(err, errInvalidSetupToken)
}

func (s *Service) fail(w http.ResponseWriter, r *http.Request, err error) {
	var expected *apiError
	if errors.As(err, &expected) {
		server.WriteError(w, r, expected.status, expected.code, expected.message)
		return
	}
	server.WriteFailure(w, r, s.logger, err)
}
