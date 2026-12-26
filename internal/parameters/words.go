package parameters

import "strings"

// WithoutEnd returns a query without the semicolons, comments and spaces after it, so that it can be a part of another
// one. It changes nothing before them.
func WithoutEnd(sql string) string {
	end := 0
	for at := 0; at < len(sql); {
		rest, next := sql[at:], max(at+1, skipQuoted(sql, at))
		if !strings.HasPrefix(rest, "--") && !strings.HasPrefix(rest, "/*") && !strings.ContainsRune("; \t\n\r\f\v", rune(rest[0])) {
			end = next
		}
		at = next
	}
	return sql[:end]
}

// Words returns the parts of a query that are inside of no parentheses, without comments: names and numbers,
// quoted names with their quotes, placeholders, and any other character by itself. Parentheses with what is in them are
// "()", and a string is "'". It tells what the end of a query belongs to, and is no parser.
func Words(sql string) []string { return words(sql, false) }

// AllWords is the same with what is in the parentheses, one after the other.
func AllWords(sql string) []string { return words(sql, true) }

func words(sql string, inside bool) []string {
	var found []string
	depth := 0
	add := func(word string) {
		if inside || depth == 0 {
			found = append(found, word)
		}
	}
	for at := 0; at < len(sql); {
		rest := sql[at:]
		end := skipQuoted(sql, at)
		switch c := rest[0]; {
		case strings.HasPrefix(rest, "--"), strings.HasPrefix(rest, "/*"):
			at = end
		case end > at:
			word := sql[at:end]
			if strings.HasSuffix(word, "'") || c == '$' {
				word = "'"
			}
			add(word)
			at = end
		case isDigit(c):
			length := 1
			for length < len(rest) && (isDigit(rest[length]) || rest[length] == '.' || isNameStart(rest[length])) {
				length++
			}
			add(rest[:length])
			at += length
		case c == '(':
			add("()")
			depth++
			at++
		case c == ')':
			depth = max(0, depth-1)
			at++
		case strings.HasPrefix(rest, "{{") && placeholder.MatchString(rest):
			word := placeholder.FindString(rest)
			add(word)
			at += len(word)
		default:
			if !strings.ContainsRune(" \t\n\r\f\v", rune(c)) {
				add(rest[:1])
			}
			at++
		}
	}
	return found
}
