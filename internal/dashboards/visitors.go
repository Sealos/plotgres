package dashboards

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/versions"
)

// Visitors has what people without an account see of the dashboards that somebody showed to them. It is for a larger change of
// connections and of what people may do: what visitors see depends on the access of whoever made the link.
type Visitors struct {
	before map[string]*audience
	// makers has who made the links and the embed of each dashboard, and connections those of its cards.
	makers, connections map[string][]string
}

// FindVisitors looks before the change.
func FindVisitors(ctx context.Context, tx pgx.Tx) (*Visitors, error) {
	v := &Visitors{makers: map[string][]string{}, connections: map[string][]string{}}
	var (
		id                  string
		makers, connections []string
	)
	rows, _ := tx.Query(ctx, `
		SELECT dashboard_id::text, array_agg(DISTINCT created_by::text),
			ARRAY(SELECT DISTINCT q.connection_id::text FROM plotgres.cards c JOIN plotgres.questions q ON q.id = c.question_id WHERE c.dashboard_id = shown.dashboard_id)
		FROM (SELECT dashboard_id, created_by FROM plotgres.share_links UNION SELECT dashboard_id, created_by FROM plotgres.embeds) shown GROUP BY dashboard_id`)
	if _, err := pgx.ForEachRow(rows, []any{&id, &makers, &connections}, func() error {
		v.makers[id], v.connections[id] = slices.Clone(makers), slices.Clone(connections)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("find the dashboards that others see: %w", err)
	}
	var err error
	v.before, err = findAudiences(ctx, tx, slices.Collect(maps.Keys(v.makers)))
	return v, err
}

// Compare looks after the change. It returns what is different for the visitors of each dashboard, by its identifier.
func (v *Visitors) Compare(ctx context.Context, tx pgx.Tx) (map[string]versions.Effects, error) {
	after, err := findAudiences(ctx, tx, slices.Collect(maps.Keys(v.before)))
	if err != nil {
		return nil, err
	}
	found := map[string]versions.Effects{}
	for id, before := range v.before {
		if after[id] == nil {
			continue
		}
		if effects := compareCards(*before, *after[id]); len(effects.Ends)+len(effects.Outside) > 0 {
			found[id] = effects
		}
	}
	return found, nil
}

// About returns the dashboards with data of a connection, which can be empty, and those that one of these people showed to
// others, in the order of their names.
func (v *Visitors) About(connectionID string, people []string) []string {
	return slices.SortedFunc(func(yield func(string) bool) {
		for id := range v.before {
			isMaker := slices.ContainsFunc(v.makers[id], func(maker string) bool { return slices.Contains(people, maker) })
			if (isMaker || slices.Contains(v.connections[id], connectionID)) && !yield(id) {
				return
			}
		}
	}, byName(v.before))
}

// compareCards says how many cards visitors of a dashboard see less or more than before, and what they can choose there.
func compareCards(before, after audience) (effects versions.Effects) {
	type counts struct{ was, is int }
	links := map[counts]int{} // how many public links there are of each
	seen := maps.Clone(before.counts)
	maps.Copy(seen, after.counts)
	for v, count := range seen {
		// A link that does not work is not in these. It shows nothing then.
		if c := (counts{before.shown[v], after.shown[v]}); c.was != c.is {
			links[c] += count
		}
	}
	name := "The dashboard " + before.name
	for _, c := range slices.SortedFunc(maps.Keys(links), func(a, b counts) int { return (a.was-b.was)*10_000 + a.is - b.is }) {
		switch count := links[c]; {
		case c.is == 0:
			effects.Ends = append(effects.Ends, name+" has "+plural(count, "a public link that shows", "%d public links that show")+" nothing after this.")
		case c.was == 0:
			effects.Outside = append(effects.Outside, fmt.Sprintf("%s has %s nothing now, and %s after this.", name, plural(count, "a public link that shows", "%d public links that show"), cardCount(c.is)))
		default:
			effects.Outside = append(effects.Outside, fmt.Sprintf("%s has %s %s after this, and not %d as now.", name, plural(count, "a public link that shows", "%d public links that show"), cardCount(c.is), c.was))
		}
	}
	// A link that showed nothing before had no filters to compare with.
	works := func(v visit) bool { return before.shown[v] > 0 && after.shown[v] > 0 }
	if slices.ContainsFunc(slices.Collect(maps.Keys(seen)), works) {
		after.fixed = maps.Clone(after.fixed)
		maps.DeleteFunc(after.fixed, func(f seenFilter, _ bool) bool { return !works(f.visit) })
		effects.Outside = append(effects.Outside, compareChoices(before, after, lowerFirst(name))...)
	}
	switch was, is := before.embedCards, after.embedCards; {
	case was == is:
	case is == 0:
		effects.Ends = append(effects.Ends, "Another site shows "+lowerFirst(name)+". Its visitors see nothing after this.")
	case was == 0:
		effects.Outside = append(effects.Outside, fmt.Sprintf("Another site can show %s. Its visitors see nothing now, and %s after this.", lowerFirst(name), cardCount(is)))
	default:
		effects.Outside = append(effects.Outside, fmt.Sprintf("Another site shows %s. Its visitors see %s after this, and not %d as now.", lowerFirst(name), cardCount(is), was))
	}
	return effects
}

func cardCount(count int) string { return plural(count, "1 card", "%d cards") }
