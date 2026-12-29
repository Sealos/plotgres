// Package config reads the server configuration from environment variables.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"net"
	"net/mail"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/store/schema"
)

const (
	defaultListenAddress = ":8080"
	encryptionKeySize    = 32
	// maxDays is 100 years, for people who want to keep everything. PostgreSQL cannot
	// go back much further than a few thousand.
	maxDays = 36_500

	// maxDatabaseConnections is more than any PostgreSQL should have.
	maxDatabaseConnections = 1000

	databaseSchemaVariable = "PLOTGRES_DATABASE_SCHEMA"
)

// Config is a complete, validated configuration.
type Config struct {
	DatabaseURL Secret
	// DatabaseSchema is the schema of that database where Plotgres keeps its data.
	DatabaseSchema string
	// DatabaseConnections is how many connections to that database there can be, or 0 if only the URL can say it.
	DatabaseConnections int
	EncryptionKey       Secret
	// PreviousEncryptionKeys only decrypt, so that the key can be replaced.
	PreviousEncryptionKeys []Secret
	// AllowedHosts and AllowedNetworks restrict where connections can go. If both
	// are empty, there is no restriction.
	AllowedHosts    []string
	AllowedNetworks []netip.Prefix
	ListenAddress   string
	TrustedProxies  []netip.Prefix
	// PublicOrigin is where people open Plotgres, as browsers write it in the
	// Origin header. It is empty if not configured.
	PublicOrigin string
	// ExportRows and ExportMegabytes bound a CSV export. The limits of the
	// connection are for results on the screen.
	ExportRows      int
	ExportMegabytes int
	// HistoryDays, HistoryRows and AuditDays are how long records are kept.
	HistoryDays int
	HistoryRows int
	AuditDays   int
	// VersionDays is how long the earlier versions of questions and dashboards are kept after they were
	// replaced, and VersionCount how many of each one.
	VersionDays  int
	VersionCount int
	// ResultMegabytes and ResultTotalMegabytes bound one stored result and all together, as
	// they are stored. ResultDays is how long one is kept.
	ResultMegabytes      int
	ResultTotalMegabytes int
	ResultDays           int
	// SchedulesPerUser is how many scheduled questions one person can have.
	SchedulesPerUser int
	// AlertsPerUser is how many alerts one person can have.
	AlertsPerUser int
	// ReportsPerUser is how many scheduled reports one person can have.
	ReportsPerUser int
	SignIn         SignIn
	LogLevel       slog.Level
	// SMTP is nil if Plotgres sends no email.
	SMTP *SMTP
	// Slack is nil if the environment does not set it.
	Slack *Slack
	// TeamsWebhooks and Webhooks are nil if the environment does not set them.
	TeamsWebhooks []Webhook
	Webhooks      []Webhook
	// Sharing is about public links of dashboards.
	Sharing Sharing
	// API is about access tokens and the MCP server.
	API API
	// SecretsDirectory has the files that files with connections can name, or is empty. See internal/files.
	SecretsDirectory string
	// SQLHelp is nil if the environment does not set it.
	SQLHelp       *SQLHelp
	SQLHelpLimits SQLHelpLimits
	// Maps is about what is below the places of a map.
	Maps Maps
}

// SMTPTLS says how a connection to the SMTP server is encrypted. No mode falls back
// to a weaker one.
type SMTPTLS string

// Modes. Both encrypted ones verify the certificate and the host.
const (
	SMTPStartTLS SMTPTLS = "starttls" // starts without encryption, and must switch to TLS
	SMTPImplicit SMTPTLS = "tls"      // TLS from the first byte
	SMTPDisable  SMTPTLS = "disable"  // plaintext, without a password
)

// SMTP is the server that takes the email, and who sends it.
type SMTP struct {
	Host string
	Port uint16
	TLS  SMTPTLS
	// Username is empty if the server wants no authentication.
	Username string
	Password Secret
	From     mail.Address
	// AllowedDomains restrict the recipients. Empty means every domain.
	AllowedDomains []string
}

// Load reads the configuration through getenv. The returned error lists every
// problem, not just the first, and never contains a secret value.
func Load(getenv func(string) string) (Config, error) {
	var (
		cfg  Config
		errs [33]error
	)
	cfg.DatabaseURL, errs[0] = databaseURL(getenv)
	cfg.EncryptionKey, errs[1] = encryptionKey(getenv)
	cfg.ListenAddress, errs[2] = ListenAddress(getenv)
	cfg.SecretsDirectory, errs[31] = secretsDirectory(getenv)
	cfg.TrustedProxies, errs[3] = trustedProxies(getenv)
	cfg.LogLevel, errs[4] = logLevel(getenv)
	cfg.PublicOrigin, errs[5] = publicOrigin(getenv)
	cfg.PreviousEncryptionKeys, errs[6] = previousEncryptionKeys(getenv)
	cfg.AllowedHosts, cfg.AllowedNetworks, errs[7] = allowedHosts(getenv)
	cfg.ExportRows, errs[8] = positiveNumber(getenv, "PLOTGRES_EXPORT_MAX_ROWS", 1_000_000, math.MaxInt32)
	cfg.ExportMegabytes, errs[9] = positiveNumber(getenv, "PLOTGRES_EXPORT_MAX_MEGABYTES", 1000, math.MaxInt32)
	cfg.HistoryDays, errs[10] = positiveNumber(getenv, "PLOTGRES_HISTORY_DAYS", 90, maxDays)
	cfg.HistoryRows, errs[11] = positiveNumber(getenv, "PLOTGRES_HISTORY_MAX_ROWS", 500_000, math.MaxInt32)
	cfg.AuditDays, errs[12] = positiveNumber(getenv, "PLOTGRES_AUDIT_DAYS", 365, maxDays)
	cfg.ResultMegabytes, errs[13] = positiveNumber(getenv, "PLOTGRES_RESULT_MAX_MEGABYTES", 10, math.MaxInt32)
	cfg.ResultTotalMegabytes, errs[14] = positiveNumber(getenv, "PLOTGRES_RESULT_TOTAL_MEGABYTES", 1000, math.MaxInt32)
	cfg.ResultDays, errs[15] = positiveNumber(getenv, "PLOTGRES_RESULT_DAYS", 35, maxDays)
	cfg.SchedulesPerUser, errs[16] = positiveNumber(getenv, "PLOTGRES_SCHEDULES_PER_USER", 50, math.MaxInt32)
	if errs[13] == nil && errs[14] == nil && cfg.ResultMegabytes > cfg.ResultTotalMegabytes {
		errs[17] = errors.New("PLOTGRES_RESULT_MAX_MEGABYTES must not be more than PLOTGRES_RESULT_TOTAL_MEGABYTES")
	}
	cfg.SignIn, errs[18] = signIn(getenv)
	cfg.SMTP, errs[19] = smtp(getenv)
	cfg.Slack, errs[20] = slack(getenv)
	cfg.AlertsPerUser, errs[21] = positiveNumber(getenv, "PLOTGRES_ALERTS_PER_USER", 20, math.MaxInt32)
	cfg.ReportsPerUser, errs[22] = positiveNumber(getenv, "PLOTGRES_REPORTS_PER_USER", 20, math.MaxInt32)
	cfg.DatabaseSchema, errs[23] = databaseSchema(getenv)
	cfg.Sharing, errs[24] = sharing(getenv)
	cfg.API, errs[25] = api(getenv, cfg.PublicOrigin)
	cfg.TeamsWebhooks, cfg.Webhooks, errs[26] = webhooks(getenv)
	cfg.Maps, errs[27] = mapSettings(getenv)
	cfg.DatabaseConnections, errs[28] = databaseConnections(getenv)
	cfg.VersionDays, errs[29] = positiveNumber(getenv, "PLOTGRES_VERSION_DAYS", 365, maxDays)
	cfg.VersionCount, errs[30] = positiveNumber(getenv, "PLOTGRES_VERSION_MAX_COUNT", 100, math.MaxInt32)
	cfg.SQLHelp, cfg.SQLHelpLimits, errs[32] = sqlHelp(getenv)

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

func secretsDirectory(getenv func(string) string) (string, error) {
	directory := getenv("PLOTGRES_SECRETS_DIRECTORY")
	if directory != "" && !filepath.IsAbs(directory) {
		return "", errors.New("PLOTGRES_SECRETS_DIRECTORY must be the full path of a directory, which begins with /")
	}
	return directory, nil
}

func databaseURL(getenv func(string) string) (Secret, error) {
	value := getenv("PLOTGRES_DATABASE_URL")
	if value == "" {
		return Secret{}, errors.New("PLOTGRES_DATABASE_URL is required, for example postgres://user:password@host:5432/database")
	}
	if !strings.HasPrefix(value, "postgres://") && !strings.HasPrefix(value, "postgresql://") {
		return Secret{}, errors.New("PLOTGRES_DATABASE_URL must start with postgres:// or postgresql://")
	}
	// The parser's own message is dropped because it can quote the URL.
	if _, err := pgxpool.ParseConfig(value); err != nil {
		return Secret{}, errors.New("PLOTGRES_DATABASE_URL is not a valid PostgreSQL URL; special characters in the password must be percent-encoded")
	}
	return NewSecret([]byte(value)), nil
}

func databaseConnections(getenv func(string) string) (int, error) {
	const name = "PLOTGRES_DATABASE_CONNECTIONS"
	if getenv(name) == "" {
		return 0, nil
	}
	if store.NamesConnections(getenv("PLOTGRES_DATABASE_URL")) {
		return 0, fmt.Errorf("set either %s or %s in PLOTGRES_DATABASE_URL, not both", name, store.ConnectionsInURL)
	}
	return positiveNumber(getenv, name, 1, maxDatabaseConnections)
}

func databaseSchema(getenv func(string) string) (string, error) {
	name := getenv(databaseSchemaVariable)
	if name == "" {
		return schema.Default, nil
	}
	if err := schema.Check(name); err != nil {
		return "", fmt.Errorf("%s %w. Remove it to use the default, %s", databaseSchemaVariable, err, schema.Default)
	}
	return name, nil
}

// Getenv is os.Getenv, except that a name of the schema that is set but empty arrives as
// a space, which Load refuses. Elsewhere, empty means the default. But here, a mistake such
// as a variable that is not filled in would start Plotgres without its data.
func Getenv(name string) string {
	value, set := os.LookupEnv(name)
	if set && value == "" && name == databaseSchemaVariable {
		return " "
	}
	return value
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

func positiveNumber(getenv func(string) string, name string, fallback, most int) (int, error) {
	value := getenv(name)
	if value == "" {
		return fallback, nil
	}
	// The bound of 32 bits keeps a number of megabytes from overflowing as bytes.
	number, err := strconv.ParseInt(value, 10, 32)
	if err != nil || number < 1 || number > int64(most) {
		return 0, fmt.Errorf("%s must be a whole number from 1 to %d, got %q", name, most, value)
	}
	return int(number), nil
}

// smtp returns nil if no server is configured.
func smtp(getenv func(string) string) (*SMTP, error) {
	host, port, mode := getenv("PLOTGRES_SMTP_HOST"), getenv("PLOTGRES_SMTP_PORT"), getenv("PLOTGRES_SMTP_TLS")
	username, from, domains := getenv("PLOTGRES_SMTP_USERNAME"), getenv("PLOTGRES_SMTP_FROM"), getenv("PLOTGRES_SMTP_ALLOWED_DOMAINS")
	passwordSource, password, passwordErr := valueOrFile(getenv, "PLOTGRES_SMTP_PASSWORD")
	if host == "" {
		if port+mode+username+from+domains+passwordSource != "" || passwordErr != nil {
			return nil, errors.New("PLOTGRES_SMTP_HOST is required to send email; the other settings that start with PLOTGRES_SMTP do nothing without it")
		}
		return nil, nil
	}

	var errs []error
	refuse := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	c := &SMTP{Host: host, TLS: SMTPTLS(mode), Username: username}
	if address, err := netip.ParseAddr(host); (err != nil || address.Zone() != "") && !hostName.MatchString(strings.TrimSuffix(host, ".")) {
		// The value is left out because it could be an address with a password.
		refuse("PLOTGRES_SMTP_HOST must be only a host name or an address, such as smtp.example.com; the port goes into PLOTGRES_SMTP_PORT")
	}
	var defaultPort int
	switch c.TLS {
	case "", SMTPStartTLS:
		c.TLS, defaultPort = SMTPStartTLS, 587
	case SMTPImplicit:
		defaultPort = 465
	case SMTPDisable:
		defaultPort = 25
	default:
		refuse("PLOTGRES_SMTP_TLS must be starttls, tls or disable, got %q", mode)
	}
	number, err := positiveNumber(getenv, "PLOTGRES_SMTP_PORT", max(defaultPort, 1), math.MaxUint16)
	if err != nil {
		errs = append(errs, err)
	}
	c.Port = uint16(number) //nolint:gosec // It was checked to fit.

	// A file usually ends with a line break, which is not part of the password.
	password = strings.TrimSuffix(strings.TrimSuffix(password, "\n"), "\r")
	switch {
	case passwordErr != nil:
		errs = append(errs, passwordErr)
	case (username == "") != (password == ""):
		refuse("PLOTGRES_SMTP_USERNAME and PLOTGRES_SMTP_PASSWORD (or its file) belong together: set both, or neither if the server needs no password")
	case strings.ContainsFunc(username+password, unicode.IsControl):
		refuse("PLOTGRES_SMTP_USERNAME and PLOTGRES_SMTP_PASSWORD must be one line of text")
	case username != "" && c.TLS == SMTPDisable:
		refuse("PLOTGRES_SMTP_TLS=disable would send the password without encryption; use starttls or tls, or remove PLOTGRES_SMTP_USERNAME and the password")
	}
	c.Password = NewSecret([]byte(password))

	if sender, err := mail.ParseAddress(from); err != nil || strings.ContainsFunc(sender.Name+sender.Address, unicode.IsControl) {
		refuse("PLOTGRES_SMTP_FROM must be the address that the email comes from, such as plotgres@example.com or Plotgres <plotgres@example.com>")
	} else {
		c.From = *sender
	}
	if domains != "" {
		for item := range strings.SplitSeq(domains, ",") {
			domain := strings.ToLower(strings.TrimSpace(item))
			if !hostName.MatchString(domain) {
				// An empty list is an error too, because it would allow every domain.
				refuse("PLOTGRES_SMTP_ALLOWED_DOMAINS must be a comma-separated list of domains such as example.com, got %q", item)
				break
			}
			c.AllowedDomains = append(c.AllowedDomains, domain)
		}
	}
	if getenv("PLOTGRES_PUBLIC_URL") == "" {
		refuse("PLOTGRES_SMTP_HOST also needs PLOTGRES_PUBLIC_URL, because the links in the email start with it")
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return c, nil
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
