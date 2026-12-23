package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"
)

type cell struct {
	Place string `xml:"r,attr"`
	Style int    `xml:"s,attr"`
	Type  string `xml:"t,attr"`
	Value string `xml:"v"`
	Text  string `xml:"is>t"`
	// Formula must never be there.
	Formula *string `xml:"f"`
}

type book struct {
	files  map[string]string
	sheets map[string][][]cell
	names  []string
	styles struct {
		Formats []struct {
			ID   int    `xml:"numFmtId,attr"`
			Code string `xml:"formatCode,attr"`
		} `xml:"numFmts>numFmt"`
		Cells []struct {
			Format int  `xml:"numFmtId,attr"`
			Quote  bool `xml:"quotePrefix,attr"`
		} `xml:"cellXfs>xf"`
	}
}

func open(t *testing.T, content []byte) *book {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatal(err)
	}
	b := &book{files: map[string]string{}, sheets: map[string][][]cell{}}
	for _, file := range archive.File {
		r, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		text, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		b.files[file.Name] = string(text)
	}
	read := func(name string, into any) {
		t.Helper()
		if err := xml.Unmarshal([]byte(b.files[name]), into); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	for name := range b.files {
		var any struct{}
		read(name, &any)
	}
	read("xl/styles.xml", &b.styles)
	var workbook struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
		} `xml:"sheets>sheet"`
	}
	read("xl/workbook.xml", &workbook)
	for i, sheet := range workbook.Sheets {
		var rows struct {
			Rows []struct {
				Cells []cell `xml:"c"`
			} `xml:"sheetData>row"`
		}
		read(sheetFile(i+1), &rows)
		b.names = append(b.names, sheet.Name)
		for _, row := range rows.Rows {
			b.sheets[sheet.Name] = append(b.sheets[sheet.Name], row.Cells)
		}
	}
	return b
}

func write(t *testing.T, columns []Column, rows ...[]string) *book {
	t.Helper()
	var out bytes.Buffer
	x, err := New(&out, columns, "Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		values := make([][]byte, len(row))
		for i, value := range row {
			if value != "NULL" {
				values[i] = []byte(value)
			}
		}
		if err := x.Row(values); err != nil {
			t.Fatal(err)
		}
	}
	if err := x.Close(); err != nil {
		t.Fatal(err)
	}
	return open(t, out.Bytes())
}

func TestValuesHaveTheirType(t *testing.T) {
	for _, test := range []struct{ kind, text, cell, value string }{
		{"integer", "-42", "", "-42"},
		{"numeric", "1234.50", "", "1234.50"},
		{"numeric", "0", "", "0"},
		{"numeric", "0.000", "", "0.000"},
		{"numeric", "NaN", "inlineStr", "NaN"},
		{"double precision", "1.5e-07", "", "1.5e-07"},
		{"double precision", "0.30000000000000004", "", "0.30000000000000004"},
		{"double precision", "Infinity", "inlineStr", "Infinity"},
		{"double precision", "1e-320", "inlineStr", "1e-320"},
		{"bigint", "123456789012345", "", "123456789012345"},
		{"bigint", "9007199254740993", "inlineStr", "9007199254740993"},
		{"bigint", "1000000000000000000", "", "1000000000000000000"},
		{"numeric", "12.3333333333333333", "", "12.3333333333333333"},
		{"numeric", "0." + strings.Repeat("3", 100), "", "0.3333333333333333"},
		{"numeric", "1" + strings.Repeat("2", 400), "inlineStr", "1" + strings.Repeat("2", 400)},
		{"date", "1900-03-01", "", "61"},
		{"date", "2026-01-31", "", "46053"},
		{"date", "9999-12-31", "", "2958465"},
		{"date", "1900-02-28", "inlineStr", "1900-02-28"},
		{"date", "0044-03-15 BC", "inlineStr", "0044-03-15 BC"},
		{"date", "10000-01-01", "inlineStr", "10000-01-01"},
		{"date", "infinity", "inlineStr", "infinity"},
		{"timestamp without time zone", "2026-01-31 12:00:00", "", "46053.5"},
		{"timestamp with time zone", "2026-01-31 12:00:00+01", "", "46053.5"},
		{"timestamp with time zone", "2026-01-31 18:00:00-03:30", "", "46053.75"},
		{"time without time zone", "06:00:00", "", "0.25"},
		{"boolean", "t", "b", "1"},
		{"boolean", "f", "b", "0"},
		{"money", "$1,234.50", "inlineStr", "$1,234.50"},
		{"text", "123", "inlineStr", "123"},
		{"text", "", "inlineStr", ""},
		{"text", " a\n\tb ", "inlineStr", " a\n\tb "},
		{"text", "a\x01\r<&>\"_x0041_ \xff", "inlineStr", `a_x0001__x000D_<&>"_x005F_x0041_ ` + "\uFFFD"},
		{"jsonb", `{"a": 1}`, "inlineStr", `{"a": 1}`},
	} {
		got := write(t, []Column{{Heading: "x", Type: test.kind}}, []string{test.text}).sheets["Result"][1][0]
		if got.Type != test.cell || got.Value+got.Text != test.value || got.Place != "A2" {
			t.Errorf("%s %q is %+v", test.kind, test.text, got)
		}
	}
	if rows := write(t, []Column{{Heading: "x", Type: "text"}, {Heading: "y", Type: "integer"}}, []string{"NULL", "1"}).sheets["Result"]; len(rows[1]) != 1 || rows[1][0].Place != "B2" {
		t.Errorf("NULL is a cell: %+v", rows)
	}
}

// A text stays a text, also after somebody edited its cell.
func TestAttackFormulasStayTexts(t *testing.T) {
	texts := []string{`=HYPERLINK("https://evil.example","x")`, "+1+1", "-1+cmd|' /C calc'!A0", "@SUM(1)", "\t=1+1", "\r=1+1", " =1", "'=1", "=1</t></is><f>1+1</f>", "\n=1"}
	for _, text := range texts {
		b := write(t, []Column{{Heading: text, Type: "text"}, {Heading: "n", Type: "integer"}}, []string{text, text})
		for _, row := range b.sheets["Result"] {
			for _, c := range row {
				if c.Formula != nil {
					t.Errorf("%q is a formula: %+v", text, c)
				}
			}
		}
		for _, c := range b.sheets["Result"][1] {
			if c.Type != "inlineStr" || !b.styles.Cells[c.Style].Quote {
				t.Errorf("%q can become a formula: %+v", text, c)
			}
		}
	}
	// What somebody writes around a number is no format either.
	b := write(t, []Column{{Heading: "n", Type: "integer", Prefix: `"[=1]`, Suffix: `;@"`}}, []string{"1"})
	if got := b.styles.Formats[0].Code; got != `\"\[\=\1\]#,##0\;\@\"` {
		t.Errorf("the format is %s", got)
	}
}

func TestFormatsAreThoseOfTheTable(t *testing.T) {
	two, zero := 2, 0
	for _, test := range []struct {
		column Column
		format string
	}{
		{Column{Type: "bigint"}, "0"},
		{Column{Type: "numeric"}, "General"},
		{Column{Type: "numeric", Numbers: "auto", Decimals: &two}, "#,##0.00"},
		{Column{Type: "numeric", Numbers: "auto", Decimals: &zero}, "#,##0"},
		{Column{Type: "numeric", Numbers: "plain", Decimals: &two}, "0.00"},
		{Column{Type: "numeric", Numbers: "percent"}, "0.##%"},
		{Column{Type: "numeric", Numbers: "percent", Decimals: &two}, "0.00%"},
		{Column{Type: "integer", Prefix: "€"}, `\€#,##0`},
		{Column{Type: "numeric", Suffix: " kg"}, `General\ \k\g`},
		{Column{Type: "date"}, "yyyy-mm-dd"},
		{Column{Type: "date", Dates: "long"}, "d mmmm yyyy"},
		{Column{Type: "timestamp with time zone"}, "yyyy-mm-dd hh:mm:ss"},
		{Column{Type: "timestamp with time zone", Dates: "month"}, "mmm yyyy"},
		{Column{Type: "text", Prefix: "x"}, "General"},
	} {
		if got := formatOf(test.column, kinds[test.column.Type]); got != test.format {
			t.Errorf("%+v: %s", test.column, got)
		}
	}
	if got := write(t, []Column{{Type: "date", Dates: "short"}}).styles.Cells[firstStyle].Format; got != 14 {
		t.Errorf("a short date has the format %d", got)
	}
}

func TestNotesSayWhatIsDifferent(t *testing.T) {
	long := strings.Repeat("🐘", maxText)
	b := write(t, []Column{{Heading: "id", Type: "bigint"}, {Heading: "at", Type: "timestamp with time zone"}, {Heading: "text", Type: "text"}, {Heading: "average", Type: "numeric"}},
		[]string{"9007199254740993", "1850-01-01 00:00:00+00", long, "12.3333333333333333"}, []string{"9007199254740993", "NULL", "x", "1"})
	if fmt.Sprint(b.names) != "[Result Notes]" {
		t.Fatalf("the sheets are %v", b.names)
	}
	if got := b.sheets["Result"][1][2].Text; got != strings.Repeat("🐘", maxText/2) {
		t.Errorf("a long text has %d bytes", len(got))
	}
	notes := fmt.Sprint(b.sheets["Notes"])
	for _, want := range []string{"2 numbers have more digits", "1 number has more digits after the point", "1 date is a text", "1 text is longer", "the time zone Europe/Rome"} {
		if !strings.Contains(notes, want) {
			t.Errorf("no note says %q: %s", want, notes)
		}
	}
	if b := write(t, []Column{{Heading: "n", Type: "integer"}}, []string{"1"}); len(b.names) != 1 {
		t.Errorf("without anything to say, the sheets are %v", b.names)
	}
}

func TestColumnsHaveLetters(t *testing.T) {
	for column, want := range map[int]string{0: "A", 25: "Z", 26: "AA", 701: "ZZ", 702: "AAA", 1663: "BKZ"} {
		if got := string(appendName(nil, column)); got != want {
			t.Errorf("column %d is %s, want %s", column, got, want)
		}
	}
}

type counter struct{ bytes, largest int }

func (c *counter) Write(p []byte) (int, error) {
	c.bytes += len(p)
	c.largest = max(c.largest, len(p))
	return len(p), nil
}

// More rows than a sheet has go on in the next one, and none of them stays in memory.
func TestManyRowsNeedLittleMemory(t *testing.T) {
	out := &counter{}
	x, err := New(out, []Column{{Heading: "n", Type: "integer"}, {Heading: "text", Type: "text"}}, "")
	if err != nil {
		t.Fatal(err)
	}
	row := [][]byte{[]byte("1"), []byte("some text")}
	var before, after runtime.MemStats
	for i := range maxRows + 10 {
		if i == 1000 {
			runtime.GC()
			runtime.ReadMemStats(&before)
		}
		if err := x.Row(row); err != nil {
			t.Fatal(err)
		}
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	if x.sheets != 2 || x.rows != 12 {
		t.Errorf("%d rows are on sheet %d", x.rows, x.sheets)
	}
	if grown := int64(after.HeapAlloc) - int64(before.HeapAlloc); grown > 4<<20 {
		t.Errorf("the memory grew by %d bytes, and the file has %d", grown, out.bytes)
	}
	if err := x.Close(); err != nil {
		t.Fatal(err)
	}
}
