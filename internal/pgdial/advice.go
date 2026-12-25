package pgdial

import (
	"crypto/x509"
	"errors"
	"net/netip"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// guide has the addresses of the documentation that help with a connection.
const guide = "https://sealos.github.io/plotgres/configuration/#a-database-on-the-same-machine"

// Advice says in whole sentences what an administrator can do after err, or nothing if the text of
// the error says it already. It knows the certificate of the server, so it is for nobody else.
func (t Target) Advice(err error) string {
	failure := new(Error)
	if !errors.As(err, &failure) {
		return ""
	}
	if t.Tunnel.Used() && failure.Category != TLS {
		return "" // The errors about tunnels say who sees the host how.
	}
	switch failure.Category {
	case Unreachable, TimedOut:
		if t.isLocal() {
			return t.Host + " is the machine or the container in which Plotgres itself runs. If the database runs beside it in Docker, " +
				"enter host.docker.internal, or the name of its service if both are in one Compose file. Otherwise check the port, and that PostgreSQL runs. See " + guide
		}
		if failure.Category == TimedOut {
			return "Usually a firewall drops the connection. Let the server of Plotgres in, and check the host and the port."
		}
		return "Check the port, and that PostgreSQL listens on this address: listen_addresses in its settings."
	case NameResolution:
		if normalizeHost(t.Host) == dockerHost {
			return "Docker on Linux has to be told this name. See " + guide
		}
		if !strings.Contains(strings.TrimSuffix(t.Host, "."), ".") {
			return "A short name, such as that of a service in Compose, works only if Plotgres is in the same network. Otherwise enter the full name."
		}
		return "Check the spelling, and that the server of Plotgres can look up this name."
	case TLS:
		return t.adviceForTLS(failure)
	case Authentication:
		if server := new(pgconn.PgError); t.TLSMode == TLSDisable && errors.As(err, &server) && server.Code == invalidAuthorization {
			return "Many servers let nobody in without encryption. Try another TLS mode."
		}
	case NoDatabase:
		return "Check the spelling: capital letters count."
	case NotAllowed, ClientCertificateRefused, ClientCertificateExpired, ClientCertificateEarly, ClearText, TooMany, Unavailable, Lost, Rejected,
		SSHUnreachable, SSHHostKey, SSHAuthentication, SSHForwarding, SSHTarget, Unchecked:
	}
	return ""
}

const dockerHost = "host.docker.internal"

// isLocal is whether the host is the machine itself.
func (t Target) isLocal() bool {
	if address, err := netip.ParseAddr(t.Host); err == nil {
		return address.Unmap().IsLoopback()
	}
	host := normalizeHost(t.Host)
	return host == "localhost" || strings.HasSuffix(host, ".localhost")
}

func (t Target) adviceForTLS(failure *Error) string {
	var (
		authority x509.UnknownAuthorityError
		name      x509.HostnameError
		invalid   x509.CertificateInvalidError
	)
	switch {
	case failure.err != nil && strings.Contains(failure.err.Error(), "server refused TLS connection"):
		return "The server does not offer encryption. Turn it on there. Only on a network that you trust, choose the TLS mode disable."
	case errors.As(failure, &name):
		if names := namesOf(name.Certificate); names != "" {
			return "The certificate of the server is for " + names + ". Enter such a name as the host, or choose verify-ca, which does not compare it."
		}
		return "The certificate of the server names no host. Choose verify-ca, which does not compare it."
	case errors.As(failure, &authority):
		if t.CACertificate != "" {
			return "Another authority than that of the CA certificate signed the certificate of the server. Enter the certificate of the right one."
		}
		return "An authority that this machine does not know signed the certificate of the server, as many cloud providers do it. Enter the certificate of that authority as the CA certificate. Providers offer it for download."
	case errors.As(failure, &invalid) && invalid.Reason == x509.Expired:
		return "The certificate of the server has expired or is not valid yet. Renew it there, and check the clocks of both machines."
	}
	return "Check that a PostgreSQL answers on this port, and that it accepts TLS 1.2 or later."
}

// namesOf returns a few of the hosts for which a certificate is. Whoever answers wrote it, so
// nothing that is no name of a host gets through.
func namesOf(certificate *x509.Certificate) string {
	names := slices.Clone(certificate.DNSNames)
	for _, address := range certificate.IPAddresses {
		names = append(names, address.String())
	}
	names = slices.DeleteFunc(names, func(name string) bool {
		_, err := netip.ParseAddr(name)
		return err != nil && (len(name) > 253 || !hostName.MatchString(strings.TrimPrefix(name, "*.")))
	})
	const most = 3
	if len(names) > most {
		return strings.Join(names[:most], ", ") + " and others"
	}
	return strings.Join(names, ", ")
}
