package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
)

// Role is what a user may do in general. Access to each connection is separate.
type Role string

// The values are the ones stored in the metadata database.
const (
	RoleAdministrator Role = "administrator"
	RoleEditor        Role = "editor"
	RoleViewer        Role = "viewer"
)

// Valid reports whether r is one of the roles.
func (r Role) Valid() bool {
	return r == RoleAdministrator || r == RoleEditor || r == RoleViewer
}

// User is the person who sent a request.
type User struct {
	ID    string
	Email string
	Name  string
	Role  Role
	// SessionID is that of the session in which they sent it. It stays the same if the
	// session gets a new token meanwhile.
	SessionID string
	// Scheduled is whether a schedule of theirs acts for them, so that there is no session.
	// Only WithOwner sets it.
	Scheduled bool
	// Link is the public link through which a visitor uses what this user may see. There is
	// no session then, and nothing beyond looking: Role is that of a viewer, whatever the user
	// has. Package access finds the real one where it matters. Only WithVisitor sets it.
	Link *Link
	// Token is what the request came with in the place of a session. Only authorizeToken sets it.
	// The ID and the name are those of the token itself if it is a service token: nobody is
	// behind it then.
	Token *Token
}

// Principal names who has the limits of queries: a user, or everyone who has a public link.
func (u User) Principal() string {
	if u.Link != nil {
		return "link:" + u.Link.ID
	}
	if u.IsService() {
		return "service:" + u.ID
	}
	return "user:" + u.ID
}

// Link is a public link of a dashboard.
type Link struct {
	ID string
	// AlwaysOn is whether the settings of the server allow public links, whatever an
	// administrator chose in Plotgres.
	AlwaysOn bool
	// ShowLists is whether visitors may see the lists of values of filters.
	ShowLists bool
}

// ErrNotSignedIn is what Options.Authenticate returns for a request without a
// valid session. Any other error means that the session could not be checked.
var ErrNotSignedIn = errors.New("not signed in")

// ErrRoleTooLow is for users whose role does not allow what they asked for.
var ErrRoleTooLow = &APIError{http.StatusForbidden, "forbidden", "Your role does not allow this."}

// ErrSignInRequired answers a request without a valid session.
var ErrSignInRequired = &APIError{http.StatusUnauthorized, "sign_in_required", "Sign in to continue."}

// CurrentUser returns the user who sent the request. It panics on a Public
// route, where nobody is identified: failing is safer than acting as nobody.
func CurrentUser(ctx context.Context) User {
	user, ok := ctx.Value(userKey).(User)
	if !ok {
		panic("server.CurrentUser: the route is public")
	}
	return user
}

// HasUser reports whether CurrentUser knows someone.
func HasUser(ctx context.Context) bool {
	_, ok := ctx.Value(userKey).(User)
	return ok
}

// WithCurrentUser replaces the user who sent the request by what is known about them now.
// It returns ErrRoleTooLow if the route does not accept their role any more.
func WithCurrentUser(ctx context.Context, user User) (context.Context, error) {
	if user.Link != nil {
		user.Role = RoleViewer
	}
	if user.Token != nil {
		user.Role = tokenRole(user.Role)
	}
	policy, _ := ctx.Value(policyKey).(Access)
	if !policy.permits(user.Role) {
		return nil, ErrRoleTooLow
	}
	return context.WithValue(ctx, userKey, user), nil
}

// WithOwner makes CurrentUser return the owner of a schedule, for work that no request
// started. The caller makes sure that they are active.
func WithOwner(ctx context.Context, owner User) context.Context {
	owner.SessionID, owner.Scheduled = "", true
	return context.WithValue(context.WithValue(ctx, policyKey, SignedIn), userKey, owner)
}

// WithVisitor makes CurrentUser return the person who made a public link, for a request that
// came through it. The link is in the place of a session: package access checks it wherever it
// would check that, and allows no more than looking. Nobody takes the visitor for the maker: they
// have the role of a viewer.
func WithVisitor(ctx context.Context, maker User, link Link) context.Context {
	maker.Link, maker.Role = &link, RoleViewer
	return WithOwner(ctx, maker)
}

// permits reports whether a signed-in user with this role satisfies the policy.
func (a Access) permits(role Role) bool {
	switch a {
	case Public, SignedIn:
		return role.Valid()
	case Editor:
		return role == RoleEditor || role == RoleAdministrator
	case Administrator:
		return role == RoleAdministrator
	case PublicLink: // Nobody is signed in there.
		return false
	default:
		return false
	}
}

// userHeader names the user for whom a client sends a request. All tabs of a browser
// share one session, so without it, something that one person started could be done as
// the next one who signs in. Clients with one user, such as scripts, can leave it out.
const userHeader = "Plotgres-User-Id"

// authorize enforces a route's policy.
func (o Options) authorize(access Access, next http.Handler) http.Handler {
	if access == PublicLink {
		return next // Whoever is signed in at this browser makes no difference, so nobody looks.
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		meant := r.Header.Get(userHeader)
		if access == Public && meant == "" {
			next.ServeHTTP(w, r)
			return
		}
		user, err := User{}, ErrNotSignedIn
		if o.Authenticate != nil {
			user, err = o.Authenticate(r)
		}
		switch {
		case access == Public && errors.Is(err, ErrNotSignedIn):
			next.ServeHTTP(w, r)
		case errors.Is(err, ErrNotSignedIn):
			WriteFailure(w, r, o.Logger, ErrSignInRequired)
		case err != nil:
			WriteFailure(w, r, o.Logger, err)
		case meant != "" && meant != user.ID:
			WriteError(w, r, http.StatusConflict, "other_user", "Someone else has signed in at this browser since.")
		case access == Public:
			next.ServeHTTP(w, r) // Nobody is identified there.
		case !access.permits(user.Role):
			o.Logger.LogAttrs(r.Context(), slog.LevelWarn, "access denied", append(RequestAttrs(r.Context()),
				slog.String("user_id", user.ID), slog.String("route", r.Pattern))...)
			WriteFailure(w, r, o.Logger, ErrRoleTooLow)
		default:
			ctx := context.WithValue(r.Context(), policyKey, access)
			next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, userKey, user)))
		}
	})
}
