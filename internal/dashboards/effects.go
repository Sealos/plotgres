package dashboards

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/versions"
)

// What a restore ends is found by looking before and after it, in its own transaction. So whatever takes something along,
// a foreign key or a rule for the last card, is noticed here without being repeated.

// audience is what people without an account have of a dashboard.
type audience struct {
	name string
	// links has the public links that work, by who made them and for which card, and whether they show something. They count
	// while public links are turned off too, because they work again afterwards.
	links map[visit]bool
	// embedded is whether another site can show the dashboard, and embedShows whether its visitors see something.
	embedded, embedShows bool
}

type visit struct{ maker, card string }

// findAudiences returns those of dashboards that have a public link or an embed, and are neither private nor in the archive.
func findAudiences(ctx context.Context, tx pgx.Tx, dashboardIDs []string) (map[string]*audience, error) {
	found := map[string]*audience{}
	var id, name string
	rows, _ := tx.Query(ctx, `
		SELECT d.id::text, d.name FROM plotgres.dashboards d WHERE d.id = ANY ($1::uuid[]) AND d.folder_id IS NOT NULL AND d.archived_at IS NULL
			AND (EXISTS (SELECT FROM plotgres.share_links l WHERE l.dashboard_id = d.id) OR EXISTS (SELECT FROM plotgres.embeds e WHERE e.dashboard_id = d.id))`, dashboardIDs)
	if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { found[id] = &audience{name: name, links: map[visit]bool{}}; return nil }); err != nil {
		return nil, fmt.Errorf("find who sees dashboards from outside: %w", err)
	}
	shows := func(dashboardID, maker string, card *string, signed *server.Signed) (bool, error) {
		_, err := OpenForVisitor(server.WithVisitor(ctx, server.User{ID: maker}, server.Link{Signed: signed}), tx, dashboardID, card)
		if errors.Is(err, access.ErrLinkGone) || errors.Is(err, access.ErrNotFound) {
			return false, nil
		}
		return err == nil, err
	}
	for id, a := range found {
		rows, _ := tx.Query(ctx, `
			SELECT DISTINCT l.created_by::text, coalesce(l.card_id::text, '') FROM plotgres.share_links l JOIN plotgres.users u ON u.id = l.created_by
			WHERE l.dashboard_id = $1 AND `+access.ValidLink("true"), id)
		visits, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (v visit, err error) { return v, row.Scan(&v.maker, &v.card) })
		if err != nil {
			return nil, fmt.Errorf("find the public links of a dashboard: %w", err)
		}
		for _, v := range visits {
			var card *string
			if v.card != "" {
				card = &v.card
			}
			if a.links[v], err = shows(id, v.maker, card, nil); err != nil {
				return nil, err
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
			if a.embedShows, err = shows(id, maker, nil, signed); err != nil {
				return nil, err
			}
		}
	}
	return found, nil
}

// compareAudiences says what becomes of the public links and embeds of dashboards. nameOf is how to call one.
func compareAudiences(before, after map[string]*audience, nameOf func(audience) string) (effects versions.Effects) {
	ids := slices.SortedFunc(maps.Keys(before), func(a, b string) int {
		return strings.Compare(before[a].name+a, before[b].name+b)
	})
	for _, id := range ids {
		old, now := before[id], after[id]
		if now == nil {
			continue
		}
		name, isPublic, empty := nameOf(*old), false, 0
		for v, shows := range now.links {
			isPublic = isPublic || shows
			if old.links[v] && !shows {
				empty++
			}
		}
		if isPublic {
			effects.Outside = append(effects.Outside, name+" has a public link. Everybody who has it sees the restored version, except what may not be shown to visitors.")
		}
		if empty > 0 {
			effects.Ends = append(effects.Ends, name+" has "+plural(empty, "a public link that shows", "%d public links that show")+" nothing after this, because none of its data may be shown there.")
		}
		switch {
		case now.embedShows:
			effects.Outside = append(effects.Outside, "Another site shows "+lowerFirst(name)+". Its visitors see the restored version, without the cards on which a signed filter does not act.")
		case old.embedShows && now.embedded: // Otherwise a signed filter went, see endings.
			effects.Ends = append(effects.Ends, "Another site shows "+lowerFirst(name)+". Its visitors see nothing after this, because no card is left that may be shown to them and on which the signed filters act.")
		}
	}
	return effects
}

func lowerFirst(text string) string { return strings.ToLower(text[:1]) + text[1:] }

// uses is what else stands on the filters and cards of a dashboard.
type uses struct {
	content content
	// cardLinks counts the public links to one card, by card, also those that do not work at the moment.
	cardLinks map[string]int
	// tableLinks counts the questions whose tables link here and set a filter, by filter.
	tableLinks map[string]int
	// embedFilters are those that an embed names, also while it does not work, and whether they are signed.
	embedFilters map[string]bool
	reports      []reportUse
	audience     map[string]*audience
}

// reportUse is a report that sets filters. trouble is why it cannot run with them, and filterID which one it is about.
type reportUse struct {
	id, name string
	owner    server.User
	values   map[string]parameters.Value // by filter
	filterID string
	trouble  string
}

func findUses(ctx context.Context, tx pgx.Tx, id string) (u uses, err error) {
	if u.content, err = contentOf(ctx, tx, id); err != nil {
		return u, err
	}
	for _, counted := range []struct {
		into *map[string]int
		sql  string
	}{
		{&u.cardLinks, "SELECT card_id::text, count(*) FROM plotgres.share_links WHERE dashboard_id = $1 AND card_id IS NOT NULL AND (expires_at IS NULL OR expires_at > now()) GROUP BY card_id"},
		{&u.tableLinks, `SELECT l.filter_id::text, count(DISTINCT l.question_id) FROM plotgres.visualization_column_filters l
			JOIN plotgres.dashboard_filters f ON f.id = l.filter_id WHERE f.dashboard_id = $1 GROUP BY l.filter_id`},
	} {
		*counted.into = map[string]int{}
		var (
			key   string
			count int
		)
		rows, _ := tx.Query(ctx, counted.sql, id)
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
	if u.reports, err = findReports(ctx, tx, id); err != nil {
		return u, err
	}
	u.audience, err = findAudiences(ctx, tx, []string{id})
	return u, err
}

// findReports returns the reports of a dashboard that set filters, and what keeps them from running with these. The rules
// are those of the package reports, which looks at the dashboard as the owner of the report sees it.
func findReports(ctx context.Context, tx pgx.Tx, dashboardID string) ([]reportUse, error) {
	rows, _ := tx.Query(ctx, `
		SELECT r.schedule_id::text, r.name, u.id::text, u.role, f.filter_id::text, array_agg(f.value ORDER BY f.position)
		FROM plotgres.reports r JOIN plotgres.schedules s ON s.id = r.schedule_id JOIN plotgres.users u ON u.id = s.owner_id
		JOIN plotgres.report_filters f ON f.report_id = r.schedule_id
		WHERE r.dashboard_id = $1 GROUP BY r.schedule_id, r.name, u.id, u.role, f.filter_id ORDER BY lower(r.name), r.schedule_id, f.filter_id`, dashboardID)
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
		found[len(found)-1].values[filterID] = slices.Clone(value)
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
	}
	return found, nil
}

// endings says what a restore ends, in words for people. What the person may not know of has no name in them.
func (r *restoring) endings(user server.User, before, after uses) versions.Effects {
	effects := versions.Effects{}
	end := func(format string, args ...any) { effects.Ends = append(effects.Ends, fmt.Sprintf(format, args...)) }

	var cards []string
	// Those without a name, by why they have none.
	nameless := map[cardStatus]struct{ cards, links int }{}
	gone := 0
	for _, c := range r.now.Cards {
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
			end("%s to the card %s %s, because the version does not have that card. %s, also if the card comes back.",
				plural(links, "The public link", "The %d public links"), name, plural(links, "ends", "end"), plural(links, "Its address does not work again", "Their addresses do not work again"))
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
			end("%s to cards %s %s, because the version does not have those cards. %s, also if the cards come back.", plural(count.links, "A public link", "%d public links"),
				why.all, plural(count.links, "ends", "end"), plural(count.links, "Its address does not work again", "Their addresses do not work again"))
		}
	}
	if gone > 0 {
		end("%s: %s.", plural(gone, "This card goes", "These cards go"), strings.Join(cards, ", "))
	}
	for _, t := range before.content.Tabs {
		if !slices.ContainsFunc(after.content.Tabs, func(other tab) bool { return other.ID == t.ID }) {
			end("The tab %s goes.", t.Name)
		}
	}

	secretFilters, tables := 0, []string{}
	nameOf := func(filterID string) string {
		if at := slices.IndexFunc(r.now.Filters, func(f filterBody) bool { return f.ID == filterID }); at >= 0 {
			return "the filter " + r.now.Filters[at].title()
		}
		return "a filter that you cannot see"
	}
	for _, f := range before.content.Filters {
		isKnown := slices.ContainsFunc(r.now.Filters, func(known filterBody) bool { return known.ID == f.ID })
		next, stays := withID(after.content.Filters, f.ID)
		// No value of a row is a period.
		if links := before.tableLinks[f.ID]; links > 0 && (!stays || f.Type != parameters.Period && next.Type == parameters.Period) {
			tables = append(tables, fmt.Sprintf("%s %s. That does not work after this, until somebody chooses another filter.", plural(links, "The table of 1 question links here and sets", "The tables of %d questions link here and set"), nameOf(f.ID)))
		}
		switch {
		case stays && isKnown && r.secret[f.ID]:
			// The version has it, so it was not removed.
			r.leave("What the filter %s was, because it acted only on cards that you cannot see, or whose question was deleted.", f.title())
		case stays:
			continue
		case !isKnown:
			secretFilters++
		case r.secret[f.ID]:
			end("The filter %s goes, because no card is left on which it acts: those of the version do not come back, and those of now go.", f.title())
		default:
			end("The filter %s goes, because the version does not have it.", f.title())
		}
	}
	if secretFilters > 0 {
		end("%s, because no card is left on which %s.", plural(secretFilters, "A filter that you cannot see goes", "%d filters that you cannot see go"), plural(secretFilters, "it acts", "they act"))
	}
	effects.Ends = append(effects.Ends, tables...)
	for i, use := range before.reports {
		now := after.reports[i] // A restore changes none of them.
		if use.trouble != "" || now.trouble == "" {
			continue
		}
		name := "A report of somebody else"
		if use.owner.ID == user.ID || user.Role == server.RoleAdministrator {
			name = "The report " + use.name
		}
		end("%s stops, because %s %s.", name, nameOf(now.filterID), now.trouble)
	}
	var open []string
	losesSigned := false
	for _, f := range before.content.Filters {
		isSigned, isNamed := before.embedFilters[f.ID]
		if _, stays := after.embedFilters[f.ID]; !isNamed || stays {
			continue
		}
		losesSigned = losesSigned || isSigned
		if !isSigned && !slices.Contains(open, nameOf(f.ID)) {
			open = append(open, nameOf(f.ID))
		}
	}
	const again = " That stays so until somebody chooses the filters there again, also if the filter comes back."
	shows := slices.ContainsFunc(slices.Collect(maps.Values(before.audience)), func(a *audience) bool { return a.embedShows })
	switch {
	case losesSigned && shows:
		end("Another site shows this dashboard. Its visitors see nothing after this, because a signed filter goes." + again)
	case losesSigned:
		end("Another site is set up to show this dashboard, and shows nothing at the moment. It can show nothing after this either, because a signed filter goes." + again)
	case len(open) > 0:
		end("Visitors of another site cannot change %s after this."+again, strings.Join(open, " and "))
	}
	outside := compareAudiences(before.audience, after.audience, func(audience) string { return "This dashboard" })
	effects.Ends, effects.Outside = append(effects.Ends, outside.Ends...), outside.Outside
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

// WatchQuestion looks at the dashboards that show a question, or another one that reads it, and returns what says how a
// change of it, which is made then, is seen there.
func WatchQuestion(ctx context.Context, tx pgx.Tx, user server.User, questionID string) (versions.Watch, error) {
	readers, err := library.ReadersOf(ctx, tx, questionID)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, "SELECT DISTINCT dashboard_id::text FROM plotgres.cards WHERE question_id = ANY ($1::uuid[]) ORDER BY 1", append(slices.Clone(readers), questionID))
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("find the dashboards of a question: %w", err)
	}
	before, err := findAudiences(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	fitting, err := findFeeds(ctx, tx, questionID)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, tx pgx.Tx) (versions.Effects, error) {
		after, err := findAudiences(ctx, tx, ids)
		if err != nil {
			return versions.Effects{}, err
		}
		effects := compareAudiences(before, after, func(a audience) string { return "The dashboard " + a.name })
		now, err := findFeeds(ctx, tx, questionID)
		if err != nil {
			return effects, err
		}
		for i, feed := range fitting {
			if !feed.fits || slices.ContainsFunc(now, func(other cardFeed) bool { return other.fits && other.sameAs(feed) }) {
				continue
			}
			place := "a dashboard that you cannot see"
			if library.MaySee(user, feed.folder, feed.owner) {
				place = "the dashboard " + feed.dashboard
			}
			sentence := fmt.Sprintf("A card on %s stops, because a filter there sets the parameter %s, which the version does not have, or has with another type.", place, feed.parameter)
			if i == 0 || !slices.Contains(effects.Ends, sentence) {
				effects.Ends = append(effects.Ends, sentence)
			}
		}
		others, err := findOthers(ctx, tx, questionID, len(readers))
		effects.Outside = append(effects.Outside, others...)
		return effects, err
	}, nil
}

// findOthers says what else uses the result of a question by the names of its columns. Nobody knows before it runs whether
// they are still there. It counts all, whoever may see them.
func findOthers(ctx context.Context, tx pgx.Tx, questionID string, readers int) (said []string, err error) {
	var alerts, lists int
	err = tx.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM plotgres.alerts WHERE question_id = $1), (SELECT count(*) FROM plotgres.choice_lists WHERE list_question_id = $1)`, questionID).Scan(&alerts, &lists)
	if err != nil {
		return nil, fmt.Errorf("find what uses a question: %w", err)
	}
	for _, use := range []struct {
		count        int
		one, several string
	}{
		{readers, "1 question reads", "%d questions read"},
		{alerts, "1 alert checks", "%d alerts check"},
		{lists, "1 list of values comes from", "%d lists of values come from"},
	} {
		if use.count > 0 {
			said = append(said, plural(use.count, use.one, use.several)+" the result of this question, and "+plural(use.count, "stops", "stop")+" if the version does not have the same columns.")
		}
	}
	return said, nil
}

// cardFeed is a filter that gives a parameter of a question its value on a card. fits is whether it can.
type cardFeed struct {
	card, parameter, dashboard, folder, owner string
	fits                                      bool
}

func (f cardFeed) sameAs(other cardFeed) bool {
	return f.card == other.card && f.parameter == other.parameter
}

// findFeeds has the condition of filter.feedsInto.
func findFeeds(ctx context.Context, tx pgx.Tx, questionID string) ([]cardFeed, error) {
	rows, _ := tx.Query(ctx, `
		SELECT c.id::text, m.parameter_name, d.name, `+library.FolderOf("d")+`, `+library.OwnerOf("d")+`::text, coalesce(p.type = f.type AND (NOT f.multiple OR p.multiple), false)
		FROM plotgres.cards c JOIN plotgres.dashboards d ON d.id = c.dashboard_id
		JOIN plotgres.filter_mappings m ON m.card_id = c.id JOIN plotgres.dashboard_filters f ON f.id = m.filter_id
		LEFT JOIN plotgres.question_parameters p ON p.question_id = c.question_id AND p.name = m.parameter_name
		WHERE c.question_id = $1 AND d.archived_at IS NULL ORDER BY lower(d.name), d.id, m.parameter_name, c.id`, questionID)
	feeds, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (f cardFeed, err error) {
		return f, row.Scan(&f.card, &f.parameter, &f.dashboard, &f.folder, &f.owner, &f.fits)
	})
	if err != nil {
		return nil, fmt.Errorf("find the filters of a question: %w", err)
	}
	return feeds, nil
}
