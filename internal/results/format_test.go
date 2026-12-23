package results

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/Sealos/plotgres/internal/query"
)

type collector struct {
	columns []query.Column
	rows    []string
}

func (c *collector) Columns(_ context.Context, columns []query.Column) error {
	c.columns = columns
	return nil
}

func (c *collector) Row(_ context.Context, values [][]byte) error {
	var texts []string
	for _, value := range values {
		if value == nil {
			texts = append(texts, "NULL")
		} else {
			texts = append(texts, fmt.Sprintf("%q", value))
		}
	}
	c.rows = append(c.rows, strings.Join(texts, " "))
	return nil
}

func TestFormat(t *testing.T) {
	long := strings.Repeat("x", 100_000)
	columns := []query.Column{{Name: "a", TypeOID: 25, Type: "text"}, {Name: "", TypeOID: 4294967295, Type: "integer[]"}}
	encoded := appendColumns(nil, columns)
	for _, row := range [][][]byte{{[]byte("1"), nil}, {{}, []byte(long)}, {nil, nil}, {[]byte("\x00\xff"), []byte("é")}} {
		encoded = append(encoded, rowFollows)
		for _, value := range row {
			encoded = appendValue(encoded, value)
		}
	}
	encoded = append(encoded, end)

	var got collector
	if err := decode(t.Context(), iotest.OneByteReader(bytes.NewReader(encoded)), &got); err != nil {
		t.Fatal(err)
	}
	want := []string{`"1" NULL`, `"" "` + long + `"`, "NULL NULL", `"\x00\xff" "é"`}
	if fmt.Sprint(got.columns) != fmt.Sprint(columns) || strings.Join(got.rows, "\n") != strings.Join(want, "\n") {
		t.Errorf("columns = %v, rows = %.200s", got.columns, got.rows)
	}
	for _, length := range []int{0, 1, 2, 5, 20, len(encoded) - 1} {
		if err := decode(t.Context(), bytes.NewReader(encoded[:length]), &collector{}); !errors.Is(err, errFormat) {
			t.Errorf("the first %d bytes: %v", length, err)
		}
	}
	if err := decode(t.Context(), bytes.NewReader([]byte{noColumns}), &got); err != nil {
		t.Error(err)
	}
}
