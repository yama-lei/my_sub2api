package admin

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/modeltrace"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// AccountQualityHandler serves per-account quality metrics (adulteration rate,
// TTFT, TPS) and ModelTrace probe results.
type AccountQualityHandler struct {
	qualitySvc   *service.AccountQualityService
	upstreamSvc  *service.UpstreamCheckService
	adminService service.AdminService
}

func NewAccountQualityHandler(qualitySvc *service.AccountQualityService, adminService service.AdminService) *AccountQualityHandler {
	return &AccountQualityHandler{
		qualitySvc:   qualitySvc,
		upstreamSvc:  service.NewUpstreamCheckService(qualitySvc, adminService),
		adminService: adminService,
	}
}

const maxAccountQualityBatch = 500

// BatchMetrics GET /admin/accounts/quality?ids=1,2,3&hours=24
func (h *AccountQualityHandler) BatchMetrics(c *gin.Context) {
	ids, err := parseAccountQualityIDs(c.Query("ids"))
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	hours, _ := strconv.Atoi(c.DefaultQuery("hours", "24"))
	metrics, err := h.qualitySvc.GetMetrics(c.Request.Context(), ids, hours)
	if err != nil {
		response.InternalError(c, err.Error())
		return
	}
	response.Success(c, metrics)
}

// GetMetrics GET /admin/accounts/:id/quality?hours=24
func (h *AccountQualityHandler) GetMetrics(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accountID <= 0 {
		response.BadRequest(c, "invalid account id")
		return
	}
	hours, _ := strconv.Atoi(c.DefaultQuery("hours", "24"))
	metrics, err := h.qualitySvc.GetMetrics(c.Request.Context(), []int64{accountID}, hours)
	if err != nil {
		response.InternalError(c, err.Error())
		return
	}
	response.Success(c, metrics[accountID])
}

// ListEvents GET /admin/accounts/:id/quality/events?kind=probe&limit=20
func (h *AccountQualityHandler) ListEvents(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accountID <= 0 {
		response.BadRequest(c, "invalid account id")
		return
	}
	kind := strings.TrimSpace(c.Query("kind"))
	if kind != "" && kind != service.AccountQualityEventDowngrade && kind != service.AccountQualityEventProbe && kind != service.AccountQualityEventIQ && kind != service.AccountQualityEventInject {
		response.BadRequest(c, "invalid kind")
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	events, err := h.qualitySvc.ListEvents(c.Request.Context(), accountID, kind, limit)
	if err != nil {
		response.InternalError(c, err.Error())
		return
	}
	response.Success(c, events)
}

type runModelProbeRequest struct {
	Model         string `json:"model"`
	ExpectedModel string `json:"expected_model"`
}

// RunProbe POST /admin/accounts/:id/quality/probe
// Runs a ModelTrace probe synchronously (several upstream generations; may take minutes).
func (h *AccountQualityHandler) RunProbe(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accountID <= 0 {
		response.BadRequest(c, "invalid account id")
		return
	}
	var req runModelProbeRequest
	_ = c.ShouldBindJSON(&req)
	// Detach from the HTTP request so a closed admin tab does not discard a
	// half-finished probe; the result is still stored.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 15*time.Minute)
	defer cancel()
	event, err := h.qualitySvc.RunProbeNow(ctx, accountID, req.Model, req.ExpectedModel)
	if err != nil {
		if errors.Is(err, service.ErrModelProbeBusy) {
			response.Error(c, http.StatusConflict, err.Error())
			return
		}
		if event == nil {
			response.BadRequest(c, err.Error())
			return
		}
		response.InternalError(c, err.Error())
		return
	}
	response.Success(c, event)
}

type runIQProbeRequest struct {
	Model   string   `json:"model"`
	Efforts []string `json:"efforts"`
}

// RunIQProbe POST /admin/accounts/:id/quality/iq
// Starts an IQ probe in the background (it can run for a long time at high
// effort) and returns the config it runs with; results arrive as kind=iq events.
func (h *AccountQualityHandler) RunIQProbe(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accountID <= 0 {
		response.BadRequest(c, "invalid account id")
		return
	}
	var req runIQProbeRequest
	_ = c.ShouldBindJSON(&req)
	cfg, err := h.qualitySvc.RunIQProbeNow(c.Request.Context(), accountID, req.Model, req.Efforts)
	if err != nil {
		if errors.Is(err, service.ErrIQProbeBusy) {
			response.Error(c, http.StatusConflict, err.Error())
			return
		}
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, gin.H{"started": true, "config": cfg})
}

// IQProbeStatus GET /admin/accounts/:id/quality/iq/status
func (h *AccountQualityHandler) IQProbeStatus(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accountID <= 0 {
		response.BadRequest(c, "invalid account id")
		return
	}
	response.Success(c, gin.H{"running": h.qualitySvc.IsIQProbeRunning(accountID)})
}

type runInjectProbeRequest struct {
	Model string `json:"model"`
}

// RunInjectProbe POST /admin/accounts/:id/quality/inject
// Runs a context-injection probe synchronously (six or seven short requests,
// one at a time) and returns the stored kind=inject event.
func (h *AccountQualityHandler) RunInjectProbe(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accountID <= 0 {
		response.BadRequest(c, "invalid account id")
		return
	}
	var req runInjectProbeRequest
	_ = c.ShouldBindJSON(&req)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 20*time.Minute)
	defer cancel()
	event, err := h.qualitySvc.RunInjectProbeNow(ctx, accountID, req.Model)
	if err != nil {
		if errors.Is(err, service.ErrInjectProbeBusy) {
			response.Error(c, http.StatusConflict, err.Error())
			return
		}
		if event == nil {
			response.BadRequest(c, err.Error())
			return
		}
		response.InternalError(c, err.Error())
		return
	}
	response.Success(c, event)
}

// InjectProbeStatus GET /admin/accounts/:id/quality/inject/status
func (h *AccountQualityHandler) InjectProbeStatus(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accountID <= 0 {
		response.BadRequest(c, "invalid account id")
		return
	}
	response.Success(c, gin.H{"running": h.qualitySvc.IsInjectProbeRunning(accountID)})
}

// KnownModels GET /admin/accounts/quality/probe-models
// Models the ModelTrace fingerprint bank can identify.
func (h *AccountQualityHandler) KnownModels(c *gin.Context) {
	response.Success(c, modeltrace.KnownModels())
}

// ProbeModelChoices GET /admin/accounts/:id/quality/model-choices
// The models this account can be probed with (best first) and the one an unset
// probe model resolves to.
func (h *AccountQualityHandler) ProbeModelChoices(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accountID <= 0 {
		response.BadRequest(c, "invalid account id")
		return
	}
	account, err := h.adminService.GetAccount(c.Request.Context(), accountID)
	if err != nil || account == nil {
		response.NotFound(c, "Account not found")
		return
	}
	models, auto := h.qualitySvc.ProbeModelChoices(c.Request.Context(), account)
	if models == nil {
		models = []string{}
	}
	response.Success(c, gin.H{"models": models, "auto": auto, "detectable": service.DetectableProbeModels(models), "latest": service.LatestPerSeries(service.DetectableProbeModels(models))})
}

func parseAccountQualityIDs(raw string) ([]int64, error) {
	parts := strings.Split(raw, ",")
	ids := make([]int64, 0, len(parts))
	seen := make(map[int64]struct{}, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil || id <= 0 {
			return nil, errors.New("invalid account id: " + part)
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) > maxAccountQualityBatch {
		return nil, errors.New("too many account ids")
	}
	return ids, nil
}

// upstreamCheckError maps upstream check errors to HTTP statuses.
func upstreamCheckError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrUpstreamCheckBusy):
		response.Error(c, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, service.ErrUpstreamCheckNotFound):
		response.NotFound(c, err.Error())
	case errors.Is(err, service.ErrUpstreamCheckRunning),
		errors.Is(err, service.ErrUpstreamCheckSaved),
		errors.Is(err, service.ErrUpstreamCheckSaving):
		response.Error(c, http.StatusConflict, err.Error())
	default:
		response.BadRequest(c, err.Error())
	}
}

// StartUpstreamCheck POST /admin/upstream-checks
// Runs the chosen probes against a base URL and key in the background. The
// key stays in server memory with the job so it can be saved or re-run.
func (h *AccountQualityHandler) StartUpstreamCheck(c *gin.Context) {
	var req service.UpstreamCheckInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request")
		return
	}
	job, err := h.upstreamSvc.Start(c.Request.Context(), req)
	if err != nil {
		upstreamCheckError(c, err)
		return
	}
	response.Success(c, job)
}

// ListUpstreamCheckModels POST /admin/upstream-checks/models
// Lists the upstream's models; the form uses it as a connection test too.
func (h *AccountQualityHandler) ListUpstreamCheckModels(c *gin.Context) {
	var req service.UpstreamCheckModelsInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request")
		return
	}
	models, err := h.upstreamSvc.ListModels(c.Request.Context(), req)
	if err != nil {
		upstreamCheckError(c, err)
		return
	}
	response.Success(c, models)
}

// ListUpstreamChecks GET /admin/upstream-checks
func (h *AccountQualityHandler) ListUpstreamChecks(c *gin.Context) {
	response.Success(c, h.upstreamSvc.List())
}

// GetUpstreamCheck GET /admin/upstream-checks/:id
func (h *AccountQualityHandler) GetUpstreamCheck(c *gin.Context) {
	job, ok := h.upstreamSvc.Get(c.Param("id"))
	if !ok {
		response.NotFound(c, "upstream check not found")
		return
	}
	response.Success(c, job)
}

// SaveUpstreamCheck POST /admin/upstream-checks/:id/save
// Saves a finished check as an account and writes its results to history.
func (h *AccountQualityHandler) SaveUpstreamCheck(c *gin.Context) {
	var req service.UpstreamCheckSaveInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request")
		return
	}
	job, err := h.upstreamSvc.Save(c.Request.Context(), c.Param("id"), req)
	if err != nil {
		upstreamCheckError(c, err)
		return
	}
	response.Success(c, job)
}

// RerunUpstreamCheck POST /admin/upstream-checks/:id/rerun
func (h *AccountQualityHandler) RerunUpstreamCheck(c *gin.Context) {
	job, err := h.upstreamSvc.Rerun(c.Request.Context(), c.Param("id"))
	if err != nil {
		upstreamCheckError(c, err)
		return
	}
	response.Success(c, job)
}

// CancelUpstreamCheck POST /admin/upstream-checks/:id/cancel
func (h *AccountQualityHandler) CancelUpstreamCheck(c *gin.Context) {
	job, err := h.upstreamSvc.Cancel(c.Param("id"))
	if err != nil {
		upstreamCheckError(c, err)
		return
	}
	response.Success(c, job)
}

// DeleteUpstreamCheck DELETE /admin/upstream-checks/:id
// Forgets the check and its key.
func (h *AccountQualityHandler) DeleteUpstreamCheck(c *gin.Context) {
	if err := h.upstreamSvc.Delete(c.Param("id")); err != nil {
		upstreamCheckError(c, err)
		return
	}
	response.Success(c, nil)
}
