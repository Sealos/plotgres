package importing

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/Sealos/plotgres/internal/parameters"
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
	tabs := map[int]int{} // positions by identifier
	slices.SortFunc(m.Tabs, func(a, b struct {
		ID       int    `json:"id"`
		Name     string `json:"name"`
		Position int    `json:"position"`
	}) int {
		return cmp.Compare(a.Position, b.Position)
	})
	for i, tab := range m.Tabs {
		tabs[tab.ID] = i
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
	if len(m.Tabs) > 1 {
		d.approximate("Its tabs are one below the other, each with its name as a heading.", "")
	}
	places := map[int]int{} // in d.Cards, by the identifier of the card
	top, bottom, current := 0, 0, -1
	for _, c := range cards {
		if tab := tabOf(c); len(m.Tabs) > 1 && tab != current {
			current, top = tab, bottom
			d.Cards = append(d.Cards, foundCard{ID: "tab-" + strconv.Itoa(m.Tabs[tab].ID), Text: m.Tabs[tab].Name, Width: gridColumns, Height: 1, Y: top})
			top++
			bottom = top
		}
		next := foundCard{ID: strconv.Itoa(c.ID), Parameters: map[string]string{}}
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

func (r *mbReader) candidate(p mbParameter, cards []mbDashcard, places map[int]int) candidate {
	next := candidate{name: cmp.Or(p.Slug, p.Name), label: cmp.Or(oneLine(p.Name), p.Slug), several: p.Multi == nil || *p.Multi, values: valuesOf(p.Default), linked: len(p.Linked) > 0}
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
	case "text", "heading":
		next.Text = c.Settings.text("text")
	case "link":
		link := c.Settings.under("link")
		if next.Text = link.text("url"); next.Text == "" {
			next.Text = link.under("entity").text("name")
			d.approximate("A link to something in Metabase is only its name here.", "")
		}
	case "placeholder", "":
		return false
	default:
		d.approximate("A card of the kind "+strconv.Quote(cut(kind, 40))+" is left out.", "")
		return false
	}
	if strings.TrimSpace(next.Text) == "" {
		return false
	}
	d.checkText(next)
	return true
}

// checkText cuts a text that is too long, and says what is not shown.
func (d *foundDashboard) checkText(c *foundCard) {
	if len([]rune(c.Text)) > 10_000 {
		c.Text = cut(c.Text, 10_000)
		d.approximate("A text is longer than 10,000 characters and was cut.", "")
	}
	if !showsMarkdown && strings.ContainsAny(c.Text, "*#[`|") {
		d.approximate("Texts are shown as they were written, with the signs of Markdown.", "")
	}
}

// showsMarkdown is whether text cards do.
const showsMarkdown = false
