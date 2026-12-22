package runs

import (
	"bytes"
	"context"
	"fmt"
	"mime"
	"net/http"
	"regexp"
	"strings"

	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/server"
)

// csv exports a result as a file.
type csv struct {
	w       http.ResponseWriter
	r       *http.Request
	name    string
	batches *batches

	columns int
	started bool
	exact   []bool // by column, see exactType
}

func (o *csv) begin(executionID string) { o.w.Header().Set(executionHeader, executionID) }

func (o *csv) Columns(ctx context.Context, columns []query.Column) error {
	o.batches.watch(ctx)
	h := o.w.Header()
	h.Set("Content-Type", "text/csv; charset=utf-8; header=present")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": fileName(o.name)}))
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	o.started, o.columns = true, len(columns)
	names := make([][]byte, len(columns))
	o.exact = make([]bool, len(columns))
	for i, column := range columns {
		names[i] = []byte(column.Name)
	}
	if err := o.write(names); err != nil {
		return err
	}
	for i, column := range columns {
		o.exact[i] = exactType[column.Type]
	}
	return nil
}

func (o *csv) Row(_ context.Context, values [][]byte) error { return o.write(values) }

func (o *csv) write(values [][]byte) error {
	return o.batches.add(true, func(b []byte) []byte {
		for i, value := range values {
			if i > 0 {
				b = append(b, ',')
			}
			// An empty line would not count as a row.
			if value == nil && len(values) == 1 {
				value = []byte{}
			}
			b = appendField(b, value, o.exact[i])
		}
		return append(b, '\r', '\n')
	})
}

// end makes sure that nobody takes an incomplete file for a whole one. After a
// failure the connection is cut, so the download fails.
func (o *csv) end(summary query.Summary, failed *failure) {
	o.batches.end()
	if failed != nil {
		if o.started {
			panic(http.ErrAbortHandler)
		}
		server.WriteError(o.w, o.r, failed.status, failed.Code, failed.Message)
		return
	}
	if summary.Truncation != query.Complete {
		o.exact = make([]bool, max(o.columns, 1))
		notice := make([][]byte, len(o.exact))
		notice[0] = []byte(truncationNotice(summary))
		_ = o.write(notice)
	}
	o.batches.finish()
}

func truncationNotice(summary query.Summary) string {
	reason := "the limit for exports"
	if summary.Truncation == query.TruncatedLargeRow {
		reason = "a row that is too large"
	}
	return fmt.Sprintf("INCOMPLETE: the export stopped after %d rows because of %s", summary.Rows, reason)
}

// fileName makes the name of a question safe on every system.
func fileName(name string) string {
	safe := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, name)
	if safe = strings.Trim(safe, ". "); safe == "" {
		safe = "result"
	}
	return safe + ".csv"
}

// exactType has the types whose values cannot be formulas, although they can
// start with a sign.
var exactType = map[string]bool{
	"smallint": true, "integer": true, "bigint": true, "numeric": true, "real": true, "double precision": true, "money": true,
	"date": true, "time without time zone": true, "time with time zone": true,
	"timestamp without time zone": true, "timestamp with time zone": true, "interval": true,
}

var (
	formula      = regexp.MustCompile(`^[\t\r\n]*[=+\-@]`)
	signedNumber = regexp.MustCompile(`^[+-]([0-9]+\.?[0-9]*|\.[0-9]+)([eE][+-]?[0-9]+)?$`)
)

// appendField writes NULL as nothing and an empty text as "", as PostgreSQL does.
// A text that a spreadsheet would run as a formula gets a ' in front. Copying in
// web/src/results/clipboard.ts follows the same rule.
func appendField(b, value []byte, exact bool) []byte {
	if value == nil {
		return b
	}
	neutralise := !exact && formula.Match(value) && !signedNumber.Match(value)
	if !neutralise && len(value) > 0 && !bytes.ContainsAny(value, "\",\r\n") && value[0] != ' ' && value[len(value)-1] != ' ' {
		return append(b, value...)
	}
	b = append(b, '"')
	if neutralise {
		b = append(b, '\'')
	}
	for {
		before, after, quoted := bytes.Cut(value, []byte{'"'})
		b = append(b, before...)
		if !quoted {
			return append(b, '"')
		}
		b = append(b, '"', '"')
		value = after
	}
}
