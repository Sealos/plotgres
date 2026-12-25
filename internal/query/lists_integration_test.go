//go:build integration

package query

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/parameters"
)

// The largest list goes to PostgreSQL as bound values, also through a pooler, and leaves nothing behind.
func TestPastedLists(t *testing.T) {
	t.Parallel()
	everyWay(t, func(t *testing.T, d *database) {
		m := newManager(t, nil)
		list := parameters.List{Name: "large"}
		size := 0
		for c := range 20 {
			cells := make([]*string, 2000)
			for i := range cells {
				value := fmt.Sprintf("%08d", i*(c+1))
				cells[i] = &value
			}
			cells[1999] = nil
			list.Columns = append(list.Columns, parameters.ListColumn{Name: fmt.Sprintf(`c"%d`, c), Type: parameters.Text})
			list.Values = append(list.Values, parameters.ListValues(cells))
			size += len(list.Values[c])
		}
		template, err := parameters.Parse(`SELECT count(*), count(l."c""19"), max(l."c""19") FROM {{list:large}} l JOIN {{list:large}} o ON o."c""0" = l."c""0"`)
		if err != nil {
			t.Fatal(err)
		}
		statements, err := template.WithLists(parameters.Lists{"large": list}).Bind(nil, nil, parameters.Calendar{})
		if err != nil {
			t.Fatalf("%d bytes: %v", size, err)
		}
		r := d.request(statements[0].SQL)
		r.Parameters, r.UserIdentity = statements[0].Values, "ada@example.com"
		for range 3 { // On sessions that were used before.
			got, _, err := execute(t, m, r)
			if err != nil {
				t.Fatal(err)
			}
			if row := fmt.Sprint(got.rows); !strings.Contains(row, "1999 1999 00039960") {
				t.Errorf("got %s", row)
			}
		}
		if tables := d.scalar("SELECT count(*) FROM pg_class WHERE relname = 'large' OR relpersistence = 't'"); tables != "0" {
			t.Errorf("%s relations are left", tables)
		}
	})
}
