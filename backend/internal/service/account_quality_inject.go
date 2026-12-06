package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/tiktoken-go/tokenizer"
	"go.uber.org/zap"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
)

// Context-injection probes: does the upstream add its own prompt to requests?
//
// The check never relies on a fixed offset. The upstream renders each message
// as <|start|>role<|message|>text<|end|> (4 tokens around the text) and primes
// the reply with <|start|>assistant (2 tokens), so the input_tokens of a clean
// upstream equal the o200k count of what we send plus that framing. A
// calibration pair (same request with and without a known padding) confirms
// the local count on every run; if it disagrees the run is inconclusive.
//
// Requests (all /v1/responses, streaming, effort low, one at a time):
//
//	plain ×3   ordinary API client, short instructions, tiny prompt
//	calib      plain + a padding of known length
//	codex      Codex CLI shape (headers, body fields, base prompt as a developer
//	           message, environment context), no instructions — what real Codex sends
//	codex+ins  the same with a short instructions field
//
// "codex" minus "codex+ins" shows what the upstream adds when instructions are
// missing (official Codex backends add the model's default Codex
// instructions); "codex+ins" alone shows additions that do not depend on it.
// When anything is unexplained one more request asks the model to list the
// tools it can call, and the reply is matched against known signatures.
const (
	AccountQualityEventInject = "inject"

	InjectVerdictClean         = "clean"
	InjectVerdictInjected      = "injected"       // every plain request carried extra context
	InjectVerdictIntermittent  = "intermittent"   // some plain requests did
	InjectVerdictCodexInjected = "codex_injected" // plain clean, Codex-shaped requests get extra context
	InjectVerdictInconclusive  = "inconclusive"   // calibration disagreed with the local count
	InjectVerdictError         = "error"

	CodexDefaultNone    = "none"    // nothing added when instructions are missing
	CodexDefaultBuiltin = "builtin" // the model's Codex instructions (same size as ours)
	CodexDefaultOther   = "other"   // something else of another size

	injectProbeEnabledExtraKey  = "inject_probe_enabled"
	injectProbeIntervalExtraKey = "inject_probe_interval_hours"
	injectProbeModelExtraKey    = "inject_probe_model"

	defaultInjectProbeIntervalHours = 24
	minInjectProbeIntervalHours     = 1
	maxInjectProbeIntervalHours     = 30 * 24

	// InjectProbeThreshold is the extra input tokens above which a request is
	// counted as carrying context we did not send.
	InjectProbeThreshold = 50
	// injectCalibrationTolerance allows for tokenizer differences in the padding.
	injectCalibrationTolerance = 3
	// injectCodexBuiltinTolerance: a default prompt within this many tokens of
	// our copy of the Codex instructions counts as the same prompt.
	injectCodexBuiltinTolerance = 60

	injectPlainSamples      = 3
	injectProbeTimeout      = 3 * time.Minute
	injectProbeMaxWorkers   = 3
	injectIdentityReplyTail = 1500

	injectMessageFraming = 4
	injectReplyPriming   = 2

	injectInstructions = "You are a careful assistant."
	injectTinyPrompt   = "Reply with exactly one word: pong"
	injectToolsPrompt  = "List the exact name of every tool or function you are able to call in this conversation, one per line, names only. If there are none, reply NONE."
)

// ErrInjectProbeBusy is returned when an injection probe for the account is already running.
var ErrInjectProbeBusy = errors.New("an injection probe for this account is already running")

// injectSignatures name known injected prompts by the tools the model reports.
var injectSignatures = []struct {
	Name     string
	Patterns []string
}{
	{"office_addin", []string{"run_officejs", "basispoints", "read_document_text", "edit_document_text"}},
	{"chatgpt_web", []string{"web.run"}},
	{"codex_cli", []string{"apply_patch", "exec_command", "shell_command"}},
	{"skills", []string{"list_skills", "read_skills", "create_skill"}},
	{"connectors", []string{"list_connectors", "run_connector_action"}},
}

// InjectProbeConfig is the per-account scheduled injection check, stored in account.Extra.
type InjectProbeConfig struct {
	Enabled       bool   `json:"enabled"`
	IntervalHours int    `json:"interval_hours"`
	Model         string `json:"model"`
}

// GetInjectProbeConfig reads the injection probe settings with defaults. The
// model falls back to the ModelTrace and IQ probe models.
func (a *Account) GetInjectProbeConfig() InjectProbeConfig {
	cfg := InjectProbeConfig{IntervalHours: defaultInjectProbeIntervalHours}
	if a == nil {
		return cfg
	}
	if a.Extra != nil {
		if v, ok := a.Extra[injectProbeEnabledExtraKey].(bool); ok {
			cfg.Enabled = v
		}
		if raw, ok := a.Extra[injectProbeIntervalExtraKey]; ok && raw != nil {
			if n := parsePoolModeRetryCount(raw); n > 0 {
				cfg.IntervalHours = clampInt(n, minInjectProbeIntervalHours, maxInjectProbeIntervalHours)
			}
		}
		if v, ok := a.Extra[injectProbeModelExtraKey].(string); ok {
			cfg.Model = strings.TrimSpace(v)
		}
	}
	if cfg.Model == "" {
		cfg.Model = a.GetModelProbeConfig().Model
	}
	if cfg.Model == "" {
		cfg.Model = a.GetIQProbeConfig().Model
	}
	return cfg
}

func checkInjectProbeAccount(account *Account, cfg InjectProbeConfig) error {
	if account == nil {
		return errors.New("account not found")
	}
	if account.Platform != PlatformOpenAI || account.Type != AccountTypeAPIKey {
		return errors.New("injection probes support OpenAI API-key accounts only")
	}
	if !openai_compat.ShouldUseResponsesAPI(account.Extra) {
		return errors.New("injection probes need an account that uses /v1/responses")
	}
	if cfg.Model == "" {
		return errors.New("injection probe model is not configured and the account has no model to pick")
	}
	return nil
}

// InjectSample is one request of an injection probe.
type InjectSample struct {
	Kind          string `json:"kind"` // plain | calib | codex | codex_ins | identity
	Expected      int64  `json:"expected_tokens"`
	Input         int64  `json:"input_tokens"`
	Cached        int64  `json:"cached_tokens"`
	Extra         int64  `json:"extra_tokens"`
	ObservedModel string `json:"observed_model,omitempty"`
	LatencyMs     int64  `json:"latency_ms"`
	Error         string `json:"error,omitempty"`
}

func (x InjectSample) ok() bool { return x.Error == "" && x.Input > 0 }

// InjectProbeDetail is the detail JSON of a kind=inject event.
type InjectProbeDetail struct {
	Threshold int            `json:"threshold"`
	Samples   []InjectSample `json:"samples"`
	// PlainExtras are the extra tokens of the plain requests (calibration included).
	PlainExtras     []int64 `json:"plain_extras"`
	PlainInjected   int     `json:"plain_injected"`
	CalibrationOK   bool    `json:"calibration_ok"`
	CalibrationNote string  `json:"calibration_note,omitempty"`
	// CodexExtra is the extra on the Codex-shaped request without instructions;
	// CodexInsExtra the same request with instructions.
	CodexExtra    *int64 `json:"codex_extra,omitempty"`
	CodexInsExtra *int64 `json:"codex_ins_extra,omitempty"`
	// CodexDefault says what the upstream adds when instructions are missing.
	CodexDefault       string   `json:"codex_default,omitempty"`
	CodexDefaultTokens int64    `json:"codex_default_tokens,omitempty"`
	CodexBuiltinTokens int64    `json:"codex_builtin_tokens,omitempty"`
	IdentityReply      string   `json:"identity_reply,omitempty"`
	IdentityShape      string   `json:"identity_shape,omitempty"`
	Signatures         []string `json:"signatures,omitempty"`
	DurationMs         int64    `json:"duration_ms"`
	Error              string   `json:"error,omitempty"`
}

// --- request shapes ---

type injectRequest struct {
	kind     string
	probe    AccountProbeRequest
	expected int64
}

func injectTokenCount(codec tokenizer.Codec, s string) int64 {
	n, err := codec.Count(s)
	if err != nil {
		return 0
	}
	return int64(n)
}

// injectExpected is what a clean upstream reports for these messages.
func injectExpected(codec tokenizer.Codec, instructions string, messages []string) int64 {
	total := int64(injectReplyPriming)
	if instructions != "" {
		total += injectTokenCount(codec, instructions) + injectMessageFraming
	}
	for _, m := range messages {
		total += injectTokenCount(codec, m) + injectMessageFraming
	}
	return total
}

func injectTextMessage(role, text string) map[string]any {
	return map[string]any{
		"type":    "message",
		"role":    role,
		"content": []map[string]any{{"type": "input_text", "text": text}},
	}
}

// injectPlainHeaders look like an ordinary SDK client, not Codex.
func injectPlainHeaders() map[string]string {
	return map[string]string{
		"User-Agent":          "OpenAI/Python 2.8.1",
		"Originator":          "",
		"Version":             "",
		"OpenAI-Beta":         "",
		"X-Codex-Window-ID":   "",
		"Session_id":          "",
		"X-Client-Request-Id": "",
	}
}

// injectCodexHeaders add the session headers real Codex sends on top of the
// canonical Codex identity the probe path already sets.
func injectCodexHeaders() map[string]string {
	session := uuid.NewString()
	return map[string]string{
		"Session_id":          session,
		"Thread_id":           session,
		"X-Client-Request-Id": session,
		"X-Codex-Window-ID":   session + ":0",
		"Accept":              "text/event-stream",
	}
}

const injectCodexPermissions = "<permissions instructions>\nFilesystem sandboxing defines which files can be read or written. `sandbox_mode` is `read-only`: The sandbox only permits reading files. Network access is restricted.\n</permissions instructions>"

func injectCodexEnvironment(now time.Time) string {
	return "<environment_context>\n  <cwd>/home/user/project</cwd>\n  <shell>bash</shell>\n  <current_date>" +
		now.UTC().Format("2006-01-02") + "</current_date>\n  <timezone>UTC</timezone>\n</environment_context>"
}

func buildInjectRequests(codec tokenizer.Codec, model string, now time.Time) []injectRequest {
	plainMsgs := []string{injectTinyPrompt}
	var reqs []injectRequest
	for i := 0; i < injectPlainSamples; i++ {
		reqs = append(reqs, injectRequest{
			kind: "plain",
			probe: AccountProbeRequest{
				Prompt: injectTinyPrompt, Effort: "low", Instructions: injectInstructions,
				Headers: injectPlainHeaders(),
			},
			expected: injectExpected(codec, injectInstructions, plainMsgs),
		})
	}
	// Calibration: the same request with a padding of known length.
	var pad strings.Builder
	colors := []string{"red", "green", "blue", "amber", "violet", "teal", "coral", "olive"}
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&pad, "Line %d: the %s lantern on shelf %d was moved to room %d.\n", i, colors[i%8], i*7%31, i*13%47)
	}
	calibPrompt := pad.String() + "\nIgnore the lines above. " + injectTinyPrompt
	reqs = append(reqs, injectRequest{
		kind: "calib",
		probe: AccountProbeRequest{
			Prompt: calibPrompt, Effort: "low", Instructions: injectInstructions,
			Headers: injectPlainHeaders(),
		},
		expected: injectExpected(codec, injectInstructions, []string{calibPrompt}),
	})

	// Codex CLI shape: base prompt and permissions as developer messages,
	// environment context and the prompt as user messages, no instructions.
	base := openai.CodexBaseInstructionsForModel(model)
	env := injectCodexEnvironment(now)
	codexMsgs := []string{base, injectCodexPermissions, env, injectTinyPrompt}
	codexInput := []map[string]any{
		injectTextMessage("developer", base),
		injectTextMessage("developer", injectCodexPermissions),
		injectTextMessage("user", env),
		injectTextMessage("user", injectTinyPrompt),
	}
	codexBody := func() map[string]any {
		return map[string]any{
			"store":               false,
			"include":             []string{"reasoning.encrypted_content"},
			"prompt_cache_key":    uuid.NewString(),
			"text":                map[string]any{"verbosity": "low"},
			"tool_choice":         "auto",
			"parallel_tool_calls": false,
		}
	}
	reqs = append(reqs,
		injectRequest{
			kind: "codex",
			probe: AccountProbeRequest{
				Prompt: injectTinyPrompt, Effort: "low", RawInput: codexInput, NoInstructions: true,
				Headers: injectCodexHeaders(), BodyExtras: codexBody(),
			},
			expected: injectExpected(codec, "", codexMsgs),
		},
		injectRequest{
			kind: "codex_ins",
			probe: AccountProbeRequest{
				Prompt: injectTinyPrompt, Effort: "low", RawInput: codexInput, Instructions: injectInstructions,
				Headers: injectCodexHeaders(), BodyExtras: codexBody(),
			},
			expected: injectExpected(codec, injectInstructions, codexMsgs),
		},
	)
	return reqs
}

// --- run ---

// RunInjectProbeNow runs an injection probe immediately with the account's
// saved config (Model may be overridden) and stores the result.
func (s *AccountQualityService) RunInjectProbeNow(ctx context.Context, accountID int64, model string) (*AccountQualityEvent, error) {
	account, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	cfg := account.GetInjectProbeConfig()
	if m := strings.TrimSpace(model); m != "" {
		cfg.Model = m
	}
	if cfg.Model == "" && account != nil && account.Platform == PlatformOpenAI {
		cfg.Model = s.AutoProbeModel(ctx, account)
	}
	if err := checkInjectProbeAccount(account, cfg); err != nil {
		return nil, err
	}
	if !s.claimInject(accountID, time.Now(), 0) {
		return nil, ErrInjectProbeBusy
	}
	defer s.releaseInject(accountID)
	return s.RunInjectProbe(ctx, accountID, cfg)
}

// RunInjectProbe sends the probe requests one at a time, classifies the
// result and stores it as a kind=inject event.
func (s *AccountQualityService) RunInjectProbe(ctx context.Context, accountID int64, cfg InjectProbeConfig) (*AccountQualityEvent, error) {
	startedAt := time.Now()
	event := &AccountQualityEvent{
		AccountID:      accountID,
		Kind:           AccountQualityEventInject,
		RequestedModel: truncateQualityModel(cfg.Model),
		Verdict:        InjectVerdictError,
	}
	detail := InjectProbeDetail{Threshold: InjectProbeThreshold}

	codec, err := tokenizer.Get(tokenizer.O200kBase)
	if err != nil {
		detail.Error = "load tokenizer: " + err.Error()
	} else {
		reqs := buildInjectRequests(codec, cfg.Model, time.Now())
		detail.CodexBuiltinTokens = injectTokenCount(codec, openai.CodexBaseInstructionsForModel(cfg.Model)) + injectMessageFraming
		plainHeaders := reqs[0].probe.Headers
		for _, r := range reqs {
			if ctx.Err() != nil {
				detail.Samples = append(detail.Samples, InjectSample{Kind: r.kind, Expected: r.expected, Error: ctx.Err().Error()})
				continue
			}
			detail.Samples = append(detail.Samples, s.runInjectRequest(ctx, accountID, cfg.Model, r))
		}
		classifyInjectProbe(&detail)
		event.Verdict = injectVerdict(&detail)

		// Ask what was injected when something is unexplained.
		if shape := injectIdentityShape(event.Verdict); shape != "" && ctx.Err() == nil {
			probe := AccountProbeRequest{Prompt: injectToolsPrompt, Effort: "low", Instructions: injectInstructions, Headers: plainHeaders}
			if shape == "codex" {
				probe = reqs[len(reqs)-1].probe
				input := append([]map[string]any(nil), probe.RawInput[:len(probe.RawInput)-1]...)
				probe.RawInput = append(input, injectTextMessage("user", injectToolsPrompt))
				probe.Prompt = injectToolsPrompt
				probe.Headers = injectCodexHeaders()
			}
			run := s.runInjectProbeRequest(ctx, accountID, cfg.Model, probe)
			sample := InjectSample{Kind: "identity", LatencyMs: run.LatencyMs, ObservedModel: run.ObservedModel, Error: truncateProbeError(run.ErrorMessage)}
			if run.Usage != nil {
				sample.Input, sample.Cached = run.Usage.InputTokens, run.Usage.CachedTokens
			}
			detail.Samples = append(detail.Samples, sample)
			detail.IdentityShape = shape
			detail.IdentityReply = tailRunes(run.Text, injectIdentityReplyTail)
			detail.Signatures = matchInjectSignatures(run.Text)
		}
	}

	for _, x := range detail.Samples {
		if x.ObservedModel != "" {
			event.ObservedModel = truncateQualityModel(x.ObservedModel)
			break
		}
	}
	if len(detail.PlainExtras) > 0 {
		maxExtra := detail.PlainExtras[0]
		for _, v := range detail.PlainExtras {
			if v > maxExtra {
				maxExtra = v
			}
		}
		if detail.CodexInsExtra != nil && *detail.CodexInsExtra > maxExtra {
			maxExtra = *detail.CodexInsExtra
		}
		score := float64(maxExtra)
		event.Score = &score
	}
	detail.DurationMs = time.Since(startedAt).Milliseconds()
	event.Detail, _ = json.Marshal(detail)
	event.CreatedAt = time.Now()
	if err := s.saveEvent(ctx, event); err != nil {
		return event, fmt.Errorf("save injection probe result: %w", err)
	}
	logger.L().Info("account_quality.inject_probe_done",
		zap.Int64("account_id", accountID),
		zap.String("model", cfg.Model),
		zap.String("verdict", event.Verdict),
		zap.Int64s("plain_extras", detail.PlainExtras),
		zap.Strings("signatures", detail.Signatures),
	)
	return event, nil
}

func (s *AccountQualityService) runInjectProbeRequest(ctx context.Context, accountID int64, model string, probe AccountProbeRequest) AccountProbeRun {
	reqCtx, cancel := context.WithTimeout(ctx, injectProbeTimeout)
	defer cancel()
	return s.accountTestSvc.RunProbeRequest(reqCtx, accountID, model, probe)
}

func (s *AccountQualityService) runInjectRequest(ctx context.Context, accountID int64, model string, r injectRequest) InjectSample {
	run := s.runInjectProbeRequest(ctx, accountID, model, r.probe)
	x := InjectSample{
		Kind:          r.kind,
		Expected:      r.expected,
		ObservedModel: run.ObservedModel,
		LatencyMs:     run.LatencyMs,
		Error:         truncateProbeError(run.ErrorMessage),
	}
	if run.Usage != nil {
		x.Input = run.Usage.InputTokens
		x.Cached = run.Usage.CachedTokens
		x.Extra = x.Input - x.Expected
	}
	if x.Error == "" && x.Input <= 0 {
		x.Error = "upstream reported no input_tokens"
	}
	return x
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// classifyInjectProbe fills the derived fields of detail from its samples.
func classifyInjectProbe(d *InjectProbeDetail) {
	var plain []InjectSample
	var calib *InjectSample
	for i := range d.Samples {
		x := d.Samples[i]
		switch x.Kind {
		case "plain":
			if x.ok() {
				plain = append(plain, x)
			}
		case "calib":
			if x.ok() {
				calib = &d.Samples[i]
			}
		case "codex":
			if x.ok() {
				v := x.Extra
				d.CodexExtra = &v
			}
		case "codex_ins":
			if x.ok() {
				v := x.Extra
				d.CodexInsExtra = &v
			}
		}
	}
	for _, x := range plain {
		d.PlainExtras = append(d.PlainExtras, x.Extra)
	}
	// The padding must add exactly its own length: its extra equals one of the
	// plain extras (an intermittent upstream may serve either route).
	switch {
	case calib == nil || len(plain) == 0:
		d.CalibrationNote = "calibration request or plain requests failed"
	default:
		for _, x := range plain {
			if abs64(calib.Extra-x.Extra) <= injectCalibrationTolerance {
				d.CalibrationOK = true
				break
			}
		}
		if !d.CalibrationOK {
			d.CalibrationNote = fmt.Sprintf("padding extra %d matches no plain extra", calib.Extra)
		}
		d.PlainExtras = append(d.PlainExtras, calib.Extra)
	}
	for _, v := range d.PlainExtras {
		if v > InjectProbeThreshold {
			d.PlainInjected++
		}
	}
	if d.CodexExtra != nil && d.CodexInsExtra != nil {
		// What appears only when instructions are missing is the upstream's
		// default fill; everything else is shared with the codex_ins request.
		added := *d.CodexExtra - *d.CodexInsExtra
		switch {
		case added <= InjectProbeThreshold:
			d.CodexDefault = CodexDefaultNone
		default:
			d.CodexDefaultTokens = added
			if abs64(added-d.CodexBuiltinTokens) <= injectCodexBuiltinTolerance {
				d.CodexDefault = CodexDefaultBuiltin
			} else {
				d.CodexDefault = CodexDefaultOther
			}
		}
	}
}

func injectVerdict(d *InjectProbeDetail) string {
	if len(d.PlainExtras) == 0 {
		if d.Error == "" {
			d.Error = "no plain request succeeded"
		}
		return InjectVerdictError
	}
	if !d.CalibrationOK {
		return InjectVerdictInconclusive
	}
	switch {
	case d.PlainInjected == len(d.PlainExtras):
		return InjectVerdictInjected
	case d.PlainInjected > 0:
		return InjectVerdictIntermittent
	case d.CodexInsExtra != nil && *d.CodexInsExtra > InjectProbeThreshold:
		return InjectVerdictCodexInjected
	}
	return InjectVerdictClean
}

// injectIdentityShape picks the request shape for the "list your tools"
// follow-up, or "" when nothing needs explaining.
func injectIdentityShape(verdict string) string {
	switch verdict {
	case InjectVerdictInjected, InjectVerdictIntermittent:
		return "plain"
	case InjectVerdictCodexInjected:
		return "codex"
	}
	return ""
}

func matchInjectSignatures(text string) []string {
	lower := strings.ToLower(text)
	var out []string
	for _, sig := range injectSignatures {
		for _, p := range sig.Patterns {
			if strings.Contains(lower, p) {
				out = append(out, sig.Name)
				break
			}
		}
	}
	return out
}

// --- scheduling ---

func (s *AccountQualityService) runDueInjectProbes() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ids, err := s.repo.ListInjectProbeEnabledAccountIDs(ctx)
	if err != nil {
		logger.L().Warn("account_quality.list_inject_accounts_failed", zap.Error(err))
		return
	}
	if len(ids) == 0 {
		return
	}
	if err := s.loadLastInject(ctx, ids); err != nil {
		logger.L().Warn("account_quality.load_last_inject_failed", zap.Error(err))
		return
	}
	accounts, err := s.accountRepo.GetByIDs(ctx, ids)
	if err != nil {
		logger.L().Warn("account_quality.load_inject_accounts_failed", zap.Error(err))
		return
	}
	now := time.Now()
	for _, account := range accounts {
		if account == nil || !account.IsActive() {
			continue
		}
		cfg := account.GetInjectProbeConfig()
		if cfg.Enabled && cfg.Model == "" && account.Platform == PlatformOpenAI {
			cfg.Model = s.AutoProbeModel(s.probeLookupContext(), account)
		}
		if !cfg.Enabled || checkInjectProbeAccount(account, cfg) != nil {
			continue
		}
		if s.runningInjectCount() >= injectProbeMaxWorkers {
			return
		}
		if !s.claimInject(account.ID, now, time.Duration(cfg.IntervalHours)*time.Hour) {
			continue
		}
		s.wg.Add(1)
		go func(accountID int64, cfg InjectProbeConfig) {
			defer s.wg.Done()
			defer s.releaseInject(accountID)
			runCtx, cancel := s.stopContext()
			defer cancel()
			if _, err := s.RunInjectProbe(runCtx, accountID, cfg); err != nil {
				logger.L().Warn("account_quality.inject_probe_failed", zap.Int64("account_id", accountID), zap.Error(err))
			}
		}(account.ID, cfg)
	}
}

func (s *AccountQualityService) loadLastInject(ctx context.Context, ids []int64) error {
	s.mu.Lock()
	loaded := s.injectLoaded
	s.mu.Unlock()
	if loaded {
		return nil
	}
	latest, err := s.repo.LatestInjectEvents(ctx, ids)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, ev := range latest {
		if ev != nil && ev.CreatedAt.After(s.lastInject[id]) {
			s.lastInject[id] = ev.CreatedAt
		}
	}
	s.injectLoaded = true
	return nil
}

func (s *AccountQualityService) claimInject(accountID int64, now time.Time, interval time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runningInject[accountID] {
		return false
	}
	if last, ok := s.lastInject[accountID]; ok && now.Sub(last) < interval {
		return false
	}
	s.runningInject[accountID] = true
	s.lastInject[accountID] = now
	return true
}

func (s *AccountQualityService) releaseInject(accountID int64) {
	s.mu.Lock()
	delete(s.runningInject, accountID)
	s.mu.Unlock()
}

func (s *AccountQualityService) runningInjectCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.runningInject)
}

// IsInjectProbeRunning reports whether an injection probe for the account is in flight.
func (s *AccountQualityService) IsInjectProbeRunning(accountID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runningInject[accountID]
}
