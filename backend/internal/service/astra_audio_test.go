package service

import (
	"context"
	"encoding/base64"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func TestAstraAudio(t *testing.T) {
	answer, url := astraChallenge()
	require.Len(t, answer, 5)
	wav, err := base64.StdEncoding.DecodeString(strings.Split(url, ",")[1])
	require.NoError(t, err)
	require.Equal(t, "RIFF", string(wav[:4]))
	require.Greater(t, len(wav), 32000)
	a := Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"base_url": "https://example.org/v1"}, Extra: map[string]any{AstraAudioExtraKey: true, "openai_responses_supported": true}}
	b := a
	b.ID = 2
	b.Extra = map[string]any{AstraAudioExtraKey: false}
	route := AstraAudioRoute([]byte(`{"input":[{"role":"user","content":[{"type":"input_audio"}]}]}`), astraModel, "")
	require.NotEmpty(t, route)
	require.Equal(t, route, AstraAudioRoute([]byte(`{"input":[{"type":"custom_tool_call_output","output":[{"type":"input_audio"}]}]}`), astraModel, ""))
	require.True(t, a.SupportsOpenAIEndpointCapability(route))
	require.False(t, b.SupportsOpenAIEndpointCapability(route))
	require.Empty(t, AstraAudioRoute([]byte(`{"input":"input_audio"}`), astraModel, ""))
	svc := &GatewayService{accountRepo: codexModelsVisibilityAccountRepo{byGroup: map[int64][]Account{1: {a, b}}}}
	body, err := svc.BuildCodexModelsManifestForGroup(context.Background(), &Group{ID: 1, Platform: PlatformOpenAI}, "", []string{astraModel})
	require.NoError(t, err)
	require.Contains(t, decodeCodexManifestModels(t, body)[0]["input_modalities"], "audio")
}
