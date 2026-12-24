package dashboards

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
)

// acts has on what a filter acts: the parameters of questions. Not the cards, because a card that was removed and added again
// is another one.
type acts map[[2]string]bool

func (a acts) overlap(other acts) bool {
	for on := range a {
		if other[on] {
			return true
		}
	}
	return false
}

// findActs returns on what each filter of a dashboard acts, by its identifier.
func findActs(ctx context.Context, tx pgx.Tx, dashboardID string) (map[string]acts, error) {
	cards, err := findCards(ctx, tx, dashboardID)
	if err != nil {
		return nil, err
	}
	mappings, err := findMappings(ctx, tx, dashboardID)
	found := map[string]acts{}
	for _, c := range cards {
		for parameter, filterID := range mappings[c.ID] {
			if found[filterID] == nil {
				found[filterID] = acts{}
			}
			found[filterID][[2]string{textOf(c.QuestionID), parameter}] = true
		}
	}
	return found, err
}

// keepIdentity gives filters that come from somewhere else the identifiers of those that they already are here. known has the
// identifiers of those that are certain, by their names now. Otherwise the name decides, and for one with a new name on what
// it acts, if that leaves only one of the same type.
func keepIdentity(next, before []filter, known map[string]string, actNow, actBefore map[string]acts) {
	taken := map[string]bool{}
	take := func(f *filter, id string) { f.ID, taken[id] = id, true }
	for i := range next {
		next[i].ID = ""
		if id := known[next[i].Name]; id != "" && !taken[id] {
			if _, ok := withID(before, id); ok {
				take(&next[i], id)
			}
		}
	}
	named := func(isSame func(f, old filter) bool) {
		for i := range next {
			at := slices.IndexFunc(before, func(old filter) bool { return old.Name == next[i].Name && !taken[old.ID] })
			if next[i].ID == "" && at >= 0 && isSame(next[i], before[at]) {
				take(&next[i], before[at].ID)
			}
		}
	}
	named(func(f, old filter) bool { return actNow[f.Name].overlap(actBefore[old.ID]) })
	partners := func(f filter) (ids []string) {
		for _, old := range before {
			if !taken[old.ID] && old.Type == f.Type && actNow[f.Name].overlap(actBefore[old.ID]) {
				ids = append(ids, old.ID)
			}
		}
		return ids
	}
	certain := map[int]string{}
	for i, f := range next {
		if f.ID != "" {
			continue
		}
		mine := partners(f)
		isOnly := len(mine) == 1 && !slices.ContainsFunc(next, func(other filter) bool {
			return other.ID == "" && other.Name != f.Name && slices.Contains(partners(other), mine[0])
		})
		if isOnly {
			certain[i] = mine[0]
		}
	}
	for i, id := range certain {
		take(&next[i], id)
	}
	named(func(filter, filter) bool { return true })
}
