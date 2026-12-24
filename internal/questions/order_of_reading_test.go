package questions

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/server"
)

// In a transaction that is no snapshot, each statement sees what was committed until it begins. So what says who may see a
// question comes after everything that is in it, and the levels after that: a change of both at once never shows the new
// question to those with the old access.
func TestAccessIsReadAfterTheQuestion(t *testing.T) {
	batch := &pgx.Batch{}
	queueWith(batch, server.User{ID: "00000000-0000-4000-8000-000000000000"}, "00000000-0000-4000-8000-000000000001", viewing)
	var question, levels []int
	for i, statement := range batch.QueuedQueries {
		if strings.Contains(statement.SQL, "q.archived_at IS NOT NULL") {
			question = append(question, i)
		}
		if strings.Contains(statement.SQL, "plotgres.connection_grants") {
			levels = append(levels, i)
		}
	}
	last := len(batch.QueuedQueries) - 1
	if len(question) != 1 || question[0] != last-1 || len(levels) != 1 || levels[0] != last {
		t.Errorf("of the statements 0 to %d, the question is %v and the levels are %v", last, question, levels)
	}
}
