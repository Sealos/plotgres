// Package recipients checks to whom the work of a person sends messages, such as an alert.
// The channels decide what a recipient is, and which ones may be used.
package recipients

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/email"
	"github.com/Sealos/plotgres/internal/server"
)

// most keeps one alert or report from writing to many people at once.
const most = 10

// Recipient is who gets messages, for example an address of the channel email. It is also
// the form in which the API has it.
type Recipient struct {
	Channel   string `json:"channel"`
	Recipient string `json:"recipient"`
}

// Check returns the recipients as they are stored, each once, or an APIError. what is what
// has them, such as "An alert". It can read the metadata database, so call it before a
// transaction starts.
func Check(ctx context.Context, outbox *delivery.Outbox, given []Recipient, what string) ([]Recipient, error) {
	if len(given) > most {
		return nil, server.Invalid("too_many_destinations", fmt.Sprintf("%s can have at most %d recipients.", what, most))
	}
	unique := []Recipient{}
	for _, r := range given {
		if r.Channel == delivery.Email {
			if !outbox.Has(delivery.Email) {
				return nil, email.ErrNotConfigured
			}
			address, ok := email.ParseAddress(r.Recipient)
			if !ok {
				return nil, server.Invalid("invalid_recipient", "Enter an email address such as name@example.com.")
			}
			r.Recipient = address
		}
		if !outbox.Has(r.Channel) {
			return nil, server.Invalid("invalid_channel", "Plotgres is not set up to send messages through this channel.")
		}
		if accepted, err := outbox.Accepts(ctx, delivery.Destination(r)); err != nil {
			return nil, err
		} else if !accepted {
			return nil, refused(r)
		}
		if !slices.Contains(unique, r) {
			unique = append(unique, r)
		}
	}
	return unique, nil
}

// refused has a code for each channel, so that a form can tell them apart.
func refused(r Recipient) error {
	switch {
	case r.Channel == delivery.Teams:
		return server.Invalid("channel_not_allowed", "The settings of Plotgres do not allow messages to "+r.Recipient+" in Teams.")
	case r.Channel == delivery.Webhook:
		return server.Invalid("channel_not_allowed", "The settings of Plotgres do not allow messages to the webhook "+r.Recipient+".")
	case r.Channel != delivery.Slack:
		return server.Invalid("recipient_not_allowed", "The settings of Plotgres do not allow messages to "+r.Recipient+".")
	case r.Recipient == delivery.SlackWebhook:
		return server.Invalid("channel_not_allowed", "The settings of Plotgres do not allow messages to the channel of the webhook any more.")
	}
	return server.Invalid("channel_not_allowed", "The settings of Plotgres do not allow messages to "+r.Recipient+" in Slack.")
}

// Text is how the audit log has the recipients.
func Text(all []Recipient) string {
	names := make([]string, len(all))
	for i, r := range all {
		names[i] = r.Channel + ": " + r.Recipient
	}
	slices.Sort(names)
	return strings.Join(names, ", ")
}

// Message is what became of a message to a recipient.
type Message struct {
	Recipient
	Status string `json:"status"` // as in the list of deliveries
	// Error is why it was not sent, for administrators. It can name the mail server.
	Error *string `json:"error,omitempty"`
}

// Messages returns the messages of a kind about each of these subjects, as the current user
// may see them. They are deleted earlier than what they are about, after 30 days.
func Messages(ctx context.Context, db access.DB, kind delivery.Kind, subjectIDs []string) (map[string][]Message, error) {
	var (
		all   = map[string][]Message{}
		id    string
		m     Message
		admin = server.CurrentUser(ctx).Role == server.RoleAdministrator
	)
	// The kind is not a parameter, because then the index could not be used.
	rows, _ := db.Query(ctx, `
		SELECT subject_id::text, channel, recipient, status, error FROM plotgres.deliveries
		WHERE kind = '`+string(kind)+`' AND subject_id = ANY ($1::uuid[]) ORDER BY channel, recipient, id`, subjectIDs)
	_, err := pgx.ForEachRow(rows, []any{&id, &m.Channel, &m.Recipient.Recipient, &m.Status, &m.Error}, func() error {
		if !admin {
			m.Error = nil
		}
		all[id] = append(all[id], m)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list the messages about something: %w", err)
	}
	return all, nil
}
