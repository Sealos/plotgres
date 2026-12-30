package questions

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/query"
)

// Order is what a question says about which rows it returns: at most how many, and by what it sorts first. It
// says that rows can be missing where that is not certain, and nothing about the order where it is not.
type Order struct {
	// Limit is 0 without one.
	Limit int64
	// maySkip is whether it has a limit whose number is not known, or leaves out the first rows.
	maySkip bool
	// column is the first one that it sorts by, if that is downwards. position is the same as a
	// number from 1, which SQL can have in the place of the name.
	column   string
	position int
	// unsorted is whether it certainly sorts by nothing, so that the database decides which rows a limit leaves.
	unsorted bool
	// single is whether SQL certainly returns one row at most, so that a limit leaves out nothing.
	single bool
}

var unquotedName = regexp.MustCompile(`^[a-z_][a-z0-9_$]*$`)

// OrderOfSQL reads the end of a query, where a limit and an order of all of it are. It does not understand SQL: a limit in
// a part of the query, in parentheses, belongs to what the query asks.
func OrderOfSQL(sql string) (o Order) {
	query := parameters.Groups(sql)
	words := query.Words
	at := func(i int) string {
		if i < 0 || i >= len(words) || words[i] == ";" {
			return ""
		}
		if strings.HasPrefix(words[i], `"`) {
			return words[i]
		}
		return strings.ToLower(words[i])
	}
	isEnd := func(i int) bool { return slices.Contains([]string{"", "limit", "offset", "fetch", "for"}, at(i)) }
	order, skips := -1, false
	for i := range words {
		if before := at(i - 1); before == "as" || before == "." {
			continue // It is a name.
		}
		switch at(i) {
		case "order":
			if at(i+1) == "by" {
				order = i + 2
			}
		case "limit":
			if limit, err := strconv.ParseInt(at(i+1), 10, 64); err == nil && isEnd(i+2) {
				o.Limit = limit
			} else if at(i+1) != "all" && at(i+1) != "null" {
				o.maySkip = true
			}
		case "fetch":
			next := i + 2
			limit, err := strconv.ParseInt(at(next), 10, 64)
			if err != nil {
				limit = 1 // FETCH FIRST ROW ONLY
			} else {
				next++
			}
			if strings.HasPrefix(at(next), "row") && at(next+1) == "only" {
				o.Limit = limit
			} else {
				o.maySkip = true
			}
		case "offset":
			skips = skips || at(i+1) != "0"
		}
	}
	o.maySkip = o.maySkip || skips
	o.unsorted, o.single = !sortsRows(query) && !maybeSingleRow(query), isSingleRow(query)
	if order < 0 || skips || at(order+1) != "desc" {
		return o
	}
	next := order + 2
	if at(next) == "nulls" {
		next += 2
	}
	if at(next) != "," && !isEnd(next) {
		return o
	}
	first := at(order)
	if position, err := strconv.Atoi(first); err == nil {
		o.position = position
	} else if name, isQuoted := strings.CutPrefix(first, `"`); isQuoted {
		o.column = strings.ReplaceAll(strings.TrimSuffix(name, `"`), `""`, `"`)
	} else if unquotedName.MatchString(first) {
		o.column = first
	}
	return o
}

// OrderOfDefinition returns that of a built question.
func OrderOfDefinition(d builder.Definition) Order {
	o := Order{
		Limit:    int64(d.RowLimit),
		unsorted: len(d.Sorts) == 0 && !hasOwnOrder(d) && (d.IsAggregated() || !isSourceSorted(d.Source)),
	}
	if len(d.Columns) > 0 && !slices.ContainsFunc(d.Columns, func(c builder.Column) bool { return c.Aggregate == "" }) {
		o.Limit, o.unsorted = 0, false // Without groups, calculations have one row, and a limit leaves out nothing.
	}
	if headings := builder.Headings(d); len(d.Sorts) > 0 && d.Sorts[0].Descending && d.Sorts[0].Column >= 0 && d.Sorts[0].Column < len(headings) {
		o.column = headings[d.Sorts[0].Column].Name
	}
	return o
}

// OrderOfRowsBehind returns that of the rows behind a part of a built question. They have the columns of the tables, and
// come with the newest first if the question has a period.
func OrderOfRowsBehind(d builder.Definition) Order {
	return Order{Limit: int64(d.Behind.Limit), unsorted: !d.SortsBehind() && !isSourceSorted(d.Source)}
}

// hasOwnOrder tells whether a definition sorts without being asked: periods without rows are put in their places, and cohorts,
// boxes and histograms have an order of their own.
func hasOwnOrder(d builder.Definition) bool {
	return d.AddsPeriods() || d.Cohort != nil || d.Box != nil || d.Histogram != nil
}

// isSourceSorted tells whether what a definition reads can come in an order, which most often stays. That of a question
// without a limit is left out where another one reads it.
func isSourceSorted(source builder.Source) bool {
	if source.QuestionID == "" {
		return false
	}
	if source.Nested == nil {
		return true // Nobody knows.
	}
	d := source.Nested.Definition
	return hasOwnOrder(d) || len(d.Sorts) > 0 && d.RowLimit > 0 || !d.IsAggregated() && isSourceSorted(d.Source)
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

// Complete says in a summary whether the question itself can have left out rows, and whether nothing says which ones.
func (o Order) Complete(s query.Summary) query.Summary {
	s.Limited = (o.maySkip || o.Limit > 0 && s.Rows >= o.Limit) && s.Truncation == query.Complete
	s.SingleRow = s.Limited && o.single && !o.maySkip
	s.Unsorted = o.unsorted && (s.Limited || s.Truncation != query.Complete)
	return s
}
