package importing

import (
	"slices"
	"strings"
	"unicode"

	"github.com/Sealos/plotgres/internal/connections"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
)

// Product is where something comes from.
type Product string

// The products, as they are stored.
const (
	Metabase Product = "metabase"
	Redash   Product = "redash"
)

func (p Product) name() string {
	if p == Redash {
		return "Redash"
	}
	return "Metabase"
}

// found is everything that a reader made of the answers of a product. What follows does not know the product. All
// identifiers are those that things have there.
type found struct {
	Product Product
	Version string
	// Instance is what the installation calls itself, or empty.
	Instance    string
	Connections []*foundConnection
	Questions   []*foundQuestion
	Dashboards  []*foundDashboard
	// Other has what is there and is never imported, in sentences.
	Other []string
}

// note is something that a person should know. Todo is what they can do about it, or empty.
type note struct {
	Text string `json:"text"`
	Todo string `json:"todo,omitempty"`
}

// Result says how well something fits.
type Result string

// The results, the best first.
const (
	Converted    Result = "converted"
	Approximated Result = "approximated"
	Skipped      Result = "skipped"
)

// item is what questions and dashboards have in common.
type item struct {
	ID          string
	Name        string
	Description string
	// Folder is the path of the names of the folders, from the top.
	Folder []string
	Tags   []string
	// Private is why not everybody could see it there, or empty.
	Private string
	// Why is the reason if it cannot be imported.
	Why   *note
	Notes []note
}

func (i *item) approximate(text, todo string) {
	if n := (note{text, todo}); !slices.Contains(i.Notes, n) {
		i.Notes = append(i.Notes, n)
	}
}

// skip keeps the first reason.
func (i *item) skip(text, todo string) {
	if i.Why == nil {
		i.Why = &note{text, todo}
	}
}

func (i *item) result() Result {
	switch {
	case i.Why != nil:
		return Skipped
	case len(i.Notes) > 0:
		return Approximated
	}
	return Converted
}

type foundConnection struct {
	ID       string
	Name     string
	Host     string
	Port     int
	Database string
	Username string
	TLSMode  string
	// Tunnel is the SSH server through which the database is reached, or empty. The same address behind another one is another
	// database.
	Tunnel string
	// TimeZone and FirstWeekday are empty if the product does not say them.
	TimeZone     string
	FirstWeekday string
	Notes        []note
	// draft is what would be created, and problem why it cannot be.
	draft   connections.Draft
	problem string
}

type foundQuestion struct {
	item
	ConnectionID string
	// Origin is the query, if one can become several questions. When one of these is gone there, a new one takes its place.
	Origin string
	SQL    string
	// Parameters can have a list from another question. Its QuestionID is then the one there.
	Parameters    []parameters.Parameter
	Visualization questions.Visualization
	// boxNotes are for the report if it stays a box plot.
	boxNotes []string
}

func (q *foundQuestion) parameter(name string) (parameters.Parameter, bool) {
	i := slices.IndexFunc(q.Parameters, func(p parameters.Parameter) bool { return p.Name == name })
	if i < 0 {
		return parameters.Parameter{}, false
	}
	return q.Parameters[i], true
}

type foundDashboard struct {
	item
	RefreshSeconds *int
	Filters        []parameters.Parameter
	// FilterIDs has what the product calls the filters, by their names here. Redash knows them only by their names.
	FilterIDs map[string]string
	Tabs      []string
	Cards     []foundCard
}

// foundCard shows a question, or a text if it has no QuestionID.
type foundCard struct {
	ID         string
	QuestionID string
	Title      string
	Text       string
	// Format is that of the text.
	Format dashboards.Format
	// Tab is the name of the one that the card is on, if there are any.
	Tab string
	// Parameters has the name of the filter for each parameter that has one.
	Parameters          map[string]string
	X, Y, Width, Height int
}

// cut shortens a text that would not fit.
func cut(text string, most int) string {
	runes := []rune(text)
	if len(runes) <= most {
		return text
	}
	return strings.TrimSpace(string(runes[:most-1])) + "…"
}

// oneLine is for names, which can have line breaks elsewhere.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// unit is a text beside a number. A space at its start or its end belongs to it.
func unit(text string) string {
	text = strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return ' '
		}
		return c
	}, text)
	runes := []rune(text)
	return string(runes[:min(len(runes), 20)])
}

// clean makes names and descriptions fit into Plotgres.
func (i *item) clean() {
	i.Name = cut(oneLine(i.Name), 200)
	if i.Name == "" {
		i.Name = "Without a name"
	}
	if text := strings.TrimSpace(strings.ReplaceAll(i.Description, "\x00", "")); len([]rune(text)) > 2000 {
		i.Description = cut(text, 2000)
		i.approximate("The description is longer than 2,000 characters and was cut.", "")
	} else {
		i.Description = text
	}
	tags := []string{}
	for _, tag := range i.Tags {
		if tag = strings.ToLower(cut(oneLine(tag), 50)); tag != "" && !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
	}
	slices.Sort(tags)
	i.Tags = tags[:min(len(tags), 20)]
	path := i.Folder
	i.Folder = []string{}
	for _, name := range path {
		if name = cut(oneLine(name), 100); name != "" {
			i.Folder = append(i.Folder, name)
		}
	}
}
