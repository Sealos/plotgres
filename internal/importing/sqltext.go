package importing

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Sealos/plotgres/internal/parameters"
)

// pieceKind says what a piece of SQL is.
type pieceKind int

const (
	code pieceKind = iota
	tag
	// quoted is a string of SQL with tags in it.
	quoted
	open
	closing
)

// piece is a part of SQL in which a product puts values.
type piece struct {
	kind pieceKind
	// text is that of code, or what is between the braces of a tag.
	text string
	// parts are the code and the tags in a quoted one, without its quotes. escaped is whether it began with E.
	parts   []piece
	escaped bool
}

var errTagInName = errors.New("it puts a value into a name in quotes, or into a text between dollar signs")

// split finds the tags {{ … }} of a query. With optional, it also finds [[ and ]]. Those in comments stay where they are,
// because they mean nothing there.
func split(sql string, optional bool) ([]piece, error) {
	var (
		pieces []piece
		plain  strings.Builder
	)
	flush := func() {
		if plain.Len() > 0 {
			pieces = append(pieces, piece{kind: code, text: plain.String()})
			plain.Reset()
		}
	}
	for at := 0; at < len(sql); {
		rest := sql[at:]
		switch {
		case strings.HasPrefix(rest, "--"), strings.HasPrefix(rest, "/*"):
			end := commentEnd(rest)
			plain.WriteString(rest[:end])
			at += end
		case strings.HasPrefix(rest, "{{"):
			text, length := readTag(rest)
			if length == 0 {
				return nil, errors.New("it has {{ without }}")
			}
			flush()
			pieces = append(pieces, piece{kind: tag, text: text})
			at += length
		case optional && strings.HasPrefix(rest, "[["), optional && strings.HasPrefix(rest, "]]"):
			flush()
			kind := open
			if rest[0] == ']' {
				kind = closing
			}
			pieces = append(pieces, piece{kind: kind, text: rest[:2]})
			at += 2
		case rest[0] == '\'':
			before := plain.String()
			escaped := len(before) > 0 && (before[len(before)-1] == 'E' || before[len(before)-1] == 'e') && (len(before) == 1 || !isNameByte(before[len(before)-2]))
			parts, length := readQuoted(rest, escaped)
			if !slices.ContainsFunc(parts, func(p piece) bool { return p.kind == tag }) {
				plain.WriteString(rest[:length])
				at += length
				continue
			}
			if escaped {
				plain.Reset()
				plain.WriteString(before[:len(before)-1])
			}
			flush()
			pieces = append(pieces, piece{kind: quoted, parts: parts, escaped: escaped})
			at += length
		case rest[0] == '"':
			end := strings.IndexByte(rest[1:], '"') + 2
			if end < 2 {
				end = len(rest)
			}
			if strings.Contains(rest[:end], "{{") {
				return nil, errTagInName
			}
			plain.WriteString(rest[:end])
			at += end
		case rest[0] == '$':
			end := dollarEnd(rest)
			if strings.Contains(rest[:end], "{{") {
				return nil, errTagInName
			}
			plain.WriteString(rest[:end])
			at += end
		default:
			plain.WriteByte(rest[0])
			at++
		}
	}
	flush()
	return pieces, nil
}

func isNameByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// commentEnd is where a comment ends. PostgreSQL has comments inside of comments.
func commentEnd(text string) int {
	if text[0] == '-' {
		if end := strings.IndexByte(text, '\n'); end >= 0 {
			return end
		}
		return len(text)
	}
	depth := 0
	for i := 0; i+1 < len(text); i++ {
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

var dollarQuote = regexp.MustCompile(`^\$([A-Za-z_][A-Za-z0-9_]*)?\$`)

func dollarEnd(text string) int {
	mark := dollarQuote.FindString(text)
	if mark == "" {
		return 1
	}
	if end := strings.Index(text[len(mark):], mark); end >= 0 {
		return end + 2*len(mark)
	}
	return len(text)
}

// readTag returns what is between the braces, of which there can be three.
func readTag(text string) (inner string, length int) {
	begin, end := "{{", "}}"
	if strings.HasPrefix(text, "{{{") {
		begin, end = "{{{", "}}}"
	}
	at := strings.Index(text, end)
	if at < 0 {
		return "", 0
	}
	return strings.TrimSpace(text[len(begin):at]), at + len(end)
}

// readQuoted reads a string of SQL. The code in it stays as it is written, with doubled quotes.
func readQuoted(text string, escaped bool) (parts []piece, length int) {
	begin := 1
	add := func(end int) {
		if end > begin {
			parts = append(parts, piece{kind: code, text: text[begin:end]})
		}
	}
	for at := 1; at < len(text); {
		switch {
		case escaped && text[at] == '\\':
			at += 2
		case strings.HasPrefix(text[at:], "{{"):
			inner, n := readTag(text[at:])
			if n == 0 {
				at++
				continue
			}
			add(at)
			parts = append(parts, piece{kind: tag, text: inner})
			at += n
			begin = at
		case strings.HasPrefix(text[at:], "''"):
			at += 2
		case text[at] == '\'':
			add(at)
			return parts, at + 1
		default:
			at++
		}
	}
	add(len(text))
	return parts, len(text)
}

// typedLiteral is a type right before a string, as in DATE '2026-01-31'. That works only with a string.
var typedLiteral = regexp.MustCompile(`(?i)(^|[^\w".])(date|time|timestamp|timestamptz|interval|numeric|integer|int|bigint|text|uuid|boolean|bool|jsonb?|(?:time|timestamp)\s+with(?:out)?\s+time\s+zone)\s*$`)

// appendValue adds an expression in the place of a string. A type before it becomes a cast.
func appendValue(out *strings.Builder, expression string) {
	written := out.String()
	at := typedLiteral.FindStringSubmatchIndex(written[max(0, len(written)-60):])
	if at == nil {
		out.WriteString(expression)
		return
	}
	first := max(0, len(written)-60)
	kind := written[first+at[4] : first+at[5]]
	out.Reset()
	out.WriteString(written[:first+at[4]])
	out.WriteString("CAST(" + expression + " AS " + strings.ToLower(kind) + ")")
}

// join makes an expression of a string with values in it. expressionOf returns that of a tag.
func (p piece) join(expressionOf func(text string) (string, error)) (string, error) {
	prefix := "'"
	if p.escaped {
		prefix = "E'"
	}
	parts := make([]string, len(p.parts))
	for i, part := range p.parts {
		if part.kind == code {
			parts[i] = prefix + part.text + "'"
			continue
		}
		expression, err := expressionOf(part.text)
		if err != nil {
			return "", err
		}
		parts[i] = expression
	}
	if len(parts) == 1 {
		return parts[0], nil
	}
	return "(" + strings.Join(parts, " || ") + ")", nil
}

var (
	notInName   = regexp.MustCompile(`[^A-Za-z0-9_]+`)
	severalOnes = regexp.MustCompile(`;\s*[^\s;-]`)
)

// names gives parameters and filters names that Plotgres accepts, each only once.
type names struct {
	given map[string]string // by the name there
	taken map[string]bool   // in lower case
}

func newNames() *names { return &names{map[string]string{}, map[string]bool{}} }

// of returns the same name for the same original.
func (n *names) of(original string) string {
	if name, ok := n.given[original]; ok {
		return name
	}
	name := n.fresh(original)
	n.given[original] = name
	return name
}

// as decides of which name the one for an original is made.
func (n *names) as(original, wanted string) {
	if _, ok := n.given[original]; !ok {
		n.given[original] = n.fresh(wanted)
	}
}

// fresh returns a name that nothing has yet.
func (n *names) fresh(original string) string {
	name := strings.Trim(notInName.ReplaceAllString(original, "_"), "_")
	if name == "" {
		name = "value"
	}
	if name[0] >= '0' && name[0] <= '9' {
		name = "_" + name
	}
	name = name[:min(len(name), 60)]
	unique := name
	for i := 2; n.taken[strings.ToLower(unique)]; i++ {
		unique = name[:min(len(name), 56)] + "_" + strconv.Itoa(i)
	}
	n.taken[strings.ToLower(unique)] = true
	return unique
}

func placeholder(name string) string { return "{{" + name + "}}" }

// useArrays writes IN (…) as a comparison with an array, for parameters that can have several values.
func useArrays(sql string, declared []parameters.Parameter) string {
	for _, p := range declared {
		if !p.Multiple {
			continue
		}
		in := regexp.MustCompile(`(?i)\b(not\s+)?in\s*\(\s*\{\{` + regexp.QuoteMeta(p.Name) + `\}\}\s*\)`)
		sql = in.ReplaceAllStringFunc(sql, func(match string) string {
			if strings.EqualFold(match[:3], "not") {
				return "<> ALL(" + placeholder(p.Name) + ")"
			}
			return "= ANY(" + placeholder(p.Name) + ")"
		})
	}
	return sql
}

// keepUsed leaves out the parameters that only comments have. No filter can act on them.
func (q *foundQuestion) keepUsed() {
	if template, err := parameters.Parse(q.SQL); err == nil {
		q.Parameters = template.Used(q.Parameters)
	}
}

// isAfterOrder reports whether the SQL ends where a number would be the place of a column: right after ORDER BY or GROUP BY,
// or after a comma in what follows them. It reads the SQL once, because that comes from elsewhere and can be long.
func isAfterOrder(sql string) bool {
	sql = withoutTexts(sql)
	var (
		outer    []bool // what ordered was outside of each parenthesis that is open
		ordered  bool   // whether this is a part of ORDER BY or GROUP BY
		previous string // the last word in lower case, or the last sign
	)
	for at := 0; at < len(sql); {
		end := at + 1
		for isNameByte(sql[at]) && end < len(sql) && isNameByte(sql[end]) {
			end++
		}
		word := sql[at:end]
		at = end
		switch {
		case strings.TrimSpace(word) == "":
			continue
		case word == "(":
			outer, ordered = append(outer, ordered), false
		case word == ")" && len(outer) > 0:
			ordered, outer = outer[len(outer)-1], outer[:len(outer)-1]
		case len(word) > 1 && len(word) < 10:
			switch word = strings.ToLower(word); word {
			case "by":
				ordered = previous == "order" || previous == "group"
			case "select", "having", "limit", "offset", "union", "intersect", "except":
				ordered = false
			}
		}
		previous = word
	}
	return ordered && (previous == "by" || previous == ",")
}

var errOrder = errors.New("a value decides by which column the rows are ordered or grouped. Plotgres gives PostgreSQL only values")

// checkStatements notes SQL with several statements. Only one can run.
func (q *foundQuestion) checkStatements() {
	pieces, err := split(q.SQL, false)
	if err != nil {
		return
	}
	var plain strings.Builder
	for _, p := range pieces {
		if p.kind == code {
			plain.WriteString(withoutTexts(p.text))
		} else {
			plain.WriteByte('x')
		}
	}
	if severalOnes.MatchString(plain.String()) {
		q.approximate("The SQL has several statements, and Plotgres runs only one.", "Open the question and keep the statement that gives the result.")
	}
}

// withoutTexts leaves out comments and what is in quotes.
func withoutTexts(sql string) string {
	var out strings.Builder
	for at := 0; at < len(sql); {
		rest, end := sql[at:], 0
		switch {
		case strings.HasPrefix(rest, "--"), strings.HasPrefix(rest, "/*"):
			end = commentEnd(rest)
			at += end
			continue
		case rest[0] == '\'':
			_, end = readQuoted(rest, false)
		case rest[0] == '"':
			if end = strings.IndexByte(rest[1:], '"') + 2; end < 2 {
				end = len(rest)
			}
		case rest[0] == '$':
			if end = dollarEnd(rest); end == 1 {
				end = 0
			}
		}
		if end > 0 {
			out.WriteByte('x')
			at += end
			continue
		}
		out.WriteByte(rest[0])
		at++
	}
	return out.String()
}

func cannot(format string, args ...any) error { return fmt.Errorf(format, args...) }
