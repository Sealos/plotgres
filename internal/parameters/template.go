// Package parameters lets SQL have named, typed inputs. They are written
// {{name}} and become the $1, $2 of a prepared statement, so a value is always
// bound by the server and never becomes part of the SQL.
package parameters

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Sealos/plotgres/internal/server"
)

// One value is sent once for each place that uses it, so the places and what they
// add up to are limited, not only the parameters.
const (
	maxCount        = 100
	maxPlaces       = 1000
	maxBoundBytes   = 1_000_000
	maxDefaultBytes = 50_000 // of all parameters, because a dashboard shows those of 100 questions
)

// Template is SQL with placeholders.
type Template struct {
	// Names are the parameters in the order of their first appearance.
	Names []string
	// ListNames are the same for the lists that it reads, see List.
	ListNames []string

	sql    string
	places []place
	parts  []optionalPart
	lists  Lists
}

// place is a placeholder in the SQL, in bytes.
type place struct {
	start, end int
	name       string
	// side is start or end for a bound of a period, or empty for a whole value.
	side string
	// isListed is whether it is one of the values in the parentheses of IN.
	isListed bool
	// isList is whether name is that of a list, which is read like a table.
	isList bool
}

// key names what comes there. A period has two of them.
func (p place) key() string {
	if p.side == "" {
		return p.name
	}
	return p.name + "." + p.side
}

// optionalPart is [[ … ]] in the SQL, in bytes and with the brackets. It is left out while one
// of its parameters has no value.
type optionalPart struct {
	start, end int
	names      []string
}

// mistake is something that the grammar refuses.
type mistake struct {
	at      int
	message string
}

const (
	malformedPlaceholder = "a parameter is written {{name}}, or {{name.start}} and {{name.end}} for a period, with a name of at most 63 letters, digits and underscores, and stands apart from words and numbers"
	nestedPart           = "an optional part [[ … ]] cannot be inside of another one"
	partInBrackets       = "an optional part [[ … ]] cannot be inside of other brackets, such as those of an array"
	unclosedPart         = "this optional part is not closed, it is written [[ … ]]"
	partWithoutParameter = "an optional part [[ … ]] needs a parameter that decides whether it is there"
	malformedList        = "a list is written {{list:name}}, with its name as it is under Lists, and stands apart from words and numbers"
	listAsValue          = "a list is read like a table, so write IN (SELECT column FROM {{list:name}})"
)

// The grammar is described in web/src/sql/parameterGrammar.ts. The web app and
// this package are tested with the same cases.
var placeholder = regexp.MustCompile(`^\{\{[ \t]*([A-Za-z_][A-Za-z0-9_]{0,62})(?:\.(start|end))?[ \t]*\}\}`)
var listPlaceholder = regexp.MustCompile(`^\{\{[ \t]*list:[ \t]*([A-Za-z_][A-Za-z0-9_]{0,62})[ \t]*\}\}`)
var listStart = regexp.MustCompile(`^\{\{[ \t]*list:`)

// Parse finds the placeholders outside of strings, quoted identifiers, dollar
// quoting and comments, where PostgreSQL could not replace a parameter either.
//
// It assumes standard_conforming_strings, the default since 2011. Without it, it
// would take a string for longer or shorter than PostgreSQL does, and put a list into
// the middle of a string or a comment. So the package query turns it on for each
// transaction, whatever the server or the role says, and so does everything else
// that lets PostgreSQL parse such SQL.
func Parse(sql string) (Template, error) {
	t := Template{sql: sql}
	mistakes, numbered := t.read()
	line := func(at int) int { return 1 + strings.Count(sql[:at], "\n") }
	invalid := func(at int, message string) (Template, error) {
		return Template{}, server.Invalid("invalid_placeholder", fmt.Sprintf("On line %d: %s.", line(at), message))
	}
	switch {
	case len(mistakes) > 0:
		return invalid(mistakes[0].at, mistakes[0].message)
	case numbered >= 0:
		// It would take the value of another parameter.
		return invalid(numbered, "parameters are written {{name}}, not $1")
	case len(t.Names) > maxCount:
		return Template{}, server.Invalid("invalid_placeholder", fmt.Sprintf("There can be at most %d parameters.", maxCount))
	case len(t.places) > maxPlaces:
		return Template{}, server.Invalid("invalid_placeholder", fmt.Sprintf("The SQL can use parameters in at most %d places.", maxPlaces))
	}
	return t, nil
}

// read collects the placeholders and the optional parts, until there are too many. It returns the
// mistakes in their order, and where the first $1 is that the user wrote, or -1.
func (t *Template) read() (mistakes []mistake, numbered int) {
	numbered = -1
	sql := t.sql
	var (
		brackets   int           // that are open, not counting those of an optional part
		afterArray bool          // whether ARRAY comes right before
		part       *optionalPart // the one that is open
		used       bool          // whether it has a placeholder, also a malformed one
		before     string        // what comes right before: a word in lower case, or one sign
		inList     []bool        // for each open parenthesis, whether it has the values of IN
	)
	for at := 0; at < len(sql); {
		if end := skipQuoted(sql, at); end > at {
			if !isComment(sql[at:]) {
				word := strings.ToLower(sql[at:min(end, at+maxNameLength)])
				if before == "(" && slices.Contains([]string{"select", "with", "values", "table"}, word) {
					inList[len(inList)-1] = false // It has a query.
				}
				afterArray, before = word == "array", word
			}
			at = end
			continue
		}
		rest := sql[at:]
		if strings.IndexByte(" \t\n\r\f\v", rest[0]) >= 0 {
			at++
			continue
		}
		followsArray, follows := afterArray, before
		afterArray, before = false, rest[:1]
		if numbered < 0 && len(rest) > 1 && rest[0] == '$' && isDigit(rest[1]) {
			numbered = at
		}
		switch {
		case strings.HasPrefix(rest, "[[") && brackets == 0 && !followsArray:
			if part != nil {
				mistakes = append(mistakes, mistake{at, nestedPart})
			} else {
				part, used = &optionalPart{start: at}, false
			}
			at += len("[[")
			continue
		case rest[0] == '[':
			if strings.HasPrefix(rest, "[[") && !followsArray && follows != "[" && follows != "," {
				mistakes = append(mistakes, mistake{at, partInBrackets})
			}
			brackets++
		case rest[0] == '(':
			inList = append(inList, follows == "in")
		case rest[0] == ')' && len(inList) > 0:
			inList = inList[:len(inList)-1]
		case rest[0] == ']' && brackets > 0:
			brackets--
		case part != nil && strings.HasPrefix(rest, "]]"):
			at += len("]]")
			if part.end = at; used {
				t.parts = append(t.parts, *part)
			} else {
				mistakes = append(mistakes, mistake{part.start, partWithoutParameter})
			}
			part = nil
			continue
		}
		if !strings.HasPrefix(rest, "{{") {
			at++
			continue
		}
		if listStart.MatchString(rest) {
			var wrong string
			at, wrong = t.readList(at, len(inList) > 0 && inList[len(inList)-1])
			if wrong != "" {
				mistakes = append(mistakes, mistake{at, wrong})
				at += max(len("{{"), len(listPlaceholder.FindString(rest)))
			}
			if len(t.places) > maxPlaces {
				return mistakes, numbered
			}
			continue
		}
		used = true
		match := placeholder.FindStringSubmatch(rest)
		if match == nil {
			mistakes = append(mistakes, mistake{at, malformedPlaceholder})
			at += len("{{")
			continue
		}
		end := at + len(match[0])
		if at > 0 && isWord(sql[at-1]) || end < len(sql) && isWord(sql[end]) {
			// $1 would become part of the word.
			mistakes = append(mistakes, mistake{at, malformedPlaceholder})
		} else {
			t.places = append(t.places, place{start: at, end: end, name: match[1], side: match[2], isListed: len(inList) > 0 && inList[len(inList)-1]})
			if !slices.Contains(t.Names, match[1]) {
				t.Names = append(t.Names, match[1])
			}
			if part != nil && !slices.Contains(part.names, match[1]) {
				part.names = append(part.names, match[1])
			}
			if len(t.places) > maxPlaces {
				return mistakes, numbered
			}
		}
		at = end
	}
	if part != nil {
		mistakes = append(mistakes, mistake{part.start, unclosedPart})
	}
	slices.SortStableFunc(mistakes, func(a, b mistake) int { return a.at - b.at })
	return mistakes, numbered
}

// readList reads the list at this place, and returns where it ends. If it is wrong, it returns the place itself and why.
func (t *Template) readList(at int, isValue bool) (end int, wrong string) {
	match := listPlaceholder.FindStringSubmatch(t.sql[at:])
	if match == nil {
		return at, malformedList
	}
	end = at + len(match[0])
	switch {
	case at > 0 && isWord(t.sql[at-1]) || end < len(t.sql) && isWord(t.sql[end]):
		return at, malformedList
	case isValue:
		return at, listAsValue
	}
	t.places = append(t.places, place{start: at, end: end, name: match[1], isList: true})
	if !slices.Contains(t.ListNames, match[1]) {
		t.ListNames = append(t.ListNames, match[1])
	}
	return end, ""
}

func isComment(text string) bool {
	return strings.HasPrefix(text, "--") || strings.HasPrefix(text, "/*")
}

// Shape writes the SQL so that two texts are the same if they differ only in comments, in how they are laid out, and in what
// the parameters are called. nameOf says what to call each. Spaces count where there are some in one text and none in the other.
func (t Template) Shape(nameOf func(name string) string) string {
	var b strings.Builder
	places, isApart := t.places, false
	write := func(text string) {
		if isApart && b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(text)
		isApart = false
	}
	for at := 0; at < len(t.sql); {
		if len(places) > 0 && places[0].start == at {
			p := places[0]
			if p.isList {
				write("{{list:" + p.name + "}}")
			} else {
				write("{{" + nameOf(p.name) + "}}" + p.side)
			}
			at, places = p.end, places[1:]
			continue
		}
		end := skipQuoted(t.sql, at)
		switch {
		case end > at && isComment(t.sql[at:]), strings.IndexByte(" \t\n\r\f\v", t.sql[at]) >= 0:
			isApart, end = true, max(end, at+1)
		case end > at:
			write(t.sql[at:end])
		default:
			end = at + 1
			write(t.sql[at:end])
		}
		at = end
	}
	return b.String()
}

// checkSize limits the bytes that PostgreSQL gets for all places together.
func (t Template) checkSize(values bound) error {
	size := t.lists.bytes(t.ListNames) // Each is sent once, however many places read it.
	for _, p := range t.places {
		if value := values[p.key()]; value != nil && !p.isList {
			size += len(*value)
		}
	}
	if size > maxBoundBytes {
		return errTooLarge(size)
	}
	return nil
}

func errTooLarge(size int) error {
	return server.Invalid("parameter_values_too_large", fmt.Sprintf(
		"The values of the parameters and the lists can have at most %d bytes together, counted once for each place that uses a parameter. These have %d.", maxBoundBytes, size))
}

func isWord(c byte) bool { return isNameStart(c) || isDigit(c) || c == '$' }

// Statement is SQL for PostgreSQL with the values of $1, $2 and so on. It can come
// from a template or from elsewhere. Then its positions and messages are left as
// they are.
type Statement struct {
	SQL    string
	Values []*string
	// TellsGaps is that of builder.Statement: the last column is not for people.
	TellsGaps bool

	names    []string // of the values
	replaced []replacement
}

// replacement says where a placeholder or an optional part was. All numbers count characters from 0.
type replacement struct {
	written    int // where it starts in the text of the user
	start, end int // in Statement.SQL
	shift      int // what to subtract from positions after it
}

// edit is a piece of the template that the statement has in another form.
type edit struct {
	start, end int
	// key is that of the place whose number comes there. Without one, it is text.
	key, text string
	// list is the one that is read there, or nil.
	list *List
}

// edits returns the changes that make a statement, in their order. The brackets of an optional
// part become spaces, so that what is around them stays apart. One that is left out becomes a space.
func (t Template) edits(values bound) []edit {
	edits, places := make([]edit, 0, len(t.places)+2*len(t.parts)), t.places
	until := func(end int) {
		for len(places) > 0 && places[0].start < end {
			edits = append(edits, t.editOf(places[0]))
			places = places[1:]
		}
	}
	for _, part := range t.parts {
		until(part.start)
		if slices.ContainsFunc(part.names, func(name string) bool { return values[name] == nil }) {
			for len(places) > 0 && places[0].start < part.end {
				places = places[1:]
			}
			edits = append(edits, edit{start: part.start, end: part.end, text: " "})
			continue
		}
		edits = append(edits, edit{start: part.start, end: part.start + 2, text: "  "})
		until(part.end)
		edits = append(edits, edit{start: part.end - 2, end: part.end, text: "  "})
	}
	until(len(t.sql))
	return edits
}

func (t Template) editOf(p place) edit {
	e := edit{start: p.start, end: p.end}
	if !p.isList {
		e.key = p.key()
	} else if list, known := t.lists[p.name]; known && list.isSafe() {
		e.list = &list
	} else { // It stays, for what does not run. PostgreSQL would refuse it.
		e.text = t.sql[p.start:p.end]
	}
	return e
}

// statement replaces the placeholders and the optional parts. values also has the bounds of the
// periods, see bind. With shared, all places with the
// same name have the same number.
func (t Template) statement(values bound, shared bool) Statement {
	return t.write(Statement{}, values, shared)
}

// write is statement, with values that come first.
func (t Template) write(s Statement, values bound, shared bool) Statement {
	var (
		lists   = map[string]string{} // that are written already, because all places of one share their values
		out     strings.Builder
		copied  int // bytes of the template that are in out
		written int // characters of the template that are in out
		length  int // characters in out
	)
	emit := func(text string) {
		out.WriteString(text)
		length += utf8.RuneCountInString(text)
	}
	for _, e := range t.edits(values) {
		before := t.sql[copied:e.start]
		emit(before)
		written += utf8.RuneCountInString(before)
		r := replacement{written: written, start: length}
		if e.list != nil {
			if lists[e.list.Name] == "" {
				lists[e.list.Name] = e.list.relation(len(s.Values))
				for i := range e.list.Columns {
					s.names, s.Values = append(s.names, "list:"+e.list.Name), append(s.Values, e.list.value(i))
				}
			}
			emit(lists[e.list.Name])
		} else if e.key == "" {
			emit(e.text)
		} else {
			number := -1
			if shared {
				number = slices.Index(s.names, e.key)
			}
			if number < 0 {
				number = len(s.names)
				s.names = append(s.names, e.key)
				s.Values = append(s.Values, values[e.key])
			}
			emit("$" + strconv.Itoa(number+1))
		}
		written += utf8.RuneCountInString(t.sql[e.start:e.end])
		r.end, r.shift = length, length-written
		s.replaced = append(s.replaced, r)
		copied = e.end
	}
	emit(t.sql[copied:])
	s.SQL = out.String()
	return s
}

// Position converts the position of an error in Statement.SQL into one in the text
// of the user. Both count characters from 1, and 0 means unknown.
func (s Statement) Position(position int) int {
	at, shift := position-1, 0
	for _, r := range s.replaced {
		if at < r.start {
			break
		}
		if at < r.end {
			return r.written + 1
		}
		shift = r.shift
	}
	return position - shift
}

var number = regexp.MustCompile(`\$[1-9][0-9]*`)

// Message replaces the numbers of parameters in an error of PostgreSQL with their
// names.
func (s Statement) Message(message string) string {
	return number.ReplaceAllStringFunc(message, func(match string) string {
		n, err := strconv.Atoi(match[1:])
		if err != nil || n > len(s.names) || s.names[n-1] == "" {
			return match
		}
		return "{{" + s.names[n-1] + "}}"
	})
}

// skipQuoted returns the end of the comment, string, identifier or number that
// starts at this place, or the place itself if none does. What is not terminated
// goes on to the end.
func skipQuoted(sql string, at int) int {
	rest := sql[at:]
	switch c := rest[0]; {
	case strings.HasPrefix(rest, "--"):
		return at + lineLength(rest)
	case strings.HasPrefix(rest, "/*"):
		return at + commentLength(rest)
	case c == '\'' || c == '"':
		return at + quotedLength(rest, false)
	case c == '$':
		return at + dollarQuotedLength(rest)
	case isNameStart(c):
		n := 1
		for n < len(rest) && (isNameStart(rest[n]) || isDigit(rest[n]) || rest[n] == '$') {
			n++
		}
		if (rest[:n] == "e" || rest[:n] == "E") && n < len(rest) && rest[n] == '\'' {
			return at + n + escapeStringLength(rest[n:])
		}
		return at + n
	}
	return at
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// isNameStart accepts every byte of a character outside ASCII, as PostgreSQL does.
func isNameStart(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c >= utf8.RuneSelf
}

func lineLength(text string) int {
	if end := strings.IndexAny(text, "\r\n"); end >= 0 {
		return end
	}
	return len(text)
}

// commentLength covers comments inside comments, which SQL allows.
func commentLength(text string) int {
	depth := 0
	for i := 0; i < len(text)-1; i++ {
		switch text[i : i+2] {
		case "/*":
			depth++
			i++
		case "*/":
			depth--
			i++
			if depth == 0 {
				return i + 1
			}
		}
	}
	return len(text)
}

// quotedLength is the length of what starts with a quote, in which that quote is
// doubled or, with escapes, follows a backslash.
func quotedLength(text string, escapes bool) int {
	quote := text[0]
	for i := 1; i < len(text); i++ {
		switch {
		case escapes && text[i] == '\\':
			i++
		case text[i] == quote:
			if i+1 == len(text) || text[i+1] != quote {
				return i + 1
			}
			i++
		}
	}
	return len(text)
}

// escapeStringLength also covers the parts that continue the string on another
// line, because backslashes are escapes there too.
func escapeStringLength(text string) int {
	end := quotedLength(text, true)
	for next := end; next < len(text); {
		switch c := text[next]; {
		case c == '\'' && strings.ContainsAny(text[end:next], "\r\n"):
			end = next + quotedLength(text[next:], true)
			next = end
		case strings.HasPrefix(text[next:], "--"):
			next += lineLength(text[next:])
		case strings.ContainsRune(" \t\n\r\f\v", rune(c)):
			next++
		default:
			return end
		}
	}
	return end
}

var dollarTag = regexp.MustCompile(`^\$(?:[A-Za-z_\x{80}-\x{10ffff}][A-Za-z0-9_\x{80}-\x{10ffff}]*)?\$`)

func dollarQuotedLength(text string) int {
	tag := dollarTag.FindString(text)
	if tag == "" {
		return 0
	}
	if end := strings.Index(text[len(tag):], tag); end >= 0 {
		return end + 2*len(tag)
	}
	return len(text)
}
