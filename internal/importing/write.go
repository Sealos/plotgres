package importing

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/server"
)

// carryOut does what the plan says, in the transaction in which the plan was made.
func (s *Service) carryOut(ctx context.Context, tx pgx.Tx, p *plan, sourceID string) error {
	for _, c := range p.Connections {
		if c.Action == LeftOut || c.Problem != "" {
			continue
		}
		if c.Action == Create {
			var err error
			if err = s.connections.AllowPlace(ctx, c.Address); err != nil {
				return err
			}
			if c.ConnectionID, err = s.connections.CreateDraft(ctx, tx, c.draft); err != nil {
				return err
			}
			c.ConnectionName = c.Name
		}
		_, err := tx.Exec(ctx, `INSERT INTO plotgres.imported_items (source_id, kind, external_id, connection_id) VALUES ($1, 'connection', $2, $3)
			ON CONFLICT (source_id, kind, external_id) DO UPDATE SET connection_id = excluded.connection_id`, sourceID, c.ID, c.ConnectionID)
		if err != nil {
			return fmt.Errorf("remember an imported connection: %w", err)
		}
	}
	folders := map[string]string{} // by their path
	folderOf := func(r *itemReport) (string, error) {
		key := string(hashOf(r.Folder))
		if folders[key] == "" {
			id, err := library.FolderPath(ctx, tx, p.in.FolderID, r.Folder)
			if err != nil {
				return "", err
			}
			folders[key] = id
		}
		return folders[key], nil
	}
	place := func(kind library.Kind, r *itemReport) (string, error) {
		if r.Private || !r.Moves && r.Action != Create {
			return library.Personal, nil // It is ignored for what exists.
		}
		folder, err := folderOf(r)
		if err == nil && r.Moves {
			err = library.Share(ctx, tx, kind, r.LocalID, folder)
		}
		return folder, err
	}
	for _, id := range p.order {
		r := p.of[id]
		if r.instead != "" {
			_, err := tx.Exec(ctx, "UPDATE plotgres.imported_items SET external_id = $3 WHERE source_id = $1 AND kind = 'question' AND external_id = $2", sourceID, r.instead, r.ID)
			if err != nil {
				return fmt.Errorf("remember a question by its new name: %w", err)
			}
		}
		folder, err := place(library.Question, r)
		if err != nil {
			return err
		}
		if r.writes() {
			if err := s.writeQuestion(ctx, tx, p, r, folder, sourceID); err != nil {
				return fmt.Errorf("import the question %s: %w", r.ID, explained(r.Name, err))
			}
		} else if r.Moves {
			if err := markShared(ctx, tx, sourceID, library.Question, r.ID); err != nil {
				return err
			}
		}
	}
	for _, r := range p.Dashboards {
		folder, err := place(library.Dashboard, r)
		if err != nil {
			return err
		}
		if r.writes() {
			if err := s.writeDashboard(ctx, tx, p, r, folder, sourceID); err != nil {
				return fmt.Errorf("import the dashboard %s: %w", r.ID, explained(r.Name, err))
			}
		} else if r.Moves {
			if err := markShared(ctx, tx, sourceID, library.Dashboard, r.ID); err != nil {
				return err
			}
		}
	}
	present := make([]string, len(p.Questions))
	for i, r := range p.Questions {
		present[i] = r.ID
	}
	if _, err := tx.Exec(ctx, "UPDATE plotgres.imported_items SET present = external_id = ANY ($2) WHERE source_id = $1 AND kind = 'question'", sourceID, present); err != nil {
		return fmt.Errorf("remember which questions are gone: %w", err)
	}
	return record(ctx, tx, p)
}

// explained says which of many things the reason is about.
func explained(name string, err error) error {
	expected := new(server.APIError)
	if !errors.As(err, &expected) {
		return err
	}
	return &server.APIError{Status: expected.Status, Code: expected.Code, Message: fmt.Sprintf("Nothing was imported, because of %q: %s", name, expected.Message)}
}

func markShared(ctx context.Context, tx pgx.Tx, sourceID string, kind library.Kind, id string) error {
	if _, err := tx.Exec(ctx, "UPDATE plotgres.imported_items SET was_private = false WHERE source_id = $1 AND kind = $2 AND external_id = $3", sourceID, kind, id); err != nil {
		return fmt.Errorf("remember that something was shared: %w", err)
	}
	return nil
}

func (s *Service) writeQuestion(ctx context.Context, tx pgx.Tx, p *plan, r *itemReport, folder, sourceID string) error {
	q := p.questions[r.ID]
	draft := q.draft()
	draft.ConnectionID, draft.FolderID = p.connection(q.ConnectionID).ConnectionID, folder
	draft.Parameters = append([]parameters.Parameter{}, q.Parameters...)
	for i, declared := range draft.Parameters {
		if list := declared.Choices; list != nil && list.From == parameters.FromQuestion {
			copied := *list
			copied.QuestionID = p.of[list.QuestionID].LocalID
			draft.Parameters[i].Choices = &copied
		}
	}
	id := ""
	if r.Action == Update {
		id = r.LocalID
	}
	saved, err := s.questions.Put(ctx, tx, id, r.local.version, draft)
	if err != nil {
		return err
	}
	r.LocalID = saved.ID
	return remember(ctx, tx, sourceID, library.Question, r, saved.Version)
}

func (s *Service) writeDashboard(ctx context.Context, tx pgx.Tx, p *plan, r *itemReport, folder, sourceID string) error {
	d := p.dashboards[r.ID]
	draft, cards := d.draft(p)
	draft.FolderID = folder
	id := ""
	if r.Action == Update {
		id = r.LocalID
	}
	for i := range cards {
		if id == "" {
			cards[i].ID = "" // Those of a dashboard that was deleted are gone.
		}
	}
	saved, cardIDs, err := s.dashboards.Put(ctx, tx, id, r.local.version, draft, cards)
	if err != nil {
		return err
	}
	r.LocalID = saved.ID
	batch := &pgx.Batch{}
	for i, c := range d.Cards {
		batch.Queue(`INSERT INTO plotgres.imported_items (source_id, kind, external_id, card_id) VALUES ($1, 'card', $2, $3)
			ON CONFLICT (source_id, kind, external_id) DO UPDATE SET card_id = excluded.card_id`, sourceID, c.ID, cardIDs[i])
	}
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("remember imported cards: %w", err)
	}
	return remember(ctx, tx, sourceID, library.Dashboard, r, saved.Version)
}

// remember stores what an item became, and as what it was written. What an import updates keeps whether it was private.
func remember(ctx context.Context, tx pgx.Tx, sourceID string, kind library.Kind, r *itemReport, version int) error {
	private := r.Private && (r.Action == Create || r.local.wasPrivate)
	_, err := tx.Exec(ctx, `
		INSERT INTO plotgres.imported_items (source_id, kind, external_id, `+string(kind)+`_id, version, content_hash, was_private)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (source_id, kind, external_id) DO UPDATE SET `+string(kind)+`_id = excluded.`+string(kind)+`_id,
			version = excluded.version, content_hash = excluded.content_hash, was_private = excluded.was_private`,
		sourceID, kind, r.ID, r.LocalID, version, r.hash, private)
	if err != nil {
		return fmt.Errorf("remember an imported %s: %w", kind, err)
	}
	return nil
}

// record says in the activity log what was imported, and from where.
func record(ctx context.Context, tx pgx.Tx, p *plan) error {
	product, address := string(p.Product), p.Address
	changes := []audit.Change{{Field: "product", New: &product}, {Field: "address", New: &address}}
	count := func(field string, matches func(*itemReport) bool, items []*itemReport) {
		n := 0
		for _, r := range items {
			if matches(r) {
				n++
			}
		}
		if n > 0 {
			text := strconv.Itoa(n)
			changes = append(changes, audit.Change{Field: field, New: &text})
		}
	}
	count("questions_created", func(r *itemReport) bool { return r.Action == Create }, p.Questions)
	count("questions_updated", func(r *itemReport) bool { return r.Action == Update }, p.Questions)
	count("dashboards_created", func(r *itemReport) bool { return r.Action == Create }, p.Dashboards)
	count("dashboards_updated", func(r *itemReport) bool { return r.Action == Update }, p.Dashboards)
	return audit.Record(ctx, tx, audit.Event{Action: audit.LibraryImported, Actor: audit.CurrentUser(ctx), Changes: changes})
}
