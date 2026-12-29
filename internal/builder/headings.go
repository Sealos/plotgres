package builder

import (
	"fmt"
	"strings"
)

// Heading is how people read a column of the result. Its name stays what SQL, files and the
// settings of charts and alerts use.
type Heading struct {
	Name string
	// Title is empty if the name says it already: that of a column as it is, or one that a person
	// chose.
	Title string
	// Period is what the dates of the column were cut to, or empty.
	Period TimeBucket
}

var aggregateTitles = map[Aggregate]string{
	Count: "Number of values of ", CountDistinct: "Different values of ", Sum: "Sum of ", Average: "Average of ", Minimum: "Minimum of ", Maximum: "Maximum of ",
}

var windowTitles = map[WindowFunction]string{
	RunningTotal: ", running total", Change: ", change since the period before", PercentOfTotal: ", percent of the total",
	ChangePercent: ", change since the period before in percent", PercentOfPeriod: ", percent of the period", Rank: ", rank from the largest",
}

// Headings returns those of a definition. It needs no catalog, so the definition is not checked.
func Headings(d Definition) []Heading { return headingsOf(d, true) }

// HeadingsForVisitors returns the same for people outside: of a value inside JSON, the titles have only its own name,
// and not where it is in the document.
func HeadingsForVisitors(d Definition) []Heading { return headingsOf(d, false) }

func headingsOf(d Definition, withPaths bool) []Heading {
	if d.Cohort != nil {
		return cohortHeadings(d.Cohort.Period)
	}
	if d.Histogram != nil {
		of := d.Histogram.Field
		if at := len(of.JSONPath); at > 0 && !withPaths {
			of.Column, of.JSONPath = of.JSONPath[at-1], nil
		}
		return binHeadings(of)
	}
	if d.Box != nil {
		of := Column{Field: d.Box.Field}
		if at := len(of.JSONPath); at > 0 && !withPaths {
			of.Column, of.JSONPath = of.JSONPath[at-1], nil
		}
		groups := d
		groups.Box = nil
		headings := headingsOf(groups, withPaths)
		if len(d.Columns) == 1 { // More are refused, see box.
			plain := headings[0].Name
			if headings[0].Name = (&compiler{definition: d}).names([]expression{{name: plainName(d.Columns[0])}})[0]; headings[0].Name != plain && headings[0].Title == "" {
				headings[0].Title = plain // The number at its end says nothing to people.
			}
		}
		return append(headings, boxHeadings(of)...)
	}
	named := make([]expression, len(d.Columns))
	headings := make([]Heading, len(d.Columns))
	used := map[string]int{}
	read := map[string]Heading{} // the columns of the question that it reads
	if d.Source.Nested != nil {
		for _, heading := range headingsOf(d.Source.Nested.Definition, withPaths) {
			read[heading.Name] = heading
		}
	}
	for i, c := range d.Columns {
		named[i].name = plainName(c)
		headings[i].Period = c.TimeBucket
		if from := read[c.Column]; c.Alias == d.Source.Alias && c.TimeBucket == "" && c.Aggregate == "" { // It says the same as there.
			headings[i].Period = from.Period
			if c.Label == "" {
				headings[i].Title = from.Title
			}
		}
		if c.Label != "" || c.TimeBucket == "" && c.Aggregate == "" {
			continue
		}
		if at := len(c.JSONPath); at > 0 && !withPaths {
			c.Column, c.JSONPath = c.JSONPath[at-1], nil
		}
		title := titleOf(c)
		if used[title]++; used[title] > 1 {
			title = fmt.Sprintf("%s (%d)", title, used[title])
		}
		headings[i].Title = title
	}
	for i, name := range (&compiler{definition: d}).names(named) {
		headings[i].Name = name
	}
	return headings
}

// plainName is what names makes the name of a column from, as column and windows give it.
func plainName(c Column) string {
	name := c.Column + c.Formula
	if len(c.JSONPath) > 0 {
		name = c.JSONPath[len(c.JSONPath)-1]
	}
	switch {
	case c.TimeBucket != "":
		return name + "_" + string(c.TimeBucket)
	case c.Aggregate == "":
		return name
	}
	if whole := string(c.Aggregate); c.Column == "" && c.Formula == "" {
		name = whole
	} else {
		name = whole + "_" + name
	}
	if c.WindowFunction != "" {
		name += "_" + string(c.WindowFunction)
	}
	return name
}

func titleOf(c Column) string {
	field := strings.TrimSpace(strings.ReplaceAll(strings.Join(append([]string{c.Column + c.Formula}, c.JSONPath...), " › "), "_", " "))
	switch {
	case c.TimeBucket != "":
		period := string(c.TimeBucket)
		return strings.ToUpper(period[:1]) + period[1:] + " of " + field
	case c.Column == "" && c.Formula == "":
		return "Number of rows" + windowTitles[c.WindowFunction]
	}
	return aggregateTitles[c.Aggregate] + field + windowTitles[c.WindowFunction]
}
