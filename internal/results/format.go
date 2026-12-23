package results

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/Sealos/plotgres/internal/query"
)

// A result is stored as one sequence of bytes: the columns, then each row after a
// rowFollows, then an end. A number is a varint. A text has its length in front, and a value
// the length plus one, so that 0 is NULL.
const (
	noColumns  = 0 // the query had no result at all
	hasColumns = 1

	end        = 0
	rowFollows = 1

	// maxText is more than any value that a query can deliver.
	maxText = 64 << 20
	// maxColumns is the limit of PostgreSQL for a result.
	maxColumns = 1664
)

var errFormat = errors.New("a stored result has an invalid form")

func appendColumns(b []byte, columns []query.Column) []byte {
	b = append(b, hasColumns)
	b = binary.AppendUvarint(b, uint64(len(columns)))
	for _, column := range columns {
		b = appendText(appendText(b, column.Name), column.Type)
		b = binary.AppendUvarint(b, uint64(column.TypeOID))
	}
	return b
}

func appendText(b []byte, text string) []byte {
	return append(binary.AppendUvarint(b, uint64(len(text))), text...)
}

func appendValue(b, value []byte) []byte {
	if value == nil {
		return append(b, 0)
	}
	return append(binary.AppendUvarint(b, uint64(len(value))+1), value...)
}

// decode gives a stored result to a consumer, one row at a time.
func decode(ctx context.Context, from io.Reader, to query.Consumer) error {
	r := bufio.NewReader(from)
	kind, err := r.ReadByte()
	if err != nil {
		return unexpected(err)
	}
	if kind == noColumns {
		return nil
	}
	count, err := readNumber(r, maxColumns)
	if err != nil {
		return err
	}
	columns := make([]query.Column, count)
	for i := range columns {
		if err := decodeColumn(r, &columns[i]); err != nil {
			return err
		}
	}
	if err := to.Columns(ctx, columns); err != nil {
		return err
	}
	var row []byte // reused
	values, lengths := make([][]byte, count), make([]int, count)
	for {
		kind, err := r.ReadByte()
		if err != nil {
			return unexpected(err)
		}
		if kind == end {
			return nil
		}
		row = row[:0]
		for i := range lengths {
			length, err := readNumber(r, maxText)
			if err != nil {
				return err
			}
			lengths[i] = length - 1 // -1 for NULL
			if length > 1 {
				if row, err = readMore(r, row, length-1); err != nil {
					return err
				}
			}
		}
		// Only now, because reading can move the row.
		rest := row
		for i, length := range lengths {
			values[i] = nil
			if length >= 0 {
				values[i], rest = rest[:length:length], rest[length:]
			}
		}
		if err := to.Row(ctx, values); err != nil {
			return err
		}
	}
}

func decodeColumn(r *bufio.Reader, column *query.Column) error {
	for _, text := range []*string{&column.Name, &column.Type} {
		length, err := readNumber(r, maxText)
		if err != nil {
			return err
		}
		content, err := readMore(r, nil, length)
		if err != nil {
			return err
		}
		*text = string(content)
	}
	oid, err := binary.ReadUvarint(r)
	column.TypeOID = uint32(oid) //nolint:gosec // It was one.
	return unexpected(err)
}

func readNumber(r *bufio.Reader, most int) (int, error) {
	number, err := binary.ReadUvarint(r)
	if err != nil {
		return 0, unexpected(err)
	}
	if number > uint64(most) { //nolint:gosec // A constant.
		return 0, errFormat
	}
	return int(number), nil //nolint:gosec // At most that.
}

// readMore appends that many bytes to b.
func readMore(r *bufio.Reader, b []byte, length int) ([]byte, error) {
	start := len(b)
	b = slices.Grow(b, length)[:start+length]
	_, err := io.ReadFull(r, b[start:])
	return b, unexpected(err)
}

// unexpected turns the end of the content into an error, because it says itself where it
// ends.
func unexpected(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("%w: it ends too early", errFormat)
	}
	return err
}
