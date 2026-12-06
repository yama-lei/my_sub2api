package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

// Upstream check: an admin enters a base URL and key and runs the account
// probes (ModelTrace, context injection, IQ) against an in-memory account.
// Results stay with the job; the admin can then save the upstream as an
// account, which writes the results into its history, run it again, or
// delete it. The key is held only in server memory for the life of the job
// (deleted, pruned after 24 hours, or lost on restart); it is never logged
// or returned.
const (
	UpstreamCheckModuleModelTrace = "modeltrace"
	UpstreamCheckModuleInject     = "inject"
	UpstreamCheckModuleIQ         = "iq"

	UpstreamCheckStatusRunning  = "running"
	UpstreamCheckStatusDone     = "done"
	UpstreamCheckStatusFailed   = "failed"
	UpstreamCheckStatusCanceled = "canceled"

	upstreamStepPending  = "pending"
	upstreamStepRunning  = "running"
	upstreamStepDone     = "done"
	upstreamStepFailed   = "failed"
	upstreamStepCanceled = "canceled"

	upstreamCheckJobTTL         = 24 * time.Hour
	upstreamCheckMaxJobs        = 50
	upstreamCheckMaxRunning     = 3
	upstreamCheckTimeout        = 2 * time.Hour
	upstreamCheckMaxNameLen     = 100
	upstreamCheckModelsTimeout  = 20 * time.Second
	upstreamCheckDefaultConcurr = 10
)

var (
	// ErrUpstreamCheckBusy is returned when too many upstream checks are running.
	ErrUpstreamCheckBusy     = errors.New("too many upstream checks are running; wait for one to finish")
	ErrUpstreamCheckNotFound = errors.New("upstream check not found")
	ErrUpstreamCheckRunning  = errors.New("the check is still running")
	ErrUpstreamCheckSaved    = errors.New("this check is already saved as an account")
	ErrUpstreamCheckSaving   = errors.New("this check is being saved")
)

// UpstreamCheckInput starts an upstream check. An empty Model is picked
// from the upstream's model list.
type UpstreamCheckInput struct {
	Name          string   `json:"name"`
	BaseURL       string   `json:"base_url"`
	APIKey        string   `json:"api_key"`
	Model         string   `json:"model"`
	ExpectedModel string   `json:"expected_model"`
	ProxyID       *int64   `json:"proxy_id"`
	Modules       []string `json:"modules"`
	IQEfforts     []string `json:"iq_efforts"`
}

// UpstreamCheckModelsInput lists the models an upstream serves.
type UpstreamCheckModelsInput struct {
	BaseURL string `json:"base_url"`
	APIKey  string `json:"api_key"`
	ProxyID *int64 `json:"proxy_id"`
}

// UpstreamCheckModels is the model list of an upstream, best probe model first.
type UpstreamCheckModels struct {
	Models []string `json:"models"`
	Auto   string   `json:"auto"`
}

// UpstreamCheckSaveInput saves a finished check as an OpenAI API-key account.
type UpstreamCheckSaveInput struct {
	AccountName    string  `json:"account_name"`
	GroupIDs       []int64 `json:"group_ids"`
	NewGroupName   string  `json:"new_group_name"`
	Concurrency    int     `json:"concurrency"`
	Schedulable    bool    `json:"schedulable"`
	EnableSchedule bool    `json:"enable_schedule"`
}

// UpstreamCheckStep is the state of one module of a check.
type UpstreamCheckStep struct {
	Module     string                 `json:"module"`
	Status     string                 `json:"status"` // pending | running | done | failed | canceled
	Error      string                 `json:"error,omitempty"`
	Done       int                    `json:"done"`
	Total      int                    `json:"total"`
	Events     []*AccountQualityEvent `json:"events,omitempty"`
	StartedAt  *time.Time             `json:"started_at,omitempty"`
	FinishedAt *time.Time             `json:"finished_at,omitempty"`
}

// UpstreamCheckJob is the API view of a check. The key lives only in the
// unexported input, which is never encoded or copied out.
type UpstreamCheckJob struct {
	ID            string               `json:"id"`
	Name          string               `json:"name,omitempty"`
	Status        string               `json:"status"`
	BaseURL       string               `json:"base_url"`
	KeyHint       string               `json:"key_hint"`
	Model         string               `json:"model"`
	ExpectedModel string               `json:"expected_model"`
	AutoModel     bool                 `json:"auto_model,omitempty"`
	ProxyID       *int64               `json:"proxy_id,omitempty"`
	IQEfforts     []string             `json:"iq_efforts,omitempty"`
	AccountID     *int64               `json:"account_id,omitempty"`
	AccountName   string               `json:"account_name,omitempty"`
	GroupIDs      []int64              `json:"group_ids,omitempty"`
	SavedAt       *time.Time           `json:"saved_at,omitempty"`
	SaveWarning   string               `json:"save_warning,omitempty"`
	Steps         []*UpstreamCheckStep `json:"steps"`
	Error         string               `json:"error,omitempty"`
	CreatedAt     time.Time            `json:"created_at"`
	FinishedAt    *time.Time           `json:"finished_at,omitempty"`

	in       UpstreamCheckInput
	cancel   context.CancelFunc
	canceled bool
	saving   bool
}

// UpstreamCheckService runs and keeps upstream checks in memory.
type UpstreamCheckService struct {
	quality *AccountQualityService
	admin   AdminService

	mu   sync.Mutex
	jobs map[string]*UpstreamCheckJob
}

func NewUpstreamCheckService(quality *AccountQualityService, admin AdminService) *UpstreamCheckService {
	return &UpstreamCheckService{quality: quality, admin: admin, jobs: make(map[string]*UpstreamCheckJob)}
}

func upstreamKeyHint(key string) string {
	key = strings.TrimSpace(key)
	if len(key) <= 8 {
		return "****"
	}
	return key[:3] + "…" + key[len(key)-4:]
}

func normalizeUpstreamCheckModules(modules []string) []string {
	order := []string{UpstreamCheckModuleModelTrace, UpstreamCheckModuleInject, UpstreamCheckModuleIQ}
	want := map[string]bool{}
	for _, m := range modules {
		want[strings.ToLower(strings.TrimSpace(m))] = true
	}
	var out []string
	for _, m := range order {
		if want[m] {
			out = append(out, m)
		}
	}
	return out
}

func normalizeUpstreamEndpoint(baseURL, apiKey *string) error {
	*baseURL = strings.TrimRight(strings.TrimSpace(*baseURL), "/")
	*apiKey = strings.TrimSpace(*apiKey)
	u, err := url.Parse(*baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("base_url must be an http(s) URL")
	}
	if *apiKey == "" {
		return errors.New("api_key is required")
	}
	return nil
}

func validateUpstreamCheckInput(in *UpstreamCheckInput) error {
	in.Name = strings.TrimSpace(in.Name)
	in.Model = strings.TrimSpace(in.Model)
	in.ExpectedModel = strings.TrimSpace(in.ExpectedModel)
	in.Modules = normalizeUpstreamCheckModules(in.Modules)
	if err := normalizeUpstreamEndpoint(&in.BaseURL, &in.APIKey); err != nil {
		return err
	}
	if utf8.RuneCountInString(in.Name) > upstreamCheckMaxNameLen {
		return fmt.Errorf("name must be %d characters or fewer", upstreamCheckMaxNameLen)
	}
	if len(in.Modules) == 0 {
		return errors.New("select at least one check")
	}
	if in.Model != "" && in.ExpectedModel == "" {
		in.ExpectedModel = in.Model
	}
	return nil
}

func upstreamHost(baseURL string) string {
	if u, err := url.Parse(baseURL); err == nil {
		return u.Host
	}
	return ""
}

// probeAccount builds the in-memory account the probes run on.
func (s *UpstreamCheckService) probeAccount(ctx context.Context, baseURL, apiKey string, proxyID *int64) (*Account, error) {
	account := &Account{
		Name:        "upstream-check",
		Platform:    PlatformOpenAI,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"base_url": baseURL, "api_key": apiKey},
		Extra:       map[string]any{},
		Concurrency: 2,
		Status:      StatusActive,
	}
	if proxyID != nil && *proxyID > 0 {
		proxy, err := s.admin.GetProxy(ctx, *proxyID)
		if err != nil {
			return nil, fmt.Errorf("load proxy: %w", err)
		}
		account.ProxyID = proxyID
		account.Proxy = proxy
	}
	return account, nil
}

// ListModels asks the upstream for its models. It doubles as a connection
// and key test for the form.
func (s *UpstreamCheckService) ListModels(ctx context.Context, in UpstreamCheckModelsInput) (*UpstreamCheckModels, error) {
	if err := normalizeUpstreamEndpoint(&in.BaseURL, &in.APIKey); err != nil {
		return nil, err
	}
	account, err := s.probeAccount(ctx, in.BaseURL, in.APIKey, in.ProxyID)
	if err != nil {
		return nil, err
	}
	return s.listModels(ctx, account)
}

func (s *UpstreamCheckService) listModels(ctx context.Context, account *Account) (*UpstreamCheckModels, error) {
	if s.quality == nil || s.quality.accountTestSvc == nil {
		return nil, errors.New("model discovery is unavailable")
	}
	lookupCtx, cancel := context.WithTimeout(ctx, upstreamCheckModelsTimeout)
	defer cancel()
	list, err := s.quality.accountTestSvc.FetchOpenAIAccountModels(lookupCtx, account)
	if err != nil {
		return nil, fmt.Errorf("list upstream models: %w", err)
	}
	ids := make([]string, 0, len(list))
	for _, m := range list {
		ids = append(ids, m.ID)
	}
	return rankUpstreamModels(ids), nil
}

// rankUpstreamModels puts the probe-worthy models first, best first, then
// the rest alphabetically.
func rankUpstreamModels(ids []string) *UpstreamCheckModels {
	ranked := RankProbeModels(ids)
	seen := make(map[string]bool, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ranked {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	var rest []string
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" && !seen[id] {
			seen[id] = true
			rest = append(rest, id)
		}
	}
	sort.Strings(rest)
	res := &UpstreamCheckModels{Models: append(out, rest...)}
	if len(ranked) > 0 {
		res.Auto = ranked[0]
	}
	return res
}

// Start validates the input and runs the checks in the background.
func (s *UpstreamCheckService) Start(ctx context.Context, in UpstreamCheckInput) (*UpstreamCheckJob, error) {
	if err := validateUpstreamCheckInput(&in); err != nil {
		return nil, err
	}
	if s.runningCount() >= upstreamCheckMaxRunning {
		return nil, ErrUpstreamCheckBusy
	}
	account, err := s.probeAccount(ctx, in.BaseURL, in.APIKey, in.ProxyID)
	if err != nil {
		return nil, err
	}
	autoModel := false
	if in.Model == "" {
		models, err := s.listModels(ctx, account)
		if err != nil {
			return nil, fmt.Errorf("no model given and %v; enter a model", err)
		}
		if models.Auto == "" {
			return nil, errors.New("no model given and none of the upstream's models can be probed; enter a model")
		}
		in.Model, autoModel = models.Auto, true
		if in.ExpectedModel == "" {
			in.ExpectedModel = in.Model
		}
	}

	job := &UpstreamCheckJob{
		ID:            uuid.NewString(),
		Name:          in.Name,
		Status:        UpstreamCheckStatusRunning,
		BaseURL:       in.BaseURL,
		KeyHint:       upstreamKeyHint(in.APIKey),
		Model:         in.Model,
		ExpectedModel: in.ExpectedModel,
		AutoModel:     autoModel,
		ProxyID:       in.ProxyID,
		CreatedAt:     time.Now(),
		in:            in,
	}
	for _, m := range in.Modules {
		job.Steps = append(job.Steps, &UpstreamCheckStep{Module: m, Status: upstreamStepPending, Total: upstreamModuleTotal(account, m, in)})
		if m == UpstreamCheckModuleIQ {
			job.IQEfforts = iqEffortsFor(account, in)
		}
	}

	runCtx, cancelStop := s.quality.stopContext()
	jobCtx, cancel := context.WithTimeout(runCtx, upstreamCheckTimeout)
	job.cancel = cancel

	s.mu.Lock()
	s.pruneLocked(time.Now())
	if s.runningCountLocked() >= upstreamCheckMaxRunning {
		s.mu.Unlock()
		cancel()
		cancelStop()
		return nil, ErrUpstreamCheckBusy
	}
	s.jobs[job.ID] = job
	s.mu.Unlock()

	s.quality.wg.Add(1)
	go func() {
		defer s.quality.wg.Done()
		defer cancelStop()
		defer cancel()
		s.run(jobCtx, job, account)
	}()
	return s.snapshot(job), nil
}

func iqEffortsFor(account *Account, in UpstreamCheckInput) []string {
	if e := normalizeIQList(in.IQEfforts, iqProbeAllowedEfforts); len(e) > 0 {
		return e
	}
	return account.GetIQProbeConfig().Efforts
}

// upstreamModuleTotal is the number of events a module produces, for the
// progress bar.
func upstreamModuleTotal(account *Account, module string, in UpstreamCheckInput) int {
	if module == UpstreamCheckModuleIQ {
		return len(iqEffortsFor(account, in)) * len(account.GetIQProbeConfig().Suites)
	}
	return 1
}

// Rerun starts a new check with the same settings and key.
func (s *UpstreamCheckService) Rerun(ctx context.Context, id string) (*UpstreamCheckJob, error) {
	s.mu.Lock()
	job, ok := s.jobs[id]
	if !ok {
		s.mu.Unlock()
		return nil, ErrUpstreamCheckNotFound
	}
	in := job.in
	in.Modules = make([]string, 0, len(job.Steps))
	for _, st := range job.Steps {
		in.Modules = append(in.Modules, st.Module)
	}
	in.IQEfforts = append([]string(nil), job.IQEfforts...)
	if job.AutoModel {
		// Pick again: the upstream may list a newer model now.
		in.Model, in.ExpectedModel = "", ""
	}
	s.mu.Unlock()
	return s.Start(ctx, in)
}

// Cancel stops a running check; finished steps keep their results.
func (s *UpstreamCheckService) Cancel(id string) (*UpstreamCheckJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.jobs[id]
	if !ok {
		return nil, ErrUpstreamCheckNotFound
	}
	if job.Status == UpstreamCheckStatusRunning && job.cancel != nil {
		job.canceled = true
		job.cancel()
	}
	return copyUpstreamCheckJob(job), nil
}

// Delete forgets a check and its key, stopping it first if it runs.
func (s *UpstreamCheckService) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.jobs[id]
	if !ok {
		return ErrUpstreamCheckNotFound
	}
	if job.saving {
		return ErrUpstreamCheckSaving
	}
	if job.Status == UpstreamCheckStatusRunning && job.cancel != nil {
		job.canceled = true
		job.cancel()
	}
	job.in = UpstreamCheckInput{}
	delete(s.jobs, id)
	return nil
}

// Save creates an OpenAI API-key account from a finished check and writes
// the check's results into its history.
func (s *UpstreamCheckService) Save(ctx context.Context, id string, req UpstreamCheckSaveInput) (*UpstreamCheckJob, error) {
	s.mu.Lock()
	job, ok := s.jobs[id]
	switch {
	case !ok:
		s.mu.Unlock()
		return nil, ErrUpstreamCheckNotFound
	case job.Status == UpstreamCheckStatusRunning:
		s.mu.Unlock()
		return nil, ErrUpstreamCheckRunning
	case job.AccountID != nil:
		s.mu.Unlock()
		return nil, ErrUpstreamCheckSaved
	case job.saving:
		s.mu.Unlock()
		return nil, ErrUpstreamCheckSaving
	}
	job.saving = true
	in := job.in
	modules := make([]string, 0, len(job.Steps))
	var events []*AccountQualityEvent
	for _, st := range job.Steps {
		modules = append(modules, st.Module)
		events = append(events, st.Events...)
	}
	jobName := job.Name
	s.mu.Unlock()
	defer s.update(func() { job.saving = false })

	account, groupIDs, err := s.saveAccount(ctx, in, jobName, modules, req)
	if err != nil {
		return nil, err
	}

	failed := 0
	if s.quality != nil && s.quality.repo != nil {
		for _, ev := range events {
			if ev == nil {
				continue
			}
			e := *ev
			e.ID, e.AccountID = 0, account.ID
			if err := s.quality.repo.InsertEvent(ctx, &e); err != nil {
				failed++
			}
		}
	}
	now := time.Now()
	s.update(func() {
		job.AccountID = &account.ID
		job.AccountName = account.Name
		job.GroupIDs = groupIDs
		job.SavedAt = &now
		if failed > 0 {
			job.SaveWarning = fmt.Sprintf("account saved, but %d of %d results could not be written to its history", failed, len(events))
		}
	})
	logger.L().Info("upstream_check.saved",
		zap.String("job_id", job.ID),
		zap.Int64("account_id", account.ID),
		zap.Int("events", len(events)),
		zap.Int("events_failed", failed),
	)
	return s.snapshot(job), nil
}

// saveAccount creates the account without groups, pauses scheduling unless
// asked not to, and only then binds the groups, so a paused account never
// takes traffic.
func (s *UpstreamCheckService) saveAccount(ctx context.Context, in UpstreamCheckInput, jobName string, modules []string, req UpstreamCheckSaveInput) (*Account, []int64, error) {
	name := strings.TrimSpace(req.AccountName)
	if name == "" {
		name = jobName
	}
	if name == "" {
		name = upstreamHost(in.BaseURL)
	}
	if utf8.RuneCountInString(name) > upstreamCheckMaxNameLen {
		return nil, nil, fmt.Errorf("account name must be %d characters or fewer", upstreamCheckMaxNameLen)
	}
	concurrency := req.Concurrency
	if concurrency <= 0 {
		concurrency = upstreamCheckDefaultConcurr
	}

	groupIDs := append([]int64(nil), req.GroupIDs...)
	if gname := strings.TrimSpace(req.NewGroupName); gname != "" {
		group, err := s.admin.CreateGroup(ctx, &CreateGroupInput{
			Name:             gname,
			Description:      "Created by the upstream check",
			Platform:         PlatformOpenAI,
			RateMultiplier:   1,
			SubscriptionType: "standard",
		})
		if err != nil {
			return nil, nil, fmt.Errorf("create group: %w", err)
		}
		groupIDs = append(groupIDs, group.ID)
	}

	extra := map[string]any{
		modelProbeModelExtraKey:    in.Model,
		modelProbeExpectedExtraKey: in.ExpectedModel,
		injectProbeModelExtraKey:   in.Model,
		iqProbeModelExtraKey:       in.Model,
	}
	if req.EnableSchedule {
		for _, m := range modules {
			switch m {
			case UpstreamCheckModuleModelTrace:
				extra[modelProbeEnabledExtraKey] = true
			case UpstreamCheckModuleInject:
				extra[injectProbeEnabledExtraKey] = true
			case UpstreamCheckModuleIQ:
				extra[iqProbeEnabledExtraKey] = true
			}
		}
	}
	account, err := s.admin.CreateAccount(ctx, &CreateAccountInput{
		Name:                 name,
		Platform:             PlatformOpenAI,
		Type:                 AccountTypeAPIKey,
		Credentials:          map[string]any{"base_url": in.BaseURL, "api_key": in.APIKey},
		Extra:                extra,
		ProxyID:              in.ProxyID,
		Concurrency:          concurrency,
		SkipDefaultGroupBind: true,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("create account: %w", err)
	}
	if !req.Schedulable {
		if _, err := s.admin.SetAccountSchedulable(ctx, account.ID, false); err != nil {
			return nil, nil, fmt.Errorf("account %d created but could not be paused: %w", account.ID, err)
		}
	}
	if len(groupIDs) > 0 {
		if _, err := s.admin.UpdateAccount(ctx, account.ID, &UpdateAccountInput{GroupIDs: &groupIDs}); err != nil {
			return nil, nil, fmt.Errorf("account %d created but binding groups failed: %w", account.ID, err)
		}
	}
	return account, groupIDs, nil
}

func (s *UpstreamCheckService) run(ctx context.Context, job *UpstreamCheckJob, account *Account) {
	// Probes use the in-memory account; their events come back through the
	// sink, so the job shows progress and nothing is written to the database.
	ctx = WithProbeAccount(ctx, account)
	in := job.in
	failed := 0
	for _, step := range job.Steps {
		if ctx.Err() != nil {
			s.update(func() { step.Status = upstreamStepCanceled })
			continue
		}
		now := time.Now()
		s.update(func() { step.Status, step.StartedAt = upstreamStepRunning, &now })
		stepCtx := WithQualityEventSink(ctx, func(ev *AccountQualityEvent) {
			s.update(func() {
				step.Events = append(step.Events, ev)
				step.Done = len(step.Events)
			})
		})
		events, err := s.runModule(stepCtx, account, step.Module, in)
		done := time.Now()
		s.update(func() {
			if len(step.Events) == 0 && len(events) > 0 {
				step.Events = events
				step.Done = len(events)
			}
			step.FinishedAt = &done
			switch {
			case job.canceled:
				step.Status = upstreamStepCanceled
			case err != nil:
				step.Status, step.Error = upstreamStepFailed, err.Error()
				failed++
			default:
				step.Status = upstreamStepDone
			}
		})
	}
	finished := time.Now()
	var canceled bool
	s.update(func() {
		job.FinishedAt = &finished
		job.cancel = nil
		canceled = job.canceled
		switch {
		case job.canceled:
			job.Status = UpstreamCheckStatusCanceled
		case ctx.Err() != nil:
			job.Status, job.Error = UpstreamCheckStatusFailed, "timed out"
		case failed == len(job.Steps):
			job.Status = UpstreamCheckStatusFailed
		default:
			job.Status = UpstreamCheckStatusDone
		}
	})
	logger.L().Info("upstream_check.done",
		zap.String("job_id", job.ID),
		zap.String("model", in.Model),
		zap.Int("failed_steps", failed),
		zap.Bool("canceled", canceled),
	)
}

func (s *UpstreamCheckService) runModule(ctx context.Context, account *Account, module string, in UpstreamCheckInput) ([]*AccountQualityEvent, error) {
	switch module {
	case UpstreamCheckModuleModelTrace:
		cfg := account.GetModelProbeConfig()
		cfg.Model, cfg.ExpectedModel = in.Model, in.ExpectedModel
		ev, err := s.quality.RunProbe(ctx, account.ID, cfg)
		return nonNilEvents(ev), err
	case UpstreamCheckModuleInject:
		cfg := account.GetInjectProbeConfig()
		cfg.Model = in.Model
		if err := checkInjectProbeAccount(account, cfg); err != nil {
			return nil, err
		}
		ev, err := s.quality.RunInjectProbe(ctx, account.ID, cfg)
		return nonNilEvents(ev), err
	case UpstreamCheckModuleIQ:
		cfg := account.GetIQProbeConfig()
		cfg.Model = in.Model
		cfg.Efforts = iqEffortsFor(account, in)
		if err := checkIQProbeAccount(account, cfg); err != nil {
			return nil, err
		}
		return s.quality.RunIQProbe(ctx, account.ID, cfg)
	}
	return nil, fmt.Errorf("unknown module %q", module)
}

func nonNilEvents(ev *AccountQualityEvent) []*AccountQualityEvent {
	if ev == nil {
		return nil
	}
	return []*AccountQualityEvent{ev}
}

func (s *UpstreamCheckService) update(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn()
}

func (s *UpstreamCheckService) runningCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runningCountLocked()
}

func (s *UpstreamCheckService) runningCountLocked() int {
	n := 0
	for _, j := range s.jobs {
		if j.Status == UpstreamCheckStatusRunning {
			n++
		}
	}
	return n
}

// snapshot copies a job under the lock so callers can encode it safely.
func (s *UpstreamCheckService) snapshot(job *UpstreamCheckJob) *UpstreamCheckJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	return copyUpstreamCheckJob(job)
}

// copyUpstreamCheckJob copies the public fields only: never the key.
func copyUpstreamCheckJob(job *UpstreamCheckJob) *UpstreamCheckJob {
	out := &UpstreamCheckJob{
		ID:            job.ID,
		Name:          job.Name,
		Status:        job.Status,
		BaseURL:       job.BaseURL,
		KeyHint:       job.KeyHint,
		Model:         job.Model,
		ExpectedModel: job.ExpectedModel,
		AutoModel:     job.AutoModel,
		ProxyID:       job.ProxyID,
		IQEfforts:     append([]string(nil), job.IQEfforts...),
		AccountID:     job.AccountID,
		AccountName:   job.AccountName,
		GroupIDs:      append([]int64(nil), job.GroupIDs...),
		SavedAt:       job.SavedAt,
		SaveWarning:   job.SaveWarning,
		Error:         job.Error,
		CreatedAt:     job.CreatedAt,
		FinishedAt:    job.FinishedAt,
		Steps:         make([]*UpstreamCheckStep, len(job.Steps)),
	}
	for i, st := range job.Steps {
		c := *st
		c.Events = append([]*AccountQualityEvent(nil), st.Events...)
		out.Steps[i] = &c
	}
	return out
}

// Get returns a copy of the job.
func (s *UpstreamCheckService) Get(id string) (*UpstreamCheckJob, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.jobs[id]
	if !ok {
		return nil, false
	}
	return copyUpstreamCheckJob(job), true
}

// List returns recent jobs, newest first.
func (s *UpstreamCheckService) List() []*UpstreamCheckJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(time.Now())
	out := make([]*UpstreamCheckJob, 0, len(s.jobs))
	for _, j := range s.jobs {
		out = append(out, copyUpstreamCheckJob(j))
	}
	sort.Slice(out, func(i, k int) bool { return out[i].CreatedAt.After(out[k].CreatedAt) })
	return out
}

// pruneLocked drops finished jobs (and their keys) past their TTL and the
// oldest finished jobs beyond the cap.
func (s *UpstreamCheckService) pruneLocked(now time.Time) {
	var finished []*UpstreamCheckJob
	for id, j := range s.jobs {
		if j.Status == UpstreamCheckStatusRunning || j.saving {
			continue
		}
		if now.Sub(j.CreatedAt) > upstreamCheckJobTTL {
			j.in = UpstreamCheckInput{}
			delete(s.jobs, id)
			continue
		}
		finished = append(finished, j)
	}
	if len(s.jobs) <= upstreamCheckMaxJobs {
		return
	}
	sort.Slice(finished, func(i, k int) bool { return finished[i].CreatedAt.Before(finished[k].CreatedAt) })
	for _, j := range finished {
		if len(s.jobs) <= upstreamCheckMaxJobs {
			break
		}
		j.in = UpstreamCheckInput{}
		delete(s.jobs, j.ID)
	}
}
