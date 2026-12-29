//go:build integration

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

// place is where something is, for one person.
type place string

const (
	inTeam   place = "in the team"
	own      place = "in their own folder"
	ofOthers place = "private to someone else"
)

// observer is one person of the comparison.
type observer struct {
	*person
	role  server.Role
	grant access.Level // empty for the default of the connection
	// group is the level that a group gives, or empty. For one at a sign-in provider, the role comes from the
	// group too, and byHand is another one, which must not count. Without byHand, the group was made in Plotgres.
	group  access.Level
	byHand server.Role
}

// observed is a question or a dashboard that exists for one observer.
type observed struct {
	kind, id, name string
	of             *observer
	place          place
	archived       bool
	// frame is a dashboard of the team that has only this question, and link a public link that the observer made for
	// it, or for this dashboard.
	frame, link string
	// home is a dashboard in the personal folder of the owner of a question, which has it too.
	home string
	// events makes a question one whose rows are events, for everybody who may see it.
	events string
}

func (o observed) String() string {
	state := ""
	if o.archived {
		state = " and in the archive"
	}
	return fmt.Sprintf("%s with the grant %q and %q from a group, a %s %s%s", o.of.role, o.of.grant, o.of.group, o.kind, o.place, state)
}

// The rules of docs/adr/0017-library.md, docs/adr/0018-public-links.md and docs/domain-model.md once more, in
// words that share nothing with the code.

// reaches is whether the observer has the access to the data. A dashboard has none of its own.
func (o observed) reaches(level access.Level) bool {
	if o.kind == "dashboard" || o.of.role == server.RoleAdministrator {
		return true
	}
	has := o.of.grant
	if has == "" {
		has = access.View // The default of the connection.
	}
	if o.of.group != "" && o.of.group.Allows(has) {
		has = o.of.group // The highest one counts. A group takes nothing away.
	}
	if o.of.role == server.RoleViewer && has != access.None {
		has = access.View
	}
	return has.Allows(level)
}

func (o observed) mayKnow() bool {
	return o.reaches(access.View) && (o.place != ofOthers || o.of.role == server.RoleAdministrator)
}
func (o observed) seen() bool   { return !o.archived && o.mayKnow() }
func (o observed) listed() bool { return o.seen() && o.place != ofOthers }

// sent is whether it may go to other people because of the observer. It is the same as for lists.
func (o observed) sent() bool { return o.listed() }

// forToken is what a personal token of the observer sees. It is what they would have in a list: nobody administers
// with a token.
func (o observed) forToken() bool { return o.listed() }

// forService is what a service token with the role and the grant of the observer sees. The default of the
// connection is not for it. A dashboard needs no access here either.
func (o observed) forService() bool {
	return !o.archived && o.place == inTeam && (o.kind == "dashboard" || o.of.grant != "" && o.of.grant != access.None)
}

func (o observed) public() bool {
	return !o.archived && o.place == inTeam && o.of.role != server.RoleViewer && o.reaches(access.View)
}

// comparison collects what each part of Plotgres says.
type comparison struct {
	*api
	connection string
	people     []*observer
	things     []observed
	// asked is how often each part was asked.
	asked map[string]int
}

func (c *comparison) say(part string, o observed, got, want bool) {
	c.t.Helper()
	c.asked[part]++
	if got != want {
		c.t.Errorf("%s says %t, want %t, for: %s", part, got, want, o)
	}
}

// Who may see a question or a dashboard is decided in Go and in SQL, in several packages. They all have to
// agree, for everyone and everything.
func TestEveryPartAgreesWhoSeesWhat(t *testing.T) {
	t.Parallel()
	c := &comparison{asked: map[string]int{}, api: newAPI(t, withMail((&testsmtp.Server{}).Start(t)), publicLinksOn, tokensOn, func(c *config.Config) { c.HistoryRows = 10_000 })}
	c.build()
	c.askOpen()
	c.askLists()
	c.askGo()
	c.askVisitors()
	c.askTokens()
	c.askTags()
	c.askJobs()
	c.askEmbeds() // It changes what the questions ask.

	questions, dashboards := 0, 0
	for _, o := range c.things {
		if o.kind == "question" {
			questions++
		} else {
			dashboards++
		}
	}
	if questions != (3*5+len(inGroups))*3*2 || dashboards != questions {
		t.Errorf("%d questions and %d dashboards", questions, dashboards)
	}
	if len(c.asked) < 48+2*13 {
		t.Errorf("only %d parts were asked", len(c.asked))
	}
	for part, n := range c.asked {
		if n < 20 {
			t.Errorf("%s was asked only %d times", part, n)
		}
	}
}

// inGroups are people with something from a group: more than by hand, less, and what their role does not allow.
var inGroups = []observer{
	{role: server.RoleViewer, grant: access.None, group: access.View, byHand: server.RoleAdministrator},
	{role: server.RoleViewer, grant: access.None, group: access.SQL, byHand: server.RoleEditor},
	{role: server.RoleEditor, grant: access.None, group: access.Explore, byHand: server.RoleViewer},
	{role: server.RoleEditor, grant: "", group: access.SQL, byHand: server.RoleViewer},
	{role: server.RoleEditor, grant: access.SQL, group: access.View, byHand: server.RoleAdministrator},
	{role: server.RoleAdministrator, grant: access.None, group: access.View, byHand: server.RoleViewer},
	{role: server.RoleViewer, grant: access.None, group: access.SQL},
	{role: server.RoleEditor, grant: access.None, group: access.Explore},
	{role: server.RoleEditor, grant: "", group: access.SQL},
	{role: server.RoleEditor, grant: access.SQL, group: access.View},
}

func (c *comparison) build() {
	c.t.Helper()
	c.connection = c.api.connection("default_access", "view")
	stranger := c.sql(c.connection, "Stranger")
	insert := func(sql string, args ...any) string { return scan[string](c.t, c.metadata, sql, args...) }
	observers := slices.Clone(inGroups)
	for _, role := range []server.Role{server.RoleViewer, server.RoleEditor, server.RoleAdministrator} {
		for _, grant := range []access.Level{"", access.None, access.View, access.Explore, access.SQL} {
			observers = append(observers, observer{role: role, grant: grant})
		}
	}
	for _, described := range observers {
		p := &described
		p.person = c.person("Observer", p.role)
		if p.grant != "" {
			c.grant(c.connection, p.person, p.grant)
		}
		if p.group != "" && p.byHand == "" {
			c.inPeopleGroup(c.connection, p.person, p.group)
		} else if p.group != "" {
			group := strings.TrimPrefix(c.inGroup(c.connection, p.person, p.group), "/api/groups/")
			c.exec("UPDATE plotgres.group_mappings SET role = $2 WHERE id = $1", group, p.role)
			c.exec("UPDATE plotgres.users SET role_by_hand = $2 WHERE id = $1", p.id, p.byHand)
		}
		c.people = append(c.people, p)
		for _, where := range []place{inTeam, own, ofOthers} {
			for _, archived := range []bool{false, true} {
				for _, kind := range []string{"question", "dashboard"} {
					o := observed{kind: kind, of: p, place: where, archived: archived, name: fmt.Sprintf("Thing%dx", len(c.things))}
					if kind == "question" {
						o.id = c.question(c.connection, "SELECT 1 AS n", "name", o.name)
						o.frame = insert("INSERT INTO plotgres.dashboards (name, created_by, owner_id) VALUES ('Frame', $1::uuid, $1::uuid) RETURNING id::text", stranger.id)
						c.exec("INSERT INTO plotgres.cards (dashboard_id, kind, question_id, title, x, y, width, height) VALUES ($1, 'question', $2, '', 0, 0, 6, 4)", o.frame, o.id)
						o.events = insert("INSERT INTO plotgres.event_questions (question_id, folder_id, owner_id, time_column, name_column) VALUES ($1, $2, $3, 'n', 'n') RETURNING id::text", o.id, library.Top, stranger.id)
						c.exec("INSERT INTO plotgres.executions (id, user_id, connection_id, question_id, kind, sql, status) VALUES (gen_random_uuid(), $1, $2, $3, 'sql', 'SELECT 1', 'interrupted')",
							p.id, c.connection, o.id)
					} else {
						o.id = insert("INSERT INTO plotgres.dashboards (name, created_by) VALUES ($1, $2) RETURNING id::text", o.name, stranger.id)
						c.exec("INSERT INTO plotgres.cards (dashboard_id, kind, format, body, title, x, y, width, height) VALUES ($1, 'text', 'plain', 'Text', '', 0, 0, 6, 4)", o.id)
					}
					owner := stranger.id
					if where == own {
						owner = p.id
					}
					c.exec("UPDATE plotgres."+kind+"s SET created_by = $2, owner_id = $3, folder_id = CASE WHEN $4 THEN folder_id END WHERE id = $1", o.id, stranger.id, owner, where == inTeam)
					if kind == "question" && where != inTeam {
						o.home = insert("INSERT INTO plotgres.dashboards (name, created_by, owner_id, folder_id) VALUES ('Home', $1::uuid, $1::uuid, NULL) RETURNING id::text", owner)
						c.exec("INSERT INTO plotgres.cards (dashboard_id, kind, question_id, title, x, y, width, height) VALUES ($1, 'question', $2, '', 0, 0, 6, 4)", o.home, o.id)
					}
					if archived {
						c.exec("UPDATE plotgres."+kind+"s SET archived_at = now(), archived_by = owner_id WHERE id = $1", o.id)
					}
					c.exec("INSERT INTO plotgres."+kind+"_tags ("+kind+"_id, name) VALUES ($1, $2)", o.id, strings.ToLower(o.name))
					shown := o.frame
					if kind == "dashboard" {
						shown = o.id
					}
					o.link = insert(`INSERT INTO plotgres.share_links (token_hash, dashboard_id, created_by)
						VALUES (sha256(gen_random_uuid()::text::bytea), $1, $2) RETURNING id::text`, shown, p.id)
					c.schedules(o)
					c.things = append(c.things, o)
				}
			}
		}
	}
}

// schedules gives the observer everything that runs regularly about something.
func (c *comparison) schedules(o observed) {
	c.t.Helper()
	add := func(kind, sql string, args ...any) {
		id := scan[string](c.t, c.metadata, `INSERT INTO plotgres.schedules (kind, owner_id, frequency, interval_minutes, next_run_at, due_at)
			VALUES ($1, $2, 'interval', 60, now() + interval '1 hour', now() + interval '1 hour') RETURNING id::text`, kind, o.of.id)
		c.exec(sql, append([]any{id, o.id}, args...)...)
		if kind == "report" {
			c.exec("INSERT INTO plotgres.report_destinations (report_id, position, channel, recipient) VALUES ($1, 1, 'email', 'bo@example.com')", id)
		}
	}
	if o.kind == "dashboard" {
		add("report", "INSERT INTO plotgres.reports (schedule_id, dashboard_id, name, include_files) VALUES ($1, $2, $3, false)", o.name)
		return
	}
	add("question_result", "INSERT INTO plotgres.question_schedules (schedule_id, question_id) VALUES ($1, $2)")
	add("alert", `INSERT INTO plotgres.alerts (schedule_id, question_id, name, condition, repeat, include_question, include_condition, include_value)
		VALUES ($1, $2, $3, 'rows', 'once', false, false, false)`, o.name)
}

func (c *comparison) found(o observed, got answer) bool {
	c.t.Helper()
	if got.status != http.StatusNotFound && got.status >= 300 {
		c.t.Errorf("%s: %d %s", o, got.status, got.body)
	}
	return got.status < 300
}

// askOpen opens everything by its address.
func (c *comparison) askOpen() {
	c.t.Helper()
	for _, o := range c.things {
		path := "/api/" + o.kind + "s/" + o.id
		opened := o.of.send("GET", path, nil)
		c.say("GET a "+o.kind, o, c.found(o, opened), o.seen())
		if o.kind == "question" && opened.status < 300 {
			c.say("the SQL of a question", o, opened.decode()["sql"] != nil, o.reaches(access.SQL))
		}
		c.say("the usage of a "+o.kind, o, c.found(o, o.of.send("GET", path+"/usage", nil)), o.seen())
		mark := o.of.send("POST", "/api/library/favourite", with(ref(o.kind, o.id), "favourite", true))
		c.say("the favourite "+o.kind, o, c.found(o, mark), o.seen())
		if o.of.role != server.RoleViewer { // Whether they may give it away is another matter.
			chosen := o.of.send("POST", "/api/library/transfer/preview", these(ref(o.kind, o.id)))
			c.say("what is done with several items", o, chosen.status != http.StatusNotFound, o.seen())
			if o.home != "" {
				along := o.of.send("POST", "/api/library/transfer/preview", these(ref("dashboard", o.home)))
				// What is in the archive stays there, and does not keep the rest from going.
				allowed := (o.place == own || o.of.role == server.RoleAdministrator) && (o.archived || o.reaches(access.SQL))
				c.say("giving a dashboard away", o, along.status < 300, allowed)
				c.say("what goes along with a dashboard", o, along.status < 300 && strings.Contains(along.body, o.id), o.seen() && o.reaches(access.SQL))
			}
		}
		about := "/alerts"
		if o.kind == "dashboard" {
			about = "/reports"
		}
		got := o.of.send("GET", path+about, nil)
		c.say("the page of"+about, o, c.found(o, got), o.seen())
		if got.status < 300 {
			c.say("the refusal of"+about, o, got.decode()["refusal"] == nil, o.sent())
		}
		if o.kind == "question" {
			card := cardsOf(o.of.send("GET", "/api/dashboards/"+o.frame, nil).want(http.StatusOK).decode())[0]
			c.say("a card", o, card["status"] == "ready", o.seen())
			c.say("a card about the archive", o, card["status"] == "question_archived", o.archived && o.mayKnow())
			run := o.of.send("POST", "/api/dashboards/"+o.frame+"/cards/"+card["id"].(string)+"/run", object{})
			c.say("running a card", o, c.found(o, run), o.seen())
			// Its only column has no dates, which nobody learns who may not see it.
			c.say("the events of a question", o, o.of.send("POST", "/api/event-questions/"+o.events+"/run", object{}).status != http.StatusNotFound, o.seen())
			c.say("running a question", o, c.found(o, o.of.send("POST", path+"/run", object{})), o.seen())
		}
	}
}

// askLists reads what each person finds without knowing an identifier.
func (c *comparison) askLists() {
	c.t.Helper()
	for _, p := range c.people {
		ids := func(path, list string, id func(object) any) map[any]bool {
			found := map[any]bool{}
			for _, item := range p.send("GET", path, nil).want(http.StatusOK).decode()[list].([]any) {
				found[id(item.(object))] = true
			}
			return found
		}
		byID := func(item object) any { return item["id"] }
		inside := func(key string) func(object) any {
			return func(item object) any {
				named, _ := item[key].(object)
				return named["id"]
			}
		}
		lists := map[string]map[any]bool{"question": ids("/api/questions", "questions", byID), "dashboard": ids("/api/dashboards", "dashboards", byID)}
		scheduled := map[string]map[any]bool{"question": ids("/api/alerts", "alerts", inside("question")), "dashboard": ids("/api/reports", "reports", inside("dashboard"))}
		events := ids("/api/events", "questions", inside("question"))
		history := ids("/api/executions", "executions", inside("question"))
		var private, archive map[any]bool
		if p.role != server.RoleViewer {
			archive = ids("/api/library/archive", "items", byID)
		}
		if p.role == server.RoleAdministrator {
			private = ids("/api/library/private", "items", byID)
		}
		for _, o := range c.things {
			if o.of != p {
				continue
			}
			c.say("the list of "+o.kind+"s", o, lists[o.kind][o.id], o.listed())
			c.say("the search", o, p.find(o.name) == o.id, o.listed())
			c.say("the list of what is scheduled about a "+o.kind, o, scheduled[o.kind][o.id], o.seen())
			if o.kind == "question" {
				c.say("the history", o, history[o.id], o.seen())
				c.say("the list of questions with events", o, events[o.id], o.listed())
				c.say("the search in the history", o, len(p.history("/api/executions?q="+o.name)) > 0, o.seen())
			}
			if archive != nil {
				c.say("the archive", o, archive[o.id], o.archived && o.mayKnow() && o.reaches(access.SQL))
			}
			if private != nil {
				c.say("the list of what is private", o, private[o.id], o.seen() && !o.listed())
			}
		}
	}
}

// askGo asks the functions on which work without a request depends, and the SQL that watches it.
func (c *comparison) askGo() {
	c.t.Helper()
	uses, wants := map[string]access.Use{}, map[string]bool{}
	byKey := map[string]observed{}
	err := store.InSnapshot(c.t.Context(), c.pool, func(tx pgx.Tx) error {
		ctx := c.t.Context()
		for i, o := range c.things {
			user := server.User{ID: o.of.id, Role: o.of.role, SessionID: scan[string](c.t, c.metadata, "SELECT id::text FROM plotgres.sessions WHERE user_id = $1", o.of.id)}
			hidden := func(err error) bool {
				if err != nil && !errors.Is(err, access.ErrNotFound) {
					c.t.Fatal(err)
				}
				return err != nil
			}
			var known, listed, shared, looking bool
			err := tx.QueryRow(ctx, "SELECT "+library.MaySeeSQL("i", "$2", "$3")+", "+library.Listed("i", "$2")+", "+access.Shared("i")+", "+library.MaySeeSQL("i", "$4", "false")+
				" FROM plotgres."+o.kind+"s i WHERE i.id = $1", o.id, o.of.id, o.of.role == server.RoleAdministrator, server.Nobody).Scan(&known, &listed, &shared, &looking)
			if err != nil {
				return err
			}
			// None of them looks at the connection.
			c.say("library.MaySeeSQL", o, known, o.place != ofOthers || o.of.role == server.RoleAdministrator)
			c.say("library.Listed", o, listed, !o.archived && o.place != ofOthers)
			c.say("access.Shared", o, shared, !o.archived && o.place == inTeam)
			c.say("library.MaySeeSQL for who looks as the observer", o, looking, o.place == inTeam)
			if o.kind == "dashboard" {
				c.say("library.RequireDashboard", o, !hidden(library.RequireDashboard(ctx, tx, user, o.id)), o.seen())
				c.say("library.RequireToSend", o, !hidden(library.RequireToSend(ctx, tx, user, o.id)), o.sent())
				continue
			}
			level, err := access.On(ctx, tx, user, c.connection)
			if err != nil {
				return err
			}
			c.say("library.RequireQuestion with the level", o, !hidden(library.RequireQuestion(ctx, tx, user, o.id)) && level.Allows(access.View), o.seen())
			for _, table := range []string{"alerts", "question_schedules"} {
				// Only this one, so that two mistakes cannot make a right number.
				count, err := library.CountSchedules(ctx, tx, user, "(SELECT * FROM plotgres."+table+" WHERE question_id = '"+o.id+"')")
				if err != nil {
					return err
				}
				c.say("the count of "+table, o, count == 1, o.seen())
			}
			need := access.Need{ConnectionID: c.connection, Level: access.View, QuestionID: o.id}
			for name, use := range map[string]struct {
				who  context.Context
				want bool
			}{
				"a session":  {nil, o.seen()},
				"a schedule": {server.WithOwner(ctx, user), o.seen()},
				"a visitor":  {server.WithVisitor(ctx, user, server.Link{ID: o.link, AlwaysOn: true}), o.public()},
			} {
				who := user
				if use.who != nil {
					who = server.CurrentUser(use.who)
				}
				key := fmt.Sprintf("access.Ended for %s|%d", name, i)
				uses[key], wants[key], byKey[key] = access.UseBy(who, need), use.want, o
			}
		}
		ended, err := access.Ended(ctx, tx, uses)
		for key, o := range byKey {
			part, _, _ := strings.Cut(key, "|")
			c.say(part, o, !slices.Contains(ended, key), wants[key])
		}
		return err
	})
	if err != nil {
		c.t.Fatal(err)
	}
}

// askEmbeds lets another site show everything, with a value that it signed, and the access of the observer.
func (c *comparison) askEmbeds() {
	c.t.Helper()
	insert := func(sql string, args ...any) string { return scan[string](c.t, c.metadata, sql, args...) }
	key := insert("INSERT INTO plotgres.embed_keys (name, ciphertext, key_id) VALUES ('Portal', '', '') RETURNING id::text")
	embeds := make([]string, len(c.things))
	filters := make([]string, len(c.things))
	for i, o := range c.things {
		dashboard := o.id
		if o.kind == "question" {
			dashboard = o.frame
		}
		filters[i] = insert("INSERT INTO plotgres.dashboard_filters (dashboard_id, name, position, label, type) VALUES ($1, 'who', 1, '', 'text') RETURNING id::text", dashboard)
		if o.kind == "question" {
			c.exec("UPDATE plotgres.questions SET sql = 'SELECT {{who}} AS n' WHERE id = $1", o.id)
			c.exec("INSERT INTO plotgres.question_parameters (question_id, position, name, label, type, required) VALUES ($1, 1, 'who', '', 'text', false)", o.id)
			c.exec("INSERT INTO plotgres.filter_mappings (card_id, parameter_name, dashboard_id, filter_id) SELECT id, 'who', dashboard_id, $2 FROM plotgres.cards WHERE dashboard_id = $1", dashboard, filters[i])
		}
		embeds[i] = insert("INSERT INTO plotgres.embeds (dashboard_id, created_by) VALUES ($1, $2) RETURNING id::text", dashboard, o.of.id)
		c.exec("INSERT INTO plotgres.embed_filters (embed_id, is_signed, name, filter_id) VALUES ($1, true, 'who', $2)", embeds[i], filters[i])
	}
	works := map[any]bool{}
	for _, embed := range c.admin.send("GET", "/api/embedding", nil).want(http.StatusOK).decode()["embeds"].([]any) {
		works[embed.(object)["id"]] = embed.(object)["works"].(bool)
	}
	uses := map[string]access.Use{}
	for i, o := range c.things {
		dashboard := o.id
		if o.kind == "question" {
			dashboard = o.frame
		}
		link := server.Link{ID: embeds[i], AlwaysOn: true, Signed: &server.Signed{KeyID: key, Values: map[string][]string{filters[i]: {"ada"}}, Digest: "ada"}}
		maker, shown := server.User{ID: o.of.id, Role: o.of.role}, false
		err := store.InTx(c.t.Context(), c.pool, func(tx pgx.Tx) error {
			ctx := server.WithVisitor(c.t.Context(), maker, link)
			batch := &pgx.Batch{}
			check := access.QueueLink(batch, maker.ID, link)
			err := tx.SendBatch(ctx, batch).Close()
			if err == nil {
				err = check()
			}
			if err == nil {
				var view dashboards.VisitorView
				view, err = dashboards.OpenForVisitor(ctx, tx, dashboard, nil)
				shown = len(view.Cards) == 1
			}
			if errors.Is(err, access.ErrLinkGone) || errors.Is(err, access.ErrNotFound) {
				return nil
			}
			return err
		})
		if err != nil {
			c.t.Fatal(err)
		}
		c.say("another site with a "+o.kind, o, shown, o.public())
		if o.kind == "question" {
			uses[embeds[i]] = access.Use{OwnerID: o.of.id, Link: &link, Need: access.Need{ConnectionID: c.connection, Level: access.View, QuestionID: o.id}}
		} else {
			c.say("the list of what other sites show", o, works[embeds[i]], o.public())
		}
	}
	ended, err := access.Ended(c.t.Context(), c.pool, uses)
	if err != nil {
		c.t.Fatal(err)
	}
	for i, o := range c.things {
		if o.kind == "question" {
			c.say("what runs for another site", o, !slices.Contains(ended, embeds[i]), o.public())
		}
	}
}

// askVisitors opens everything with the public link that the observer made.
func (c *comparison) askVisitors() {
	c.t.Helper()
	works := map[any]object{}
	for path := "/api/share-links"; path != ""; {
		page := c.admin.send("GET", path, nil).want(http.StatusOK).decode()
		for _, link := range page["links"].([]any) {
			works[link.(object)["id"]] = link.(object)
		}
		path = ""
		if next, more := page["next_before"].(string); more {
			path = "/api/share-links?before=" + url.QueryEscape(next)
		}
	}
	for _, o := range c.things {
		link := server.Link{ID: o.link, AlwaysOn: true}
		maker := server.User{ID: o.of.id, Role: o.of.role}
		shown := false
		dashboard := o.id
		if o.kind == "question" {
			dashboard = o.frame
		}
		err := store.InTx(c.t.Context(), c.pool, func(tx pgx.Tx) error {
			ctx := server.WithVisitor(c.t.Context(), maker, link)
			batch := &pgx.Batch{}
			check := access.QueueLink(batch, maker.ID, link)
			err := tx.SendBatch(ctx, batch).Close()
			if err == nil {
				err = check()
			}
			if err == nil {
				var view dashboards.VisitorView
				view, err = dashboards.OpenForVisitor(ctx, tx, dashboard, nil)
				shown = len(view.Cards) == 1
			}
			if errors.Is(err, access.ErrLinkGone) || errors.Is(err, access.ErrNotFound) {
				return nil
			}
			return err
		})
		if err != nil {
			c.t.Fatal(err)
		}
		c.say("a public link to a "+o.kind, o, shown, o.public())
		if o.kind == "question" {
			continue
		}
		c.say("the list of public links", o, works[o.link]["works"] == true, o.public())
		stopped, want := works[o.link]["stopped"], any(nil)
		if o.archived {
			want = "archive"
		} else if o.place != inTeam {
			want = "private"
		}
		c.say("why a public link stopped", o, stopped == want, true)
		if o.seen() && o.of.role != server.RoleViewer {
			usage := o.of.send("GET", "/api/dashboards/"+o.id+"/usage", nil).want(http.StatusOK).decode()
			c.say("the number of public links", o, usage["public_links"] == 1.0, o.public())
		}
	}
}

// askTokens asks everything that accepts a token, with one of each observer and with one of nobody that has the
// same role and grant.
func (c *comparison) askTokens() {
	c.t.Helper()
	for _, p := range c.people {
		for _, kind := range []string{"question", "dashboard"} { // Each token has a limit for its requests.
			c.askToken("a personal token", p, kind, p.issue("Program", "library:read"), server.User{ID: p.id, Role: p.role}, observed.forToken)
			if p.role == server.RoleAdministrator {
				continue // There is no such service token.
			}
			grants := []string{}
			if p.grant != "" && p.grant != access.None {
				grants = []string{c.connection, string(access.View)}
				if p.role == server.RoleEditor {
					grants[1] = string(p.grant)
				}
			}
			token := c.service("Service", string(p.role), []string{"library:read"}, grants...)
			c.askToken("a service token", p, kind, token, server.User{ID: token.id, Role: p.role}, observed.forService)
		}
	}
}

func (c *comparison) askToken(who string, p *observer, kind string, token *person, user server.User, sees func(observed) bool) {
	c.t.Helper()
	listed := map[any]bool{}
	for path := "/api/v1/" + kind + "s?limit=200"; path != ""; {
		page := token.send("GET", path, nil).want(http.StatusOK).decode()
		for _, item := range page[kind+"s"].([]any) {
			listed[item.(object)["id"]] = true
		}
		path = ""
		if next, more := page["next_after"].(string); more {
			path = "/api/v1/" + kind + "s?limit=200&after=" + next
		}
	}
	user.Token = &server.Token{ID: token.id, Service: who == "a service token", AlwaysOn: true}
	uses, things := map[string]access.Use{}, map[string]observed{}
	for _, o := range c.things {
		if o.of != p || o.kind != kind {
			continue
		}
		path := "/api/v1/" + kind + "s/" + o.id
		c.say("the list of "+kind+"s for "+who, o, listed[o.id], sees(o))
		c.say("GET a "+kind+" with "+who, o, c.found(o, token.send("GET", path, nil)), sees(o))
		c.say("the tool to read a "+kind+" with "+who, o, !token.tool("get_"+kind, object{"id": o.id}).failed, sees(o))
		c.say("the search for a "+kind+" with "+who, o, strings.Contains(token.send("GET", "/api/v1/"+kind+"s?q="+o.name, nil).want(http.StatusOK).body, o.id), sees(o))
		c.say("the tool to search with "+who, o, strings.Contains(token.tool("search", object{"query": o.name}).text, o.id), sees(o))
		if kind == "dashboard" {
			continue
		}
		uses[o.id], things[o.id] = access.UseBy(user, access.Need{ConnectionID: c.connection, Level: access.View, QuestionID: o.id}), o
		c.say("running a question with "+who, o, c.found(o, token.send("POST", path+"/run", object{})), sees(o))
		card := token.send("GET", "/api/v1/dashboards/"+o.frame, nil).want(http.StatusOK).decode()["cards"].([]any)[0].(object)
		c.say("a card for "+who, o, card["question"] != nil, sees(o))
		run := token.send("POST", "/api/v1/dashboards/"+o.frame+"/cards/"+card["id"].(string)+"/run", object{})
		c.say("running a card with "+who, o, c.found(o, run), sees(o))
	}
	ended, err := access.Ended(c.t.Context(), c.pool, uses)
	if err != nil {
		c.t.Fatal(err)
	}
	for key, o := range things {
		c.say("access.Ended for "+who, o, !slices.Contains(ended, key), sees(o))
	}
}

// askTags saves something new with the tags of everything. Only those that the person may know about stay.
// A tag in the archive still has its name, so this is the only place where the archive makes no difference.
func (c *comparison) askTags() {
	c.t.Helper()
	for _, p := range c.people {
		if p.role == server.RoleViewer {
			continue // They save nothing.
		}
		tags := []string{}
		for _, o := range c.things {
			if o.of == p {
				tags = append(tags, strings.ToLower(o.name))
			}
		}
		saved := p.send("POST", "/api/dashboards", object{"name": "New", "cards": []any{}, "tags": tags, "known_tags": tags}).want(http.StatusCreated).decode()["tags"].([]any)
		for _, o := range c.things {
			if o.of == p {
				c.say("the tags", o, slices.Contains(saved, any(strings.ToLower(o.name))), o.mayKnow())
			}
		}
	}
}

// runAllJobs runs what is on a schedule. These are 450 jobs, and the reports among them go one after the other, so how long all of
// it takes depends on the machine. It goes on while jobs end, and stops when none did for as long as await waits.
func (c *comparison) runAllJobs() {
	c.t.Helper()
	c.exec("UPDATE plotgres.schedules SET next_run_at = now() - interval '1 second', due_at = now() - interval '1 second'")
	started := time.Now()
	ended, last := 0, started
	c.whileJobsRun(func() {
		for ; !c.nothingDue(); time.Sleep(10 * time.Millisecond) {
			if now := scan[int](c.t, c.metadata, "SELECT count(*) FROM plotgres.schedule_runs WHERE ended_at IS NOT NULL"); now > ended {
				ended, last = now, time.Now()
			} else if time.Since(last) > patience {
				c.t.Fatalf("no job ended for %s, after %d of them. The others: %s", patience, ended, scan[string](c.t, c.metadata, `
					SELECT string_agg(concat_ws(' ', n, kind, status, error), ', ') FROM (
						SELECT s.kind, coalesce(r.status, 'not started') AS status, r.error, count(*) AS n
						FROM plotgres.schedules s LEFT JOIN plotgres.schedule_runs r ON r.schedule_id = s.id
						WHERE r.ended_at IS NULL GROUP BY s.kind, r.status, r.error) open`))
			}
		}
	})
	c.t.Logf("%d jobs in %s", ended, time.Since(started).Round(100*time.Millisecond))
}

// askJobs runs everything that is scheduled, as its owner.
func (c *comparison) askJobs() {
	c.t.Helper()
	c.runAllJobs()
	for _, o := range c.things {
		has := func(sql string) bool { return scan[bool](c.t, c.metadata, "SELECT EXISTS ("+sql+")", o.id) }
		if o.kind == "dashboard" {
			c.say("a report", o, has("SELECT FROM plotgres.report_runs k JOIN plotgres.reports r ON r.schedule_id = k.report_id WHERE r.dashboard_id = $1 AND k.problem IS NULL"), o.sent())
			continue
		}
		c.say("a stored result", o, has("SELECT FROM plotgres.question_results WHERE question_id = $1 AND completed_at IS NOT NULL"), o.seen())
		c.say("an alert", o, has("SELECT FROM plotgres.alerts WHERE question_id = $1 AND state = 'triggered'"), o.sent())
	}
}
