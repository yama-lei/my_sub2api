package service

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestGetIQProbeConfigDefaults(t *testing.T) {
	cfg := (&Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey}).GetIQProbeConfig()
	require.False(t, cfg.Enabled)
	require.Equal(t, 24, cfg.IntervalHours)
	require.Equal(t, []string{"low", "high", "max"}, cfg.Efforts)
	require.Equal(t, []string{"single", "multi_turn"}, cfg.Suites)
	require.Equal(t, 2, cfg.Concurrency)
}

func TestGetIQProbeConfigFromExtra(t *testing.T) {
	cfg := (&Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Extra: map[string]any{
		"iq_probe_enabled":        true,
		"iq_probe_interval_hours": float64(0.5 * 2 * 6),
		"iq_probe_model":          " gpt-6.2-sol ",
		"iq_probe_efforts":        []any{"MAX", "bogus", "low", "low"},
		"iq_probe_suites":         []any{"multi_turn", "reasoning", "bogus"},
		"iq_probe_concurrency":    float64(9),
	}}).GetIQProbeConfig()
	require.True(t, cfg.Enabled)
	require.Equal(t, 6, cfg.IntervalHours)
	require.Equal(t, "gpt-6.2-sol", cfg.Model)
	require.Equal(t, []string{"low", "max"}, cfg.Efforts)
	require.Equal(t, []string{"multi_turn", "reasoning"}, cfg.Suites)
	require.Equal(t, maxIQProbeConcurrency, cfg.Concurrency)
}

func TestApplyProbeHistoryEffortInstructions(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set(accountTestProbePromptKey, "q2")
	c.Set(accountTestProbeHistoryKey, []ProbeTurn{{User: "q1", Assistant: "a1"}})
	c.Set(accountTestProbeEffortKey, "high")
	c.Set(accountTestProbeInstructionsKey, "short")
	payload := map[string]any{"instructions": "codex"}
	applyAccountTestProbeToResponsesPayload(c, payload, false)

	require.Equal(t, "short", payload["instructions"])
	require.Equal(t, map[string]any{"effort": "high"}, payload["reasoning"])
	input := payload["input"].([]map[string]any)
	require.Len(t, input, 3)
	require.Equal(t, "assistant", input[1]["role"])
	require.Equal(t, "output_text", input[1]["content"].([]map[string]any)[0]["type"])
	require.Equal(t, "q2", input[2]["content"].([]map[string]any)[0]["text"])
}

func TestRecordAccountTestUsage(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	recordAccountTestUsage(c, map[string]any{"usage": map[string]any{
		"input_tokens":          float64(4500),
		"output_tokens":         float64(900),
		"input_tokens_details":  map[string]any{"cached_tokens": float64(4200)},
		"output_tokens_details": map[string]any{"reasoning_tokens": float64(700)},
	}})
	v, ok := c.Get(accountTestUsageKey)
	require.True(t, ok)
	require.Equal(t, &AccountProbeUsage{InputTokens: 4500, CachedTokens: 4200, OutputTokens: 900, ReasoningTokens: 700}, v)
}
