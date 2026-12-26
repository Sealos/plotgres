// Package files keeps questions, dashboards, folders, events, connections, groups and people in files, for a repository. ADR 55
// has the reasons.
//
// A file has the fields that the API has. Reading and writing them is in yaml.go, what is here becomes files in export.go, and
// apply.go makes what is here like the files. It uses what the import from other products remembers, see the package importing.
package files

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/connections"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/events"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
)

// Format is the version of the files. It changes only if a field gets another meaning. Then parseAll converts older ones.
const Format = 1

// Kind is what a file has.
type Kind string

// The kinds, as files and the metadata database have them.
const (
	aboutSource Kind = "plotgres" // the file plotgres.yaml
	Folder      Kind = "folder"
	User        Kind = "user"
	Group       Kind = "group"
	Connection  Kind = "connection"
	Question    Kind = "question"
	Dashboard   Kind = "dashboard"
	Event       Kind = "event"
)

// kinds are in the order in which they are written: each one needs only those before it.
var kinds = []Kind{Folder, User, Group, Connection, Question, Dashboard, Event}

func (k Kind) administers() bool { return k == User || k == Group || k == Connection }

// SourceFile is the name of the file that says where the others come from.
const SourceFile = "plotgres.yaml"

// source is that file.
type source struct {
	Kind   Kind `json:"kind"`
	Format int  `json:"format"`
	// Source is a name for these files. Two of them can apply to the same Plotgres, for different items.
	Source string `json:"source"`
	// Repository is an address, for people who look for the files.
	Repository string `json:"repository"`
}

type folderFile struct {
	Kind Kind   `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
	// Parent is empty for a folder at the top.
	Parent string `json:"parent"`
}

type userFile struct {
	Kind  Kind        `json:"kind"`
	Email string      `json:"email"`
	Name  string      `json:"name"`
	Role  server.Role `json:"role"`
}

type groupFile struct {
	Kind Kind   `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
	// Members are all of them, by their emails. Without the field, they stay as they are.
	Members *[]string `json:"members"`
}

type connectionFile struct {
	Kind Kind   `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
	connections.Settings

	Password         *secretPlace `json:"password"`
	ClientKey        *secretPlace `json:"client_key"`
	SSHKey           *secretPlace `json:"ssh_key"`
	SSHKeyPassphrase *secretPlace `json:"ssh_key_passphrase"`
	IdentityKey      *secretPlace `json:"identity_key"`

	// Groups and People have everybody with a level of their own, by the identifiers of the groups and the emails. Without the
	// field, they stay as they are.
	Groups *map[string]access.Level `json:"groups"`
	People *map[string]access.Level `json:"people"`
}

// secretsOf returns the places by the names that the database has for them.
func (f *connectionFile) secretsOf() map[string]**secretPlace {
	return map[string]**secretPlace{"password": &f.Password, "client_key": &f.ClientKey, "ssh_key": &f.SSHKey, "ssh_key_passphrase": &f.SSHKeyPassphrase, "identity_key": &f.IdentityKey}
}

type questionFile struct {
	Kind        Kind     `json:"kind"`
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Folder      string   `json:"folder"`
	Tags        []string `json:"tags"`
	Connection  string   `json:"connection"`
	// SQL or Definition is there.
	SQL           *string                 `json:"sql"`
	Definition    *builder.Definition     `json:"definition"`
	Parameters    []parameters.Parameter  `json:"parameters"`
	Visualization questions.Visualization `json:"visualization"`
}

type dashboardFile struct {
	Kind           Kind                    `json:"kind"`
	ID             string                  `json:"id"`
	Name           string                  `json:"name"`
	Description    string                  `json:"description"`
	Folder         string                  `json:"folder"`
	Tags           []string                `json:"tags"`
	RefreshSeconds *int                    `json:"refresh_seconds"`
	HideEvents     bool                    `json:"hide_events"`
	Filters        []dashboards.ViewFilter `json:"filters"`
	Tabs           []string                `json:"tabs"`
	Cards          []cardFile              `json:"cards"`
}

type cardFile struct {
	ID string `json:"id"`
	// Question or Text is there.
	Question string             `json:"question"`
	Title    string             `json:"title"`
	Text     *string            `json:"text"`
	Format   *dashboards.Format `json:"format"`
	Tab      string             `json:"tab"`
	dashboards.Place
	// Parameters has the name of the filter for each parameter that has one.
	Parameters map[string]string `json:"parameters"`
	Click      *clickFile        `json:"click"`
}

// clickFile is a click, in which other items have the identifiers of files and filters their names.
type clickFile struct {
	Kind      string           `json:"kind"`
	Dashboard string           `json:"dashboard"`
	Question  string           `json:"question"`
	Values    []clickValueFile `json:"values"`
}

type clickValueFile struct {
	Column    string `json:"column"`
	Filter    string `json:"filter"`
	Parameter string `json:"parameter"`
	Period    string `json:"period"`
}

type eventFile struct {
	Kind        Kind       `json:"kind"`
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Folder      string     `json:"folder"`
	Day         *string    `json:"day"`
	At          *time.Time `json:"at"`
}

// content is one of the types above.
type content interface {
	key() string
	title() string
}

func (f *folderFile) key() string       { return f.ID }
func (f *folderFile) title() string     { return f.Name }
func (f *userFile) key() string         { return f.Email }
func (f *userFile) title() string       { return f.Name }
func (f *groupFile) key() string        { return f.ID }
func (f *groupFile) title() string      { return f.Name }
func (f *connectionFile) key() string   { return f.ID }
func (f *connectionFile) title() string { return f.Name }
func (f *questionFile) key() string     { return f.ID }
func (f *questionFile) title() string   { return f.Name }
func (f *dashboardFile) key() string    { return f.ID }
func (f *dashboardFile) title() string  { return f.Name }
func (f *eventFile) key() string        { return f.ID }
func (f *eventFile) title() string      { return f.Name }

// File is one file, with its path below the directory of all of them.
type File struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// problem is why something cannot be applied.
type problem struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// wanted is what a file says.
type wanted struct {
	kind Kind
	path string
	content
}

// set has all files.
type set struct {
	source source
	items  map[Kind]map[string]*wanted
	// values is how many there are in all files.
	values int
}

const (
	// maxFile is in bytes, with room for a dashboard full of the longest texts.
	maxFile = 4 << 20
	// maxValues keeps the memory small: a value of one letter takes a hundred times as much there.
	maxValues = 500_000
	// maxValuesOfFile is for one file, whose values take more memory while it is read.
	maxValuesOfFile = 200_000
)

// mayHave returns how many values a text has at most as YAML, without reading it. Each one needs a new line, a comma, a bracket
// or, for one inside of another on the same line, a hyphen or a question mark with a space behind it.
func mayHave(text string) int {
	n := 1
	for _, end := range []string{"\u0085", "\u2028", "\u2029"} { // These end a line in YAML too.
		n += strings.Count(text, end)
	}
	for i := range len(text) {
		switch text[i] {
		case '\n', '\r', ',', '[', '{':
			n++
		case '-', '?':
			if i+1 < len(text) && (text[i+1] == ' ' || text[i+1] == '\t') {
				n++
			}
		}
	}
	return n
}

func (s *set) of(kind Kind) []*wanted {
	return slices.SortedFunc(maps.Values(s.items[kind]), func(a, b *wanted) int { return cmp.Compare(a.key(), b.key()) })
}

// has reports whether there are files of a part.
func (s *set) has(part string) bool {
	for _, one := range bothParts {
		if one.name == part {
			return slices.ContainsFunc(one.kinds, func(kind Kind) bool { return len(s.items[kind]) > 0 })
		}
	}
	return false
}

// validID has room for the identifier of a card behind that of its dashboard.
var (
	validID     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,89}$`)
	validSource = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,99}$`)
	// privateKey is how every kind of it begins.
	privateKey = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY`)
)

// parseAll reads files, and says of each one what is wrong. Nothing is asked for that.
func parseAll(files []File) (*set, []problem) {
	all := &set{items: map[Kind]map[string]*wanted{}}
	problems := []problem{}
	for _, kind := range kinds {
		all.items[kind] = map[string]*wanted{}
	}
	files = slices.Clone(files)
	slices.SortFunc(files, func(a, b File) int { return cmp.Compare(a.Path, b.Path) })
	for _, f := range files {
		if err := all.add(f); err != nil {
			problems = append(problems, problem{f.Path, sentence(err)})
		}
	}
	if len(problems) == 0 && all.source.Kind == "" {
		problems = append(problems, problem{SourceFile, "This file is missing. It has the lines kind: plotgres, format: 1 and source: with a name for these files."})
	}
	return all, problems
}

// sentence makes the message of an error one for people.
func sentence(err error) string {
	message := err.Error()
	if known := new(server.APIError); errors.As(err, &known) {
		message = known.Message
	}
	first, size := utf8.DecodeRuneInString(message)
	message = strings.ToUpper(string(first)) + message[size:]
	if !strings.HasSuffix(message, ".") {
		message += "."
	}
	return message
}

// ValidPath reports whether a file can have this path, which an export writes into a repository. So it leads nowhere where
// something else than people reads files, such as .git or .github.
func ValidPath(name string) bool {
	if len(name) > 500 || !fs.ValidPath(name) || path.Ext(name) != ".yaml" && path.Ext(name) != ".yml" || strings.ContainsFunc(name, func(c rune) bool { return c == '\\' || c == ':' || !unicode.IsPrint(c) }) {
		return false
	}
	return !slices.ContainsFunc(strings.Split(name, "/"), func(part string) bool { return strings.HasPrefix(part, ".") || strings.TrimSpace(part) != part })
}

func (s *set) add(f File) error {
	if !ValidPath(f.Path) {
		return errors.New("the path of the file cannot be used. It ends in .yaml or .yml, and no part of it begins with a point or has a colon or a backslash")
	}
	if len(f.Content) > maxFile {
		return errors.New("the file is larger than 4 MB")
	}
	if !utf8.ValidString(f.Content) || strings.Contains(f.Content, "\x00") {
		return errors.New("it is not text in UTF-8")
	}
	if privateKey.MatchString(f.Content) {
		return errors.New("it has a private key. Take it out of the file and out of the repository, make another one, and name only the place where the server finds it")
	}
	if mayHave(f.Content) > maxValuesOfFile {
		return errors.New("the file has too many values. Divide what it has")
	}
	fields, err := parse([]byte(f.Content))
	if err != nil {
		return err
	}
	if s.values += count(fields); s.values > maxValues {
		return errors.New("the files have too many values together. Apply them in several parts")
	}
	kind, _ := fields["kind"].(string)
	w := &wanted{kind: Kind(kind), path: f.Path}
	switch w.kind {
	case aboutSource:
		return s.addSource(fields)
	case Folder:
		w.content = &folderFile{}
	case User:
		w.content = &userFile{Role: server.RoleViewer}
	case Group:
		w.content = &groupFile{}
	case Connection:
		for name, value := range fields {
			if _, isText := value.(string); isText && slices.Contains([]string{"password", "client_key", "ssh_key", "ssh_key_passphrase", "identity_key"}, name) {
				return fmt.Errorf("the field %s is written into the file. Take it out of the file and out of the repository, change it, and write only the place where the server finds it, such as {env: %sSHOP}", name, secretPrefix)
			}
		}
		w.content = &connectionFile{Settings: connections.UsualSettings()}
	case Question:
		w.content = &questionFile{}
	case Dashboard:
		w.content = &dashboardFile{}
	case Event:
		w.content = &eventFile{}
	default:
		return errors.New("the field kind has to be one of plotgres, folder, user, group, connection, question, dashboard and event")
	}
	if err := read(fields, w.content); err != nil {
		return err
	}
	if err := clean(w.content); err != nil {
		return err
	}
	if w.kind != User && !validID.MatchString(w.key()) {
		return errors.New("the field id has to be a word of letters, digits, hyphens, points and underscores, with at most 90 characters")
	}
	if other := s.items[w.kind][w.key()]; other != nil {
		return fmt.Errorf("the file %s has the same %s. Two items cannot share an id", other.path, w.kind)
	}
	s.items[w.kind][w.key()] = w
	return nil
}

func (s *set) addSource(fields map[string]any) error {
	if s.source.Kind != "" {
		return errors.New("another file has kind: plotgres already")
	}
	// First, because the fields of another format can be others.
	format := fmt.Sprint(fields["format"])
	if format != fmt.Sprint(Format) {
		return fmt.Errorf("the field format has to be %d. This version of Plotgres knows no other. If the files are from a newer Plotgres, update the server first", Format)
	}
	next := source{}
	if err := read(fields, &next); err != nil {
		return err
	}
	if !validSource.MatchString(next.Source) {
		return errors.New("the field source has to be a word of small letters, digits, hyphens, points and underscores, such as analytics")
	}
	if err := checkRepository(next.Repository); err != nil {
		return err
	}
	s.source = next
	return nil
}

var validRepository = regexp.MustCompile(`^https://[^\s@"'<>]{1,500}$`)

func checkRepository(address string) error {
	if address != "" && !validRepository.MatchString(address) {
		return errors.New("the field repository has to be an address that begins with https:// and has no password")
	}
	return nil
}

// clean gives a file the form in which Plotgres saves it, so that both can be compared, and says what is wrong with it as far as
// that can be known here.
func clean(c content) error {
	switch f := c.(type) {
	case *folderFile:
		f.Name = strings.TrimSpace(f.Name)
		return server.CheckLine("name", f.Name, 1, 100)
	case *userFile:
		person, err := auth.CheckPerson(f.Email, f.Name, f.Role)
		if err == nil && len(person.Email) > 200 {
			err = errors.New("the email is too long for a file")
		}
		f.Email, f.Name = person.Email, person.Name
		return err
	case *groupFile:
		f.Name = strings.TrimSpace(f.Name)
		if f.Members != nil {
			members := cleanEmails(*f.Members)
			f.Members = &members
		}
		return server.CheckLine("name", f.Name, 1, 100)
	case *connectionFile:
		return cleanConnection(f)
	case *questionFile:
		return cleanQuestion(f)
	case *dashboardFile:
		return cleanDashboard(f)
	case *eventFile:
		e, err := events.Written{Name: f.Name, Description: f.Description, Day: f.Day, At: f.At}.Clean()
		f.Name, f.Description = e.Name, e.Description
		if f.At != nil {
			at := f.At.UTC().Truncate(time.Microsecond) // That is what PostgreSQL keeps.
			f.At = &at
		}
		return err
	}
	return nil
}

func cleanEmails(given []string) []string {
	emails := make([]string, len(given))
	for i, email := range given {
		emails[i] = strings.ToLower(strings.TrimSpace(email))
	}
	slices.Sort(emails)
	return slices.Compact(emails)
}

func cleanConnection(f *connectionFile) error {
	f.Name = strings.TrimSpace(f.Name)
	for _, name := range slices.Sorted(maps.Keys(f.secretsOf())) {
		if place := *f.secretsOf()[name]; place != nil {
			if err := place.check(name); err != nil {
				return err
			}
		}
	}
	if f.Groups != nil {
		for _, id := range slices.Sorted(maps.Keys(*f.Groups)) {
			if level := (*f.Groups)[id]; !level.Allows(access.View) {
				return fmt.Errorf("the group %.90s needs one of the levels view, explore and sql", id)
			}
		}
	}
	if f.People != nil {
		people := map[string]access.Level{}
		for _, email := range slices.Sorted(maps.Keys(*f.People)) {
			level := (*f.People)[email]
			if !level.Valid() {
				return fmt.Errorf("%.254s needs one of the levels none, view, explore and sql", email)
			}
			email = strings.ToLower(strings.TrimSpace(email))
			if _, twice := people[email]; twice {
				return fmt.Errorf("%.254s is there twice", email)
			}
			people[email] = level
		}
		f.People = &people
	}
	return server.CheckLine("name", f.Name, 1, 100)
}

// cleanQuestion checks it as if the items that it names were there.
func cleanQuestion(f *questionFile) error {
	if f.Connection == "" {
		return errors.New("the field connection is missing. It is the id of a connection, or its name")
	}
	d := f.draft()
	// Everywhere else, the name of a filter is only for reading. Here it says which one a link sets.
	names := [][]string{}
	for i, c := range d.Visualization.Columns {
		names = append(names, nil)
		if c.Link != nil {
			for _, filter := range c.Link.Filters {
				names[i] = append(names[i], filter.Name)
			}
		}
	}
	if err := d.Clean(); err != nil {
		return err
	}
	f.Name, f.Tags, f.Visualization = d.Name, d.Tags, d.Visualization
	for i, c := range f.Visualization.Columns {
		if c.Link == nil {
			continue
		}
		if c.Link.Kind == questions.LinkDashboard && c.Link.DashboardID == nil {
			return fmt.Errorf("the link of the column %s needs dashboard_id, which is the id of a dashboard", c.Column)
		}
		for n := range c.Link.Filters {
			if c.Link.Filters[n].Name = names[i][n]; names[i][n] == "" || c.Link.Filters[n].FilterID != nil {
				return fmt.Errorf("a filter that the link of the column %s sets needs its name", c.Column)
			}
		}
	}
	return nil
}

func (f *questionFile) draft() questions.Draft {
	return questions.Draft{Whole: true, Name: f.Name, Description: f.Description, SQL: f.SQL, Definition: f.Definition, Parameters: slices.Clone(f.Parameters), Visualization: f.Visualization, Tags: f.Tags}
}

func cleanDashboard(f *dashboardFile) error {
	seen, filterIDs := map[string]bool{}, map[string]bool{}
	for i := range f.Filters {
		filter := &f.Filters[i]
		if filter.ID == "" {
			filter.ID = filter.Name // Whoever writes a file can leave it out until the filter gets another name.
		}
		if !validID.MatchString(filter.ID) || filterIDs[filter.ID] {
			return fmt.Errorf("the filter %.63q needs an id of its own", filter.Name)
		}
		filterIDs[filter.ID] = true
	}
	for i := range f.Cards {
		c := &f.Cards[i]
		if !validID.MatchString(c.ID) || seen[c.ID] {
			return fmt.Errorf("card %d needs an id of its own, such as revenue. With it, it stays the same card when it moves", i+1)
		}
		seen[c.ID] = true
		if (c.Question == "") == (c.Text == nil) {
			return fmt.Errorf("the card %s needs either a question or a text", c.ID)
		}
		if c.Text != nil && c.Format == nil {
			format := dashboards.Markdown
			c.Format = &format
		}
		if c.Click != nil && c.Click.Kind == "steps" {
			c.Click = nil // Every card does that to begin with.
		}
	}
	d, cards := f.draft()
	if err := d.Clean(cards); err != nil {
		return err
	}
	f.Name, f.Tags, f.Tabs = d.Name, d.Tags, d.Tabs
	// The order of a file says nothing. This is the one in which people read.
	if len(f.Tabs) > 0 {
		for i, c := range f.Cards {
			if c.Tab == "" {
				f.Cards[i].Tab = f.Tabs[0]
			}
		}
	}
	slices.SortStableFunc(f.Cards, func(a, b cardFile) int {
		return cmp.Or(cmp.Compare(slices.Index(f.Tabs, a.Tab), slices.Index(f.Tabs, b.Tab)), cmp.Compare(a.Y, b.Y), cmp.Compare(a.X, b.X), cmp.Compare(a.ID, b.ID))
	})
	return nil
}

// draft has no items that the cards name, and no clicks. See applying.writeDashboard.
func (f *dashboardFile) draft() (dashboards.Draft, []dashboards.PlacedCard) {
	d := dashboards.Draft{Whole: true, Name: f.Name, Description: f.Description, RefreshSeconds: f.RefreshSeconds, HideEvents: f.HideEvents, Tags: f.Tags, Tabs: f.Tabs, Filters: slices.Clone(f.Filters)}
	cards := make([]dashboards.PlacedCard, len(f.Cards))
	for i, c := range f.Cards {
		at := c.Place
		cards[i].CardDraft = dashboards.CardDraft{Title: c.Title, Text: c.Text, Format: c.Format, Tab: c.Tab, Parameters: c.Parameters, Size: dashboards.Size{Place: &at}}
	}
	return d, cards
}
