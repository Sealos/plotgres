package publicapi

import (
	"reflect"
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
	Label        string          `json:"label"`
	Type         parameters.Type `json:"type" doc:"A period has the two places {{name.start}} and {{name.end}} in the SQL. Its value is a word such as last-7-days, or days such as 2026-01-01..2026-01-31."`
	DefaultValue *string         `json:"default_value"`
	Required     bool            `json:"required"`
	severalValues
}

// severalValues is what a parameter and a filter have since they can take more than one value. It is left out where
// it says nothing, so that programs which do not know of it can send back what they read.
type severalValues struct {
	Multiple      bool     `json:"multiple,omitempty" doc:"Whether it can have several values at once, as a list of texts. The SQL then says = ANY({{name}})."`
	DefaultValues []string `json:"default_values,omitempty" doc:"The default if there can be several values, in the place of default_value."`
	OnlyListed    bool     `json:"only_listed,omitempty" doc:"Whether it takes only the values of its list. Any other one is refused with value_not_listed. Lists are made in the app, so what is sent here changes nothing."`
}

func severalOf(multiple bool, defaults []string, list *parameters.Choices) severalValues {
	return severalValues{multiple, defaults, list != nil && list.Only}
}

func (p parameter) internal() parameters.Parameter {
	return parameters.Parameter{Name: p.Name, Label: p.Label, Type: p.Type, DefaultValue: p.DefaultValue, Required: p.Required,
		Multiple: p.Multiple, DefaultValues: p.DefaultValues}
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
	Parameters []parameter `json:"parameters"`
}

func questionOf(q questions.Question) question {
	body := question{
		questionItem: questionItem{q.ID, q.Name, q.Description, q.Kind, named(q.Connection), q.Tags, q.UpdatedAt},
		Version:      q.Version, SQL: q.SQL, Parameters: []parameter{},
	}
	for _, p := range q.Parameters {
		body.Parameters = append(body.Parameters, parameter{p.Name, p.Label, p.Type, p.DefaultValue, p.Required, severalOf(p.Multiple, p.DefaultValues, p.Choices)})
	}
	return body
}

type newQuestion struct {
	ConnectionID string      `json:"connection_id"`
	Name         string      `json:"name"`
	Description  string      `json:"description,omitempty"`
	SQL          string      `json:"sql"`
	Parameters   []parameter `json:"parameters,omitempty"`
	FolderID     string      `json:"folder_id,omitempty" doc:"The identifier of a folder, or personal for the personal folder. Without it, the question is in the folder at the top, where everybody with access to the connection sees it."`
	Tags         []string    `json:"tags,omitempty"`
}

type questionChange struct {
	Version     int          `json:"version" doc:"The version that you read. If there is a newer one, the answer is 409."`
	Name        *string      `json:"name,omitempty"`
	Description *string      `json:"description,omitempty"`
	Tags        *[]string    `json:"tags,omitempty"`
	SQL         *string      `json:"sql,omitempty" doc:"Only for a question of the kind sql. Needs the scope sql:run too."`
	Parameters  *[]parameter `json:"parameters,omitempty" doc:"All of them. One that keeps its name keeps its list of values, which only the app can change. Needs the scope sql:run too."`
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
	Name         string          `json:"name" doc:"What the filters of a run call it."`
	Label        string          `json:"label"`
	Type         parameters.Type `json:"type"`
	DefaultValue *string         `json:"default_value"`
	severalValues
}

type card struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind" enum:"question,text"`
	Status   string   `json:"status" enum:"ready,no_access,question_archived,question_deleted" doc:"Only a card that is ready has more than its identifier and kind."`
	Title    string   `json:"title"`
	Text     *string  `json:"text" doc:"Of a card of the kind text, in Markdown."`
	Question *named   `json:"question"`
	Filters  []string `json:"filters" doc:"The names of the filters that act on it."`
}

type dashboard struct {
	dashboardItem
	Version int      `json:"version" doc:"Increases with every change. Send it back with a change."`
	Filters []filter `json:"filters"`
	Cards   []card   `json:"cards"`
}

func dashboardItemOf(d dashboards.Summary) dashboardItem {
	return dashboardItem{d.ID, d.Name, d.Description, d.Tags, d.UpdatedAt}
}

func dashboardOf(d dashboards.View) dashboard {
	body := dashboard{dashboardItem: dashboardItemOf(d.Summary), Version: d.Version, Filters: []filter{}, Cards: []card{}}
	for _, f := range d.Filters {
		body.Filters = append(body.Filters, filter{f.Name, f.Label, f.Type, f.DefaultValue, severalOf(f.Multiple, f.DefaultValues, f.Choices)})
	}
	for _, c := range d.Cards {
		shown := card{ID: c.ID, Kind: c.Kind, Status: c.Status, Title: c.Title, Filters: append([]string{}, c.Filters...)}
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

type dashboardChange struct {
	Version     int       `json:"version" doc:"The version that you read. If there is a newer one, the answer is 409."`
	Name        *string   `json:"name,omitempty"`
	Description *string   `json:"description,omitempty"`
	Tags        *[]string `json:"tags,omitempty"`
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
	SQL        string            `json:"sql"`
	Parameters []parameter       `json:"parameters,omitempty" doc:"Declares each {{name}} in the SQL."`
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
	reflect.TypeFor[access.Level]():   {string(access.View), string(access.Explore), string(access.SQL)},
	reflect.TypeFor[questions.Kind](): {string(questions.KindSQL), string(questions.KindBuilder)},
	reflect.TypeFor[catalog.Kind](): {string(catalog.KindTable), string(catalog.KindPartitionedTable), string(catalog.KindView),
		string(catalog.KindMaterializedView), string(catalog.KindForeignTable)},
	reflect.TypeFor[parameters.Type](): {string(parameters.Text), string(parameters.Integer), string(parameters.Number), string(parameters.Boolean),
		string(parameters.Date), string(parameters.Timestamp), string(parameters.UUID), string(parameters.Period)},
}
