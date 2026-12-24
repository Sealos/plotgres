// Package tokens has the access tokens with which programs use the public API and the MCP server:
// who makes and revokes them, the settings that allow them, and how a request is identified by one.
// What a token may do on a connection is decided by the package access, as for everybody.
package tokens

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/oauth"
	"github.com/Sealos/plotgres/internal/retention"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// The first part of a token says what it is, for people and for programs that look for secrets in
// code. It never changes.
const (
	personalPrefix = "plotgres_pat_"
	servicePrefix  = "plotgres_svc_"
	// The secrets of an application: the token, what gets the next one, and what gets the first.
	applicationPrefix = "plotgres_app_"
	refreshPrefix     = "plotgres_ref_"
	codePrefix        = "plotgres_code_"
)

// form is what every token looks like. The last part has 52 characters of base32, so 260 bits.
var form = regexp.MustCompile(`^plotgres_(pat|svc|app)_[A-Z2-7]{52}$`)

func newToken(prefix string) string { return prefix + rand.Text() + rand.Text() }

// hashToken needs no salt, because nobody can guess a token.
func hashToken(token string) []byte {
	hash := sha256.Sum256([]byte(token))
	return hash[:]
}

// keptDays is how long a token is in the lists after it expired, so that people see why a program
// stopped.
const keptDays = 30

// Retention returns how long tokens are kept after their end.
func Retention() retention.Rule {
	return retention.Rule{Name: "expired tokens", Table: "plotgres.api_tokens", Time: "expires_at", Days: keptDays}
}

// ConfirmPassword is auth.Service.ConfirmPassword.
type ConfirmPassword func(w http.ResponseWriter, r *http.Request, password string) bool

// Service manages tokens.
type Service struct {
	db      *pgxpool.Pool
	logger  *slog.Logger
	recheck access.Recheck
	confirm ConfirmPassword
	// passwords is whether people sign in with passwords.
	passwords bool
	// fixed is what the environment decides.
	fixed  config.API
	limits *limits
	// site and clients are for applications that people connect by signing in.
	site    oauth.Site
	clients *oauth.Clients
	// readForm is auth.Service.ReadPublicForm.
	readForm ReadForm
}

// ReadForm reads the form of a request without a session, within the limits for these.
type ReadForm func(w http.ResponseWriter, r *http.Request) (url.Values, bool)

// token returns what the settings of the server say about every token.
func (s *Service) token() server.Token {
	return server.Token{AlwaysOn: isTrue(s.fixed.Tokens), SignInDays: s.fixed.TokenSignInDays, PasswordsOff: !s.passwords, ApplicationAlwaysOn: s.fixed.ApplicationHosts != nil}
}

// New returns a Service. passwords is whether people can sign in with one.
func New(db *pgxpool.Pool, logger *slog.Logger, recheck access.Recheck, confirm ConfirmPassword, passwords bool, fixed config.API, site oauth.Site, readForm ReadForm) *Service {
	return &Service{db: db, logger: logger, recheck: recheck, confirm: confirm, passwords: passwords, fixed: fixed, limits: newLimits(),
		site: site, clients: oauth.NewClients(site.Origin), readForm: readForm}
}

// Routes returns the endpoints of this package. No token can make, see or revoke tokens.
func (s *Service) Routes() []server.Route {
	return append(s.applicationRoutes(), []server.Route{
		{Method: http.MethodGet, Path: "/api/account/tokens", Access: server.SignedIn, Handler: server.Answer(s.logger, s.listOwn)},
		{Method: http.MethodPost, Path: "/api/account/tokens", Access: server.SignedIn, Handler: http.HandlerFunc(s.createOwn)},
		{Method: http.MethodDelete, Path: "/api/account/tokens/{id}", Access: server.SignedIn, Handler: server.Answer(s.logger, s.revokeOwn)},

		{Method: http.MethodGet, Path: "/api/tokens", Access: server.Administrator, Handler: server.Answer(s.logger, s.listAll)},
		{Method: http.MethodPost, Path: "/api/tokens", Access: server.Administrator, Handler: http.HandlerFunc(s.createService)},
		{Method: http.MethodDelete, Path: "/api/tokens/{id}", Access: server.Administrator, Handler: server.Answer(s.logger, s.revokeAny)},

		{Method: http.MethodGet, Path: "/api/api-settings", Access: server.Administrator, Handler: server.Answer(s.logger, s.getSettings)},
		{Method: http.MethodPut, Path: "/api/api-settings", Access: server.Administrator, Handler: http.HandlerFunc(s.putSettings)},
	}...)
}

// usedPrecision avoids a write for every request.
const usedPrecision = time.Minute

// Enter is server.Options.EnterToken. It finds the token of a request if it works now, and counts the
// request until leave is called. Whatever is wrong with a token, the error is server.ErrNotSignedIn, unless it only
// waits for its person: then it is server.ErrTokenPaused.
func (s *Service) Enter(w http.ResponseWriter, r *http.Request, inspects bool) (user server.User, leave func(), err error) {
	scheme, secret, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	// What cannot be a token is not worth a question to the database.
	if !strings.EqualFold(scheme, "Bearer") || !form.MatchString(secret) || isFalse(s.fixed.Tokens) {
		return user, nil, server.ErrNotSignedIn
	}
	ctx := r.Context()
	token := s.token()
	var (
		personID, email, person *string
		personRole, ownRole     *server.Role
		stale                   bool
		state                   string
	)
	// Those of applications change every hour, so they are in another table.
	which := "t.token_hash = $1"
	if strings.HasPrefix(secret, applicationPrefix) {
		which = "t.id = (SELECT a.token_id FROM plotgres.api_token_applications a WHERE a.access_hash = $1 AND a.access_expires_at > now())"
	}
	err = s.db.QueryRow(ctx, `
		SELECT t.id::text, t.name, ARRAY(SELECT scope FROM plotgres.api_token_scopes c WHERE c.token_id = t.id ORDER BY scope),
			u.id::text, u.email, u.name, u.role, t.role, coalesce(t.application_host, ''), t.last_used_at IS NULL OR t.last_used_at < now() - $3::interval,
			`+access.TokenState(access.TokenTerms{AlwaysOn: "$2::boolean", NeedsMCP: "false", SignInDays: "$4::integer", OnlyProviders: "$5::boolean", ApplicationAlwaysOn: "$6::boolean"})+`
		FROM plotgres.api_tokens t LEFT JOIN plotgres.users u ON u.id = t.user_id
		WHERE `+which, hashToken(secret), token.AlwaysOn, usedPrecision, token.SignInDays, token.PasswordsOff, token.ApplicationAlwaysOn).
		Scan(&token.ID, &token.Name, &token.Scopes, &personID, &email, &person, &personRole, &ownRole, &token.Application, &stale, &state)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !s.allowsHost(token.Application) {
		return user, nil, server.ErrNotSignedIn
	}
	if err != nil {
		return user, nil, fmt.Errorf("find a token: %w", err)
	}
	if err := access.TokenError(state); errors.Is(err, server.ErrTokenPaused) {
		return user, nil, err
	} else if err != nil {
		return user, nil, server.ErrNotSignedIn
	}
	if ownRole != nil {
		token.Service = true
		user = server.User{ID: token.ID, Name: token.Name, Role: *ownRole, Token: &token}
	} else {
		user = server.User{ID: *personID, Email: *email, Name: *person, Role: *personRole, Token: &token}
	}
	leave, retryAfter := s.limits.enter(token.ID, inspects)
	if leave == nil {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retryAfter))))
		return user, nil, errTooManyRequests
	}
	if stale {
		if err := s.noteUse(ctx, token.ID); err != nil {
			// The token is valid, and the next request tries again.
			s.logger.LogAttrs(ctx, slog.LevelWarn, "the use of a token could not be recorded", append(server.RequestAttrs(ctx), slog.Any("error", err))...)
		}
	}
	return user, leave, nil
}

func (s *Service) noteUse(ctx context.Context, id string) error {
	return store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		// Skipping a locked row keeps requests of the same token from waiting for each other.
		_, err := tx.Exec(ctx, `UPDATE plotgres.api_tokens SET last_used_at = now() WHERE id IN (
			SELECT id FROM plotgres.api_tokens WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - $2::interval)
			FOR NO KEY UPDATE SKIP LOCKED)`, id, usedPrecision)
		return err
	})
}

var errTooManyRequests = &server.APIError{Status: http.StatusTooManyRequests, Code: "too_many_requests",
	Message: "This token sent too many requests. Try again after the time in the header Retry-After."}

func isTrue(fixed *bool) bool  { return fixed != nil && *fixed }
func isFalse(fixed *bool) bool { return fixed != nil && !*fixed }
