package webhooks

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"github.com/Sealos/plotgres/internal/delivery"
)

// The limits for a card. Teams takes at most 28 KB, and a workflow can add to it. See
// https://learn.microsoft.com/en-us/microsoftteams/platform/webhooks-and-connectors/how-to/add-incoming-webhook.
const (
	maxCard       = 22_000
	maxTitle      = 200
	maxText       = 1500
	maxParagraphs = 10
	maxFields     = 20
	maxFigures    = 10
	// A table that is longer or wider than this cannot be read there.
	maxTableRows    = 10
	maxTableColumns = 4
	maxTableCell    = 20
)

type object = map[string]any

// card writes a message for the trigger "When a Teams webhook request is received".
//
// Everything in m is untrusted, except the address of its link. A TextBlock would turn
// Markdown in it into links, so all text is in a RichTextBlock, which has no Markdown.
// Teams mentions only whom a card lists as an entity, and this one lists nobody.
func card(m delivery.Message) object {
	items := []object{line(object{"size": "Large", "weight": "Bolder"}, shorten(m.Title, maxTitle))}
	if m.Heading != "" && m.Heading != m.Title {
		items = append(items, line(object{"weight": "Bolder"}, shorten(m.Heading, maxText)))
	}
	for _, paragraph := range m.Paragraphs[:min(len(m.Paragraphs), maxParagraphs)] {
		items = append(items, lines(shorten(paragraph, maxText), nil)...)
	}
	for _, f := range m.Fields[:min(len(m.Fields), maxFields)] {
		items = append(items, fact(shorten(f.Name, maxTitle), shorten(f.Value, maxText)))
	}
	var note []object
	if m.Note != "" {
		note = lines(shorten(m.Note, maxText), object{"size": "Small", "isSubtle": true})
	}
	size := sizeOf(items) + sizeOf(note)
	for i, s := range m.Sections {
		section := sectionItems(s)
		added := sizeOf(section)
		if size+added > maxCard {
			rest := fmt.Sprintf("%d more cards do not fit here. The dashboard has them.", len(m.Sections)-i)
			if len(m.Sections)-i == 1 {
				rest = "1 more card does not fit here. The dashboard has it."
			}
			items = append(items, line(nil, rest))
			break
		}
		items, size = append(items, section...), size+added
	}
	items = append(items, note...)
	content := object{
		"$schema": "http://adaptivecards.io/schemas/adaptive-card.json", "type": "AdaptiveCard", "version": "1.2",
		"msteams": object{"width": "Full"}, "body": items,
	}
	if m.Link != nil {
		content["actions"] = []object{{"type": "Action.OpenUrl", "title": m.Link.Label, "url": m.Link.URL}}
	}
	return object{"type": "message", "attachments": []object{{"contentType": "application/vnd.microsoft.card.adaptive", "contentUrl": nil, "content": content}}}
}

func sizeOf(items []object) int {
	content, err := json.Marshal(items)
	if err != nil {
		return maxCard // It is text, so this cannot happen.
	}
	return len(content)
}

func sectionItems(s delivery.Section) []object {
	var items []object
	if s.Group != "" {
		group := line(object{"weight": "Bolder", "size": "Medium"}, shorten(s.Group, maxTitle))
		group["separator"], group["spacing"] = true, "Large"
		items = append(items, group)
	}
	if s.Title != "" {
		title := line(object{"weight": "Bolder"}, shorten(s.Title, maxTitle))
		title["separator"], title["spacing"] = true, "Medium"
		items = append(items, title)
	}
	items = append(items, lines(shorten(s.PlainText(), maxText), nil)...)
	for _, f := range s.Figures[:min(len(s.Figures), maxFigures)] {
		value := f.Value
		if f.Row != "" {
			value += " (" + f.Row + ")"
		}
		items = append(items, fact(shorten(f.Name, maxTitle), shorten(strings.TrimSpace(value+" "+f.Detail), maxTitle)))
	}
	if s.Trend != "" {
		items = append(items, line(nil, s.Trend), line(nil, shorten(s.TrendNote, maxText)))
	}
	notes := []string{s.Note}
	if s.Table != nil {
		if len(s.Table.Rows) > 0 {
			// Several spaces in a row would become one.
			text := strings.ReplaceAll(s.Table.Text(maxTableRows, maxTableColumns, maxTableCell), " ", "\u00a0")
			items = append(items, lines(text, object{"fontType": "Monospace", "size": "Small"})...)
		}
		notes = append(notes, s.Table.Rest(maxTableRows, maxTableColumns))
	}
	return append(items, lines(shorten(strings.TrimSpace(strings.Join(notes, " ")), maxText), object{"size": "Small", "isSubtle": true})...)
}

// lines is a block for each line of a text, because one block has no line breaks everywhere.
func lines(text string, style object) (blocks []object) {
	for part := range strings.SplitSeq(text, "\n") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		block := line(style, part)
		if len(blocks) > 0 {
			block["spacing"] = "None"
		}
		blocks = append(blocks, block)
	}
	return blocks
}

func line(style object, text string) object { return richText(run(style, text)) }

func fact(name, value string) object {
	return richText(run(object{"weight": "Bolder"}, name+": "), run(nil, value))
}

func richText(runs ...object) object { return object{"type": "RichTextBlock", "inlines": runs} }

func run(style object, text string) object {
	r := object{"type": "TextRun", "text": text}
	for name, value := range style {
		r[name] = value
	}
	return r
}

// shorten also removes what is no text. An empty text would make the card invalid, so the
// callers leave those out or have a name beside it.
func shorten(text string, most int) string {
	text = strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(text, "\uFFFD"))
	return delivery.Shorten(strings.TrimSpace(text), most)
}
