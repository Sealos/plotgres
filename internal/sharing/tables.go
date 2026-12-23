package sharing

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/catalog"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// Everything here says which tables of a database people without an account can see something of. docs/adr/0028 has the
// reasons. What a link shows is decided where visitors get it: by access.ValidLink, by the levels of access for a visitor, and by
// library.MaySee. If a link shows something else than the questions of its cards, such as the choices of a filter, that belongs into
// linkedOn and cardsShown.

// place is a question on a dashboard that has public links.
type place struct {
	// Dashboard and Question are nil if the user may not know their names.
	Dashboard *named `json:"dashboard"`
	Question  *named `json:"question"`
	// Links is how many links show it.
	Links int `json:"links"`
	// Paused means that these links show it to nobody now, and that this can change without a new link.
	Paused bool `json:"paused"`
	// Doubt is why it can read more tables than those that name this place, or empty.
	Doubt catalog.Doubt `json:"doubt"`
	// Functions are the names behind a doubt, for those who may write SQL.
	Functions []string `json:"functions,omitempty"`
}

// publicTable is a table with the places that read it, by their index.
type publicTable struct {
	Schema string `json:"schema"`
	Name   string `json:"name"`
	Places []int  `json:"places"`
}

// linkedQuestion is a question on one dashboard, with the links of one person that lead to it.
type linkedQuestion struct {
	dashboard, question                 named
	dashboardFolder, dashboardOwner     string
	questionFolder, questionOwner       string
	dashboardArchived, questionArchived bool
	maker                               string
	works                               bool
	links                               int
}

// linkedOn returns the questions of a connection to which links lead that did not end.
func (s *Service) linkedOn(ctx context.Context, tx pgx.Tx, connectionID string) ([]linkedQuestion, error) {
	rows, _ := tx.Query(ctx, `
		SELECT d.id::text, d.name, q.id::text, q.name, `+library.FolderOf("d")+`, `+library.OwnerOf("d")+`::text, `+library.FolderOf("q")+`, `+library.OwnerOf("q")+`::text,
			d.archived_at IS NOT NULL, q.archived_at IS NOT NULL, u.id::text, `+access.ValidLink("$2::boolean")+` AS works, count(DISTINCT l.id)
		FROM plotgres.share_links l
		JOIN plotgres.users u ON u.id = l.created_by
		JOIN plotgres.dashboards d ON d.id = l.dashboard_id
		JOIN plotgres.cards c ON c.dashboard_id = d.id AND (l.card_id IS NULL OR c.id = l.card_id)
		JOIN plotgres.questions q ON q.id = c.question_id
		WHERE q.connection_id = $1 AND (l.expires_at IS NULL OR l.expires_at > now())
		GROUP BY d.id, q.id, u.id, works
		ORDER BY lower(d.name), d.id, lower(q.name), q.id, u.id`, connectionID, s.alwaysOn())
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (l linkedQuestion, err error) {
		return l, row.Scan(&l.dashboard.ID, &l.dashboard.Name, &l.question.ID, &l.question.Name, &l.dashboardFolder, &l.dashboardOwner, &l.questionFolder, &l.questionOwner,
			&l.dashboardArchived, &l.questionArchived, &l.maker, &l.works, &l.links)
	})
	if err != nil {
		return nil, fmt.Errorf("find the public questions of a connection: %w", err)
	}
	return found, nil
}

// visitorOf is a visitor with a link of this person, for access.On and access.All. Which link it is does not matter there.
func visitorOf(maker string) server.User { return server.User{ID: maker, Link: &server.Link{}} }

// placesOn returns where questions of a connection are public, as a user may know it, with the question of each. Links that are paused because
// something is private or in the archive are left out for those who cannot see that: it is not told anywhere that it exists.
func (s *Service) placesOn(ctx context.Context, tx pgx.Tx, user server.User, connectionID string) (places []place, ids []string, err error) {
	linked, err := s.linkedOn(ctx, tx, connectionID)
	if err != nil {
		return nil, nil, err
	}
	shows := map[string]bool{} // by maker
	for _, l := range linked {
		if _, known := shows[l.maker]; !known {
			level, err := access.On(ctx, tx, visitorOf(l.maker), connectionID)
			if err != nil {
				return nil, nil, err
			}
			shows[l.maker] = level.Allows(access.View)
		}
	}
	type key struct {
		dashboard, question string
		paused              bool
	}
	index := map[key]int{}
	for _, l := range linked {
		paused := s.isForbidden() || !l.works || !shows[l.maker] || l.questionArchived || !library.MaySee(visitorOf(l.maker), l.questionFolder, l.questionOwner)
		seesDashboard := !l.dashboardArchived && library.MaySee(user, l.dashboardFolder, l.dashboardOwner)
		seesQuestion := !l.questionArchived && library.MaySee(user, l.questionFolder, l.questionOwner)
		if paused && (!seesDashboard || !seesQuestion) {
			continue
		}
		k := key{l.dashboard.ID, l.question.ID, paused}
		at, known := index[k]
		if !known {
			at = len(places)
			index[k] = at
			p := place{Paused: paused}
			if seesDashboard {
				p.Dashboard = &l.dashboard
			}
			if seesQuestion {
				p.Question = &l.question
			}
			places, ids = append(places, p), append(ids, l.question.ID)
		}
		places[at].Links += l.links
	}
	return places, ids, nil
}

// tablesOfConnection answers with the tables that public links read, for whoever may explore the connection.
func (s *Service) tablesOfConnection(w http.ResponseWriter, r *http.Request) {
	answer := struct {
		Tables []publicTable `json:"tables"`
		Places []place       `json:"places"`
	}{[]publicTable{}, []place{}}
	id, err := access.PathID(r, "id")
	if err == nil {
		err = s.recheck.Read(r, s.db, access.Need{ConnectionID: id, Level: access.Explore}, func(r *http.Request, level access.Level) error {
			var (
				ids     []string
				sources map[string]questions.Source
			)
			err := store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) error {
				places, found, err := s.placesOn(r.Context(), tx, server.CurrentUser(r.Context()), id)
				if err != nil {
					return err
				}
				answer.Places, ids = append(answer.Places, places...), found
				sources, err = questions.FindSources(r.Context(), tx, ids)
				return err
			})
			if err != nil {
				return err
			}
			reads, err := questions.ReadsOf(r, s.tables, id, sources)
			if err != nil {
				return err
			}
			byName := map[catalog.Relation]*publicTable{}
			for i, question := range ids {
				p, read := &answer.Places[i], reads[question]
				if p.Doubt = read.Doubt; level.Allows(access.SQL) {
					p.Functions = read.Functions
				}
				for _, t := range read.Relations {
					if t.Unlisted {
						continue // The schema does not have it, so there is nothing to mark.
					}
					name := catalog.Relation{Schema: t.Schema, Name: t.Name}
					if byName[name] == nil {
						byName[name] = &publicTable{Schema: t.Schema, Name: t.Name}
					}
					byName[name].Places = append(byName[name].Places, i)
				}
			}
			for _, name := range slices.SortedFunc(maps.Keys(byName), compareRelations) {
				answer.Tables = append(answer.Tables, *byName[name])
			}
			return nil
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("find the public tables of a connection: %w", err))
		return
	}
	server.WriteJSON(w, http.StatusOK, answer)
}

func compareRelations(a, b catalog.Relation) int {
	return strings.Compare(a.Schema+"\x00"+a.Name, b.Schema+"\x00"+b.Name)
}

// shownConnection has the tables of one connection that become public with some cards.
type shownConnection struct {
	Connection named `json:"connection"`
	// Tables have no names if the user may not know them.
	Tables []shownTable `json:"tables"`
	Cards  []shownCard  `json:"cards"`
}

type shownTable struct {
	Schema string       `json:"schema,omitempty"`
	Name   string       `json:"name,omitempty"`
	Kind   catalog.Kind `json:"kind,omitempty"`
}

type shownCard struct {
	ID string `json:"id"`
	// Tables are indexes.
	Tables    []int         `json:"tables"`
	Doubt     catalog.Doubt `json:"doubt"`
	Functions []string      `json:"functions,omitempty"`

	question string
}

// cardsShown returns the cards that a link of maker shows, or would show, by connection. cardID is nil for the whole dashboard. What the
// user may not see is left out.
func cardsShown(ctx context.Context, tx pgx.Tx, dashboardID string, cardID *string, maker string) ([]*shownConnection, map[string]questions.Source, error) {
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
	_, err = pgx.ForEachRow(rows, []any{&card.ID, &card.question, &on.ID, &on.Name, &folder, &owner}, func() error {
		if !mine.Of(on.ID).Allows(access.View) || !public.Of(on.ID).Allows(access.View) || !library.MaySee(visitorOf(maker), folder, owner) {
			return nil
		}
		if len(found) == 0 || found[len(found)-1].Connection.ID != on.ID {
			found = append(found, &shownConnection{Connection: on, Tables: []shownTable{}})
		}
		last := found[len(found)-1]
		last.Cards, ids = append(last.Cards, card), append(ids, card.question)
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("find the cards of a public link: %w", err)
	}
	sources, err := questions.FindSources(ctx, tx, ids)
	return found, sources, err
}

// fill finds the tables of the cards of a connection.
func (s *Service) fill(r *http.Request, c *shownConnection, sources map[string]questions.Source) error {
	return s.recheck.Read(r, s.db, access.Need{ConnectionID: c.Connection.ID, Level: access.View}, func(r *http.Request, level access.Level) error {
		own := map[string]questions.Source{}
		for _, card := range c.Cards {
			own[card.question] = sources[card.question]
		}
		reads, err := questions.ReadsOf(r, s.tables, c.Connection.ID, own)
		if err != nil {
			return err
		}
		index := map[catalog.Relation]int{}
		for i := range c.Cards {
			card := &c.Cards[i]
			read := reads[card.question]
			card.Tables, card.Doubt = []int{}, read.Doubt
			if level.Allows(access.SQL) {
				card.Functions = read.Functions
			}
			for _, t := range read.Relations {
				name := catalog.Relation{Schema: t.Schema, Name: t.Name}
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
				card.Tables = append(card.Tables, at)
			}
		}
		return nil
	})
}

// answerShown answers with what find returns, after it added the tables.
func (s *Service) answerShown(w http.ResponseWriter, r *http.Request, find func(ctx context.Context, tx pgx.Tx) ([]*shownConnection, map[string]questions.Source, error)) {
	var (
		found   []*shownConnection
		sources map[string]questions.Source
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
	s.answerShown(w, r, func(ctx context.Context, tx pgx.Tx) ([]*shownConnection, map[string]questions.Source, error) {
		id, err := access.PathID(r, "id")
		if err != nil {
			return nil, nil, err
		}
		user := server.CurrentUser(ctx)
		if err := library.RequireDashboard(ctx, tx, user, id); err != nil {
			return nil, nil, err
		}
		return cardsShown(ctx, tx, id, nil, user.ID)
	})
}

// tablesOfLink does so for a link that is there, for whoever sees it in a list.
func (s *Service) tablesOfLink(w http.ResponseWriter, r *http.Request) {
	s.answerShown(w, r, func(ctx context.Context, tx pgx.Tx) ([]*shownConnection, map[string]questions.Source, error) {
		id, err := access.PathID(r, "id")
		if err != nil {
			return nil, nil, err
		}
		l, err := findOwn(ctx, tx, id, "")
		if err != nil {
			return nil, nil, err
		}
		return cardsShown(ctx, tx, l.Dashboard.ID, l.CardID, l.CreatedBy.ID)
	})
}
