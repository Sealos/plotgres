package dashboards

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/versions"
)

// WatchVisitors looks at what people without an account see before a change of a connection or of what some people may do, and
// returns what says afterwards how that is different. It is about the dashboards with data of the connection, which can be empty,
// and about those that these people showed to others: what visitors see depends on the access of whoever made the link.
func WatchVisitors(ctx context.Context, tx pgx.Tx, connectionID string, makerIDs []string) (versions.Watch, error) {
	rows, _ := tx.Query(ctx, `
		SELECT shown.dashboard_id::text FROM (SELECT dashboard_id, created_by FROM plotgres.share_links UNION SELECT dashboard_id, created_by FROM plotgres.embeds) shown
		WHERE shown.created_by = ANY ($2::uuid[])
			OR EXISTS (SELECT FROM plotgres.cards c JOIN plotgres.questions q ON q.id = c.question_id WHERE c.dashboard_id = shown.dashboard_id AND q.connection_id = nullif($1, '')::uuid)
		GROUP BY 1`, connectionID, makerIDs)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("find the dashboards that others see: %w", err)
	}
	before, err := findAudiences(ctx, tx, ids)
	return func(ctx context.Context, tx pgx.Tx) (effects versions.Effects, err error) {
		after, err := findAudiences(ctx, tx, ids)
		if err != nil {
			return effects, err
		}
		for _, id := range slices.SortedFunc(maps.Keys(before), byName(before)) {
			if after[id] != nil {
				compareCards(*before[id], *after[id], &effects)
			}
		}
		return effects, nil
	}, err
}

// compareCards says how many cards visitors of a dashboard see less or more than before.
func compareCards(before, after audience, effects *versions.Effects) {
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
	switch was, is := before.embedCards, after.embedCards; {
	case was == is:
	case is == 0:
		effects.Ends = append(effects.Ends, "Another site shows "+lowerFirst(name)+". Its visitors see nothing after this.")
	case was == 0:
		effects.Outside = append(effects.Outside, fmt.Sprintf("Another site can show %s. Its visitors see nothing now, and %s after this.", lowerFirst(name), cardCount(is)))
	default:
		effects.Outside = append(effects.Outside, fmt.Sprintf("Another site shows %s. Its visitors see %s after this, and not %d as now.", lowerFirst(name), cardCount(is), was))
	}
}

func cardCount(count int) string { return plural(count, "1 card", "%d cards") }
