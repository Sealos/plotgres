package webhooks

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/delivery"
)

// bodyVersion is a promise to whoever reads the messages. New fields can come without
// another version. Whatever removes one or changes what it means needs the next.
// docs/webhooks.md describes the body.
const bodyVersion = 1

type body struct {
	Version int `json:"version"`
	// ID is that of the header webhook-id.
	ID string `json:"id"`
	// Type is alert, report or test.
	Type string `json:"type"`
	// Alert and Report are there only for their type.
	Alert      *alertBody    `json:"alert,omitempty"`
	Report     *reportBody   `json:"report,omitempty"`
	Title      string        `json:"title"`
	Heading    string        `json:"heading,omitempty"`
	Paragraphs []string      `json:"paragraphs"`
	Fields     []fieldBody   `json:"fields"`
	Sections   []sectionBody `json:"sections"`
	Link       *linkBody     `json:"link"`
	Note       string        `json:"note"`
}

type alertBody struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	State     string    `json:"state"`
	CheckedAt time.Time `json:"checked_at"`
	// Value is a text, so that no digit of a large number is lost. It is null if there is none
	// or if the owner of the alert does not send it.
	Value *string `json:"value"`
}

type reportBody struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	RanAt time.Time `json:"ran_at"`
}

type fieldBody struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type linkBody struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type sectionBody struct {
	// Group is the name of what begins with this section, such as a tab of a dashboard.
	Group   string       `json:"group,omitempty"`
	Title   string       `json:"title"`
	Text    string       `json:"text,omitempty"`
	Figures []figureBody `json:"figures,omitempty"`
	Trend   string       `json:"trend,omitempty"`
	Table   *tableBody   `json:"table,omitempty"`
	Note    string       `json:"note,omitempty"`
}

type figureBody struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	// Row says from which of several rows the number is.
	Row    string `json:"row,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type tableBody struct {
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
	// Omitted says in words which rows and columns are not here. It is empty if all are.
	Omitted string `json:"omitted,omitempty"`
}

// write returns the request for a message.
func write(channel string, m delivery.Message, to config.Webhook, now time.Time) ([]byte, http.Header, error) {
	header := http.Header{}
	if channel == delivery.Teams {
		content, err := json.Marshal(card(m))
		if err != nil {
			return nil, nil, fmt.Errorf("write a message to Teams: %w", err)
		}
		return content, header, nil
	}
	content, err := json.Marshal(describe(m))
	if err != nil {
		return nil, nil, fmt.Errorf("write a message to a webhook: %w", err)
	}
	key, ok := config.SigningKey(string(to.SigningSecret.Reveal()))
	if !ok {
		return nil, nil, errUnreadable
	}
	timestamp := strconv.FormatInt(now.Unix(), 10)
	header.Set("Webhook-Id", m.ID)
	header.Set("Webhook-Timestamp", timestamp)
	header.Set("Webhook-Signature", sign(key, m.ID, timestamp, content))
	return content, header, nil
}

// sign follows https://www.standardwebhooks.com, for which there are libraries in many
// languages. The time is signed too, so nobody can send an old message again as a new one.
func sign(key []byte, id, timestamp string, content []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + timestamp + "."))
	mac.Write(content)
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func describe(m delivery.Message) body {
	b := body{Version: bodyVersion, ID: m.ID, Type: "test", Title: m.Title, Heading: m.Heading, Paragraphs: append([]string{}, m.Paragraphs...),
		Fields: []fieldBody{}, Sections: []sectionBody{}, Note: m.Note}
	if about := m.About; about != nil {
		b.Type = string(about.Kind)
		switch about.Kind { //nolint:exhaustive // Nothing else is sent to a webhook.
		case delivery.Alert:
			b.Alert = &alertBody{ID: about.ID, Name: about.Name, State: about.State, CheckedAt: about.Time.UTC()}
			if about.Value != "" {
				b.Alert.Value = &about.Value
			}
		case delivery.Report:
			b.Report = &reportBody{ID: about.ID, Name: about.Name, RanAt: about.Time.UTC()}
		}
	}
	for _, f := range m.Fields {
		b.Fields = append(b.Fields, fieldBody(f))
	}
	if m.Link != nil {
		b.Link = (*linkBody)(m.Link)
	}
	for _, s := range m.Sections {
		section := sectionBody{Group: s.Group, Title: s.Title, Text: s.PlainText(), Trend: s.TrendNote, Note: s.Note}
		for _, f := range s.Figures {
			section.Figures = append(section.Figures, figureBody{f.Name, f.Value, f.Row, f.Detail})
		}
		if t := s.Table; t != nil {
			section.Table = &tableBody{Columns: []string{}, Rows: t.Rows, Omitted: t.Rest(len(t.Rows), len(t.Columns))}
			for _, column := range t.Columns {
				section.Table.Columns = append(section.Table.Columns, column.Name)
			}
		}
		b.Sections = append(b.Sections, section)
	}
	return b
}
