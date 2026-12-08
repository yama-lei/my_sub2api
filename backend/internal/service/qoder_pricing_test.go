package service

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBillingServiceOfficialPricing_QwenMiniMaxKimi(t *testing.T) {
	svc := NewBillingService(nil, nil)

	cases := []struct {
		model     string
		input     float64
		output    float64
		cacheRead float64
	}{
		{"qwen3.8-max", 2.00e-6, 6.00e-6, 0.20e-6},
		{"qwen3.8-flash", 0.15e-6, 0.47e-6, 0.015e-6},
		{"qwen3.7-max", 2.50e-6, 7.50e-6, 0.25e-6},
		{"qwen3.7-plus", 0.40e-6, 1.60e-6, 0.04e-6},
		{"minimax-m4", 0.80e-6, 3.10e-6, 0.05e-6},
		{"minimax-m3.1-flash", 0.15e-6, 0.60e-6, 0.015e-6},
		{"minimax-m3", 0.60e-6, 2.40e-6, 0.12e-6},
		{"kimi-k3.1-pro", 2.00e-6, 10.00e-6, 0.20e-6},
		{"kimi-k3.1-pro-highspeed", 4.00e-6, 20.00e-6, 0.20e-6},
		{"kimi-k2.8-preview", 1.00e-6, 4.00e-6, 0.25e-6},
		{"kimi-k3", 3.00e-6, 15.00e-6, 0.30e-6},
	}

	for _, tc := range cases {
		t.Run(tc.model, func(t *testing.T) {
			p, err := svc.GetModelPricing(tc.model)
			require.NoError(t, err)
			require.NotNil(t, p)
			require.InDelta(t, tc.input, p.InputPricePerToken, 1e-12)
			require.InDelta(t, tc.output, p.OutputPricePerToken, 1e-12)
			require.InDelta(t, tc.cacheRead, p.CacheReadPricePerToken, 1e-12)
		})
	}

	// qwen3.7-plus 长上下文 (>256K) 按官方 3 倍计费 ($1.20 / $4.80)
	longCost, err := svc.CalculateCost("qwen3.7-plus", UsageTokens{
		InputTokens:  300_000,
		OutputTokens: 100_000,
	}, 1.0)
	require.NoError(t, err)
	require.True(t, longCost.LongContextBillingApplied)
	require.InDelta(t, 300_000*1.20e-6+100_000*4.80e-6, longCost.TotalCost, 1e-9)

	// 负向保护：未知 qwen / kimi-k30 等不误命中
	for _, unknown := range []string{"qwen-max", "kimi-k30", "foo-kimi-k3-bar", "kimi-k3[1m]"} {
		_, err := svc.GetModelPricing(unknown)
		require.ErrorIs(t, err, ErrModelPricingUnavailable, "model %s should not match fallback", unknown)
	}
}

func TestOpenAIGatewayQoderResolvedModelHeaderBillsRawKeyByCanonicalModel(t *testing.T) {
	billing := NewBillingService(nil, nil)
	svc := &OpenAIGatewayService{billingService: billing}
	account := &Account{ID: 1, Platform: PlatformQoder, Type: AccountTypeOAuth}
	apiKey := &APIKey{ID: 2}
	headers := http.Header{}
	headers.Set(qoderResolvedModelHeader, "minimax-m4")
	result := &OpenAIForwardResult{
		Model:           "mmodel",
		UpstreamModel:   "mmodel",
		UpstreamHeaders: headers,
	}
	candidates := usageBillingModelCandidates(
		result.Model,
		result.UpstreamModel,
		headers.Get(qoderResolvedModelHeader),
	)
	cost, err := svc.calculateOpenAIRecordUsageCost(
		context.Background(),
		result,
		apiKey,
		candidates,
		1.0, 1.0, 1.0, 1.0,
		UsageTokens{InputTokens: 1_000_000, OutputTokens: 1_000_000},
		"",
		nil,
		false,
		openAIUsagePricingAt(nil),
	)
	require.NoError(t, err)
	require.NotNil(t, cost)
	require.InDelta(t, 0.80+3.10, cost.TotalCost, 1e-9)
	require.True(t, account.IsQoder())
}
