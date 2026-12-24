package dashboards

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
)

// A signed filter keeps the customers of another site apart. An editor who changes what it acts on has that on the screen. An
// import brings what somebody did in another product, where the same name or identifier can act on something else now, and
// where nobody knows of the embed. So the signature ends with an import, unless the filter acts on the same as before for
// certain. The embed then shows nothing until somebody chooses the filters again.

// signedBoard is a dashboard with an embed, and its signed filters by their identifiers.
type signedBoard struct {
	name, folder, owner string
	filters             map[string]signedFilter
	cards               map[string]bool // all of them
}

type signedFilter struct {
	filter
	// acts says what the filter narrows, by the card, or by the filter whose list of values it narrows. Two texts are the same
	// only if it is certain that they mean the same.
	acts map[actingOn]string
	// questions has the ones that this is about.
	questions map[actingOn]string
}

// actingOn is a card, or a filter that has a list.
type actingOn struct{ card, list string }

// sqlOfQuestion is what decides which rows a question gives.
type sqlOfQuestion struct {
	connectionID, sql string
	template          parameters.Template
	isRead            bool
	declared          map[string]parameters.Parameter
}

// narrows writes the question so that only what it asks counts, and not what its parameters are called or how it is laid out. It
// says where the signed filter acts, and with which type.
func (q sqlOfQuestion) narrows(isSigned func(parameter string) bool) string {
	if !q.isRead {
		return q.connectionID + "\n" + q.sql
	}
	numbers := map[string]string{}
	shape := q.template.Shape(func(name string) string {
		if isSigned(name) {
			p := q.declared[name]
			return fmt.Sprintf("signed %s %t", p.Type, p.Multiple)
		}
		if numbers[name] == "" {
			numbers[name] = strconv.Itoa(len(numbers) + 1)
		}
		return numbers[name]
	})
	return q.connectionID + "\n" + shape
}

func findSQL(ctx context.Context, tx pgx.Tx, ids []string) (map[string]sqlOfQuestion, error) {
	found := map[string]sqlOfQuestion{}
	var (
		id      string
		q       sqlOfQuestion
		kind    questions.Kind
		sql     *string
		version int
	)
	rows, _ := tx.Query(ctx, "SELECT id::text, connection_id::text, kind, sql, query_version FROM plotgres.questions WHERE id = ANY ($1::uuid[])", ids)
	if _, err := pgx.ForEachRow(rows, []any{&id, &q.connectionID, &kind, &sql, &version}, func() error {
		next := sqlOfQuestion{connectionID: q.connectionID, declared: map[string]parameters.Parameter{}}
		if kind == questions.KindSQL && sql != nil {
			next.sql = *sql
			var err error
			next.template, err = parameters.Parse(*sql)
			next.isRead = err == nil
		} else { // It has no SQL to compare. Each change of what it asks counts.
			next.sql = "version " + strconv.Itoa(version)
		}
		found[id] = next
		return nil
	}); err != nil {
		return nil, fmt.Errorf("find the SQL of questions: %w", err)
	}
	var p parameters.Parameter
	rows, _ = tx.Query(ctx, "SELECT question_id::text, name, type, multiple FROM plotgres.question_parameters WHERE question_id = ANY ($1::uuid[])", ids)
	if _, err := pgx.ForEachRow(rows, []any{&id, &p.Name, &p.Type, &p.Multiple}, func() error {
		if q, ok := found[id]; ok {
			q.declared[p.Name] = p
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("find the parameters of questions: %w", err)
	}
	return found, nil
}

// findSigned returns those of the dashboards that have an embed with a signed filter.
func findSigned(ctx context.Context, tx pgx.Tx, dashboardIDs []string) (map[string]signedBoard, error) {
	found, signed := map[string]signedBoard{}, map[string][]string{}
	var (
		id, filterID string
		b            signedBoard
	)
	rows, _ := tx.Query(ctx, `
		SELECT d.id::text, d.name, `+library.FolderOf("d")+`, `+library.OwnerOf("d")+`::text, f.filter_id::text
		FROM plotgres.embed_filters f JOIN plotgres.embeds e ON e.id = f.embed_id JOIN plotgres.dashboards d ON d.id = e.dashboard_id
		WHERE d.id = ANY ($1::uuid[]) AND f.is_signed AND f.filter_id IS NOT NULL ORDER BY d.id, f.name`, dashboardIDs)
	if _, err := pgx.ForEachRow(rows, []any{&id, &b.name, &b.folder, &b.owner, &filterID}, func() error {
		found[id] = signedBoard{b.name, b.folder, b.owner, map[string]signedFilter{}, map[string]bool{}}
		signed[id] = append(signed[id], filterID)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("find signed filters: %w", err)
	}
	for id, board := range found {
		filters, err := findFilters(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		cards, err := findCards(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		mappings, err := findMappings(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		var asked []string
		for _, c := range cards {
			board.cards[c.ID] = true
			if c.QuestionID != nil {
				asked = append(asked, *c.QuestionID)
			}
		}
		for _, f := range filters {
			if f.Choices != nil && f.Choices.QuestionID != "" {
				asked = append(asked, f.Choices.QuestionID)
			}
		}
		all, err := findSQL(ctx, tx, asked)
		if err != nil {
			return nil, err
		}
		for _, filterID := range signed[id] {
			f, _ := withID(filters, filterID)
			s := signedFilter{f, map[actingOn]string{}, map[actingOn]string{}}
			for _, c := range cards {
				if c.QuestionID == nil || !slices.Contains(slices.Collect(maps.Values(mappings[c.ID])), filterID) {
					continue
				}
				on := actingOn{card: c.ID}
				s.questions[on] = *c.QuestionID
				s.acts[on] = all[*c.QuestionID].narrows(func(parameter string) bool { return mappings[c.ID][parameter] == filterID })
			}
			for _, other := range filters {
				if other.Choices == nil {
					continue
				}
				targets := map[string]bool{}
				for _, d := range other.Choices.DependsOn {
					if d.On == f.Name {
						targets[d.Target] = true
					}
				}
				if len(targets) == 0 {
					continue
				}
				on, list := actingOn{list: other.ID}, other.Choices
				if list.From == parameters.FromQuestion {
					s.questions[on] = list.QuestionID
					s.acts[on] = all[list.QuestionID].narrows(func(parameter string) bool { return targets[parameter] })
				} else {
					s.acts[on] = strings.Join(append([]string{list.ConnectionID, list.Schema, list.Table}, slices.Sorted(maps.Keys(targets))...), "\n")
				}
			}
			board.filters[filterID] = s
		}
	}
	return found, nil
}

// isSame reports whether a filter narrows the same as before for certain: with the same type, on each card and in each list
// that is still there, and on one card at least. New cards are up to the reader, see signatures.added. Otherwise, about has the
// questions that this is about.
func (f signedFilter) isSame(now signedFilter, cards map[string]bool) (same bool, about []string) {
	if f.Type != now.Type || f.Multiple != now.Multiple {
		return false, slices.Collect(maps.Values(f.questions))
	}
	if maps.Equal(f.acts, now.acts) {
		return true, nil
	}
	isLeft := false
	for on, before := range f.acts {
		after, acts := now.acts[on]
		switch {
		case !acts && !cards[on.card]: // The card is gone, or nobody gets the list any more.
		case after != before:
			about = append(about, f.questions[on])
		case on.card != "":
			isLeft = true
		}
	}
	return isLeft && len(about) == 0, about
}

// signatures is what became of the signed filters of dashboards.
type signatures struct {
	before map[string]signedBoard
	// ended has those whose signature ended, by dashboard, with the questions that this is about.
	ended map[string]map[string][]string
	// added counts the cards on which the others act now and did not before, by dashboard and filter.
	added map[string]map[string]int
}

// settleSigned ends the signatures that are not certain any more after a change that nobody had on the screen.
func settleSigned(ctx context.Context, tx pgx.Tx, before map[string]signedBoard) (signatures, error) {
	s := signatures{before, map[string]map[string][]string{}, map[string]map[string]int{}}
	after, err := findSigned(ctx, tx, slices.Collect(maps.Keys(before)))
	if err != nil {
		return s, err
	}
	for id, board := range before {
		for filterID, f := range board.filters {
			now, isThere := after[id].filters[filterID]
			if !isThere {
				continue // It was deleted, which ends it too.
			}
			if same, about := f.isSame(now, after[id].cards); !same {
				if s.ended[id] == nil {
					s.ended[id] = map[string][]string{}
				}
				s.ended[id][filterID] = about
				if _, err := tx.Exec(ctx, "UPDATE plotgres.embed_filters SET filter_id = NULL WHERE is_signed AND filter_id = $1", filterID); err != nil {
					return s, fmt.Errorf("end the signature of a filter: %w", err)
				}
				continue
			}
			for on := range now.acts {
				if _, known := f.acts[on]; on.card != "" && !known {
					if s.added[id] == nil {
						s.added[id] = map[string]int{}
					}
					s.added[id][filterID]++
				}
			}
		}
	}
	return s, nil
}

const chooseAgain = " That stays so until somebody chooses the filters there again."

// setUp is about an embed that does not work now.
func setUp(dashboard string) string {
	return "Another site is set up to show " + dashboard + ", and shows nothing at the moment."
}

// doubt says that an embed ends because its signed filters may act on something else.
func doubt(dashboard string, shows bool, titles []string) string {
	why := "because the signed filter " + strings.Join(titles, " and the signed filter ") + " may act on something else now."
	if shows {
		return "Another site shows " + dashboard + ". Its visitors see nothing after this, " + why + chooseAgain
	}
	return setUp(dashboard) + " It can show nothing after this either, " + why + chooseAgain
}

// ofQuestion says it for a question whose change is the reason.
func (s signatures) ofQuestion(questionID string, dashboardIDs []string, showed map[string]*audience, mayKnow func(signedBoard) bool) (said []string) {
	for _, id := range dashboardIDs {
		board, titles := s.before[id], []string{}
		for filterID, about := range s.ended[id] {
			if slices.Contains(about, questionID) {
				titles = append(titles, board.filters[filterID].title())
			}
		}
		if len(titles) == 0 || !mayKnow(board) {
			continue
		}
		slices.Sort(titles)
		said = append(said, doubt("the dashboard "+board.name, showed[id] != nil && showed[id].embedShows, titles))
	}
	return said
}
