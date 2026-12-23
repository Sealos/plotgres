package delivery

import (
	"strings"
	"testing"
)

func TestTableAsText(t *testing.T) {
	table := &Table{Columns: []Column{{Name: "name"}, {Name: "total", Right: true}, {Name: "note"}},
		Rows: [][]string{{"Zoë", "1,000", "a long remark"}, {"B", "5", ""}, {"C", "6", ""}}, Total: 3}
	want := "name  total  note\n----  -----  ------\nZoë   1,000  a lon…\nB         5"
	if got := table.Text(2, 3, 6); got != want {
		t.Errorf("text = \n%s\nwant\n%s", got, want)
	}
	latest := table
	latest.LatestLast = true
	if got := latest.Text(2, 1, 6); got != "name\n----\nB\nC" {
		t.Errorf("the last rows:\n%s", got)
	}
	// Of those that are after now, the end is not the latest.
	calendar := *table
	calendar.LatestLast, calendar.Later = true, 1
	if got := calendar.Text(1, 1, 6); got != "name\n----\nB" {
		t.Errorf("the last row up to now:\n%s", got)
	}
	if got := table.Text(9, 1, 6); got != "name\n----\nZoë\nB\nC" {
		t.Errorf("one column = \n%s", got)
	}
	if table.Rows[0][2] != "a long remark" {
		t.Error("writing it changed the table")
	}
	for _, test := range []struct {
		table         Table
		rows, columns int
		want          string
	}{
		{Table{Rows: table.Rows, Columns: table.Columns, Total: 3}, 3, 3, ""},
		{Table{Rows: table.Rows, Columns: table.Columns, Total: 3}, 2, 2, "The first 2 of 3 rows. 1 more column is not shown."},
		{Table{Rows: table.Rows, Columns: table.Columns, Total: 1000, AtLeast: true, HiddenColumns: 2}, 20, 3, "The first 3 of more than 1000 rows. 2 more columns are not shown."},
		{Table{Columns: table.Columns}, 20, 3, "There are no rows."},
		{Table{Rows: table.Rows, Columns: table.Columns, Total: 9, LatestLast: true}, 2, 3, "The last 2 of 9 rows."},
		{Table{Rows: table.Rows, Columns: table.Columns, Total: 9, LatestLast: true, Later: 4}, 2, 3, "The last 2 of 5 rows up to now. 4 with a later date are not shown."},
		{Table{Rows: table.Rows, Columns: table.Columns, Total: 3, LatestLast: true, Later: 1}, 3, 3, ""},
		{Table{Columns: table.Columns, AtLeast: true}, 20, 3, "The first row is too large to be shown."},
	} {
		if got := test.table.Rest(test.rows, test.columns); got != test.want {
			t.Errorf("rest = %q, want %q", got, test.want)
		}
	}
}

func TestShorten(t *testing.T) {
	for text, want := range map[string]string{"": "", "äöü": "äöü", "äöüß": "äö…"} {
		if got := Shorten(text, 3); got != want {
			t.Errorf("%q is %q", text, got)
		}
	}
	if got := Shorten(strings.Repeat("x", 10), 1); got != "…" {
		t.Errorf("one character is %q", got)
	}
}
