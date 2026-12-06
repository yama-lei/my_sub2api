package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tiktoken-go/tokenizer"
)

func TestInjectExpectedCountsFraming(t *testing.T) {
	codec, err := tokenizer.Get(tokenizer.O200kBase)
	require.NoError(t, err)
	ins := injectTokenCount(codec, injectInstructions)
	msg := injectTokenCount(codec, injectTinyPrompt)
	require.Positive(t, ins)
	require.Positive(t, msg)
	// Two messages with 4 framing tokens each plus 2 for reply priming.
	require.Equal(t, ins+msg+4+4+2, injectExpected(codec, injectInstructions, []string{injectTinyPrompt}))
	require.Equal(t, msg+4+2, injectExpected(codec, "", []string{injectTinyPrompt}))
}

func TestBuildInjectRequestsShapes(t *testing.T) {
	codec, err := tokenizer.Get(tokenizer.O200kBase)
	require.NoError(t, err)
	reqs := buildInjectRequests(codec, "gpt-6.2-sol", time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC))
	kinds := make([]string, 0, len(reqs))
	for _, r := range reqs {
		kinds = append(kinds, r.kind)
	}
	require.Equal(t, []string{"plain", "plain", "plain", "calib", "codex", "codex_ins"}, kinds)
	require.Greater(t, reqs[3].expected, reqs[0].expected)
	codex, codexIns := reqs[4], reqs[5]
	require.True(t, codex.probe.NoInstructions)
	require.False(t, codexIns.probe.NoInstructions)
	require.Equal(t, injectInstructions, codexIns.probe.Instructions)
	require.Len(t, codex.probe.RawInput, 4)
	require.Equal(t, "developer", codex.probe.RawInput[0]["role"])
	require.Equal(t, codexIns.expected-codex.expected, injectTokenCount(codec, injectInstructions)+injectMessageFraming)
	require.Equal(t, "", reqs[0].probe.Headers["Originator"], "plain requests drop the Codex originator")
}

func injectDetail(plain []int64, calib int64, codex, codexIns *int64, builtin int64) *InjectProbeDetail {
	d := &InjectProbeDetail{Threshold: InjectProbeThreshold, CodexBuiltinTokens: builtin}
	for _, v := range plain {
		d.Samples = append(d.Samples, InjectSample{Kind: "plain", Input: 100 + v, Expected: 100, Extra: v})
	}
	d.Samples = append(d.Samples, InjectSample{Kind: "calib", Input: 500 + calib, Expected: 500, Extra: calib})
	if codex != nil {
		d.Samples = append(d.Samples, InjectSample{Kind: "codex", Input: 9000 + *codex, Expected: 9000, Extra: *codex})
	}
	if codexIns != nil {
		d.Samples = append(d.Samples, InjectSample{Kind: "codex_ins", Input: 9010 + *codexIns, Expected: 9010, Extra: *codexIns})
	}
	classifyInjectProbe(d)
	return d
}

func i64(v int64) *int64 { return &v }

func TestInjectVerdicts(t *testing.T) {
	cases := []struct {
		name         string
		d            *InjectProbeDetail
		verdict      string
		codexDefault string
	}{
		{"clean passthrough", injectDetail([]int64{0, 0, 1}, 0, i64(0), i64(0), 5000), InjectVerdictClean, CodexDefaultNone},
		{"clean, upstream adds builtin codex prompt", injectDetail([]int64{0, 0, 0}, 0, i64(5010), i64(0), 5000), InjectVerdictClean, CodexDefaultBuiltin},
		{"clean, upstream adds other default", injectDetail([]int64{0, 0, 0}, 0, i64(4000), i64(0), 5000), InjectVerdictClean, CodexDefaultOther},
		{"injected everywhere", injectDetail([]int64{14256, 14256, 14256}, 14256, i64(14256), i64(14256), 5000), InjectVerdictInjected, CodexDefaultNone},
		{"intermittent", injectDetail([]int64{14256, 0, 0}, 0, i64(0), i64(0), 5000), InjectVerdictIntermittent, CodexDefaultNone},
		{"codex-only injection", injectDetail([]int64{0, 0, 0}, 0, i64(3600), i64(3571), 5000), InjectVerdictCodexInjected, CodexDefaultNone},
		{"calibration mismatch", injectDetail([]int64{0, 0, 0}, 40, nil, nil, 5000), InjectVerdictInconclusive, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.verdict, injectVerdict(tc.d))
			require.Equal(t, tc.codexDefault, tc.d.CodexDefault)
		})
	}
}

func TestInjectVerdictAllFailed(t *testing.T) {
	d := &InjectProbeDetail{Samples: []InjectSample{{Kind: "plain", Error: "HTTP 503"}}}
	classifyInjectProbe(d)
	require.Equal(t, InjectVerdictError, injectVerdict(d))
}

func TestMatchInjectSignatures(t *testing.T) {
	require.Equal(t, []string{"office_addin", "chatgpt_web", "skills"},
		matchInjectSignatures("web.run\nfunctions.update_plan\nrequest_user_input_basispoints\nlist_skills"))
	require.Empty(t, matchInjectSignatures("NONE"))
}

func TestInjectProbeConfigFallsBackToProbeModel(t *testing.T) {
	a := &Account{Extra: map[string]any{"model_probe_model": "gpt-6.2-sol", injectProbeEnabledExtraKey: true, injectProbeIntervalExtraKey: 0.1}}
	cfg := a.GetInjectProbeConfig()
	require.True(t, cfg.Enabled)
	require.Equal(t, defaultInjectProbeIntervalHours, cfg.IntervalHours)
	require.Equal(t, "gpt-6.2-sol", cfg.Model)
}
