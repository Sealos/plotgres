package publicapi

import (
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/catalog"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/runs"
)

// Everything below is a promise: programs depend on it. Add fields, but never remove or rename one, or
// give one another meaning. These are types of their own, so that a change of the rest of Plotgres does
// not get here by itself. The tag doc becomes the description in the OpenAPI document.

type named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type connection struct {
	ID     string       `json:"id"`
	Name   string       `json:"name"`
	Access access.Level `json:"access" doc:"What the token may do there: view, explore or sql. Each one includes those before."`
}

type connectionList struct {
	Connections []connection `json:"connections"`
}

type questionItem struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Kind        questions.Kind `json:"kind" doc:"Whether it was written in SQL or built without."`
	Connection  named          `json:"connection"`
	Tags        []string       `json:"tags"`
	UpdatedAt   time.Time      `json:"updated_at"`
}

type questionList struct {
	Questions []questionItem `json:"questions"`
	NextAfter *string        `json:"next_after" doc:"The value of the parameter after for the next page, or null on the last one."`
}

type parameter struct {
	Name         string          `json:"name" doc:"What {{name}} in the SQL and the values of a run call it."`
	Label        string          `json:"label" input:"optional" doc:"What people read in place of the name."`
	Type         parameters.Type `json:"type" doc:"A period has the two places {{name.start}} and {{name.end}} in the SQL. Its value is a word such as last-7-days, or days such as 2026-01-01..2026-01-31."`
	DefaultValue *string         `json:"default_value" input:"optional" doc:"As text. A dashboard and a schedule run a question with its defaults."`
	Required     bool            `json:"required" input:"optional" doc:"Whether it cannot be NULL."`
	severalValues
}

// severalValues is what a parameter and a filter have since they can take more than one value. It is left out where
// it says nothing, so that programs which do not know of it can send back what they read.
type severalValues struct {
	Multiple      bool     `json:"multiple,omitempty" doc:"Whether it can have several values at once, as a list of texts. The SQL then says = ANY({{name}})."`
	DefaultValues []string `json:"default_values,omitempty" doc:"The default if there can be several values, in the place of default_value."`
	OnlyListed    bool     `json:"only_listed,omitempty" input:"-" doc:"Whether it takes only the values of its list. Any other one is refused with value_not_listed. It is only in answers: to change it, send choices."`
	Choices       *choices `json:"choices,omitempty" doc:"What people can choose from. It is left out if you may not know where the values come from. If you leave it out in a change, the list stays."`
}

func severalOf(multiple bool, defaults []string, list *parameters.Choices) severalValues {
	return severalValues{multiple, defaults, list != nil && list.Only, choicesOf(list)}
}

func (p parameter) internal() parameters.Parameter {
	return parameters.Parameter{Name: p.Name, Label: p.Label, Type: p.Type, DefaultValue: p.DefaultValue, Required: p.Required,
		Multiple: p.Multiple, DefaultValues: p.DefaultValues, Choices: p.Choices.internal()}
}

func internalParameters(given []parameter) []parameters.Parameter {
	declared := make([]parameters.Parameter, len(given))
	for i, p := range given {
		declared[i] = p.internal()
	}
	return declared
}

type question struct {
	questionItem
	Version    int         `json:"version" doc:"Increases with every change. Send it back with a change."`
	SQL        *string     `json:"sql" doc:"Null if it was built without SQL, or if the token may not see it, which needs the access sql."`
	Definition *definition `json:"definition" doc:"Null if it was written in SQL, or if the token may not see it, which needs the access explore."`
	Parameters []parameter `json:"parameters"`

	Visualization visualization `json:"visualization"`
	FolderID      string        `json:"folder_id" doc:"The folder in which it is, or personal."`
	URL           string        `json:"url" doc:"The address of its page. If the server has no PLOTGRES_PUBLIC_URL, it is only the path, such as /questions/ and the identifier."`
}

func (s *Service) questionOf(q questions.Question) question {
	body := question{
		questionItem: questionItem{q.ID, q.Name, q.Description, q.Kind, named(q.Connection), q.Tags, q.UpdatedAt},
		Version:      q.Version, SQL: q.SQL, Definition: definitionOf(q.Definition), Parameters: []parameter{},
		Visualization: visualizationOf(q.Visualization), FolderID: q.FolderID, URL: s.public.To("/questions/" + q.ID),
	}
	for _, p := range q.Parameters {
		body.Parameters = append(body.Parameters, parameter{p.Name, p.Label, p.Type, p.DefaultValue, p.Required, severalOf(p.Multiple, p.DefaultValues, p.Choices)})
	}
	return body
}

type dashboardItem struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Tags        []string  `json:"tags"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type dashboardList struct {
	Dashboards []dashboardItem `json:"dashboards"`
	NextAfter  *string         `json:"next_after" doc:"The value of the parameter after for the next page, or null on the last one."`
}

type filter struct {
	ID           string          `json:"id" input:"-" doc:"What the link of a column of a table calls it."`
	Name         string          `json:"name" doc:"What the filters of a run call it."`
	Label        string          `json:"label" input:"optional" doc:"What people read in place of the name."`
	Type         parameters.Type `json:"type" doc:"The same as that of the parameters that get its value."`
	DefaultValue *string         `json:"default_value" input:"optional" doc:"As text."`
	severalValues
}

type card struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind" enum:"question,text"`
	Status   string   `json:"status" enum:"ready,no_access,question_archived,question_deleted" doc:"Only a card that is ready has more than its identifier and kind."`
	Title    string   `json:"title"`
	Text     *string  `json:"text" doc:"Of a card of the kind text, in Markdown unless text_format says plain."`
	Question *named   `json:"question"`
	Filters  []string `json:"filters" doc:"The names of the filters that act on it."`

	Parameters map[string]string `json:"parameters" doc:"The name of the filter for each parameter of the question that gets its value from one."`
	Place      cardPlace         `json:"place"`

	TextFormat string  `json:"text_format,omitempty" enum:"markdown,plain" doc:"Of a card of the kind text."`
	Tab        *string `json:"tab" doc:"The name of its tab, or null if the dashboard has none."`
}

type dashboard struct {
	dashboardItem
	Version int      `json:"version" doc:"Increases with every change. Send it back with a change."`
	Filters []filter `json:"filters"`
	Tabs    []string `json:"tabs" doc:"The names of its tabs, in their order. Without any, all cards are on one page."`
	Cards   []card   `json:"cards" doc:"In reading order, one tab after the other."`

	RefreshSeconds *int   `json:"refresh_seconds" doc:"How often it runs its questions again while someone looks at it, or null."`
	FolderID       string `json:"folder_id" doc:"The folder in which it is, or personal."`
	URL            string `json:"url" doc:"The address of its page. If the server has no PLOTGRES_PUBLIC_URL, it is only the path, such as /dashboards/ and the identifier."`
}

func dashboardItemOf(d dashboards.Summary) dashboardItem {
	return dashboardItem{d.ID, d.Name, d.Description, d.Tags, d.UpdatedAt}
}

func (s *Service) dashboardOf(d dashboards.View) dashboard {
	body := dashboard{dashboardItem: dashboardItemOf(d.Summary), Version: d.Version, Filters: []filter{}, Tabs: append([]string{}, d.Tabs...), Cards: []card{},
		RefreshSeconds: d.RefreshSeconds, FolderID: d.FolderID, URL: s.public.To("/dashboards/" + d.ID)}
	for _, f := range d.Filters {
		body.Filters = append(body.Filters, filter{f.ID, f.Name, f.Label, f.Type, f.DefaultValue, severalOf(f.Multiple, f.DefaultValues, f.Choices)})
	}
	for _, c := range d.Cards {
		shown := card{ID: c.ID, Kind: c.Kind, Status: c.Status, Title: c.Title, Parameters: c.Parameters, Place: cardPlace(c.Place), TextFormat: string(c.Format)}
		if c.Tab != "" {
			shown.Tab = &c.Tab
		}
		shown.Filters = []string{}
		for _, parameter := range slices.Sorted(maps.Keys(c.Parameters)) {
			shown.Filters = append(shown.Filters, c.Parameters[parameter])
		}
		if c.Kind == "text" {
			shown.Text = &c.Body
		}
		if c.Question != nil {
			shown.Question = &named{c.Question.ID, c.Question.Name}
		}
		body.Cards = append(body.Cards, shown)
	}
	return body
}

type questionRun struct {
	Values parameters.Values `json:"values,omitempty" doc:"Values of parameters by name, as text. One that is absent has its default, and null is NULL. One with multiple can have a list of texts."`
	Stored bool              `json:"stored,omitempty" doc:"Accept the stored result of a question with a schedule, if there is one for these values."`
}

type cardRun struct {
	Filters dashboards.FilterValues `json:"filters,omitempty" doc:"Values of filters by name, as text. One that is absent, null or empty has its default. One with multiple can have a list of texts."`
	Stored  bool                    `json:"stored,omitempty" doc:"Accept the stored result of a question with a schedule, if there is one for these values."`
}

type sqlRun struct {
	SQL        string            `json:"sql,omitempty" doc:"One SELECT statement."`
	Definition *definition       `json:"definition,omitempty" doc:"A question without SQL, in place of sql."`
	Parameters []parameter       `json:"parameters,omitempty" doc:"Declares each parameter that the SQL or the definition uses."`
	Values     parameters.Values `json:"values,omitempty" doc:"Values of parameters by name, as text. One that is absent has its default, and null is NULL. One with multiple can have a list of texts."`
}

type column struct {
	Name string `json:"name" doc:"Can repeat."`
	Type string `json:"type" doc:"The type as PostgreSQL names it."`
}

type period struct {
	Start string `json:"start" doc:"The first day, or -infinity."`
	End   string `json:"end" doc:"The day after the last one, or infinity."`
}

// result is what runs.Service.AnswerJSON writes. TestResultFitsItsDescription compares them.
type result struct {
	ExecutionID      *string           `json:"execution_id" doc:"Null for a stored result."`
	QuestionVersion  *int              `json:"question_version" doc:"The version of the question that ran. Null for SQL that is not saved."`
	StoredAt         *time.Time        `json:"stored_at" doc:"When a stored result was made, or null if the query ran now."`
	Periods          map[string]period `json:"periods,omitempty" doc:"The days that the periods among the values mean, by the name of the parameter. It is left out if there are none."`
	Columns          []column          `json:"columns"`
	Rows             [][]*string       `json:"rows" doc:"Each value is the text of PostgreSQL, or null, so that nothing is lost."`
	RowCount         int64             `json:"row_count"`
	Truncated        bool              `json:"truncated" doc:"Whether rows are missing at the end, because of a limit of the connection."`
	TruncationReason *string           `json:"truncation_reason" enum:"row_limit,byte_limit,row_too_large"`
	DurationMS       float64           `json:"duration_ms"`
}

type executionList struct {
	Executions []runs.Running `json:"executions"`
}

type schemaColumn struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Nullable bool   `json:"nullable"`
	Comment  string `json:"comment"`
}

type foreignKey struct {
	Columns    []string  `json:"columns"`
	References reference `json:"references"`
}

type reference struct {
	Schema  string   `json:"schema"`
	Table   string   `json:"table"`
	Columns []string `json:"columns"`
}

type table struct {
	Schema      string         `json:"schema"`
	Name        string         `json:"name"`
	Kind        catalog.Kind   `json:"kind"`
	Comment     string         `json:"comment"`
	Columns     []schemaColumn `json:"columns"`
	PrimaryKey  []string       `json:"primary_key"`
	ForeignKeys []foreignKey   `json:"foreign_keys"`
}

type schema struct {
	LoadedAt  time.Time `json:"loaded_at" doc:"When Plotgres read it from the database. It is kept in memory."`
	Truncated bool      `json:"truncated" doc:"Whether there are too many tables to list them all."`
	Tables    []table   `json:"tables"`
}

func schemaOf(c *catalog.Catalog) schema {
	body := schema{LoadedAt: c.LoadedAt, Truncated: c.Truncated, Tables: []table{}}
	for _, s := range c.Schemas {
		for _, t := range s.Tables {
			shown := table{Schema: s.Name, Name: t.Name, Kind: t.Kind, Comment: t.Comment, Columns: []schemaColumn{},
				PrimaryKey: append([]string{}, t.PrimaryKey...), ForeignKeys: []foreignKey{}}
			for _, c := range t.Columns {
				shown.Columns = append(shown.Columns, schemaColumn{c.Name, c.Type, c.Nullable, c.Comment})
			}
			for _, k := range t.ForeignKeys {
				shown.ForeignKeys = append(shown.ForeignKeys, foreignKey{k.Columns, reference(k.References)})
			}
			body.Tables = append(body.Tables, shown)
		}
	}
	return body
}

// errorBody is what server.WriteError and the runs write.
type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code      string `json:"code" doc:"For programs. It never changes for the same reason."`
	Message   string `json:"message" doc:"For people. It can change."`
	RequestID string `json:"request_id" doc:"Finds the entries in the log of the server."`
	SQLState  string `json:"sqlstate,omitempty" doc:"Of an error of PostgreSQL, whose code is sql_error."`
	Detail    string `json:"detail,omitempty"`
	Hint      string `json:"hint,omitempty"`
	Position  int    `json:"position,omitempty" doc:"The character of the SQL where the error is, from 1."`
}

// enums has the texts that a type can have.
var enums = map[reflect.Type][]string{
	reflect.TypeFor[access.Level]():        {string(access.View), string(access.Explore), string(access.SQL)},
	reflect.TypeFor[questions.ChartType](): questions.ChartTypes(),
	reflect.TypeFor[questions.Kind]():      {string(questions.KindSQL), string(questions.KindBuilder)},
	reflect.TypeFor[catalog.Kind](): {string(catalog.KindTable), string(catalog.KindPartitionedTable), string(catalog.KindView),
		string(catalog.KindMaterializedView), string(catalog.KindForeignTable)},
	reflect.TypeFor[parameters.Type](): {string(parameters.Text), string(parameters.Integer), string(parameters.Number), string(parameters.Boolean),
		string(parameters.Date), string(parameters.Timestamp), string(parameters.UUID), string(parameters.Period)},
}
