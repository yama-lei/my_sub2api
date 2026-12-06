package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// Background fingerprint probes (ModelTrace) reuse the account connection test
// so routing, auth, proxies and header overrides match the real account. The
// probe prompt rides on the gin context and replaces the "hi" test message.
const (
	accountTestProbePromptKey   = "account_test_probe_prompt"
	accountTestObservedModelKey = "account_test_observed_model"
	// IQ probes: prior conversation turns, reasoning effort and a fixed short
	// instructions string (so no Codex prompt is injected by us), plus the
	// usage block captured from response.completed.
	accountTestProbeHistoryKey      = "account_test_probe_history"
	accountTestProbeEffortKey       = "account_test_probe_effort"
	accountTestProbeInstructionsKey = "account_test_probe_instructions"
	accountTestUsageKey             = "account_test_usage"
	// Injection probes: a full input list (replaces prompt/history), a flag to
	// send no instructions at all, and per-request client headers.
	accountTestProbeRawInputKey   = "account_test_probe_raw_input"
	accountTestProbeNoInstrKey    = "account_test_probe_no_instructions"
	accountTestProbeHeadersKey    = "account_test_probe_headers"
	accountTestProbeBodyExtrasKey = "account_test_probe_body_extras"

	// accountTestProbeMaxTokens leaves room for ~330 integers plus separators
	// (same budget as the ModelTrace reference client).
	accountTestProbeMaxTokens = 4096
)

// AccountProbeRun is the outcome of one probe request.
type AccountProbeRun struct {
	Text          string
	ObservedModel string
	ErrorMessage  string
	LatencyMs     int64
	// Usage is the Responses usage block (input/output tokens and details),
	// when the upstream reported one.
	Usage *AccountProbeUsage
}

// AccountProbeUsage is the token usage the upstream reported for one probe.
type AccountProbeUsage struct {
	InputTokens     int64 `json:"input_tokens"`
	CachedTokens    int64 `json:"cached_tokens"`
	OutputTokens    int64 `json:"output_tokens"`
	ReasoningTokens int64 `json:"reasoning_tokens"`
}

// ProbeTurn is one earlier exchange of a multi-turn probe conversation.
type ProbeTurn struct {
	User      string
	Assistant string
}

// AccountProbeRequest is a probe beyond a single prompt: earlier turns,
// reasoning effort and an explicit instructions string. Only the Responses
// test path (OpenAI accounts) honours History, Effort and Instructions.
type AccountProbeRequest struct {
	Prompt       string
	History      []ProbeTurn
	Effort       string
	Instructions string
	// RawInput, when set, is sent as the Responses input list as-is (Prompt
	// and History are ignored for the body).
	RawInput []map[string]any
	// NoInstructions sends the request without an instructions field.
	NoInstructions bool
	// Headers are set on the upstream request after the default probe
	// headers; an empty value deletes the header.
	Headers map[string]string
	// BodyExtras are extra top-level Responses fields (store, include, ...).
	BodyExtras map[string]any
}

type probeAccountOverrideKey struct{}

// WithProbeAccount makes probe requests on ctx use account (not saved in the
// database) instead of loading one by ID. Only OpenAI API-key accounts on the
// Responses path are supported.
func WithProbeAccount(ctx context.Context, account *Account) context.Context {
	return context.WithValue(ctx, probeAccountOverrideKey{}, account)
}

func probeAccountOverride(ctx context.Context) *Account {
	if ctx == nil {
		return nil
	}
	a, _ := ctx.Value(probeAccountOverrideKey{}).(*Account)
	return a
}

// RunProbeBackground sends prompt to the account through the connection test
// path and returns the generated text.
func (s *AccountTestService) RunProbeBackground(ctx context.Context, accountID int64, modelID string, prompt string) AccountProbeRun {
	return s.RunProbeRequest(ctx, accountID, modelID, AccountProbeRequest{Prompt: prompt})
}

// RunProbeRequest is RunProbeBackground with conversation history, effort and
// instructions.
func (s *AccountTestService) RunProbeRequest(ctx context.Context, accountID int64, modelID string, probe AccountProbeRequest) AccountProbeRun {
	startedAt := time.Now()
	w := httptest.NewRecorder()
	ginCtx, _ := gin.CreateTestContext(w)
	ginCtx.Request = (&http.Request{}).WithContext(ctx)
	ginCtx.Set(accountTestBackgroundKey, true)
	ginCtx.Set(accountTestProbePromptKey, probe.Prompt)
	if len(probe.History) > 0 {
		ginCtx.Set(accountTestProbeHistoryKey, probe.History)
	}
	if e := strings.TrimSpace(probe.Effort); e != "" {
		ginCtx.Set(accountTestProbeEffortKey, e)
	}
	if ins := strings.TrimSpace(probe.Instructions); ins != "" {
		ginCtx.Set(accountTestProbeInstructionsKey, ins)
	}
	if len(probe.RawInput) > 0 {
		ginCtx.Set(accountTestProbeRawInputKey, probe.RawInput)
	}
	if probe.NoInstructions {
		ginCtx.Set(accountTestProbeNoInstrKey, true)
	}
	if len(probe.Headers) > 0 {
		ginCtx.Set(accountTestProbeHeadersKey, probe.Headers)
	}
	if len(probe.BodyExtras) > 0 {
		ginCtx.Set(accountTestProbeBodyExtrasKey, probe.BodyExtras)
	}

	var testErr error
	if override := probeAccountOverride(ctx); override != nil {
		testErr = s.testOpenAIAccountConnection(ginCtx, override, modelID, probe.Prompt, AccountTestModeDefault)
	} else {
		testErr = s.TestAccountConnection(ginCtx, accountID, modelID, probe.Prompt, AccountTestModeDefault)
	}
	text, errMsg := parseTestSSEOutput(w.Body.String())
	if errMsg == "" && testErr != nil {
		errMsg = testErr.Error()
	}
	run := AccountProbeRun{
		Text:          text,
		ObservedModel: ginCtx.GetString(accountTestObservedModelKey),
		ErrorMessage:  errMsg,
		LatencyMs:     time.Since(startedAt).Milliseconds(),
	}
	if v, ok := ginCtx.Get(accountTestUsageKey); ok {
		if usage, ok := v.(*AccountProbeUsage); ok {
			run.Usage = usage
		}
	}
	return run
}

// recordAccountTestUsage keeps the usage block of a Responses completion event.
func recordAccountTestUsage(c *gin.Context, response map[string]any) {
	if c == nil || response == nil {
		return
	}
	raw, ok := response["usage"].(map[string]any)
	if !ok {
		return
	}
	usage := &AccountProbeUsage{
		InputTokens:  probeUsageInt(raw["input_tokens"]),
		OutputTokens: probeUsageInt(raw["output_tokens"]),
	}
	if d, ok := raw["input_tokens_details"].(map[string]any); ok {
		usage.CachedTokens = probeUsageInt(d["cached_tokens"])
	}
	if d, ok := raw["output_tokens_details"].(map[string]any); ok {
		usage.ReasoningTokens = probeUsageInt(d["reasoning_tokens"])
	}
	c.Set(accountTestUsageKey, usage)
}

func probeUsageInt(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	}
	return 0
}

func accountTestProbePrompt(c *gin.Context) string {
	if c == nil {
		return ""
	}
	return strings.TrimSpace(c.GetString(accountTestProbePromptKey))
}

// applyAccountTestProbeToResponsesPayload swaps the Responses test input for the
// probe prompt. API-key upstreams get no Codex instructions so the sampled
// distribution matches a plain API call, which is how the bank was collected.
func applyAccountTestProbeToResponsesPayload(c *gin.Context, payload map[string]any, isOAuth bool) {
	prompt := accountTestProbePrompt(c)
	if prompt == "" {
		return
	}
	var input []map[string]any
	if v, ok := c.Get(accountTestProbeHistoryKey); ok {
		if history, ok := v.([]ProbeTurn); ok {
			for _, turn := range history {
				input = append(input,
					map[string]any{"role": "user", "content": []map[string]any{{"type": "input_text", "text": turn.User}}},
					map[string]any{"role": "assistant", "content": []map[string]any{{"type": "output_text", "text": turn.Assistant}}},
				)
			}
		}
	}
	input = append(input, map[string]any{
		"role":    "user",
		"content": []map[string]any{{"type": "input_text", "text": prompt}},
	})
	payload["input"] = input
	if v, ok := c.Get(accountTestProbeRawInputKey); ok {
		if raw, ok := v.([]map[string]any); ok && len(raw) > 0 {
			payload["input"] = raw
		}
	}
	if v, ok := c.Get(accountTestProbeBodyExtrasKey); ok {
		if extras, ok := v.(map[string]any); ok {
			for k, val := range extras {
				if k != "model" && k != "input" && k != "instructions" && k != "stream" {
					payload[k] = val
				}
			}
		}
	}
	if c.GetBool(accountTestProbeNoInstrKey) {
		delete(payload, "instructions")
	} else if ins := strings.TrimSpace(c.GetString(accountTestProbeInstructionsKey)); ins != "" {
		payload["instructions"] = ins
	} else if !isOAuth {
		delete(payload, "instructions")
	}
	if effort := strings.TrimSpace(c.GetString(accountTestProbeEffortKey)); effort != "" {
		payload["reasoning"] = map[string]any{"effort": effort}
	}
}

// applyAccountTestProbeHeaders sets the probe's own client headers; an empty
// value removes the header.
func applyAccountTestProbeHeaders(c *gin.Context, h http.Header) {
	if c == nil || h == nil {
		return
	}
	v, ok := c.Get(accountTestProbeHeadersKey)
	if !ok {
		return
	}
	headers, ok := v.(map[string]string)
	if !ok {
		return
	}
	for k, val := range headers {
		if val == "" {
			h.Del(k)
		} else {
			h.Set(k, val)
		}
	}
}

// applyAccountTestProbeToClaudePayload swaps the Messages test input for the
// probe prompt and raises max_tokens.
func applyAccountTestProbeToClaudePayload(c *gin.Context, payload map[string]any) {
	prompt := accountTestProbePrompt(c)
	if prompt == "" {
		return
	}
	payload["messages"] = []map[string]any{{
		"role":    "user",
		"content": []map[string]any{{"type": "text", "text": prompt}},
	}}
	payload["max_tokens"] = accountTestProbeMaxTokens
}

// recordAccountTestObservedModel keeps the model the upstream declared.
func recordAccountTestObservedModel(c *gin.Context, model string) {
	if c == nil || strings.TrimSpace(model) == "" || c.GetString(accountTestObservedModelKey) != "" {
		return
	}
	c.Set(accountTestObservedModelKey, strings.TrimSpace(model))
}
