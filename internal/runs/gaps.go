package runs

import (
	"context"

	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/query"
)

// gapReader takes the last column off a result, which says whether periods without rows are
// missing in it. Nothing after it knows that there was one.
type gapReader struct {
	query.Consumer
	hasGaps bool
}

// readGaps returns a consumer for the result of a statement, and what completes its summary.
func readGaps(statement parameters.Statement, to query.Consumer) (query.Consumer, func(*query.Summary)) {
	if !statement.TellsGaps {
		return to, func(*query.Summary) {}
	}
	reader := &gapReader{Consumer: to}
	return reader, func(summary *query.Summary) { summary.HasGaps = reader.hasGaps }
}

func (g *gapReader) Columns(ctx context.Context, columns []query.Column) error {
	return g.Consumer.Columns(ctx, columns[:len(columns)-1])
}

func (g *gapReader) Row(ctx context.Context, values [][]byte) error {
	last := len(values) - 1
	g.hasGaps = string(values[last]) == "t"
	return g.Consumer.Row(ctx, values[:last])
}
