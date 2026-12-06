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
// probes (ModelTrace, context injection, IQ) against it. The key is kept only
// in the in-memory account of the running job, never logged or returned; when
// the admin chooses to save, an unschedulable OpenAI API-key account is
// created first and the probes run on it, so the results are stored as usual.
const (
	UpstreamCheckModuleModelTrace = "modeltrace"
	UpstreamCheckModuleInject     = "inject"
	UpstreamCheckModuleIQ         = "iq"

	UpstreamCheckStatusRunning = "running"
	UpstreamCheckStatusDone    = "done"
	UpstreamCheckStatusFailed  = "failed"

	upstreamCheckJobTTL     = 24 * time.Hour
	upstreamCheckMaxJobs    = 50
	upstreamCheckMaxRunning = 3
	upstreamCheckTimeout    = 2 * time.Hour
	upstreamCheckMaxNameLen = 100
)

// ErrUpstreamCheckBusy is returned when too many upstream checks are running.
var ErrUpstreamCheckBusy = errors.New("too many upstream checks are running; wait for one to finish")

// UpstreamCheckInput starts an upstream check.
type UpstreamCheckInput struct {
	// Name is a label for the check shown in the job list; it is also the
	// default account name when the check is saved.
	Name          string   `json:"name"`
	BaseURL       string   `json:"base_url"`
	APIKey        string   `json:"api_key"`
	Model         string   `json:"model"`
	ExpectedModel string   `json:"expected_model"`
	ProxyID       *int64   `json:"proxy_id"`
	Modules       []string `json:"modules"`
	IQEfforts     []string `json:"iq_efforts"`

	// Save creates an unschedulable account before the checks run.
	Save           bool    `json:"save"`
	AccountName    string  `json:"account_name"`
	GroupIDs       []int64 `json:"group_ids"`
	NewGroupName   string  `json:"new_group_name"`
	EnableSchedule bool    `json:"enable_schedule"`
}

// UpstreamCheckStep is the state of one module of a check.
type UpstreamCheckStep struct {
	Module     string                 `json:"module"`
	Status     string                 `json:"status"` // pending | running | done | failed
	Error      string                 `json:"error,omitempty"`
	Events     []*AccountQualityEvent `json:"events,omitempty"`
	StartedAt  *time.Time             `json:"started_at,omitempty"`
	FinishedAt *time.Time             `json:"finished_at,omitempty"`
}

// UpstreamCheckJob is the API view of a check. It never holds the key.
type UpstreamCheckJob struct {
	ID         string               `json:"id"`
	Name       string               `json:"name,omitempty"`
	Status     string               `json:"status"`
	BaseURL    string               `json:"base_url"`
	KeyHint    string               `json:"key_hint"`
	Model      string               `json:"model"`
	ProxyID    *int64               `json:"proxy_id,omitempty"`
	AccountID  *int64               `json:"account_id,omitempty"`
	GroupIDs   []int64              `json:"group_ids,omitempty"`
	Steps      []*UpstreamCheckStep `json:"steps"`
	Error      string               `json:"error,omitempty"`
	CreatedAt  time.Time            `json:"created_at"`
	FinishedAt *time.Time           `json:"finished_at,omitempty"`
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

func validateUpstreamCheckInput(in *UpstreamCheckInput) error {
	in.Name = strings.TrimSpace(in.Name)
	in.BaseURL = strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	in.APIKey = strings.TrimSpace(in.APIKey)
	in.Model = strings.TrimSpace(in.Model)
	in.ExpectedModel = strings.TrimSpace(in.ExpectedModel)
	in.Modules = normalizeUpstreamCheckModules(in.Modules)
	u, err := url.Parse(in.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("base_url must be an http(s) URL")
	}
	if utf8.RuneCountInString(in.Name) > upstreamCheckMaxNameLen {
		return fmt.Errorf("name must be %d characters or fewer", upstreamCheckMaxNameLen)
	}
	if in.APIKey == "" {
		return errors.New("api_key is required")
	}
	if in.Model == "" {
		return errors.New("model is required")
	}
	if len(in.Modules) == 0 {
		return errors.New("select at least one check")
	}
	if in.ExpectedModel == "" {
		in.ExpectedModel = in.Model
	}
	if in.Save && len(in.GroupIDs) == 0 && strings.TrimSpace(in.NewGroupName) == "" {
		return errors.New("choose a group or a new group name to save the account")
	}
	return nil
}

// Start validates the input, optionally saves the account and runs the
// checks in the background.
func (s *UpstreamCheckService) Start(ctx context.Context, in UpstreamCheckInput) (*UpstreamCheckJob, error) {
	if err := validateUpstreamCheckInput(&in); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.pruneLocked(time.Now())
	running := 0
	for _, j := range s.jobs {
		if j.Status == UpstreamCheckStatusRunning {
			running++
		}
	}
	s.mu.Unlock()
	if running >= upstreamCheckMaxRunning {
		return nil, ErrUpstreamCheckBusy
	}

	account := &Account{
		Name:        "upstream-check",
		Platform:    PlatformOpenAI,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"base_url": in.BaseURL, "api_key": in.APIKey},
		Extra:       map[string]any{},
		Concurrency: 2,
		Status:      StatusActive,
	}
	if in.ProxyID != nil && *in.ProxyID > 0 {
		proxy, err := s.admin.GetProxy(ctx, *in.ProxyID)
		if err != nil {
			return nil, fmt.Errorf("load proxy: %w", err)
		}
		account.ProxyID = in.ProxyID
		account.Proxy = proxy
	}

	job := &UpstreamCheckJob{
		ID:        uuid.NewString(),
		Name:      in.Name,
		Status:    UpstreamCheckStatusRunning,
		BaseURL:   in.BaseURL,
		KeyHint:   upstreamKeyHint(in.APIKey),
		Model:     in.Model,
		ProxyID:   in.ProxyID,
		CreatedAt: time.Now(),
	}
	for _, m := range in.Modules {
		job.Steps = append(job.Steps, &UpstreamCheckStep{Module: m, Status: "pending"})
	}

	if in.Save {
		saved, groupIDs, err := s.saveAccount(ctx, in)
		if err != nil {
			return nil, err
		}
		account = saved
		job.AccountID = &saved.ID
		job.GroupIDs = groupIDs
	}

	s.mu.Lock()
	s.jobs[job.ID] = job
	s.mu.Unlock()

	runCtx, cancelStop := s.quality.stopContext()
	s.quality.wg.Add(1)
	go func() {
		defer s.quality.wg.Done()
		defer cancelStop()
		ctx, cancel := context.WithTimeout(runCtx, upstreamCheckTimeout)
		defer cancel()
		s.run(ctx, job, account, in)
	}()
	return s.snapshot(job), nil
}

// saveAccount creates the account without groups, makes it unschedulable and
// only then binds the groups, so it never takes traffic before an admin
// enables it.
func (s *UpstreamCheckService) saveAccount(ctx context.Context, in UpstreamCheckInput) (*Account, []int64, error) {
	groupIDs := append([]int64(nil), in.GroupIDs...)
	if name := strings.TrimSpace(in.NewGroupName); name != "" {
		group, err := s.admin.CreateGroup(ctx, &CreateGroupInput{
			Name:             name,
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
	name := strings.TrimSpace(in.AccountName)
	if name == "" {
		name = in.Name
	}
	if name == "" {
		if u, err := url.Parse(in.BaseURL); err == nil {
			name = u.Host
		}
	}
	extra := map[string]any{
		modelProbeModelExtraKey:    in.Model,
		modelProbeExpectedExtraKey: in.ExpectedModel,
		injectProbeModelExtraKey:   in.Model,
		iqProbeModelExtraKey:       in.Model,
	}
	if in.EnableSchedule {
		for _, m := range in.Modules {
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
		Concurrency:          2,
		SkipDefaultGroupBind: true,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("create account: %w", err)
	}
	if _, err := s.admin.SetAccountSchedulable(ctx, account.ID, false); err != nil {
		return nil, nil, fmt.Errorf("account %d created but could not be made unschedulable: %w", account.ID, err)
	}
	if len(groupIDs) > 0 {
		if _, err := s.admin.UpdateAccount(ctx, account.ID, &UpdateAccountInput{GroupIDs: &groupIDs}); err != nil {
			return nil, nil, fmt.Errorf("account %d created but binding groups failed: %w", account.ID, err)
		}
	}
	return account, groupIDs, nil
}

func (s *UpstreamCheckService) run(ctx context.Context, job *UpstreamCheckJob, account *Account, in UpstreamCheckInput) {
	if account.ID <= 0 {
		// Unsaved account: probes use the in-memory account and results stay
		// in the job, not in the database. A saved account is loaded by ID
		// like any other and its results are stored.
		ctx = WithProbeAccount(ctx, account)
		ctx = WithQualityEventSink(ctx, func(*AccountQualityEvent) {})
	}
	failed := 0
	for _, step := range job.Steps {
		now := time.Now()
		s.update(func() { step.Status, step.StartedAt = "running", &now })
		events, err := s.runModule(ctx, account, step.Module, in)
		done := time.Now()
		s.update(func() {
			step.Events = events
			step.FinishedAt = &done
			if err != nil {
				step.Status, step.Error = "failed", err.Error()
				failed++
			} else {
				step.Status = "done"
			}
		})
	}
	finished := time.Now()
	s.update(func() {
		job.FinishedAt = &finished
		job.Status = UpstreamCheckStatusDone
		if failed == len(job.Steps) {
			job.Status = UpstreamCheckStatusFailed
		}
	})
	logger.L().Info("upstream_check.done",
		zap.String("job_id", job.ID),
		zap.Int64("account_id", account.ID),
		zap.String("model", in.Model),
		zap.Int("failed_steps", failed),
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
		if e := normalizeIQList(in.IQEfforts, iqProbeAllowedEfforts); len(e) > 0 {
			cfg.Efforts = e
		}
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

// snapshot copies a job under the lock so callers can encode it safely.
func (s *UpstreamCheckService) snapshot(job *UpstreamCheckJob) *UpstreamCheckJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	return copyUpstreamCheckJob(job)
}

func copyUpstreamCheckJob(job *UpstreamCheckJob) *UpstreamCheckJob {
	out := *job
	out.Steps = make([]*UpstreamCheckStep, len(job.Steps))
	for i, st := range job.Steps {
		c := *st
		c.Events = append([]*AccountQualityEvent(nil), st.Events...)
		out.Steps[i] = &c
	}
	return &out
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

// pruneLocked drops finished jobs past their TTL and the oldest finished jobs
// beyond the cap.
func (s *UpstreamCheckService) pruneLocked(now time.Time) {
	var finished []*UpstreamCheckJob
	for id, j := range s.jobs {
		if j.Status == UpstreamCheckStatusRunning {
			continue
		}
		if now.Sub(j.CreatedAt) > upstreamCheckJobTTL {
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
		delete(s.jobs, j.ID)
	}
}
