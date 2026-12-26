package dashboards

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
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/versions"
)

// What a restore or an import ends is found by looking before and after it, in its own transaction. So whatever takes something along,
// a foreign key or a rule for the last card, is noticed here without being repeated.

// audience is what people without an account have of a dashboard.
type audience struct {
	name string
	// links has the public links that work, by who made them and for which card, and whether they show something. They count
	// while public links are turned off too, because they work again afterwards.
	links map[visit]bool
	// counts has how many links there are of each kind.
	counts map[visit]int
	// fixed has the filters that visitors of each kind of link see, and whether they cannot change them.
	fixed map[seenFilter]bool
	// blocked are the cards that show nothing to such visitors, because they need a value that nobody can choose there.
	blocked map[string]bool
	// embedded is whether another site can show the dashboard, and embedShows whether its visitors see something.
	embedded, embedShows bool
	// shown has how many cards visitors of each kind of link see, and embedCards how many those of another site do.
	shown      map[visit]int
	embedCards int
}

type visit struct {
	maker, card string
	showLists   bool
}

// seenFilter is a filter by its identifier, because its name can change.
type seenFilter struct {
	visit
	filterID string
}

// findAudiences returns those of dashboards that have a public link or an embed, and are neither private nor in the archive.
func findAudiences(ctx context.Context, tx pgx.Tx, dashboardIDs []string) (map[string]*audience, error) {
	found := map[string]*audience{}
	var id, name string
	rows, _ := tx.Query(ctx, `
		SELECT d.id::text, d.name FROM plotgres.dashboards d WHERE d.id = ANY ($1::uuid[]) AND `+access.Shared("d")+`
			AND (EXISTS (SELECT FROM plotgres.share_links l WHERE l.dashboard_id = d.id) OR EXISTS (SELECT FROM plotgres.embeds e WHERE e.dashboard_id = d.id))`, dashboardIDs)
	if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error {
		found[id] = &audience{name: name, links: map[visit]bool{}, counts: map[visit]int{}, fixed: map[seenFilter]bool{}, blocked: map[string]bool{}, shown: map[visit]int{}}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("find who sees dashboards from outside: %w", err)
	}
	look := func(dashboardID, maker string, card *string, link server.Link) (VisitorView, bool, error) {
		view, err := OpenForVisitor(server.WithVisitor(ctx, server.User{ID: maker}, link), tx, dashboardID, card)
		if errors.Is(err, access.ErrLinkGone) || errors.Is(err, access.ErrNotFound) {
			return view, false, nil
		}
		return view, err == nil, err
	}
	for id, a := range found {
		rows, _ := tx.Query(ctx, `
			SELECT l.created_by::text, coalesce(l.card_id::text, ''), l.show_lists, count(*) FROM plotgres.share_links l JOIN plotgres.users u ON u.id = l.created_by
			WHERE l.dashboard_id = $1 AND `+access.ValidLink("true")+` GROUP BY 1, 2, 3`, id)
		var (
			found visit
			count int
		)
		_, err := pgx.ForEachRow(rows, []any{&found.maker, &found.card, &found.showLists, &count}, func() error { a.counts[found] = count; return nil })
		if err != nil {
			return nil, fmt.Errorf("find the public links of a dashboard: %w", err)
		}
		blocked := map[string][]BlockedCard{} // by the maker of a link
		filters, err := findFilters(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		for v := range a.counts {
			var card *string
			if v.card != "" {
				card = &v.card
			}
			view, shows, err := look(id, v.maker, card, server.Link{ShowLists: v.showLists})
			if err != nil {
				return nil, err
			}
			if a.links[v] = shows; !shows {
				continue
			}
			a.shown[v] = len(view.Cards)
			for _, f := range view.Filters {
				if at := slices.IndexFunc(filters, func(other filter) bool { return other.Name == f.Name }); at >= 0 {
					a.fixed[seenFilter{v, filters[at].ID}] = f.Fixed
				}
			}
			if _, known := blocked[v.maker]; !known {
				if _, blocked[v.maker], err = FixedForVisitors(ctx, tx, server.User{ID: v.maker}, id); err != nil {
					return nil, err
				}
			}
			for _, b := range blocked[v.maker] {
				if (v.card == "" || v.card == b.CardID) && (!v.showLists || b.WithLists) {
					a.blocked[b.CardID] = true
				}
			}
		}
		var (
			maker    string
			works    bool
			isSigned []string
		)
		err = tx.QueryRow(ctx, `
			SELECT u.id::text, `+access.ValidEmbed("true")+`, ARRAY(SELECT f.filter_id::text FROM plotgres.embed_filters f WHERE f.embed_id = e.id AND f.is_signed AND f.filter_id IS NOT NULL)
			FROM plotgres.embeds e JOIN plotgres.users u ON u.id = e.created_by WHERE e.dashboard_id = $1`, id).Scan(&maker, &works, &isSigned)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("find the embed of a dashboard: %w", err)
		}
		a.embedded = works
		if works {
			signed := &server.Signed{Values: map[string][]string{}}
			for _, filterID := range isSigned {
				signed.Values[filterID] = nil // Which value it has does not matter for what is shown.
			}
			view, shows, err := look(id, maker, nil, server.Link{Signed: signed})
			if err != nil {
				return nil, err
			}
			a.embedShows, a.embedCards = shows, len(view.Cards)
		}
	}
	return found, nil
}

func byName(of map[string]*audience) func(a, b string) int {
	return func(a, b string) int { return strings.Compare(of[a].name+a, of[b].name+b) }
}

// compareAudiences says what becomes of the public links and embeds of dashboards. nameOf is how to call one.
func compareAudiences(before, after map[string]*audience, words versions.Wording, nameOf func(audience) string) (effects versions.Effects) {
	for _, id := range slices.SortedFunc(maps.Keys(before), byName(before)) {
		old, now := before[id], after[id]
		if now == nil {
			continue
		}
		name, isPublic, empty := nameOf(*old), false, 0
		for v, shows := range now.links {
			isPublic = isPublic || shows
			if old.links[v] && !shows {
				empty += now.counts[v]
			}
		}
		if isPublic {
			effects.Outside = append(effects.Outside, name+" has a public link. Everybody who has it sees "+words.Shown+", except what may not be shown to visitors.")
		}
		if isPublic {
			effects.Outside = append(effects.Outside, compareChoices(*old, *now, lowerFirst(name))...)
		}
		if empty > 0 {
			effects.Ends = append(effects.Ends, name+" has "+plural(empty, "a public link that shows", "%d public links that show")+" nothing after this, because none of its data may be shown there.")
		}
		switch {
		case now.embedShows:
			effects.Outside = append(effects.Outside, "Another site shows "+lowerFirst(name)+". Its visitors see "+words.Shown+", without the cards on which a signed filter does not act.")
		case old.embedShows && now.embedded: // Otherwise a signed filter went, see endings.
			effects.Ends = append(effects.Ends, "Another site shows "+lowerFirst(name)+". Its visitors see nothing after this, because no card is left that may be shown to them and on which the signed filters act.")
		}
	}
	return effects
}

// compareChoices says what visitors of public links can choose less or more than before. The names of filters are not there,
// because whoever reads this may not know of all of them.
func compareChoices(before, after audience, dashboard string) (said []string) {
	// Links that show lists and others can be about the same filter.
	fixed, free, blocked := map[string]bool{}, map[string]bool{}, 0
	for seen, isFixed := range after.fixed {
		wasFixed := before.fixed[seen]
		if isFixed && !wasFixed {
			fixed[seen.filterID] = true
		}
		if !isFixed && wasFixed {
			free[seen.filterID] = true
		}
	}
	for id := range after.blocked {
		if !before.blocked[id] {
			blocked++
		}
	}
	if len(fixed) > 0 {
		said = append(said, fmt.Sprintf("Visitors with a public link to %s cannot change %s after this, because the link does not show which values are allowed.", dashboard, plural(len(fixed), "1 filter", "%d filters")))
	}
	if len(free) > 0 {
		said = append(said, fmt.Sprintf("Visitors with a public link to %s can change %s after this that they cannot change now.", dashboard, plural(len(free), "1 filter", "%d filters")))
	}
	if blocked > 0 {
		said = append(said, fmt.Sprintf("Visitors with a public link to %s see no data on %s after this, because a value is needed that they cannot choose.", dashboard, plural(blocked, "1 card", "%d cards")))
	}
	return said
}

func lowerFirst(text string) string { return strings.ToLower(text[:1]) + text[1:] }

// uses is what else stands on the filters and cards of a dashboard.
type uses struct {
	content content
	// cardLinks counts the public links to one card, by card, also those that do not work at the moment.
	cardLinks map[string]int
	// tableLinks counts the questions whose tables link here and set a filter, by filter.
	tableLinks map[string]int
	// clicks counts the other dashboards on which a click leads here and sets a filter, by filter.
	clicks map[string]int
	// embedFilters are those that an embed names, also while it does not work, and whether they are signed.
	embedFilters map[string]bool
	reports      []reportUse
	audience     map[string]*audience
	// ended has the signed filters whose signature ended with the change, and added counts the new cards on which others act.
	ended map[string][]string
	added map[string]int
}

// reportUse is a report that sets filters. trouble is why it cannot run with them, and filterID which one it is about, if it is about one.
type reportUse struct {
	id, name string
	owner    server.User
	values   map[string]parameters.Value // by filter
	filterID string
	trouble  string
}

// mayKnow is SQL for whether a user, whose identifier is $2, may know that a question or a dashboard exists: nobody learns of a
// private one of somebody else. $3 is whether they are an administrator.
func mayKnow(alias string) string {
	return library.MaySeeSQL(alias, "$2", "$3")
}

func isAdministrator(user server.User) bool { return user.Role == server.RoleAdministrator }

// The audience is left out, because Watch reads that of many dashboards at once.
func findUses(ctx context.Context, tx pgx.Tx, user server.User, id string) (u uses, err error) {
	if u.content, err = contentOf(ctx, tx, id); err != nil {
		return u, err
	}
	for _, counted := range []struct {
		into *map[string]int
		sql  string
		args []any
	}{
		{&u.cardLinks, "SELECT card_id::text, count(*) FROM plotgres.share_links WHERE dashboard_id = $1 AND card_id IS NOT NULL AND (expires_at IS NULL OR expires_at > now()) GROUP BY card_id", []any{id}},
		{&u.tableLinks, `SELECT l.filter_id::text, count(DISTINCT l.question_id) FROM plotgres.visualization_column_filters l
			JOIN plotgres.dashboard_filters f ON f.id = l.filter_id JOIN plotgres.questions q ON q.id = l.question_id
			WHERE f.dashboard_id = $1 AND ` + mayKnow("q") + ` GROUP BY l.filter_id`, []any{id, user.ID, isAdministrator(user)}},
		{&u.clicks, `SELECT v.filter_id::text, count(DISTINCT d.id) FROM plotgres.card_click_values v
			JOIN plotgres.dashboard_filters f ON f.id = v.filter_id JOIN plotgres.cards c ON c.id = v.card_id JOIN plotgres.dashboards d ON d.id = c.dashboard_id
			WHERE f.dashboard_id = $1 AND d.id <> $1 AND ` + mayKnow("d") + ` GROUP BY v.filter_id`, []any{id, user.ID, isAdministrator(user)}},
	} {
		*counted.into = map[string]int{}
		var (
			key   string
			count int
		)
		rows, _ := tx.Query(ctx, counted.sql, counted.args...)
		if _, err := pgx.ForEachRow(rows, []any{&key, &count}, func() error { (*counted.into)[key] = count; return nil }); err != nil {
			return u, fmt.Errorf("find what stands on a dashboard: %w", err)
		}
	}
	u.embedFilters = map[string]bool{}
	var (
		filterID string
		isSigned bool
	)
	rows, _ := tx.Query(ctx, `
		SELECT f.filter_id::text, f.is_signed FROM plotgres.embed_filters f JOIN plotgres.embeds e ON e.id = f.embed_id
		WHERE e.dashboard_id = $1 AND f.filter_id IS NOT NULL`, id)
	if _, err := pgx.ForEachRow(rows, []any{&filterID, &isSigned}, func() error { u.embedFilters[filterID] = isSigned; return nil }); err != nil {
		return u, fmt.Errorf("find the filters of an embed: %w", err)
	}
	u.reports, err = findReports(ctx, tx, user, id)
	return u, err
}

func findUsesWithAudience(ctx context.Context, tx pgx.Tx, user server.User, id string) (uses, error) {
	u, err := findUses(ctx, tx, user, id)
	if err == nil {
		u.audience, err = findAudiences(ctx, tx, []string{id})
	}
	return u, err
}

// findReports returns the reports of a dashboard that a user may know of, which are their own, or all for an administrator, and
// what keeps them from running. The rules are those of the package reports, which looks at the dashboard as the owner of the report
// sees it.
func findReports(ctx context.Context, tx pgx.Tx, user server.User, dashboardID string) ([]reportUse, error) {
	rows, _ := tx.Query(ctx, `
		SELECT r.schedule_id::text, r.name, u.id::text, u.role, coalesce(f.filter_id::text, ''), array_remove(array_agg(f.value ORDER BY f.position), NULL)
		FROM plotgres.reports r JOIN plotgres.schedules s ON s.id = r.schedule_id JOIN plotgres.users u ON u.id = s.owner_id
		LEFT JOIN plotgres.report_filters f ON f.report_id = r.schedule_id
		WHERE r.dashboard_id = $1 AND (u.id = $2 OR $3) GROUP BY r.schedule_id, r.name, u.id, u.role, f.filter_id ORDER BY lower(r.name), r.schedule_id, f.filter_id`, dashboardID, user.ID, isAdministrator(user))
	var (
		found    []reportUse
		next     reportUse
		filterID string
		value    []string
	)
	_, err := pgx.ForEachRow(rows, []any{&next.id, &next.name, &next.owner.ID, &next.owner.Role, &filterID, &value}, func() error {
		if len(found) == 0 || found[len(found)-1].id != next.id {
			next.values = map[string]parameters.Value{}
			found = append(found, next)
		}
		if filterID != "" {
			found[len(found)-1].values[filterID] = slices.Clone(value)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find the reports of a dashboard: %w", err)
	}
	seen := map[string]Shown{}
	for i := range found {
		use := &found[i]
		shown, ok := seen[use.owner.ID]
		if !ok {
			if shown, err = Show(ctx, tx, use.owner, dashboardID); err != nil && !errors.Is(err, access.ErrNotFound) {
				return nil, err
			}
			seen[use.owner.ID] = shown
		}
		for _, filterID := range slices.Sorted(maps.Keys(use.values)) {
			at := slices.IndexFunc(shown.Filters, func(f ShownFilter) bool { return f.ID == filterID })
			switch {
			case at < 0:
				use.filterID, use.trouble = filterID, "acts on no card that its owner can see after this"
			case shown.Filters[at].Check(use.values[filterID]) != nil:
				use.filterID, use.trouble = filterID, "does not take its value after this"
			default:
				continue
			}
			break
		}
		if use.trouble == "" {
			if use.trouble, err = nothingToSend(ctx, tx, shown); err != nil {
				return nil, err
			}
		}
	}
	return found, nil
}

// nothingToSend is why a report of a dashboard would have no card, or empty, as in reports.nothingLeft. If there are questions
// and none of them can be sent, neither are the texts.
func nothingToSend(ctx context.Context, tx pgx.Tx, shown Shown) (string, error) {
	const trouble = "no card is left that it can send"
	if len(shown.Cards) == 0 {
		return trouble, nil
	}
	hasQuestions, connections := false, []string{}
	for _, c := range shown.Cards {
		hasQuestions = hasQuestions || c.Hidden || c.Deleted || c.Archived || c.Question != nil
		if c.Question != nil {
			connections = append(connections, c.Question.Connection.ID)
		}
	}
	if !hasQuestions {
		return "", nil
	}
	var allowed bool
	err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM plotgres.connections WHERE id = ANY ($1::uuid[]) AND NOT expose_user_identity AND NOT forbid_stored_results)", connections).Scan(&allowed)
	if err != nil {
		return "", fmt.Errorf("find what a report can send: %w", err)
	}
	if allowed {
		return "", nil
	}
	return trouble, nil
}

// endings says what a change of a dashboard ends, in words for people. now is the dashboard before it, as the person sees it.
// What they may not know of has no name in the sentences. again is nil if the change is no restore.
func endings(now body, before, after uses, words versions.Wording, again *restoring) versions.Effects {
	effects := versions.Effects{}
	end := func(format string, args ...any) { effects.Ends = append(effects.Ends, fmt.Sprintf(format, args...)) }

	var cards []string
	// Those without a name, by why they have none.
	nameless := map[cardStatus]struct{ cards, links int }{}
	gone := 0
	for _, c := range now.Cards {
		if slices.ContainsFunc(after.content.Cards, func(other keptCard) bool { return other.ID == c.ID }) {
			continue
		}
		gone++
		links := before.cardLinks[c.ID]
		if c.Status != statusReady {
			count := nameless[c.Status]
			nameless[c.Status] = struct{ cards, links int }{count.cards + 1, count.links + links}
			continue
		}
		name := nameOfText(c)
		cards = append(cards, name)
		if links > 0 {
			end("%s to the card %s %s, because %s does not have that card. %s, even if the card comes back.",
				plural(links, "The public link", "The %d public links"), name, plural(links, "ends", "end"), words.Version, plural(links, "Its address does not work again", "Their addresses do not work again"))
		}
	}
	for _, why := range []struct {
		status  cardStatus
		of, all string
	}{
		{statusNoAccess, "whose question you cannot see", "whose questions you cannot see"},
		{statusQuestionArchived, "whose question is in the archive", "whose questions are in the archive"},
		{statusQuestionDeleted, "whose question was deleted", "whose questions were deleted"},
	} {
		count := nameless[why.status]
		if count.cards > 0 {
			cards = append(cards, plural(count.cards, "one "+why.of, "%d "+why.all))
		}
		if count.links > 0 {
			end("%s to cards %s %s, because %s does not have those cards. %s, even if the cards come back.", plural(count.links, "A public link", "%d public links"),
				why.all, plural(count.links, "ends", "end"), words.Version, plural(count.links, "Its address does not work again", "Their addresses do not work again"))
		}
	}
	if gone > 0 {
		end("%s: %s.", plural(gone, "This card is removed", "These cards are removed"), strings.Join(cards, ", "))
	}
	for _, t := range before.content.Tabs {
		if !slices.ContainsFunc(after.content.Tabs, func(other tab) bool { return other.ID == t.ID }) {
			end("The tab %s is removed.", t.Name)
		}
	}

	secretFilters, tables := 0, []string{}
	nameOf := func(filterID string) string {
		if at := slices.IndexFunc(now.Filters, func(f filterBody) bool { return f.ID == filterID }); at >= 0 {
			return "the filter " + now.Filters[at].title()
		}
		return "a filter that you cannot see"
	}
	for _, f := range before.content.Filters {
		isKnown := slices.ContainsFunc(now.Filters, func(known filterBody) bool { return known.ID == f.ID })
		next, stays := withID(after.content.Filters, f.ID)
		// No value of a row is a period.
		if links := before.tableLinks[f.ID]; links > 0 && (!stays || f.Type != parameters.Period && next.Type == parameters.Period) {
			tables = append(tables, fmt.Sprintf("%s %s. That does not work after this, until someone chooses another filter.", plural(links, "The table of 1 question links here and sets", "The tables of %d questions link here and set"), nameOf(f.ID)))
		}
		if count := before.clicks[f.ID]; count > 0 && !stays {
			tables = append(tables, fmt.Sprintf("%s %s. That does not work after this, until someone chooses another filter.", plural(count, "A click on 1 other dashboard leads here and sets", "Clicks on %d other dashboards lead here and set"), nameOf(f.ID)))
		}
		switch {
		case stays && isKnown && again.hides(f.ID):
			// The version has it, so it was not removed.
			again.leave("What the filter %s was, because it acted only on cards that you cannot see, or whose question was deleted.", f.title())
		case stays:
			continue
		case !isKnown:
			secretFilters++
		case again.hides(f.ID):
			end("The filter %s is removed, because no card is left on which it acts: the cards of the earlier version do not come back, and the present ones are removed.", f.title())
		default:
			end("The filter %s is removed, because %s does not have it.", f.title(), words.Version)
		}
	}
	if secretFilters > 0 {
		end("%s, because no card is left on which %s.", plural(secretFilters, "A filter that you cannot see is removed", "%d filters that you cannot see are removed"), plural(secretFilters, "it acts", "they act"))
	}
	effects.Ends = append(effects.Ends, tables...)
	for _, use := range before.reports {
		at := slices.IndexFunc(after.reports, func(other reportUse) bool { return other.id == use.id })
		if at < 0 {
			continue // Somebody deleted it meanwhile.
		}
		later := after.reports[at]
		if use.trouble != "" || later.trouble == "" {
			continue
		}
		why := later.trouble
		if later.filterID != "" {
			why = nameOf(later.filterID) + " " + why
		}
		end("The report %s stops, because %s.", use.name, why)
	}
	var open, doubtful []string
	losesSigned := false
	for _, f := range before.content.Filters {
		isSigned, isNamed := before.embedFilters[f.ID]
		if _, stays := after.embedFilters[f.ID]; !isNamed || stays {
			continue
		}
		if _, isDoubtful := after.ended[f.ID]; isDoubtful {
			doubtful = append(doubtful, f.title())
			continue
		}
		losesSigned = losesSigned || isSigned
		if !isSigned && !slices.Contains(open, nameOf(f.ID)) {
			open = append(open, nameOf(f.ID))
		}
	}
	const chosen = " That stays so until someone chooses the filters there again, even if the filter comes back."
	shows := slices.ContainsFunc(slices.Collect(maps.Values(before.audience)), func(a *audience) bool { return a.embedShows })
	switch {
	case losesSigned && shows:
		end("Another site shows this dashboard. Its visitors see nothing after this, because a signed filter is removed." + chosen)
	case losesSigned:
		end("%s It can show nothing after this either, because a signed filter is removed."+chosen, setUp("this dashboard"))
	case len(doubtful) > 0:
		effects.Ends = append(effects.Ends, doubt("this dashboard", shows, doubtful))
	case len(open) > 0:
		end("Visitors of another site cannot change %s after this."+chosen, strings.Join(open, " and "))
	}
	outside := compareAudiences(before.audience, after.audience, words, func(audience) string { return "This dashboard" })
	effects.Ends, effects.Outside = append(effects.Ends, outside.Ends...), outside.Outside
	works := slices.ContainsFunc(slices.Collect(maps.Values(after.audience)), func(a *audience) bool { return a.embedShows })
	for _, f := range before.content.Filters {
		count := after.added[f.ID]
		if count == 0 {
			continue
		}
		start, end := "", "."
		if !works { // It can work again later, for example once whoever saved it is active again.
			start, end = setUp("this dashboard")+" ", " once it works again."
		}
		effects.Outside = append(effects.Outside, fmt.Sprintf("%sThe signed filter %s acts on %s. Look at what it narrows there, because visitors of the other site see %s%s",
			start, f.title(), plural(count, "1 new card", "%d new cards"), plural(count, "that card", "those cards"), end))
	}
	return effects
}

// nameOfText is nameOfCard, also for a text, which can have no title.
func nameOfText(c cardBody) string {
	if c.Question != nil {
		return nameOfCard(c.Title, c.Question.Name)
	}
	if name := textOf(c.Title); name != "" {
		return name
	}
	words := []rune(strings.Join(strings.Fields(textOf(c.Body)), " "))
	if len(words) > 40 {
		words = append(words[:40], '…')
	}
	return "“" + string(words) + "”"
}

// plural takes a format for several, which can have the number.
func plural(count int, one, several string) string {
	if count == 1 {
		return one
	}
	if strings.Contains(several, "%d") {
		return fmt.Sprintf(several, count)
	}
	return several
}

// WatchQuestion looks at the dashboards that show a question, or another one that reads it, or take a list from them, and
// returns what says how a restore of it, which is made then, is seen there.
func WatchQuestion(ctx context.Context, tx pgx.Tx, user server.User, questionID string) (versions.Watch, error) {
	look, err := Watch(ctx, tx, user, nil, []string{questionID}, versions.Restoring)
	return func(ctx context.Context, tx pgx.Tx) (versions.Effects, error) {
		_, questions, err := look(ctx, tx)
		return questions[questionID], err
	}, err
}

// Watching says what a change did to each dashboard and question that is watched, by their identifiers.
type Watching func(ctx context.Context, tx pgx.Tx) (dashboards, questions map[string]versions.Effects, err error)

// Watch looks at dashboards and questions before a change of them, and returns what says afterwards what it ended and who
// sees it from outside. The change can be about many of them: only what is so in the end counts. What is about several
// of them is read once.
func Watch(ctx context.Context, tx pgx.Tx, user server.User, dashboardIDs, questionIDs []string, words versions.Wording) (Watching, error) {
	readers, showing, err := findShowing(ctx, tx, questionIDs)
	if err != nil {
		return nil, err
	}
	asked := slices.Clone(questionIDs)
	for _, ids := range readers {
		asked = append(asked, ids...)
	}
	all := slices.Clone(dashboardIDs)
	for _, ids := range showing {
		all = append(all, ids...)
	}
	slices.Sort(all)
	all = slices.Compact(all)
	// So that nobody makes a public link, an embed or a report meanwhile. Whoever changes one locks it first too, and then its
	// questions.
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.dashboards WHERE id = ANY ($1::uuid[]) ORDER BY id FOR NO KEY UPDATE", all); err != nil {
		return nil, fmt.Errorf("lock dashboards: %w", err)
	}
	var signed map[string]signedBoard
	if words.Unseen {
		if signed, err = findSigned(ctx, tx, all); err != nil {
			return nil, err
		}
	}
	audiences, err := findAudiences(ctx, tx, all)
	if err != nil {
		return nil, err
	}
	boards, before := make([]body, len(dashboardIDs)), make([]uses, len(dashboardIDs))
	for i, id := range dashboardIDs {
		if boards[i], err = open(ctx, tx, user, id); err != nil {
			return nil, err
		}
		if before[i], err = findUses(ctx, tx, user, id); err != nil {
			return nil, err
		}
		before[i].audience = only(audiences, id)
	}
	fitting, err := findFeeds(ctx, tx, questionIDs)
	if err != nil {
		return nil, err
	}
	using, err := findOthers(ctx, tx, user, questionIDs, readers)
	if err != nil {
		return nil, err
	}
	scheduled, err := findSchedules(ctx, tx, questionIDs, words)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, tx pgx.Tx) (dashboards, questions map[string]versions.Effects, err error) {
		dashboards, questions = map[string]versions.Effects{}, map[string]versions.Effects{}
		if err := checkShowing(ctx, tx, asked, all); err != nil {
			return nil, nil, err
		}
		settled, err := settleSigned(ctx, tx, signed)
		if err != nil {
			return nil, nil, err
		}
		later, err := findAudiences(ctx, tx, all)
		if err != nil {
			return nil, nil, err
		}
		for i, id := range dashboardIDs {
			after, err := findUses(ctx, tx, user, id)
			if err != nil {
				return nil, nil, err
			}
			after.audience, after.ended, after.added = only(later, id), settled.ended[id], settled.added[id]
			dashboards[id] = endings(boards[i], before[i], after, words, nil)
		}
		feeds, err := findFeeds(ctx, tx, questionIDs)
		if err != nil {
			return nil, nil, err
		}
		others, err := findOthers(ctx, tx, user, questionIDs, readers)
		if err != nil {
			return nil, nil, err
		}
		schedules, err := findSchedules(ctx, tx, questionIDs, words)
		if err != nil {
			return nil, nil, err
		}
		for _, id := range questionIDs {
			effects := compareAudiences(only(audiences, showing[id]...), only(later, showing[id]...), words, func(a audience) string { return "The dashboard " + a.name })
			for _, feed := range fitting[id] {
				// The change can also have taken the card, or connected it anew.
				if !feed.fits || !slices.ContainsFunc(feeds[id], func(other cardFeed) bool { return !other.fits && other.sameAs(feed) }) {
					continue
				}
				if !library.MaySee(user, feed.folder, feed.owner) {
					continue // Nobody learns of a private dashboard of somebody else.
				}
				sentence := fmt.Sprintf("A card on the dashboard %s stops, because a filter there sets the parameter %s, which %s does not have, or has with another type.", feed.dashboard, feed.parameter, words.Version)
				if !slices.Contains(effects.Ends, sentence) {
					effects.Ends = append(effects.Ends, sentence)
				}
			}
			if trouble, isScheduled := scheduled[id]; isScheduled && trouble == "" && schedules[id] != "" {
				effects.Ends = append(effects.Ends, "The schedule of this question stops, because "+schedules[id]+".")
			}
			effects.Ends = append(effects.Ends, settled.ofQuestion(id, showing[id], audiences, func(b signedBoard) bool { return library.MaySee(user, b.folder, b.owner) })...)
			effects.Outside = append(effects.Outside, using[id].stillIn(others[id]).say(words)...)
			questions[id] = effects
		}
		return dashboards, questions, nil
	}, nil
}

func only(all map[string]*audience, ids ...string) map[string]*audience {
	some := map[string]*audience{}
	for _, id := range ids {
		if all[id] != nil {
			some[id] = all[id]
		}
	}
	return some
}

// findShowing returns for each question those that read it, and the dashboards that show one of them or take a list from one.
func findShowing(ctx context.Context, tx pgx.Tx, questionIDs []string) (readers, showing map[string][]string, err error) {
	readers, showing = map[string][]string{}, map[string][]string{}
	all, err := library.ReadersOf(ctx, tx, questionIDs...)
	if err != nil {
		return nil, nil, err
	}
	about := map[string][]string{} // the questions that somebody asked for, by one that shows something of them
	for _, id := range questionIDs {
		if len(all) > 0 { // Few questions are read by others.
			if readers[id], err = library.ReadersOf(ctx, tx, id); err != nil {
				return nil, nil, err
			}
		}
		for _, other := range append([]string{id}, readers[id]...) {
			about[other] = append(about[other], id)
		}
	}
	var question, dashboard string
	rows, _ := tx.Query(ctx, `
		SELECT question_id::text, dashboard_id::text FROM plotgres.cards WHERE question_id = ANY ($1::uuid[])
		UNION SELECT l.list_question_id::text, f.dashboard_id::text FROM plotgres.choice_lists l JOIN plotgres.dashboard_filters f ON f.id = l.filter_id WHERE l.list_question_id = ANY ($1::uuid[])
		ORDER BY 1, 2`, slices.Collect(maps.Keys(about)))
	if _, err := pgx.ForEachRow(rows, []any{&question, &dashboard}, func() error {
		for _, id := range about[question] {
			showing[id] = append(showing[id], dashboard)
		}
		return nil
	}); err != nil {
		return nil, nil, fmt.Errorf("find the dashboards of questions: %w", err)
	}
	for id, ids := range showing { // One can show a question, and another one that reads it.
		slices.Sort(ids)
		showing[id] = slices.Compact(ids)
	}
	return readers, showing, nil
}

// errMeanwhile is for a dashboard that began to show a question, and is seen from outside, after somebody looked.
var errMeanwhile = &server.APIError{Status: http.StatusConflict, Code: "version_conflict",
	Message: "Someone has just used one of these questions on a dashboard that others see. Try again."}

// checkShowing looks whether a dashboard with a public link or an embed shows one of the questions, or takes a list of values
// from it, and is not watched. Saving such a dashboard does not wait for whoever watches the question.
func checkShowing(ctx context.Context, tx pgx.Tx, questionIDs, watched []string) error {
	var isShown bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT FROM (
				SELECT dashboard_id FROM plotgres.cards WHERE question_id = ANY ($1::uuid[])
				UNION SELECT f.dashboard_id FROM plotgres.choice_lists l JOIN plotgres.dashboard_filters f ON f.id = l.filter_id WHERE l.list_question_id = ANY ($1::uuid[])) d
			WHERE d.dashboard_id <> ALL ($2::uuid[])
				AND (EXISTS (SELECT FROM plotgres.share_links l WHERE l.dashboard_id = d.dashboard_id) OR EXISTS (SELECT FROM plotgres.embeds e WHERE e.dashboard_id = d.dashboard_id)))`,
		questionIDs, watched).Scan(&isShown)
	if err != nil {
		return fmt.Errorf("look for other dashboards: %w", err)
	}
	if isShown {
		return errMeanwhile
	}
	return nil
}

// others is what else uses the result of a question by the names of its columns, by identifiers. Nobody knows before it runs
// whether they are still there.
type others struct{ readers, alerts, lists []string }

// stillIn leaves out what is there only since the change: that knows the new columns.
func (o others) stillIn(now others) others {
	both := func(before, after []string) []string {
		return slices.DeleteFunc(slices.Clone(before), func(id string) bool { return !slices.Contains(after, id) })
	}
	return others{both(o.readers, now.readers), both(o.alerts, now.alerts), both(o.lists, now.lists)}
}

func (o others) say(words versions.Wording) (said []string) {
	for _, use := range []struct {
		count        int
		one, several string
	}{
		{len(o.readers), "1 question reads", "%d questions read"},
		{len(o.alerts), "1 alert checks", "%d alerts check"},
		{len(o.lists), "1 list of values comes from", "%d lists of values come from"},
	} {
		if use.count > 0 {
			said = append(said, plural(use.count, use.one, use.several)+" the result of this question, and "+plural(use.count, "stops", "stop")+" if "+words.Version+" does not have the same columns.")
		}
	}
	return said
}

// findOthers returns only what the user may know of.
func findOthers(ctx context.Context, tx pgx.Tx, user server.User, questionIDs []string, readerIDs map[string][]string) (map[string]others, error) {
	var of, reader []string
	for id, all := range readerIDs {
		for _, other := range all {
			of, reader = append(of, id), append(reader, other)
		}
	}
	found := map[string]others{}
	var (
		id string
		o  others
	)
	rows, _ := tx.Query(ctx, `
		SELECT asked.id::text, ARRAY(SELECT q.id::text FROM unnest($4::uuid[], $5::uuid[]) r (source, id) JOIN plotgres.questions q ON q.id = r.id WHERE r.source = asked.id AND `+mayKnow("q")+`),
			ARRAY(SELECT a.schedule_id::text FROM plotgres.alerts a JOIN plotgres.schedules s ON s.id = a.schedule_id WHERE a.question_id = asked.id AND (s.owner_id = $2 OR $3)),
			ARRAY(SELECT coalesce(l.filter_id::text, l.question_id::text || ' ' || l.parameter_name) FROM plotgres.choice_lists l LEFT JOIN plotgres.questions q ON q.id = l.question_id
				LEFT JOIN plotgres.dashboard_filters f ON f.id = l.filter_id LEFT JOIN plotgres.dashboards d ON d.id = f.dashboard_id
				WHERE l.list_question_id = asked.id AND (q.id IS NOT NULL AND `+mayKnow("q")+` OR d.id IS NOT NULL AND `+mayKnow("d")+`))
		FROM unnest($1::uuid[]) asked (id)`,
		questionIDs, user.ID, isAdministrator(user), of, reader)
	if _, err := pgx.ForEachRow(rows, []any{&id, &o.readers, &o.alerts, &o.lists}, func() error {
		found[id] = others{slices.Clone(o.readers), slices.Clone(o.alerts), slices.Clone(o.lists)}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("find what uses questions: %w", err)
	}
	return found, nil
}

// cardFeed is a filter that gives a parameter of a question its value on a card. fits is whether it can.
type cardFeed struct {
	card, parameter, dashboard, folder, owner string
	fits                                      bool
}

func (f cardFeed) sameAs(other cardFeed) bool {
	return f.card == other.card && f.parameter == other.parameter
}

// findFeeds returns those of each question. It has the condition of filter.feedsInto.
func findFeeds(ctx context.Context, tx pgx.Tx, questionIDs []string) (map[string][]cardFeed, error) {
	var (
		id    string
		f     cardFeed
		found = map[string][]cardFeed{}
	)
	rows, _ := tx.Query(ctx, `
		SELECT c.question_id::text, c.id::text, m.parameter_name, d.name, `+library.FolderOf("d")+`, `+library.OwnerOf("d")+`::text, coalesce(p.type = f.type AND (NOT f.multiple OR p.multiple), false)
		FROM plotgres.cards c JOIN plotgres.dashboards d ON d.id = c.dashboard_id
		JOIN plotgres.filter_mappings m ON m.card_id = c.id JOIN plotgres.dashboard_filters f ON f.id = m.filter_id
		LEFT JOIN plotgres.question_parameters p ON p.question_id = c.question_id AND p.name = m.parameter_name
		WHERE c.question_id = ANY ($1::uuid[]) AND d.archived_at IS NULL ORDER BY lower(d.name), d.id, m.parameter_name, c.id`, questionIDs)
	if _, err := pgx.ForEachRow(rows, []any{&id, &f.card, &f.parameter, &f.dashboard, &f.folder, &f.owner, &f.fits}, func() error {
		found[id] = append(found[id], f)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("find the filters of questions: %w", err)
	}
	return found, nil
}

// findSchedules returns why the schedule of each question that has one cannot run, or "" if it can. The rules are those of the
// package results, which runs the question with its default values as the owner of the schedule. Whoever may open a question sees
// that it has a schedule, so this is no secret for those who change it.
func findSchedules(ctx context.Context, tx pgx.Tx, questionIDs []string, words versions.Wording) (map[string]string, error) {
	type schedule struct {
		questionID string
		owner      server.User
		isRefused  bool
	}
	rows, _ := tx.Query(ctx, `
		SELECT q.id::text, u.id::text, u.role, c.expose_user_identity OR c.forbid_stored_results
		FROM plotgres.question_schedules s JOIN plotgres.schedules j ON j.id = s.schedule_id JOIN plotgres.users u ON u.id = j.owner_id
		JOIN plotgres.questions q ON q.id = s.question_id JOIN plotgres.connections c ON c.id = q.connection_id
		WHERE q.id = ANY ($1::uuid[]) AND u.active`, questionIDs)
	schedules, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (s schedule, err error) {
		return s, row.Scan(&s.questionID, &s.owner.ID, &s.owner.Role, &s.isRefused)
	})
	if err != nil {
		return nil, fmt.Errorf("find the schedules of questions: %w", err)
	}
	found := make(map[string]string, len(schedules))
	for _, s := range schedules {
		q, _, err := questions.Open(ctx, tx, s.owner, s.questionID)
		if err != nil && !errors.Is(err, access.ErrNotFound) {
			return nil, err
		}
		_, missing := parameters.Resolve(q.Parameters, nil)
		switch {
		case err != nil:
			found[s.questionID] = "its owner cannot see " + words.Version
		case s.isRefused:
			found[s.questionID] = "the connection of " + words.Version + " does not allow stored results"
		case missing != nil:
			found[s.questionID] = words.Version + " has a required parameter without a default value"
		default:
			found[s.questionID] = ""
		}
	}
	return found, nil
}
