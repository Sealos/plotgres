package results

import (
	"bytes"
	"compress/flate"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/catalog"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	// chunkSize is how much of a result is compressed and encrypted at a time, and so what
	// storing or showing one needs in memory, besides the largest row.
	chunkSize = 256 << 10

	// compression is the lowest level that also makes text without repetitions smaller, such as
	// identifiers. The ones above it cost more time than they save.
	compression = 4

	discardTimeout = 10 * time.Second
)

var (
	// errTooLarge means that a result has more bytes than one may have.
	errTooLarge = errors.New("the result is too large to be stored")
	// errOutdated means that the question or its connection changed while the query ran, or
	// that its result may not be stored any more.
	errOutdated = errors.New("the question or its connection changed while the query ran")
	// errRefused means that somebody decided not to store the result, see Refuse.
	errRefused = errors.New("the result is not for everybody")
)

// Recorder stores a result while it arrives, as a query.Consumer. Nobody sees it before
// Complete. It must be discarded, which does nothing to a complete one.
type Recorder struct {
	service *Service
	source  Source
	id      string
	pieces  *secret.Pieces

	pending    []byte // not compressed yet
	compressor *flate.Writer
	compressed bytes.Buffer
	position   uint32
	stored     int64
	started    bool // there can be a row of plotgres.question_results
	rows       int64
	err        error

	tables map[uint32]catalog.KeptRelation // what the query reads
	doubt  catalog.Doubt
}

// Record starts to store a result for a source.
func (s *Service) Record(ctx context.Context, source Source) (*Recorder, error) {
	r := &Recorder{service: s, source: source, pending: []byte{noColumns}}
	if err := s.db.QueryRow(ctx, "SELECT gen_random_uuid()::text").Scan(&r.id); err != nil {
		return nil, fmt.Errorf("start to store a result: %w", err)
	}
	r.pieces = s.keys.NewPieces(source.purpose(r.id))
	return r, nil
}

// Reads adds the tables that the query reads. It is called before and after the query, because the database can change
// while it runs.
func (r *Recorder) Reads(reads catalog.Reads) {
	if r.tables == nil {
		r.tables = map[uint32]catalog.KeptRelation{}
	}
	for _, table := range reads.Direct() {
		r.tables[table.OID] = table
	}
	if r.doubt == catalog.NoDoubt {
		r.doubt = reads.Doubt
	}
}

// Refuse ends the recording, because the result is not what others should see. Save then does nothing.
func (r *Recorder) Refuse() { r.err = errRefused }

// ForgetReads is for a query that did not run: another one runs in its place.
func (r *Recorder) ForgetReads() { r.tables, r.doubt = nil, catalog.NoDoubt }

// Columns can be called again as long as there was no row, when another form of the
// statement runs.
func (r *Recorder) Columns(ctx context.Context, columns []query.Column) error {
	if r.err == nil && r.rows == 0 && !r.started {
		r.pending = appendColumns(r.pending[:0], columns)
	}
	return r.flush(ctx)
}

// Row returns an error if the result cannot be stored, also each time after that.
func (r *Recorder) Row(ctx context.Context, values [][]byte) error {
	if r.err != nil {
		return r.err
	}
	r.rows++
	r.pending = append(r.pending, rowFollows)
	for _, value := range values {
		r.pending = appendValue(r.pending, value)
	}
	return r.flush(ctx)
}

// flush stores what fills a chunk.
func (r *Recorder) flush(ctx context.Context) error {
	from := 0
	for r.err == nil && len(r.pending)-from > chunkSize {
		r.err = r.store(ctx, r.service.db, r.pending[from:from+chunkSize], false)
		from += chunkSize
	}
	if from > 0 {
		r.pending = append(r.pending[:0], r.pending[from:]...)
		if cap(r.pending) > 4*chunkSize { // After an exceptional row.
			r.pending = bytes.Clone(r.pending)
		}
	}
	return r.err
}

type executor interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// store writes one chunk. Until the result is complete, each one is a statement of its own,
// so no transaction is open while the query runs.
func (r *Recorder) store(ctx context.Context, db executor, content []byte, last bool) error {
	r.compressed.Reset()
	if r.compressor == nil {
		r.compressor, _ = flate.NewWriter(&r.compressed, compression) // Its only error is an unknown level.
	} else {
		r.compressor.Reset(&r.compressed)
	}
	_, err := r.compressor.Write(content)
	if err = errors.Join(err, r.compressor.Close()); err != nil {
		return fmt.Errorf("compress a result: %w", err)
	}
	sealed := r.pieces.Seal(r.position, last, r.compressed.Bytes())
	if r.stored += int64(len(sealed)); r.stored > r.service.limits.Bytes {
		return errTooLarge
	}
	if !r.started {
		// Before the statement: if the query is cancelled now, PostgreSQL can have added the
		// row although this returns an error, and Discard has to delete it.
		r.started = true
		_, err := db.Exec(ctx, `
			INSERT INTO plotgres.question_results (id, question_id, query_version, connection_id, source_version, key_id, started_at, asked_on)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			r.id, r.source.QuestionID, r.source.queryVersion, r.source.connectionID, r.source.sourceVersion, r.pieces.KeyID, r.source.at, r.source.askedOn())
		if err != nil {
			return storeError(err)
		}
	}
	if _, err := db.Exec(ctx, "INSERT INTO plotgres.question_result_chunks (result_id, position, data) VALUES ($1, $2, $3)", r.id, r.position, sealed); err != nil {
		return storeError(err)
	}
	r.position++
	return nil
}

func storeError(err error) error {
	if gone := new(pgconn.PgError); errors.As(err, &gone) && gone.Code == "23503" { // foreign_key_violation
		return errOutdated // It was deleted, because the question changed.
	}
	return fmt.Errorf("store a result: %w", err)
}

// Complete makes the result the one that people see, in a transaction. It returns
// errOutdated if it is not what the question asks now. A newer result stays.
func (r *Recorder) Complete(ctx context.Context, tx pgx.Tx, summary query.Summary) error {
	if r.err != nil {
		return r.err
	}
	// Whoever changes one of them deletes the results afterwards, and so either sees this
	// one or has changed the version. The order is that of saving a question.
	for _, lock := range []struct{ table, id string }{{"connections", r.source.connectionID}, {"questions", r.source.QuestionID}} {
		if _, err := tx.Exec(ctx, "SELECT FROM plotgres."+lock.table+" WHERE id = $1 FOR SHARE", lock.id); err != nil {
			return fmt.Errorf("lock what a result is about: %w", err)
		}
	}
	now, err := r.service.SourceOf(ctx, tx, r.source.QuestionID)
	if err != nil {
		return err
	}
	if now == nil || now.queryVersion != r.source.queryVersion || now.connectionID != r.source.connectionID || now.sourceVersion != r.source.sourceVersion {
		return errOutdated
	}
	// One result after the other, because together they must not exceed the limit.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('plotgres stored results', 0))"); err != nil {
		return fmt.Errorf("lock the stored results: %w", err)
	}
	var newer bool
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT FROM plotgres.question_results WHERE question_id = $1 AND completed_at IS NOT NULL AND started_at > $2)`,
		r.source.QuestionID, r.source.at).Scan(&newer)
	if err != nil {
		return fmt.Errorf("find a newer result: %w", err)
	}
	if newer {
		return nil // Discard removes this one.
	}
	if _, err := tx.Exec(ctx, "DELETE FROM plotgres.question_results WHERE question_id = $1 AND completed_at IS NOT NULL", r.source.QuestionID); err != nil {
		return fmt.Errorf("replace a result: %w", err)
	}

	// The transaction can be repeated after a deadlock, so it changes a copy.
	last := *r
	last.compressed, last.compressor = bytes.Buffer{}, nil
	if err := last.store(ctx, tx, append(bytes.Clone(r.pending), end), true); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE plotgres.question_results
		SET completed_at = now(), byte_count = $2, row_count = $3, duration_ms = $4, truncation = nullif($5, ''), has_gaps = $6 WHERE id = $1`,
		r.id, last.stored, summary.Rows, float64(summary.Duration.Microseconds())/1000, string(summary.Truncation), summary.HasGaps)
	if err != nil {
		return storeError(err)
	}
	if err := r.storeTables(ctx, tx); err != nil {
		return err
	}
	return r.service.makeRoom(ctx, tx)
}

// storeTables leaves the doubt null if nobody looked for the tables.
func (r *Recorder) storeTables(ctx context.Context, tx pgx.Tx) error {
	if r.tables == nil {
		return nil
	}
	var (
		oids           []uint32
		schemas, names []string
	)
	for _, oid := range slices.Sorted(maps.Keys(r.tables)) {
		oids, schemas, names = append(oids, oid), append(schemas, r.tables[oid].Schema), append(names, r.tables[oid].Name)
	}
	_, err := tx.Exec(ctx, `
		WITH known AS (UPDATE plotgres.question_results SET tables_doubt = $2 WHERE id = $1)
		INSERT INTO plotgres.question_result_tables (result_id, relation_id, schema_name, table_name) SELECT $1, * FROM unnest($3::oid[], $4::text[], $5::text[])`,
		r.id, string(r.doubt), oids, schemas, names)
	if err != nil {
		return fmt.Errorf("store the tables of a result: %w", err)
	}
	return nil
}

// makeRoom deletes the oldest results until the rest is within the limit.
func (s *Service) makeRoom(ctx context.Context, tx pgx.Tx) error {
	tag, err := tx.Exec(ctx, `
		DELETE FROM plotgres.question_results WHERE id IN (
			SELECT id FROM plotgres.question_results WHERE id IN (
				SELECT id FROM (SELECT id, sum(byte_count) OVER (ORDER BY started_at DESC, id) AS total
					FROM plotgres.question_results WHERE completed_at IS NOT NULL) results
				WHERE total > $1)
			FOR UPDATE SKIP LOCKED)`, s.limits.TotalBytes)
	if err != nil {
		return fmt.Errorf("delete the oldest results: %w", err)
	}
	if tag.RowsAffected() > 0 {
		s.logger.LogAttrs(ctx, slog.LevelInfo, "the oldest stored results were deleted, because all together are too large", slog.Int64("deleted", tag.RowsAffected()))
	}
	return nil
}

// Discard deletes what was stored, unless it is complete.
func (r *Recorder) Discard() {
	if !r.started {
		return
	}
	// The query may have been cancelled, but this still has to happen.
	ctx, cancel := context.WithTimeout(context.Background(), discardTimeout)
	defer cancel()
	// Otherwise it stays until the retention deletes it.
	if _, err := r.service.db.Exec(ctx, "DELETE FROM plotgres.question_results WHERE id = $1 AND completed_at IS NULL", r.id); err != nil {
		r.service.logger.LogAttrs(ctx, slog.LevelWarn, "an incomplete result could not be deleted", slog.Any("error", err))
	}
}

// Read gives the result to a consumer, one chunk after the other. If a newer one replaces
// it meanwhile, it returns ErrReplaced.
func (r *Stored) Read(ctx context.Context, to query.Consumer) error {
	return decode(ctx, &reader{ctx: ctx, result: r}, to)
}

// ErrReplaced means that a result was deleted while someone read it.
var ErrReplaced = errors.New("the stored result was replaced while it was read")

// reader is the content of a result.
type reader struct {
	ctx      context.Context //nolint:containedctx // io.Reader has none.
	result   *Stored
	position uint32
	last     bool
	rest     *bytes.Reader
}

func (r *reader) Read(p []byte) (int, error) {
	for r.rest == nil || r.rest.Len() == 0 {
		if r.last {
			return 0, io.EOF
		}
		if err := r.next(); err != nil {
			return 0, err
		}
	}
	return r.rest.Read(p)
}

func (r *reader) next() error {
	var sealed []byte
	err := r.result.db.QueryRow(r.ctx, `
		SELECT data, position = (SELECT max(position) FROM plotgres.question_result_chunks WHERE result_id = $1)
		FROM plotgres.question_result_chunks WHERE result_id = $1 AND position = $2`, r.result.id, r.position).Scan(&sealed, &r.last)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrReplaced
	}
	if err != nil {
		return fmt.Errorf("read a stored result: %w", err)
	}
	compressed, err := r.result.pieces.Open(r.position, r.last, sealed)
	if err != nil {
		return err
	}
	content, err := io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(compressed)), maxText))
	if err != nil {
		return fmt.Errorf("decompress a stored result: %w", err)
	}
	r.rest = bytes.NewReader(content)
	r.position++
	return nil
}

// Save completes the result of a run that a person started. Whatever goes wrong is only
// logged: the person has the rows, and the result from before stays.
func (r *Recorder) Save(summary query.Summary) {
	ctx, cancel := context.WithTimeout(context.Background(), discardTimeout)
	defer cancel()
	err := store.InTx(ctx, r.service.db, func(tx pgx.Tx) error { return r.Complete(ctx, tx, summary) })
	if err != nil && !errors.Is(err, errOutdated) && !errors.Is(err, errRefused) {
		r.service.logger.LogAttrs(ctx, slog.LevelWarn, "a result was not stored", slog.String("question_id", r.source.QuestionID), slog.Any("error", err))
	}
}
