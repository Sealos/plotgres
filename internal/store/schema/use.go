package schema

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/multitracer"
	"github.com/jackc/pgx/v5/pgproto3"
)

// Use makes the SQL on connections with this configuration mean the schema called name
// where it says plotgres. Call it last, because it wraps what is configured already.
//
// It changes the messages to the server that carry SQL, so it does not matter how a
// statement is sent. Values travel in other messages, except in the simple protocol, where
// they are string literals: see [renamer]. pgx keeps its cache of prepared statements by the
// original text, so a statement is changed only when it is prepared.
//
// It does not wrap the network connection, which would be simpler: pgx could then not bind
// the password exchange to the TLS connection.
func Use(config *pgx.ConnConfig, name string) {
	if name == Default {
		return
	}
	r := newRenamer(name)
	build := config.BuildFrontend
	config.BuildFrontend = func(in io.Reader, out io.Writer) *pgproto3.Frontend {
		return build(in, &writer{out, r})
	}
	// In one of its modes, pgx writes batches past the frontend.
	if config.Tracer == nil {
		config.Tracer = batches{r}
	} else {
		config.Tracer = multitracer.New(config.Tracer, batches{r})
	}
}

// writer renames in the messages that pgx sends.
type writer struct {
	io.Writer
	renamer *renamer
}

var errPartialMessage = errors.New("a message to the metadata database is not complete")

// Write expects one or more whole messages, which is how pgx sends them: Frontend.Flush
// writes everything that was encoded, and CopyFrom one message at a time.
func (w *writer) Write(p []byte) (int, error) {
	// Only the message that starts a connection has no type. It begins with its length,
	// whose first byte is zero.
	if len(p) == 0 || p[0] == 0 {
		return w.Writer.Write(p)
	}
	out := make([]byte, 0, len(p)+len(p)/8)
	for rest := p; len(rest) > 0; {
		if len(rest) < 5 {
			return 0, errPartialMessage
		}
		size := 1 + int(binary.BigEndian.Uint32(rest[1:]))
		if size < 5 || size > len(rest) {
			return 0, errPartialMessage
		}
		out = w.renamer.message(out, rest[:size])
		rest = rest[size:]
	}
	if n, err := w.Writer.Write(out); err != nil {
		return min(n, len(p)), err // pgx only asks whether anything was sent.
	}
	return len(p), nil
}

// message appends a message to out, renaming in it if it carries SQL.
func (r *renamer) message(out, message []byte) []byte {
	start := 5
	switch message[0] {
	case 'Q': // Query: the text.
	case 'P': // Parse: the name of the statement, the text and the types of its parameters.
		start += bytes.IndexByte(message[start:], 0) + 1
	default:
		return append(out, message...)
	}
	end := start + bytes.IndexByte(message[start:], 0)
	begin := len(out)
	out = append(out, message[:start]...)
	out = append(out, r.rename(string(message[start:end]))...)
	out = append(out, message[end:]...)
	binary.BigEndian.PutUint32(out[begin+1:], uint32(len(out)-begin-1)) //nolint:gosec // PostgreSQL accepts at most 1 GB.
	return out
}

// batches renames in the statements of a batch before pgx sends them.
type batches struct{ renamer *renamer }

func (b batches) TraceBatchStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceBatchStartData) context.Context {
	for _, query := range data.Batch.QueuedQueries {
		query.SQL = b.renamer.rename(query.SQL)
	}
	return ctx
}

func (batches) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {}
func (batches) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData)     {}

// TraceQueryStart and TraceQueryEnd are what makes it a tracer for pgx.
func (batches) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}
func (batches) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// renamer replaces the name of the schema:
//   - before a dot and after the word SCHEMA
//   - at the start of a string that is directly the argument of one of three functions. Two
//     look for a name, and the third makes the key of an advisory lock, which has to differ
//     between installations.
//   - in an advisory lock whose key is one number written in the SQL. The key becomes a text
//     with the name and that number.
//
// Every other string, comment and quoted name stays as it is. A string can be a value: in the
// simple protocol pgx writes values into the SQL, but always with a space before them, so
// they are never directly an argument.
type renamer struct {
	quoted    string // as an identifier
	inLiteral string // the same inside a string
}

// The order matters: the first alternative that matches wins.
var tokens = regexp.MustCompile(`--[^\n]*` +
	`|/\*(?s:.*?)\*/` +
	`|\b(?:to_regclass|to_regnamespace|hashtextextended)\('plotgres\b(?:[^']|'')*'` +
	`|\bpg_(?:try_)?advisory_(?:xact_|un)?lock(?:_shared)?\(\d+\)` +
	`|'(?:[^']|'')*'` +
	`|"plotgres"\.` + // This is how pgx.Identifier writes it, for example for COPY.
	`|"(?:[^"]|"")*"` +
	`|\bplotgres\.` +
	`|\bSCHEMA plotgres\b`)

func newRenamer(name string) *renamer {
	quoted := pgx.Identifier{name}.Sanitize()
	return &renamer{quoted, strings.ReplaceAll(quoted, "'", "''")}
}

func (r *renamer) rename(sql string) string {
	if !strings.Contains(sql, Default) && !strings.Contains(sql, "advisory") {
		return sql
	}
	return tokens.ReplaceAllStringFunc(sql, func(token string) string {
		switch token {
		case Default + ".", `"` + Default + `".`:
			return r.quoted + "."
		case "SCHEMA " + Default:
			return "SCHEMA " + r.quoted
		}
		if strings.ContainsRune(`'"-/`, rune(token[0])) {
			return token // A string, a quoted name or a comment.
		}
		if lock, number, found := strings.Cut(token, "("); found && strings.HasPrefix(lock, "pg_") {
			return lock + "(hashtextextended('" + r.inLiteral + " lock " + strings.TrimSuffix(number, ")") + "', 0))"
		}
		return strings.Replace(token, "('"+Default, "('"+r.inLiteral, 1)
	})
}
