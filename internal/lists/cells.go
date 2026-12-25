package lists

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// Separator is what stands between two cells of a row.
type Separator string

// The separators. The clipboard of a spreadsheet has tabs, and nothing else is safe to guess there: "1,5" is one cell.
const (
	Tab       Separator = "tab"
	Semicolon Separator = "semicolon"
	Comma     Separator = "comma"
	Nothing   Separator = "nothing" // There is one column.
)

var signs = map[Separator]byte{Tab: '\t', Semicolon: ';', Comma: ',', Nothing: 0}

// row is a row of the text, with the number that a spreadsheet gives it if the first one is 1.
type row struct {
	number int
	cells  []string
}

// split cuts a text into rows. A cell in quotes can have separators, line breaks and doubled quotes. unclosed is the number of
// a row whose quote does not end, or zero.
func split(text string, separator Separator) (rows []row, unclosed int) {
	sign := signs[separator]
	isEnd := func(at int) bool {
		return at >= len(text) || text[at] == '\n' || text[at] == '\r' || sign != 0 && text[at] == sign
	}
	for at, number := 0, 1; at < len(text); number++ {
		next := row{number: number}
		for {
			cell, end := "", at
			quoted := false
			if at < len(text) && text[at] == '"' {
				cell, end, quoted = quotedCell(text, at)
				switch {
				case quoted && isEnd(end) && (separator != Tab || !strings.Contains(cell, "\t")):
				case separator == Tab || separator == Nothing:
					// A spreadsheet copies a cell that only begins with a quote as it is. The next quote can be in another row then:
					// a tab in between separates cells.
					quoted, end = false, at
				default:
					return rows, number
				}
			}
			if !quoted {
				for !isEnd(end) {
					end++
				}
				cell = text[at:end]
			}
			next.cells = append(next.cells, cell)
			at = end
			if at >= len(text) || sign == 0 || text[at] != sign {
				break
			}
			at++
		}
		if strings.HasPrefix(text[at:], "\r\n") {
			at++
		}
		at++
		if slices.ContainsFunc(next.cells, func(cell string) bool { return !isEmpty(cell) }) {
			rows = append(rows, next)
		}
	}
	return rows, 0
}

// quotedCell reads the cell whose quote is at this place. end is behind the closing quote.
func quotedCell(text string, at int) (cell string, end int, closed bool) {
	var out strings.Builder
	for i := at + 1; i < len(text); i++ {
		if text[i] != '"' {
			out.WriteByte(text[i])
			continue
		}
		if i+1 == len(text) || text[i+1] != '"' {
			return out.String(), i + 1, true
		}
		out.WriteByte('"')
		i++
	}
	return "", at, false
}

// separatorOf finds out what separates the cells. In a file it is a sign that every row has equally often. Pasted text without
// a tab has one column.
func separatorOf(text string, isFile bool) Separator {
	for _, separator := range []Separator{Tab, Semicolon, Comma} {
		if separator != Tab && !isFile {
			break
		}
		rows, unclosed := split(text, separator)
		if unclosed > 0 || len(rows) == 0 || len(rows[0].cells) < 2 {
			continue
		}
		isSame := !slices.ContainsFunc(rows, func(r row) bool { return len(r.cells) != len(rows[0].cells) })
		if isSame || separator == Tab {
			return separator
		}
	}
	return Nothing
}

// isUnclear reports whether each row of a file is one number with a decimal comma as well as two cells.
func isUnclear(text string) bool {
	rows, _ := split(text, Nothing)
	return !slices.ContainsFunc(rows, func(r row) bool {
		number, ok := readNumber(trim(r.cells[0]), WithComma)
		return !ok || !strings.Contains(number, ".")
	})
}

func isEmpty(cell string) bool { return trim(cell) == "" }

// trim also removes the spaces that do not break a line, which spreadsheets like.
func trim(cell string) string { return strings.TrimSpace(cell) }

// shorten keeps a value short enough for a message.
func shorten(value string) string {
	const most = 40
	if utf8.RuneCountInString(value) <= most {
		return value
	}
	return string([]rune(value)[:most]) + "…"
}
