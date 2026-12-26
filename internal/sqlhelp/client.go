package sqlhelp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/outbound"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	// anthropicVersion is the version of https://platform.claude.com/docs/en/api/versioning that this client was written for.
	anthropicVersion = "2026-10-21"
	// anthropicTokens is how long an answer can be, with what the model thinks before. The interface wants a number.
	anthropicTokens = 16000
	maxAnswerSize   = 1 << 20
)

// prompt is all that a model gets, besides its name and the limit for the answer.
type prompt struct {
	Instructions string `json:"instructions"`
	Message      string `json:"message"`
}

// reply is what a model answered. The numbers are nil if it did not count.
type reply struct {
	text          string
	input, output *int
}

func failed(message string) *server.APIError { return server.Invalid("sql_help_failed", message) }

// ask sends one request and waits for the answer. An expected error is an APIError, and has neither the key, the address nor
// what the other side wrote, which could repeat what was sent.
func (s *Service) ask(ctx context.Context, to config.SQLHelp, p prompt, most time.Duration) (reply, error) {
	path, body := "/chat/completions", any(struct {
		Model    string        `json:"model"`
		Messages []chatMessage `json:"messages"`
	}{to.Model, []chatMessage{{"system", p.Instructions}, {"user", p.Message}}})
	if to.Provider == config.SQLHelpAnthropic {
		path, body = "/v1/messages", struct {
			Model     string        `json:"model"`
			MaxTokens int           `json:"max_tokens"`
			System    string        `json:"system"`
			Messages  []chatMessage `json:"messages"`
		}{to.Model, anthropicTokens, p.Instructions, []chatMessage{{"user", p.Message}}}
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return reply{}, fmt.Errorf("write a request for the model: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, most)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, to.Address+path, bytes.NewReader(encoded))
	if err != nil {
		return reply{}, failed("The address of the model is not valid. It has to be entered again in the settings.")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "Plotgres")
	if key := to.Key.Reveal(); len(key) > 0 {
		request.Header.Set("Authorization", "Bearer "+string(key))
	}
	if to.Provider == config.SQLHelpAnthropic {
		request.Header.Set("Anthropic-Version", anthropicVersion)
	}
	// The context ends first, so that there is one place that says why.
	client := outbound.NewClient(s.networkFor(request.URL), most+time.Minute, func(address *url.URL) bool { return address.String() == request.URL.String() })
	// Each request has a connection of its own, so that the address is checked each time.
	defer client.CloseIdleConnections()
	response, err := client.Do(request)
	if err != nil {
		return reply{}, unreachable(ctx, most, err)
	}
	defer func() { _ = response.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(response.Body, maxAnswerSize+1))
	if err != nil {
		return reply{}, unreachable(ctx, most, err)
	}
	if response.StatusCode != http.StatusOK {
		return reply{}, refusal(response.StatusCode, answer)
	}
	if len(answer) > maxAnswerSize {
		return reply{}, failed("The answer of the model is too long.")
	}
	if to.Provider == config.SQLHelpAnthropic {
		return readAnthropic(answer)
	}
	return readChat(answer)
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func unreachable(ctx context.Context, most time.Duration, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return failed(fmt.Sprintf("The model did not answer within %d seconds.", most/time.Second))
	}
	if ctx.Err() != nil {
		return ctx.Err() // Somebody stopped it.
	}
	return failed("Plotgres cannot reach the model: " + outbound.Describe(err) + ".")
}

// code is what both interfaces call a kind of error. Nothing else of a refusal is shown or logged.
var code = regexp.MustCompile(`^[a-z][a-z_]{0,60}$`)

func refusal(status int, answer []byte) error {
	reason := "The server of the model did not accept the request"
	switch {
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		reason = "The server of the model does not accept the key"
	case status == http.StatusNotFound:
		reason = "The server of the model does not know the model or the address"
	case status == http.StatusRequestEntityTooLarge:
		reason = "The request is too large for the model"
	case status == http.StatusTooManyRequests:
		reason = "The server of the model is not accepting requests for a moment"
	case status >= 300 && status < 400:
		reason = "The server of the model answered with a redirect, which Plotgres does not follow"
	case status >= 500:
		reason = "The server of the model has a problem"
	}
	var body struct {
		Error struct {
			Type string `json:"type"`
		} `json:"error"`
	}
	said := fmt.Sprintf("HTTP status %d", status)
	if json.Unmarshal(answer, &body) == nil && code.MatchString(body.Error.Type) {
		said += ", " + body.Error.Type
	}
	return failed(reason + " (" + said + ").")
}

var (
	errNotUnderstood = failed("The answer of the model has a form that Plotgres does not understand. Check the interface and the address in the settings.")
	errCutOff        = failed("The answer of the model was cut off, because it became too long. Ask for less at once.")
	errDeclined      = failed("The model declined to answer this.")
	errNothing       = failed("The model answered nothing.")
)

// complete checks that there is an answer.
func (r reply) complete() (reply, error) {
	if strings.TrimSpace(r.text) == "" {
		return r, errNothing
	}
	return r, nil
}

// readAnthropic reads https://platform.claude.com/docs/en/api/messages/create. What the model thought is in blocks of another
// type, and left out.
func readAnthropic(answer []byte) (reply, error) {
	var body struct {
		Type    string `json:"type"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
		Usage      struct {
			Input  *int `json:"input_tokens"`
			Output *int `json:"output_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(answer, &body) != nil || body.Type != "message" {
		return reply{}, errNotUnderstood
	}
	r := reply{input: body.Usage.Input, output: body.Usage.Output}
	switch body.StopReason {
	case "refusal":
		return r, errDeclined
	case "max_tokens", "model_context_window_exceeded":
		return r, errCutOff
	}
	for _, block := range body.Content {
		if block.Type == "text" {
			r.text += block.Text
		}
	}
	return r.complete()
}

// thoughts are what some models write before their answer, if their server does not take it out.
var thoughts = regexp.MustCompile(`(?s)^\s*<think>.*?</think>`)

// readChat reads the answer of an interface with chat completions.
func readChat(answer []byte) (reply, error) {
	var body struct {
		Choices []struct {
			Message struct {
				Content *string `json:"content"`
				Refusal *string `json:"refusal"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			Input  *int `json:"prompt_tokens"`
			Output *int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(answer, &body) != nil || len(body.Choices) == 0 {
		return reply{}, errNotUnderstood
	}
	r, choice := reply{input: body.Usage.Input, output: body.Usage.Output}, body.Choices[0]
	switch {
	case choice.FinishReason == "content_filter", choice.Message.Refusal != nil && *choice.Message.Refusal != "":
		return r, errDeclined
	case choice.FinishReason == "length":
		return r, errCutOff
	case choice.Message.Content != nil:
		r.text = thoughts.ReplaceAllString(*choice.Message.Content, "")
	}
	return r.complete()
}
