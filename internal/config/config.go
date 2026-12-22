// Package config reads the server configuration from environment variables.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	defaultListenAddress = ":8080"
	encryptionKeySize    = 32
)

// Config is a complete, validated configuration.
type Config struct {
	DatabaseURL   Secret
	EncryptionKey Secret
	// PreviousEncryptionKeys only decrypt, so that the key can be replaced.
	PreviousEncryptionKeys []Secret
	// AllowedHosts and AllowedNetworks restrict where connections can go. If both
	// are empty, there is no restriction.
	AllowedHosts    []string
	AllowedNetworks []netip.Prefix
	ListenAddress   string
	TrustedProxies  []netip.Prefix
	LogLevel        slog.Level
}

// Load reads the configuration through getenv. The returned error lists every
// problem, not just the first, and never contains a secret value.
func Load(getenv func(string) string) (Config, error) {
	var (
		cfg  Config
		errs [7]error
	)
	cfg.DatabaseURL, errs[0] = databaseURL(getenv)
	cfg.EncryptionKey, errs[1] = encryptionKey(getenv)
	cfg.ListenAddress, errs[2] = ListenAddress(getenv)
	cfg.TrustedProxies, errs[3] = trustedProxies(getenv)
	cfg.LogLevel, errs[4] = logLevel(getenv)
	cfg.PreviousEncryptionKeys, errs[5] = previousEncryptionKeys(getenv)
	cfg.AllowedHosts, cfg.AllowedNetworks, errs[6] = allowedHosts(getenv)

	if err := errors.Join(errs[:]...); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// ListenAddress is exported because the health check command needs it without
// the rest of the configuration.
func ListenAddress(getenv func(string) string) (string, error) {
	address := getenv("PLOTGRES_LISTEN_ADDRESS")
	if address == "" {
		return defaultListenAddress, nil
	}
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		return "", fmt.Errorf("PLOTGRES_LISTEN_ADDRESS must look like host:port or :port, got %q", address)
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
		return "", fmt.Errorf("PLOTGRES_LISTEN_ADDRESS must have a port from 1 to 65535, got %q", port)
	}
	return address, nil
}

func databaseURL(getenv func(string) string) (Secret, error) {
	value := getenv("DATABASE_URL")
	if value == "" {
		return Secret{}, errors.New("DATABASE_URL is required, for example postgres://user:password@host:5432/database")
	}
	if !strings.HasPrefix(value, "postgres://") && !strings.HasPrefix(value, "postgresql://") {
		return Secret{}, errors.New("DATABASE_URL must start with postgres:// or postgresql://")
	}
	// The parser's own message is dropped because it can quote the URL.
	if _, err := pgxpool.ParseConfig(value); err != nil {
		return Secret{}, errors.New("DATABASE_URL is not a valid PostgreSQL URL; special characters in the password must be percent-encoded")
	}
	return NewSecret([]byte(value)), nil
}

func encryptionKey(getenv func(string) string) (Secret, error) {
	name, encoded, err := valueOrFile(getenv, "PLOTGRES_ENCRYPTION_KEY")
	if err != nil {
		return Secret{}, err
	}
	if name == "" {
		return Secret{}, errors.New("PLOTGRES_ENCRYPTION_KEY or PLOTGRES_ENCRYPTION_KEY_FILE is required; create a key with: openssl rand -base64 32")
	}
	return decodeKey(name, encoded)
}

func previousEncryptionKeys(getenv func(string) string) ([]Secret, error) {
	name, encoded, err := valueOrFile(getenv, "PLOTGRES_PREVIOUS_ENCRYPTION_KEYS")
	if err != nil || name == "" {
		return nil, err
	}
	var keys []Secret
	for item := range strings.SplitSeq(encoded, ",") {
		key, err := decodeKey("each key in "+name, item)
		if err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, nil
}

// valueOrFile returns the variable called name, or the content of the file that
// the variable name_FILE points to, and which of the two was set.
func valueOrFile(getenv func(string) string, name string) (source, value string, err error) {
	value = getenv(name)
	fileVariable := name + "_FILE"
	if path := getenv(fileVariable); path != "" {
		if value != "" {
			return "", "", fmt.Errorf("set either %s or %s, not both", name, fileVariable)
		}
		content, err := os.ReadFile(path) //nolint:gosec // The operator chooses the path.
		if err != nil {
			// The path is left out in case it is the key itself, set in the wrong variable.
			var pathErr *fs.PathError
			if errors.As(err, &pathErr) {
				err = pathErr.Err
			}
			return "", "", fmt.Errorf("the file named by %s cannot be read: %w", fileVariable, err)
		}
		return fileVariable, string(content), nil
	}
	if value == "" {
		return "", "", nil
	}
	return name, value, nil
}

func decodeKey(name, encoded string) (Secret, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil || len(key) != encryptionKeySize {
		return Secret{}, fmt.Errorf("%s must be %d bytes encoded as base64; create a key with: openssl rand -base64 32", name, encryptionKeySize)
	}
	return NewSecret(key), nil
}

func trustedProxies(getenv func(string) string) ([]netip.Prefix, error) {
	value := getenv("PLOTGRES_TRUSTED_PROXIES")
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	var prefixes []netip.Prefix
	for item := range strings.SplitSeq(value, ",") {
		item = strings.TrimSpace(item)
		prefix, ok := parseNetwork(item)
		if !ok {
			return nil, fmt.Errorf("PLOTGRES_TRUSTED_PROXIES must be a comma-separated list of addresses or networks such as 10.0.0.0/8, got %q", item)
		}
		prefixes = append(prefixes, prefix)
	}
	return prefixes, nil
}

// parseNetwork accepts a network, or an address as a network of one. Addresses
// are compared in their IPv4 form, so it converts IPv4-mapped networks, which
// would never match, and rejects those that cover more than IPv4.
func parseNetwork(value string) (netip.Prefix, bool) {
	prefix, err := netip.ParsePrefix(value)
	if err != nil {
		address, err := netip.ParseAddr(value)
		if err != nil || address.Zone() != "" {
			return netip.Prefix{}, false
		}
		prefix = netip.PrefixFrom(address, address.BitLen())
	}
	if prefix.Addr().Is4In6() {
		if prefix.Bits() < 96 {
			return netip.Prefix{}, false
		}
		prefix = netip.PrefixFrom(prefix.Addr().Unmap(), prefix.Bits()-96)
	}
	return prefix.Masked(), true
}

// The last label needs a letter, so that a mistyped address is not taken for a name.
var hostName = regexp.MustCompile(`^([A-Za-z0-9_-]+\.)*[A-Za-z0-9_-]*[A-Za-z_][A-Za-z0-9_-]*$`)

func allowedHosts(getenv func(string) string) (names []string, networks []netip.Prefix, err error) {
	value := getenv("PLOTGRES_ALLOWED_HOSTS")
	if value == "" {
		return nil, nil, nil
	}
	for item := range strings.SplitSeq(value, ",") {
		// The dot at the end of an absolute name makes no difference.
		item = strings.TrimSuffix(strings.TrimSpace(item), ".")
		network, ok := parseNetwork(item)
		switch {
		case ok:
			networks = append(networks, network)
		case hostName.MatchString(item):
			names = append(names, item)
		default:
			// An empty list is an error too, because it would allow every host.
			return nil, nil, fmt.Errorf("PLOTGRES_ALLOWED_HOSTS must be a comma-separated list of host names, addresses or networks such as 10.0.0.0/8, got %q", item)
		}
	}
	return names, networks, nil
}

func logLevel(getenv func(string) string) (slog.Level, error) {
	switch value := getenv("PLOTGRES_LOG_LEVEL"); value {
	case "debug":
		return slog.LevelDebug, nil
	case "", "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("PLOTGRES_LOG_LEVEL must be debug, info, warn or error, got %q", value)
	}
}
