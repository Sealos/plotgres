package email

import (
	"fmt"
	"html"
	"slices"
	"strings"

	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/richtext"
)

// darkColors are only for messages with sections. Programs that ignore them show the light
// ones, which are complete, because the ground has a colour too. Everything else of the look
// is beside each element.
const darkColors = `<meta name="color-scheme" content="light dark"><meta name="supported-color-schemes" content="light dark"><style>` +
	`@media (prefers-color-scheme:dark){body{background:#1f1e1a!important;color:#eceadf!important}.ink{color:#eceadf!important}` +
	`.quiet{color:#b0ac9b!important}.red{background:#3d221f!important}.orange{background:#40270f!important}.green{background:#1c3424!important}` +
	`.blue{background:#1d2d47!important}.gray{background:#38342e!important}.cell-link{color:#fbe38e!important}.line,.line td,.line th{border-color:#45423a!important}}</style>`

func headOf(m delivery.Message) string {
	if len(m.Sections) == 0 {
		return ""
	}
	return `<meta name="viewport" content="width=device-width,initial-scale=1">` + darkColors
}

// widthOf leaves more room for tables.
func widthOf(m delivery.Message) string {
	if len(m.Sections) == 0 {
		return "560px"
	}
	return "720px"
}

// writeSection keeps the cells of tables short, because some programs cut a message after about
// 100 KB. Tables have attributes where Outlook does not know the styles.
func writeSection(b *strings.Builder, s delivery.Section, addressOf func(*delivery.Picture) string) {
	const quiet = `<p class="quiet" style="margin:8px 0 0;color:#6b6759;font-size:14px">`
	text := func(open, text string) {
		if text != "" {
			b.WriteString(open + html.EscapeString(text) + "</p>")
		}
	}
	if s.Group != "" {
		b.WriteString(`<h2 style="margin:32px 0 16px;font-size:20px;line-height:1.3">` + html.EscapeString(s.Group) + "</h2>")
	}
	b.WriteString(`<div class="line" style="margin:0 0 24px;padding:16px 0 0;border-top:1px solid #e3decd">`)
	if s.Title != "" {
		b.WriteString(`<h2 style="margin:0 0 8px;font-size:17px;line-height:1.35">` + html.EscapeString(s.Title) + "</h2>")
	}
	if s.Formatted {
		writeText(b, s.Text, s.Origin)
	} else {
		text(`<p style="margin:0;white-space:pre-wrap">`, s.Text)
	}
	for _, f := range s.Figures {
		b.WriteString(`<div style="display:inline-block;margin:0 32px 8px 0;vertical-align:top"><div class="quiet" style="color:#6b6759;font-size:14px">` +
			html.EscapeString(f.Name) + `</div><div`)
		ground := ""
		if color := grounds[f.Look.Color]; color != "" {
			b.WriteString(` class="` + f.Look.Color + `"`)
			ground = ";padding:0 6px;background:" + color
		}
		b.WriteString(` style="font-size:30px;line-height:1.25;font-weight:600` + ground + `">` + valueOf(f.Value, f.Look) + `</div>`)
		if f.Row != "" {
			b.WriteString(`<div style="font-size:14px;font-weight:600">` + html.EscapeString(f.Row) + `</div>`)
		}
		if f.Detail != "" {
			b.WriteString(`<div class="quiet" style="color:#6b6759;font-size:14px">` + html.EscapeString(f.Detail) + `</div>`)
		}
		b.WriteString("</div>")
	}
	if s.Picture != nil {
		writePicture(b, s.Picture, addressOf(s.Picture))
		text(`<p class="quiet" style="margin:0 0 8px;color:#6b6759;font-size:14px">`, s.Picture.Note)
	}
	if s.Trend != "" {
		if s.Picture == nil {
			writeTrend(b, s.Trend)
		}
		text(`<p class="quiet" style="margin:0 0 8px;color:#6b6759;font-size:14px">`, s.TrendNote)
	}
	if s.Table != nil {
		if len(s.Table.Rows) > 0 {
			writeTable(b, s.Table, s.Picture == nil)
		}
		text(quiet, s.Table.Rest(len(s.Table.Rows), len(s.Table.Columns)))
	}
	text(quiet, s.Note)
	text(quiet, s.FileNote)
	b.WriteString("</div>")
}

// writePicture leaves the colours of the text to the page, because a program that shows no pictures writes the alternative
// text in their place. The picture has a ground of its own, so it can be read on a dark one too.
func writePicture(b *strings.Builder, p *delivery.Picture, address string) {
	fmt.Fprintf(b, `<img class="ink" src="%s" width="%d" height="%d" alt="%s" style="display:block;width:100%%;max-width:%dpx;height:auto;margin:0 0 8px;border:0;border-radius:6px;color:#2b2a26;font-size:14px;line-height:1.4">`,
		html.EscapeString(address), p.Width, p.Height, html.EscapeString(p.Alt), p.Width)
}

// headingStyles are for the levels of headings in a text, which are below the title of its card.
var headingStyles = [3]string{"font-size:20px;line-height:1.3", "font-size:17px;line-height:1.35", "font-size:15px;line-height:1.4"}

// writeText writes what somebody formatted. Every character of it is escaped, and the addresses of links are those that
// package richtext accepts.
func writeText(b *strings.Builder, text, origin string) {
	line := func(spans []richtext.Span) {
		for _, part := range richtext.Links(spans) {
			if part.Address != "" {
				b.WriteString(`<a href="` + html.EscapeString(richtext.Absolute(origin, part.Address)) + `" class="ink" style="color:#2b2a26">`)
			}
			for _, span := range part.Spans {
				open, end := "", ""
				for _, tag := range []struct {
					is   bool
					name string
				}{{span.Bold, "strong"}, {span.Italic, "em"}, {span.Code, "code"}} {
					if tag.is {
						open, end = open+"<"+tag.name+">", "</"+tag.name+">"+end
					}
				}
				b.WriteString(open + html.EscapeString(span.Text) + end)
			}
			if part.Address != "" {
				b.WriteString("</a>")
			}
		}
	}
	for _, block := range richtext.Parse(text) {
		switch block.Kind {
		case richtext.Heading:
			fmt.Fprintf(b, `<h%d style="margin:0 0 8px;%s">`, block.Level+2, headingStyles[block.Level-1])
			line(block.Lines[0])
			fmt.Fprintf(b, "</h%d>", block.Level+2)
		case richtext.Paragraph:
			b.WriteString(`<p style="margin:0 0 12px;white-space:pre-line">`)
			line(block.Lines[0])
			b.WriteString("</p>")
		case richtext.Bullets, richtext.Numbers:
			list := "ul"
			if block.Kind == richtext.Numbers {
				list = fmt.Sprintf(`ol start="%d"`, block.Start)
			}
			b.WriteString("<" + list + ` style="margin:0 0 12px;padding:0 0 0 24px;white-space:pre-line">`)
			for _, item := range block.Lines {
				b.WriteString("<li>")
				line(item)
				b.WriteString("</li>")
			}
			b.WriteString("</" + list[:2] + ">")
		}
	}
}

// writeTrend draws columns, because the block characters differ in size where a font lacks
// some of them. The height of a line is the only one that all programs respect.
func writeTrend(b *strings.Builder, trend string) {
	b.WriteString(`<table aria-hidden="true" width="100%" cellpadding="0" cellspacing="1" style="max-width:360px"><tr valign="bottom">`)
	marks := []rune(delivery.TrendMarks)
	for _, mark := range trend {
		fmt.Fprintf(b, `<td><div style="background:#e8c33c;font-size:1px;line-height:%dpx">&nbsp;</div></td>`, 4*(slices.Index(marks, mark)+1))
	}
	b.WriteString("</tr></table>")
}

// grounds are the colours of cells and figures, the same as in the app. The class changes them on a dark ground.
var grounds = map[string]string{"red": "#fbe9e6", "orange": "#fde8d8", "green": "#e2f1e6", "blue": "#e1ebfb", "gray": "#e6e3db"}

// valueOf is a value with its link, if it has one.
func valueOf(text string, look delivery.Look) string {
	if look.Address == "" {
		return html.EscapeString(text)
	}
	return `<a class="cell-link" style="color:#6b5200" href="` + html.EscapeString(look.Address) + `">` + html.EscapeString(text) + `</a>`
}

// writeTable has the bars of a table if there is no picture of them.
func writeTable(b *strings.Builder, t *delivery.Table, withBars bool) {
	bars := t.Bars
	if !withBars {
		bars = nil
	}
	cell := func(name, text string, right bool, look delivery.Look) {
		b.WriteString("<" + name)
		if ground := grounds[look.Color]; ground != "" {
			b.WriteString(` class="` + look.Color + `" bgcolor="` + ground + `"`)
		}
		if right && name == "td" {
			b.WriteString(` align="right" nowrap`)
		} else if right { // A long heading above short numbers has several lines, if the table would be too wide.
			b.WriteString(` align="right"`)
		} else if name == "th" {
			b.WriteString(` align="left"`)
		}
		b.WriteString(` style="border-top:1px solid #e3decd">`)
		b.WriteString(valueOf(text, look) + "</" + name + ">")
	}
	b.WriteString(`<div style="overflow-x:auto"><table class="line" cellpadding="6" cellspacing="0" style="font-size:14px;line-height:1.4"><tr valign="bottom">`)
	for _, column := range t.Columns {
		cell("th", column.Name, column.Right, delivery.Look{})
	}
	if len(bars) > 0 {
		b.WriteString(`<td width="120" style="border-top:1px solid #e3decd"></td>`)
	}
	b.WriteString("</tr>")
	for i, row := range t.Rows {
		b.WriteString(`<tr valign="top">`)
		for c, text := range row {
			var look delivery.Look
			if i < len(t.Looks) {
				look = t.Looks[i][c]
			}
			cell("td", text, t.Columns[c].Right, look)
		}
		if i < len(bars) {
			b.WriteString(`<td width="120" valign="middle" style="border-top:1px solid #e3decd">`)
			if width := int(bars[i]*100 + 0.5); width > 0 {
				fmt.Fprintf(b, `<table aria-hidden="true" width="%d%%" cellpadding="0" cellspacing="0"><tr><td bgcolor="#e8c33c" height="10" style="border:0;font-size:1px;line-height:10px">&nbsp;</td></tr></table>`, width)
			}
			b.WriteString("</td>")
		}
		b.WriteString("</tr>")
	}
	b.WriteString("</table></div>")
}
