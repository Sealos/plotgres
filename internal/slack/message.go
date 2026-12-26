package slack

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/Sealos/plotgres/internal/delivery"
)

// The limits of Slack for blocks, see https://docs.slack.dev/reference/block-kit/blocks.
const (
	maxTitle        = 150
	maxText         = 3000
	maxField        = 2000
	fieldsInSection = 10
	// maxParagraphs and maxFields keep a message below 50 blocks, and readable.
	maxParagraphs = 20
	maxFields     = 40
	// maxSectionBlocks is what the sections of a long message can have of the 50 blocks, and
	// maxSectionText how many characters. Slack refuses more, without saying where that begins.
	maxSectionBlocks = 38
	maxSectionText   = 12_000
	// A table that is longer or wider than this cannot be read there.
	maxTableRows    = 10
	maxTableColumns = 5
	maxTableCell    = 24
)

// payload is a message as Slack takes it, from a webhook and from chat.postMessage.
type payload struct {
	// Channel is empty for a webhook.
	Channel string `json:"channel,omitempty"`
	// Text is for notifications. Blocks are what the channel shows.
	Text   string  `json:"text"`
	Blocks []block `json:"blocks"`
	// These keep Slack from looking for names, links and formatting in Text, and from
	// opening the link to show a preview.
	Parse       string `json:"parse"`
	Markdown    bool   `json:"mrkdwn"`
	LinkNames   bool   `json:"link_names"`
	UnfurlLinks bool   `json:"unfurl_links"`
	UnfurlMedia bool   `json:"unfurl_media"`
}

type block struct {
	Type     string `json:"type"`
	Text     *text  `json:"text,omitempty"`
	Fields   []text `json:"fields,omitempty"`
	Elements []text `json:"elements,omitempty"`
}

type text struct {
	Type string `json:"type"`
	Text string `json:"text"`
	// Emoji is only for plain text. False leaves :names: as they are.
	Emoji *bool `json:"emoji,omitempty"`
	// Verbatim is only for formatted text. True leaves names and addresses as they are.
	Verbatim bool `json:"verbatim,omitempty"`
}

// plain is text in which nothing is formatted, mentioned or linked. It is escaped all the
// same, so that this does not depend on one setting alone.
func plain(s string, most int) text {
	return text{Type: "plain_text", Text: escape(s, most), Emoji: new(bool)}
}

// compose writes a message. Everything in m is untrusted, except the address of its link.
func compose(channel string, m delivery.Message) payload {
	title := plain(m.Title, maxTitle)
	p := payload{Channel: channel, Text: title.Text, Parse: "none", Blocks: []block{{Type: "header", Text: &title}}}
	if m.Heading != "" && m.Heading != m.Title {
		heading := plain(m.Heading, maxText)
		p.Blocks = append(p.Blocks, block{Type: "section", Text: &heading})
	}
	for i, paragraph := range m.Paragraphs {
		if i == maxParagraphs {
			break
		}
		content := plain(paragraph, maxText)
		p.Blocks = append(p.Blocks, block{Type: "section", Text: &content})
	}
	for i, field := range m.Fields {
		if i == maxFields {
			break
		}
		if i%fieldsInSection == 0 {
			p.Blocks = append(p.Blocks, block{Type: "section"})
		}
		last := &p.Blocks[len(p.Blocks)-1]
		last.Fields = append(last.Fields, plain(field.Name+"\n"+field.Value, maxField))
	}
	p.Blocks = append(p.Blocks, sectionBlocks(m.Sections)...)
	if m.Link != nil {
		// Only this makes a link. A button would need an app that answers when it is pressed.
		address := strings.NewReplacer("&", "&amp;", "<", "%3C", ">", "%3E", "|", "%7C").Replace(m.Link.URL)
		label := strings.NewReplacer("\n", " ", "|", "/").Replace(escape(m.Link.Label, maxTitle))
		p.Blocks = append(p.Blocks, block{Type: "section", Text: &text{Type: "mrkdwn", Text: "<" + address + "|" + label + ">", Verbatim: true}})
	}
	if m.Note != "" {
		p.Blocks = append(p.Blocks, block{Type: "context", Elements: []text{plain(m.Note, maxField)}})
	}
	return p
}

// sectionBlocks returns as many sections as fit, and says how many do not.
func sectionBlocks(sections []delivery.Section) []block {
	var (
		all  []block
		size int
	)
	for i, s := range sections {
		blocks := blocksOf(s)
		length := 0
		for _, b := range blocks {
			if b.Text != nil {
				length += len(b.Text.Text)
			}
			for _, field := range append(b.Fields, b.Elements...) {
				length += len(field.Text)
			}
		}
		if len(all)+len(blocks) > maxSectionBlocks || size+length > maxSectionText {
			rest := plain(fmt.Sprintf("%d more cards do not fit here. The dashboard has them.", len(sections)-i), maxText)
			if len(sections)-i == 1 {
				rest = plain("1 more card does not fit here. The dashboard has it.", maxText)
			}
			return append(all, block{Type: "section", Text: &rest})
		}
		all, size = append(all, blocks...), size+length
	}
	return all
}

// blocksOf writes one section. Its files are not sent to Slack.
func blocksOf(s delivery.Section) []block {
	begin := strings.TrimSpace(s.Title + "\n" + s.PlainText())
	if s.Trend != "" {
		begin += "\n" + s.Trend + "\n" + s.TrendNote
	}
	var blocks []block
	if s.Group != "" {
		group := plain(s.Group, maxTitle)
		blocks = append(blocks, block{Type: "header", Text: &group})
	}
	if begin != "" {
		content := plain(begin, maxText)
		blocks = append(blocks, block{Type: "section", Text: &content})
	}
	if len(s.Figures) > 0 {
		figures := block{Type: "section"}
		for i, f := range s.Figures {
			if i < fieldsInSection {
				figures.Fields = append(figures.Fields, plain(strings.TrimSpace(strings.Join(slices.DeleteFunc([]string{f.Name, f.Value, f.Row, f.Detail}, func(line string) bool { return line == "" }), "\n")), maxField))
			}
		}
		blocks = append(blocks, figures)
	}
	notes := []string{s.Note}
	if s.Table != nil {
		if len(s.Table.Rows) > 0 {
			blocks = append(blocks, block{Type: "section", Text: codeBlock(s.Table.Text(maxTableRows, maxTableColumns, maxTableCell))})
		}
		notes = append(notes, s.Table.Rest(maxTableRows, maxTableColumns))
	}
	if note := strings.TrimSpace(strings.Join(notes, " ")); note != "" {
		blocks = append(blocks, block{Type: "context", Elements: []text{plain(note, maxField)}})
	}
	return blocks
}

// codeBlock is the only way to align text. Slack formats nothing inside, and nothing in the
// text can end it, because it has none of the marks.
func codeBlock(lines string) *text {
	const mark = "```"
	content := escape("|"+strings.ReplaceAll(lines, "`", "'"), maxText-2*len(mark))
	return &text{Type: "mrkdwn", Text: mark + strings.TrimPrefix(content, "|") + mark, Verbatim: true}
}

// escape replaces the three characters with which every mention and link begins or ends, as
// https://docs.slack.dev/messaging/formatting-message-text says, and shortens the result
// to what Slack accepts. It never cuts an escaped character in two.
func escape(s string, most int) string {
	var (
		out  strings.Builder
		size int
		// cut is how much of out leaves space for the ellipsis.
		cut int
	)
	for _, r := range strings.TrimSpace(strings.ToValidUTF8(s, "�")) {
		part := string(r)
		switch {
		case r == '&':
			part = "&amp;"
		case r == '<':
			part = "&lt;"
		case r == '>':
			part = "&gt;"
		case r != '\n' && unicode.IsControl(r):
			part = " "
		}
		if size < most {
			cut = out.Len()
		}
		if size += len(utf16.Encode([]rune(part))); size > most {
			return out.String()[:cut] + "…"
		}
		out.WriteString(part)
	}
	if out.Len() == 0 {
		return "–" // Slack refuses a message with an empty text.
	}
	return out.String()
}
