package config

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// SlackMethod is how messages get into Slack.
type SlackMethod string

// The values are stored in the metadata database.
const (
	SlackWebhook  SlackMethod = "webhook"   // an address for one channel, which Slack knows
	SlackBotToken SlackMethod = "bot_token" // a token of an app, for the listed channels
)

// Slack is a workspace that gets messages.
type Slack struct {
	Method SlackMethod
	// Secret is the address of the webhook, or the token.
	Secret Secret
	// Channels are those that may be used, and DefaultChannel is one of them. Both are
	// empty for a webhook.
	Channels       []string
	DefaultChannel string
}

var (
	slackWebhook = regexp.MustCompile(`^https://hooks\.slack\.com/services/[A-Za-z0-9]+/[A-Za-z0-9]+/[A-Za-z0-9]+$`)
	slackToken   = regexp.MustCompile(`^xoxb-[A-Za-z0-9-]+$`)
	slackID      = regexp.MustCompile(`^[CG][A-Z0-9]{6,30}$`)
)

// ValidSlackSecret reports whether a secret has the form that Slack gives it. It also
// keeps the address of a webhook on the host of Slack.
func ValidSlackSecret(method SlackMethod, secret string) bool {
	switch method {
	case SlackWebhook:
		return slackWebhook.MatchString(secret)
	case SlackBotToken:
		return slackToken.MatchString(secret)
	}
	return false
}

// SlackChannel returns a channel as Plotgres writes it: an ID such as C0123456789, or a
// name with a # in front. Slack has no names with capital letters, and no other IDs.
func SlackChannel(value string) (channel string, ok bool) {
	value = strings.TrimSpace(value)
	if slackID.MatchString(value) {
		return value, true
	}
	name := strings.TrimPrefix(value, "#")
	letters := []rune(name)
	valid := len(letters) > 0 && len(letters) <= 80 && !slices.ContainsFunc(letters, func(r rune) bool {
		return r != '-' && r != '_' && !unicode.IsDigit(r) && !unicode.IsMark(r) && (!unicode.IsLetter(r) || unicode.IsUpper(r))
	})
	return "#" + name, valid
}

// slack returns nil if the environment does not set it. An administrator can then do it.
func slack(getenv func(string) string) (*Slack, error) {
	webhookSource, webhook, webhookErr := valueOrFile(getenv, "PLOTGRES_SLACK_WEBHOOK_URL")
	tokenSource, token, tokenErr := valueOrFile(getenv, "PLOTGRES_SLACK_BOT_TOKEN")
	fallback, channels := getenv("PLOTGRES_SLACK_DEFAULT_CHANNEL"), getenv("PLOTGRES_SLACK_CHANNELS")
	if err := errors.Join(webhookErr, tokenErr); err != nil {
		return nil, err
	}
	// None of the messages has a value, because a secret can be in the wrong variable.
	var errs []error
	refuse := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	c := &Slack{}
	switch {
	case webhookSource != "" && tokenSource != "":
		return nil, fmt.Errorf("set either %s or %s, not both", webhookSource, tokenSource)
	case webhookSource != "":
		c.Method, c.Secret = SlackWebhook, NewSecret([]byte(strings.TrimSpace(webhook)))
		if !ValidSlackSecret(c.Method, string(c.Secret.Reveal())) {
			refuse("%s must be the address of an incoming webhook, such as https://hooks.slack.com/services/T000/B000/XXXX", webhookSource)
		}
		if fallback+channels != "" {
			refuse("PLOTGRES_SLACK_DEFAULT_CHANNEL and PLOTGRES_SLACK_CHANNELS only work with PLOTGRES_SLACK_BOT_TOKEN: a webhook has one channel, which was chosen in Slack")
		}
	case tokenSource != "":
		c.Method, c.Secret = SlackBotToken, NewSecret([]byte(strings.TrimSpace(token)))
		if !ValidSlackSecret(c.Method, string(c.Secret.Reveal())) {
			refuse("%s must be the bot token of a Slack app, which starts with xoxb-", tokenSource)
		}
		var ok bool
		if c.DefaultChannel, ok = SlackChannel(fallback); !ok {
			refuse("PLOTGRES_SLACK_DEFAULT_CHANNEL is required with %s: the name of a channel, such as #alerts, or its ID, such as C0123456789", tokenSource)
		}
		c.Channels = []string{c.DefaultChannel}
		if channels != "" {
			for item := range strings.SplitSeq(channels, ",") {
				channel, ok := SlackChannel(item)
				if !ok {
					refuse("PLOTGRES_SLACK_CHANNELS must be a comma-separated list of names of channels, such as #alerts, or their IDs, such as C0123456789")
					break
				}
				if !slices.Contains(c.Channels, channel) {
					c.Channels = append(c.Channels, channel)
				}
			}
		}
	case fallback+channels != "":
		return nil, errors.New("PLOTGRES_SLACK_BOT_TOKEN is required to send messages to Slack; PLOTGRES_SLACK_DEFAULT_CHANNEL and PLOTGRES_SLACK_CHANNELS do nothing without it")
	default:
		return nil, nil
	}
	if getenv("PLOTGRES_PUBLIC_URL") == "" {
		refuse("%s%s also needs PLOTGRES_PUBLIC_URL, because the links in the messages start with it", webhookSource, tokenSource)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return c, nil
}
