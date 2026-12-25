package reports

import (
	"cmp"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/readable"
	"github.com/Sealos/plotgres/internal/timeline"
)

// This file sorts the rows of a chart with groups into places and groups, as web/src/charts/table.ts does. pictureCases.json
// beside it has examples that the tests of both check.

// heading is a place or a group: one value, however often the result has it.
type heading struct {
	value *string // nil for NULL
	label string
	row   int // the first one that has it
}

// crossTable has the rows of each cell. A cell without any is absent.
type crossTable struct {
	rows, columns []*heading
	cells         map[*heading]map[*heading][]int
}

// headingsOf returns the values of a column, in the order of the result, and which one each row has.
func headingsOf(values []*string, column query.Column, style string) (all, byRow []*heading) {
	known := map[string]*heading{}
	var null *heading
	byRow = make([]*heading, len(values))
	for row, value := range values {
		var found *heading
		if value == nil {
			if null == nil {
				null = &heading{row: row}
				all = append(all, null)
			}
			found = null
		} else {
			key := *value
			if timeline.IsNumeric(column.Type) {
				key = canonical(key)
			}
			if found = known[key]; found == nil {
				found = &heading{value: value, row: row}
				known[key], all = found, append(all, found)
			}
		}
		byRow[row] = found
	}
	texts := make([]*string, len(all))
	for i, h := range all {
		texts[i] = h.value
	}
	for i, label := range labelsOf(texts, column, style) {
		all[i].label = label
	}
	return all, byRow
}

// canonical is the same for the same number: 1.50 and 1.5 are one.
func canonical(text string) string {
	if number, _ := read(text); number != nil {
		return number.RatString()
	}
	return text
}

func newCrossTable(places, groups []*string, place, group query.Column, style string) crossTable {
	rows, byRow := headingsOf(places, place, style)
	columns, byColumn := headingsOf(groups, group, style)
	cells := map[*heading]map[*heading][]int{}
	for row, h := range byRow {
		if cells[h] == nil {
			cells[h] = map[*heading][]int{}
		}
		cells[h][byColumn[row]] = append(cells[h][byColumn[row]], row)
	}
	return crossTable{rowsInOrder(rows, byRow, byColumn, place.Type), columns, cells}
}

type comparison func(a, b *heading) int

// compareAs is the natural order of values that are not NULL: numbers and times by size, names by the alphabet.
func compareAs(columnType string, headings []*heading) comparison {
	switch {
	case timeline.IsTemporal(columnType):
		times := make(map[*heading]float64, len(headings))
		for _, h := range headings {
			if h.value != nil {
				times[h] = timeRank(*h.value)
			}
		}
		return func(a, b *heading) int { return cmp.Compare(times[a], times[b]) }
	case timeline.IsNumeric(columnType):
		sizes := make(map[*heading]float64, len(headings))
		for _, h := range headings {
			if h.value != nil {
				if sizes[h], _ = strconv.ParseFloat(*h.value, 64); math.IsNaN(sizes[h]) {
					sizes[h] = math.Inf(1)
				}
			}
		}
		// Close numbers are only told apart by all their digits.
		return func(a, b *heading) int {
			if order := cmp.Compare(sizes[a], sizes[b]); order != 0 {
				return order
			}
			return compareNumbers(*a.value, *b.value)
		}
	}
	names := make(map[*heading][]rune, len(headings))
	for _, h := range headings {
		if h.value != nil {
			names[h] = folded(*h.value)
		}
	}
	return func(a, b *heading) int { return compareNames(names[a], names[b]) }
}

// timeRank places what is no usual year at the ends.
func timeRank(text string) float64 {
	if at, ok := readable.Time(text); ok {
		return float64(at.UnixMicro())
	}
	if text == "-infinity" || strings.HasSuffix(text, " BC") {
		return math.Inf(-1)
	}
	return math.Inf(1)
}

// compareNumbers has the order of PostgreSQL, where NaN is the largest number.
func compareNumbers(a, b string) int {
	left, _ := read(a)
	right, _ := read(b)
	if left != nil && right != nil {
		return left.Cmp(right)
	}
	rank := func(text string, number *big.Rat) int {
		switch {
		case number != nil:
			return 1
		case text == "-Infinity":
			return 0
		case text == "Infinity":
			return 2
		}
		return 3
	}
	return rank(a, left) - rank(b, right)
}

// compareNames is close to the order that browsers have for English, with numbers inside of names by their size. Where it
// differs, for example for signs, only the order of a legend does. The names are folded.
func compareNames(left, right []rune) int {
	for len(left) > 0 && len(right) > 0 {
		one, afterOne := leadingNumber(left)
		other, afterOther := leadingNumber(right)
		if len(one) > 0 && len(other) > 0 {
			if order := cmp.Or(len(one)-len(other), slices.Compare(one, other)); order != 0 {
				return order
			}
			left, right = afterOne, afterOther
			continue
		}
		if order := cmp.Or(classOf(left[0])-classOf(right[0]), cmp.Compare(left[0], right[0])); order != 0 {
			return order
		}
		left, right = left[1:], right[1:]
	}
	return len(left) - len(right)
}

// folded is a name without accents, in small letters.
func folded(name string) []rune {
	return []rune(strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(name)))
}

// leadingNumber returns the digits at the beginning, without the zeros before them. The digit of a zero alone stays.
func leadingNumber(text []rune) (digits, rest []rune) {
	end := 0
	for end < len(text) && text[end] >= '0' && text[end] <= '9' {
		end++
	}
	start := 0
	for start < end-1 && text[start] == '0' {
		start++
	}
	return text[start:end], text[end:]
}

func classOf(r rune) int {
	switch {
	case unicode.IsSpace(r):
		return 0
	case unicode.IsPunct(r):
		return 1
	case unicode.IsDigit(r):
		return 3
	case unicode.IsLetter(r):
		return 4
	}
	return 2
}

// sorted returns headings in their natural order, with NULL at the end.
func sorted(headings []*heading, compare comparison) []*heading {
	headings = slices.Clone(headings)
	slices.SortStableFunc(headings, func(a, b *heading) int {
		switch {
		case a.value == nil:
			return 1
		case b.value == nil:
			return -1
		}
		return cmp.Or(compare(a, b), strings.Compare(*a.value, *b.value))
	})
	return headings
}

// areTogether reports whether the rows of each heading follow each other, so that the query decided their order.
func areTogether(byRow []*heading) bool {
	seen := map[*heading]bool{}
	for row, h := range byRow {
		if row > 0 && byRow[row-1] == h {
			continue
		}
		if seen[h] {
			return false
		}
		seen[h] = true
	}
	return true
}

// distinct returns each heading once, in the order in which they come.
func distinct(headings []*heading) []*heading {
	seen := map[*heading]bool{}
	var once []*heading
	for _, h := range headings {
		if !seen[h] {
			seen[h], once = true, append(once, h)
		}
	}
	return once
}

// directionOf returns 1 if every step between neighbours goes up, -1 if every step goes down, and 0 otherwise.
func directionOf(sequences [][]*heading, compare comparison) int {
	direction := 0
	for _, sequence := range sequences {
		var before *heading
		for _, h := range sequence {
			if h.value == nil {
				continue
			}
			if before != nil {
				step := max(-1, min(1, compare(h, before)))
				if step != 0 && direction != 0 && step != direction {
					return 0
				}
				direction = cmp.Or(step, direction)
			}
			before = h
		}
	}
	return direction
}

// merged returns one order for the headings of several sequences: what comes before a heading in any of them is placed first.
// agrees is whether each of them has this order, and isOnly whether no other order would do as well.
func merged(headings []*heading, sequences [][]*heading) (order []*heading, agrees, isOnly bool) {
	before := map[*heading][]*heading{}
	for _, sequence := range sequences {
		for i, h := range sequence {
			if i > 0 {
				before[h] = append(before[h], sequence[i-1])
			}
		}
	}
	type visit struct {
		heading *heading
		next    int
	}
	started := map[*heading]bool{}
	for _, first := range headings {
		if started[first] {
			continue
		}
		started[first] = true
		// A stack instead of a recursion, which long sequences would make too deep.
		for open := []visit{{first, 0}}; len(open) > 0; {
			top := &open[len(open)-1]
			if top.next == len(before[top.heading]) {
				order, open = append(order, top.heading), open[:len(open)-1]
				continue
			}
			previous := before[top.heading][top.next]
			top.next++
			if !started[previous] {
				started[previous] = true
				open = append(open, visit{previous, 0})
			}
		}
	}
	places := map[*heading]int{}
	for place, h := range order {
		places[h] = place
	}
	agrees, isOnly = true, true
	for place, h := range order {
		agrees = agrees && !slices.ContainsFunc(before[h], func(previous *heading) bool { return places[previous] >= place })
		isOnly = isOnly && (place == 0 || slices.Contains(before[h], order[place-1]))
	}
	return order, agrees, isOnly
}

// rowsInOrder returns the places in the order of the query if it has one: the rows of each follow each other, or every group has
// them in the same order. Otherwise dates and numbers, also as text, get their natural order, upwards or downwards as in
// the query. Other names never do, because the order of weekdays is not that of the alphabet.
func rowsInOrder(all, byRow, groups []*heading, columnType string) []*heading {
	if areTogether(byRow) {
		return all
	}
	var order []*heading
	ofGroups := map[*heading][]*heading{}
	for row, h := range byRow {
		if ofGroups[groups[row]] == nil {
			order = append(order, groups[row])
		}
		ofGroups[groups[row]] = append(ofGroups[groups[row]], h)
	}
	sequences, together := make([][]*heading, len(order)), true
	for i, group := range order {
		sequences[i], together = distinct(ofGroups[group]), together && areTogether(ofGroups[group])
	}
	ofQuery, agrees, isOnly := merged(all, sequences)
	hasOrder := agrees && together
	isSized := timeline.IsTemporal(columnType) || timeline.IsNumeric(columnType) || !slices.ContainsFunc(all, func(h *heading) bool {
		return h.value != nil && (*h.value == "" || (*h.value)[0] < '0' || (*h.value)[0] > '9')
	})
	switch {
	case hasOrder && (!isSized || isOnly):
		return ofQuery
	case !isSized:
		return all
	}
	var null, others []*heading
	for _, h := range all {
		if h.value == nil {
			null = append(null, h)
		} else {
			others = append(others, h)
		}
	}
	compare := compareAs(columnType, all)
	others = sorted(others, compare)
	if directionOf(sequences, compare) < 0 {
		slices.Reverse(others)
	}
	// NULL stays at the end where the query has it. A group with nothing else does not tell which one that is.
	withNull := slices.DeleteFunc(slices.Clone(sequences), func(sequence []*heading) bool {
		return len(sequence) < 2 || !slices.ContainsFunc(sequence, func(h *heading) bool { return h.value == nil })
	})
	if len(withNull) == 0 {
		withNull = [][]*heading{all}
	}
	if slices.ContainsFunc(withNull, func(sequence []*heading) bool { return sequence[0].value != nil }) {
		return append(others, null...)
	}
	return append(null, others...)
}

// combine makes one value of several, as the aggregates of PostgreSQL do it: NULL does not count, unless there is nothing
// else. An average has 30 digits more than its values, which are rounded when it is written.
func combine(values []*string, how string) *string {
	values = slices.DeleteFunc(slices.Clone(values), func(value *string) bool { return value == nil })
	switch {
	case len(values) == 0:
		return nil
	case how == "min":
		return slices.MinFunc(values, func(a, b *string) int { return compareNumbers(*a, *b) })
	case how == "max":
		return slices.MaxFunc(values, func(a, b *string) int { return compareNumbers(*a, *b) })
	case len(values) == 1:
		return values[0]
	}
	sum, digits, special := new(big.Rat), 0, ""
	for _, value := range values {
		number, scale := read(*value)
		switch {
		case number != nil:
			sum.Add(sum, number)
			digits = max(digits, scale)
		case special == "" || special == *value:
			special = *value
		default:
			special = "NaN" // Infinity and -Infinity together are not a number.
		}
	}
	text := special
	switch {
	case special != "":
	case how == "average":
		text = withoutZeros(sum.Quo(sum, big.NewRat(int64(len(values)), 1)).FloatString(digits + 30))
	default:
		text = sum.FloatString(digits)
	}
	return &text
}
