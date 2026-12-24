package reports

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/server"
)

// maxLink is less than Slack and mail programs accept.
const maxLink = 1500

// link leads to a dashboard with the same filters. Values that are too long are left out.
func link(dashboardID string, filters []chosen) string {
	path, values := "/dashboards/"+dashboardID, url.Values{}
	for _, f := range filters {
		for _, value := range f.given {
			values.Add(f.Name, value)
		}
	}
	if query := values.Encode(); query != "" && len(query) <= maxLink {
		path += "?" + query
	}
	return path
}

// message puts the parts of a report together.
func (s *Service) message(name, owner string, parts []part) delivery.Message {
	begin := parts[0].Head
	m := delivery.Message{
		Title: name, Heading: begin.Dashboard, Paragraphs: []string{"Data from " + begin.At + "."}, Fields: begin.Filters,
		Link: &delivery.Link{Label: "Open the dashboard", URL: s.publicOrigin + begin.Link},
		Note: "This report belongs to " + owner + " in Plotgres, who decides where it is sent. You need an account there to open the link.",
	}
	if begin.Missing == 1 {
		m.Paragraphs = append(m.Paragraphs, fmt.Sprintf("1 of %d cards is missing. Its place below says why.", begin.Cards))
	} else if begin.Missing > 1 {
		m.Paragraphs = append(m.Paragraphs, fmt.Sprintf("%d of %d cards are missing. Their places below say why.", begin.Missing, begin.Cards))
	}
	for _, p := range parts[1:] {
		p.Section.Origin = s.publicOrigin
		m.Sections = append(m.Sections, p.Section)
		if p.File != nil {
			m.Files = append(m.Files, *p.File)
		}
	}
	return m
}

// compose writes the message with what a run found when it is sent. It returns
// delivery.ErrObsolete if nobody should get it any more: the report was changed, paused or
// given to someone else, the recipient was removed, an email should have files now or should not, the owner may
// not see any of it or send the dashboard any more, a connection does not allow it any more, or there is a newer
// one for the same recipient.
func (s *Service) compose(ctx context.Context, tx pgx.Tx, about delivery.Request) (delivery.Message, error) {
	err := lockForMessage(ctx, tx, about.SubjectID)
	if errors.Is(err, pgx.ErrNoRows) { // The report was deleted.
		return delivery.Message{}, delivery.ErrObsolete
	}
	if err != nil {
		return delivery.Message{}, fmt.Errorf("lock what a message is about: %w", err)
	}
	var (
		reportID string
		name     string
		ranAt    time.Time
		board    string
		count    int
		owner    server.User
		wanted   bool
	)
	// A statement of its own, which sees what others did until the locks were free.
	err = tx.QueryRow(ctx, `
		SELECT r.schedule_id::text, r.name, k.ran_at, r.dashboard_id::text, k.parts, u.id::text, u.name, u.role,
			u.active AND s.paused_at IS NULL AND s.suspended_at IS NULL AND s.owner_id = k.owner_id
				-- Whether there are files matters only to email. The other channels never get any.
				AND ($2 <> 'email' OR k.files = r.include_files)
				AND EXISTS (SELECT FROM plotgres.report_destinations d WHERE d.report_id = k.report_id AND d.channel = $2 AND d.recipient = $3)
				AND NOT EXISTS (SELECT FROM plotgres.deliveries n JOIN plotgres.report_runs later ON later.id = n.subject_id
					WHERE n.kind = 'report' AND later.report_id = k.report_id AND later.scheduled_for > k.scheduled_for AND n.channel = $2 AND n.recipient = $3)
		FROM plotgres.report_runs k
		JOIN plotgres.reports r ON r.schedule_id = k.report_id
		JOIN plotgres.schedules s ON s.id = k.report_id
		JOIN plotgres.users u ON u.id = s.owner_id
		WHERE k.id = $1`, about.SubjectID, about.To.Channel, about.To.Recipient).
		Scan(&reportID, &name, &ranAt, &board, &count, &owner.ID, &owner.Name, &owner.Role, &wanted)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !wanted {
		return delivery.Message{}, delivery.ErrObsolete
	}
	if err != nil {
		return delivery.Message{}, fmt.Errorf("find what a message is about: %w", err)
	}
	parts, err := s.read(ctx, tx, owner, board, about.SubjectID, count)
	if err != nil {
		return delivery.Message{}, err
	}
	m := s.message(name, owner.Name, parts)
	m.About = &delivery.About{Kind: delivery.Report, ID: reportID, Name: name, Time: ranAt}
	return m, nil
}

// read returns what a run found, if its owner may still see all of it.
func (s *Service) read(ctx context.Context, tx pgx.Tx, owner server.User, dashboardID, runID string, count int) ([]part, error) {
	rows, _ := tx.Query(ctx, `
		SELECT p.position, coalesce(p.connection_id::text, ''), coalesce(p.question_id::text, ''), coalesce(c.expose_user_identity, false), coalesce(c.forbid_stored_results, false), p.only_name, p.data
		FROM plotgres.report_contents p LEFT JOIN plotgres.connections c ON c.id = p.connection_id
		WHERE p.run_id = $1 ORDER BY p.position`, runID)
	var (
		parts    []part
		origins  []origin
		rule     []rules
		position int
		from     origin
		allowed  rules
		sealed   []byte
	)
	_, err := pgx.ForEachRow(rows, []any{&position, &from.connectionID, &from.questionID, &allowed.identity, &allowed.forbidden, &from.onlyName, &sealed}, func() error {
		p, ok := s.open(runID, position, count, sealed)
		if !ok {
			return delivery.ErrObsolete
		}
		parts, origins, rule = append(parts, p), append(origins, from), append(rule, allowed)
		return nil
	})
	if errors.Is(err, delivery.ErrObsolete) {
		return nil, delivery.ErrObsolete
	}
	if err != nil {
		return nil, fmt.Errorf("read the content of a report: %w", err)
	}
	if len(parts) != count || count == 0 || parts[0].Head == nil {
		return nil, delivery.ErrObsolete
	}
	v, err := viewerOf(ctx, tx, owner, dashboardID, origins)
	if errors.Is(err, access.ErrNotFound) {
		return nil, delivery.ErrObsolete
	}
	if err != nil {
		return nil, err
	}
	for i := range origins {
		if !v.maySee(origins[i], rule[i]) {
			return nil, delivery.ErrObsolete
		}
	}
	return parts, nil
}

// lockForMessage makes whoever changes or pauses the report of a run, or deactivates its owner,
// wait until the message is written. The order is that of a run that is recorded.
func lockForMessage(ctx context.Context, tx pgx.Tx, runID string) error {
	var reportID, ownerID string
	if err := tx.QueryRow(ctx, "SELECT report_id::text FROM plotgres.report_runs WHERE id = $1", runID).Scan(&reportID); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, "SELECT owner_id::text FROM plotgres.schedules WHERE id = $1 FOR SHARE", reportID).Scan(&ownerID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.reports WHERE schedule_id = $1 FOR SHARE", reportID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "SELECT FROM plotgres.users WHERE id = $1 FOR SHARE", ownerID)
	return err
}
