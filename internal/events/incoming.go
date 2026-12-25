package events

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	// maxIncoming is the size of a body in bytes. The longest event needs less, also if every letter is escaped.
	maxIncoming = 32 << 10
	// maxOfAddress is how many events an address keeps in its folder. The oldest make room, because a program that sends releases should not
	// stop one day without anybody noticing.
	maxOfAddress = 500
	// maxEachDay is how many new ones it can send in 24 hours. So nobody with its secret can push out the earlier ones quickly.
	maxEachDay = 100
	maxKey     = 200
	// usedPrecision avoids a write for every request.
	usedPrecision = time.Minute
)

var (
	// errSecret answers alike for whatever is wrong with a secret, the folder or the person, so that it tells nothing.
	errSecret = &server.APIError{Status: http.StatusUnauthorized, Code: "invalid_secret",
		Message: "Send the secret of an address for events that works, in the header Authorization: Bearer or at the end of the address."}
	errTooOften = &server.APIError{Status: http.StatusTooManyRequests, Code: "too_many_requests",
		Message: "There were too many requests. Try again after the time in the header Retry-After."}
	errManyToday = &server.APIError{Status: http.StatusTooManyRequests, Code: "too_many_events",
		Message: fmt.Sprintf("This address sent %d new events in 24 hours, which is the limit.", maxEachDay)}
)

// incoming is what a program sends. What is missing stays as it was, if there is an event with the identifier.
type incoming struct {
	// ID is what the program calls the event. Sending it again changes the event.
	ID          *string `json:"id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	// Without a day and a time, a new one is now.
	moment
}

func (in *incoming) validate() error {
	in.Name = strings.TrimSpace(in.Name)
	err := checkOutside("name", in.Name, 1, maxName, false)
	if in.Description != nil {
		*in.Description = strings.TrimSpace(*in.Description)
		err = errors.Join(err, checkOutside("description", *in.Description, 0, maxDescription, true))
	}
	if in.ID != nil {
		err = errors.Join(err, checkOutside("id", *in.ID, 1, maxKey, false))
	}
	if in.Day != nil || in.At != nil {
		err = errors.Join(err, in.moment.validate())
	}
	return err
}

// unseen are signs that show nothing. Those that join letters, and those that choose how an emoji looks, are not here, because
// some languages and emoji need them.
var unseen = &unicode.RangeTable{
	R16: []unicode.Range16{
		{Lo: 0x00ad, Hi: 0x00ad, Stride: 1}, {Lo: 0x115f, Hi: 0x1160, Stride: 1}, {Lo: 0x180e, Hi: 0x180e, Stride: 1}, {Lo: 0x200b, Hi: 0x200b, Stride: 1},
		{Lo: 0x2028, Hi: 0x2029, Stride: 1}, {Lo: 0x2060, Hi: 0x206f, Stride: 1}, {Lo: 0x3164, Hi: 0x3164, Stride: 1}, {Lo: 0xfeff, Hi: 0xfeff, Stride: 1}, {Lo: 0xffa0, Hi: 0xffa0, Stride: 1},
	},
	R32: []unicode.Range32{{Lo: 0xe0000, Hi: 0xe01ef, Stride: 1}},
}

// flag is that of a part of a country, such as Scotland. It names the part with such signs.
var flag = regexp.MustCompile(`\x{1F3F4}[\x{E0030}-\x{E0039}\x{E0061}-\x{E007A}]{3,6}\x{E007F}`)

// checkOutside checks a text of a program. It refuses what is not seen and could make a text look like another one, such as
// signs that turn the direction of writing.
func checkOutside(field, value string, least, most int, severalLines bool) error {
	isHidden := func(c rune) bool {
		if severalLines && (c == '\n' || c == '\r' || c == '\t') {
			return false
		}
		return unicode.IsControl(c) || unicode.In(c, unicode.Bidi_Control, unseen)
	}
	if strings.ContainsFunc(flag.ReplaceAllString(value, ""), isHidden) {
		return server.Invalid("invalid_"+field, "The "+field+" has characters that nobody can see. Send plain text.")
	}
	return server.CheckText(field, value, least, most)
}

// refuse answers a request that comes too early.
func (s *Service) refuse(w http.ResponseWriter, r *http.Request, retryAfter int, err error) {
	w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
	s.fail(w, r, err)
}

// secretOf returns the secret of a request: from the end of the address if it is there, or from the header.
func secretOf(r *http.Request) (string, bool) {
	secret := r.PathValue("secret")
	if secret == "" {
		scheme, given, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		if !strings.EqualFold(scheme, "Bearer") {
			return "", false
		}
		secret = given
	}
	return secret, secretForm.MatchString(secret)
}

// receive takes one event of a program. A secret can add events to the folder of its address and change those that it sent
// itself, and nothing else. The answer is always empty, so it does not even tell whether there was one with the identifier. The
// secret is checked before anything of the body, and is in no log: the server logs the route and not the path.
func (s *Service) receive(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if wait := s.places.take(auth.AddressKey(server.ClientIP(ctx))); wait > 0 {
		s.refuse(w, r, wait, errTooOften)
		return
	}
	secret, isOne := secretOf(r)
	if !isOne {
		s.fail(w, r, errSecret)
		return
	}
	hash := hashSecret(secret)
	from, err := findSender(ctx, s.db, hash)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if wait := s.senders.take(from.id); wait > 0 {
		s.refuse(w, r, wait, errTooOften)
		return
	}
	var in incoming
	if !server.ReadJSON(w, r, &in) {
		return
	}
	if err = in.validate(); err == nil {
		err = store.InTx(ctx, s.db, func(tx pgx.Tx) error { return take(ctx, tx, from, hash, in) })
	}
	if errors.Is(err, errManyToday) {
		s.refuse(w, r, int(time.Hour.Seconds()), err)
		return
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("take an event of a program: %w", err))
		return
	}
	s.logger.LogAttrs(ctx, slog.LevelInfo, "event of a program saved", append(server.RequestAttrs(ctx), slog.String("event_address_id", from.id))...)
	w.WriteHeader(http.StatusNoContent)
}

// sender is an address whose secret came with a request.
type sender struct{ id, name, ownerID, folderID string }

type rowReader interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// findSender returns errSecret unless the address works now.
func findSender(ctx context.Context, db rowReader, hash []byte) (from sender, err error) {
	var state addressState
	err = db.QueryRow(ctx, "SELECT a.id::text, a.name, u.id::text, coalesce(a.folder_id::text, ''), "+stateOfAddress+`
		FROM plotgres.event_addresses a JOIN plotgres.users u ON u.id = a.owner_id WHERE a.secret_hash = $1`, hash).Scan(&from.id, &from.name, &from.ownerID, &from.folderID, &state)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && state != addressWorks {
		return sender{}, errSecret
	}
	if err != nil {
		return sender{}, fmt.Errorf("find an address for events: %w", err)
	}
	return from, nil
}

// take saves an event. It locks in the order in which everybody does: the person, the folder, the address, the event. Then it
// asks again whether all of them are as before.
func take(ctx context.Context, tx pgx.Tx, from sender, hash []byte, in incoming) error {
	for _, lock := range []struct{ sql, id string }{
		{"SELECT FROM plotgres.users WHERE id = $1 FOR SHARE", from.ownerID},
		{"SELECT FROM plotgres.folders WHERE id = $1 FOR KEY SHARE", from.folderID},
		{"SELECT FROM plotgres.event_addresses WHERE id = $1 FOR UPDATE", from.id}, // Two requests of one program come one after the other.
	} {
		if _, err := tx.Exec(ctx, lock.sql, lock.id); err != nil {
			return fmt.Errorf("lock for an event of a program: %w", err)
		}
	}
	now, err := findSender(ctx, tx, hash)
	if err != nil {
		return err
	}
	if now != from {
		return errSecret
	}
	_, err = tx.Exec(ctx, "UPDATE plotgres.event_addresses SET last_used_at = now() WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - $2::interval)", from.id, usedPrecision)
	if err != nil {
		return fmt.Errorf("record the use of an address for events: %w", err)
	}
	if in.ID != nil {
		if isThere, err := changeOwn(ctx, tx, from, in); isThere || err != nil {
			return err
		}
	}
	var today int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM plotgres.chart_events WHERE address_id = $1 AND created_at > now() - interval '1 day'", from.id).Scan(&today); err != nil {
		return fmt.Errorf("count events of a program: %w", err)
	}
	if today >= maxEachDay {
		return errManyToday
	}
	// What somebody moved to another folder is not its own any more.
	err = deleteOf(ctx, tx, `e.id IN (SELECT o.id FROM plotgres.chart_events o WHERE o.address_id = $1 AND o.folder_id = $2 ORDER BY o.created_at DESC, o.id OFFSET $3)`, from.id, from.folderID, maxOfAddress-1)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO plotgres.chart_events (folder_id, owner_id, address_id, address_key, name, description, happened_on, happened_at)
		VALUES ($1, $2, $3, $4, $5, coalesce($6, ''), $7::text::date, CASE WHEN $7::text IS NULL THEN coalesce($8::timestamptz, now()) END)`,
		from.folderID, from.ownerID, from.id, in.ID, in.Name, in.Description, in.Day, in.At)
	if err != nil {
		return fmt.Errorf("add an event of a program: %w", err)
	}
	return nil
}

// changeOwn changes the event of an address that has this identifier, if there is one. Visitors do not see it any more then:
// somebody chose what it said before, and nobody has read what it says now.
func changeOwn(ctx context.Context, tx pgx.Tx, from sender, in incoming) (isThere bool, err error) {
	var id, name string
	err = tx.QueryRow(ctx, "SELECT id::text, name FROM plotgres.chart_events WHERE address_id = $1 AND address_key = $2 AND folder_id = $3 FOR UPDATE", from.id, in.ID, from.folderID).Scan(&id, &name)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("find an event of a program: %w", err)
	}
	tag, err := tx.Exec(ctx, `
		UPDATE plotgres.chart_events e SET name = n.name, description = n.description, happened_on = n.happened_on, happened_at = n.happened_at, updated_at = now()
		FROM (SELECT $2::text AS name, coalesce($3, description) AS description,
				CASE WHEN $6 THEN $4::text::date ELSE happened_on END AS happened_on, CASE WHEN $6 THEN $5::timestamptz ELSE happened_at END AS happened_at
			FROM plotgres.chart_events WHERE id = $1) n
		WHERE e.id = $1 AND (e.name, e.description, e.happened_on, e.happened_at) IS DISTINCT FROM (n.name, n.description, n.happened_on, n.happened_at)`,
		id, in.Name, in.Description, in.Day, in.At, in.Day != nil || in.At != nil)
	if err != nil {
		return true, fmt.Errorf("change an event of a program: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return true, nil // It was sent twice.
	}
	var chosen int64
	for _, o := range []Outside{Links, Embeds} {
		gone, err := tx.Exec(ctx, "DELETE FROM "+o.table+" WHERE event_id = $1", id)
		if err != nil {
			return true, fmt.Errorf("take an event from visitors: %w", err)
		}
		chosen += gone.RowsAffected()
	}
	if chosen == 0 {
		return true, nil
	}
	return true, audit.Record(ctx, tx, audit.Event{Action: audit.PublicEventChanged, Target: audit.ChartEvent(id, name),
		Changes: []audit.Change{{Field: "event_address", New: &from.name}}})
}
