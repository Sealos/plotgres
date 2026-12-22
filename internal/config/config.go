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
	"net/url"
	"os"
	"strconv"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	defaultListenAddress = ":8080"
	encryptionKeySize    = 32
)

// Config is a complete, validated configuration.
type Config struct {
	DatabaseURL    Secret
	EncryptionKey  Secret
	ListenAddress  string
	TrustedProxies []netip.Prefix
	// PublicOrigin is where people open Plotgres, as browsers write it in the
	// Origin header. It is empty if not configured.
	PublicOrigin string
	LogLevel     slog.Level
}

// Load reads the configuration through getenv. The returned error lists every
// problem, not just the first, and never contains a secret value.
func Load(getenv func(string) string) (Config, error) {
	var (
		cfg  Config
		errs [6]error
	)
	cfg.DatabaseURL, errs[0] = databaseURL(getenv)
	cfg.EncryptionKey, errs[1] = encryptionKey(getenv)
	cfg.ListenAddress, errs[2] = ListenAddress(getenv)
	cfg.TrustedProxies, errs[3] = trustedProxies(getenv)
	cfg.LogLevel, errs[4] = logLevel(getenv)
	cfg.PublicOrigin, errs[5] = publicOrigin(getenv)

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
	name := "PLOTGRES_ENCRYPTION_KEY"
	encoded := getenv(name)
	if path := getenv("PLOTGRES_ENCRYPTION_KEY_FILE"); path != "" {
		if encoded != "" {
			return Secret{}, errors.New("set either PLOTGRES_ENCRYPTION_KEY or PLOTGRES_ENCRYPTION_KEY_FILE, not both")
		}
		name = "PLOTGRES_ENCRYPTION_KEY_FILE"
		content, err := os.ReadFile(path) //nolint:gosec // The operator chooses the path.
		if err != nil {
			// The path is left out in case it is the key itself, set in the wrong variable.
			var pathErr *fs.PathError
			if errors.As(err, &pathErr) {
				err = pathErr.Err
			}
			return Secret{}, fmt.Errorf("the file named by PLOTGRES_ENCRYPTION_KEY_FILE cannot be read: %w", err)
		}
		encoded = string(content)
	} else if encoded == "" {
		return Secret{}, errors.New("PLOTGRES_ENCRYPTION_KEY or PLOTGRES_ENCRYPTION_KEY_FILE is required; create a key with: openssl rand -base64 32")
	}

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
		prefix, err := netip.ParsePrefix(item)
		if err != nil {
			address, addressErr := netip.ParseAddr(item)
			if addressErr != nil || address.Zone() != "" {
				return nil, fmt.Errorf("PLOTGRES_TRUSTED_PROXIES must be a comma-separated list of addresses or networks such as 10.0.0.0/8, got %q", item)
			}
			prefix = netip.PrefixFrom(address, address.BitLen())
		}
		// Requests are compared by their IPv4 address, so mapped forms would never match.
		if prefix.Addr().Is4In6() {
			if prefix.Bits() < 96 {
				return nil, fmt.Errorf("PLOTGRES_TRUSTED_PROXIES has %q, which covers more than IPv4; write it as an IPv4 network", item)
			}
			prefix = netip.PrefixFrom(prefix.Addr().Unmap(), prefix.Bits()-96)
		}
		prefixes = append(prefixes, prefix.Masked())
	}
	return prefixes, nil
}

func publicOrigin(getenv func(string) string) (string, error) {
	value := getenv("PLOTGRES_PUBLIC_URL")
	if value == "" {
		return "", nil
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || parsed.User != nil {
		// The value is left out because it could contain a password.
		return "", errors.New("PLOTGRES_PUBLIC_URL must be an address such as https://plotgres.example.com")
	}
	if strings.Trim(parsed.Path, "/") != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("PLOTGRES_PUBLIC_URL must not have a path: Plotgres is served from the root of its address")
	}
	host := strings.ToLower(parsed.Host)
	if strings.ContainsFunc(host, func(r rune) bool { return r > unicode.MaxASCII }) {
		return "", errors.New("PLOTGRES_PUBLIC_URL must have an ASCII host; write an international name in its xn-- form")
	}
	if strings.Contains(parsed.Hostname(), ":") {
		address, err := netip.ParseAddr(parsed.Hostname())
		if err != nil || address.Zone() != "" {
			return "", errors.New("PLOTGRES_PUBLIC_URL has an invalid IPv6 address")
		}
		host = "[" + browserIPv6(address) + "]"
		if port := parsed.Port(); port != "" {
			host += ":" + port
		}
	}
	// Browsers leave out the default port.
	defaultPort := map[string]string{"http": ":80", "https": ":443"}[parsed.Scheme]
	return parsed.Scheme + "://" + strings.TrimSuffix(strings.TrimSuffix(host, defaultPort), ":"), nil
}

// browserIPv6 differs from address.String only in that browsers write no part
// of an IPv4-mapped address in decimal.
func browserIPv6(address netip.Addr) string {
	if !address.Is4In6() {
		return address.String()
	}
	b := address.As16()
	return fmt.Sprintf("::ffff:%x:%x", uint16(b[12])<<8|uint16(b[13]), uint16(b[14])<<8|uint16(b[15]))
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
