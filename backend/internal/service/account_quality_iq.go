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

	"github.com/Wei-Shaw/sub2api/internal/pkg/iqbench"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
)

// IQ probes: a fixed question set (and generated multi-turn tasks) is sent to
// the account through the connection test path, graded locally and stored as
// one kind=iq event per (effort, suite). Display and alerting only; the score
// never feeds the scheduler.
const (
	AccountQualityEventIQ = "iq"

	IQProbeVerdictScored = "scored"
	IQProbeVerdictError  = "error" // no question got a reply

	iqProbeEnabledExtraKey     = "iq_probe_enabled"
	iqProbeIntervalExtraKey    = "iq_probe_interval_hours"
	iqProbeModelExtraKey       = "iq_probe_model"
	iqProbeEffortsExtraKey     = "iq_probe_efforts"
	iqProbeSuitesExtraKey      = "iq_probe_suites"
	iqProbeConcurrencyExtraKey = "iq_probe_concurrency"

	defaultIQProbeIntervalHours = 24
	minIQProbeIntervalHours     = 1
	maxIQProbeIntervalHours     = 30 * 24
	maxIQProbeConcurrency       = 4

	// High-effort answers to the hard ARC/HLE items can run for many minutes.
	iqProbeRequestTimeout = 20 * time.Minute
	iqProbeMaxWorkers     = 2
	iqProbeReplyTailChars = 400

	// iqProbeInstructions is sent as-is so the gateway never injects the Codex
	// prompt; the usage block shows whether the upstream adds its own.
	iqProbeInstructions = "You are a careful problem solver. Answer the user's question."
)

var (
	iqProbeAllowedEfforts = []string{"minimal", "low", "medium", "high", "xhigh", "max"}
	defaultIQProbeEfforts = []string{"low", "high", "max"}
	defaultIQProbeSuites  = []string{iqbench.SuiteSingle, iqbench.SuiteReasoning}

	// ErrIQProbeBusy is returned when an IQ probe for the account is already running.
	ErrIQProbeBusy = errors.New("an IQ probe for this account is already running")
)

// IQProbeConfig is the per-account scheduled IQ check, stored in account.Extra.
type IQProbeConfig struct {
	Enabled       bool     `json:"enabled"`
	IntervalHours int      `json:"interval_hours"`
	Model         string   `json:"model"`
	Efforts       []string `json:"efforts"`
	Suites        []string `json:"suites"`
	// Concurrency is the number of questions in flight at once (default 1 for
	// OAuth accounts, 2 otherwise).
	Concurrency int `json:"concurrency"`
}

// GetIQProbeConfig reads the IQ probe settings from Extra with defaults applied.
func (a *Account) GetIQProbeConfig() IQProbeConfig {
	cfg := IQProbeConfig{
		IntervalHours: defaultIQProbeIntervalHours,
		Efforts:       append([]string(nil), defaultIQProbeEfforts...),
		Suites:        append([]string(nil), defaultIQProbeSuites...),
		Concurrency:   2,
	}
	if a == nil {
		return cfg
	}
	if a.IsOAuth() || a.UsesOpenAICodexProtocol() {
		cfg.Concurrency = 1
	}
	if a.Extra == nil {
		return cfg
	}
	if v, ok := a.Extra[iqProbeEnabledExtraKey].(bool); ok {
		cfg.Enabled = v
	}
	if raw, ok := a.Extra[iqProbeIntervalExtraKey]; ok && raw != nil {
		if n := parsePoolModeRetryCount(raw); n > 0 {
			cfg.IntervalHours = min(max(n, minIQProbeIntervalHours), maxIQProbeIntervalHours)
		}
	}
	if raw, ok := a.Extra[iqProbeConcurrencyExtraKey]; ok && raw != nil {
		if n := parsePoolModeRetryCount(raw); n > 0 {
			cfg.Concurrency = min(n, maxIQProbeConcurrency)
		}
	}
	if v, ok := a.Extra[iqProbeModelExtraKey].(string); ok {
		cfg.Model = strings.TrimSpace(v)
	}
	if efforts := normalizeIQList(a.Extra[iqProbeEffortsExtraKey], iqProbeAllowedEfforts); len(efforts) > 0 {
		cfg.Efforts = efforts
	}
	if suites := normalizeIQList(a.Extra[iqProbeSuitesExtraKey], []string{iqbench.SuiteSingle, iqbench.SuiteMultiTurn, iqbench.SuiteReasoning}); len(suites) > 0 {
		cfg.Suites = suites
	}
	return cfg
}

// normalizeIQList keeps the allowed values of a []any / []string, in the
// allowed order and without duplicates.
func normalizeIQList(raw any, allowed []string) []string {
	seen := map[string]bool{}
	add := func(v string) {
		seen[strings.ToLower(strings.TrimSpace(v))] = true
	}
	switch list := raw.(type) {
	case []any:
		for _, v := range list {
			if s, ok := v.(string); ok {
				add(s)
			}
		}
	case []string:
		for _, s := range list {
			add(s)
		}
	case string:
		for _, s := range strings.Split(list, ",") {
			add(s)
		}
	}
	var out []string
	for _, v := range allowed {
		if seen[v] {
			out = append(out, v)
		}
	}
	return out
}

// iqTurnDetail is one request of an IQ run.
type iqTurnDetail struct {
	Graded  bool `json:"graded"`
	Correct bool `json:"correct"`
	// Credit is the turn's score in [0, 1]; partial for the reasoning suite.
	Credit    float64            `json:"credit"`
	Expected  string             `json:"expected,omitempty"`
	Extracted string             `json:"extracted,omitempty"`
	ReplyTail string             `json:"reply_tail,omitempty"`
	LatencyMs int64              `json:"latency_ms"`
	Usage     *AccountProbeUsage `json:"usage,omitempty"`
	Error     string             `json:"error,omitempty"`
}

type iqQuestionDetail struct {
	ID       string         `json:"id"`
	Category string         `json:"category"`
	Weight   float64        `json:"weight"`
	Graded   int            `json:"graded"`
	Correct  int            `json:"correct"`
	Credit   float64        `json:"credit"`
	Answered bool           `json:"answered"`
	Turns    []iqTurnDetail `json:"turns"`
	// Prompts are kept for generated tasks only (they change every run).
	Prompts []string `json:"prompts,omitempty"`
}

type iqProbeDetail struct {
	Effort         string             `json:"effort"`
	Suite          string             `json:"suite"`
	SetVersion     string             `json:"set_version"`
	Seed           int64              `json:"seed,omitempty"`
	Questions      []iqQuestionDetail `json:"questions"`
	Answered       int                `json:"answered_questions"`
	Total          int                `json:"total_questions"`
	CorrectTurns   int                `json:"correct_turns"`
	GradedTurns    int                `json:"graded_turns"`
	Errors         int                `json:"errors"`
	Usage          AccountProbeUsage  `json:"usage"`
	MaxInputTokens int64              `json:"max_input_tokens"`
	DurationMs     int64              `json:"duration_ms"`
	ObservedModels []string           `json:"observed_models,omitempty"`
	Error          string             `json:"error,omitempty"`
}

// RunIQProbeNow starts an IQ probe in the background with the account's saved
// config (Model and Efforts may be overridden). It returns once the run is
// claimed; results arrive as kind=iq events.
func (s *AccountQualityService) RunIQProbeNow(ctx context.Context, accountID int64, model string, efforts []string) (IQProbeConfig, error) {
	account, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil {
		return IQProbeConfig{}, err
	}
	cfg := account.GetIQProbeConfig()
	if m := strings.TrimSpace(model); m != "" {
		cfg.Model = m
	}
	if e := normalizeIQList(efforts, iqProbeAllowedEfforts); len(e) > 0 {
		cfg.Efforts = e
	}
	if cfg.Model == "" && account != nil && account.Platform == PlatformOpenAI {
		cfg.Model = s.AutoProbeModel(ctx, account)
	}
	if err := checkIQProbeAccount(account, cfg); err != nil {
		return cfg, err
	}
	if !s.claimIQ(accountID, time.Now(), 0) {
		return cfg, ErrIQProbeBusy
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.releaseIQ(accountID)
		runCtx, cancel := s.stopContext()
		defer cancel()
		if _, err := s.RunIQProbe(runCtx, accountID, cfg); err != nil {
			logger.L().Warn("account_quality.iq_probe_failed", zap.Int64("account_id", accountID), zap.Error(err))
		}
	}()
	return cfg, nil
}

// IsIQProbeRunning reports whether an IQ probe for the account is in flight.
func (s *AccountQualityService) IsIQProbeRunning(accountID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runningIQ[accountID]
}

func checkIQProbeAccount(account *Account, cfg IQProbeConfig) error {
	if account == nil {
		return errors.New("account not found")
	}
	if account.Platform != PlatformOpenAI {
		return errors.New("IQ probes support OpenAI accounts only")
	}
	// History and effort only reach the upstream on the Responses test path.
	if account.Type == AccountTypeAPIKey && !openai_compat.ShouldUseResponsesAPI(account.Extra) {
		return errors.New("IQ probes need an account that uses /v1/responses")
	}
	if cfg.Model == "" {
		return errors.New("IQ probe model is not configured and the account has no model to pick")
	}
	return nil
}

// stopContext returns a context cancelled when the service stops.
func (s *AccountQualityService) stopContext() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		select {
		case <-s.stopCh:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

// RunIQProbe runs every configured effort × suite and stores one event each.
// Efforts run one after another so an account never sees more than
// cfg.Concurrency requests from the probe.
func (s *AccountQualityService) RunIQProbe(ctx context.Context, accountID int64, cfg IQProbeConfig) ([]*AccountQualityEvent, error) {
	single, err := iqbench.SingleTurnSet()
	if err != nil {
		return nil, fmt.Errorf("load IQ question set: %w", err)
	}
	var events []*AccountQualityEvent
	for _, effort := range cfg.Efforts {
		for _, suite := range cfg.Suites {
			if ctx.Err() != nil {
				return events, ctx.Err()
			}
			var set iqbench.Set
			var seed int64
			switch suite {
			case iqbench.SuiteSingle:
				set = single
			case iqbench.SuiteMultiTurn:
				seed = time.Now().UnixNano()
				set = iqbench.MultiTurnSet(seed)
			case iqbench.SuiteReasoning:
				seed = time.Now().UnixNano()
				set = iqbench.ReasoningSet(seed)
			default:
				continue
			}
			event := s.runIQSet(ctx, accountID, cfg, effort, suite, set, seed)
			if err := s.saveEvent(ctx, event); err != nil {
				return events, fmt.Errorf("save IQ result: %w", err)
			}
			events = append(events, event)
		}
	}
	return events, nil
}

func (s *AccountQualityService) runIQSet(ctx context.Context, accountID int64, cfg IQProbeConfig, effort, suite string, set iqbench.Set, seed int64) *AccountQualityEvent {
	startedAt := time.Now()
	concurrency := min(max(cfg.Concurrency, 1), maxIQProbeConcurrency)
	details := make([]iqQuestionDetail, len(set.Questions))
	observed := make([][]string, len(set.Questions))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for i, q := range set.Questions {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				details[i] = iqSkippedQuestion(q, ctx.Err())
				return
			}
			defer func() { <-sem }()
			details[i], observed[i] = s.runIQQuestion(ctx, accountID, cfg.Model, effort, q, suite != iqbench.SuiteSingle)
		}()
	}
	wg.Wait()

	detail := iqProbeDetail{
		Effort:     effort,
		Suite:      suite,
		SetVersion: set.Version,
		Seed:       seed,
		Questions:  details,
		Total:      len(details),
	}
	results := make([]iqbench.QuestionResult, 0, len(details))
	seenModel := map[string]bool{}
	for i, d := range details {
		results = append(results, iqbench.QuestionResult{ID: d.ID, Weight: d.Weight, Graded: d.Graded, Credit: d.Credit, Answered: d.Answered})
		if d.Answered {
			detail.Answered++
		}
		if d.Answered {
			detail.CorrectTurns += d.Correct
			detail.GradedTurns += d.Graded
		}
		for _, t := range d.Turns {
			if t.Error != "" {
				detail.Errors++
			}
			if t.Usage != nil {
				detail.Usage.InputTokens += t.Usage.InputTokens
				detail.Usage.CachedTokens += t.Usage.CachedTokens
				detail.Usage.OutputTokens += t.Usage.OutputTokens
				detail.Usage.ReasoningTokens += t.Usage.ReasoningTokens
				if t.Usage.InputTokens > detail.MaxInputTokens {
					detail.MaxInputTokens = t.Usage.InputTokens
				}
			}
		}
		for _, m := range observed[i] {
			if m != "" && !seenModel[m] {
				seenModel[m] = true
				detail.ObservedModels = append(detail.ObservedModels, m)
			}
		}
	}
	detail.DurationMs = time.Since(startedAt).Milliseconds()

	event := &AccountQualityEvent{
		AccountID:      accountID,
		Kind:           AccountQualityEventIQ,
		RequestedModel: truncateQualityModel(cfg.Model),
		Verdict:        IQProbeVerdictError,
	}
	if len(detail.ObservedModels) > 0 {
		event.ObservedModel = truncateQualityModel(detail.ObservedModels[0])
	}
	if !iqEnoughAnswered(detail.Answered, detail.Total) {
		if detail.Answered == 0 {
			detail.Error = "no question received a reply"
		} else {
			detail.Error = fmt.Sprintf("only %d of %d questions received a reply; score withheld", detail.Answered, detail.Total)
		}
	} else if score, ok := iqbench.Score(results); ok {
		event.Score = &score
		event.Verdict = IQProbeVerdictScored
	}
	event.Detail, _ = json.Marshal(detail)
	event.CreatedAt = time.Now()
	logger.L().Info("account_quality.iq_probe_done",
		zap.Int64("account_id", accountID),
		zap.String("model", cfg.Model),
		zap.String("effort", effort),
		zap.String("suite", suite),
		zap.Int("correct_turns", detail.CorrectTurns),
		zap.Int("graded_turns", detail.GradedTurns),
		zap.Int("errors", detail.Errors),
	)
	return event
}

// iqTurnRetryDelays is the wait before each retry of a failed turn. Rate
// limits and gateway hiccups usually clear within seconds.
var iqTurnRetryDelays = []time.Duration{3 * time.Second, 10 * time.Second}

// retryIQTurn runs call, retrying while the reply is empty (request error,
// timeout, upstream 429/5xx). It stops when the context ends.
func retryIQTurn(ctx context.Context, call func() AccountProbeRun) AccountProbeRun {
	run := call()
	for _, delay := range iqTurnRetryDelays {
		if strings.TrimSpace(run.Text) != "" || ctx.Err() != nil {
			return run
		}
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return run
		}
		run = call()
	}
	return run
}

// iqEnoughAnswered reports whether enough questions got a reply for the score
// to mean something. A score from a handful of survivors would mislead.
func iqEnoughAnswered(answered, total int) bool {
	return total > 0 && answered*2 >= total
}

// runIQQuestion plays a question's turns in order, feeding each reply back as
// conversation history. A failed request ends the question.
func (s *AccountQualityService) runIQQuestion(ctx context.Context, accountID int64, model, effort string, q iqbench.Question, keepPrompts bool) (iqQuestionDetail, []string) {
	d := iqQuestionDetail{ID: q.ID, Category: q.Category, Weight: q.Weight}
	var history []ProbeTurn
	var models []string
	for _, turn := range q.Turns {
		if turn.Graded() {
			d.Graded++
		}
		if keepPrompts {
			d.Prompts = append(d.Prompts, turn.Prompt)
		}
	}
	for ti, turn := range q.Turns {
		run := retryIQTurn(ctx, func() AccountProbeRun {
			reqCtx, cancel := context.WithTimeout(ctx, iqProbeRequestTimeout)
			defer cancel()
			return s.accountTestSvc.RunProbeRequest(reqCtx, accountID, model, AccountProbeRequest{
				Prompt:       turn.Prompt,
				History:      history,
				Effort:       effort,
				Instructions: iqProbeInstructions,
			})
		})
		td := iqTurnDetail{
			Graded:    turn.Graded(),
			LatencyMs: run.LatencyMs,
			Usage:     run.Usage,
			ReplyTail: tailRunes(run.Text, iqProbeReplyTailChars),
		}
		models = append(models, run.ObservedModel)
		if turn.Graded() {
			td.Expected = turn.Answer
		}
		if strings.TrimSpace(run.Text) == "" {
			td.Error = truncateProbeError(run.ErrorMessage)
			if td.Error == "" {
				td.Error = "empty reply"
			}
			d.Turns = append(d.Turns, td)
			for range q.Turns[ti+1:] {
				d.Turns = append(d.Turns, iqTurnDetail{Error: "skipped after earlier failure"})
			}
			// A request that kept failing says nothing about the model's
			// ability: drop the question from the score instead of letting its
			// missing turns count as wrong answers.
			d.Answered = false
			return d, models
		}
		if turn.Graded() {
			d.Answered = true
			td.Credit, td.Extracted = iqbench.GradeTurnCredit(turn, run.Text)
			td.Correct = td.Credit >= 1
			d.Credit += td.Credit
			if td.Correct {
				d.Correct++
			}
		}
		d.Turns = append(d.Turns, td)
		history = append(history, ProbeTurn{User: turn.Prompt, Assistant: run.Text})
	}
	return d, models
}

func iqSkippedQuestion(q iqbench.Question, err error) iqQuestionDetail {
	d := iqQuestionDetail{ID: q.ID, Category: q.Category, Weight: q.Weight}
	for _, turn := range q.Turns {
		if turn.Graded() {
			d.Graded++
		}
		d.Turns = append(d.Turns, iqTurnDetail{Graded: turn.Graded(), Error: err.Error()})
	}
	return d
}

func tailRunes(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return "…" + string(r[len(r)-n:])
}

// --- scheduling ---

func (s *AccountQualityService) runDueIQProbes() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ids, err := s.repo.ListIQProbeEnabledAccountIDs(ctx)
	if err != nil {
		logger.L().Warn("account_quality.list_iq_accounts_failed", zap.Error(err))
		return
	}
	if len(ids) == 0 {
		return
	}
	if err := s.loadLastIQ(ctx, ids); err != nil {
		logger.L().Warn("account_quality.load_last_iq_failed", zap.Error(err))
		return
	}
	accounts, err := s.accountRepo.GetByIDs(ctx, ids)
	if err != nil {
		logger.L().Warn("account_quality.load_iq_accounts_failed", zap.Error(err))
		return
	}
	now := time.Now()
	for _, account := range accounts {
		if account == nil || !account.IsActive() {
			continue
		}
		cfg := account.GetIQProbeConfig()
		if cfg.Enabled && cfg.Model == "" && account.Platform == PlatformOpenAI {
			cfg.Model = s.AutoProbeModel(s.probeLookupContext(), account)
		}
		if !cfg.Enabled || checkIQProbeAccount(account, cfg) != nil {
			continue
		}
		// IQ runs last long; never queue more than iqProbeMaxWorkers at once.
		if s.runningIQCount() >= iqProbeMaxWorkers {
			return
		}
		if !s.claimIQ(account.ID, now, time.Duration(cfg.IntervalHours)*time.Hour) {
			continue
		}
		s.wg.Add(1)
		go func(accountID int64, cfg IQProbeConfig) {
			defer s.wg.Done()
			defer s.releaseIQ(accountID)
			runCtx, cancel := s.stopContext()
			defer cancel()
			if _, err := s.RunIQProbe(runCtx, accountID, cfg); err != nil {
				logger.L().Warn("account_quality.iq_probe_failed", zap.Int64("account_id", accountID), zap.Error(err))
			}
		}(account.ID, cfg)
	}
}

// loadLastIQ seeds the IQ schedule from the DB once, so restarts do not
// re-run every account immediately.
func (s *AccountQualityService) loadLastIQ(ctx context.Context, ids []int64) error {
	s.mu.Lock()
	loaded := s.iqLoaded
	s.mu.Unlock()
	if loaded {
		return nil
	}
	latest, err := s.repo.LatestIQEvents(ctx, ids)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, evs := range latest {
		for _, ev := range evs {
			if ev != nil && ev.CreatedAt.After(s.lastIQ[id]) {
				s.lastIQ[id] = ev.CreatedAt
			}
		}
	}
	s.iqLoaded = true
	return nil
}

func (s *AccountQualityService) claimIQ(accountID int64, now time.Time, interval time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runningIQ[accountID] {
		return false
	}
	if last, ok := s.lastIQ[accountID]; ok && now.Sub(last) < interval {
		return false
	}
	s.runningIQ[accountID] = true
	s.lastIQ[accountID] = now
	return true
}

func (s *AccountQualityService) releaseIQ(accountID int64) {
	s.mu.Lock()
	delete(s.runningIQ, accountID)
	s.mu.Unlock()
}

func (s *AccountQualityService) runningIQCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.runningIQ)
}

// AccountIQSummary is the newest IQ result of one effort × suite.
type AccountIQSummary struct {
	Effort       string    `json:"effort"`
	Suite        string    `json:"suite"`
	Model        string    `json:"model"`
	Score        *float64  `json:"score"`
	Verdict      string    `json:"verdict"`
	CorrectTurns int       `json:"correct_turns"`
	GradedTurns  int       `json:"graded_turns"`
	Answered     int       `json:"answered_questions"`
	Total        int       `json:"total_questions"`
	Errors       int       `json:"errors"`
	EventID      int64     `json:"event_id"`
	CreatedAt    time.Time `json:"created_at"`
}

func summarizeIQEvents(events []*AccountQualityEvent) []AccountIQSummary {
	out := make([]AccountIQSummary, 0, len(events))
	for _, ev := range events {
		if ev == nil {
			continue
		}
		var d iqProbeDetail
		_ = json.Unmarshal(ev.Detail, &d)
		out = append(out, AccountIQSummary{
			Effort:       d.Effort,
			Suite:        d.Suite,
			Model:        ev.RequestedModel,
			Score:        ev.Score,
			Verdict:      ev.Verdict,
			CorrectTurns: d.CorrectTurns,
			GradedTurns:  d.GradedTurns,
			Answered:     d.Answered,
			Total:        d.Total,
			Errors:       d.Errors,
			EventID:      ev.ID,
			CreatedAt:    ev.CreatedAt,
		})
	}
	return out
}
