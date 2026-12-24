package tokens

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/oauth"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// Applications connect to the MCP server by sending people here to sign in, with OAuth. What a person allows one is an
// access token of theirs, so everything about tokens holds for it. What is different is here: how it is asked for, and
// that its secrets change. docs/adr/0034-sign-in-for-applications.md has the reasons.

const (
	codeTime   = time.Minute
	accessTime = time.Hour
	// repeatTime is how long a refresh token still works after it was replaced, because an answer can get lost.
	repeatTime = time.Minute
)

func (s *Service) applicationRoutes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: s.site.ResourcePath(), Access: server.Public, Handler: s.description(func() any { return s.site.DescribeResource() })},
		{Method: http.MethodGet, Path: oauth.ServerPath, Access: server.Public, Handler: s.description(func() any { return s.site.DescribeServer() })},
		{Method: http.MethodPost, Path: "/api/oauth/check", Access: server.SignedIn, Handler: http.HandlerFunc(s.checkApplication)},
		{Method: http.MethodPost, Path: "/api/oauth/agree", Access: server.SignedIn, Handler: http.HandlerFunc(s.agree)},
		{Method: http.MethodPost, Path: oauth.TokenPath, Access: server.Public, Form: true, Handler: http.HandlerFunc(s.fetchTokens)},
	}
}

// allowsHost is for what the environment decides. TokenState knows what an administrator chose.
func (s *Service) allowsHost(host string) bool {
	return host == "" || s.fixed.ApplicationHosts == nil || slices.Contains(s.fixed.ApplicationHosts, host)
}

// ResourceMetadata returns the address of the description of the MCP server, or nothing while no application can sign in.
func (s *Service) ResourceMetadata(ctx context.Context) string {
	now, err := s.current(ctx, s.db)
	if err != nil {
		s.logger.LogAttrs(ctx, slog.LevelError, "the settings for applications could not be read", append(server.RequestAttrs(ctx), slog.Any("error", err))...)
		return ""
	}
	if !now.signsIn() {
		return ""
	}
	return s.site.Origin + s.site.ResourcePath()
}

// description answers with a description, or with 404 while no application can sign in: it would promise something
// that is not there.
func (s *Service) description(of func() any) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		now, err := s.current(r.Context(), s.db)
		if err == nil && !now.signsIn() {
			err = &server.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "Applications cannot connect to this server by signing in."}
		}
		if err != nil {
			server.WriteFailure(w, r, s.logger, err)
			return
		}
		server.WriteJSON(w, http.StatusOK, of())
	})
}

var errApplicationsOff = &server.APIError{Status: http.StatusForbidden, Code: "applications_off",
	Message: "An administrator has not allowed that applications connect to the MCP server by signing in."}

// asked is what an application asks for, once it is known who it is.
type asked struct {
	oauth.Request
	client     oauth.Client
	onComputer bool // whether the answer goes to a program on the computer of the person
	settings   settings
}

// identify reads a request, and finds out from which application it is. Nothing of it may be used if there is an error.
func (s *Service) identify(r *http.Request, query string) (a asked, err error) {
	ctx := r.Context()
	if a.settings, err = s.current(ctx, s.db); err != nil {
		return a, err
	}
	if !a.settings.signsIn() {
		return a, errApplicationsOff
	}
	if a.Request, err = oauth.ReadRequest(query, s.site); err != nil {
		return a, err
	}
	host, err := s.clients.HostOf(a.ClientID)
	if err != nil {
		return a, err
	}
	// Before anything is sent there.
	if !slices.Contains(a.settings.ApplicationHosts, host) {
		return a, &server.APIError{Status: http.StatusForbidden, Code: "application_not_allowed",
			Message: "Applications of " + host + " cannot connect here. If you trust it, an administrator can add this host in the settings, under API and MCP server."}
	}
	var cause error
	if a.client, cause, err = s.clients.Read(ctx, a.ClientID, host); err != nil {
		if cause != nil {
			s.logger.LogAttrs(ctx, slog.LevelWarn, "the document of an application could not be read", append(server.RequestAttrs(ctx), slog.String("client_id", a.ClientID), slog.Any("error", cause))...)
		}
		return a, err
	}
	if a.onComputer, err = a.client.CheckRedirect(a.RedirectURI); err != nil {
		return a, err
	}
	if a.Problem == nil && server.CurrentUser(ctx).Role == server.RoleViewer {
		if !slices.Contains(a.Scopes, server.ScopeReadLibrary) {
			a.Problem = &oauth.Error{Code: "invalid_scope", Description: "The application asks for nothing that a viewer can allow."}
		}
		a.Scopes = []server.Scope{server.ScopeReadLibrary}
	}
	return a, nil
}

// checkApplication tells the page what a person is asked to allow.
func (s *Service) checkApplication(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Query string `json:"query"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	a, err := s.identify(r, in.Query)
	var (
		userID   = server.CurrentUser(r.Context()).ID
		password *string
		pauses   map[string]pause
	)
	if err == nil {
		password, err = s.passwordOf(r.Context(), s.db, userID)
	}
	if err == nil {
		pauses, err = s.pausesOf(r.Context(), s.db, userID)
	}
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	answer := struct {
		Name string `json:"name"`
		Host string `json:"host"`
		// OnComputer is whether the answer goes to a program on the computer of the person. It could be any.
		OnComputer    bool           `json:"on_computer"`
		Scopes        []server.Scope `json:"scopes"`
		MaxDays       int            `json:"max_days"`
		NeedsPassword bool           `json:"needs_password"`
		// Paused is whether the person has to sign in again before they can agree, see errSignInAgain.
		Paused bool `json:"paused"`
		// HasGroups is as for a token.
		HasGroups bool `json:"has_groups"`
		// Problem is why nobody can agree, or nil.
		Problem *string `json:"problem"`
		// DeclineURL leads back to the application, without anything allowed.
		DeclineURL string `json:"decline_url"`
	}{Name: a.client.Name, Host: a.client.Host, OnComputer: a.onComputer, Scopes: a.Scopes, MaxDays: a.settings.MaxDays, NeedsPassword: password != nil,
		Paused: pauses[userID].paused, HasGroups: pauses[userID].hasGroups}
	refusal := &oauth.Error{Code: "access_denied", Description: "The person did not agree."}
	if a.Problem != nil {
		refusal, answer.Problem, answer.Scopes = a.Problem, &a.Problem.Description, []server.Scope{}
	}
	answer.DeclineURL = a.Refusal(s.site, refusal)
	server.WriteJSON(w, http.StatusOK, answer)
}

// errSignInAgain is for a person whose tokens are paused while their session goes on. What they allow would be paused
// too, so the application would send them here again, and so on.
var errSignInAgain = &server.APIError{Status: http.StatusForbidden, Code: "sign_in_again",
	Message: "You have not signed in to Plotgres for too long, so an application could not use what you allow. Sign out and sign in again, and then connect it."}

// agree makes a token that the application can fetch with the code in the address of the answer.
func (s *Service) agree(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Query         string         `json:"query"`
		Scopes        []server.Scope `json:"scopes"`
		ExpiresInDays int            `json:"expires_in_days"`
		Password      string         `json:"password"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	a, err := s.identify(r, in.Query)
	wanted := input{Name: a.client.Name, Scopes: in.Scopes, ExpiresInDays: in.ExpiresInDays, Password: in.Password}
	if err == nil && a.Problem != nil {
		err = server.Invalid("invalid_request", a.Problem.Description)
	}
	if err == nil {
		err = wanted.validate(server.CurrentUser(r.Context()).Role)
	}
	if err == nil && slices.ContainsFunc(wanted.Scopes, func(scope server.Scope) bool { return !slices.Contains(a.Scopes, scope) }) {
		err = server.Invalid("invalid_scopes", "The application did not ask for all of this.")
	}
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	code := newToken(codePrefix)
	token, ok := s.add(w, r, wanted, nil, func(ctx context.Context, tx pgx.Tx, new newRow) error {
		// Another administrator can have changed it while the password was checked.
		if now, err := s.current(ctx, tx); err != nil {
			return err
		} else if !now.signsIn() || !slices.Contains(now.ApplicationHosts, a.client.Host) {
			return errApplicationsOff
		}
		userID := server.CurrentUser(ctx).ID
		if pauses, err := s.pausesOf(ctx, tx, userID); err != nil {
			return err
		} else if pauses[userID].paused {
			return errSignInAgain
		}
		if err := s.insertPersonal(ctx, tx, wanted, new, &a.client.Host); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO plotgres.api_token_applications (token_id, client_id, code_hash, code_expires_at, code_challenge, redirect_uri)
			VALUES ($1, $2, $3, now() + $4::interval, $5, $6)`, new.id, a.client.ID, hashToken(code), codeTime, a.Challenge, a.RedirectURI)
		if err != nil {
			return err
		}
		return checkWaiting(ctx, tx, userID)
	})
	if !ok {
		return
	}
	s.info(r, "application allowed", slog.String("token_id", token.ID), slog.String("client_id", a.client.ID))
	server.WriteJSON(w, http.StatusOK, struct {
		URL string `json:"url"`
	}{a.Answer(s.site, code)})
}

var errTooManyWaiting = &server.APIError{Status: http.StatusConflict, Code: "too_many_waiting",
	Message: fmt.Sprintf("You allowed this %d times just now, and no application used it. Wait two minutes, and then start again in the application.", maxWaiting)}

// checkWaiting refuses an agreement if too many of the person wait already. No list has them, so nobody could revoke
// one. add has deleted the old ones, and holds the lock.
func checkWaiting(ctx context.Context, tx pgx.Tx, userID string) error {
	var count int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM plotgres.api_token_applications a JOIN plotgres.api_tokens t ON t.id = a.token_id
		WHERE t.user_id = $1 AND a.code_used_at IS NULL`, userID).Scan(&count)
	if err != nil {
		return fmt.Errorf("count what waits for an application: %w", err)
	}
	if count > maxWaiting {
		return errTooManyWaiting
	}
	return nil
}

// deleteAbandoned removes what no application fetched. A minute more keeps it from meeting one that is just doing so.
func deleteAbandoned(ctx context.Context, tx pgx.Tx) error {
	rows, _ := tx.Query(ctx, "SELECT token_id::text FROM plotgres.api_token_applications WHERE code_used_at IS NULL AND code_expires_at < now() - interval '1 minute' ORDER BY token_id")
	abandoned, err := pgx.CollectRows(rows, pgx.RowTo[string])
	for _, id := range abandoned {
		err = errors.Join(err, end(ctx, tx, id))
	}
	if err != nil {
		return fmt.Errorf("delete what no application fetched: %w", err)
	}
	return nil
}

// The forms of what an application sends. The first group of a refresh token is the part that stays.
var (
	codeForm    = regexp.MustCompile(`^` + codePrefix + `[A-Z2-7]{52}$`)
	refreshForm = regexp.MustCompile(`^` + refreshPrefix + `([A-Z2-7]{26})[A-Z2-7]{52}$`)
)

// newRefreshToken makes one for a family, which is the part that stays.
func newRefreshToken(family string) string { return refreshPrefix + family + rand.Text() + rand.Text() }

// errGrant is the answer to every code and refresh token that does not work, whatever the reason.
var errGrant = &oauth.Error{Code: "invalid_grant", Description: "This code or refresh token does not work, or not any more. The person has to sign in again."}

// errNotAllowed is for what works again when an administrator allows it. With invalid_grant, the application would forget it.
var errNotAllowed = &oauth.Error{Code: "access_denied", Description: errApplicationsOff.Message}

// issued is what an application gets, see RFC 6749.
type issued struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

// fetchTokens is where an application gets its first tokens with a code, and later ones with a refresh token.
func (s *Service) fetchTokens(w http.ResponseWriter, r *http.Request) {
	form, ok := s.readForm(w, r)
	if !ok {
		return
	}
	now, err := s.current(r.Context(), s.db)
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	refuse := func(status int, refused *oauth.Error) {
		server.WriteJSON(w, status, struct {
			Code        string `json:"error"`
			Description string `json:"error_description"`
		}{refused.Code, refused.Description})
	}
	if !now.signsIn() {
		refuse(http.StatusForbidden, errNotAllowed)
		return
	}
	var (
		which   string // the row, for SQL
		secret  string
		family  string
		matches func(held) verdict
	)
	switch code, refresh := form.Get("code"), form.Get("refresh_token"); {
	case form.Get("client_id") == "":
		refuse(http.StatusBadRequest, &oauth.Error{Code: "invalid_request", Description: "The client_id is missing."})
		return
	case !s.site.SameResource(form.Get("resource")):
		refuse(http.StatusBadRequest, &oauth.Error{Code: "invalid_target", Description: "The resource must be " + s.site.Resource() + "."})
		return
	case form.Get("grant_type") == "authorization_code":
		if !codeForm.MatchString(code) {
			refuse(http.StatusBadRequest, errGrant)
			return
		}
		which, secret, family = "a.code_hash = $1", code, rand.Text() //nolint:gosec // A condition in SQL.
		redirect, repeated := form.Get("redirect_uri"), form.Has("redirect_uri")
		matches = func(h held) verdict {
			// A second time, one of the two is not the application. And whoever has the code and not the rest is not either.
			if h.codeUsed || h.clientID != form.Get("client_id") || repeated && h.redirectURI != redirect || !oauth.Proves(form.Get("code_verifier"), h.challenge) {
				return stolen
			}
			if h.codeExpired {
				return refused
			}
			return fits
		}
	case form.Get("grant_type") == "refresh_token":
		parts := refreshForm.FindStringSubmatch(refresh)
		if parts == nil {
			refuse(http.StatusBadRequest, errGrant)
			return
		}
		which, secret, family = "a.family_hash = $1", parts[1], parts[1] //nolint:gosec // The same.
		matches = func(h held) verdict {
			is := func(hash []byte) bool { return subtle.ConstantTimeCompare(hash, hashToken(refresh)) == 1 }
			isLast := h.justReplaced && is(h.previous)
			switch {
			case !is(h.refresh) && !isLast:
				return stolen // Nobody can know the family who did not have a token of it.
			case h.clientID != form.Get("client_id"):
				return refused
			case !is(h.refresh):
				return repeated
			}
			return fits
		}
	default:
		refuse(http.StatusBadRequest, &oauth.Error{Code: "unsupported_grant_type", Description: "The grant_type must be authorization_code or refresh_token."})
		return
	}
	answer, why, err := s.exchange(r, now.ApplicationHosts, which, hashToken(secret), family, matches)
	switch {
	case err != nil:
		server.WriteFailure(w, r, s.logger, fmt.Errorf("give tokens to an application: %w", err))
	case why == errNotAllowed:
		refuse(http.StatusForbidden, why)
	case why != nil:
		refuse(http.StatusBadRequest, why)
	default:
		server.WriteJSON(w, http.StatusOK, answer)
	}
}

// held is what the server knows about the connection of an application.
type held struct {
	clientID, redirectURI, challenge string
	codeUsed, codeExpired            bool
	refresh, previous                []byte
	justReplaced                     bool
}

// verdict is what a code or a refresh token is worth.
type verdict int

const (
	refused verdict = iota
	fits
	repeated // A refresh token that was just replaced.
	stolen   // Somebody else has it too, so nothing of the connection may stay.
)

// exchange gives an application new tokens, if what it sent fits. why is the answer if not.
func (s *Service) exchange(r *http.Request, hosts []string, which string, hash []byte, family string, matches func(held) verdict) (answer issued, why *oauth.Error, err error) {
	ctx, token := r.Context(), s.token()
	var id string
	err = store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		answer, why = issued{}, errGrant
		// The token is locked first, as when somebody revokes it. Two requests with the same secret come one after the other.
		err := tx.QueryRow(ctx, `SELECT t.id::text FROM plotgres.api_tokens t
			WHERE t.id = (SELECT a.token_id FROM plotgres.api_token_applications a WHERE `+which+`) FOR UPDATE`, hash).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var (
			h      held
			state  string
			host   string
			scopes []server.Scope
		)
		err = tx.QueryRow(ctx, `
			SELECT a.client_id, a.redirect_uri, a.code_challenge, a.code_used_at IS NOT NULL, a.code_expires_at <= now(), a.refresh_hash, a.previous_hash,
				coalesce(a.refreshed_at > now() - $2::interval, false), t.application_host, ARRAY(SELECT scope FROM plotgres.api_token_scopes c WHERE c.token_id = t.id ORDER BY scope),
				`+access.TokenState(access.TokenTerms{AlwaysOn: "$3::boolean", NeedsMCP: "false", SignInDays: "$4::integer", OnlyProviders: "$5::boolean", ApplicationAlwaysOn: "$6::boolean"})+`
			FROM plotgres.api_token_applications a JOIN plotgres.api_tokens t ON t.id = a.token_id WHERE a.token_id = $1`,
			id, repeatTime, token.AlwaysOn, token.SignInDays, token.PasswordsOff, token.ApplicationAlwaysOn).
			Scan(&h.clientID, &h.redirectURI, &h.challenge, &h.codeUsed, &h.codeExpired, &h.refresh, &h.previous, &h.justReplaced, &host, &scopes, &state)
		if err != nil {
			return err
		}
		// If an answer got lost, the one before still works, for the same minute, however often that happens.
		result := matches(h)
		switch result {
		case refused:
			return nil
		case stolen:
			s.logger.LogAttrs(ctx, slog.LevelWarn, "the connection of an application ended: a code or a refresh token came twice, or from somebody else",
				append(server.RequestAttrs(ctx), slog.String("token_id", id))...)
			return end(ctx, tx, id)
		case fits, repeated:
		}
		if !slices.Contains(hosts, host) {
			why = errNotAllowed
			return nil
		}
		if access.TokenError(state) != nil {
			return nil // If it is paused, signing in again is also what helps.
		}
		why = nil
		answer = issued{AccessToken: newToken(applicationPrefix), TokenType: "Bearer", RefreshToken: newRefreshToken(family), Scope: server.JoinScopes(scopes, " ")}
		return tx.QueryRow(ctx, `
			UPDATE plotgres.api_token_applications a SET code_used_at = coalesce(a.code_used_at, now()), access_hash = $2, access_expires_at = least(now() + $3::interval, t.expires_at),
				family_hash = $4, refresh_hash = $5,
				previous_hash = CASE WHEN $6 THEN a.previous_hash ELSE a.refresh_hash END, refreshed_at = CASE WHEN $6 THEN a.refreshed_at ELSE now() END
			FROM plotgres.api_tokens t WHERE a.token_id = $1 AND t.id = a.token_id
			RETURNING extract(epoch FROM a.access_expires_at - now())::integer`,
			id, hashToken(answer.AccessToken), accessTime, hashToken(family), hashToken(answer.RefreshToken), result == repeated).Scan(&answer.ExpiresIn)
	})
	return answer, why, err
}

// end deletes a token because of what an application did or did not do. Nobody is named as the one who did it.
func end(ctx context.Context, tx pgx.Tx, id string) error {
	found, err := find(ctx, tx, "t.id = $2", nil, id)
	if err != nil || len(found) == 0 { // Somebody revoked it.
		return err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM plotgres.api_tokens WHERE id = $1", id); err != nil {
		return err
	}
	return record(ctx, tx, audit.TokenRevoked, nil, found[0])
}
