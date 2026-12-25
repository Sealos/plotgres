package access

import (
	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/server"
)

// ValidLook is the condition for a row l of plotgres.looks that works now: with it, a session shows Plotgres as somebody
// else. The time is not over, the session is one of the administrator, both are active, and both still have the
// role that they had. It is the only place that decides this, as ValidSession for a session.
const ValidLook = `(l.ends_at > now()
	AND EXISTS (SELECT FROM plotgres.sessions s JOIN plotgres.users looker ON looker.id = s.user_id
		WHERE s.id = l.session_id AND looker.id = l.looker_id AND looker.active AND looker.role = 'administrator' AND ` + ValidSession + `)
	AND EXISTS (SELECT FROM plotgres.users person WHERE person.id = l.user_id AND person.active AND person.role = l.role))`

// ErrLookChanged is for a request that was sent as somebody else than the session is for now: a look began or ended since.
// It has the code of a request for another person, so that a page is loaded again.
var ErrLookChanged = &server.APIError{Status: 409, Code: "other_user", Message: "This browser shows Plotgres as somebody else now. Load the page again."}

// QueueLook asks in a batch whether the look of a user works now. The function that it returns is for after the batch, and
// returns ErrLookChanged if not. Earlier statements have locked both people.
func QueueLook(batch *pgx.Batch, user server.User) (check func() error) {
	valid := false
	batch.Queue("SELECT EXISTS (SELECT FROM plotgres.looks l WHERE l.id = $1 AND l.session_id = $2 AND l.user_id = $3 AND "+ValidLook+")",
		user.Look.ID, user.SessionID, user.Look.UserID).QueryRow(func(row pgx.Row) error { return row.Scan(&valid) })
	return func() error {
		if !valid {
			return ErrLookChanged
		}
		return nil
	}
}
