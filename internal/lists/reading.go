package lists

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/server"
)

// Limits of a list.
const (
	MaxRows    = 2_000
	MaxColumns = 20
	// maxBytes is for all values as PostgreSQL gets them. Two lists fit into one query, see the limit of package parameters.
	maxBytes = 490_000
	// maxCellBytes is as much as a parameter can have.
	maxCellBytes = 10_000
	maxNameBytes = 63 // PostgreSQL cuts longer names.
	sampleRows   = 20
	mostProblems = 20
)

// Pasted is what a person sends: cells of a spreadsheet or a CSV file, and how to read them. What is empty is found out.
type Pasted struct {
	Text string `json:"text"`
	// IsFile is whether it is a CSV file, in which more can separate the cells than tabs.
	IsFile    bool      `json:"is_file"`
	Separator Separator `json:"separator"`
	// Header is whether the first row has the names of the columns.
	Header  *bool   `json:"header"`
	Numbers Numbers `json:"numbers"`
	Days    Days    `json:"days"`
	// Columns are the names and types that somebody chose, or nil. Without a name or a type, that is found out.
	Columns []Column `json:"columns"`
}

// Column is a column as people see it.
type Column struct {
	Name string          `json:"name"`
	Type parameters.Type `json:"type"`
}

// Problem is about one cell. Row counts from 1 as in the spreadsheet, with the row of the names.
type Problem struct {
	Row    int    `json:"row"`
	Column string `json:"column"`
	// Value is what is there. Only the person who pasted it gets it, and it is in no log.
	Value   string `json:"value"`
	Message string `json:"message"`
}

// Reading is what a text means.
type Reading struct {
	// Separator is empty if each row can be one number or two cells. Then the preview has two.
	Separator Separator `json:"separator"`
	Header    bool      `json:"header"`
	Columns   []Column  `json:"columns"`
	// AsksNumbers and AsksDays are whether it matters how these are written, and Numbers and Days have what is used. They are
	// empty if nobody knows.
	AsksNumbers bool    `json:"asks_numbers"`
	Numbers     Numbers `json:"numbers"`
	AsksDays    bool    `json:"asks_days"`
	Days        Days    `json:"days"`
	RowCount    int     `json:"row_count"`
	// Rows are the first ones, as they are stored.
	Rows [][]*string `json:"rows"`
	// Problems are the first ones, of so many.
	Problems     []Problem `json:"problems"`
	ProblemCount int       `json:"problem_count"`

	// cells has all values, by column.
	cells [][]*string
}

func invalid(format string, args ...any) error {
	return server.Invalid("invalid_list", fmt.Sprintf(format, args...))
}

// Read finds out what a text means. The error is about the whole text, and what is wrong with cells is in the Reading.
func Read(in Pasted) (*Reading, error) {
	text := strings.TrimPrefix(in.Text, "\ufeff")
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return nil, invalid("This is no text that can be read. Save the file as CSV with UTF-8.")
	}
	if in.Numbers != "" && in.Numbers != WithPoint && in.Numbers != WithComma || in.Days != "" && in.Days != DayFirst && in.Days != MonthFirst {
		return nil, invalid("Numbers are written with a point or a comma, and days with the day or the month first.")
	}
	found := &Reading{Separator: in.Separator, Numbers: in.Numbers, Days: in.Days, Rows: [][]*string{}, Problems: []Problem{}}
	if _, known := signs[in.Separator]; in.Separator == "" {
		found.Separator = separatorOf(text, in.IsFile)
	} else if !known {
		return nil, invalid("Cells are separated by tab, semicolon, comma or nothing.")
	}
	rows, unclosed := split(text, found.Separator)
	if unclosed > 0 {
		return nil, invalid("Row %d has a quote that does not end, or text behind one.", unclosed)
	}
	if len(rows) == 0 {
		return nil, invalid("Paste some cells first.")
	}
	width, err := widthOf(rows)
	if err != nil {
		return nil, err
	}
	names := make([]string, width)
	if found.Header = hasNames(rows, width, in.IsFile); in.Header != nil {
		found.Header = *in.Header
	}
	if found.Header {
		for i, cell := range rows[0].cells[:min(width, len(rows[0].cells))] {
			names[i] = nameOf(cell, names[:i])
		}
		rows = rows[1:]
	}
	switch {
	case len(rows) == 0:
		return nil, invalid("There is no row below the names of the columns.")
	case len(rows) > MaxRows:
		return nil, invalid("A list can have at most %d rows. This one has %d.", MaxRows, len(rows))
	case in.Columns != nil && len(in.Columns) != width:
		return nil, invalid("There are %d columns, and the names and types of %d.", width, len(in.Columns))
	}
	found.RowCount = len(rows)
	for i := range names {
		column := Column{Name: names[i]}
		if in.Columns != nil {
			column.Type = in.Columns[i].Type
			if name := strings.TrimSpace(in.Columns[i].Name); name != "" {
				column.Name = name
			}
		}
		if column.Name == "" {
			column.Name = fmt.Sprintf("column_%d", i+1)
		}
		if column.Type != "" && (parameters.ListColumn{Type: column.Type}).PostgreSQL() == "" {
			return nil, invalid("The type of the column %s must be text, integer, number, date, timestamp or boolean.", column.Name)
		}
		found.Columns = append(found.Columns, column)
	}
	if err := checkNames(found.Columns); err != nil {
		return nil, err
	}
	if err := found.fill(rows); err != nil {
		return nil, err
	}
	if in.Separator == "" && in.IsFile && found.Separator == Comma && isUnclear(text) {
		found.Separator = ""
		found.ProblemCount++
		found.Problems = append([]Problem{{Row: 1, Column: found.Columns[0].Name, Value: strings.TrimSpace(strings.SplitN(text, "\n", 2)[0]),
			Message: "can be one number or two cells. Choose what separates the cells"}}, found.Problems...)
	}
	return found, nil
}

// widthOf counts the columns. Those at the end without any text come from a selection that was too wide.
func widthOf(rows []row) (int, error) {
	width := 0
	for _, r := range rows {
		for i, cell := range r.cells {
			if !isEmpty(cell) {
				width = max(width, i+1)
			}
			if len(cell) > maxCellBytes {
				return 0, invalid("Row %d has a cell that is longer than %d bytes.", r.number, maxCellBytes)
			}
		}
	}
	if width > MaxColumns {
		return 0, invalid("A list can have at most %d columns. This one has %d.", MaxColumns, width)
	}
	return width, nil
}

// hasNames reports whether the first row seems to have names: each cell has a different text that is no value of another type.
// Pasted cells of one column that are all text have none, because losing the first one would be worse than having a name among
// them. Only if all others have a digit, such as postal codes, the first one is something else.
func hasNames(rows []row, width int, isFile bool) bool {
	first := rows[0].cells
	if len(rows) < 2 || len(first) < width {
		return false
	}
	seen, isWords := map[string]bool{}, true
	for _, cell := range first[:width] {
		cell = trim(cell)
		if cell == "" || seen[cell] || typeOf([]string{cell}, ways{}) != parameters.Text || leadingZero.MatchString(cell) || strings.IndexFunc(cell, unicode.IsLetter) < 0 {
			return false
		}
		_, isWord := words[strings.ToLower(cell)]
		seen[cell], isWords = true, isWords && isWord
	}
	// No can be the name of a column too, if something else is below.
	isWords = isWords && !slices.ContainsFunc(rows[1].cells, func(cell string) bool { return words[strings.ToLower(trim(cell))] == "" })
	if isWords {
		return false
	}
	if width > 1 || isFile {
		return true
	}
	rest := make([]string, len(rows)-1)
	for i, r := range rows[1:] {
		rest[i] = trim(r.cells[0])
	}
	hasDigit := func(text string) bool { return strings.ContainsAny(text, "0123456789") }
	return typeOf(rest, ways{}) != parameters.Text || !hasDigit(first[0]) && !slices.ContainsFunc(rest, func(text string) bool { return !hasDigit(text) })
}

// nameOf makes the name of a column of its first cell: on one line, as long as PostgreSQL allows, and with a number if another
// column has it. Names that a person chooses are refused instead.
func nameOf(cell string, others []string) string {
	name := strings.Join(strings.FieldsFunc(cell, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	name = strings.NewReplacer("'", "’", `\`, "/").Replace(name) // See parameters.ValidListColumn.
	cut := func(most int) string {
		short := name[:min(len(name), most)]
		for !utf8.ValidString(short) {
			short = short[:len(short)-1]
		}
		return short
	}
	free := cut(maxNameBytes)
	for n := 2; free != "" && slices.Contains(others, free); n++ {
		suffix := fmt.Sprintf("_%d", n)
		free = cut(maxNameBytes-len(suffix)) + suffix
	}
	return free
}

func checkNames(columns []Column) error {
	seen := map[string]bool{}
	for _, c := range columns {
		switch {
		case len(c.Name) > maxNameBytes:
			return invalid("The name of the column %s is too long. PostgreSQL allows %d bytes.", shorten(c.Name), maxNameBytes)
		case !parameters.ValidListColumn(c.Name):
			return invalid("The name of the column %s cannot have an apostrophe, a backslash or a line break.", shorten(c.Name))
		case seen[c.Name]:
			return invalid("Two columns are called %s. Give them different names.", c.Name)
		}
		seen[c.Name] = true
	}
	return nil
}

// fill finds out the types that nobody chose, and reads all cells.
func (f *Reading) fill(rows []row) error {
	texts := make([][]string, len(f.Columns)) // of the cells, trimmed
	for i := range f.Columns {
		texts[i] = make([]string, len(rows))
		for n, r := range rows {
			if i < len(r.cells) {
				texts[i][n] = trim(r.cells[i])
			}
		}
		if f.Columns[i].Type == "" {
			f.Columns[i].Type = typeOf(texts[i], ways{numbers: f.Numbers, days: f.Days})
		}
	}
	by := f.waysOf(texts)
	size := 0
	for i, c := range f.Columns {
		values := make([]*string, len(rows))
		for n, text := range texts[i] {
			if text == "" {
				continue
			}
			if c.Type == parameters.Text {
				text = rows[n].cells[i] // As it is, with its spaces.
			}
			value, problem := read(c.Type, text, by[i])
			if problem == "" {
				values[n] = &value
				continue
			}
			if f.ProblemCount++; f.ProblemCount <= mostProblems {
				f.Problems = append(f.Problems, Problem{Row: rows[n].number, Column: c.Name, Value: shorten(text), Message: problem})
			}
		}
		f.cells = append(f.cells, values)
		size += len(parameters.ListValues(values))
	}
	if size > maxBytes {
		return invalid("A list can have at most %d kB of values. This one has %d kB. Leave out rows or columns that you do not need.", maxBytes/1000, size/1000+1)
	}
	for n := range min(len(rows), sampleRows) {
		sample := make([]*string, len(f.Columns))
		for i := range f.Columns {
			sample[i] = f.cells[i][n]
		}
		f.Rows = append(f.Rows, sample)
	}
	return nil
}

// chosen is the way that somebody chose for a type, as evidence has it.
func (by ways) chosen(t parameters.Type) int {
	if isNumber(t) {
		return map[Numbers]int{WithPoint: 1, WithComma: 2}[by.numbers]
	}
	return map[Days]int{DayFirst: 1, MonthFirst: 2}[by.days]
}

// typeOf is the narrowest type that all values fit, and text in doubt.
func typeOf(texts []string, by ways) parameters.Type {
	texts = slices.DeleteFunc(slices.Clone(texts), func(text string) bool { return text == "" })
	if len(texts) == 0 {
		return parameters.Text
	}
	seen := map[string]bool{}
	isWords := !slices.ContainsFunc(texts, func(text string) bool {
		value, ok := readBoolean(text)
		seen[value] = true
		return !ok
	})
	if isWords && len(seen) == 2 { // NO alone can be Norway.
		return parameters.Boolean
	}
	for _, t := range []parameters.Type{parameters.Integer, parameters.Number, parameters.Date, parameters.Timestamp} {
		way, clear := evidence(t, texts)
		if chosen := by.chosen(t); chosen != 0 {
			way, clear = chosen, true
		}
		if !clear {
			continue
		}
		fits := true
		for _, text := range texts {
			first, second := both(t, text)
			value := first
			if way == 2 {
				value = second
			}
			if value == "" || t == parameters.Integer && (!fitsInteger(first) || !fitsInteger(second)) && (way == 0 || !fitsInteger(value)) {
				fits = false
				break
			}
		}
		if fits {
			return t
		}
	}
	return parameters.Text
}

// evidence tells in which way the texts are written: 1 or 2 if one of them has a meaning only there, and 0 if none does. It is
// not clear if two of them contradict each other.
func evidence(t parameters.Type, texts []string) (way int, clear bool) {
	for _, text := range texts {
		first, second := both(t, text)
		here := 0
		switch {
		case first != "" && second == "":
			here = 1
		case first == "" && second != "":
			here = 2
		default:
			continue
		}
		if way != 0 && way != here {
			return 0, false
		}
		way = here
	}
	return way, true
}

func isNumber(t parameters.Type) bool { return t == parameters.Integer || t == parameters.Number }
func isDay(t parameters.Type) bool    { return t == parameters.Date || t == parameters.Timestamp }

// waysOf decides how the columns are written: as somebody said, or as the values show that have only one meaning. It notes
// what is used, and whether it matters.
func (f *Reading) waysOf(texts [][]string) []ways {
	by := make([]ways, len(texts))
	decide := func(is func(parameters.Type) bool, chosen int) (used int, asks bool) {
		own, all := make([]int, len(texts)), map[int]bool{}
		for i, c := range f.Columns {
			if is(c.Type) {
				if own[i], _ = evidence(c.Type, texts[i]); own[i] != 0 {
					all[own[i]] = true
				}
				asks = asks || own[i] != 0 || slices.ContainsFunc(texts[i], func(text string) bool {
					first, second := both(c.Type, text)
					return first != second
				})
			}
		}
		if used = chosen; used == 0 && len(all) == 1 {
			for used = range all { //nolint:revive // It takes the only one.
			}
		}
		for i, c := range f.Columns {
			if !is(c.Type) {
				continue
			}
			by[i].contradicts = chosen == 0 && len(all) > 1
			way := used
			if way != 0 && isNumber(c.Type) {
				by[i].numbers = []Numbers{WithPoint, WithComma}[way-1]
			} else if way != 0 {
				by[i].days = []Days{DayFirst, MonthFirst}[way-1]
			}
		}
		return used, asks
	}
	used, asks := decide(isNumber, ways{numbers: f.Numbers}.chosen(parameters.Number))
	f.Numbers, f.AsksNumbers = map[int]Numbers{1: WithPoint, 2: WithComma}[used], asks
	used, asks = decide(isDay, ways{days: f.Days}.chosen(parameters.Date))
	f.Days, f.AsksDays = map[int]Days{1: DayFirst, 2: MonthFirst}[used], asks
	return by
}

// Err is why the reading cannot be saved, or nil. It does not have the value, because errors can get into logs.
func (f *Reading) Err() error {
	if f.ProblemCount == 0 {
		return nil
	}
	p := f.Problems[0]
	return invalid("%d values do not fit the type of their column, first the one in row %d of the column %s. Change the type, or correct the values.", f.ProblemCount, p.Row, p.Column)
}
