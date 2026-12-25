package importing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/connections"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
)

// Action is what the import does with something.
type Action string

// The actions. Those after Use change nothing.
const (
	Create     Action = "create"
	Update     Action = "update"
	Use        Action = "use" // a connection that exists
	Unchanged  Action = "unchanged"
	ChangedIn  Action = "changed_here"
	ArchivedIn Action = "archived_here"
	DeletedIn  Action = "deleted_here"
	LeftOut    Action = "left_out"
	// ClosedThere is for what others see here, and not everybody may see there any more.
	ClosedThere Action = "closed_there"
	// Impossible is for what is skipped.
	Impossible Action = "none"
)

// reference names something in the other product.
type reference struct {
	Kind library.Kind `json:"kind"`
	ID   string       `json:"id"`
}

// connectionChoice is what a person decided about a database.
type connectionChoice struct {
	ID     string `json:"id"`
	Action Action `json:"action"` // Create, Use or LeftOut
	// ConnectionID is that of Plotgres for Use.
	ConnectionID string `json:"connection_id"`
}

// choices are what a person can decide.
type choices struct {
	// SameAs is an earlier source whose address changed.
	SameAs string `json:"same_as"`
	// FolderID is library.Personal, or the folder below which the folders of the other product come.
	FolderID    string             `json:"folder_id"`
	Connections []connectionChoice `json:"connections"`
	LeaveOut    []reference        `json:"leave_out"`
	// Overwrite has what was changed or deleted here, and is taken from there again.
	Overwrite []reference `json:"overwrite"`
}

type connectionReport struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Address  string `json:"address"`
	Database string `json:"database"`
	Action   Action `json:"action"`
	// ConnectionID and ConnectionName are of the one that is used.
	ConnectionID   string `json:"connection_id,omitempty"`
	ConnectionName string `json:"connection_name,omitempty"`
	// DefaultAccess is what everybody may do with it.
	DefaultAccess access.Level `json:"default_access"`
	// Problem is why it cannot be created.
	Problem string `json:"problem,omitempty"`
	Notes   []note `json:"notes"`

	draft connections.Draft
}

// itemReport is what happens to a question or a dashboard.
type itemReport struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Folder       []string `json:"folder"`
	ConnectionID string   `json:"connection_id,omitempty"` // there
	Result       Result   `json:"result"`
	Action       Action   `json:"action"`
	// Private is whether only the administrator who imports it, and other administrators, see it afterwards.
	Private       bool   `json:"private"`
	PrivateReason string `json:"private_reason,omitempty"`
	// Moves is whether it leaves the personal folder into which an earlier import put it.
	Moves bool `json:"moves"`
	// Publishes is whether an update shows others what not everybody may see there.
	Publishes bool   `json:"publishes"`
	Notes     []note `json:"notes"`
	// LocalID is that of Plotgres, once there is one.
	LocalID string `json:"local_id,omitempty"`
	// Ends is what goes or stops here with an update, and Outside who else sees it, in sentences. See dashboards.Watch.
	Ends    []string `json:"ends"`
	Outside []string `json:"outside"`

	local localItem
	hash  []byte
	// reconnected is whether the person chose another connection than the one that it has here.
	reconnected bool
	// instead is the identifier under which an earlier import remembered it, if that is another one.
	instead string
	kind    library.Kind
	// closed is whether not everybody may see it there.
	closed bool
}

func (r *itemReport) writes() bool { return r.Action == Create || r.Action == Update }

// exists is whether it is in Plotgres after the import, and not in the archive.
func (r *itemReport) exists() bool {
	return r.writes() || r.Action == Unchanged || r.Action == ChangedIn || r.Action == ClosedThere || (r.Action == LeftOut || r.Action == Impossible) && r.local.isThere()
}

// Report is what a dry run and an import say.
type Report struct {
	// Plan is the fingerprint of everything that the import does.
	//
	// It has two parts: what is known without doing it, and what an update ends.
	Plan        string              `json:"plan"`
	Product     Product             `json:"product"`
	Version     string              `json:"version"`
	Tested      bool                `json:"tested"`
	Address     string              `json:"address"`
	Connections []*connectionReport `json:"connections"`
	Questions   []*itemReport       `json:"questions"`
	Dashboards  []*itemReport       `json:"dashboards"`
	Other       []string            `json:"other"`
	// Problem is why this import would fail, if a dry run found that out.
	Problem string `json:"problem,omitempty"`
}

// plan is a report with what is written.
type plan struct {
	Report
	in         choices
	userID     string                    // of whoever imports
	questions  map[string]*foundQuestion // by the identifier there
	dashboards map[string]*foundDashboard
	of         map[string]*itemReport // of the questions
	order      []string               // of the questions: one that gives a list comes first
	cards      map[string]localCard
	filters    map[string]string // here, by what the product calls them
	// unread has the questions that the reader could not convert, so that it is not known which filters act on them.
	unread map[string]bool
}

// localItem is what an earlier import made of something.
type localItem struct {
	known      bool
	id         *string
	version    int // now
	imported   int // the one that the import wrote
	hash       []byte
	archived   bool
	private    bool
	wasPrivate bool
	wasPresent bool // there, at the last import
	ownerID    string
	// connectionID is that of a question.
	connectionID string
	// privateQuestions are those that a dashboard has now.
	privateQuestions []string
	// privateList is one of the lists that a question reads and that only its owner can see, or empty.
	privateList string
	// missingList is one that the team never had, or empty.
	missingList string
}

func (l localItem) isThere() bool { return l.id != nil && !l.archived }

type localCard struct {
	id         string
	questionID *string
}

type localState struct {
	connections map[string]string // by the identifier there
	items       map[library.Kind]map[string]localItem
	cards       map[string]localCard
	filters     map[string]string
}

// readLocal reads what earlier imports from a source made. sourceID can be empty.
func readLocal(ctx context.Context, tx pgx.Tx, sourceID string) (localState, error) {
	state := localState{connections: map[string]string{}, items: map[library.Kind]map[string]localItem{library.Question: {}, library.Dashboard: {}}, cards: map[string]localCard{}, filters: map[string]string{}}
	if sourceID == "" {
		return state, nil
	}
	rows, _ := tx.Query(ctx, "SELECT external_id, connection_id::text FROM plotgres.imported_items WHERE source_id = $1 AND kind = 'connection' AND connection_id IS NOT NULL", sourceID)
	var external, id string
	if _, err := pgx.ForEachRow(rows, []any{&external, &id}, func() error { state.connections[external] = id; return nil }); err != nil {
		return state, fmt.Errorf("find imported connections: %w", err)
	}
	for _, kind := range []library.Kind{library.Question, library.Dashboard} {
		private, connection := "'{}'::text[]", "coalesce(t.connection_id::text, '')"
		// The rule is that of library.CheckReaders.
		list := `coalesce((SELECT min(l.name) FROM plotgres.question_lists u JOIN plotgres.lists l ON l.connection_id = t.connection_id AND l.name = u.name
			WHERE u.question_id = t.id AND l.is_private AND l.owner_id = coalesce(t.owner_id, t.created_by)
				AND NOT EXISTS (SELECT FROM plotgres.lists o WHERE o.connection_id = l.connection_id AND o.name = l.name AND NOT o.is_private)), '')`
		missing := `coalesce((SELECT min(u.name) FROM plotgres.question_lists u WHERE u.question_id = t.id AND ` + library.NeverTeams("t.connection_id", "u.name") + `), '')`
		if kind == library.Dashboard {
			connection, list, missing = "''", "''", "''"
			private = `ARRAY(SELECT q.id::text FROM plotgres.cards c JOIN plotgres.questions q ON q.id = c.question_id WHERE c.dashboard_id = t.id AND q.folder_id IS NULL AND q.archived_at IS NULL ORDER BY q.id)`
		}
		rows, _ := tx.Query(ctx, `
			SELECT i.external_id, t.id::text, coalesce(t.version, 0), i.version, i.content_hash, t.archived_at IS NOT NULL, t.id IS NOT NULL AND t.folder_id IS NULL, i.was_private, i.present, coalesce(t.owner_id::text, t.created_by::text, ''), `+connection+`, `+private+`, `+list+`, `+missing+`
			FROM plotgres.imported_items i LEFT JOIN plotgres.`+string(kind)+`s t ON t.id = i.`+string(kind)+`_id
			WHERE i.source_id = $1 AND i.kind = $2`, sourceID, kind)
		var l localItem
		if _, err := pgx.ForEachRow(rows, []any{&external, &l.id, &l.version, &l.imported, &l.hash, &l.archived, &l.private, &l.wasPrivate, &l.wasPresent, &l.ownerID, &l.connectionID, &l.privateQuestions, &l.privateList, &l.missingList}, func() error {
			l.known = true
			state.items[kind][external] = l
			return nil
		}); err != nil {
			return state, fmt.Errorf("find imported items: %w", err)
		}
	}
	rows, _ = tx.Query(ctx, `
		SELECT i.external_id, c.id::text, c.question_id::text FROM plotgres.imported_items i JOIN plotgres.cards c ON c.id = i.card_id
		WHERE i.source_id = $1 AND i.kind = 'card'`, sourceID)
	var c localCard
	if _, err := pgx.ForEachRow(rows, []any{&external, &c.id, &c.questionID}, func() error { state.cards[external] = c; return nil }); err != nil {
		return state, fmt.Errorf("find imported cards: %w", err)
	}
	rows, _ = tx.Query(ctx, "SELECT external_id, filter_id::text FROM plotgres.imported_items WHERE source_id = $1 AND kind = 'filter' AND filter_id IS NOT NULL", sourceID)
	if _, err := pgx.ForEachRow(rows, []any{&external, &id}, func() error { state.filters[external] = id; return nil }); err != nil {
		return state, fmt.Errorf("find imported filters: %w", err)
	}
	return state, nil
}

// connectionHere is a connection of Plotgres that can be used.
type connectionHere struct {
	ID, Name, Host, Database, Username string
	Port                               int
	DefaultAccess                      access.Level
	TimeZone, FirstWeekday             string
	Tunnel                             string // the SSH server, or empty
}

func hashOf(parts ...any) []byte {
	encoded, err := json.Marshal(parts)
	if err != nil { // Of types that can be encoded.
		panic(err)
	}
	sum := sha256.Sum256(encoded)
	return sum[:]
}

// decide makes the plan. It only reads. f stays as it is, so that the plan can be made again.
func decide(ctx context.Context, tx pgx.Tx, f *found, address, sourceID string, in choices) (*plan, error) {
	p := &plan{in: in, userID: server.CurrentUser(ctx).ID, unread: map[string]bool{}, questions: map[string]*foundQuestion{}, dashboards: map[string]*foundDashboard{}, of: map[string]*itemReport{}, Report: Report{
		Product: f.Product, Version: f.Version, Tested: isTested(f.Product, f.Version), Address: address,
		Connections: []*connectionReport{}, Questions: []*itemReport{}, Dashboards: []*itemReport{}, Other: append([]string{}, f.Other...),
	}}
	local, err := readLocal(ctx, tx, sourceID)
	if err != nil {
		return nil, err
	}
	p.cards, p.filters = local.cards, local.filters
	if in.FolderID != library.Personal {
		if _, err := library.Place(ctx, tx, in.FolderID); err != nil {
			return nil, err
		}
	}
	if err := decideConnections(ctx, tx, p, f, local); err != nil {
		return nil, err
	}
	present := map[string]bool{}
	for _, q := range f.Questions {
		present[q.ID] = true
	}
	for _, q := range f.Questions {
		copied := *q
		copied.Notes, copied.Parameters = slices.Clone(q.Notes), slices.Clone(q.Parameters)
		copied.clean()
		p.questions[q.ID] = &copied
		p.unread[q.ID] = q.Why != nil
		before, instead := remembered(q, local.items[library.Question], present)
		p.decideQuestion(&copied, before)
		p.of[q.ID].instead = instead
	}
	p.settleLists()
	for _, r := range p.Questions {
		p.finishQuestion(r)
	}
	p.noteHiddenLists()
	fits, err := parametersHere(ctx, tx, p)
	if err != nil {
		return nil, err
	}
	for _, d := range f.Dashboards {
		copied := *d
		copied.Notes, copied.Cards, copied.Filters = slices.Clone(d.Notes), slices.Clone(d.Cards), slices.Clone(d.Filters)
		copied.clean()
		p.dashboards[d.ID] = &copied
		p.decideDashboard(&copied, local.items[library.Dashboard][d.ID], fits)
	}
	p.Plan = p.fingerprint()
	return p, nil
}

// remembered returns what an earlier import made of a question. A new one of a query takes the place of the one that has
// gone there since the last import, such as a chart that of the table, so that nothing is there twice. Only if there is one
// such, and it was not deleted here: otherwise nobody can tell, and it is a new question. instead is then the identifier of
// that one.
func remembered(q *foundQuestion, items map[string]localItem, present map[string]bool) (l localItem, instead string) {
	if l, ok := items[q.ID]; ok || q.Origin == "" {
		return l, ""
	}
	gone := []string{}
	for id, l := range items {
		if strings.HasPrefix(id, q.Origin+"/") && !present[id] && l.wasPresent && l.isThere() {
			gone = append(gone, id)
		}
	}
	if len(gone) != 1 {
		return localItem{}, ""
	}
	present[gone[0]] = true // Only one can have it.
	return items[gone[0]], gone[0]
}

// fingerprint covers what the report says, what is written, and from which versions it began.
func (p *plan) fingerprint() string {
	parts := []any{p.Report, p.in.FolderID}
	for _, c := range p.Connections {
		parts = append(parts, c.draft)
	}
	for _, list := range [][]*itemReport{p.Questions, p.Dashboards} {
		for _, r := range list {
			parts = append(parts, r.hash, r.local.version, r.reconnected, r.instead)
		}
	}
	return hex.EncodeToString(hashOf(parts...))
}

// seal adds what was found by doing it to the fingerprint.
func (p *plan) seal() {
	parts := []any{p.Problem}
	for _, list := range [][]*itemReport{p.Questions, p.Dashboards} {
		for _, r := range list {
			if len(r.Ends)+len(r.Outside) > 0 {
				parts = append(parts, r.kind, r.ID, r.Ends, r.Outside)
			}
		}
	}
	p.Plan += "." + hex.EncodeToString(hashOf(parts...))
}

// maxNewPlaces is below the limit for the tests of connections, which counts them too.
const maxNewPlaces = 15

func decideConnections(ctx context.Context, tx pgx.Tx, p *plan, f *found, local localState) error {
	rows, _ := tx.Query(ctx, `SELECT id::text, name, host, database, username, port, default_access, time_zone, first_weekday,
			CASE WHEN ssh_host = '' THEN '' WHEN strpos(ssh_host, ':') > 0 THEN '[' || lower(ssh_host) || ']:' || ssh_port ELSE lower(ssh_host) || ':' || ssh_port END
		FROM plotgres.connections ORDER BY created_at, id`)
	here, err := pgx.CollectRows(rows, pgx.RowToStructByPos[connectionHere])
	if err != nil {
		return fmt.Errorf("list connections: %w", err)
	}
	places := map[string]bool{}
	for _, c := range f.Connections {
		r := &connectionReport{ID: c.ID, Name: cut(oneLine(c.Name), 100), Database: cut(oneLine(c.Database), 100), Notes: append([]note{}, c.Notes...), DefaultAccess: access.None}
		r.Address = cut(oneLine(fmt.Sprintf("%s:%d", c.Host, c.Port)), 300)
		r.draft = c.draft
		p.Connections = append(p.Connections, r)
		choice := connectionChoice{Action: Create}
		at := slices.IndexFunc(p.in.Connections, func(chosen connectionChoice) bool { return chosen.ID == c.ID })
		used := slices.IndexFunc(here, func(h connectionHere) bool { return h.ID == local.connections[c.ID] })
		same := slices.IndexFunc(here, func(h connectionHere) bool {
			return h.Host == c.Host && h.Port == c.Port && h.Database == c.Database && h.Username == c.Username && h.Tunnel == c.Tunnel
		})
		switch {
		case at >= 0:
			choice = p.in.Connections[at]
		case used >= 0:
			choice = connectionChoice{Action: Use, ConnectionID: here[used].ID}
		case same >= 0:
			choice = connectionChoice{Action: Use, ConnectionID: here[same].ID}
		}
		switch r.Action = choice.Action; choice.Action {
		case Create:
			r.Problem = c.problem
			if places[r.Address] = true; len(places) > maxNewPlaces {
				r.Problem = fmt.Sprintf("One import can add databases on at most %d servers. Leave this one out and import again afterwards.", maxNewPlaces)
			}
		case Use:
			id, err := access.ParseID(choice.ConnectionID)
			i := slices.IndexFunc(here, func(h connectionHere) bool { return h.ID == id })
			if err != nil || i < 0 {
				return server.Invalid("unknown_connection", "This connection does not exist any more. Choose another one.")
			}
			r.ConnectionID, r.ConnectionName, r.DefaultAccess = id, here[i].Name, here[i].DefaultAccess
			r.Notes = []note{} // They are about a new one.
			if zone := here[i].TimeZone; c.TimeZone != "" && c.TimeZone != zone {
				r.Notes = append(r.Notes, note{fmt.Sprintf("Days begin in the time zone %s there, and in %s with this connection. Numbers for days and periods can differ.", cut(oneLine(c.TimeZone), 60), zone), "Change the time zone of the connection, or make a new one."})
			}
			if first := c.draft.FirstWeekday; first != "" && first != here[i].FirstWeekday {
				r.Notes = append(r.Notes, note{fmt.Sprintf("Weeks begin on %s there, and on %s with this connection.", first, here[i].FirstWeekday), "Change it in the connection, or make a new one."})
			}
		case LeftOut:
		case Update, Unchanged, ChangedIn, ArchivedIn, DeletedIn, ClosedThere, Impossible:
			fallthrough
		default:
			return server.Invalid("invalid_action", "A connection can be created, used or left out.")
		}
	}
	return nil
}

// decideItem says what happens to something, once its hash is known.
func (p *plan) decideItem(r *itemReport, kind library.Kind) {
	named := reference{kind, r.ID}
	again := slices.Contains(p.in.Overwrite, named)
	r.kind = kind
	same := slices.Equal(r.local.hash, r.hash) && !r.reconnected
	switch l := r.local; {
	case r.Result == Skipped:
		r.Action = Impossible
	case slices.Contains(p.in.LeaveOut, named):
		r.Action = LeftOut
	case !l.known:
		r.Action = Create
	case l.id == nil && !again:
		r.Action = DeletedIn
	case l.id == nil:
		r.Action = Create
	case l.archived:
		r.Action = ArchivedIn
	case l.version != l.imported && !again:
		r.Action = ChangedIn
	case same && l.version == l.imported:
		r.Action = Unchanged
	default:
		r.Action = Update
	}
	if l := r.local; l.id != nil {
		r.LocalID = *l.id
	}
}

// decidePrivacy says who sees something afterwards. reason is why it cannot be shared, or empty.
func (p *plan) decidePrivacy(r *itemReport, reason string) {
	r.Publishes = r.closed && r.local.isThere() && !r.local.private
	if r.Action == Update && r.Publishes && !slices.Contains(p.in.Overwrite, reference{r.kind, r.ID}) {
		r.Action = ClosedThere
	}
	team := p.in.FolderID != library.Personal && reason == ""
	r.PrivateReason = reason
	if r.Action == Create {
		r.Private = !team
		return
	}
	r.Moves = team && r.exists() && r.Action != LeftOut && r.Action != Impossible && r.local.private && r.local.wasPrivate && r.local.ownerID == p.userID
	r.Private = r.local.private && !r.Moves
	if r.Moves && r.Action != Update && r.local.privateList != "" { // Somebody can have changed what it asks. An update asks something else.
		r.Moves, r.Private, r.PrivateReason = false, true, "It reads your private list "+r.local.privateList+". Share the list with the team first."
		return
	}
	if r.Moves && r.Action != Update && r.local.missingList != "" {
		r.Moves, r.Private, r.PrivateReason = false, true, "It reads the list "+r.local.missingList+", which the team does not have. Make a list of the team with this name first."
		return
	}
	switch {
	case !r.Private:
		r.PrivateReason = ""
	case r.local.ownerID != p.userID:
		r.PrivateReason = "It belongs to another administrator, who can share it."
	}
}

func (p *plan) connection(id string) *connectionReport {
	i := slices.IndexFunc(p.Connections, func(c *connectionReport) bool { return c.ID == id })
	if i < 0 {
		return nil
	}
	return p.Connections[i]
}

func newReport(i *item, l localItem) *itemReport {
	return &itemReport{ID: i.ID, Name: i.Name, Folder: i.Folder, local: l, closed: i.Private != "", Ends: []string{}, Outside: []string{}}
}

// decideQuestion comes before the lists of values are settled, which depend on other questions.
func (p *plan) decideQuestion(q *foundQuestion, l localItem) {
	r := newReport(&q.item, l)
	r.ConnectionID = q.ConnectionID
	p.Questions = append(p.Questions, r)
	p.of[q.ID] = r
	if c := p.connection(q.ConnectionID); q.Why == nil {
		switch {
		case c == nil:
			q.skip("Its connection is not known.", "")
		case c.Action == LeftOut:
			q.skip("Its connection is left out.", "")
		case c.Problem != "":
			q.skip("Its connection cannot be created.", "Choose a connection that exists already.")
		}
	}
	if q.Why == nil {
		problem := new(server.APIError)
		if err := q.draft().Check(); errors.As(err, &problem) {
			q.skip("Plotgres does not accept it: "+problem.Message, "Copy the SQL by hand and correct it.")
		} else if err != nil {
			q.skip("Plotgres does not accept it.", "")
		}
	}
	r.Result = q.result()
	p.decideItem(r, library.Question)
}

func (q *foundQuestion) draft() questions.Draft {
	sql := q.SQL
	return questions.Draft{Name: q.Name, Description: q.Description, SQL: &sql, Parameters: q.Parameters, Visualization: q.Visualization, Tags: q.Tags}
}

// settleLists leaves out the lists of values whose question is not there, and puts the questions in an order in which each
// comes after those that give its lists.
func (p *plan) settleLists() {
	state := map[string]int{} // 1 while it is visited, and 2 afterwards
	var visit func(id string)
	visit = func(id string) {
		state[id] = 1
		q := p.questions[id]
		for i, declared := range q.Parameters {
			list := declared.Choices
			if list == nil || list.From != parameters.FromQuestion {
				continue
			}
			giver := p.of[list.QuestionID]
			if giver != nil && giver.exists() && state[list.QuestionID] == 0 {
				visit(list.QuestionID)
			}
			if giver == nil || !giver.exists() || state[list.QuestionID] == 1 {
				q.Parameters[i].Choices = nil
				q.approximate(fmt.Sprintf("The list of values of %s is left out, because its question is not imported.", labelOf(declared)), "Add another list, or type the values.")
			}
		}
		state[id] = 2
		p.order = append(p.order, id)
	}
	for _, r := range p.Questions {
		if state[r.ID] == 0 {
			visit(r.ID)
		}
	}
}

func (p *plan) finishQuestion(r *itemReport) {
	q := p.questions[r.ID]
	r.Result, r.Notes = q.result(), notesOf(&q.item)
	// Which connection it uses is not a part of the hash, because one that is made now has no identifier yet.
	c := p.connection(q.ConnectionID)
	r.reconnected = r.local.isThere() && c != nil && c.ConnectionID != r.local.connectionID
	r.hash = hashOf(q.Name, q.Description, q.SQL, q.Parameters, q.Visualization)
	p.decideItem(r, library.Question)
	p.decidePrivacy(r, q.Private)
}

// ownerOf returns to whom something is private: to whoever imports it, if it is new.
func ownerOf(r *itemReport, userID string) string {
	if r.local.isThere() {
		return r.local.ownerID
	}
	return userID
}

// noteHiddenLists comes once it is known what is private.
func (p *plan) noteHiddenLists() {
	for _, r := range p.Questions {
		q := p.questions[r.ID]
		for _, declared := range q.Parameters {
			list := declared.Choices
			if r.Private || !r.writes() && !r.Moves || list == nil || list.From != parameters.FromQuestion || !p.of[list.QuestionID].Private {
				continue
			}
			q.approximate(fmt.Sprintf("Others do not get the list of values of %s, because the question %q is private.", labelOf(declared), p.of[list.QuestionID].Name), "Share that question too.")
			r.Result, r.Notes = q.result(), notesOf(&q.item)
		}
	}
}

func notesOf(i *item) []note {
	if i.Why != nil {
		return []note{*i.Why}
	}
	return append([]note{}, i.Notes...)
}

// parametersHere returns the parameters that questions use which are not as the import made them, by the identifier there.
// Filters must fit those, and not what the other product has.
func parametersHere(ctx context.Context, tx pgx.Tx, p *plan) (map[string][]parameters.Parameter, error) {
	here := map[string][]parameters.Parameter{}
	for _, r := range p.Questions {
		if !r.exists() || r.writes() || r.Action == Unchanged {
			continue
		}
		q, _, err := questions.Open(ctx, tx, server.CurrentUser(ctx), r.LocalID)
		if err != nil {
			return nil, err
		}
		used, err := q.UsedParameters()
		if problem := new(server.APIError); err != nil && !errors.As(err, &problem) {
			return nil, err
		}
		here[r.ID] = used
	}
	return here, nil
}

func (p *plan) decideDashboard(d *foundDashboard, l localItem, here map[string][]parameters.Parameter) {
	r := newReport(&d.item, l)
	p.Dashboards = append(p.Dashboards, r)
	private := ""
	sharedHere := l.isThere() && !l.private
	d.Cards = slices.DeleteFunc(d.Cards, func(c foundCard) bool {
		if c.QuestionID == "" {
			return false
		}
		q := p.of[c.QuestionID]
		switch {
		case q == nil || !q.exists():
			name := c.Title
			if q != nil {
				name = q.Name
			}
			d.approximate(fmt.Sprintf("The card %q is left out, because its question is not imported.", name), "")
			return true
		case q.Private && sharedHere:
			d.approximate(fmt.Sprintf("The card %q is left out, because its question is private and others see this dashboard.", q.Name), "Share the question and import again.")
			return true
		case q.Private && ownerOf(q, p.userID) != ownerOf(r, p.userID):
			d.approximate(fmt.Sprintf("The card %q is left out, because its question is private to somebody else.", q.Name), "Share the question and import again.")
			return true
		case q.Private && p.in.FolderID != library.Personal: // Otherwise everything is private.
			private = "It has a question that stays private."
		}
		return false
	})
	if len(d.Cards) > maxCards {
		d.approximate(fmt.Sprintf("It has more than %d cards. The others are left out.", maxCards), "Make a second dashboard for them.")
		d.Cards = d.Cards[:maxCards]
	}
	used := map[string]bool{}
	for i, c := range d.Cards {
		fitting := map[string]string{}
		for _, parameter := range slices.Sorted(maps.Keys(c.Parameters)) {
			filter := c.Parameters[parameter]
			declared, changed := here[c.QuestionID]
			if changed && !p.fits(d, filter, declared, parameter) {
				d.approximate(fmt.Sprintf("The filter %q does not act on %q, because the question was changed here.", filter, p.of[c.QuestionID].Name), "Connect it by hand.")
				continue
			}
			fitting[parameter], used[filter] = filter, true
		}
		d.Cards[i].Parameters = fitting
	}
	d.Filters = slices.DeleteFunc(d.Filters, func(f parameters.Parameter) bool { return !used[f.Name] })
	for i, f := range d.Filters {
		if f.Choices == nil {
			continue
		}
		list := *f.Choices
		d.Filters[i].Choices = &list
		giver := p.of[list.QuestionID]
		connection := p.connection(list.ConnectionID)
		switch {
		case list.From == parameters.FromQuestion && (giver == nil || !giver.exists() || giver.Private && (sharedHere || ownerOf(giver, p.userID) != ownerOf(r, p.userID))),
			list.From == parameters.FromColumn && (connection == nil || connection.Action == LeftOut):
			d.Filters[i].Choices = nil
			d.approximate(fmt.Sprintf("The list of values of the filter %s is left out, because its question is not imported, or private.", labelOf(f)), "Add another list, or type the values.")
		case list.From == parameters.FromQuestion && giver.Private && p.in.FolderID != library.Personal:
			private = "It has a question that stays private."
		}
	}
	incomplete := slices.ContainsFunc(d.Cards, func(c foundCard) bool { return p.unread[c.QuestionID] })
	r.hash = hashOf(d.Name, d.Description, d.RefreshSeconds, d.Filters, d.Tabs, d.Cards)
	r.Result = d.result()
	p.decideItem(r, library.Dashboard)
	if incomplete && r.Action == Update && !slices.Contains(p.in.Overwrite, reference{library.Dashboard, r.ID}) {
		r.Action = Unchanged
		d.approximate("It stays as it is, because one of its questions cannot be read there now.", "Correct the question there and import again.")
	}
	r.Result, r.Notes = d.result(), notesOf(&d.item)
	if d.Private != "" {
		private = d.Private
	}
	p.decidePrivacy(r, private)
	if r.Moves && r.Action != Update { // Somebody can have added others.
		moved := map[string]bool{}
		for _, q := range p.Questions {
			moved[q.LocalID] = q.Moves
		}
		if slices.ContainsFunc(l.privateQuestions, func(id string) bool { return !moved[id] }) {
			r.Moves, r.Private, r.PrivateReason = false, true, "It has a question that stays private."
		}
	}
}

const maxCards = 100

// fits is whether a filter can act on a parameter of a question as it is here.
func (p *plan) fits(d *foundDashboard, filter string, declared []parameters.Parameter, parameter string) bool {
	i := slices.IndexFunc(d.Filters, func(f parameters.Parameter) bool { return f.Name == filter })
	return i >= 0 && slices.ContainsFunc(declared, func(q parameters.Parameter) bool {
		return q.Name == parameter && q.Type == d.Filters[i].Type && (q.Multiple || !d.Filters[i].Multiple)
	})
}

// draft is a dashboard for the package dashboards. local has the identifiers of the questions.
func (d *foundDashboard) draft(p *plan) (dashboards.Draft, []dashboards.PlacedCard) {
	next := dashboards.Draft{Name: d.Name, Description: d.Description, RefreshSeconds: d.RefreshSeconds, Tabs: d.Tabs, Tags: d.Tags}
	for _, f := range d.Filters {
		list := f.Choices
		if list != nil {
			copied := *list
			list = &copied
			if list.From == parameters.FromQuestion {
				list.QuestionID = p.of[list.QuestionID].LocalID
			}
			if list.From == parameters.FromColumn {
				list.ConnectionID = p.connection(list.ConnectionID).ConnectionID
			}
		}
		next.Filters = append(next.Filters, dashboards.FilterDraft{Name: f.Name, Label: f.Label, Type: f.Type, DefaultValue: f.DefaultValue, Multiple: f.Multiple, DefaultValues: f.DefaultValues, Choices: list})
	}
	cards := make([]dashboards.PlacedCard, len(d.Cards))
	for i, c := range d.Cards {
		card := dashboards.PlacedCard{CardDraft: dashboards.CardDraft{Title: c.Title, Tab: c.Tab, Parameters: c.Parameters, Size: dashboards.Size{Place: &dashboards.Place{X: c.X, Y: c.Y, Width: c.Width, Height: c.Height}}}}
		before, known := p.cards[c.ID]
		if c.QuestionID == "" {
			card.Text, card.Format = &d.Cards[i].Text, &d.Cards[i].Format
			known = known && before.questionID == nil
		} else {
			id := p.of[c.QuestionID].LocalID
			card.QuestionID = &id
			known = known && before.questionID != nil && *before.questionID == id
		}
		if known {
			card.ID = before.id
		}
		cards[i] = card
	}
	return next, cards
}
