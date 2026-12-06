package service

import (
	"context"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

// Probe models: when an account has no probe model configured, the probes pick
// the newest chat model the account can serve. "Newest" is the highest version
// number in the model ID (6.2 over 6.1). Among equal versions the Sol/Opus
// family wins, then plain models, then small variants (mini, nano, ...).

const autoProbeModelTTL = 10 * time.Minute

type autoProbeModelEntry struct {
	model string
	at    time.Time
}

var probeModelVersionRE = regexp.MustCompile(`\d+(?:\.\d+)*`)

// probeModelSkipWords marks IDs that cannot serve a chat/responses probe.
var probeModelSkipWords = []string{
	"embed", "image", "dall-e", "audio", "tts", "whisper", "transcribe",
	"moderation", "realtime", "search", "vision-preview",
}

var probeModelSmallWords = []string{"mini", "nano", "lite", "haiku", "flash", "spark"}

func probeModelVersion(id string) []int {
	raw := probeModelVersionRE.FindString(id)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ".")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil
		}
		out = append(out, n)
	}
	return out
}

// compareProbeVersions returns >0 when a is newer than b.
func compareProbeVersions(a, b []int) int {
	for i := 0; i < len(a) || i < len(b); i++ {
		var x, y int
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return x - y
		}
	}
	return 0
}

func probeModelFamilyRank(id string) int {
	lower := strings.ToLower(id)
	if strings.Contains(lower, "sol") || strings.Contains(lower, "opus") {
		return 0
	}
	for _, w := range probeModelSmallWords {
		if strings.Contains(lower, w) {
			return 2
		}
	}
	return 1
}

// PickBestProbeModel returns the preferred probe model from ids, or "".
func PickBestProbeModel(ids []string) string {
	if ranked := RankProbeModels(ids); len(ranked) > 0 {
		return ranked[0]
	}
	return ""
}

// RankProbeModels returns the usable chat models in ids, best first.
func RankProbeModels(ids []string) []string {
	type cand struct {
		id      string
		version []int
		rank    int
	}
	cands := make([]cand, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		lower := strings.ToLower(id)
		skip := false
		for _, w := range probeModelSkipWords {
			if strings.Contains(lower, w) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		cands = append(cands, cand{id: id, version: probeModelVersion(id), rank: probeModelFamilyRank(id)})
	}
	sort.SliceStable(cands, func(i, j int) bool {
		a, b := cands[i], cands[j]
		if c := compareProbeVersions(a.version, b.version); c != 0 {
			return c > 0
		}
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		if len(a.id) != len(b.id) {
			return len(a.id) < len(b.id)
		}
		return a.id < b.id
	})
	out := make([]string, len(cands))
	for i, c := range cands {
		out[i] = c.id
	}
	return out
}

// accountProbeModelCandidates lists the models the account can serve: the live
// upstream catalog for OpenAI accounts, else its model mapping, else the
// platform defaults. It mirrors the admin "available models" picker.
func (s *AccountQualityService) accountProbeModelCandidates(ctx context.Context, account *Account) []string {
	if account == nil {
		return nil
	}
	if account.IsOpenAI() {
		if s.accountTestSvc != nil {
			if models, err := s.accountTestSvc.FetchOpenAIAccountModels(ctx, account); err == nil && len(models) > 0 {
				ids := make([]string, 0, len(models))
				for _, m := range models {
					ids = append(ids, m.ID)
				}
				return ids
			}
		}
		if !account.IsOpenAIPassthroughEnabled() {
			if mapping := account.GetModelMapping(); len(mapping) > 0 {
				ids := make([]string, 0, len(mapping))
				for k := range mapping {
					ids = append(ids, k)
				}
				return ids
			}
		}
		ids := make([]string, 0, len(openai.DefaultModels))
		for _, m := range openai.DefaultModels {
			ids = append(ids, m.ID)
		}
		return ids
	}
	mapping := account.GetModelMapping()
	ids := make([]string, 0, len(mapping))
	for k := range mapping {
		ids = append(ids, k)
	}
	return ids
}

// AutoProbeModel returns the model a probe uses when none is configured.
// Results are cached briefly so the scheduler does not list models every cycle.
func (s *AccountQualityService) AutoProbeModel(ctx context.Context, account *Account) string {
	if s == nil || account == nil {
		return ""
	}
	now := time.Now()
	s.mu.Lock()
	if e, ok := s.autoModels[account.ID]; ok && e.model != "" && now.Sub(e.at) < autoProbeModelTTL {
		s.mu.Unlock()
		return e.model
	}
	s.mu.Unlock()

	lookupCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	model := PickBestProbeModel(s.accountProbeModelCandidates(lookupCtx, account))
	if model != "" {
		s.mu.Lock()
		if s.autoModels == nil {
			s.autoModels = make(map[int64]autoProbeModelEntry)
		}
		s.autoModels[account.ID] = autoProbeModelEntry{model: model, at: now}
		s.mu.Unlock()
	}
	return model
}

// probeLookupContext is the context for model lookups made by the scheduler.
// AutoProbeModel bounds each lookup with its own timeout.
func (s *AccountQualityService) probeLookupContext() context.Context {
	return context.Background()
}

// ProbeModelChoices returns the models an account can be probed with, best
// first, and the one an unset probe model resolves to.
func (s *AccountQualityService) ProbeModelChoices(ctx context.Context, account *Account) ([]string, string) {
	if s == nil || account == nil {
		return nil, ""
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ranked := RankProbeModels(s.accountProbeModelCandidates(lookupCtx, account))
	if len(ranked) == 0 {
		return nil, ""
	}
	return ranked, ranked[0]
}
