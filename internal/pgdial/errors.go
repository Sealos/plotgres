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
	// ClientCertificateRefused is an answer that comes only after the handshake with TLS 1.3.
	ClientCertificateRefused Category = "client_certificate"
	ClientCertificateExpired Category = "client_certificate_expired"
	ClientCertificateEarly   Category = "client_certificate_not_yet_valid"
	// ClearText means that the server wanted the password itself, see TLSMode.authentication.
	ClearText   Category = "clear_text_password"
	NoDatabase  Category = "no_database"
	TooMany     Category = "too_many_connections"
	Unavailable Category = "unavailable"
	Lost        Category = "connection_lost"
	Rejected    Category = "rejected"
	// These are about the SSH server on the way to the database.
	SSHUnreachable    Category = "ssh_unreachable"
	SSHHostKey        Category = "ssh_host_key"
	SSHAuthentication Category = "ssh_authentication"
	SSHForwarding     Category = "ssh_forwarding" // it does not want to
	SSHTarget         Category = "ssh_target"     // it cannot
	// Unchecked means that Plotgres could not find out what the user may do.
	Unchecked Category = "access_check_failed"
)

var messages = map[Category]string{
	NotAllowed:               "Plotgres is not allowed to connect to this host",
	NameResolution:           "the host name cannot be resolved",
	Unreachable:              "the host does not accept connections on this port",
	TimedOut:                 "the server did not answer in time",
	TLS:                      "a TLS connection that satisfies the chosen mode cannot be established",
	Authentication:           "the server refused the user or password",
	ClientCertificateRefused: "the server did not accept the client certificate, or it needs one and none is set",
	ClientCertificateExpired: "the client certificate has expired. An administrator has to enter a new one",
	ClientCertificateEarly:   "the client certificate is not valid yet. Check its dates and the clock of the server of Plotgres",
	ClearText: "the server does not ask for the password with SCRAM or MD5. Plotgres sends a password in clear text " +
		"only if the TLS mode is verify-full or verify-ca, because otherwise someone could pretend to be the server to get it",
	NoDatabase:     "the database does not exist, or the user may not connect to it",
	TooMany:        "the server has no free connections for this user",
	Unavailable:    "the server is starting, stopping or recovering",
	Lost:           "the connection to the server was lost",
	Rejected:       "the server did not accept the connection",
	SSHUnreachable: "the SSH server cannot be reached, or does not answer like one. Check its host and port",
	SSHHostKey: "the SSH server has another key than the one that is stored for it, so Plotgres did not connect. Either it was set up again, " +
		"or someone pretends to be it. An administrator has to find out which",
	SSHAuthentication: "the SSH server refused the SSH user or the SSH key",
	SSHForwarding:     "the SSH server does not allow a tunnel to this database. Look for AllowTcpForwarding and PermitOpen in its settings",
	SSHTarget:         "the SSH server cannot reach the database. The host and the port have to be as that server knows them",
	Unchecked:         "the privileges of the user cannot be checked",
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
	if why := detail(""); errors.As(e.err, &why) {
		return e.Error() + ": " + string(why)
	}
	if e.Category == Authentication {
		// The server says which it is only in its own language.
		if server := new(pgconn.PgError); errors.As(e.err, &server) && server.Code == invalidAuthorization {
			return e.Error() + ", has no rule in pg_hba.conf that lets Plotgres in, or wants a client certificate for this user"
		}
	}
	if why := new(refusal); errors.As(e.err, &why) {
		return e.Error() + ": " + why.Error()
	}
	return e.Error()
}

// detail is a cause that administrators may read.
type detail string

func (d detail) Error() string { return string(d) }

// refusal says which address is refused and why.
type refusal struct {
	host    string
	address netip.Addr
	// always is the kind of an address that no setting allows. Any other has to be
	// listed, because it is reserved or because there is a list.
	always           string
	reserved, listed bool
	// These two are for names that an SSH server resolves, whose address is not known.
	numeric, unresolved bool
}

func (r *refusal) Error() string {
	switch {
	case r.numeric:
		return r.host + " can be read as an IP address. Write that address in its usual form, with four numbers"
	case r.unresolved:
		return fmt.Sprintf("%s is behind an SSH server, so its address is not known here, and the name itself is not in the list PLOTGRES_ALLOWED_HOSTS. "+
			"To allow it, add %s to PLOTGRES_ALLOWED_HOSTS", r.host, r.host)
	}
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

const invalidAuthorization = "28000"

func categoryOf(err error) Category {
	if server := new(pgconn.PgError); errors.As(err, &server) {
		switch server.Code {
		case invalidAuthorization, "28P01":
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
	case isCertificateAlert(err):
		return ClientCertificateRefused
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

// isCertificateAlert reports whether the server ended TLS because of the certificate of the
// client. crypto/tls has no type for what the other side says.
func isCertificateAlert(err error) bool {
	alert := new(net.OpError)
	if !errors.As(err, &alert) || alert.Op != "remote error" {
		return false
	}
	text := alert.Err.Error()
	// "bad certificate", "expired certificate", "certificate required", "unknown certificate authority" and others.
	return strings.Contains(text, "certificate")
}
