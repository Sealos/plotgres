package results

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/secret"
)

type cancelled struct{}

func (cancelled) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, context.Canceled
}

// PostgreSQL can have added the row before the answer was cancelled. If Discard did not
// know, an incomplete result would stay.
func TestCancelledStartIsDiscarded(t *testing.T) {
	keys, err := secret.NewKeyring(config.NewSecret(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	r := &Recorder{service: &Service{limits: Limits{Bytes: 1 << 20}}, pieces: keys.NewPieces("test")}
	if err := r.store(t.Context(), cancelled{}, []byte("rows"), false); err == nil {
		t.Fatal("no error")
	}
	if !r.started {
		t.Error("Discard would leave the row")
	}
}
