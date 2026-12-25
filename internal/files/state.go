package files

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

// product is how the tables of the import call files.
const product = "files"

// known is what became of an item of a file.
type known struct {
	// id is nil if somebody deleted it here.
	id      *string
	version *int
	hash    []byte
	path    string
	present bool
}

// state is what the files of one source are here.
type state struct {
	tx   pgx.Tx
	user server.User
	// sourceID is empty if nothing was applied yet.
	sourceID string
	// known has the items by their identifiers in files, and outside those by their identifiers here.
	known   map[Kind]map[string]known
	outside map[Kind]map[string]string
	// others has the sources that manage something else, by the identifiers here.
	others map[Kind]map[string]string
	// cardsAndFilters has the cards and filters by their identifiers in files, and outsideParts the other way round.
	cardsAndFilters, outsideParts map[string]string
	// sharedNames are those of variables that would fit several connections.
	sharedNames map[string]bool
}

func column(kind Kind) string { return string(kind) + "_id" }

func readState(ctx context.Context, tx pgx.Tx, user server.User, name string) (*state, error) {
	s := &state{tx: tx, user: user, known: map[Kind]map[string]known{}, outside: map[Kind]map[string]string{}, others: map[Kind]map[string]string{}, cardsAndFilters: map[string]string{}, outsideParts: map[string]string{}}
	rows, _ := tx.Query(ctx, "SELECT id::text FROM plotgres.import_sources WHERE product = $1 AND instance = $2", product, name)
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("find the source of files: %w", err)
	}
	if len(found) > 0 {
		s.sourceID = found[0]
	}
	for _, kind := range kinds {
		s.known[kind], s.outside[kind], s.others[kind] = map[string]known{}, map[string]string{}, map[string]string{}
	}
	var (
		kind             Kind
		external, source string
		isOurs           bool
		k                known
	)
	rows, _ = tx.Query(ctx, `
		SELECT i.kind, i.external_id, s.instance, s.instance = $2, coalesce(i.folder_id, i.user_id, i.group_id, i.connection_id, i.question_id, i.dashboard_id, i.event_id)::text,
			i.version, i.content_hash, coalesce(i.path, ''), i.present
		FROM plotgres.imported_items i JOIN plotgres.import_sources s ON s.id = i.source_id
		WHERE s.product = $1 AND i.kind NOT IN ('card', 'filter') ORDER BY i.source_id, i.kind, i.external_id`, product, name)
	if _, err := pgx.ForEachRow(rows, []any{&kind, &external, &source, &isOurs, &k.id, &k.version, &k.hash, &k.path, &k.present}, func() error {
		switch {
		case isOurs:
			s.known[kind][external] = k
			if k.id != nil {
				s.outside[kind][*k.id] = external
			}
		case k.id != nil && k.present:
			s.others[kind][*k.id] = source
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("find what files manage: %w", err)
	}
	if s.sourceID == "" {
		return s, nil
	}
	var id string
	rows, _ = tx.Query(ctx, "SELECT kind, external_id, coalesce(card_id, filter_id)::text FROM plotgres.imported_items WHERE source_id = $1 AND kind IN ('card', 'filter') AND num_nonnulls(card_id, filter_id) = 1 ORDER BY external_id", s.sourceID)
	if _, err := pgx.ForEachRow(rows, []any{&kind, &external, &id}, func() error {
		s.cardsAndFilters[string(kind)+" "+external], s.outsideParts[id] = id, external
		return nil
	}); err != nil {
		return nil, fmt.Errorf("find the cards and filters of files: %w", err)
	}
	return s, nil
}

// manages reports whether the source has something of a kind.
func (s *state) manages(kind Kind) bool {
	for _, k := range s.known[kind] {
		if k.present && k.id != nil {
			return true
		}
	}
	return false
}

// outsideOf returns what files call something. What they do not know yet has the identifier that it has here.
func (s *state) outsideOf(kind Kind, id string) string {
	if external, ok := s.outside[kind][id]; ok {
		return external
	}
	return id
}

// partOutside is outsideOf for a card or a filter. In a file, its identifier counts only in its dashboard.
func (s *state) partOutside(dashboard, id string) string {
	external := s.outsideParts[id]
	if len(external) > len(dashboard)+1 && external[:len(dashboard)+1] == dashboard+"/" {
		return external[len(dashboard)+1:]
	}
	return id
}

// standing is what somebody may know of an item of the library.
type standing int

const (
	// absent is also for what the person may not know of. Nothing may tell the one from the other.
	absent standing = iota
	there
	archived
	personal
	// closed is for what they see and may not change.
	closed
	// sent is for an event that came from a program.
	sent
)

// look finds out about an item of the library, by its identifier here.
func (s *state) look(ctx context.Context, kind Kind, id string) (standing, error) {
	var (
		folder, owner, connection, questionKind string
		inArchive, byProgram                    bool
	)
	table, extra, program := "plotgres.dashboards", "'', ''", "false"
	switch kind {
	case Question:
		table, extra = "plotgres.questions", "i.connection_id::text, i.kind"
	case Event:
		table, program = "plotgres.chart_events", "i.address_id IS NOT NULL"
	case Dashboard, Folder, User, Group, Connection, aboutSource:
	}
	archive, ownerOf := "i.archived_at IS NOT NULL", library.OwnerOf("i")
	if kind == Event {
		archive, ownerOf = "false", "i.owner_id"
	}
	err := s.tx.QueryRow(ctx, "SELECT "+library.FolderOf("i")+", "+ownerOf+"::text, "+archive+", "+extra+", "+program+" FROM "+table+" i WHERE i.id = $1", id).Scan(&folder, &owner, &inArchive, &connection, &questionKind, &byProgram)
	if errors.Is(err, pgx.ErrNoRows) {
		return absent, nil
	}
	if err != nil {
		return absent, fmt.Errorf("find an item of a file: %w", err)
	}
	if !library.MaySee(s.user, folder, owner) {
		return absent, nil
	}
	mayChange := true
	if kind == Question {
		level, err := access.On(ctx, s.tx, s.user, connection)
		if err != nil {
			return absent, err
		}
		if !level.Allows(access.View) {
			return absent, nil
		}
		mayChange = level.Allows(editing(questionKind))
	}
	switch {
	case inArchive && !mayChange: // They would not see it in the archive either.
		return absent, nil
	case inArchive:
		return archived, nil
	case byProgram:
		return sent, nil
	case folder == library.Personal:
		return personal, nil
	case !mayChange:
		return closed, nil
	}
	return there, nil
}

// connections returns the names of those that the person may use, by their identifiers.
func (s *state) connections(ctx context.Context) (map[string]string, error) {
	levels, err := access.All(ctx, s.tx, s.user)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	var id, name string
	rows, _ := s.tx.Query(ctx, "SELECT id::text, name FROM plotgres.connections WHERE id = ANY ($1::uuid[])", levels.Allowing(access.View))
	if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { names[id] = name; return nil }); err != nil {
		return nil, fmt.Errorf("find the connections for files: %w", err)
	}
	return names, nil
}

// isPart reports whether a kind belongs to what a run is about.
func isPart(parts []Kind, kind Kind) bool { return slices.Contains(parts, kind) }
