package service

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	gocache "github.com/patrickmn/go-cache"
	"github.com/tidwall/sjson"
	"go.uber.org/zap"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

// Model downgrade guard for pooled upstream gateways (upstream is itself a
// sub2api-like relay that sticky-routes by session identity).
//
// Observed in production: a pooled upstream pins one of our sessions to an
// upstream account that silently serves a cheaper model (sent gpt-6.1-sol,
// response.created declares gpt-5.6-luna). Every later turn of that session
// stays degraded because the upstream keeps the sticky binding.
//
// The Responses stream declares response.model in response.created, before any
// visible output, so the attempt can be abandoned while failover is still safe.
// "reroll" mode then re-sends to the same account with every session identity
// (session_id / conversation_id / x-session-* headers and prompt_cache_key)
// replaced by a derived value, forcing the upstream to re-schedule. The derived
// identity is remembered per (account, client session) so later turns stay on
// the newly selected upstream account and keep its prompt cache warm.
const (
	ModelDowngradeGuardOff      = "off"
	ModelDowngradeGuardReroll   = "reroll"
	ModelDowngradeGuardFailover = "failover"

	modelDowngradeGuardExtraKey     = "model_downgrade_guard"
	modelDowngradeRerollMaxExtraKey = "model_downgrade_reroll_max"
	defaultModelDowngradeRerollMax  = 2
	maxModelDowngradeRerollMax      = 5

	modelDowngradeRerollTTL = 6 * time.Hour

	PoolSessionRerollReasonModelDowngrade = "model_downgrade"
	PoolSessionRerollReasonUpstreamError  = "upstream_error"
	PoolSessionRerollReasonSlowTTFT       = "slow_ttft"

	poolSessionSlowTTFTStreakThreshold = 2

	// Non-breaking diagnostic headers exposed to downstream callers when
	// sub2api transparently rerolls a pooled session or switches a degraded
	// sticky binding. Standard OpenAI/Codex clients safely ignore unknown headers.
	HeaderSessionRerolled     = "X-Sub2API-Session-Rerolled"
	HeaderSessionRerollReason = "X-Sub2API-Session-Reroll-Reason"
	HeaderStickySwitched      = "X-Sub2API-Sticky-Switched"
)

type poolSessionRerollState struct {
	generation int
	reason     string
	slowStreak int
}

// modelDowngradeRerolls maps accountID|client-session-seed -> poolSessionRerollState.
var modelDowngradeRerolls = gocache.New(modelDowngradeRerollTTL, 10*time.Minute)

// modelDowngradeSessionHeaders are the sticky identities a sub2api-compatible
// upstream reads (see explicitOpenAIHeaderSessionNames).
var modelDowngradeSessionHeaders = explicitOpenAIHeaderSessionNames

// GetModelDowngradeGuardMode returns the configured guard mode. Pool-mode
// OpenAI API-key accounts default to reroll; everything else defaults to off.
func (a *Account) GetModelDowngradeGuardMode() string {
	if a == nil || !a.IsOpenAI() || a.Type != AccountTypeAPIKey {
		return ModelDowngradeGuardOff
	}
	if a.Extra != nil {
		if raw, ok := a.Extra[modelDowngradeGuardExtraKey].(string); ok {
			switch mode := strings.ToLower(strings.TrimSpace(raw)); mode {
			case ModelDowngradeGuardOff, ModelDowngradeGuardReroll, ModelDowngradeGuardFailover:
				return mode
			}
		}
	}
	if a.IsPoolMode() {
		return ModelDowngradeGuardReroll
	}
	return ModelDowngradeGuardOff
}

// GetModelDowngradeRerollMax bounds same-account rerolls per request before
// the request fails over to another account.
func (a *Account) GetModelDowngradeRerollMax() int {
	if a == nil || a.Extra == nil {
		return defaultModelDowngradeRerollMax
	}
	raw, ok := a.Extra[modelDowngradeRerollMaxExtraKey]
	if !ok || raw == nil {
		return defaultModelDowngradeRerollMax
	}
	n := parsePoolModeRetryCount(raw)
	if n < 0 {
		return 0
	}
	if n > maxModelDowngradeRerollMax {
		return maxModelDowngradeRerollMax
	}
	return n
}

// modelDowngradeSessionSeed is the client's own sticky identity, computed from
// the inbound request so that rewritten outbound values never feed back in.
func modelDowngradeSessionSeed(c *gin.Context, body []byte) string {
	seed := explicitOpenAIRequestSessionID(c, body)
	if seed == "" {
		seed = deriveOpenAIContentSessionSeed(body)
	}
	return seed
}

func modelDowngradeRerollKey(accountID int64, seed string) string {
	return strconv.FormatInt(accountID, 10) + "|" + seed
}

func loadPoolSessionRerollState(accountID int64, seed string) poolSessionRerollState {
	if seed == "" || accountID <= 0 {
		return poolSessionRerollState{}
	}
	if v, ok := modelDowngradeRerolls.Get(modelDowngradeRerollKey(accountID, seed)); ok {
		switch st := v.(type) {
		case poolSessionRerollState:
			return st
		case int:
			return poolSessionRerollState{generation: st}
		}
	}
	return poolSessionRerollState{}
}

func modelDowngradeRerollGeneration(accountID int64, seed string) int {
	return loadPoolSessionRerollState(accountID, seed).generation
}

func bumpPoolSessionReroll(accountID int64, seed string, reason string) int {
	if seed == "" || accountID <= 0 {
		return 0
	}
	key := modelDowngradeRerollKey(accountID, seed)
	st := loadPoolSessionRerollState(accountID, seed)
	st.generation++
	st.reason = reason
	st.slowStreak = 0
	modelDowngradeRerolls.Set(key, st, gocache.DefaultExpiration)
	return st.generation
}

func bumpModelDowngradeRerollGeneration(accountID int64, seed string) int {
	return bumpPoolSessionReroll(accountID, seed, PoolSessionRerollReasonModelDowngrade)
}

// rerolledSessionID derives a UUID-shaped identity so upstreams that validate
// the session header format still accept it.
func rerolledSessionID(value string, generation int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("sub2api-downgrade-reroll:%d:%s", generation, value)))
	h := hex.EncodeToString(sum[:16])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

// modelDowngradeSeedContextKey carries the client session seed from the request
// builder to the stream handler that detects the downgrade or slow/failed turns.
const (
	modelDowngradeSeedContextKey         = "openai_model_downgrade_seed"
	poolSessionRerollBlockedContextKey   = "openai_pool_session_reroll_blocked"
)

// modelDowngradeReroll is the per-attempt rewrite resolved from the inbound request.
type modelDowngradeReroll struct {
	generation int
	reason     string
	seed       string
}

func poolSessionRerollBlockedByStatefulChain(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	return strings.TrimSpace(openAIRequestPayloadView(body).Get("previous_response_id").String()) != ""
}

// resolveModelDowngradeReroll computes the client session seed from the
// outbound-to-be body (before any rewrite), remembers it on the gin context and
// returns the rewrite for the current reroll generation.
func resolveModelDowngradeReroll(c *gin.Context, account *Account, body []byte) modelDowngradeReroll {
	if account == nil || !account.IsOpenAI() || account.Type != AccountTypeAPIKey {
		return modelDowngradeReroll{}
	}
	mode := account.GetModelDowngradeGuardMode()
	poolMode := account.IsPoolMode()
	if mode == ModelDowngradeGuardOff && !poolMode {
		return modelDowngradeReroll{}
	}
	seed := modelDowngradeSessionSeed(c, body)
	blocked := poolSessionRerollBlockedByStatefulChain(body)
	if c != nil {
		c.Set(modelDowngradeSeedContextKey, seed)
		c.Set(poolSessionRerollBlockedContextKey, blocked)
	}
	if blocked || (mode != ModelDowngradeGuardReroll && !poolMode) {
		return modelDowngradeReroll{seed: seed}
	}
	st := loadPoolSessionRerollState(account.ID, seed)
	if st.generation > 0 && c != nil && c.Writer != nil && !c.Writer.Written() {
		c.Writer.Header().Set(HeaderSessionRerolled, "true")
		if st.reason != "" {
			c.Writer.Header().Set(HeaderSessionRerollReason, st.reason)
		}
	}
	return modelDowngradeReroll{generation: st.generation, reason: st.reason, seed: seed}
}

// BumpPoolSessionRerollOnError rotates the derived upstream session identity of
// a pool-mode OpenAI API-key account before a same-account retry so the upstream
// pool routes the retry to a different sub-account instead of hammering the same
// failing sub-account. Returns the new generation (0 if skipped).
func BumpPoolSessionRerollOnError(c *gin.Context, account *Account) int {
	if c == nil || account == nil || !account.IsOpenAI() || account.Type != AccountTypeAPIKey || !account.IsPoolMode() {
		return 0
	}
	if c.GetBool(poolSessionRerollBlockedContextKey) {
		return 0
	}
	seed := strings.TrimSpace(c.GetString(modelDowngradeSeedContextKey))
	if seed == "" {
		return 0
	}
	gen := bumpPoolSessionReroll(account.ID, seed, PoolSessionRerollReasonUpstreamError)
	logger.L().Info("openai.pool_session_reroll_on_error",
		zap.Int64("account_id", account.ID),
		zap.Int("reroll_generation", gen),
	)
	return gen
}

// ObservePoolSessionModelDowngrade rotates the derived upstream session
// identity after a turn whose final upstream response model differs from the
// model sent. The early guard only sees the first model-declaring event, which
// many relays echo from the request; the real model often appears only in the
// terminal event, after output has reached the client. That turn cannot be
// saved, but rerolling here makes the client's next turn (which carries the full
// context) land on a different upstream sub-account instead of staying sticky
// on the downgrading one.
func ObservePoolSessionModelDowngrade(c *gin.Context, account *Account, result *OpenAIForwardResult) int {
	if c == nil || account == nil || result == nil || !account.IsOpenAI() || account.Type != AccountTypeAPIKey {
		return 0
	}
	if account.GetModelDowngradeGuardMode() != ModelDowngradeGuardReroll && !account.IsPoolMode() {
		return 0
	}
	if c.GetBool(poolSessionRerollBlockedContextKey) {
		return 0
	}
	seed := strings.TrimSpace(c.GetString(modelDowngradeSeedContextKey))
	if seed == "" {
		return 0
	}
	responseModel := strings.TrimSpace(result.UpstreamResponseModel)
	sentModel := upstreamSentModel(result.Model, result.UpstreamModel)
	if responseModel == "" || sentModel == "" || upstreamModelsMatchForAudit(sentModel, responseModel) {
		return 0
	}
	gen := bumpModelDowngradeRerollGeneration(account.ID, seed)
	logger.L().Warn("openai.pool_session_reroll_after_terminal_downgrade",
		zap.Int64("account_id", account.ID),
		zap.String("sent_model", sentModel),
		zap.String("response_model", responseModel),
		zap.Int("reroll_generation", gen),
	)
	return gen
}

// ObservePoolSessionTTFT tracks consecutive slow turns on a pool-mode OpenAI
// API-key session and schedules a transparent session reroll for the next turn
// once the session hits poolSessionSlowTTFTStreakThreshold slow responses in a row.
func ObservePoolSessionTTFT(c *gin.Context, account *Account, firstTokenMs *int) {
	if c == nil || account == nil || !account.IsOpenAI() || account.Type != AccountTypeAPIKey || !account.IsPoolMode() {
		return
	}
	if firstTokenMs == nil || *firstTokenMs <= 0 || c.GetBool(poolSessionRerollBlockedContextKey) {
		return
	}
	seed := strings.TrimSpace(c.GetString(modelDowngradeSeedContextKey))
	if seed == "" {
		return
	}
	cfg := account.DynamicLoadFactorConfig()
	key := modelDowngradeRerollKey(account.ID, seed)
	st := loadPoolSessionRerollState(account.ID, seed)
	if float64(*firstTokenMs) < cfg.TTFTBadMs {
		if st.slowStreak > 0 {
			st.slowStreak = 0
			modelDowngradeRerolls.Set(key, st, gocache.DefaultExpiration)
		}
		return
	}
	st.slowStreak++
	if st.slowStreak >= poolSessionSlowTTFTStreakThreshold {
		st.generation++
		st.reason = PoolSessionRerollReasonSlowTTFT
		st.slowStreak = 0
		modelDowngradeRerolls.Set(key, st, gocache.DefaultExpiration)
		logger.L().Info("openai.pool_session_reroll_scheduled_slow_ttft",
			zap.Int64("account_id", account.ID),
			zap.Int("first_token_ms", *firstTokenMs),
			zap.Float64("ttft_bad_ms", cfg.TTFTBadMs),
			zap.Int("reroll_generation", st.generation),
		)
		return
	}
	modelDowngradeRerolls.Set(key, st, gocache.DefaultExpiration)
}

func (r modelDowngradeReroll) active() bool { return r.generation > 0 }

// applyBody rewrites prompt_cache_key. When the client sent no explicit
// identity at all, the upstream falls back to a content hash, so a fresh
// prompt_cache_key is injected to give it something new to route on.
func (r modelDowngradeReroll) applyBody(body []byte) []byte {
	if !r.active() || len(body) == 0 {
		return body
	}
	current := strings.TrimSpace(openAIRequestPayloadView(body).Get("prompt_cache_key").String())
	if current == "" {
		current = r.seed
	}
	if current == "" {
		return body
	}
	updated, err := sjson.SetBytes(body, "prompt_cache_key", rerolledSessionID(current, r.generation))
	if err != nil {
		return body
	}
	return updated
}

func (r modelDowngradeReroll) applyHeaders(h http.Header) {
	if !r.active() || h == nil {
		return
	}
	for _, name := range modelDowngradeSessionHeaders {
		if v := strings.TrimSpace(h.Get(name)); v != "" {
			h.Set(name, rerolledSessionID(v, r.generation))
		}
	}
}

// SetAccountQualityService wires the recorder for guard-abandoned attempts.
func (s *OpenAIGatewayService) SetAccountQualityService(value *AccountQualityService) {
	s.accountQuality = value
}

// checkModelDowngrade returns a failover error when the upstream declared a
// different model than the one sent, the account has the guard enabled, and no
// client-visible output has been written yet.
func (s *OpenAIGatewayService) checkModelDowngrade(
	c *gin.Context,
	account *Account,
	sentModel string,
	observedModel string,
	passthrough bool,
	upstreamRequestID string,
) *UpstreamFailoverError {
	if c == nil || account == nil || strings.TrimSpace(observedModel) == "" || strings.TrimSpace(sentModel) == "" {
		return nil
	}
	mode := account.GetModelDowngradeGuardMode()
	if mode == ModelDowngradeGuardOff {
		return nil
	}
	if upstreamModelsMatchForAudit(sentModel, observedModel) {
		return nil
	}

	// The observer outlives this attempt on the gin context; start the retry clean
	// so the served attempt's usage log reports its own response model.
	beginUpstreamResponseModelObservation(c)

	message := fmt.Sprintf("Upstream served %s instead of requested %s", observedModel, sentModel)
	generation := 0
	if mode == ModelDowngradeGuardReroll {
		generation = bumpModelDowngradeRerollGeneration(account.ID, c.GetString(modelDowngradeSeedContextKey))
	}
	s.recordOpenAIStreamUpstreamError(c, account, passthrough, upstreamRequestID, "model_downgrade", nil, message)
	logger.L().Warn("openai.model_downgrade_detected",
		zap.Int64("account_id", account.ID),
		zap.String("mode", mode),
		zap.String("sent_model", sentModel),
		zap.String("response_model", observedModel),
		zap.Int("reroll_generation", generation),
		zap.String("upstream_request_id", upstreamRequestID),
	)
	s.accountQuality.RecordDowngrade(account.ID, sentModel, observedModel, mode, generation)

	errBody := []byte(fmt.Sprintf(`{"error":{"type":"upstream_error","code":"model_downgrade","message":%q}}`, message))
	failoverErr := &UpstreamFailoverError{
		StatusCode:             http.StatusBadGateway,
		ResponseBody:           errBody,
		RequestScopedTransient: true,
		Stage:                  GatewayFailureStageInference,
		Scope:                  GatewayFailureScopeRequest,
		Reason:                 "upstream_model_downgrade",
		ClientStatusCode:       http.StatusBadGateway,
		ClientMessage:          message,
	}
	if mode == ModelDowngradeGuardReroll {
		if max := account.GetModelDowngradeRerollMax(); max > 0 {
			failoverErr.RetryableOnSameAccount = true
			failoverErr.SameAccountRetryMax = max
		}
	}
	return failoverErr
}

// observeModelDowngradeEvent checks the model declared by one upstream stream
// payload (response.created / chat chunk). The payload, not the shared observer,
// is consulted because the observer may still hold an earlier attempt's model.
func (s *OpenAIGatewayService) observeModelDowngradeEvent(
	c *gin.Context,
	account *Account,
	payload []byte,
	sentModel string,
	passthrough bool,
	upstreamRequestID string,
) (checked bool, failoverErr *UpstreamFailoverError) {
	declared := firstValidTrimmedGJSONString(payload, "response.model", "model")
	if declared == "" {
		return false, nil
	}
	return true, s.checkModelDowngrade(c, account, sentModel, declared, passthrough, upstreamRequestID)
}
