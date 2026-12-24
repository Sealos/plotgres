package questions

import (
	"math/big"
	"regexp"
	"slices"
	"strings"

	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/server"
)

// Values of a database are not to be trusted. An address starts with http, https or a path inside of
// Plotgres, which only the author of a question writes, together with the host. A value is only ever a part of what
// follows, with everything encoded that could end that part. If the value is the whole address, it is shown as it
// is, so that people see where it leads.
var (
	// placeholder is the name of a column in an address.
	placeholder = regexp.MustCompile(`\{\{(.+?)\}\}`)
	// An address with the names replaced by {}, which no host can have.
	outside = regexp.MustCompile(`(?i)^https?://([a-z0-9.-]+|\[[0-9a-f:.]+\])(:[0-9]{1,5})?([/?#].*)?$`)
	inside  = regexp.MustCompile(`^/([^/].*)?$`)
	// unsafe is what no address has: it has to be encoded, or browsers read it in different ways.
	unsafe = regexp.MustCompile(`[\x{00}-\x{20}\x{7f}-\x{a0}\x{1680}\x{2000}-\x{200f}\x{2028}-\x{202f}\x{205f}-\x{206f}\x{3000}\x{feff}\\<>"]`)
	// dots are the parts of a path that lead to another one.
	dots = regexp.MustCompile(`(?i)(^|/)(\.|%2e){1,2}(/|$)`)
	// whole is a value that is an address. It has no name or password before its host, which can look like one.
	whole = regexp.MustCompile(`(?i)^https?://[^/?#@]+([/?#].*)?$`)
)

// maxAddress is less than what browsers and mail programs accept.
const maxAddress = 2000

func checkTemplate(template string) error {
	if err := server.CheckLine("link", template, 0, 1000); err != nil || template == "" {
		return err
	}
	plain := placeholder.ReplaceAllString(template, "{}")
	if unsafe.MatchString(plain) || leavesPath(plain) || !outside.MatchString(plain) && !inside.MatchString(plain) {
		return invalidVisualization("The address of a link must start with https://, http:// or /, and name the host itself. Only what follows can have values, as in https://example.org/{{id}}.")
	}
	return nil
}

// leavesPath reports whether a part of the path is . or .., which leads to another path.
func leavesPath(address string) bool {
	path := address
	if end := strings.IndexAny(path, "?#"); end >= 0 {
		path = path[:end]
	}
	return dots.MatchString(path)
}

// isPublic reports whether somebody without an account can follow the link.
func (l *Link) isPublic() bool {
	return l != nil && l.Kind == LinkURL && !strings.HasPrefix(l.URL, "/")
}

// works reports whether a link to a dashboard leads somewhere, with all that its author wanted.
func (l *Link) works() bool {
	return l.DashboardID != nil && l.DashboardName != nil && !slices.ContainsFunc(l.Filters, func(f LinkFilter) bool { return f.Name == "" || f.Type == parameters.Period })
}

// Columns returns the names of the columns whose values the link needs. It has none if the value itself
// is the address.
func (l *Link) Columns() []string {
	var names []string
	if l != nil {
		for _, match := range placeholder.FindAllStringSubmatch(l.URL, -1) {
			names = append(names, match[1])
		}
		for _, f := range l.Filters {
			names = append(names, f.Column)
		}
	}
	return names
}

// Cell is a value as PostgreSQL writes it, or nil, with its type.
type Cell struct {
	Text *string
	Type string
}

// Address returns where a value leads: an address with http or https, or a path inside of Plotgres. It is empty
// if there is no link. valueOf returns another value of the same row.
func (l *Link) Address(own Cell, valueOf func(column string) Cell) string {
	if l == nil || own.Text == nil {
		return ""
	}
	address := ""
	switch {
	case l.Kind == LinkDashboard:
		if !l.works() {
			return ""
		}
		address = "/dashboards/" + *l.DashboardID
		for i, f := range l.Filters {
			value, ok := forFilter(valueOf(f.Column), f.Type)
			if !ok {
				return ""
			}
			separator := "&"
			if i == 0 {
				separator = "?"
			}
			address += separator + encode(f.Name) + "=" + encode(value)
		}
	case l.URL == "":
		address = *own.Text
		if len(address) > maxAddress || unsafe.MatchString(address) || !whole.MatchString(address) {
			return ""
		}
	default:
		missing := false
		address = placeholder.ReplaceAllStringFunc(l.URL, func(name string) string {
			value := valueOf(name[2 : len(name)-2])
			missing = missing || value.Text == nil || *value.Text == ""
			if missing {
				return ""
			}
			return encode(shownText(*value.Text, value.Type))
		})
		if missing || leavesPath(address) {
			return ""
		}
	}
	if len(address) > maxAddress {
		return ""
	}
	return address
}

var startsWithDay = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}( |$)`)

// forFilter writes a value as a filter takes it. It returns false if there is none.
func forFilter(value Cell, kind parameters.Type) (string, bool) {
	if value.Text == nil || *value.Text == "" {
		return "", false
	}
	text := shownText(*value.Text, value.Type)
	if kind == parameters.Date {
		if !startsWithDay.MatchString(text) {
			return "", false
		}
		text = text[:len("2006-01-02")]
	}
	return text, true
}

// shownText is a value as people read it: PostgreSQL writes t and f.
func shownText(text, kind string) string {
	if kind == "boolean" {
		switch text {
		case "t":
			return "true"
		case "f":
			return "false"
		}
	}
	return text
}

// encode is encodeURIComponent.
func encode(text string) string {
	const plain = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_.!~*'()"
	const digits = "0123456789ABCDEF"
	var b strings.Builder
	for _, c := range []byte(text) {
		if strings.IndexByte(plain, c) >= 0 {
			b.WriteByte(c)
		} else {
			b.Write([]byte{'%', digits[c>>4], digits[c&15]})
		}
	}
	return b.String()
}

// ColorOf returns the colour of a value, or an empty text. The first rule that is true decides.
func (c *Column) ColorOf(value Cell) string {
	if c == nil {
		return ""
	}
	for _, rule := range c.Colors {
		if rule.matches(value) {
			return rule.Color
		}
	}
	return ""
}

func (r Rule) matches(value Cell) bool {
	if value.Text == nil || *value.Text == "" {
		return r.Operator == "is_empty"
	}
	text := shownText(*value.Text, value.Type)
	switch r.Operator {
	case "is_empty":
		return false
	case "contains":
		return strings.Contains(strings.ToLower(text), strings.ToLower(r.Value))
	}
	order, comparable := compare(text, r.Value, value.Type)
	switch r.Operator {
	case "equals":
		return comparable && order == 0 || !comparable && text == r.Value
	case "not_equals":
		return comparable && order != 0 || !comparable && text != r.Value
	case "less":
		return comparable && order < 0
	case "less_or_equal":
		return comparable && order <= 0
	case "greater":
		return comparable && order > 0
	case "greater_or_equal":
		return comparable && order >= 0
	}
	return false
}

var (
	// number is short enough to be calculated with.
	number   = regexp.MustCompile(`(?i)^[+-]?[0-9]+(\.[0-9]*)?(e[+-]?[0-9]{1,3})?$`)
	moment   = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}( [0-9]{2}:[0-9]{2}(:[0-9]{2})?)?`)
	numerics = []string{"smallint", "integer", "bigint", "numeric", "real", "double precision"}
)

// maxNumber is how long a number can be that is compared.
const maxNumber = 1000

// compare returns the order of a value and that of a rule, if both are numbers or times. If the rule has only a
// day, so has the value then. Times are those that a clock shows, as in the table.
func compare(text, rule, kind string) (order int, ok bool) {
	switch {
	case slices.Contains(numerics, kind):
		if len(text) > maxNumber || !number.MatchString(text) || !number.MatchString(rule) {
			return 0, false
		}
		a, okA := new(big.Rat).SetString(text)
		b, okB := new(big.Rat).SetString(rule)
		if !okA || !okB {
			return 0, false
		}
		return a.Cmp(b), true
	case kind == "date" || strings.HasPrefix(kind, "timestamp") && !strings.HasSuffix(kind, "[]"):
		if moment.FindString(rule) != rule || !moment.MatchString(text) || strings.HasSuffix(text, " BC") {
			return 0, false
		}
		if len(text) == len("2006-01-02") {
			text += " 00:00:00"
		}
		if len(rule) == len("2006-01-02 15:04") {
			rule += ":00"
		}
		return strings.Compare(text[:min(len(rule), len(text))], rule), true
	}
	return 0, false
}
