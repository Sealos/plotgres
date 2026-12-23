package questions

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/query"
)

// Order is what a question says about which rows it returns: at most how many, and by what it sorts
// first. Where that is not certain, it says nothing.
type Order struct {
	// Limit is 0 without one, or if it is not known.
	Limit int64
	// column is the first one that it sorts by, if that is downwards. position is the same as a
	// number from 1, which SQL can have in the place of the name.
	column   string
	position int
}

var (
	// limitAtEnd is a limit of the whole query. One inside parentheses is followed by the closing one.
	limitAtEnd = regexp.MustCompile(`(?i)\b(?:limit\s+(\d{1,15})|fetch\s+(?:first|next)\s+(\d{1,15})\s+rows?\s+only)\s*$`)
	orderBy    = regexp.MustCompile(`(?i)\border\s+by\s`)
	// newestFirst is a name or a number that is sorted downwards, before the next one or the end.
	newestFirst = regexp.MustCompile(`(?i)^\s*(?:([a-z_][a-z0-9_$]*)|"((?:[^"]|"")+)"|(\d{1,4}))\s+desc(?:\s+nulls\s+(?:first|last))?\s*(?:,|$)`)
)

// OrderOfSQL reads the end of a query. It does not understand SQL, so it gives up where a comment or a
// text could mean something else.
func OrderOfSQL(sql string) (o Order) {
	sql = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(sql), ";"))
	end := sql
	if at := limitAtEnd.FindStringSubmatchIndex(sql); at != nil && !isInComment(sql, at[0]) {
		match := limitAtEnd.FindStringSubmatch(sql)
		o.Limit, _ = strconv.ParseInt(match[1]+match[2], 10, 64)
		end = sql[:at[0]]
	}
	all := orderBy.FindAllStringIndex(end, -1)
	if len(all) == 0 {
		return o
	}
	last := all[len(all)-1]
	order := end[last[1]:]
	if isInComment(sql, last[0]) || strings.ContainsAny(order, "'()") || strings.Contains(order, "--") || strings.Contains(order, "/*") || strings.Contains(order, "*/") ||
		strings.Contains(order, "$$") || offset.MatchString(order) {
		return o
	}
	if first := newestFirst.FindStringSubmatch(order); first != nil {
		o.column = strings.ToLower(first[1]) + strings.ReplaceAll(first[2], `""`, `"`)
		o.position, _ = strconv.Atoi(first[3])
	}
	return o
}

// offset leaves out the first rows, which are the latest.
var offset = regexp.MustCompile(`(?i)\boffset\b`)

// isInComment is whether a line has the start of a comment before a place.
func isInComment(sql string, at int) bool {
	return strings.Contains(sql[strings.LastIndexByte(sql[:at], '\n')+1:at], "--")
}

// OrderOfDefinition returns that of a built question.
func OrderOfDefinition(d builder.Definition) Order {
	o := Order{Limit: int64(d.RowLimit)}
	if headings := builder.Headings(d); len(d.Sorts) > 0 && d.Sorts[0].Descending && d.Sorts[0].Column >= 0 && d.Sorts[0].Column < len(headings) {
		o.column = headings[d.Sorts[0].Column].Name
	}
	return o
}

// Mark sets NewestFirst in the columns of the whole result, which it changes.
func (o Order) Mark(columns []query.Column) {
	has := func(c query.Column) bool { return c.Name == o.column }
	at := o.position - 1
	if o.column != "" {
		if at = slices.IndexFunc(columns, has); at >= 0 && slices.ContainsFunc(columns[at+1:], has) {
			return
		}
	}
	if at >= 0 && at < len(columns) {
		columns[at].NewestFirst = true
	}
}

// Complete says in a summary whether the limit of the question was reached.
func (o Order) Complete(s query.Summary) query.Summary {
	s.Limited = o.Limit > 0 && s.Rows >= o.Limit && s.Truncation == query.Complete
	return s
}
