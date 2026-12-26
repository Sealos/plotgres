package config

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// SQLHelpProvider is the interface that the server of a language model has.
type SQLHelpProvider string

// The values are stored in the metadata database.
const (
	// SQLHelpAnthropic is the Messages API of Anthropic.
	SQLHelpAnthropic SQLHelpProvider = "anthropic"
	// SQLHelpChatCompletions is what most other services have, and most programs that run a model on one's own server.
	SQLHelpChatCompletions SQLHelpProvider = "chat_completions"
)

// SQLHelp is the language model that helps with SQL.
type SQLHelp struct {
	Provider SQLHelpProvider
	// Address is what comes before /v1/messages or /chat/completions, without a slash at the end.
	Address string
	Model   string
	// Key is empty for a server that wants none.
	Key Secret
}

// SQLHelpLimits bound what is sent to a model, whoever set it up.
type SQLHelpLimits struct {
	// PerUser is how many requests one person can send in an hour, and Total how many all of them can in a day.
	PerUser, Total int
	// Bytes is the size of one request, without the fixed instructions.
	Bytes int
	// Time is how long an answer can take.
	Time time.Duration
}

const (
	sqlHelpAnthropicAddress = "https://api.anthropic.com"
	maxSQLHelpModel         = 200
	maxSQLHelpKey           = 4000
)

// Check puts the settings in their canonical form. plain is whether the address can be one without TLS. An error is
// the end of a sentence about field, which is address, model or key, and has no value.
func (c *SQLHelp) Check(plain bool) (field string, err error) {
	c.Address, c.Model = strings.TrimRight(strings.TrimSpace(c.Address), "/"), strings.TrimSpace(c.Model)
	if c.Address == "" && c.Provider == SQLHelpAnthropic {
		c.Address = sqlHelpAnthropicAddress
	}
	schemes, ok := "https://", strings.HasPrefix(c.Address, "https://")
	if plain {
		schemes, ok = "https:// or http://", ok || strings.HasPrefix(c.Address, "http://")
	}
	if !ok || !validSQLHelpAddress(c.Address) {
		return "address", fmt.Errorf("must start with %s and have no password, no question mark and no #, such as https://models.example.com/v1", schemes)
	}
	if !isPlainWord(c.Model, maxSQLHelpModel) {
		return "model", errors.New("must be the name that the provider gives the model, without spaces")
	}
	key := strings.TrimSpace(string(c.Key.Reveal()))
	switch {
	case key == "" && c.Provider == SQLHelpAnthropic:
		return "key", errors.New("is required for Anthropic")
	case key != "" && !isPlainWord(key, maxSQLHelpKey):
		return "key", errors.New("must be one word without special characters")
	}
	c.Key = Secret{}
	if key != "" {
		c.Key = NewSecret([]byte(key))
	}
	return "", nil
}

// isPlainWord is whether a text can stand in a header.
func isPlainWord(value string, most int) bool {
	return value != "" && len(value) <= most && !strings.ContainsFunc(value, func(r rune) bool { return r > unicode.MaxASCII || r <= ' ' || r == utf8.RuneError || r == 0x7f })
}

func validSQLHelpAddress(address string) bool {
	parsed, err := url.Parse(address)
	if err != nil || len(address) > maxWebhookAddress || parsed.Hostname() == "" || parsed.User != nil || strings.ContainsAny(address, "?#") ||
		// The policy for addresses compares the name that is dialled, which is always ASCII.
		strings.ContainsFunc(address, func(r rune) bool { return r > unicode.MaxASCII || r <= ' ' }) {
		return false
	}
	if port := parsed.Port(); port != "" {
		number, err := strconv.ParseUint(port, 10, 16)
		return err == nil && number > 0
	}
	return true
}

// sqlHelp returns nil if the environment does not set it. An administrator can then do it. The limits always count.
func sqlHelp(getenv func(string) string) (*SQLHelp, SQLHelpLimits, error) {
	var (
		limits             SQLHelpLimits
		kilobytes, seconds int
		errs               [4]error
	)
	limits.PerUser, errs[0] = positiveNumber(getenv, "PLOTGRES_SQL_HELP_PER_USER", 30, math.MaxInt32)
	limits.Total, errs[1] = positiveNumber(getenv, "PLOTGRES_SQL_HELP_TOTAL", 1000, math.MaxInt32)
	kilobytes, errs[2] = positiveNumber(getenv, "PLOTGRES_SQL_HELP_MAX_KILOBYTES", 40, 1000)
	seconds, errs[3] = positiveNumber(getenv, "PLOTGRES_SQL_HELP_TIMEOUT_SECONDS", 120, 900)
	limits.Bytes, limits.Time = kilobytes*1000, time.Duration(seconds)*time.Second
	model, err := sqlHelpModel(getenv)
	return model, limits, errors.Join(errors.Join(errs[:]...), err)
}

func sqlHelpModel(getenv func(string) string) (*SQLHelp, error) {
	provider, address, model := getenv("PLOTGRES_SQL_HELP_PROVIDER"), getenv("PLOTGRES_SQL_HELP_URL"), getenv("PLOTGRES_SQL_HELP_MODEL")
	source, key, err := valueOrFile(getenv, "PLOTGRES_SQL_HELP_KEY")
	if err != nil {
		return nil, err
	}
	// None of the messages has a value, because a secret can be in the wrong variable.
	c := &SQLHelp{Provider: SQLHelpProvider(provider), Address: address, Model: model, Key: NewSecret([]byte(key))}
	switch c.Provider {
	case "":
		if address+model+source != "" {
			return nil, errors.New("PLOTGRES_SQL_HELP_PROVIDER is required for the AI SQL assistant: anthropic or chat_completions; PLOTGRES_SQL_HELP_URL, PLOTGRES_SQL_HELP_MODEL and PLOTGRES_SQL_HELP_KEY do nothing without it")
		}
		return nil, nil
	case SQLHelpAnthropic, SQLHelpChatCompletions:
	default:
		return nil, errors.New("PLOTGRES_SQL_HELP_PROVIDER must be anthropic or chat_completions")
	}
	if field, err := c.Check(true); err != nil {
		variable := map[string]string{"address": "PLOTGRES_SQL_HELP_URL", "model": "PLOTGRES_SQL_HELP_MODEL", "key": "PLOTGRES_SQL_HELP_KEY (or its file)"}[field]
		return nil, fmt.Errorf("%s %w", variable, err)
	}
	return c, nil
}
