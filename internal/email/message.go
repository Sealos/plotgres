package email

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Sealos/plotgres/internal/delivery"
)

// write returns the message as it is sent, as plain text and as HTML. Nothing in it can
// start another header: addresses and the title are encoded, and the rest is in the body.
func write(from mail.Address, recipient string, m delivery.Message, at time.Time) []byte {
	// The two forms of the text are one part beside the files, if there are any.
	_, domain, _ := strings.Cut(from.Address, "@")
	texts, textType := alternatives(m, domain)
	content, contentType := texts, textType
	if len(m.Files) > 0 {
		content, contentType = withFiles(texts, textType, m.Files)
	}
	var out bytes.Buffer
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
		{"Content-Type", contentType},
	} {
		fmt.Fprintf(&out, "%s: %s\r\n", header[0], header[1])
	}
	out.WriteString("\r\n")
	out.Write(content)
	return out.Bytes()
}

// alternatives returns the text in both forms, and the type of that. Nothing in it can fail,
// because it writes to memory. The pictures belong to the HTML, which names them by an identifier: no program has to load
// them from anywhere, so nobody learns when a message is opened.
func alternatives(m delivery.Message, domain string) (content []byte, contentType string) {
	var out bytes.Buffer
	parts := multipart.NewWriter(&out)
	writeText := func(parts *multipart.Writer, kind, text string) {
		w, _ := parts.CreatePart(textproto.MIMEHeader{
			"Content-Type": {kind + "; charset=utf-8"}, "Content-Transfer-Encoding": {"quoted-printable"},
		})
		encoder := quotedprintable.NewWriter(w)
		_, _ = encoder.Write([]byte(text))
		_ = encoder.Close()
	}
	writeText(parts, "text/plain", Text(m)) // The best one comes last.
	name := rand.Text()
	identifier := func(number int) string { return fmt.Sprintf("picture-%d.%s@%s", number, name, domain) }
	var pictures []*delivery.Picture
	page := htmlWith(m, func(p *delivery.Picture) string {
		pictures = append(pictures, p)
		return "cid:" + identifier(len(pictures))
	})
	if len(pictures) == 0 {
		writeText(parts, "text/html", page)
	} else {
		var both bytes.Buffer
		related := multipart.NewWriter(&both)
		writeText(related, "text/html", page)
		for i, p := range pictures {
			w, _ := related.CreatePart(textproto.MIMEHeader{
				"Content-Type": {"image/png"}, "Content-Transfer-Encoding": {"base64"}, "Content-Id": {"<" + identifier(i+1) + ">"},
				"Content-Disposition": {fmt.Sprintf(`inline; filename="chart-%d.png"`, i+1)},
			})
			writeBase64(w, p.PNG)
		}
		_ = related.Close()
		w, _ := parts.CreatePart(textproto.MIMEHeader{"Content-Type": {`multipart/related; type="text/html"; boundary="` + related.Boundary() + `"`}})
		_, _ = w.Write(both.Bytes())
	}
	_ = parts.Close()
	return out.Bytes(), `multipart/alternative; boundary="` + parts.Boundary() + `"`
}

// writeBase64 writes lines of the length that mail servers accept.
func writeBase64(w io.Writer, content []byte) {
	const line = 57 // bytes, which are 76 characters
	for rest := content; len(rest) > 0; rest = rest[min(line, len(rest)):] {
		_, _ = w.Write(append(base64.StdEncoding.AppendEncode(nil, rest[:min(line, len(rest))]), '\r', '\n'))
	}
}

func withFiles(texts []byte, textType string, files []delivery.File) (content []byte, contentType string) {
	var out bytes.Buffer
	parts := multipart.NewWriter(&out)
	w, _ := parts.CreatePart(textproto.MIMEHeader{"Content-Type": {textType}})
	_, _ = w.Write(texts)
	for _, file := range files {
		w, _ := parts.CreatePart(textproto.MIMEHeader{
			"Content-Type": {"text/csv; charset=utf-8; header=present"}, "Content-Transfer-Encoding": {"base64"},
			"Content-Disposition": {mime.FormatMediaType("attachment", map[string]string{"filename": file.Name})},
		})
		writeBase64(w, file.Content)
	}
	_ = parts.Close()
	return out.Bytes(), `multipart/mixed; boundary="` + parts.Boundary() + `"`
}

// maxCellInText is how wide a column of a table is in plain text.
const maxCellInText = 40

// Text returns a message as plain text.
func Text(m delivery.Message) string {
	var blocks []string
	if m.Heading != "" {
		blocks = append(blocks, m.Heading)
	}
	blocks = append(blocks, m.Paragraphs...)
	if len(m.Fields) > 0 {
		lines := make([]string, len(m.Fields))
		for i, field := range m.Fields {
			lines[i] = field.Name + ": " + field.Value
		}
		blocks = append(blocks, strings.Join(lines, "\n"))
	}
	for _, section := range m.Sections {
		blocks = append(blocks, sectionText(section))
	}
	if m.Link != nil {
		blocks = append(blocks, m.Link.Label+":\n"+m.Link.URL)
	}
	if m.Note != "" {
		blocks = append(blocks, m.Note)
	}
	return strings.Join(blocks, "\n\n") + "\n"
}

func sectionText(s delivery.Section) string {
	var lines []string
	add := func(text string) {
		if text != "" {
			lines = append(lines, text)
		}
	}
	if s.Group != "" {
		lines = append(lines, s.Group, strings.Repeat("#", utf8.RuneCountInString(s.Group)), "")
	}
	if s.Title != "" {
		lines = append(lines, s.Title, strings.Repeat("=", utf8.RuneCountInString(s.Title)))
	}
	add(s.PlainText())
	for _, f := range s.Figures {
		add(f.Name + ": " + f.Value)
		add(f.Row)
		add(f.Detail)
	}
	add(s.Trend)
	add(s.TrendNote)
	if s.Table != nil {
		if len(s.Table.Rows) > 0 {
			add(s.Table.Text(len(s.Table.Rows), len(s.Table.Columns), maxCellInText))
		}
		add(s.Table.Rest(len(s.Table.Rows), len(s.Table.Columns)))
	}
	add(s.Note)
	add(s.FileNote)
	return strings.Join(lines, "\n")
}

// HTML returns a message as a page, see html.go for the longer ones. It escapes everything it is given, also inside of attributes. The colours are those
// of the web app. Pictures are in the page itself, for where it is shown alone. In a message they are parts of their own, because
// many mail programs show no others.
func HTML(m delivery.Message) string {
	return htmlWith(m, func(p *delivery.Picture) string {
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(p.PNG)
	})
}

// htmlWith asks for the address of each picture, in their order.
func htmlWith(m delivery.Message, addressOf func(*delivery.Picture) string) string {
	const paragraph = `<p style="margin:0 0 16px">`
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><title>` + html.EscapeString(m.Title) + `</title>` + headOf(m) + `</head>` +
		`<body style="margin:0;padding:24px;background:#ffffff;color:#2b2a26;font:16px/1.5 system-ui,-apple-system,'Segoe UI',sans-serif">` +
		`<div style="max-width:` + widthOf(m) + `">`)
	if m.Heading != "" {
		b.WriteString(`<h1 style="margin:0 0 8px;font-size:24px;line-height:1.25">` + html.EscapeString(m.Heading) + "</h1>")
	}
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
	for _, section := range m.Sections {
		writeSection(&b, section, addressOf)
	}
	if m.Link != nil {
		url := html.EscapeString(m.Link.URL)
		b.WriteString(paragraph + `<a href="` + url + `" style="display:inline-block;padding:10px 16px;background:#f7e08a;color:#2b2a26;` +
			`text-decoration:none;font-weight:600">` + html.EscapeString(m.Link.Label) + `</a></p>` +
			paragraph + `Or open this address:<br><a href="` + url + `" class="ink" style="color:#2b2a26;word-break:break-all">` + url + `</a></p>`)
	}
	if m.Note != "" {
		b.WriteString(`<p class="quiet" style="margin:0;color:#6b6759;font-size:14px">` + html.EscapeString(m.Note) + "</p>")
	}
	b.WriteString("</div></body></html>\n")
	return b.String()
}
