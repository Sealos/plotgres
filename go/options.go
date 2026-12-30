package plotgres

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Sealos/plotgres/internal/config"
)

// Option is a setting in code. It takes precedence over the environment.
type Option func(*settings)

// WithDatabaseURL sets the database where Plotgres keeps its own data, such as postgres://user:password@host:5432/database. It
// is PLOTGRES_DATABASE_URL in the environment, and required.
func WithDatabaseURL(url string) Option { return with("PLOTGRES_DATABASE_URL", url) }

// WithEncryptionKey sets the key for secrets such as the passwords of databases: 32 bytes in base64, from openssl rand -base64
// 32. It is PLOTGRES_ENCRYPTION_KEY in the environment, and required.
func WithEncryptionKey(key string) Option { return with("PLOTGRES_ENCRYPTION_KEY", key) }

// WithPublicURL sets the address where people open Plotgres, including the path, such as https://example.com/analytics. It is
// PLOTGRES_PUBLIC_URL in the environment, and required.
func WithPublicURL(url string) Option { return with("PLOTGRES_PUBLIC_URL", url) }

// DueWork says how schedules, alerts and reports run.
type DueWork string

// Values of [WithDueWork].
const (
	// DueInBackground runs them by themselves, for as long as Plotgres runs. It is the default.
	DueInBackground DueWork = "background"
	// DueByRoute runs them when something such as cron calls the route api/due-work below the path of Plotgres.
	DueByRoute DueWork = "route"
	// DueNever runs none, and nobody can create any.
	DueNever DueWork = "off"
)

// WithDueWork sets how schedules, alerts and reports run. It is PLOTGRES_DUE_WORK in the environment.
func WithDueWork(due DueWork) Option { return with("PLOTGRES_DUE_WORK", string(due)) }

// WithCronSecret sets what the caller of the route for due work has to send, at least 16 characters. It is
// PLOTGRES_CRON_SECRET in the environment, and required with [DueByRoute].
func WithCronSecret(secret string) Option { return with("PLOTGRES_CRON_SECRET", secret) }

// WithCronSeconds sets how long one call of the route for due work can take, from 15 to 3600 seconds. It is PLOTGRES_CRON_SECONDS
// in the environment. The default is 50.
func WithCronSeconds(seconds int) Option { return with("PLOTGRES_CRON_SECONDS", strconv.Itoa(seconds)) }

// WithSettings sets any other setting by its name in the environment, such as PLOTGRES_SMTP_HOST. All of them are at
// https://plotgres.com/configuration/.
func WithSettings(values map[string]string) Option {
	return func(s *settings) {
		for name, value := range values {
			if option, ok := optionOf[name]; ok {
				s.mistakes = append(s.mistakes, fmt.Errorf("%s does not belong into WithSettings. %s", name, option))
			}
			s.given[name] = value
		}
	}
}

// WithLogger sets where the log goes. Its handler also decides about the level, so PLOTGRES_LOG_LEVEL changes nothing then.
// Without it, the log goes to the standard error output, with one JSON object in each line.
//
// While there are no users, the token for the first administrator is in the log, as setup_token.
func WithLogger(logger *slog.Logger) Option { return func(s *settings) { s.logger = logger } }

// WithOnError sets a function that is called if Plotgres cannot start or stops unexpectedly. It is called at most once, in a
// goroutine of its own, and not after [Plotgres.Close], which waits for it. To close Plotgres because of the error, do it elsewhere.
func WithOnError(f func(error)) Option { return func(s *settings) { s.onError = f } }

func with(name, value string) Option { return func(s *settings) { s.given[name] = value } }

// optionOf has the settings with an option of their own, and those that mean nothing here, with what to do.
var optionOf = map[string]string{ //nolint:gosec // They are names.
	"PLOTGRES_DATABASE_URL":           "Use WithDatabaseURL.",
	"PLOTGRES_ENCRYPTION_KEY":         "Use WithEncryptionKey.",
	"PLOTGRES_PUBLIC_URL":             "Use WithPublicURL.",
	"PLOTGRES_DUE_WORK":               "Use WithDueWork.",
	"PLOTGRES_CRON_SECRET":            "Use WithCronSecret.",
	"PLOTGRES_CRON_SECONDS":           "Use WithCronSeconds.",
	listenAddress:                     "Your application listens, and Plotgres only answers the requests that it passes on.",
	"PLOTGRES_MEMORY_LIMIT_MEGABYTES": "Set GOMEMLIMIT, which is for your whole application.",
	"PLOTGRES_RUN_AS":                 "It is only for Node.js.",
}

const (
	listenAddress = "PLOTGRES_LISTEN_ADDRESS"
	databaseURL   = "PLOTGRES_DATABASE_URL"
	databaseFile  = databaseURL + "_FILE"
	schemaName    = "PLOTGRES_DATABASE_SCHEMA"
	ownPrefix     = "PLOTGRES_"
	// secretPrefix begins the names that files with connections choose, see docs/files.md.
	secretPrefix = "PLOTGRES_SECRET_" //nolint:gosec // It is the beginning of names.
)

type settings struct {
	given    map[string]string
	logger   *slog.Logger
	onError  func(error)
	mistakes []error
}

// sameSetting takes off what tells two names of one setting apart: a value, and the file that has it.
var sameSetting = regexp.MustCompile(`_FILE$|^(PLOTGRES_SAML_METADATA)_URL$`)

func settingOf(name string) string {
	if strings.HasPrefix(name, secretPrefix) {
		return name
	}
	return sameSetting.ReplaceAllString(name, "$1")
}

// load reads the settings. Of the environment, only what begins with PLOTGRES_ counts, because the rest is about the application.
func (s *settings) load() (config.Config, error) {
	decided, asked := map[string]bool{}, map[string]bool{databaseFile: true}
	for name := range s.given {
		decided[settingOf(name)] = true
	}
	given := maps.Clone(s.given) // Files with connections ask for variables later.
	read := func(name string) string {
		if value, ok := given[name]; ok {
			if value == "" && name == schemaName {
				return " " // See config.Getenv.
			}
			return value
		}
		if name == listenAddress || !strings.HasPrefix(name, ownPrefix) || decided[settingOf(name)] {
			return ""
		}
		return config.Getenv(name)
	}
	url, err := databaseURLFrom(read)
	cfg, loadErr := config.Load(func(name string) string {
		asked[name] = true
		if name == databaseURL {
			return url
		}
		return read(name)
	})
	cfg.Getenv = read // It keeps nothing for asked, which is only for now.
	mistakes := slices.Clone(s.mistakes)
	for _, name := range slices.Sorted(maps.Keys(s.given)) {
		// After a mistake, some settings are not asked for any more.
		if loadErr == nil && !asked[name] && !strings.HasPrefix(name, secretPrefix) && optionOf[name] == "" {
			mistakes = append(mistakes, fmt.Errorf("there is no setting %s. See https://plotgres.com/configuration/ for their names", name))
		}
	}
	if err != nil {
		mistakes = append(mistakes, err)
	} else if loadErr != nil {
		mistakes = append(mistakes, loadErr)
	}
	if read("PLOTGRES_PUBLIC_URL") == "" {
		mistakes = append(mistakes, errors.New("PLOTGRES_PUBLIC_URL is required: where people open Plotgres, such as https://example.com/analytics"))
	}
	if url == "" && err == nil && os.Getenv("DATABASE_URL") != "" {
		mistakes = append(mistakes, errors.New("there is a DATABASE_URL in the environment. Plotgres does not use it, because it can belong to your application"))
	}
	return cfg, errors.Join(mistakes...)
}

func databaseURLFrom(read func(string) string) (string, error) {
	url, file := read(databaseURL), read(databaseFile)
	if file == "" {
		return url, nil
	}
	if url != "" {
		return "", fmt.Errorf("set either %s or %s, not both", databaseURL, databaseFile)
	}
	content, err := os.ReadFile(file) //nolint:gosec // Whoever runs the application names it.
	if err != nil {
		if pathErr := new(os.PathError); errors.As(err, &pathErr) {
			err = pathErr.Err // The path could be the URL itself, set in the wrong variable.
		}
		return "", fmt.Errorf("the file named by %s cannot be read: %w", databaseFile, err)
	}
	return strings.TrimSpace(string(content)), nil
}
