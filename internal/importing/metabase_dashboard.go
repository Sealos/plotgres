package importing

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/richtext"
)

const gridColumns = 12

// scale puts a card of another grid into that of Plotgres. Both edges are rounded, so that what was side by side stays so.
func scale(c *foundCard, x, y, width, height int, acrossFactor, downFactor float64) {
	edge := func(at int, factor float64) int { return int(math.Round(float64(at) * factor)) }
	c.X = min(max(edge(x, acrossFactor), 0), gridColumns-1)
	c.Width = min(max(edge(x+width, acrossFactor)-c.X, 1), gridColumns-c.X)
	c.Y = min(max(edge(y, downFactor), 0), 9000)
	c.Height = min(max(edge(y+height, downFactor)-c.Y, 1), 100)
}

// Metabase has 24 columns, and rows of about 50 pixels. Those of Plotgres have 68 with the gap.
const mbAcross, mbDown = 0.5, 0.75

// dashboard converts a dashboard. Its questions have been converted.
func (r *mbReader) dashboard(m *mbDashboard) *foundDashboard {
	d := &foundDashboard{item: item{ID: strconv.Itoa(m.ID), Name: m.Name, Description: m.Description}}
	r.place(&d.item, m.CollectionID)
	slices.SortFunc(m.Tabs, func(a, b struct {
		ID       int    `json:"id"`
		Name     string `json:"name"`
		Position int    `json:"position"`
	}) int {
		return cmp.Compare(a.Position, b.Position)
	})
	tabs := map[int]int{} // positions by identifier
	for i, tab := range m.Tabs {
		tabs[tab.ID] = i
		if len(m.Tabs) > 1 && i < maxTabs { // A single one says nothing.
			d.addTab(tab.Name)
		}
	}
	tabOf := func(c mbDashcard) int {
		if c.TabID == nil {
			return 0
		}
		return tabs[*c.TabID]
	}
	cards := slices.Clone(m.Cards)
	slices.SortStableFunc(cards, func(a, b mbDashcard) int {
		return cmp.Or(cmp.Compare(tabOf(a), tabOf(b)), cmp.Compare(a.Row, b.Row), cmp.Compare(a.Col, b.Col), cmp.Compare(a.ID, b.ID))
	})
	if len(m.Tabs) > maxTabs {
		d.approximate(fmt.Sprintf("It has more than %d tabs. The cards of the others are on the last one.", maxTabs), "Make a second dashboard for them.")
	}
	places := map[int]int{} // in d.Cards, by the identifier of the card
	top, bottom, current := 0, 0, -1
	for _, c := range cards {
		if tab := tabOf(c); tab != current {
			if current = tab; tab < maxTabs {
				top, bottom = 0, 0
			} else {
				top = bottom
			}
		}
		next := foundCard{ID: strconv.Itoa(c.ID), Parameters: map[string]string{}}
		if len(d.Tabs) > 0 {
			next.Tab = d.Tabs[min(current, maxTabs-1)]
		}
		scale(&next, c.Col, c.Row, c.SizeX, c.SizeY, mbAcross, mbDown)
		next.Y += top
		bottom = max(bottom, next.Y+next.Height)
		if c.CardID == nil {
			if !r.textCard(d, c, &next) {
				continue
			}
		} else {
			q := r.questions[*c.CardID]
			if q == nil {
				d.approximate("A card is left out, because its question is in the trash of Metabase.", "")
				continue
			}
			next.QuestionID, next.Title = q.ID, cut(oneLine(c.Settings.text("card.title")), 200)
			for _, series := range c.Series {
				d.approximate("The card "+strconv.Quote(q.Name)+" shows several questions in one chart. Only the first is there.", "Add "+strconv.Quote(cut(oneLine(series.Name), 80))+" as a card, or join both in SQL.")
			}
			if q.Why == nil {
				d.noteOwnLooks(q, c.Settings)
			}
			if c.Settings.has("click_behavior") || strings.Contains(string(c.Settings["column_settings"]), "click_behavior") {
				d.approximate("What happens after a click on "+strconv.Quote(q.Name)+" is left out.", "")
			}
		}
		places[c.ID] = len(d.Cards)
		d.Cards = append(d.Cards, next)
	}
	candidates := make([]candidate, 0, len(m.Parameters))
	for _, p := range m.Parameters {
		candidates = append(candidates, r.candidate(p, cards, places))
	}
	d.wire(candidates)
	return d
}

// noteOwnLooks says what a card changes about its question. Here, a question looks the same everywhere.
func (d *foundDashboard) noteOwnLooks(q *mbQuestion, own settings) {
	_, hidden := own.tableColumns()
	for _, name := range slices.Sorted(maps.Keys(hidden)) {
		here := cmp.Or(q.aliases[name], name)
		if !slices.ContainsFunc(q.Visualization.Columns, func(c questions.Column) bool { return c.Column == here && c.Hidden }) {
			d.approximate(fmt.Sprintf("The card %s hides the column %s, which its question shows. Here the column is shown.", strconv.Quote(q.Name), strconv.Quote(cut(name, 63))), "Hide the column in the question before you share it.")
		}
	}
	formats := own.under("column_settings")
	isOwn := slices.ContainsFunc(slices.Collect(maps.Keys(formats)), func(column string) bool {
		return slices.ContainsFunc(slices.Collect(maps.Keys(formats.under(column))), func(key string) bool { return key != "click_behavior" })
	})
	for key := range own {
		isOwn = isOwn || own.has(key) && !strings.HasPrefix(key, "card.") && key != "click_behavior" && key != "column_settings"
	}
	if isOwn {
		d.approximate("The card "+strconv.Quote(q.Name)+" has settings of its own for how it looks. Here it looks as its question does.", "Change the question, or make a second one for this dashboard.")
	}
}

func (r *mbReader) candidate(p mbParameter, cards []mbDashcard, places map[int]int) candidate {
	next := candidate{id: p.ID, name: cmp.Or(p.Slug, p.Name), label: cmp.Or(oneLine(p.Name), p.Slug), several: p.Multi == nil || *p.Multi, values: valuesOf(p.Default), linked: len(p.Linked) > 0}
	next.choices = func(i *item, f parameters.Parameter) *parameters.Choices { return r.listOf(i, p, f) }
	for _, c := range cards {
		for _, m := range c.Mappings {
			at, placed := places[c.ID]
			if m.ParameterID != p.ID || c.CardID == nil || m.CardID != *c.CardID || !placed {
				continue
			}
			q := r.questions[*c.CardID]
			tagName, ref, ok := targetOf(m.Target)
			key := "tag:" + tagName
			if tagName == "" {
				key = fieldTarget{ref: ref, widget: p.Type}.key()
			}
			t := target{card: at, question: q.foundQuestion, parameter: q.inputs[key]}
			if !ok || t.parameter == "" {
				t.missing = "it is not clear where it comes into the SQL"
			}
			// Metabase compares as the filter of the dashboard says, and the SQL here as that of the question.
			own, isFilter := q.compares[tagName]
			if wanted := operatorOf(p.Type); isFilter && own != wanted && (own != "period" || wanted != "day") {
				t.missing = "it compares in another way there than the SQL of the question"
			}
			next.targets = append(next.targets, t)
		}
	}
	return next
}

// textCard reads a card that shows no question. It returns false if nothing is left of it.
func (r *mbReader) textCard(d *foundDashboard, c mbDashcard, next *foundCard) bool {
	kind := c.Settings.under("virtual_card").text("display")
	switch kind {
	case "text":
		next.Text, next.Format = c.Settings.text("text"), dashboards.Markdown
	case "heading": // It is not Markdown there.
		if text := oneLine(c.Settings.text("text")); text != "" {
			next.Text, next.Format = "## "+escaped(text), dashboards.Markdown
		}
	case "link":
		link := c.Settings.under("link")
		if url := strings.TrimSpace(link.text("url")); url != "" {
			if next.Text, next.Format = linkText(url); next.Format == dashboards.PlainText {
				d.approximate("The address "+strconv.Quote(cut(url, 80))+" is a text here, and no link.", "Write the whole address, with https://.")
			}
			break
		}
		next.Text, next.Format = link.under("entity").text("name"), dashboards.PlainText
		d.approximate("A link to something in Metabase is only its name here.", "")
	case "placeholder", "":
		return false
	default:
		d.approximate("A card of the kind "+strconv.Quote(cut(kind, 40))+" is left out.", "")
		return false
	}
	if strings.TrimSpace(next.Text) == "" {
		return false
	}
	d.checkText(next, Metabase)
	return true
}

// checkText cuts a text that is too long, and says what is not shown.
func (d *foundDashboard) checkText(c *foundCard, product Product) {
	if len([]rune(c.Text)) > 10_000 {
		c.Text = cut(c.Text, 10_000)
		d.approximate("A text is longer than 10,000 characters and was cut.", "")
	}
	if c.Format != dashboards.Markdown {
		return
	}
	if otherMarkdown.MatchString(c.Text) {
		d.approximate("Some formatting of a text is shown as plain characters. Plotgres formats headings, lists, bold, italic, code and links.", "")
	}
	if ownLink.MatchString(c.Text) {
		d.approximate(fmt.Sprintf("A text has a link without a host. It led to a page of %s, and leads to one of Plotgres here.", product.name()), "Write the whole address, or link the dashboard here.")
	}
}

var (
	// otherMarkdown is what Plotgres shows as it was written: tables, quotes, lines, blocks of code, pictures, HTML, and
	// underscores or tildes around words.
	otherMarkdown = regexp.MustCompile("(?m)^[ \\t]*(>|\\||```|~~~|-{3,}[ \\t]*$|\\*{3,}[ \\t]*$|_{3,}[ \\t]*$|\\+[ \\t])|!\\[|</?[a-zA-Z][^>\\n]*>|(^|[^\\pL\\pN_])__?[^\\s_]|~~")
	ownLink       = regexp.MustCompile(`\]\(/`)
	signs         = regexp.MustCompile("[\\\\*`\\[\\]]")
)

// escaped is a text that means itself in Markdown.
func escaped(text string) string { return signs.ReplaceAllString(text, `\$0`) }

// linkText shows an address as a link, if Plotgres would open it.
func linkText(address string) (string, dashboards.Format) {
	text := "[" + escaped(address) + "](" + address + ")"
	if !strings.HasPrefix(address, "/") {
		if blocks := richtext.Parse(text); len(blocks) == 1 && len(blocks[0].Lines[0]) == 1 && blocks[0].Lines[0][0].Link == address {
			return text, dashboards.Markdown
		}
	}
	return address, dashboards.PlainText
}

// maxTabs is how many tabs a dashboard can have.
const maxTabs = 20

// addTab adds a tab. Cards name it, so each has a name of its own.
func (d *foundDashboard) addTab(name string) {
	name = cut(oneLine(name), 90)
	if name == "" {
		name = "Tab"
	}
	own := name
	for i := 2; slices.Contains(d.Tabs, own); i++ {
		own = fmt.Sprintf("%s (%d)", name, i)
	}
	d.Tabs = append(d.Tabs, own)
}
