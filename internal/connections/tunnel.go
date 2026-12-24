package connections

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	defaultSSHPort      = 22
	maxSSHKeyLength     = 20_000
	maxSSHUserLength    = 100
	maxHostKeyLength    = 10_000
	maxPassphraseLength = 1000
)

// tunnelSettings are the SSH server through which the database is reached. Without a host
// there is none, and the others are empty.
type tunnelSettings struct {
	SSHHost     string `json:"ssh_host"`
	SSHPort     int    `json:"ssh_port"`
	SSHUsername string `json:"ssh_username"`
	// SSHHostKey is the public key that the server has to have.
	SSHHostKey string `json:"ssh_host_key"`
}

// binding is what the SSH key is encrypted with.
func (t tunnelSettings) binding(id string) secret.Binding {
	return secret.Binding{
		Kind: "ssh key", ConnectionID: id, Host: t.SSHHost, Port: uint16(t.SSHPort), Username: t.SSHUsername, //nolint:gosec // Validated.
		TLSMode: "ssh", CACertificate: t.SSHHostKey,
	}
}

// through is what the other secrets of the connection are bound to: the same host can be
// another one behind another tunnel.
func (t tunnelSettings) through() string {
	if t.SSHHost == "" {
		return ""
	}
	return fmt.Sprintf("%q %d %q %q", t.SSHHost, t.SSHPort, t.SSHUsername, t.SSHHostKey)
}

func (t tunnelSettings) tunnel(key config.Secret) pgdial.Tunnel {
	return pgdial.Tunnel{Host: t.SSHHost, Port: uint16(t.SSHPort), Username: t.SSHUsername, HostKey: t.SSHHostKey, Key: key} //nolint:gosec // Validated.
}

// normalize gives what secrets are bound to its canonical form. It can be called again.
func (in *input) normalize() error {
	if in.CACertificate != "" {
		// Left as it is, because the passwords of older connections are bound to its exact text.
		if _, err := pgdial.PlainCertificates("CA certificate", in.CACertificate); err != nil {
			return server.Invalid("invalid_ca_certificate", sentence(err.Error()))
		}
	}
	if in.ClientCertificate != "" {
		plain, err := pgdial.PlainClientCertificate(in.ClientCertificate)
		if err != nil {
			return server.Invalid("invalid_client_certificate", sentence(err.Error()))
		}
		in.ClientCertificate = plain
	}
	return in.normalizeTunnel()
}

// normalizeTunnel gives the settings of the tunnel their canonical form, which is what secrets
// are bound to, and takes the passphrase off the key.
func (in *input) normalizeTunnel() error {
	if in.SSHHost = strings.TrimSpace(in.SSHHost); in.SSHHost == "" {
		in.tunnelSettings, in.SSHKey, in.SSHKeyPassphrase = tunnelSettings{SSHPort: defaultSSHPort}, nil, ""
		return nil
	}
	in.SSHPort = cmp.Or(in.SSHPort, defaultSSHPort)
	if err := errors.Join(
		server.CheckNumber("ssh_port", in.SSHPort, 1, 65535),
		server.CheckLine("ssh_username", in.SSHUsername, 1, maxSSHUserLength),
		server.CheckText("ssh_host_key", in.SSHHostKey, 0, maxHostKeyLength),
		server.CheckText("ssh_key", valueOf(in.SSHKey), 0, maxSSHKeyLength),
		server.CheckText("ssh_key_passphrase", in.SSHKeyPassphrase, 0, maxPassphraseLength),
	); err != nil {
		return err
	}
	if strings.TrimSpace(in.SSHHostKey) == "" {
		return errHostKeyRequired
	}
	_, canonical, err := pgdial.ParseHostKey(in.SSHHostKey)
	if err != nil {
		return server.Invalid("invalid_ssh_host_key", sentence(err.Error()))
	}
	in.SSHHostKey = canonical
	if in.SSHKey == nil {
		return nil
	}
	plain, err := pgdial.PlainSSHKey(config.NewSecret([]byte(*in.SSHKey)), config.NewSecret([]byte(in.SSHKeyPassphrase)))
	if pgdial.IsPassphraseError(err) {
		return server.Invalid("invalid_ssh_key_passphrase", sentence(err.Error()))
	}
	if err != nil {
		return server.Invalid("invalid_ssh_key", sentence(err.Error()))
	}
	key := string(plain.Reveal())
	in.SSHKey, in.SSHKeyPassphrase = &key, ""
	return nil
}

// readHostKey asks an SSH server for its public key, so that an administrator can compare it
// and then enter it. Nothing is stored.
func (s *Service) readHostKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Host string `json:"host"`
		Port int    `json:"port"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	in.Host, in.Port = strings.TrimSpace(in.Host), cmp.Or(in.Port, defaultSSHPort)
	err := server.CheckNumber("ssh_port", in.Port, 1, 65535)
	if err == nil {
		// The body can have arrived long after the session was checked.
		err = s.asAdministrator(r, func(pgx.Tx) error { return nil })
	}
	if err == nil && !s.tests.allow(user.ID, (settings{Host: in.Host, Port: in.Port}).place()) {
		err = errTooManyTests
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	key, fingerprint, err := s.queries.SSHHostKey(ctx, in.Host, uint16(in.Port)) //nolint:gosec // Checked above.
	if err != nil {
		s.info(r, "host key of an SSH server not read", slog.Any("error", err))
		if known := FailureFor(user, err); known != nil {
			err = known
		}
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		HostKey     string `json:"host_key"`
		Fingerprint string `json:"fingerprint"`
	}{key, fingerprint})
}
