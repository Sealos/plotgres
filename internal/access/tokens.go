package access

import (
	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/server"
)

// TokenTerms are expressions in SQL for what the settings of the server say about a token, see
// the fields of server.Token. OnlyProviders is for PasswordsOff.
type TokenTerms struct{ AlwaysOn, NeedsMCP, SignInDays, OnlyProviders, ApplicationAlwaysOn string }

// tokenState is what a token does now.
type tokenState string

const (
	tokenWorks  tokenState = "works"
	tokenPaused tokenState = "paused" // until its person signs in
	tokenEnded  tokenState = "ended"
)

// TokenPausesAt is an expression for when the tokens of a person pause, or null if they do not. u is their row
// in plotgres.users, and i that of plotgres.instance_settings. Whoever signs in only through a provider can have
// left the company without anybody telling Plotgres: that they do not come back is all that it can notice. Somebody
// with a password signs in without a provider, so for them it would say nothing. But it does if they have
// something from groups: a sign-in with a password ends that, so the last one was through the provider. That stays so when an administrator removes the group: a token that
// is paused must not go on by that. What it gave must
// not last longer than in a session either, see GroupsUntil.
func TokenPausesAt(terms TokenTerms) string {
	days := "coalesce(" + terms.SignInDays + ", i.api_token_sign_in_days)"
	return "least(CASE WHEN " + days + " > 0 AND (" + terms.OnlyProviders + " OR u.password_hash IS NULL OR u.groups_confirmed_at IS NOT NULL OR " + HasGroups + ")" +
		" THEN coalesce(u.last_sign_in_at, u.created_at) + make_interval(days => " + days + ") END, " + GroupsUntil + ", u.groups_confirmed_at + " + groupTime + ")"
}

// TokenState is an expression for the state of a row t of plotgres.api_tokens. This is the only place that decides
// whether a token works. Whoever uses one needs it, as ValidSession for a session, and TokenError for what to say.
func TokenState(terms TokenTerms) string {
	return "(SELECT CASE" +
		" WHEN t.expires_at <= now() OR NOT (" + terms.AlwaysOn + " OR i.api_tokens_enabled) OR " + terms.NeedsMCP + " AND NOT i.mcp_enabled" +
		" OR t.application_host IS NOT NULL AND NOT (" + terms.ApplicationAlwaysOn + " OR EXISTS (SELECT FROM plotgres.application_hosts h WHERE h.host = t.application_host))" +
		" OR t.user_id IS NOT NULL AND u.active IS NOT TRUE THEN '" + string(tokenEnded) + "'" +
		" WHEN " + TokenPausesAt(terms) + " <= now() THEN '" + string(tokenPaused) + "'" +
		" ELSE '" + string(tokenWorks) + "' END" +
		" FROM plotgres.instance_settings i LEFT JOIN plotgres.users u ON u.id = t.user_id)"
}

// TokenError is nil for a TokenState with which a token works.
func TokenError(state string) error {
	switch tokenState(state) {
	case tokenWorks:
		return nil
	case tokenPaused:
		return server.ErrTokenPaused
	case tokenEnded:
	}
	return server.ErrTokenRequired
}

// QueueToken asks in a batch whether the token of a user works now, and is theirs. The function that it returns is
// for after the batch: it returns server.ErrTokenRequired or server.ErrTokenPaused if not, and otherwise the role of a
// service token. The lock makes whoever revokes it come before or after the change of the transaction. An earlier
// statement has locked the person, if there is one.
func QueueToken(batch *pgx.Batch, user server.User) (check func() (server.Role, error)) {
	token := *user.Token
	var role server.Role
	state := string(tokenEnded) // There is no row if it was revoked.
	batch.Queue(`
		SELECT coalesce(t.role, ''), `+TokenState(TokenTerms{"$3::boolean", "$4::boolean", "$5::integer", "$6::boolean", "$7::boolean"})+` FROM plotgres.api_tokens t
		WHERE t.id = $1 AND t.user_id IS NOT DISTINCT FROM $2
		FOR SHARE OF t`, token.ID, user.PersonID(), token.AlwaysOn, token.NeedsMCP, token.SignInDays, token.PasswordsOff, token.ApplicationAlwaysOn).Query(func(rows pgx.Rows) error {
		_, err := pgx.ForEachRow(rows, []any{&role, &state}, func() error { return nil })
		return err
	})
	return func() (server.Role, error) {
		if err := TokenError(state); err != nil {
			return "", err
		}
		return role, nil
	}
}
