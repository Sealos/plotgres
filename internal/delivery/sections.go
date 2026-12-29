package delivery

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Sealos/plotgres/internal/richtext"
)

// Section is a part of a long message, such as a card of a dashboard. Everything in it but Text is
// plain text, as in the rest of a Message.
type Section struct {
	// Group is the name of what begins with this section, such as a tab of a dashboard. It is mostly empty.
	Group string
	Title string
	// Text is what somebody wrote, with its line breaks. If it is Formatted, package richtext reads it, and its links to
	// pages of Plotgres begin at Base, which is address.Public.String(). It is a text, because sections are stored.
	Text      string
	Formatted bool
	Base      string
	// Figures are a few numbers that are read at once.
	Figures []Figure
	// Trend is a line of TrendMarks that shows how a number went, and TrendNote says from where
	// to where.
	Trend, TrendNote string
	// Picture is the whole chart, for a channel that can show one in place of the Trend and the Bars. Everything else is there without it.
	Picture *Picture
	Table   *Table
	// Note is less important than the rest. FileNote is another one, about a file of the
	// message, for channels that send files.
	Note     string
	FileNote string
}

// PlainText is Text for where nothing can be formatted.
func (s Section) PlainText() string {
	if s.Formatted {
		return richtext.Plain(s.Text, s.Base)
	}
	return s.Text
}

// TrendMarks are what a trend is made of, from the lowest to the highest.
const TrendMarks = "▁▂▃▄▅▆▇█"

// Figure is a number with its name. Detail can be empty.
type Figure struct {
	Name  string
	Value string
	// Row says from which of several rows the number is. Every channel shows it with the number. It is empty if there is only one.
	Row    string
	Detail string
	// Look is that of the value. Only an email shows it, as for a table.
	Look Look
}

// Picture is a drawing of a chart.
type Picture struct {
	PNG []byte
	// Width and Height are its size on a page. It can have more pixels.
	Width, Height int
	// Alt says what it shows, for people who do not see it, and Note what somebody who sees it has to know.
	Alt, Note string
}

// Table has the first rows of a result. No cell has a line break.
type Table struct {
	Columns []Column
	Rows    [][]string
	// Bars has a part of 1 for each row, to compare them at a glance. It can be empty.
	Bars []float64
	// Looks has a link or a colour for some cells. If it is not empty, it has one for each cell of Rows. Only an email
	// shows them.
	Looks [][]Look
	// Total is how many rows the result has, and HiddenColumns how many columns are not here.
	Total         int64
	HiddenColumns int
	// AtLeast is whether the result has more rows than Total.
	AtLeast bool
	// LatestLast is for a time series with the oldest first. If there is no room for all rows, the
	// last ones are shown, and Rows has those already.
	LatestLast bool
	// Later is how many rows come from the first one after now on, so that they are not the latest. They are at the end of Rows, or
	// left out if there is no room for all.
	Later int64
}

// Look is what a cell or a figure has beside its text.
type Look struct {
	// Address is complete, with http or https, or empty.
	Address string
	// Color is that of a rule for the column, such as red, or empty.
	Color string
}

// shown returns the rows for a channel that has room for this many.
func (t *Table) shown(rows int) [][]string {
	if !t.LatestLast || rows >= len(t.Rows) {
		return t.Rows[:min(rows, len(t.Rows))]
	}
	begun := t.Rows
	if int64(len(t.Rows)) == t.Total {
		begun = t.Rows[:t.Total-t.Later]
	}
	return begun[max(0, len(begun)-rows):]
}

// Column is a column of a Table. Those with numbers are aligned to the right.
type Column struct {
	Name  string
	Right bool
}

// File is a CSV file that comes with a message, for channels that send files.
type File struct {
	Name    string
	Content []byte
}

// Rest says what is missing if a channel shows this many rows and columns. It is empty if
// nothing is.
func (t *Table) Rest(rows, columns int) string {
	var parts []string
	switch {
	case t.Total == 0 && t.AtLeast:
		parts = append(parts, "The first row is too large to be shown.")
	case t.Total == 0:
		parts = append(parts, "There are no rows.")
	case t.AtLeast:
		parts = append(parts, fmt.Sprintf("The first %d of more than %d rows.", min(rows, len(t.Rows)), t.Total))
	case int64(min(rows, len(t.Rows))) == t.Total:
	case t.LatestLast && t.Later > 0:
		after := fmt.Sprintf("%d rows after these are not shown.", t.Later)
		if t.Later == 1 {
			after = "1 row after these is not shown."
		}
		parts = append(parts, fmt.Sprintf("The last %d of %d rows up to now. ", len(t.shown(rows)), t.Total-t.Later)+after)
	case t.LatestLast:
		parts = append(parts, fmt.Sprintf("The last %d of %d rows.", len(t.shown(rows)), t.Total))
	default:
		parts = append(parts, fmt.Sprintf("The first %d of %d rows.", min(rows, len(t.Rows)), t.Total))
	}
	if hidden := t.HiddenColumns + max(0, len(t.Columns)-columns); hidden == 1 {
		parts = append(parts, "1 more column is not shown.")
	} else if hidden > 1 {
		parts = append(parts, fmt.Sprintf("%d more columns are not shown.", hidden))
	}
	return strings.Join(parts, " ")
}

// Text returns the first rows, or the last ones, and the first columns in lines, aligned for a font in which all characters
// have the same width. A longer cell is cut to this width.
func (t *Table) Text(rows, columns, width int) string {
	columns = min(columns, len(t.Columns))
	names := make([]string, columns)
	for i, column := range t.Columns[:columns] {
		names[i] = column.Name
	}
	lines := append([][]string{names}, t.shown(rows)...)
	widths := make([]int, columns)
	for i, line := range lines {
		line = slices.Clone(line[:columns])
		for c := range line {
			line[c] = Shorten(line[c], width)
			widths[c] = max(widths[c], utf8.RuneCountInString(line[c]))
		}
		lines[i] = line
	}
	rule := make([]string, columns)
	for c := range rule {
		rule[c] = strings.Repeat("-", widths[c])
	}
	lines = slices.Insert(lines, 1, rule)
	var b strings.Builder
	for _, line := range lines {
		for c, cell := range line {
			space := strings.Repeat(" ", widths[c]-utf8.RuneCountInString(cell))
			if t.Columns[c].Right {
				line[c] = space + cell
			} else {
				line[c] = cell + space
			}
		}
		b.WriteString(strings.TrimRight(strings.Join(line, "  "), " ") + "\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// Shorten cuts a text to this many characters, the last of which then is an ellipsis.
func Shorten(text string, most int) string {
	count := 0
	cut := 0
	for i := range text {
		if count == most-1 {
			cut = i
		}
		if count++; count > most {
			return text[:cut] + "…"
		}
	}
	return text
}
