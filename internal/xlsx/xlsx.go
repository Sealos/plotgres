// Package xlsx writes the result of a query as a workbook of Excel. It writes each row when it comes and
// keeps none, so the size of a result does not matter. Only the parts of the format that a table needs are here, which is
// why it has no dependency.
package xlsx

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/xml"
	"fmt"
	"io"
	"maps"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// The limits of Excel.
const (
	maxRows = 1_048_576 // of a sheet, with that of the headings
	maxText = 32_767    // UTF-16 code units in a cell
	// maxDigits is how many digits of a number Excel keeps.
	maxDigits = 15
	maxNumber = 9.99999999999999e307
	minNumber = 2.2250738585072014e-308
)

// Excel has room for 200 to 250 formats in a file besides its own, and can call a file with more damaged.
const (
	// firstFormat is the first number of a format that is not one of Excel itself.
	firstFormat = 164
	// maxTexts is how many of them can have a text before or after the number. All others together are fewer than
	// what is left: at most 11 numbers of digits for each way to write a number, and a few for dates and times.
	maxTexts = 150
)

// ownFormats are those that every Excel has, and that mean the same everywhere.
var ownFormats = map[string]int{"General": 0, "0": 1, "0.00": 2, "#,##0": 3, "#,##0.00": 4, "0%": 9, "0.00%": 10}

// flushAfter is how long a row can wait for others while the database is slow. A proxy often gives up after a
// minute without any data.
const flushAfter = 10 * time.Second

// Column describes a column of the result.
type Column struct {
	Heading string
	// Type is what PostgreSQL calls it, such as "bigint".
	Type string
	// Numbers is auto, plain, compact or percent, as in a visualization, and Dates auto, iso, short, long, month or
	// year. Empty is auto.
	Numbers        string
	Decimals       *int
	Prefix, Suffix string
	Dates          string
	// Width is in pixels, or 0.
	Width int
}

type kind int

const (
	asText kind = iota
	asWhole
	asNumber
	asFloat
	asDate
	asTime
	asZonedTime
	asClock
	asBoolean
)

var kinds = map[string]kind{
	"smallint": asWhole, "integer": asWhole, "bigint": asWhole, "oid": asWhole, "numeric": asNumber, "real": asFloat, "double precision": asFloat,
	"date": asDate, "timestamp without time zone": asTime, "timestamp with time zone": asZonedTime, "time without time zone": asClock, "boolean": asBoolean,
}

// Writer writes one workbook. An error of the writer below it ends it.
type Writer struct {
	out     *zip.Writer
	packer  *flate.Writer
	sheet   io.Writer
	columns []Column
	kinds   []kind
	line    []byte
	sheets  int
	rows    int // of this sheet, with the headings
	flushed time.Time

	// What the notes say at the end.
	timeZone                                string
	hasZones                                bool
	longNumbers, fractions, oldDates, texts int64
	bareColumns                             int64 // without the texts around their numbers
}

// The styles of cells. Those of the columns follow.
const (
	plainStyle = iota
	headingStyle
	// literalStyle keeps Excel from running a text as a formula also when somebody edits its cell.
	literalStyle
	firstStyle
)

// New begins a workbook. timeZone is that in which PostgreSQL wrote the times, or empty.
func New(w io.Writer, columns []Column, timeZone string) (*Writer, error) {
	x := &Writer{out: zip.NewWriter(w), columns: columns, timeZone: timeZone, kinds: make([]kind, len(columns)), flushed: time.Now()}
	x.out.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) {
		var err error
		x.packer, err = flate.NewWriter(w, flate.BestSpeed)
		return x.packer, err
	})
	for i, column := range columns {
		x.kinds[i] = kinds[column.Type]
		x.hasZones = x.hasZones || x.kinds[i] == asZonedTime
	}
	if err := x.part("xl/styles.xml", x.styles()); err != nil {
		return nil, err
	}
	return x, x.startSheet()
}

const header = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"

func (x *Writer) part(name, content string) error {
	w, err := x.out.Create(name)
	if err == nil {
		_, err = io.WriteString(w, header+content)
	}
	return err
}

const mainSpace = `xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"`

func (x *Writer) styles() string {
	var formats, cells strings.Builder
	known, count, texts := maps.Clone(ownFormats), 0, 0
	for i, column := range x.columns {
		format := formatOf(column, x.kinds[i])
		if _, isKnown := known[format]; !isKnown {
			bare := column
			bare.Prefix, bare.Suffix = "", ""
			if plain := formatOf(bare, x.kinds[i]); plain != format {
				if texts < maxTexts {
					texts++
				} else {
					format = plain
					x.bareColumns++
				}
			}
		}
		id, isKnown := known[format]
		if !isKnown {
			id = firstFormat + count
			count++
			known[format] = id
			fmt.Fprintf(&formats, `<numFmt numFmtId="%d" formatCode="%s"/>`, id, escape(format))
		}
		if column.Dates == "short" { // Both are written as the computer of the reader writes dates.
			switch x.kinds[i] {
			case asDate:
				id = 14
			case asTime, asZonedTime:
				id = 22
			case asText, asWhole, asNumber, asFloat, asClock, asBoolean:
			}
		}
		fmt.Fprintf(&cells, `<xf numFmtId="%d" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>`, id)
	}
	numberFormats := ""
	if count > 0 {
		numberFormats = fmt.Sprintf(`<numFmts count="%d">%s</numFmts>`, count, formats.String())
	}
	return `<styleSheet ` + mainSpace + `>` + numberFormats +
		`<fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts>` +
		`<fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills>` +
		`<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>` +
		`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
		fmt.Sprintf(`<cellXfs count="%d">`, firstStyle+len(x.columns)) +
		`<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>` +
		`<xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/>` +
		`<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0" quotePrefix="1"/>` + cells.String() + `</cellXfs>` +
		`<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`
}

// formatOf returns the format of a column in the language of Excel. Excel writes its marks as the computer of the
// reader does.
func formatOf(c Column, k kind) string {
	switch k {
	case asDate, asTime, asZonedTime:
		day := map[string]string{"long": "d mmmm yyyy", "month": "mmm yyyy", "year": "yyyy"}[c.Dates]
		if day == "" {
			day = "yyyy-mm-dd"
		}
		if k != asDate && c.Dates != "month" && c.Dates != "year" {
			day += " hh:mm:ss"
		}
		return day
	case asClock:
		return "hh:mm:ss"
	case asWhole, asNumber, asFloat:
	case asText, asBoolean:
		return "General"
	}
	digits := ""
	if c.Decimals != nil && *c.Decimals > 0 {
		digits = "." + strings.Repeat("0", *c.Decimals)
	}
	format := "0" + digits
	switch {
	case c.Numbers == "percent" && c.Decimals == nil:
		format = "0.00%" // With # there would be a point after a whole number.
	case c.Numbers == "percent":
		format += "%"
	case c.Decimals == nil && k != asWhole:
		format = "General" // As many digits as there are.
	case c.Numbers == "compact", c.Decimals != nil && c.Numbers != "plain", (c.Prefix != "" || c.Suffix != "") && c.Numbers != "plain":
		format = "#,##0" + digits
	}
	return literal(c.Prefix) + format + literal(c.Suffix)
}

// literal quotes a text in a format, one character at a time, so that nothing in it is a sign of the format.
func literal(text string) string {
	var b strings.Builder
	for _, r := range text {
		b.WriteByte('\\')
		b.WriteRune(r)
	}
	return b.String()
}

func (x *Writer) startSheet() error {
	x.sheets++
	x.rows = 0
	w, err := x.out.Create(sheetFile(x.sheets))
	if err != nil {
		return err
	}
	x.sheet = w
	b := append(x.line[:0], header+`<worksheet `+mainSpace+`><sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews>`...)
	if len(x.columns) > 0 {
		b = append(b, "<cols>"...)
		for i, column := range x.columns {
			b = fmt.Appendf(b, `<col min="%d" max="%d" width="%.2f" customWidth="1"/>`, i+1, i+1, widthOf(column, x.kinds[i]))
		}
		b = append(b, "</cols>"...)
	}
	b = append(b, "<sheetData>"...)
	b = x.startRow(b)
	for i, column := range x.columns {
		b = x.appendText(b, i, []byte(column.Heading), headingStyle)
	}
	return x.endRow(b)
}

func sheetFile(number int) string { return fmt.Sprintf("xl/worksheets/sheet%d.xml", number) }

// widthOf is in characters. The values are not known yet, but a date that does not fit would be shown as ####.
func widthOf(c Column, k kind) float64 {
	if c.Width > 0 {
		return float64(max(c.Width-5, 7)) / 7
	}
	least := map[kind]int{asText: 20, asDate: 12, asTime: 20, asZonedTime: 20, asClock: 10, asWhole: 12, asNumber: 14, asFloat: 14}[k]
	if c.Dates == "long" || c.Type == "bigint" { // Identifiers are long, and as texts they would be cut.
		least += 8
	}
	return float64(min(max(least, utf8.RuneCountInString(c.Heading)+2), 60))
}

func (x *Writer) startRow(b []byte) []byte {
	x.rows++
	b = append(b, `<row r="`...)
	b = strconv.AppendInt(b, int64(x.rows), 10)
	return append(b, `">`...)
}

func (x *Writer) endRow(b []byte) error {
	b = append(b, "</row>"...)
	_, err := x.sheet.Write(b)
	x.line = b
	if cap(b) > 1<<20 { // One large row must not keep its memory.
		x.line = nil
	}
	return err
}

// Row writes a row. The values are as PostgreSQL writes them. A sheet that is full is followed by another one.
func (x *Writer) Row(values [][]byte) error {
	if err := x.makeRoom(); err != nil {
		return err
	}
	b := x.startRow(x.line[:0])
	for i, value := range values {
		if value != nil {
			b = x.appendValue(b, i, value)
		}
	}
	if err := x.endRow(b); err != nil {
		return err
	}
	if time.Since(x.flushed) < flushAfter {
		return nil
	}
	x.flushed = time.Now()
	if err := x.packer.Flush(); err != nil {
		return err
	}
	return x.out.Flush()
}

// Notice writes a row that is about the file.
func (x *Writer) Notice(text string) error {
	if err := x.makeRoom(); err != nil {
		return err
	}
	return x.endRow(x.appendText(x.startRow(x.line[:0]), 0, []byte(text), plainStyle))
}

func (x *Writer) makeRoom() error {
	if x.rows < maxRows {
		return nil
	}
	if err := x.endSheet(); err != nil {
		return err
	}
	return x.startSheet()
}

func (x *Writer) endSheet() error {
	_, err := io.WriteString(x.sheet, "</sheetData></worksheet>")
	return err
}

func (x *Writer) appendValue(b []byte, column int, value []byte) []byte {
	style := firstStyle + column
	switch k := x.kinds[column]; k {
	case asWhole, asNumber, asFloat:
		if number := x.number(value, k); number != nil {
			return appendCell(b, column, x.rows, style, "", number)
		}
	case asDate, asTime, asZonedTime:
		if at, ok := serial(string(value)); ok {
			return appendCell(b, column, x.rows, style, "", strconv.AppendFloat(nil, at, 'f', -1, 64))
		}
		x.oldDates++
	case asClock:
		if at, err := time.Parse("15:04:05", string(value)); err == nil {
			seconds := float64(at.Hour()*3600+at.Minute()*60+at.Second()) + float64(at.Nanosecond())/1e9
			return appendCell(b, column, x.rows, style, "", strconv.AppendFloat(nil, seconds/86_400, 'f', -1, 64))
		}
	case asBoolean:
		if len(value) == 1 {
			digit := []byte("0")
			if value[0] == 't' {
				digit[0] = '1'
			}
			return appendCell(b, column, x.rows, plainStyle, "b", digit)
		}
	case asText:
	}
	style = plainStyle
	if formula.Match(value) {
		style = literalStyle
	}
	return x.appendText(b, column, value, style)
}

var (
	formula = regexp.MustCompile(`^[\t\r\n ]*[=+\-@']`)
	finite  = regexp.MustCompile(`^-?([0-9]+)(\.[0-9]+)?(e[+-]?[0-9]+)?$`)
)

// number returns a number as Excel reads it, or nil if it would become another one. Excel has the numbers of double
// precision, and shows 15 digits of them. So a longer whole number, such as an identifier, stays a text. The digits of
// a fraction are less important than that one can calculate with it.
func (x *Writer) number(value []byte, k kind) []byte {
	match := finite.FindSubmatch(value)
	if match == nil {
		return nil // NaN and Infinity
	}
	size, err := strconv.ParseFloat(string(value), 64)
	whole, digits := bytes.TrimLeft(match[1], "0"), bytes.TrimLeft(append(bytes.Clone(match[1]), bytes.TrimPrefix(match[2], []byte("."))...), "0")
	if err != nil || math.Abs(size) > maxNumber || math.Abs(size) < minNumber && len(digits) > 0 {
		x.longNumbers++
		return nil
	}
	if k == asFloat {
		return value
	}
	digits = bytes.TrimRight(digits, "0")
	if len(whole) > maxDigits && len(digits) > maxDigits {
		x.longNumbers++
		return nil
	}
	if len(digits) > maxDigits {
		x.fractions++
	}
	if len(value) > 2*maxDigits {
		return strconv.AppendFloat(nil, size, 'g', -1, 64)
	}
	return value
}

var layouts = []string{"2006-01-02", "2006-01-02 15:04:05", "2006-01-02 15:04:05-07", "2006-01-02 15:04:05-07:00", "2006-01-02 15:04:05-07:00:00"}

// firstDay is the first one that all programs count in the same way, because Excel has a 29 February 1900 that never was.
var firstDay = time.Date(1900, 3, 1, 0, 0, 0, 0, time.UTC)

// serial counts the days since the end of 1899, with the time as a fraction, as a clock shows it: Excel knows no
// time zones. It returns false for infinity, and for what is before March 1900 or after 9999.
func serial(text string) (float64, bool) {
	for _, layout := range layouts {
		at, err := time.Parse(layout, text)
		if err != nil {
			continue
		}
		clock := time.Date(at.Year(), at.Month(), at.Day(), at.Hour(), at.Minute(), at.Second(), at.Nanosecond(), time.UTC)
		if clock.Before(firstDay) {
			return 0, false
		}
		seconds := clock.Unix() - firstDay.Unix()
		return 61 + float64(seconds/86_400) + (float64(seconds%86_400)+float64(clock.Nanosecond())/1e9)/86_400, true
	}
	return 0, false
}

func appendCell(b []byte, column, row, style int, kind string, value []byte) []byte {
	b = startCell(b, column, row, style, kind)
	b = append(b, "<v>"...)
	b = append(b, value...)
	return append(b, "</v></c>"...)
}

func startCell(b []byte, column, row, style int, kind string) []byte {
	b = append(b, `<c r="`...)
	b = appendName(b, column)
	b = strconv.AppendInt(b, int64(row), 10)
	if style != plainStyle {
		b = append(b, `" s="`...)
		b = strconv.AppendInt(b, int64(style), 10)
	}
	if kind != "" {
		b = append(b, `" t="`...)
		b = append(b, kind...)
	}
	return append(b, `">`...)
}

// appendName writes the letters of a column: A, B and AA after Z.
func appendName(b []byte, column int) []byte {
	if column >= 26 {
		b = appendName(b, column/26-1)
	}
	return append(b, byte('A'+column%26))
}

func (x *Writer) appendText(b []byte, column int, value []byte, style int) []byte {
	b = startCell(b, column, x.rows, style, "inlineStr")
	b = append(b, `<is><t xml:space="preserve">`...)
	b, cut := appendEscaped(b, value, maxText)
	if cut {
		x.texts++
	}
	return append(b, "</t></is></c>"...)
}

var code = regexp.MustCompile(`^_x[0-9A-Fa-f]{4}_`)

// appendEscaped writes at most this many UTF-16 code units of a text. XML cannot have most control characters, so
// Excel writes them as _x0001_, and a text that looks like that begins with _x005F_.
func appendEscaped(b, value []byte, most int) (_ []byte, cut bool) {
	units := 0
	for i := 0; i < len(value); {
		r, size := utf8.DecodeRune(value[i:]) // What is no UTF-8 becomes U+FFFD.
		units += max(1, utf16.RuneLen(r))
		if units > most {
			return b, true
		}
		switch {
		case r == '&':
			b = append(b, "&amp;"...)
		case r == '<':
			b = append(b, "&lt;"...)
		case r == '>':
			b = append(b, "&gt;"...)
		case r == '"':
			b = append(b, "&quot;"...)
		case r < 0x20 && r != '\t' && r != '\n', r == 0xFFFE, r == 0xFFFF:
			b = fmt.Appendf(b, "_x%04X_", r)
		case r == '_' && code.Match(value[i:min(len(value), i+7)]):
			b = append(b, "_x005F_"...)
		default:
			b = utf8.AppendRune(b, r)
		}
		i += size
	}
	return b, false
}

// escape is for attributes.
func escape(text string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(text)) // A strings.Builder never fails.
	return b.String()
}

// Close ends the workbook. What had to be changed is said on a sheet of its own.
func (x *Writer) Close() error {
	if err := x.endSheet(); err != nil {
		return err
	}
	names := make([]string, x.sheets)
	for i := range names {
		if names[i] = "Result"; i > 0 {
			names[i] = fmt.Sprintf("Result %d", i+1)
		}
	}
	if notes := x.notes(); len(notes) > 0 {
		names = append(names, "Notes")
		var b []byte
		for i, note := range notes {
			b = fmt.Appendf(b, `<row r="%d">`, i+1)
			b = startCell(b, 0, i+1, plainStyle, "inlineStr")
			b = append(b, "<is><t>"...)
			b, _ = appendEscaped(b, []byte(note), maxText)
			b = append(b, "</t></is></c></row>"...)
		}
		if err := x.part(sheetFile(len(names)), `<worksheet `+mainSpace+`><cols><col min="1" max="1" width="120" customWidth="1"/></cols><sheetData>`+string(b)+`</sheetData></worksheet>`); err != nil {
			return err
		}
	}
	const (
		relations = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
		packages  = "http://schemas.openxmlformats.org/package/2006/"
		types     = "application/vnd.openxmlformats-officedocument.spreadsheetml."
	)
	var sheets, links, parts strings.Builder
	for i, name := range names {
		fmt.Fprintf(&sheets, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, name, i+1, i+1)
		fmt.Fprintf(&links, `<Relationship Id="rId%d" Type="%s/worksheet" Target="worksheets/sheet%d.xml"/>`, i+1, relations, i+1)
		fmt.Fprintf(&parts, `<Override PartName="/%s" ContentType="%sworksheet+xml"/>`, sheetFile(i+1), types)
	}
	for _, part := range [][2]string{
		{"xl/workbook.xml", `<workbook ` + mainSpace + ` xmlns:r="` + relations + `"><sheets>` + sheets.String() + `</sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", `<Relationships xmlns="` + packages + `relationships">` + links.String() +
			fmt.Sprintf(`<Relationship Id="rId%d" Type="%s/styles" Target="styles.xml"/></Relationships>`, len(names)+1, relations)},
		{"_rels/.rels", `<Relationships xmlns="` + packages + `relationships"><Relationship Id="rId1" Type="` + relations + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"[Content_Types].xml", `<Types xmlns="` + packages + `content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="` + types + `sheet.main+xml"/>` +
			`<Override PartName="/xl/styles.xml" ContentType="` + types + `styles+xml"/>` + parts.String() + `</Types>`},
	} {
		if err := x.part(part[0], part[1]); err != nil {
			return err
		}
	}
	return x.out.Close()
}

func (x *Writer) notes() []string {
	var notes []string
	add := func(count int64, one, many string) {
		if count == 1 {
			notes = append(notes, "1 "+one)
		} else if count > 1 {
			notes = append(notes, strconv.FormatInt(count, 10)+" "+many)
		}
	}
	if x.sheets > 1 {
		notes = append(notes, fmt.Sprintf("A sheet has room for %d rows, so the result goes on in the next one.", maxRows-1))
	}
	add(x.longNumbers, "number has more digits than Excel can keep. It is a text with all its digits, and sums leave it out.",
		"numbers have more digits than Excel can keep. They are texts with all their digits, and sums leave them out.")
	add(x.fractions, "number has more digits after the point than Excel can keep, and is rounded to 15 digits.",
		"numbers have more digits after the point than Excel can keep, and are rounded to 15 digits.")
	add(x.oldDates, "date is a text, because Excel counts days only from March 1900 to the year 9999.",
		"dates are texts, because Excel counts days only from March 1900 to the year 9999.")
	add(x.texts, "text is longer than the 32,767 characters of a cell, and was cut.",
		"texts are longer than the 32,767 characters of a cell, and were cut.")
	add(x.bareColumns, "column shows its numbers without the text before or after them, because a file has room for only so many formats.",
		"columns show their numbers without the text before or after them, because a file has room for only so many formats.")
	if x.hasZones {
		zone := "the time zone of the connection"
		if x.timeZone != "" {
			zone = "the time zone " + x.timeZone
		}
		notes = append(notes, "Excel knows no time zones. Times are those of a clock in "+zone+".")
	}
	return notes
}
