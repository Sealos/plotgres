package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"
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
	// ID says whose things somebody sees as their own, so it is nobody's while an administrator looks as this user. See AccessID.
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
	// Look is there while an administrator sees Plotgres as this user. The role, the name and the email are then those of the
	// user, SessionID is that of the administrator, and ID is Nobody. Only Options.Authenticate sets it, and only routes with Route.WhileLooking or Route.EndsLooking
	// ever get such a user.
	Look *Look
}

// Look is how an administrator sees Plotgres as somebody else. It belongs to one session, and changes nothing.
type Look struct {
	ID string
	// UserID is as whom the administrator looks.
	UserID string
	// ByID and ByName are those of the administrator.
	ByID, ByName string
	EndsAt       time.Time
}

// Nobody is an identifier that no user has. It is the ID of everybody who only looks. So whatever compares an owner with
// User.ID finds nothing that is private, also in code that knows nothing of looks.
const Nobody = "00000000-0000-0000-0000-000000000000"

// AccessID is whose role and access count: the ID, or as whom an administrator looks. Use it only for that, and for saying who
// it is. It must never decide who owns something: what is private to the person is not for the administrator.
func (u User) AccessID() string {
	if u.Look != nil {
		return u.Look.UserID
	}
	return u.ID
}

// Principal names who has the limits of queries: a user, everyone who has a public link, or everyone who sees an embed
// with the same signed values.
func (u User) Principal() string {
	if u.Link != nil {
		return u.Link.Principal()
	}
	if u.IsService() {
		return "service:" + u.ID
	}
	if u.Look != nil { // Nothing is shared with the person, nor with the next look.
		return "look:" + u.Look.ID
	}
	return "user:" + u.ID
}

// Link is a public link of a dashboard, or an embed of one. What holds for visitors asks only whether there is one.
type Link struct {
	ID string
	// AlwaysOn is whether the settings of the server allow public links, or embeds, whatever an
	// administrator chose in Plotgres.
	AlwaysOn bool
	// ShowLists is whether visitors may see the lists of values of filters.
	ShowLists bool
	// Signed is there for an embed. Its visitors have no public link, but a token that another site signed.
	Signed *Signed
}

// Signed is what a token fixes for the visitor of an embed. docs/adr/0040 has the rules.
type Signed struct {
	// KeyID is the key of the other site.
	KeyID string
	// Values are those of all signed filters, by the ID of the filter. None is empty.
	Values map[string][]string
	// Open are the IDs of the filters that the visitor can change. All others keep their default.
	Open []string
	// Digest is the same only for the same values of the same filters.
	Digest string
}

// Principal names those who share limits, and answers in memory. The visitors of an embed do so only if they have the
// same signed values: the others see other rows.
func (l Link) Principal() string {
	if l.Signed != nil {
		return "embed:" + l.ID + ":" + l.Signed.Digest
	}
	return "link:" + l.ID
}

// LogAttr names it in log entries.
func (l Link) LogAttr() slog.Attr {
	if l.Signed != nil {
		return slog.String("embed_id", l.ID)
	}
	return slog.String("share_link_id", l.ID)
}

// ErrNotSignedIn is what Options.Authenticate returns for a request without a
// valid session. Any other error means that the session could not be checked.
var ErrNotSignedIn = errors.New("not signed in")

// ErrRoleTooLow is for users whose role does not allow what they asked for.
var ErrRoleTooLow = &APIError{http.StatusForbidden, "forbidden", "Your role does not allow this."}

// ErrOnlyLooking is for everything that is not possible while somebody looks as another person.
var ErrOnlyLooking = &APIError{http.StatusForbidden, "only_looking", "You are viewing Plotgres as someone else, so you cannot change anything. Exit that view first."}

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
	case PublicLink, Secret: // Nobody is signed in there.
		return false
	default:
		return false
	}
}

// userHeader names the user for whom a client sends a request. All tabs of a browser
// share one session, so without it, something that one person started could be done as
// the next one who signs in. Clients with one user, such as scripts, can leave it out.
const userHeader = "Plotgres-User-Id"

// authorize enforces a route's policy. While somebody looks as another person, a route is refused unless it says that
// it is for that. So one that is added later is refused too.
func (o Options) authorize(route Route, next http.Handler) http.Handler {
	access := route.Access
	if access == PublicLink || access == Secret {
		return next // Whoever is signed in at this browser makes no difference, so nobody looks.
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		meant := r.Header.Get(userHeader)
		if access == Public && meant == "" && (route.WhileLooking || route.EndsLooking) {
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
		case user.Look != nil && route.EndsLooking && meant == user.Look.ByID:
			// A tab from before the look can end it.
			if access != Public {
				r = r.WithContext(context.WithValue(context.WithValue(r.Context(), policyKey, access), userKey, user))
			}
			next.ServeHTTP(w, r)
		case meant != "" && meant != user.AccessID():
			WriteError(w, r, http.StatusConflict, "other_user", "Someone else has signed in at this browser since.")
		case user.Look != nil && !route.WhileLooking && !route.EndsLooking:
			WriteFailure(w, r, o.Logger, ErrOnlyLooking)
		case access == Public:
			next.ServeHTTP(w, r) // Nobody is identified there.
		case !access.permits(user.Role):
			o.Logger.LogAttrs(r.Context(), slog.LevelWarn, "access denied", append(RequestAttrs(r.Context()),
				slog.String("user_id", user.AccessID()), slog.String("route", r.Pattern))...)
			WriteFailure(w, r, o.Logger, ErrRoleTooLow)
		default:
			ctx := context.WithValue(r.Context(), policyKey, access)
			next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, userKey, user)))
		}
	})
}
