package query

import "strings"

// isCopy reports whether PostgreSQL would take the SQL for a COPY. It can run a program
// or write a file before its answer shows what it is, so it must not reach the server.
//
// This is exact, although Plotgres does not judge other SQL by its text. In PostgreSQL's
// grammar COPY is only ever the first word of a statement, and what can stand before it
// are spaces, comments and the semicolons of empty statements. A statement that comes
// after another one is refused by the server. Code in a DO block or a function can still
// contain COPY: only the privileges of the role decide about that.
func isCopy(sql string) bool {
	for {
		sql = strings.TrimLeft(sql, " \t\n\r\f\v;")
		switch {
		case strings.HasPrefix(sql, "--"):
			end := strings.IndexAny(sql, "\n\r")
			if end < 0 {
				return false
			}
			sql = sql[end:]
		case strings.HasPrefix(sql, "/*"):
			sql = sql[commentLength(sql):]
		default:
			const word = "copy"
			return len(sql) >= len(word) && strings.EqualFold(sql[:len(word)], word) &&
				(len(sql) == len(word) || !continuesWord(sql[len(word)]))
		}
	}
}

// commentLength is the length of the comment that sql starts with. Comments can contain
// others. One that does not end goes on to the end.
func commentLength(sql string) int {
	depth := 0
	for at := 0; at < len(sql); {
		switch {
		case strings.HasPrefix(sql[at:], "/*"):
			depth++
			at += 2
		case strings.HasPrefix(sql[at:], "*/"):
			depth--
			at += 2
			if depth == 0 {
				return at
			}
		default:
			at++
		}
	}
	return len(sql)
}

// continuesWord reports whether PostgreSQL would take c for a part of the same word.
func continuesWord(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c|0x20 >= 'a' && c|0x20 <= 'z' || c >= 0x80
}
