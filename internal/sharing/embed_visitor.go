package sharing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

// embedHeader has the token of an embed. Like that of a public link, it is never in an address that a server gets.
const embedHeader = "Plotgres-Embed"

// ErrEmbedExpired asks the page for a new token. It says nothing that the visitor could not read in the old one.
var ErrEmbedExpired = &server.APIError{Status: http.StatusUnauthorized, Code: "embed_expired", Message: "This has been open for too long. Load the page again."}

// keyUseInterval is how often the use of a key is noted at most.
const keyUseInterval = time.Minute

// usedKeys are the keys whose use this instance noted a moment ago.
type usedKeys struct {
	mu sync.Mutex
	at map[string]time.Time
}

// isDue reports whether the use of a key has to be noted now.
func (u *usedKeys) isDue(id string, now time.Time) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if last, known := u.at[id]; known && now.Sub(last) < keyUseInterval {
		return false
	}
	if u.at == nil || len(u.at) > 10*maxKeys { // Of keys that are deleted.
		u.at = map[string]time.Time{}
	}
	u.at[id] = now
	return true
}

// forEmbedded is forVisitor for whoever has a token of another site.
func (s *Service) forEmbedded(next func(http.ResponseWriter, *http.Request, visitedLink)) http.Handler {
	return s.visitedBy(s.findEmbed, next)
}

// logRefusal says why, for whoever builds the other site. The visitor does not learn it.
func (s *Service) logRefusal(r *http.Request, reason string, more ...slog.Attr) {
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, "an embed was refused", append(append(server.RequestAttrs(r.Context()), slog.String("reason", reason)), more...)...)
}

// findEmbed returns the embed that the token of a request is for, with the signed values. If something is wrong, the error is
// ErrEmbedExpired or access.ErrLinkGone, and the log has the reason.
func (s *Service) findEmbed(r *http.Request) (visitedLink, error) {
	v := visitedLink{Link: server.Link{AlwaysOn: isFixed(s.fixed.SignedEmbedding, true)}}
	if isFixed(s.fixed.SignedEmbedding, false) {
		return v, access.ErrLinkGone
	}
	refuse := func(reason error, more ...slog.Attr) (visitedLink, error) {
		if errors.Is(reason, errTokenEnded) {
			return v, ErrEmbedExpired
		}
		s.logRefusal(r, reason.Error(), more...)
		return v, access.ErrLinkGone
	}
	token, err := openToken(r.Header.Get(embedHeader))
	if err != nil {
		return refuse(err)
	}
	ctx, key := r.Context(), slog.String("embed_key_id", token.keyID)
	secret, err := s.findKey(ctx, token.keyID, v.AlwaysOn)
	if isNoRows(err) {
		return refuse(errors.New("there is no such key, or embedding is turned off"), key)
	}
	if mistake := new(embedMistake); errors.As(err, mistake) {
		return refuse(mistake, key)
	}
	if err != nil {
		return v, err
	}
	claims, err := token.verify(secret, time.Now())
	if err != nil {
		return refuse(err, key)
	}
	embedID, err := access.ParseID(claims.Embed)
	if err != nil {
		return refuse(errors.New("embed is not the identifier of an embed"), key)
	}
	v.ID = embedID
	v.Signed = &server.Signed{KeyID: token.keyID}
	if err := s.readEmbed(ctx, &v, claims.Filters); err != nil {
		if mistake := new(embedMistake); errors.As(err, mistake) {
			return refuse(mistake, key, v.LogAttr())
		}
		return v, err
	}
	s.noteUse(ctx, token.keyID)
	return v, nil
}

// embedMistake is a reason to refuse an embed, for the log.
type embedMistake string

func (m embedMistake) Error() string { return string(m) }

// readEmbed fills in the embed, and compares the filters of the token with those that have to be signed.
func (s *Service) readEmbed(ctx context.Context, v *visitedLink, given map[string]signedValue) error {
	rows, _ := s.db.Query(ctx, `
		SELECT e.dashboard_id::text, u.id::text, u.email, u.name, u.role, f.is_signed, coalesce(f.name, ''), f.filter_id::text
		FROM plotgres.embeds e JOIN plotgres.users u ON u.id = e.created_by JOIN plotgres.embed_filters f ON f.embed_id = e.id
		WHERE e.id = $1 AND f.filter_id IS NOT NULL AND `+access.ValidEmbed("$2::boolean"), v.ID, v.AlwaysOn)
	var (
		isSigned       bool
		name, filterID string
		missing        []string
	)
	values := map[string][]string{}
	_, err := pgx.ForEachRow(rows, []any{&v.dashboardID, &v.maker.ID, &v.maker.Email, &v.maker.Name, &v.maker.Role, &isSigned, &name, &filterID}, func() error {
		if !isSigned {
			v.Signed.Open = append(v.Signed.Open, filterID)
		} else if value, ok := given[name]; ok && len(value) > 0 {
			values[filterID] = value
		} else {
			missing = append(missing, name)
		}
		return nil
	})
	switch {
	case err != nil:
		return fmt.Errorf("find an embed: %w", err)
	case v.dashboardID == "":
		return embedMistake("there is no such embed, or it does not work now")
	case len(missing) > 0:
		slices.Sort(missing)
		return embedMistake(fmt.Sprintf("the token has no value for the signed filters %q", missing))
	case len(values) != len(given):
		return embedMistake("the token has a value for a filter that is not signed")
	}
	v.Signed.Values, v.Signed.Digest = values, digestOf(values)
	return nil
}

// noteUse lets administrators see whether a key is still needed.
func (s *Service) noteUse(ctx context.Context, keyID string) {
	if !s.used.isDue(keyID, time.Now()) {
		return
	}
	// The visitor can leave, and other instances note it too.
	noting, cancel := context.WithTimeout(context.WithoutCancel(ctx), embedTimeout)
	defer cancel()
	_, err := s.db.Exec(noting, "UPDATE plotgres.embed_keys SET last_used_at = now() WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute')", keyID)
	if err != nil {
		s.logger.LogAttrs(ctx, slog.LevelError, "the use of an embed key was not noted", append(server.RequestAttrs(ctx), slog.Any("error", err))...)
	}
}
