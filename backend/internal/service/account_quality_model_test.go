package service

import "testing"

func TestPickBestProbeModel(t *testing.T) {
	cases := []struct {
		name string
		ids  []string
		want string
	}{
		{"highest version wins", []string{"gpt-5.1", "gpt-5.2", "gpt-5.1-codex"}, "gpt-5.2"},
		{"6.2 beats 6.1", []string{"gpt-6.1", "gpt-6.2"}, "gpt-6.2"},
		{"version compares numerically", []string{"gpt-5.9", "gpt-5.10"}, "gpt-5.10"},
		{"sol preferred among equal versions", []string{"gpt-6.2", "gpt-6.2-sol", "gpt-6.2-mini"}, "gpt-6.2-sol"},
		{"opus preferred among equal versions", []string{"claude-6.2", "claude-opus-6.2"}, "claude-opus-6.2"},
		{"small variants rank last", []string{"gpt-6.2-mini", "gpt-6.2-codex"}, "gpt-6.2-codex"},
		{"higher version beats family", []string{"gpt-6.1-sol", "gpt-6.2-mini"}, "gpt-6.2-mini"},
		{"non chat models skipped", []string{"text-embedding-9.9", "gpt-image-9.9", "gpt-5.2"}, "gpt-5.2"},
		{"empty", nil, ""},
		{"only skipped", []string{"whisper-1"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := PickBestProbeModel(tc.ids); got != tc.want {
				t.Fatalf("PickBestProbeModel(%v) = %q, want %q", tc.ids, got, tc.want)
			}
		})
	}
}
