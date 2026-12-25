//go:build integration

package builder

import (
	"context"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/catalog"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/testdb"
)

// database creates a database with the given contents.
func database(t *testing.T, sql string) (*pgx.Conn, *catalog.Catalog) {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	exec(t, conn, sql)
	c, err := catalog.Load(t.Context(), conn.PgConn())
	if err != nil {
		t.Fatal(err)
	}
	return conn, c
}

func exec(t *testing.T, conn *pgx.Conn, sql string) {
	t.Helper()
	if _, err := conn.PgConn().Exec(t.Context(), sql).ReadAll(); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// run executes a statement as the query engine does: in the extended protocol, in
// text format, with types that PostgreSQL infers. NULL becomes "NULL".
func run(t *testing.T, conn *pgx.Conn, sql string, values []string) ([][]string, error) {
	t.Helper()
	bound := make([][]byte, len(values))
	for i, value := range values {
		bound[i] = []byte(value)
	}
	result := conn.PgConn().ExecParams(t.Context(), sql, bound, nil, nil, nil).Read()
	if result.Err != nil {
		return nil, result.Err
	}
	rows := [][]string{}
	for _, values := range result.Rows {
		row := make([]string, len(values))
		for i, value := range values {
			row[i] = string(value)
			if value == nil {
				row[i] = "NULL"
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// question replaces each {{name}} outside of quotes as a SQL question will.
func question(t *testing.T, sql string, values map[string]string) (string, []string) {
	t.Helper()
	var out strings.Builder
	bound := []string{}
	for i := 0; i < len(sql); {
		end := i + 1
		switch {
		case sql[i] == '\'' || sql[i] == '"':
			escapes := i > 0 && sql[i-1] == 'E' // The builder writes no name before a quote.
			for ; sql[end] != sql[i] || end+1 < len(sql) && sql[end+1] == sql[i]; end++ {
				if sql[end] == sql[i] || escapes && sql[end] == '\\' {
					end++ // Doubled or escaped.
				}
			}
			end++
		case strings.HasPrefix(sql[i:], "{{"):
			end = i + strings.Index(sql[i:], "}}") + 2
			name, side, _ := strings.Cut(sql[i+2:end-2], ".")
			value, ok := values[name]
			if side != "" {
				bounds, _ := parameters.PeriodBounds(value, parameters.Calendar{})
				if value = bounds.Start; side == "end" {
					value = bounds.End
				}
			}
			if !ok {
				t.Fatalf("no value for %s", sql[i:end])
			}
			bound = append(bound, value)
			fmt.Fprintf(&out, "$%d", len(bound))
			i = end
			continue
		}
		out.WriteString(sql[i:end])
		i = end
	}
	return out.String(), bound
}

// answer compiles a definition and runs it, bound and as a SQL question. Both must
// give the same rows. The question is skipped if a parameter has no value. With a row
// limit, it also compares the answers without one.
func answer(t *testing.T, conn *pgx.Conn, c *catalog.Catalog, d Definition, values map[string]string) [][]string {
	t.Helper()
	query, err := Compile(c, d)
	if err != nil {
		t.Fatalf("compile %+v: %v", d, err)
	}
	statement, err := query.Bind(values)
	if err != nil {
		t.Fatalf("bind %+v: %v", d, err)
	}
	rows, err := run(t, conn, statement.SQL, statement.Values)
	if err != nil {
		t.Fatalf("%v\n%s\n%q", err, statement.SQL, statement.Values)
	}
	if statement.TellsGaps {
		for i, row := range rows {
			rows[i] = row[:len(row)-1]
		}
	}
	if len(values) == len(d.Parameters) {
		sql, bound := question(t, query.SQL(), values)
		converted, err := run(t, conn, sql, bound)
		if err != nil {
			t.Fatalf("SQL question: %v\n%s", err, query.SQL())
		}
		equal(t, "order of the SQL question\n"+query.SQL(), sortKeys(d, converted), sortKeys(d, rows))
		if d.RowLimit == 0 {
			equal(t, "rows of the SQL question\n"+query.SQL(), sorted(converted), sorted(rows))
		} else {
			unlimited := d
			unlimited.RowLimit = 0
			answer(t, conn, c, unlimited, values)
		}
	}
	return rows
}

// tellsGaps is what the result says about periods that are missing. It is the same in all rows.
func tellsGaps(t *testing.T, conn *pgx.Conn, c *catalog.Catalog, d Definition) bool {
	t.Helper()
	statement, err := mustCompile(t, c, d).Bind(nil)
	if err != nil || !statement.TellsGaps {
		t.Fatalf("the statement tells nothing: %v", err)
	}
	rows := mustRun(t, conn, statement.SQL)
	first := rows[0][len(rows[0])-1]
	for _, row := range rows {
		equal(t, "about gaps", row[len(row)-1], first)
	}
	return first == "t"
}

// sortKeys leaves only the sorted columns. The order of rows that are equal in them is
// open, and so is which of those a limit keeps.
func sortKeys(d Definition, rows [][]string) [][]string {
	keys := make([][]string, len(rows))
	for i, row := range rows {
		for _, s := range d.Sorts {
			keys[i] = append(keys[i], row[s.Column])
		}
	}
	return keys
}

func sorted(rows [][]string) [][]string {
	rows = slices.Clone(rows)
	slices.SortFunc(rows, slices.Compare)
	return rows
}

// flat joins rows into one text that is easy to compare.
func flat(rows [][]string) string {
	lines := make([]string, len(rows))
	for i, row := range rows {
		lines[i] = strings.Join(row, " ")
	}
	return strings.Join(lines, ", ")
}

func number(t *testing.T, text string) *big.Rat {
	t.Helper()
	value, ok := new(big.Rat).SetString(text)
	if !ok {
		t.Fatalf("%q is not a number", text)
	}
	return value
}

// near reports whether a number of PostgreSQL is the exact one, but for the rounding
// of a division to about 16 digits.
func near(t *testing.T, got string, want *big.Rat) bool {
	t.Helper()
	return within(t, got, want, new(big.Rat))
}

// within is near, but the number may be off by more.
func within(t *testing.T, got string, want, more *big.Rat) bool {
	t.Helper()
	if got == "NULL" || want == nil {
		return got == "NULL" && want == nil
	}
	difference := new(big.Rat).Sub(number(t, got), want)
	allowed := new(big.Rat).Add(big.NewRat(1, 1), new(big.Rat).Abs(want))
	allowed.Mul(allowed, big.NewRat(1, 1_000_000_000_000))
	allowed.Add(allowed, more)
	return difference.Abs(difference).Cmp(allowed) < 0
}
