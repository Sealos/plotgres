package files

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/versions"
)

// action is what a run does with an item.
type action string

const (
	create    action = "create"
	update    action = "update"
	unchanged action = "unchanged"
	// stays is for what is left as it is, for the reason in the notes.
	stays action = "stays"
	// gone is for what is not in the files any more, and toArchive for the same if the run archives it.
	gone      action = "gone"
	toArchive action = "archive"
)

// change is what happens to one item.
type change struct {
	Kind   Kind   `json:"kind"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Path   string `json:"path"`
	Action action `json:"action"`
	// Fields are those that get another value.
	Fields []string `json:"fields"`
	// ChangedHere is whether somebody changed it in Plotgres since the last run, which this one replaces.
	ChangedHere bool     `json:"changed_here"`
	Notes       []string `json:"notes"`
	// Ends is what goes or stops with the change, and Outside what people without an account see of it. Both are sentences, see
	// dashboards.Watch.
	Ends    []string `json:"ends"`
	Outside []string `json:"outside"`
	// Problem is why it cannot be done, or empty. With one, nothing at all is done.
	Problem string `json:"problem,omitempty"`

	local   string // its identifier here, or empty
	version int    // the one here before the run
	before  []byte // the fingerprint of what it was here, for what has no version
}

func (c *change) note(format string, args ...any) {
	c.Notes = append(c.Notes, fmt.Sprintf(format, args...))
}

// Report is what a run did, or would do.
type Report struct {
	Source string `json:"source"`
	// Plan is the fingerprint of all of it. Whoever applies the files sends the one that they saw.
	Plan     string    `json:"plan"`
	Changes  []*change `json:"changes"`
	Problems []problem `json:"problems"`
	// Applied is false for a dry run, and if there are problems.
	Applied bool `json:"applied"`
}

func (r *Report) blocked() bool {
	return len(r.Problems) > 0 || slices.ContainsFunc(r.Changes, func(c *change) bool { return c.Problem != "" })
}

// options are what the person decided.
type options struct {
	// ArchiveMissing archives questions and dashboards that are not in the files any more.
	ArchiveMissing bool `json:"archive_missing"`
	// TakeOver lets these files have what others manage.
	TakeOver bool `json:"take_over"`
}

// applying is one run. It does everything in the transaction, also for a dry run, which takes it back.
type applying struct {
	*state
	service *Service
	files   *set
	parts   []Kind
	options options
	// writes is false for a dry run.
	writes bool
	report *Report
	// changes are those of the items in the files.
	changes map[*wanted]*change
	// here has the items that exist, by their identifiers in the files: those from before and those of this run.
	here map[Kind]map[string]string
	// taken says which item of the files has something here.
	taken map[string]*wanted
	// written are the dashboards that are done, so that their filters are those of the files.
	written map[string]bool
	usable  map[string]string // the connections with their names
	// prepared are the connections, which were checked before the transaction.
	prepared map[string]preparedConnection
	// visitors has what people outside saw before the first change that touches them, and touching these changes.
	visitors *dashboards.Visitors
	touching []touching
	// changedConnections need to be told about once all is done.
	changedConnections []string
}

func newChange(w *wanted) *change {
	return &change{Kind: w.kind, ID: w.key(), Name: w.title(), Path: w.path, Fields: []string{}, Notes: []string{}, Ends: []string{}, Outside: []string{}}
}

// try runs a part of the work. What people can correct becomes a problem of the change, and the others go on without that part.
func (a *applying) try(ctx context.Context, c *change, f func() error) error {
	if c.Problem != "" {
		return nil
	}
	point, err := a.tx.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin a part of a run: %w", err)
	}
	err = f()
	if err == nil {
		return point.Commit(ctx)
	}
	refused, broken := new(server.APIError), new(pgconn.PgError)
	switch {
	case errors.As(err, &refused):
		c.Problem = sentence(refused)
	case errors.As(err, &broken) && strings.HasPrefix(broken.Code, "23"): // A constraint, for what nothing else checks.
		c.Problem = "It has a value that Plotgres does not know. Compare the file with an exported one."
	default:
		var said wrong
		if !errors.As(err, &said) {
			return err
		}
		c.Problem = sentence(said)
	}
	return point.Rollback(ctx)
}

// wrong is a problem in the words of this package.
type wrong string

func (w wrong) Error() string { return string(w) }

func wrongf(format string, args ...any) error { return wrong(fmt.Sprintf(format, args...)) }

// run does all of it. The report has everything that could not be done.
func (a *applying) run(ctx context.Context) error {
	if isPart(a.parts, Connection) {
		if err := a.applyAdministration(ctx); err != nil {
			return err
		}
	}
	if isPart(a.parts, Question) {
		if err := a.applyLibrary(ctx); err != nil {
			return err
		}
	}
	if err := a.settleMissing(ctx); err != nil {
		return err
	}
	order := func(c *change) int { return slices.Index(kinds, c.Kind) }
	slices.SortStableFunc(a.report.Changes, func(x, y *change) int {
		return cmp.Or(cmp.Compare(order(x), order(y)), cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), cmp.Compare(x.ID, y.ID))
	})
	return a.record(ctx)
}

// begin finds out what an item of the files is here. find looks for one that exists and that no file has, or is nil. The
// identifier is empty for a new one.
func (a *applying) begin(w *wanted, exists func(id string) (bool, error), find func() (string, error)) (*change, error) {
	c := newChange(w)
	a.changes[w] = c
	a.report.Changes = append(a.report.Changes, c)
	k, isKnown := a.known[w.kind][w.key()]
	id := ""
	if isKnown && k.id != nil {
		id = *k.id
	} else if own, err := access.ParseID(w.key()); err == nil && !isKnown {
		id = own
	}
	if id != "" {
		ok, err := exists(id)
		if err != nil {
			return nil, err
		}
		if !ok {
			id = ""
		}
	}
	if id == "" && !isKnown && find != nil {
		var err error
		if id, err = find(); err != nil {
			return nil, err
		}
		if id != "" {
			c.note("There is one like it here already, which gets this id.")
		}
	}
	if id == "" && isKnown {
		c.note("The one from an earlier run cannot be found, so it is created again.")
	}
	c.local, c.Action = id, create
	if id == "" {
		return c, nil
	}
	c.Action = unchanged
	key := string(w.kind) + " " + id
	if other := a.taken[key]; other != nil {
		c.Problem = fmt.Sprintf("The file %s is for the same %s. Remove one of them.", other.path, w.kind)
		return c, nil
	}
	a.taken[key] = w
	a.here[w.kind][w.key()] = id
	if source := a.others[w.kind][id]; source != "" {
		if !a.options.TakeOver {
			c.Problem = fmt.Sprintf("The files of %s manage it. Remove it there first, or run this with --take-over.", source)
		} else {
			c.note("The files of %s managed it until now.", source)
		}
	}
	return c, nil
}

// differing returns the names of the fields that two files of the same kind have with other values, in the order of the type.
func differing(a, b content) []string {
	texts := [2]map[string]string{{}, {}}
	for i, one := range []content{a, b} {
		for _, f := range fieldsOf(reflect.ValueOf(one).Elem()) {
			var text bytes.Buffer
			writeValue(&text, f.value, 0)
			texts[i][f.name] = text.String()
		}
	}
	names := []string{}
	for _, name := range namesOf(reflect.TypeOf(a).Elem()) {
		if name != "kind" && name != "id" && texts[0][name] != texts[1][name] {
			names = append(names, name)
		}
	}
	return names
}

// against notes what a file changes about something that is here.
func (c *change) against(now, next content) {
	c.before = hashOf(string(write(now)))
	c.Fields = differing(now, next)
}

// remember says in the tables of the import what an item became.
func (a *applying) remember(ctx context.Context, w *wanted, id string, version *int) error {
	reference := column(w.kind)
	// Another name for it is gone from these files.
	_, err := a.tx.Exec(ctx, "DELETE FROM plotgres.imported_items WHERE source_id = $1 AND kind = $2 AND "+reference+" = $3 AND external_id <> $4", a.sourceID, w.kind, id, w.key())
	if err == nil && a.others[w.kind][id] != "" {
		// Other files from which these take it over still know it, so that they are refused, and do not make a second one.
		_, err = a.tx.Exec(ctx, `UPDATE plotgres.imported_items i SET present = false FROM plotgres.import_sources s
			WHERE s.id = i.source_id AND s.product = $1 AND i.`+reference+` = $2 AND i.source_id <> $3`, product, id, a.sourceID)
	}
	if err != nil {
		return fmt.Errorf("forget an earlier file: %w", err)
	}
	var hash []byte
	if version != nil {
		hash = []byte{} // See settle.
	}
	_, err = a.tx.Exec(ctx, `
		INSERT INTO plotgres.imported_items (source_id, kind, external_id, `+reference+`, version, content_hash, path, present) VALUES ($1, $2, $3, $4, $5, $6, $7, true)
		ON CONFLICT (source_id, kind, external_id) DO UPDATE SET `+reference+` = excluded.`+reference+`, version = excluded.version, path = excluded.path, present = true`,
		a.sourceID, w.kind, w.key(), id, version, hash, w.path)
	if err != nil {
		return fmt.Errorf("remember an item of a file: %w", err)
	}
	a.here[w.kind][w.key()], a.outside[w.kind][id] = id, w.key()
	return nil
}

func hashOf(parts ...any) []byte {
	encoded, err := json.Marshal(parts)
	if err != nil { // Of types that can be encoded.
		panic(err)
	}
	sum := sha256.Sum256(encoded)
	return sum[:]
}

// settleMissing reports what the files had once and do not have now.
func (a *applying) settleMissing(ctx context.Context) error {
	names := map[Kind]string{Folder: "folders", User: "users", Group: "people_groups", Connection: "connections", Question: "questions", Dashboard: "dashboards", Event: "chart_events"}
	for _, kind := range kinds {
		if !isPart(a.parts, kind) {
			continue
		}
		missing := []string{}
		for key := range a.known[kind] {
			if a.files.items[kind][key] == nil {
				missing = append(missing, key)
			}
		}
		slices.Sort(missing)
		for _, key := range missing {
			k := a.known[kind][key]
			if k.id == nil || a.taken[string(kind)+" "+*k.id] != nil || a.others[kind][*k.id] != "" { // Others manage it now.
				continue
			}
			if kind == Question || kind == Dashboard || kind == Event {
				if at, err := a.look(ctx, kind, *k.id); err != nil {
					return err
				} else if at != there {
					continue
				}
			}
			c := &change{Kind: kind, ID: key, Path: k.path, Action: gone, Fields: []string{}, Notes: []string{}, Ends: []string{}, Outside: []string{}, local: *k.id}
			if err := a.tx.QueryRow(ctx, "SELECT name FROM plotgres."+names[kind]+" WHERE id = $1", *k.id).Scan(&c.Name); err != nil {
				return fmt.Errorf("name what is missing in files: %w", err)
			}
			a.report.Changes = append(a.report.Changes, c)
			archives := a.options.ArchiveMissing && (kind == Question || kind == Dashboard)
			if a.writes && (k.present || archives) {
				if err := requireWriting(ctx, kind); err != nil {
					return err
				}
			}
			if archives {
				c.Action = toArchive
				if err := a.archive(ctx, c); err != nil {
					return err
				}
			}
		}
		if a.writes && requireWriting(ctx, kind) != nil {
			continue // Only what is not reported is left.
		}
		if _, err := a.tx.Exec(ctx, "UPDATE plotgres.imported_items SET present = false WHERE source_id = $1 AND kind = $2 AND external_id = ANY ($3)", a.sourceID, kind, missing); err != nil {
			return fmt.Errorf("remember what is missing in files: %w", err)
		}
	}
	return nil
}

// requireWriting is for a part that a token may only read, see partsOf.
func requireWriting(ctx context.Context, kind Kind) error {
	for _, one := range bothParts {
		if slices.Contains(one.kinds, kind) {
			return server.RequireScope(ctx, one.write)
		}
	}
	return nil
}

// archive says before it does so who loses something by that. What is private to others is not in it.
func (a *applying) archive(ctx context.Context, c *change) error {
	sql := `SELECT (SELECT count(*) FROM plotgres.share_links WHERE dashboard_id = $1 AND (expires_at IS NULL OR expires_at > now())),
		(SELECT count(*) FROM plotgres.embeds WHERE dashboard_id = $1), 0`
	kind := library.Dashboard
	if c.Kind == Question {
		kind = library.Question
		sql = `SELECT (SELECT count(DISTINCT l.id) FROM plotgres.share_links l JOIN plotgres.cards c ON c.dashboard_id = l.dashboard_id JOIN plotgres.dashboards d ON d.id = l.dashboard_id WHERE c.question_id = $1 AND ` + access.Shared("d") + ` AND (l.expires_at IS NULL OR l.expires_at > now())),
			(SELECT count(DISTINCT e.id) FROM plotgres.embeds e JOIN plotgres.cards c ON c.dashboard_id = e.dashboard_id JOIN plotgres.dashboards d ON d.id = e.dashboard_id WHERE c.question_id = $1 AND ` + access.Shared("d") + `),
			(SELECT count(DISTINCT d.id) FROM plotgres.cards c JOIN plotgres.dashboards d ON d.id = c.dashboard_id WHERE c.question_id = $1 AND ` + access.Shared("d") + `)`
	}
	var links, embeds, boards int
	if err := a.tx.QueryRow(ctx, sql, c.local).Scan(&links, &embeds, &boards); err != nil {
		return fmt.Errorf("find who needs what goes to the archive: %w", err)
	}
	if boards > 0 {
		c.Ends = append(c.Ends, fmt.Sprintf("Its cards on dashboards of the team show nothing. There are %d such dashboards.", boards))
	}
	if links+embeds > 0 && c.Kind == Dashboard {
		c.Outside = append(c.Outside, "Its public links and the pages that embed it show nothing any more.")
	} else if links+embeds > 0 {
		c.Outside = append(c.Outside, "People outside do not see it any more on a dashboard with a public link, or that another site embeds.")
	}
	return a.try(ctx, c, func() error { return a.service.library.Archive(ctx, a.tx, kind, c.local) })
}

// record says in the activity log that somebody applied files.
func (a *applying) record(ctx context.Context) error {
	count := map[action]int{}
	for _, c := range a.report.Changes {
		count[c.Action]++
	}
	changes := []audit.Change{{Field: "source", New: &a.files.source.Source}}
	for _, of := range []struct {
		field  string
		action action
	}{{"items_created", create}, {"items_updated", update}, {"items_archived", toArchive}} {
		if n := count[of.action]; n > 0 {
			text := strconv.Itoa(n)
			changes = append(changes, audit.Change{Field: of.field, New: &text})
		}
	}
	if len(changes) == 1 {
		return nil
	}
	return audit.Record(ctx, a.tx, audit.Event{Action: audit.FilesApplied, Actor: audit.CurrentUser(ctx), Changes: changes})
}

// seal gives the report its fingerprint, over what it says, what is written and from which versions it began.
func (a *applying) seal(files []File) {
	files = slices.Clone(files)
	slices.SortFunc(files, func(x, y File) int { return cmp.Compare(x.Path, y.Path) })
	parts := []any{a.report.Source, a.report.Changes, a.report.Problems, files, a.options, a.parts}
	for _, c := range a.report.Changes {
		parts = append(parts, c.version, c.before)
	}
	a.report.Plan = hex.EncodeToString(hashOf(parts...))
}

// watch looks at what is about to change, and returns what adds to the report who notices.
func (a *applying) watch(ctx context.Context, boards, asked map[string]*change) (func() error, error) {
	if len(boards)+len(asked) == 0 {
		return func() error { return nil }, nil
	}
	look, err := dashboards.Watch(ctx, a.tx, a.user, sortedKeys(boards), sortedKeys(asked), versions.Importing)
	return func() error {
		ofBoards, ofQuestions, err := look(ctx, a.tx)
		if err != nil {
			return err
		}
		for id, c := range boards {
			c.Ends, c.Outside = append(c.Ends, ofBoards[id].Ends...), append(c.Outside, ofBoards[id].Outside...)
		}
		for id, c := range asked {
			c.Ends, c.Outside = append(c.Ends, ofQuestions[id].Ends...), append(c.Outside, ofQuestions[id].Outside...)
		}
		return nil
	}, err
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
