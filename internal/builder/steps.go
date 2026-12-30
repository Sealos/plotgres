package builder

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Sealos/plotgres/internal/catalog"
)

// StepKind says how a definition goes on from a part of another one.
type StepKind string

// The kinds of steps.
const (
	// StepFiner shows the same period in shorter ones.
	StepFiner StepKind = "finer"
	// StepSplit shows the part by the values of another column.
	StepSplit StepKind = "split"
	// StepOnly keeps the question, with one of the groups fixed.
	StepOnly StepKind = "only"
)

// Step is a question that somebody probably wants to ask after they saw a part of another one.
type Step struct {
	Kind StepKind `json:"kind"`
	// TimeBucket is that of a finer period.
	TimeBucket TimeBucket `json:"time_bucket,omitempty"`
	// SplitBy is the name of the other column.
	SplitBy string `json:"split_by,omitempty"`
	// Column is the group that is fixed, or that becomes finer, as an index of the columns before.
	Column     int        `json:"column"`
	Definition Definition `json:"definition"`
}

// maxSplits is how many other columns are offered. More would be a list to read, and the builder has that.
const maxSplits = 3

// ready checks a definition and a part of its result, and returns what knows the tables of the definition.
func ready(c *catalog.Catalog, d Definition, part Part) (*compiler, error) {
	if _, err := Compile(c, d); err != nil {
		return nil, err
	}
	b := &compiler{catalog: c, definition: d, relations: map[string]relation{}, parameters: map[string]ParameterType{}, several: map[string]bool{},
		formulas: map[string]*term{}}
	b.checkParameters()
	b.nest("")
	b.catalog = WithLists(b.catalog, d)
	b.from()
	b.checkFormulas()
	if d.Histogram != nil {
		d.Histogram.ends(b, part)
	} else {
		for i := range part.Groups {
			d.checkGroup(b, fmt.Sprintf("behind.groups[%d]", i), i, part)
		}
	}
	if len(b.errors) > 0 {
		return nil, b.errors
	}
	return b, nil
}

// Steps returns a few definitions that go on from a part of the result of another one. All of them have ordinary filters, which
// are true for exactly the rows of the part: where there are none, there is no such step. The error is of type Errors if the
// definition or the part is at fault.
func Steps(c *catalog.Catalog, d Definition, part Part) ([]Step, error) {
	if d.Cohort != nil {
		return []Step{}, nil // Its cells do not lead further yet.
	}
	b, err := ready(c, d, part)
	if err != nil {
		return nil, err
	}
	steps := []Step{}
	add := func(s Step, needed []need) {
		next, ok := s.Definition.narrowed(needed)
		if !ok {
			return
		}
		if _, err := Compile(c, next); err == nil { // A comparison can need what is gone, such as a period.
			s.Definition = next
			steps = append(steps, s)
		}
	}
	if d.Histogram != nil {
		// Its rows by another column. There is no other group to keep.
		n, ok := d.Histogram.needOf(b, part)
		counted := d
		counted.Histogram, counted.Columns = nil, []Column{{Aggregate: Count}}
		for _, field := range b.others(d) {
			if !ok || len(steps) == maxSplits {
				break
			}
			add(Step{Kind: StepSplit, SplitBy: field.Column, Column: -1, Definition: counted.regrouped(Column{Field: field}, nil)}, []need{n})
		}
		return steps, nil
	}
	all, isWhole := []need{}, true
	for _, g := range part.Groups {
		n, ok := b.needOf(d.Columns[g.Column], g)
		all, isWhole = append(all, n), isWhole && ok
	}
	groups := 0
	for _, column := range d.Columns {
		if column.Aggregate == "" {
			groups++
		}
	}
	if d.isSummary() && isWhole {
		for _, g := range part.Groups {
			if s, ok := b.finer(d, part, g); ok {
				add(s, all)
			}
		}
		for _, field := range b.others(d) {
			if len(steps) > 0 && len(steps)-countKind(steps, StepFiner) == maxSplits {
				break
			}
			add(Step{Kind: StepSplit, SplitBy: field.Column, Column: -1, Definition: d.regrouped(Column{Field: field}, nil)}, all)
		}
	}
	if groups > 1 {
		for _, g := range part.Groups {
			// Of a list, the other elements of the same rows would stay.
			if n, ok := b.needOf(d.Columns[g.Column], g); ok && !d.Columns[g.Column].EachElement {
				add(Step{Kind: StepOnly, Column: g.Column, Definition: d}, []need{n})
			}
		}
	}
	return steps, nil
}

func countKind(steps []Step, kind StepKind) (count int) {
	for _, s := range steps {
		if s.Kind == kind {
			count++
		}
	}
	return count
}

// isSingle reports whether the part has one value of the column, or only the group without one.
func (g PartGroup) isSingle() bool { return len(g.Values) == 0 || len(g.Values) == 1 && !g.Empty }

var finerBuckets = map[TimeBucket]TimeBucket{Year: Month, Quarter: Month, Month: Day, Week: Day, Day: Hour}

// finer shows the only period of the part in shorter ones. Groups that the part does not fix stay.
func (b *compiler) finer(d Definition, part Part, g PartGroup) (Step, bool) {
	c := d.Columns[g.Column]
	bucket := finerBuckets[c.TimeBucket]
	e := b.column("columns", c, true)
	if len(g.Values) != 1 || g.Empty || bucket == "" || !slices.Contains(e.t.timeBuckets(), bucket) {
		return Step{}, false
	}
	next := Column{Field: c.Field, TimeBucket: bucket}
	var kept []Column
	for i, other := range d.Columns {
		isFixed := slices.ContainsFunc(part.Groups, func(g PartGroup) bool { return g.Column == i && g.isSingle() })
		if other.Aggregate == "" && i != g.Column && !isFixed {
			kept = append(kept, other)
		}
	}
	return Step{Kind: StepFiner, TimeBucket: bucket, Column: g.Column, Definition: d.regrouped(next, kept)}, true
}

// regrouped has the calculations of a definition with another group first, and in an order that fits it.
func (d Definition) regrouped(first Column, others []Column) Definition {
	hasPeriod := first.TimeBucket != ""
	columns := append([]Column{first}, others...)
	calculations := len(columns)
	for _, c := range d.Columns {
		if c.Aggregate == "" {
			continue
		}
		switch c.WindowFunction {
		case "", PercentOfTotal:
		case RunningTotal, Change, ChangePercent:
			if !hasPeriod {
				c.WindowFunction, c.Label = "", "" // The label can say what is gone.
			}
		case PercentOfPeriod, Rank:
			c.WindowFunction, c.Label = "", ""
		}
		isThere := slices.ContainsFunc(columns, func(other Column) bool {
			return other.Aggregate == c.Aggregate && other.WindowFunction == c.WindowFunction && other.same(c.Field)
		})
		if !isThere {
			columns = append(columns, c)
		}
	}
	d.Columns, d.RowLimit = columns, 0
	if d.Box != nil { // Its rows are in the order of the groups.
		d.Sorts, d.FillPeriods = nil, false
		return d
	}
	d.FillPeriods = d.FillPeriods && hasPeriod
	d.Sorts = []Sort{{Column: 0}}
	if !hasPeriod {
		d.Sorts = []Sort{{Column: calculations, Descending: true}}
	}
	return d
}

// isHeld reports whether the filters keep a column at one value, or without any. A split by it has a single group.
func (d Definition) isHeld(field Field) bool {
	// valuesOf returns what a filter compares with. A filter whose parameter has no value is left out of the query.
	valuesOf := func(f Filter) (values []string, isThere bool) {
		if f.Parameter == "" {
			return f.Operands, true
		}
		i := slices.IndexFunc(d.Parameters, func(p Parameter) bool { return p.Name == f.Parameter })
		if i < 0 {
			return nil, true
		}
		return d.Parameters[i].Values, len(d.Parameters[i].Values) > 0
	}
	hasOne := func(f Filter) bool {
		if f.Operator == IsEmpty {
			return true
		}
		values, _ := valuesOf(f)
		isOne := len(values) > 0 && !slices.ContainsFunc(values, func(v string) bool { return v != values[0] })
		return isOne && f.List == "" && (f.Operator == Equals || f.Operator == In)
	}
	for i, f := range d.Filters {
		if !f.same(field) || !hasOne(f) {
			continue
		}
		// With another one that can be true instead, the rows can have other values.
		isAlternative := func(at int, other Filter) bool {
			isTogether := f.Group != 0 && f.Group == other.Group
			_, isThere := valuesOf(other)
			return at != i && isThere && isTogether != d.MatchAny
		}
		held := true
		for at, other := range d.Filters {
			held = held && !isAlternative(at, other)
		}
		if held {
			return true
		}
	}
	return false
}

func (f Field) same(other Field) bool {
	return f.Alias == other.Alias && f.Column == other.Column && slices.Equal(f.JSONPath, other.JSONPath) && f.JSONType == other.JSONType &&
		f.JSONLenient == other.JSONLenient && f.Formula == other.Formula
}

// differing are names of columns that are different in most rows, or that say who somebody is. Nobody wants to see one bar for each.
var differing = regexp.MustCompile(`(?i)(^|_)(id|uuid|guid|key|code|number|name|e?mail|phone|address|street|note|notes|comment|comments|description|title|subject|body|text|message|url|link|path|slug|token|password|secret|hash|ip)$`)

// others are the columns by which the rows of a part can be split, the most useful first: those that surely have few values,
// and then texts that probably do. Which these are is decided without a look at the table.
func (b *compiler) others(d Definition) []Field {
	type ranked struct {
		field Field
		rank  int
	}
	var found []ranked
	schema, table := d.Source.place()
	add := func(alias string, t *catalog.Table) {
		if t == nil {
			return
		}
		for _, c := range t.Columns {
			field := Field{Alias: alias, Column: c.Name}
			isKey := func(key []string) bool { return slices.Contains(key, c.Name) }
			isUsed := d.isHeld(field) || slices.ContainsFunc(d.Columns, func(other Column) bool { return other.Aggregate == "" && other.same(field) })
			if isUsed || isKey(t.PrimaryKey) || slices.ContainsFunc(t.Unique, isKey) || slices.ContainsFunc(t.ForeignKeys, func(k catalog.ForeignKey) bool { return isKey(k.Columns) }) {
				continue
			}
			rank := 0
			switch category := columnType(b.catalog, c).category; {
			case category == catalog.CategoryEnum || len(c.Allowed) > 1:
			case category == catalog.CategoryBoolean:
				rank = 1
			case category == catalog.CategoryText && !differing.MatchString(c.Name):
				rank = 2
			default:
				continue
			}
			found = append(found, ranked{field, rank})
		}
	}
	add(d.Source.Alias, findTable(b.catalog, schema, table))
	for _, join := range d.Joins {
		schema, table := join.place()
		add(join.Alias, findTable(b.catalog, schema, table))
	}
	slices.SortStableFunc(found, func(a, b ranked) int { return a.rank - b.rank })
	fields := make([]Field, len(found))
	for i, f := range found {
		fields[i] = f.field
	}
	return fields
}

// need is what every row has to match: all of the filters, or with either one of them.
type need struct {
	filters []Filter
	either  bool
}

// maxAlternatives is how many filters stand in the place of one group at most. More are hard to read.
const maxAlternatives = 10

// needOf writes a group of a part as ordinary filters. It returns false if none say exactly the same.
func (b *compiler) needOf(c Column, g PartGroup) (need, bool) {
	e := b.column("columns", c, true)
	if c.EachElement {
		e, _ = b.field("columns", c.Field)
	}
	filter := func(operator Operator, operands ...string) Filter {
		return Filter{Field: c.Field, Operator: operator, Operands: operands}
	}
	n := need{}
	switch {
	case c.TimeBucket == Hour:
		if len(g.Values) == 1 && !g.Empty {
			end, ok := nextHour(g.Values[0])
			return need{filters: []Filter{filter(GreaterOrEqual, g.Values[0]), filter(Less, end)}}, ok
		}
		if len(g.Values) > 0 {
			return n, false
		}
	case c.TimeBucket != "":
		for _, value := range g.Values {
			first, last, ok := daysOf(c.TimeBucket, value)
			if !ok {
				return n, false
			}
			n.filters = append(n.filters, filter(Between, first, last))
		}
	default:
		operator, t := Equals, e.t
		if c.EachElement {
			element, ok := e.t.elementType()
			if !ok || g.Empty {
				return n, false
			}
			operator, t = Includes, element
		}
		options := e.t.operators()
		has := func(operator Operator) bool {
			return slices.ContainsFunc(options, func(o OperatorOption) bool { return o.Operator == operator })
		}
		if len(g.Values) > 0 && !has(operator) {
			return n, false
		}
		values := make([]string, len(g.Values))
		for i, value := range g.Values {
			if t.category == catalog.CategoryBoolean {
				value = map[string]string{"t": "true", "f": "false"}[value]
			}
			if t.check(value) != nil {
				return n, false
			}
			values[i] = value
		}
		if len(values) > 1 && !c.EachElement && has(In) {
			n.filters = append(n.filters, filter(In, values...))
			break
		}
		for _, value := range values {
			n.filters = append(n.filters, filter(operator, value))
		}
	}
	if g.Empty {
		n.filters = append(n.filters, filter(IsEmpty))
	}
	n.either = len(n.filters) > 1
	return n, len(n.filters) <= maxAlternatives
}

// bucketStart is how PostgreSQL writes the start of a period: a day, or a time with or without a time zone.
var bucketStart = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}( \d{2}:\d{2}:\d{2}([+-][\d:]+)?)?$`)

// daysOf returns the first and the last day of a period of at least one day.
func daysOf(bucket TimeBucket, value string) (first, last string, ok bool) {
	if !bucketStart.MatchString(value) || !isDate(value[:len(time.DateOnly)]) {
		return "", "", false
	}
	start, _ := time.Parse(time.DateOnly, value[:len(time.DateOnly)])
	end := start
	switch bucket {
	case Day:
		end = start.AddDate(0, 0, 1)
	case Week:
		end = start.AddDate(0, 0, 7)
	case Month:
		end = start.AddDate(0, 1, 0)
	case Quarter:
		end = start.AddDate(0, 3, 0)
	case Year:
		end = start.AddDate(1, 0, 0)
	case Hour:
		return "", "", false
	}
	if end.Year() > 9999 {
		return "", "", false
	}
	return start.Format(time.DateOnly), end.AddDate(0, 0, -1).Format(time.DateOnly), true
}

// nextHour returns the start of the hour after another one.
func nextHour(value string) (string, bool) { return hoursAfter(value, 1) }

// hoursAfter keeps the distance from UTC, so that it is the right moment also when the clocks change.
func hoursAfter(value string, hours int) (string, bool) {
	if !bucketStart.MatchString(value) {
		return "", false
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04:05-07", "2006-01-02 15:04:05-07:00"} {
		if at, err := time.Parse(layout, value); err == nil {
			at = at.Add(time.Duration(hours) * time.Hour)
			return at.Format(layout), at.Year() > 0 && at.Year() < 10_000
		}
	}
	return "", false
}

// narrowed adds what every row has to match besides the filters of a definition. It returns false if two levels of filters
// cannot say that.
func (d Definition) narrowed(needed []need) (Definition, bool) {
	filters := slices.Clone(d.Filters)
	if d.MatchAny && len(filters) > 0 {
		isAlone := func(f Filter) bool { return f.Group == 0 }
		isTogether := func(f Filter) bool { return f.Group != 0 && f.Group == filters[0].Group }
		group := 0
		switch {
		case len(filters) == 1:
		case !slices.ContainsFunc(filters, func(f Filter) bool { return !isAlone(f) }):
			group = 1 // One of them is enough, as before.
		case !slices.ContainsFunc(filters, func(f Filter) bool { return !isTogether(f) }):
			// A single group, whose filters all have to match.
		default:
			return d, false
		}
		for i := range filters {
			filters[i].Group = group
		}
	}
	d.MatchAny = false
	last := 0
	for _, f := range filters {
		last = max(last, f.Group)
	}
	for _, n := range needed {
		group := 0
		if n.either {
			last++
			group = last
		}
		for _, f := range n.filters {
			f.Group = group
			isThere := group == 0 && slices.ContainsFunc(filters, func(other Filter) bool {
				return other.Group == 0 && other.Parameter == "" && other.Operator == f.Operator && other.same(f.Field) && slices.Equal(other.Operands, f.Operands)
			})
			if !isThere {
				filters = append(filters, f)
			}
		}
	}
	d.Filters = filters
	return d, len(filters) <= maxFilters && last <= maxFilters
}

// String names a step.
func (s Step) String() string {
	return strings.TrimSpace(string(s.Kind) + " " + string(s.TimeBucket) + s.SplitBy)
}
