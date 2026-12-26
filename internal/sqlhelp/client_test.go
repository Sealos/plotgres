package sqlhelp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/pgdial"
)

// model answers like one of the interfaces.
type model struct {
	status int
	answer string
	path   string
	header http.Header
	body   map[string]any
}

func (m *model) start(t *testing.T, provider config.SQLHelpProvider) (*Service, config.SQLHelp) {
	t.Helper()
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.path, m.header, m.body = r.URL.Path, r.Header, map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&m.body)
		if m.status == http.StatusFound {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(m.status)
		_, _ = io.WriteString(w, m.answer)
	}))
	t.Cleanup(web.Close)
	to := config.SQLHelp{Provider: provider, Address: web.URL + "/base", Model: "made-up", Key: config.NewSecret([]byte("hunter2"))}
	return &Service{fixed: &to, dialer: pgdial.NewDialer(nil, nil), limits: config.SQLHelpLimits{Time: 20 * time.Second}}, to
}

func TestBothInterfaces(t *testing.T) {
	m := &model{status: 200, answer: `{"type": "message", "content": [{"type": "thinking", "thinking": "hm", "text": "hm"}, {"type": "text", "text": "Two "}, {"type": "text", "text": "parts"}],
		"stop_reason": "end_turn", "usage": {"input_tokens": 12, "output_tokens": 3}}`}
	s, to := m.start(t, config.SQLHelpAnthropic)
	got, err := s.ask(t.Context(), to, prompt{"Rules", "Question"}, s.limits.Time)
	if err != nil || got.text != "Two parts" || *got.input != 12 || *got.output != 3 {
		t.Errorf("Anthropic: %+v, %v", got, err)
	}
	if m.path != "/base/v1/messages" || m.header.Get("Authorization") != "Bearer hunter2" || m.header.Get("Anthropic-Version") != "2026-10-21" || m.header.Get("Content-Type") != "application/json" {
		t.Errorf("Anthropic got %s %v", m.path, m.header)
	}
	if sent, _ := json.Marshal(m.body); string(sent) != `{"max_tokens":16000,"messages":[{"content":"Question","role":"user"}],"model":"made-up","system":"Rules"}` {
		t.Errorf("Anthropic got %s", sent)
	}

	m = &model{status: 200, answer: `{"choices": [{"message": {"role": "assistant", "content": "<think>hm</think>\nAn answer"}, "finish_reason": "stop"}], "usage": {"prompt_tokens": 7, "completion_tokens": 2}}`}
	s, to = m.start(t, config.SQLHelpChatCompletions)
	to.Key = config.Secret{}
	got, err = s.ask(t.Context(), to, prompt{"Rules", "Question"}, s.limits.Time)
	if err != nil || strings.TrimSpace(got.text) != "An answer" || *got.input != 7 || *got.output != 2 {
		t.Errorf("chat completions: %+v, %v", got, err)
	}
	if m.path != "/base/chat/completions" || m.header.Get("Authorization") != "" {
		t.Errorf("chat completions got %s %v", m.path, m.header)
	}
	if sent, _ := json.Marshal(m.body); string(sent) != `{"messages":[{"content":"Rules","role":"system"},{"content":"Question","role":"user"}],"model":"made-up"}` {
		t.Errorf("chat completions got %s", sent)
	}
}

func TestFailuresOfAModel(t *testing.T) {
	const chat, anthropic = config.SQLHelpChatCompletions, config.SQLHelpAnthropic
	for name, test := range map[string]struct {
		provider config.SQLHelpProvider
		status   int
		answer   string
		want     string
	}{
		"key":              {anthropic, 401, `{"type": "error", "error": {"type": "authentication_error", "message": "zebra"}}`, "does not accept the key (HTTP status 401, authentication_error)."},
		"model":            {chat, 404, `{"error": {"message": "zebra", "type": "not_found_error"}}`, "does not know the model or the address (HTTP status 404, not_found_error)."},
		"another type":     {chat, 400, `{"error": {"type": "Zebra said"}}`, "did not accept the request (HTTP status 400)."},
		"no JSON":          {chat, 502, "<html>zebra", "has a problem (HTTP status 502)."},
		"busy":             {anthropic, 429, "", "not accepting requests for a moment"},
		"redirect":         {chat, 302, "", "redirect, which Plotgres does not follow"},
		"cut off":          {anthropic, 200, `{"type": "message", "content": [{"type": "text", "text": "zebra"}], "stop_reason": "max_tokens"}`, "cut off"},
		"declined":         {anthropic, 200, `{"type": "message", "content": [], "stop_reason": "refusal"}`, "declined"},
		"cut off, chat":    {chat, 200, `{"choices": [{"message": {"content": "zebra"}, "finish_reason": "length"}]}`, "cut off"},
		"declined, chat":   {chat, 200, `{"choices": [{"message": {"content": null, "refusal": "zebra"}, "finish_reason": "stop"}]}`, "declined"},
		"nothing":          {chat, 200, `{"choices": [{"message": {"content": null}, "finish_reason": "stop"}]}`, "answered nothing"},
		"another form":     {chat, 200, `{"zebra": 1}`, "does not understand"},
		"another form too": {anthropic, 200, `[]`, "does not understand"},
		"too long":         {chat, 200, strings.Repeat(" ", maxAnswerSize+1), "too long"},
	} {
		m := &model{status: test.status, answer: test.answer}
		s, to := m.start(t, test.provider)
		if _, err := s.ask(t.Context(), to, prompt{}, s.limits.Time); err == nil || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), "zebra") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAModelThatDoesNotAnswer(t *testing.T) {
	web := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	defer web.Close()
	to := config.SQLHelp{Provider: config.SQLHelpChatCompletions, Address: web.URL, Model: "made-up"}
	s := &Service{fixed: &to, dialer: pgdial.NewDialer(nil, nil), limits: config.SQLHelpLimits{Time: time.Second}}
	if _, err := s.ask(t.Context(), to, prompt{}, s.limits.Time); err == nil || !strings.Contains(err.Error(), "within 1 seconds") {
		t.Errorf("too late: %v", err)
	}
	s.limits.Time = time.Minute
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(100*time.Millisecond, cancel)
	if _, err := s.ask(ctx, to, prompt{}, s.limits.Time); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
}

func TestAddressesFollowThePolicy(t *testing.T) {
	m := &model{status: 200}
	s, to := m.start(t, config.SQLHelpChatCompletions)
	// The host of the environment counts as listed.
	s.dialer = pgdial.NewDialer([]string{"db.example.com"}, nil)
	if _, err := s.ask(t.Context(), to, prompt{}, s.limits.Time); err == nil || !strings.Contains(err.Error(), "does not understand") {
		t.Errorf("of the environment: %v", err)
	}
	// One of the app does not, and needs TLS.
	s.fixed, m.path = nil, ""
	if _, err := s.ask(t.Context(), to, prompt{}, s.limits.Time); err == nil || !strings.Contains(err.Error(), "cannot reach") {
		t.Errorf("without TLS: %v", err)
	}
	to.Address = strings.Replace(to.Address, "http:", "https:", 1)
	if _, err := s.ask(t.Context(), to, prompt{}, s.limits.Time); err == nil || !strings.Contains(err.Error(), "PLOTGRES_ALLOWED_HOSTS") {
		t.Errorf("not listed: %v", err)
	}
	to.Address = "https://169.254.169.254/latest"
	s.dialer = pgdial.NewDialer(nil, nil)
	if _, err := s.ask(t.Context(), to, prompt{}, s.limits.Time); err == nil || !strings.Contains(err.Error(), "may not contact") {
		t.Errorf("metadata of a cloud: %v", err)
	}
	if m.path != "" {
		t.Errorf("it got a request to %s", m.path)
	}
}
