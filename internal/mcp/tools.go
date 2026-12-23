package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/catalog"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/runs"
	"github.com/Sealos/plotgres/internal/server"
)

// How much of something gets to the model. More would fill its memory, and nobody would read it.
const (
	maxFound    = 50
	maxTables   = 200
	maxDescribe = 20 // tables with their columns
	maxText     = 500
	maxComment  = 200 // of a table, and half of it of a column
	// maxAnswer is for everything but the rows, which have their own limits.
	maxAnswer = 60_000
)

var rowLimits = runs.CollectLimits{Rows: 100, Bytes: 40_000, Value: 1000}

// tool is something that a model can use.
type tool struct {
	name, title, description string
	scope                    server.Scope
	// role is the lowest role that can use it.
	editor bool
	input  object
	run    func(*Service, *http.Request, json.RawMessage) (any, error)
}

func text(description string) object { return object{"type": "string", "description": description} }

func input(required []string, properties object) object {
	return object{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
}

var valuesInput = object{"type": "object", "additionalProperties": object{"type": []string{"string", "null"}},
	"description": "Values of the parameters by name, always as text, such as \"2026-01-31\" or \"5\". What is left out has its default."}

func tools() []tool {
	return []tool{
		{"search", "Find questions and dashboards", "Finds saved questions and dashboards by the words in their names, descriptions and tags. Without words, it lists all of them. At most 50. " + asData,
			server.ScopeReadLibrary, false, input([]string{}, object{"query": text("Words to look for.")}), (*Service).search},
		{"get_question", "Read a question", "Describes a saved question: what it is for, its parameters and, if you may see it, its SQL. " + asData,
			server.ScopeReadLibrary, false, input([]string{"id"}, object{"id": text("The identifier of the question.")}), (*Service).getQuestion},
		{"get_dashboard", "Read a dashboard", "Lists the texts and the questions of a dashboard. Run the questions with run_question. " + asData,
			server.ScopeReadLibrary, false, input([]string{"id"}, object{"id": text("The identifier of the dashboard.")}), (*Service).getDashboard},
		{"run_question", "Run a question", fmt.Sprintf("Runs a saved question and returns the first rows, at most %d. %s", rowLimits.Rows, asData),
			server.ScopeReadLibrary, false, input([]string{"id"}, object{"id": text("The identifier of the question."), "values": valuesInput}), (*Service).runQuestion},
		{"list_connections", "List connections", "Lists the databases that you may use, with what you may do there: view runs saved questions, explore also reads the schema, sql also runs SQL.",
			"", false, input([]string{}, object{}), (*Service).listConnections},
		{"get_schema", "Read the tables of a database", "Without tables, it lists the names of all tables. With tables, it describes their columns and keys. " + asData,
			server.ScopeReadSchema, true, input([]string{"connection_id"}, object{"connection_id": text("The identifier of the connection."),
				"tables": object{"type": "array", "items": object{"type": "string"}, "description": fmt.Sprintf("Names with their schema, such as public.orders. At most %d.", maxDescribe)}}), (*Service).getSchema},
		{"run_sql", "Run SQL", fmt.Sprintf("Runs one read-only PostgreSQL query and returns the first rows, at most %d. Aggregate in SQL instead of reading many rows. %s", rowLimits.Rows, asData),
			server.ScopeRunSQL, true, input([]string{"connection_id", "sql"}, object{"connection_id": text("The identifier of the connection."), "sql": text("One SELECT statement.")}), (*Service).runSQL},
	}
}

// allows reports whether a token has the scope for a tool. Which connections it may use is decided when it
// runs.
func (t tool) allows(token server.Token) bool { return t.scope == "" || token.Has(t.scope) }

// toolsFor leaves out the tools that a token could not use anyway.
func (s *Service) toolsFor(token server.Token) []object {
	listed := []object{}
	for _, t := range tools() {
		if !t.allows(token) {
			continue
		}
		listed = append(listed, object{"name": t.name, "title": t.title, "description": t.description, "inputSchema": t.input,
			"annotations": object{"title": t.title, "readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}})
	}
	return listed
}

// use runs a tool. What a person would read as an error of their request is a result, so that the model can
// correct itself.
func (s *Service) use(w http.ResponseWriter, r *http.Request, p params) (object, error) {
	all, token, user := tools(), *server.CurrentToken(r.Context()), server.CurrentUser(r.Context())
	i := slices.IndexFunc(all, func(t tool) bool { return t.name == p.Name })
	if i < 0 {
		return nil, &rpcError{http.StatusOK, codeInvalidParams, "There is no such tool.", nil}
	}
	t := all[i]
	if !t.allows(token) {
		server.ChallengeScope(w, t.scope)
		refused := server.ErrScope(t.scope)
		return nil, &rpcError{refused.Status, codeInvalidRequest, refused.Message, nil}
	}
	arguments := p.Arguments
	if len(arguments) == 0 {
		arguments = json.RawMessage("{}")
	}
	var answer any
	err := error(server.ErrRoleTooLow)
	if !t.editor || user.Role != server.RoleViewer {
		answer, err = t.run(s, r, arguments)
	}
	known, failed := new(server.APIError), new(runs.CollectError)
	switch {
	case errors.As(err, &known):
		return toolError(known.Message), nil
	case errors.As(err, &failed):
		return toolError(failed.Message), nil
	case err != nil:
		return nil, err
	}
	encoded := &bytes.Buffer{}
	encoder := json.NewEncoder(encoded)
	encoder.SetEscapeHTML(false) // No browser reads it, and < is shorter.
	if err := encoder.Encode(answer); err != nil {
		return nil, err
	}
	return object{"content": []object{{"type": "text", "text": strings.TrimSpace(encoded.String())}}, "isError": false}, nil
}

func toolError(message string) object {
	return object{"content": []object{{"type": "text", "text": message}}, "isError": true}
}

// read decodes the arguments of a tool.
func read(arguments json.RawMessage, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(arguments))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return server.Invalid("invalid_arguments", "The arguments do not fit the schema of this tool.")
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return server.Invalid("invalid_arguments", "The arguments must be one object.")
	}
	return nil
}

// shorten cuts a text that somebody wrote.
func shorten(text string, most int) string {
	if utf8.RuneCountInString(text) <= most {
		return text
	}
	return string([]rune(text)[:most]) + "…"
}

type found struct {
	Kind        library.Kind `json:"kind"`
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Description string       `json:"description,omitempty"`
	Connection  string       `json:"connection,omitempty"`
	Tags        []string     `json:"tags,omitempty"`
}

func (s *Service) search(r *http.Request, arguments json.RawMessage) (any, error) {
	var in struct {
		Query string `json:"query"`
	}
	if err := read(arguments, &in); err != nil {
		return nil, err
	}
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	listed, err := s.questions.List(ctx, user)
	if err != nil {
		return nil, err
	}
	boards, err := s.dashboards.List(ctx, user)
	if err != nil {
		return nil, err
	}
	all := []found{}
	for _, d := range boards {
		all = append(all, found{library.Dashboard, d.ID, d.Name, shorten(d.Description, maxText), "", d.Tags})
	}
	for _, q := range listed {
		all = append(all, found{library.Question, q.ID, q.Name, shorten(q.Description, maxText), q.Connection.Name, q.Tags})
	}
	if strings.TrimSpace(in.Query) != "" {
		if all, err = s.matching(ctx, user, in.Query, all); err != nil {
			return nil, err
		}
	}
	return struct {
		Total int     `json:"total"`
		Cut   string  `json:"cut,omitempty"`
		Items []found `json:"items"`
	}{len(all), cutNote(len(all), maxFound, "items", "Look for more exact words."), all[:min(len(all), maxFound)]}, nil
}

// matching returns those of the items that have the words, the best first.
func (s *Service) matching(ctx context.Context, user server.User, query string, all []found) ([]found, error) {
	matches, err := s.library.Find(ctx, user, query, library.Everything)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]found, len(all))
	for _, item := range all {
		byID[item.ID] = item
	}
	chosen := []found{}
	for _, match := range matches {
		if item, ok := byID[match.ID]; ok {
			chosen = append(chosen, item)
		}
	}
	return chosen, nil
}

// cutNote says that something is missing, or is empty.
func cutNote(total, most int, what, advice string) string {
	if total <= most {
		return ""
	}
	return fmt.Sprintf("Only the first %d of %d %s are here. %s", most, total, what, advice)
}

func readID(arguments json.RawMessage) (string, error) {
	var in struct {
		ID string `json:"id"`
	}
	if err := read(arguments, &in); err != nil {
		return "", err
	}
	return access.ParseID(in.ID)
}

func (s *Service) getQuestion(r *http.Request, arguments json.RawMessage) (any, error) {
	id, err := readID(arguments)
	if err != nil {
		return nil, err
	}
	q, err := s.questions.Get(r, id)
	if err != nil {
		return nil, err
	}
	answer := struct {
		ID          string                 `json:"id"`
		Name        string                 `json:"name"`
		Description string                 `json:"description"`
		Connection  questions.Named        `json:"connection"`
		Parameters  []parameters.Parameter `json:"parameters"`
		SQL         *string                `json:"sql,omitempty"`
	}{q.ID, q.Name, q.Description, q.Connection, q.Parameters, q.SQL}
	if q.SQL != nil {
		sql := shorten(*q.SQL, maxAnswer/4)
		answer.SQL = &sql
	}
	return answer, nil
}

func (s *Service) getDashboard(r *http.Request, arguments json.RawMessage) (any, error) {
	id, err := readID(arguments)
	if err != nil {
		return nil, err
	}
	d, err := s.dashboards.Get(r, id)
	if err != nil {
		return nil, err
	}
	type card struct {
		Title    string           `json:"title,omitempty"`
		Text     string           `json:"text,omitempty"`
		Question *questions.Named `json:"question,omitempty"`
		Status   string           `json:"status,omitempty"`
	}
	cards := []card{}
	for _, c := range d.Cards {
		shown := card{Title: c.Title, Text: shorten(c.Body, maxText)}
		if c.Question != nil {
			shown.Question = &questions.Named{ID: c.Question.ID, Name: c.Question.Name}
		} else if c.Kind == "question" {
			shown.Status = c.Status
		}
		cards = append(cards, shown)
	}
	return struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description"`
		Cards       []card `json:"cards"`
	}{d.ID, d.Name, d.Description, cards}, nil
}

func (s *Service) listConnections(r *http.Request, arguments json.RawMessage) (any, error) {
	if err := read(arguments, &struct{}{}); err != nil {
		return nil, err
	}
	listed, err := s.connections.List(r.Context(), server.CurrentUser(r.Context()))
	if err != nil {
		return nil, err
	}
	return object{"connections": listed}, nil
}

// rows are what a model gets of a result.
type rows struct {
	Columns  []string    `json:"columns"`
	Rows     [][]*string `json:"rows"`
	RowCount int         `json:"row_count"`
	Cut      string      `json:"cut,omitempty"`
}

func (s *Service) collect(r *http.Request, ask runs.Ask) (any, error) {
	c, err := s.runs.Collect(r, ask, rowLimits)
	if err != nil {
		return nil, err
	}
	var cut []string
	if c.CutRows {
		cut = append(cut, fmt.Sprintf("Only the first %d rows are here, and there are more. Do not take them for all of the result.", len(c.Rows)))
	}
	if c.CutValues {
		cut = append(cut, "Values that end with … are cut.")
	}
	return rows{append([]string{}, c.Header...), c.Rows, len(c.Rows), strings.Join(cut, " ")}, nil
}

func (s *Service) runQuestion(r *http.Request, arguments json.RawMessage) (any, error) {
	var in struct {
		ID     string            `json:"id"`
		Values parameters.Values `json:"values"`
	}
	if err := read(arguments, &in); err != nil {
		return nil, err
	}
	id, err := access.ParseID(in.ID)
	if err != nil {
		return nil, err
	}
	return s.collect(r, runs.Ask{QuestionID: id, Values: in.Values})
}

func (s *Service) runSQL(r *http.Request, arguments json.RawMessage) (any, error) {
	var in struct {
		ConnectionID string `json:"connection_id"`
		SQL          string `json:"sql"`
	}
	if err := read(arguments, &in); err != nil {
		return nil, err
	}
	id, err := access.ParseID(in.ConnectionID)
	if err != nil {
		return nil, err
	}
	return s.collect(r, runs.Ask{ConnectionID: id, SQL: in.SQL})
}

type tableName struct {
	Name          string       `json:"name"`
	Kind          catalog.Kind `json:"kind"`
	Comment       string       `json:"comment,omitempty"`
	EstimatedRows *int64       `json:"estimated_rows,omitempty"`
}

type tableDetails struct {
	tableName
	Columns     []string `json:"columns"`
	PrimaryKey  []string `json:"primary_key,omitempty"`
	ForeignKeys []string `json:"foreign_keys,omitempty"`
}

func (s *Service) getSchema(r *http.Request, arguments json.RawMessage) (any, error) {
	var in struct {
		ConnectionID string   `json:"connection_id"`
		Tables       []string `json:"tables"`
	}
	if err := read(arguments, &in); err != nil {
		return nil, err
	}
	id, err := access.ParseID(in.ConnectionID)
	if err != nil {
		return nil, err
	}
	if len(in.Tables) > maxDescribe {
		return nil, server.Invalid("too_many_tables", fmt.Sprintf("Ask for at most %d tables at once.", maxDescribe))
	}
	known, err := s.catalog.Get(r, id)
	if err != nil {
		return nil, err
	}
	names, described, size, left := []tableName{}, []tableDetails{}, 0, []string{}
	for _, schema := range known.Schemas {
		for _, t := range schema.Tables {
			name := tableName{schema.Name + "." + t.Name, t.Kind, shorten(t.Comment, maxComment), t.EstimatedRows}
			names = append(names, name)
			if !slices.Contains(in.Tables, name.Name) {
				continue
			}
			details := detailsOf(name, t)
			encoded, err := json.Marshal(details)
			if err != nil {
				return nil, err
			}
			if size += len(encoded); size > maxAnswer && len(described) > 0 {
				left = append(left, name.Name)
				continue
			}
			described = append(described, details)
		}
	}
	if len(in.Tables) == 0 {
		return struct {
			Total  int         `json:"total"`
			Cut    string      `json:"cut,omitempty"`
			Tables []tableName `json:"tables"`
		}{len(names), cutNote(len(names), maxTables, "tables", "Ask for the others by name, if you know them."), names[:min(len(names), maxTables)]}, nil
	}
	if len(described) == 0 {
		return nil, server.Invalid("unknown_tables", "None of these tables is there. Write names as schema.table, as in the list of all tables.")
	}
	cut := ""
	if len(left) > 0 {
		cut = "The answer would be too long, so these are missing: " + strings.Join(left, ", ") + ". Ask for them alone."
	}
	return struct {
		Cut    string         `json:"cut,omitempty"`
		Tables []tableDetails `json:"tables"`
	}{cut, described}, nil
}

func detailsOf(name tableName, t catalog.Table) tableDetails {
	details := tableDetails{tableName: name, PrimaryKey: t.PrimaryKey}
	for i, c := range t.Columns {
		if i == maxTables {
			details.Columns = append(details.Columns, fmt.Sprintf("… and %d more", len(t.Columns)-i))
			break
		}
		column := c.Name + " " + c.Type
		if !c.Nullable {
			column += " not null"
		}
		if c.Comment != "" {
			column += " -- " + shorten(c.Comment, maxComment/2)
		}
		details.Columns = append(details.Columns, column)
	}
	for _, k := range t.ForeignKeys {
		details.ForeignKeys = append(details.ForeignKeys, fmt.Sprintf("(%s) -> %s.%s (%s)",
			strings.Join(k.Columns, ", "), k.References.Schema, k.References.Table, strings.Join(k.References.Columns, ", ")))
	}
	return details
}
