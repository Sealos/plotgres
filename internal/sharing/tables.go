package sharing

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/catalog"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// Everything here says which tables of a database people without an account can see something of. docs/adr/0028 has the
// reasons. What a link shows is decided where visitors get it: by access.ValidLink, by the levels of access for a visitor, by
// library.MaySee and, for the lists of filters, by dashboards.OpenForVisitor. If a link shows something else than the questions of its
// cards and these lists, that belongs into linkedOn and cardsShown.

// dialogAge is how old an answer of the database can be for someone who decides about a link.
const dialogAge = 10 * time.Second

// place is a question on a dashboard that has public links, or a list of one of its filters.
type place struct {
	// Dashboard and Question are nil if the user may not know their names. A list from a column has no question.
	Dashboard *named `json:"dashboard"`
	Question  *named `json:"question"`
	// List is there for the list of a filter.
	List *listPlace `json:"list,omitempty"`
	// Links is how many links show it.
	Links int `json:"links"`
	// Embedded means that it is no public link: another site shows the dashboard, and signs whose rows each visitor sees.
	Embedded bool `json:"embedded,omitempty"`
	// Paused means that these links show it to nobody now, and that this can change without a new link.
	Paused bool `json:"paused"`
	// Doubt is why it can read more tables than those that name this place, or empty.
	Doubt catalog.Doubt `json:"doubt"`
	// Functions are the names behind a doubt, for those who may write SQL.
	Functions []string `json:"functions,omitempty"`
}

// listPlace says which list it is.
type listPlace struct {
	// Filter is what people know the filter by, or nil if the user may not know that.
	Filter *string `json:"filter"`
	// From is a column or a question.
	From parameters.ChoicesFrom `json:"from"`
}

// publicTable is a table with the places that read it, by their index.
type publicTable struct {
	Schema string `json:"schema"`
	Name   string `json:"name"`
	Places []int  `json:"places"`
}

// foundQuestion is a question with what decides who may see it.
type foundQuestion struct {
	named
	folder, owner, connection string
	archived                  bool
}

// mayShow reports whether a user may see the question, with these levels of access.
func (q foundQuestion) mayShow(user server.User, levels access.Levels) bool {
	return !q.archived && levels.Of(q.connection).Allows(access.View) && library.MaySee(user, q.folder, q.owner)
}

// linkedQuestion is a question on one dashboard, or a list of one of its filters, with the links of one person that lead to it.
type linkedQuestion struct {
	dashboard                       named
	dashboardFolder, dashboardOwner string
	dashboardArchived               bool
	question                        foundQuestion
	list                            *filterList // instead of the question
	maker                           string
	works                           bool
	links                           []string // or the embed
	embedded                        bool
}

// filterList is a list of a filter that comes from the database, with a card on which the filter acts. Visitors get
// the list only if they see such a card.
type filterList struct {
	id     string
	filter string
	from   parameters.ChoicesFrom
	// source is the connection of the list.
	source named
	table  catalog.Relation // of a column
	// question gives the list, if no column does.
	question    foundQuestion
	dashboardID string
	cardID      string
	card        foundQuestion
}

// key names what the list reads, among the sources of questions.
func (l *filterList) key() string {
	if l.from == parameters.FromQuestion {
		return l.question.ID
	}
	return "list " + l.id
}

// mayShow reports whether a user gets the values of the list.
func (l *filterList) mayShow(user server.User, levels access.Levels) bool {
	return l.card.mayShow(user, levels) && levels.Of(l.source.ID).Allows(access.View) &&
		(l.from != parameters.FromQuestion || l.question.mayShow(user, levels))
}

// findLists returns each list once for each card on which its filter acts, as dashboards.actsOn says. where is a condition with
// the dashboard d and the connection o of the list.
func findLists(ctx context.Context, tx pgx.Tx, where string, args ...any) ([]*filterList, error) {
	rows, _ := tx.Query(ctx, `
		SELECT DISTINCT cl.id::text, coalesce(nullif(btrim(f.label), ''), f.name), cl.source, o.id::text, o.name, cl.schema_name, cl.table_name,
			coalesce(lq.id::text, ''), coalesce(lq.name, ''), `+library.FolderOf("lq")+`, coalesce(`+library.OwnerOf("lq")+`::text, ''), lq.archived_at IS NOT NULL,
			d.id::text, c.id::text, q.id::text, q.name, `+library.FolderOf("q")+`, `+library.OwnerOf("q")+`::text, q.archived_at IS NOT NULL, q.connection_id::text
		FROM plotgres.choice_lists cl
		JOIN plotgres.dashboard_filters f ON f.id = cl.filter_id
		JOIN plotgres.dashboards d ON d.id = f.dashboard_id
		LEFT JOIN plotgres.questions lq ON lq.id = cl.list_question_id AND cl.source = 'question'
		JOIN plotgres.connections o ON o.id = CASE cl.source WHEN 'column' THEN cl.connection_id WHEN 'question' THEN lq.connection_id END
		JOIN plotgres.filter_mappings m ON m.filter_id = f.id
		JOIN plotgres.cards c ON c.id = m.card_id
		JOIN plotgres.questions q ON q.id = c.question_id
		JOIN plotgres.question_parameters p ON p.question_id = q.id AND p.name = m.parameter_name AND p.type = f.type AND (p.multiple OR NOT f.multiple)
		WHERE `+where+`
		ORDER BY 2, 1, 14`, args...)
	lists, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*filterList, error) {
		l := &filterList{}
		err := row.Scan(&l.id, &l.filter, &l.from, &l.source.ID, &l.source.Name, &l.table.Schema, &l.table.Name,
			&l.question.ID, &l.question.Name, &l.question.folder, &l.question.owner, &l.question.archived,
			&l.dashboardID, &l.cardID, &l.card.ID, &l.card.Name, &l.card.folder, &l.card.owner, &l.card.archived, &l.card.connection)
		l.question.connection = l.source.ID
		return l, err
	})
	if err != nil {
		return nil, fmt.Errorf("find the lists of filters: %w", err)
	}
	return lists, nil
}

// sourcesOf returns what the questions and the lists read.
func sourcesOf(ctx context.Context, tx pgx.Tx, ids []string, lists []*filterList) (map[string]questions.Source, error) {
	for _, l := range lists {
		if l.from == parameters.FromQuestion {
			ids = append(ids, l.question.ID)
		}
	}
	sources, err := questions.FindSources(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	for _, l := range lists {
		if l.from == parameters.FromColumn {
			sources[l.key()] = questions.SourceOf(l.table)
		}
	}
	return sources, nil
}

// addressOf is the host of a connection. Behind an SSH tunnel, localhost is the SSH server.
func addressOf(connection string) string {
	return strings.ReplaceAll("CASE WHEN o.ssh_host <> '' AND lower(o.host) ~ '^(localhost|127[.].*|::1)$' THEN lower(o.ssh_host) ELSE lower(o.host) END", "o.", connection+".")
}

var (
	// sameDatabase is the condition that the connection o leads to the same database as the connection asked, as
	// catalog.databaseOf compares them.
	sameDatabase = "(" + addressOf("o") + " = " + addressOf("asked") + " AND o.port = asked.port AND o.database = asked.database)"
	// maybeSameDatabase is that nobody can tell. A tunnel often leads to a server under another name than the direct way, and to
	// take the two for different ones would make a public table look private.
	maybeSameDatabase = "(" + addressOf("o") + " <> " + addressOf("asked") + " AND o.port = asked.port AND o.database = asked.database AND (o.ssh_host <> '' OR asked.ssh_host <> ''))"
	possiblySame      = "(" + sameDatabase + " OR " + maybeSameDatabase + ")"
)

// uncertainConnections are those of which nobody can tell whether they lead to the database of a connection.
func uncertainConnections(ctx context.Context, tx pgx.Tx, connectionID string) (map[string]bool, error) {
	rows, _ := tx.Query(ctx, "SELECT o.id::text FROM plotgres.connections asked JOIN plotgres.connections o ON "+maybeSameDatabase+" WHERE asked.id = $1", connectionID)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("find connections that can lead to the same database: %w", err)
	}
	uncertain := map[string]bool{}
	for _, id := range ids {
		uncertain[id] = true
	}
	return uncertain, nil
}

// linkedOn returns the questions about the database of a connection to which links lead that did not end, or embeds. Another connection
// can lead to the same database, for example with another role. Those of uncertainConnections are there too.
func (s *Service) linkedOn(ctx context.Context, tx pgx.Tx, connectionID string) ([]linkedQuestion, error) {
	found, err := s.linksOn(ctx, tx, connectionID)
	if err != nil {
		return nil, err
	}
	embedded, err := s.embedsOn(ctx, tx, connectionID)
	return append(found, embedded...), err
}

// narrowedByEmbed is the condition that an embed shows the list cl of the filter f: visitors can change the filter, and the list depends
// on every signed one. It is what dashboards.isNarrowed says.
const narrowedByEmbed = `EXISTS (SELECT FROM plotgres.embed_filters open WHERE open.filter_id = f.id AND NOT open.is_signed AND NOT EXISTS (
	SELECT FROM plotgres.embed_filters s JOIN plotgres.dashboard_filters signed ON signed.id = s.filter_id
	WHERE s.embed_id = open.embed_id AND s.is_signed
		AND NOT EXISTS (SELECT FROM plotgres.choice_dependencies n WHERE n.list_id = cl.id AND n.depends_on = signed.name
			AND NOT (cl.source = 'question' AND EXISTS (SELECT FROM plotgres.choice_dependencies o WHERE o.list_id = cl.id AND o.depends_on <> n.depends_on AND o.target = n.target)))))`

// embedsOn is linksOn for embeds. A card on which a signed filter does not act counts too, although nobody gets it: that can change
// with the next edit.
func (s *Service) embedsOn(ctx context.Context, tx pgx.Tx, connectionID string) ([]linkedQuestion, error) {
	alwaysOn := isFixed(s.fixed.SignedEmbedding, true)
	rows, _ := tx.Query(ctx, `
		SELECT d.id::text, d.name, `+library.FolderOf("d")+`, `+library.OwnerOf("d")+`::text, d.archived_at IS NOT NULL,
			q.id::text, q.name, `+library.FolderOf("q")+`, `+library.OwnerOf("q")+`::text, q.archived_at IS NOT NULL, q.connection_id::text,
			u.id::text, `+access.ValidEmbed("$2::boolean")+`, ARRAY[e.id::text]
		FROM plotgres.connections asked
		JOIN plotgres.connections o ON `+possiblySame+`
		JOIN plotgres.questions q ON q.connection_id = o.id
		JOIN plotgres.dashboards d ON EXISTS (SELECT FROM plotgres.cards c WHERE c.dashboard_id = d.id AND c.question_id = q.id)
		JOIN plotgres.embeds e ON e.dashboard_id = d.id
		JOIN plotgres.users u ON u.id = e.created_by
		WHERE asked.id = $1
		ORDER BY lower(d.name), d.id, lower(q.name), q.id`, connectionID, alwaysOn)
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (linkedQuestion, error) {
		l := linkedQuestion{embedded: true}
		return l, row.Scan(&l.dashboard.ID, &l.dashboard.Name, &l.dashboardFolder, &l.dashboardOwner, &l.dashboardArchived,
			&l.question.ID, &l.question.Name, &l.question.folder, &l.question.owner, &l.question.archived, &l.question.connection, &l.maker, &l.works, &l.links)
	})
	if err != nil {
		return nil, fmt.Errorf("find the embedded questions of a database: %w", err)
	}
	lists, err := findLists(ctx, tx, `EXISTS (SELECT FROM plotgres.connections asked WHERE asked.id = $1 AND `+possiblySame+`) AND `+narrowedByEmbed, connectionID)
	if err != nil {
		return nil, err
	}
	for _, list := range lists {
		l := linkedQuestion{list: list, embedded: true, links: []string{""}}
		err := tx.QueryRow(ctx, `
			SELECT d.id::text, d.name, `+library.FolderOf("d")+`, `+library.OwnerOf("d")+`::text, d.archived_at IS NOT NULL, u.id::text, `+access.ValidEmbed("$2::boolean")+`, e.id::text
			FROM plotgres.embeds e JOIN plotgres.dashboards d ON d.id = e.dashboard_id JOIN plotgres.users u ON u.id = e.created_by
			WHERE d.id = $1`, list.dashboardID, alwaysOn).
			Scan(&l.dashboard.ID, &l.dashboard.Name, &l.dashboardFolder, &l.dashboardOwner, &l.dashboardArchived, &l.maker, &l.works, &l.links[0])
		if err != nil {
			return nil, fmt.Errorf("find the embed that shows a list: %w", err)
		}
		found = append(found, l)
	}
	return found, nil
}

// linksOn returns those to which public links lead.
func (s *Service) linksOn(ctx context.Context, tx pgx.Tx, connectionID string) ([]linkedQuestion, error) {
	link := `
		JOIN plotgres.users u ON u.id = l.created_by
		WHERE (l.expires_at IS NULL OR l.expires_at > now()) AND `
	rows, _ := tx.Query(ctx, `
		SELECT d.id::text, d.name, `+library.FolderOf("d")+`, `+library.OwnerOf("d")+`::text, d.archived_at IS NOT NULL,
			q.id::text, q.name, `+library.FolderOf("q")+`, `+library.OwnerOf("q")+`::text, q.archived_at IS NOT NULL, q.connection_id::text,
			u.id::text, `+access.ValidLink("$2::boolean")+` AS works, array_agg(DISTINCT l.id::text)
		FROM plotgres.connections asked
		JOIN plotgres.connections o ON `+possiblySame+`
		JOIN plotgres.questions q ON q.connection_id = o.id
		JOIN plotgres.cards c ON c.question_id = q.id
		JOIN plotgres.dashboards d ON d.id = c.dashboard_id
		JOIN plotgres.share_links l ON l.dashboard_id = d.id AND (l.card_id IS NULL OR l.card_id = c.id)`+link+`asked.id = $1
		GROUP BY d.id, q.id, u.id, works
		ORDER BY lower(d.name), d.id, lower(q.name), q.id, u.id`, connectionID, s.alwaysOn())
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (l linkedQuestion, err error) {
		return l, row.Scan(&l.dashboard.ID, &l.dashboard.Name, &l.dashboardFolder, &l.dashboardOwner, &l.dashboardArchived,
			&l.question.ID, &l.question.Name, &l.question.folder, &l.question.owner, &l.question.archived, &l.question.connection, &l.maker, &l.works, &l.links)
	})
	if err != nil {
		return nil, fmt.Errorf("find the public questions of a database: %w", err)
	}
	lists, err := findLists(ctx, tx, `EXISTS (SELECT FROM plotgres.connections asked WHERE asked.id = $1 AND `+possiblySame+`)
		AND EXISTS (SELECT FROM plotgres.share_links l WHERE l.dashboard_id = d.id AND l.show_lists)`, connectionID)
	if err != nil || len(lists) == 0 {
		return found, err
	}
	dashboards := make([]string, len(lists))
	for i, l := range lists {
		dashboards[i] = l.dashboardID
	}
	var (
		l      linkedQuestion
		cardID *string
	)
	rows, _ = tx.Query(ctx, `
		SELECT d.id::text, d.name, `+library.FolderOf("d")+`, `+library.OwnerOf("d")+`::text, d.archived_at IS NOT NULL,
			l.card_id::text, u.id::text, `+access.ValidLink("$2::boolean")+` AS works, array_agg(l.id::text)
		FROM plotgres.share_links l JOIN plotgres.dashboards d ON d.id = l.dashboard_id`+link+`l.show_lists AND d.id = ANY ($1::uuid[])
		GROUP BY d.id, l.card_id, u.id, works
		ORDER BY lower(d.name), d.id, l.card_id, u.id`, dashboards, s.alwaysOn())
	_, err = pgx.ForEachRow(rows, []any{&l.dashboard.ID, &l.dashboard.Name, &l.dashboardFolder, &l.dashboardOwner, &l.dashboardArchived,
		&cardID, &l.maker, &l.works, &l.links}, func() error {
		for _, list := range lists {
			if list.dashboardID == l.dashboard.ID && (cardID == nil || *cardID == list.cardID) {
				next := l
				next.list, next.links = list, slices.Clone(l.links)
				found = append(found, next)
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find the links that show lists: %w", err)
	}
	return found, nil
}

// visitorOf is a visitor with a link of this person, for access.All. Which link it is does not matter there.
func visitorOf(maker string) server.User { return server.User{ID: maker, Link: &server.Link{}} }

// foundPlace is a place with what is needed to find its tables.
type foundPlace struct {
	place
	// source is what it reads, see sourcesOf.
	source, connection string
	list               *filterList
	// level is that of the user on the connection of the question.
	level access.Level
	links map[string]bool
}

// placesOn returns where questions about the database of a connection are public, as a user may know it. Links that are paused because
// something is private or in the archive are left out for those who cannot see that: it is not told anywhere that it exists.
func (s *Service) placesOn(ctx context.Context, tx pgx.Tx, user server.User, connectionID string) ([]foundPlace, error) {
	linked, err := s.linkedOn(ctx, tx, connectionID)
	if err != nil || len(linked) == 0 {
		return nil, err
	}
	mine, err := access.All(ctx, tx, user)
	if err != nil {
		return nil, err
	}
	makers := map[string]access.Levels{}
	for _, l := range linked {
		if makers[l.maker] == nil {
			if makers[l.maker], err = access.All(ctx, tx, visitorOf(l.maker)); err != nil {
				return nil, err
			}
		}
	}
	type key struct {
		dashboard, source, list string
		paused, embedded        bool
	}
	var places []foundPlace
	index := map[key]int{}
	for _, l := range linked {
		visitor, public := visitorOf(l.maker), makers[l.maker]
		k, p := key{dashboard: l.dashboard.ID, embedded: l.embedded}, foundPlace{list: l.list, links: map[string]bool{}}
		p.Embedded = l.embedded
		var isShown, seesSource bool
		if l.list != nil {
			// The name of a filter can say something about the cards on which it acts.
			seesCard := l.list.card.mayShow(user, mine)
			isShown = l.list.mayShow(visitor, public)
			p.source, p.connection, p.List = l.list.key(), l.list.source.ID, &listPlace{From: l.list.from}
			if l.list.from == parameters.FromQuestion {
				if seesSource = seesCard && l.list.question.mayShow(user, mine); seesSource {
					p.Question = &l.list.question.named
				}
			} else {
				seesSource = seesCard && mine.Of(p.connection).Allows(access.Explore)
			}
			if seesSource {
				p.List.Filter = &l.list.filter
			}
			k.list = l.list.id
		} else {
			isShown, seesSource = l.question.mayShow(visitor, public), l.question.mayShow(user, mine)
			p.source, p.connection = l.question.ID, l.question.connection
			if seesSource {
				p.Question = &l.question.named
			}
		}
		p.level = mine.Of(p.connection)
		isForbidden := s.isForbidden()
		if l.embedded {
			isForbidden = isFixed(s.fixed.SignedEmbedding, false)
		}
		p.Paused = isForbidden || !l.works || !isShown
		seesDashboard := !l.dashboardArchived && library.MaySee(user, l.dashboardFolder, l.dashboardOwner)
		if seesDashboard {
			p.Dashboard = &l.dashboard
		} else if p.List != nil {
			p.List.Filter = nil
		}
		if p.Paused && (!seesDashboard || !seesSource) {
			continue
		}
		k.source, k.paused = p.source, p.Paused
		at, known := index[k]
		if !known {
			at = len(places)
			index[k] = at
			places = append(places, p)
		} else if p.List != nil && p.List.Filter != nil { // Of another card, which they see.
			places[at].List, places[at].Question = p.List, p.Question
		}
		for _, id := range l.links {
			places[at].links[id] = true
		}
		places[at].Links = len(places[at].links)
	}
	// A list that some link shows through one card is not paused because another card does not show it.
	var left []foundPlace
	for _, p := range places {
		if p.list != nil && p.Paused {
			if at, isPublic := index[key{p.list.dashboardID, p.source, p.list.id, false, p.Embedded}]; isPublic {
				maps.DeleteFunc(p.links, func(id string, _ bool) bool { return places[at].links[id] })
				if p.Links = len(p.links); p.Links == 0 {
					continue
				}
			}
		}
		left = append(left, p)
	}
	return left, nil
}

// tablesOfConnection answers with the tables that public links read, for whoever may explore the connection.
func (s *Service) tablesOfConnection(w http.ResponseWriter, r *http.Request) {
	var (
		places []foundPlace
		tables []publicTable
	)
	id, err := access.PathID(r, "id")
	if err == nil {
		err = s.recheck.Read(r, s.db, access.Need{ConnectionID: id, Level: access.Explore}, func(r *http.Request, _ access.Level) (err error) {
			places, tables, err = s.publicOn(r, id)
			return err
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("find the public tables of a connection: %w", err))
		return
	}
	answer := struct {
		Tables []publicTable `json:"tables"`
		Places []place       `json:"places"`
	}{append([]publicTable{}, tables...), []place{}}
	for _, p := range places {
		answer.Places = append(answer.Places, p.place)
	}
	server.WriteJSON(w, http.StatusOK, answer)
}

// publicOn finds the places and the tables. The caller has checked the access to the connection.
func (s *Service) publicOn(r *http.Request, connectionID string) (places []foundPlace, tables []publicTable, err error) {
	byConnection := map[string]map[string]questions.Source{}
	var uncertain map[string]bool
	err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) {
		if uncertain, err = uncertainConnections(r.Context(), tx, connectionID); err != nil {
			return err
		}
		if places, err = s.placesOn(r.Context(), tx, server.CurrentUser(r.Context()), connectionID); err != nil {
			return err
		}
		var (
			ids   []string
			lists []*filterList
		)
		for _, p := range places {
			if p.list != nil {
				lists = append(lists, p.list)
			} else {
				ids = append(ids, p.source)
			}
		}
		sources, err := sourcesOf(r.Context(), tx, ids, lists)
		for _, p := range places {
			if byConnection[p.connection] == nil {
				byConnection[p.connection] = map[string]questions.Source{}
			}
			byConnection[p.connection][p.source] = sources[p.source]
		}
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	reads := map[string]catalog.Reads{}
	for connection, sources := range byConnection {
		if uncertain[connection] {
			// Its tables can be others with the same names, so they are not looked up.
			for source := range sources {
				reads[source] = catalog.Reads{Doubt: catalog.DoubtConnection}
			}
			continue
		}
		found, err := questions.ReadsOf(r, s.tables, connection, sources, catalog.AnyAge)
		if err != nil {
			return nil, nil, err
		}
		maps.Copy(reads, found)
	}
	isOther := func(p foundPlace) bool { return p.connection != connectionID && !uncertain[p.connection] }
	isWhole := func(p foundPlace) bool {
		return slices.ContainsFunc(reads[p.source].Relations, func(t catalog.Relation) bool { return t.Whole })
	}
	var listed listedTables
	if slices.ContainsFunc(places, func(p foundPlace) bool { return isOther(p) || isWhole(p) }) {
		if listed, err = s.listedOn(r, connectionID); err != nil {
			return nil, nil, err
		}
	}
	byName := map[catalog.TableName]*publicTable{}
	for i := range places {
		p, read := &places[i], reads[places[i].source]
		if p.Doubt = read.Doubt; p.level.Allows(access.SQL) {
			p.Functions = read.Functions
		}
		for _, t := range read.Relations {
			name := catalog.TableName{Schema: t.Schema, Name: t.Name}
			var names []catalog.TableName
			// What the schema does not have cannot be marked, and nobody should learn of it here.
			if isOther(*p) && listed.has[name] || !isOther(*p) && !t.Unlisted {
				names = append(names, name)
			}
			if t.Whole {
				names = append(names, listed.within[name]...)
			}
			if t.Chunked {
				names = append(names, listed.compressed...)
			}
			for _, name := range names {
				if byName[name] == nil {
					byName[name] = &publicTable{Schema: name.Schema, Name: name.Name}
				}
				if table := byName[name]; !slices.Contains(table.Places, i) {
					table.Places = append(table.Places, i)
				}
			}
		}
	}
	for _, name := range slices.SortedFunc(maps.Keys(byName), compareTables) {
		tables = append(tables, *byName[name])
	}
	return places, tables, nil
}

// listedTables are those that a connection has in its schema.
type listedTables struct {
	has map[catalog.TableName]bool
	// within has those that are a part of a table, whether that is in the schema or not.
	within map[catalog.TableName][]catalog.TableName
	// compressed are those in which TimescaleDB keeps older rows. Nothing says to which table they belong.
	compressed []catalog.TableName
}

var compressedTable = regexp.MustCompile(`^(?:_compressed_hypertable_|compress_hyper_)`)

func (s *Service) listedOn(r *http.Request, connectionID string) (listed listedTables, err error) {
	known, err := s.tables.Load(r, connectionID)
	if err != nil {
		return listed, err
	}
	listed.has, listed.within = map[catalog.TableName]bool{}, map[catalog.TableName][]catalog.TableName{}
	for _, schema := range known.Schemas {
		for _, t := range schema.Tables {
			name := catalog.TableName{Schema: schema.Name, Name: t.Name}
			listed.has[name] = true
			for _, above := range t.PartOf {
				listed.within[above] = append(listed.within[above], name)
			}
			if schema.Name == "_timescaledb_internal" && compressedTable.MatchString(t.Name) {
				listed.compressed = append(listed.compressed, name)
			}
		}
	}
	return listed, nil
}

func compareTables(a, b catalog.TableName) int {
	return strings.Compare(a.Schema+"\x00"+a.Name, b.Schema+"\x00"+b.Name)
}

// shownConnection has the tables of one connection that become public with some cards.
type shownConnection struct {
	Connection named `json:"connection"`
	// Tables have no names if the user may not know them.
	Tables []shownTable `json:"tables"`
	Cards  []shownCard  `json:"cards"`
	// Lists are those of the filters. A link shows them only if its maker allows it.
	Lists []shownList `json:"lists"`
	// Pasted are the lists of the team that the questions read like tables, see the package lists. Visitors see their values.
	Pasted []pastedList `json:"pasted"`
}

// pastedList has no name if the user may not know it.
type pastedList struct {
	Name string `json:"name,omitempty"`
}

type shownTable struct {
	Schema string       `json:"schema,omitempty"`
	Name   string       `json:"name,omitempty"`
	Kind   catalog.Kind `json:"kind,omitempty"`
}

// shownReads is what something reads.
type shownReads struct {
	// Tables are indexes.
	Tables    []int         `json:"tables"`
	Doubt     catalog.Doubt `json:"doubt"`
	Functions []string      `json:"functions,omitempty"`
	// Pasted are indexes too.
	Pasted []int `json:"pasted"`

	source string // see sourcesOf
}

type shownCard struct {
	ID string `json:"id"`
	shownReads
}

type shownList struct {
	// Filter is what people know the filter by.
	Filter string `json:"filter"`
	// Cards are those on which it acts. Visitors get the list only with one of them.
	Cards []string `json:"cards"`
	shownReads

	id string
}

// cardsShown returns the cards that a link of maker shows, or would show, by connection, and withLists the lists of their filters. cardID is
// nil for the whole dashboard. What the user may not see is left out.
func cardsShown(ctx context.Context, tx pgx.Tx, dashboardID string, cardID *string, maker string, withLists bool) ([]*shownConnection, map[string]shownSource, error) {
	user := server.CurrentUser(ctx)
	mine, err := access.All(ctx, tx, user)
	if err != nil {
		return nil, nil, err
	}
	public, err := access.All(ctx, tx, visitorOf(maker))
	if err != nil {
		return nil, nil, err
	}
	rows, _ := tx.Query(ctx, `
		SELECT c.id::text, q.id::text, o.id::text, o.name, `+library.FolderOf("q")+`, `+library.OwnerOf("q")+`::text
		FROM plotgres.cards c JOIN plotgres.questions q ON q.id = c.question_id JOIN plotgres.connections o ON o.id = q.connection_id
		WHERE c.dashboard_id = $1 AND ($2::uuid IS NULL OR c.id = $2) AND q.archived_at IS NULL
		ORDER BY lower(o.name), o.id, c.y, c.x, c.id`, dashboardID, cardID)
	var (
		found         []*shownConnection
		ids           []string
		card          shownCard
		on            named
		folder, owner string
	)
	_, err = pgx.ForEachRow(rows, []any{&card.ID, &card.source, &on.ID, &on.Name, &folder, &owner}, func() error {
		if !mine.Of(on.ID).Allows(access.View) || !public.Of(on.ID).Allows(access.View) || !library.MaySee(visitorOf(maker), folder, owner) {
			return nil
		}
		shown := connectionShown(&found, on)
		shown.Cards, ids = append(shown.Cards, card), append(ids, card.source)
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("find the cards of a public link: %w", err)
	}
	var lists []*filterList
	if withLists {
		all, err := findLists(ctx, tx, "d.id = $1 AND ($2::uuid IS NULL OR c.id = $2)", dashboardID, cardID)
		if err != nil {
			return nil, nil, err
		}
		for _, l := range all {
			mayKnow := mine.Of(l.card.connection).Allows(access.View) && mine.Of(l.source.ID).Allows(access.View)
			if !mayKnow || !l.mayShow(visitorOf(maker), public) {
				continue
			}
			lists = append(lists, l)
			shown := connectionShown(&found, l.source)
			if last := len(shown.Lists) - 1; last >= 0 && shown.Lists[last].id == l.id {
				shown.Lists[last].Cards = append(shown.Lists[last].Cards, l.cardID)
			} else {
				shown.Lists = append(shown.Lists, shownList{Filter: l.filter, Cards: []string{l.cardID}, shownReads: shownReads{source: l.key()}, id: l.id})
			}
		}
	}
	reads, err := sourcesOf(ctx, tx, ids, lists)
	if err != nil {
		return nil, nil, err
	}
	pasted, err := pastedOf(ctx, tx, slices.Collect(maps.Keys(reads)))
	sources := map[string]shownSource{}
	for id, read := range reads {
		sources[id] = shownSource{read, pasted[id]}
	}
	return found, sources, err
}

// shownSource is what a question asks, with the names of the pasted lists that it reads.
type shownSource struct {
	questions.Source
	pasted []string
}

// pastedOf returns the names of the lists that questions read, also those of the questions that they read. The keys can also be those of
// other sources. A private list is never there: a question that others see does not read it, and nobody may learn that there is one.
func pastedOf(ctx context.Context, tx pgx.Tx, keys []string) (map[string][]string, error) {
	rows, _ := tx.Query(ctx, `
		WITH RECURSIVE part (question_id, id) AS (
			SELECT id, id FROM plotgres.questions WHERE id::text = ANY ($1)
			UNION
			SELECT part.question_id, b.source_question_id FROM part JOIN plotgres.builder_sources b ON b.question_id = part.id WHERE b.source_question_id IS NOT NULL)
		SELECT DISTINCT part.question_id::text, l.name
		FROM part JOIN plotgres.questions q ON q.id = part.id JOIN plotgres.question_lists u ON u.question_id = q.id
		JOIN plotgres.lists l ON l.connection_id = q.connection_id AND l.name = u.name AND NOT l.is_private
		ORDER BY 1, 2`, keys)
	var id, name string
	found := map[string][]string{}
	_, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error {
		found[id] = append(found[id], name)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find the pasted lists of a public link: %w", err)
	}
	return found, nil
}

// connectionShown adds a connection unless it is there.
func connectionShown(found *[]*shownConnection, on named) *shownConnection {
	for _, c := range *found {
		if c.Connection.ID == on.ID {
			return c
		}
	}
	added := &shownConnection{Connection: on, Tables: []shownTable{}, Cards: []shownCard{}, Lists: []shownList{}, Pasted: []pastedList{}}
	*found = append(*found, added)
	return added
}

// fill finds the tables of the cards of a connection.
func (s *Service) fill(r *http.Request, c *shownConnection, sources map[string]shownSource) error {
	return s.recheck.Read(r, s.db, access.Need{ConnectionID: c.Connection.ID, Level: access.View}, func(r *http.Request, level access.Level) error {
		var all []*shownReads
		for i := range c.Cards {
			all = append(all, &c.Cards[i].shownReads)
		}
		for i := range c.Lists {
			all = append(all, &c.Lists[i].shownReads)
		}
		own := map[string]questions.Source{}
		for _, shown := range all {
			own[shown.source] = sources[shown.source].Source
		}
		reads, err := questions.ReadsOf(r, s.tables, c.Connection.ID, own, dialogAge)
		if err != nil {
			return err
		}
		index, pasted := map[catalog.TableName]int{}, map[string]int{}
		for _, shown := range all {
			shown.Pasted = []int{}
			for _, name := range sources[shown.source].pasted {
				at, known := pasted[name]
				if !known {
					at = len(c.Pasted)
					pasted[name] = at
					list := pastedList{}
					if level.Allows(access.Explore) { // As in the lists themselves.
						list.Name = name
					}
					c.Pasted = append(c.Pasted, list)
				}
				shown.Pasted = append(shown.Pasted, at)
			}
			read := reads[shown.source]
			shown.Tables, shown.Doubt = []int{}, read.Doubt
			if level.Allows(access.SQL) {
				shown.Functions = read.Functions
			}
			for _, t := range read.Relations {
				name := catalog.TableName{Schema: t.Schema, Name: t.Name}
				at, known := index[name]
				if !known {
					at = len(c.Tables)
					index[name] = at
					table := shownTable{}
					// What the schema does not have can only be found by those who may write SQL.
					if level.Allows(access.SQL) || level.Allows(access.Explore) && !t.Unlisted {
						table = shownTable{t.Schema, t.Name, t.Kind}
					}
					c.Tables = append(c.Tables, table)
				}
				shown.Tables = append(shown.Tables, at)
			}
		}
		return nil
	})
}

// answerShown answers with what find returns, after it added the tables.
func (s *Service) answerShown(w http.ResponseWriter, r *http.Request, find func(ctx context.Context, tx pgx.Tx) ([]*shownConnection, map[string]shownSource, error)) {
	var (
		found   []*shownConnection
		sources map[string]shownSource
	)
	err := store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) {
		found, sources, err = find(r.Context(), tx)
		return err
	})
	answer := struct {
		Connections []*shownConnection `json:"connections"`
	}{[]*shownConnection{}}
	for _, c := range found {
		if err != nil {
			break
		}
		if err = s.fill(r, c, sources); errors.Is(err, access.ErrNotFound) {
			err = nil // The access to this one ended meanwhile.
			continue
		}
		answer.Connections = append(answer.Connections, c)
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("find the tables of a public link: %w", err))
		return
	}
	server.WriteJSON(w, http.StatusOK, answer)
}

// tablesOfDashboard says which tables a link of the user to the dashboard, or to one of its cards, makes public.
func (s *Service) tablesOfDashboard(w http.ResponseWriter, r *http.Request) {
	s.answerShown(w, r, func(ctx context.Context, tx pgx.Tx) ([]*shownConnection, map[string]shownSource, error) {
		id, err := access.PathID(r, "id")
		if err != nil {
			return nil, nil, err
		}
		user := server.CurrentUser(ctx)
		if err := library.RequireDashboard(ctx, tx, user, id); err != nil {
			return nil, nil, err
		}
		return cardsShown(ctx, tx, id, nil, user.ID, true)
	})
}

// tablesOfLink does so for a link that is there, for whoever sees it in a list.
func (s *Service) tablesOfLink(w http.ResponseWriter, r *http.Request) {
	s.answerShown(w, r, func(ctx context.Context, tx pgx.Tx) ([]*shownConnection, map[string]shownSource, error) {
		id, err := access.PathID(r, "id")
		if err != nil {
			return nil, nil, err
		}
		l, err := findOwn(ctx, tx, id, "")
		if err == nil { // It can be private to someone else since, or in the archive.
			err = library.RequireDashboard(ctx, tx, server.CurrentUser(ctx), l.Dashboard.ID)
		}
		if err != nil {
			return nil, nil, err
		}
		return cardsShown(ctx, tx, l.Dashboard.ID, l.CardID, l.CreatedBy.ID, l.ShowLists)
	})
}
