package slack

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/pgdial"
)

// The only hosts that get a request.
const (
	apiHost     = "slack.com"
	webhookHost = "hooks.slack.com"
)

const (
	postMessage = "https://" + apiHost + "/api/chat.postMessage"

	requestTimeout  = 20 * time.Second
	maxResponseSize = 1 << 20
	// maxRetryAfter is the longest pause that Slack can ask for. It usually asks for seconds.
	maxRetryAfter = time.Hour
)

// Network is how to reach Slack. Tests replace it.
type Network struct {
	Dial func(ctx context.Context, host string, port uint16) (net.Conn, error)
	// Roots are the trusted authorities. nil means those of the system.
	Roots *x509.CertPool
}

// newClient returns a client that reaches nothing but the hosts of Slack. A proxy from the
// environment would get around the policy for addresses, and a redirect could send the
// token elsewhere.
func newClient(network Network) *http.Client {
	return &http.Client{
		Timeout: requestTimeout,
		Transport: onlySlack{&http.Transport{
			DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
				host, _, err := net.SplitHostPort(address)
				if err != nil {
					return nil, fmt.Errorf("address of Slack: %w", err)
				}
				return network.Dial(ctx, host, 443)
			},
			TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: network.Roots},
			ForceAttemptHTTP2:      true,
			TLSHandshakeTimeout:    requestTimeout / 2,
			MaxResponseHeaderBytes: 64 << 10,
			MaxIdleConns:           2,
			IdleConnTimeout:        30 * time.Second,
		}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type onlySlack struct{ next http.RoundTripper }

func (t onlySlack) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || r.URL.Host != apiHost && r.URL.Host != webhookHost {
		return nil, errors.New("the address does not belong to Slack")
	}
	return t.next.RoundTrip(r)
}

// post sends a message. Every error is a delivery.Error, without the token or the address
// of the webhook.
func post(ctx context.Context, client *http.Client, settings config.Slack, channel string, message delivery.Message) error {
	secret := string(settings.Secret.Reveal())
	address, authorization := postMessage, "Bearer "+secret
	if settings.Method == config.SlackWebhook {
		address, authorization, channel = secret, "", ""
	}
	body, err := json.Marshal(compose(channel, message))
	if err != nil {
		return fmt.Errorf("write a message to Slack: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return &delivery.Error{Reason: "The address of the webhook is not valid.", Permanent: true}
	}
	request.Header.Set("Content-Type", "application/json; charset=utf-8")
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	response, err := client.Do(request)
	if err != nil {
		return &delivery.Error{Reason: "Plotgres cannot reach Slack: " + describe(err) + "."}
	}
	defer func() { _ = response.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(response.Body, maxResponseSize))
	if err != nil {
		return &delivery.Error{Reason: "The answer of Slack did not arrive: " + describe(err) + "."}
	}
	return judge(settings.Method, response, answer)
}

// describe leaves out the address of the request, which an url.Error has and which is a
// secret for a webhook.
func describe(err error) string {
	var (
		request *url.Error
		refused *pgdial.Error
		network net.Error
	)
	if errors.As(err, &request) {
		err = request.Err
	}
	switch {
	case errors.As(err, &refused):
		return refused.Detail()
	case errors.As(err, &network) && network.Timeout():
		return "it did not answer in time"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "it closed the connection"
	}
	return strings.TrimRight(err.Error(), " .")
}

// code is what Slack calls an error. Nothing else of an answer is shown or logged.
var code = regexp.MustCompile(`^[a-z][a-z_]{0,80}$`)

// judge reads an answer. The Web API says in a JSON object whether it took the message, and
// a webhook answers with the word ok or a code.
func judge(method config.SlackMethod, response *http.Response, answer []byte) error {
	taken, said := false, ""
	if method == config.SlackWebhook {
		said = strings.TrimSpace(string(answer))
		taken = response.StatusCode == http.StatusOK && said == "ok"
	} else {
		var result struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		}
		if json.Unmarshal(answer, &result) == nil {
			taken, said = response.StatusCode == http.StatusOK && result.OK, result.Error
		}
	}
	if taken {
		return nil
	}
	if !code.MatchString(said) {
		said = ""
	}
	if response.StatusCode == http.StatusTooManyRequests || said == "ratelimited" || said == "rate_limited" {
		seconds, _ := strconv.Atoi(response.Header.Get("Retry-After"))
		wait := time.Duration(min(max(seconds, 0), int(maxRetryAfter/time.Second))) * time.Second
		return &delivery.Error{Reason: "Slack takes no more messages for a moment, because there were too many.", RetryAfter: wait}
	}
	if said == "" {
		return &delivery.Error{Reason: fmt.Sprintf("Slack gave an answer that Plotgres does not understand, with the HTTP status %d.", response.StatusCode)}
	}
	reason, final := "Slack did not take the message", true
	if known, ok := reasons[said]; ok {
		reason = known
	} else if temporary[said] || response.StatusCode >= http.StatusInternalServerError {
		reason, final = "Slack could not take the message now", false
	}
	return &delivery.Error{Reason: reason + " (" + said + ").", Permanent: final}
}

const (
	reconnect    = "Slack does not accept the token any more. It has to be replaced in the settings for Slack"
	deadWebhook  = "The webhook does not exist any more. It has to be replaced in the settings for Slack"
	archived     = "The channel is archived"
	notAllowed   = "The rules of the workspace do not allow this message"
	noChannel    = "Slack does not know the channel, or it is private and the app is not in it"
	notInChannel = "The app is not in the channel. Invite it there, or give it the scope chat:write.public for public channels"
)

// reasons are the errors that someone has to do something about, in words. Everything that
// is neither here nor in temporary is final too: the same message would get the same answer.
// See https://docs.slack.dev/reference/methods/chat.postMessage and
// https://docs.slack.dev/messaging/sending-messages-using-incoming-webhooks.
var reasons = map[string]string{
	"account_inactive": reconnect, "invalid_auth": reconnect, "not_authed": reconnect, "token_expired": reconnect, "token_revoked": reconnect,
	"not_allowed_token_type": reconnect,
	"missing_scope":          "The token lacks the scope chat:write",
	"invalid_token":          deadWebhook, "no_active_hooks": deadWebhook, "no_service": deadWebhook, "no_service_id": deadWebhook, "no_team": deadWebhook,
	"team_disabled":     "The workspace is not active any more",
	"channel_not_found": noChannel, "is_archived": archived, "channel_is_archived": archived, "not_in_channel": notInChannel,
	"action_prohibited": notAllowed, "posting_to_general_channel_denied": notAllowed, "restricted_action": notAllowed,
	"restricted_action_read_only_channel": notAllowed, "restricted_action_thread_only_channel": notAllowed, "ekm_access_denied": notAllowed,
}

// temporary are the errors after which another attempt can work. After some of them the
// message can already be there, so that it arrives twice.
var temporary = map[string]bool{
	"fatal_error": true, "internal_error": true, "service_unavailable": true, "request_timeout": true, "rollup_error": true,
	"message_limit_exceeded": true, "org_login_required": true, "team_added_to_org": true, "accesslimited": true,
}
