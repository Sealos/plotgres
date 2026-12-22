package pgdial

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// Category is the reason a connection failed. There are few, so that testing a
// connection reveals little about the network.
type Category string

// Categories.
const (
	NotAllowed     Category = "not_allowed"
	NameResolution Category = "name_resolution"
	Unreachable    Category = "unreachable"
	TimedOut       Category = "timed_out"
	TLS            Category = "tls"
	Authentication Category = "authentication"
	// ClearText means that the server wanted the password itself, see TLSMode.authentication.
	ClearText  Category = "clear_text_password"
	NoDatabase Category = "no_database"
	TooMany        Category = "too_many_connections"
	Unavailable    Category = "unavailable"
	Lost           Category = "connection_lost"
	Rejected       Category = "rejected"
	// Unchecked means that Plotgres could not find out what the user may do.
	Unchecked Category = "access_check_failed"
)

var messages = map[Category]string{
	NotAllowed:     "Plotgres is not allowed to connect to this host",
	NameResolution: "the host name cannot be resolved",
	Unreachable:    "the host does not accept connections on this port",
	TimedOut:       "the server did not answer in time",
	TLS:            "a TLS connection that satisfies the chosen mode cannot be established",
	Authentication: "the server refused the user or password",
	ClearText: "the server does not ask for the password with SCRAM or MD5. Plotgres sends a password in clear text " +
		"only if the TLS mode is verify-full or verify-ca, because otherwise someone could pretend to be the server to get it",
	NoDatabase:     "the database does not exist, or the user may not connect to it",
	TooMany:        "the server has no free connections for this user",
	Unavailable:    "the server is starting, stopping or recovering",
	Lost:           "the connection to the server was lost",
	Rejected:       "the server did not accept the connection",
	Unchecked:      "the privileges of the user cannot be checked",
}

// Error is a failure to open or keep a connection. Its text is safe to show;
// the cause behind Unwrap has details for the log.
type Error struct {
	Category Category
	err      error
}

// NewError gives err a category.
func NewError(category Category, err error) *Error { return &Error{category, err} }

func (e *Error) Error() string { return messages[e.Category] }

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.err }

// Detail is Error for administrators. It also says why an address is refused and
// what helps, which reveals the address that a name leads to.
func (e *Error) Detail() string {
	if why := new(refusal); errors.As(e.err, &why) {
		return e.Error() + ": " + why.Error()
	}
	return e.Error()
}

// refusal says which address is refused and why.
type refusal struct {
	host    string
	address netip.Addr
	// always is the kind of an address that no setting allows. Any other has to be
	// listed, because it is reserved or because there is a list.
	always           string
	reserved, listed bool
}

func (r *refusal) Error() string {
	// The name, because it can lead to more addresses than this one.
	subject, destination := r.host+" leads to "+r.address.String()+", which is", r.host
	if _, err := netip.ParseAddr(r.host); err == nil {
		subject, destination = r.address.String()+" is", r.address.String()
	}
	if r.always != "" {
		return fmt.Sprintf("%s %s. No setting allows it, so enter another host", subject, r.always)
	}
	reason := "not in the list PLOTGRES_ALLOWED_HOSTS"
	if r.reserved {
		reason = fmt.Sprintf("in the reserved network %s", thisNetwork)
	}
	if r.listed {
		return fmt.Sprintf("%s %s. To allow it, add %s to PLOTGRES_ALLOWED_HOSTS", subject, reason, destination)
	}
	return fmt.Sprintf("%s %s. To allow it, set PLOTGRES_ALLOWED_HOSTS to %s. "+
		"Plotgres then connects only to what this setting lists, so list your other databases too", subject, reason, destination)
}

// Categorize turns an error from pgconn.ConnectConfig into an Error.
func Categorize(err error) *Error {
	var known *Error
	if errors.As(err, &known) {
		return &Error{known.Category, err}
	}
	return &Error{categoryOf(err), err}
}

func categoryOf(err error) Category {
	if server := new(pgconn.PgError); errors.As(err, &server) {
		switch server.Code {
		case "28000", "28P01":
			return Authentication
		case "3D000", "42501":
			return NoDatabase
		case "53300":
			return TooMany
		case "57P01", "57P02", "57P03":
			return Unavailable
		default:
			return Rejected
		}
	}
	var network net.Error
	switch {
	case strings.Contains(err.Error(), "server refused TLS connection"):
		return TLS
	case strings.Contains(err.Error(), "require_auth check failed"):
		return ClearText
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &network) && network.Timeout():
		return TimedOut
	case strings.Contains(err.Error(), "failed SASL auth"):
		return Authentication
	case errors.As(err, new(*net.OpError)):
		return Unreachable
	default:
		return Rejected
	}
}
