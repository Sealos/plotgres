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

	sql    string
	places []place
}

// place is a placeholder in the SQL, in bytes.
type place struct {
	start, end int
	name       string
}

// The grammar is described in web/src/sql/parameterGrammar.ts. The web app and
// this package are tested with the same cases.
var placeholder = regexp.MustCompile(`^\{\{[ \t]*([A-Za-z_][A-Za-z0-9_]{0,62})[ \t]*\}\}`)

// Parse finds the placeholders outside of strings, quoted identifiers, dollar
// quoting and comments, where PostgreSQL could not replace a parameter either.
//
// It assumes standard_conforming_strings, the default since 2010. Without it, it
// could take a string for longer or shorter than PostgreSQL does. That can only
// cause an error, because the values are bound in any case.
func Parse(sql string) (Template, error) {
	t := Template{sql: sql}
	malformed, numbered := t.read()
	line := func(at int) int { return 1 + strings.Count(sql[:at], "\n") }
	invalid := func(at int, message string) (Template, error) {
		return Template{}, server.Invalid("invalid_placeholder", fmt.Sprintf("On line %d: %s.", line(at), message))
	}
	switch {
	case len(malformed) > 0:
		return invalid(malformed[0], "a parameter is written {{name}}, with a name of at most 63 letters, digits and underscores, and stands apart from words and numbers")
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

// read collects the placeholders, until there are too many. It returns where the malformed ones start, and
// where the first $1 is that the user wrote, or -1.
func (t *Template) read() (malformed []int, numbered int) {
	numbered = -1
	sql := t.sql
	for at := 0; at < len(sql); {
		if end := skipQuoted(sql, at); end > at {
			at = end
			continue
		}
		rest := sql[at:]
		if numbered < 0 && len(rest) > 1 && rest[0] == '$' && isDigit(rest[1]) {
			numbered = at
		}
		if !strings.HasPrefix(rest, "{{") {
			at++
			continue
		}
		match := placeholder.FindStringSubmatch(rest)
		if match == nil {
			malformed = append(malformed, at)
			at += len("{{")
			continue
		}
		end := at + len(match[0])
		if at > 0 && isWord(sql[at-1]) || end < len(sql) && isWord(sql[end]) {
			// $1 would become part of the word.
			malformed = append(malformed, at)
		} else {
			t.places = append(t.places, place{at, end, match[1]})
			if !slices.Contains(t.Names, match[1]) {
				t.Names = append(t.Names, match[1])
			}
			if len(t.places) > maxPlaces {
				return malformed, numbered
			}
		}
		at = end
	}
	return malformed, numbered
}

// checkSize limits the bytes that PostgreSQL gets for all places together.
func (t Template) checkSize(values Values) error {
	size := 0
	for _, p := range t.places {
		if value := values[p.name]; value != nil {
			size += len(*value)
		}
	}
	if size > maxBoundBytes {
		return server.Invalid("parameter_values_too_large", fmt.Sprintf(
			"The values of the parameters can have at most %d bytes together, counted once for each place that uses them. These have %d.", maxBoundBytes, size))
	}
	return nil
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

// replacement says where a placeholder was. All numbers count characters from 0.
type replacement struct {
	written    int // where it starts in the text of the user
	start, end int // in Statement.SQL
	shift      int // what to subtract from positions after it
}

// statement replaces the placeholders. With shared, all places with the same name
// have the same number.
func (t Template) statement(values Values, shared bool) Statement {
	var (
		s       Statement
		out     strings.Builder
		copied  int // bytes of the template that are in out
		written int // characters of the template that are in out
		length  int // characters in out
	)
	emit := func(text string) {
		out.WriteString(text)
		length += utf8.RuneCountInString(text)
	}
	for _, p := range t.places {
		before := t.sql[copied:p.start]
		emit(before)
		written += utf8.RuneCountInString(before)
		number := -1
		if shared {
			number = slices.Index(s.names, p.name)
		}
		if number < 0 {
			number = len(s.names)
			s.names = append(s.names, p.name)
			s.Values = append(s.Values, values[p.name])
		}
		r := replacement{written: written, start: length}
		emit("$" + strconv.Itoa(number+1))
		written += p.end - p.start // It has only ASCII characters.
		r.end, r.shift = length, length-written
		s.replaced = append(s.replaced, r)
		copied = p.end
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
		if err != nil || n > len(s.names) {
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

// Ways returns the SQL of the statements that Bind gives, for work that needs no values. It must have all that any values
// can give: whatever is left out here looks as if the query did not read it.
func (t Template) Ways() []string {
	ways := []string{t.statement(nil, false).SQL}
	if len(t.places) > len(t.Names) {
		ways = append(ways, t.statement(nil, true).SQL)
	}
	return ways
}
