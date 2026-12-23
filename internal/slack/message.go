package slack

import (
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
