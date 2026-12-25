// Package lists has what people paste from spreadsheets, to use it like a table. The rows are stored encrypted, and go to
// PostgreSQL as bound values with each query. Nothing is written to a data server.
//
// SQL and definitions name a list. Which one that is depends on who asks: see Store.Find and QueueOfQuestions.
package lists

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
)

// validName is that of the names in SQL, in lower case, so that nobody has to think of it.
var validName = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,49}$`)

// Known is a list that somebody may use, without its values.
type Known struct {
	ID        string
	Version   int
	Name      string
	IsPrivate bool
	Columns   []parameters.ListColumn
	// Ambiguous is whether the person has a private list with the name of one of the team, so that nobody knows which is meant.
	Ambiguous bool
	// OnlyPrivate is whether it is a private list of the person, asked for by what starts from a question of the team.
	OnlyPrivate bool
}

// Problem says why the list cannot be used, as the end of a sentence, or is empty.
func (k Known) Problem() string {
	if k.Ambiguous {
		return "is the name of a list of yours and of one of the team, so nobody knows which is meant. Delete yours, or save it with another name"
	}
	if k.OnlyPrivate {
		return "is a private list of yours, and this starts from a question of the team, which cannot read it. Share the list with the team first, or save the question as one of your own"
	}
	return ""
}

// ByName returns one of the lists.
func ByName(known []Known, name string) (Known, bool) {
	i := slices.IndexFunc(known, func(k Known) bool { return k.Name == name })
	if i < 0 {
		return Known{}, false
	}
	return known[i], true
}

// Store reads lists for queries.
type Store struct {
	db   *pgxpool.Pool
	keys *secret.Keyring
}

// NewStore returns a Store.
func NewStore(db *pgxpool.Pool, keys *secret.Keyring) *Store { return &Store{db, keys} }

const knownColumns = `l.id::text, l.version, l.name, l.is_private,
	array_agg(c.name ORDER BY c.position), array_agg(c.type ORDER BY c.position), array_agg(c.is_unique ORDER BY c.position)`

func scanKnown(row pgx.CollectableRow, before ...any) (Known, error) {
	var (
		k            Known
		names, types []string
		unique       []bool
	)
	err := row.Scan(append(before, &k.ID, &k.Version, &k.Name, &k.IsPrivate, &names, &types, &unique)...)
	for i := range names {
		k.Columns = append(k.Columns, parameters.ListColumn{Name: names[i], Type: parameters.Type(types[i]), Unique: unique[i]})
	}
	return k, err
}

// add notes a list, or that its name has two.
func add(known []Known, k Known) []Known {
	if i := slices.IndexFunc(known, func(other Known) bool { return other.Name == k.Name }); i >= 0 {
		known[i].Ambiguous = true
		return known
	}
	return append(known, k)
}

// Find returns the lists with these names that a person may use in a query that is not saved: those of the team, and their
// own. The caller has checked the access to the connection.
//
// from are the questions from which the query starts, such as the one that it changes, or empty. What starts from a question
// that others have means the same lists as that one does: those of the team.
func Find(ctx context.Context, db access.DB, user server.User, connectionID string, names []string, from ...string) ([]Known, error) {
	if len(names) == 0 {
		return nil, nil
	}
	return findKnown(ctx, db, user, connectionID, names, from)
}

// All is Find for every list that a person may use on a connection. Those that cannot be used have a Problem.
func All(ctx context.Context, db access.DB, user server.User, connectionID string, from ...string) ([]Known, error) {
	return findKnown(ctx, db, user, connectionID, nil, from)
}

// isTeams reports whether one of the questions belongs to others. A question that this user cannot see changes nothing, so that
// nobody learns that there is one.
func isTeams(ctx context.Context, db access.DB, user server.User, connectionID string, from []string) (found bool, err error) {
	ids := []string{}
	for _, id := range from {
		if parsed, err := access.ParseID(id); err == nil {
			ids = append(ids, parsed)
		}
	}
	if len(ids) == 0 {
		return false, nil
	}
	rows, _ := db.Query(ctx, `SELECT EXISTS (SELECT FROM plotgres.questions q WHERE q.id = ANY ($1::uuid[]) AND q.connection_id = $2
		AND (q.folder_id IS NOT NULL OR $3 AND `+library.OwnerOf("q")+`::text <> $4))`,
		ids, connectionID, user.Role == server.RoleAdministrator, ownerOf(user))
	if found, err = pgx.CollectExactlyOneRow(rows, pgx.RowTo[bool]); err != nil {
		return false, fmt.Errorf("find whose question something starts from: %w", err)
	}
	return found, nil
}

func findKnown(ctx context.Context, db access.DB, user server.User, connectionID string, names, from []string) ([]Known, error) {
	onlyTeam, err := isTeams(ctx, db, user, connectionID, from)
	if err != nil {
		return nil, err
	}
	rows, _ := db.Query(ctx, `
		SELECT `+knownColumns+` FROM plotgres.lists l JOIN plotgres.list_columns c ON c.list_id = l.id
		WHERE l.connection_id = $1 AND ($2::text[] IS NULL OR l.name = ANY ($2)) AND (NOT l.is_private OR l.owner_id::text = $3)
		GROUP BY l.id ORDER BY l.name, l.is_private`, connectionID, names, ownerOf(user))
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Known, error) { return scanKnown(row) })
	if err != nil {
		return nil, fmt.Errorf("find lists: %w", err)
	}
	var known []Known
	for _, k := range found { // Those of the team come first.
		if !onlyTeam || !k.IsPrivate {
			known = add(known, k)
		} else if _, isTeams := ByName(known, k.Name); !isTeams {
			k.OnlyPrivate = true
			known = append(known, k)
		}
	}
	return known, nil
}

// ownerOf is whose private lists somebody may use. A visitor may use none, whoever made their link.
func ownerOf(user server.User) string {
	if user.Link != nil {
		return ""
	}
	return user.PrivateID()
}

// QueueOfQuestions reads in a batch the lists of saved questions, by the identifiers of the questions. which is an expression
// for an array with these, and ids its parameter. A question of the team has only lists of the team. A private one also has
// those that are private to its owner, but only for the owner: not even an administrator may use them.
func QueueOfQuestions(batch *pgx.Batch, user server.User, which string, ids []string) map[string][]Known {
	known := map[string][]Known{}
	batch.Queue(`
		SELECT q.id::text, `+knownColumns+`
		FROM plotgres.question_lists u
		JOIN plotgres.questions q ON q.id = u.question_id
		JOIN plotgres.lists l ON l.connection_id = q.connection_id AND l.name = u.name
			AND (NOT l.is_private OR q.folder_id IS NULL AND l.owner_id = `+library.OwnerOf("q")+` AND l.owner_id::text = $2)
		JOIN plotgres.list_columns c ON c.list_id = l.id
		WHERE u.question_id = ANY (`+which+`)
		GROUP BY q.id, l.id ORDER BY q.id, l.is_private`, ids, ownerOf(user)).Query(func(rows pgx.Rows) error {
		_, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (struct{}, error) {
			var id string
			k, err := scanKnown(row, &id)
			known[id] = add(known[id], k)
			return struct{}{}, err
		})
		return err
	})
	return known
}

// Shared returns the columns of the lists of the team that questions read, by the identifiers of the questions and the names.
// It is for finding out what SQL means, so the values are not there.
func Shared(ctx context.Context, db access.DB, questionIDs []string) (map[string]parameters.Lists, error) {
	batch := &pgx.Batch{}
	known := QueueOfQuestions(batch, server.User{}, "$1::uuid[]", questionIDs)
	if err := db.SendBatch(ctx, batch).Close(); err != nil {
		return nil, fmt.Errorf("find the lists of questions: %w", err)
	}
	found := map[string]parameters.Lists{}
	for id, all := range known {
		found[id] = parameters.Lists{}
		for _, k := range all {
			found[id][k.Name] = parameters.List{Name: k.Name, Columns: k.Columns}
		}
	}
	return found, nil
}

// errChanged is for a list that was replaced between two moments of one request.
var errChanged = &server.APIError{Status: http.StatusConflict, Code: "list_changed", Message: "Somebody changed a list just now. Run it again."}

// Load reads the values of lists that Find or QueueOfQuestions returned a moment ago.
func (s *Store) Load(ctx context.Context, known []Known) (parameters.Lists, error) {
	if len(known) == 0 {
		return nil, nil //nolint:nilnil // There are none, which is no error.
	}
	ids := make([]string, len(known))
	for i, k := range known {
		if problem := k.Problem(); problem != "" {
			return nil, server.Invalid("ambiguous_list", k.Name+" "+problem+".")
		}
		ids[i] = k.ID
	}
	type stored struct {
		ID, ConnectionID string
		Version          int
		KeyID            string
		Data             []byte
	}
	rows, _ := s.db.Query(ctx, "SELECT id::text, connection_id::text, version, key_id, data FROM plotgres.lists WHERE id = ANY ($1::uuid[])", ids)
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[stored])
	if err != nil {
		return nil, fmt.Errorf("load lists: %w", err)
	}
	loaded := parameters.Lists{}
	for _, k := range known {
		i := slices.IndexFunc(found, func(f stored) bool { return f.ID == k.ID && f.Version == k.Version })
		if i < 0 {
			return nil, errChanged
		}
		cells, err := s.open(found[i].ID, found[i].ConnectionID, found[i].Version, found[i].KeyID, found[i].Data)
		if err != nil {
			return nil, err
		}
		list := parameters.List{Name: k.Name, Columns: k.Columns}
		for _, column := range cells {
			list.Values = append(list.Values, parameters.ListValues(column))
		}
		loaded[k.Name] = list
	}
	return loaded, nil
}

var (
	errUnreadable = &server.APIError{Status: http.StatusConflict, Code: "list_unreadable",
		Message: "What is stored for this list is damaged. Replace the list by pasting it again."}
	// errNoKey also happens for a moment while the key is replaced and servers with only one of the keys still run.
	errNoKey = &server.APIError{Status: http.StatusConflict, Code: "list_key_missing",
		Message: "This server does not have the encryption key of the list. If the key is being replaced just now, try again in a few minutes. Otherwise an administrator can add the earlier key again. If it is lost, the list has to be pasted again."}
)

// purpose says what the values belong to, for their key. So nobody who can write to the database can give a question the values
// of another list, or older ones.
func purpose(id, connectionID string, version int) string {
	return fmt.Sprintf("plotgres list 1 %s connection %s %d", id, connectionID, version)
}

// seal encrypts the cells of a list, by column.
func (s *Store) seal(id, connectionID string, version int, cells [][]*string) (keyID string, data []byte, err error) {
	var packed bytes.Buffer
	writer := gzip.NewWriter(&packed)
	if err := json.NewEncoder(writer).Encode(cells); err != nil {
		return "", nil, fmt.Errorf("pack a list: %w", err)
	}
	if err := writer.Close(); err != nil {
		return "", nil, fmt.Errorf("pack a list: %w", err)
	}
	pieces := s.keys.NewPieces(purpose(id, connectionID, version))
	return pieces.KeyID, pieces.Seal(0, true, packed.Bytes()), nil
}

func (s *Store) open(id, connectionID string, version int, keyID string, data []byte) (cells [][]*string, err error) {
	pieces, err := s.keys.OpenPieces(keyID, purpose(id, connectionID, version))
	if err != nil {
		return nil, errNoKey
	}
	packed, err := pieces.Open(0, true, data)
	if err != nil {
		return nil, errUnreadable
	}
	reader, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, fmt.Errorf("unpack a list: %w", err)
	}
	// It cannot be larger than what was stored, because nobody else can encrypt it.
	content, err := io.ReadAll(reader)
	if err == nil {
		err = json.Unmarshal(content, &cells)
	}
	if err != nil {
		return nil, fmt.Errorf("unpack a list: %w", err)
	}
	return cells, nil
}

// Renew encrypts with the current key what still has an earlier one, so that nobody has to paste a list again after the key was
// replaced. A list whose key is gone stays as it is.
func (s *Service) Renew(ctx context.Context) {
	current := s.keys.NewPieces("").KeyID
	rows, _ := s.db.Query(ctx, "SELECT id::text, connection_id::text, version FROM plotgres.lists WHERE key_id <> $1", current)
	type outdated struct {
		ID, ConnectionID string
		Version          int
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[outdated])
	for _, l := range found {
		err = errors.Join(err, s.renew(ctx, l.ID, l.ConnectionID, l.Version))
	}
	if err != nil && ctx.Err() == nil {
		s.logger.LogAttrs(ctx, slog.LevelWarn, "some lists still need an earlier encryption key", slog.Any("error", err))
	}
}

func (s *Store) renew(ctx context.Context, id, connectionID string, version int) error {
	var (
		keyID string
		data  []byte
	)
	err := s.db.QueryRow(ctx, "SELECT key_id, data FROM plotgres.lists WHERE id = $1 AND version = $2", id, version).Scan(&keyID, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // Somebody was faster.
	}
	if err != nil {
		return fmt.Errorf("load a list for a new key: %w", err)
	}
	cells, err := s.open(id, connectionID, version, keyID, data)
	if err != nil {
		return fmt.Errorf("list %s: %w", id, err)
	}
	keyID, data, err = s.seal(id, connectionID, version, cells)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(ctx, "UPDATE plotgres.lists SET key_id = $3, data = $4 WHERE id = $1 AND version = $2", id, version, keyID, data); err != nil {
		return fmt.Errorf("store a list with a new key: %w", err)
	}
	return nil
}
