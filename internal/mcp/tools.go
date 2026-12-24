package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/catalog"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/runs"
	"github.com/Sealos/plotgres/internal/server"
)

// The answer as a whole has a limit too, see answer.encode.
const (
	maxFound    = 50
	maxTables   = 200 // in the list of their names
	maxDescribe = 20  // tables with their columns
	maxText     = 500
	maxChoices  = 20  // of a list of values
	maxComment  = 200 // of a table, and half of it of a column

	maxChoiceBytes = 4000 // of a list of values
)

var rowLimits = runs.CollectLimits{Rows: 100, Bytes: 40_000, Value: 1000}

// tool is something that a model can use.
type tool struct {
	name, title, description string
	// scopes are those that it needs, all of them.
	scopes []server.Scope
	// does is what it changes.
	does effect
	// editor is whether a viewer cannot use it.
	editor bool
	// parts are those of its answer of which a request can ask for the rest, see piece.
	parts []string
	input object
	run   func(*Service, *http.Request, json.RawMessage) (answer, error)
}

// effect says what a tool does to what is there, so that an application can ask people first. It only tells: what is
// allowed is decided elsewhere.
type effect int

const (
	reads effect = iota
	// adds is for what makes something new, and changes nothing that is there.
	adds
	changes
)

func (e effect) annotations(title string) object {
	// To repeat a change does nothing more: it needs the version from before, or says what should be.
	return object{"title": title, "readOnlyHint": e == reads, "destructiveHint": e == changes, "idempotentHint": e != adds, "openWorldHint": false}
}

func text(description string) object { return object{"type": "string", "description": description} }

func input(required []string, properties object) object {
	return object{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
}

var valuesInput = object{"type": "object", "additionalProperties": object{"type": []string{"string", "array", "null"}, "items": object{"type": "string"}},
	"description": "Values of the parameters by name, always as text, such as \"2026-01-31\" or \"5\". What is left out has its default. " +
		"A parameter with multiple can have a list of texts. One of the type period has a word such as \"last-7-days\", \"last-3-months-including-current\", \"this-year\" or \"yesterday\", " +
		"or days such as \"2026-01-01..2026-01-31\". If its choices have only, no other value is accepted."}

func tools() []tool { return append(readingTools(), buildingTools()...) }

func readingTools() []tool {
	return []tool{
		{name: "search", title: "Find questions and dashboards", description: fmt.Sprintf("Finds saved questions and dashboards by the words in their names, descriptions and tags. Without words, it lists all of them. At most %d at once. %s", maxFound, asData),
			scopes: []server.Scope{server.ScopeReadLibrary}, parts: []string{"items"}, input: input([]string{}, object{"query": text("Words to look for.")}), run: (*Service).search},
		{name: "get_question", title: "Read a question", description: "Describes a saved question: what it is for, its parameters, how it is drawn, its version and, if you may see it, its SQL or its definition. " + asData,
			scopes: []server.Scope{server.ScopeReadLibrary}, parts: []string{"parameters", "sql", "definition", "visualization", "alerts"}, input: input([]string{"id"}, object{"id": text("The identifier of the question.")}), run: (*Service).getQuestion},
		{name: "get_dashboard", title: "Read a dashboard", description: "Lists the texts, the questions and the filters of a dashboard, with its version. Run the questions with run_question. " + asData,
			scopes: []server.Scope{server.ScopeReadLibrary}, parts: []string{"cards", "filters"}, input: input([]string{"id"}, object{"id": text("The identifier of the dashboard.")}), run: (*Service).getDashboard},
		{name: "run_question", title: "Run a question", description: fmt.Sprintf("Runs a saved question and returns the first rows, at most %d. %s", rowLimits.Rows, asData),
			scopes: []server.Scope{server.ScopeReadLibrary}, input: input([]string{"id"}, object{"id": text("The identifier of the question."), "values": valuesInput}), run: (*Service).runQuestion},
		{name: "list_connections", title: "List connections", description: "Lists the databases that you may use, with what you may do there: view runs saved questions, explore also reads the schema and builds questions without SQL, sql also runs SQL. " + asData,
			parts: []string{"connections"}, input: input([]string{}, object{}), run: (*Service).listConnections},
		{name: "get_schema", title: "Read the tables of a database", description: "Without tables, it lists the names of all tables. With tables, it describes their columns and keys. " + asData,
			scopes: []server.Scope{server.ScopeReadSchema}, editor: true, parts: []string{"tables", "columns", "foreign_keys"}, input: input([]string{"connection_id"}, object{"connection_id": text("The identifier of the connection."),
				"tables": object{"type": "array", "items": object{"type": "string"}, "description": fmt.Sprintf("Names with their schema, such as public.orders. At most %d.", maxDescribe)}}), run: (*Service).getSchema},
		{name: "run_sql", title: "Run SQL", description: fmt.Sprintf("Runs one read-only PostgreSQL query and returns the first rows, at most %d. Aggregate in SQL instead of reading many rows. %s", rowLimits.Rows, asData),
			scopes: []server.Scope{server.ScopeRunSQL}, editor: true, input: input([]string{"connection_id", "sql"}, object{"connection_id": text("The identifier of the connection."), "sql": text("One SELECT statement.")}), run: (*Service).runSQL},
	}
}

// schema is the description of the arguments. Those for the rest of a long answer are the same for every tool.
func (t tool) schema() object {
	if len(t.parts) == 0 {
		return t.input
	}
	properties := maps.Clone(t.input["properties"].(object))
	properties["part"] = object{"type": "string", "enum": t.parts, "description": "Only for the rest of an answer that was too long: the part to go on with."}
	properties["skip"] = object{"type": "integer", "minimum": 0, "description": "How much of that part you have already. The answer says it."}
	whole := maps.Clone(t.input)
	whole["properties"] = properties
	return whole
}

// pieceOf takes the arguments of schema away from those of the tool itself.
func (t tool) pieceOf(arguments json.RawMessage) (json.RawMessage, piece, error) {
	var (
		asked  piece
		fields map[string]json.RawMessage
	)
	if len(t.parts) == 0 || json.Unmarshal(arguments, &fields) != nil {
		return arguments, asked, nil // The tool itself refuses what is wrong.
	}
	_, hasPart := fields["part"]
	_, hasSkip := fields["skip"]
	if !hasPart && !hasSkip {
		return arguments, asked, nil
	}
	if hasPart && json.Unmarshal(fields["part"], &asked.Part) != nil || hasSkip && json.Unmarshal(fields["skip"], &asked.Skip) != nil ||
		asked.Skip < 0 || !slices.Contains(t.parts, asked.Part) {
		return nil, asked, server.Invalid("invalid_arguments", "Take part and skip from the answer before. The part can be: "+strings.Join(t.parts, ", ")+".")
	}
	delete(fields, "part")
	delete(fields, "skip")
	rest, err := json.Marshal(fields)
	return rest, asked, err
}

// allows reports whether a token has the scopes for a tool. Which connections it may use is decided when it
// runs.
func (t tool) allows(token server.Token) bool { return len(t.missing(token)) == 0 }

func (t tool) missing(token server.Token) []server.Scope {
	return slices.DeleteFunc(slices.Clone(t.scopes), token.Has)
}

// toolsFor leaves out the tools that a token could not use anyway.
func (s *Service) toolsFor(token server.Token) []object {
	listed := []object{}
	for _, t := range tools() {
		if !t.allows(token) {
			continue
		}
		listed = append(listed, object{"name": t.name, "title": t.title, "description": t.description, "inputSchema": t.schema(),
			"annotations": t.does.annotations(t.title)})
	}
	return listed
}

// use runs a tool. What a person would read as an error of their request is a result, so that the model can
// correct itself.
func (s *Service) use(w http.ResponseWriter, r *http.Request, p params) (object, error) {
	all, token := tools(), *server.CurrentToken(r.Context())
	i := slices.IndexFunc(all, func(t tool) bool { return t.name == p.Name })
	if i < 0 {
		return nil, &rpcError{http.StatusOK, codeInvalidParams, "There is no such tool.", nil}
	}
	t := all[i]
	if missing := t.missing(token); len(missing) > 0 {
		server.ChallengeScope(w, t.scopes...)
		if address := s.signIn(r.Context()); address != "" { // So an application can ask its person for more.
			w.Header().Set("WWW-Authenticate", w.Header().Get("WWW-Authenticate")+`, resource_metadata="`+address+`"`)
		}
		refused := server.ErrScope(missing[0])
		return nil, &rpcError{refused.Status, codeInvalidRequest, refused.Message, nil}
	}
	arguments := p.Arguments
	if len(arguments) == 0 {
		arguments = json.RawMessage("{}")
	}
	content, err := t.answer(s, r, arguments)
	known, failed := new(server.APIError), new(runs.CollectError)
	switch {
	case errors.As(err, &known):
		return result(encodeError(known.Message), true), nil
	case errors.As(err, &failed):
		return result(encodeError(failed.Message), true), nil
	case err != nil:
		return nil, err
	}
	return result(content, false), nil
}

func (t tool) answer(s *Service, r *http.Request, arguments json.RawMessage) (string, error) {
	if t.editor && server.CurrentUser(r.Context()).Role == server.RoleViewer {
		return "", server.ErrRoleTooLow
	}
	arguments, asked, err := t.pieceOf(arguments)
	if err != nil {
		return "", err
	}
	found, err := t.run(s, r, arguments)
	if err != nil {
		return "", err
	}
	return found.encode(t.name, asked)
}

// result takes only what answer.encode or encodeError made.
func result(content string, isError bool) object {
	return object{"content": []object{{"type": "text", "text": content}}, "isError": isError}
}

// read decodes the arguments of a tool.
func read(arguments json.RawMessage, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(arguments))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return server.Invalid("invalid_arguments", "The arguments do not fit the schema of this tool."+explain(err))
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return server.Invalid("invalid_arguments", "The arguments must be one object.")
	}
	return nil
}

// explain says what is wrong with arguments, so that a model can correct them.
func explain(err error) string {
	wrong := new(json.UnmarshalTypeError)
	if errors.As(err, &wrong) && wrong.Field != "" {
		return fmt.Sprintf(" %s cannot be a JSON %s.", shorten(wrong.Field, maxText), wrong.Value)
	}
	if name, found := strings.CutPrefix(err.Error(), "json: unknown field "); found {
		return fmt.Sprintf(" There is no field %s where you put it.", shorten(name, maxText))
	}
	return ""
}

// shorten cuts a text that somebody wrote.
func shorten(text string, most int) string {
	if utf8.RuneCountInString(text) <= most {
		return text
	}
	return string([]rune(text)[:most]) + ellipsis
}

type found struct {
	Kind        library.Kind `json:"kind"`
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Description string       `json:"description,omitempty"`
	Connection  string       `json:"connection,omitempty"`
	Tags        []string     `json:"tags,omitempty"`
}

func (s *Service) search(r *http.Request, arguments json.RawMessage) (a answer, err error) {
	var in struct {
		Query string `json:"query"`
	}
	if err := read(arguments, &in); err != nil {
		return a, err
	}
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	listed, err := s.questions.List(ctx, user)
	if err != nil {
		return a, err
	}
	boards, err := s.dashboards.List(ctx, user)
	if err != nil {
		return a, err
	}
	all := []found{}
	for i := range max(len(boards), len(listed)) { // By turns, so that many of one kind do not hide the other.
		if i < len(boards) {
			d := boards[i]
			all = append(all, found{library.Dashboard, d.ID, d.Name, shorten(d.Description, maxText), "", d.Tags})
		}
		if i < len(listed) {
			q := listed[i]
			all = append(all, found{library.Question, q.ID, q.Name, shorten(q.Description, maxText), q.Connection.Name, q.Tags})
		}
	}
	if strings.TrimSpace(in.Query) != "" {
		if all, err = s.matching(ctx, user, in.Query, all); err != nil {
			return a, err
		}
	}
	items := list("items", all)
	items.most = maxFound
	a.parts = []part{short("total", len(all)), items}
	if slices.ContainsFunc(all, func(f found) bool { return strings.HasSuffix(f.Description, ellipsis) }) {
		a.note("Descriptions that end with %s are cut. get_question and get_dashboard have all of them.", ellipsis)
	}
	return a, nil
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

func readID(arguments json.RawMessage) (string, error) {
	var in struct {
		ID string `json:"id"`
	}
	if err := read(arguments, &in); err != nil {
		return "", err
	}
	return access.ParseID(in.ID)
}

func (s *Service) getQuestion(r *http.Request, arguments json.RawMessage) (a answer, err error) {
	id, err := readID(arguments)
	if err != nil {
		return a, err
	}
	q, err := s.programs.Question(r, id)
	if err != nil {
		return a, err
	}
	a.parts = []part{short("id", q.ID), short("name", q.Name), page(q.URL), short("version", q.Version), short("kind", q.Kind), short("connection", q.Connection),
		short("folder_id", q.FolderID), short("tags", q.Tags), long("description", q.Description)}
	hidden := []string{}
	for i, p := range q.Parameters {
		if isLong(p.Choices) {
			q.Parameters[i].Choices, hidden = nil, append(hidden, p.Name)
		}
	}
	a.noteLongLists(hidden)
	a.parts = append(a.parts, list("parameters", q.Parameters), structured("visualization", q.Visualization))
	if q.Definition != nil {
		a.parts = append(a.parts, structured("definition", q.Definition))
	}
	if q.SQL != nil {
		a.parts = append(a.parts, long("sql", *q.SQL))
	}
	plan, err := s.programs.QuestionSchedule(r, id)
	if err != nil {
		return a, err
	}
	if plan.Schedule != nil {
		a.parts = append(a.parts, short("schedule", plan))
	}
	if server.CurrentToken(r.Context()).Has(server.ScopeSchedule) {
		alerts, err := s.programs.Alerts(r, id)
		if err != nil {
			return a, err
		}
		a.parts = append(a.parts, list("alerts", alerts))
	}
	return a, nil
}

func (s *Service) getDashboard(r *http.Request, arguments json.RawMessage) (a answer, err error) {
	id, err := readID(arguments)
	if err != nil {
		return a, err
	}
	d, err := s.programs.Dashboard(r, id)
	if err != nil {
		return a, err
	}
	return describeDashboard(d), nil
}

func (s *Service) listConnections(r *http.Request, arguments json.RawMessage) (a answer, err error) {
	if err := read(arguments, &struct{}{}); err != nil {
		return a, err
	}
	listed, err := s.connections.List(r.Context(), server.CurrentUser(r.Context()))
	if err != nil {
		return a, err
	}
	a.parts = []part{list("connections", listed)}
	return a, nil
}

func (s *Service) collect(r *http.Request, ask runs.Ask) (answer, error) {
	a, _, err := s.collectWithNames(r, ask)
	return a, err
}

// collectWithNames also returns the names of the columns.
func (s *Service) collectWithNames(r *http.Request, ask runs.Ask) (a answer, names []string, err error) {
	c, err := s.runs.Collect(r, ask, rowLimits)
	if err != nil {
		return a, nil, err
	}
	// To run it again for the next rows could give other ones, so there is no next piece.
	const less = "Ask for less: fewer rows, columns or groups, with the values of the question or in the SQL."
	columns, rows := list("columns", c.Header), list("rows", c.Rows)
	columns.rest, rows.rest = less, less
	rows.more, rows.count = c.CutRows, "row_count"
	a.parts = []part{columns, rows}
	for _, name := range slices.Sorted(maps.Keys(c.Periods)) {
		if days := c.Periods[name].Describe(); days != "" {
			a.note("The period %s means these days here: %s.", name, days)
		}
	}
	if c.CutValues {
		a.note("Values that end with %s are cut. If you can use run_sql, substr reads the rest of one.", ellipsis)
	}
	return a, c.Names, nil
}

func (s *Service) runQuestion(r *http.Request, arguments json.RawMessage) (a answer, err error) {
	var in struct {
		ID     string            `json:"id"`
		Values parameters.Values `json:"values"`
	}
	if err := read(arguments, &in); err != nil {
		return a, err
	}
	id, err := access.ParseID(in.ID)
	if err != nil {
		return a, err
	}
	return s.collect(r, runs.Ask{QuestionID: id, Values: in.Values})
}

func (s *Service) runSQL(r *http.Request, arguments json.RawMessage) (a answer, err error) {
	var in struct {
		ConnectionID string `json:"connection_id"`
		SQL          string `json:"sql"`
	}
	if err := read(arguments, &in); err != nil {
		return a, err
	}
	id, err := access.ParseID(in.ConnectionID)
	if err != nil {
		return a, err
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

func (s *Service) getSchema(r *http.Request, arguments json.RawMessage) (a answer, err error) {
	var in struct {
		ConnectionID string   `json:"connection_id"`
		Tables       []string `json:"tables"`
	}
	if err := read(arguments, &in); err != nil {
		return a, err
	}
	id, err := access.ParseID(in.ConnectionID)
	if err != nil {
		return a, err
	}
	if len(in.Tables) > maxDescribe {
		return a, server.Invalid("too_many_tables", fmt.Sprintf("Ask for at most %d tables at once.", maxDescribe))
	}
	known, err := s.catalog.Get(r, id)
	if err != nil {
		return a, err
	}
	return describe(known, in.Tables)
}

// describe lists the tables of a database, or describes those that are asked for.
func describe(known *catalog.Catalog, wanted []string) (a answer, err error) {
	cut := false // whether some comment is
	comment := func(text string, most int) string {
		short := shorten(text, most)
		cut = cut || short != text
		return short
	}
	names, described, missing := []tableName{}, []tableDetails{}, slices.Compact(slices.Sorted(slices.Values(wanted)))
	for _, schema := range known.Schemas {
		for _, t := range schema.Tables {
			name := tableName{schema.Name + "." + t.Name, t.Kind, "", t.EstimatedRows}
			asked := slices.Contains(wanted, name.Name)
			if len(wanted) == 0 || asked {
				name.Comment = comment(t.Comment, maxComment)
				names = append(names, name)
			}
			if asked {
				described = append(described, detailsOf(name, t, comment))
				missing = slices.DeleteFunc(missing, func(m string) bool { return m == name.Name })
			}
		}
	}
	if cut {
		a.note("Comments that end with %s are cut. If you can use run_sql, obj_description and col_description have all of them.", ellipsis)
	}
	if known.Truncated {
		a.note("The database has more tables and columns than Plotgres reads, so some are missing here. If you can use run_sql, pg_catalog has all of them.")
	}
	switch {
	case len(wanted) == 0:
		tables := list("tables", names)
		tables.most = maxTables
		a.parts = []part{short("total", len(names)), tables}
		return a, nil
	case len(described) == 0 && !known.Truncated:
		return a, server.Invalid("unknown_tables", "None of these tables is there. Write names as schema.table, as in the list of all tables.")
	case len(missing) > 0:
		for i := range missing {
			missing[i] = shorten(missing[i], 130)
		}
		where := "there"
		if known.Truncated {
			where = "among those that Plotgres has read"
		}
		a.note("These tables are not "+where+": %s. Write names as schema.table, as in the list of all tables.", strings.Join(missing, ", "))
	}
	if len(described) == 1 { // Its columns can be read in pieces.
		t := described[0]
		a.parts = []part{short("name", t.Name), short("kind", t.Kind), short("comment", t.Comment), short("estimated_rows", t.EstimatedRows),
			short("primary_key", t.PrimaryKey), list("columns", t.Columns), list("foreign_keys", t.ForeignKeys)}
		return a, nil
	}
	tables := list("tables", described)
	if slices.ContainsFunc(described, func(t tableDetails) bool { return len(encode(t)) > maxAnswer/2 }) {
		a.note("Ask for a table with very many columns alone, to read them in pieces.")
	}
	a.parts = []part{tables}
	return a, nil
}

func detailsOf(name tableName, t catalog.Table, comment func(string, int) string) tableDetails {
	details := tableDetails{tableName: name, Columns: []string{}, PrimaryKey: t.PrimaryKey}
	for _, c := range t.Columns {
		column := c.Name + " " + c.Type
		if !c.Nullable {
			column += " not null"
		}
		if c.Comment != "" {
			column += " -- " + comment(c.Comment, maxComment/2)
		}
		details.Columns = append(details.Columns, column)
	}
	for _, k := range t.ForeignKeys {
		details.ForeignKeys = append(details.ForeignKeys, fmt.Sprintf("(%s) -> %s.%s (%s)",
			strings.Join(k.Columns, ", "), k.References.Schema, k.References.Table, strings.Join(k.References.Columns, ", ")))
	}
	return details
}
