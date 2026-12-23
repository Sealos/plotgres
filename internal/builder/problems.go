package builder

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Missing reports whether one of the problems is a table or a column that the catalog
// does not have. The database, or what the role may read, may have changed.
func (e Errors) Missing() bool {
	return slices.ContainsFunc(e, func(problem Error) bool { return problem.missing != "" })
}

// subjects are what the last name in a part is called in a sentence.
var subjects = map[string]string{
	"alias":           "The table",
	"left_alias":      "The table on the left",
	"schema":          "The table",
	"table":           "The table",
	"type":            "The type",
	"left_columns":    "The columns to join",
	"right_columns":   "The columns to join",
	"columns":         "The question",
	"joins":           "The list of joined tables",
	"filters":         "The list of filters",
	"sorts":           "The list of sorts",
	"parameters":      "The list of parameters",
	"column":          "The column",
	"json_path":       "The path",
	"json_type":       "The type",
	"time_bucket":     "The time period",
	"aggregate":       "The calculation",
	"window_function": "The comparison",
	"label":           "The name",
	"name":            "The name",
	"operator":        "The condition",
	"operands":        "The filter",
	"parameter":       "The parameter",
	"row_limit":       "The number of rows",
	"each_element":    "Each value of a list",
	"fill_periods":    "Showing periods without rows",
}

// elements are the same for one entry of a list.
var elements = map[string]string{"operands": "The value", "left_columns": "The column", "right_columns": "The column", "json_path": "The key"}

var partPattern = regexp.MustCompile(`([a-z_]+)(\[\d+\])?$`)

// Sentence says what is wrong for people who see the part it is about.
func (e Error) Sentence() string {
	names := partPattern.FindStringSubmatch(e.Part)
	if names == nil {
		return e.Part + " " + e.Message + "."
	}
	subject, ok := subjects[names[1]]
	if names[2] != "" {
		subject, ok = elements[names[1]]
	}
	if !ok {
		subject = "This"
	}
	if e.missing != "" {
		subject += " " + strconv.Quote(e.missing)
	}
	return subject + " " + e.Message + "."
}

var placePattern = regexp.MustCompile(`^(joins|columns|filters|sorts|parameters)\[(\d+)\]`)

// Explain says what is wrong, and where, for people who do not see the part.
func (e Error) Explain() string {
	place := placePattern.FindStringSubmatch(e.Part)
	if place == nil || e.missing != "" { // The name says enough.
		return e.Sentence()
	}
	index, err := strconv.Atoi(place[2])
	if err != nil {
		return e.Sentence()
	}
	kind := map[string]string{"joins": "Joined table", "columns": "Column", "filters": "Filter", "sorts": "Sort", "parameters": "Parameter"}[place[1]]
	return fmt.Sprintf("%s %d: %s", kind, index+1, e.Sentence())
}

// Explain says what is wrong for people who do not see the parts, with at most three
// different sentences.
func (e Errors) Explain() string {
	explained := make([]string, 0, 3)
	for _, problem := range e {
		if sentence := problem.Explain(); !slices.Contains(explained, sentence) {
			if len(explained) == cap(explained) {
				return strings.Join(explained, " ") + " There are more problems."
			}
			explained = append(explained, sentence)
		}
	}
	return strings.Join(explained, " ")
}
