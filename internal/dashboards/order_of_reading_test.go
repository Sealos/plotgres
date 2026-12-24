package dashboards

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/server"
)

type refusedBatch struct{ pgx.BatchResults }

func (refusedBatch) Close() error { return errors.New("refused") }

// onlyBatch is a transaction that keeps the first batch, and runs nothing.
type onlyBatch struct {
	pgx.Tx
	batch *pgx.Batch
}

func (o *onlyBatch) SendBatch(_ context.Context, batch *pgx.Batch) pgx.BatchResults {
	o.batch = batch
	return refusedBatch{}
}

// Whether somebody may see a dashboard is read after everything that is on it, as with questions.
func TestAccessIsReadAfterTheCard(t *testing.T) {
	tx := &onlyBatch{}
	if _, err := CardToRun(t.Context(), tx, server.User{}, "d", "c", nil); err == nil || tx.batch == nil {
		t.Fatalf("no batch was sent: %v", err)
	}
	for i, statement := range tx.batch.QueuedQueries {
		if isAccess, isLast := strings.Contains(statement.SQL, "i.archived_at IS NULL"), i == len(tx.batch.QueuedQueries)-1; isAccess != isLast {
			t.Errorf("statement %d of %d: %s", i, len(tx.batch.QueuedQueries), statement.SQL)
		}
	}
}
