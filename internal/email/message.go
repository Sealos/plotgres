package email

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"html"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"strings"
	"time"

	"github.com/Sealos/plotgres/internal/delivery"
)

// write returns the message as it is sent, as plain text and as HTML. Nothing in it can
// start another header: addresses and the title are encoded, and the rest is in the body.
func write(from mail.Address, recipient string, m delivery.Message, at time.Time) []byte {
	var (
		out   bytes.Buffer
		parts = multipart.NewWriter(&out)
	)
	_, domain, _ := strings.Cut(from.Address, "@")
	to := mail.Address{Address: recipient}
	for _, header := range [][2]string{
		{"From", from.String()},
		{"To", to.String()},
		{"Subject", mime.QEncoding.Encode("utf-8", m.Title)},
		{"Date", at.Format(time.RFC1123Z)},
		{"Message-ID", "<" + rand.Text() + "@" + domain + ">"},
		// Keeps automatic replies, such as those of someone on holiday, from being sent.
		{"Auto-Submitted", "auto-generated"},
		{"MIME-Version", "1.0"},
		{"Content-Type", `multipart/alternative; boundary="` + parts.Boundary() + `"`},
	} {
		fmt.Fprintf(&out, "%s: %s\r\n", header[0], header[1])
	}
	out.WriteString("\r\n")
	// Nothing below can fail, because it writes to memory.
	for _, part := range [][2]string{{"text/plain", asText(m)}, {"text/html", asHTML(m)}} { // The best one comes last.
		w, _ := parts.CreatePart(textproto.MIMEHeader{
			"Content-Type": {part[0] + "; charset=utf-8"}, "Content-Transfer-Encoding": {"quoted-printable"},
		})
		encoder := quotedprintable.NewWriter(w)
		_, _ = encoder.Write([]byte(part[1]))
		_ = encoder.Close()
	}
	_ = parts.Close()
	return out.Bytes()
}

func asText(m delivery.Message) string {
	blocks := append([]string{}, m.Paragraphs...)
	if len(m.Fields) > 0 {
		lines := make([]string, len(m.Fields))
		for i, field := range m.Fields {
			lines[i] = field.Name + ": " + field.Value
		}
		blocks = append(blocks, strings.Join(lines, "\n"))
	}
	if m.Link != nil {
		blocks = append(blocks, m.Link.Label+":\n"+m.Link.URL)
	}
	if m.Note != "" {
		blocks = append(blocks, m.Note)
	}
	return strings.Join(blocks, "\n\n") + "\n"
}

// asHTML escapes everything it is given, also inside of attributes. The colours are those
// of the web app. There are no pictures and no style sheet, which many programs block.
func asHTML(m delivery.Message) string {
	const paragraph = `<p style="margin:0 0 16px">`
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><title>` + html.EscapeString(m.Title) + `</title></head>` +
		`<body style="margin:0;padding:24px;background:#ffffff;color:#2b2a26;font:16px/1.5 system-ui,-apple-system,'Segoe UI',sans-serif">` +
		`<div style="max-width:560px">`)
	for _, text := range m.Paragraphs {
		b.WriteString(paragraph + html.EscapeString(text) + "</p>")
	}
	if len(m.Fields) > 0 {
		b.WriteString(`<table style="margin:0 0 16px;border-collapse:collapse">`)
		for _, field := range m.Fields {
			b.WriteString(`<tr><th style="padding:2px 16px 2px 0;text-align:left;vertical-align:top;font-weight:600">` + html.EscapeString(field.Name) +
				`</th><td style="padding:2px 0;white-space:pre-wrap;word-break:break-word">` + html.EscapeString(field.Value) + `</td></tr>`)
		}
		b.WriteString("</table>")
	}
	if m.Link != nil {
		url := html.EscapeString(m.Link.URL)
		b.WriteString(paragraph + `<a href="` + url + `" style="display:inline-block;padding:10px 16px;background:#f7e08a;color:#2b2a26;` +
			`text-decoration:none;font-weight:600">` + html.EscapeString(m.Link.Label) + `</a></p>` +
			paragraph + `Or open this address:<br><a href="` + url + `" style="color:#2b2a26;word-break:break-all">` + url + `</a></p>`)
	}
	if m.Note != "" {
		b.WriteString(`<p style="margin:0;color:#6b6759;font-size:14px">` + html.EscapeString(m.Note) + "</p>")
	}
	b.WriteString("</div></body></html>\n")
	return b.String()
}
