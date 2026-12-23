package saml

import (
	"context"
	"fmt"
	"time"

	"github.com/crewjam/saml"
	"github.com/jackc/pgx/v5/pgxpool"
)

// rememberIn keeps the requests that were answered in the metadata database, for all
// instances together.
func rememberIn(db *pgxpool.Pool) func(context.Context, string) (bool, error) {
	return func(ctx context.Context, request string) (bool, error) {
		tag, err := db.Exec(ctx, "INSERT INTO plotgres.saml_answers (id) VALUES ($1) ON CONFLICT DO NOTHING", request)
		if err != nil {
			return false, fmt.Errorf("remember the answer: %w", err)
		}
		return tag.RowsAffected() == 1, nil
	}
}

// once lets a request be answered only one time. The library calls it when everything about
// an answer is right, so strangers cannot fill the table. An assertion names its request, so
// this also refuses to take the same assertion twice.
type once struct {
	remember func() (first bool, err error)
	// err is why it could not be remembered.
	err error
}

// Consume implements saml.AssertionReplayCache.
func (o *once) Consume(string, time.Time) error {
	first, err := o.remember()
	if err != nil {
		o.err = err
		return err
	}
	if !first {
		return saml.ErrAssertionReplayed
	}
	return nil
}
