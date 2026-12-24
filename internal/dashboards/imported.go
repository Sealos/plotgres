package dashboards

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// importedAs is what a card or a filter is called in another product. See internal/importing.
type importedAs struct {
	SourceID   string `json:"source_id"`
	ExternalID string `json:"external_id"`
}

// findImported returns as what an import knows cards or filters, by their identifiers. kind is card or filter.
func findImported(ctx context.Context, tx pgx.Tx, kind string, ids []string) (map[string][]importedAs, error) {
	found := map[string][]importedAs{}
	var id string
	var one importedAs
	rows, _ := tx.Query(ctx, "SELECT "+kind+"_id::text, source_id::text, external_id FROM plotgres.imported_items WHERE "+kind+"_id = ANY ($1::uuid[]) ORDER BY source_id, external_id", ids)
	if _, err := pgx.ForEachRow(rows, []any{&id, &one.SourceID, &one.ExternalID}, func() error { found[id] = append(found[id], one); return nil }); err != nil {
		return nil, fmt.Errorf("find what an import made of a dashboard: %w", err)
	}
	return found, nil
}

// addImported says of the cards and the filters of a version as what an import knows them.
func (c *content) addImported(ctx context.Context, tx pgx.Tx) error {
	cards, filters := make([]string, len(c.Cards)), make([]string, len(c.Filters))
	for i, card := range c.Cards {
		cards[i] = card.ID
	}
	for i, f := range c.Filters {
		filters[i] = f.ID
	}
	known, err := findImported(ctx, tx, "card", cards)
	if err != nil {
		return err
	}
	for i, card := range c.Cards {
		c.Cards[i].Imported = known[card.ID]
	}
	c.ImportedFilters, err = findImported(ctx, tx, "filter", filters)
	return err
}

// connectImported makes the next import find what a restored version brought back, so that it changes that and does not make
// anything new: public links are for a card, and embeds sign a filter. If an import has made another one of the same thing
// meanwhile, and that is still there, it stays with that. kind is card or filter, and known has only what is there.
func connectImported(ctx context.Context, tx pgx.Tx, kind string, known map[string][]importedAs) error {
	batch := &pgx.Batch{}
	for id, all := range known {
		for _, one := range all {
			batch.Queue(`INSERT INTO plotgres.imported_items (source_id, kind, external_id, `+kind+`_id)
				SELECT id, $4, $2, $3 FROM plotgres.import_sources WHERE id = $1 ON CONFLICT DO NOTHING`, one.SourceID, one.ExternalID, id, kind)
		}
	}
	if batch.Len() == 0 {
		return nil
	}
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("connect a dashboard with an import again: %w", err)
	}
	return nil
}
