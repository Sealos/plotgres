package access

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/server"
)

// ValidToken is the condition for a row t of plotgres.api_tokens that works now, apart from its
// person, who has to be active. alwaysOn and needsMCP are expressions, see server.Token. Whoever uses
// a token needs this, as ValidSession for a session.
func ValidToken(alwaysOn, needsMCP string) string {
	return "(t.expires_at > now() AND EXISTS (SELECT FROM plotgres.instance_settings i" +
		" WHERE (" + alwaysOn + " OR i.api_tokens_enabled) AND (NOT " + needsMCP + " OR i.mcp_enabled)))"
}

// CheckToken returns server.ErrTokenRequired if the token of a user does not work now, or is not
// theirs. The lock makes whoever revokes it come before or after the change of the transaction. The
// caller has locked the person, if there is one. It returns the role of a service token.
func CheckToken(ctx context.Context, tx pgx.Tx, user server.User) (role server.Role, err error) {
	token := *user.Token
	rows, _ := tx.Query(ctx, `
		SELECT coalesce(t.role, '') FROM plotgres.api_tokens t
		WHERE t.id = $1 AND t.user_id IS NOT DISTINCT FROM $2 AND `+ValidToken("$3::boolean", "$4::boolean")+`
		FOR SHARE OF t`, token.ID, user.PersonID(), token.AlwaysOn, token.NeedsMCP)
	tag, err := pgx.ForEachRow(rows, []any{&role}, func() error { return nil })
	if err != nil {
		return "", fmt.Errorf("check a token: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return "", server.ErrTokenRequired
	}
	return role, nil
}
