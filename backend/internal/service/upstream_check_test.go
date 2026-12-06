package service

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestValidateUpstreamCheckInput(t *testing.T) {
	in := UpstreamCheckInput{BaseURL: " https://example.com/v1/ ", APIKey: " sk-test-123456789 ", Model: "gpt-6.2-sol", Modules: []string{"IQ", "inject", "modeltrace", "bogus"}}
	require.NoError(t, validateUpstreamCheckInput(&in))
	require.Equal(t, "https://example.com/v1", in.BaseURL)
	require.Equal(t, "gpt-6.2-sol", in.ExpectedModel)
	require.Equal(t, []string{"modeltrace", "inject", "iq"}, in.Modules)

	for _, bad := range []UpstreamCheckInput{
		{BaseURL: "ftp://x", APIKey: "k", Model: "m", Modules: []string{"inject"}},
		{BaseURL: "https://x", Model: "m", Modules: []string{"inject"}},
		{BaseURL: "https://x", APIKey: "k", Modules: []string{"inject"}},
		{BaseURL: "https://x", APIKey: "k", Model: "m"},
		{BaseURL: "https://x", APIKey: "k", Model: "m", Modules: []string{"inject"}, Save: true},
	} {
		require.Error(t, validateUpstreamCheckInput(&bad))
	}
}

func TestUpstreamCheckJobNeverCarriesKey(t *testing.T) {
	key := "sk-secret-abcdefghijklmnop"
	job := &UpstreamCheckJob{ID: "j", KeyHint: upstreamKeyHint(key), CreatedAt: time.Now(), Steps: []*UpstreamCheckStep{{Module: "inject"}}}
	raw, err := json.Marshal(copyUpstreamCheckJob(job))
	require.NoError(t, err)
	require.False(t, strings.Contains(string(raw), "abcdefghijk"))
	require.Equal(t, "sk-…mnop", job.KeyHint)
	require.Equal(t, "****", upstreamKeyHint("short"))
}

func TestUpstreamCheckPruneKeepsRunning(t *testing.T) {
	s := &UpstreamCheckService{jobs: map[string]*UpstreamCheckJob{}}
	old := time.Now().Add(-48 * time.Hour)
	s.jobs["old-done"] = &UpstreamCheckJob{ID: "old-done", Status: UpstreamCheckStatusDone, CreatedAt: old}
	s.jobs["old-running"] = &UpstreamCheckJob{ID: "old-running", Status: UpstreamCheckStatusRunning, CreatedAt: old}
	s.pruneLocked(time.Now())
	require.Contains(t, s.jobs, "old-running")
	require.NotContains(t, s.jobs, "old-done")
}

func TestValidateUpstreamCheckInputName(t *testing.T) {
	in := UpstreamCheckInput{Name: "  main relay  ", BaseURL: "https://example.com", APIKey: "sk-test-123456789", Model: "m", Modules: []string{"inject"}}
	require.NoError(t, validateUpstreamCheckInput(&in))
	require.Equal(t, "main relay", in.Name)

	long := UpstreamCheckInput{Name: strings.Repeat("名", 101), BaseURL: "https://example.com", APIKey: "k", Model: "m", Modules: []string{"inject"}}
	require.Error(t, validateUpstreamCheckInput(&long))

	ok := UpstreamCheckInput{Name: strings.Repeat("名", 100), BaseURL: "https://example.com", APIKey: "k", Model: "m", Modules: []string{"inject"}}
	require.NoError(t, validateUpstreamCheckInput(&ok))
}
