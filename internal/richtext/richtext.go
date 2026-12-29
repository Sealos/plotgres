// Package richtext reads the part of Markdown that texts on dashboards can have: headings, lists, bold, italic, code and
// links. It never makes HTML: whoever shows a text makes elements of what this package returns. The web app has the same
// rules in web/src/richtext/parse.ts, and web/src/richtext/cases.json has examples that the tests of both sides check.
package richtext

import (
	"regexp"
	"strconv"
	"strings"
)

// Kind is what a block is.
type Kind string

// The kinds of blocks.
const (
	Heading   Kind = "heading"
	Paragraph Kind = "paragraph"
	Bullets   Kind = "bullets"
	Numbers   Kind = "numbers"
)

// Block is a part of a text that begins on a line of its own.
type Block struct {
	Kind Kind `json:"kind"`
	// Level is that of a heading, from 1 to 3.
	Level int `json:"level,omitempty"`
	// Start is the first number of a list with numbers.
	Start int `json:"start,omitempty"`
	// Lines are the items of a list. Everything else has one. A line can have line breaks.
	Lines [][]Span `json:"lines"`
}

// Span is a piece of a line that looks the same everywhere.
type Span struct {
	Text   string `json:"text"`
	Bold   bool   `json:"bold,omitempty"`
	Italic bool   `json:"italic,omitempty"`
	Code   bool   `json:"code,omitempty"`
	// Link is an address that IsAddress accepts, or empty.
	Link string `json:"link,omitempty"`
}

var (
	headingLine = regexp.MustCompile(`^(#{1,6})[ \t]+(.+)$`)
	bulletLine  = regexp.MustCompile(`^[-*][ \t]+(.+)$`)
	// Not more digits, so that a line which begins with a year is no list.
	numberLine = regexp.MustCompile(`^([0-9]{1,3})\.[ \t]+(.+)$`)
)

const space = " \t"

// Parse reads a text. What it does not know stays as it was written.
func Parse(text string) []Block {
	var (
		blocks []Block
		lines  []string // of the last block, not read yet
		isOpen bool     // whether the next line can belong to the last block
	)
	closeBlock := func() {
		for _, line := range lines {
			last := &blocks[len(blocks)-1]
			last.Lines = append(last.Lines, spans(line, Span{}))
		}
		lines, isOpen = nil, false
	}
	begin := func(b Block, line string) {
		closeBlock()
		blocks, lines, isOpen = append(blocks, b), []string{line}, true
	}
	item := func(kind Kind, start int, line string) {
		if isOpen && blocks[len(blocks)-1].Kind == kind {
			lines = append(lines, line)
		} else {
			begin(Block{Kind: kind, Start: start}, line)
		}
	}
	for whole := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line := strings.Trim(whole, space)
		if line == "" {
			closeBlock()
			continue
		}
		if m := headingLine.FindStringSubmatch(line); m != nil {
			begin(Block{Kind: Heading, Level: min(len(m[1]), 3)}, m[2])
			closeBlock()
			continue
		}
		if m := bulletLine.FindStringSubmatch(line); m != nil {
			item(Bullets, 0, m[1])
			continue
		}
		if m := numberLine.FindStringSubmatch(line); m != nil {
			start, _ := strconv.Atoi(m[1])
			item(Numbers, start, m[2])
			continue
		}
		// A line below an item belongs to it if it is indented.
		isIndented := strings.HasPrefix(whole, "  ") || strings.HasPrefix(whole, "\t")
		if isOpen && (blocks[len(blocks)-1].Kind == Paragraph || isIndented) {
			lines[len(lines)-1] += "\n" + line
		} else {
			begin(Block{Kind: Paragraph}, line)
		}
	}
	closeBlock()
	return blocks
}

const punctuation = "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"

func isEscape(s string, i int) bool {
	return s[i] == '\\' && i+1 < len(s) && strings.IndexByte(punctuation, s[i+1]) >= 0
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' }

// runOf is how many stars there are from i on.
func runOf(s string, i int) int {
	n := 0
	for i+n < len(s) && s[i+n] == '*' {
		n++
	}
	return n
}

// spans reads what is inside of a line. style has what is around it. Bold is never inside of bold, and so on, so this
// goes at most three levels deep.
func spans(s string, style Span) []Span {
	var (
		found []Span
		text  strings.Builder
		// Once one of these has no end, those after it have none either. So a long text of beginnings is read fast.
		noCode, noBold, noItalic bool
	)
	flush := func() {
		if text.Len() > 0 {
			next := style
			next.Text = text.String()
			found = append(found, next)
			text.Reset()
		}
	}
	for i := 0; i < len(s); {
		if isEscape(s, i) {
			text.WriteByte(s[i+1])
			i += 2
			continue
		}
		switch s[i] {
		case '`':
			if noCode {
				break
			}
			end := strings.IndexByte(s[i+1:], '`')
			if end < 0 {
				noCode = true
			} else if end > 0 {
				flush()
				code := style
				code.Text, code.Code = s[i+1:i+1+end], true
				found = append(found, code)
				i += end + 2
				continue
			}
		case '[':
			if style.Link != "" {
				break
			}
			if label, address, length := link(s[i:]); length > 0 {
				flush()
				inside := style
				inside.Link = address
				found = append(found, spans(label, inside)...)
				i += length
				continue
			}
		case '*':
			n := runOf(s, i)
			if i+n < len(s) && !isSpace(s[i+n]) {
				inside, size, missing := style, 0, (*bool)(nil)
				switch {
				case (n == 2 || n == 3) && !style.Bold:
					inside.Bold, size, missing = true, 2, &noBold
				case n == 1 && !style.Italic:
					inside.Italic, size, missing = true, 1, &noItalic
				}
				if size > 0 && !*missing {
					if end := endOf(s, i+n, size); end < 0 {
						*missing = true
					} else {
						flush()
						found = append(found, spans(s[i+size:end], inside)...)
						i = end + size
						continue
					}
				}
			}
			text.WriteString(s[i : i+n])
			i += n
			continue
		}
		text.WriteByte(s[i])
		i++
	}
	flush()
	return found
}

// endOf finds the end of what is between stars, or -1. size is 2 for bold and 1 for italic. Of three stars, the last ones
// end what began first.
func endOf(s string, i, size int) int {
	for i < len(s) {
		if isEscape(s, i) {
			i += 2
			continue
		}
		if s[i] == '`' {
			if end := strings.IndexByte(s[i+1:], '`'); end > 0 {
				i += end + 2
				continue
			}
		}
		if s[i] != '*' {
			i++
			continue
		}
		n := runOf(s, i)
		if (n == size || n == 3) && !isSpace(s[i-1]) {
			return i + n - size
		}
		i += n
	}
	return -1
}

// link reads [label](address) at the beginning of a text. length is 0 if there is none.
func link(s string) (label, address string, length int) {
	end := 1
	for end < len(s) && s[end] != ']' {
		if s[end] == '[' {
			return "", "", 0
		}
		if isEscape(s, end) {
			end++
		}
		end++
	}
	if end <= 1 || end+1 >= len(s) || s[end+1] != '(' {
		return "", "", 0
	}
	depth := 0
	for i := end + 2; i < len(s) && !isSpace(s[i]); i++ {
		switch {
		case s[i] == '(':
			depth++
		case s[i] == ')' && depth > 0:
			depth--
		case s[i] == ')':
			if address = s[end+2 : i]; !IsAddress(address) {
				return "", "", 0
			}
			return s[1:end], address, i + 1
		}
	}
	return "", "", 0
}

var (
	forbidden = regexp.MustCompile("[\\x00-\\x20\\x7f\\\\<>\"`]")
	// Not with (?i), which also takes ſ for an s, as JavaScript does not. Nothing that looks like another host than it is, as in https://plotgres.example.com@other.example.com.
	webAddress  = regexp.MustCompile(`^[hH][tT][tT][pP][sS]?://[^/?#@]+(?:[/?#][\s\S]*)?$`)
	mailAddress = regexp.MustCompile(`^(?i:mailto):[^@?]+@[^@?]+(?:\?[\s\S]*)?$`)
	// A second slash would begin the name of another host.
	ownPage = regexp.MustCompile(`^/(?:[^/][\s\S]*)?$`)
)

// IsAddress reports whether a link can lead there: to the web, to an email address, or to a page of Plotgres, which begins
// with a slash.
func IsAddress(address string) bool {
	return !forbidden.MatchString(address) && (webAddress.MatchString(address) || mailAddress.MatchString(address) || ownPage.MatchString(address))
}

// Absolute returns the address of a link for a reader who is not in Plotgres. base is where people open it, with its path: address.Public.String().
func Absolute(base, address string) string {
	if strings.HasPrefix(address, "/") {
		return base + address
	}
	return address
}

// Plain writes a text for where nothing can be formatted. Links have their address beside them.
func Plain(text, base string) string {
	var parts []string
	for _, b := range Parse(text) {
		lines := make([]string, len(b.Lines))
		for i, line := range b.Lines {
			switch b.Kind {
			case Bullets:
				lines[i] = "- "
			case Numbers:
				lines[i] = strconv.Itoa(b.Start+i) + ". "
			case Heading, Paragraph:
			}
			lines[i] += plainLine(line, base)
		}
		parts = append(parts, strings.Join(lines, "\n"))
	}
	return strings.Join(parts, "\n\n")
}

func plainLine(line []Span, base string) string {
	var b strings.Builder
	for _, l := range Links(line) {
		label := ""
		for _, span := range l.Spans {
			label += span.Text
		}
		b.WriteString(label)
		if l.Address == "" {
			continue
		}
		if address := Absolute(base, l.Address); address != label && address != "mailto:"+label {
			b.WriteString(" (" + address + ")")
		}
	}
	return b.String()
}

// Linked is a part of a line that leads to one address, or to none if that is empty.
type Linked struct {
	Address string
	Spans   []Span
}

// Links puts the spans of one link together, so that it is one link also if a part of it is bold.
func Links(line []Span) []Linked {
	var parts []Linked
	for i, span := range line {
		if i == 0 || line[i-1].Link != span.Link {
			parts = append(parts, Linked{Address: span.Link})
		}
		last := &parts[len(parts)-1]
		last.Spans = append(last.Spans, span)
	}
	return parts
}
