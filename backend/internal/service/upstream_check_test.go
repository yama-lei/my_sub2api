package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestValidateUpstreamCheckInput(t *testing.T) {
	in := UpstreamCheckInput{Name: "  main relay ", BaseURL: " https://example.com/v1/ ", APIKey: " sk-test-123456789 ", Model: "gpt-6.2-sol", Modules: []string{"IQ", "inject", "modeltrace", "bogus"}}
	require.NoError(t, validateUpstreamCheckInput(&in))
	require.Equal(t, "main relay", in.Name)
	require.Equal(t, "https://example.com/v1", in.BaseURL)
	require.Equal(t, "sk-test-123456789", in.APIKey)
	require.Equal(t, "gpt-6.2-sol", in.ExpectedModel)
	require.Equal(t, []string{"modeltrace", "inject", "iq"}, in.Modules)

	// The model may be left empty: Start picks one from the upstream.
	auto := UpstreamCheckInput{BaseURL: "https://x", APIKey: "k", Modules: []string{"inject"}}
	require.NoError(t, validateUpstreamCheckInput(&auto))
	require.Equal(t, "", auto.ExpectedModel)

	for _, bad := range []UpstreamCheckInput{
		{BaseURL: "ftp://x", APIKey: "k", Model: "m", Modules: []string{"inject"}},
		{BaseURL: "https://x", Model: "m", Modules: []string{"inject"}},
		{BaseURL: "https://x", APIKey: "k", Model: "m"},
		{Name: strings.Repeat("名", 101), BaseURL: "https://x", APIKey: "k", Model: "m", Modules: []string{"inject"}},
	} {
		require.Error(t, validateUpstreamCheckInput(&bad))
	}
	ok := UpstreamCheckInput{Name: strings.Repeat("名", 100), BaseURL: "https://x", APIKey: "k", Model: "m", Modules: []string{"inject"}}
	require.NoError(t, validateUpstreamCheckInput(&ok))
}

func TestRankUpstreamModels(t *testing.T) {
	res := rankUpstreamModels([]string{"zeta-embed", "gpt-6.1-sol", "alpha-tts", "gpt-6.2-sol", " "})
	require.Equal(t, res.Models[0], res.Auto)
	require.Len(t, res.Models, 4)
	// Unranked models follow, alphabetically.
	require.Equal(t, []string{"alpha-tts", "zeta-embed"}, res.Models[len(res.Models)-2:])
}

func TestUpstreamCheckJobNeverCarriesKey(t *testing.T) {
	key := "sk-secret-abcdefghijklmnop"
	job := &UpstreamCheckJob{ID: "j", KeyHint: upstreamKeyHint(key), CreatedAt: time.Now(), Steps: []*UpstreamCheckStep{{Module: "inject"}}, in: UpstreamCheckInput{APIKey: key}}
	cp := copyUpstreamCheckJob(job)
	require.Empty(t, cp.in.APIKey)
	raw, err := json.Marshal(cp)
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

type upstreamAdminStub struct {
	AdminService
	created     *CreateAccountInput
	paused      bool
	boundGroups []int64
	newGroup    string
}

func (a *upstreamAdminStub) CreateAccount(_ context.Context, in *CreateAccountInput) (*Account, error) {
	a.created = in
	return &Account{ID: 42, Name: in.Name}, nil
}

func (a *upstreamAdminStub) SetAccountSchedulable(_ context.Context, id int64, schedulable bool) (*Account, error) {
	a.paused = !schedulable
	return &Account{ID: id}, nil
}

func (a *upstreamAdminStub) UpdateAccount(_ context.Context, id int64, in *UpdateAccountInput) (*Account, error) {
	a.boundGroups = append([]int64(nil), (*in.GroupIDs)...)
	return &Account{ID: id}, nil
}

func (a *upstreamAdminStub) CreateGroup(_ context.Context, in *CreateGroupInput) (*Group, error) {
	a.newGroup = in.Name
	return &Group{ID: 7, Name: in.Name}, nil
}

type upstreamRepoStub struct {
	AccountQualityRepository
	inserted []*AccountQualityEvent
}

func (r *upstreamRepoStub) InsertEvent(_ context.Context, ev *AccountQualityEvent) error {
	r.inserted = append(r.inserted, ev)
	return nil
}

func newDoneUpstreamJob() *UpstreamCheckJob {
	score := 8.5
	return &UpstreamCheckJob{
		ID:        "job-1",
		Name:      "main relay",
		Status:    UpstreamCheckStatusDone,
		BaseURL:   "https://relay.example.com/v1",
		Model:     "gpt-6.2-sol",
		CreatedAt: time.Now(),
		Steps: []*UpstreamCheckStep{
			{Module: UpstreamCheckModuleModelTrace, Status: upstreamStepDone, Events: []*AccountQualityEvent{{ID: 5, Kind: "probe", Verdict: "pass"}}},
			{Module: UpstreamCheckModuleIQ, Status: upstreamStepDone, Events: []*AccountQualityEvent{{Kind: "iq", Score: &score}}},
		},
		in: UpstreamCheckInput{Name: "main relay", BaseURL: "https://relay.example.com/v1", APIKey: "sk-test-abcdefghijkl", Model: "gpt-6.2-sol", ExpectedModel: "gpt-6.2-sol"},
	}
}

func TestUpstreamCheckSaveAfterCheck(t *testing.T) {
	admin := &upstreamAdminStub{}
	repo := &upstreamRepoStub{}
	s := &UpstreamCheckService{quality: &AccountQualityService{repo: repo}, admin: admin, jobs: map[string]*UpstreamCheckJob{}}
	job := newDoneUpstreamJob()
	s.jobs[job.ID] = job

	out, err := s.Save(context.Background(), job.ID, UpstreamCheckSaveInput{GroupIDs: []int64{3}, NewGroupName: "relays", EnableSchedule: true})
	require.NoError(t, err)
	require.NotNil(t, out.AccountID)
	require.Equal(t, int64(42), *out.AccountID)
	require.NotNil(t, out.SavedAt)

	// Name falls back to the check's name; key and URL come from memory.
	require.Equal(t, "main relay", admin.created.Name)
	require.Equal(t, "sk-test-abcdefghijkl", admin.created.Credentials["api_key"])
	require.Equal(t, upstreamCheckDefaultConcurr, admin.created.Concurrency)
	require.Equal(t, true, admin.created.Extra[modelProbeEnabledExtraKey])
	require.Equal(t, true, admin.created.Extra[iqProbeEnabledExtraKey])
	require.Nil(t, admin.created.Extra[injectProbeEnabledExtraKey])
	require.True(t, admin.paused, "saved accounts are paused unless asked otherwise")
	require.Equal(t, "relays", admin.newGroup)
	require.Equal(t, []int64{3, 7}, admin.boundGroups)

	// Results move into the new account's history, as new rows.
	require.Len(t, repo.inserted, 2)
	for _, ev := range repo.inserted {
		require.Equal(t, int64(42), ev.AccountID)
		require.Zero(t, ev.ID)
	}
	require.Equal(t, int64(5), job.Steps[0].Events[0].ID, "the job's own events are not modified")

	_, err = s.Save(context.Background(), job.ID, UpstreamCheckSaveInput{})
	require.ErrorIs(t, err, ErrUpstreamCheckSaved)
}

func TestUpstreamCheckSaveSchedulableAndGuards(t *testing.T) {
	admin := &upstreamAdminStub{}
	s := &UpstreamCheckService{quality: &AccountQualityService{repo: &upstreamRepoStub{}}, admin: admin, jobs: map[string]*UpstreamCheckJob{}}

	_, err := s.Save(context.Background(), "missing", UpstreamCheckSaveInput{})
	require.ErrorIs(t, err, ErrUpstreamCheckNotFound)

	running := newDoneUpstreamJob()
	running.Status = UpstreamCheckStatusRunning
	s.jobs[running.ID] = running
	_, err = s.Save(context.Background(), running.ID, UpstreamCheckSaveInput{})
	require.ErrorIs(t, err, ErrUpstreamCheckRunning)

	running.Status = UpstreamCheckStatusFailed
	_, err = s.Save(context.Background(), running.ID, UpstreamCheckSaveInput{AccountName: "custom", Schedulable: true, Concurrency: 3})
	require.NoError(t, err)
	require.False(t, admin.paused)
	require.Equal(t, "custom", admin.created.Name)
	require.Equal(t, 3, admin.created.Concurrency)
	require.Nil(t, admin.boundGroups, "no groups chosen, none bound")
}

func TestUpstreamCheckCancelAndDelete(t *testing.T) {
	s := &UpstreamCheckService{jobs: map[string]*UpstreamCheckJob{}}
	ctx, cancel := context.WithCancel(context.Background())
	job := newDoneUpstreamJob()
	job.Status = UpstreamCheckStatusRunning
	job.cancel = cancel
	s.jobs[job.ID] = job

	_, err := s.Cancel(job.ID)
	require.NoError(t, err)
	require.Error(t, ctx.Err())
	require.True(t, job.canceled)

	require.NoError(t, s.Delete(job.ID))
	require.NotContains(t, s.jobs, job.ID)
	require.Empty(t, job.in.APIKey, "deleting forgets the key")
	require.ErrorIs(t, s.Delete(job.ID), ErrUpstreamCheckNotFound)
}
