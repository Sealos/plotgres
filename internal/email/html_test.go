package email

import (
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/delivery"
)

const hostile = `</td><script>alert(1)</script>"'&`

func longMessage() delivery.Message {
	return delivery.Message{Title: hostile, Heading: hostile, Fields: []delivery.Field{{Name: hostile, Value: hostile}},
		Sections: []delivery.Section{
			{Title: hostile, Text: hostile + "\nsecond line"},
			{Title: "Figures", Figures: []delivery.Figure{{Name: hostile, Value: hostile, Detail: hostile}}, Trend: "▁█", TrendNote: hostile},
			{Title: "Table", Table: &delivery.Table{Columns: []delivery.Column{{Name: hostile}, {Name: "n", Right: true}}, Rows: [][]string{{hostile, "10"}, {"x", "5"}},
				Bars: []float64{1, 0}, Total: 3}, Note: hostile, FileNote: hostile},
		},
		Link: &delivery.Link{Label: "Open", URL: "https://plotgres.example.com/dashboards/1?a=b&c=%22"}, Note: hostile}
}

func TestSectionsAsHTML(t *testing.T) {
	page := HTML(longMessage())
	for _, refused := range []string{"<script", `"'&`, "<img", "url(", "@import", "http-equiv"} {
		if strings.Contains(page, refused) {
			t.Errorf("the page has %q", refused)
		}
	}
	for _, want := range []string{"prefers-color-scheme:dark", "white-space:pre-wrap", "The first 2 of 3 rows.", `width="100%"`, `<td align="right" nowrap`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %q", want)
		}
	}
	// What a tag opens, it closes.
	for _, tag := range []string{"table", "tr", "td", "th", "div", "p", "h1", "h2"} {
		if opened, closed := strings.Count(page, "<"+tag+" ")+strings.Count(page, "<"+tag+">"), strings.Count(page, "</"+tag+">"); opened != closed {
			t.Errorf("%s is opened %d times and closed %d times", tag, opened, closed)
		}
	}
	if short := HTML(delivery.Message{Title: "x", Paragraphs: []string{"y"}}); strings.Contains(short, "<style") {
		t.Error("a short message has a style sheet")
	}
}

func TestFiguresHaveTheirLook(t *testing.T) {
	page := HTML(delivery.Message{Title: "x", Sections: []delivery.Section{{Figures: []delivery.Figure{
		{Name: "a", Value: "5", Look: delivery.Look{Color: "red", Address: `https://example.org/?a=1&b="`}}, {Name: "b", Value: "6"}, {Name: "c", Value: "7", Look: delivery.Look{Color: hostile}},
	}}}})
	for _, want := range []string{`class="red" style="font-size:30px;line-height:1.25;font-weight:600;padding:0 6px;background:#fbe9e6"><a `, `href="https://example.org/?a=1&amp;b=&#34;">5</a></div>`, `font-weight:600">6</div>`, `font-weight:600">7</div>`} {
		if !strings.Contains(page, want) {
			t.Errorf("no %q in %s", want, page)
		}
	}
}

func TestSectionsAsText(t *testing.T) {
	text := Text(longMessage())
	for _, want := range []string{"Table\n=====\n", "\nsecond line", "The first 2 of 3 rows.", "\nx" + strings.Repeat(" ", 35) + "5\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
}

func TestFiles(t *testing.T) {
	m := longMessage()
	content := "a,b\r\n" + strings.Repeat("ä,1\r\n", 100)
	m.Files = []delivery.File{{Name: `Umsätze "2026".csv`, Content: []byte(content)}, {Name: "b.csv", Content: []byte("n\r\n")}}
	parsed, err := mail.ReadMessage(strings.NewReader(string(write(mail.Address{Address: "p@example.com"}, "a@example.com", m, time.Now()))))
	if err != nil {
		t.Fatal(err)
	}
	kind, parameters, err := mime.ParseMediaType(parsed.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/mixed" {
		t.Fatalf("%s %v", kind, err)
	}
	parts := multipart.NewReader(parsed.Body, parameters["boundary"])
	first, err := parts.NextPart()
	if err != nil || !strings.HasPrefix(first.Header.Get("Content-Type"), "multipart/alternative") {
		t.Fatalf("%v %v", first, err)
	}
	for _, want := range m.Files {
		part, err := parts.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := io.ReadAll(part)
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.Lines(string(encoded)) {
			if len(line) > 78 {
				t.Errorf("a line has %d bytes", len(line))
			}
		}
		decoded, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(string(encoded), "\r\n", ""))
		if err != nil || string(decoded) != string(want.Content) || part.FileName() != want.Name {
			t.Errorf("%s: %q %v", part.FileName(), decoded, err)
		}
	}
	if _, err := parts.NextPart(); err != io.EOF {
		t.Errorf("after the files: %v", err)
	}
}
