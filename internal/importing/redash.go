package importing

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
)

// The answers of Redash, with only what is used.
type (
	rdSession struct {
		User struct {
			Permissions []string `json:"permissions"`
		} `json:"user"`
		Client struct {
			Version string `json:"version"`
		} `json:"client_config"`
	}
	rdSource struct {
		ID      int      `json:"id"`
		Name    string   `json:"name"`
		Type    string   `json:"type"`
		Options settings `json:"options,omitempty"`
	}
	rdPage[T any] struct {
		Count   int `json:"count"`
		Results []T `json:"results"`
	}
	rdSummary struct {
		ID         int  `json:"id"`
		IsArchived bool `json:"is_archived"`
	}
	rdQuery struct {
		ID          int             `json:"id"`
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Query       string          `json:"query"`
		SourceID    int             `json:"data_source_id"`
		IsDraft     bool            `json:"is_draft"`
		IsArchived  bool            `json:"is_archived"`
		Tags        []string        `json:"tags"`
		Schedule    json.RawMessage `json:"schedule"`
		Options     struct {
			Parameters []rdParameter `json:"parameters"`
		} `json:"options"`
		Visualizations []rdVisualization `json:"visualizations"`
	}
	rdParameter struct {
		Name    string          `json:"name"`
		Title   string          `json:"title"`
		Type    string          `json:"type"`
		Value   json.RawMessage `json:"value"`
		Enum    string          `json:"enumOptions,omitempty"`
		QueryID int             `json:"queryId,omitempty"`
		Multi   *struct {
			Prefix    string `json:"prefix"`
			Suffix    string `json:"suffix"`
			Separator string `json:"separator"`
		} `json:"multiValuesOptions,omitempty"`
	}
	rdVisualization struct {
		ID      int      `json:"id"`
		Type    string   `json:"type"`
		Name    string   `json:"name"`
		Options settings `json:"options"`
		Query   *struct {
			ID int `json:"id"`
		} `json:"query,omitempty"`
	}
	rdDashboard struct {
		ID         int        `json:"id"`
		Name       string     `json:"name"`
		IsDraft    bool       `json:"is_draft"`
		IsArchived bool       `json:"is_archived"`
		Filters    bool       `json:"dashboard_filters_enabled"`
		Tags       []string   `json:"tags"`
		Widgets    []rdWidget `json:"widgets"`
	}
	rdWidget struct {
		ID            int              `json:"id"`
		Text          string           `json:"text"`
		Visualization *rdVisualization `json:"visualization"`
		Options       struct {
			Position struct {
				Col   int `json:"col"`
				Row   int `json:"row"`
				SizeX int `json:"sizeX"`
				SizeY int `json:"sizeY"`
			} `json:"position"`
			Mappings map[string]rdMapping `json:"parameterMappings"`
		} `json:"options"`
	}
	rdMapping struct {
		Type  string          `json:"type"`
		MapTo string          `json:"mapTo"`
		Title string          `json:"title"`
		Value json.RawMessage `json:"value"`
	}
)

type rdReader struct {
	ask     asker
	columns int // of the grid of its dashboards
	sources map[int]rdSource
	queries map[int]*rdQuery
	// questions are by the visualization, because each becomes one.
	questions map[int]*rdQuestion
	// lists is the question whose result is that of a query, by the query.
	lists map[int]string
}

type rdQuestion struct {
	*foundQuestion
	query *rdQuery
	// inputs has the name here for each parameter there.
	inputs map[string]string
}

// readRedash reads an installation of Redash and converts what it has.
func readRedash(ctx context.Context, ask asker) (*found, error) {
	r := &rdReader{ask: ask, sources: map[int]rdSource{}, queries: map[int]*rdQuery{}, questions: map[int]*rdQuestion{}, lists: map[int]string{}}
	var session rdSession
	err := ask.get(ctx, "/api/session", &session)
	if errors.Is(err, errMissing) {
		return nil, sourceError("source_refused", "Redash does not accept this key, or there is no Redash at this address.")
	}
	if err != nil {
		return nil, unknownVersion(Redash, err)
	}
	version := session.Client.Version
	major, err := strconv.Atoi(strings.SplitN(version, ".", 2)[0])
	if err != nil {
		return nil, unknownVersion(Redash, errMissing)
	}
	if !slices.Contains(session.User.Permissions, "admin") {
		return nil, sourceError("source_refused", "This key is not that of an administrator of Redash.")
	}
	// Version 26 made the grid finer, and moved the widgets that were there.
	if r.columns = 12; major < 26 {
		r.columns = 6
	}
	f := &found{Product: Redash, Version: version}

	var sources []rdSource
	if err := ask.get(ctx, "/api/data_sources", &sources); err != nil {
		return nil, unknownVersion(Redash, err)
	}
	slices.SortFunc(sources, func(a, b rdSource) int { return cmp.Compare(a.ID, b.ID) })
	others := map[string]int{}
	for i, s := range sources {
		if !isPostgres(s.Type) {
			others[s.Type]++
			r.sources[s.ID] = s
			continue
		}
		if err := ask.get(ctx, "/api/data_sources/"+strconv.Itoa(s.ID), &sources[i]); err != nil {
			return nil, unknownVersion(Redash, err)
		}
		r.sources[s.ID] = sources[i]
		f.Connections = append(f.Connections, rdConnection(sources[i]))
	}
	for _, kind := range slices.Sorted(maps.Keys(others)) {
		f.Other = append(f.Other, fmt.Sprintf("Data sources of the kind %s: %d. Plotgres reads only PostgreSQL.", cut(kind, 40), others[kind]))
	}

	queries, err := readAll[*rdQuery](ctx, ask, "/api/queries", func(s rdSummary) string { return "/api/queries/" + strconv.Itoa(s.ID) }, "queries", maxQuestions)
	if err != nil {
		return nil, err
	}
	dashboards, err := readAll[*rdDashboard](ctx, ask, "/api/dashboards", func(s rdSummary) string { return "/api/dashboards/" + strconv.Itoa(s.ID) }, "dashboards", maxDashboards)
	if err != nil {
		return nil, err
	}
	used := map[int]bool{} // visualizations
	for _, d := range dashboards {
		for _, w := range d.Widgets {
			if w.Visualization != nil {
				used[w.Visualization.ID] = true
			}
		}
	}
	scheduled := 0
	for _, q := range queries {
		r.queries[q.ID] = q
		if raw := string(q.Schedule); raw != "" && raw != "null" {
			scheduled++
		}
		for _, converted := range r.convert(q, used) {
			f.Questions = append(f.Questions, converted.foundQuestion)
		}
	}
	for _, q := range f.Questions {
		r.linkLists(q)
	}
	for _, d := range dashboards {
		f.Dashboards = append(f.Dashboards, r.dashboard(d))
	}
	if scheduled > 0 {
		f.Other = append(f.Other, fmt.Sprintf("Schedules of queries: %d. Add them in Plotgres where they are still needed.", scheduled))
	}
	var alerts []rdSummary
	if ask.get(ctx, "/api/alerts", &alerts) == nil && len(alerts) > 0 {
		f.Other = append(f.Other, fmt.Sprintf("Alerts: %d. Make them again in Plotgres, and turn them off there, so that no message is sent twice.", len(alerts)))
	}
	return f, nil
}

func isPostgres(kind string) bool { return kind == "pg" || kind == "rds_postgres" }

// readAll reads the pages of a list, and then each thing in it. They are in the order of their identifiers.
func readAll[T interface{ archived() bool }](ctx context.Context, ask asker, path string, one func(rdSummary) string, what string, most int) ([]T, error) {
	const pageSize = 100
	ids := map[int]rdSummary{}
	for page := 1; ; page++ {
		var answer rdPage[rdSummary]
		if err := ask.get(ctx, fmt.Sprintf("%s?page=%d&page_size=%d", path, page, pageSize), &answer); err != nil {
			return nil, unknownVersion(Redash, err)
		}
		if answer.Count > most {
			return nil, tooMany(Redash, what, most)
		}
		for _, s := range answer.Results {
			ids[s.ID] = s
		}
		if len(answer.Results) == 0 || page*pageSize >= answer.Count {
			break
		}
	}
	list := slices.SortedFunc(maps.Values(ids), func(a, b rdSummary) int { return cmp.Compare(a.ID, b.ID) })
	things := make([]T, len(list))
	there := make([]bool, len(list))
	err := each(ctx, len(list), func(ctx context.Context, i int) error {
		err := ask.get(ctx, one(list[i]), &things[i])
		if errors.Is(err, errMissing) { // It was deleted a moment ago.
			return nil
		}
		there[i] = err == nil
		return err
	})
	if err != nil {
		return nil, unknownVersion(Redash, err)
	}
	left := []T{}
	for i, thing := range things {
		if there[i] && !thing.archived() {
			left = append(left, thing)
		}
	}
	return left, nil
}

func (q *rdQuery) archived() bool     { return q == nil || q.IsArchived }
func (d *rdDashboard) archived() bool { return d == nil || d.IsArchived }

func rdConnection(s rdSource) *foundConnection {
	c := &foundConnection{ID: strconv.Itoa(s.ID), Name: s.Name, Host: cmp.Or(s.Options.text("host"), "127.0.0.1"), Port: 5432, Database: s.Options.text("dbname"), Username: s.Options.text("user")}
	if port := s.Options.number("port"); port != nil {
		c.Port = int(*port)
	}
	c.setTLS(cmp.Or(s.Options.text("sslmode"), "prefer"))
	if s.Options.has("sslcertFile") {
		c.Notes = append(c.Notes, note{"Redash shows a certificate of its own to this database, which is not imported.", "Add the certificate and its key to the connection."})
	}
	return c
}

// convert makes a question for each chart of a query. A table is only one if there is no chart, or if a dashboard has it.
func (r *rdReader) convert(q *rdQuery, used map[int]bool) []*rdQuestion {
	visualizations := slices.Clone(q.Visualizations)
	slices.SortFunc(visualizations, func(a, b rdVisualization) int { return cmp.Compare(a.ID, b.ID) })
	hasChart := slices.ContainsFunc(visualizations, func(v rdVisualization) bool { return v.Type != "TABLE" })
	seenTable := false
	kept := slices.DeleteFunc(slices.Clone(visualizations), func(v rdVisualization) bool {
		if v.Type != "TABLE" || used[v.ID] {
			return false
		}
		again := seenTable || hasChart
		seenTable = true
		return again
	})
	if len(kept) == 0 {
		kept = []rdVisualization{{Type: "TABLE"}}
	}
	converted := make([]*rdQuestion, len(kept))
	for i, v := range kept {
		one := &rdQuestion{query: q, inputs: map[string]string{}, foundQuestion: &foundQuestion{
			item:         item{ID: strconv.Itoa(q.ID) + "/" + strconv.Itoa(v.ID), Name: q.Name, Description: q.Description, Tags: slices.Clone(q.Tags)},
			ConnectionID: strconv.Itoa(q.SourceID), Origin: strconv.Itoa(q.ID),
		}}
		if q.IsDraft {
			one.Private = "It is a draft in Redash."
		}
		if len(kept) > 1 {
			if i > 0 {
				one.Name = cut(oneLine(q.Name), 120) + ": " + v.Name
			}
			one.approximate(fmt.Sprintf("The query has %d charts in Redash. Each is a question here, with the same SQL.", len(kept)), "Change the SQL in each of them, or keep only the one that you need.")
		}
		converted[i] = one
		r.questions[v.ID] = one
		if r.lists[q.ID] == "" {
			r.lists[q.ID] = one.ID
		}
		if s, ok := r.sources[q.SourceID]; !ok || !isPostgres(s.Type) {
			one.skip("Its data source is not PostgreSQL.", "")
			continue
		}
		one.SQL = q.Query // Some charts find their columns there.
		v.convert(one.foundQuestion)
		one.takeTable(v, visualizations, kept)
		if err := one.convertSQL(); err != nil {
			one.SQL = ""
			one.skip("Plotgres cannot convert its SQL, because "+err.Error()+".", "Copy the SQL by hand.")
			continue
		}
		one.keepUsed()
		one.checkStatements()
		if giver := r.lists[q.ID]; one.Visualization.Type != questions.Boxplot && slices.ContainsFunc(converted[:i], func(other *rdQuestion) bool {
			return other.ID == giver && other.Visualization.Type == questions.Boxplot
		}) {
			r.lists[q.ID] = one.ID // The SQL of a box plot becomes another one.
		}
	}
	return converted
}

// takeTable gives a chart the settings of the table of its query, which is beside it here. What another table hides that is not
// imported is named.
func (q *foundQuestion) takeTable(own rdVisualization, all, kept []rdVisualization) {
	for _, v := range all {
		if v.Type != "TABLE" || v.ID == own.ID {
			continue
		}
		table := &foundQuestion{}
		v.convert(table)
		if own.Type != "TABLE" && len(q.Visualization.Columns) == 0 {
			q.Visualization.Columns = table.Visualization.Columns
			for _, n := range table.Notes {
				q.approximate(n.Text, n.Todo)
			}
			continue
		}
		if slices.ContainsFunc(kept, func(other rdVisualization) bool { return other.ID == v.ID }) {
			continue
		}
		for _, c := range table.Visualization.Columns {
			if c.Hidden && !slices.ContainsFunc(q.Visualization.Columns, func(here questions.Column) bool { return here.Column == c.Column && here.Hidden }) {
				q.approximate(fmt.Sprintf("Another table of the query hides the column %s, and is not imported.", strconv.Quote(cut(c.Column, 63))), "Check whether the column should be hidden here too, before you share the question.")
			}
		}
	}
}

// linkLists gives lists that come from a query the question that it became.
func (r *rdReader) linkLists(q *foundQuestion) {
	for i, p := range q.Parameters {
		if p.Choices == nil || p.Choices.From != parameters.FromQuestion {
			continue
		}
		id, err := strconv.Atoi(p.Choices.QuestionID)
		query := r.queries[id]
		if err != nil || query == nil {
			q.Parameters[i].Choices = nil
			q.approximate(fmt.Sprintf("The list of values of %s comes from a query that is gone.", labelOf(p)), "")
			continue
		}
		p.Choices.QuestionID = r.lists[id]
		// Redash looks for columns with these names, and takes the first one otherwise. Plotgres takes the first two.
		words := strings.FieldsFunc(strings.ToLower(withoutTexts(query.Query)), func(c rune) bool { return !strings.ContainsRune("abcdefghijklmnopqrstuvwxyz0123456789_", c) })
		if slices.Contains(words, "value") {
			p.Choices.ValueColumn = "value"
			if slices.Contains(words, "name") {
				p.Choices.LabelColumn = "name"
			}
		}
	}
}

// rdDown makes rows of Redash, which have 50 pixels with the gap, rows of Plotgres, which have 68.
const rdDown = 0.75

func (r *rdReader) dashboard(m *rdDashboard) *foundDashboard {
	d := &foundDashboard{item: item{ID: strconv.Itoa(m.ID), Name: m.Name, Tags: m.Tags}}
	if m.IsDraft {
		d.Private = "It is a draft in Redash."
	}
	if m.Filters {
		d.approximate("Its filters over the results of queries are left out.", "Give the questions parameters, and add filters for them.")
	}
	widgets := slices.Clone(m.Widgets)
	slices.SortFunc(widgets, func(a, b rdWidget) int {
		return cmp.Or(cmp.Compare(a.Options.Position.Row, b.Options.Position.Row), cmp.Compare(a.Options.Position.Col, b.Options.Position.Col), cmp.Compare(a.ID, b.ID))
	})
	var candidates []candidate
	at := map[string]int{} // of the filters of the dashboard, by their names there
	for _, w := range widgets {
		position := w.Options.Position
		next := foundCard{ID: strconv.Itoa(w.ID), Text: w.Text, Parameters: map[string]string{}}
		scale(&next, position.Col, position.Row, max(position.SizeX, 1), max(position.SizeY, 1), gridColumns/float64(r.columns), rdDown)
		if w.Visualization == nil {
			if strings.TrimSpace(next.Text) == "" {
				continue
			}
			next.Format = dashboards.Markdown
			d.checkText(&next, Redash)
			d.Cards = append(d.Cards, next)
			continue
		}
		q := r.questions[w.Visualization.ID]
		if q == nil {
			d.approximate("A card is left out, because its query is in the archive of Redash.", "")
			continue
		}
		next.QuestionID, next.Text = q.ID, ""
		card := len(d.Cards)
		d.Cards = append(d.Cards, next)
		for _, p := range q.query.Options.Parameters {
			m, ok := w.Options.Mappings[p.Name]
			if !ok { // As old versions did it.
				m = rdMapping{Type: "widget-level"}
			}
			t := target{card: card, question: q.foundQuestion, parameter: q.inputs[p.Name]}
			label := cmp.Or(oneLine(m.Title), oneLine(p.Title), p.Name)
			c := candidate{name: p.Name, label: label, several: p.Multi != nil, values: rdValues(p.Value), targets: []target{t}}
			switch m.Type {
			case "dashboard-level":
				name := cmp.Or(m.MapTo, p.Name)
				if i, ok := at[name]; ok {
					candidates[i].targets = append(candidates[i].targets, t)
					continue
				}
				at[name] = len(candidates)
				c.name = name
			case "static-value":
				c.values, c.label = rdValues(m.Value), label+" of "+cut(q.Name, 100)
				if q.Why == nil {
					d.approximate(fmt.Sprintf("%s has a fixed value for %s there. Here it is a filter that begins with it, and people can change it.", strconv.Quote(q.Name), label), "")
				}
			default:
				c.label = label + " of " + cut(q.Name, 100)
				if string(m.Value) != "" && string(m.Value) != "null" {
					c.values = rdValues(m.Value)
				}
				if q.Why == nil {
					d.approximate(fmt.Sprintf("The field %s of the card %s is a filter of the dashboard here.", label, strconv.Quote(q.Name)), "")
				}
			}
			candidates = append(candidates, c)
		}
	}
	d.wire(candidates)
	return d
}
