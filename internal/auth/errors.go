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

	errSetupComplete       = &server.APIError{Status: http.StatusConflict, Code: "setup_complete", Message: "Plotgres is already set up. Sign in instead."}
	errEmailTaken          = &server.APIError{Status: http.StatusConflict, Code: "email_taken", Message: "Another user has this email."}
	errLastAdministrator   = &server.APIError{Status: http.StatusConflict, Code: "last_administrator", Message: "No other administrator can sign in with the current settings. Make sure first that another one can."}
	errRoleFromGroup       = &server.APIError{Status: http.StatusConflict, Code: "role_from_group", Message: "A group at a sign-in provider decides the role of this user, so it cannot be changed here. Change what the group gives, or take the person out of the group."}
	errOwnPassword         = &server.APIError{Status: http.StatusForbidden, Code: "own_password", Message: "Change your own password at /api/account/password, which asks for the current one."}
	errPasswordChanged     = &server.APIError{Status: http.StatusConflict, Code: "password_changed", Message: "This user has chosen a password, or got a new link, since this page was loaded. Read again what happens now."}
	errEmailChanged        = &server.APIError{Status: http.StatusConflict, Code: "email_changed", Message: "This user has another email now. Read again whom you allow this for."}
	errUserInactive        = &server.APIError{Status: http.StatusConflict, Code: "user_inactive", Message: "This user is deactivated. Activate the user first."}
	errSessionNotFound     = &server.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such session. It may have ended already."}
	errLookAsAdministrator = server.Invalid("look_as_administrator", "You already see everything that an administrator sees. Choose someone with another role.")
	errUserNotFound        = &server.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such user."}

	// errNoEmail has the code of email.ErrNotConfigured, and says what works in its place.
	errNoEmail             = &server.APIError{Status: http.StatusConflict, Code: "email_not_configured", Message: "Plotgres is not set up to send email. An administrator can hand over a link instead."}
	errRecipientNotAllowed = &server.APIError{Status: http.StatusUnprocessableEntity, Code: "recipient_not_allowed", Message: "Plotgres may not send email to this domain. Tell the person yourself, without email, or ask whoever runs Plotgres to change PLOTGRES_SMTP_ALLOWED_DOMAINS."}
	errNoProvider          = &server.APIError{Status: http.StatusUnprocessableEntity, Code: "no_provider_for_email", Message: "No sign-in provider can connect this email with the current settings, so this person could not sign in."}
	errSignedInBefore      = &server.APIError{Status: http.StatusConflict, Code: "signed_in_before", Message: "This user has signed in before, so they need no invitation."}
	errEmailUsed           = &server.APIError{Status: http.StatusConflict, Code: "email_does_not_connect", Message: "The email does not connect this user to a provider any more. Allow it first."}
	errPasswordsOn         = &server.APIError{Status: http.StatusConflict, Code: "password_sign_in_on", Message: "Signing in with a password works on this server, so send this person a link to choose one."}
	errPasswordsOff        = &server.APIError{Status: http.StatusForbidden, Code: "password_sign_in_off", Message: "Signing in with a password is turned off on this server."}
	errNoAccount           = &server.APIError{Status: http.StatusForbidden, Code: "no_account", Message: "No account in Plotgres is connected to you. Ask an administrator to add you. If you have a password for Plotgres, sign in with it and connect this provider on the page of your account."}
	errDeactivated         = &server.APIError{Status: http.StatusForbidden, Code: "account_deactivated", Message: "Your account is deactivated. Ask an administrator."}
	errNoGroup             = &server.APIError{Status: http.StatusForbidden, Code: "no_group", Message: "You may use Plotgres only as a member of certain groups at this provider, and you are in none of them now. Ask an administrator."}
	errOtherIdentity       = &server.APIError{Status: http.StatusConflict, Code: "other_identity", Message: "Your account in Plotgres is connected to someone else at this provider. Ask an administrator to remove that connection."}
	errNotByEmail          = &server.APIError{Status: http.StatusConflict, Code: "not_by_email", Message: "There is an account in Plotgres with your email, but it is not connected to you. If it is yours, sign in with your password and connect this provider on the page of your account, or ask an administrator."}
	errIdentityTaken       = &server.APIError{Status: http.StatusConflict, Code: "identity_taken", Message: "Another account in Plotgres is already connected to this one."}
	errIdentityNotFound    = &server.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such connection to a provider."}
	errOnlyIdentity        = &server.APIError{Status: http.StatusConflict, Code: "only_way_in", Message: "You have no password to sign in with, so you could not sign in again. Ask an administrator."}
	errAdministratorFirst  = &server.APIError{Status: http.StatusForbidden, Code: "setup_needed", Message: "Plotgres is not set up yet. Create the administrator first, with the token from the server log."}
	errNotForThem          = &server.APIError{Status: http.StatusForbidden, Code: "other_person", Message: "Someone else is signed in at this browser now. Start again from your account."}

	// errSignedOut has the code of server.ErrSignInRequired, for someone who comes back from a provider.
	errSignedOut = &server.APIError{Status: http.StatusUnauthorized, Code: "sign_in_required", Message: "You are signed out, so nothing was connected. Sign in and start again from your account."}

	// ErrNotConfirmed is for an answer of a provider that does not prove who someone is.
	ErrNotConfirmed = &server.APIError{Status: http.StatusForbidden, Code: "sign_in_not_confirmed", Message: "The provider did not confirm who you are. Start again. If it happens again, the server log says why."}
	// ErrNotAllowed is for people whom the operator does not let in.
	ErrNotAllowed = &server.APIError{Status: http.StatusForbidden, Code: "provider_account_refused", Message: "This account cannot be used here. Choose the one of your organization."}

	errInvalidEmail    = &server.APIError{Status: http.StatusUnprocessableEntity, Code: "invalid_email", Message: "Enter a valid email address."}
	errInvalidName     = &server.APIError{Status: http.StatusUnprocessableEntity, Code: "invalid_name", Message: "The name must have 1 to 100 characters."}
	errInvalidRole     = &server.APIError{Status: http.StatusUnprocessableEntity, Code: "invalid_role", Message: "The role must be administrator, editor or viewer."}
	errInvalidPassword = &server.APIError{Status: http.StatusUnprocessableEntity, Code: "invalid_password", Message: "The password must have 12 to 1000 characters."}
)

// isRejection reports whether err means that a wrong secret was given.
func isRejection(err error) bool {
	return errors.Is(err, errInvalidCredentials) || errors.Is(err, errInvalidSetupToken) || errors.Is(err, errInvalidPasswordLink) ||
		errors.Is(err, errWrongCode) || errors.Is(err, errCodesStopped) || refusesPerson(err)
}

// refusesPerson reports whether err means that someone came from an identity provider and
// may not sign in.
func refusesPerson(err error) bool {
	for _, refusal := range []error{ErrNotConfirmed, ErrNotAllowed, errNoAccount, errDeactivated, errNoGroup, errOtherIdentity, errNotByEmail} {
		if errors.Is(err, refusal) {
			return true
		}
	}
	return false
}

func (s *Service) fail(w http.ResponseWriter, r *http.Request, err error) {
	server.WriteFailure(w, r, s.logger, err)
}
