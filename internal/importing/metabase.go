package importing

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The answers of Metabase, with only what is used.
type (
	mbProperties struct {
		SiteUUID string `json:"site-uuid,omitempty"`
		Version  struct {
			Tag string `json:"tag"`
		} `json:"version"`
		// These are for all databases.
		TimeZone     string `json:"report-timezone"`
		FirstWeekday string `json:"start-of-week"`
	}
	mbDatabase struct {
		ID      int      `json:"id"`
		Name    string   `json:"name"`
		Engine  string   `json:"engine"`
		Details settings `json:"details"`
	}
	mbCollection struct {
		ID         json.RawMessage `json:"id"` // a number, or "root"
		Name       string          `json:"name"`
		Location   string          `json:"location"`
		Archived   bool            `json:"archived"`
		IsPersonal bool            `json:"is_personal"`
		OwnerID    *int            `json:"personal_owner_id"`
	}
	mbSnippet struct {
		ID      int    `json:"id"`
		Name    string `json:"name"`
		Content string `json:"content"`
	}
	mbColumn struct {
		Name     string `json:"name"`
		BaseType string `json:"base_type"`
		ID       int    `json:"id,omitempty"` // of the field, if it is one
		Semantic string `json:"semantic_type,omitempty"`
		// Alias is what the SQL that Metabase makes calls it, such as Customers__name for the name of a joined table, and
		// Heading what people read.
		Alias   string `json:"lib/desired-column-alias,omitempty"`
		Heading string `json:"display_name,omitempty"`
		// Settings are those of the field for all questions, which an administrator chooses.
		Settings settings `json:"settings,omitempty"`
	}
	mbCard struct {
		ID           int             `json:"id"`
		Name         string          `json:"name"`
		Description  string          `json:"description"`
		Type         string          `json:"type"`
		Display      string          `json:"display"`
		CollectionID *int            `json:"collection_id"`
		DatabaseID   int             `json:"database_id"`
		Archived     bool            `json:"archived"`
		Query        json.RawMessage `json:"dataset_query"`
		Settings     settings        `json:"visualization_settings"`
		Columns      []mbColumn      `json:"result_metadata"`
		Parameters   []mbParameter   `json:"parameters"`
	}
	mbParameter struct {
		ID           string          `json:"id"`
		Name         string          `json:"name"`
		Slug         string          `json:"slug"`
		Type         string          `json:"type"`
		Default      json.RawMessage `json:"default,omitempty"`
		Multi        *bool           `json:"isMultiSelect,omitempty"`
		SourceType   string          `json:"values_source_type,omitempty"`
		SourceConfig settings        `json:"values_source_config,omitempty"`
		QueryType    string          `json:"values_query_type,omitempty"`
		Linked       []string        `json:"filteringParameters,omitempty"`
	}
	mbSummary struct {
		ID       int  `json:"id"`
		Archived bool `json:"archived"`
	}
	mbDashboard struct {
		ID           int           `json:"id"`
		Name         string        `json:"name"`
		Description  string        `json:"description"`
		CollectionID *int          `json:"collection_id"`
		Archived     bool          `json:"archived"`
		Parameters   []mbParameter `json:"parameters"`
		Tabs         []struct {
			ID       int    `json:"id"`
			Name     string `json:"name"`
			Position int    `json:"position"`
		} `json:"tabs"`
		Cards []mbDashcard `json:"dashcards"`
	}
	mbDashcard struct {
		ID       int         `json:"id"`
		CardID   *int        `json:"card_id"`
		TabID    *int        `json:"dashboard_tab_id"`
		Row      int         `json:"row"`
		Col      int         `json:"col"`
		SizeX    int         `json:"size_x"`
		SizeY    int         `json:"size_y"`
		Mappings []mbMapping `json:"parameter_mappings"`
		Settings settings    `json:"visualization_settings"`
		Series   []struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"series"`
	}
	mbMapping struct {
		ParameterID string          `json:"parameter_id"`
		CardID      int             `json:"card_id"`
		Target      json.RawMessage `json:"target"`
	}
	mbField struct {
		ID            int    `json:"id"`
		Name          string `json:"name"`
		BaseType      string `json:"base_type"`
		EffectiveType string `json:"effective_type"`
		HasValues     string `json:"has_field_values"`
		Table         struct {
			Schema string `json:"schema"`
			Name   string `json:"name"`
		} `json:"table"`
	}
	mbCompiled struct {
		Query  string `json:"query"`
		Params []any  `json:"params"`
	}
)

// mbEveryone is the group of all users of Metabase.
const mbEveryone = "1"

type mbReader struct {
	ask         asker
	cards       map[int]*mbCard
	snippets    map[string]string // by name
	databases   map[int]mbDatabase
	collections map[int]mbCollection
	open        map[string]bool     // the collections that everyone may see, with "root"
	questions   map[int]*mbQuestion // by the card
	fields      sync.Map            // of *mbFieldAnswer by identifier
}

// mbQuestion is a question with what dashboards need to connect their filters.
type mbQuestion struct {
	*foundQuestion
	card *mbCard
	// inputs has the name of the parameter for a target, see targetOf.
	inputs map[string]string
	// aliases has the columns whose name in the SQL here is another one, by that there.
	aliases map[string]string
	// compares has how the field filter of a tag compares, see operatorOf.
	compares map[string]string
}

const maxQuestions, maxDashboards = 5000, 1000

func tooMany(product Product, what string, most int) error {
	return sourceError("source_too_large", "%s has more than %d %s, which is more than one import can read.", product.name(), most, what)
}

// readMetabase reads an installation of Metabase and converts what it has.
func readMetabase(ctx context.Context, ask asker) (*found, error) {
	r := &mbReader{ask: ask, cards: map[int]*mbCard{}, snippets: map[string]string{}, databases: map[int]mbDatabase{}, collections: map[int]mbCollection{}, open: map[string]bool{}, questions: map[int]*mbQuestion{}}
	var properties mbProperties
	if err := ask.get(ctx, "/api/session/properties", &properties); err != nil {
		return nil, unknownVersion(Metabase, err)
	}
	if !strings.HasPrefix(properties.Version.Tag, "v") {
		return nil, unknownVersion(Metabase, errMissing)
	}
	f := &found{Product: Metabase, Version: strings.TrimPrefix(properties.Version.Tag, "v"), Instance: properties.SiteUUID}
	// Only administrators get these. So whoever does not have their rights learns it, and not that there is nothing.
	var databases struct {
		Data []mbDatabase `json:"data"`
	}
	graph := struct {
		Groups map[string]map[string]string `json:"groups"`
	}{}
	if err := ask.get(ctx, "/api/collection/graph", &graph); err != nil {
		return nil, unknownVersion(Metabase, err)
	}
	for id, access := range graph.Groups[mbEveryone] {
		r.open[id] = access == "read" || access == "write"
	}
	if err := ask.get(ctx, "/api/database", &databases); err != nil {
		return nil, unknownVersion(Metabase, err)
	}
	var (
		collections []mbCollection
		snippets    []mbSnippet
		cards       []*mbCard
		list        []mbSummary
	)
	for path, target := range map[string]any{"/api/collection": &collections, "/api/native-query-snippet": &snippets, "/api/card": &cards, "/api/dashboard": &list} {
		if err := ask.get(ctx, path, target); err != nil {
			return nil, unknownVersion(Metabase, err)
		}
	}
	for _, c := range collections {
		if id, err := strconv.Atoi(string(c.ID)); err == nil {
			r.collections[id] = c
		}
	}
	for _, s := range snippets {
		r.snippets[s.Name] = s.Content
	}
	others := map[string]int{}
	for _, d := range databases.Data {
		r.databases[d.ID] = d
		if d.Engine == "postgres" {
			c := mbConnection(d)
			c.TimeZone, c.FirstWeekday = properties.TimeZone, properties.FirstWeekday
			f.Connections = append(f.Connections, c)
		} else {
			others[d.Engine]++
		}
	}
	for _, engine := range slices.Sorted(maps.Keys(others)) {
		f.Other = append(f.Other, fmt.Sprintf("Databases of the kind %s: %d. Plotgres reads only PostgreSQL.", cut(engine, 40), others[engine]))
	}
	cards = slices.DeleteFunc(cards, func(c *mbCard) bool { return c == nil || c.Archived })
	list = slices.DeleteFunc(list, func(d mbSummary) bool { return d.Archived })
	if len(cards) > maxQuestions {
		return nil, tooMany(Metabase, "questions", maxQuestions)
	}
	if len(list) > maxDashboards {
		return nil, tooMany(Metabase, "dashboards", maxDashboards)
	}
	slices.SortFunc(cards, func(a, b *mbCard) int { return cmp.Compare(a.ID, b.ID) })
	slices.SortFunc(list, func(a, b mbSummary) int { return cmp.Compare(a.ID, b.ID) })
	for _, c := range cards {
		r.cards[c.ID] = c
	}
	dashboards := make([]*mbDashboard, len(list))
	err := each(ctx, len(list), func(ctx context.Context, i int) error {
		err := ask.get(ctx, "/api/dashboard/"+strconv.Itoa(list[i].ID), &dashboards[i])
		if errors.Is(err, errMissing) { // It was deleted a moment ago.
			dashboards[i], err = nil, nil
		}
		return err
	})
	if err != nil {
		return nil, unknownVersion(Metabase, err)
	}
	dashboards = slices.DeleteFunc(dashboards, func(d *mbDashboard) bool { return d == nil || d.Archived })
	needed := fieldsNeeded(dashboards)
	converted := make([]*mbQuestion, len(cards))
	if err := each(ctx, len(cards), func(ctx context.Context, i int) (err error) {
		converted[i], err = r.question(ctx, cards[i], needed[cards[i].ID])
		return err
	}); err != nil {
		return nil, unknownVersion(Metabase, err)
	}
	for _, q := range converted {
		r.questions[q.card.ID] = q
		f.Questions = append(f.Questions, q.foundQuestion)
	}
	for _, d := range dashboards {
		f.Dashboards = append(f.Dashboards, r.dashboard(d))
	}
	r.countOthers(ctx, f)
	return f, nil
}

// unknownVersion says that an answer is not what it should be. Other errors already say what is wrong.
func unknownVersion(product Product, err error) error {
	if errors.Is(err, errMissing) || errors.As(err, new(*refusal)) {
		return (&source{product: product}).unexpected()
	}
	return err
}

// countOthers names what is not imported. If it cannot be read, the import goes on without it.
func (r *mbReader) countOthers(ctx context.Context, f *found) {
	var alerts, subscriptions []struct {
		Archived bool `json:"archived"`
		Active   bool `json:"active"`
	}
	if r.ask.get(ctx, "/api/alert", &alerts) == nil || r.ask.get(ctx, "/api/notification?payload_type=notification/card", &alerts) == nil {
		if len(alerts) > 0 {
			f.Other = append(f.Other, fmt.Sprintf("Alerts: %d. Make them again in Plotgres, and turn them off there, so that no message is sent twice.", len(alerts)))
		}
	}
	if r.ask.get(ctx, "/api/pulse", &subscriptions) == nil && len(subscriptions) > 0 {
		f.Other = append(f.Other, fmt.Sprintf("Subscriptions to dashboards: %d. Plotgres calls them reports. Make them again there.", len(subscriptions)))
	}
}

func mbConnection(d mbDatabase) *foundConnection {
	c := &foundConnection{ID: strconv.Itoa(d.ID), Name: d.Name, Host: d.Details.text("host"), Port: 5432, Database: d.Details.text("dbname"), Username: d.Details.text("user"), TLSMode: "disable"}
	if c.Database == "" {
		c.Database = d.Details.text("db")
	}
	if port := d.Details.number("port"); port != nil {
		c.Port = int(*port)
	}
	if d.Details.flag("ssl") {
		c.setTLS(cmp.Or(d.Details.text("ssl-mode"), "require"))
	}
	if d.Details.flag("tunnel-enabled") {
		c.Notes = append(c.Notes, note{"Metabase reaches this database through an SSH tunnel, whose settings are not imported.", "Add the tunnel with its key to the connection before you use it, or enter a host that Plotgres can reach."})
		c.Tunnel = tunnelPlace(d.Details.text("tunnel-host"), d.Details.number("tunnel-port"))
	}
	if d.Details.flag("ssl-use-client-auth") {
		c.Notes = append(c.Notes, note{"Metabase shows a certificate of its own to this database, which is not imported.", "Add the certificate and its key to the connection."})
	}
	return c
}

// tunnelPlace is where an SSH server is, as Plotgres compares it.
func tunnelPlace(host string, port *float64) string {
	number := 22
	if port != nil {
		number = int(*port)
	}
	return net.JoinHostPort(strings.ToLower(host), strconv.Itoa(number))
}

// setTLS takes over a mode of PostgreSQL. Plotgres has none that can fall back to a connection without TLS.
func (c *foundConnection) setTLS(mode string) {
	switch mode {
	case "disable", "require":
		c.TLSMode = mode
	case "verify-ca", "verify-full":
		c.TLSMode = mode
		c.Notes = append(c.Notes, note{"The certificate of its authority is not imported.", "If the authority is your own, add its certificate to the connection."})
	default:
		c.TLSMode = "require"
		c.Notes = append(c.Notes, note{fmt.Sprintf("The TLS mode %q can fall back to a connection without TLS. Plotgres always uses TLS here.", cut(mode, 30)), "If the database has no TLS, choose the mode disable."})
	}
}

// place puts something into the folder of its collection, and says whether everybody could see it.
func (r *mbReader) place(i *item, collectionID *int) {
	if collectionID == nil {
		if !r.open["root"] {
			i.Private = "In Metabase, not everybody may see its collection."
		}
		return
	}
	c, ok := r.collections[*collectionID]
	if !ok {
		i.Private = "Its collection in Metabase is not known."
		return
	}
	personal := false
	for _, id := range append(strings.Split(strings.Trim(c.Location, "/"), "/"), strconv.Itoa(*collectionID)) {
		number, err := strconv.Atoi(id)
		if err != nil {
			continue
		}
		above := r.collections[number]
		personal = personal || above.IsPersonal || above.OwnerID != nil
		i.Folder = append(i.Folder, above.Name)
	}
	switch {
	case personal:
		i.Private = "It is in a personal collection in Metabase."
	case !r.open[strconv.Itoa(*collectionID)]:
		i.Private = "In Metabase, not everybody may see its collection."
	}
}

// question converts a card. wanted are the columns on which filters of dashboards act.
func (r *mbReader) question(ctx context.Context, c *mbCard, wanted []fieldTarget) (*mbQuestion, error) {
	q := &mbQuestion{card: c, inputs: map[string]string{}, compares: map[string]string{}, foundQuestion: &foundQuestion{
		item: item{ID: strconv.Itoa(c.ID), Name: c.Name, Description: c.Description}, ConnectionID: strconv.Itoa(c.DatabaseID),
	}}
	r.place(&q.item, c.CollectionID)
	if d, ok := r.databases[c.DatabaseID]; !ok || d.Engine != "postgres" {
		q.skip("Its database is not PostgreSQL.", "")
		return q, nil
	}
	query, err := parseMBQuery(c.Query)
	if err != nil {
		q.skip("Plotgres does not know the form of this query.", "")
		return q, nil
	}
	c.convertChart(q.foundQuestion)
	switch c.Type {
	case "model":
		q.approximate("It is a model in Metabase. Here it is a question like any other, and its descriptions of columns are left out.", "")
	case "metric":
		q.approximate("It is a metric in Metabase. Here it is a question like any other.", "")
	}
	convert := &mbConverter{reader: r, question: q, names: newNames()}
	if query.isSQL() {
		q.SQL, err = convert.sql(ctx, query, c.Parameters)
	} else {
		q.SQL, err = convert.built(ctx, query, wanted)
	}
	if known := new(reason); errors.As(err, &known) {
		q.skip(known.text, known.todo)
		return q, nil
	}
	if err != nil {
		return nil, err
	}
	q.keepUsed()
	q.checkStatements()
	if query.isSQL() {
		names, _ := c.Settings.tableColumns()
		q.noteRenamed(names, "_")
	} else { // Here Metabase gives each column a name of its own.
		q.rename(c.Columns)
		q.checkNames()
	}
	q.workOutBoxes()
	return q, nil
}

// reason is why one question cannot be converted.
type reason struct{ text, todo string }

func (r *reason) Error() string { return r.text }

func because(text, todo string) error { return &reason{text, todo} }

type mbFieldAnswer struct {
	once  sync.Once
	field mbField
	err   error
}

// field returns a column of a table.
func (r *mbReader) field(ctx context.Context, id int) (mbField, error) {
	stored, _ := r.fields.LoadOrStore(id, &mbFieldAnswer{})
	answer := stored.(*mbFieldAnswer)
	answer.once.Do(func() { answer.err = r.ask.get(ctx, "/api/field/"+strconv.Itoa(id), &answer.field) })
	if errors.Is(answer.err, errMissing) || errors.As(answer.err, new(*refusal)) {
		return mbField{}, because("It uses a column that Metabase does not know any more.", "")
	}
	return answer.field, answer.err
}

func (f mbField) sql() string {
	quote := func(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }
	column := quote(f.Table.Name) + "." + quote(f.Name)
	if f.Table.Schema != "" {
		column = quote(f.Table.Schema) + "." + column
	}
	return column
}

func (f mbField) kind() string { return cmp.Or(f.EffectiveType, f.BaseType) }

const compileTimeout = 30 * time.Second
