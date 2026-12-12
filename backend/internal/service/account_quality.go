package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/modeltrace"
)

// Account quality: adulteration (掺水) rate, TTFT and TPS per account.
//
// Adulteration evidence comes from three places:
//   - usage_logs.upstream_model_mismatch: served requests whose upstream
//     response declared a different model than the one sent;
//   - account_quality_events kind=downgrade: attempts the model downgrade guard
//     abandoned before any output (these never reach usage_logs);
//   - account_quality_events kind=probe: scheduled Dubias fingerprint checks
//     that identify the model from its output distribution, which catches
//     upstreams that also lie about response.model.
const (
	AccountQualityEventDowngrade = "downgrade"
	AccountQualityEventProbe     = "probe"

	ModelProbeVerdictPass    = "pass"
	ModelProbeVerdictFail    = "fail"
	ModelProbeVerdictUnknown = "unknown" // expected model is not in the fingerprint bank
	ModelProbeVerdictError   = "error"   // no usable output
	// ModelProbeVerdictInconclusive: Dubias did not produce a calibrated majority for the
	// outputs.
	ModelProbeVerdictInconclusive = "inconclusive"

	modelProbeEnabledExtraKey  = "model_probe_enabled"
	modelProbeIntervalExtraKey = "model_probe_interval_minutes"
	modelProbeModelExtraKey    = "model_probe_model"
	modelProbeExpectedExtraKey = "model_probe_expected_model"
	modelProbeSamplesExtraKey  = "model_probe_samples"
	modelProbeModelsExtraKey   = "model_probe_models"
	modelProbeAllExtraKey      = "model_probe_all"

	defaultModelProbeIntervalMinutes = 360
	minModelProbeIntervalMinutes     = 30
	maxModelProbeIntervalMinutes     = 7 * 24 * 60
	defaultModelProbeSamples         = 3
	maxModelProbeSamples             = 3

	modelProbeSampleTimeout = 4 * time.Minute
	modelProbeMaxWorkers    = 3
	// modelProbeSampleConcurrency matches Dubias's default API concurrency.
	modelProbeSampleConcurrency = 3
	accountQualityEventMaxAge   = 30 * 24 * time.Hour
)

// AccountQualityEvent is one row of account_quality_events.
type AccountQualityEvent struct {
	ID             int64           `json:"id"`
	AccountID      int64           `json:"account_id"`
	Kind           string          `json:"kind"`
	RequestedModel string          `json:"requested_model"`
	ObservedModel  string          `json:"observed_model"`
	Verdict        string          `json:"verdict"`
	Score          *float64        `json:"score,omitempty"`
	Detail         json.RawMessage `json:"detail,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
}

// AccountUsageQualityStats aggregates usage_logs for one account.
type AccountUsageQualityStats struct {
	AccountID      int64
	Requests       int64
	Mismatches     int64
	StreamRequests int64
	AvgTTFTMs      *float64
	P50TTFTMs      *float64
	P90TTFTMs      *float64
	GenTokens      int64
	GenMs          int64
	AvgDurationMs  *float64
}

// AccountEventQualityStats aggregates account_quality_events for one account.
type AccountEventQualityStats struct {
	AccountID  int64
	Downgrades int64
	Probes     int64
	ProbeFails int64
}

// AccountQualityRepository persists quality events and reads aggregate stats.
type AccountQualityRepository interface {
	InsertEvent(ctx context.Context, event *AccountQualityEvent) error
	ListEvents(ctx context.Context, accountID int64, kind string, limit int) ([]*AccountQualityEvent, error)
	UsageStats(ctx context.Context, accountIDs []int64, since time.Time) (map[int64]*AccountUsageQualityStats, error)
	EventStats(ctx context.Context, accountIDs []int64, since time.Time) (map[int64]*AccountEventQualityStats, error)
	// ProviderErrorStats counts provider-attributed request failures (ops error log).
	ProviderErrorStats(ctx context.Context, accountIDs []int64, since time.Time) (map[int64]*AccountErrorQualityStats, error)
	LatestProbes(ctx context.Context, accountIDs []int64) (map[int64]*AccountQualityEvent, error)
	ListProbeEnabledAccountIDs(ctx context.Context) ([]int64, error)
	// LatestIQEvents returns each account's newest IQ event per effort × suite.
	LatestIQEvents(ctx context.Context, accountIDs []int64) (map[int64][]*AccountQualityEvent, error)
	ListIQProbeEnabledAccountIDs(ctx context.Context) ([]int64, error)
	// LatestInjectEvents returns each account's newest injection probe event.
	LatestInjectEvents(ctx context.Context, accountIDs []int64) (map[int64]*AccountQualityEvent, error)
	ListInjectProbeEnabledAccountIDs(ctx context.Context) ([]int64, error)
	DeleteEventsBefore(ctx context.Context, before time.Time) (int64, error)
}

// AccountQualityMetrics is the API view of one account's quality.
type AccountQualityMetrics struct {
	AccountID   int64 `json:"account_id"`
	WindowHours int   `json:"window_hours"`
	Requests    int64 `json:"requests"`
	// Mismatches are served requests whose upstream declared another model.
	Mismatches int64 `json:"mismatches"`
	// Downgrades are attempts abandoned by the downgrade guard.
	Downgrades int64 `json:"downgrades"`
	// AdulterationRate = (mismatches + downgrades) / (requests + downgrades).
	AdulterationRate *float64             `json:"adulteration_rate"`
	Probes           int64                `json:"probes"`
	ProbeFails       int64                `json:"probe_fails"`
	ProbeFailRate    *float64             `json:"probe_fail_rate"`
	LatestProbe      *AccountQualityEvent `json:"latest_probe,omitempty"`
	// LatestIQ is the newest IQ result per effort × suite (display only).
	LatestIQ []AccountIQSummary `json:"latest_iq,omitempty"`
	// LatestInject is the newest context-injection probe (display only).
	LatestInject  *AccountQualityEvent `json:"latest_inject,omitempty"`
	AvgTTFTMs     *float64             `json:"avg_ttft_ms"`
	P50TTFTMs     *float64             `json:"p50_ttft_ms"`
	P90TTFTMs     *float64             `json:"p90_ttft_ms"`
	AvgDurationMs *float64             `json:"avg_duration_ms"`
	// TPS is output tokens per second after the first token, over stream requests.
	TPS *float64 `json:"tps"`
	// DynamicLoad is the live dynamic load factor state (in-memory, this instance).
	DynamicLoad *AccountDynamicLoadState `json:"dynamic_load,omitempty"`
}

// ModelProbeConfig is the per-account scheduled Dubias check, stored in account.Extra.
type ModelProbeConfig struct {
	Enabled         bool   `json:"enabled"`
	IntervalMinutes int    `json:"interval_minutes"`
	Model           string `json:"model"`
	ExpectedModel   string `json:"expected_model"`
	Samples         int    `json:"samples"`
	// Models lists several models to probe in turn; it takes precedence over
	// Model. AllDetectable probes the newest detectable model of each series
	// the account has (and takes precedence over Models).
	Models        []string `json:"models,omitempty"`
	AllDetectable bool     `json:"all_detectable,omitempty"`
}

// GetModelProbeConfig reads the probe settings from Extra with defaults applied.
func (a *Account) GetModelProbeConfig() ModelProbeConfig {
	cfg := ModelProbeConfig{IntervalMinutes: defaultModelProbeIntervalMinutes, Samples: defaultModelProbeSamples}
	if a == nil || a.Extra == nil {
		return cfg
	}
	if v, ok := a.Extra[modelProbeEnabledExtraKey].(bool); ok {
		cfg.Enabled = v
	}
	if raw, ok := a.Extra[modelProbeIntervalExtraKey]; ok && raw != nil {
		if n := parsePoolModeRetryCount(raw); n > 0 {
			cfg.IntervalMinutes = min(max(n, minModelProbeIntervalMinutes), maxModelProbeIntervalMinutes)
		}
	}
	if raw, ok := a.Extra[modelProbeSamplesExtraKey]; ok && raw != nil {
		if n := parsePoolModeRetryCount(raw); n > 0 {
			cfg.Samples = min(n, maxModelProbeSamples)
		}
	}
	if v, ok := a.Extra[modelProbeModelExtraKey].(string); ok {
		cfg.Model = strings.TrimSpace(v)
	}
	if v, ok := a.Extra[modelProbeExpectedExtraKey].(string); ok {
		cfg.ExpectedModel = strings.TrimSpace(v)
	}
	cfg.Models = normalizeProbeModelList(a.Extra[modelProbeModelsExtraKey])
	if v, ok := a.Extra[modelProbeAllExtraKey].(bool); ok {
		cfg.AllDetectable = v
	}
	return cfg
}

// maxModelProbeModels bounds how many models one scheduled cycle probes.
const maxModelProbeModels = 12

// normalizeProbeModelList reads a []any / []string of model IDs, trimmed and
// de-duplicated.
func normalizeProbeModelList(raw any) []string {
	var items []string
	switch v := raw.(type) {
	case []string:
		items = v
	case []any:
		for _, it := range v {
			if str, ok := it.(string); ok {
				items = append(items, str)
			}
		}
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, it := range items {
		it = strings.TrimSpace(it)
		if it == "" {
			continue
		}
		key := strings.ToLower(it)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, it)
		if len(out) >= maxModelProbeModels {
			break
		}
	}
	return out
}

// DetectableProbeModels keeps the IDs the fingerprint bank can identify.
func DetectableProbeModels(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range RankProbeModels(ids) {
		if isAstra63(id) || resolveModelProbeExpected(ModelProbeConfig{Model: id}) != "" {
			out = append(out, id)
		}
	}
	return out
}

// probeModelSeries is the model ID without its version number, so that
// gpt-5.6-sol and gpt-6.2-sol both belong to the "gpt-sol" series.
func probeModelSeries(id string) string {
	stripped := probeModelVersionRE.ReplaceAllString(strings.ToLower(strings.TrimSpace(id)), "")
	parts := strings.FieldsFunc(stripped, func(r rune) bool { return r == '-' || r == '_' || r == ' ' })
	return strings.Join(parts, "-")
}

// LatestPerSeries keeps, for each model series, only the highest version
// (5.6 sol and 6.2 sol: just 6.2 sol). The input order is preserved.
func LatestPerSeries(ids []string) []string {
	best := make(map[string]string, len(ids))
	for _, id := range ids {
		series := probeModelSeries(id)
		cur, ok := best[series]
		if !ok || compareProbeVersions(probeModelVersion(id), probeModelVersion(cur)) > 0 {
			best[series] = id
		}
	}
	out := make([]string, 0, len(best))
	for _, id := range ids {
		if best[probeModelSeries(id)] == id {
			out = append(out, id)
			delete(best, probeModelSeries(id))
		}
	}
	return out
}

// probeModels lists the models one probe cycle covers: the newest detectable
// model of each series the account has, the configured list, the single configured model, or the
// auto-picked one, in that order of precedence.
func (s *AccountQualityService) probeModels(ctx context.Context, account *Account, cfg ModelProbeConfig) []string {
	if cfg.AllDetectable {
		lookupCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if models := LatestPerSeries(DetectableProbeModels(s.accountProbeModelCandidates(lookupCtx, account))); len(models) > 0 {
			if len(models) > maxModelProbeModels {
				models = models[:maxModelProbeModels]
			}
			return models
		}
	}
	if len(cfg.Models) > 0 {
		return cfg.Models
	}
	if cfg.Model != "" {
		return []string{cfg.Model}
	}
	if m := s.AutoProbeModel(ctx, account); m != "" {
		return []string{m}
	}
	return nil
}

// RunProbeModels probes each model in turn with cfg and returns the events it
// stored. An expectation override only applies to a single-model run.
func (s *AccountQualityService) RunProbeModels(ctx context.Context, accountID int64, cfg ModelProbeConfig, models []string) ([]*AccountQualityEvent, error) {
	events := make([]*AccountQualityEvent, 0, len(models))
	var firstErr error
	for _, model := range models {
		if ctx.Err() != nil {
			break
		}
		one := cfg
		one.Model = model
		if len(models) > 1 {
			one.ExpectedModel = ""
		}
		ev, err := s.RunProbe(ctx, accountID, one)
		if ev != nil {
			events = append(events, ev)
		}
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return events, firstErr
}

// resolveModelProbeExpected maps the configured expectation (or, by default, the
// probed model) onto a fingerprint bank model; "" when the bank does not know it.
func resolveModelProbeExpected(cfg ModelProbeConfig) string {
	candidate := cfg.ExpectedModel
	if candidate == "" {
		candidate = cfg.Model
	}
	candidate = strings.ToLower(strings.TrimSpace(candidate))
	if candidate == "" {
		return ""
	}
	for _, known := range modeltrace.KnownModels() {
		if strings.EqualFold(known, candidate) || modelProbeNearEquivalent(known, candidate) {
			return known
		}
	}
	return ""
}

// AccountQualityService records quality events, serves metrics and runs the
// scheduled Dubias probes.
type AccountQualityService struct {
	repo           AccountQualityRepository
	accountRepo    AccountRepository
	accountTestSvc *AccountTestService

	mu            sync.Mutex
	lastProbe     map[int64]time.Time
	running       map[int64]bool
	loaded        bool
	lastIQ        map[int64]time.Time
	runningIQ     map[int64]bool
	iqLoaded      bool
	lastInject    map[int64]time.Time
	runningInject map[int64]bool
	injectLoaded  bool
	autoModels    map[int64]autoProbeModelEntry

	stopCh    chan struct{}
	startOnce sync.Once
	stopOnce  sync.Once
	wg        sync.WaitGroup
}

func NewAccountQualityService(repo AccountQualityRepository, accountRepo AccountRepository, accountTestSvc *AccountTestService) *AccountQualityService {
	return &AccountQualityService{
		repo:           repo,
		accountRepo:    accountRepo,
		accountTestSvc: accountTestSvc,
		lastProbe:      make(map[int64]time.Time),
		running:        make(map[int64]bool),
		lastIQ:         make(map[int64]time.Time),
		runningIQ:      make(map[int64]bool),
		lastInject:     make(map[int64]time.Time),
		runningInject:  make(map[int64]bool),
		stopCh:         make(chan struct{}),
	}
}

// RecordDowngrade stores a guard-abandoned attempt. It never blocks the gateway.
func (s *AccountQualityService) RecordDowngrade(accountID int64, requestedModel, observedModel, mode string, generation int) {
	if s == nil || s.repo == nil || accountID <= 0 {
		return
	}
	detail, _ := json.Marshal(map[string]any{"mode": mode, "reroll_generation": generation})
	event := &AccountQualityEvent{
		AccountID:      accountID,
		Kind:           AccountQualityEventDowngrade,
		RequestedModel: truncateQualityModel(requestedModel),
		ObservedModel:  truncateQualityModel(observedModel),
		Detail:         detail,
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.repo.InsertEvent(ctx, event); err != nil {
			logger.L().Warn("account_quality.record_downgrade_failed", zap.Int64("account_id", accountID), zap.Error(err))
		}
	}()
}

func truncateQualityModel(model string) string {
	model = strings.TrimSpace(model)
	if len(model) > 255 {
		return model[:255]
	}
	return model
}

// GetMetrics returns quality metrics for the given accounts over the last windowHours.
func (s *AccountQualityService) GetMetrics(ctx context.Context, accountIDs []int64, windowHours int) (map[int64]*AccountQualityMetrics, error) {
	if windowHours <= 0 {
		windowHours = 24
	}
	windowHours = min(windowHours, 30*24)
	out := make(map[int64]*AccountQualityMetrics, len(accountIDs))
	if len(accountIDs) == 0 {
		return out, nil
	}
	since := time.Now().Add(-time.Duration(windowHours) * time.Hour)
	usage, err := s.repo.UsageStats(ctx, accountIDs, since)
	if err != nil {
		return nil, err
	}
	events, err := s.repo.EventStats(ctx, accountIDs, since)
	if err != nil {
		return nil, err
	}
	latest, err := s.repo.LatestProbes(ctx, accountIDs)
	if err != nil {
		return nil, err
	}
	latestIQ, err := s.repo.LatestIQEvents(ctx, accountIDs)
	if err != nil {
		return nil, err
	}
	latestInject, err := s.repo.LatestInjectEvents(ctx, accountIDs)
	if err != nil {
		return nil, err
	}
	for _, id := range accountIDs {
		out[id] = buildAccountQualityMetrics(id, windowHours, usage[id], events[id], latest[id])
		if evs := latestIQ[id]; len(evs) > 0 {
			out[id].LatestIQ = summarizeIQEvents(evs)
		}
		out[id].LatestInject = latestInject[id]
	}
	s.attachDynamicLoadStates(ctx, out)
	return out, nil
}

// attachDynamicLoadStates fills the live dynamic load factor state. Best effort:
// metrics stay useful when the account lookup fails.
func (s *AccountQualityService) attachDynamicLoadStates(ctx context.Context, out map[int64]*AccountQualityMetrics) {
	if s.accountRepo == nil || len(out) == 0 {
		return
	}
	ids := make([]int64, 0, len(out))
	for id := range out {
		ids = append(ids, id)
	}
	accounts, err := s.accountRepo.GetByIDs(ctx, ids)
	if err != nil {
		return
	}
	for _, account := range accounts {
		if account == nil {
			continue
		}
		if m := out[account.ID]; m != nil {
			m.DynamicLoad = account.DynamicLoadState()
		}
	}
}

func buildAccountQualityMetrics(accountID int64, windowHours int, usage *AccountUsageQualityStats, events *AccountEventQualityStats, latest *AccountQualityEvent) *AccountQualityMetrics {
	m := &AccountQualityMetrics{AccountID: accountID, WindowHours: windowHours, LatestProbe: latest}
	if usage != nil {
		m.Requests = usage.Requests
		m.Mismatches = usage.Mismatches
		m.AvgTTFTMs = usage.AvgTTFTMs
		m.P50TTFTMs = usage.P50TTFTMs
		m.P90TTFTMs = usage.P90TTFTMs
		m.AvgDurationMs = usage.AvgDurationMs
		if usage.GenMs > 0 && usage.GenTokens > 0 {
			tps := float64(usage.GenTokens) / (float64(usage.GenMs) / 1000)
			m.TPS = &tps
		}
	}
	if events != nil {
		m.Downgrades = events.Downgrades
		m.Probes = events.Probes
		m.ProbeFails = events.ProbeFails
	}
	if attempts := m.Requests + m.Downgrades; attempts > 0 {
		rate := float64(m.Mismatches+m.Downgrades) / float64(attempts)
		m.AdulterationRate = &rate
	}
	if m.Probes > 0 {
		rate := float64(m.ProbeFails) / float64(m.Probes)
		m.ProbeFailRate = &rate
	}
	return m
}

// ListEvents returns the newest events of an account (kind "" = all kinds).
func (s *AccountQualityService) ListEvents(ctx context.Context, accountID int64, kind string, limit int) ([]*AccountQualityEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	return s.repo.ListEvents(ctx, accountID, kind, limit)
}

// Start launches the probe scheduler (ticks every minute).
func (s *AccountQualityService) Start() {
	if s == nil || s.repo == nil {
		return
	}
	s.startOnce.Do(func() {
		if s.accountRepo != nil {
			s.wg.Add(1)
			go s.scoreLoop()
		}
		if s.accountTestSvc != nil {
			s.wg.Add(1)
			go s.loop()
		}
	})
}

// Stop halts the scheduler and waits for in-flight probes to notice.
func (s *AccountQualityService) Stop() {
	if s == nil {
		return
	}
	s.stopOnce.Do(func() {
		close(s.stopCh)
		done := make(chan struct{})
		go func() { s.wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	})
}

func (s *AccountQualityService) loop() {
	defer s.wg.Done()
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	lastCleanup := time.Time{}
	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
		}
		s.runDueProbes()
		s.runDueIQProbes()
		s.runDueInjectProbes()
		if time.Since(lastCleanup) > 6*time.Hour {
			lastCleanup = time.Now()
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			if _, err := s.repo.DeleteEventsBefore(ctx, time.Now().Add(-accountQualityEventMaxAge)); err != nil {
				logger.L().Warn("account_quality.cleanup_failed", zap.Error(err))
			}
			cancel()
		}
	}
}

func (s *AccountQualityService) runDueProbes() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ids, err := s.repo.ListProbeEnabledAccountIDs(ctx)
	if err != nil {
		logger.L().Warn("account_quality.list_probe_accounts_failed", zap.Error(err))
		return
	}
	if len(ids) == 0 {
		return
	}
	if err := s.loadLastProbes(ctx, ids); err != nil {
		logger.L().Warn("account_quality.load_last_probes_failed", zap.Error(err))
		return
	}
	accounts, err := s.accountRepo.GetByIDs(ctx, ids)
	if err != nil {
		logger.L().Warn("account_quality.load_probe_accounts_failed", zap.Error(err))
		return
	}

	now := time.Now()
	sem := make(chan struct{}, modelProbeMaxWorkers)
	for _, account := range accounts {
		if account == nil || !account.IsActive() {
			continue
		}
		cfg := account.GetModelProbeConfig()
		if !cfg.Enabled {
			continue
		}
		if cfg.Model == "" && len(cfg.Models) == 0 && !cfg.AllDetectable &&
			s.AutoProbeModel(s.probeLookupContext(), account) == "" {
			continue
		}
		if !s.claimProbe(account.ID, now, time.Duration(cfg.IntervalMinutes)*time.Minute) {
			continue
		}
		select {
		case <-s.stopCh:
			s.releaseProbe(account.ID)
			return
		case sem <- struct{}{}:
		}
		s.wg.Add(1)
		go func(acc *Account, cfg ModelProbeConfig) {
			defer s.wg.Done()
			defer func() { <-sem }()
			defer s.releaseProbe(acc.ID)
			ctx := s.probeLookupContext()
			models := s.probeModels(ctx, acc, cfg)
			if len(models) == 0 {
				return
			}
			if _, err := s.RunProbeModels(ctx, acc.ID, cfg, models); err != nil {
				logger.L().Warn("account_quality.probe_failed", zap.Int64("account_id", acc.ID), zap.Error(err))
			}
		}(account, cfg)
	}
}

// loadLastProbes seeds the in-memory schedule from the DB once, so restarts do
// not re-probe every account immediately.
func (s *AccountQualityService) loadLastProbes(ctx context.Context, ids []int64) error {
	s.mu.Lock()
	loaded := s.loaded
	s.mu.Unlock()
	if loaded {
		return nil
	}
	latest, err := s.repo.LatestProbes(ctx, ids)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, ev := range latest {
		if ev != nil && ev.CreatedAt.After(s.lastProbe[id]) {
			s.lastProbe[id] = ev.CreatedAt
		}
	}
	s.loaded = true
	return nil
}

func (s *AccountQualityService) claimProbe(accountID int64, now time.Time, interval time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running[accountID] {
		return false
	}
	if last, ok := s.lastProbe[accountID]; ok && now.Sub(last) < interval {
		return false
	}
	s.running[accountID] = true
	s.lastProbe[accountID] = now
	return true
}

func (s *AccountQualityService) releaseProbe(accountID int64) {
	s.mu.Lock()
	delete(s.running, accountID)
	s.mu.Unlock()
}

// ErrModelProbeBusy is returned when a probe for the account is already running.
var ErrModelProbeBusy = errors.New("a model probe for this account is already running")

// RunProbeNow runs a probe immediately with the account's saved config
// (Model may be overridden), regardless of whether scheduling is enabled.
//
// An explicit model probes just that one; otherwise every model of the saved
// config is probed. The last event is returned.
func (s *AccountQualityService) RunProbeNow(ctx context.Context, accountID int64, model, expectedModel string) (*AccountQualityEvent, error) {
	account, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	cfg := account.GetModelProbeConfig()
	if m := strings.TrimSpace(expectedModel); m != "" {
		cfg.ExpectedModel = m
	}
	var models []string
	if m := strings.TrimSpace(model); m != "" {
		models = []string{m}
	} else {
		models = s.probeModels(ctx, account, cfg)
	}
	if len(models) == 0 {
		return nil, errors.New("probe model is not configured and the account has no model to pick")
	}
	if !s.claimProbe(accountID, time.Now(), 0) {
		return nil, ErrModelProbeBusy
	}
	defer s.releaseProbe(accountID)
	events, err := s.RunProbeModels(ctx, accountID, cfg, models)
	if len(events) == 0 {
		return nil, err
	}
	return events[len(events)-1], err
}

type modelProbeSampleDetail struct {
	ExpectedCount int    `json:"expected_count"`
	Parsed        int    `json:"parsed_numbers"`
	Accepted      bool   `json:"accepted"`
	ObservedModel string `json:"observed_model,omitempty"`
	LatencyMs     int64  `json:"latency_ms"`
	Error         string `json:"error,omitempty"`
	// Usage is what the upstream billed for this sample (when reported).
	Usage *AccountProbeUsage `json:"usage,omitempty"`
}

type modelProbeCandidate struct {
	Model       string  `json:"model"`
	Probability float64 `json:"probability"`
}

type modelProbeDetail struct {
	AstraAudio          string                   `json:"astra_audio,omitempty"`
	ExpectedModel       string                   `json:"expected_model,omitempty"`
	ExpectedProbability *float64                 `json:"expected_probability,omitempty"`
	Prediction          string                   `json:"prediction,omitempty"`
	PredictionProb      float64                  `json:"prediction_probability,omitempty"`
	FamilyPrediction    string                   `json:"family_prediction,omitempty"`
	UsedOutputs         int                      `json:"used_outputs"`
	Top                 []modelProbeCandidate    `json:"top,omitempty"`
	Samples             []modelProbeSampleDetail `json:"samples"`
	Error               string                   `json:"error,omitempty"`
	// Usage totals the samples' token usage: the cost of this probe.
	Usage *AccountProbeUsage `json:"usage,omitempty"`

	// Dubias attribution. The prediction is only trusted when
	// Accepted; otherwise RejectReason says why attribution was refused.
	Accepted              bool    `json:"accepted"`
	AcceptedModel         string  `json:"accepted_model,omitempty"`
	RejectReason          string  `json:"reject_reason,omitempty"`
	RejectReasonZh        string  `json:"reject_reason_zh,omitempty"`
	UnknownProbability    float64 `json:"unknown_probability,omitempty"`
	RunnerUp              string  `json:"runner_up,omitempty"`
	RunnerUpProbability   float64 `json:"runner_up_probability,omitempty"`
	RivalDominanceRatio   float64 `json:"rival_dominance_ratio,omitempty"`
	UnknownDominanceRatio float64 `json:"unknown_dominance_ratio,omitempty"`
	OperatingPoint        string  `json:"operating_point,omitempty"`
}

// modelProbeNearEquivalents lists models whose fingerprints sit too close for
// Dubias to separate reliably. Attributing one to the other is not
// evidence of substitution, so it counts as a match in either direction.
var modelProbeNearEquivalents = [][]string{
	{"gpt-6.1-sol", "gpt-6-astra"},
}

func modelProbeNearEquivalent(a, b string) bool {
	if a == "" || b == "" || a == b {
		return false
	}
	for _, group := range modelProbeNearEquivalents {
		var hasA, hasB bool
		for _, id := range group {
			hasA = hasA || id == a
			hasB = hasB || id == b
		}
		if hasA && hasB {
			return true
		}
	}
	return false
}

// NormalizeProbeVerdict re-applies the near-equivalent-model rule to a stored
// Dubias event, so records written before the rule existed read as pass.
func (e *AccountQualityEvent) NormalizeProbeVerdict() {
	if e == nil || e.Kind != AccountQualityEventProbe || e.Verdict != ModelProbeVerdictFail || len(e.Detail) == 0 {
		return
	}
	var d struct {
		ExpectedModel string `json:"expected_model"`
		AcceptedModel string `json:"accepted_model"`
		Accepted      bool   `json:"accepted"`
	}
	if json.Unmarshal(e.Detail, &d) != nil || !d.Accepted {
		return
	}
	if modelProbeNearEquivalent(d.AcceptedModel, d.ExpectedModel) {
		e.Verdict = ModelProbeVerdictPass
	}
}

// Dubias ranks only in-bank candidates. Require a calibrated majority before
// using the winner to pass or fail an account.
func probeAccepted(a *modeltrace.Analysis) bool {
	return a.Decision == "scored" && a.Probability != nil && *a.Probability > 0.5
}

func modelProbeVerdict(analysis *modeltrace.Analysis, expected string) string {
	switch {
	case expected == "":
		return ModelProbeVerdictUnknown
	case !probeAccepted(analysis):
		return ModelProbeVerdictInconclusive
	case analysis.Prediction == expected, modelProbeNearEquivalent(analysis.Prediction, expected):
		return ModelProbeVerdictPass
	default:
		return ModelProbeVerdictFail
	}
}

// RunProbe sends cfg.Samples Dubias challenges to the account (up to
// modelProbeSampleConcurrency at once, as upstream does), scores the answers
// against the fingerprint bank and stores the verdict as a probe event.
func (s *AccountQualityService) RunProbe(ctx context.Context, accountID int64, cfg ModelProbeConfig) (*AccountQualityEvent, error) {
	samples := cfg.Samples
	if samples <= 0 {
		samples = defaultModelProbeSamples
	}
	challenges, err := modeltrace.GenerateChallenges(min(samples, maxModelProbeSamples))
	if err != nil {
		return nil, err
	}
	detail := modelProbeDetail{ExpectedModel: resolveModelProbeExpected(cfg)}

	runs := make([]AccountProbeRun, len(challenges))
	sem := make(chan struct{}, modelProbeSampleConcurrency)
	var wg sync.WaitGroup
	for i, ch := range challenges {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				runs[i] = AccountProbeRun{ErrorMessage: ctx.Err().Error()}
				return
			}
			defer func() { <-sem }()
			// Retry empty replies (429, 5xx, timeouts) so a flaky moment does
			// not shrink the sample set.
			runs[i] = retryIQTurn(ctx, func() AccountProbeRun {
				sampleCtx, cancel := context.WithTimeout(ctx, modelProbeSampleTimeout)
				defer cancel()
				return s.accountTestSvc.RunProbeBackground(sampleCtx, accountID, cfg.Model, ch.Prompt)
			})
		}()
	}
	wg.Wait()

	outputs := make([]modeltrace.Output, 0, len(challenges))
	observed := ""
	for i, ch := range challenges {
		run := runs[i]
		sd := modelProbeSampleDetail{
			ExpectedCount: ch.ExpectedCount,
			Parsed:        len(modeltrace.ParseNumbers(run.Text)),
			ObservedModel: run.ObservedModel,
			LatencyMs:     run.LatencyMs,
			Error:         truncateProbeError(run.ErrorMessage),
			Usage:         run.Usage,
		}
		if run.Usage != nil {
			if detail.Usage == nil {
				detail.Usage = &AccountProbeUsage{}
			}
			detail.Usage.InputTokens += run.Usage.InputTokens
			detail.Usage.CachedTokens += run.Usage.CachedTokens
			detail.Usage.OutputTokens += run.Usage.OutputTokens
			detail.Usage.ReasoningTokens += run.Usage.ReasoningTokens
		}
		sd.Accepted = sd.Parsed >= modeltrace.MinimumNumbersFor(ch.ExpectedCount)
		if observed == "" {
			observed = run.ObservedModel
		}
		detail.Samples = append(detail.Samples, sd)
		outputs = append(outputs, modeltrace.Output{Text: run.Text, ExpectedCount: ch.ExpectedCount})
	}

	event := &AccountQualityEvent{
		AccountID:      accountID,
		Kind:           AccountQualityEventProbe,
		RequestedModel: truncateQualityModel(cfg.Model),
		ObservedModel:  truncateQualityModel(observed),
	}
	analysis, err := modeltrace.Analyze(outputs)
	if err != nil {
		event.Verdict = ModelProbeVerdictError
		detail.Error = err.Error()
	} else {
		detail.Prediction = analysis.Prediction
		detail.FamilyPrediction = analysis.FamilyPrediction
		detail.UsedOutputs = analysis.UsedOutputs
		detail.OperatingPoint = "dubias/" + analysis.Method
		detail.Accepted = probeAccepted(analysis)
		if detail.Accepted {
			detail.AcceptedModel = analysis.Prediction
		} else {
			detail.RejectReason = analysis.Evidence.Reason
			detail.RejectReasonZh = "没有模型获得过半的库内概率"
			if analysis.Decision == "not_model" {
				detail.RejectReasonZh = "数字序列不像模型输出"
			} else if analysis.UsedOutputs < 3 {
				detail.RejectReasonZh = "有效样本不足 3 个"
			} else if analysis.Probability == nil {
				detail.RejectReasonZh = "没有可用的校准概率"
			} else {
				detail.RejectReason = "No model received a majority of the reference probability."
			}
		}
		if analysis.Probability != nil {
			detail.PredictionProb = *analysis.Probability
		}
		for i, r := range analysis.Results {
			if r.Probability == nil {
				continue
			}
			if i < 3 {
				detail.Top = append(detail.Top, modelProbeCandidate{Model: r.Model, Probability: *r.Probability})
			}
			if i == 1 {
				detail.RunnerUp = r.Model
				detail.RunnerUpProbability = *r.Probability
			}
			if r.Model == detail.ExpectedModel {
				detail.ExpectedProbability = r.Probability
				event.Score = r.Probability
			}
		}
		event.Verdict = modelProbeVerdict(analysis, detail.ExpectedModel)
	}
	if isAstra63(cfg.Model) {
		detail.AstraAudio = s.probeAstraAudio(ctx, accountID, cfg.Model)
	}
	event.Detail, _ = json.Marshal(detail)
	event.CreatedAt = time.Now()

	if err := s.saveEvent(ctx, event); err != nil {
		return event, fmt.Errorf("save probe result: %w", err)
	}
	logger.L().Info("account_quality.probe_done",
		zap.Int64("account_id", accountID),
		zap.String("model", cfg.Model),
		zap.String("verdict", event.Verdict),
		zap.String("prediction", detail.Prediction),
		zap.String("expected", detail.ExpectedModel),
	)
	return event, nil
}

type qualityEventSinkKey struct{}

// WithQualityEventSink sends the events of probes run on ctx to sink instead
// of the database (unsaved accounts on the upstream check page).
func WithQualityEventSink(ctx context.Context, sink func(*AccountQualityEvent)) context.Context {
	return context.WithValue(ctx, qualityEventSinkKey{}, sink)
}

// saveEvent stores a probe event, or hands it to the context's sink.
func (s *AccountQualityService) saveEvent(ctx context.Context, event *AccountQualityEvent) error {
	if ctx != nil {
		if sink, ok := ctx.Value(qualityEventSinkKey{}).(func(*AccountQualityEvent)); ok && sink != nil {
			sink(event)
			return nil
		}
	}
	saveCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return s.repo.InsertEvent(saveCtx, event)
}

func truncateProbeError(msg string) string {
	msg = strings.TrimSpace(msg)
	if len(msg) > 500 {
		return msg[:500]
	}
	return msg
}
