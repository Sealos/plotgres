package email

import (
	"fmt"
	"html"
	"slices"
	"strings"

	"github.com/Sealos/plotgres/internal/delivery"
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
func writeSection(b *strings.Builder, s delivery.Section) {
	const quiet = `<p class="quiet" style="margin:8px 0 0;color:#6b6759;font-size:14px">`
	text := func(open, text string) {
		if text != "" {
			b.WriteString(open + html.EscapeString(text) + "</p>")
		}
	}
	b.WriteString(`<div class="line" style="margin:0 0 24px;padding:16px 0 0;border-top:1px solid #e3decd">`)
	if s.Title != "" {
		b.WriteString(`<h2 style="margin:0 0 8px;font-size:17px;line-height:1.35">` + html.EscapeString(s.Title) + "</h2>")
	}
	text(`<p style="margin:0;white-space:pre-wrap">`, s.Text)
	for _, f := range s.Figures {
		b.WriteString(`<div style="display:inline-block;margin:0 32px 8px 0;vertical-align:top"><div class="quiet" style="color:#6b6759;font-size:14px">` +
			html.EscapeString(f.Name) + `</div><div`)
		ground := ""
		if color := grounds[f.Look.Color]; color != "" {
			b.WriteString(` class="` + f.Look.Color + `"`)
			ground = ";padding:0 6px;background:" + color
		}
		b.WriteString(` style="font-size:30px;line-height:1.25;font-weight:600` + ground + `">` + valueOf(f.Value, f.Look) + `</div>`)
		if f.Detail != "" {
			b.WriteString(`<div class="quiet" style="color:#6b6759;font-size:14px">` + html.EscapeString(f.Detail) + `</div>`)
		}
		b.WriteString("</div>")
	}
	if s.Trend != "" {
		writeTrend(b, s.Trend)
		text(`<p class="quiet" style="margin:0 0 8px;color:#6b6759;font-size:14px">`, s.TrendNote)
	}
	if s.Table != nil {
		if len(s.Table.Rows) > 0 {
			writeTable(b, s.Table)
		}
		text(quiet, s.Table.Rest(len(s.Table.Rows), len(s.Table.Columns)))
	}
	text(quiet, s.Note)
	text(quiet, s.FileNote)
	b.WriteString("</div>")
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

func writeTable(b *strings.Builder, t *delivery.Table) {
	cell := func(name, text string, right bool, look delivery.Look) {
		b.WriteString("<" + name)
		if ground := grounds[look.Color]; ground != "" {
			b.WriteString(` class="` + look.Color + `" bgcolor="` + ground + `"`)
		}
		if right {
			b.WriteString(` align="right" nowrap`)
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
	if len(t.Bars) > 0 {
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
		if i < len(t.Bars) {
			b.WriteString(`<td width="120" valign="middle" style="border-top:1px solid #e3decd">`)
			if width := int(t.Bars[i]*100 + 0.5); width > 0 {
				fmt.Fprintf(b, `<table aria-hidden="true" width="%d%%" cellpadding="0" cellspacing="0"><tr><td bgcolor="#e8c33c" height="10" style="border:0;font-size:1px;line-height:10px">&nbsp;</td></tr></table>`, width)
			}
			b.WriteString("</td>")
		}
		b.WriteString("</tr>")
	}
	b.WriteString("</table></div>")
}
