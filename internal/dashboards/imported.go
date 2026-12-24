package dashboards

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// importedCard is what a card is called in another product. See internal/importing.
type importedCard struct {
	SourceID   string `json:"source_id"`
	ExternalID string `json:"external_id"`
}

// addImported says of each card as what an import knows it.
func addImported(ctx context.Context, tx pgx.Tx, cards []keptCard) error {
	at, ids := map[string]int{}, make([]string, len(cards))
	for i, c := range cards {
		at[c.ID], ids[i] = i, c.ID
	}
	var id string
	var one importedCard
	rows, _ := tx.Query(ctx, "SELECT card_id::text, source_id::text, external_id FROM plotgres.imported_items WHERE card_id = ANY ($1::uuid[]) ORDER BY source_id, external_id", ids)
	if _, err := pgx.ForEachRow(rows, []any{&id, &one.SourceID, &one.ExternalID}, func() error {
		cards[at[id]].Imported = append(cards[at[id]].Imported, one)
		return nil
	}); err != nil {
		return fmt.Errorf("find imported cards: %w", err)
	}
	return nil
}

// connectImported makes the next import find the cards that a restored version brought back, so that it changes them and does
// not make new ones: public links are for a card. If an import has made another card of the same thing meanwhile, and that
// one is still there, it stays with that. ids are those of the cards.
func connectImported(ctx context.Context, tx pgx.Tx, cards []cardInput, ids []string) error {
	batch := &pgx.Batch{}
	for i, c := range cards {
		for _, known := range c.imported {
			batch.Queue(`INSERT INTO plotgres.imported_items (source_id, kind, external_id, card_id)
				SELECT id, 'card', $2, $3 FROM plotgres.import_sources WHERE id = $1 ON CONFLICT DO NOTHING`, known.SourceID, known.ExternalID, ids[i])
		}
	}
	if batch.Len() == 0 {
		return nil
	}
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("connect cards with an import again: %w", err)
	}
	return nil
}
