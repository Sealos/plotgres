package auth

import (
	"errors"
	"net/http"

	"github.com/Sealos/plotgres/internal/server"
)

var (
	errInvalidCredentials  = &server.APIError{Status: http.StatusUnauthorized, Code: "invalid_credentials", Message: "The email or the password is wrong."}
	errInvalidSetupToken   = &server.APIError{Status: http.StatusForbidden, Code: "invalid_setup_token", Message: "The setup token is wrong. The newest one is in the server log."}
	errInvalidPasswordLink = &server.APIError{Status: http.StatusForbidden, Code: "invalid_password_link", Message: "This link does not work any more. It works once and for a limited time. Ask an administrator for a new one."}
	errWrongPassword       = &server.APIError{Status: http.StatusForbidden, Code: "wrong_password", Message: "The current password is wrong."}
	errTooManyAttempts     = &server.APIError{Status: http.StatusTooManyRequests, Code: "too_many_attempts", Message: "Too many failed attempts. Wait a moment and try again."}
	errTooManyParallel     = &server.APIError{Status: http.StatusTooManyRequests, Code: "too_many_parallel_attempts", Message: "Too many attempts from this address at the same time. Try again in a moment."}
	errTooManyResets       = &server.APIError{Status: http.StatusTooManyRequests, Code: "too_many_requests", Message: "Too many requests for a new password. Wait a few minutes and try again."}
	errBusy                = &server.APIError{Status: http.StatusServiceUnavailable, Code: "busy", Message: "The server is busy. Try again in a moment."}

	errSetupComplete     = &server.APIError{Status: http.StatusConflict, Code: "setup_complete", Message: "Plotgres is already set up. Sign in instead."}
	errEmailTaken        = &server.APIError{Status: http.StatusConflict, Code: "email_taken", Message: "Another user has this email."}
	errLastAdministrator = &server.APIError{Status: http.StatusConflict, Code: "last_administrator", Message: "This is the last active administrator. Make someone else an administrator first."}
	errOwnPassword       = &server.APIError{Status: http.StatusForbidden, Code: "own_password", Message: "Change your own password at /api/account/password, which asks for the current one."}
	errPasswordChanged   = &server.APIError{Status: http.StatusConflict, Code: "password_changed", Message: "This user has chosen a password, or got a new link, since this page was loaded. Read again what happens now."}
	errUserInactive      = &server.APIError{Status: http.StatusConflict, Code: "user_inactive", Message: "This user is deactivated. Activate the user first."}
	errSessionNotFound   = &server.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such session. It may have ended already."}
	errUserNotFound      = &server.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such user."}

	errRecipientNotAllowed = &server.APIError{Status: http.StatusUnprocessableEntity, Code: "recipient_not_allowed", Message: "Plotgres may not send email to this domain. Give the person the link yourself, or ask whoever runs Plotgres to change PLOTGRES_SMTP_ALLOWED_DOMAINS."}

	errInvalidEmail    = &server.APIError{Status: http.StatusUnprocessableEntity, Code: "invalid_email", Message: "Enter a valid email address."}
	errInvalidName     = &server.APIError{Status: http.StatusUnprocessableEntity, Code: "invalid_name", Message: "The name must have 1 to 100 characters."}
	errInvalidRole     = &server.APIError{Status: http.StatusUnprocessableEntity, Code: "invalid_role", Message: "The role must be administrator, editor or viewer."}
	errInvalidPassword = &server.APIError{Status: http.StatusUnprocessableEntity, Code: "invalid_password", Message: "The password must have 12 to 1000 characters."}
)

// isRejection reports whether err means that a wrong secret was given.
func isRejection(err error) bool {
	return errors.Is(err, errInvalidCredentials) || errors.Is(err, errInvalidSetupToken) || errors.Is(err, errInvalidPasswordLink)
}

func (s *Service) fail(w http.ResponseWriter, r *http.Request, err error) {
	server.WriteFailure(w, r, s.logger, err)
}
