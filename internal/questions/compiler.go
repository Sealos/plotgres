package questions

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/catalog"
	"github.com/Sealos/plotgres/internal/lists"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/server"
)

// renewAfter is how old a schema must be to be read again because a table or a column
// is missing. A broken question on a dashboard that refreshes itself must not read it
// each time.
const renewAfter = 30 * time.Second

// Catalogs gives what the role of a connection can read. It is the Service of the
// package catalog.
type Catalogs interface {
	Load(r *http.Request, connectionID string) (*catalog.Catalog, error)
	Renew(r *http.Request, connectionID string) (*catalog.Catalog, error)
}

// Compiler turns definitions into SQL, with what the role of the connection can read
// now. The caller checks the access of the user.
type Compiler struct {
	db       *pgxpool.Pool
	catalogs Catalogs
	lists    *lists.Store

	mu sync.Mutex
	// useless has when reading the schema again last did not help, by connection and SQL. If
	// reading itself failed, that is about the whole connection, and the SQL is empty.
	useless map[string]time.Time
}

func newCompiler(db *pgxpool.Pool, catalogs Catalogs, stored *lists.Store) *Compiler {
	return &Compiler{db: db, catalogs: catalogs, lists: stored, useless: map[string]time.Time{}}
}

// MayRebuild reports whether it is worth reading the schema again, because PostgreSQL
// refused this SQL. It is not if that did not help a moment ago, see NotRebuilt. Until
// that is known everybody may try, because they all run what the older schema gave. The
// catalogs share what is being read. Without SQL it is about the connection.
func (c *Compiler) MayRebuild(connectionID, sql string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	maps.DeleteFunc(c.useless, func(_ string, at time.Time) bool { return time.Since(at) > renewAfter })
	_, failed := c.useless[uselessKey(connectionID, "")]
	_, tried := c.useless[uselessKey(connectionID, sql)]
	return !failed && !tried
}

// NotRebuilt notes that reading the schema again did not help: PostgreSQL also refused the
// SQL that it gave, or there was none.
func (c *Compiler) NotRebuilt(connectionID, sql string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.useless[uselessKey(connectionID, sql)] = time.Now()
}

// IsPassing reports whether reading the schema failed for a reason that is gone in a
// moment: somebody left, or too many queries were running.
func IsPassing(err error) bool {
	refused := new(server.APIError)
	return errors.Is(err, context.Canceled) || errors.As(err, &refused) && refused.Status == http.StatusTooManyRequests
}

func uselessKey(connectionID, sql string) string {
	hash := sha256.Sum256([]byte(sql))
	return connectionID + string(hash[:])
}

// Built is a definition that was compiled, with the values of its parameters.
type Built struct {
	// SQL is what people see. Parameters are names in it, and not values.
	SQL       string
	Statement parameters.Statement
}

// Problems is the error of a definition that does not work.
type Problems struct{ builder.Errors }

// APIError explains the problems. Only someone who may explore the connection may learn
// the names of its tables.
func (p Problems) APIError(level access.Level) *server.APIError {
	if !level.Allows(KindBuilder.Editing()) {
		if slices.ContainsFunc(p.Errors, builder.Error.IsAboutList) {
			return errListForReaders
		}
		if slices.ContainsFunc(p.Errors, builder.Error.IsAboutSource) {
			return server.Invalid("invalid_definition", "This question reads another one that does not work, that does not exist any more, or that you cannot see. Someone who can edit it can repair it.")
		}
		return server.Invalid("invalid_definition", "This question does not work any more, because the database changed. Someone who can edit it can repair it.")
	}
	return server.Invalid("invalid_definition", p.Explain())
}

// Compile checks a definition and prepares its SQL. The error is of type Problems if the
// definition is at fault.
func (c *Compiler) Compile(r *http.Request, connectionID string, d builder.Definition, declared []parameters.Parameter) (*builder.Query, error) {
	return c.compile(r, connectionID, d, declared, false)
}

func (c *Compiler) compile(r *http.Request, connectionID string, d builder.Definition, declared []parameters.Parameter, renew bool) (*builder.Query, error) {
	d.Parameters = builderParameters(declared)
	return c.with(r, connectionID, renew, func(known *catalog.Catalog) (*builder.Query, error) { return builder.Compile(known, d) })
}

// with makes a query from what the role of the connection can read.
func (c *Compiler) with(r *http.Request, connectionID string, renew bool, build func(*catalog.Catalog) (*builder.Query, error)) (*builder.Query, error) {
	load := c.catalogs.Load
	if renew {
		load = c.catalogs.Renew
	}
	known, err := load(r, connectionID)
	if err != nil {
		if renew && !IsPassing(err) {
			c.NotRebuilt(connectionID, "")
		}
		return nil, err
	}
	query, err := build(known)
	var problems builder.Errors
	if errors.As(err, &problems) && problems.Missing() && !renew && time.Since(known.LoadedAt) > renewAfter && c.MayRebuild(connectionID, "") {
		// It may have been created since.
		return c.with(r, connectionID, true, build)
	}
	if problems != nil {
		return nil, Problems{problems}
	}
	return query, err
}

// Build compiles a definition and binds the values. With renew it first reads the schema
// again, after PostgreSQL refused what an older one allowed.
func (c *Compiler) Build(r *http.Request, connectionID string, d builder.Definition, declared []parameters.Parameter,
	values parameters.Values, calendar parameters.Calendar, renew bool) (Built, error) {
	resolved, err := parameters.Resolve(declared, values)
	if err != nil {
		return Built{}, err
	}
	query, err := c.compile(r, connectionID, d, declared, renew)
	if err != nil {
		return Built{}, err
	}
	given := map[string][]string{}
	for name, value := range resolved {
		if value != nil { // Without a value, the filter is skipped.
			given[name] = value
		}
	}
	query.FirstWeekday = calendar.FirstWeekday
	statement, err := bind(query, given, calendar)
	if err != nil {
		return Built{}, err
	}
	built := Built{SQL: query.SQL(), Statement: parameters.Statement{SQL: statement.SQL, TellsGaps: statement.TellsGaps}}
	for _, value := range statement.Values {
		built.Statement.Values = append(built.Statement.Values, &value)
	}
	loaded, err := c.lists.Load(r.Context(), d.UsedLists())
	if err != nil {
		return Built{}, err
	}
	built.Statement, err = parameters.ReadLists(built.Statement, loaded)
	return built, err
}

// PreviewRows is how many rows of a table somebody sees without a question.
const PreviewRows = 100

// Preview is Build for the first rows of a table.
func (c *Compiler) Preview(r *http.Request, connectionID, schema, table string, renew bool) (Built, error) {
	query, err := c.with(r, connectionID, renew, func(known *catalog.Catalog) (*builder.Query, error) {
		return builder.Preview(known, schema, table, PreviewRows)
	})
	if err != nil {
		return Built{}, err
	}
	return Built{SQL: query.SQL(), Statement: parameters.Statement{SQL: query.SQL()}}, nil
}

func bind(query *builder.Query, given map[string][]string, calendar parameters.Calendar) (builder.Statement, error) {
	statement, err := query.BindAll(given, calendar)
	if problems := (builder.Errors)(nil); errors.As(err, &problems) {
		name := strings.TrimPrefix(problems[0].Part, "parameters.")
		return statement, server.Invalid("invalid_parameter_value", fmt.Sprintf("The value of %s %s.", name, problems[0].Message))
	}
	return statement, err
}

// builderParameters tells the builder what each parameter can give. A whole number is a
// number, and the column of a filter decides whether a value fits.
func builderParameters(declared []parameters.Parameter) []builder.Parameter {
	types := map[parameters.Type]builder.ParameterType{
		parameters.Integer: builder.ParameterNumber, parameters.Number: builder.ParameterNumber, parameters.Boolean: builder.ParameterBoolean,
		parameters.Date: builder.ParameterDate, parameters.Timestamp: builder.ParameterTimestamp, parameters.Period: builder.ParameterPeriod,
	}
	converted := make([]builder.Parameter, len(declared))
	for i, p := range declared {
		t, ok := types[p.Type]
		if !ok {
			t = builder.ParameterText // Also a UUID.
		}
		converted[i] = builder.Parameter{Name: p.Name, Type: t, Multiple: p.Multiple}
	}
	return converted
}

// CheckDefinition validates what does not depend on the database. What takes much memory
// is refused here, before a schema is loaded.
func CheckDefinition(d *builder.Definition, declared []parameters.Parameter) error {
	if d == nil {
		return server.Invalid("invalid_definition", "Choose a table first.")
	}
	if len(d.Parameters) > 0 {
		return server.Invalid("invalid_definition", "The parameters belong to the question and not to its definition.")
	}
	if err := (parameters.Template{}).Check(declared); err != nil {
		return err
	}
	if problems := builder.CheckSize(*d); problems != nil {
		return Problems{problems}.APIError(KindBuilder.Editing())
	}
	return nil
}

// builderRoutes are what the screen of the visual query builder needs.
func (s *Service) builderRoutes() []server.Route {
	route := func(path string, answer func(*http.Request, string, builderInput) (any, error)) server.Route {
		return server.Route{Method: http.MethodPost, Path: "/api/connections/{id}/builder/" + path, Access: server.Editor,
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var in builderInput
				if !server.ReadJSON(w, r, &in) {
					return
				}
				var body any
				id, err := access.PathID(r, "id")
				if err == nil {
					err = s.recheck.Read(r, s.db, access.Need{ConnectionID: id, Level: KindBuilder.Editing()}, func(r *http.Request, _ access.Level) (err error) {
						if err := CheckDefinition(in.Definition, in.Parameters); err != nil {
							return err
						}
						if err := s.compiler.Nest(r, id, in.Definition, in.QuestionID, in.StartsFrom); err != nil {
							return err
						}
						body, err = answer(r, id, in)
						return err
					})
				}
				if err != nil {
					s.fail(w, r, err)
					return
				}
				server.WriteJSON(w, http.StatusOK, body)
			})}
	}
	return []server.Route{route("compile", s.compile), route("choices", s.choices), route("steps", s.steps)}
}

type builderInput struct {
	Definition *builder.Definition    `json:"definition"`
	Parameters []parameters.Parameter `json:"parameters"`
	// QuestionID is the saved question that this is a change of, if there is one. It cannot read itself.
	QuestionID string `json:"question_id"`
	// StartsFrom is the saved question from whose answer somebody goes on, if there is one. See lists.Find.
	StartsFrom string `json:"starts_from"`
	// Behind is the part of the result that the next steps go on from.
	Behind builder.Part `json:"behind"`
	// Values are those of the parameters in that result. Those that are missing have their defaults.
	Values parameters.Values `json:"values"`
	// Measure is the column that was pressed, or nil for the first one that can be compared.
	Measure *int `json:"measure"`
}

type notice struct {
	Part    string `json:"part"`
	Message string `json:"message"`
}

// compiled is what the screen shows beside a definition. Either it has problems, or the
// rest.
type compiled struct {
	Problems []notice `json:"problems"`
	Warnings []notice `json:"warnings"`
	Columns  []string `json:"columns"`
	SQL      *string  `json:"sql"`
}

func (s *Service) compile(r *http.Request, connectionID string, in builderInput) (any, error) {
	answer := compiled{Problems: []notice{}, Warnings: []notice{}, Columns: []string{}}
	query, err := s.compiler.Compile(r, connectionID, *in.Definition, in.Parameters)
	var problems Problems
	if errors.As(err, &problems) {
		for _, problem := range problems.Errors {
			answer.Problems = append(answer.Problems, notice{problem.Part, problem.Sentence()})
		}
		return answer, nil
	}
	if err != nil {
		return nil, err
	}
	for _, warning := range query.Warnings {
		answer.Warnings = append(answer.Warnings, notice(warning))
	}
	if len(in.Definition.UsesPeriods()) > 0 {
		now, err := s.calendars.Of(r.Context(), s.db, connectionID)
		if err != nil {
			return nil, err
		}
		query.FirstWeekday = now.FirstWeekday
	}
	sql := query.SQL()
	answer.Columns, answer.SQL = query.Columns, &sql
	return answer, nil
}

// steps answers with a few questions that go on from a part of the result. Nothing is saved or run.
func (s *Service) steps(r *http.Request, connectionID string, in builderInput) (any, error) {
	known, err := s.compiler.catalogs.Load(r, connectionID)
	if err != nil {
		return nil, err
	}
	d := *in.Definition
	d.Parameters = builderParameters(in.Parameters)
	for i, p := range in.Parameters {
		value, given := in.Values[p.Name]
		if !given {
			value = p.Default()
		}
		d.Parameters[i].Values = value
	}
	steps, err := builder.Steps(known, d, in.Behind)
	if problems := (builder.Errors)(nil); errors.As(err, &problems) {
		return nil, Problems{problems}.APIError(KindBuilder.Editing())
	}
	for i := range steps {
		steps[i].Definition.Parameters = nil // They belong to the question.
	}
	if err != nil {
		return nil, err
	}
	answer := struct {
		Steps   []builder.Step `json:"steps"`
		Compare *comparison    `json:"compare,omitempty"`
	}{Steps: steps}
	answer.Compare, err = s.compare(r, connectionID, known, d, in)
	return answer, err
}

// comparison is how a part of the result can be compared with another period.
type comparison struct {
	*builder.Comparable
	// Today is the day in the time zone of the connection, because a period that is not over has less in it.
	Today string `json:"today"`
}

// compare returns nil if there is nothing to compare.
func (s *Service) compare(r *http.Request, connectionID string, known *catalog.Catalog, d builder.Definition, in builderInput) (*comparison, error) {
	measure := -1
	if in.Measure != nil {
		measure = *in.Measure
	}
	found, err := builder.Compare(known, d, in.Behind, measure)
	if found == nil || err != nil {
		return nil, err
	}
	if found.OverTime != nil {
		found.OverTime.Parameters = nil
	}
	now, err := s.calendars.Of(r.Context(), s.db, connectionID)
	if err != nil {
		return nil, err
	}
	return &comparison{found, now.Today.Format(time.DateOnly)}, nil
}

// builderChoices are what can be added to a definition.
type builderChoices struct {
	Joins []builder.JoinSuggestion `json:"joins"`
	// MultiplyingJoins are the indexes of the joins it has that can repeat rows.
	MultiplyingJoins []int `json:"multiplying_joins"`
	// Types has what can be done with a column, by the OID of its type.
	Types map[uint32]builder.Options `json:"types"`
	// JSONTypes has the same for a value inside a json or jsonb column.
	JSONTypes map[builder.JSONType]builder.Options `json:"json_types"`
	// Rows has the calculations that need no column.
	Rows []builder.AggregateOption `json:"rows"`
	// Source is the question that the definition reads, or nil.
	Source *sourceQuestion `json:"source"`
	// Lists are all that this person may use on the connection.
	Lists []sourceQuestion `json:"lists"`
}

// sourceQuestion is a question, or a list, like a table of the schema.
type sourceQuestion struct {
	Name  string                  `json:"name"`
	Table catalog.Table           `json:"table"`
	Types map[uint32]catalog.Type `json:"types"`
}

func (s *Service) choices(r *http.Request, connectionID string, in builderInput) (any, error) {
	known, err := s.compiler.catalogs.Load(r, connectionID)
	if err != nil {
		return nil, err
	}
	usable, err := lists.All(r.Context(), s.db, server.CurrentUser(r.Context()), connectionID, in.QuestionID, in.StartsFrom)
	if err != nil {
		return nil, err
	}
	known, table, types := builder.WithSource(known, *in.Definition)
	withLists := builder.WithLists(known, *in.Definition)
	answer := builderChoices{
		Joins: builder.SuggestJoins(known, *in.Definition), Types: builder.OptionsForTables(withLists, *in.Definition),
		MultiplyingJoins: builder.MultiplyingJoins(withLists, *in.Definition), Lists: []sourceQuestion{},
		JSONTypes: map[builder.JSONType]builder.Options{}, Rows: builder.OptionsForRows(),
	}
	if table != nil {
		answer.Source = &sourceQuestion{in.Definition.Source.Nested.Name, *table, types}
	}
	for _, list := range usable {
		if table, types := builder.ListTable(list); list.Problem() == "" {
			answer.Lists = append(answer.Lists, sourceQuestion{list.Name, table, types})
		}
	}
	for _, t := range builder.JSONTypes() {
		answer.JSONTypes[t] = builder.OptionsForJSON(t)
	}
	return answer, nil
}
