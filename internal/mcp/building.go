package mcp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/publicapi"
	"github.com/Sealos/plotgres/internal/server"
)

// The tools that make and change something are operations of the public API, and take what its addresses take. What a
// token may do is decided there and below, as for the web app.

// The arguments of the tools that are about something that exists.
type (
	questionEdit struct {
		ID string `json:"id" doc:"The identifier of the question."`
		publicapi.QuestionChange
	}
	dashboardEdit struct {
		ID string `json:"id" doc:"The identifier of the dashboard."`
		publicapi.DashboardChange
	}
	questionSchedule struct {
		QuestionID string `json:"question_id"`
		publicapi.Schedule
	}
	questionAlert struct {
		QuestionID string `json:"question_id"`
		publicapi.NewAlert
	}
)

const whereDoc = "Where it is saved: personal for the personal folder of the person, or the identifier of a folder from list_folders, where others see it too. Take personal unless the person wants to share it."

// placed is the schema for something new, with what to recommend to a model.
func placed(schema object) object {
	schema["properties"].(object)["folder_id"].(object)["description"] = whereDoc
	return schema
}

func buildingTools() []tool {
	writing, asking := []server.Scope{server.ScopeWriteLibrary}, []server.Scope{server.ScopeRunSQL}
	const goesOut = "If the answer is that something leaves Plotgres by itself, do not try another way: tell the person. "
	return []tool{
		{name: "try_question", title: "Try a question without saving it", description: fmt.Sprintf("Runs a question that is not saved, in SQL with parameters or with a definition, and returns the first rows, at most %d. "+
			"It checks everything that create_question checks, and whether the visualization fits the result. %s", rowLimits.Rows, asData),
			scopes: asking, editor: true, input: publicapi.InputSchema(publicapi.Trial{}), run: (*Service).tryQuestion},
		{name: "create_question", title: "Save a question", description: "Saves a new question, in SQL or with a definition, with its parameters and how it is drawn. Try it with try_question first. " +
			"SQL needs the access sql on the connection. A definition only needs explore, and people can change it without SQL. " + asData,
			scopes: []server.Scope{server.ScopeWriteLibrary, server.ScopeRunSQL}, does: adds, editor: true, input: placed(publicapi.InputSchema(publicapi.NewQuestion{})), run: (*Service).createQuestion},
		{name: "change_question", title: "Change a question", description: "Changes a saved question. What you leave out stays. Read it with get_question first, and send its version. " +
			"Everybody who uses the question sees the change. " + goesOut + asData,
			scopes: writing, does: changes, editor: true, input: publicapi.InputSchema(questionEdit{}), run: (*Service).changeQuestion},
		{name: "create_dashboard", title: "Save a dashboard", description: "Saves a new dashboard with questions that are saved already, texts, filters and tabs. Cards flow from the left to the right, so you need no places: only say how wide a card is. " + asData,
			scopes: writing, does: adds, editor: true, input: placed(publicapi.InputSchema(publicapi.NewDashboard{})), run: (*Service).createDashboard},
		{name: "change_dashboard", title: "Change a dashboard", description: "Changes a dashboard: its name, cards, filters and tabs. What you leave out stays. Read it with get_dashboard first, and send its version. " +
			"Everybody who uses the dashboard sees the change. " + goesOut + asData,
			scopes: writing, does: changes, editor: true, input: publicapi.InputSchema(dashboardEdit{}), run: (*Service).changeDashboard},
		{name: "list_folders", title: "List the folders", description: "Lists the folders of the team, in which questions and dashboards are. Everybody sees what is in them, as far as they may use the connections. " + asData,
			scopes: []server.Scope{server.ScopeReadLibrary}, parts: []string{"folders"}, input: input([]string{}, object{}), run: (*Service).listFolders},
		{name: "create_folder", title: "Make a folder", description: "Makes a folder of the team. " + asData,
			scopes: writing, does: adds, editor: true, input: publicapi.InputSchema(publicapi.NewFolder{}), run: (*Service).createFolder},
		{name: "move_items", title: "Move questions and dashboards", description: "Moves questions and dashboards into a folder. What was in the personal folder of the person is then shared with others, so only do that if they want it. " +
			"What others depend on cannot be moved into the personal folder. " + asData,
			scopes: writing, does: changes, editor: true, input: publicapi.InputSchema(publicapi.Moving{}), run: (*Service).moveItems},
		{name: "schedule_question", title: "Run a question on a schedule", description: "Lets a question run by itself, with the default values of its parameters, and stores the result, so that it is there at once for everybody. " +
			"It goes on until somebody ends it in Plotgres. " + asData,
			scopes: []server.Scope{server.ScopeSchedule}, does: changes, editor: true, input: publicapi.InputSchema(questionSchedule{}), run: (*Service).scheduleQuestion},
		{name: "create_alert", title: "Make an alert for the person", description: "Watches a question, and tells the person when something is true of its result, in Plotgres or with an email to them. It cannot tell anybody else: that can be set in Plotgres. " +
			"It goes on until the person ends it there. " + asData,
			scopes: []server.Scope{server.ScopeSchedule}, does: adds, editor: true, input: publicapi.InputSchema(questionAlert{}), run: (*Service).createAlert},
	}
}

func (s *Service) tryQuestion(r *http.Request, arguments json.RawMessage) (a answer, err error) {
	var in publicapi.Trial
	if err := read(arguments, &in); err != nil {
		return a, err
	}
	ask, err := in.Ask()
	if err != nil {
		return a, err
	}
	a, names, err := s.collectWithNames(r, ask)
	if err != nil {
		return a, err
	}
	for _, column := range in.Columns() {
		if !slices.Contains(names, column) {
			a.note("The visualization names the column %q, which the result does not have. Correct it before you save the question.", shorten(column, maxText))
		}
	}
	if in.HasSameUnits() {
		a.note("Both axes have numbers of the same unit. Leave out right_axis if one axis can show them. If the units differ, say so with number_prefix, number_suffix, right_number_prefix or right_number_suffix.")
	}
	return a, nil
}

func (s *Service) createQuestion(r *http.Request, arguments json.RawMessage) (a answer, err error) {
	var in publicapi.NewQuestion
	if err := read(arguments, &in); err != nil {
		return a, err
	}
	q, err := s.programs.CreateQuestion(r, in)
	if err != nil {
		return a, err
	}
	a.parts = []part{short("id", q.ID), short("version", q.Version), short("name", q.Name), page(q.URL), short("folder_id", q.FolderID)}
	return a, nil
}

func (s *Service) changeQuestion(r *http.Request, arguments json.RawMessage) (a answer, err error) {
	var in questionEdit
	if err := read(arguments, &in); err != nil {
		return a, err
	}
	id, err := access.ParseID(in.ID)
	if err != nil {
		return a, err
	}
	q, err := s.programs.ChangeQuestion(r, id, in.QuestionChange)
	if err != nil {
		return a, err
	}
	a.parts = []part{short("id", q.ID), short("version", q.Version), short("name", q.Name), page(q.URL), short("folder_id", q.FolderID)}
	return a, nil
}

func (s *Service) createDashboard(r *http.Request, arguments json.RawMessage) (a answer, err error) {
	var in publicapi.NewDashboard
	if err := read(arguments, &in); err != nil {
		return a, err
	}
	d, err := s.programs.CreateDashboard(r, in)
	if err != nil {
		return a, err
	}
	return writtenDashboard(d), nil
}

func (s *Service) changeDashboard(r *http.Request, arguments json.RawMessage) (a answer, err error) {
	var in dashboardEdit
	if err := read(arguments, &in); err != nil {
		return a, err
	}
	id, err := access.ParseID(in.ID)
	if err != nil {
		return a, err
	}
	d, err := s.programs.ChangeDashboard(r, id, in.DashboardChange)
	if err != nil {
		return a, err
	}
	return writtenDashboard(d), nil
}

// page is where people open something. Without PLOTGRES_PUBLIC_URL, there is only the end of its address, which a model
// would give to people as a link that leads nowhere.
func page(address string) part {
	if strings.HasPrefix(address, "/") {
		return short("page", address+" (only the path: put the address at which the person opens Plotgres before it. The server does not know it, because PLOTGRES_PUBLIC_URL is not set)")
	}
	return short("url", address)
}

// isLong is whether a list of values is too long for an answer. It is then left out as a whole: a model that sends back a
// part of it would delete the rest.
func isLong(list *publicapi.Choices) bool {
	return list != nil && (len(list.Values) > maxChoices || len(encode(list.Values)) > maxChoiceBytes)
}

// noteLongLists says whose lists are left out. It is one note, because there is not much space for them.
func (a *answer) noteLongLists(names []string) {
	if len(names) > 0 {
		a.note("Some lists of values are too long for this answer, so their choices are not here. Leave choices out of a change too, and keep the names: then the whole lists stay. They are those of: %s.",
			strings.Join(names, ", "))
	}
}

// describeDashboard is the answer about a dashboard, whether it was read or changed.
func describeDashboard(d publicapi.Dashboard) (a answer) {
	type card struct {
		ID         string            `json:"id"`
		Title      string            `json:"title,omitempty"`
		Text       *string           `json:"text,omitempty"`
		TextFormat string            `json:"text_format,omitempty"`
		Tab        *string           `json:"tab,omitempty"`
		Question   any               `json:"question,omitempty"`
		Parameters map[string]string `json:"parameters,omitempty"`
		Status     string            `json:"status,omitempty"`
		Place      any               `json:"place"`
	}
	cards, used := []card{}, map[string]bool{}
	for _, c := range d.Cards {
		shown := card{ID: c.ID, Title: c.Title, Text: c.Text, TextFormat: c.TextFormat, Tab: c.Tab, Parameters: c.Parameters, Place: c.Place}
		if c.Question != nil {
			shown.Question = c.Question
		} else if c.Kind == "question" {
			shown.Status = c.Status
		}
		for _, name := range c.Filters {
			used[name] = true
		}
		cards = append(cards, shown)
	}
	idle, hidden := []string{}, []string{}
	for i, f := range d.Filters {
		if !used[f.Name] {
			idle = append(idle, f.Name)
		}
		if isLong(f.Choices) {
			d.Filters[i].Choices, hidden = nil, append(hidden, f.Name)
		}
	}
	a.noteLongLists(hidden)
	if len(idle) > 0 {
		a.note("These filters do nothing for the cards that you can see: %s. To use one, name it in the parameters of a card.", strings.Join(idle, ", "))
	}
	a.parts = []part{short("id", d.ID), short("name", d.Name), page(d.URL), short("version", d.Version), short("folder_id", d.FolderID), short("tags", d.Tags),
		short("refresh_seconds", d.RefreshSeconds), long("description", d.Description), short("tabs", d.Tabs), list("cards", cards), list("filters", d.Filters)}
	return a
}

// writtenDashboard is the answer after a dashboard was written. To get the rest of it, the tool must not run again.
func writtenDashboard(d publicapi.Dashboard) answer {
	a := describeDashboard(d)
	for i := range a.parts {
		a.parts[i].rest = "It is saved. For the rest, call get_dashboard with its id, and do not repeat this call."
	}
	return a
}

func (s *Service) listFolders(r *http.Request, arguments json.RawMessage) (a answer, err error) {
	if err := read(arguments, &struct{}{}); err != nil {
		return a, err
	}
	found, err := s.programs.Folders(r)
	if err != nil {
		return a, err
	}
	a.parts = []part{short("personal", object{"id": library.Personal, "name": "The personal folder, which nobody but the person sees"}), list("folders", found)}
	return a, nil
}

func (s *Service) createFolder(r *http.Request, arguments json.RawMessage) (a answer, err error) {
	var in publicapi.NewFolder
	if err := read(arguments, &in); err != nil {
		return a, err
	}
	f, err := s.programs.CreateFolder(r, in)
	if err != nil {
		return a, err
	}
	a.parts = []part{short("id", f.ID), short("name", f.Name), short("parent_id", f.ParentID)}
	return a, nil
}

func (s *Service) moveItems(r *http.Request, arguments json.RawMessage) (a answer, err error) {
	var in publicapi.Moving
	if err := read(arguments, &in); err != nil {
		return a, err
	}
	if err := s.programs.Move(r, in); err != nil {
		return a, err
	}
	a.parts = []part{short("moved", len(in.Items)), short("folder_id", in.FolderID)}
	return a, nil
}

func (s *Service) scheduleQuestion(r *http.Request, arguments json.RawMessage) (a answer, err error) {
	var in questionSchedule
	if err := read(arguments, &in); err != nil {
		return a, err
	}
	id, err := access.ParseID(in.QuestionID)
	if err != nil {
		return a, err
	}
	state, err := s.programs.ScheduleQuestion(r, id, in.Schedule)
	if err != nil {
		return a, err
	}
	a.parts = []part{short("schedule", state.Schedule), short("next_run_at", state.NextRunAt)}
	return a, nil
}

func (s *Service) createAlert(r *http.Request, arguments json.RawMessage) (a answer, err error) {
	var in questionAlert
	if err := read(arguments, &in); err != nil {
		return a, err
	}
	id, err := access.ParseID(in.QuestionID)
	if err != nil {
		return a, err
	}
	made, err := s.programs.CreateAlert(r, id, in.NewAlert)
	if err != nil {
		return a, err
	}
	a.parts = []part{short("alert", made), page(made.URL)}
	return a, nil
}
