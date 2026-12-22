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

const maxCount = 100

// Template is SQL whose placeholders were replaced.
type Template struct {
	// SQL is what PostgreSQL gets.
	SQL string
	// Names are the parameters in the order of their numbers. The same name has the
	// same number everywhere, so PostgreSQL sees that both are equal, for example
	// in SELECT and GROUP BY.
	Names []string

	replaced []replacement
}

// replacement says where a placeholder was. All numbers count characters from 0.
type replacement struct {
	written    int // where it starts in the text of the user
	start, end int // in Template.SQL
	shift      int // what to subtract from positions after it
}

var placeholder = regexp.MustCompile(`^\{\{[ \t]*([A-Za-z_][A-Za-z0-9_]*)[ \t]*\}\}`)

// Parse finds the placeholders outside of strings, quoted identifiers, dollar
// quoting and comments, where PostgreSQL could not replace a parameter either.
//
// It assumes standard_conforming_strings, the default since 2010. Without it, it
// could take a string for longer or shorter than PostgreSQL does. That can only
// cause an error, because the values are bound in any case.
func Parse(sql string) (Template, error) {
	var (
		t       Template
		out     strings.Builder
		copied  int // bytes of sql that are in out
		written int // characters of sql that are in out
		length  int // characters in out
	)
	emit := func(text string) {
		out.WriteString(text)
		length += utf8.RuneCountInString(text)
	}
	for at := 0; at < len(sql); {
		if end := skipQuoted(sql, at); end > at {
			at = end
			continue
		}
		rest := sql[at:]
		if len(rest) > 1 && rest[0] == '$' && isDigit(rest[1]) {
			return Template{}, syntaxError(sql, at, "parameters are written {{name}}, not $1")
		}
		if !strings.HasPrefix(rest, "{{") {
			at++
			continue
		}
		match := placeholder.FindStringSubmatch(rest)
		if match == nil || len(match[1]) > maxNameLength {
			return Template{}, syntaxError(sql, at, "a parameter is written {{name}}, with a name of letters, digits and underscores")
		}
		number := slices.Index(t.Names, match[1])
		if number < 0 {
			if number = len(t.Names); number == maxCount {
				return Template{}, syntaxError(sql, at, fmt.Sprintf("there can be at most %d parameters", maxCount))
			}
			t.Names = append(t.Names, match[1])
		}

		emit(sql[copied:at])
		written += utf8.RuneCountInString(sql[copied:at])
		r := replacement{written: written, start: length}
		// The spaces keep it apart from what touches it: x{{a}}1 is not x$11.
		emit(" $" + strconv.Itoa(number+1) + " ")
		written += len(match[0])
		r.end, r.shift = length, length-written
		t.replaced = append(t.replaced, r)
		at += len(match[0])
		copied = at
	}
	emit(sql[copied:])
	t.SQL = out.String()
	return t, nil
}

// Position converts the position of an error in Template.SQL into one in the text
// of the user. Both count characters from 1, and 0 means unknown.
func (t Template) Position(position int) int {
	at, shift := position-1, 0
	for _, r := range t.replaced {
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
func (t Template) Message(message string) string {
	return number.ReplaceAllStringFunc(message, func(match string) string {
		n, err := strconv.Atoi(match[1:])
		if err != nil || n > len(t.Names) {
			return match
		}
		return "{{" + t.Names[n-1] + "}}"
	})
}

func syntaxError(sql string, at int, message string) error {
	line := 1 + strings.Count(sql[:at], "\n")
	return server.Invalid("invalid_placeholder", fmt.Sprintf("On line %d: %s.", line, message))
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
